import 'dart:async';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import '../../core/theme/app_colors.dart';
import '../../data/services/auth_service.dart';
import '../screens/legal/legal_screen.dart';

class AuthSheet extends StatefulWidget {
  const AuthSheet({super.key});

  static Future<bool?> show(BuildContext context) {
    return showModalBottomSheet<bool>(
      context: context,
      isScrollControlled: true,
      backgroundColor: Colors.transparent,
      builder: (ctx) => const AuthSheet(),
    );
  }

  @override
  State<AuthSheet> createState() => _AuthSheetState();
}

class _AuthSheetState extends State<AuthSheet>
    with SingleTickerProviderStateMixin {
  late final TabController _tabController;
  int _selectedTab = 0;

  // Tab 0: Email / Mobile + Password Sign In
  final _loginIdController = TextEditingController();
  final _loginPasswordController = TextEditingController();
  bool _obscureLoginPassword = true;

  // Inline Forgot / Reset Password flow
  bool _showForgotPassword = false;
  bool _resetCodeSent = false;
  final _resetEmailController = TextEditingController();
  final _resetCodeController = TextEditingController();
  final _resetNewPasswordController = TextEditingController();
  final _resetConfirmPasswordController = TextEditingController();
  bool _obscureResetPassword = true;
  bool _obscureResetConfirm = true;
  int _resetCountdown = 0;
  Timer? _resetTimer;

  // Tab 1: Create Account (Name, Email, Mobile, Password, Confirm Password)
  final _regNameController = TextEditingController();
  final _regEmailController = TextEditingController();
  final _regMobileController = TextEditingController();
  final _regPasswordController = TextEditingController();
  final _regConfirmPasswordController = TextEditingController();
  bool _obscureRegPassword = true;
  bool _obscureRegConfirmPassword = true;

  bool _isLoading = false;
  String? _errorMessage;
  String? _infoMessage;

  @override
  void initState() {
    super.initState();
    _tabController = TabController(length: 2, vsync: this);
    _tabController.addListener(() {
      if (_tabController.indexIsChanging) return;
      if (!mounted) return;
      setState(() {
        _selectedTab = _tabController.index;
        _showForgotPassword = false;
        _errorMessage = null;
        _infoMessage = null;
      });
    });
  }

  @override
  void dispose() {
    _resetTimer?.cancel();
    _tabController.dispose();
    _loginIdController.dispose();
    _loginPasswordController.dispose();
    _resetEmailController.dispose();
    _resetCodeController.dispose();
    _resetNewPasswordController.dispose();
    _resetConfirmPasswordController.dispose();
    _regNameController.dispose();
    _regEmailController.dispose();
    _regMobileController.dispose();
    _regPasswordController.dispose();
    _regConfirmPasswordController.dispose();
    super.dispose();
  }

  void _startResetCooldown([int seconds = 60]) {
    _resetTimer?.cancel();
    setState(() => _resetCountdown = seconds);
    _resetTimer = Timer.periodic(const Duration(seconds: 1), (timer) {
      if (!mounted) {
        timer.cancel();
        return;
      }
      if (_resetCountdown > 1) {
        setState(() => _resetCountdown--);
      } else {
        timer.cancel();
        setState(() => _resetCountdown = 0);
      }
    });
  }

  Future<void> _handlePasswordLogin() async {
    final id = _loginIdController.text.trim();
    final password = _loginPasswordController.text;

    if (id.isEmpty || password.isEmpty) {
      setState(() =>
          _errorMessage = 'Please enter your email/mobile number and password');
      return;
    }

    setState(() {
      _isLoading = true;
      _errorMessage = null;
      _infoMessage = null;
    });

    final success = await AuthService.instance.login(
      identifier: id,
      password: password,
    );

    if (!mounted) return;
    setState(() => _isLoading = false);
    if (success) {
      Navigator.of(context).pop(true);
    } else {
      setState(() => _errorMessage = AuthService.instance.lastAuthError ??
          'Invalid email/mobile or password. Please verify credentials.');
    }
  }

  Future<void> _handleSendResetCode() async {
    final email = _resetEmailController.text.trim().toLowerCase();
    if (email.isEmpty || !email.contains('@') || !email.contains('.')) {
      setState(() => _errorMessage = 'Please enter a valid email address');
      return;
    }

    setState(() {
      _isLoading = true;
      _errorMessage = null;
      _infoMessage = null;
    });

    final res = await AuthService.instance.forgotPassword(email);
    if (!mounted) return;
    setState(() => _isLoading = false);

    if (res != null && res['status'] == 'success') {
      setState(() {
        _resetCodeSent = true;
        _infoMessage = res['message'] as String? ??
            '6-digit password reset code sent to $email';
      });
      _startResetCooldown();
    } else {
      setState(() => _errorMessage =
          res?['error'] as String? ?? 'Failed to send reset code.');
    }
  }

  Future<void> _handleResetPassword() async {
    final email = _resetEmailController.text.trim().toLowerCase();
    final code = _resetCodeController.text.trim();
    final newPass = _resetNewPasswordController.text;
    final confirmPass = _resetConfirmPasswordController.text;

    if (code.length != 6) {
      setState(() => _errorMessage = 'Please enter the 6-digit reset code');
      return;
    }
    if (newPass.length < 6) {
      setState(
          () => _errorMessage = 'New password must be at least 6 characters');
      return;
    }
    if (newPass != confirmPass) {
      setState(() => _errorMessage = 'Passwords do not match');
      return;
    }

    setState(() {
      _isLoading = true;
      _errorMessage = null;
      _infoMessage = null;
    });

    final res = await AuthService.instance.resetPassword(
      email: email,
      code: code,
      newPassword: newPass,
    );
    if (!mounted) return;
    setState(() => _isLoading = false);

    if (res != null && res['status'] == 'success') {
      _resetTimer?.cancel();
      _loginIdController.text = email;
      _loginPasswordController.clear();
      _resetCodeController.clear();
      _resetNewPasswordController.clear();
      _resetConfirmPasswordController.clear();
      setState(() {
        _showForgotPassword = false;
        _resetCodeSent = false;
        _resetCountdown = 0;
        _infoMessage = 'Password updated! Sign in with your new password.';
      });
    } else {
      setState(() => _errorMessage =
          res?['error'] as String? ?? 'Invalid or expired reset code.');
    }
  }

  Future<void> _handleRegister() async {
    final name = _regNameController.text.trim();
    final email = _regEmailController.text.trim().toLowerCase();
    final mobile = _regMobileController.text.trim();
    final password = _regPasswordController.text;
    final confirmPassword = _regConfirmPasswordController.text;

    if (name.length < 2) {
      setState(() => _errorMessage = 'Please enter your full name');
      return;
    }
    if (email.isEmpty || !email.contains('@') || !email.contains('.')) {
      setState(() => _errorMessage = 'Please enter a valid email address');
      return;
    }
    if (!RegExp(r'^[6-9]\d{9}$').hasMatch(mobile)) {
      setState(() =>
          _errorMessage = 'Please enter a valid 10-digit mobile number');
      return;
    }
    if (password.length < 6) {
      setState(() => _errorMessage = 'Password must be at least 6 characters');
      return;
    }
    if (password != confirmPassword) {
      setState(() => _errorMessage = 'Passwords do not match');
      return;
    }

    setState(() {
      _isLoading = true;
      _errorMessage = null;
      _infoMessage = null;
    });

    final success = await AuthService.instance.register(
      name: name,
      email: email,
      password: password,
      mobile: mobile,
    );

    if (!mounted) return;
    setState(() => _isLoading = false);
    if (success) {
      Navigator.of(context).pop(true);
    } else {
      setState(() => _errorMessage = AuthService.instance.lastAuthError ??
          'Registration failed. Email or mobile may already be registered.');
    }
  }

  @override
  Widget build(BuildContext context) {
    final bottomInset = MediaQuery.of(context).viewInsets.bottom;
    final maxAvailableHeight = MediaQuery.of(context).size.height * 0.92;

    return Container(
      constraints: BoxConstraints(maxHeight: maxAvailableHeight),
      decoration: const BoxDecoration(
        color: AppColors.surface,
        borderRadius: BorderRadius.vertical(top: Radius.circular(28)),
      ),
      child: SafeArea(
        top: false,
        child: SingleChildScrollView(
          padding: EdgeInsets.fromLTRB(24, 16, 24, bottomInset + 20),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Center(
                child: Container(
                  width: 36,
                  height: 4,
                  decoration: BoxDecoration(
                    color: AppColors.textSecondary.withValues(alpha: 0.25),
                    borderRadius: BorderRadius.circular(2),
                  ),
                ),
              ),
              const SizedBox(height: 18),

              // Title Header
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Row(
                    children: [
                      ClipRRect(
                        borderRadius: BorderRadius.circular(8),
                        child: Image.asset(
                          'assets/images/aura_mobile_app_icon_dark_squircle.png',
                          width: 30,
                          height: 30,
                          fit: BoxFit.cover,
                        ),
                      ),
                      const SizedBox(width: 10),
                      const Text(
                        'Aura Entertainment',
                        style: TextStyle(
                          fontSize: 18,
                          fontWeight: FontWeight.w700,
                          letterSpacing: -0.4,
                          color: AppColors.textPrimary,
                        ),
                      ),
                    ],
                  ),
                  IconButton(
                    icon: const Icon(Icons.close_rounded,
                        size: 22, color: AppColors.textSecondary),
                    onPressed: () => Navigator.of(context).pop(),
                  ),
                ],
              ),
              const SizedBox(height: 14),

              // 2 Tabs: Sign In | Create Account
              Container(
                height: 44,
                padding: const EdgeInsets.all(3),
                decoration: BoxDecoration(
                  color: AppColors.scaffoldBackground,
                  borderRadius: BorderRadius.circular(12),
                ),
                child: TabBar(
                  controller: _tabController,
                  indicator: BoxDecoration(
                    color: AppColors.surface,
                    borderRadius: BorderRadius.circular(9),
                    border:
                        Border.all(color: AppColors.surfaceBorder, width: 1),
                    boxShadow: [
                      BoxShadow(
                        color: Colors.black.withValues(alpha: 0.04),
                        blurRadius: 4,
                        offset: const Offset(0, 1),
                      ),
                    ],
                  ),
                  indicatorSize: TabBarIndicatorSize.tab,
                  labelColor: AppColors.textPrimary,
                  unselectedLabelColor: AppColors.textSecondary,
                  labelStyle: const TextStyle(
                      fontSize: 13, fontWeight: FontWeight.w600),
                  dividerColor: Colors.transparent,
                  tabs: const [
                    Tab(text: 'Sign In'),
                    Tab(text: 'Sign Up'),
                  ],
                ),
              ),
              const SizedBox(height: 16),

              if (_errorMessage != null) ...[
                Container(
                  padding:
                      const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
                  decoration: BoxDecoration(
                    color: AppColors.roseLight,
                    borderRadius: BorderRadius.circular(12),
                    border:
                        Border.all(color: AppColors.rose.withValues(alpha: 0.2)),
                  ),
                  child: Row(
                    children: [
                      const Icon(Icons.error_outline_rounded,
                          size: 18, color: AppColors.rose),
                      const SizedBox(width: 10),
                      Expanded(
                        child: Text(
                          _errorMessage!,
                          style: const TextStyle(
                              fontSize: 12.5,
                              color: AppColors.rose,
                              fontWeight: FontWeight.w500),
                        ),
                      ),
                    ],
                  ),
                ),
                const SizedBox(height: 14),
              ],

              if (_infoMessage != null) ...[
                Container(
                  padding:
                      const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
                  decoration: BoxDecoration(
                    color: AppColors.emeraldLight,
                    borderRadius: BorderRadius.circular(12),
                    border: Border.all(
                        color: AppColors.emerald.withValues(alpha: 0.2)),
                  ),
                  child: Row(
                    children: [
                      const Icon(Icons.check_circle_outline_rounded,
                          size: 18, color: AppColors.emerald),
                      const SizedBox(width: 10),
                      Expanded(
                        child: Text(
                          _infoMessage!,
                          style: const TextStyle(
                              fontSize: 12.5,
                              color: AppColors.emerald,
                              fontWeight: FontWeight.w500),
                        ),
                      ),
                    ],
                  ),
                ),
                const SizedBox(height: 14),
              ],

              if (_selectedTab == 0)
                (_showForgotPassword
                    ? _buildForgotPasswordView()
                    : _buildPasswordSignInTab()),
              if (_selectedTab == 1) _buildRegisterTab(),

              const SizedBox(height: 18),

              // Terms & Privacy Agreement Notice
              Wrap(
                alignment: WrapAlignment.center,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  const Text('By continuing, you agree to our ',
                      style: TextStyle(
                          fontSize: 11.5, color: AppColors.textSecondary)),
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
                  const Text(' and ',
                      style: TextStyle(
                          fontSize: 11.5, color: AppColors.textSecondary)),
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
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }

  // ─────────────────────────────────────────────────────────────────────────────
  // Tab 0: Email / Mobile + Password Sign In
  // ─────────────────────────────────────────────────────────────────────────────
  Widget _buildPasswordSignInTab() {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        TextField(
          controller: _loginIdController,
          keyboardType: TextInputType.emailAddress,
          textInputAction: TextInputAction.next,
          decoration: const InputDecoration(
            labelText: 'Email or Mobile Number',
            hintText: 'creator@example.com or 9876543210',
            prefixIcon: Icon(Icons.person_outline_rounded, size: 20),
          ),
        ),
        const SizedBox(height: 12),
        TextField(
          controller: _loginPasswordController,
          obscureText: _obscureLoginPassword,
          textInputAction: TextInputAction.done,
          onSubmitted: (_) => _handlePasswordLogin(),
          decoration: InputDecoration(
            labelText: 'Password',
            hintText: 'Enter your password',
            prefixIcon: const Icon(Icons.lock_outline_rounded, size: 20),
            suffixIcon: IconButton(
              icon: Icon(
                _obscureLoginPassword
                    ? Icons.visibility_off_outlined
                    : Icons.visibility_outlined,
                size: 20,
                color: AppColors.textSecondary,
              ),
              onPressed: () => setState(
                  () => _obscureLoginPassword = !_obscureLoginPassword),
            ),
          ),
        ),
        Align(
          alignment: Alignment.centerRight,
          child: TextButton(
            onPressed: _isLoading
                ? null
                : () {
                    final prefill = _loginIdController.text.trim();
                    if (prefill.contains('@')) {
                      _resetEmailController.text = prefill;
                    }
                    setState(() {
                      _showForgotPassword = true;
                      _resetCodeSent = false;
                      _errorMessage = null;
                      _infoMessage = null;
                    });
                  },
            child: const Text(
              'Forgot Password?',
              style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600),
            ),
          ),
        ),
        const SizedBox(height: 6),
        FilledButton(
          onPressed: _isLoading ? null : _handlePasswordLogin,
          style: FilledButton.styleFrom(
            backgroundColor: AppColors.darkPill,
            foregroundColor: AppColors.darkPillText,
            minimumSize: const Size.fromHeight(48),
            shape:
                RoundedRectangleBorder(borderRadius: BorderRadius.circular(14)),
          ),
          child: _isLoading
              ? const SizedBox(
                  width: 20,
                  height: 20,
                  child: CircularProgressIndicator(
                      strokeWidth: 2, color: Colors.white),
                )
              : const Text('Sign In',
                  style: TextStyle(fontSize: 14.5, fontWeight: FontWeight.w600)),
        ),
      ],
    );
  }

  // ─────────────────────────────────────────────────────────────────────────────
  // Inline Forgot & Reset Password View
  // ─────────────────────────────────────────────────────────────────────────────
  Widget _buildForgotPasswordView() {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            IconButton(
              icon: const Icon(Icons.arrow_back_rounded, size: 20),
              padding: EdgeInsets.zero,
              constraints: const BoxConstraints(),
              onPressed: _isLoading
                  ? null
                  : () => setState(() {
                        _showForgotPassword = false;
                        _resetCodeSent = false;
                        _errorMessage = null;
                        _infoMessage = null;
                      }),
            ),
            const SizedBox(width: 8),
            const Text(
              'Reset Password',
              style: TextStyle(
                fontSize: 16,
                fontWeight: FontWeight.w700,
                color: AppColors.textPrimary,
              ),
            ),
          ],
        ),
        const SizedBox(height: 6),
        Text(
          _resetCodeSent
              ? 'Enter the 6-digit code sent to your email and create a new password.'
              : 'Enter your registered email address to receive a 6-digit reset code.',
          style:
              const TextStyle(fontSize: 12.5, color: AppColors.textSecondary),
        ),
        const SizedBox(height: 12),
        TextField(
          controller: _resetEmailController,
          enabled: !_resetCodeSent,
          keyboardType: TextInputType.emailAddress,
          decoration: const InputDecoration(
            labelText: 'Email Address',
            hintText: 'creator@example.com',
            prefixIcon: Icon(Icons.mail_outline_rounded, size: 20),
          ),
        ),
        const SizedBox(height: 12),
        if (!_resetCodeSent)
          FilledButton(
            onPressed: _isLoading ? null : _handleSendResetCode,
            style: FilledButton.styleFrom(
              backgroundColor: AppColors.darkPill,
              foregroundColor: AppColors.darkPillText,
              minimumSize: const Size.fromHeight(48),
              shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(14)),
            ),
            child: _isLoading
                ? const SizedBox(
                    width: 20,
                    height: 20,
                    child: CircularProgressIndicator(
                        strokeWidth: 2, color: Colors.white),
                  )
                : const Text('Send Reset Code',
                    style:
                        TextStyle(fontSize: 14.5, fontWeight: FontWeight.w600)),
          )
        else ...[
          TextField(
            controller: _resetCodeController,
            keyboardType: TextInputType.number,
            inputFormatters: [FilteringTextInputFormatter.digitsOnly],
            maxLength: 6,
            textAlign: TextAlign.center,
            style: const TextStyle(
                fontSize: 20, fontWeight: FontWeight.w700, letterSpacing: 8),
            decoration: const InputDecoration(
              labelText: '6-Digit Reset Code',
              counterText: '',
              hintText: '000000',
              prefixIcon: Icon(Icons.pin_outlined, size: 20),
            ),
          ),
          const SizedBox(height: 10),
          TextField(
            controller: _resetNewPasswordController,
            obscureText: _obscureResetPassword,
            decoration: InputDecoration(
              labelText: 'New Password',
              hintText: 'Minimum 6 characters',
              prefixIcon: const Icon(Icons.lock_outline_rounded, size: 20),
              suffixIcon: IconButton(
                icon: Icon(
                  _obscureResetPassword
                      ? Icons.visibility_off_outlined
                      : Icons.visibility_outlined,
                  size: 20,
                  color: AppColors.textSecondary,
                ),
                onPressed: () => setState(
                    () => _obscureResetPassword = !_obscureResetPassword),
              ),
            ),
          ),
          const SizedBox(height: 10),
          TextField(
            controller: _resetConfirmPasswordController,
            obscureText: _obscureResetConfirm,
            decoration: InputDecoration(
              labelText: 'Confirm New Password',
              hintText: 'Re-enter new password',
              prefixIcon: const Icon(Icons.lock_reset_rounded, size: 20),
              suffixIcon: IconButton(
                icon: Icon(
                  _obscureResetConfirm
                      ? Icons.visibility_off_outlined
                      : Icons.visibility_outlined,
                  size: 20,
                  color: AppColors.textSecondary,
                ),
                onPressed: () => setState(
                    () => _obscureResetConfirm = !_obscureResetConfirm),
              ),
            ),
          ),
          const SizedBox(height: 14),
          FilledButton(
            onPressed: _isLoading ? null : _handleResetPassword,
            style: FilledButton.styleFrom(
              backgroundColor: AppColors.darkPill,
              foregroundColor: AppColors.darkPillText,
              minimumSize: const Size.fromHeight(48),
              shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(14)),
            ),
            child: _isLoading
                ? const SizedBox(
                    width: 20,
                    height: 20,
                    child: CircularProgressIndicator(
                        strokeWidth: 2, color: Colors.white),
                  )
                : const Text('Update Password',
                    style:
                        TextStyle(fontSize: 14.5, fontWeight: FontWeight.w600)),
          ),
          const SizedBox(height: 6),
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              TextButton(
                onPressed: _isLoading
                    ? null
                    : () {
                        _resetTimer?.cancel();
                        _resetCodeController.clear();
                        setState(() {
                          _resetCodeSent = false;
                          _resetCountdown = 0;
                          _infoMessage = null;
                        });
                      },
                child: const Text('Change email',
                    style: TextStyle(fontSize: 12.5)),
              ),
              TextButton(
                onPressed: (_isLoading || _resetCountdown > 0)
                    ? null
                    : _handleSendResetCode,
                child: Text(
                  _resetCountdown > 0
                      ? 'Resend in ${_resetCountdown}s'
                      : 'Resend Code',
                  style: const TextStyle(fontSize: 12.5),
                ),
              ),
            ],
          ),
        ],
      ],
    );
  }

  // ─────────────────────────────────────────────────────────────────────────────
  // Tab 1: Create Account (Name, Email, Mobile, Password, Confirm Password)
  // ─────────────────────────────────────────────────────────────────────────────
  Widget _buildRegisterTab() {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        TextField(
          controller: _regNameController,
          textInputAction: TextInputAction.next,
          decoration: const InputDecoration(
            labelText: 'Full Name',
            hintText: 'Your name',
            prefixIcon: Icon(Icons.badge_outlined, size: 20),
          ),
        ),
        const SizedBox(height: 10),
        TextField(
          controller: _regEmailController,
          keyboardType: TextInputType.emailAddress,
          textInputAction: TextInputAction.next,
          decoration: const InputDecoration(
            labelText: 'Email Address',
            hintText: 'creator@example.com',
            prefixIcon: Icon(Icons.alternate_email_rounded, size: 20),
          ),
        ),
        const SizedBox(height: 10),
        TextField(
          controller: _regMobileController,
          keyboardType: TextInputType.phone,
          textInputAction: TextInputAction.next,
          inputFormatters: [
            FilteringTextInputFormatter.digitsOnly,
            LengthLimitingTextInputFormatter(10),
          ],
          decoration: const InputDecoration(
            labelText: 'Mobile Number',
            hintText: '10-digit mobile number',
            prefixIcon: Icon(Icons.phone_outlined, size: 20),
          ),
        ),
        const SizedBox(height: 10),
        TextField(
          controller: _regPasswordController,
          obscureText: _obscureRegPassword,
          textInputAction: TextInputAction.next,
          decoration: InputDecoration(
            labelText: 'Password',
            hintText: 'Minimum 6 characters',
            prefixIcon: const Icon(Icons.lock_outline_rounded, size: 20),
            suffixIcon: IconButton(
              icon: Icon(
                _obscureRegPassword
                    ? Icons.visibility_off_outlined
                    : Icons.visibility_outlined,
                size: 20,
                color: AppColors.textSecondary,
              ),
              onPressed: () =>
                  setState(() => _obscureRegPassword = !_obscureRegPassword),
            ),
          ),
        ),
        const SizedBox(height: 10),
        TextField(
          controller: _regConfirmPasswordController,
          obscureText: _obscureRegConfirmPassword,
          textInputAction: TextInputAction.done,
          onSubmitted: (_) => _handleRegister(),
          decoration: InputDecoration(
            labelText: 'Confirm Password',
            hintText: 'Re-enter your password',
            prefixIcon: const Icon(Icons.lock_outline_rounded, size: 20),
            suffixIcon: IconButton(
              icon: Icon(
                _obscureRegConfirmPassword
                    ? Icons.visibility_off_outlined
                    : Icons.visibility_outlined,
                size: 20,
                color: AppColors.textSecondary,
              ),
              onPressed: () => setState(() =>
                  _obscureRegConfirmPassword = !_obscureRegConfirmPassword),
            ),
          ),
        ),
        const SizedBox(height: 16),
        FilledButton(
          onPressed: _isLoading ? null : _handleRegister,
          style: FilledButton.styleFrom(
            backgroundColor: AppColors.darkPill,
            foregroundColor: AppColors.darkPillText,
            minimumSize: const Size.fromHeight(48),
            shape:
                RoundedRectangleBorder(borderRadius: BorderRadius.circular(14)),
          ),
          child: _isLoading
              ? const SizedBox(
                  width: 20,
                  height: 20,
                  child: CircularProgressIndicator(
                      strokeWidth: 2, color: Colors.white),
                )
              : const Text('Create Account',
                  style: TextStyle(fontSize: 14.5, fontWeight: FontWeight.w600)),
        ),
      ],
    );
  }
}
