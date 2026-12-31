import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:firebase_core/firebase_core.dart';
import 'package:firebase_messaging/firebase_messaging.dart';
import 'core/services/push_service.dart';
import 'core/theme/app_theme.dart';
import 'data/services/auth_service.dart';
import 'data/services/library_service.dart';
import 'data/services/notification_store.dart';
import 'presentation/screens/main_shell.dart';
import 'presentation/screens/onboarding/initial_permissions_screen.dart';
import 'presentation/screens/video_detail/video_detail_screen.dart';

final GlobalKey<NavigatorState> appNavigatorKey = GlobalKey<NavigatorState>();

String? _extractVideoIdFromUriString(String? rawUrl) {
  if (rawUrl == null || rawUrl.isEmpty) return null;
  final uri = Uri.tryParse(rawUrl);
  if (uri == null) return null;
  final segments = uri.pathSegments;
  if (segments.length >= 2 && segments[0].toLowerCase() == 'video' && segments[1].trim().isNotEmpty) {
    return Uri.decodeComponent(segments[1].trim());
  }
  final qv = uri.queryParameters['v'] ?? uri.queryParameters['video'];
  if (qv != null && qv.trim().isNotEmpty) return qv.trim();
  return null;
}

void main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await AuthService.instance.init();
  await LibraryService.instance.init();
  await NotificationStore.instance.init();
  final permissionsCompleted = await InitialPermissionsScreen.isCompleted();

  // Initialize Firebase Core & Background Messaging
  try {
    await Firebase.initializeApp();
    FirebaseMessaging.onBackgroundMessage(pushBackgroundHandler);
  } catch (e) {
    debugPrint('[Push] Firebase init / Background messaging note: $e');
  }

  // Set system UI overlay style for Clean Sky Blue Light Theme
  SystemChrome.setSystemUIOverlayStyle(
    const SystemUiOverlayStyle(
      statusBarColor: Colors.transparent,
      statusBarIconBrightness: Brightness.dark,
      statusBarBrightness: Brightness.light,
      systemNavigationBarColor: Colors.white,
      systemNavigationBarIconBrightness: Brightness.dark,
    ),
  );

  runApp(CreatorMonetizationApp(showInitialPermissions: !permissionsCompleted));
}

class CreatorMonetizationApp extends StatefulWidget {
  final bool showInitialPermissions;

  const CreatorMonetizationApp({
    super.key,
    this.showInitialPermissions = false,
  });

  @override
  State<CreatorMonetizationApp> createState() => _CreatorMonetizationAppState();
}

class _CreatorMonetizationAppState extends State<CreatorMonetizationApp> {
  static const MethodChannel _deepLinkChannel =
      MethodChannel('com.armss.creator_monetization_app/deeplink');

  @override
  void initState() {
    super.initState();
    _initDeepLinks();
  }

  Future<void> _initDeepLinks() async {
    _deepLinkChannel.setMethodCallHandler((call) async {
      if (call.method == 'onLink') {
        _handleDeepLink(call.arguments as String?);
      }
    });
    try {
      final initialLink = await _deepLinkChannel.invokeMethod<String>('getInitialLink');
      if (initialLink != null && initialLink.isNotEmpty) {
        WidgetsBinding.instance.addPostFrameCallback((_) => _handleDeepLink(initialLink));
      }
    } catch (_) {}
  }

  void _handleDeepLink(String? rawUrl) {
    final videoId = _extractVideoIdFromUriString(rawUrl);
    if (videoId == null) return;
    appNavigatorKey.currentState?.push(
      MaterialPageRoute(builder: (_) => VideoDetailScreen(videoId: videoId)),
    );
  }

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      navigatorKey: appNavigatorKey,
      title: 'Aura Entertainment',
      debugShowCheckedModeBanner: false,
      theme: AppTheme.lightTheme,
      home: widget.showInitialPermissions
          ? const InitialPermissionsScreen()
          : const MainShellScreen(),
    );
  }
}
