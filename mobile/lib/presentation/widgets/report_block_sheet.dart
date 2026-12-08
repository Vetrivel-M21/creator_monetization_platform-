import 'package:flutter/material.dart';
import '../../core/theme/app_colors.dart';
import '../../data/services/api_service.dart';
import '../../data/services/auth_service.dart';
import 'auth_required_dialog.dart';

class ReportBlockSheet {
  static const List<Map<String, String>> _reasons = [
    {'value': 'inappropriate', 'label': 'Sexually explicit or inappropriate content'},
    {'value': 'harassment', 'label': 'Harassment, hate speech, or abuse'},
    {'value': 'spam', 'label': 'Spam, scam, or misleading metadata'},
    {'value': 'copyright', 'label': 'Copyright or intellectual property infringement'},
    {'value': 'ai_generated', 'label': 'AI-generated or synthetic policy violation'},
    {'value': 'other', 'label': 'Other community guideline violation'},
  ];

  static Future<void> showForVideo(
    BuildContext context, {
    required String videoId,
    required String videoTitle,
    required String creatorId,
    required String creatorName,
    VoidCallback? onCreatorBlocked,
  }) async {
    final auth = AuthService.instance;
    if (auth.isGuest) {
      final loggedIn = await AuthRequiredDialog.show(
        context,
        actionName: 'report content or block creators',
      );
      if (!loggedIn || !context.mounted) return;
    }

    showModalBottomSheet(
      context: context,
      isScrollControlled: true,
      backgroundColor: AppColors.surface,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(24)),
      ),
      builder: (ctx) => _ReportContentBody(
        targetType: 'video',
        targetId: videoId,
        targetTitle: videoTitle,
        creatorId: creatorId,
        creatorName: creatorName,
        onCreatorBlocked: onCreatorBlocked,
      ),
    );
  }

  static Future<void> showForComment(
    BuildContext context, {
    required String commentId,
    required String commentAuthor,
  }) async {
    final auth = AuthService.instance;
    if (auth.isGuest) {
      final loggedIn = await AuthRequiredDialog.show(
        context,
        actionName: 'report a comment',
      );
      if (!loggedIn || !context.mounted) return;
    }

    showModalBottomSheet(
      context: context,
      isScrollControlled: true,
      backgroundColor: AppColors.surface,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(24)),
      ),
      builder: (ctx) => _ReportContentBody(
        targetType: 'comment',
        targetId: commentId,
        targetTitle: 'Comment by $commentAuthor',
        creatorId: '',
        creatorName: commentAuthor,
      ),
    );
  }
}

class _ReportContentBody extends StatefulWidget {
  final String targetType;
  final String targetId;
  final String targetTitle;
  final String creatorId;
  final String creatorName;
  final VoidCallback? onCreatorBlocked;

  const _ReportContentBody({
    required this.targetType,
    required this.targetId,
    required this.targetTitle,
    required this.creatorId,
    required this.creatorName,
    this.onCreatorBlocked,
  });

  @override
  State<_ReportContentBody> createState() => _ReportContentBodyState();
}

class _ReportContentBodyState extends State<_ReportContentBody> {
  String _selectedReason = ReportBlockSheet._reasons.first['value']!;
  final TextEditingController _detailsController = TextEditingController();
  bool _isSubmitting = false;

  @override
  void dispose() {
    _detailsController.dispose();
    super.dispose();
  }

  Future<void> _submitReport() async {
    final token = AuthService.instance.token;
    if (token == null || token.isEmpty) return;

    setState(() => _isSubmitting = true);
    final res = await ApiService().submitContentReport(
      token: token,
      targetType: widget.targetType,
      targetId: widget.targetId,
      reason: _selectedReason,
      details: _detailsController.text.trim(),
    );

    if (!mounted) return;
    setState(() => _isSubmitting = false);
    Navigator.of(context).pop();
    ScaffoldMessenger.of(context).showSnackBar(
      SnackBar(
        content: Text(
          res['success'] == true
              ? (res['message']?.toString() ?? 'Report submitted for moderation.')
              : (res['error']?.toString() ?? 'Could not submit report.'),
        ),
        backgroundColor: res['success'] == true ? AppColors.emerald : AppColors.rose,
      ),
    );
  }

  Future<void> _blockCreator() async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dCtx) => AlertDialog(
        title: Text('Block ${widget.creatorName}?'),
        content: Text(
          'Videos from ${widget.creatorName} will be hidden from your feeds immediately.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dCtx).pop(false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.of(dCtx).pop(true),
            style: FilledButton.styleFrom(backgroundColor: AppColors.rose),
            child: const Text('Block Creator'),
          ),
        ],
      ),
    );

    if (confirmed != true || !mounted) return;
    await AuthService.instance.blockCreator(
      widget.creatorId,
      fallbackName: widget.creatorName,
    );
    if (!mounted) return;
    Navigator.of(context).pop();
    widget.onCreatorBlocked?.call();
    ScaffoldMessenger.of(context).showSnackBar(
      SnackBar(
        content: Text('${widget.creatorName} has been blocked.'),
        backgroundColor: AppColors.darkPill,
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return SafeArea(
      child: Padding(
        padding: EdgeInsets.only(
          left: 20,
          right: 20,
          top: 16,
          bottom: MediaQuery.of(context).viewInsets.bottom + 20,
        ),
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Center(
                child: Container(
                  width: 38,
                  height: 4,
                  decoration: BoxDecoration(
                    color: AppColors.surfaceBorder,
                    borderRadius: BorderRadius.circular(2),
                  ),
                ),
              ),
              const SizedBox(height: 14),
              Text(
                widget.targetType == 'video' ? 'Safety & Moderation' : 'Report Comment',
                style: const TextStyle(
                  fontSize: 17,
                  fontWeight: FontWeight.w700,
                  color: AppColors.textPrimary,
                ),
              ),
              const SizedBox(height: 4),
              Text(
                widget.targetTitle,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(fontSize: 12, color: AppColors.textSecondary),
              ),
              const SizedBox(height: 14),
              const Text(
                'Select a reason to report:',
                style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600, color: AppColors.textPrimary),
              ),
              const SizedBox(height: 6),
              ...ReportBlockSheet._reasons.map((item) {
                final val = item['value']!;
                final isSelected = _selectedReason == val;
                return InkWell(
                  onTap: () => setState(() => _selectedReason = val),
                  borderRadius: BorderRadius.circular(10),
                  child: Padding(
                    padding: const EdgeInsets.symmetric(vertical: 8, horizontal: 4),
                    child: Row(
                      children: [
                        Icon(
                          isSelected
                              ? Icons.radio_button_checked_rounded
                              : Icons.radio_button_off_rounded,
                          size: 20,
                          color: isSelected ? AppColors.primary : AppColors.textSecondary,
                        ),
                        const SizedBox(width: 10),
                        Expanded(
                          child: Text(item['label']!, style: const TextStyle(fontSize: 13)),
                        ),
                      ],
                    ),
                  ),
                );
              }),
              const SizedBox(height: 8),
              TextField(
                controller: _detailsController,
                maxLines: 2,
                decoration: InputDecoration(
                  hintText: 'Additional details (optional)',
                  border: OutlineInputBorder(borderRadius: BorderRadius.circular(12)),
                  contentPadding: const EdgeInsets.all(12),
                ),
              ),
              const SizedBox(height: 14),
              FilledButton.icon(
                onPressed: _isSubmitting ? null : _submitReport,
                icon: const Icon(Icons.flag_outlined, size: 18),
                label: Text(_isSubmitting ? 'Submitting...' : 'Submit Report'),
                style: FilledButton.styleFrom(
                  backgroundColor: AppColors.primary,
                  minimumSize: const Size.fromHeight(46),
                  shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
                ),
              ),
              if (widget.targetType == 'video' && widget.creatorName.isNotEmpty) ...[
                const SizedBox(height: 10),
                OutlinedButton.icon(
                  onPressed: _isSubmitting ? null : _blockCreator,
                  icon: const Icon(Icons.block_rounded, size: 18, color: AppColors.rose),
                  label: Text(
                    'Block ${widget.creatorName}',
                    style: const TextStyle(color: AppColors.rose, fontWeight: FontWeight.w600),
                  ),
                  style: OutlinedButton.styleFrom(
                    minimumSize: const Size.fromHeight(46),
                    side: BorderSide(color: AppColors.rose.withValues(alpha: 0.35)),
                    shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
                  ),
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }
}
