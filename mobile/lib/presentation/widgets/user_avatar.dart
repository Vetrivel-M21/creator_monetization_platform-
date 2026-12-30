import 'package:flutter/material.dart';
import '../../core/constants/api_constants.dart';

/// Renders a raster profile picture / channel logo with a clean, deterministic
/// monogram circle fallback. Never crashes or renders blank on missing images
/// or unsupported SVG URLs (like DiceBear SVG).
class UserAvatar extends StatelessWidget {
  final String? imageUrl;
  final String name;
  final double radius;
  final Color? backgroundColor;
  final Color? borderColor;
  final double borderWidth;

  const UserAvatar({
    super.key,
    required this.imageUrl,
    required this.name,
    this.radius = 20,
    this.backgroundColor,
    this.borderColor,
    this.borderWidth = 0,
  });

  static const List<Color> _palette = [
    Color(0xFF2563EB),
    Color(0xFF0D9488),
    Color(0xFF7C3AED),
    Color(0xFFD97706),
    Color(0xFFE11D48),
    Color(0xFF0284C7),
    Color(0xFF059669),
    Color(0xFF4F46E5),
  ];

  Color _pickColor() {
    if (backgroundColor != null) return backgroundColor!;
    final seed = name.trim().isEmpty ? 'A' : name.trim();
    var hash = 0;
    for (final code in seed.codeUnits) {
      hash = (hash * 31 + code) & 0x7fffffff;
    }
    return _palette[hash % _palette.length];
  }

  String _initial() {
    final clean = name.trim();
    if (clean.isEmpty) return 'A';
    return clean[0].toUpperCase();
  }

  String? _resolvedRasterUrl() {
    final raw = (imageUrl ?? '').trim();
    if (raw.isEmpty) return null;
    final lower = raw.toLowerCase();
    // Flutter's Image.network cannot decode SVG files
    if (lower.endsWith('.svg') || lower.contains('.svg?') || lower.contains('/svg?')) {
      return null;
    }
    return ApiConstants.toAbsoluteUrl(raw);
  }

  @override
  Widget build(BuildContext context) {
    final diameter = radius * 2;
    final bg = _pickColor();
    final url = _resolvedRasterUrl();

    Widget fallback() => Container(
          width: diameter,
          height: diameter,
          color: bg,
          alignment: Alignment.center,
          child: Text(
            _initial(),
            style: TextStyle(
              color: Colors.white,
              fontWeight: FontWeight.w700,
              fontSize: (radius * 0.85).clamp(10.0, 36.0),
              height: 1.0,
            ),
          ),
        );

    return Container(
      width: diameter,
      height: diameter,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        border: borderWidth > 0 && borderColor != null
            ? Border.all(color: borderColor!, width: borderWidth)
            : null,
      ),
      child: ClipOval(
        child: url == null
            ? fallback()
            : Image.network(
                url,
                width: diameter,
                height: diameter,
                fit: BoxFit.cover,
                errorBuilder: (context, error, stackTrace) => fallback(),
                loadingBuilder: (context, child, progress) {
                  if (progress == null) return child;
                  return fallback();
                },
              ),
      ),
    );
  }
}

