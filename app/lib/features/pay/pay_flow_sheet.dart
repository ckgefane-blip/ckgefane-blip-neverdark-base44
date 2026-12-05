import 'dart:async';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import '../../domain/pay_models.dart';
import '../../theme/tokens.dart';
import 'howto_screen.dart';
import 'pay_controller.dart';

class PayFlowSheet extends StatefulWidget {
  final NdColors colors;
  final PayController controller;
  final String initialPlan; // 1m | 3m | 12m
  final String defaultWay; // usdt | sbp | ngn
  final String langCode; // en | ru | fa | ar
  final bool startOnOrder;
  final VoidCallback onPlanActivated;
  final VoidCallback onTapPowerOn;

  const PayFlowSheet({
    super.key,
    required this.colors,
    required this.controller,
    required this.initialPlan,
    required this.defaultWay,
    required this.langCode,
    required this.startOnOrder,
    required this.onPlanActivated,
    required this.onTapPowerOn,
  });

  @override
  State<PayFlowSheet> createState() => _PayFlowSheetState();
}

class _PayFlowSheetState extends State<PayFlowSheet> {
  String _step = 'method'; // method | card | paid | status
  String _selectedWay = 'usdt';
  final _noteCtrl = TextEditingController();
  Timer? _tickTimer;

  @override
  void initState() {
    super.initState();
    _selectedWay = widget.defaultWay;
    widget.controller.addListener(_onCtrlChanged);
    if (widget.startOnOrder && widget.controller.currentOrder != null) {
      final s = widget.controller.currentOrder!.status;
      _step = (s == PayStatus.created) ? 'card' : 'status';
      if (s == PayStatus.claimed) {
        widget.controller.startPolling(onActive: widget.onPlanActivated);
      }
    } else {
      widget.controller.loadPaymentCard();
    }
    _tickTimer = Timer.periodic(const Duration(seconds: 1), (_) {
      if (mounted && _step == 'card') setState(() {});
    });
  }

  void _onCtrlChanged() {
    if (!mounted) return;
    final ord = widget.controller.currentOrder;
    if (ord != null && ord.status == PayStatus.active && _step != 'status') {
      _step = 'status';
    }
    setState(() {});
  }

  @override
  void dispose() {
    _tickTimer?.cancel();
    widget.controller.removeListener(_onCtrlChanged);
    _noteCtrl.dispose();
    super.dispose();
  }

  void _copy(String val, {String label = 'Copied'}) {
    Clipboard.setData(ClipboardData(text: val));
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(label)));
  }

  String _plainAmountForCopy(String amount) =>
      amount.replaceAll(RegExp(r'[^0-9.]'), '');

  bool _isNoteValid(PayOrderView ord, String raw) {
    final t = raw.trim();
    return t.length >= 3 && t.length <= 80;
  }

  @override
  Widget build(BuildContext context) {
    final c = widget.colors;
    final ctrl = widget.controller;
    final ord = ctrl.currentOrder;

    return Padding(
      padding: EdgeInsets.fromLTRB(
        18,
        16,
        18,
        MediaQuery.of(context).viewInsets.bottom + 20,
      ),
      child: SingleChildScrollView(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    _headerTitle(ord),
                    style: TextStyle(color: c.textPrimary, fontSize: 16, fontWeight: FontWeight.w700),
                  ),
                ),
                TextButton(
                  onPressed: () {
                    Navigator.of(context).push(
                      MaterialPageRoute(
                        builder: (_) => HowToPayScreen(
                          colors: c,
                          langCode: widget.langCode,
                          waysOn: ctrl.card?.waysOn ?? const ['usdt'],
                        ),
                      ),
                    );
                  },
                  child: const Text('How to pay'),
                ),
              ],
            ),
            const SizedBox(height: 8),
            if (_step == 'method') _buildMethodStep(c, ctrl),
            if (_step == 'card' && ord != null) _buildCardStep(c, ctrl, ord),
            if (_step == 'paid' && ord != null) _buildPaidStep(c, ctrl, ord),
            if (_step == 'status' && ord != null) _buildStatusStep(c, ctrl, ord),
          ],
        ),
      ),
    );
  }

  String _headerTitle(PayOrderView? ord) {
    if (_step == 'method') return 'Choose payment method';
    if (ord == null) return 'Checkout';
    if (_step == 'paid') return 'I paid · ${ord.code}';
    if (_step == 'status') return 'Order ${ord.code}';
    return '${ord.code} · ${ord.plan.toUpperCase()}';
  }

  Widget _buildMethodStep(NdColors c, PayController ctrl) {
    final card = ctrl.card;
    if (ctrl.loadingCard && card == null) {
      return const Padding(
        padding: EdgeInsets.symmetric(vertical: 28),
        child: Center(child: CircularProgressIndicator()),
      );
    }
    final ways = card?.waysOn ?? const ['usdt'];
    if (!ways.contains(_selectedWay) && ways.isNotEmpty) {
      _selectedWay = ways.first;
    }

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (ctrl.errorMessage.isNotEmpty) ...[
          Text(ctrl.errorMessage, style: TextStyle(color: c.danger, fontSize: 12)),
          const SizedBox(height: 8),
        ],
        ...ways.map((w) {
          final price = card?.prices[widget.initialPlan]?[w] ?? '';
          final selected = _selectedWay == w;
          final label = w == 'usdt'
              ? 'USDT (Bybit UID)'
              : (w == 'sbp' ? '₽ Rubles (SBP)' : '₦ Naira (Bank transfer)');
          return Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: InkWell(
              borderRadius: BorderRadius.circular(12),
              onTap: () => setState(() => _selectedWay = w),
              child: Container(
                padding: const EdgeInsets.all(13),
                decoration: BoxDecoration(
                  color: selected ? c.accent.withValues(alpha: 0.14) : c.surface2,
                  borderRadius: BorderRadius.circular(12),
                  border: Border.all(color: selected ? c.accent : c.border),
                ),
                child: Row(
                  children: [
                    Icon(
                      selected ? Icons.radio_button_checked : Icons.radio_button_off,
                      size: 18,
                      color: selected ? c.accent : c.textMuted,
                    ),
                    const SizedBox(width: 10),
                    Expanded(
                      child: Text(label, style: TextStyle(color: c.textPrimary, fontWeight: FontWeight.w600)),
                    ),
                    if (price.isNotEmpty)
                      Text(price, style: TextStyle(color: c.accentSoft, fontWeight: FontWeight.w700)),
                  ],
                ),
              ),
            ),
          );
        }),
        if (_selectedWay == 'usdt') ...[
          const SizedBox(height: 2),
          Text(
            'Send USDT by Bybit internal transfer to our UID. Free and instant.',
            style: TextStyle(color: c.textMuted, fontSize: 11.5),
          ),
        ],
        const SizedBox(height: 14),
        FilledButton(
          onPressed: ctrl.busy
              ? null
              : () async {
                  final ord = await ctrl.createOrder(
                    plan: widget.initialPlan,
                    way: _selectedWay,
                    network: _selectedWay == 'usdt' ? 'bybit_uid' : '',
                  );
                  if (ord != null && mounted) {
                    setState(() => _step = 'card');
                  }
                },
          child: Text(ctrl.busy ? 'Creating order...' : 'Show payment card'),
        ),
      ],
    );
  }

  Widget _buildCardStep(NdColors c, PayController ctrl, PayOrderView ord) {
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
            Icon(Icons.timer_outlined, size: 16, color: lowTime ? c.accentSoft : c.accent),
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
              Text('EXACT AMOUNT TO SEND', style: TextStyle(color: c.textMuted, fontSize: 10, letterSpacing: 1.0)),
              const SizedBox(height: 4),
              Row(
                children: [
                  Expanded(
                    child: Directionality(
                      textDirection: TextDirection.ltr,
                      child: SelectableText(
                        '${ord.amount} ${ord.currency}',
                        style: TextStyle(color: c.textPrimary, fontSize: 22, fontWeight: FontWeight.w800),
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
              ...ord.payTo.entries.map((e) => Padding(
                    padding: const EdgeInsets.only(bottom: 8),
                    child: Row(
                      children: [
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(e.key.toUpperCase(), style: TextStyle(color: c.textMuted, fontSize: 10)),
                              Directionality(
                                textDirection: TextDirection.ltr,
                                child: SelectableText(
                                  e.value,
                                  style: TextStyle(color: c.textPrimary, fontSize: 13.5, fontWeight: FontWeight.w600),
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
                  )),
              if (ord.way == 'sbp' || ord.way == 'ngn') ...[
                const Divider(height: 16),
                Row(
                  children: [
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text('COMMENT / NARRATION', style: TextStyle(color: c.textMuted, fontSize: 10)),
                          Directionality(
                            textDirection: TextDirection.ltr,
                            child: SelectableText(
                              ord.code,
                              style: TextStyle(color: c.accent, fontSize: 16, fontWeight: FontWeight.w800),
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
        Text(
          ord.notice,
          style: TextStyle(color: c.textSecondary, fontSize: 11),
        ),
        const SizedBox(height: 12),
        FilledButton(
          onPressed: () => setState(() {
            _noteCtrl.clear();
            _step = 'paid';
          }),
          child: const Text('I paid'),
        ),
        const SizedBox(height: 6),
        TextButton(
          onPressed: ctrl.busy
              ? null
              : () async {
                  final ok = await ctrl.cancelOrder();
                  if (ok && mounted) Navigator.pop(context);
                },
          child: Text('Cancel order', style: TextStyle(color: c.textMuted)),
        ),
      ],
    );
  }

  Widget _buildPaidStep(NdColors c, PayController ctrl, PayOrderView ord) {
    final label = ord.way == 'usdt'
        ? 'Your Bybit UID or the transfer time'
        : (ord.way == 'sbp'
            ? 'Time of the transfer (for example 14:32)'
            : 'Time of the transfer and the session ID if your bank shows one');
    final valid = _isNoteValid(ord, _noteCtrl.text);

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(label, style: TextStyle(color: c.textSecondary, fontSize: 12.5)),
        const SizedBox(height: 8),
        Directionality(
          textDirection: TextDirection.ltr,
          child: TextField(
            controller: _noteCtrl,
            onChanged: (_) => setState(() {}),
            style: TextStyle(color: c.textPrimary, fontSize: 13),
            decoration: InputDecoration(
              hintText: 'Enter proof note',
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
        if (ctrl.errorMessage.isNotEmpty) ...[
          const SizedBox(height: 6),
          Text(ctrl.errorMessage, style: TextStyle(color: c.danger, fontSize: 12)),
        ],
        const SizedBox(height: 14),
        FilledButton(
          onPressed: (!valid || ctrl.busy)
              ? null
              : () async {
                  final toSend = _noteCtrl.text.trim();
                  final res = await ctrl.claim(toSend);
                  if (res != null && mounted) {
                    ctrl.startPolling(onActive: widget.onPlanActivated);
                    setState(() => _step = 'status');
                  } else if (ctrl.errorReason == 'bad_state' && mounted) {
                    setState(() => _step = 'status');
                  }
                },
          child: Text(ctrl.busy ? 'Sending...' : 'Send'),
        ),
        const SizedBox(height: 6),
        TextButton(
          onPressed: () => setState(() => _step = 'card'),
          child: const Text('Back to payment card'),
        ),
      ],
    );
  }

  Widget _buildStatusStep(NdColors c, PayController ctrl, PayOrderView ord) {
    String headline = 'Checking your payment';
    String body = 'Usually under 1 hour (08:00–23:00). This screen checks every 5 seconds.';
    Color tone = c.accent;

    switch (ord.status) {
      case PayStatus.active:
        headline = 'Active';
        body = ord.endsAt != null
            ? 'Active until ${ord.endsAt!.toLocal().toString().substring(0, 16)}. Tap ON to connect.'
            : 'Your plan is active. Tap ON.';
        tone = c.okGreen;
        break;
      case PayStatus.partial:
        headline = 'We received part of your payment';
        body = 'Send ${ord.shortfallAmount} ${ord.currency} more to the same place with code ${ord.code}.';
        tone = c.accentSoft;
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
              Text(headline, style: TextStyle(color: tone, fontSize: 15, fontWeight: FontWeight.w700)),
              const SizedBox(height: 6),
              Text(body, style: TextStyle(color: c.textPrimary, fontSize: 12.5, height: 1.4)),
              if (ctrl.errorReason == 'network_error') ...[
                const SizedBox(height: 6),
                Text('Cannot reach server right now. Retrying...', style: TextStyle(color: c.accentSoft, fontSize: 11.5)),
              ],
            ],
          ),
        ),
        const SizedBox(height: 14),
        if (ord.status == PayStatus.active)
          FilledButton(
            onPressed: () {
              Navigator.pop(context);
              widget.onTapPowerOn();
            },
            child: const Text('ON'),
          )
        else if (ord.status == PayStatus.partial || ord.status == PayStatus.expired || ord.status == PayStatus.rejected)
          FilledButton(
            onPressed: () => setState(() => _step = 'paid'),
            child: Text(ord.status == PayStatus.expired ? 'I paid' : 'I paid again'),
          ),
        if (ord.status == PayStatus.partial) ...[
          const SizedBox(height: 8),
          OutlinedButton(
            onPressed: () => setState(() => _step = 'card'),
            child: const Text('Show payment details'),
          ),
        ],
      ],
    );
  }
}
