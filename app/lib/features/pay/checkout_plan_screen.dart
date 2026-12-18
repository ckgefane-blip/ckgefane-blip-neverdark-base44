import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../domain/pay_models.dart';
import '../../platform/android_vpn_bridge.dart';
import '../../services/control_plane_client.dart';
import '../../theme/tokens.dart';
import 'pay_controller.dart';

/// Tier name for a catalogue tier by device count. Solo is 1 device;
/// larger tiers are named by size. Shared with the Account screen.
String planTierName(int devices) {
  if (devices <= 1) return 'Solo';
  if (devices <= 3) return 'Plus';
  if (devices <= 5) return 'Family';
  return 'Max';
}

/// Plan screen (Settings → Account → Choose plan).
///
/// Tiers come from the server catalogue (v3 checkout catalog: device
/// count + RUB price). Payment is one-time — buy again to renew; there is
/// no subscription and no tap-to-pay. The payment section reuses the real
/// v2 order flow (PayController/PayApi: exact amount, Bybit UID, pay-before
/// timer, I paid, status polling) for RUB / NGN / Crypto, and the hosted
/// checkout order (v1) for USD, opened in the external browser.
class CheckoutPlanScreen extends StatefulWidget {
  const CheckoutPlanScreen({
    required this.baseUrl,
    required this.registeredDevices,
    required this.paidDeviceLimit,
    required this.expiresAt,
    required this.accountKey,
    required this.controller,
    required this.colors,
    required this.langCode,
    required this.onActivated,
    required this.onConnect,
    required this.onBack,
    super.key,
  });

  final String baseUrl;
  final int registeredDevices;
  final int? paidDeviceLimit;
  final DateTime? expiresAt;
  final String accountKey;
  final PayController controller;
  final NdColors colors;
  final String langCode; // en | ru | fa | ar
  final Future<void> Function() onActivated;
  final VoidCallback onConnect;
  final VoidCallback onBack;

  @override
  State<CheckoutPlanScreen> createState() => _CheckoutPlanScreenState();
}

class _CheckoutPlanScreenState extends State<CheckoutPlanScreen>
    with WidgetsBindingObserver {
  late Future<List<_Tier>> _catalog;
  int? _selectedDevices;
  bool _sandbox = false;
  bool _working = false;
  bool _orderError = false;
  Map<String, dynamic>? _order;

  /// Selected payment currency. RUB / NGN / Crypto pay through the v2
  /// order flow; USD pays through the hosted checkout order.
  String _currency = 'RUB';
  String _bpMethod = '';
  String _planPeriod = '1m'; // 1m (Monthly) | 3m (3 Months) | 12m (Annually)
  String _payStep = 'tiers'; // tiers | card | paid | status
  final _noteCtrl = TextEditingController();
  final _senderUidCtrl = TextEditingController();
  Timer? _tickTimer;

  /// USD hosted-checkout order (v1): id, checkoutUrl, telegramUrl when
  /// the server returns them. Null until one is created.
  Map<String, dynamic>? _hosted;
  bool _hostedWorking = false;
  String _hostedMsg = '';

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _catalog = _load();
    _recoverOrder();
    widget.controller.addListener(_onCtrlChanged);
    widget.controller.loadPaymentCard();
    _tickTimer = Timer.periodic(const Duration(seconds: 1), (_) {
      if (mounted && _payStep == 'card') setState(() {});
    });
  }

  void _onCtrlChanged() {
    if (!mounted) return;
    final ord = widget.controller.currentOrder;
    if (ord != null && ord.status == PayStatus.active && _payStep != 'status') {
      _payStep = 'status';
      widget.onActivated();
    } else if (ord != null &&
        ord.isBlueprint &&
        ord.status == PayStatus.claimed &&
        _payStep == 'card') {
      _payStep = 'status';
    }
    setState(() {});
  }

  @override
  void dispose() {
    _tickTimer?.cancel();
    widget.controller.removeListener(_onCtrlChanged);
    _noteCtrl.dispose();
    _senderUidCtrl.dispose();
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) _recoverOrder();
  }

  Future<void> _recoverOrder() => _updateOrder(
        () => ControlPlaneClient.latestCheckoutOrder(
          widget.baseUrl,
          widget.accountKey,
        ),
      );

  Future<void> _updateOrder(
    Future<Map<String, dynamic>> Function() request,
  ) async {
    if (_working || widget.accountKey.isEmpty) return;
    final account = widget.accountKey;
    setState(() {
      _working = true;
      _orderError = false;
    });
    try {
      final result = await request().timeout(const Duration(seconds: 12));
      if (!mounted || widget.accountKey != account) return;
      if (result['_ok'] == true && result['id'] is String) {
        final previous = _order;
        setState(() => _order = result);
        if (result['status'] == 'active' &&
            (previous?['id'] != result['id'] ||
                previous?['status'] != 'active')) {
          await widget.onActivated();
        }
      } else if (result['_status'] == 404) {
        setState(() => _order = null);
      } else {
        setState(() => _orderError = true);
      }
    } on Exception {
      if (mounted && widget.accountKey == account) {
        setState(() => _orderError = true);
      }
    } finally {
      if (mounted) setState(() => _working = false);
    }
  }

  @override
  void didUpdateWidget(covariant CheckoutPlanScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.baseUrl != widget.baseUrl) {
      _catalog = _load();
      _selectedDevices = null;
    }
  }

  Map<String, int> _minorUnitDigits = const {
    'RUB': 2,
    'USD': 2,
    'NGN': 2,
    'USDT': 6,
    'XTR': 0,
  };

  Future<List<_Tier>> _load() async {
    final result = await ControlPlaneClient.fetchCheckoutCatalog(widget.baseUrl)
        .timeout(const Duration(seconds: 12));
    final rows = result['tiers'];
    _sandbox = result['sandbox'] == true;
    final digits = result['minorUnitDigits'];
    if (digits is Map) {
      _minorUnitDigits = {
        for (final e in digits.entries)
          if (e.value is int) e.key.toString(): e.value as int,
      };
    }
    if (result['_ok'] != true || rows is! List) {
      throw const FormatException('Catalogue unavailable');
    }
    final tiers = <_Tier>[];
    for (final row in rows) {
      if (row is! Map) continue;
      final devices = row['devices'];
      final pricesRaw = row['prices'];
      if (devices is int && devices > 0 && pricesRaw is Map) {
        final prices = <String, int>{
          for (final e in pricesRaw.entries)
            if (e.value is int && (e.value as int) > 0)
              e.key.toString(): e.value as int,
        };
        if (prices.isNotEmpty) {
          tiers.add(_Tier(devices, planTierName(devices), prices));
        }
      }
    }
    if (tiers.isEmpty || tiers.first.devices != 1) {
      throw const FormatException('Catalogue has no Solo price');
    }
    return tiers;
  }

  String get _wayForCurrency {
    switch (_currency) {
      case 'NGN':
        return 'ngn';
      case 'Crypto':
        return 'usdt';
      default:
        return 'sbp';
    }
  }

  String get _methodLine {
    switch (_currency) {
      case 'USD':
        return 'Pay in USD · hosted checkout in your browser';
      case 'NGN':
        return 'Pay in naira · bank transfer';
      case 'Crypto':
        return 'Pay with USDT · Bybit UID internal transfer, 0% fee';
      default:
        return 'Pay in rubles · SBP transfer by phone number';
    }
  }

  /// Amount in the selected currency for one month, from the v2 payment
  /// card when the server has sent it; null when unknown (the exact
  /// amount always comes from the created order).
  String get _periodHeadline {
    final ru = widget.langCode == 'ru';
    switch (_planPeriod) {
      case '6m':
        return ru
            ? '6 месяцев доступа к VPN · Скидка 10%'
            : '6 months of VPN access · Save 10%';
      case '12m':
        return ru
            ? '12 месяцев доступа к VPN · Скидка 20%'
            : '12 months of VPN access · Save 20%';
      default:
        return ru ? 'Один месяц доступа к VPN' : 'One month of VPN access';
    }
  }

  String get _periodUnit {
    switch (_planPeriod) {
      case '6m':
        return '6 months';
      case '12m':
        return '12 months';
      default:
        return '1 month';
    }
  }

  String _catalogCurrencyKey() => _currency == 'Crypto' ? 'USDT' : _currency;

  int _tierAmountForPeriod(int monthlyMinor) {
    switch (_planPeriod) {
      case '6m':
        return (monthlyMinor * 6 * 90) ~/ 100;
      case '12m':
        return (monthlyMinor * 12 * 80) ~/ 100;
      default:
        return monthlyMinor;
    }
  }

  String _formatTierPrice(_Tier tier) {
    final cur = _catalogCurrencyKey();
    final baseMinor = tier.prices[cur] ?? tier.prices['RUB'] ?? 0;
    final minor = _tierAmountForPeriod(baseMinor);
    final digits = _minorUnitDigits[cur] ?? 2;
    if (digits == 0) {
      return '$minor $cur';
    }
    var factor = 1;
    for (var i = 0; i < digits; i++) {
      factor *= 10;
    }
    final whole = minor ~/ factor;
    final frac = (minor % factor).toString().padLeft(digits, '0');
    final displayFrac = digits > 2 ? frac.substring(0, 2) : frac;
    switch (cur) {
      case 'USD':
        return '\$$whole.$displayFrac';
      case 'NGN':
        final w = whole.toString().replaceAllMapped(
              RegExp(r'(\d)(?=(\d{3})+(?!\d))'),
              (m) => '${m[1]},',
            );
        return '₦$w.$displayFrac';
      case 'USDT':
        return '$whole.$displayFrac USDT';
      default:
        return '$whole.$displayFrac RUB';
    }
  }

  List<String> _bpMethodsForCurrency() {
    final bp = widget.controller.bpCatalog;
    if (bp == null || !bp.paymentsV2Enabled) return const [];
    final cfg = bp.currencies[_catalogCurrencyKey()];
    if (cfg == null || !cfg.enabled) return const [];
    return cfg.methods;
  }

  String _selectedBpMethod() {
    final list = _bpMethodsForCurrency();
    if (list.isEmpty) return '';
    if (list.contains(_bpMethod)) return _bpMethod;
    return list.first;
  }

  String _bpMethodLabel(String method) {
    switch (method) {
      case 'sbp':
        return 'SBP (instant RUB)';
      case 'card':
        return 'Bank card';
      case 'bybit_uid':
        return 'Bybit UID (0% fee)';
      case 'cryptobot':
        return 'CryptoBot (USDT)';
      case 'ngn_transfer':
        return 'Bank transfer (NGN)';
      case 'ngn_card':
        return 'Nigerian card';
      default:
        return method;
    }
  }

  Future<void> _startPayment(int devices) async {
    final ctrl = widget.controller;
    if (!ctrl.useBlueprint && _currency == 'USD') {
      await _startHostedCheckout();
      return;
    }
    final bpMethod = _selectedBpMethod();
    final ord = await ctrl.createOrderForTier(
      devices: devices,
      currency: _catalogCurrencyKey(),
      method: bpMethod.isNotEmpty
          ? bpMethod
          : (_wayForCurrency == 'usdt' ? 'bybit_uid' : _wayForCurrency),
      legacyPlan: _planPeriod,
      legacyWay: _wayForCurrency,
      legacyNetwork: _wayForCurrency == 'usdt' ? 'bybit_uid' : '',
    );
    if (ord != null && mounted) {
      setState(() => _payStep = 'card');
    }
  }

  Future<void> _startHostedCheckout() async {
    if (widget.accountKey.isEmpty || _hostedWorking) return;
    setState(() {
      _hostedWorking = true;
      _hostedMsg = '';
    });
    final res = await ControlPlaneClient.createCheckout(
      widget.baseUrl,
      widget.accountKey,
      _planPeriod,
      'USD',
    );
    if (!mounted) return;
    setState(() {
      _hostedWorking = false;
      if (res['_ok'] == true) {
        _hosted = res;
      } else {
        _hostedMsg = (res['error'] as String?) ?? 'Checkout unavailable';
      }
    });
  }

  Future<void> _checkHostedStatus() async {
    final id = _hosted?['id'] as String?;
    if (id == null || id.isEmpty) return;
    setState(() => _hostedWorking = true);
    final res = await ControlPlaneClient.verifyOrder(widget.baseUrl, id);
    if (!mounted) return;
    setState(() {
      _hostedWorking = false;
      if (res['paid'] == true) {
        _hostedMsg = 'Payment confirmed! Plan is active.';
        _hosted = {...?_hosted, 'status': 'active'};
        widget.onActivated();
      } else {
        _hostedMsg = 'Status: ${res['status'] ?? res['error'] ?? 'waiting'}';
      }
    });
  }

  void _copy(String val, {String label = 'Copied'}) {
    Clipboard.setData(ClipboardData(text: val));
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(label)));
  }

  String _plainAmountForCopy(String amount) =>
      amount.replaceAll(RegExp(r'[^0-9.]'), '');

  bool _isNoteValid(String raw) {
    final t = raw.trim();
    return t.length >= 3 && t.length <= 80;
  }

  @override
  Widget build(BuildContext context) {
    final c = widget.colors;
    final russian = widget.langCode == 'ru';
    String label(String en, String ru) => russian ? ru : en;
    final expiry = widget.expiresAt;
    final order = _order;
    final status = order?['status'];
    final orderId = order?['id'];
    final pending = status == 'awaiting_payment';
    final activeUntil = DateTime.tryParse(
      order?['activeUntil']?.toString() ?? '',
    );
    final active =
        status == 'active' && activeUntil?.isAfter(DateTime.now()) == true;
    final date = expiry == null
        ? null
        : MaterialLocalizations.of(context).formatMediumDate(expiry.toLocal());
    final ord = widget.controller.currentOrder;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        InkWell(
          onTap: widget.onBack,
          borderRadius: BorderRadius.circular(8),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(Icons.chevron_left, size: 18, color: c.accent),
              Text(
                'Account',
                style: TextStyle(
                  color: c.accentSoft,
                  fontSize: 12,
                  fontWeight: FontWeight.w700,
                ),
              ),
            ],
          ),
        ),
        const SizedBox(height: 8),
        Text(
          label('Choose your plan', 'Выберите тариф'),
          style: TextStyle(
            color: c.textPrimary,
            fontSize: 22,
            fontWeight: FontWeight.w600,
          ),
        ),
        const SizedBox(height: 4),
        Text(
          _periodHeadline,
          style: TextStyle(color: c.textSecondary, fontSize: 12),
        ),
        if (date != null || widget.paidDeviceLimit != null) ...[
          const SizedBox(height: 12),
          if (date != null)
            Text(
              expiry!.isAfter(DateTime.now())
                  ? 'Current access ends $date'
                  : 'Access ended $date',
              style: TextStyle(color: c.textSecondary, fontSize: 12),
            ),
          if (widget.paidDeviceLimit case final limit? when limit > 0)
            Text(
              '${widget.registeredDevices} of $limit devices registered',
              style: TextStyle(color: c.textSecondary, fontSize: 12),
            ),
        ],
        const SizedBox(height: 16),
        Container(
          padding: const EdgeInsets.all(3),
          decoration: BoxDecoration(
            color: c.surface,
            borderRadius: BorderRadius.circular(10),
            border: Border.all(color: c.border),
          ),
          child: Row(
            children: ['RUB', 'USD', 'NGN', 'Crypto'].map((cur) {
              final selected = _currency == cur;
              return Expanded(
                child: GestureDetector(
                  onTap: () => setState(() => _currency = cur),
                  child: Container(
                    padding: const EdgeInsets.symmetric(vertical: 8),
                    decoration: BoxDecoration(
                      color: selected
                          ? c.accent.withValues(alpha: 0.2)
                          : Colors.transparent,
                      borderRadius: BorderRadius.circular(7),
                    ),
                    alignment: Alignment.center,
                    child: Text(
                      cur,
                      style: TextStyle(
                        color: selected ? c.accentSoft : c.textSecondary,
                        fontSize: 11.5,
                        fontWeight:
                            selected ? FontWeight.w700 : FontWeight.w500,
                      ),
                    ),
                  ),
                ),
              );
            }).toList(),
          ),
        ),
        const SizedBox(height: 10),
        Container(
          padding: const EdgeInsets.all(3),
          decoration: BoxDecoration(
            color: c.surface,
            borderRadius: BorderRadius.circular(10),
            border: Border.all(color: c.border),
          ),
          child: Row(
            children: [
              ('1m', label('1 month', '1 мес.')),
              ('6m', label('6 months', '6 мес.')),
              ('12m', label('12 months', '12 мес.')),
            ].map((item) {
              final selected = _planPeriod == item.$1;
              return Expanded(
                child: GestureDetector(
                  onTap: () => setState(() => _planPeriod = item.$1),
                  child: Container(
                    padding: const EdgeInsets.symmetric(vertical: 8),
                    decoration: BoxDecoration(
                      color: selected
                          ? c.accent.withValues(alpha: 0.2)
                          : Colors.transparent,
                      borderRadius: BorderRadius.circular(7),
                    ),
                    alignment: Alignment.center,
                    child: Text(
                      item.$2,
                      style: TextStyle(
                        color: selected ? c.accentSoft : c.textSecondary,
                        fontSize: 11.5,
                        fontWeight:
                            selected ? FontWeight.w700 : FontWeight.w500,
                      ),
                    ),
                  ),
                ),
              );
            }).toList(),
          ),
        ),
        const SizedBox(height: 8),
        Text(
          _methodLine,
          style: TextStyle(color: c.textSecondary, fontSize: 11.5),
        ),
        const SizedBox(height: 12),
        FutureBuilder<List<_Tier>>(
          future: _catalog,
          builder: (context, snapshot) {
            if (snapshot.connectionState != ConnectionState.done) {
              return const Padding(
                padding: EdgeInsets.symmetric(vertical: 28),
                child: Center(child: CircularProgressIndicator()),
              );
            }
            final tiers = snapshot.data;
            if (tiers == null) {
              return Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    label(
                      'Could not load plan prices.',
                      'Не удалось загрузить цены.',
                    ),
                    style: TextStyle(color: c.textPrimary, fontSize: 13),
                  ),
                  TextButton(
                    onPressed: () => setState(() => _catalog = _load()),
                    child: Text(label('Try again', 'Повторить')),
                  ),
                ],
              );
            }
            final preferred = _selectedDevices ?? widget.paidDeviceLimit ?? 3;
            final selected = tiers.firstWhere(
              (tier) => tier.devices == preferred,
              orElse: () => tiers.first,
            );
            return Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                for (final tier in tiers)
                  Builder(
                    builder: (context) {
                      final soloBase =
                          tiers.first.prices[_catalogCurrencyKey()] ??
                              tiers.first.prices['RUB'] ??
                              1;
                      final soloTotal = _tierAmountForPeriod(soloBase);
                      final tierBase = tier.prices[_catalogCurrencyKey()] ??
                          tier.prices['RUB'] ??
                          0;
                      final tierTotal = _tierAmountForPeriod(tierBase);
                      final baseline = soloTotal * tier.devices;
                      final savings = baseline > 0 && tierTotal < baseline
                          ? ((baseline - tierTotal) * 100 / baseline).round()
                          : 0;
                      final isSelected = tier == selected;
                      return Padding(
                        padding: const EdgeInsets.only(bottom: 8),
                        child: InkWell(
                          onTap: () =>
                              setState(() => _selectedDevices = tier.devices),
                          borderRadius: BorderRadius.circular(12),
                          child: Container(
                            padding: const EdgeInsets.all(13),
                            decoration: BoxDecoration(
                              color: c.surface,
                              borderRadius: BorderRadius.circular(12),
                              border: Border.all(
                                color: isSelected ? c.accent : c.border,
                              ),
                            ),
                            child: Row(
                              children: [
                                Icon(
                                  isSelected
                                      ? Icons.radio_button_checked
                                      : Icons.radio_button_off,
                                  color: isSelected ? c.accent : c.textMuted,
                                  size: 18,
                                ),
                                const SizedBox(width: 10),
                                Expanded(
                                  child: Column(
                                    crossAxisAlignment:
                                        CrossAxisAlignment.start,
                                    children: [
                                      Text(
                                        tier.label,
                                        style: TextStyle(
                                          color: c.textPrimary,
                                          fontSize: 14,
                                          fontWeight: FontWeight.w700,
                                        ),
                                      ),
                                      Text(
                                        tier.devices == 1
                                            ? '1 device · $_periodUnit'
                                            : '${tier.devices} devices · $_periodUnit',
                                        style: TextStyle(
                                          color: c.textSecondary,
                                          fontSize: 11,
                                        ),
                                      ),
                                      if (savings > 0)
                                        Text(
                                          label(
                                            'Save $savings%',
                                            'Экономия $savings%',
                                          ),
                                          style: TextStyle(
                                            color: c.okGreen,
                                            fontSize: 11,
                                          ),
                                        ),
                                    ],
                                  ),
                                ),
                                Text(
                                  _formatTierPrice(tier),
                                  style: TextStyle(
                                    color: c.accentSoft,
                                    fontSize: 15,
                                    fontWeight: FontWeight.w700,
                                  ),
                                ),
                              ],
                            ),
                          ),
                        ),
                      );
                    },
                  ),
                const SizedBox(height: 4),
                Text(
                  label(
                    'Savings compared with one Solo plan per device.',
                    'Экономия по сравнению с отдельным тарифом на каждое устройство.',
                  ),
                  style: TextStyle(color: c.textMuted, fontSize: 10.5),
                ),
                Text(
                  label(
                    'One-time payment · Buy again to renew',
                    'Разовый платёж · Для продления оплатите ещё раз',
                  ),
                  style: TextStyle(color: c.textMuted, fontSize: 10.5),
                ),
                const SizedBox(height: 12),
                if (_sandbox)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 8),
                    child: Text(
                      label(
                        'Test checkout · no money will be charged',
                        'Тестовая оплата · Деньги не списываются',
                      ),
                      style: TextStyle(color: c.accentSoft, fontSize: 11.5),
                    ),
                  ),
                if (_orderError)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 8),
                    child: Text(
                      label(
                        'Could not update payment status.',
                        'Не удалось обновить статус оплаты.',
                      ),
                      style: TextStyle(color: c.danger, fontSize: 12),
                    ),
                  ),
                if (orderId is String && (pending || status == 'review'))
                  Padding(
                    padding: const EdgeInsets.only(bottom: 8),
                    child: Text(
                      label('Order $orderId', 'Заказ $orderId'),
                      style: TextStyle(color: c.textSecondary, fontSize: 12),
                    ),
                  ),
                if (status == 'review')
                  Padding(
                    padding: const EdgeInsets.only(bottom: 8),
                    child: Text(
                      label(
                        'Payment needs review.',
                        'Платёж требует проверки.',
                      ),
                      style: TextStyle(color: c.textSecondary, fontSize: 12),
                    ),
                  ),
                if (active)
                  FilledButton(
                    onPressed: widget.onConnect,
                    child: Text(label('Connect', 'Подключиться')),
                  ),
                if (pending &&
                    _sandbox &&
                    order?['sandbox'] == true &&
                    orderId is String)
                  FilledButton(
                    onPressed: _working
                        ? null
                        : () => _updateOrder(
                              () => ControlPlaneClient.simulateCheckoutPayment(
                                widget.baseUrl,
                                widget.accountKey,
                                orderId,
                              ),
                            ),
                    child: Text(
                      label('Simulate payment', 'Имитировать платёж'),
                    ),
                  ),
                if (_payStep == 'tiers' && !pending && status != 'review') ...[
                  if (widget.controller.useBlueprint &&
                      _bpMethodsForCurrency().length > 1) ...[
                    Wrap(
                      spacing: 8,
                      runSpacing: 6,
                      children: _bpMethodsForCurrency().map((m) {
                        final activeMethod = _selectedBpMethod() == m;
                        return ChoiceChip(
                          label: Text(
                            _bpMethodLabel(m),
                            style: TextStyle(
                              color: activeMethod
                                  ? c.textOnAccent
                                  : c.textSecondary,
                              fontSize: 11.5,
                            ),
                          ),
                          selected: activeMethod,
                          selectedColor: c.accent,
                          onSelected: (_) => setState(() => _bpMethod = m),
                        );
                      }).toList(),
                    ),
                    const SizedBox(height: 10),
                  ],
                  if (!widget.controller.useBlueprint && _currency == 'USD')
                    _buildHostedSection(c, selected)
                  else
                    SizedBox(
                      height: 48,
                      child: FilledButton(
                        key: const Key('continueToPaymentBtn'),
                        style: FilledButton.styleFrom(
                          backgroundColor: c.accent,
                          foregroundColor: c.textOnAccent,
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(12),
                          ),
                        ),
                        onPressed: widget.controller.busy ||
                                widget.accountKey.isEmpty ||
                                (widget.controller.useBlueprint &&
                                    _selectedBpMethod().isEmpty)
                            ? null
                            : () => _startPayment(selected.devices),
                        child: Text(
                          widget.controller.busy
                              ? 'Creating order...'
                              : (widget.accountKey.isEmpty
                                  ? 'Account key not ready yet'
                                  : (widget.controller.useBlueprint &&
                                          _selectedBpMethod().isEmpty
                                      ? 'Currency unavailable'
                                      : 'Continue to payment')),
                          style: const TextStyle(fontWeight: FontWeight.w700),
                        ),
                      ),
                    ),
                  if (widget.controller.errorMessage.isNotEmpty) ...[
                    const SizedBox(height: 8),
                    Text(
                      widget.controller.errorMessage,
                      style: TextStyle(color: c.danger, fontSize: 12),
                    ),
                  ],
                ],
                if (_payStep != 'tiers' && ord != null) ...[
                  const SizedBox(height: 8),
                  if (_payStep == 'card') _buildCardStep(c, ord),
                  if (_payStep == 'paid') _buildPaidStep(c, ord),
                  if (_payStep == 'status') _buildStatusStep(c, ord),
                ],
                const SizedBox(height: 14),
                _buildTelegramLinkCard(c, russian),
                if (pending || _orderError || status == 'review')
                  TextButton(
                    onPressed: _working ? null : _recoverOrder,
                    child: Text(
                      label('Check payment status', 'Проверить статус оплаты'),
                    ),
                  ),
                if (_sandbox && !pending && status != 'review')
                  TextButton(
                    onPressed: _working
                        ? null
                        : () => _updateOrder(
                              () => ControlPlaneClient.createCheckoutOrder(
                                widget.baseUrl,
                                widget.accountKey,
                                selected.devices,
                              ),
                            ),
                    child: Text(
                      label(
                        'Create test checkout order',
                        'Создать тестовый заказ',
                      ),
                    ),
                  ),
              ],
            );
          },
        ),
      ],
    );
  }

  /// USD hosted checkout: open the checkout page in the external browser,
  /// pay with Telegram Stars when the server offers it, and check status.
  /// Buttons appear only when the server returned the matching URL.
  Widget _buildHostedSection(NdColors c, _Tier selected) {
    final checkoutUrl = _hosted?['checkoutUrl'] as String?;
    final telegramUrl =
        (_hosted?['telegramUrl'] ?? _hosted?['telegramStarsUrl']) as String?;
    final hostedId = _hosted?['id'] as String?;
    final hostedActive = _hosted?['status'] == 'active';
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (_hosted == null) ...[
          SizedBox(
            height: 48,
            child: FilledButton(
              style: FilledButton.styleFrom(
                backgroundColor: c.accent,
                foregroundColor: c.bg,
                shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(12),
                ),
              ),
              onPressed: _hostedWorking || widget.accountKey.isEmpty
                  ? null
                  : _startHostedCheckout,
              child: Text(
                _hostedWorking ? 'Creating order...' : 'Continue to payment',
                style: const TextStyle(fontWeight: FontWeight.w700),
              ),
            ),
          ),
          if (_hostedMsg.isNotEmpty) ...[
            const SizedBox(height: 8),
            Text(_hostedMsg, style: TextStyle(color: c.danger, fontSize: 12)),
          ],
        ] else ...[
          if (hostedId != null)
            Text(
              'Order $hostedId · ${selected.devices == 1 ? 'Solo' : planTierName(selected.devices)}',
              style: TextStyle(color: c.textSecondary, fontSize: 12),
            ),
          const SizedBox(height: 8),
          if (checkoutUrl != null && checkoutUrl.isNotEmpty)
            FilledButton(
              onPressed: () => AndroidVpnBridge.openUrl(checkoutUrl),
              child: const Text('Open checkout'),
            ),
          if (telegramUrl != null && telegramUrl.isNotEmpty) ...[
            const SizedBox(height: 8),
            FilledButton(
              onPressed: () => AndroidVpnBridge.openUrl(telegramUrl),
              child: const Text('Pay with Telegram Stars (USD)'),
            ),
          ],
          if (hostedActive) ...[
            const SizedBox(height: 8),
            FilledButton(
              onPressed: widget.onConnect,
              child: const Text('Connect'),
            ),
          ],
          if (_hostedMsg.isNotEmpty) ...[
            const SizedBox(height: 8),
            Text(_hostedMsg, style: TextStyle(color: c.okGreen, fontSize: 12)),
          ],
          const SizedBox(height: 8),
          OutlinedButton(
            onPressed: _hostedWorking ? null : _checkHostedStatus,
            child: Text(
              _hostedWorking ? 'Checking...' : 'Check payment status',
            ),
          ),
        ],
      ],
    );
  }

  Widget _buildCardStep(NdColors c, PayOrderView ord) {
    final ctrl = widget.controller;
    final rem = ctrl.remainingFor(ord);
    final mins = rem.inMinutes.toString().padLeft(2, '0');
    final secs = (rem.inSeconds % 60).toString().padLeft(2, '0');
    final lowTime = rem.inMinutes < 15;
    final plainAmt = _plainAmountForCopy(ord.amount);

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            Icon(
              Icons.timer_outlined,
              size: 16,
              color: lowTime ? c.accentSoft : c.accent,
            ),
            const SizedBox(width: 6),
            Text(
              'Time left: $mins:$secs',
              style: TextStyle(
                color: lowTime ? c.accentSoft : c.accent,
                fontSize: 13,
                fontWeight: FontWeight.w700,
              ),
            ),
            const Spacer(),
            if (ord.canExtend)
              TextButton(
                onPressed: ctrl.busy ? null : () => ctrl.extend(),
                child: const Text('Extend 30 min'),
              ),
          ],
        ),
        const SizedBox(height: 8),
        Container(
          padding: const EdgeInsets.all(14),
          decoration: BoxDecoration(
            color: c.surface2,
            borderRadius: BorderRadius.circular(12),
            border: Border.all(color: c.border),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                'EXACT AMOUNT TO SEND',
                style: TextStyle(
                  color: c.textMuted,
                  fontSize: 10,
                  letterSpacing: 1.0,
                ),
              ),
              const SizedBox(height: 4),
              Row(
                children: [
                  Expanded(
                    child: Directionality(
                      textDirection: TextDirection.ltr,
                      child: SelectableText(
                        '${ord.amount} ${ord.currency}',
                        style: TextStyle(
                          color: c.textPrimary,
                          fontSize: 22,
                          fontWeight: FontWeight.w800,
                        ),
                      ),
                    ),
                  ),
                  OutlinedButton.icon(
                    onPressed: () => _copy(plainAmt, label: 'Copied $plainAmt'),
                    icon: const Icon(Icons.copy, size: 15),
                    label: const Text('Copy exact amount'),
                  ),
                ],
              ),
              const SizedBox(height: 4),
              Text(
                'Pay exactly this amount. The last digits identify your order.',
                style: TextStyle(color: c.accentSoft, fontSize: 11.5),
              ),
            ],
          ),
        ),
        const SizedBox(height: 10),
        Container(
          padding: const EdgeInsets.all(14),
          decoration: BoxDecoration(
            color: c.surface2,
            borderRadius: BorderRadius.circular(12),
            border: Border.all(color: c.border),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              ...ord.payTo.entries.map(
                (e) => Padding(
                  padding: const EdgeInsets.only(bottom: 8),
                  child: Row(
                    children: [
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(
                              e.key.toUpperCase(),
                              style: TextStyle(
                                color: c.textMuted,
                                fontSize: 10,
                              ),
                            ),
                            Directionality(
                              textDirection: TextDirection.ltr,
                              child: SelectableText(
                                e.value,
                                style: TextStyle(
                                  color: c.textPrimary,
                                  fontSize: 13.5,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                            ),
                          ],
                        ),
                      ),
                      IconButton(
                        icon: Icon(Icons.copy, size: 18, color: c.accent),
                        onPressed: () => _copy(e.value),
                      ),
                    ],
                  ),
                ),
              ),
              if (ord.way == 'sbp' || ord.way == 'ngn') ...[
                const Divider(height: 16),
                Row(
                  children: [
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            'COMMENT / NARRATION',
                            style: TextStyle(color: c.textMuted, fontSize: 10),
                          ),
                          Directionality(
                            textDirection: TextDirection.ltr,
                            child: SelectableText(
                              ord.code,
                              style: TextStyle(
                                color: c.accent,
                                fontSize: 16,
                                fontWeight: FontWeight.w800,
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                    OutlinedButton(
                      onPressed: () => _copy(ord.code),
                      child: const Text('Copy'),
                    ),
                  ],
                ),
              ],
            ],
          ),
        ),
        const SizedBox(height: 8),
        if (ord.isBlueprint &&
            ord.checkoutType == 'url' &&
            ord.checkoutUrl.isNotEmpty) ...[
          FilledButton(
            onPressed: () => AndroidVpnBridge.openUrl(ord.checkoutUrl),
            child: const Text('Open payment page'),
          ),
          const SizedBox(height: 8),
          OutlinedButton(
            onPressed: ctrl.busy
                ? null
                : () async {
                    final fresh = await ctrl.checkCurrentOrderStatus(
                      onActive: widget.onActivated,
                    );
                    if (fresh != null &&
                        fresh.status != PayStatus.created &&
                        mounted) {
                      setState(() => _payStep = 'status');
                    }
                  },
            child: const Text('I paid · Check status'),
          ),
          const SizedBox(height: 6),
        ] else ...[
          Text(
            ord.notice,
            style: TextStyle(color: c.textSecondary, fontSize: 11),
          ),
          const SizedBox(height: 12),
          FilledButton(
            onPressed: () => setState(() {
              _noteCtrl.clear();
              _senderUidCtrl.clear();
              _payStep = 'paid';
            }),
            child: const Text('I paid'),
          ),
          const SizedBox(height: 6),
        ],
        TextButton(
          onPressed: ctrl.busy
              ? null
              : () async {
                  final ok = await ctrl.cancelOrder();
                  if (ok && mounted) setState(() => _payStep = 'tiers');
                },
          child: Text(
            'Cancel this order',
            style: TextStyle(color: c.textMuted),
          ),
        ),
      ],
    );
  }

  Widget _buildPaidStep(NdColors c, PayOrderView ord) {
    final ctrl = widget.controller;
    final isBpCrypto = ord.isBlueprint && ord.checkoutType == 'crypto_uid';
    final label = isBpCrypto
        ? 'Bybit transfer Transaction ID (txid)'
        : (ord.way == 'usdt'
            ? 'Your Bybit UID or the transfer time'
            : (ord.way == 'sbp'
                ? 'Time of the transfer (for example 14:32)'
                : 'Time of the transfer and the session ID if your bank shows one'));
    final valid = _isNoteValid(_noteCtrl.text);

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(label, style: TextStyle(color: c.textSecondary, fontSize: 12.5)),
        const SizedBox(height: 8),
        Directionality(
          textDirection: TextDirection.ltr,
          child: TextField(
            key: const Key('paymentProofInput'),
            controller: _noteCtrl,
            onChanged: (_) => setState(() {}),
            style: TextStyle(color: c.textPrimary, fontSize: 13),
            decoration: InputDecoration(
              hintText: isBpCrypto ? 'Enter Bybit txid' : 'Enter proof note',
              border: const OutlineInputBorder(),
              suffixIcon: TextButton(
                onPressed: () async {
                  final clip = await Clipboard.getData('text/plain');
                  if (clip?.text != null && mounted) {
                    _noteCtrl.text = clip!.text!.trim();
                    setState(() {});
                  }
                },
                child: const Text('Paste'),
              ),
            ),
          ),
        ),
        if (isBpCrypto) ...[
          const SizedBox(height: 8),
          Directionality(
            textDirection: TextDirection.ltr,
            child: TextField(
              key: const Key('senderUidInput'),
              controller: _senderUidCtrl,
              style: TextStyle(color: c.textPrimary, fontSize: 13),
              decoration: const InputDecoration(
                hintText: 'Your Bybit UID (optional)',
                border: OutlineInputBorder(),
              ),
            ),
          ),
        ],
        if (ctrl.errorMessage.isNotEmpty) ...[
          const SizedBox(height: 6),
          Text(
            ctrl.errorMessage,
            style: TextStyle(color: c.danger, fontSize: 12),
          ),
        ],
        const SizedBox(height: 14),
        FilledButton(
          key: const Key('submitPaymentProofBtn'),
          onPressed: (!valid || ctrl.busy)
              ? null
              : () async {
                  final toSend = _noteCtrl.text.trim();
                  final res = isBpCrypto
                      ? await ctrl.claimCryptoTx(
                          txId: toSend,
                          senderUid: _senderUidCtrl.text.trim(),
                        )
                      : await ctrl.claim(toSend);
                  if (res != null && mounted) {
                    ctrl.startPolling(onActive: widget.onActivated);
                    setState(() => _payStep = 'status');
                  } else if (ctrl.errorReason == 'bad_state' && mounted) {
                    setState(() => _payStep = 'status');
                  }
                },
          child: Text(ctrl.busy ? 'Sending...' : 'Send'),
        ),
        const SizedBox(height: 6),
        TextButton(
          onPressed: () => setState(() => _payStep = 'card'),
          child: const Text('Back to payment card'),
        ),
      ],
    );
  }

  Widget _buildStatusStep(NdColors c, PayOrderView ord) {
    final ctrl = widget.controller;
    String headline = 'Checking your payment';
    String body =
        'Usually under 1 hour (08:00–23:00). This screen checks every 5 seconds.';
    Color tone = c.accent;

    switch (ord.status) {
      case PayStatus.claimed:
        if (ord.isBlueprint && ord.rawState == 'PAID_ELIGIBLE') {
          headline = 'Payment verified';
          body =
              'Order ${ord.code} is verified and waiting for owner activation. Keep this page open or check back soon.';
          tone = c.okGreen;
        }
        break;
      case PayStatus.active:
        headline = 'Active';
        body = ord.endsAt != null
            ? 'Active until ${ord.endsAt!.toLocal().toString().substring(0, 16)}. Tap ON to connect.'
            : 'Your plan is active. Tap ON.';
        tone = c.okGreen;
        break;
      case PayStatus.partial:
        if (ord.isBlueprint && ord.rawState == 'NEEDS_REVIEW') {
          headline = 'Payment needs review';
          body =
              'Order ${ord.code} needs manual review (${ord.rejectReason.isNotEmpty ? ord.rejectReason : "check amount/time"}).';
          tone = c.accentSoft;
        } else {
          headline = 'We received part of your payment';
          body =
              'Send ${ord.shortfallAmount} ${ord.currency} more to the same place with code ${ord.code}.';
          tone = c.accentSoft;
        }
        break;
      case PayStatus.expired:
        headline = 'Order expired';
        body = 'If you already paid, tap I paid and send the proof.';
        tone = c.accentSoft;
        break;
      case PayStatus.rejected:
        headline = 'We could not find your payment';
        body = '${ord.rejectReason}. Send the hash or exact time and amount.';
        tone = c.danger;
        break;
      case PayStatus.refunded:
      case PayStatus.voided:
        headline = ord.status == PayStatus.refunded ? 'Refunded' : 'Cancelled';
        body = 'This order is closed.';
        tone = c.textMuted;
        break;
      default:
        break;
    }

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Container(
          padding: const EdgeInsets.all(14),
          decoration: BoxDecoration(
            color: c.surface2,
            borderRadius: BorderRadius.circular(12),
            border: Border.all(color: tone.withValues(alpha: 0.45)),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                headline,
                style: TextStyle(
                  color: tone,
                  fontSize: 15,
                  fontWeight: FontWeight.w700,
                ),
              ),
              const SizedBox(height: 6),
              Text(
                body,
                style: TextStyle(
                  color: c.textPrimary,
                  fontSize: 12.5,
                  height: 1.4,
                ),
              ),
              if (ctrl.errorReason == 'network_error') ...[
                const SizedBox(height: 6),
                Text(
                  'Cannot reach server right now. Retrying...',
                  style: TextStyle(color: c.accentSoft, fontSize: 11.5),
                ),
              ],
            ],
          ),
        ),
        const SizedBox(height: 14),
        if (ord.status == PayStatus.active)
          FilledButton(
            onPressed: widget.onConnect,
            child: const Text('Connect'),
          )
        else if (ord.status == PayStatus.partial ||
            ord.status == PayStatus.expired ||
            ord.status == PayStatus.rejected)
          FilledButton(
            onPressed: () => setState(() => _payStep = 'paid'),
            child: Text(
              ord.status == PayStatus.expired ? 'I paid' : 'I paid again',
            ),
          ),
        if (ord.status == PayStatus.partial) ...[
          const SizedBox(height: 8),
          OutlinedButton(
            onPressed: () => setState(() => _payStep = 'card'),
            child: const Text('Show payment details'),
          ),
        ],
      ],
    );
  }

  Widget _buildTelegramLinkCard(NdColors c, bool russian) {
    final ctrl = widget.controller;
    final link = ctrl.linkCode;
    return Container(
      key: const Key('telegramLinkCard'),
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: c.border),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            russian ? 'Оплата и продление через Telegram' : 'Telegram Bot Pay',
            style: TextStyle(
              color: c.textPrimary,
              fontSize: 13.5,
              fontWeight: FontWeight.w700,
            ),
          ),
          const SizedBox(height: 4),
          Text(
            russian
                ? 'Одноразовый код связывает бота без отправки ключа аккаунта.'
                : 'Single-use code pairs @neverdark_vpn_bot without sharing your Account Key.',
            style: TextStyle(color: c.textSecondary, fontSize: 11.5),
          ),
          const SizedBox(height: 10),
          if (link != null && link.code.isNotEmpty) ...[
            Row(
              children: [
                Expanded(
                  child: SelectableText(
                    '/link ${link.code}',
                    style: TextStyle(
                      color: c.accent,
                      fontSize: 15,
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                ),
                OutlinedButton.icon(
                  onPressed: () => _copy(
                    '/link ${link.code}',
                    label: russian ? 'Скопировано' : 'Copied /link code',
                  ),
                  icon: const Icon(Icons.copy, size: 15),
                  label: Text(russian ? 'Копировать' : 'Copy'),
                ),
              ],
            ),
            const SizedBox(height: 6),
          ],
          OutlinedButton(
            key: const Key('getTelegramLinkCodeBtn'),
            onPressed: ctrl.loadingLink || widget.accountKey.isEmpty
                ? null
                : () => ctrl.requestTelegramLinkCode(),
            child: Text(
              ctrl.loadingLink
                  ? (russian ? 'Создание кода...' : 'Generating code...')
                  : (russian ? 'Получить код привязки' : 'Get Telegram link code'),
            ),
          ),
        ],
      ),
    );
  }
}

class _Tier {
  const _Tier(this.devices, this.label, this.prices);

  final int devices;
  final String label;
  final Map<String, int> prices;
}
