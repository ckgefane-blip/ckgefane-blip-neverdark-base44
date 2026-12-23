import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

import '../../data/pay_api.dart';
import '../../domain/pay_models.dart';

class PayController extends ChangeNotifier {
  static const _storage = FlutterSecureStorage();
  static const _kOpenOrderId = 'nd_open_pay_order_id';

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

  bool get useBlueprint => bpCatalog?.paymentsV2Enabled == true;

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
      try {
        bpCatalog = await PayApi.fetchBlueprintCatalog(baseUrl);
      } catch (_) {}
      try {
        card = await PayApi.fetchPaymentCard(baseUrl, accountKey);
      } on PayError catch (e) {
        if (bpCatalog == null) {
          errorReason = e.reason;
          errorMessage = e.message;
        }
      }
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
        PayOrderView ord;
        if (savedId.startsWith('bp:') || !savedId.startsWith('po_')) {
          final rawId = savedId.startsWith('bp:') ? savedId.substring(3) : savedId;
          try {
            ord = await PayApi.fetchBlueprintOrder(baseUrl, accountKey, rawId);
          } catch (_) {
            ord = await PayApi.fetchOrder(baseUrl, accountKey, rawId);
          }
        } else {
          ord = await PayApi.fetchOrder(baseUrl, accountKey, savedId);
        }
        if (ord.status == PayStatus.created ||
            ord.status == PayStatus.claimed ||
            ord.status == PayStatus.partial ||
            ord.status == PayStatus.rejected) {
          currentOrder = ord;
          notifyListeners();
          if (ord.status == PayStatus.claimed ||
              (ord.isBlueprint && ord.status == PayStatus.created)) {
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
      recentOrders = useBlueprint
          ? await PayApi.listBlueprintOrders(baseUrl, accountKey)
          : await PayApi.listOrders(baseUrl, accountKey);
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
    if (useBlueprint) {
      busy = true;
      errorMessage = '';
      errorReason = '';
      notifyListeners();
      try {
        final key =
            idempotencyKey ?? _idemKeyFor(devices, currency, method);
        final ord = await PayApi.createBlueprintOrder(
          baseUrl,
          accountKey,
          devices: devices,
          currency: currency,
          method: method,
          idempotencyKey: key,
        );
        _pendingIdemSig = '';
        _pendingIdemKey = '';
        currentOrder = ord;
        await _storage.write(key: _kOpenOrderId, value: 'bp:${ord.id}');
        if (ord.checkoutType == 'url') {
          startPolling();
        }
        return ord;
      } on PayError catch (e) {
        errorReason = e.reason;
        errorMessage = e.message;
        return null;
      } finally {
        busy = false;
        notifyListeners();
      }
    }
    return createOrder(plan: legacyPlan, way: legacyWay, network: legacyNetwork);
  }

  Future<PayOrderView?> claimCryptoTx({
    required String txId,
    String senderUid = '',
  }) async {
    final ord = currentOrder;
    if (ord == null) return null;
    if (!ord.isBlueprint) {
      return claim(senderUid.isNotEmpty ? '$txId ($senderUid)' : txId);
    }
    busy = true;
    errorMessage = '';
    errorReason = '';
    notifyListeners();
    try {
      final updated = await PayApi.claimBlueprintCrypto(
        baseUrl,
        accountKey,
        ord.id,
        txId: txId,
        senderUid: senderUid,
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

  Future<PayOrderView?> createOrder({
    required String plan,
    required String way,
    String network = '',
  }) async {
    busy = true;
    errorMessage = '';
    errorReason = '';
    notifyListeners();
    try {
      final ord = await PayApi.createOrder(
        baseUrl,
        accountKey,
        plan: plan,
        way: way,
        network: network,
      );
      currentOrder = ord;
      await _storage.write(key: _kOpenOrderId, value: ord.id);
      return ord;
    } on PayError catch (e) {
      errorReason = e.reason;
      errorMessage = e.message;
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
