import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neverdark/domain/pay_models.dart';
import 'package:neverdark/features/pay/telegram_link_card.dart';

Widget _wrap(Widget child) => MaterialApp(home: Scaffold(body: child));

void main() {
  testWidgets('generates code and refreshes to linked state', (tester) async {
    var linked = false;
    await tester.pumpWidget(_wrap(TelegramLinkCard(
      baseUrl: 'https://api.example',
      accountKey: 'ND-AAAA-BBBB-CCCC-DDDD',
      cardColor: const Color(0xFF14120E),
      borderColor: const Color(0xFF2A2318),
      accentColor: const Color(0xFFD4A84F),
      textPrimary: Colors.white,
      textSecondary: Colors.white70,
      textMuted: Colors.grey,
      textOnAccent: Colors.black,
      fetchStatus: (_, __) async => TelegramLinkStatus(
        linked: linked,
        telegramId: linked ? 1712475264 : null,
        botUsername: 'neverdark_test_bot',
      ),
      createCode: (_, __) async => BlueprintLinkCode(
        code: 'A1B2C3D4',
        expiresInSeconds: 600,
        botUsername: 'neverdark_test_bot',
        createdAt: DateTime.now(),
      ),
    )));
    await tester.pumpAndSettle();

    expect(find.text('Link Telegram account'), findsOneWidget);
    await tester.tap(find.text('Link Telegram account'));
    await tester.pumpAndSettle();

    expect(find.text('/link A1B2C3D4'), findsOneWidget);
    expect(find.textContaining('@neverdark_test_bot'), findsOneWidget);
    expect(find.text('Copy code'), findsOneWidget);
    expect(find.text('Telegram connected'), findsNothing);

    linked = true;
    await tester.tap(find.text('Check status'));
    await tester.pumpAndSettle();

    expect(find.text('Telegram connected'), findsOneWidget);
    expect(find.textContaining('1712475264'), findsOneWidget);
  });

  testWidgets('handles backend unavailable without claiming connected',
      (tester) async {
    await tester.pumpWidget(_wrap(TelegramLinkCard(
      baseUrl: 'https://api.example',
      accountKey: 'ND-AAAA-BBBB-CCCC-DDDD',
      cardColor: const Color(0xFF14120E),
      borderColor: const Color(0xFF2A2318),
      accentColor: const Color(0xFFD4A84F),
      textPrimary: Colors.white,
      textSecondary: Colors.white70,
      textMuted: Colors.grey,
      textOnAccent: Colors.black,
      fetchStatus: (_, __) async => throw Exception('offline'),
      createCode: (_, __) async => throw const PayError(
        statusCode: 429,
        reason: 'RATE_LIMITED',
        message: 'Too many',
      ),
    )));
    await tester.pumpAndSettle();

    expect(find.textContaining('Unable to reach NEVERDARK'), findsOneWidget);
    expect(find.text('Telegram connected'), findsNothing);

    await tester.tap(find.text('Link Telegram account'));
    await tester.pumpAndSettle();
    expect(find.textContaining('Too many code requests'), findsOneWidget);
  });

  testWidgets('handles HTTP 404 status endpoint cleanly and allows code generation',
      (tester) async {
    await tester.pumpWidget(_wrap(TelegramLinkCard(
      baseUrl: 'https://api.example',
      accountKey: 'ND-AAAA-BBBB-CCCC-DDDD',
      cardColor: const Color(0xFF14120E),
      borderColor: const Color(0xFF2A2318),
      accentColor: const Color(0xFFD4A84F),
      textPrimary: Colors.white,
      textSecondary: Colors.white70,
      textMuted: Colors.grey,
      textOnAccent: Colors.black,
      fetchStatus: (_, __) async => throw const PayError(
        statusCode: 404,
        reason: 'not_found',
        message: 'Endpoint not found on server (404).',
      ),
      createCode: (_, __) async => BlueprintLinkCode(
        code: 'E5F6A7B8',
        expiresInSeconds: 600,
        botUsername: 'neverdark_vpn_bot',
        createdAt: DateTime.now(),
      ),
    )));
    await tester.pumpAndSettle();

    expect(find.textContaining('FormatException'), findsNothing);
    expect(
      find.textContaining('Telegram linking status is not available on this server yet'),
      findsOneWidget,
    );
    await tester.tap(find.text('Link Telegram account'));
    await tester.pumpAndSettle();
    expect(find.text('/link E5F6A7B8'), findsOneWidget);
  });
}
