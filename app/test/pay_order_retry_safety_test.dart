import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neverdark/features/pay/pay_controller.dart';

// Order-creation retry safety: the retry (Idempotency-Key) has to survive a
// crash, the created order id has to be stored before that key is dropped, and
// secure-storage failures must reach the UI instead of being swallowed.

class _Call {
  _Call(this.method, this.uri, this.headers, this.body);
  final String method;
  final Uri uri;
  final Map<String, String> headers;
  final String body;

  String? get idempotencyKey => headers['idempotency-key'];
}

class _RetryOverrides extends HttpOverrides {
  _RetryOverrides(this.handler);
  final ({int status, String body}) Function(_Call call) handler;

  @override
  HttpClient createHttpClient(SecurityContext? context) =>
      _MockClient(handler);
}

class _MockClient implements HttpClient {
  _MockClient(this.handler);
  final ({int status, String body}) Function(_Call call) handler;

  @override
  Duration? connectionTimeout;

  @override
  Future<HttpClientRequest> openUrl(String method, Uri url) async =>
      _MockRequest(method, url, handler);

  @override
  void close({bool force = false}) {}

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _MockHeaders implements HttpHeaders {
  final Map<String, String> values = <String, String>{};

  @override
  void set(String name, Object value, {bool preserveHeaderCase = false}) {
    values[name.toLowerCase()] = value.toString();
  }

  @override
  String? value(String name) => values[name.toLowerCase()];

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _MockRequest implements HttpClientRequest {
  _MockRequest(this.method, this.url, this.handler);
  @override
  final String method;
  final Uri url;
  final ({int status, String body}) Function(_Call call) handler;
  @override
  final HttpHeaders headers = _MockHeaders();
  final _buf = <int>[];

  @override
  void add(List<int> data) => _buf.addAll(data);

  @override
  Future<HttpClientResponse> close() async {
    final res = handler(
      _Call(
        method,
        url,
        Map<String, String>.from((headers as _MockHeaders).values),
        utf8.decode(_buf),
      ),
    );
    return _MockResponse(res.status, res.body);
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class _MockResponse extends Stream<List<int>> implements HttpClientResponse {
  _MockResponse(this.statusCode, this.body);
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

/// Secure storage that records every operation in order and can fail selected
/// writes/deletes the way a locked or broken keystore would.
class _RecordingStorage implements FlutterSecureStorage {
  _RecordingStorage({
    this.failWriteKeys = const <String>{},
    this.failDeleteKeys = const <String>{},
  });

  final Set<String> failWriteKeys;
  final Set<String> failDeleteKeys;
  final Map<String, String> values = <String, String>{};
  final List<String> ops = <String>[];

  @override
  Future<String?> read({
    required String key,
    IOSOptions? iOptions,
    AndroidOptions? aOptions,
    LinuxOptions? lOptions,
    WebOptions? webOptions,
    MacOsOptions? mOptions,
    WindowsOptions? wOptions,
  }) async {
    ops.add('read:$key');
    return values[key];
  }

  @override
  Future<void> write({
    required String key,
    required String? value,
    IOSOptions? iOptions,
    AndroidOptions? aOptions,
    LinuxOptions? lOptions,
    WebOptions? webOptions,
    MacOsOptions? mOptions,
    WindowsOptions? wOptions,
  }) async {
    ops.add('write:$key');
    if (failWriteKeys.contains(key)) {
      throw PlatformException(
        code: 'storage_unavailable',
        message: 'keystore is not available',
      );
    }
    if (value == null) {
      values.remove(key);
    } else {
      values[key] = value;
    }
  }

  @override
  Future<void> delete({
    required String key,
    IOSOptions? iOptions,
    AndroidOptions? aOptions,
    LinuxOptions? lOptions,
    WebOptions? webOptions,
    MacOsOptions? mOptions,
    WindowsOptions? wOptions,
  }) async {
    ops.add('delete:$key');
    if (failDeleteKeys.contains(key)) {
      throw PlatformException(
        code: 'storage_unavailable',
        message: 'keystore is not available',
      );
    }
    values.remove(key);
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

const _kOpenOrderId = 'nd_open_pay_order_id';
const _kPendingIdemSig = 'nd_pending_pay_idem_sig';
const _kPendingIdemKey = 'nd_pending_pay_idem_key';

String _orderJson({String id = 'po_retry_1'}) => jsonEncode({
      'id': id,
      'code': 'NV-RETRY-1',
      'plan': '1m',
      'devices': 1,
      'way': 'sbp',
      'network': 'sbp',
      'currency': 'RUB',
      'status': 'created',
      'amount': '149.99',
      'amountMinor': 14999,
      'expiresAt': DateTime.now()
          .toUtc()
          .add(const Duration(minutes: 60))
          .toIso8601String(),
      'canExtend': false,
      'payTo': {'sbp': '0000 1111 2222 3333'},
      'notice': 'test',
    });

Future<PayController> _createOrder(
  _RecordingStorage storage,
  List<_Call> calls, {
  String? idempotencyKey,
  int orderStatus = 201,
}) async {
  late PayController ctrl;
  await HttpOverrides.runWithHttpOverrides(() async {
    ctrl = PayController(storage: storage)
      ..configure(
        baseUrl: 'https://api.example.test',
        accountKey: 'ND-TEST-KEY1-KEY2-RETRY',
      );
    await ctrl.createOrderForTier(
      devices: 1,
      currency: 'RUB',
      method: 'sbp',
      legacyPlan: '1m',
      legacyWay: 'sbp',
      idempotencyKey: idempotencyKey,
    );
  },
      _RetryOverrides((call) {
    calls.add(call);
    if (call.method == 'POST' && call.uri.path == '/v2/orders') {
      return (status: orderStatus, body: _orderJson());
    }
    return (status: 404, body: '{"error":"not_found"}');
  }));
  return ctrl;
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('order id is written before the retry key is cleared', () async {
    final storage = _RecordingStorage();
    final calls = <_Call>[];

    final ctrl = await _createOrder(storage, calls);
    addTearDown(ctrl.dispose);

    expect(calls.where((c) => c.uri.path == '/v2/orders').length, 1);
    expect(ctrl.currentOrder?.id, 'po_retry_1');

    final orderIdIdx = storage.ops.indexOf('write:$_kOpenOrderId');
    final clearIdx = storage.ops.indexOf('delete:$_kPendingIdemKey');
    expect(orderIdIdx, isNonNegative,
        reason: 'the created order id must be persisted');
    expect(clearIdx, isNonNegative,
        reason: 'the retry key must be cleared once the order is saved');
    expect(
      orderIdIdx,
      lessThan(clearIdx),
      reason: 'a crash between the two writes must leave the order id saved, '
          'so the retry key is only dropped after the id is on disk',
    );
    expect(storage.values[_kOpenOrderId], 'po_retry_1');
    expect(storage.values.containsKey(_kPendingIdemKey), isFalse);
  });

  test('a failed retry-key write is surfaced and no order is created',
      () async {
    final storage = _RecordingStorage(
      failWriteKeys: {_kPendingIdemKey},
    );
    final calls = <_Call>[];

    final ctrl = await _createOrder(storage, calls);
    addTearDown(ctrl.dispose);

    expect(calls.where((c) => c.uri.path == '/v2/orders'), isEmpty,
        reason: 'without a persisted retry key an order must not be created');
    expect(ctrl.currentOrder, isNull);
    expect(ctrl.errorReason, 'storage_error');
    expect(ctrl.errorMessage, isNotEmpty);
    expect(ctrl.errorMessage.toLowerCase(), contains('retry key'));
  });

  test('a failed open-order write is surfaced and keeps the retry key',
      () async {
    final storage = _RecordingStorage(
      failWriteKeys: {_kOpenOrderId},
    );
    final calls = <_Call>[];

    final ctrl = await _createOrder(storage, calls);
    addTearDown(ctrl.dispose);

    expect(ctrl.currentOrder?.id, 'po_retry_1');
    expect(ctrl.errorReason, 'storage_error');
    expect(ctrl.errorMessage, isNotEmpty);
    expect(storage.values.containsKey(_kOpenOrderId), isFalse);
    expect(storage.ops.contains('delete:$_kPendingIdemKey'), isFalse,
        reason: 'the retry key must survive so a retry reuses the same order');
    expect(storage.values[_kPendingIdemSig], isNotNull);
  });

  test('a failed retry-key delete is surfaced after the order is created',
      () async {
    final storage = _RecordingStorage(
      failDeleteKeys: {_kPendingIdemKey},
    );
    final calls = <_Call>[];

    final ctrl = await _createOrder(storage, calls);
    addTearDown(ctrl.dispose);

    expect(ctrl.currentOrder?.id, 'po_retry_1');
    expect(storage.values[_kOpenOrderId], 'po_retry_1');
    expect(ctrl.errorReason, 'storage_error');
    expect(ctrl.errorMessage, isNotEmpty);
  });

  test('createOrderForTier forwards the supplied Idempotency-Key to the API',
      () async {
    final storage = _RecordingStorage();
    final calls = <_Call>[];

    final ctrl = await _createOrder(
      storage,
      calls,
      idempotencyKey: 'idem-tier-42',
    );
    addTearDown(ctrl.dispose);

    final post = calls.firstWhere((c) => c.uri.path == '/v2/orders');
    expect(post.method, 'POST');
    expect(post.idempotencyKey, 'idem-tier-42');
    expect(ctrl.currentOrder?.id, 'po_retry_1');
  });
}
