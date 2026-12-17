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
  PayOrderView? currentOrder;
  List<PayOrderView> recentOrders = const [];
  bool loadingCard = false;
  bool busy = false;
  String errorMessage = '';
  String errorReason = '';

  Timer? _pollTimer;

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
        final ord = await PayApi.fetchOrder(baseUrl, accountKey, savedId);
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
      await PayApi.voidOrder(baseUrl, accountKey, ord.id);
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

  void selectOrder(PayOrderView ord) {
    currentOrder = ord;
    notifyListeners();
    if (ord.status == PayStatus.claimed) {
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
        final fresh = await PayApi.fetchOrder(baseUrl, accountKey, ord.id);
        currentOrder = fresh;
        errorMessage = '';
        errorReason = '';
        if (fresh.status == PayStatus.active) {
          stopPolling();
          await _storage.delete(key: _kOpenOrderId);
          onActive?.call();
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
