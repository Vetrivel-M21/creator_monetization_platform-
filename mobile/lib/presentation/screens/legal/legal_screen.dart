import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';
import '../../../core/constants/api_constants.dart';
import '../../../core/theme/app_colors.dart';

class LegalScreen extends StatefulWidget {
  final int initialTabIndex; // 0: Terms & Conditions, 1: Privacy Policy

  const LegalScreen({
    super.key,
    this.initialTabIndex = 0,
  });

  static Future<void> show(BuildContext context, {int initialTabIndex = 0}) {
    return Navigator.of(context).push(
      MaterialPageRoute(
        builder: (_) => LegalScreen(initialTabIndex: initialTabIndex),
      ),
    );
  }

  @override
  State<LegalScreen> createState() => _LegalScreenState();
}

class _LegalScreenState extends State<LegalScreen> with SingleTickerProviderStateMixin {
  late TabController _tabController;

  @override
  void initState() {
    super.initState();
    _tabController = TabController(
      length: 2,
      vsync: this,
      initialIndex: widget.initialTabIndex.clamp(0, 1),
    );
  }

  @override
  void dispose() {
    _tabController.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: AppColors.scaffoldBackground,
      appBar: AppBar(
        backgroundColor: AppColors.surface,
        elevation: 0,
        leading: IconButton(
          icon: const Icon(Icons.arrow_back_ios_new_rounded, size: 18, color: AppColors.textPrimary),
          onPressed: () => Navigator.of(context).pop(),
        ),
        title: const Text(
          'Legal & Compliance',
          style: TextStyle(
            fontSize: 16,
            fontWeight: FontWeight.w700,
            color: AppColors.textPrimary,
          ),
        ),
        bottom: PreferredSize(
          preferredSize: const Size.fromHeight(48),
          child: Container(
            color: AppColors.surface,
            child: TabBar(
              controller: _tabController,
              indicatorColor: AppColors.primary,
              indicatorWeight: 2.5,
              labelColor: AppColors.primary,
              unselectedLabelColor: AppColors.textSecondary,
              labelStyle: const TextStyle(fontSize: 13, fontWeight: FontWeight.w700),
              unselectedLabelStyle: const TextStyle(fontSize: 13, fontWeight: FontWeight.w500),
              tabs: const [
                Tab(text: 'Terms of Service'),
                Tab(text: 'Privacy Policy'),
              ],
            ),
          ),
        ),
      ),
      body: TabBarView(
        controller: _tabController,
        children: [
          _buildTermsTab(),
          _buildPrivacyTab(),
        ],
      ),
    );
  }

  Widget _buildTermsTab() {
    return Scrollbar(
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(parent: BouncingScrollPhysics()),
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 20),
        children: [
        // Notice banner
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
              Icon(Icons.gavel_rounded, color: AppColors.primary, size: 20),
              SizedBox(width: 10),
              Expanded(
                child: Text(
                  'Aura Entertainment Creator Agreement. All creators uploading content agree to 100% human-authored videos and statutory anti-AI compliance.',
                  style: TextStyle(fontSize: 12, color: AppColors.primaryDark, height: 1.4),
                ),
              ),
            ],
          ),
        ),
        const SizedBox(height: 18),

        _buildSectionCard(
          title: '1. Human-Authored Content Mandate',
          body:
              'Aura is committed exclusively to human craftsmanship. All uploaded content—both Landscape (16:9) long-form and Vertical Shorts (9:16)—must be 100% created, authored, and voice-recorded by human creators.\n\nAutomated AI scrapers, voice synthesizers, or generative video models are strictly banned. Accounts violating this policy are permanently suspended and royalties forfeited.',
        ),
        const SizedBox(height: 14),

        _buildSectionCard(
          title: '2. Monetization & Duration Bucket Quotas',
          body:
              'Monetization is calculated dynamically according to duration buckets (30m, 20m, 10m, 5m, 2m) and administrator review audit.\n\nMilestone payouts (Silver ₹2,500 at 50 videos, Gold ₹5,000 at 125 videos, Diamond ₹10,000 at 250 videos) are unlocked upon completing designated bucket quotas and verified Bank KYC.',
        ),
        const SizedBox(height: 14),

        _buildSectionCard(
          title: '3. Bank KYC & Payout Settlement',
          body:
              'To receive direct bank deposits, creators must verify identity via Aadhaar and PAN numbers and supply valid bank account details with IFSC code. Payouts are settled through Cashfree / IMPS / NEFT within 24-48 business hours.',
        ),
        const SizedBox(height: 14),

        _buildSectionCard(
          title: '4. Copyright & Streaming Rights',
          body:
              'Creators maintain copyright over their uploaded media while granting Aura a worldwide, non-exclusive license to transcode, store, and stream adaptive CMAF HLS bitrate feeds to viewers.',
        ),
        const SizedBox(height: 14),

        _buildSectionCard(
          title: '5. Community Standards & UGC Moderation',
          body:
              'Abusive behavior, hate speech, harassment, sexually explicit content, copyrighted piracy, or spam are strictly prohibited. Users can report objectionable videos or comments and block creators directly in-app. Our moderation team reviews reports within 24 hours.',
        ),
        const SizedBox(height: 14),
        OutlinedButton.icon(
          onPressed: () => launchUrl(
            Uri.parse(ApiConstants.termsUrl),
            mode: LaunchMode.externalApplication,
          ),
          icon: const Icon(Icons.open_in_new_rounded, size: 16),
          label: const Text('View Terms of Service Online'),
        ),
        const SizedBox(height: 24),
      ],
      ),
    );
  }

  Widget _buildPrivacyTab() {
    return Scrollbar(
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(parent: BouncingScrollPhysics()),
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 20),
        children: [
        // Security Banner
        Container(
          padding: const EdgeInsets.all(14),
          decoration: BoxDecoration(
            color: AppColors.emeraldLight,
            borderRadius: BorderRadius.circular(14),
            border: Border.all(color: AppColors.emerald.withValues(alpha: 0.2)),
          ),
          child: const Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Icon(Icons.shield_outlined, color: AppColors.emerald, size: 20),
              SizedBox(width: 10),
              Expanded(
                child: Text(
                  'Your privacy is our priority. Financial KYC information and watch history are encrypted with industry-standard protocols.',
                  style: TextStyle(fontSize: 12, color: Color(0xFF065F46), height: 1.4),
                ),
              ),
            ],
          ),
        ),
        const SizedBox(height: 18),

        _buildSectionCard(
          title: '1. Information We Collect',
          body:
              '• Account & Profile Data: Full name, email address, optional mobile number, age, channel name, bio, and profile avatar.\n• Google Sign-In: Verified email address, display name, profile photo, and OAuth token.\n• Creator KYC & Payout Data: Aadhaar number, PAN card number, bank account number, and IFSC code (collected only when 18+ creators submit KYC for bank payouts).\n• Content & Interactions: Uploaded videos, thumbnails, comments, likes, shares, and moderation reports.\n• Device & Push Tokens: Firebase Cloud Messaging (FCM) token to deliver upload, KYC, and payout alerts.',
        ),
        const SizedBox(height: 14),

        _buildSectionCard(
          title: '2. App Permissions & Why We Ask',
          body:
              '• Notifications: Optional permission for video review, KYC, and payout alerts.\n• System Photo Picker: Used when you select a video, thumbnail, or channel logo to upload — Aura does not request broad access to your device photo/video library.\n• Internet: Required to stream videos and sync your account securely over HTTPS.',
        ),
        const SizedBox(height: 14),

        _buildSectionCard(
          title: '3. Data Sharing & Security',
          body:
              'All data in transit is encrypted using TLS/HTTPS. Passwords are salted and hashed using bcrypt. We do not sell your personal data or use third-party advertising trackers. Data is shared only with essential service providers (Google Firebase for sign-in/push and authorized payout partners for creator withdrawals).',
        ),
        const SizedBox(height: 14),

        _buildSectionCard(
          title: '4. Data Retention, Deletion & Age Policy',
          body:
              'Aura Entertainment is for users aged 13+ (18+ for creator KYC and bank payouts). You can permanently delete your account anytime inside the app (Profile → Delete Account & Data), via our Web Account Deletion Portal (${ApiConstants.accountDeletionUrl}), or by emailing ${ApiConstants.legalEmail}.',
        ),
        const SizedBox(height: 14),
        OutlinedButton.icon(
          onPressed: () => launchUrl(
            Uri.parse(ApiConstants.privacyPolicyUrl),
            mode: LaunchMode.externalApplication,
          ),
          icon: const Icon(Icons.open_in_new_rounded, size: 16),
          label: const Text('Open Public Privacy Policy URL'),
        ),
        const SizedBox(height: 8),
        OutlinedButton.icon(
          onPressed: () => launchUrl(
            Uri.parse(ApiConstants.accountDeletionUrl),
            mode: LaunchMode.externalApplication,
          ),
          icon: const Icon(Icons.delete_outline_rounded, size: 16, color: AppColors.rose),
          label: const Text(
            'Open Account Deletion Portal',
            style: TextStyle(color: AppColors.rose),
          ),
        ),
        const SizedBox(height: 24),
      ],
      ),
    );
  }

  Widget _buildSectionCard({required String title, required String body}) {
    return Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: AppColors.surface,
        borderRadius: BorderRadius.circular(16),
        border: Border.all(color: AppColors.surfaceBorder),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            title,
            style: const TextStyle(
              fontSize: 14,
              fontWeight: FontWeight.w700,
              color: AppColors.textPrimary,
            ),
          ),
          const SizedBox(height: 8),
          Text(
            body,
            style: const TextStyle(
              fontSize: 12.5,
              color: AppColors.textSecondary,
              height: 1.5,
            ),
          ),
        ],
      ),
    );
  }
}

