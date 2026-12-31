import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:video_player/video_player.dart';
import 'package:http/http.dart' as http;
import '../../../core/constants/api_constants.dart';
import '../../../core/theme/app_colors.dart';
import '../../../data/models/video_model.dart';
import '../../../data/services/api_service.dart';
import '../../../data/services/auth_service.dart';
import '../../../data/services/invite_share_service.dart';
import '../../../data/services/library_service.dart';
import '../../widgets/comments_sheet.dart';
import '../../widgets/auth_required_dialog.dart';
import '../../widgets/report_block_sheet.dart';
import '../../widgets/user_avatar.dart';

class VideoQualityOption {
  final String label;
  final String sublabel;
  final int? height;
  final int? bitrate;
  final String url;

  const VideoQualityOption({
    required this.label,
    required this.sublabel,
    this.height,
    this.bitrate,
    required this.url,
  });
}

class VideoDetailScreen extends StatefulWidget {
  final VideoModel? video;
  final String? videoId;

  const VideoDetailScreen({
    super.key,
    this.video,
    this.videoId,
  }) : assert(video != null || videoId != null, 'Either video or videoId must be provided');

  @override
  State<VideoDetailScreen> createState() => _VideoDetailScreenState();
}

class _VideoDetailScreenState extends State<VideoDetailScreen> with WidgetsBindingObserver {
  final ApiService _api = ApiService();
  final LibraryService _library = LibraryService.instance;
  late VideoModel _currentVideo;
  VideoPlayerController? _playerController;

  bool _isPlayerInitialized = false;
  bool _hasPlayerError = false;
  bool _isProcessingTranscode = false;
  double? _dragValue;
  bool _showControls = true;
  bool _isMuted = false;
  bool _isFullscreen = false;
  bool _isExpandedDescription = false;
  List<VideoModel> _relatedVideos = [];
  bool _isLoadingRelated = true;

  // Video Quality & Playback Speed Controls
  List<VideoQualityOption> _qualityOptions = [];
  VideoQualityOption? _selectedQuality;
  double _playbackSpeed = 1.0;
  bool _didTryTicketFallback = false;

  Map<String, String> _buildAuthHeaders() {
    final auth = AuthService.instance;
    final token = auth.token;
    if (auth.isLoggedIn && token != null && token.isNotEmpty) {
      return {'Authorization': 'Bearer $token'};
    }
    return const {};
  }

  Duration get _fallbackDuration {
    final fallbackSecs = (_currentVideo.durationMinutes > 0)
        ? (_currentVideo.durationMinutes * 60).round()
        : 60;
    return Duration(seconds: fallbackSecs);
  }

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    if (widget.video != null) {
      _currentVideo = widget.video!;
      _bootstrapVideo();
    } else {
      _currentVideo = VideoModel.placeholder(widget.videoId!);
      _fetchVideoAndBootstrap(widget.videoId!);
    }
  }

  void _bootstrapVideo() {
    final auth = AuthService.instance;
    final isSaved = _library.isSaved(_currentVideo.id);
    // Prefer server-verified isLiked when signed in; fall back to local cache for guests
    final isLiked = auth.isLoggedIn
        ? _currentVideo.isLiked
        : _library.isLiked(_currentVideo.id);
    _currentVideo = _currentVideo.copyWith(isSaved: isSaved, isLiked: isLiked);

    _initializePlayer();
    _loadRelatedVideos();
    _syncSubscriptionState();
    _api.recordView(_currentVideo.id);
    _library.recordHistory(_currentVideo);
  }

  Future<void> _syncSubscriptionState() async {
    final auth = AuthService.instance;
    if (!auth.isLoggedIn || auth.token == null || _currentVideo.creatorId.isEmpty) return;
    final subs = await _api.fetchSubscriptions(auth.token!);
    final ids = subs['creator_ids'] as Set<String>? ?? <String>{};
    if (mounted) {
      setState(() {
        _currentVideo = _currentVideo.copyWith(isSubscribed: ids.contains(_currentVideo.creatorId));
      });
    }
  }

  Future<void> _fetchVideoAndBootstrap(String vid) async {
    final fetched = await _api.fetchVideoById(vid, token: AuthService.instance.token);
    if (!mounted) return;
    if (fetched == null) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('This video is unavailable or has been removed.')),
      );
      Navigator.of(context).maybePop();
      return;
    }
    setState(() {
      _currentVideo = fetched;
    });
    _bootstrapVideo();
  }

  void _toggleFullscreen() {
    setState(() => _isFullscreen = !_isFullscreen);
    if (_isFullscreen) {
      SystemChrome.setPreferredOrientations([
        DeviceOrientation.landscapeLeft,
        DeviceOrientation.landscapeRight,
      ]);
      SystemChrome.setEnabledSystemUIMode(SystemUiMode.immersiveSticky);
    } else {
      SystemChrome.setPreferredOrientations([DeviceOrientation.portraitUp]);
      SystemChrome.setEnabledSystemUIMode(SystemUiMode.edgeToEdge);
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.paused || state == AppLifecycleState.inactive) {
      _playerController?.pause();
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    if (_isFullscreen) {
      SystemChrome.setPreferredOrientations([DeviceOrientation.portraitUp]);
      SystemChrome.setEnabledSystemUIMode(SystemUiMode.edgeToEdge);
    }
    _playerController?.dispose();
    super.dispose();
  }

  Future<void> _initializePlayer() async {
    _playerController?.dispose();
    _playerController = null;
    setState(() {
      _isPlayerInitialized = false;
      _hasPlayerError = false;
      _isProcessingTranscode = false;
      _qualityOptions = [];
      _selectedQuality = null;
      _didTryTicketFallback = false;
    });

    final auth = AuthService.instance;
    final candidateUrls = <String>[];

    // 1. Non-approved previews require a playback ticket / authenticated URL first.
    //    Approved videos skip this blocking RTT so playback starts immediately.
    if (!_currentVideo.isApproved) {
      _didTryTicketFallback = true;
      try {
        final ticket = await _api.fetchPlaybackTicket(_currentVideo.id, token: auth.token);
        if (ticket != null) {
          final ticketHls = ticket['hls_url']?.toString();
          if (ticketHls != null && ticketHls.isNotEmpty) {
            candidateUrls.add(ApiConstants.toAbsoluteUrl(ticketHls));
          }
        }
      } catch (_) {}
    }

    // 2. Add HLS URL from video model
    if (_currentVideo.hlsUrl.isNotEmpty) {
      final absHls = ApiConstants.toAbsoluteUrl(_currentVideo.hlsUrl);
      if (!candidateUrls.contains(absHls)) {
        candidateUrls.add(absHls);
      }
    }

    // 3. Add progressive MP4 fallback from video model
    if (_currentVideo.videoUrl.isNotEmpty) {
      final absVideo = ApiConstants.toAbsoluteUrl(_currentVideo.videoUrl);
      if (!candidateUrls.contains(absVideo)) {
        candidateUrls.add(absVideo);
      }
    }

    // 4. If no direct candidate exists for an approved video, try fetching a ticket once.
    if (candidateUrls.isEmpty && !_didTryTicketFallback) {
      _didTryTicketFallback = true;
      try {
        final ticket = await _api.fetchPlaybackTicket(_currentVideo.id, token: auth.token);
        if (ticket != null) {
          final ticketHls = ticket['hls_url']?.toString();
          if (ticketHls != null && ticketHls.isNotEmpty) {
            candidateUrls.add(ApiConstants.toAbsoluteUrl(ticketHls));
          }
        }
      } catch (_) {}
    }

    // 5. If no candidate URL exists at all:
    if (candidateUrls.isEmpty) {
      if (mounted) {
        setState(() {
          if (_currentVideo.isTranscodeProcessing) {
            _isProcessingTranscode = true;
          } else {
            _hasPlayerError = true;
          }
        });
      }
      return;
    }

    // 6. Try candidates sequentially with automatic failover
    _tryLoadCandidateUrls(candidateUrls, 0);
  }

  void _tryLoadCandidateUrls(List<String> urls, int index) {
    if (index >= urls.length) {
      // Fallback for approved videos if direct URL fails (e.g., strict token mode enabled)
      if (!_didTryTicketFallback) {
        _didTryTicketFallback = true;
        final auth = AuthService.instance;
        _api.fetchPlaybackTicket(_currentVideo.id, token: auth.token).then((ticket) {
          if (!mounted) return;
          final ticketHls = ticket?['hls_url']?.toString();
          if (ticketHls != null && ticketHls.isNotEmpty) {
            final absTicket = ApiConstants.toAbsoluteUrl(ticketHls);
            if (!urls.contains(absTicket)) {
              _tryLoadCandidateUrls([...urls, absTicket], urls.length);
              return;
            }
          }
          setState(() {
            _isPlayerInitialized = false;
            if (_currentVideo.isTranscodeProcessing) {
              _isProcessingTranscode = true;
            } else {
              _hasPlayerError = true;
            }
          });
        }).catchError((_) {
          if (!mounted) return;
          setState(() {
            _isPlayerInitialized = false;
            if (_currentVideo.isTranscodeProcessing) {
              _isProcessingTranscode = true;
            } else {
              _hasPlayerError = true;
            }
          });
        });
        return;
      }

      if (mounted) {
        setState(() {
          _isPlayerInitialized = false;
          if (_currentVideo.isTranscodeProcessing) {
            _isProcessingTranscode = true;
          } else {
            _hasPlayerError = true;
          }
        });
      }
      return;
    }

    final targetUrl = ApiConstants.toAbsoluteUrl(urls[index]);
    final uri = Uri.parse(targetUrl);
    final controller = VideoPlayerController.networkUrl(
      uri,
      httpHeaders: _buildAuthHeaders(),
      formatHint: targetUrl.contains('.m3u8') ? VideoFormat.hls : VideoFormat.other,
      videoPlayerOptions: VideoPlayerOptions(mixWithOthers: true),
    );
    _playerController = controller;

    controller.initialize().then((_) {
      if (!mounted || !identical(_playerController, controller)) {
        controller.dispose();
        return;
      }
      setState(() {
        _isPlayerInitialized = true;
        _hasPlayerError = false;
        _isProcessingTranscode = false;
      });
      controller.play();
      _loadAvailableQualities(targetUrl);
    }).catchError((err) {
      debugPrint('[VideoDetail] Candidate $index failed ($targetUrl): $err');
      if (identical(_playerController, controller)) {
        _playerController = null;
      }
      controller.dispose();
      if (mounted) {
        _tryLoadCandidateUrls(urls, index + 1);
      }
    });
  }

  Future<void> _loadRelatedVideos() async {
    final list = await _api.fetchLandscapeVideos();
    if (mounted) {
      setState(() {
        _relatedVideos = list.where((v) => v.id != _currentVideo.id).toList();
        _isLoadingRelated = false;
      });
    }
  }

  Future<void> _loadAvailableQualities(String masterUrl) async {
    try {
      final uri = Uri.parse(masterUrl);
      final res = await http
          .get(uri, headers: _buildAuthHeaders())
          .timeout(const Duration(seconds: 4));
      if (res.statusCode == 200 && res.body.contains('#EXTM3U')) {
        final lines = res.body.split('\n');
        final parsed = <VideoQualityOption>[];
        final seenHeights = <int>{};

        final autoOpt = VideoQualityOption(
          label: 'Auto',
          sublabel: 'Dynamic adaptive bitrate',
          height: null,
          url: masterUrl,
        );
        parsed.add(autoOpt);

        for (int i = 0; i < lines.length; i++) {
          final line = lines[i].trim();
          if (line.startsWith('#EXT-X-STREAM-INF:')) {
            int? qualityHeight;
            int? bitrate;
            final resMatch = RegExp(r'RESOLUTION=(\d+)x(\d+)').firstMatch(line);
            if (resMatch != null) {
              final w = int.tryParse(resMatch.group(1) ?? '') ?? 0;
              final h = int.tryParse(resMatch.group(2) ?? '') ?? 0;
              qualityHeight = (w > 0 && h > 0) ? (w < h ? w : h) : (h > 0 ? h : null);
            }
            final bwMatch = RegExp(r'BANDWIDTH=(\d+)').firstMatch(line);
            if (bwMatch != null) {
              bitrate = int.tryParse(bwMatch.group(1) ?? '');
            }

            if (qualityHeight != null && seenHeights.contains(qualityHeight)) {
              continue;
            }

            for (int j = i + 1; j < lines.length; j++) {
              final nextLine = lines[j].trim();
              if (nextLine.isNotEmpty && !nextLine.startsWith('#')) {
                String variantUrl = nextLine;
                if (!variantUrl.startsWith('http://') && !variantUrl.startsWith('https://')) {
                  final resolved = uri.resolve(variantUrl);
                  if (uri.hasQuery && !resolved.hasQuery) {
                    variantUrl = resolved.replace(query: uri.query).toString();
                  } else {
                    variantUrl = resolved.toString();
                  }
                }

                if (qualityHeight != null) {
                  seenHeights.add(qualityHeight);
                }

                final label = qualityHeight != null ? '${qualityHeight}p' : 'Custom';
                final kbps = bitrate != null ? ' • ${(bitrate / 1000).round()} kbps' : '';
                final desc = qualityHeight != null && qualityHeight >= 1080
                    ? 'Full HD$kbps'
                    : (qualityHeight != null && qualityHeight >= 720
                        ? 'HD$kbps'
                        : (qualityHeight != null && qualityHeight >= 480
                            ? 'SD$kbps'
                            : (qualityHeight != null && qualityHeight >= 240
                                ? 'Low Data$kbps'
                                : 'Data Saver (144p)$kbps')));

                parsed.add(VideoQualityOption(
                  label: label,
                  sublabel: desc,
                  height: qualityHeight,
                  bitrate: bitrate,
                  url: variantUrl,
                ));
                break;
              }
            }
          }
        }

        if (parsed.length > 1) {
          final specific = parsed.sublist(1);
          specific.sort((a, b) => (b.height ?? 0).compareTo(a.height ?? 0));
          if (mounted) {
            setState(() {
              _qualityOptions = [autoOpt, ...specific];
              _selectedQuality ??= autoOpt;
            });
          }
          return;
        }
      }
    } catch (e) {
      debugPrint('[VideoDetail] Error parsing master manifest: $e');
    }

    if (mounted) {
      setState(() {
        _qualityOptions = [
          VideoQualityOption(
            label: 'Auto',
            sublabel: 'Standard streaming profile',
            height: null,
            url: masterUrl,
          ),
        ];
        _selectedQuality ??= _qualityOptions.first;
      });
    }
  }

  Future<void> _switchQuality(VideoQualityOption option) async {
    if (_selectedQuality?.label == option.label && _selectedQuality?.url == option.url) {
      return;
    }

    final oldController = _playerController;
    final previousQuality = _selectedQuality;
    final currentPos = oldController?.value.position ?? Duration.zero;
    final wasPlaying = oldController?.value.isPlaying ?? false;

    // Temporarily update selection indicator
    setState(() {
      _selectedQuality = option;
    });

    try {
      final newController = VideoPlayerController.networkUrl(
        Uri.parse(option.url),
        httpHeaders: _buildAuthHeaders(),
        formatHint: option.url.contains('.m3u8') ? VideoFormat.hls : VideoFormat.other,
        videoPlayerOptions: VideoPlayerOptions(mixWithOthers: true),
      );

      // 1. Initialize and buffer new stream
      await newController.initialize();
      await newController.seekTo(currentPos);
      await newController.setPlaybackSpeed(_playbackSpeed);
      await newController.setVolume(_isMuted ? 0.0 : 1.0);

      if (wasPlaying) {
        await newController.play();
      }

      // 2. Seamlessly swap controllers without blank screen or flicker
      if (mounted) {
        setState(() {
          _playerController = newController;
          _selectedQuality = option;
          _isPlayerInitialized = true;
          _hasPlayerError = false;
        });
      }

      // 3. Safely dispose previous controller
      await oldController?.dispose();
    } catch (e) {
      debugPrint('[VideoDetail] Failed switching quality to ${option.label}: $e');
      if (mounted) {
        setState(() {
          _selectedQuality = previousQuality;
        });
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: Text('Could not switch to ${option.label}. Resuming current playback.'),
            backgroundColor: Colors.redAccent,
            duration: const Duration(seconds: 2),
          ),
        );
      }
    }
  }

  Future<void> _changePlaybackSpeed(double speed) async {
    setState(() {
      _playbackSpeed = speed;
    });
    await _playerController?.setPlaybackSpeed(speed);
  }

  void _showSettingsBottomSheet() {
    showModalBottomSheet(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.white,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(24)),
      ),
      builder: (ctx) {
        return StatefulBuilder(
          builder: (modalContext, setModalState) {
            return SafeArea(
              child: ConstrainedBox(
                constraints: BoxConstraints(
                  maxHeight: MediaQuery.of(context).size.height * (_isFullscreen ? 0.88 : 0.70),
                ),
                child: SingleChildScrollView(
                  padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 16),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                    // Drag Handle
                    Center(
                      child: Container(
                        width: 40,
                        height: 4,
                        decoration: BoxDecoration(
                          color: const Color(0xFFCBD5E1),
                          borderRadius: BorderRadius.circular(2),
                        ),
                      ),
                    ),
                    const SizedBox(height: 16),

                    // Header
                    Row(
                      mainAxisAlignment: MainAxisAlignment.spaceBetween,
                      children: [
                        Row(
                          children: [
                            Container(
                              padding: const EdgeInsets.all(8),
                              decoration: BoxDecoration(
                                color: const Color(0xFFE0EDFF),
                                borderRadius: BorderRadius.circular(10),
                              ),
                              child: const Icon(Icons.tune_rounded, color: AppColors.primary, size: 20),
                            ),
                            const SizedBox(width: 10),
                            const Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text(
                                  'Playback Settings',
                                  style: TextStyle(
                                    fontSize: 16,
                                    fontWeight: FontWeight.w700,
                                    color: AppColors.textPrimary,
                                  ),
                                ),
                                Text(
                                  'Quality & Playback Speed',
                                  style: TextStyle(
                                    fontSize: 12,
                                    color: AppColors.textSecondary,
                                  ),
                                ),
                              ],
                            ),
                          ],
                        ),
                        IconButton(
                          icon: const Icon(Icons.close_rounded, size: 20, color: AppColors.textSecondary),
                          onPressed: () => Navigator.pop(ctx),
                        ),
                      ],
                    ),
                    const SizedBox(height: 20),

                    // Quality Section Header
                    Row(
                      mainAxisAlignment: MainAxisAlignment.spaceBetween,
                      children: [
                        const Text(
                          'VIDEO QUALITY',
                          style: TextStyle(
                            fontSize: 11,
                            fontWeight: FontWeight.w700,
                            letterSpacing: 0.8,
                            color: AppColors.textSecondary,
                          ),
                        ),
                        Container(
                          padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                          decoration: BoxDecoration(
                            color: const Color(0xFFDCFCE7),
                            borderRadius: BorderRadius.circular(6),
                          ),
                          child: const Text(
                            'Adaptive Bitrate',
                            style: TextStyle(
                              fontSize: 10,
                              fontWeight: FontWeight.w700,
                              color: Color(0xFF15803D),
                            ),
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 10),

                    // Quality Options List
                    ..._qualityOptions.map((opt) {
                      final isSelected = _selectedQuality?.label == opt.label;
                      final isAuto = opt.height == null;
                      return Padding(
                        padding: const EdgeInsets.only(bottom: 8),
                        child: InkWell(
                          onTap: () {
                            setModalState(() {});
                            Navigator.pop(ctx);
                            _switchQuality(opt);
                          },
                          borderRadius: BorderRadius.circular(14),
                          child: Container(
                            padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
                            decoration: BoxDecoration(
                              color: isSelected ? const Color(0xFFE0EDFF) : Colors.white,
                              borderRadius: BorderRadius.circular(14),
                              border: Border.all(
                                color: isSelected ? const Color(0xFF93C5FD) : const Color(0xFFE2E8F0),
                                width: isSelected ? 1.5 : 1,
                              ),
                            ),
                            child: Row(
                              children: [
                                Container(
                                  padding: const EdgeInsets.all(6),
                                  decoration: BoxDecoration(
                                    color: isSelected ? AppColors.primary : const Color(0xFFF1F5F9),
                                    shape: BoxShape.circle,
                                  ),
                                  child: Icon(
                                    isAuto
                                        ? Icons.auto_awesome_rounded
                                        : (opt.height != null && opt.height! >= 720
                                            ? Icons.hd_rounded
                                            : Icons.sd_rounded),
                                    color: isSelected ? Colors.white : AppColors.textSecondary,
                                    size: 16,
                                  ),
                                ),
                                const SizedBox(width: 12),
                                Expanded(
                                  child: Column(
                                    crossAxisAlignment: CrossAxisAlignment.start,
                                    children: [
                                      Text(
                                        opt.label,
                                        style: TextStyle(
                                          fontSize: 14,
                                          fontWeight: isSelected ? FontWeight.w700 : FontWeight.w600,
                                          color: isSelected ? AppColors.primary : AppColors.textPrimary,
                                        ),
                                      ),
                                      const SizedBox(height: 1),
                                      Text(
                                        opt.sublabel,
                                        style: TextStyle(
                                          fontSize: 11,
                                          color: isSelected
                                              ? AppColors.primary.withValues(alpha: 0.8)
                                              : AppColors.textSecondary,
                                        ),
                                      ),
                                    ],
                                  ),
                                ),
                                if (isSelected)
                                  const Icon(
                                    Icons.check_circle_rounded,
                                    color: AppColors.primary,
                                    size: 20,
                                  ),
                              ],
                            ),
                          ),
                        ),
                      );
                    }),
                    const SizedBox(height: 12),

                    // Playback Speed Section
                    const Text(
                      'PLAYBACK SPEED',
                      style: TextStyle(
                        fontSize: 11,
                        fontWeight: FontWeight.w700,
                        letterSpacing: 0.8,
                        color: AppColors.textSecondary,
                      ),
                    ),
                    const SizedBox(height: 10),
                    Row(
                      children: [0.5, 0.75, 1.0, 1.25, 1.5, 2.0].map((speed) {
                        final isSelected = _playbackSpeed == speed;
                        return Expanded(
                          child: Padding(
                            padding: const EdgeInsets.symmetric(horizontal: 2),
                            child: InkWell(
                              onTap: () {
                                setModalState(() {});
                                _changePlaybackSpeed(speed);
                              },
                              borderRadius: BorderRadius.circular(10),
                              child: Container(
                                padding: const EdgeInsets.symmetric(vertical: 8),
                                decoration: BoxDecoration(
                                  color: isSelected ? AppColors.primary : const Color(0xFFF1F5F9),
                                  borderRadius: BorderRadius.circular(10),
                                  border: Border.all(
                                    color: isSelected ? AppColors.primary : const Color(0xFFE2E8F0),
                                  ),
                                ),
                                alignment: Alignment.center,
                                child: Text(
                                  speed == 1.0 ? '1x' : '${speed}x',
                                  style: TextStyle(
                                    fontSize: 12,
                                    fontWeight: isSelected ? FontWeight.w700 : FontWeight.w600,
                                    color: isSelected ? Colors.white : AppColors.textPrimary,
                                  ),
                                ),
                              ),
                            ),
                          ),
                        );
                      }).toList(),
                    ),
                    const SizedBox(height: 10),
                  ],
                ),
              ),
            ),
          );
          },
        );
      },
    );
  }

  void _togglePlayPause() {
    if (_playerController == null || !_isPlayerInitialized) return;
    setState(() {
      if (_playerController!.value.isPlaying) {
        _playerController!.pause();
      } else {
        _playerController!.play();
      }
      _showControls = true;
    });
  }

  void _toggleMute() {
    setState(() {
      _isMuted = !_isMuted;
      _playerController?.setVolume(_isMuted ? 0.0 : 1.0);
    });
  }

  Future<void> _handleLike() async {
    final auth = AuthService.instance;
    if (auth.isGuest) {
      final loggedIn = await AuthRequiredDialog.show(
        context,
        actionName: 'like this video',
      );
      if (!loggedIn) return;
    }

    final prevLiked = _currentVideo.isLiked;
    final prevCount = _currentVideo.likesCount;
    final newLiked = !prevLiked;
    setState(() {
      _currentVideo = _currentVideo.copyWith(
        isLiked: newLiked,
        likesCount: newLiked
            ? prevCount + 1
            : (prevCount > 0 ? prevCount - 1 : 0),
      );
    });

    final res = await _api.toggleLike(
      _currentVideo.id,
      unlike: !newLiked,
      token: auth.token,
    );

    if (!mounted) return;
    if (res != null) {
      final serverLiked = res['liked'] == true;
      final serverCount = (res['likes_count'] as num?)?.toInt() ?? _currentVideo.likesCount;
      setState(() {
        _currentVideo = _currentVideo.copyWith(
          isLiked: serverLiked,
          likesCount: serverCount,
        );
      });
      if (_library.isLiked(_currentVideo.id) != serverLiked) {
        await _library.toggleLike(_currentVideo);
      }
    } else {
      setState(() {
        _currentVideo = _currentVideo.copyWith(
          isLiked: prevLiked,
          likesCount: prevCount,
        );
      });
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('Could not update like. Please try again.')),
      );
    }
  }

  Future<void> _handleShare() async {
    final shareFuture = _api.shareVideo(_currentVideo.id, token: AuthService.instance.token);
    final ok = await InviteShareService.shareVideo(
      videoId: _currentVideo.id,
      title: _currentVideo.title,
      creatorName: _currentVideo.creatorName,
      thumbnailUrl: _currentVideo.thumbnailUrl,
    );
    final res = await shareFuture;
    if (!mounted) return;
    if (res != null && res['shares_count'] != null) {
      setState(() {
        _currentVideo = _currentVideo.copyWith(
          sharesCount: (res['shares_count'] as num).toInt(),
        );
      });
    }
    if (!ok) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('Could not open share sheet. Please try again.')),
      );
    }
  }

  Future<void> _handleSubscribe() async {
    final auth = AuthService.instance;
    if (auth.isGuest) {
      final loggedIn = await AuthRequiredDialog.show(
        context,
        actionName: 'subscribe to ${_currentVideo.creatorName}',
      );
      if (!loggedIn) return;
    }

    if (_currentVideo.creatorId.isEmpty) return;
    final previous = _currentVideo.isSubscribed;
    final newSubscribed = !previous;
    setState(() {
      _currentVideo = _currentVideo.copyWith(isSubscribed: newSubscribed);
    });

    final res = await _api.toggleSubscribe(
      _currentVideo.creatorId,
      unsubscribe: !newSubscribed,
      token: auth.token,
    );

    if (!mounted) return;
    if (res == null || res.containsKey('error')) {
      setState(() {
        _currentVideo = _currentVideo.copyWith(isSubscribed: previous);
      });
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(res?['error']?.toString() ?? 'Could not update subscription.'),
          backgroundColor: Colors.redAccent,
          duration: const Duration(seconds: 2),
        ),
      );
      return;
    }

    final confirmed = res['subscribed'] == true;
    setState(() {
      _currentVideo = _currentVideo.copyWith(isSubscribed: confirmed);
    });

    ScaffoldMessenger.of(context).showSnackBar(
      SnackBar(
        content: Text(
          confirmed
              ? 'Subscribed to ${_currentVideo.creatorName}'
              : 'Unsubscribed from ${_currentVideo.creatorName}',
        ),
        backgroundColor: AppColors.primary,
        duration: const Duration(seconds: 2),
      ),
    );
  }

  String _formatDuration(Duration d) {
    final m = d.inMinutes;
    final s = d.inSeconds % 60;
    return '$m:${s.toString().padLeft(2, '0')}';
  }

  Widget _buildPlayer() {
    final controller = _playerController;
    final fallbackDur = _fallbackDuration;

    return Container(
      color: Colors.black,
      child: Stack(
        fit: StackFit.expand,
        children: [
          if (_isPlayerInitialized && controller != null)
            VideoPlayer(controller)
          else
            Image.network(
              _currentVideo.thumbnailUrl,
              fit: BoxFit.cover,
              errorBuilder: (_, error, stackTrace) => const Center(
                child: Icon(Icons.play_circle_fill, color: Colors.white38, size: 48),
              ),
            ),

          // Error Overlay or Buffering Spinner
          if (_isProcessingTranscode)
            Center(
              child: Container(
                margin: const EdgeInsets.symmetric(horizontal: 24),
                padding: const EdgeInsets.all(18),
                decoration: BoxDecoration(
                  color: Colors.black.withValues(alpha: 0.85),
                  borderRadius: BorderRadius.circular(16),
                  border: Border.all(color: AppColors.primary.withValues(alpha: 0.5)),
                ),
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    const SizedBox(
                      width: 28,
                      height: 28,
                      child: CircularProgressIndicator(color: AppColors.primary, strokeWidth: 2.5),
                    ),
                    const SizedBox(height: 12),
                    const Text(
                      'Optimizing Stream (CMAF Transcoding)...',
                      style: TextStyle(color: Colors.white, fontSize: 13, fontWeight: FontWeight.w700),
                    ),
                    const SizedBox(height: 4),
                    const Text(
                      'Multi-bitrate ladders are being generated. Ready shortly.',
                      textAlign: TextAlign.center,
                      style: TextStyle(color: Colors.white70, fontSize: 11),
                    ),
                    const SizedBox(height: 12),
                    ElevatedButton.icon(
                      onPressed: _initializePlayer,
                      icon: const Icon(Icons.refresh_rounded, size: 14),
                      label: const Text('Check Status', style: TextStyle(fontSize: 12)),
                      style: ElevatedButton.styleFrom(
                        backgroundColor: AppColors.primary,
                        foregroundColor: Colors.white,
                        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
                      ),
                    ),
                  ],
                ),
              ),
            )
          else if (_hasPlayerError)
            Center(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  const Icon(Icons.error_outline_rounded, color: Colors.white70, size: 36),
                  const SizedBox(height: 8),
                  const Text('Failed to load video stream', style: TextStyle(color: Colors.white70, fontSize: 13)),
                  const SizedBox(height: 8),
                  ElevatedButton(
                    onPressed: _initializePlayer,
                    style: ElevatedButton.styleFrom(
                      backgroundColor: AppColors.primary,
                      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 6),
                      minimumSize: Size.zero,
                    ),
                    child: const Text('Retry', style: TextStyle(color: Colors.white, fontSize: 12)),
                  ),
                ],
              ),
            )
          else if (!_isPlayerInitialized || controller == null)
            const Center(
              child: CircularProgressIndicator(color: AppColors.primary, strokeWidth: 2.5),
            )
          else
            ValueListenableBuilder<VideoPlayerValue>(
              valueListenable: controller,
              builder: (context, value, _) {
                if (!value.isBuffering) return const SizedBox.shrink();
                return const Center(
                  child: CircularProgressIndicator(color: AppColors.primary, strokeWidth: 2.5),
                );
              },
            ),

          // Tap Detector for Controls
          GestureDetector(
            onTap: () => setState(() => _showControls = !_showControls),
            behavior: HitTestBehavior.opaque,
            child: Container(
              color: _showControls ? Colors.black45 : Colors.transparent,
            ),
          ),

          // Controls Overlay
          if (_showControls) ...[
            // Center Play/Pause Button
            Center(
              child: GestureDetector(
                onTap: _togglePlayPause,
                child: Container(
                  padding: const EdgeInsets.all(12),
                  decoration: const BoxDecoration(
                    color: Colors.black54,
                    shape: BoxShape.circle,
                  ),
                  child: controller != null
                      ? ValueListenableBuilder<VideoPlayerValue>(
                          valueListenable: controller,
                          builder: (context, value, _) => Icon(
                            value.isPlaying ? Icons.pause_rounded : Icons.play_arrow_rounded,
                            color: Colors.white,
                            size: 40,
                          ),
                        )
                      : const Icon(
                          Icons.play_arrow_rounded,
                          color: Colors.white,
                          size: 40,
                        ),
                ),
              ),
            ),

            // Top Right Controls (Quality/Settings & Mute)
            Positioned(
              top: 10,
              right: 10,
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  // Quality & Speed Settings Pill
                  GestureDetector(
                    onTap: _showSettingsBottomSheet,
                    child: Container(
                      padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 5),
                      decoration: BoxDecoration(
                        color: Colors.black.withValues(alpha: 0.65),
                        borderRadius: BorderRadius.circular(16),
                        border: Border.all(color: Colors.white24, width: 0.8),
                      ),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          const Icon(Icons.settings_outlined, color: Colors.white, size: 14),
                          const SizedBox(width: 4),
                          Text(
                            _selectedQuality?.label ?? 'Auto',
                            style: const TextStyle(
                              color: Colors.white,
                              fontSize: 11,
                              fontWeight: FontWeight.w700,
                            ),
                          ),
                          if (_playbackSpeed != 1.0) ...[
                            const SizedBox(width: 3),
                            Text(
                              '${_playbackSpeed}x',
                              style: const TextStyle(
                                color: Color(0xFF60A5FA),
                                fontSize: 10,
                                fontWeight: FontWeight.w700,
                              ),
                            ),
                          ],
                        ],
                      ),
                    ),
                  ),
                  const SizedBox(width: 8),

                  // Sound Mute Toggle
                  GestureDetector(
                    onTap: _toggleMute,
                    child: Container(
                      padding: const EdgeInsets.all(6),
                      decoration: BoxDecoration(
                        color: Colors.black.withValues(alpha: 0.65),
                        shape: BoxShape.circle,
                        border: Border.all(color: Colors.white24, width: 0.8),
                      ),
                      child: Icon(
                        _isMuted ? Icons.volume_off_rounded : Icons.volume_up_rounded,
                        color: Colors.white,
                        size: 16,
                      ),
                    ),
                  ),
                ],
              ),
            ),

            // Bottom Progress Slider, Timestamp & Fullscreen
            Positioned(
              left: 12,
              right: 12,
              bottom: 6,
              child: controller != null && _isPlayerInitialized
                  ? ValueListenableBuilder<VideoPlayerValue>(
                      valueListenable: controller,
                      builder: (context, value, _) {
                        final pos = value.position;
                        final dur = value.duration.inMilliseconds > 0
                            ? value.duration
                            : fallbackDur;
                        return _buildProgressControls(pos, dur);
                      },
                    )
                  : _buildProgressControls(Duration.zero, fallbackDur),
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildProgressControls(Duration pos, Duration dur) {
    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        Row(
          mainAxisAlignment: MainAxisAlignment.spaceBetween,
          children: [
            Text(
              '${_formatDuration(_dragValue != null ? dur * _dragValue! : pos)} / ${_formatDuration(dur)}',
              style: const TextStyle(
                color: Colors.white,
                fontSize: 11,
                fontWeight: FontWeight.w600,
              ),
            ),
            Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                Container(
                  padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1.5),
                  decoration: BoxDecoration(
                    color: AppColors.primary,
                    borderRadius: BorderRadius.circular(4),
                  ),
                  child: Text(
                    _currentVideo.durationBucket.toUpperCase(),
                    style: const TextStyle(
                      color: Colors.white,
                      fontSize: 9,
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                ),
                const SizedBox(width: 8),
                GestureDetector(
                  onTap: _toggleFullscreen,
                  child: Icon(
                    _isFullscreen ? Icons.fullscreen_exit_rounded : Icons.fullscreen_rounded,
                    color: Colors.white,
                    size: 22,
                  ),
                ),
              ],
            ),
          ],
        ),
        SliderTheme(
          data: SliderTheme.of(context).copyWith(
            trackHeight: 3,
            thumbShape: const RoundSliderThumbShape(enabledThumbRadius: 6),
            overlayShape: const RoundSliderOverlayShape(overlayRadius: 10),
            activeTrackColor: AppColors.primaryLight,
            inactiveTrackColor: Colors.white30,
            thumbColor: AppColors.primary,
          ),
          child: Slider(
            value: _dragValue ?? (dur.inMilliseconds > 0 ? (pos.inMilliseconds / dur.inMilliseconds).clamp(0.0, 1.0) : 0.0),
            onChangeStart: (val) {
              setState(() => _dragValue = val);
            },
            onChanged: (val) {
              setState(() => _dragValue = val);
            },
            onChangeEnd: (val) {
              final target = dur * val;
              _playerController?.seekTo(target);
              setState(() => _dragValue = null);
            },
          ),
        ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    if (_isFullscreen) {
      return Scaffold(
        backgroundColor: Colors.black,
        body: SafeArea(
          child: _buildPlayer(),
        ),
      );
    }

    return Scaffold(
      backgroundColor: AppColors.scaffoldBackground,
      appBar: AppBar(
        title: Text(
          _currentVideo.title,
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w600),
        ),
        actions: [
          IconButton(
            icon: const Icon(Icons.share_outlined, size: 20),
            onPressed: _handleShare,
          ),
          IconButton(
            icon: const Icon(Icons.flag_outlined, size: 20),
            tooltip: 'Report Video or Block Creator',
            onPressed: () {
              ReportBlockSheet.showForVideo(
                context,
                videoId: _currentVideo.id,
                videoTitle: _currentVideo.title,
                creatorId: _currentVideo.creatorId,
                creatorName: _currentVideo.creatorName,
                onCreatorBlocked: () {
                  if (mounted) Navigator.of(context).pop();
                },
              );
            },
          ),
        ],
      ),
      body: CustomScrollView(
        slivers: [
          // 1. Theater Player (16:9 Aspect Ratio)
          SliverToBoxAdapter(
            child: AspectRatio(
              aspectRatio: 16 / 9,
              child: _buildPlayer(),
            ),
          ),

          // 2. Video Title & Metadata
          SliverToBoxAdapter(
            child: Container(
              color: AppColors.surface,
              padding: const EdgeInsets.all(16),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    _currentVideo.title,
                    style: const TextStyle(
                      fontSize: 16,
                      fontWeight: FontWeight.w700,
                      color: AppColors.textPrimary,
                      height: 1.3,
                    ),
                  ),
                  const SizedBox(height: 6),
                  Text(
                    '${_currentVideo.viewsCount > 1000 ? "${(_currentVideo.viewsCount / 1000).toStringAsFixed(1)}K" : _currentVideo.viewsCount} views • ${_currentVideo.timeAgo} • ${_currentVideo.displayCategory} • ${_currentVideo.durationFormatted}',
                    style: const TextStyle(fontSize: 12, color: AppColors.textSecondary),
                  ),
                  if (_currentVideo.status.toLowerCase() != 'approved') ...[
                    const SizedBox(height: 6),
                    Container(
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
                      decoration: BoxDecoration(
                        color: Colors.amber.withValues(alpha: 0.15),
                        borderRadius: BorderRadius.circular(6),
                        border: Border.all(color: Colors.amber.withValues(alpha: 0.3)),
                      ),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Icon(Icons.schedule, size: 12, color: Colors.amber.shade800),
                          const SizedBox(width: 4),
                          Text(
                            'In Review • Creator Preview Mode',
                            style: TextStyle(
                              fontSize: 11,
                              fontWeight: FontWeight.w600,
                              color: Colors.amber.shade800,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ],

                  const SizedBox(height: 14),

                  // Action Buttons Row (Like, Comments, Share, Save)
                  SingleChildScrollView(
                    scrollDirection: Axis.horizontal,
                    child: Row(
                    children: [
                      // Like Pill
                      InkWell(
                        onTap: _handleLike,
                        borderRadius: BorderRadius.circular(20),
                        child: Container(
                          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 7),
                          decoration: BoxDecoration(
                            color: _currentVideo.isLiked
                                ? AppColors.rose.withValues(alpha: 0.1)
                                : AppColors.scaffoldBackground,
                            borderRadius: BorderRadius.circular(20),
                            border: Border.all(
                              color: _currentVideo.isLiked
                                  ? AppColors.rose.withValues(alpha: 0.4)
                                  : AppColors.surfaceBorder,
                            ),
                          ),
                          child: Row(
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              Icon(
                                _currentVideo.isLiked ? Icons.favorite_rounded : Icons.favorite_border_rounded,
                                size: 16,
                                color: _currentVideo.isLiked ? AppColors.rose : AppColors.textPrimary,
                              ),
                              const SizedBox(width: 6),
                              Text(
                                '${_currentVideo.likesCount}',
                                style: TextStyle(
                                  fontSize: 12,
                                  fontWeight: FontWeight.w600,
                                  color: _currentVideo.isLiked ? AppColors.rose : AppColors.textPrimary,
                                ),
                              ),
                            ],
                          ),
                        ),
                      ),
                      const SizedBox(width: 10),

                      // Comments Pill
                      InkWell(
                        onTap: () => CommentsSheet.show(
                  context,
                  _currentVideo.id,
                  onCommentPosted: () {
                    if (mounted) {
                      setState(() {
                        _currentVideo = _currentVideo.copyWith(
                          commentsCount: _currentVideo.commentsCount + 1,
                        );
                      });
                    }
                  },
                ),
                        borderRadius: BorderRadius.circular(20),
                        child: Container(
                          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 7),
                          decoration: BoxDecoration(
                            color: AppColors.scaffoldBackground,
                            borderRadius: BorderRadius.circular(20),
                            border: Border.all(color: AppColors.surfaceBorder),
                          ),
                          child: Row(
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              const Icon(Icons.chat_bubble_outline_rounded, size: 16, color: AppColors.textPrimary),
                              const SizedBox(width: 6),
                              Text(
                                '${_currentVideo.commentsCount}',
                                style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w600, color: AppColors.textPrimary),
                              ),
                            ],
                          ),
                        ),
                      ),
                      const SizedBox(width: 10),

                      // Share Pill
                      InkWell(
                        onTap: _handleShare,
                        borderRadius: BorderRadius.circular(20),
                        child: Container(
                          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 7),
                          decoration: BoxDecoration(
                            color: AppColors.scaffoldBackground,
                            borderRadius: BorderRadius.circular(20),
                            border: Border.all(color: AppColors.surfaceBorder),
                          ),
                          child: Row(
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              const Icon(Icons.share_outlined, size: 16, color: AppColors.textPrimary),
                              const SizedBox(width: 6),
                              Text(
                                _currentVideo.sharesCount > 0 ? '${_currentVideo.sharesCount}' : 'Share',
                                style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w600, color: AppColors.textPrimary),
                              ),
                            ],
                          ),
                        ),
                      ),
                      const SizedBox(width: 10),

                      // Save Pill
                      InkWell(
                        onTap: () async {
                          final saved = await _library.toggleSave(_currentVideo);
                          setState(() {
                            _currentVideo = _currentVideo.copyWith(isSaved: saved);
                          });
                          if (context.mounted) {
                            ScaffoldMessenger.of(context).showSnackBar(
                              SnackBar(
                                content: Text(saved ? 'Saved to your Library' : 'Removed from Library'),
                                duration: const Duration(seconds: 1),
                              ),
                            );
                          }
                        },
                        borderRadius: BorderRadius.circular(20),
                        child: Container(
                          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 7),
                          decoration: BoxDecoration(
                            color: AppColors.scaffoldBackground,
                            borderRadius: BorderRadius.circular(20),
                            border: Border.all(color: AppColors.surfaceBorder),
                          ),
                          child: Row(
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              Icon(
                                _currentVideo.isSaved ? Icons.bookmark_rounded : Icons.bookmark_border_rounded,
                                size: 16,
                                color: _currentVideo.isSaved ? AppColors.primary : AppColors.textPrimary,
                              ),
                              const SizedBox(width: 6),
                              const Text('Save', style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600, color: AppColors.textPrimary)),
                            ],
                          ),
                        ),
                      ),
                    ],
                  ),
                  ),

                  const SizedBox(height: 16),
                  const Divider(),
                  const SizedBox(height: 12),

                  // Creator Channel Header
                  Row(
                    children: [
                      UserAvatar(
                        imageUrl: _currentVideo.creatorAvatar,
                        name: _currentVideo.creatorName,
                        radius: 20,
                      ),
                      const SizedBox(width: 12),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Row(
                              children: [
                                Text(
                                  _currentVideo.creatorName,
                                  style: const TextStyle(fontSize: 14, fontWeight: FontWeight.w700, color: AppColors.textPrimary),
                                ),
                                const SizedBox(width: 6),
                                Container(
                                  padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1.5),
                                  decoration: BoxDecoration(
                                    color: AppColors.secondaryBadge,
                                    borderRadius: BorderRadius.circular(4),
                                  ),
                                  child: Text(
                                    _currentVideo.creatorTier.toUpperCase(),
                                    style: const TextStyle(fontSize: 9, fontWeight: FontWeight.w700, color: AppColors.primary),
                                  ),
                                ),
                              ],
                            ),
                            const SizedBox(width: 2),
                            Text(
                              '@${_currentVideo.creatorHandle} • Verified Creator',
                              style: const TextStyle(fontSize: 11, color: AppColors.textSecondary),
                            ),
                          ],
                        ),
                      ),
                      ElevatedButton(
                        onPressed: _handleSubscribe,
                        style: ElevatedButton.styleFrom(
                          backgroundColor: _currentVideo.isSubscribed ? AppColors.scaffoldBackground : AppColors.primary,
                          foregroundColor: _currentVideo.isSubscribed ? AppColors.textPrimary : Colors.white,
                          elevation: 0,
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(20),
                            side: _currentVideo.isSubscribed ? const BorderSide(color: AppColors.surfaceBorder) : BorderSide.none,
                          ),
                          padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
                        ),
                        child: Text(
                          _currentVideo.isSubscribed ? 'Subscribed' : 'Subscribe',
                          style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w700),
                        ),
                      ),
                    ],
                  ),

                  if (_currentVideo.description.isNotEmpty) ...[
                    const SizedBox(height: 12),
                    GestureDetector(
                      onTap: () => setState(() => _isExpandedDescription = !_isExpandedDescription),
                      child: Container(
                        padding: const EdgeInsets.all(10),
                        decoration: BoxDecoration(
                          color: AppColors.scaffoldBackground,
                          borderRadius: BorderRadius.circular(10),
                        ),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(
                              _currentVideo.description,
                              maxLines: _isExpandedDescription ? null : 2,
                              overflow: _isExpandedDescription ? TextOverflow.visible : TextOverflow.ellipsis,
                              style: const TextStyle(fontSize: 12, color: AppColors.textPrimary, height: 1.4),
                            ),
                            const SizedBox(height: 4),
                            Text(
                              _isExpandedDescription ? 'Show less' : '...more',
                              style: const TextStyle(fontSize: 11, fontWeight: FontWeight.w600, color: AppColors.primary),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ],
                ],
              ),
            ),
          ),

          const SliverToBoxAdapter(
            child: SizedBox(height: 12),
          ),

          // 3. Comments Preview Box
          SliverToBoxAdapter(
            child: Container(
              color: AppColors.surface,
              padding: const EdgeInsets.all(16),
              child: InkWell(
                onTap: () => CommentsSheet.show(
                  context,
                  _currentVideo.id,
                  onCommentPosted: () {
                    if (mounted) {
                      setState(() {
                        _currentVideo = _currentVideo.copyWith(
                          commentsCount: _currentVideo.commentsCount + 1,
                        );
                      });
                    }
                  },
                ),
                borderRadius: BorderRadius.circular(10),
                child: Container(
                  padding: const EdgeInsets.all(12),
                  decoration: BoxDecoration(
                    color: AppColors.scaffoldBackground,
                    borderRadius: BorderRadius.circular(10),
                    border: Border.all(color: AppColors.surfaceBorder),
                  ),
                  child: Row(
                    mainAxisAlignment: MainAxisAlignment.spaceBetween,
                    children: [
                      Row(
                        children: [
                          const Icon(Icons.comment_outlined, size: 18, color: AppColors.primary),
                          const SizedBox(width: 8),
                          Text(
                            'Comments (${_currentVideo.commentsCount})',
                            style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w600, color: AppColors.textPrimary),
                          ),
                        ],
                      ),
                      const Icon(Icons.arrow_forward_ios_rounded, size: 14, color: AppColors.textSecondary),
                    ],
                  ),
                ),
              ),
            ),
          ),

          const SliverToBoxAdapter(
            child: Padding(
              padding: EdgeInsets.fromLTRB(16, 20, 16, 8),
              child: Text(
                'Up Next & Recommendations',
                style: TextStyle(fontSize: 15, fontWeight: FontWeight.w700, color: AppColors.textPrimary),
              ),
            ),
          ),

          // 4. Up Next Recommended Videos
          if (_isLoadingRelated)
            const SliverToBoxAdapter(
              child: Padding(
                padding: EdgeInsets.all(32),
                child: Center(child: CircularProgressIndicator(color: AppColors.primary, strokeWidth: 2)),
              ),
            )
          else
            SliverList(
              delegate: SliverChildBuilderDelegate(
                (context, index) {
                  final related = _relatedVideos[index];
                  return Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 6),
                    child: InkWell(
                      onTap: () {
                        Navigator.pushReplacement(
                          context,
                          MaterialPageRoute(
                            builder: (ctx) => VideoDetailScreen(video: related),
                          ),
                        );
                      },
                      borderRadius: BorderRadius.circular(10),
                      child: Row(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          ClipRRect(
                            borderRadius: BorderRadius.circular(8),
                            child: SizedBox(
                              width: 120,
                              height: 68,
                              child: Stack(
                                fit: StackFit.expand,
                                children: [
                                  Image.network(related.thumbnailUrl, fit: BoxFit.cover),
                                  Positioned(
                                    bottom: 4,
                                    right: 4,
                                    child: Container(
                                      padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 1.5),
                                      decoration: BoxDecoration(
                                        color: Colors.black87,
                                        borderRadius: BorderRadius.circular(3),
                                      ),
                                      child: Text(
                                        related.durationFormatted,
                                        style: const TextStyle(color: Colors.white, fontSize: 9, fontWeight: FontWeight.w600),
                                      ),
                                    ),
                                  ),
                                ],
                              ),
                            ),
                          ),
                          const SizedBox(width: 10),
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text(
                                  related.title,
                                  maxLines: 2,
                                  overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w600, color: AppColors.textPrimary),
                                ),
                                const SizedBox(height: 3),
                                Text(
                                  related.creatorName,
                                  style: const TextStyle(fontSize: 11, color: AppColors.textSecondary),
                                ),
                                Text(
                                  '${related.viewsCount} views',
                                  style: const TextStyle(fontSize: 11, color: AppColors.textMuted),
                                ),
                              ],
                            ),
                          ),
                        ],
                      ),
                    ),
                  );
                },
                childCount: _relatedVideos.length,
              ),
            ),

          const SliverToBoxAdapter(
            child: SizedBox(height: 30),
          ),
        ],
      ),
    );
  }
}

