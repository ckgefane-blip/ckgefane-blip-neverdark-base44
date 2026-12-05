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

  static const dark = NdColors(
    bg: Color(0xFF0A0A09),
    surface: Color(0xFF12110F),
    surface2: Color(0xFF1A1815),
    border: Color(0xFF28231C),
    accent: Color(0xFFC9964C),
    accentSoft: Color(0xFFDFB471),
    textPrimary: Color(0xFFF5F1EB),
    textSecondary: Color(0xFF96918A),
    textMuted: Color(0xFF77736C),
    okGreen: Color(0xFFA3B493),
    okBg: Color(0xFF182018),
    okBorder: Color(0xFF303B2B),
    danger: Color(0xFFC65C53),
  );

  static const light = NdColors(
    bg: Color(0xFFF7F4EE),
    surface: Color(0xFFFFFFFF),
    surface2: Color(0xFFEEE9DF),
    border: Color(0xFFE0D9CD),
    accent: Color(0xFFB37722),
    accentSoft: Color(0xFFD49B4B),
    textPrimary: Color(0xFF181614),
    textSecondary: Color(0xFF5C574F),
    textMuted: Color(0xFF7D776E),
    okGreen: Color(0xFF3C6E47),
    okBg: Color(0xFFEAF3EC),
    okBorder: Color(0xFFBBD6C1),
    danger: Color(0xFFB5433B),
  );
}
