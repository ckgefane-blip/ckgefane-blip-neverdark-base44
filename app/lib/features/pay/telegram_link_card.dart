import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../data/pay_api.dart';
import '../../domain/pay_models.dart';
import '../../platform/android_vpn_bridge.dart';

/// Customer-facing Telegram account-linking card for the Account screen.
///
/// Uses the authenticated backend routes (`GET /v1/link/status` and
/// `POST /v1/link/code`) bound to `accountKey`. Never marks the account as
/// connected until the backend confirms `linked == true`.
class TelegramLinkCard extends StatefulWidget {
  final String baseUrl;
  final String accountKey;
  final Color cardColor;
  final Color borderColor;
  final Color accentColor;
  final Color textPrimary;
  final Color textSecondary;
  final Color textMuted;
  final Color textOnAccent;
  final Future<TelegramLinkStatus> Function(String baseUrl, String accountKey)?
      fetchStatus;
  final Future<BlueprintLinkCode> Function(String baseUrl, String accountKey)?
      createCode;

  const TelegramLinkCard({
    super.key,
    required this.baseUrl,
    required this.accountKey,
    required this.cardColor,
    required this.borderColor,
    required this.accentColor,
    required this.textPrimary,
    required this.textSecondary,
    required this.textMuted,
    required this.textOnAccent,
    this.fetchStatus,
    this.createCode,
  });

  @override
  State<TelegramLinkCard> createState() => _TelegramLinkCardState();
}

class _TelegramLinkCardState extends State<TelegramLinkCard> {
  TelegramLinkStatus? _status;
  BlueprintLinkCode? _code;
  int _remainingSeconds = 0;
  Timer? _timer;
  bool _loading = false;
  bool _generating = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _refreshStatus();
  }

  @override
  void didUpdateWidget(covariant TelegramLinkCard oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.accountKey != widget.accountKey ||
        oldWidget.baseUrl != widget.baseUrl) {
      _code = null;
      _stopTimer();
      _refreshStatus();
    }
  }

  @override
  void dispose() {
    _stopTimer();
    super.dispose();
  }

  void _stopTimer() {
    _timer?.cancel();
    _timer = null;
  }

  void _startCountdown(int seconds) {
    _stopTimer();
    _remainingSeconds = seconds;
    if (seconds <= 0) return;
    _timer = Timer.periodic(const Duration(seconds: 1), (t) {
      if (!mounted) {
        t.cancel();
        return;
      }
      if (_remainingSeconds <= 1) {
        t.cancel();
        setState(() => _remainingSeconds = 0);
      } else {
        setState(() => _remainingSeconds--);
      }
    });
  }

  String _friendlyError(Object err) {
    if (err is PayError) {
      if (err.statusCode == 401) {
        return 'Session expired or invalid account key. Please restore your key.';
      }
      if (err.statusCode == 404) {
        return 'Telegram linking status is not available on this server yet. You can still generate a link code below.';
      }
      if (err.statusCode == 409 || err.reason == 'ALREADY_LINKED') {
        return 'This account is already linked to Telegram.';
      }
      if (err.statusCode == 429 || err.reason == 'RATE_LIMITED') {
        return 'Too many code requests. Please wait a minute and try again.';
      }
      if (err.reason == 'TELEGRAM_TAKEN') {
        return 'That Telegram account is already linked to another NEVERDARK account.';
      }
      if (err.message.isNotEmpty) return err.message;
    }
    return 'Unable to reach NEVERDARK right now. Check your connection and retry.';
  }

  Future<void> _refreshStatus() async {
    if (widget.accountKey.trim().isEmpty) return;
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final fn = widget.fetchStatus ?? PayApi.fetchTelegramLinkStatus;
      final st = await fn(widget.baseUrl, widget.accountKey);
      if (!mounted) return;
      setState(() {
        _status = st;
        if (st.linked) {
          _code = null;
          _stopTimer();
        }
      });
    } catch (e) {
      if (!mounted) return;
      setState(() => _error = _friendlyError(e));
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  Future<void> _generateCode() async {
    if (widget.accountKey.trim().isEmpty) return;
    setState(() {
      _generating = true;
      _error = null;
    });
    try {
      final fn = widget.createCode ?? PayApi.createTelegramLinkCode;
      final code = await fn(widget.baseUrl, widget.accountKey);
      if (!mounted) return;
      setState(() => _code = code);
      _startCountdown(code.expiresInSeconds);
    } catch (e) {
      if (!mounted) return;
      final msg = _friendlyError(e);
      setState(() => _error = msg);
      if (e is PayError &&
          (e.statusCode == 409 || e.reason == 'ALREADY_LINKED')) {
        await _refreshStatus();
      }
    } finally {
      if (mounted) setState(() => _generating = false);
    }
  }

  String _formatCountdown(int sec) {
    final m = sec ~/ 60;
    final s = sec % 60;
    return '$m:${s.toString().padLeft(2, '0')}';
  }

  @override
  Widget build(BuildContext context) {
    final linked = _status?.linked == true;
    final botName = (_code?.botUsername.isNotEmpty == true)
        ? _code!.botUsername
        : ((_status?.botUsername.isNotEmpty == true)
            ? _status!.botUsername
            : 'neverdark_vpn_bot');
    final expired = _code != null && _remainingSeconds <= 0;

    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: widget.cardColor,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: widget.borderColor),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(
                Icons.send_rounded,
                size: 18,
                color: linked ? const Color(0xFF4ADE80) : widget.accentColor,
              ),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  linked ? 'Telegram connected' : 'Telegram account',
                  style: TextStyle(
                    color: widget.textPrimary,
                    fontSize: 14,
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ),
              IconButton(
                tooltip: 'Refresh status',
                icon: _loading
                    ? SizedBox(
                        width: 14,
                        height: 14,
                        child: CircularProgressIndicator(
                          strokeWidth: 2,
                          color: widget.accentColor,
                        ),
                      )
                    : Icon(Icons.refresh, size: 18, color: widget.textMuted),
                onPressed: _loading ? null : _refreshStatus,
              ),
            ],
          ),
          if (_error != null) ...[
            const SizedBox(height: 6),
            Text(
              _error!,
              style: const TextStyle(color: Color(0xFFF87171), fontSize: 12),
            ),
          ],
          const SizedBox(height: 6),
          if (linked) ...[
            Text(
              _status?.telegramId != null
                  ? 'Linked Telegram ID: ${_status!.telegramId}'
                  : 'Your Telegram account is linked.',
              style: TextStyle(color: widget.textSecondary, fontSize: 12.5),
            ),
            const SizedBox(height: 4),
            Text(
              'Unlinking from the app is not available yet. Contact /paysupport in @$botName if you need help.',
              style: TextStyle(color: widget.textMuted, fontSize: 11.5),
            ),
          ] else if (_code != null) ...[
            Text(
              expired
                  ? 'Code expired. Generate a new code to link your account.'
                  : 'Open @$botName in Telegram and send:',
              style: TextStyle(
                color: expired
                    ? const Color(0xFFFBBF24)
                    : widget.textSecondary,
                fontSize: 12.5,
              ),
            ),
            const SizedBox(height: 8),
            Container(
              width: double.infinity,
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
              decoration: BoxDecoration(
                color: Colors.black26,
                borderRadius: BorderRadius.circular(10),
                border: Border.all(color: widget.borderColor),
              ),
              child: Row(
                children: [
                  Expanded(
                    child: SelectableText(
                      '/link ${_code!.code}',
                      style: TextStyle(
                        color: expired ? widget.textMuted : widget.textPrimary,
                        fontFamily: 'monospace',
                        fontSize: 14,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ),
                  if (!expired)
                    Text(
                      _formatCountdown(_remainingSeconds),
                      style: TextStyle(
                        color: widget.accentColor,
                        fontSize: 12,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                ],
              ),
            ),
            const SizedBox(height: 10),
            Row(
              children: [
                Expanded(
                  child: OutlinedButton.icon(
                    icon: Icon(Icons.copy, size: 15, color: widget.accentColor),
                    label: Text(
                      'Copy code',
                      style: TextStyle(color: widget.textPrimary, fontSize: 12),
                    ),
                    onPressed: expired
                        ? null
                        : () {
                            Clipboard.setData(
                              ClipboardData(text: _code!.code),
                            );
                            ScaffoldMessenger.of(context).showSnackBar(
                              const SnackBar(
                                content: Text('Link code copied'),
                              ),
                            );
                          },
                  ),
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: FilledButton(
                    style: FilledButton.styleFrom(
                      backgroundColor: widget.accentColor,
                      foregroundColor: widget.textOnAccent,
                    ),
                    onPressed: () =>
                        AndroidVpnBridge.openUrl('https://t.me/$botName'),
                    child: const Text('Open bot', style: TextStyle(fontSize: 12)),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 6),
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                TextButton(
                  onPressed: _generating ? null : _generateCode,
                  child: Text(
                    _generating ? 'Generating...' : 'Regenerate code',
                    style: TextStyle(color: widget.accentColor, fontSize: 12),
                  ),
                ),
                TextButton(
                  onPressed: _loading ? null : _refreshStatus,
                  child: Text(
                    'Check status',
                    style: TextStyle(color: widget.textSecondary, fontSize: 12),
                  ),
                ),
              ],
            ),
          ] else ...[
            Text(
              'Link Telegram to manage plans, receive payment confirmations, and contact support without sharing your Account Key.',
              style: TextStyle(color: widget.textSecondary, fontSize: 12.5),
            ),
            const SizedBox(height: 10),
            SizedBox(
              width: double.infinity,
              child: FilledButton.icon(
                style: FilledButton.styleFrom(
                  backgroundColor: widget.accentColor,
                  foregroundColor: widget.textOnAccent,
                ),
                icon: _generating
                    ? SizedBox(
                        width: 14,
                        height: 14,
                        child: CircularProgressIndicator(
                          strokeWidth: 2,
                          color: widget.textOnAccent,
                        ),
                      )
                    : const Icon(Icons.link, size: 16),
                label: Text(
                  _generating ? 'Generating code...' : 'Link Telegram account',
                ),
                onPressed: _generating ? null : _generateCode,
              ),
            ),
          ],
        ],
      ),
    );
  }
}
