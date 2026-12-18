import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neverdark/ui/app.dart';

void main() {
  const vpnChannel = MethodChannel('com.otsi.neverdark/vpn');

  tearDown(() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(vpnChannel, null);
  });

  testWidgets(
    'Home surfaces native FAILED state and lastError instead of silent Not connected',
    (WidgetTester tester) async {
      FlutterSecureStorage.setMockInitialValues({'nd_onboarding_done': 'true'});
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(vpnChannel, (MethodCall call) async {
            if (call.method == 'getStatus') {
              return <String, dynamic>{
                'native': true,
                'state': 'FAILED',
                'protected': false,
                'errorCode': 'E400',
                'lastError':
                    'listen tcp 127.0.0.1:10808: bind: address already in use',
                'internetState': 'ONLINE',
                'networkLabel': 'Wi-Fi',
              };
            }
            return null;
          });

      await tester.pumpWidget(const ProviderScope(child: NeverdarkApp()));
      await tester.pump(const Duration(seconds: 3));
      await tester.pump();

      expect(find.text('Connection failed'), findsOneWidget);
      expect(
        find.text(
          '[E400] listen tcp 127.0.0.1:10808: bind: address already in use',
        ),
        findsOneWidget,
      );
      expect(find.text('Fix connection'), findsOneWidget);
    },
  );

  testWidgets(
    'Home surfaces DISCONNECTED lastError when native stops after an error',
    (WidgetTester tester) async {
      FlutterSecureStorage.setMockInitialValues({'nd_onboarding_done': 'true'});
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(vpnChannel, (MethodCall call) async {
            if (call.method == 'getStatus') {
              return <String, dynamic>{
                'native': true,
                'state': 'DISCONNECTED',
                'protected': false,
                'errorCode': '',
                'lastError': 'Tunnel exited unexpectedly',
                'internetState': 'ONLINE',
                'networkLabel': 'Wi-Fi',
              };
            }
            return null;
          });

      await tester.pumpWidget(const ProviderScope(child: NeverdarkApp()));
      await tester.pump(const Duration(seconds: 3));
      await tester.pump();

      expect(find.text('Not connected'), findsOneWidget);
      expect(find.text('Tunnel exited unexpectedly'), findsOneWidget);
      expect(find.byType(NeverdarkApp), findsOneWidget);
    },
  );
}
