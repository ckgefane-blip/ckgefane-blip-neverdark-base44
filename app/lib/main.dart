import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'domain/contracts.dart';
import 'providers/dependencies.dart';
import 'ui/app.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  final container = ProviderContainer();
  try {
    container.read(appearanceProvider.notifier).state =
        await container.read(themeControllerProvider).read();
    container.read(localeProvider.notifier).state =
        await container.read(secureStoreProvider).read('language') ?? 'ru';
  } catch (_) {
    // Platform storage may be unavailable before native projects are generated.
    container.read(appearanceProvider.notifier).state = Appearance.dark;
  }
  runApp(UncontrolledProviderScope(
      container: container, child: const NeverdarkApp()));
}
