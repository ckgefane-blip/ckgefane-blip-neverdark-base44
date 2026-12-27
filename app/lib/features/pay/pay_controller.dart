import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

import '../../data/pay_api.dart';
import '../../domain/pay_models.dart';

class PayController extends ChangeNotifier {
  /// [storage] exists so tests can inject a failing/recording secure storage;
  /// production always uses the platform keychain.
  PayController({FlutterSecureStorage? storage})
      : _storage = storage ?? const FlutterSecureStorage();

  static const _kOpenOrderId = 'nd_open_pay_order_id';
  static const _kPendingIdemSig = 'nd_pending_pay_idem_sig';
  static const _kPendingIdemKey = 'nd_pending_pay_idem_key';
  final FlutterSecureStorage _storage;

  String baseUrl = '';
  String accountKey = '';

  PayCardResponse? card;
  BlueprintCatalog? bpCatalog;
  BlueprintLinkCode? linkCode;
  PayOrderView? currentOrder;
  List<PayOrderView> recentOrders = const [];
  bool loadingCard = false;
  bool loadingLink = false;
  bool busy = false;
  String errorMessage = '';
  String errorReason = '';

  bool get useBlueprint => false;

  VoidCallback? onOrderActivated;
  final Set<String> _notifiedActiveOrderIds = <String>{};
  String _pendingIdemSig = '';
  String _pendingIdemKey = '';
  Timer? _pollTimer;

  void _notifyIfActivated(PayOrderView ord, {VoidCallback? onActive}) {
    if (ord.status != PayStatus.active) return;
    if (_notifiedActiveOrderIds.add(ord.id)) {
      onActive?.call();
      onOrderActivated?.call();
    }
  }

  String _idemKeyFor(int devices, String currency, String method) {
    final sig = '$accountKey:$devices:$currency:$method';
    if (_pendingIdemSig != sig || _pendingIdemKey.isEmpty) {
      _pendingIdemSig = sig;
      _pendingIdemKey =
          'app-$devices-$currency-$method-${DateTime.now().microsecondsSinceEpoch}';
    }
    return _pendingIdemKey;
  }

  Future<void> clearCompletedOrder() async {
    stopPolling();
    currentOrder = null;
    errorMessage = '';
    errorReason = '';
    _pendingIdemSig = '';
    _pendingIdemKey = '';
    await _storage.delete(key: _kOpenOrderId);
    notifyListeners();
  }

  void configure({required String baseUrl, required String accountKey}) {
    this.baseUrl = baseUrl;
    this.accountKey = accountKey;
  }

  Future<void> loadPaymentCard() async {
    if (baseUrl.isEmpty || accountKey.isEmpty) return;
    loadingCard = true;
    errorMessage = '';
    errorReason = '';
    notifyListeners();
    try {
      card = await PayApi.fetchPaymentCard(baseUrl, accountKey);
    } on PayError catch (e) {
      errorReason = e.reason;
      errorMessage = e.message;
    } finally {
      loadingCard = false;
      notifyListeners();
    }
  }

  Future<void> restoreOpenOrderIfAny() async {
    if (baseUrl.isEmpty || accountKey.isEmpty) return;
    try {
      final savedId = await _storage.read(key: _kOpenOrderId);
      if (savedId != null && savedId.isNotEmpty) {
        final rawId = savedId.startsWith('bp:') ? savedId.substring(3) : savedId;
        final ord = await PayApi.fetchOrder(baseUrl, accountKey, rawId);
        if (ord.status == PayStatus.created ||
            ord.status == PayStatus.claimed ||
            ord.status == PayStatus.partial ||
            ord.status == PayStatus.rejected) {
          currentOrder = ord;
          notifyListeners();
          if (ord.status == PayStatus.claimed) {
            startPolling();
          }
          return;
        }
        _notifyIfActivated(ord);
        await _storage.delete(key: _kOpenOrderId);
      }
    } catch (_) {}
  }

  Future<void> refreshOrders() async {
    if (baseUrl.isEmpty || accountKey.isEmpty) return;
    try {
      recentOrders = await PayApi.listOrders(baseUrl, accountKey);
      notifyListeners();
    } catch (_) {}
  }

  Future<PayOrderView?> createOrderForTier({
    required int devices,
    required String currency,
    required String method,
    required String legacyPlan,
    required String legacyWay,
    String legacyNetwork = '',
    String? idempotencyKey,
  }) async {
    return createOrder(
      plan: legacyPlan,
      way: legacyWay,
      network: legacyNetwork,
      devices: devices,
      idempotencyKey: idempotencyKey,
    );
  }

  Future<PayOrderView?> claimCryptoTx({
    required String txId,
    String senderUid = '',
  }) async {
    final ord = currentOrder;
    if (ord == null) return null;
    return claim(senderUid.isNotEmpty ? '$txId ($senderUid)' : txId);
  }

  Future<BlueprintLinkCode?> requestTelegramLinkCode() async {
    if (baseUrl.isEmpty || accountKey.isEmpty) return null;
    loadingLink = true;
    errorMessage = '';
    errorReason = '';
    notifyListeners();
    try {
      linkCode = await PayApi.createTelegramLinkCode(baseUrl, accountKey);
      return linkCode;
    } on PayError catch (e) {
      errorReason = e.reason;
      errorMessage = e.message;
      return null;
    } finally {
      loadingLink = false;
      notifyListeners();
    }
  }

  /// Returns the retry key to send, or `null` when it could not be persisted.
  /// A `null` result means the caller must not create an order: without a
  /// stored key a retry could charge the user twice. The failure is reported
  /// through [errorMessage]/[errorReason] for the UI.
  Future<String?> _persistentIdemKeyFor(
    String plan,
    String way,
    String network,
    int devices,
  ) async {
    final sig = '$accountKey:$plan:$way:$network:$devices';
    if (_pendingIdemSig == sig && _pendingIdemKey.isNotEmpty) {
      return _pendingIdemKey;
    }
    try {
      final savedSig = await _storage.read(key: _kPendingIdemSig);
      final savedKey = await _storage.read(key: _kPendingIdemKey);
      if (savedSig == sig && savedKey != null && savedKey.isNotEmpty) {
        _pendingIdemSig = sig;
        _pendingIdemKey = savedKey;
        return savedKey;
      }
    } catch (e) {
      // A failed read only costs us the reused key; the fresh key is written
      // below and a failed write is surfaced to the caller instead.
      debugPrint('PayController: read pending idempotency key failed: $e');
    }
    final fresh =
        'v2-$plan-$way-$devices-${DateTime.now().microsecondsSinceEpoch}';
    try {
      await _storage.write(key: _kPendingIdemSig, value: sig);
      await _storage.write(key: _kPendingIdemKey, value: fresh);
    } catch (e) {
      _pendingIdemSig = '';
      _pendingIdemKey = '';
      errorReason = 'storage_error';
      errorMessage = 'Could not save the payment retry key on this device: $e';
      return null;
    }
    _pendingIdemSig = sig;
    _pendingIdemKey = fresh;
    return fresh;
  }

  /// Clears the retry key. Returns `false` when the stored key could not be
  /// removed, so the caller can surface the failure instead of pretending the
  /// key is gone (a stale key makes the next retry reuse the same order).
  Future<bool> _clearPendingIdemKey() async {
    _pendingIdemSig = '';
    _pendingIdemKey = '';
    try {
      await _storage.delete(key: _kPendingIdemSig);
      await _storage.delete(key: _kPendingIdemKey);
      return true;
    } catch (e) {
      debugPrint('PayController: clear pending idempotency key failed: $e');
      return false;
    }
  }

  Future<PayOrderView?> createOrder({
    required String plan,
    required String way,
    String network = '',
    int devices = 0,
    String? idempotencyKey,
  }) async {
    busy = true;
    errorMessage = '';
    errorReason = '';
    notifyListeners();
    try {
      final key = (idempotencyKey != null && idempotencyKey.isNotEmpty)
          ? idempotencyKey
          : await _persistentIdemKeyFor(plan, way, network, devices);
      if (key == null || key.isEmpty) {
        // Storage failure already surfaced via errorMessage/errorReason.
        return null;
      }
      final ord = await PayApi.createOrder(
        baseUrl,
        accountKey,
        plan: plan,
        way: way,
        network: network,
        devices: devices,
        idempotencyKey: key,
      );
      currentOrder = ord;
      // Persist the open order id FIRST and only drop the retry key once that
      // write succeeded: if the app dies in between, a retry must find the
      // created order instead of paying again under a fresh key.
      try {
        await _storage.write(key: _kOpenOrderId, value: ord.id);
      } catch (e) {
        // The order exists on the server, so it is still returned for payment,
        // but the failure is surfaced and the retry key is kept on purpose.
        errorReason = 'storage_error';
        errorMessage =
            'Order created but could not be saved on this device: $e';
        return ord;
      }
      if (!await _clearPendingIdemKey()) {
        // The order id is already saved, so this only means a later retry may
        // reuse the same order; still report it instead of hiding the failure.
        errorReason = 'storage_error';
        errorMessage = 'Order created but the payment retry key could not be '
            'cleared on this device.';
      }
      return ord;
    } on PayError catch (e) {
      errorReason = e.reason;
      errorMessage = e.message;
      // Clear key only on definitive client/policy rejection, keep on timeout/5xx.
      if (e.statusCode >= 400 && e.statusCode < 500 && e.statusCode != 408 && e.statusCode != 429) {
        if (!await _clearPendingIdemKey()) {
          errorMessage =
              '${e.message} (retry key could not be cleared on this device)';
        }
      }
      return null;
    } finally {
      busy = false;
      notifyListeners();
    }
  }

  Future<PayOrderView?> claim(String note) async {
    final ord = currentOrder;
    if (ord == null) return null;
    busy = true;
    errorMessage = '';
    errorReason = '';
    notifyListeners();
    try {
      final updated = await PayApi.claimOrder(
        baseUrl,
        accountKey,
        ord.id,
        note,
      );
      currentOrder = updated;
      startPolling();
      return updated;
    } on PayError catch (e) {
      errorReason = e.reason;
      errorMessage = e.message;
      return null;
    } finally {
      busy = false;
      notifyListeners();
    }
  }

  Future<PayOrderView?> extend() async {
    final ord = currentOrder;
    if (ord == null) return null;
    busy = true;
    errorMessage = '';
    errorReason = '';
    notifyListeners();
    try {
      final updated = await PayApi.extendOrder(baseUrl, accountKey, ord.id);
      currentOrder = updated;
      return updated;
    } on PayError catch (e) {
      errorReason = e.reason;
      errorMessage = e.message;
      return null;
    } finally {
      busy = false;
      notifyListeners();
    }
  }

  Future<bool> cancelOrder() async {
    final ord = currentOrder;
    if (ord == null) return false;
    busy = true;
    notifyListeners();
    try {
      if (ord.isBlueprint) {
        await PayApi.cancelBlueprintOrder(baseUrl, accountKey, ord.id);
      } else {
        await PayApi.voidOrder(baseUrl, accountKey, ord.id);
      }
      await _storage.delete(key: _kOpenOrderId);
      currentOrder = null;
      stopPolling();
      return true;
    } on PayError catch (e) {
      errorReason = e.reason;
      errorMessage = e.message;
      return false;
    } finally {
      busy = false;
      notifyListeners();
    }
  }

  Future<PayOrderView?> checkCurrentOrderStatus({VoidCallback? onActive}) async {
    final ord = currentOrder;
    if (ord == null || baseUrl.isEmpty || accountKey.isEmpty) return null;
    try {
      final fresh = ord.isBlueprint
          ? await PayApi.fetchBlueprintOrder(baseUrl, accountKey, ord.id)
          : await PayApi.fetchOrder(baseUrl, accountKey, ord.id);
      currentOrder = fresh;
      errorMessage = '';
      errorReason = '';
      if (fresh.status == PayStatus.active) {
        stopPolling();
        await _storage.delete(key: _kOpenOrderId);
        _notifyIfActivated(fresh, onActive: onActive);
      } else if (fresh.status == PayStatus.refunded ||
          fresh.status == PayStatus.voided) {
        stopPolling();
        await _storage.delete(key: _kOpenOrderId);
      }
      notifyListeners();
      return fresh;
    } on PayError catch (e) {
      errorReason = e.reason;
      errorMessage = e.message;
      notifyListeners();
      return null;
    }
  }

  void selectOrder(PayOrderView ord) {
    currentOrder = ord;
    notifyListeners();
    if (ord.status == PayStatus.claimed ||
        (ord.isBlueprint && ord.status == PayStatus.created)) {
      startPolling();
    }
  }

  void startPolling({VoidCallback? onActive}) {
    _pollTimer?.cancel();
    _pollTimer = Timer.periodic(const Duration(seconds: 5), (_) async {
      final ord = currentOrder;
      if (ord == null || baseUrl.isEmpty || accountKey.isEmpty) {
        stopPolling();
        return;
      }
      try {
        final fresh = ord.isBlueprint
            ? await PayApi.fetchBlueprintOrder(baseUrl, accountKey, ord.id)
            : await PayApi.fetchOrder(baseUrl, accountKey, ord.id);
        currentOrder = fresh;
        errorMessage = '';
        errorReason = '';
        if (fresh.status == PayStatus.active) {
          stopPolling();
          await _storage.delete(key: _kOpenOrderId);
          _notifyIfActivated(fresh, onActive: onActive);
        } else if (fresh.status == PayStatus.refunded ||
            fresh.status == PayStatus.voided) {
          stopPolling();
          await _storage.delete(key: _kOpenOrderId);
        }
        notifyListeners();
      } on PayError catch (e) {
        if (e.reason == 'network_error') {
          errorReason = e.reason;
          errorMessage = e.message;
          notifyListeners();
        }
      }
    });
  }

  void stopPolling() {
    _pollTimer?.cancel();
    _pollTimer = null;
  }

  Duration remainingFor(PayOrderView ord) {
    final exp = ord.expiresAt;
    if (exp == null) return Duration.zero;
    final serverNow = DateTime.now().toUtc().add(ord.serverClockOffset);
    final diff = exp.toUtc().difference(serverNow);
    return diff.isNegative ? Duration.zero : diff;
  }

  @override
  void dispose() {
    stopPolling();
    super.dispose();
  }
}
