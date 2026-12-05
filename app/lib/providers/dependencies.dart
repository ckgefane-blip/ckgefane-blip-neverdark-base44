import 'package:flutter_riverpod/flutter_riverpod.dart';
import '../domain/contracts.dart';
import '../data/mock/repositories.dart';

// This is the sole composition root. UI never imports data/mock.
final secureStoreProvider = Provider<SecureStore>((ref) => MockSecureStore());
final scenarioProvider =
    Provider<ScenarioController>((ref) => MockScenarioController());
final vpnProvider = Provider<VpnEngine>((ref) {
  final engine = MockVpnEngine(ref.watch(scenarioProvider));
  ref.onDispose(() { engine.dispose(); });
  return engine;
});
final accountProvider = Provider<AccountRepository>(
    (ref) => MockAccountRepository(ref.watch(secureStoreProvider)));
final paymentsProvider = Provider<PaymentsRepository>((ref) {
  final repository = MockPaymentsRepository(ref.watch(accountProvider));
  ref.onDispose(() { repository.dispose(); });
  return repository;
});
final weatherProvider = Provider<WeatherRepository>(
    (ref) => MockWeatherRepository());
final diagnosticsProvider = Provider<DiagnosticsBuilder>(
    (ref) => MockDiagnosticsBuilder());
final disguiseProvider = Provider<DisguiseService>(
    (ref) => MockDisguiseService(ref.watch(secureStoreProvider)));
final themeControllerProvider = Provider<ThemeController>(
    (ref) => MockThemeController(ref.watch(secureStoreProvider)));
final consentProvider = Provider<VpnConsent>((ref) => MockVpnConsent());
final connectionProvider = StreamProvider<Connection>((ref) async* {
  final engine = ref.watch(vpnProvider);
  yield engine.current;
  yield* engine.states;
});
final appearanceProvider = StateProvider<Appearance>((ref) => Appearance.dark);
final localeProvider = StateProvider<String>((ref) => 'ru');
