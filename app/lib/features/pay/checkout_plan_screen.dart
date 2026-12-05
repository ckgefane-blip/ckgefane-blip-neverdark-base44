import 'package:flutter/material.dart';

import '../../services/control_plane_client.dart';

class CheckoutPlanScreen extends StatefulWidget {
  const CheckoutPlanScreen({
    required this.baseUrl,
    required this.registeredDevices,
    required this.paidDeviceLimit,
    required this.expiresAt,
    required this.accountKey,
    required this.onActivated,
    required this.onConnect,
    super.key,
  });

  final String baseUrl;
  final int registeredDevices;
  final int? paidDeviceLimit;
  final DateTime? expiresAt;
  final String accountKey;
  final Future<void> Function() onActivated;
  final VoidCallback onConnect;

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

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _catalog = _load();
    _recoverOrder();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) _recoverOrder();
  }

  Future<void> _recoverOrder() => _updateOrder(
        () => ControlPlaneClient.latestCheckoutOrder(
            widget.baseUrl, widget.accountKey),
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
      if (mounted && widget.accountKey == account)
        setState(() => _orderError = true);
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

  Future<List<_Tier>> _load() async {
    final result = await ControlPlaneClient.fetchCheckoutCatalog(widget.baseUrl)
        .timeout(const Duration(seconds: 12));
    final rows = result['tiers'];
    _sandbox = result['sandbox'] == true;
    if (result['_ok'] != true || rows is! List) {
      throw const FormatException('Catalogue unavailable');
    }
    final tiers = <_Tier>[];
    for (final row in rows) {
      if (row is! Map) continue;
      final devices = row['devices'];
      final prices = row['prices'];
      final amount = prices is Map ? prices['RUB'] : null;
      if (devices is int && devices > 0 && amount is int && amount > 0) {
        tiers.add(_Tier(devices, amount));
      }
    }
    if (tiers.isEmpty || tiers.first.devices != 1) {
      throw const FormatException('Catalogue has no Solo price');
    }
    return tiers;
  }

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    final russian = Localizations.localeOf(context).languageCode == 'ru';
    String label(String en, String ru) => russian ? ru : en;
    final expiry = widget.expiresAt;
    final order = _order;
    final status = order?['status'];
    final orderId = order?['id'];
    final pending = status == 'awaiting_payment';
    final activeUntil =
        DateTime.tryParse(order?['activeUntil']?.toString() ?? '');
    final active =
        status == 'active' && activeUntil?.isAfter(DateTime.now()) == true;
    final date = expiry == null
        ? null
        : MaterialLocalizations.of(context).formatMediumDate(expiry.toLocal());
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(label('Choose your plan', 'Выберите тариф'),
            style: text.headlineSmall),
        const SizedBox(height: 4),
        Text(label('One month of VPN access', 'Один месяц доступа к VPN')),
        if (date != null || widget.paidDeviceLimit != null) ...[
          const SizedBox(height: 16),
          if (date != null)
            Text(expiry!.isAfter(DateTime.now())
                ? 'Current access ends $date'
                : 'Access ended $date'),
          if (widget.paidDeviceLimit case final limit?)
            Text('${widget.registeredDevices} of $limit devices registered'),
        ],
        const SizedBox(height: 16),
        FutureBuilder<List<_Tier>>(
          future: _catalog,
          builder: (context, snapshot) {
            if (snapshot.connectionState != ConnectionState.done) {
              return const Center(child: CircularProgressIndicator());
            }
            final tiers = snapshot.data;
            if (tiers == null) {
              return Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(label('Could not load plan prices.',
                      'Не удалось загрузить цены.')),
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
                  Builder(builder: (context) {
                    final baseline = tiers.first.amount * tier.devices;
                    final savings =
                        ((baseline - tier.amount) * 100 / baseline).round();
                    return Card(
                      child: ListTile(
                        selected: tier == selected,
                        onTap: () =>
                            setState(() => _selectedDevices = tier.devices),
                        leading: Icon(tier == selected
                            ? Icons.radio_button_checked
                            : Icons.radio_button_off),
                        title: Text(tier.devices == 1
                            ? label('1 device', '1 устройство')
                            : label('${tier.devices} devices',
                                'Устройств: ${tier.devices}')),
                        subtitle: savings > 0
                            ? Text(
                                label('Save $savings%', 'Экономия $savings%'))
                            : null,
                        trailing: Text(tier.price),
                      ),
                    );
                  }),
                const SizedBox(height: 8),
                Text(label('Savings compared with one Solo plan per device.',
                    'Экономия по сравнению с отдельным тарифом на каждое устройство.')),
                Text(label('One-time payment · Buy again to renew',
                    'Разовый платёж · Для продления оплатите ещё раз')),
                const SizedBox(height: 12),
                if (_sandbox)
                  Text(label('Test checkout · no money will be charged',
                      'Тестовая оплата · Деньги не списываются')),
                if (_orderError)
                  Text(label('Could not update payment status.',
                      'Не удалось обновить статус оплаты.')),
                if (orderId is String && (pending || status == 'review'))
                  Text(label('Order $orderId', 'Заказ $orderId')),
                if (status == 'review')
                  Text(label(
                      'Payment needs review.', 'Платёж требует проверки.')),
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
                        : () => _updateOrder(() =>
                            ControlPlaneClient.simulateCheckoutPayment(
                                widget.baseUrl, widget.accountKey, orderId)),
                    child:
                        Text(label('Simulate payment', 'Имитировать платёж')),
                  ),
                if (!pending && status != 'review')
                  FilledButton(
                    onPressed: !_sandbox ||
                            _working ||
                            _orderError ||
                            widget.accountKey.isEmpty
                        ? null
                        : () => _updateOrder(() =>
                            ControlPlaneClient.createCheckoutOrder(
                                widget.baseUrl,
                                widget.accountKey,
                                selected.devices)),
                    child: Text(_sandbox
                        ? label('Test pay ${selected.price}',
                            'Тестовая оплата ${selected.price}')
                        : label('Checkout unavailable', 'Оплата недоступна')),
                  ),
                if (pending || _orderError || status == 'review')
                  TextButton(
                    onPressed: _working ? null : _recoverOrder,
                    child: Text(label(
                        'Check payment status', 'Проверить статус оплаты')),
                  ),
              ],
            );
          },
        ),
      ],
    );
  }
}

class _Tier {
  const _Tier(this.devices, this.amount);

  final int devices;
  final int amount;

  String get price =>
      '${amount ~/ 100}.${(amount % 100).toString().padLeft(2, '0')} RUB';
}
