import 'package:flutter/material.dart';

class NdColors {
  final Color bg;
  final Color surface;
  final Color surface2;
  final Color border;
  final Color accent;
  final Color accentSoft;
  final Color textPrimary;
  final Color textSecondary;
  final Color textMuted;
  final Color okGreen;
  final Color okBg;
  final Color okBorder;
  final Color danger;

  const NdColors({
    required this.bg,
    required this.surface,
    required this.surface2,
    required this.border,
    required this.accent,
    required this.accentSoft,
    required this.textPrimary,
    required this.textSecondary,
    required this.textMuted,
    required this.okGreen,
    required this.okBg,
    required this.okBorder,
    required this.danger,
  });

  /// Brand palette from the NEVERDARK logo: near-black #0D1A1F, dark teal
  /// border #1F4A55, cyan accent #4FD8EB, near-white #E8F3F6. One cyan
  /// everywhere — the old gold accent (#C9964C / #B37722) is gone.
  static const dark = NdColors(
    bg: Color(0xFF0D1A1F),
    surface: Color(0xFF132830),
    surface2: Color(0xFF1A323C),
    border: Color(0xFF1F4A55),
    accent: Color(0xFF4FD8EB),
    accentSoft: Color(0xFF8FE9F8),
    textPrimary: Color(0xFFE8F3F6),
    textSecondary: Color(0xFF93A8AF),
    textMuted: Color(0xFF6B8189),
    okGreen: Color(0xFF8FCE9B),
    okBg: Color(0xFF0F2420),
    okBorder: Color(0xFF234A3F),
    danger: Color(0xFFC65C53),
  );

  static const light = NdColors(
    bg: Color(0xFFF2F7F8),
    surface: Color(0xFFFFFFFF),
    surface2: Color(0xFFE4EDEF),
    border: Color(0xFFC9D8DC),
    accent: Color(0xFF4FD8EB),
    accentSoft: Color(0xFF0E7490),
    textPrimary: Color(0xFF0D1A1F),
    textSecondary: Color(0xFF4A6169),
    textMuted: Color(0xFF7A8F96),
    okGreen: Color(0xFF2F6B4F),
    okBg: Color(0xFFE4F2EA),
    okBorder: Color(0xFFB3D6C2),
    danger: Color(0xFFB5433B),
  );
}
