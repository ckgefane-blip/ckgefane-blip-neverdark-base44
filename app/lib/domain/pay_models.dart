enum PayStatus {
  created,
  claimed,
  partial,
  active,
  expired,
  rejected,
  refunded,
  voided;

  static PayStatus parse(String? raw) {
    switch (raw) {
      case 'created':
        return PayStatus.created;
      case 'claimed':
        return PayStatus.claimed;
      case 'partial':
        return PayStatus.partial;
      case 'active':
        return PayStatus.active;
      case 'expired':
        return PayStatus.expired;
      case 'rejected':
        return PayStatus.rejected;
      case 'refunded':
        return PayStatus.refunded;
      case 'void':
      case 'voided':
        return PayStatus.voided;
      default:
        return PayStatus.created;
    }
  }
}

class PayError implements Exception {
  final int statusCode;
  final String reason;
  final String message;

  const PayError({
    required this.statusCode,
    required this.reason,
    required this.message,
  });

  @override
  String toString() => message.isNotEmpty ? message : reason;
}

class PayCardPlan {
  final String plan; // 1m | 3m | 12m
  final int days;
  final Map<String, String>
      amounts; // way -> display amount (e.g. "3", "280.00", "4750")

  const PayCardPlan({
    required this.plan,
    required this.days,
    required this.amounts,
  });
}

class PayCardResponse {
  final List<String> waysOn;
  final Map<String, Map<String, String>>
      prices; // plan -> way -> formatted base string
  final Map<String, List<String>> networks; // usdt -> ["bybit_uid"]

  const PayCardResponse({
    required this.waysOn,
    required this.prices,
    required this.networks,
  });

  factory PayCardResponse.fromJson(Map<String, dynamic> json) {
    final ways = <String>[];
    final pricesOut = <String, Map<String, String>>{};
    final waysVal = json['ways'];
    if (waysVal is Map) {
      for (final wEntry in waysVal.entries) {
        final way = wEntry.key.toString();
        ways.add(way);
        if (wEntry.value is Map && (wEntry.value as Map)['prices'] is Map) {
          final pMap = (wEntry.value as Map)['prices'] as Map;
          for (final pEntry in pMap.entries) {
            final plan = pEntry.key.toString();
            pricesOut.putIfAbsent(plan, () => <String, String>{})[way] =
                pEntry.value.toString();
          }
        }
      }
      // Stable display order: usdt, sbp, ngn
      const order = ['usdt', 'sbp', 'ngn'];
      ways.sort((a, b) {
        final ia = order.indexOf(a);
        final ib = order.indexOf(b);
        return (ia == -1 ? 99 : ia).compareTo(ib == -1 ? 99 : ib);
      });
    } else if (waysVal is List) {
      ways.addAll(waysVal.map((e) => e.toString()));
      final pRaw = json['prices'] as Map? ?? const {};
      for (final entry in pRaw.entries) {
        final inner = <String, String>{};
        if (entry.value is Map) {
          for (final w in (entry.value as Map).entries) {
            inner[w.key.toString()] = w.value.toString();
          }
        }
        pricesOut[entry.key.toString()] = inner;
      }
    }
    final netsOut = <String, List<String>>{};
    final nRaw = json['networks'] as Map? ?? const {};
    for (final entry in nRaw.entries) {
      if (entry.value is List) {
        netsOut[entry.key.toString()] =
            (entry.value as List).map((e) => e.toString()).toList();
      }
    }
    return PayCardResponse(waysOn: ways, prices: pricesOut, networks: netsOut);
  }
}

class PayOrderView {
  final String id;
  final String code;
  final String plan;
  final int days;
  final String way;
  final String network;
  final String currency;
  final PayStatus status;
  final String amount;
  final int amountMinor;
  final DateTime? expiresAt;
  final bool canExtend;
  final Map<String, String> payTo;
  final String notice;
  final String shortfallAmount;
  final String rejectReason;
  final DateTime? endsAt;
  final Duration serverClockOffset;

  const PayOrderView({
    required this.id,
    required this.code,
    required this.plan,
    required this.days,
    required this.way,
    required this.network,
    required this.currency,
    required this.status,
    required this.amount,
    required this.amountMinor,
    required this.expiresAt,
    required this.canExtend,
    required this.payTo,
    required this.notice,
    required this.shortfallAmount,
    required this.rejectReason,
    required this.endsAt,
    required this.serverClockOffset,
  });

  factory PayOrderView.fromJson(
    Map<String, dynamic> json, {
    Duration serverClockOffset = Duration.zero,
  }) {
    final payToMap = <String, String>{};
    if (json['payTo'] is Map) {
      for (final e in (json['payTo'] as Map).entries) {
        payToMap[e.key.toString()] = e.value.toString();
      }
    }
    return PayOrderView(
      id: (json['id'] as String?) ?? '',
      code: (json['code'] as String?) ?? '',
      plan: (json['plan'] as String?) ?? '1m',
      days: (json['days'] as num?)?.toInt() ?? 30,
      way: (json['way'] as String?) ?? 'usdt',
      network: (json['network'] as String?) ?? '',
      currency: (json['currency'] as String?) ?? 'USDT',
      status: PayStatus.parse(json['status'] as String?),
      amount: (json['amount'] as String?) ?? '',
      amountMinor: (json['amountMinor'] as num?)?.toInt() ?? 0,
      expiresAt: json['expiresAt'] is String
          ? DateTime.tryParse(json['expiresAt'] as String)
          : null,
      canExtend: json['canExtend'] == true,
      payTo: payToMap,
      notice: (json['notice'] as String?) ??
          'Pay only to the details shown in this app. We never change payment details in chat.',
      shortfallAmount: (json['shortfallAmount'] as String?) ?? '',
      rejectReason: (json['rejectReason'] as String?) ?? '',
      endsAt: json['endsAt'] is String
          ? DateTime.tryParse(json['endsAt'] as String)
          : null,
      serverClockOffset: serverClockOffset,
    );
  }
}
