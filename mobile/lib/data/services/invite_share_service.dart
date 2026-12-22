import 'dart:io';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:path_provider/path_provider.dart';
import 'package:share_plus/share_plus.dart';

/// Service for sharing app invites and creator videos with the Play Store link
/// and bundled invite banner image.
class InviteShareService {
  static const String packageName = 'com.armss.creator_monetization_app';
  static const String playStoreUrl =
      'https://play.google.com/store/apps/details?id=$packageName';
  static const String inviteBannerAsset = 'assets/images/invite_banner.png';

  static const String appDescription =
      'Watch original, human-made videos & vertical shorts, upload your own content, '
      'and earn creator royalties on Aura Entertainment.';

  static String buildInviteText() {
    return '✨ Join Aura Entertainment!\n\n'
        '$appDescription\n\n'
        '📲 Download on Google Play:\n$playStoreUrl';
  }

  static String buildVideoShareText(String title, {String? creatorName}) {
    final byCreator = (creatorName != null && creatorName.trim().isNotEmpty)
        ? ' by ${creatorName.trim()}'
        : '';
    return '🎬 Watch "$title"$byCreator on Aura Entertainment!\n\n'
        '$appDescription\n\n'
        '📲 Watch on Google Play:\n$playStoreUrl';
  }

  /// Shares the app invite with the bundled banner image, description, and Play Store link.
  static Future<void> shareAppInvite() async {
    await _shareWithBanner(
      text: buildInviteText(),
      subject: 'Join me on Aura Entertainment',
    );
  }

  /// Shares a specific video or short with the Play Store link and app banner.
  static Future<void> shareVideo(String title, {String? creatorName}) async {
    await _shareWithBanner(
      text: buildVideoShareText(title, creatorName: creatorName),
      subject: 'Watch $title on Aura Entertainment',
    );
  }

  static Future<void> _shareWithBanner({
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

