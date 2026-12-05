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

  static Future<Map<String, dynamic>> validateConfig(String serverConfig) async {
    try {
      final res = await _channel.invokeMapMethod<String, dynamic>('validateConfig', {
        'serverConfig': serverConfig,
      });
      return res ?? const {'valid': false, 'error': 'Empty response'};
    } on MissingPluginException {
      final trimmed = serverConfig.trim();
      final looksValid = trimmed.startsWith('vless://') ||
          trimmed.startsWith('trojan://') ||
          trimmed.startsWith('ss://') ||
          trimmed.startsWith('{');
      return looksValid
          ? const {'valid': true, 'label': 'Preview Endpoint'}
          : const {'valid': false, 'error': 'Use vless://, trojan://, ss://, or Xray JSON'};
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
      return res ?? const {'state': 'CONNECTING', 'native': true, 'protected': false};
    } on MissingPluginException {
      return const {'state': 'PREVIEW', 'native': false, 'protected': false};
    } catch (e) {
      return {'state': 'ERROR', 'error': e.toString(), 'native': false, 'protected': false};
    }
  }

  static Future<Map<String, dynamic>> getStatus() async {
    try {
      final res = await _channel.invokeMapMethod<String, dynamic>('getStatus');
      return res ?? const {'state': 'DISCONNECTED', 'native': true, 'protected': false};
    } on MissingPluginException {
      return const {'state': 'PREVIEW', 'native': false, 'protected': false};
    } catch (_) {
      return const {'state': 'DISCONNECTED', 'native': false, 'protected': false};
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

  static Future<bool> openBatterySettings() async {
    try {
      final ok = await _channel.invokeMethod<bool>('openBatterySettings');
      return ok ?? false;
    } catch (_) {
      return false;
    }
  }
}
