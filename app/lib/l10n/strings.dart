import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

/// ARB runtime loader: all product copy comes from the six checked-in ARBs.
class Strings {
  const Strings(this.values);
  final Map<String, dynamic> values;
  String call(String key) => values[key]?.toString() ?? key;
  static Strings of(BuildContext context) =>
      Localizations.of<Strings>(context, Strings)!;
  static const delegate = _StringsDelegate();
}

class _StringsDelegate extends LocalizationsDelegate<Strings> {
  const _StringsDelegate();
  @override
  bool isSupported(Locale locale) =>
      const ['ru', 'en', 'fa', 'ar', 'fr', 'de'].contains(locale.languageCode);
  @override
  Future<Strings> load(Locale locale) async {
    final fallback = jsonDecode(
      await rootBundle.loadString('lib/l10n/app_en.arb'),
    ) as Map<String, dynamic>;
    final translated = jsonDecode(
      await rootBundle.loadString('lib/l10n/app_${locale.languageCode}.arb'),
    ) as Map<String, dynamic>;
    return Strings({...fallback, ...translated});
  }

  @override
  bool shouldReload(_StringsDelegate old) => false;
}
