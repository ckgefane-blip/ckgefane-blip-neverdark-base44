import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neverdark/data/pay_api.dart';
import 'package:neverdark/domain/pay_models.dart';
import 'package:neverdark/features/pay/checkout_plan_screen.dart';
import 'package:neverdark/features/pay/pay_controller.dart';
import 'package:neverdark/theme/tokens.dart';

class _UnifiedHttpOverrides extends HttpOverrides {
  _UnifiedHttpOverrides(this.handler);
  final ({int status, String body}) Function(String method, Uri uri, String body)
      handler;

  @override
  HttpClient createHttpClient(SecurityContext? context) =>
      _MockClient(handler);
}

class _MockClient implements HttpClient {
  _MockClient(this.handler);
  final ({int status, String body}) Function(String method, Uri uri, String body)
      handler;
  @override
  Duration? connectionTimeout;
  @override
  Future<HttpClientRequest> openUrl(String method, Uri url) async =>
      _MockReq(method, url, handler);
  @override
  void close({bool force = false}) {}
  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _MockHeaders implements HttpHeaders {
  @override
  void set(String name, Object value, {bool preserveHeaderCase = false}) {}
  @override
  String? value(String name) => null;
  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _MockReq implements HttpClientRequest {
  _MockReq(this.method, this.url, this.handler);
  @override
  final String method;
  final Uri url;
  final ({int status, String body}) Function(String method, Uri uri, String body)
      handler;
  @override
  final HttpHeaders headers = _MockHeaders();
  final _buf = <int>[];
  @override
  void add(List<int> data) => _buf.addAll(data);
  @override
  Future<HttpClientResponse> close() async {
    final res = handler(method, url, utf8.decode(_buf));
    return _MockResp(res.status, res.body);
  }
  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _MockResp extends Stream<List<int>> implements HttpClientResponse {
  _MockResp(this.statusCode, this.body);
  @override
  final int statusCode;
  final String body;
  @override
  final HttpHeaders headers = _MockHeaders();
  @override
  StreamSubscription<List<int>> listen(
    void Function(List<int> event)? onData, {
    Function? onError,
    void Function()? onDone,
    bool? cancelOnError,
  }) =>
      Stream<List<int>>.value(utf8.encode(body)).listen(
        onData,
        onError: onError,
        onDone: onDone,
        cancelOnError: cancelOnError,
      );
  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  FlutterSecureStorage.setMockInitialValues({});

  test('Unified PayController uses /v2/payment-card, /v2/orders, claim, list',
      () async {
    final calls = <String>[];
    final bodies = <String>[];
    final cardJson = jsonEncode({
      'ways': {
        'usdt': {
          'currency': 'USDT',
          'prices': {'1m': '3.000', '3m': '8.000', '12m': '24.000'},
        },
      },
      'tierPrices': {
        '3': {
          '1m': {'usdt': '6.500'},
        },
      },
      'networks': {
        'usdt': ['bybit_uid'],
      },
      'tiers': [
        {
          'devices': 1,
          'prices': {'RUB': 14999},
        },
        {
          'devices': 3,
          'prices': {'RUB': 35999},
        },
      ],
      'minorUnitDigits': {'RUB': 2, 'USDT': 6, 'NGN': 0},
    });
    final orderJson = jsonEncode({
      'id': 'po_unified_1',
      'code': 'NV-1001',
      'plan': '1m',
      'devices': 3,
      'way': 'usdt',
      'network': 'bybit_uid',
      'currency': 'USDT',
      'status': 'created',
      'amount': '3.001',
      'amountMinor': 3001000,
      'expiresAt': DateTime.now().toUtc().add(const Duration(minutes: 60)).toIso8601String(),
      'canExtend': false,
      'payTo': {'bybit_uid': '123456'},
      'notice': 'test',
    });
    final claimedJson = jsonEncode({
      'id': 'po_unified_1',
      'code': 'NV-1001',
      'plan': '1m',
      'devices': 3,
      'way': 'usdt',
      'network': 'bybit_uid',
      'currency': 'USDT',
      'status': 'claimed',
      'amount': '3.001',
      'amountMinor': 3001000,
      'expiresAt': DateTime.now().toUtc().add(const Duration(minutes: 60)).toIso8601String(),
      'canExtend': false,
      'payTo': {'bybit_uid': '123456'},
      'notice': 'test',
    });

    await HttpOverrides.runWithHttpOverrides(() async {
      final ctrl = PayController()
        ..configure(
          baseUrl: 'https://api.example.test',
          accountKey: 'ND-TEST-KEY1-KEY2-WU07',
        );
      addTearDown(ctrl.dispose);

      expect(ctrl.useBlueprint, isFalse);
      await ctrl.loadPaymentCard();
      expect(ctrl.card?.tiers.length, 2);

      final ord = await ctrl.createOrderForTier(
        devices: 3,
        currency: 'USDT',
        method: 'bybit_uid',
        legacyPlan: '1m',
        legacyWay: 'usdt',
        legacyNetwork: 'bybit_uid',
      );
      expect(ord?.id, 'po_unified_1');
      expect(bodies.any((b) => b.contains('"devices":3')), isTrue);

      final claimed = await ctrl.claimCryptoTx(txId: 'TX-WU7-999');
      expect(claimed?.status, PayStatus.claimed);

      await ctrl.refreshOrders();
      expect(ctrl.recentOrders.length, 1);

      final fetched = await PayApi.fetchOrder(
        'https://api.example.test',
        'ND-TEST-KEY1-KEY2-WU07',
        'po_unified_1',
      );
      expect(fetched.id, 'po_unified_1');
    },
        _UnifiedHttpOverrides((method, uri, body) {
          calls.add('$method ${uri.path}');
          bodies.add(body);
          if (uri.path == '/v2/payment-card') {
            return (status: 200, body: cardJson);
          }
          if (method == 'POST' && uri.path == '/v2/orders') {
            return (status: 201, body: orderJson);
          }
          if (method == 'GET' && uri.path == '/v2/orders') {
            return (status: 200, body: '[$orderJson]');
          }
          if (method == 'GET' && uri.path == '/v2/orders/po_unified_1') {
            return (status: 200, body: orderJson);
          }
          if (method == 'POST' && uri.path == '/v2/orders/po_unified_1/claim') {
            return (status: 200, body: claimedJson);
          }
          return (status: 404, body: '{"error":"unexpected"}');
        }));

    expect(calls, contains('GET /v2/payment-card'));
    expect(calls, contains('POST /v2/orders'));
    expect(calls, contains('POST /v2/orders/po_unified_1/claim'));
    expect(calls, contains('GET /v2/orders'));
    expect(calls, contains('GET /v2/orders/po_unified_1'));
    expect(calls.any((c) => c.contains('/v1/catalog')), isFalse);
    expect(calls.any((c) => c.contains('/v1/orders')), isFalse);
    expect(calls.any((c) => c.contains('/v3/checkout/')), isFalse);
  });

  testWidgets('CheckoutPlanScreen loads tiers from unified /v2/payment-card',
      (tester) async {
    final seenPaths = <String>[];
    final cardJson = jsonEncode({
      'ways': {
        'usdt': {
          'currency': 'USDT',
          'prices': {'1m': '3.000'},
        },
      },
      'networks': {
        'usdt': ['bybit_uid'],
      },
      'tiers': [
        {
          'devices': 1,
          'prices': {'RUB': 14999},
        },
        {
          'devices': 3,
          'prices': {'RUB': 35999},
        },
      ],
      'minorUnitDigits': {'RUB': 2, 'USDT': 6, 'NGN': 0},
    });
    await HttpOverrides.runWithHttpOverrides(() async {
      final ctrl = PayController()
        ..configure(
          baseUrl: 'https://api.example.test',
          accountKey: 'ND-TEST-KEY1-KEY2-WU07',
        );
      addTearDown(ctrl.dispose);

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: CheckoutPlanScreen(
                baseUrl: 'https://api.example.test',
                registeredDevices: 1,
                paidDeviceLimit: 1,
                expiresAt: DateTime.now().toUtc().add(const Duration(days: 5)),
                accountKey: 'ND-TEST-KEY1-KEY2-WU07',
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

      expect(ctrl.useBlueprint, isFalse);
      expect(find.text('Solo'), findsOneWidget);
      expect(find.text('Plus'), findsOneWidget);
    },
        _UnifiedHttpOverrides((method, uri, body) {
          seenPaths.add(uri.path);
          if (uri.path == '/v2/payment-card') {
            return (status: 200, body: cardJson);
          }
          return (status: 404, body: '{"error":"not_found"}');
        }));

    expect(seenPaths, contains('/v2/payment-card'));
    expect(seenPaths.contains('/v3/checkout/catalog'), isFalse);
    expect(seenPaths.contains('/v1/catalog'), isFalse);
  });
}
