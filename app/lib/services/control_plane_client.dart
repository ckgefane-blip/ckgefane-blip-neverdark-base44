import 'dart:convert';
import 'dart:io';
import 'dart:math';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

/// Persists Account Key, Control-Plane URL, and Server Endpoint locally
/// and communicates with the NEVERDARK Go Control Plane over HTTP/HTTPS.
class ControlPlaneClient {
  static const bool isDev =
      String.fromEnvironment('ENV', defaultValue: 'dev') == 'dev';
  static const String defaultBaseUrl = String.fromEnvironment(
    'CONTROL_PLANE_URL',
    defaultValue: isDev ? 'http://192.168.1.68:8080' : 'https://api.otsi.cc',
  );
  static const _storage = FlutterSecureStorage();

  static const _kAccountKey = 'nd_account_key';
  static const _kDeviceId = 'nd_device_id';
  static const _kBaseUrl = 'nd_control_plane_url';
  static const _kServerConfig = 'nd_server_config';
  static const _kEndpointLabel = 'nd_endpoint_label';
  static const _kOnboardingDone = 'nd_onboarding_done';

  static String _generateLocalKey() {
    const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZ23456789';
    final rng = Random.secure();
    String grp() => List.generate(4, (_) => chars[rng.nextInt(chars.length)]).join();
    return 'ND-${grp()}-${grp()}-${grp()}-${grp()}';
  }

  static Future<Map<String, String?>> loadLocalState() async {
    try {
      var key = await _storage.read(key: _kAccountKey);
      if (key == null || key.isEmpty) {
        key = _generateLocalKey();
        await _storage.write(key: _kAccountKey, value: key);
      }
      var devId = await _storage.read(key: _kDeviceId);
      if (devId == null || devId.isEmpty) {
        devId = 'dev_${DateTime.now().millisecondsSinceEpoch.toRadixString(36)}';
        await _storage.write(key: _kDeviceId, value: devId);
      }
      final storedUrl = await _storage.read(key: _kBaseUrl);
      final useDefault = storedUrl == null ||
          storedUrl.isEmpty ||
          storedUrl == 'http://127.0.0.1:8080' ||
          storedUrl == 'http://192.168.1.68:8080' ||
          (!isDev && !storedUrl.startsWith('https://'));
      final baseUrl = useDefault ? defaultBaseUrl : storedUrl;
      final serverConfig = await _storage.read(key: _kServerConfig);
      final endpointLabel = await _storage.read(key: _kEndpointLabel);
      final onboardingDone = await _storage.read(key: _kOnboardingDone);
      return {
        'accountKey': key,
        'deviceId': devId,
        'baseUrl': baseUrl,
        'serverConfig': serverConfig,
        'endpointLabel': endpointLabel,
        'onboardingDone': onboardingDone,
      };
    } catch (_) {
      return const {};
    }
  }

  static Future<void> saveAccountKey(String key) async {
    try {
      await _storage.write(key: _kAccountKey, value: key);
    } catch (_) {}
  }

  static Future<void> saveBaseUrl(String url) async {
    try {
      await _storage.write(key: _kBaseUrl, value: url.trim());
    } catch (_) {}
  }

  static Future<void> saveServerConfig(String raw, String label) async {
    try {
      await _storage.write(key: _kServerConfig, value: raw);
      await _storage.write(key: _kEndpointLabel, value: label);
    } catch (_) {}
  }

  static Future<void> setOnboardingDone(bool done) async {
    try {
      await _storage.write(key: _kOnboardingDone, value: done ? 'true' : 'false');
    } catch (_) {}
  }

  static const _kLastSeenAppVersion = 'nd_last_seen_app_version';

  /// The "version+build" the "What's new" sheet was last shown for (or
  /// recorded silently on first launch). Null when nothing was recorded yet.
  static Future<String?> loadLastSeenAppVersion() async {
    try {
      return await _storage.read(key: _kLastSeenAppVersion);
    } catch (_) {
      return null;
    }
  }

  static Future<void> saveLastSeenAppVersion(String version) async {
    try {
      await _storage.write(key: _kLastSeenAppVersion, value: version);
    } catch (_) {}
  }

  static Future<void> wipeLocal() async {
    try {
      await _storage.deleteAll();
    } catch (_) {}
  }

  static Future<Map<String, dynamic>> _request(
    String method,
    String baseUrl,
    String path, {
    Map<String, String>? headers,
    Map<String, dynamic>? body,
  }) async {
    final cleanBase = baseUrl.trim().replaceAll(RegExp(r'/+$'), '');
    if (cleanBase.isEmpty) {
      return {'_ok': false, 'error': 'Control plane URL not configured'};
    }
    final client = HttpClient()..connectionTimeout = const Duration(seconds: 6);
    try {
      final uri = Uri.parse('$cleanBase$path');
      final req = await client.openUrl(method, uri);
      req.headers.set(HttpHeaders.contentTypeHeader, 'application/json');
      headers?.forEach((k, v) => req.headers.set(k, v));
      if (body != null) {
        req.write(jsonEncode(body));
      }
      final resp = await req.close();
      final text = await resp.transform(utf8.decoder).join();
      Map<String, dynamic> decoded = {};
      try {
        final raw = jsonDecode(text);
        if (raw is Map<String, dynamic>) decoded = raw;
      } catch (_) {}
      decoded['_status'] = resp.statusCode;
      decoded['_ok'] = resp.statusCode >= 200 && resp.statusCode < 300;
      return decoded;
    } catch (e) {
      return {'_ok': false, 'error': e.toString()};
    } finally {
      client.close(force: true);
    }
  }

  static Future<Map<String, dynamic>> fetchCheckoutCatalog(String baseUrl) =>
      _request('GET', baseUrl, '/v3/checkout/catalog');

  static Future<Map<String, dynamic>> latestCheckoutOrder(
    String baseUrl,
    String accountKey,
  ) => _request('GET', baseUrl, '/v3/checkout/orders/latest',
      headers: {'X-Account-Key': accountKey});

  static Future<Map<String, dynamic>> createCheckoutOrder(
    String baseUrl,
    String accountKey,
    int devices,
  ) => _request('POST', baseUrl, '/v3/checkout/orders',
      headers: {'X-Account-Key': accountKey},
      body: {'devices': devices, 'currency': 'RUB'});

  static Future<Map<String, dynamic>> simulateCheckoutPayment(
    String baseUrl,
    String accountKey,
    String orderId,
  ) => _request('POST', baseUrl,
      '/v3/checkout/orders/${Uri.encodeComponent(orderId)}/simulate',
      headers: {'X-Account-Key': accountKey});

  static Future<Map<String, dynamic>> registerAccount(
    String baseUrl,
    String deviceId,
  ) =>
      _request('POST', baseUrl, '/v1/accounts/register', body: {
        'deviceId': deviceId,
        'deviceName': 'Android Phone',
        'platform': 'android',
      });

  static Future<Map<String, dynamic>> fetchAccount(
    String baseUrl,
    String accountKey,
    String deviceId,
  ) =>
      _request('GET', baseUrl, '/v1/accounts/me', headers: {
        'X-Account-Key': accountKey,
        'X-Device-Id': deviceId,
        'X-Device-Name': 'Android Phone',
        'X-Platform': 'android',
      });

  static Future<Map<String, dynamic>> removeDevice(
    String baseUrl,
    String accountKey,
    String deviceId,
  ) =>
      _request('POST', baseUrl, '/v1/accounts/devices',
          headers: {'X-Account-Key': accountKey}, body: {'deviceId': deviceId});

  static Future<Map<String, dynamic>> redeemGift(
    String baseUrl,
    String accountKey,
    String code,
  ) =>
      _request('POST', baseUrl, '/v1/gifts/redeem',
          headers: {'X-Account-Key': accountKey}, body: {'code': code});

  static Future<Map<String, dynamic>> createCheckout(
    String baseUrl,
    String accountKey,
    String planCode,
    String currency,
  ) =>
      _request('POST', baseUrl, '/v1/payments/checkout',
          headers: {'X-Account-Key': accountKey},
          body: {'planCode': planCode, 'currency': currency});

  static Future<Map<String, dynamic>> verifyOrder(
    String baseUrl,
    String orderId,
  ) =>
      _request('POST', baseUrl, '/v1/payments/verify', body: {'orderId': orderId});

  static Future<Map<String, dynamic>> fetchOrder(
    String baseUrl,
    String orderId,
  ) =>
      _request('GET', baseUrl, '/v1/payments/orders?id=${Uri.encodeComponent(orderId)}');

  static Future<Map<String, dynamic>> createDirectCryptoOrder(
    String baseUrl,
    String accountKey,
    String planCode,
  ) =>
      _request('POST', baseUrl, '/v1/payments/direct-crypto',
          headers: {'X-Account-Key': accountKey},
          body: {'planCode': planCode});

  static Future<Map<String, dynamic>> createDirectSbpOrder(
    String baseUrl,
    String accountKey,
    String planCode,
  ) =>
      _request('POST', baseUrl, '/v1/payments/direct-sbp',
          headers: {'X-Account-Key': accountKey},
          body: {'planCode': planCode});

  static Future<Map<String, dynamic>> createDirectNgnOrder(
    String baseUrl,
    String accountKey,
    String planCode,
  ) =>
      _request('POST', baseUrl, '/v1/payments/direct-ngn',
          headers: {'X-Account-Key': accountKey},
          body: {'planCode': planCode});

  static Future<Map<String, dynamic>> markOrderPaid(
    String baseUrl,
    String orderId,
    String note,
  ) =>
      _request('POST', baseUrl, '/v1/payments/mark-paid',
          body: {'orderId': orderId, 'note': note});

  static Future<Map<String, dynamic>> verifyTx(
    String baseUrl,
    String orderId,
    String network,
    String txHash,
  ) =>
      _request('POST', baseUrl, '/v1/payments/verify-tx', body: {
        'orderId': orderId,
        'network': network,
        'txHash': txHash,
      });

  /// Public server list (names and countries, no addresses). Works without a plan.
  static Future<Map<String, dynamic>> fetchServers(String baseUrl) =>
      _request('GET', baseUrl, '/v1/servers');

  static Future<Map<String, dynamic>> fetchNodes(
    String baseUrl,
    String accountKey,
  ) =>
      _request('GET', baseUrl, '/v1/nodes', headers: {'X-Account-Key': accountKey});

  static Future<void> reportWeather(
    String baseUrl,
    String countryCode,
    String status,
    int latencyMs,
  ) async {
    if (baseUrl.trim().isEmpty) return;
    await _request('POST', baseUrl, '/v1/weather/report', body: {
      'countryCode': countryCode,
      'status': status,
      'latencyMs': latencyMs,
    });
  }

  static Future<Map<String, dynamic>> fetchSignedPolicy(String baseUrl) =>
      _request('GET', baseUrl, '/v1/policy');

  static Future<Map<String, dynamic>> registerSession(
    String baseUrl, {
    required String accountKey,
    required String deviceId,
    required String countryCode,
    required String rung,
  }) =>
      _request('POST', baseUrl, '/v1/sessions/register',
          headers: {'X-Account-Key': accountKey},
          body: {
            'deviceId': deviceId,
            'countryCode': countryCode,
            'rung': rung,
          });

  static Future<Map<String, dynamic>> heartbeatSession(
    String baseUrl, {
    required String sessionId,
    required int rxBytes,
    required int txBytes,
  }) =>
      _request('POST', baseUrl, '/v1/sessions/heartbeat', body: {
        'sessionId': sessionId,
        'rxBytes': rxBytes,
        'txBytes': txBytes,
      });

  static Future<Map<String, dynamic>> closeSession(
    String baseUrl, {
    required String sessionId,
    required int rxBytes,
    required int txBytes,
  }) =>
      _request('POST', baseUrl, '/v1/sessions/close', body: {
        'sessionId': sessionId,
        'rxBytes': rxBytes,
        'txBytes': txBytes,
      });

  static Future<void> postTelemetry(
    String baseUrl, {
    required String accountKey,
    required String deviceId,
    required String eventType,
    required String countryCode,
    required String rung,
    required String errorCode,
    required int rttMs,
  }) async {
    if (baseUrl.trim().isEmpty) return;
    await _request('POST', baseUrl, '/v1/telemetry',
        headers: {'X-Account-Key': accountKey},
        body: {
          'deviceId': deviceId,
          'eventType': eventType,
          'countryCode': countryCode,
          'rung': rung,
          'errorCode': errorCode,
          'rttMs': rttMs,
        });
  }
}
