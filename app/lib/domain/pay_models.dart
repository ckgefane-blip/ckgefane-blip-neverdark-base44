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
      case 'AWAITING_PAYMENT':
        return PayStatus.created;
      case 'claimed':
      case 'PAID_ELIGIBLE':
        return PayStatus.claimed;
      case 'partial':
      case 'NEEDS_REVIEW':
        return PayStatus.partial;
      case 'active':
      case 'FULFILLED':
        return PayStatus.active;
      case 'expired':
      case 'EXPIRED':
        return PayStatus.expired;
      case 'rejected':
      case 'FAILED':
        return PayStatus.rejected;
      case 'refunded':
      case 'REFUNDED':
        return PayStatus.refunded;
      case 'void':
      case 'voided':
      case 'CANCELLED':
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
  final Map<String, Map<String, Map<String, String>>>
      tierPrices; // devices -> plan -> way -> formatted base string
  final List<Map<String, dynamic>> tiers;
  final Map<String, int> minorUnitDigits;

  const PayCardResponse({
    required this.waysOn,
    required this.prices,
    required this.networks,
    this.tierPrices = const {},
    this.tiers = const [],
    this.minorUnitDigits = const {'RUB': 2, 'USDT': 6, 'NGN': 0},
  });

  String? tierPriceFor(int devices, String plan, String way) {
    return tierPrices['$devices']?[plan]?[way];
  }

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
    final tiersOut = <Map<String, dynamic>>[];
    if (json['tiers'] is List) {
      for (final item in (json['tiers'] as List)) {
        if (item is Map) {
          tiersOut.add(Map<String, dynamic>.from(item));
        }
      }
    }
    final digitsOut = <String, int>{'RUB': 2, 'USDT': 6, 'NGN': 0};
    if (json['minorUnitDigits'] is Map) {
      for (final e in (json['minorUnitDigits'] as Map).entries) {
        if (e.value is int) {
          digitsOut[e.key.toString()] = e.value as int;
        }
      }
    }
    final tierPricesOut = <String, Map<String, Map<String, String>>>{};
    if (json['tierPrices'] is Map) {
      for (final dEntry in (json['tierPrices'] as Map).entries) {
        if (dEntry.value is! Map) continue;
        final byPlan = <String, Map<String, String>>{};
        for (final pEntry in (dEntry.value as Map).entries) {
          if (pEntry.value is! Map) continue;
          final byWay = <String, String>{};
          for (final wEntry in (pEntry.value as Map).entries) {
            byWay[wEntry.key.toString()] = wEntry.value.toString();
          }
          byPlan[pEntry.key.toString()] = byWay;
        }
        tierPricesOut[dEntry.key.toString()] = byPlan;
      }
    }
    return PayCardResponse(
      waysOn: ways,
      prices: pricesOut,
      networks: netsOut,
      tierPrices: tierPricesOut,
      tiers: tiersOut,
      minorUnitDigits: digitsOut,
    );
  }
}

class BlueprintPlan {
  final int devices;
  final int periodDays;
  final Map<String, String> prices;

  const BlueprintPlan({
    required this.devices,
    required this.periodDays,
    required this.prices,
  });

  factory BlueprintPlan.fromJson(Map<String, dynamic> json) {
    final pricesMap = <String, String>{};
    if (json['prices'] is Map) {
      for (final e in (json['prices'] as Map).entries) {
        pricesMap[e.key.toString()] = e.value.toString();
      }
    }
    return BlueprintPlan(
      devices: (json['devices'] as num?)?.toInt() ?? 1,
      periodDays: (json['period_days'] as num?)?.toInt() ?? 30,
      prices: pricesMap,
    );
  }
}

class BlueprintCurrencyConfig {
  final bool enabled;
  final List<String> methods;

  const BlueprintCurrencyConfig({
    required this.enabled,
    required this.methods,
  });

  factory BlueprintCurrencyConfig.fromJson(Map<String, dynamic> json) {
    final raw = json['methods'] as List? ?? const [];
    return BlueprintCurrencyConfig(
      enabled: json['enabled'] == true,
      methods: raw.map((e) => e.toString()).toList(),
    );
  }
}

class BlueprintCatalog {
  final int version;
  final bool paymentsV2Enabled;
  final bool starsEnabled;
  final List<BlueprintPlan> plans;
  final Map<String, BlueprintCurrencyConfig> currencies;

  const BlueprintCatalog({
    required this.version,
    required this.paymentsV2Enabled,
    required this.starsEnabled,
    required this.plans,
    required this.currencies,
  });

  factory BlueprintCatalog.fromJson(Map<String, dynamic> json) {
    final plansList = (json['plans'] as List? ?? const [])
        .whereType<Map>()
        .map((m) => BlueprintPlan.fromJson(Map<String, dynamic>.from(m)))
        .toList();
    final curMap = <String, BlueprintCurrencyConfig>{};
    if (json['currencies'] is Map) {
      for (final e in (json['currencies'] as Map).entries) {
        if (e.value is Map) {
          curMap[e.key.toString()] = BlueprintCurrencyConfig.fromJson(
            Map<String, dynamic>.from(e.value as Map),
          );
        }
      }
    }
    final starsMap = json['stars'] as Map?;
    return BlueprintCatalog(
      version: (json['version'] as num?)?.toInt() ?? 0,
      paymentsV2Enabled: json['payments_v2_enabled'] == true,
      starsEnabled: starsMap?['enabled'] == true,
      plans: plansList,
      currencies: curMap,
    );
  }
}

class BlueprintLinkCode {
  final String code;
  final int expiresInSeconds;
  final String botUsername;
  final DateTime createdAt;

  const BlueprintLinkCode({
    required this.code,
    required this.expiresInSeconds,
    this.botUsername = 'neverdark_vpn_bot',
    required this.createdAt,
  });

  factory BlueprintLinkCode.fromJson(Map<String, dynamic> json) {
    final rawBot = ((json['bot_username'] as String?) ?? 'neverdark_vpn_bot')
        .replaceFirst(RegExp(r'^@'), '')
        .trim();
    return BlueprintLinkCode(
      code: (json['code'] as String?) ?? '',
      expiresInSeconds: (json['expires_in_seconds'] as num?)?.toInt() ?? 600,
      botUsername: rawBot.isEmpty ? 'neverdark_vpn_bot' : rawBot,
      createdAt: DateTime.now(),
    );
  }
}

class TelegramLinkStatus {
  final bool linked;
  final int? telegramId;
  final String botUsername;
  final bool unlinkAvailable;
  final int pendingExpiresInSeconds;

  const TelegramLinkStatus({
    required this.linked,
    this.telegramId,
    this.botUsername = 'neverdark_vpn_bot',
    this.unlinkAvailable = false,
    this.pendingExpiresInSeconds = 0,
  });

  factory TelegramLinkStatus.fromJson(Map<String, dynamic> json) {
    final rawBot = ((json['bot_username'] as String?) ?? 'neverdark_vpn_bot')
        .replaceFirst(RegExp(r'^@'), '')
        .trim();
    return TelegramLinkStatus(
      linked: json['linked'] == true,
      telegramId: (json['telegram_id'] as num?)?.toInt(),
      botUsername: rawBot.isEmpty ? 'neverdark_vpn_bot' : rawBot,
      unlinkAvailable: json['unlink_available'] == true,
      pendingExpiresInSeconds:
          (json['pending_expires_in_seconds'] as num?)?.toInt() ?? 0,
    );
  }
}

class PayOrderView {
  final String id;
  final String code;
  final String plan;
  final int days;
  final int devices;
  final String way;
  final String method;
  final String network;
  final String currency;
  final PayStatus status;
  final String rawState;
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
  final bool isBlueprint;
  final String checkoutType;
  final String checkoutUrl;
  final String txId;
  final String senderUid;

  const PayOrderView({
    required this.id,
    required this.code,
    required this.plan,
    required this.days,
    this.devices = 1,
    required this.way,
    this.method = '',
    required this.network,
    required this.currency,
    required this.status,
    this.rawState = '',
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
    this.isBlueprint = false,
    this.checkoutType = '',
    this.checkoutUrl = '',
    this.txId = '',
    this.senderUid = '',
  });

  factory PayOrderView.fromJson(
    Map<String, dynamic> json, {
    Duration serverClockOffset = Duration.zero,
  }) {
    final isBp = json.containsKey('order_id') || json.containsKey('state');
    final payToMap = <String, String>{};
    if (json['payTo'] is Map) {
      for (final e in (json['payTo'] as Map).entries) {
        payToMap[e.key.toString()] = e.value.toString();
      }
    }
    var checkoutType = '';
    var checkoutUrl = '';
    if (json['checkout'] is Map) {
      final co = json['checkout'] as Map;
      checkoutType = (co['type'] as String?) ?? '';
      checkoutUrl = (co['url'] as String?) ?? '';
      if ((co['to_uid'] as String?)?.isNotEmpty == true) {
        payToMap['bybit_uid'] = co['to_uid'].toString();
      }
      if ((co['network_note'] as String?)?.isNotEmpty == true) {
        payToMap['network'] = co['network_note'].toString();
      }
    }
    final rawStatus = (json['state'] as String?) ?? (json['status'] as String?) ?? '';
    final grantMap = json['grant'] as Map?;
    final endsStr = (grantMap?['expires_at'] as String?) ?? (json['endsAt'] as String?);
    final devices = (json['devices'] as num?)?.toInt() ?? 1;
    final method = (json['method'] as String?) ?? '';
    final way = (json['way'] as String?) ??
        (method == 'bybit_uid' ? 'usdt' : method);
    return PayOrderView(
      id: (json['order_id'] as String?) ?? (json['id'] as String?) ?? '',
      code: (json['code'] as String?) ?? '',
      plan: (json['plan'] as String?) ?? '1m',
      days: (json['period_days'] as num?)?.toInt() ??
          (json['days'] as num?)?.toInt() ??
          30,
      devices: devices,
      way: way,
      method: method,
      network: (json['network'] as String?) ?? method,
      currency: (json['currency'] as String?) ?? 'USDT',
      status: PayStatus.parse(rawStatus),
      rawState: rawStatus,
      amount: (json['amount'] as String?) ?? '',
      amountMinor: (json['amountMinor'] as num?)?.toInt() ?? 0,
      expiresAt: (json['expires_at'] ?? json['expiresAt']) is String
          ? DateTime.tryParse(((json['expires_at'] ?? json['expiresAt']) as String))
          : null,
      canExtend: json['canExtend'] == true,
      payTo: payToMap,
      notice: (json['notice'] as String?) ??
          'Pay only to the details shown in this app. We never change payment details in chat.',
      shortfallAmount: (json['shortfallAmount'] as String?) ?? '',
      rejectReason:
          (json['rejectReason'] as String?) ?? (json['note'] as String?) ?? '',
      endsAt: endsStr != null ? DateTime.tryParse(endsStr) : null,
      serverClockOffset: serverClockOffset,
      isBlueprint: isBp,
      checkoutType: checkoutType,
      checkoutUrl: checkoutUrl,
      txId: (json['tx_id'] as String?) ?? '',
      senderUid: (json['sender_uid'] as String?) ?? '',
    );
  }
}
