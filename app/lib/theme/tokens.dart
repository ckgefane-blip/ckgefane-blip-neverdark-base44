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
  final Color amber;
  final Color textOnAccent;
  final Color sheetBg;
  final Color tabbarBg;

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
    required this.amber,
    required this.textOnAccent,
    required this.sheetBg,
    required this.tabbarBg,
  });

  static const splashBg = Color(0xFF0D1A1F);
  static const iconBorder = Color(0xFF1F4A55);

  /// Palette from NEVERDARK Screens HTML spec:
  /// screen-bg #050A0C, surface #101415, surface2 #171D1F, border #232B2D,
  /// accent #4FD8EB, text #F4F7F7, secondary #9AA3A6, muted #6E777B,
  /// sheet #0B1113, tabbar #0A0F11, amber #E0B45C, text-on-accent #04222A.
  static const dark = NdColors(
    bg: Color(0xFF050A0C),
    surface: Color(0xFF101415),
    surface2: Color(0xFF171D1F),
    border: Color(0xFF232B2D),
    accent: Color(0xFF4FD8EB),
    accentSoft: Color(0xFF8FE9F8),
    textPrimary: Color(0xFFF4F7F7),
    textSecondary: Color(0xFF9AA3A6),
    textMuted: Color(0xFF6E777B),
    okGreen: Color(0xFF8FD0A0),
    okBg: Color(0xFF102018),
    okBorder: Color(0xFF234A34),
    danger: Color(0xFFD97A6E),
    amber: Color(0xFFE0B45C),
    textOnAccent: Color(0xFF04222A),
    sheetBg: Color(0xFF0B1113),
    tabbarBg: Color(0xFF0A0F11),
  );

  static const light = NdColors(
    bg: Color(0xFFF2F7F8),
    surface: Color(0xFFFFFFFF),
    surface2: Color(0xFFE4EDEF),
    border: Color(0xFFC9D8DC),
    accent: Color(0xFF007B8F),
    accentSoft: Color(0xFF005F70),
    textPrimary: Color(0xFF0D1A1F),
    textSecondary: Color(0xFF4A6169),
    textMuted: Color(0xFF7A8F96),
    okGreen: Color(0xFF2F6B4F),
    okBg: Color(0xFFE4F2EA),
    okBorder: Color(0xFFB3D6C2),
    danger: Color(0xFFB5433B),
    amber: Color(0xFFB8860B),
    textOnAccent: Color(0xFFFFFFFF),
    sheetBg: Color(0xFFFFFFFF),
    tabbarBg: Color(0xFFF7FAFB),
  );
}
