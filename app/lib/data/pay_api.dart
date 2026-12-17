import 'dart:convert';
import 'dart:io';

import '../domain/pay_models.dart';

class PayApi {
  static Future<({Map<String, dynamic> body, Duration clockOffset})> _call(
    String method,
    String baseUrl,
    String path, {
    String? accountKey,
    Map<String, dynamic>? jsonBody,
  }) async {
    final cleanBase = baseUrl.trim().replaceAll(RegExp(r'/+$'), '');
    final uri = Uri.parse('$cleanBase$path');
    final client = HttpClient()
      ..connectionTimeout = const Duration(seconds: 10);
    try {
      final req = await client.openUrl(method, uri);
      req.headers.set('Accept', 'application/json');
      if (accountKey != null && accountKey.isNotEmpty) {
        req.headers.set('X-Account-Key', accountKey);
      }
      if (jsonBody != null) {
        req.headers.set('Content-Type', 'application/json');
        req.add(utf8.encode(jsonEncode(jsonBody)));
      }
      final resp = await req.close().timeout(const Duration(seconds: 12));
      var offset = Duration.zero;
      final dateHeader = resp.headers.value(HttpHeaders.dateHeader);
      if (dateHeader != null) {
        try {
          final srvNow = HttpDate.parse(dateHeader).toUtc();
          offset = srvNow.difference(DateTime.now().toUtc());
        } catch (_) {}
      }
      final raw = await resp.transform(utf8.decoder).join();
      final decoded = raw.isEmpty
          ? <String, dynamic>{}
          : (jsonDecode(raw) as Map<String, dynamic>);
      if (resp.statusCode >= 400) {
        throw PayError(
          statusCode: resp.statusCode,
          reason: (decoded['reason'] as String?) ??
              (decoded['error'] as String?) ??
              'error',
          message: (decoded['message'] as String?) ??
              (decoded['error'] as String?) ??
              'Request failed',
        );
      }
      return (body: decoded, clockOffset: offset);
    } on PayError {
      rethrow;
    } catch (e) {
      throw PayError(
        statusCode: 0,
        reason: 'network_error',
        message: e.toString(),
      );
    } finally {
      client.close(force: true);
    }
  }

  static Future<PayCardResponse> fetchPaymentCard(
    String baseUrl,
    String accountKey,
  ) async {
    final res = await _call(
      'GET',
      baseUrl,
      '/v2/payment-card',
      accountKey: accountKey,
    );
    return PayCardResponse.fromJson(res.body);
  }

  static Future<PayOrderView> createOrder(
    String baseUrl,
    String accountKey, {
    required String plan,
    required String way,
    String network = '',
  }) async {
    final res = await _call(
      'POST',
      baseUrl,
      '/v2/orders',
      accountKey: accountKey,
      jsonBody: {
        'plan': plan,
        'way': way,
        if (network.isNotEmpty) 'network': network,
      },
    );
    return PayOrderView.fromJson(res.body, serverClockOffset: res.clockOffset);
  }

  static Future<PayOrderView> fetchOrder(
    String baseUrl,
    String accountKey,
    String orderId,
  ) async {
    final res = await _call(
      'GET',
      baseUrl,
      '/v2/orders/$orderId',
      accountKey: accountKey,
    );
    return PayOrderView.fromJson(res.body, serverClockOffset: res.clockOffset);
  }

  static Future<List<PayOrderView>> listOrders(
    String baseUrl,
    String accountKey,
  ) async {
    final res = await _call(
      'GET',
      baseUrl,
      '/v2/orders',
      accountKey: accountKey,
    );
    final rawList = res.body['orders'] as List? ?? const [];
    return rawList
        .whereType<Map<String, dynamic>>()
        .map(
          (m) => PayOrderView.fromJson(m, serverClockOffset: res.clockOffset),
        )
        .toList();
  }

  static Future<PayOrderView> claimOrder(
    String baseUrl,
    String accountKey,
    String orderId,
    String note,
  ) async {
    final res = await _call(
      'POST',
      baseUrl,
      '/v2/orders/$orderId/claim',
      accountKey: accountKey,
      jsonBody: {'note': note},
    );
    return PayOrderView.fromJson(res.body, serverClockOffset: res.clockOffset);
  }

  static Future<PayOrderView> extendOrder(
    String baseUrl,
    String accountKey,
    String orderId,
  ) async {
    final res = await _call(
      'POST',
      baseUrl,
      '/v2/orders/$orderId/extend',
      accountKey: accountKey,
    );
    return PayOrderView.fromJson(res.body, serverClockOffset: res.clockOffset);
  }

  static Future<PayOrderView> voidOrder(
    String baseUrl,
    String accountKey,
    String orderId,
  ) async {
    final res = await _call(
      'POST',
      baseUrl,
      '/v2/orders/$orderId/void',
      accountKey: accountKey,
    );
    return PayOrderView.fromJson(res.body, serverClockOffset: res.clockOffset);
  }

  static Future<int> redeemCode(
    String baseUrl,
    String accountKey,
    String code,
  ) async {
    final res = await _call(
      'POST',
      baseUrl,
      '/v2/codes/redeem',
      accountKey: accountKey,
      jsonBody: {'code': code},
    );
    return (res.body['daysAdded'] as num?)?.toInt() ?? 0;
  }
}
