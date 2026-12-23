import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neverdark/domain/pay_models.dart';
import 'package:neverdark/features/pay/checkout_plan_screen.dart';
import 'package:neverdark/features/pay/pay_controller.dart';
import 'package:neverdark/services/control_plane_client.dart';
import 'package:neverdark/theme/tokens.dart';

class _TestBackendHttpOverrides extends HttpOverrides {
  _TestBackendHttpOverrides(this.handler);
  final ({int status, String body}) Function(String method, Uri uri) handler;

  @override
  HttpClient createHttpClient(SecurityContext? context) =>
      _FakeHttpClient(handler);
}

class _FakeHttpClient implements HttpClient {
  _FakeHttpClient(this.handler);
  final ({int status, String body}) Function(String method, Uri uri) handler;

  @override
  Duration? connectionTimeout;

  @override
  Future<HttpClientRequest> openUrl(String method, Uri url) async =>
      _FakeHttpRequest(method, url, handler);

  @override
  void close({bool force = false}) {}

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _FakeHttpHeaders implements HttpHeaders {
  @override
  void set(String name, Object value, {bool preserveHeaderCase = false}) {}

  @override
  String? value(String name) => null;

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _FakeHttpRequest implements HttpClientRequest {
  _FakeHttpRequest(this.method, this.url, this.handler);
  @override
  final String method;
  final Uri url;
  final ({int status, String body}) Function(String method, Uri uri) handler;
  @override
  final HttpHeaders headers = _FakeHttpHeaders();

  @override
  void write(Object? object) {}

  @override
  void add(List<int> data) {}

  @override
  Future<HttpClientResponse> close() async {
    final res = handler(method, url);
    return _FakeHttpResponse(res.status, res.body);
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _FakeHttpResponse extends Stream<List<int>>
    implements HttpClientResponse {
  _FakeHttpResponse(this.statusCode, this.body);
  @override
  final int statusCode;
  final String body;
  @override
  final HttpHeaders headers = _FakeHttpHeaders();

  @override
  StreamSubscription<List<int>> listen(
    void Function(List<int> event)? onData, {
    Function? onError,
    void Function()? onDone,
    bool? cancelOnError,
  }) {
    return Stream<List<int>>.value(utf8.encode(body)).listen(
      onData,
      onError: onError,
      onDone: onDone,
      cancelOnError: cancelOnError,
    );
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

void main() {
  test('PayOrderView parses Blueprint v1.2 order, Bybit checkout, and grant', () {
    final view = PayOrderView.fromJson({
      'order_id': 'bp-123',
      'code': 'AB-CD',
      'state': 'FULFILLED',
      'amount': '359.99',
      'currency': 'RUB',
      'devices': 3,
      'period_days': 30,
      'method': 'sbp',
      'expires_at': '2026-12-20T00:00:00Z',
      'checkout': {
        'type': 'url',
        'url': 'https://pay.example/sbp/1',
      },
      'grant': {
        'order_id': 'bp-123',
        'plan_code': 'PLUS',
        'device_limit': 3,
        'expires_at': '2027-01-18T00:00:00Z',
      },
    });

    expect(view.isBlueprint, isTrue);
    expect(view.id, 'bp-123');
    expect(view.status, PayStatus.active);
    expect(view.devices, 3);
    expect(view.checkoutType, 'url');
    expect(view.checkoutUrl, 'https://pay.example/sbp/1');
    expect(view.endsAt?.toUtc().year, 2027);
  });

  test('PayApi + PayController end-to-end against HTTP server: catalog, order, crypto claim, link code, fallback', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    FlutterSecureStorage.setMockInitialValues({});
    final prevOverrides = HttpOverrides.current;
    HttpOverrides.global = null;
    addTearDown(() => HttpOverrides.global = prevOverrides);

    var paymentsV2Enabled = true;
    var orderState = 'AWAITING_PAYMENT';
    var claimedTx = '';
    var seenIdemKey = '';
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));

    server.listen((HttpRequest req) async {
      final path = req.uri.path;
      req.response.headers.contentType = ContentType.json;
      if (path == '/v1/catalog') {
        req.response.write(
          jsonEncode({
            'version': 1,
            'payments_v2_enabled': paymentsV2Enabled,
            'stars': {'enabled': false, 'note': 'paused'},
            'currencies': {
              'RUB': {
                'enabled': paymentsV2Enabled,
                'methods': paymentsV2Enabled ? ['sbp'] : [],
              },
              'USDT': {
                'enabled': paymentsV2Enabled,
                'methods': paymentsV2Enabled ? ['bybit_uid'] : [],
              },
            },
            'plans': [
              {'devices': 1, 'period_days': 30, 'prices': {'RUB': '149.99', 'USDT': '3.000000'}},
              {'devices': 3, 'period_days': 30, 'prices': {'RUB': '359.99', 'USDT': '4.000000'}},
            ],
          }),
        );
      } else if (path == '/v2/payment-card') {
        req.response.write(
          jsonEncode({
            'ways': {'usdt': {'currency': 'USDT', 'prices': {'1m': '4.00'}}},
            'networks': {'usdt': ['bybit_uid']},
          }),
        );
      } else if (path == '/v1/orders' && req.method == 'POST') {
        seenIdemKey = req.headers.value('idempotency-key') ?? '';
        final raw = await utf8.decoder.bind(req).join();
        final body = jsonDecode(raw) as Map<String, dynamic>;
        req.response.statusCode = 201;
        req.response.write(
          jsonEncode({
            'order_id': 'ord-bp-1',
            'code': 'XY-99',
            'state': orderState,
            'amount': '4.000000',
            'currency': body['currency'],
            'devices': body['devices'],
            'period_days': 30,
            'method': body['method'],
            'expires_at': DateTime.now().toUtc().add(const Duration(minutes: 60)).toIso8601String(),
            'checkout': {
              'type': 'crypto_uid',
              'coin': 'USDT',
              'to_uid': '537366445',
              'amount': '4.000000',
              'network_note': 'Bybit internal transfer',
            },
          }),
        );
      } else if (path == '/v1/orders' && req.method == 'GET') {
        req.response.write(
          jsonEncode({
            'orders': [
              {
                'order_id': 'ord-bp-1',
                'code': 'XY-99',
                'state': orderState,
                'amount': '4.000000',
                'currency': 'USDT',
                'devices': 3,
                'period_days': 30,
                'method': 'bybit_uid',
                'tx_id': claimedTx,
                'expires_at': DateTime.now().toUtc().add(const Duration(minutes: 60)).toIso8601String(),
                'checkout': {'type': 'crypto_uid', 'to_uid': '537366445', 'amount': '4.000000'},
              },
            ],
          }),
        );
      } else if (path == '/v1/orders/ord-bp-1' && req.method == 'GET') {
        req.response.write(
          jsonEncode({
            'order_id': 'ord-bp-1',
            'code': 'XY-99',
            'state': orderState,
            'amount': '4.000000',
            'currency': 'USDT',
            'devices': 3,
            'period_days': 30,
            'method': 'bybit_uid',
            'expires_at': DateTime.now().toUtc().add(const Duration(minutes: 60)).toIso8601String(),
            'checkout': {'type': 'crypto_uid', 'to_uid': '537366445', 'amount': '4.000000'},
          }),
        );
      } else if (path == '/v1/orders/ord-bp-1/crypto-claim' && req.method == 'POST') {
        final raw = await utf8.decoder.bind(req).join();
        final body = jsonDecode(raw) as Map<String, dynamic>;
        claimedTx = body['txid']?.toString() ?? '';
        orderState = 'PAID_ELIGIBLE';
        req.response.write(
          jsonEncode({
            'order_id': 'ord-bp-1',
            'code': 'XY-99',
            'state': orderState,
            'amount': '4.000000',
            'currency': 'USDT',
            'devices': 3,
            'period_days': 30,
            'method': 'bybit_uid',
            'tx_id': claimedTx,
            'expires_at': DateTime.now().toUtc().add(const Duration(minutes: 60)).toIso8601String(),
            'checkout': {'type': 'crypto_uid', 'to_uid': '537366445', 'amount': '4.000000'},
          }),
        );
      } else if (path == '/v1/link/code' && req.method == 'POST') {
        req.response.statusCode = 201;
        req.response.write(jsonEncode({'code': 'ABCD1234', 'expires_in_seconds': 600}));
      } else {
        req.response.statusCode = 404;
        req.response.write(jsonEncode({'error': 'not_found'}));
      }
      await req.response.close();
    });

    final baseUrl = 'http://${server.address.address}:${server.port}';
    final ctrl = PayController()..configure(baseUrl: baseUrl, accountKey: 'ND-TEST-KEY1-KEY2-CKZU');
    addTearDown(ctrl.dispose);

    await ctrl.loadPaymentCard();
    expect(ctrl.useBlueprint, isTrue);
    expect(ctrl.bpCatalog?.starsEnabled, isFalse);

    final link = await ctrl.requestTelegramLinkCode();
    expect(link?.code, 'ABCD1234');

    final ord = await ctrl.createOrderForTier(
      devices: 3,
      currency: 'USDT',
      method: 'bybit_uid',
      legacyPlan: '1m',
      legacyWay: 'usdt',
      legacyNetwork: 'bybit_uid',
      idempotencyKey: 'idem-flutter-1',
    );
    expect(seenIdemKey, 'idem-flutter-1');
    expect(ord?.id, 'ord-bp-1');
    expect(ord?.payTo['bybit_uid'], '537366445');

    final claimed = await ctrl.claimCryptoTx(txId: 'bybit-tx-9988', senderUid: '555000');
    expect(claimed?.rawState, 'PAID_ELIGIBLE');
    expect(claimed?.status, PayStatus.claimed);

    orderState = 'FULFILLED';
    final checked = await ctrl.checkCurrentOrderStatus();
    expect(checked?.status, PayStatus.active);

    // Flag off switches cleanly back to non-blueprint mode.
    paymentsV2Enabled = false;
    await ctrl.loadPaymentCard();
    expect(ctrl.useBlueprint, isFalse);
  });

  testWidgets('PayStatus.parse maps all blueprint and legacy statuses cleanly', (WidgetTester tester) async {
    expect(PayStatus.parse('AWAITING_PAYMENT'), PayStatus.created);
    expect(PayStatus.parse('PAID_ELIGIBLE'), PayStatus.claimed);
    expect(PayStatus.parse('NEEDS_REVIEW'), PayStatus.partial);
    expect(PayStatus.parse('FULFILLED'), PayStatus.active);
    expect(PayStatus.parse('EXPIRED'), PayStatus.expired);
    expect(PayStatus.parse('FAILED'), PayStatus.rejected);
    expect(PayStatus.parse('REFUNDED'), PayStatus.refunded);
    expect(PayStatus.parse('CANCELLED'), PayStatus.voided);
    await tester.pumpWidget(const SizedBox.shrink());
  });

  test('ControlPlaneClient._request rejects non-JSON 200 HTML fallback as _ok: false', () async {
    final prevOverrides = HttpOverrides.current;
    HttpOverrides.global = null;
    addTearDown(() => HttpOverrides.global = prevOverrides);
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    server.listen((HttpRequest req) async {
      req.response.statusCode = 200;
      req.response.headers.contentType = ContentType.html;
      req.response.write('<html><body>Landing</body></html>');
      await req.response.close();
    });

    final res = await ControlPlaneClient.createCheckout(
      'http://${server.address.address}:${server.port}',
      'ND-TEST-KEY1-KEY2-CKZU',
      '1m',
      'USD',
    );
    expect(res['_ok'], isFalse);
    expect(res['_status'], 200);
  });

  test('PayController reuses Idempotency-Key across retries and fires onOrderActivated once', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    FlutterSecureStorage.setMockInitialValues({});
    final prevOverrides = HttpOverrides.current;
    HttpOverrides.global = null;
    addTearDown(() => HttpOverrides.global = prevOverrides);

    var postCount = 0;
    final seenKeys = <String>[];
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    server.listen((HttpRequest req) async {
      req.response.headers.contentType = ContentType.json;
      if (req.uri.path == '/v1/catalog') {
        req.response.write(jsonEncode({
          'version': 1,
          'payments_v2_enabled': true,
          'stars': {'enabled': false},
          'currencies': {
            'RUB': {'enabled': true, 'methods': ['sbp']},
          },
          'plans': [
            {'devices': 1, 'period_days': 30, 'prices': {'RUB': '149.99'}},
          ],
        }));
      } else if (req.uri.path == '/v2/payment-card') {
        req.response.write(jsonEncode({'ways': {}, 'networks': {}}));
      } else if (req.uri.path == '/v1/orders' && req.method == 'POST') {
        postCount++;
        seenKeys.add(req.headers.value('idempotency-key') ?? '');
        if (postCount == 1) {
          req.response.statusCode = 503;
          req.response.write(jsonEncode({'error': 'temporary'}));
        } else {
          req.response.statusCode = 201;
          req.response.write(jsonEncode({
            'order_id': 'ord-idem-1',
            'code': 'ID-01',
            'state': 'AWAITING_PAYMENT',
            'amount': '149.99',
            'currency': 'RUB',
            'devices': 1,
            'period_days': 30,
            'method': 'sbp',
            'expires_at': DateTime.now().toUtc().add(const Duration(minutes: 60)).toIso8601String(),
            'checkout': {'type': 'url', 'url': 'https://pay.example/sbp/1'},
          }));
        }
      } else if (req.uri.path == '/v1/orders/ord-idem-1') {
        req.response.write(jsonEncode({
          'order_id': 'ord-idem-1',
          'code': 'ID-01',
          'state': 'FULFILLED',
          'amount': '149.99',
          'currency': 'RUB',
          'devices': 1,
          'period_days': 30,
          'method': 'sbp',
          'expires_at': DateTime.now().toUtc().add(const Duration(minutes: 60)).toIso8601String(),
          'checkout': {'type': 'url', 'url': 'https://pay.example/sbp/1'},
        }));
      }
      await req.response.close();
    });

    var activatedCount = 0;
    final baseUrl = 'http://${server.address.address}:${server.port}';
    final ctrl = PayController()
      ..configure(baseUrl: baseUrl, accountKey: 'ND-TEST-KEY1-KEY2-CKZU')
      ..onOrderActivated = () => activatedCount++;
    addTearDown(ctrl.dispose);

    await ctrl.loadPaymentCard();
    final first = await ctrl.createOrderForTier(
      devices: 1,
      currency: 'RUB',
      method: 'sbp',
      legacyPlan: '1m',
      legacyWay: 'sbp',
    );
    expect(first, isNull);
    final second = await ctrl.createOrderForTier(
      devices: 1,
      currency: 'RUB',
      method: 'sbp',
      legacyPlan: '1m',
      legacyWay: 'sbp',
    );
    expect(second?.id, 'ord-idem-1');
    expect(seenKeys.length, 2);
    expect(seenKeys[0], isNotEmpty);
    expect(seenKeys[0], seenKeys[1]);

    await ctrl.checkCurrentOrderStatus();
    await ctrl.checkCurrentOrderStatus();
    expect(activatedCount, 1);
  });

  testWidgets('CheckoutPlanScreen avoids fake USD/NGN/USDT RUB fallbacks, resumes active order, and resets cleanly', (
    WidgetTester tester,
  ) async {
    FlutterSecureStorage.setMockInitialValues({});
    final overrides = _TestBackendHttpOverrides((method, uri) {
      if (uri.path == '/v3/checkout/catalog') {
        return (
          status: 200,
          body: jsonEncode({
            'enabledMethods': [],
            'minorUnitDigits': {'RUB': 2},
            'sandbox': false,
            'tiers': [
              {'devices': 1, 'prices': {'RUB': 14999}},
              {'devices': 3, 'prices': {'RUB': 35999}},
            ],
          }),
        );
      }
      if (uri.path == '/v3/checkout/orders/latest') {
        return (status: 404, body: jsonEncode({'error': 'not_found'}));
      }
      if (uri.path == '/v1/catalog') {
        return (
          status: 200,
          body: jsonEncode({
            'version': 1,
            'payments_v2_enabled': true,
            'stars': {'enabled': false},
            'currencies': {
              'RUB': {'enabled': true, 'methods': ['sbp']},
              'USD': {'enabled': false, 'methods': []},
            },
            'plans': [
              {'devices': 1, 'period_days': 30, 'prices': {'RUB': '149.99'}},
              {'devices': 3, 'period_days': 30, 'prices': {'RUB': '359.99'}},
            ],
          }),
        );
      }
      if (uri.path == '/v2/payment-card') {
        return (status: 200, body: jsonEncode({'ways': {}, 'networks': {}}));
      }
      return (status: 404, body: jsonEncode({'error': 'not_found'}));
    });

    const baseUrl = 'https://api.example.test';
    final ctrl = PayController()..configure(baseUrl: baseUrl, accountKey: 'ND-TEST-KEY1-KEY2-CKZU');
    addTearDown(ctrl.dispose);

    await HttpOverrides.runWithHttpOverrides(() async {
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: CheckoutPlanScreen(
                baseUrl: baseUrl,
                registeredDevices: 1,
                paidDeviceLimit: 3,
                expiresAt: DateTime.now().toUtc().add(const Duration(days: 5)),
                accountKey: 'ND-TEST-KEY1-KEY2-CKZU',
                controller: ctrl,
                colors: NdColors.dark,
                langCode: 'en',
                onActivated: () async {},
                onConnect: () {},
                onBack: () {},
              ),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      // Blueprint mode hides 6m/12m tabs and shows 30 days.
      expect(ctrl.useBlueprint, isTrue);
      expect(find.text('30 days of VPN access'), findsOneWidget);
      expect(find.text('6 months'), findsNothing);
      expect(find.text('149.99 RUB'), findsOneWidget);

      // Switching to USD shows Unavailable instead of $149.99 and disables pay button.
      await tester.tap(find.text('USD'));
      await tester.pumpAndSettle();
      expect(find.text('\$149.99'), findsNothing);
      expect(find.text('Unavailable'), findsNWidgets(2));
      expect(find.text('Payment method currently paused'), findsOneWidget);

      // Switching back -> simulate restored active order -> Choose another plan returns to tiers.
      ctrl.selectOrder(PayOrderView.fromJson({
        'order_id': 'ord-done-1',
        'code': 'DN-01',
        'state': 'FULFILLED',
        'amount': '149.99',
        'currency': 'RUB',
        'devices': 1,
        'period_days': 30,
        'method': 'sbp',
        'expires_at': DateTime.now().toUtc().add(const Duration(minutes: 60)).toIso8601String(),
        'checkout': {'type': 'url', 'url': 'https://pay.example/done'},
      }));
      await tester.pumpAndSettle();
      expect(find.text('Active'), findsOneWidget);
      final newPlanBtn = find.byKey(const Key('newPlanAfterOrderBtn'));
      await tester.ensureVisible(newPlanBtn);
      await tester.tap(newPlanBtn);
      await tester.pumpAndSettle();
      expect(ctrl.currentOrder, isNull);
      expect(find.byKey(const Key('continueToPaymentBtn')), findsOneWidget);

      await tester.pumpWidget(const SizedBox.shrink());
    }, overrides);
  });
}
