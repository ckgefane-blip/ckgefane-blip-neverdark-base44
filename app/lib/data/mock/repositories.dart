// LAB-BUILD STUB (2026-12-05) — NOT production code.
//
// `lib/data/mock/repositories.dart` was MISSING from Codex's source
// handoff zip (the snapshot's `lib/data/` directory does not exist at
// all), so the Dart code does not compile as-is. This file restores the
// mock implementations the composition root
// (`lib/providers/dependencies.dart`) expects, implementing the contracts
// in `lib/domain/contracts.dart`. Behaviour is the minimal in-memory mock
// the app needs to start: the NEXUS lab app never opens the Flutter UI
// (debug entry point is NexusLabActivity), so these are never exercised
// on the lab phone. The real file must come from the production tree
// (build 39) when the repo is available — do NOT ship this stub in a
// production build.

import 'dart:async';

import '../../domain/contracts.dart';

class MockSecureStore implements SecureStore {
  final Map<String, String> _values = <String, String>{};

  @override
  Future<String?> read(String key) async => _values[key];

  @override
  Future<void> write(String key, String value) async {
    _values[key] = value;
  }

  @override
  Future<void> clear() async => _values.clear();
}

class MockScenarioController implements ScenarioController {
  VpnState _selected = VpnState.idle;

  @override
  VpnState get selected => _selected;

  @override
  void select(VpnState state) {
    _selected = state;
  }
}

class MockVpnEngine implements VpnEngine {
  MockVpnEngine(this._scenario);

  final ScenarioController _scenario;
  final StreamController<Connection> _states = StreamController<Connection>.broadcast();

  @override
  Connection get current => Connection(
        _scenario.selected,
        RouteMode.standard,
        NetworkPath.wifi,
      );

  @override
  Stream<Connection> get states => _states.stream;

  @override
  Future<void> connect() async {}

  @override
  Future<void> disconnect() async {}

  @override
  Future<void> dispose() async {
    await _states.close();
  }
}

class MockAccountRepository implements AccountRepository {
  MockAccountRepository(this._store);

  final SecureStore _store;

  @override
  Future<Account> getAccount() async {
    final key = await _store.read('account_key') ?? '';
    return Account(key, DateTime.now().add(const Duration(days: 30)));
  }

  @override
  Future<void> removeOtherDevice() async {}

  @override
  Future<Account> redeem(String code) async {
    await _store.write('account_key', code);
    return Account(code, DateTime.now().add(const Duration(days: 30)));
  }

  @override
  Future<void> activate(int days) async {}

  @override
  Future<void> reset() async => _store.clear();
}

class MockPaymentsRepository implements PaymentsRepository {
  MockPaymentsRepository(this._account);

  final AccountRepository _account;

  @override
  Future<Quote> getQuote(String plan, String currency) async {
    return Quote(plan, currency, 0, 30, DateTime.now().add(const Duration(days: 30)));
  }

  @override
  Future<List<PaymentMethod>> methods(String currency) async => const [];

  @override
  Future<Order> createOrder(Quote quote, String method, OrderState outcome) async {
    return Order('mock', quote, outcome, 0);
  }

  @override
  Stream<Order> orderStatus(String id) async* {}

  @override
  Future<Order> advance(String id) async {
    final account = await _account.getAccount();
    return Order(
      id,
      Quote('1m', 'USD', 0, 30, account.expires),
      OrderState.waiting,
      0,
    );
  }

  @override
  Future<Order> topUp(String id) async => advance(id);

  @override
  Future<void> dispose() async {}
}

class MockWeatherRepository implements WeatherRepository {
  @override
  Future<List<WeatherCell>> load() async => const [];
}

class MockDiagnosticsBuilder implements DiagnosticsBuilder {
  @override
  Future<String> build(Connection connection, VpnState outcome) async => '';
}

class MockDisguiseService implements DisguiseService {
  MockDisguiseService(this._store);

  final SecureStore _store;
  Disguise _current = Disguise.defaultIcon;

  @override
  Future<Disguise> current() async => _current;

  @override
  Future<void> set(Disguise value) async {
    _current = value;
    await _store.write('disguise', value.name);
  }
}

class MockThemeController implements ThemeController {
  MockThemeController(this._store);

  final SecureStore _store;

  @override
  Future<Appearance> read() async => Appearance.dark;

  @override
  Future<void> set(Appearance value) async {
    await _store.write('appearance', value.name);
  }
}

class MockVpnConsent implements VpnConsent {
  @override
  Future<bool> prepare() async => true;
}
