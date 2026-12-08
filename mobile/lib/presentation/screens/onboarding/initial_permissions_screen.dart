import 'dart:io' show Platform;
import 'package:flutter/material.dart';
import 'package:permission_handler/permission_handler.dart';
import 'package:shared_preferences/shared_preferences.dart';
import '../../../core/theme/app_colors.dart';
import '../legal/legal_screen.dart';
import '../main_shell.dart';

class InitialPermissionsScreen extends StatefulWidget {
  final bool isModalMode;

  const InitialPermissionsScreen({
    super.key,
    this.isModalMode = false,
  });

  static const String prefCompletedKey = 'aura_initial_permissions_completed_v1';

  static Future<bool> isCompleted() async {
    try {
      final prefs = await SharedPreferences.getInstance();
      return prefs.getBool(prefCompletedKey) ?? false;
    } catch (_) {
      return false;
    }
  }

  static Future<void> markCompleted() async {
    try {
      final prefs = await SharedPreferences.getInstance();
      await prefs.setBool(prefCompletedKey, true);
    } catch (_) {}
  }

  @override
  State<InitialPermissionsScreen> createState() => _InitialPermissionsScreenState();
}

class _InitialPermissionsScreenState extends State<InitialPermissionsScreen> {
  bool _notifGranted = false;
  bool _mediaGranted = false;
  bool _isRequesting = false;

  @override
  void initState() {
    super.initState();
    _refreshStatuses();
  }

  Future<void> _refreshStatuses() async {
    try {
      final notif = await Permission.notification.status;
      bool mediaOk = false;
      if (Platform.isAndroid) {
        final photos = await Permission.photos.status;
        final videos = await Permission.videos.status;
        final storage = await Permission.storage.status;
        mediaOk = photos.isGranted || videos.isGranted || storage.isGranted;
      } else {
        final photos = await Permission.photos.status;
        mediaOk = photos.isGranted;
      }
      if (mounted) {
        setState(() {
          _notifGranted = notif.isGranted;
          _mediaGranted = mediaOk;
        });
      }
    } catch (_) {}
  }

  Future<void> _requestAllAndContinue() async {
    if (_isRequesting) return;
    setState(() => _isRequesting = true);

    try {
      if (Platform.isAndroid || Platform.isIOS) {
        await Permission.notification.request();
        if (Platform.isAndroid) {
          await [
            Permission.photos,
            Permission.videos,
            Permission.storage,
          ].request();
        } else {
          await Permission.photos.request();
        }
      }
    } catch (_) {}

    await _refreshStatuses();
    await InitialPermissionsScreen.markCompleted();

    if (!mounted) return;
    setState(() => _isRequesting = false);
    _finishNavigation();
  }

  Future<void> _continueWithoutOptional() async {
    await InitialPermissionsScreen.markCompleted();
    if (!mounted) return;
    _finishNavigation();
  }

  void _finishNavigation() {
    if (widget.isModalMode) {
      Navigator.of(context).pop();
    } else {
      Navigator.of(context).pushReplacement(
        MaterialPageRoute(builder: (_) => const MainShellScreen()),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: AppColors.scaffoldBackground,
      appBar: widget.isModalMode
          ? AppBar(
              title: const Text('App Permissions'),
              backgroundColor: AppColors.surface,
              elevation: 0,
            )
          : null,
      body: SafeArea(
        child: SingleChildScrollView(
          padding: const EdgeInsets.symmetric(horizontal: 22, vertical: 24),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              if (!widget.isModalMode) ...[
                const SizedBox(height: 12),
                Center(
                  child: ClipRRect(
                    borderRadius: BorderRadius.circular(18),
                    child: Image.asset(
                      'assets/images/aura_mobile_app_icon_dark_squircle.png',
                      width: 68,
                      height: 68,
                      fit: BoxFit.cover,
                    ),
                  ),
                ),
                const SizedBox(height: 16),
              ],
              const Text(
                'Welcome to Aura Entertainment',
                textAlign: TextAlign.center,
                style: TextStyle(
                  fontSize: 22,
                  fontWeight: FontWeight.w800,
                  letterSpacing: -0.5,
                  color: AppColors.textPrimary,
                ),
              ),
              const SizedBox(height: 8),
              const Text(
                'Before you start watching or uploading creator videos, please review the optional device permissions Aura uses to deliver notifications and media uploads.',
                textAlign: TextAlign.center,
                style: TextStyle(
                  fontSize: 13.5,
                  color: AppColors.textSecondary,
                  height: 1.45,
                ),
              ),
              const SizedBox(height: 24),

              // Permission Card 1: Notifications
              _buildPermissionCard(
                icon: Icons.notifications_active_outlined,
                iconColor: AppColors.primary,
                title: 'Push Notifications',
                badgeText: _notifGranted ? 'Granted' : 'Optional',
                isGranted: _notifGranted,
                description:
                    'Used to alert you when your uploaded videos are approved, when bank KYC is verified, and when creator milestone payouts are settled.',
              ),
              const SizedBox(height: 14),

              // Permission Card 2: Photos & Videos
              _buildPermissionCard(
                icon: Icons.perm_media_outlined,
                iconColor: AppColors.emerald,
                title: 'Photos, Videos & Media Access',
                badgeText: _mediaGranted ? 'Granted' : 'For Uploads',
                isGranted: _mediaGranted,
                description:
                    'Used only when you choose to upload a video, thumbnail image, or channel logo from your device gallery to Creator Studio.',
              ),
              const SizedBox(height: 18),

              // Privacy Disclosure Notice
              Container(
                padding: const EdgeInsets.all(14),
                decoration: BoxDecoration(
                  color: AppColors.secondaryBadge,
                  borderRadius: BorderRadius.circular(14),
                  border: Border.all(color: AppColors.primary.withValues(alpha: 0.2)),
                ),
                child: const Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Icon(Icons.verified_user_outlined, color: AppColors.primary, size: 18),
                    SizedBox(width: 10),
                    Expanded(
                      child: Text(
                        'Your privacy stays in your control. You can browse and watch videos without granting optional permissions, or change them anytime in Settings.',
                        style: TextStyle(
                          fontSize: 12,
                          color: AppColors.primaryDark,
                          height: 1.4,
                        ),
                      ),
                    ),
                  ],
                ),
              ),
              const SizedBox(height: 24),

              // Primary CTA
              FilledButton(
                onPressed: _isRequesting ? null : _requestAllAndContinue,
                style: FilledButton.styleFrom(
                  backgroundColor: AppColors.primary,
                  foregroundColor: Colors.white,
                  minimumSize: const Size.fromHeight(50),
                  shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(14)),
                ),
                child: _isRequesting
                    ? const SizedBox(
                        width: 20,
                        height: 20,
                        child: CircularProgressIndicator(color: Colors.white, strokeWidth: 2),
                      )
                    : Text(
                        widget.isModalMode ? 'Grant / Update Permissions' : 'Allow Permissions & Continue',
                        style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w700),
                      ),
              ),
              const SizedBox(height: 10),

              if (widget.isModalMode)
                OutlinedButton.icon(
                  onPressed: () => openAppSettings(),
                  icon: const Icon(Icons.settings_outlined, size: 18),
                  label: const Text('Open Android App Settings'),
                  style: OutlinedButton.styleFrom(
                    minimumSize: const Size.fromHeight(46),
                    shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(14)),
                  ),
                )
              else
                TextButton(
                  onPressed: _isRequesting ? null : _continueWithoutOptional,
                  style: TextButton.styleFrom(
                    minimumSize: const Size.fromHeight(44),
                  ),
                  child: const Text(
                    'Continue Without Optional Permissions',
                    style: TextStyle(
                      fontSize: 13.5,
                      fontWeight: FontWeight.w600,
                      color: AppColors.textSecondary,
                    ),
                  ),
                ),

              const SizedBox(height: 14),
              Wrap(
                alignment: WrapAlignment.center,
                children: [
                  const Text(
                    'Review our ',
                    style: TextStyle(fontSize: 11.5, color: AppColors.textSecondary),
                  ),
                  GestureDetector(
                    onTap: () => LegalScreen.show(context, initialTabIndex: 1),
                    child: const Text(
                      'Privacy Policy',
                      style: TextStyle(
                        fontSize: 11.5,
                        color: AppColors.primary,
                        fontWeight: FontWeight.w600,
                        decoration: TextDecoration.underline,
                      ),
                    ),
                  ),
                  const Text(
                    ' and ',
                    style: TextStyle(fontSize: 11.5, color: AppColors.textSecondary),
                  ),
                  GestureDetector(
                    onTap: () => LegalScreen.show(context, initialTabIndex: 0),
                    child: const Text(
                      'Terms of Service',
                      style: TextStyle(
                        fontSize: 11.5,
                        color: AppColors.primary,
                        fontWeight: FontWeight.w600,
                        decoration: TextDecoration.underline,
                      ),
                    ),
                  ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildPermissionCard({
    required IconData icon,
    required Color iconColor,
    required String title,
    required String badgeText,
    required bool isGranted,
    required String description,
  }) {
    return Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: AppColors.surface,
        borderRadius: BorderRadius.circular(18),
        border: Border.all(
          color: isGranted ? AppColors.emerald.withValues(alpha: 0.4) : AppColors.surfaceBorder,
        ),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Container(
            width: 44,
            height: 44,
            decoration: BoxDecoration(
              color: iconColor.withValues(alpha: 0.12),
              borderRadius: BorderRadius.circular(12),
            ),
            child: Icon(icon, color: iconColor, size: 22),
          ),
          const SizedBox(width: 14),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Expanded(
                      child: Text(
                        title,
                        style: const TextStyle(
                          fontSize: 14.5,
                          fontWeight: FontWeight.w700,
                          color: AppColors.textPrimary,
                        ),
                      ),
                    ),
                    Container(
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
                      decoration: BoxDecoration(
                        color: isGranted ? AppColors.emeraldLight : AppColors.scaffoldBackground,
                        borderRadius: BorderRadius.circular(20),
                        border: Border.all(
                          color: isGranted ? AppColors.emerald.withValues(alpha: 0.3) : AppColors.surfaceBorder,
                        ),
                      ),
                      child: Text(
                        badgeText,
                        style: TextStyle(
                          fontSize: 10.5,
                          fontWeight: FontWeight.w700,
                          color: isGranted ? AppColors.emerald : AppColors.textSecondary,
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 6),
                Text(
                  description,
                  style: const TextStyle(
                    fontSize: 12.5,
                    color: AppColors.textSecondary,
                    height: 1.4,
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}
