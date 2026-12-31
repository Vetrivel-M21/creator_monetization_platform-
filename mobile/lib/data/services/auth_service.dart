import 'dart:convert';
import 'package:flutter/foundation.dart';
import 'package:google_sign_in/google_sign_in.dart';
import 'package:shared_preferences/shared_preferences.dart';
import '../../core/constants/api_constants.dart';
import '../../core/services/push_service.dart';
import '../models/user_model.dart';
import 'api_service.dart';
import 'library_service.dart';
import 'notification_store.dart';

class AuthService extends ChangeNotifier {
  static final AuthService _instance = AuthService._internal();
  factory AuthService() => _instance;
  static AuthService get instance => _instance;

  AuthService._internal();

  static const String _prefTokenKey = 'aura_auth_token';
  static const String _prefUserKey = 'aura_auth_user';
  static const String _prefBlockedKey = 'aura_blocked_creators';

  final ApiService _apiService = ApiService();
  final GoogleSignIn _googleSignIn = GoogleSignIn(
    scopes: ['email', 'profile'],
    serverClientId: ApiConstants.googleWebClientId.isNotEmpty
        ? ApiConstants.googleWebClientId
        : null,
  );

  UserModel? _currentUser;
  String? _token;
  bool _isInitialized = false;
  String? _lastAuthError;
  final Set<String> _blockedCreatorIds = {};

  UserModel? get currentUser => _currentUser;
  String? get token => _token;
  bool get isLoggedIn => _token != null && _token!.isNotEmpty && _currentUser != null;
  bool get isGuest => !isLoggedIn;
  bool get isInitialized => _isInitialized;
  String? get lastAuthError => _lastAuthError;
  Set<String> get blockedCreatorIds => Set.unmodifiable(_blockedCreatorIds);

  bool isCreatorBlocked(String creatorKey) {
    if (creatorKey.isEmpty) return false;
    return _blockedCreatorIds.contains(creatorKey);
  }

  /// Retrieves the authenticated JWT session token from memory or SharedPreferences
  Future<String?> getToken() async {
    if (_token != null && _token!.isNotEmpty) {
      return _token;
    }
    try {
      final prefs = await SharedPreferences.getInstance();
      _token = prefs.getString(_prefTokenKey);
      return _token;
    } catch (_) {
      return null;
    }
  }

  Future<void> init() async {
    if (_isInitialized) return;

    // Attach 401 Unauthorized handler to ApiService
    ApiService.onUnauthorized = handleUnauthorized;

    try {
      final prefs = await SharedPreferences.getInstance();
      _token = prefs.getString(_prefTokenKey);
      final userJson = prefs.getString(_prefUserKey);
      if (userJson != null && userJson.isNotEmpty) {
        _currentUser = UserModel.fromJson(jsonDecode(userJson), token: _token);
      }
      final blockedList = prefs.getStringList(_prefBlockedKey) ?? [];
      _blockedCreatorIds.addAll(blockedList);
    } catch (_) {
      // Ignore cache restore errors
    } finally {
      _isInitialized = true;
      notifyListeners();
    }
  }

  /// Automatically clears session when token is rejected (401 Unauthorized)
  Future<void> handleUnauthorized() async {
    if (_token != null || _currentUser != null) {
      await logout();
    }
  }

  /// Syncs real-time KYC verification status from backend
  Future<void> refreshProfile() async {
    if (_token == null || _currentUser == null) return;
    try {
      final kycData = await _apiService.fetchKyc(_token!);
      if (kycData != null) {
        final kycObj = kycData['kyc'] is Map ? kycData['kyc'] as Map : kycData;
        final verified = kycObj['is_verified'] == true || kycObj['is_verified'] == 1;
        if (_currentUser!.isKycVerified != verified) {
          _currentUser = _currentUser!.copyWith(isKycVerified: verified);
          await _persistSession();
          notifyListeners();
        }
      }
    } catch (_) {}
  }

  Future<bool> login({
    required String identifier,
    required String password,
  }) async {
    final result = await _apiService.login(identifier: identifier, password: password);
    if (result != null && result['token'] != null && result['user'] != null) {
      _token = result['token'] as String;
      _currentUser = result['user'] as UserModel;
      await _persistSession();
      notifyListeners();
      return true;
    }
    _lastAuthError = result?['error'] as String?;
    return false;
  }

  Future<Map<String, dynamic>?> sendOtp(String email) async {
    return _apiService.sendOtp(email);
  }

  Future<Map<String, dynamic>?> verifyOtp({
    required String email,
    required String otp,
  }) async {
    final result = await _apiService.verifyOtp(email: email, otp: otp);
    if (result != null && result['token'] != null && result['user'] != null) {
      _token = result['token'] as String;
      _currentUser = result['user'] as UserModel;
      await _persistSession();
      notifyListeners();
    }
    return result;
  }

  Future<bool> register({
    required String name,
    required String email,
    required String password,
    String? mobile,
    int age = 25,
    String? channelName,
    String? channelDescription,
  }) async {
    final result = await _apiService.register(
      name: name,
      email: email,
      password: password,
      mobile: mobile,
      age: age,
      channelName: channelName,
      channelDescription: channelDescription,
    );
    if (result != null && result['token'] != null && result['user'] != null) {
      _token = result['token'] as String;
      _currentUser = result['user'] as UserModel;
      await _persistSession();
      notifyListeners();
      return true;
    }
    _lastAuthError = result?['error'] as String?;
    return false;
  }

  Future<Map<String, dynamic>?> forgotPassword(String email) async {
    return _apiService.forgotPassword(email);
  }

  Future<Map<String, dynamic>?> resetPassword({
    required String email,
    required String code,
    required String newPassword,
  }) async {
    return _apiService.resetPassword(
      email: email,
      code: code,
      newPassword: newPassword,
    );
  }

  /// Real Google Sign-In via official google_sign_in package
  Future<bool> signInWithGoogle() async {
    _lastAuthError = null;
    try {
      final GoogleSignInAccount? account = await _googleSignIn.signIn();
      if (account == null) {
        _lastAuthError = 'Google Sign-In was cancelled.';
        return false;
      }

      final GoogleSignInAuthentication auth = await account.authentication;
      final idToken = auth.idToken ?? '';
      final accessToken = auth.accessToken ?? '';
      final credential = idToken.isNotEmpty ? idToken : accessToken;
      if (credential.isEmpty) {
        _lastAuthError = 'Google Sign-In did not return a token. Verify SHA-1 in Google Cloud.';
        return false;
      }

      final result = await _apiService.googleLogin(
        idToken: credential,
        accessToken: accessToken,
        email: account.email,
        name: account.displayName,
      );

      if (result != null && result['token'] != null && result['user'] != null) {
        _token = result['token'] as String;
        _currentUser = result['user'] as UserModel;
        await _persistSession();
        notifyListeners();
        return true;
      }
      _lastAuthError = 'Backend rejected Google login token.';
    } catch (e) {
      debugPrint('[AuthService] Google Sign-In error: $e');
      _lastAuthError = 'Google Sign-In error: $e';
    }
    return false;
  }

  /// Direct token exchange helper
  Future<bool> googleLogin({
    required String idToken,
    String? email,
    String? name,
  }) async {
    final result = await _apiService.googleLogin(
      idToken: idToken,
      email: email,
      name: name,
    );
    if (result != null && result['token'] != null && result['user'] != null) {
      _token = result['token'] as String;
      _currentUser = result['user'] as UserModel;
      await _persistSession();
      notifyListeners();
      return true;
    }
    _lastAuthError = result?['error'] as String?;
    return false;
  }

  void updateCurrentUser(UserModel updated) {
    _currentUser = updated;
    _persistSession();
    notifyListeners();
  }

  Future<void> blockCreator(String creatorId, {String? fallbackName}) async {
    final key = creatorId.isNotEmpty ? creatorId : (fallbackName ?? '');
    if (key.isEmpty) return;
    _blockedCreatorIds.add(key);
    try {
      final prefs = await SharedPreferences.getInstance();
      await prefs.setStringList(_prefBlockedKey, _blockedCreatorIds.toList());
    } catch (_) {}
    if (_token != null && _token!.isNotEmpty && creatorId.isNotEmpty) {
      await _apiService.blockUser(token: _token!, targetUserId: creatorId);
    }
    notifyListeners();
  }

  Future<void> syncBlockedCreators() async {
    if (_token == null || _token!.isEmpty) return;
    final list = await _apiService.fetchBlockedUsers(_token!);
    if (list.isNotEmpty) {
      _blockedCreatorIds.addAll(list);
      try {
        final prefs = await SharedPreferences.getInstance();
        await prefs.setStringList(_prefBlockedKey, _blockedCreatorIds.toList());
      } catch (_) {}
      notifyListeners();
    }
  }

  Future<Map<String, dynamic>> deleteAccount() async {
    if (_token == null || _token!.isEmpty) {
      return {'success': false, 'error': 'You must be signed in to delete your account.'};
    }
    final res = await _apiService.deleteOwnAccount(_token!);
    if (res['success'] == true) {
      _blockedCreatorIds.clear();
      try {
        final prefs = await SharedPreferences.getInstance();
        await prefs.remove(_prefBlockedKey);
      } catch (_) {}
      await logout();
    }
    return res;
  }

  Future<void> logout() async {
    final oldToken = _token;
    if (oldToken != null && oldToken.isNotEmpty) {
      try {
        await PushService.instance.stop(
          (fcmToken) => _apiService.unregisterPushDevice(fcmToken, oldToken),
        );
      } catch (_) {}
    }
    _token = null;
    _currentUser = null;
    _blockedCreatorIds.clear();
    try {
      await _googleSignIn.signOut();
    } catch (_) {}
    try {
      final prefs = await SharedPreferences.getInstance();
      await prefs.remove(_prefTokenKey);
      await prefs.remove(_prefUserKey);
      await prefs.remove('armss_auth_token');
      await prefs.remove('armss_auth_user');
      await prefs.remove(_prefBlockedKey);
    } catch (_) {}
    await LibraryService.instance.clearAll();
    await NotificationStore.instance.clearAll();
    notifyListeners();
  }

  Future<void> _persistSession() async {
    try {
      final prefs = await SharedPreferences.getInstance();
      if (_token != null) {
        await prefs.setString(_prefTokenKey, _token!);
      }
      if (_currentUser != null) {
        await prefs.setString(_prefUserKey, jsonEncode(_currentUser!.toJson()));
      }
    } catch (_) {}
  }
}
