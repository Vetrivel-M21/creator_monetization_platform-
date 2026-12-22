import 'dart:io';
import 'package:flutter/foundation.dart';
import 'package:in_app_update/in_app_update.dart';

/// Checks Google Play Store for app updates and prompts the user using
/// Play Core In-App Updates (Immediate for high priority, Flexible otherwise).
class PlayUpdateService {
  static bool _checkedThisSession = false;

  static Future<void> checkForUpdate({bool forceCheck = false}) async {
    if (kIsWeb || !Platform.isAndroid) return;
    if (_checkedThisSession && !forceCheck) return;
    _checkedThisSession = true;

    try {
      final info = await InAppUpdate.checkForUpdate();
      if (info.updateAvailability != UpdateAvailability.updateAvailable) {
        return;
      }

      if (info.immediateUpdateAllowed && info.updatePriority >= 4) {
        await InAppUpdate.performImmediateUpdate();
      } else if (info.flexibleUpdateAllowed) {
        final result = await InAppUpdate.startFlexibleUpdate();
        if (result == AppUpdateResult.success) {
          await InAppUpdate.completeFlexibleUpdate();
        }
      } else if (info.immediateUpdateAllowed) {
        await InAppUpdate.performImmediateUpdate();
      }
    } catch (e) {
      // Expected on debug/sideloaded builds not installed from Google Play
      debugPrint('[PlayUpdateService] Update check skipped/failed: $e');
    }
  }
}

