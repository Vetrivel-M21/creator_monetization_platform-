import 'dart:io';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:http/http.dart' as http;
import 'package:path_provider/path_provider.dart';
import 'package:share_plus/share_plus.dart';
import '../../core/constants/api_constants.dart';

/// Service for sharing app invites and creator videos with real canonical
/// video URLs (`/video/{id}`), thumbnails, and Play Store link.
class InviteShareService {
  static const String packageName = 'com.armss.creator_monetization_app';
  static const String playStoreUrl =
      'https://play.google.com/store/apps/details?id=$packageName';
  static const String inviteBannerAsset = 'assets/images/invite_banner.png';

  static const String appDescription =
      'Watch original, human-made videos & vertical shorts, upload your own content, '
      'and earn creator royalties on Aura Entertainment.';

  static String buildVideoUrl(String videoId) {
    final cleanId = Uri.encodeComponent(videoId.trim());
    return '${ApiConstants.serverRoot}/video/$cleanId';
  }

  static String buildInviteText() {
    return 'Join Aura Entertainment!\n\n'
        '$appDescription\n\n'
        'Download on Google Play:\n$playStoreUrl';
  }

  static String buildVideoShareText({
    required String videoId,
    required String title,
    String? creatorName,
  }) {
    final byCreator = (creatorName != null && creatorName.trim().isNotEmpty)
        ? ' by ${creatorName.trim()}'
        : '';
    final videoUrl = buildVideoUrl(videoId);
    return 'Watch "$title"$byCreator on Aura Entertainment!\n\n'
        '$videoUrl\n\n'
        'Get the app: $playStoreUrl';
  }

  /// Shares the app invite with the bundled banner image, description, and Play Store link.
  static Future<void> shareAppInvite() async {
    await _shareWithAssetBanner(
      text: buildInviteText(),
      subject: 'Join me on Aura Entertainment',
    );
  }

  /// Shares a specific video or short with its real canonical web URL and
  /// its own thumbnail when available (never falls back to the generic invite banner).
  static Future<bool> shareVideo({
    required String videoId,
    required String title,
    String? creatorName,
    String? thumbnailUrl,
  }) async {
    final text = buildVideoShareText(
      videoId: videoId,
      title: title,
      creatorName: creatorName,
    );
    final subject = 'Watch $title on Aura Entertainment';

    try {
      final thumb = (thumbnailUrl ?? '').trim();
      if (!kIsWeb && thumb.isNotEmpty) {
        final absThumb = ApiConstants.toAbsoluteUrl(thumb);
        try {
          final res = await http
              .get(Uri.parse(absThumb))
              .timeout(const Duration(seconds: 4));
          final contentType = res.headers['content-type'] ?? 'image/jpeg';
          if (res.statusCode == 200 &&
              res.bodyBytes.isNotEmpty &&
              contentType.startsWith('image/') &&
              !contentType.contains('svg')) {
            final ext = contentType.contains('png')
                ? 'png'
                : (contentType.contains('webp') ? 'webp' : 'jpg');
            final tempDir = await getTemporaryDirectory();
            final safeId = videoId.replaceAll(RegExp(r'[^a-zA-Z0-9_-]'), '_');
            final file = File('${tempDir.path}/aura_share_$safeId.$ext');
            await file.writeAsBytes(res.bodyBytes, flush: true);

            await SharePlus.instance.share(
              ShareParams(
                files: [XFile(file.path, mimeType: contentType)],
                text: text,
                subject: subject,
              ),
            );
            return true;
          }
        } catch (e) {
          debugPrint('[InviteShareService] Thumbnail fetch skipped: $e');
        }
      }

      await SharePlus.instance.share(
        ShareParams(text: text, subject: subject),
      );
      return true;
    } catch (e) {
      debugPrint('[InviteShareService] Video share failed: $e');
      return false;
    }
  }

  static Future<void> _shareWithAssetBanner({
    required String text,
    required String subject,
  }) async {
    try {
      final byteData = await rootBundle.load(inviteBannerAsset);
      final bytes = byteData.buffer.asUint8List();

      if (kIsWeb) {
        await SharePlus.instance.share(
          ShareParams(
            files: [
              XFile.fromData(
                bytes,
                mimeType: 'image/png',
                name: 'aura_entertainment_invite.png',
              ),
            ],
            text: text,
            subject: subject,
          ),
        );
        return;
      }

      final tempDir = await getTemporaryDirectory();
      final file = File('${tempDir.path}/aura_entertainment_invite.png');
      await file.writeAsBytes(bytes, flush: true);

      await SharePlus.instance.share(
        ShareParams(
          files: [XFile(file.path, mimeType: 'image/png')],
          text: text,
          subject: subject,
        ),
      );
    } catch (e) {
      debugPrint('[InviteShareService] Banner load failed, falling back to text: $e');
      await SharePlus.instance.share(
        ShareParams(text: text, subject: subject),
      );
    }
  }
}
