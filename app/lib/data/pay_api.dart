import 'dart:convert';
import 'dart:io';

import '../domain/pay_models.dart';

class PayApi {
  static Future<({dynamic rawBody, Duration clockOffset})> _callRaw(
    String method,
    String baseUrl,
    String path, {
    String? accountKey,
    Map<String, dynamic>? jsonBody,
    Map<String, String>? headers,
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
      if (headers != null) {
        headers.forEach((k, v) => req.headers.set(k, v));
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
      dynamic decoded = <String, dynamic>{};
      if (raw.trim().isNotEmpty) {
        try {
          decoded = jsonDecode(raw);
        } on FormatException {
          if (resp.statusCode >= 400) {
            throw PayError(
              statusCode: resp.statusCode,
              reason: resp.statusCode == 404
                  ? 'not_found'
                  : 'http_${resp.statusCode}',
              message: resp.statusCode == 404
                  ? 'Endpoint not found on server (404).'
                  : 'Server error (HTTP ${resp.statusCode}).',
            );
          }
          throw PayError(
            statusCode: resp.statusCode,
            reason: 'invalid_response',
            message: 'Server returned an unexpected response.',
          );
        }
      }
      if (resp.statusCode >= 400) {
        final m = decoded is Map<String, dynamic> ? decoded : const <String, dynamic>{};
        throw PayError(
          statusCode: resp.statusCode,
          reason: (m['reason'] as String?) ??
              (m['error'] as String?) ??
              'error',
          message: (m['message'] as String?) ??
              (m['error'] as String?) ??
              'Request failed',
        );
      }
      return (rawBody: decoded, clockOffset: offset);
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

  static Future<({Map<String, dynamic> body, Duration clockOffset})> _call(
    String method,
    String baseUrl,
    String path, {
    String? accountKey,
    Map<String, dynamic>? jsonBody,
    Map<String, String>? headers,
  }) async {
    final res = await _callRaw(
      method,
      baseUrl,
      path,
      accountKey: accountKey,
      jsonBody: jsonBody,
      headers: headers,
    );
    final map = res.rawBody is Map<String, dynamic>
        ? res.rawBody as Map<String, dynamic>
        : <String, dynamic>{};
    return (body: map, clockOffset: res.clockOffset);
  }

  static Future<BlueprintCatalog> fetchBlueprintCatalog(String baseUrl) async {
    final res = await _call('GET', baseUrl, '/v1/catalog');
    return BlueprintCatalog.fromJson(res.body);
  }

  static Future<PayOrderView> createBlueprintOrder(
    String baseUrl,
    String accountKey, {
    required int devices,
    required String currency,
    required String method,
    required String idempotencyKey,
    String returnUrl = '',
  }) async {
    final res = await _call(
      'POST',
      baseUrl,
      '/v1/orders',
      accountKey: accountKey,
      headers: {'Idempotency-Key': idempotencyKey},
      jsonBody: {
        'devices': devices,
        'currency': currency,
        'method': method,
        'client': 'app',
        if (returnUrl.isNotEmpty) 'return_url': returnUrl,
      },
    );
    return PayOrderView.fromJson(res.body, serverClockOffset: res.clockOffset);
  }

  static Future<PayOrderView> fetchBlueprintOrder(
    String baseUrl,
    String accountKey,
    String orderId,
  ) async {
    final res = await _call(
      'GET',
      baseUrl,
      '/v1/orders/$orderId',
      accountKey: accountKey,
    );
    return PayOrderView.fromJson(res.body, serverClockOffset: res.clockOffset);
  }

  static Future<List<PayOrderView>> listBlueprintOrders(
    String baseUrl,
    String accountKey,
  ) async {
    final res = await _call(
      'GET',
      baseUrl,
      '/v1/orders',
      accountKey: accountKey,
    );
    final rawList = res.body['orders'] as List? ?? const [];
    return rawList
        .whereType<Map>()
        .map(
          (m) => PayOrderView.fromJson(
            Map<String, dynamic>.from(m),
            serverClockOffset: res.clockOffset,
          ),
        )
        .toList();
  }

  static Future<PayOrderView> cancelBlueprintOrder(
    String baseUrl,
    String accountKey,
    String orderId,
  ) async {
    final res = await _call(
      'POST',
      baseUrl,
      '/v1/orders/$orderId/cancel',
      accountKey: accountKey,
    );
    return PayOrderView.fromJson(res.body, serverClockOffset: res.clockOffset);
  }

  static Future<PayOrderView> claimBlueprintCrypto(
    String baseUrl,
    String accountKey,
    String orderId, {
    required String txId,
    String senderUid = '',
  }) async {
    final res = await _call(
      'POST',
      baseUrl,
      '/v1/orders/$orderId/crypto-claim',
      accountKey: accountKey,
      jsonBody: {
        'txid': txId,
        if (senderUid.isNotEmpty) 'sender_uid': senderUid,
      },
    );
    return PayOrderView.fromJson(res.body, serverClockOffset: res.clockOffset);
  }

  static Future<BlueprintLinkCode> createTelegramLinkCode(
    String baseUrl,
    String accountKey,
  ) async {
    final res = await _call(
      'POST',
      baseUrl,
      '/v1/link/code',
      accountKey: accountKey,
    );
    return BlueprintLinkCode.fromJson(res.body);
  }

  static Future<TelegramLinkStatus> fetchTelegramLinkStatus(
    String baseUrl,
    String accountKey,
  ) async {
    final res = await _call(
      'GET',
      baseUrl,
      '/v1/link/status',
      accountKey: accountKey,
    );
    return TelegramLinkStatus.fromJson(res.body);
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
    int devices = 0,
    String idempotencyKey = '',
  }) async {
    final res = await _call(
      'POST',
      baseUrl,
      '/v2/orders',
      accountKey: accountKey,
      headers: idempotencyKey.isNotEmpty
          ? {'Idempotency-Key': idempotencyKey}
          : null,
      jsonBody: {
        'plan': plan,
        'way': way,
        if (network.isNotEmpty) 'network': network,
        if (devices > 0) 'devices': devices,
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
    final res = await _callRaw(
      'GET',
      baseUrl,
      '/v2/orders',
      accountKey: accountKey,
    );
    final rawList = res.rawBody is List
        ? res.rawBody as List
        : (res.rawBody is Map ? (res.rawBody['orders'] as List? ?? const []) : const []);
    return rawList
        .whereType<Map>()
        .map(
          (m) => PayOrderView.fromJson(
            Map<String, dynamic>.from(m),
            serverClockOffset: res.clockOffset,
          ),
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
