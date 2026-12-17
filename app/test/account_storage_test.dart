import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:neverdark/services/control_plane_client.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test(
    'reopening preserves the saved account and completed onboarding',
    () async {
      FlutterSecureStorage.setMockInitialValues({});
      await ControlPlaneClient.saveAccountKey('test-account-key');
      await ControlPlaneClient.setOnboardingDone(true);

      final first = await ControlPlaneClient.loadLocalState();
      final reopened = await ControlPlaneClient.loadLocalState();

      expect(reopened['accountKey'], 'test-account-key');
      expect(reopened['onboardingDone'], 'true');
      expect(reopened['deviceId'], first['deviceId']);
    },
  );

  test('a saved account skips onboarding even without the completion flag',
      () async {
    FlutterSecureStorage.setMockInitialValues({});
    await ControlPlaneClient.saveAccountKey('test-account-key');

    final reopened = await ControlPlaneClient.loadLocalState();

    expect(reopened['accountKey'], 'test-account-key');
    expect(reopened['onboardingDone'], 'true');
  });

  test('a missing account stays missing even after onboarding', () async {
    FlutterSecureStorage.setMockInitialValues({'nd_onboarding_done': 'true'});

    final state = await ControlPlaneClient.loadLocalState();

    expect(state['accountKey'], isNull);
    expect(state['onboardingDone'], 'true');
  });
}
