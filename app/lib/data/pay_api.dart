// LAB-BUILD STUB (2026-12-05) — NOT production code.
//
// `lib/data/pay_api.dart` was MISSING from Codex's source handoff zip
// (the snapshot's `lib/data/` directory does not exist at all), so the
// Dart code does not compile as-is. This file restores only the API
// surface the callers use (`lib/features/pay/pay_controller.dart` and
// `lib/ui/app.dart`), with signatures derived from those call sites.
// Every method throws UnimplementedError: the NEXUS lab app never opens
// the Flutter UI (debug entry point is NexusLabActivity) and never makes
// a payment. If anything ever calls these, it fails loudly instead of
// faking a payment. The real file must come from the production tree
// (build 39) when the repo is available — do NOT ship this stub in a
// production build.

import '../domain/pay_models.dart';

class PayApi {
  static Future<PayCardResponse> fetchPaymentCard(
    String baseUrl,
    String accountKey,
  ) {
    throw UnimplementedError('PayApi stub — real implementation is in the production tree');
  }

  static Future<PayOrderView> fetchOrder(
    String baseUrl,
    String accountKey,
    String orderId,
  ) {
    throw UnimplementedError('PayApi stub — real implementation is in the production tree');
  }

  static Future<List<PayOrderView>> listOrders(
    String baseUrl,
    String accountKey,
  ) {
    throw UnimplementedError('PayApi stub — real implementation is in the production tree');
  }

  static Future<PayOrderView> createOrder(
    String baseUrl,
    String accountKey, {
    required String plan,
    required String way,
    String network = '',
  }) {
    throw UnimplementedError('PayApi stub — real implementation is in the production tree');
  }

  static Future<PayOrderView> claimOrder(
    String baseUrl,
    String accountKey,
    String orderId,
    String note,
  ) {
    throw UnimplementedError('PayApi stub — real implementation is in the production tree');
  }

  static Future<PayOrderView> extendOrder(
    String baseUrl,
    String accountKey,
    String orderId,
  ) {
    throw UnimplementedError('PayApi stub — real implementation is in the production tree');
  }

  static Future<void> voidOrder(
    String baseUrl,
    String accountKey,
    String orderId,
  ) {
    throw UnimplementedError('PayApi stub — real implementation is in the production tree');
  }

  static Future<int> redeemCode(
    String baseUrl,
    String accountKey,
    String code,
  ) {
    throw UnimplementedError('PayApi stub — real implementation is in the production tree');
  }
}
