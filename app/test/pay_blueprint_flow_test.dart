import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neverdark/data/pay_api.dart';
import 'package:neverdark/domain/pay_models.dart';
import 'package:neverdark/features/pay/pay_controller.dart';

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
}
