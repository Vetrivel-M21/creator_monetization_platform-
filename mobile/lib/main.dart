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

class CreatorMonetizationApp extends StatelessWidget {
  final bool showInitialPermissions;

  const CreatorMonetizationApp({
    super.key,
    this.showInitialPermissions = false,
  });

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'Aura Entertainment',
      debugShowCheckedModeBanner: false,
      theme: AppTheme.lightTheme,
      home: showInitialPermissions
          ? const InitialPermissionsScreen()
          : const MainShellScreen(),
    );
  }
}
