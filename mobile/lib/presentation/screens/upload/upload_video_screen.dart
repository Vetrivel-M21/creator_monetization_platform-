import 'dart:io';
import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';
import 'package:video_player/video_player.dart';
import '../../../core/theme/app_colors.dart';
import '../../../data/models/category_model.dart';
import '../../../data/services/api_service.dart';
import '../../../data/services/auth_service.dart';
import '../../widgets/auth_required_dialog.dart';

class UploadVideoScreen extends StatefulWidget {
  final String initialFormat;

  const UploadVideoScreen({super.key, this.initialFormat = 'landscape'});

  @override
  State<UploadVideoScreen> createState() => _UploadVideoScreenState();
}

class _UploadVideoScreenState extends State<UploadVideoScreen> {
  final ApiService _api = ApiService();

  final _titleController = TextEditingController();
  final _descriptionController = TextEditingController();

  String? _videoPath;
  String? _videoFileName;
  int _videoSizeBytes = 0;

  VideoPlayerController? _previewController;
  bool _isProbing = false;
  Duration? _detectedDuration;
  Size? _detectedSize;

  String? _thumbnailPath;
  String? _thumbnailFileName;

  late String _selectedFormat; // 'landscape' or 'short'
  bool _formatOverridden = false;

  List<CategoryModel> _categories = [];
  CategoryModel? _selectedCategory;

  bool _isUploading = false;
  double _uploadProgress = 0.0;
  int _sentBytes = 0;
  int _totalBytes = 0;
  String? _errorMessage;

  @override
  void initState() {
    super.initState();
    _selectedFormat = widget.initialFormat;
    _loadCategories();
  }

  @override
  void dispose() {
    _previewController?.dispose();
    _titleController.dispose();
    _descriptionController.dispose();
    super.dispose();
  }

  Future<void> _loadCategories() async {
    final list = await _api.fetchCategories();
    if (mounted) {
      setState(() {
        _categories = list.where((c) => c.slug != 'all').toList();
        if (_categories.isNotEmpty) {
          _selectedCategory = _categories.first;
        }
      });
    }
  }

  String _formatBytes(int bytes) {
    if (bytes <= 0) return '0 MB';
    final mb = bytes / (1024 * 1024);
    if (mb >= 1024) return '${(mb / 1024).toStringAsFixed(2)} GB';
    return '${mb.toStringAsFixed(1)} MB';
  }

  String _formatDuration(Duration d) {
    final totalSecs = d.inSeconds;
    final hrs = totalSecs ~/ 3600;
    final mins = (totalSecs % 3600) ~/ 60;
    final secs = totalSecs % 60;
    if (hrs > 0) {
      return '$hrs:${mins.toString().padLeft(2, '0')}:${secs.toString().padLeft(2, '0')}';
    }
    return '$mins:${secs.toString().padLeft(2, '0')}';
  }

  String _bucketLabelForDuration(Duration d) {
    final mins = d.inSeconds / 60.0;
    if (mins >= 30) return '30+ Min';
    if (mins >= 20) return '20–29 Min';
    if (mins >= 10) return '10–19 Min';
    if (mins >= 5) return '5–9 Min';
    return '2–4 Min';
  }

  Future<void> _probeLocalVideo(String path, String name) async {
    setState(() {
      _isProbing = true;
      _detectedDuration = null;
      _detectedSize = null;
    });

    final oldController = _previewController;
    _previewController = null;
    await oldController?.dispose();

    final controller = VideoPlayerController.file(File(path));
    try {
      await controller.initialize();
      if (!mounted) {
        await controller.dispose();
        return;
      }
      final dur = controller.value.duration;
      final size = controller.value.size;
      final inferredFormat =
          size.width > 0 && size.height > size.width ? 'short' : 'landscape';

      setState(() {
        _previewController = controller;
        _detectedDuration = dur;
        _detectedSize = size;
        _selectedFormat = inferredFormat;
        _formatOverridden = false;
        _isProbing = false;
      });
    } catch (_) {
      await controller.dispose();
      if (mounted) {
        setState(() => _isProbing = false);
      }
    }

    if (_titleController.text.trim().isEmpty) {
      final clean = name
          .replaceAll(RegExp(r'\.[^/.]+$'), '')
          .replaceAll(RegExp(r'[_-]+'), ' ')
          .trim();
      if (clean.length >= 3) {
        _titleController.text = clean.length > 120 ? clean.substring(0, 120) : clean;
      }
    }
  }

  Future<void> _pickVideo() async {
    try {
      final picked = await ImagePicker().pickVideo(source: ImageSource.gallery);
      if (picked != null && picked.path.isNotEmpty) {
        final size = await picked.length();
        if (size > 1024 * 1024 * 1024) {
          setState(() => _errorMessage = 'File exceeds 1 GB limit. Please compress and retry.');
          return;
        }
        setState(() {
          _videoPath = picked.path;
          _videoFileName = picked.name;
          _videoSizeBytes = size;
          _errorMessage = null;
        });
        await _probeLocalVideo(picked.path, picked.name);
      }
    } catch (e) {
      setState(() => _errorMessage = 'Could not open system video picker: $e');
    }
  }

  Future<void> _pickThumbnail() async {
    try {
      final picked = await ImagePicker().pickImage(source: ImageSource.gallery);
      if (picked != null && picked.path.isNotEmpty) {
        setState(() {
          _thumbnailPath = picked.path;
          _thumbnailFileName = picked.name;
        });
      }
    } catch (e) {
      setState(() => _errorMessage = 'Could not open system photo picker: $e');
    }
  }

  Future<void> _handleUpload() async {
    final auth = AuthService.instance;
    if (auth.isGuest) {
      final loggedIn = await AuthRequiredDialog.show(
        context,
        actionName: 'upload videos to Creator Studio',
      );
      if (!loggedIn) return;
    }

    if (_videoPath == null) {
      setState(() => _errorMessage = 'Please select a video file to upload.');
      return;
    }

    final title = _titleController.text.trim();
    if (title.length < 3 || title.length > 120) {
      setState(() => _errorMessage = 'Title must be between 3 and 120 characters.');
      return;
    }

    setState(() {
      _isUploading = true;
      _uploadProgress = 0.0;
      _sentBytes = 0;
      _totalBytes = _videoSizeBytes;
      _errorMessage = null;
    });

    final success = await _api.uploadVideo(
      filePath: _videoPath!,
      thumbnailPath: _thumbnailPath,
      title: title,
      description: _descriptionController.text.trim(),
      category: _selectedCategory?.slug ?? 'promotion',
      videoType: _formatOverridden ? _selectedFormat : null,
      token: auth.token,
      onProgress: (p) {
        if (mounted) setState(() => _uploadProgress = p);
      },
      onBytesProgress: (sent, total) {
        if (mounted) {
          setState(() {
            _sentBytes = sent;
            _totalBytes = total;
          });
        }
      },
    );

    if (mounted) {
      setState(() => _isUploading = false);
      if (success) {
        showDialog(
          context: context,
          barrierDismissible: false,
          builder: (ctx) => AlertDialog(
            shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(16)),
            title: const Row(
              children: [
                Icon(Icons.check_circle_rounded, color: AppColors.emerald, size: 26),
                SizedBox(width: 10),
                Text('Upload Complete', style: TextStyle(fontSize: 17, fontWeight: FontWeight.w700)),
              ],
            ),
            content: const Text(
              'Your video was submitted for review. Its exact duration and format are verified automatically on our server.',
              style: TextStyle(fontSize: 13, color: AppColors.textSecondary, height: 1.4),
            ),
            actions: [
              ElevatedButton(
                onPressed: () {
                  Navigator.pop(ctx);
                  Navigator.pop(context);
                },
                style: ElevatedButton.styleFrom(backgroundColor: AppColors.primary),
                child: const Text('Done', style: TextStyle(color: Colors.white)),
              ),
            ],
          ),
        );
      } else {
        setState(() => _errorMessage = 'Upload failed. Please check your connection and try again.');
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final isShort = _selectedFormat == 'short';
    final percent = (_uploadProgress * 100).round().clamp(0, 100);

    return Scaffold(
      backgroundColor: AppColors.scaffoldBackground,
      appBar: AppBar(
        title: const Text('Upload Video', style: TextStyle(fontWeight: FontWeight.w700)),
      ),
      body: SingleChildScrollView(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            if (_errorMessage != null) ...[
              Container(
                padding: const EdgeInsets.all(12),
                decoration: BoxDecoration(
                  color: AppColors.roseLight,
                  borderRadius: BorderRadius.circular(12),
                  border: Border.all(color: AppColors.rose.withValues(alpha: 0.3)),
                ),
                child: Row(
                  children: [
                    const Icon(Icons.error_outline_rounded, color: AppColors.rose, size: 20),
                    const SizedBox(width: 10),
                    Expanded(
                      child: Text(_errorMessage!, style: const TextStyle(color: AppColors.rose, fontSize: 13)),
                    ),
                  ],
                ),
              ),
              const SizedBox(height: 16),
            ],

            // 1. Pick-First Video Selector / Preview Card
            if (_videoPath == null)
              InkWell(
                onTap: _isUploading ? null : _pickVideo,
                borderRadius: BorderRadius.circular(16),
                child: Container(
                  padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 34),
                  decoration: BoxDecoration(
                    color: AppColors.surface,
                    borderRadius: BorderRadius.circular(16),
                    border: Border.all(color: AppColors.primary.withValues(alpha: 0.4), width: 1.5),
                  ),
                  child: Column(
                    children: [
                      Container(
                        padding: const EdgeInsets.all(14),
                        decoration: BoxDecoration(
                          color: AppColors.primary.withValues(alpha: 0.1),
                          shape: BoxShape.circle,
                        ),
                        child: const Icon(Icons.video_call_rounded, color: AppColors.primary, size: 32),
                      ),
                      const SizedBox(height: 12),
                      const Text(
                        'Select Video to Upload',
                        style: TextStyle(fontSize: 15, fontWeight: FontWeight.w700, color: AppColors.textPrimary),
                      ),
                      const SizedBox(height: 4),
                      const Text(
                        'MP4 or MOV · up to 1 GB · length auto-detected',
                        textAlign: TextAlign.center,
                        style: TextStyle(fontSize: 12, color: AppColors.textSecondary),
                      ),
                    ],
                  ),
                ),
              )
            else
              Container(
                decoration: BoxDecoration(
                  color: AppColors.surface,
                  borderRadius: BorderRadius.circular(16),
                  border: Border.all(color: AppColors.surfaceBorder),
                ),
                clipBehavior: Clip.antiAlias,
                child: Column(
                  children: [
                    if (_previewController != null && _previewController!.value.isInitialized)
                      Container(
                        color: Colors.black,
                        width: double.infinity,
                        height: isShort ? 220 : 185,
                        alignment: Alignment.center,
                        child: AspectRatio(
                          aspectRatio: _previewController!.value.aspectRatio > 0
                              ? _previewController!.value.aspectRatio
                              : (isShort ? 9 / 16 : 16 / 9),
                          child: VideoPlayer(_previewController!),
                        ),
                      ),
                    Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
                      child: Row(
                        children: [
                          const Icon(Icons.check_circle_rounded, color: AppColors.emerald, size: 20),
                          const SizedBox(width: 10),
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text(
                                  _videoFileName ?? 'Selected video',
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w700, color: AppColors.textPrimary),
                                ),
                                Text(
                                  _formatBytes(_videoSizeBytes),
                                  style: const TextStyle(fontSize: 11, color: AppColors.textSecondary),
                                ),
                              ],
                            ),
                          ),
                          TextButton(
                            onPressed: _isUploading ? null : _pickVideo,
                            child: const Text('Replace', style: TextStyle(fontSize: 12, fontWeight: FontWeight.w700)),
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
              ),

            const SizedBox(height: 14),

            // 2. Auto-Detected Details Card
            if (_videoPath != null) ...[
              Container(
                padding: const EdgeInsets.all(14),
                decoration: BoxDecoration(
                  color: AppColors.surface,
                  borderRadius: BorderRadius.circular(14),
                  border: Border.all(color: AppColors.surfaceBorder),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      mainAxisAlignment: MainAxisAlignment.spaceBetween,
                      children: [
                        const Row(
                          children: [
                            Icon(Icons.auto_awesome_rounded, size: 15, color: AppColors.primary),
                            SizedBox(width: 6),
                            Text(
                              'Auto-Detected Details',
                              style: TextStyle(fontSize: 12, fontWeight: FontWeight.w700, color: AppColors.textPrimary),
                            ),
                          ],
                        ),
                        if (_isProbing)
                          const SizedBox(
                            width: 14,
                            height: 14,
                            child: CircularProgressIndicator(strokeWidth: 2, color: AppColors.primary),
                          ),
                      ],
                    ),
                    const SizedBox(height: 10),
                    if (_detectedDuration != null && _detectedDuration!.inSeconds > 0) ...[
                      Row(
                        children: [
                          Expanded(
                            child: _infoChip(
                              Icons.schedule_rounded,
                              'Duration',
                              _formatDuration(_detectedDuration!),
                            ),
                          ),
                          const SizedBox(width: 8),
                          Expanded(
                            child: _infoChip(
                              isShort ? Icons.stay_current_portrait_rounded : Icons.crop_16_9_rounded,
                              'Format',
                              isShort ? '9:16 Short' : '16:9 Wide',
                            ),
                          ),
                        ],
                      ),
                      const SizedBox(height: 8),
                      Container(
                        width: double.infinity,
                        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
                        decoration: BoxDecoration(
                          color: AppColors.primary.withValues(alpha: 0.08),
                          borderRadius: BorderRadius.circular(10),
                        ),
                        child: Text(
                          'Counts in ${_bucketLabelForDuration(_detectedDuration!)} quota bucket'
                          '${_detectedDuration!.inSeconds < 120 ? ' (under 2 min)' : ''}'
                          ' · verified on server after upload',
                          style: const TextStyle(fontSize: 11, fontWeight: FontWeight.w600, color: AppColors.primary),
                        ),
                      ),
                      const SizedBox(height: 6),
                      Row(
                        mainAxisAlignment: MainAxisAlignment.spaceBetween,
                        children: [
                          Text(
                            _detectedSize != null && _detectedSize!.width > 0
                                ? '${_detectedSize!.width.round()}×${_detectedSize!.height.round()}'
                                : 'Server verifies dimensions',
                            style: const TextStyle(fontSize: 11, color: AppColors.textSecondary),
                          ),
                          InkWell(
                            onTap: _isUploading
                                ? null
                                : () {
                                    setState(() {
                                      _selectedFormat = isShort ? 'landscape' : 'short';
                                      _formatOverridden = true;
                                    });
                                  },
                            child: Text(
                              'Switch to ${isShort ? 'Landscape' : 'Short'}',
                              style: const TextStyle(fontSize: 11, fontWeight: FontWeight.w700, color: AppColors.primary),
                            ),
                          ),
                        ],
                      ),
                    ] else
                      const Text(
                        'Exact duration and format will be verified automatically on our server after upload.',
                        style: TextStyle(fontSize: 12, color: AppColors.textSecondary),
                      ),
                  ],
                ),
              ),
              const SizedBox(height: 18),
            ],

            // 3. Title & Description
            const Text(
              'Video Details',
              style: TextStyle(fontSize: 13, fontWeight: FontWeight.w700, color: AppColors.textPrimary),
            ),
            const SizedBox(height: 8),
            TextField(
              controller: _titleController,
              maxLength: 120,
              enabled: !_isUploading,
              onChanged: (_) => setState(() {}),
              decoration: InputDecoration(
                hintText: 'Title (3–120 characters)',
                filled: true,
                fillColor: AppColors.surface,
                border: OutlineInputBorder(
                  borderRadius: BorderRadius.circular(12),
                  borderSide: const BorderSide(color: AppColors.surfaceBorder),
                ),
                enabledBorder: OutlineInputBorder(
                  borderRadius: BorderRadius.circular(12),
                  borderSide: const BorderSide(color: AppColors.surfaceBorder),
                ),
              ),
            ),
            const SizedBox(height: 8),
            TextField(
              controller: _descriptionController,
              maxLines: 3,
              enabled: !_isUploading,
              decoration: InputDecoration(
                hintText: 'Tell viewers about your video...',
                filled: true,
                fillColor: AppColors.surface,
                border: OutlineInputBorder(
                  borderRadius: BorderRadius.circular(12),
                  borderSide: const BorderSide(color: AppColors.surfaceBorder),
                ),
                enabledBorder: OutlineInputBorder(
                  borderRadius: BorderRadius.circular(12),
                  borderSide: const BorderSide(color: AppColors.surfaceBorder),
                ),
              ),
            ),
            const SizedBox(height: 14),

            // 4. Category
            const Text(
              'Category',
              style: TextStyle(fontSize: 13, fontWeight: FontWeight.w700, color: AppColors.textPrimary),
            ),
            const SizedBox(height: 8),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 14),
              decoration: BoxDecoration(
                color: AppColors.surface,
                borderRadius: BorderRadius.circular(12),
                border: Border.all(color: AppColors.surfaceBorder),
              ),
              child: DropdownButtonHideUnderline(
                child: DropdownButton<CategoryModel>(
                  value: _selectedCategory,
                  isExpanded: true,
                  hint: const Text('Select Category'),
                  items: _categories.map((c) {
                    return DropdownMenuItem(
                      value: c,
                      child: Text(c.name, style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w500)),
                    );
                  }).toList(),
                  onChanged: _isUploading ? null : (cat) => setState(() => _selectedCategory = cat),
                ),
              ),
            ),
            const SizedBox(height: 16),

            // 5. Optional Custom Thumbnail
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                const Text(
                  'Custom Thumbnail (Optional)',
                  style: TextStyle(fontSize: 13, fontWeight: FontWeight.w700, color: AppColors.textPrimary),
                ),
                if (_thumbnailPath != null)
                  TextButton(
                    onPressed: _isUploading
                        ? null
                        : () => setState(() {
                              _thumbnailPath = null;
                              _thumbnailFileName = null;
                            }),
                    child: const Text('Clear', style: TextStyle(fontSize: 12)),
                  ),
              ],
            ),
            const SizedBox(height: 6),
            InkWell(
              onTap: _isUploading ? null : _pickThumbnail,
              borderRadius: BorderRadius.circular(12),
              child: Container(
                padding: const EdgeInsets.all(12),
                decoration: BoxDecoration(
                  color: AppColors.surface,
                  borderRadius: BorderRadius.circular(12),
                  border: Border.all(color: AppColors.surfaceBorder),
                ),
                child: Row(
                  children: [
                    if (_thumbnailPath != null)
                      ClipRRect(
                        borderRadius: BorderRadius.circular(8),
                        child: Image.file(
                          File(_thumbnailPath!),
                          width: isShort ? 38 : 64,
                          height: isShort ? 60 : 40,
                          fit: BoxFit.cover,
                        ),
                      )
                    else
                      Container(
                        width: 56,
                        height: 40,
                        decoration: BoxDecoration(
                          color: AppColors.scaffoldBackground,
                          borderRadius: BorderRadius.circular(8),
                        ),
                        child: const Icon(Icons.image_outlined, color: AppColors.textSecondary),
                      ),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Text(
                        _thumbnailFileName ?? 'Auto-captures frame or choose JPG/PNG',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(fontSize: 13, color: AppColors.textSecondary),
                      ),
                    ),
                    const Icon(Icons.add_photo_alternate_outlined, size: 20, color: AppColors.textSecondary),
                  ],
                ),
              ),
            ),
            const SizedBox(height: 22),

            // 6. Live Progress & Publish Button
            if (_isUploading) ...[
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Text(
                    percent < 100 ? 'Uploading $percent%' : 'Finalizing on server…',
                    style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w700, color: AppColors.primary),
                  ),
                  Text(
                    _totalBytes > 0 ? '${_formatBytes(_sentBytes)} / ${_formatBytes(_totalBytes)}' : '',
                    style: const TextStyle(fontSize: 11, color: AppColors.textSecondary),
                  ),
                ],
              ),
              const SizedBox(height: 6),
              ClipRRect(
                borderRadius: BorderRadius.circular(99),
                child: LinearProgressIndicator(
                  minHeight: 6,
                  value: _uploadProgress > 0 ? _uploadProgress : null,
                  color: AppColors.primary,
                  backgroundColor: AppColors.surfaceBorder,
                ),
              ),
              const SizedBox(height: 14),
            ],

            SizedBox(
              height: 48,
              child: ElevatedButton.icon(
                onPressed: _isUploading ? null : _handleUpload,
                icon: const Icon(Icons.cloud_upload_rounded, color: Colors.white),
                label: Text(
                  _isUploading ? 'Uploading…' : 'Publish for Review',
                  style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w700, color: Colors.white),
                ),
                style: ElevatedButton.styleFrom(
                  backgroundColor: AppColors.primary,
                  elevation: 0,
                  shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
                ),
              ),
            ),
            const SizedBox(height: 24),
          ],
        ),
      ),
    );
  }

  Widget _infoChip(IconData icon, String label, String value) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
      decoration: BoxDecoration(
        color: AppColors.scaffoldBackground,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: AppColors.surfaceBorder),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(icon, size: 12, color: AppColors.textSecondary),
              const SizedBox(width: 4),
              Text(label, style: const TextStyle(fontSize: 10, color: AppColors.textSecondary)),
            ],
          ),
          const SizedBox(height: 2),
          Text(value, style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w700, color: AppColors.textPrimary)),
        ],
      ),
    );
  }
}
