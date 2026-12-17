// App-update logic: numeric version comparison, the "Update Available"
// check, and the once-per-version "What's new" rule.
//
// Pure Dart (no Flutter imports) so it is unit-testable without a widget
// binding. All version comparisons are numeric per dotted segment —
// 2.0.0 is newer than 1.9.9 — never plain text comparison.

/// What the signed policy says about the latest app build.
class AppUpdateInfo {
  /// Latest version string, e.g. "2.0.0".
  final String latestVersion;

  /// Latest build number, e.g. 39.
  final int latestBuild;

  /// Where to download the latest APK.
  final String apkUrl;

  /// Minimum version that may keep running, e.g. "2.0.0".
  /// Empty means updates are optional (no forced update).
  final String minVersion;

  /// Plain-language lines describing the latest version. Empty means the
  /// policy carries no notes for this version.
  final List<String> releaseNotes;

  const AppUpdateInfo({
    required this.latestVersion,
    required this.latestBuild,
    required this.apkUrl,
    this.minVersion = '',
    this.releaseNotes = const [],
  });

  /// Parses the policy's `appUpdate` block. Missing, empty or malformed
  /// fields fall back to "no usable update" instead of throwing: a bad
  /// policy must never produce a wrong banner.
  factory AppUpdateInfo.fromPolicy(Map<String, dynamic>? appUpdate) {
    if (appUpdate == null) {
      return const AppUpdateInfo(latestVersion: '', latestBuild: 0, apkUrl: '');
    }
    final notes = appUpdate['releaseNotes'];
    return AppUpdateInfo(
      latestVersion: (appUpdate['latestAppVersion'] as String?) ?? '',
      latestBuild: (appUpdate['latestAppBuild'] as num?)?.toInt() ?? 0,
      apkUrl: (appUpdate['apkUrl'] as String?) ?? '',
      minVersion: (appUpdate['minAppVersion'] as String?) ?? '',
      releaseNotes: notes is List
          ? notes
              .whereType<String>()
              .map((s) => s.trim())
              .where((s) => s.isNotEmpty)
              .toList()
          : const [],
    );
  }

  /// True only when the policy actually names a newer build to download.
  bool get isUsable => latestVersion.isNotEmpty && apkUrl.isNotEmpty;
}

/// Numeric dotted-version comparison: 2.0.0 > 1.9.9, 2.0.0 == 2.0.0,
/// 2.0 == 2.0.0. Non-numeric segments count as 0. Returns a negative
/// number when [a] is older, 0 when equal, a positive number when newer.
int compareAppVersions(String a, String b) {
  final aParts = a.split('.');
  final bParts = b.split('.');
  final len = aParts.length > bParts.length ? aParts.length : bParts.length;
  for (var i = 0; i < len; i++) {
    final av = i < aParts.length ? int.tryParse(aParts[i].trim()) ?? 0 : 0;
    final bv = i < bParts.length ? int.tryParse(bParts[i].trim()) ?? 0 : 0;
    if (av != bv) return av - bv;
  }
  return 0;
}

/// Splits a "version+build" string such as "2.0.0+39" into its version
/// part ("2.0.0") and build number (39). A missing or non-numeric build
/// is 0.
(String, int) splitFullVersion(String full) {
  final idx = full.indexOf('+');
  if (idx < 0) return (full, 0);
  return (
    full.substring(0, idx),
    int.tryParse(full.substring(idx + 1).trim()) ?? 0,
  );
}

/// True when the policy names a newer build than the installed one: first
/// the version string decides, and the build number only breaks a tie on
/// equal versions. False when the policy is unusable or the installed
/// version is unknown — never show a banner on a guess.
bool isUpdateAvailable({
  required String installedVersion,
  required int installedBuild,
  required AppUpdateInfo latest,
}) {
  if (!latest.isUsable) return false;
  if (installedVersion.isEmpty) return false;
  final c = compareAppVersions(latest.latestVersion, installedVersion);
  if (c != 0) return c > 0;
  return latest.latestBuild > installedBuild;
}

/// True when the app should show the "What's new in this version" sheet
/// once: the app really was just updated (a previous version was recorded
/// and this one differs), the installed build IS the version the policy's
/// release notes describe, and the policy actually carries notes for it.
/// A fresh install (nothing recorded yet) never shows it, and an install
/// older than the notes' version never shows notes written for a build
/// it does not have.
bool shouldShowWhatsNew({
  required String? lastSeenFullVersion,
  required String installedVersion,
  required int installedBuild,
  required AppUpdateInfo latest,
}) {
  if (lastSeenFullVersion == null || lastSeenFullVersion.isEmpty) return false;
  if (installedVersion.isEmpty) return false;
  if ('$installedVersion+$installedBuild' == lastSeenFullVersion) return false;
  if (!latest.isUsable || latest.releaseNotes.isEmpty) return false;
  if (compareAppVersions(installedVersion, latest.latestVersion) != 0)
    return false;
  if (installedBuild != latest.latestBuild) return false;
  return true;
}
