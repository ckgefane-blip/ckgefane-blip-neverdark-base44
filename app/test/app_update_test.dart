import 'package:flutter_test/flutter_test.dart';
import 'package:neverdark/services/app_update.dart';

const _latest = AppUpdateInfo(
  latestVersion: '2.0.0',
  latestBuild: 39,
  apkUrl:
      'https://otsi.cc/downloads/neverdark-vpn/neverdark-vpn-release.apk?v=2.0.0-39',
  releaseNotes: ['New checkout screen when you choose a plan'],
);

void main() {
  group('compareAppVersions', () {
    test('2.0.0 is newer than 1.9.9 (numeric, not text)', () {
      expect(compareAppVersions('2.0.0', '1.9.9'), greaterThan(0));
      expect(compareAppVersions('1.9.9', '2.0.0'), lessThan(0));
    });
    test('equal versions compare as 0, missing segments count as 0', () {
      expect(compareAppVersions('2.0.0', '2.0.0'), 0);
      expect(compareAppVersions('2.0', '2.0.0'), 0);
      expect(compareAppVersions('2.0.0', '2.0'), 0);
      expect(compareAppVersions('2.0.0', '2.0.0.1'), lessThan(0));
    });
    test('non-numeric segments count as 0', () {
      expect(compareAppVersions('2.0.x', '2.0.0'), 0);
    });
  });

  group('splitFullVersion', () {
    test('splits version and build', () {
      expect(splitFullVersion('2.0.0+39'), ('2.0.0', 39));
      expect(splitFullVersion('2.0.0'), ('2.0.0', 0));
      expect(splitFullVersion('2.0.0+abc'), ('2.0.0', 0));
      expect(splitFullVersion(''), ('', 0));
    });
  });

  group('isUpdateAvailable', () {
    test('older build of the same version is an update', () {
      expect(
        isUpdateAvailable(
          installedVersion: '2.0.0',
          installedBuild: 35,
          latest: _latest,
        ),
        isTrue,
      );
    });
    test('same version and build is not an update', () {
      expect(
        isUpdateAvailable(
          installedVersion: '2.0.0',
          installedBuild: 39,
          latest: _latest,
        ),
        isFalse,
      );
    });
    test('newer build of the same version is not an update', () {
      expect(
        isUpdateAvailable(
          installedVersion: '2.0.0',
          installedBuild: 40,
          latest: _latest,
        ),
        isFalse,
      );
    });
    test('older version is an update even with a higher build number', () {
      expect(
        isUpdateAvailable(
          installedVersion: '1.9.9',
          installedBuild: 99,
          latest: _latest,
        ),
        isTrue,
      );
    });
    test('no banner when the policy is missing or unusable', () {
      expect(
        isUpdateAvailable(
          installedVersion: '2.0.0',
          installedBuild: 35,
          latest: const AppUpdateInfo(
            latestVersion: '',
            latestBuild: 0,
            apkUrl: '',
          ),
        ),
        isFalse,
      );
      expect(
        isUpdateAvailable(
          installedVersion: '2.0.0',
          installedBuild: 35,
          latest: const AppUpdateInfo(
            latestVersion: '2.0.0',
            latestBuild: 39,
            apkUrl: '',
          ),
        ),
        isFalse,
      );
    });
    test('no banner when the installed version is unknown', () {
      expect(
        isUpdateAvailable(
          installedVersion: '',
          installedBuild: 0,
          latest: _latest,
        ),
        isFalse,
      );
    });
  });

  group('AppUpdateInfo.fromPolicy', () {
    test('null policy means no usable update', () {
      final info = AppUpdateInfo.fromPolicy(null);
      expect(info.isUsable, isFalse);
      expect(info.releaseNotes, isEmpty);
    });
    test('missing fields fall back to empty, never throw', () {
      final info = AppUpdateInfo.fromPolicy(const <String, dynamic>{});
      expect(info.isUsable, isFalse);
      expect(info.latestBuild, 0);
      expect(info.minVersion, '');
    });
    test('release notes keep only non-empty strings', () {
      final info = AppUpdateInfo.fromPolicy({
        'latestAppVersion': '2.0.0',
        'latestAppBuild': 39,
        'apkUrl': 'https://example.invalid/app.apk',
        'releaseNotes': ['Real note', '', '   ', 42, null],
      });
      expect(info.isUsable, isTrue);
      expect(info.releaseNotes, ['Real note']);
    });
  });

  group('shouldShowWhatsNew', () {
    test('shows once after an update to the version the notes describe', () {
      expect(
        shouldShowWhatsNew(
          lastSeenFullVersion: '2.0.0+35',
          installedVersion: '2.0.0',
          installedBuild: 39,
          latest: _latest,
        ),
        isTrue,
      );
    });
    test('does not show again on the next launch of the same version', () {
      expect(
        shouldShowWhatsNew(
          lastSeenFullVersion: '2.0.0+39',
          installedVersion: '2.0.0',
          installedBuild: 39,
          latest: _latest,
        ),
        isFalse,
      );
    });
    test('does not show on a fresh install (nothing recorded yet)', () {
      expect(
        shouldShowWhatsNew(
          lastSeenFullVersion: null,
          installedVersion: '2.0.0',
          installedBuild: 39,
          latest: _latest,
        ),
        isFalse,
      );
    });
    test('shows nothing when the policy carries no notes', () {
      const noNotes = AppUpdateInfo(
        latestVersion: '2.0.0',
        latestBuild: 39,
        apkUrl: 'https://example.invalid/app.apk',
      );
      expect(
        shouldShowWhatsNew(
          lastSeenFullVersion: '2.0.0+35',
          installedVersion: '2.0.0',
          installedBuild: 39,
          latest: noNotes,
        ),
        isFalse,
      );
    });
    test('does not show notes for a version the phone does not have', () {
      // Installed 2.0.0+35, notes describe 2.0.0+39: the update card
      // is the right notice here, not a What's-new sheet.
      expect(
        shouldShowWhatsNew(
          lastSeenFullVersion: '2.0.0+34',
          installedVersion: '2.0.0',
          installedBuild: 35,
          latest: _latest,
        ),
        isFalse,
      );
    });
  });
}
