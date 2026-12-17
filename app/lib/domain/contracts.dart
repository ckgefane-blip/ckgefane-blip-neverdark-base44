import 'dart:async';

enum VpnState {
  idle,
  connecting,
  connected,
  whitelistRoute,
  whitelistNoRoute,
  cutOff,
  failed,
  wifiSignIn,
  wifiNoInternet,
  noNetwork,
}

enum RouteMode { standard, stealth, whitelist }

enum NetworkPath { wifi, mobile, both }

enum OrderState { waiting, confirming, active, expired, underpaid }

enum Appearance { dark, light, system }

enum Disguise { defaultIcon, calculator, notes, weather }

class Connection {
  const Connection(this.state, this.route, this.path);
  final VpnState state;
  final RouteMode route;
  final NetworkPath path;
}

class Account {
  const Account(this.key, this.expires, {this.otherDevice = true});
  final String key;
  final DateTime expires;
  final bool otherDevice;
  int get daysLeft => expires.difference(DateTime.now()).inHours ~/ 24;
}

class Quote {
  const Quote(this.plan, this.currency, this.amount, this.days, this.expires);
  final String plan;
  final String currency;
  final int amount;
  final int days;
  final DateTime expires;
}

class PaymentMethod {
  const PaymentMethod(this.id, this.enabled);
  final String id;
  final bool enabled;
}

class Order {
  const Order(this.id, this.quote, this.state, this.remaining);
  final String id;
  final Quote quote;
  final OrderState state;
  final int remaining;
}

class WeatherCell {
  const WeatherCell(this.region, this.carrier, this.status);
  final String region;
  final String carrier;
  final String status;
}

abstract interface class VpnEngine {
  Connection get current;
  Stream<Connection> get states;
  Future<void> connect();
  Future<void> disconnect();
  Future<void> dispose();
}

abstract interface class ScenarioController {
  VpnState get selected;
  void select(VpnState state);
}

abstract interface class AccountRepository {
  Future<Account> getAccount();
  Future<void> removeOtherDevice();
  Future<Account> redeem(String code);
  Future<void> activate(int days);
  Future<void> reset();
}

abstract interface class PaymentsRepository {
  Future<Quote> getQuote(String plan, String currency);
  Future<List<PaymentMethod>> methods(String currency);
  Future<Order> createOrder(Quote quote, String method, OrderState outcome);
  Stream<Order> orderStatus(String id);
  Future<Order> advance(String id);
  Future<Order> topUp(String id);
  Future<void> dispose();
}

abstract interface class WeatherRepository {
  Future<List<WeatherCell>> load();
}

abstract interface class SecureStore {
  Future<String?> read(String key);
  Future<void> write(String key, String value);
  Future<void> clear();
}

abstract interface class DiagnosticsBuilder {
  Future<String> build(Connection connection, VpnState outcome);
}

abstract interface class DisguiseService {
  Future<Disguise> current();
  Future<void> set(Disguise value);
}

abstract interface class ThemeController {
  Future<Appearance> read();
  Future<void> set(Appearance value);
}

abstract interface class VpnConsent {
  Future<bool> prepare();
}
