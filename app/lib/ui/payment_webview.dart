import 'package:flutter/material.dart';
import 'package:webview_flutter/webview_flutter.dart';
import '../theme/tokens.dart';

/// In-app checkout browser so users complete Stripe / Paystack / YooKassa / NOWPayments
/// payments without leaving NEVERDARK.
class PaymentWebViewPage extends StatefulWidget {
  final String url;
  final String title;
  final NdColors colors;

  const PaymentWebViewPage({
    super.key,
    required this.url,
    required this.title,
    required this.colors,
  });

  @override
  State<PaymentWebViewPage> createState() => _PaymentWebViewPageState();
}

class _PaymentWebViewPageState extends State<PaymentWebViewPage> {
  late final WebViewController _controller;
  bool _loading = true;

  @override
  void initState() {
    super.initState();
    _controller = WebViewController()
      ..setJavaScriptMode(JavaScriptMode.unrestricted)
      ..setBackgroundColor(widget.colors.bg)
      ..setNavigationDelegate(
        NavigationDelegate(
          onPageStarted: (url) {
            if (mounted) setState(() => _loading = true);
            if (url.contains('/success') || url.contains('status=successful')) {
              if (mounted) Navigator.pop(context, true);
            }
          },
          onPageFinished: (_) {
            if (mounted) setState(() => _loading = false);
          },
        ),
      )
      ..loadRequest(Uri.parse(widget.url));
  }

  @override
  Widget build(BuildContext context) {
    final c = widget.colors;
    return Scaffold(
      backgroundColor: c.bg,
      appBar: AppBar(
        backgroundColor: c.surface,
        foregroundColor: c.textPrimary,
        title: Text(widget.title, style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w600)),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, true),
            child: Text('Verify', style: TextStyle(color: c.accentSoft, fontWeight: FontWeight.w700)),
          ),
        ],
      ),
      body: Stack(
        children: [
          WebViewWidget(controller: _controller),
          if (_loading)
            LinearProgressIndicator(
              color: c.accent,
              backgroundColor: c.surface2,
            ),
        ],
      ),
    );
  }
}
