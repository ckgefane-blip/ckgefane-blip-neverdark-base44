import 'package:flutter/services.dart';

/// Platform bridge to Android NeverdarkVpnService + Go Xray/tun2socks engine.
class AndroidVpnBridge {
  static const _channel = MethodChannel('com.otsi.neverdark/vpn');

  static Future<bool> prepareVpn() async {
    try {
      final ok = await _channel.invokeMethod<bool>('prepareVpn');
      return ok ?? false;
    } on MissingPluginException {
      return false;
    } catch (_) {
      return false;
    }
  }

  static Future<Map<String, dynamic>> validateConfig(
    String serverConfig,
  ) async {
    try {
      final res = await _channel.invokeMapMethod<String, dynamic>(
        'validateConfig',
        {'serverConfig': serverConfig},
      );
      return res ?? const {'valid': false, 'error': 'Empty response'};
    } on MissingPluginException {
      final trimmed = serverConfig.trim();
      final looksValid = trimmed.startsWith('vless://') ||
          trimmed.startsWith('trojan://') ||
          trimmed.startsWith('ss://') ||
          trimmed.startsWith('{');
      return looksValid
          ? const {'valid': true, 'label': 'Preview Endpoint'}
          : const {
              'valid': false,
              'error': 'Use vless://, trojan://, ss://, or Xray JSON',
            };
    } catch (e) {
      return {'valid': false, 'error': e.toString()};
    }
  }

  static Future<Map<String, dynamic>> connect({
    required String countryCode,
    required bool ghostSplit,
    String serverConfig = '',
    bool killSwitch = false,
    String survivalMode = 'reliability',
  }) async {
    try {
      final res = await _channel.invokeMapMethod<String, dynamic>('connect', {
        'countryCode': countryCode,
        'ghostSplit': ghostSplit,
        'serverConfig': serverConfig,
        'killSwitch': killSwitch,
        'survivalMode': survivalMode,
      });
      return res ??
          const {'state': 'CONNECTING', 'native': true, 'protected': false};
    } on MissingPluginException {
      return const {'state': 'PREVIEW', 'native': false, 'protected': false};
    } catch (e) {
      return {
        'state': 'ERROR',
        'error': e.toString(),
        'native': false,
        'protected': false,
      };
    }
  }

  static Future<Map<String, dynamic>> getStatus() async {
    try {
      final res = await _channel.invokeMapMethod<String, dynamic>('getStatus');
      return res ??
          const {'state': 'DISCONNECTED', 'native': true, 'protected': false};
    } on MissingPluginException {
      return const {'state': 'PREVIEW', 'native': false, 'protected': false};
    } catch (_) {
      return const {
        'state': 'DISCONNECTED',
        'native': false,
        'protected': false,
      };
    }
  }

  /// NEXUS engine flag. Defaults to false on the device; nothing calls this
  /// until the owner exposes a switch, so production behaviour is unchanged.
  static Future<bool> nexusSetEnabled(bool enabled) async {
    try {
      return await _channel.invokeMethod<bool>('nexusSetEnabled', {
            'enabled': enabled,
          }) ??
          false;
    } catch (_) {
      return false;
    }
  }

  static Future<Map<String, dynamic>> nexusState() async {
    try {
      return await _channel.invokeMapMethod<String, dynamic>('nexusState') ??
          const {'enabled': false, 'ready': false, 'active': false};
    } catch (_) {
      return const {'enabled': false, 'ready': false, 'active': false};
    }
  }

  /// Requests a 24 h device certificate (key stays in the Android Keystore).
  static Future<Map<String, dynamic>> nexusProvision({
    required String baseUrl,
    required String accountKey,
    required String deviceId,
  }) async {
    try {
      return await _channel.invokeMapMethod<String, dynamic>('nexusProvision', {
            'baseUrl': baseUrl,
            'accountKey': accountKey,
            'deviceId': deviceId,
          }) ??
          const {'ok': false, 'error': 'no response'};
    } catch (e) {
      return {'ok': false, 'error': e.toString()};
    }
  }

  static Future<void> disconnect() async {
    try {
      await _channel.invokeMethod('disconnect');
    } catch (_) {}
  }

  static Future<void> pauseForPortal() async {
    try {
      await _channel.invokeMethod('pauseForPortal');
    } catch (_) {}
  }

  static Future<void> resumeAfterPortal() async {
    try {
      await _channel.invokeMethod('resumeAfterPortal');
    } catch (_) {}
  }

  static Future<void> setGhostSplit(bool enabled) async {
    try {
      await _channel.invokeMethod('setGhostSplit', {'enabled': enabled});
    } catch (_) {}
  }

  static Future<bool> openUrl(String url) async {
    try {
      final ok = await _channel.invokeMethod<bool>('openUrl', {'url': url});
      return ok ?? false;
    } catch (_) {
      return false;
    }
  }

  static Future<bool> openAlwaysOnSettings() async {
    try {
      final ok = await _channel.invokeMethod<bool>('openAlwaysOnSettings');
      return ok ?? false;
    } catch (_) {
      return false;
    }
  }

  static Future<bool> consumeUpdateNotification() async {
    try {
      return await _channel.invokeMethod<bool>('consumeUpdateNotification') ??
          false;
    } on PlatformException {
      return false;
    } on MissingPluginException {
      return false;
    }
  }

  static Future<bool?> configureUpdateChecks({
    required String baseUrl,
    bool? enabled,
  }) async {
    try {
      return await _channel.invokeMethod<bool>('scheduleUpdateCheck', {
        'baseUrl': baseUrl,
        'enabled': enabled,
      });
    } catch (_) {
      return null;
    }
  }

  static Future<bool> notifyAppUpdate({
    required String latestVersion,
    required int latestBuild,
    required String apkUrl,
  }) async {
    try {
      final ok = await _channel.invokeMethod<bool>('notifyAppUpdate', {
        'latestVersion': latestVersion,
        'latestBuild': latestBuild,
        'apkUrl': apkUrl,
      });
      return ok ?? false;
    } catch (_) {
      return false;
    }
  }

  static Future<bool> openBatterySettings() async {
    try {
      final ok = await _channel.invokeMethod<bool>('openBatterySettings');
      return ok ?? false;
    } catch (_) {
      return false;
    }
  }

  static Future<bool> isIgnoringBatteryOptimizations() async {
    try {
      final ok =
          await _channel.invokeMethod<bool>('isIgnoringBatteryOptimizations');
      return ok ?? true;
    } catch (_) {
      return true;
    }
  }

  static Future<bool> requestIgnoreBatteryOptimizations() async {
    try {
      final ok = await _channel
          .invokeMethod<bool>('requestIgnoreBatteryOptimizations');
      return ok ?? false;
    } catch (_) {
      return false;
    }
  }

  static Future<bool?> requestUpdateInstallPermission() async {
    try {
      return await _channel
          .invokeMethod<bool>('requestUpdateInstallPermission');
    } on PlatformException {
      return null;
    } on MissingPluginException {
      return null;
    }
  }

  static Future<String> downloadAndInstallUpdate({
    required String url,
    required String version,
    required int build,
  }) async {
    try {
      final state =
          await _channel.invokeMethod<String>('downloadAndInstallUpdate', {
        'url': url,
        'version': version,
        'build': build,
      });
      return state ?? 'error';
    } catch (_) {
      return 'error';
    }
  }

  static Future<Map<String, dynamic>> getUpdateDownloadState() async {
    try {
      final res = await _channel
          .invokeMapMethod<String, dynamic>('getUpdateDownloadState');
      return res ?? const {};
    } catch (_) {
      return const {};
    }
  }
}
