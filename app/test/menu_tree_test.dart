import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_svg/flutter_svg.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neverdark/ui/app.dart';

Future<void> pumpApp(WidgetTester tester) async {
  await tester.pumpWidget(const ProviderScope(child: NeverdarkApp()));
  await tester.pump();
}

/// pumpApp, then let the 2.5 s splash finish and dismiss the first-run
/// onboarding overlay, so the tabs can be tapped.
Future<void> pumpAppPastSplash(WidgetTester tester) async {
  FlutterSecureStorage.setMockInitialValues({'nd_onboarding_done': 'true'});
  await pumpApp(tester);
  await tester.pump(const Duration(seconds: 3));
  await tester.pump();
  if (find.byIcon(Icons.close).evaluate().isNotEmpty) {
    await tester.tap(find.byIcon(Icons.close).first);
    await tester.pump();
  }
}

void main() {
  group('menu tree: exactly 3 bottom tabs', () {
    testWidgets(
      'Home, Ghost Split, Settings — and no Account, Plan or Weather tab',
      (WidgetTester tester) async {
        await pumpApp(tester);
        expect(find.byKey(const Key('navHome')), findsOneWidget);
        expect(find.byKey(const Key('navGhostSplit')), findsOneWidget);
        expect(find.byKey(const Key('navSettings')), findsOneWidget);
        expect(find.text('Plan'), findsNothing);
        expect(find.text('Weather'), findsNothing);
      },
    );

    testWidgets(
      'Home is minimal: power, status, location strip; no detail cards',
      (WidgetTester tester) async {
        await pumpApp(tester);
        expect(find.byIcon(Icons.power_settings_new), findsWidgets);
        expect(find.byKey(const Key('locationStrip')), findsOneWidget);
        expect(find.text('NETWORK RESILIENCE'), findsNothing);
        expect(find.text('ROUTE'), findsNothing);
        expect(find.text('DATA USED'), findsNothing);
        expect(find.byType(Switch), findsNothing);
      },
    );

    testWidgets('splash shows the new mark on near-black before onboarding', (
      WidgetTester tester,
    ) async {
      await pumpApp(tester);
      expect(find.byKey(const Key('splashMark')), findsOneWidget);
      expect(find.byType(SvgPicture), findsWidgets);
    });
  });

  group('menu tree: Locations sheet', () {
    testWidgets('All and Saved show locations without provisioned servers', (
      WidgetTester tester,
    ) async {
      await pumpAppPastSplash(tester);
      await tester.ensureVisible(find.byKey(const Key('locationStrip')));
      await tester.tap(find.byKey(const Key('locationStrip')));
      // Let the sheet's entrance animation finish (it advances per frame).
      for (var i = 0; i < 5; i++) {
        await tester.pump(const Duration(milliseconds: 100));
      }
      expect(find.text('Locations'), findsOneWidget);
      expect(find.text('All'), findsOneWidget);
      expect(find.text('Saved'), findsOneWidget);
      // No ping data in tests, so Fastest is empty; Singapore sits below the
      // fold in All locations — drag the sheet's own list in small steps
      // until the row is built. (scrollUntilVisible cannot be used: the
      // sheet holds more than one Scrollable — the search field's too.)
      await tester.dragUntilVisible(
        find.descendant(
          of: find.byType(ListView),
          matching: find.text('Singapore'),
        ),
        find.byType(ListView),
        const Offset(0, -100),
      );
      await tester.pump();
      expect(find.text('Singapore'), findsWidgets);
      expect(find.text('Singapore · Coming soon'), findsOneWidget);
      await tester.enterText(find.byType(TextField), 'London');
      await tester.pump();
      expect(find.text('London · Coming soon'), findsOneWidget);
      await tester.enterText(find.byType(TextField), '');
      await tester.pump();
      expect(find.textContaining('Coming soon'), findsWidgets);
      await tester.tap(find.text('Saved'));
      await tester.pump();
      // The app ships with Germany and Switzerland pre-saved.
      expect(find.text('Switzerland'), findsOneWidget);
      expect(find.text('Germany'), findsWidgets);
      // Opening the sheet starts the weather probes, whose socket-connect
      // timeout timers (4 s) must fire before the test ends, or the
      // framework fails the test on pending timers.
      for (var i = 0; i < 3; i++) {
        await tester.pump(const Duration(seconds: 2));
      }
      await tester.pump();
    });
  });

  group('menu tree: Ghost Split tab', () {
    testWidgets(
      'master switch, per-type General | Selective, preset chips, counts',
      (WidgetTester tester) async {
        await pumpAppPastSplash(tester);
        await tester.tap(find.byKey(const Key('navGhostSplit')));
        await tester.pump();
        expect(find.text('WEBSITES'), findsOneWidget);
        expect(find.text('APPS'), findsOneWidget);
        expect(find.text('General'), findsNWidgets(2));
        expect(find.text('Selective'), findsNWidgets(2));
        expect(
          find.text('General: VPN everywhere except the list.'),
          findsNWidgets(2),
        );
        expect(find.text('Websites on the list'), findsOneWidget);
        expect(find.text('Apps on the list'), findsOneWidget);
        expect(find.text('2'), findsNWidgets(2));
        for (final chip in ['✓ Banks', '✓ Gov', '✓ Maps', '✓ Taxi']) {
          expect(find.text(chip), findsOneWidget);
        }
        // Switch Websites to Selective: the meaning line changes.
        await tester.tap(find.text('Selective').first);
        await tester.pump();
        expect(find.text('Selective: VPN only for the list.'), findsOneWidget);
        // Un-tap the Banks chip: the Websites list count drops to 1.
        await tester.tap(find.text('✓ Banks'));
        await tester.pump();
        expect(find.text('1'), findsOneWidget);
        expect(find.text('2'), findsOneWidget);
      },
    );
  });

  group('menu tree: Settings → Account → Plan', () {
    testWidgets('Settings rows carry their current state as subtitles', (
      WidgetTester tester,
    ) async {
      await pumpAppPastSplash(tester);
      await tester.tap(find.byKey(const Key('navSettings')));
      await tester.pump();
      expect(find.text('Trial · 3 days left'), findsOneWidget);
      expect(find.text('Version 2.0.0 · Build 39'), findsOneWidget);
      expect(find.text('English · Dark'), findsOneWidget);
    });

    testWidgets('Account screen, then Choose plan opens the Plan screen', (
      WidgetTester tester,
    ) async {
      await pumpAppPastSplash(tester);
      await tester.tap(find.byKey(const Key('navSettings')));
      await tester.pump();
      await tester.tap(find.text('Account'));
      await tester.pump();
      expect(find.text('Choose plan'), findsOneWidget);
      expect(find.text('ACCOUNT KEY'), findsOneWidget);
      expect(find.text('YOUR DEVICES'), findsOneWidget);
      await tester.ensureVisible(find.text('Choose plan'));
      await tester.tap(find.text('Choose plan'));
      // Let the catalogue fetch (mocked HttpClient → 400) resolve.
      await tester.pump(const Duration(seconds: 1));
      await tester.pump();
      expect(find.text('Choose your plan'), findsOneWidget);
      expect(find.text('One month of VPN access'), findsOneWidget);
      for (final cur in ['RUB', 'USD', 'NGN', 'Crypto']) {
        expect(find.text(cur), findsOneWidget);
      }
      // No server in the test: the catalogue cannot load, and the screen
      // says so instead of showing a fake plan list.
      expect(find.text('Could not load plan prices.'), findsOneWidget);
      expect(find.text('Try again'), findsOneWidget);
    });
  });
}
