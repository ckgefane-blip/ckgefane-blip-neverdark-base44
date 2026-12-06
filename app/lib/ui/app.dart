import 'dart:async';
import 'dart:io';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_localizations/flutter_localizations.dart';
import 'package:package_info_plus/package_info_plus.dart';
import 'package:qr_flutter/qr_flutter.dart';
import '../l10n/v0_strings.dart';
import '../data/pay_api.dart';
import '../domain/pay_models.dart';
import 'package:flutter_svg/flutter_svg.dart';
import '../features/pay/checkout_plan_screen.dart';
import '../features/pay/pay_controller.dart';
import '../platform/android_vpn_bridge.dart';
import '../services/app_update.dart';
import '../services/control_plane_client.dart';
import '../theme/tokens.dart';

class CountryItem {
  final String name;
  final String flag;
  final String speed;
  final String city;
  final String ping;
  final String code;
  final String? badge;

  const CountryItem({
    required this.name,
    required this.flag,
    required this.speed,
    required this.city,
    required this.ping,
    required this.code,
    this.badge,
  });
}

const List<CountryItem> kCountryList = [
  CountryItem(name: 'Brazil', flag: '🇧🇷', speed: 'Slow', city: 'São Paulo', ping: '—', code: 'BR'),
  CountryItem(name: 'Canada', flag: '🇨🇦', speed: 'Good', city: 'Toronto', ping: '—', code: 'CA'),
  CountryItem(name: 'Egypt', flag: '🇪🇬', speed: 'Good', city: 'Cairo', ping: '—', code: 'EG'),
  CountryItem(name: 'Finland', flag: '🇫🇮', speed: 'Good', city: 'Helsinki', ping: '—', code: 'FI'),
  CountryItem(name: 'France', flag: '🇫🇷', speed: 'Good', city: 'Paris', ping: '—', code: 'FR'),
  CountryItem(name: 'Germany', flag: '🇩🇪', speed: 'Fast', city: 'Frankfurt', ping: '24 ms', code: 'DE'),
  CountryItem(name: 'India', flag: '🇮🇳', speed: 'Slow', city: 'Mumbai', ping: '—', code: 'IN'),
  CountryItem(name: 'Italy', flag: '🇮🇹', speed: 'Good', city: 'Milan', ping: '—', code: 'IT'),
  CountryItem(name: 'Japan', flag: '🇯🇵', speed: 'Good', city: 'Tokyo', ping: '—', code: 'JP'),
  CountryItem(name: 'Kazakhstan', flag: '🇰🇿', speed: 'Good', city: 'Almaty', ping: '—', code: 'KZ'),
  CountryItem(name: 'Netherlands', flag: '🇳🇱', speed: 'Fast', city: 'Amsterdam', ping: '31 ms', code: 'NL', badge: 'Unstable'),
  CountryItem(name: 'Nigeria', flag: '🇳🇬', speed: 'Fast', city: 'Lagos', ping: '—', code: 'NG'),
  CountryItem(name: 'Poland', flag: '🇵🇱', speed: 'Good', city: 'Warsaw', ping: '—', code: 'PL'),
  CountryItem(name: 'Singapore', flag: '🇸🇬', speed: 'Good', city: 'Singapore', ping: '—', code: 'SG'),
  CountryItem(name: 'South Africa', flag: '🇿🇦', speed: 'Slow', city: 'Johannesburg', ping: '—', code: 'ZA'),
  CountryItem(name: 'Spain', flag: '🇪🇸', speed: 'Good', city: 'Madrid', ping: '—', code: 'ES'),
  CountryItem(name: 'Sweden', flag: '🇸🇪', speed: 'Fast', city: 'Stockholm', ping: '—', code: 'SE'),
  CountryItem(name: 'Switzerland', flag: '🇨🇭', speed: 'Fast', city: 'Zurich', ping: '42 ms', code: 'CH'),
  CountryItem(name: 'Turkey', flag: '🇹🇷', speed: 'Fast', city: 'Istanbul', ping: '—', code: 'TR'),
  CountryItem(name: 'UAE', flag: '🇦🇪', speed: 'Good', city: 'Dubai', ping: '—', code: 'AE'),
  CountryItem(name: 'UK', flag: '🇬🇧', speed: 'Fast', city: 'London', ping: '38 ms', code: 'GB'),
  CountryItem(name: 'US', flag: '🇺🇸', speed: 'Slow', city: 'New York', ping: '—', code: 'US', badge: 'Busy'),
];

const List<String> kLanguages = [
  'Русский',
  'English',
  'فارسی',
  'العربية',
  'Français',
  'Deutsch',
];

class NeverdarkApp extends StatefulWidget {
  const NeverdarkApp({super.key});

  @override
  State<NeverdarkApp> createState() => _NeverdarkAppState();
}

class _NeverdarkAppState extends State<NeverdarkApp> {
  int? _paidDeviceLimit;
  DateTime? _accessExpiry;
  int _tabIndex = 0;
  final GlobalKey<NavigatorState> _navKey = GlobalKey<NavigatorState>();
  String _language = 'English';
  String _themePref = 'Dark'; // Light | Dark | System
  bool _connected = false;
  bool _connecting = false;
  bool _ghostSplit = true;
  // Ghost Split per-type modes: 'general' (VPN everywhere except the
  // list) or 'selective' (VPN only for the list). The lists are kept
  // in the app; the native bridge only takes the master switch today.
  String _ghostWebsitesMode = 'general';
  String _ghostAppsMode = 'general';
  final List<String> _ghostWebsites = ['Banks', 'Gov'];
  final List<String> _ghostApps = ['Maps', 'Taxi'];
  // Settings sub-screen: 'root' | 'account' | 'plan' | 'network' | 'about'.
  String _settingsPage = 'root';
  bool _showSplash = true;
  Timer? _splashTimer;
  bool _showOnboarding = true;
  int _onboardingStep = 0;
  bool _onboardingSavedKey = false;
  CountryItem _country = const CountryItem(name: 'Automatic', flag: '✳', speed: 'Smart', city: 'Best available', ping: '—', code: 'AUTO');
  int _connSeq = 0;
  String _egressIp = '';
  String _egressCountry = '';
  String _egressCountryName = '';
  String _egressCity = '';
  bool _countryConfirmed = false;
  String _activeRung = 'R1';
  String _errorCode = '';
  List<String> _favorites = ['Germany', 'Switzerland'];
  final List<String> _recent = ['Germany', 'Netherlands'];
  int _entitlementDays = 3;
  bool _entitlementActive = false;
  bool _killSwitch = false;
  String _survivalMode = 'balanced'; // balanced | reliability | battery
  String _resilienceSim = 'Wi-Fi';
  bool _autoRecovery = true;
  bool _meteredNetwork = false;
  String _serverConfig = '';
  String _endpointLabel = '';
  String _accountKey = '';
  String _deviceId = '';
  String _controlPlaneUrl = ControlPlaneClient.defaultBaseUrl;
  String _nativeState = 'DISCONNECTED';
  bool _protected = false;
  String _internetState = 'ONLINE';
  String _networkLabel = 'Wi-Fi + Mobile';
  int _rxBytes = 0;
  int _txBytes = 0;
  int _latencyMs = 0;
  String _lastError = '';
  List<String> _nativeLogs = const [];
  Timer? _statusTimer;
  String _disguise = 'Default';
  String _unreachableRule = 'Ask';
  bool _shareDiagnostics = false;
  bool _weatherProbing = false;
  DateTime? _lastWeatherProbe;
  /// Real NEVERDARK servers, each probed from this phone directly (outside the VPN).
  List<_ServerProbe> _serverProbes = const [];
  /// The phone's own internet, probed directly: (reachable, connect ms).
  (bool?, int?) _internetProbe = (null, null);
  bool _keyRevealed = false;
  List<String> _devices = [
    'This device|Android · Active now',
  ];

  int _weatherTick = 0;
  final PayController _payCtrl = PayController();
  List<Map<String, dynamic>> _backendNodes = const [];
  String _activeSessionId = '';
  DateTime? _lastHeartbeat;
  String _lastReportedState = 'DISCONNECTED';
  String _signedPolicyVersion = '';
  // App-update state, from the signed policy's appUpdate block (see
  // _syncAccountFromBackend). Null until the policy has been fetched once;
  // no banner is ever shown before that, and never on a failed fetch.
  AppUpdateInfo? _latestAppUpdate;
  String _installedAppVersion = '';
  int _installedAppBuild = 0;
  // Full "version+build" the user dismissed the update card for. The card
  // reappears when a newer build is published, without extra state.
  String _updateDismissedForVersion = '';

  @override
  void initState() {
    super.initState();
    _splashTimer = Timer(const Duration(milliseconds: 2500), () {
      if (mounted) setState(() => _showSplash = false);
    });
    _loadPersistedState();
    _refreshNativeStatus();
    _statusTimer = Timer.periodic(const Duration(seconds: 2), (_) {
      _refreshNativeStatus();
      _weatherTick++;
      if (_tabIndex == 2 && _settingsPage == 'network' && _weatherTick % 8 == 0) {
        _runWeatherProbes();
      }
    });
  }

  /// Times a TCP connect from this phone. The app itself is excluded from the VPN,
  /// so this measures the user's own network, not the tunnel.
  static Future<int?> _tcpConnectMs(String host, int port) async {
    final sw = Stopwatch()..start();
    try {
      final sock = await Socket.connect(host, port, timeout: const Duration(seconds: 4));
      sw.stop();
      sock.destroy();
      return sw.elapsedMilliseconds;
    } catch (_) {
      return null;
    }
  }

  /// Splits a node's URI list into its routes: (rung, host, port).
  static List<(String, String, int)> _routesOf(Map<String, dynamic> node) {
    final out = <(String, String, int)>[];
    for (final raw in (node['uri']?.toString() ?? '').split('\n')) {
      final line = raw.trim();
      if (line.isEmpty) continue;
      final u = Uri.tryParse(line);
      if (u == null || u.host.isEmpty || !u.hasPort) continue;
      // The route's own name ("...-R4") wins; R3 and R4 can share a transport.
      final named = RegExp(r'-(R\d)$').firstMatch(u.fragment);
      final rung = named != null
          ? named.group(1)!
          : line.contains('type=xhttp')
              ? 'R3'
              : line.contains('type=ws')
                  ? 'R4'
                  : 'R1';
      out.add((rung, u.host, u.port));
    }
    return out;
  }

  Future<void> _runWeatherProbes() async {
    if (_weatherProbing) return;
    if (mounted) setState(() => _weatherProbing = true);

    // The server list comes from the control plane. Reload it on every check so new
    // routes show up without restarting the app. Without an active plan /v1/nodes
    // is refused, so fall back to the public list (names only, nothing to probe).
    if (_controlPlaneUrl.isNotEmpty && _accountKey.isNotEmpty) {
      final fresh = await ControlPlaneClient.fetchNodes(_controlPlaneUrl, _accountKey);
      if (fresh['_ok'] == true && fresh['nodes'] is List) {
        _backendNodes = (fresh['nodes'] as List).whereType<Map>().map((m) => Map<String, dynamic>.from(m)).toList();
      }
    }
    var nodes = _backendNodes;
    if (nodes.isEmpty && _controlPlaneUrl.isNotEmpty) {
      final res = await ControlPlaneClient.fetchServers(_controlPlaneUrl);
      if (res['_ok'] == true && res['servers'] is List) {
        nodes = (res['servers'] as List).whereType<Map>().map((m) => Map<String, dynamic>.from(m)).toList();
      }
    }

    final results = await Future.wait(nodes.map((n) async {
      final routes = _routesOf(n);
      final measured = await Future.wait(routes.map((r) async => (r.$1, r.$2, r.$3, await _tcpConnectMs(r.$2, r.$3))));
      final code = (n['countryCode']?.toString() ?? '').toUpperCase();
      return _ServerProbe(
        code: code,
        name: (n['countryName']?.toString().isNotEmpty ?? false) ? n['countryName'].toString() : code,
        city: n['city']?.toString() ?? '',
        routes: measured,
      );
    }));
    final internetMs = await _tcpConnectMs('1.1.1.1', 443);

    if (!mounted) return;
    setState(() {
      _serverProbes = results;
      _internetProbe = (internetMs != null, internetMs);
      _weatherProbing = false;
      _lastWeatherProbe = DateTime.now();
    });
  }

  @override
  void dispose() {
    _splashTimer?.cancel();
    _statusTimer?.cancel();
    _payCtrl.dispose();
    super.dispose();
  }

  Future<void> _loadPersistedState() async {
    final data = await ControlPlaneClient.loadLocalState();
    if (!mounted || data.isEmpty) return;
    setState(() {
      _accountKey = data['accountKey'] ?? '';
      _deviceId = data['deviceId'] ?? '';
      _controlPlaneUrl = data['baseUrl'] ?? '';
      if ((data['serverConfig'] ?? '').isNotEmpty) {
        _serverConfig = data['serverConfig']!;
        _endpointLabel = data['endpointLabel'] ?? 'Saved Endpoint';
      }
      if (data['onboardingDone'] == 'true') {
        _showOnboarding = false;
      }
    });
    if (_controlPlaneUrl.isNotEmpty && _accountKey.isNotEmpty) {
      await _syncAccountFromBackend();
    }
  }

  Future<void> _syncAccountFromBackend() async {
    if (_controlPlaneUrl.isEmpty) return;
    if (_accountKey.isEmpty) {
      final reg = await ControlPlaneClient.registerAccount(_controlPlaneUrl, _deviceId);
      if (reg['_ok'] == true && reg['key'] is String) {
        _accountKey = reg['key'] as String;
        await ControlPlaneClient.saveAccountKey(_accountKey);
      }
    }
    if (_accountKey.isEmpty) return;
    var res = await ControlPlaneClient.fetchAccount(_controlPlaneUrl, _accountKey, _deviceId);
    if (res['_status'] == 403 || res['_status'] == 404) {
      final reg = await ControlPlaneClient.registerAccount(_controlPlaneUrl, _deviceId);
      if (reg['_ok'] == true && reg['key'] is String) {
        _accountKey = reg['key'] as String;
        await ControlPlaneClient.saveAccountKey(_accountKey);
        res = await ControlPlaneClient.fetchAccount(_controlPlaneUrl, _accountKey, _deviceId);
      }
    }
    if (!mounted || res['_ok'] != true) return;
    _payCtrl.configure(baseUrl: _controlPlaneUrl, accountKey: _accountKey);
    unawaited(_payCtrl.loadPaymentCard());
    unawaited(_payCtrl.restoreOpenOrderIfAny());
    unawaited(_payCtrl.refreshOrders());
    final days = (res['daysRemaining'] as num?)?.toInt();
    final devs = res['devices'];
    setState(() {
      _paidDeviceLimit = res['paidDeviceLimit'] as int?;
      _accessExpiry = DateTime.tryParse(res['expiresAt']?.toString() ?? '');
      if (days != null) {
        _entitlementDays = days;
        _entitlementActive = res['active'] == true;
      }
      if (devs is List) {
        _devices = devs.map((d) {
          final m = d as Map;
          return '${m['name'] ?? 'Device'}|${m['platform'] ?? 'android'}|${m['deviceId'] ?? m['id'] ?? ''}';
        }).toList();
      }
    });
    final nodesRes = await ControlPlaneClient.fetchNodes(_controlPlaneUrl, _accountKey);
    if (mounted && nodesRes['_ok'] == true && nodesRes['nodes'] is List) {
      final list = (nodesRes['nodes'] as List).whereType<Map>().map((m) => Map<String, dynamic>.from(m)).toList();
      _backendNodes = list;
      final selectedCfg = _configForCountry(_country.code, list);
      if (selectedCfg.isNotEmpty) {
        await ControlPlaneClient.saveServerConfig(selectedCfg, '${list.length} Auto Routes');
        if (mounted) {
          setState(() {
            _serverConfig = selectedCfg;
            _endpointLabel = '${list.length} Auto Routes';
          });
        }
      }
    }
    final policyRes = await ControlPlaneClient.fetchSignedPolicy(_controlPlaneUrl);
    if (!mounted || policyRes['_ok'] != true) return;
    // The policy lives under the "policy" key of the signed response; the
    // top level has no "version" key, so read it from there. The appUpdate
    // block is part of that signed payload.
    final policyRaw = policyRes['policy'];
    final policy = policyRaw is Map<String, dynamic>
        ? policyRaw
        : policyRaw is Map
            ? Map<String, dynamic>.from(policyRaw)
            : null;
    if (policy == null) return;
    final appUpdateRaw = policy['appUpdate'];
    final update = AppUpdateInfo.fromPolicy(
      appUpdateRaw is Map<String, dynamic>
          ? appUpdateRaw
          : appUpdateRaw is Map
              ? Map<String, dynamic>.from(appUpdateRaw)
              : null,
    );
    String installedVersion = '';
    int installedBuild = 0;
    try {
      final info = await PackageInfo.fromPlatform();
      installedVersion = info.version;
      installedBuild = int.tryParse(info.buildNumber) ?? 0;
    } catch (_) {
      // Installed version unknown: show no banner rather than a wrong one.
    }
    final lastSeen = await ControlPlaneClient.loadLastSeenAppVersion();
    final showWhatsNew = shouldShowWhatsNew(
      lastSeenFullVersion: lastSeen,
      installedVersion: installedVersion,
      installedBuild: installedBuild,
      latest: update,
    );
    if (mounted) {
      setState(() {
        if (policy['version'] != null) {
          _signedPolicyVersion = policy['version'].toString();
        }
        _latestAppUpdate = update;
        _installedAppVersion = installedVersion;
        _installedAppBuild = installedBuild;
      });
    }
    if (installedVersion.isEmpty) return;
    final installedFull = '$installedVersion+$installedBuild';
    if (showWhatsNew) {
      // Record it now, before showing, so the sheet appears exactly once
      // per version even if the app is killed while it is open.
      await ControlPlaneClient.saveLastSeenAppVersion(installedFull);
      if (mounted) _showWhatsNewSheet(update.releaseNotes, installedVersion);
    } else if (lastSeen == null) {
      // First launch with a version on record: remember it silently, so a
      // future update is detected, without showing a sheet for a fresh install.
      await ControlPlaneClient.saveLastSeenAppVersion(installedFull);
    }
  }

  Future<void> _refreshNativeStatus() async {
    final status = await AndroidVpnBridge.getStatus();
    if (!mounted) return;
    final state = (status['state'] as String?) ?? 'DISCONNECTED';
    final isNative = status['native'] == true;
    if (!isNative) return;
    final logsRaw = status['logs'];
    final parsedLogs = logsRaw is List ? logsRaw.map((e) => e.toString()).toList() : _nativeLogs;
    setState(() {
      _nativeState = state;
      _protected = status['protected'] == true;
      _internetState = (status['internetState'] as String?) ?? _internetState;
      _networkLabel = (status['networkLabel'] as String?) ?? _networkLabel;
      _rxBytes = (status['rxBytes'] as num?)?.toInt() ?? 0;
      _txBytes = (status['txBytes'] as num?)?.toInt() ?? 0;
      _latencyMs = (status['latencyMs'] as num?)?.toInt() ?? 0;
      _activeRung = (status['rung'] as String?) ?? 'R1';
      _errorCode = (status['errorCode'] as String?) ?? '';
      _egressIp = (status['egressIp'] as String?) ?? '';
      _egressCountry = (status['egressCountry'] as String?) ?? '';
      _egressCountryName = (status['egressCountryName'] as String?) ?? '';
      _egressCity = (status['egressCity'] as String?) ?? '';
      _countryConfirmed = status['countryConfirmed'] == true;
      _lastError = (status['lastError'] as String?) ?? '';
      _nativeLogs = parsedLogs;
      _connected = state == 'CONNECTED' || state == 'CONNECTING' || state == 'VERIFYING' || state == 'DEGRADED' || state == 'RECONNECTING';
      if (state == 'CONNECTED' || state == 'DISCONNECTED') {
        _connecting = false;
      }
    });
    _syncSessionAndTelemetry(state);
  }

  void _syncSessionAndTelemetry(String state) {
    if (_controlPlaneUrl.isEmpty) return;
    final prev = _lastReportedState;
    _lastReportedState = state;
    final now = DateTime.now();

    if (state == 'CONNECTED' && prev != 'CONNECTED') {
      if (_accountKey.isNotEmpty) {
        unawaited(
          ControlPlaneClient.registerSession(
            _controlPlaneUrl,
            accountKey: _accountKey,
            deviceId: _deviceId,
            countryCode: _country.code,
            rung: _activeRung,
          ).then((res) {
            if (mounted && res['_ok'] == true && res['sessionId'] is String) {
              _activeSessionId = res['sessionId'] as String;
              _lastHeartbeat = DateTime.now();
            }
          }),
        );
      }
      unawaited(
        ControlPlaneClient.postTelemetry(
          _controlPlaneUrl,
          accountKey: _accountKey,
          deviceId: _deviceId,
          eventType: 'connect_ok',
          countryCode: _country.code,
          rung: _activeRung,
          errorCode: _errorCode,
          rttMs: _latencyMs,
        ),
      );
    } else if (state == 'CONNECTED' &&
        _activeSessionId.isNotEmpty &&
        (_lastHeartbeat == null || now.difference(_lastHeartbeat!).inSeconds >= 30)) {
      _lastHeartbeat = now;
      unawaited(
        ControlPlaneClient.heartbeatSession(
          _controlPlaneUrl,
          sessionId: _activeSessionId,
          rxBytes: _rxBytes,
          txBytes: _txBytes,
        ),
      );
    } else if (state == 'DISCONNECTED') {
      if (_activeSessionId.isNotEmpty) {
        final sid = _activeSessionId;
        _activeSessionId = '';
        unawaited(
          ControlPlaneClient.closeSession(
            _controlPlaneUrl,
            sessionId: sid,
            rxBytes: _rxBytes,
            txBytes: _txBytes,
          ),
        );
      }
      if (prev != 'DISCONNECTED' && _errorCode.isNotEmpty) {
        unawaited(
          ControlPlaneClient.postTelemetry(
            _controlPlaneUrl,
            accountKey: _accountKey,
            deviceId: _deviceId,
            eventType: 'connect_fail',
            countryCode: _country.code,
            rung: _activeRung,
            errorCode: _errorCode,
            rttMs: _latencyMs,
          ),
        );
      }
    }
  }


  String t(String key) => V0Strings.t(_language, key);

  /// Flag emoji for a two-letter country code, built from regional indicator letters.
  static String _flagFor(String code) {
    final cc = code.trim().toUpperCase();
    if (!RegExp(r'^[A-Z]{2}$').hasMatch(cc)) return '🌐';
    return String.fromCharCodes(cc.codeUnits.map((u) => 0x1F1E6 + u - 0x41));
  }

  /// Name of the country the tunnel actually exits in, as verified by the egress check.
  String get _connectedCountryName {
    if (_egressCountryName.isNotEmpty) return _egressCountryName;
    for (final item in kCountryList) {
      if (item.code == _egressCountry.toUpperCase()) return item.name;
    }
    return _egressCountry;
  }

  /// True once the tunnel is protected and the exit country has been verified.
  bool get _showConnectedCountry => _protected && _egressCountry.isNotEmpty;

  Locale _localeFor(String lang) {
    switch (lang) {
      case 'Русский':
        return const Locale('ru');
      case 'فارسی':
        return const Locale('fa');
      case 'العربية':
        return const Locale('ar');
      case 'Français':
        return const Locale('fr');
      case 'Deutsch':
        return const Locale('de');
      default:
        return const Locale('en');
    }
  }

  NdColors _colors(BuildContext context) {
    if (_themePref == 'Light') return NdColors.light;
    if (_themePref == 'Dark') return NdColors.dark;
    final sysDark = MediaQuery.platformBrightnessOf(context) == Brightness.dark;
    return sysDark ? NdColors.dark : NdColors.light;
  }

  bool _hasLiveNode(String code) {
    if (code == 'AUTO') return _backendNodes.isNotEmpty;
    return _backendNodes.any(
      (n) => (n['countryCode']?.toString().toUpperCase() ?? '') == code.toUpperCase() &&
          (n['uri']?.toString().isNotEmpty ?? false),
    );
  }

  String _configForCountry(String code, List<Map<String, dynamic>> nodes) {
    if (nodes.isEmpty) return _serverConfig;
    if (code != 'AUTO') {
      final exact = nodes
          .where((n) => (n['countryCode']?.toString().toUpperCase() ?? '') == code.toUpperCase())
          .map((n) => n['uri']?.toString() ?? '')
          .where((u) => u.isNotEmpty)
          .toList();
      if (exact.isNotEmpty) return exact.join('\n');
    }
    return nodes.map((n) => n['uri']?.toString() ?? '').where((u) => u.isNotEmpty).join('\n');
  }

  Future<void> _onCountryChanged(CountryItem item) async {
    if (item.code != 'AUTO' && !_hasLiveNode(item.code)) {
      if (mounted) {
        _showNoServerDialog(context, _colors(context), item);
      }
      return;
    }
    final seq = ++_connSeq;
    final nextCfg = _configForCountry(item.code, _backendNodes);
    setState(() {
      _country = item;
      _countryConfirmed = false;
      _egressIp = '';
      if (!_recent.contains(item.name) && item.code != 'AUTO') _recent.insert(0, item.name);
      if (nextCfg.isNotEmpty) _serverConfig = nextCfg;
    });
    if (nextCfg.isNotEmpty) {
      await ControlPlaneClient.saveServerConfig(nextCfg, _endpointLabel.isNotEmpty ? _endpointLabel : 'Auto Route');
    }
    if (!mounted || seq != _connSeq) return;
    if (_connected && _serverConfig.isNotEmpty) {
      await AndroidVpnBridge.connect(
        countryCode: _country.code,
        ghostSplit: _ghostSplit,
        serverConfig: _serverConfig,
        killSwitch: _killSwitch,
        survivalMode: _survivalMode,
      );
      if (!mounted || seq != _connSeq) return;
      await _refreshNativeStatus();
    }
  }

  Future<void> _toggleConnect() async {
    final seq = ++_connSeq;
    if (_connected) {
      if (_activeSessionId.isNotEmpty && _controlPlaneUrl.isNotEmpty) {
        final sid = _activeSessionId;
        _activeSessionId = '';
        unawaited(
          ControlPlaneClient.closeSession(
            _controlPlaneUrl,
            sessionId: sid,
            rxBytes: _rxBytes,
            txBytes: _txBytes,
          ),
        );
      }
      _lastReportedState = 'DISCONNECTED';
      await AndroidVpnBridge.disconnect();
      if (!mounted || seq != _connSeq) return;
      setState(() {
        _connected = false;
        _connecting = false;
        _protected = false;
        _countryConfirmed = false;
        _egressIp = '';
        _nativeState = 'DISCONNECTED';
      });
      return;
    }
    if (_country.code != 'AUTO' && _backendNodes.isNotEmpty && !_hasLiveNode(_country.code)) {
      _showNoServerDialog(context, _colors(context), _country);
      return;
    }
    if (_serverConfig.trim().isEmpty) {
      _openServerConfigSheet(context, _colors(context));
      return;
    }
    setState(() {
      _connecting = true;
      _countryConfirmed = false;
      _egressIp = '';
    });
    final prepared = await AndroidVpnBridge.prepareVpn();
    if (!mounted || seq != _connSeq) return;
    if (!prepared) {
      setState(() {
        _connecting = false;
        _nativeState = 'PERMISSION_REQUIRED';
        _lastError = 'Android VPN permission not granted';
      });
      return;
    }
    await AndroidVpnBridge.connect(
      countryCode: _country.code,
      ghostSplit: _ghostSplit,
      serverConfig: _serverConfig,
      killSwitch: _killSwitch,
      survivalMode: _survivalMode,
    );
    if (!mounted || seq != _connSeq) return;
    await _refreshNativeStatus();
    if (!mounted || seq != _connSeq) return;
    setState(() {
      _connecting = false;
    });
  }

  void _panicWipe() {
    setState(() {
      _connected = false;
      _connecting = false;
      _ghostSplit = true;
      _country = kCountryList[5];
      _favorites = ['Germany', 'Switzerland'];
      _entitlementDays = 3;
      _entitlementActive = false;
      _paidDeviceLimit = null;
      _accessExpiry = null;
      _tabIndex = 0;
      _showOnboarding = true;
    });
  }

  @override
  Widget build(BuildContext context) {
    final c = _colors(context);
    final rtl = V0Strings.isRtl(_language);
    return MaterialApp(
      navigatorKey: _navKey,
      title: 'NEVERDARK',
      debugShowCheckedModeBanner: false,
      locale: _localeFor(_language),
      supportedLocales: const [
        Locale('en'),
        Locale('ru'),
        Locale('fa'),
        Locale('ar'),
        Locale('fr'),
        Locale('de'),
      ],
      localizationsDelegates: const [
        GlobalMaterialLocalizations.delegate,
        GlobalWidgetsLocalizations.delegate,
        GlobalCupertinoLocalizations.delegate,
      ],
      theme: ThemeData(
        brightness: c == NdColors.dark ? Brightness.dark : Brightness.light,
        scaffoldBackgroundColor: c.bg,
        dividerTheme: DividerThemeData(
          color: c.border.withValues(alpha: 0.45),
          thickness: 0.6,
          space: 1,
        ),
        colorScheme: ColorScheme(
          brightness: c == NdColors.dark ? Brightness.dark : Brightness.light,
          primary: c.accent,
          onPrimary: c.bg,
          secondary: c.surface2,
          onSecondary: c.textPrimary,
          error: c.danger,
          onError: Colors.white,
          surface: c.surface,
          onSurface: c.textPrimary,
          outlineVariant: c.border.withValues(alpha: 0.45),
        ),
        useMaterial3: true,
      ),
      home: Directionality(
        textDirection: rtl ? TextDirection.rtl : TextDirection.ltr,
        child: Builder(
          builder: (ctx) => _buildScaffold(ctx, c),
        ),
      ),
    );
  }

  Widget _buildScaffold(BuildContext context, NdColors c) {
    final isDark = c.bg.computeLuminance() < 0.2;
    final onSettingsSubPage = _tabIndex == 2 && _settingsPage != 'root';
    return PopScope(
      canPop: !onSettingsSubPage,
      onPopInvokedWithResult: (didPop, _) {
        if (didPop) return;
        setState(() {
          _settingsPage = _settingsPage == 'plan' ? 'account' : 'root';
        });
      },
      child: Scaffold(
      backgroundColor: c.bg,
      body: DecoratedBox(
        decoration: BoxDecoration(
          gradient: isDark
              ? RadialGradient(
                  center: const Alignment(0.0, -0.45),
                  radius: 1.05,
                  colors: [
                    c.accent.withValues(alpha: 0.085),
                    c.bg.withValues(alpha: 0.0),
                  ],
                )
              : null,
        ),
        child: SafeArea(
          child: Stack(
            children: [
              Column(
                children: [
                  _buildHeader(context, c),
                  if (_showUpdateCard) _buildUpdateCard(c),
                  Expanded(
                    child: SingleChildScrollView(
                      padding: const EdgeInsets.fromLTRB(18, 14, 18, 18),
                      child: _buildActiveTab(context, c),
                    ),
                  ),
                  _buildBottomNav(c),
                ],
              ),
              if (_showOnboarding) _buildOnboardingOverlay(context, c),
              if (_showSplash) _buildSplashOverlay(c),
            ],
          ),
        ),
      ),
      ),
    );
  }

  Widget _buildSplashOverlay(NdColors c) {
    // Brand splash: the mark big and centred on near-black (#0D1A1F),
    // NEVERDARK beneath it (NEVER near-white, DARK cyan). The background
    // is always #0D1A1F, whatever the theme. Timing and behaviour are
    // unchanged (2.5 s, then the app shows).
    const splashBg = Color(0xFF0D1A1F);
    return Positioned.fill(
      child: DecoratedBox(
        decoration: BoxDecoration(
          color: splashBg,
          gradient: RadialGradient(
            center: const Alignment(0.0, -0.15),
            radius: 0.9,
            colors: [
              const Color(0xFF4FD8EB).withValues(alpha: 0.12),
              splashBg,
            ],
          ),
        ),
        child: Column(
          mainAxisAlignment: MainAxisAlignment.center,
          children: [
            SvgPicture.asset(
              'assets/images/neverdark_mark.svg',
              key: const Key('splashMark'),
              width: 120,
              height: 120,
            ),
            const SizedBox(height: 18),
            RichText(
              text: TextSpan(
                style: TextStyle(
                  fontSize: 18,
                  fontWeight: FontWeight.w700,
                  letterSpacing: 3.2,
                ),
                children: [
                  TextSpan(text: 'NEVER', style: TextStyle(color: Color(0xFFE8F3F6))),
                  TextSpan(text: 'DARK', style: TextStyle(color: Color(0xFF4FD8EB))),
                ],
              ),
            ),
            const SizedBox(height: 28),
            const SizedBox(
              width: 22,
              height: 22,
              child: CircularProgressIndicator(
                strokeWidth: 2.0,
                valueColor: AlwaysStoppedAnimation<Color>(Color(0xFF4FD8EB)),
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildHeader(BuildContext context, NdColors c) {
    return Container(
      height: 54,
      padding: const EdgeInsets.symmetric(horizontal: 18),
      decoration: BoxDecoration(
        border: Border(bottom: BorderSide(color: c.border.withValues(alpha: 0.5))),
      ),
      child: Row(
        children: [
          SvgPicture.asset(
            'assets/images/neverdark_mark.svg',
            width: 24,
            height: 24,
          ),
          const SizedBox(width: 9),
          RichText(
            text: TextSpan(
              style: const TextStyle(
                fontSize: 14,
                fontWeight: FontWeight.w700,
                letterSpacing: 2.0,
              ),
              children: [
                TextSpan(text: 'NEVER', style: TextStyle(color: c.textPrimary)),
                TextSpan(text: 'DARK', style: TextStyle(color: c.accent)),
              ],
            ),
          ),
          const Spacer(),
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 5),
            decoration: BoxDecoration(
              color: c.accent.withValues(alpha: 0.12),
              borderRadius: BorderRadius.circular(20),
            ),
            child: Row(
              children: [
                Container(
                  width: 5,
                  height: 5,
                  decoration: BoxDecoration(color: _protected ? c.okGreen : c.accent, shape: BoxShape.circle),
                ),
                const SizedBox(width: 5),
                Text(
                  _protected ? 'PROTECTED' : (_endpointLabel.isNotEmpty ? 'READY' : 'SETUP'),
                  style: TextStyle(
                    color: _protected ? c.okGreen : c.accentSoft,
                    fontSize: 9,
                    fontWeight: FontWeight.w700,
                    letterSpacing: 1.0,
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(width: 6),
          IconButton(
            icon: Icon(Icons.help_outline, size: 19, color: c.textSecondary),
            tooltip: 'Protection Status',
            onPressed: () => _showInfoSheet(
              context,
              c,
              'Protection Status',
              Text(
                'Tunnel: $_nativeState\nProtected: $_protected\nInternet: $_internetState\nNetwork: $_networkLabel\nEndpoint: ${_endpointLabel.isNotEmpty ? _endpointLabel : "None imported"}',
                style: TextStyle(color: c.textPrimary, fontSize: 12.5, height: 1.5),
              ),
            ),
          ),
        ],
      ),
    );
  }

  /// True when the "Update Available" card belongs on screen: the policy
  /// named a newer build than the installed one, and the user has not
  /// dismissed the card for that exact build.
  bool get _showUpdateCard {
    final update = _latestAppUpdate;
    if (update == null || !update.isUsable) return false;
    if (_installedAppVersion.isEmpty) return false;
    if (!isUpdateAvailable(
      installedVersion: _installedAppVersion,
      installedBuild: _installedAppBuild,
      latest: update,
    )) {
      return false;
    }
    return _updateDismissedForVersion != '${update.latestVersion}+${update.latestBuild}';
  }

  Widget _buildUpdateCard(NdColors c) {
    final update = _latestAppUpdate!;
    final label = 'v${update.latestVersion} (build ${update.latestBuild})';
    return Container(
      margin: const EdgeInsets.fromLTRB(18, 10, 18, 0),
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
      decoration: BoxDecoration(
        color: c.accent.withValues(alpha: 0.12),
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: c.accent.withValues(alpha: 0.35)),
      ),
      child: Row(
        children: [
          Icon(Icons.system_update_outlined, size: 18, color: c.accent),
          const SizedBox(width: 10),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  'Update Available',
                  style: TextStyle(color: c.textPrimary, fontSize: 13, fontWeight: FontWeight.w700),
                ),
                const SizedBox(height: 2),
                Text(
                  'NEVERDARK $label is ready to download.',
                  style: TextStyle(color: c.textSecondary, fontSize: 11.5),
                ),
              ],
            ),
          ),
          const SizedBox(width: 8),
          FilledButton(
            onPressed: () => AndroidVpnBridge.openUrl(update.apkUrl),
            child: const Text('Update'),
          ),
          const SizedBox(width: 4),
          GestureDetector(
            onTap: () => setState(
              () => _updateDismissedForVersion = '${update.latestVersion}+${update.latestBuild}',
            ),
            child: Icon(Icons.close, size: 14, color: c.textSecondary),
          ),
        ],
      ),
    );
  }

  /// Shows the release notes for the version just installed, once. Only
  /// called when shouldShowWhatsNew already said yes, so [notes] is
  /// non-empty and describes the installed version.
  void _showWhatsNewSheet(List<String> notes, String version) {
    final c = _colors(context);
    showModalBottomSheet<void>(
      context: context,
      backgroundColor: c.surface,
      builder: (ctx) => Padding(
        padding: const EdgeInsets.all(18),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(
              "What's new in v$version",
              style: TextStyle(color: c.textPrimary, fontSize: 16, fontWeight: FontWeight.w700),
            ),
            const SizedBox(height: 10),
            for (final note in notes) ...[
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text('•  ', style: TextStyle(color: c.accent, fontSize: 13)),
                  Expanded(
                    child: Text(note, style: TextStyle(color: c.textPrimary, fontSize: 13)),
                  ),
                ],
              ),
              const SizedBox(height: 6),
            ],
            const SizedBox(height: 8),
            FilledButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('Got it'),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildActiveTab(BuildContext context, NdColors c) {
    switch (_tabIndex) {
      case 1:
        return _buildGhostSplitTab(context, c);
      case 2:
        switch (_settingsPage) {
          case 'account':
            return _buildAccountScreen(context, c);
          case 'plan':
            return CheckoutPlanScreen(
              baseUrl: _controlPlaneUrl,
              registeredDevices: _devices.length,
              paidDeviceLimit: _paidDeviceLimit,
              expiresAt: _accessExpiry,
              accountKey: _accountKey,
              controller: _payCtrl,
              colors: c,
              langCode: _language == 'Русский' ? 'ru' : (_language == 'فارسی' ? 'fa' : (_language == 'العربية' ? 'ar' : 'en')),
              onActivated: _syncAccountFromBackend,
              onConnect: () => setState(() => _tabIndex = 0),
              onBack: () => setState(() => _settingsPage = 'account'),
            );
          case 'network':
            return _buildNetworkScreen(context, c);
          case 'about':
            return _buildAboutScreen(context, c);
          default:
            return _buildSettingsTab(context, c);
        }
      default:
        return _buildHomeTab(context, c);
    }
  }

  Widget _buildHomeTab(BuildContext context, NdColors c) {
    final String statusHeadline;
    final String statusSub;
    if (_nativeState == 'HUNTING') {
      statusHeadline = 'Hunting best route...';
      statusSub = 'Probing available bridges & ports';
    } else if (_connecting || _nativeState == 'CONNECTING' || _nativeState == 'VERIFYING') {
      statusHeadline = 'Verifying route...';
      statusSub = 'Checking protected exit reachability';
    } else if (_nativeState == 'PORTAL_PAUSED') {
      statusHeadline = 'Paused for Wi-Fi sign-in';
      statusSub = 'Sign in to Wi-Fi, then resume protection';
    } else if (_internetState == 'CAPTIVE_PORTAL') {
      statusHeadline = 'Wi-Fi sign-in required';
      statusSub = 'Captive portal detected on $_networkLabel';
    } else if (_internetState == 'NO_INTERNET') {
      statusHeadline = 'No internet';
      statusSub = 'Waiting for usable network coverage';
    } else if (_nativeState == 'RECONNECTING') {
      final where = _country.code != 'AUTO'
          ? _country.name
          : (_egressCountry.isNotEmpty ? _connectedCountryName : '');
      statusHeadline = where.isNotEmpty ? 'Recovering in $where...' : 'Reconnecting...';
      statusSub = 'Keeping tunnel safe while reconnecting';
    } else if (_nativeState == 'DEGRADED') {
      statusHeadline = 'Degraded · Unverified';
      final codeTag = _errorCode.isNotEmpty ? '[$_errorCode] ' : '';
      statusSub = '$codeTag${_lastError.isNotEmpty ? _lastError : 'Route verification failed'}';
    } else if (_nativeState == 'CONFIG_REQUIRED') {
      statusHeadline = 'Endpoint needed';
      statusSub = 'Import a server URI or Xray JSON in Settings';
    } else if (_protected) {
      statusHeadline = t('connected');
      final egressTag = _egressIp.isNotEmpty
          ? '${_egressCountry.isNotEmpty ? "$_connectedCountryName · " : ""}$_egressIp'
          : (_endpointLabel.isNotEmpty ? _endpointLabel : _country.name);
      statusSub = _latencyMs > 0 ? '$egressTag · $_activeRung · ${_latencyMs}ms' : 'Protected · $egressTag · $_activeRung';
    } else {
      statusHeadline = t('notConnected');
      statusSub = _endpointLabel.isNotEmpty ? 'Ready · $_endpointLabel' : t('oneTap');
    }

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (_internetState == 'CAPTIVE_PORTAL' || _nativeState == 'PORTAL_PAUSED') ...[
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
            decoration: BoxDecoration(
              color: c.accent.withValues(alpha: 0.12),
              borderRadius: BorderRadius.circular(10),
              border: Border.all(color: c.accent.withValues(alpha: 0.4)),
            ),
            child: Row(
              children: [
                Icon(Icons.wifi_lock, size: 16, color: c.accent),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    _nativeState == 'PORTAL_PAUSED'
                        ? 'Tunnel paused for Wi-Fi login'
                        : 'Captive portal detected',
                    style: TextStyle(color: c.textPrimary, fontSize: 11),
                  ),
                ),
                TextButton(
                  onPressed: () async {
                    if (_nativeState == 'PORTAL_PAUSED') {
                      await AndroidVpnBridge.resumeAfterPortal();
                    } else {
                      await AndroidVpnBridge.pauseForPortal();
                    }
                    await _refreshNativeStatus();
                  },
                  child: Text(
                    _nativeState == 'PORTAL_PAUSED' ? 'Resume' : 'Sign in to Wi-Fi',
                    style: TextStyle(color: c.accentSoft, fontSize: 11, fontWeight: FontWeight.w700),
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(height: 8),
        ],
        const SizedBox(height: 14),
        Center(
          child: GestureDetector(
            onTap: _toggleConnect,
            child: AnimatedContainer(
              duration: const Duration(milliseconds: 220),
              width: 130,
              height: 130,
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                border: Border.all(
                  width: 0.9,
                  color: (_connected ? c.okGreen : c.accent).withValues(alpha: 0.14),
                ),
              ),
              child: Center(
                child: Container(
                  width: 98,
                  height: 98,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    border: Border.all(
                      width: 0.9,
                      color: (_connected ? c.okGreen : c.accent).withValues(alpha: 0.28),
                    ),
                  ),
                  child: Center(
                    child: Container(
                      width: 74,
                      height: 74,
                      decoration: BoxDecoration(
                        shape: BoxShape.circle,
                        gradient: RadialGradient(
                          colors: [
                            (_connected ? c.okGreen : c.accent).withValues(alpha: 0.12),
                            c.surface,
                          ],
                        ),
                        border: Border.all(
                          width: 1.0,
                          color: (_connected ? c.okGreen : c.accent).withValues(alpha: 0.62),
                        ),
                        boxShadow: [
                          BoxShadow(
                            color: (_connected ? c.okGreen : c.accent).withValues(alpha: 0.14),
                            blurRadius: 24,
                            spreadRadius: 2,
                          ),
                        ],
                      ),
                      child: Icon(
                        _connected ? Icons.verified_user_outlined : Icons.power_settings_new,
                        size: 29,
                        color: _connected ? c.okGreen : c.accentSoft,
                      ),
                    ),
                  ),
                ),
              ),
            ),
          ),
        ),
        const SizedBox(height: 12),
        Text(
          (_connected
                  ? (_nativeState == 'RECONNECTING'
                      ? 'RECONNECTING'
                      : (_countryConfirmed ? 'COUNTRY CONFIRMED' : 'PROTECTED'))
                  : t('ready'))
              .toUpperCase(),
          textAlign: TextAlign.center,
          style: TextStyle(
            color: c.accent,
            fontSize: 9,
            fontWeight: FontWeight.w700,
            letterSpacing: 2.0,
          ),
        ),
        const SizedBox(height: 5),
        Text(
          statusHeadline,
          textAlign: TextAlign.center,
          style: TextStyle(
            color: c.textPrimary,
            fontSize: 22,
            fontWeight: FontWeight.w500,
            letterSpacing: -0.4,
          ),
        ),
        const SizedBox(height: 4),
        Text(
          statusSub,
          textAlign: TextAlign.center,
          style: TextStyle(color: c.textSecondary, fontSize: 11),
        ),
        if (_showConnectedCountry) ...[
          const SizedBox(height: 10),
          Center(
            child: Container(
              key: const Key('connectedCountryPill'),
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
              decoration: BoxDecoration(
                color: c.okBg,
                borderRadius: BorderRadius.circular(20),
                border: Border.all(color: c.okBorder),
              ),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Text(_flagFor(_egressCountry), style: const TextStyle(fontSize: 16)),
                  const SizedBox(width: 6),
                  Flexible(
                    child: Text(
                      '${t('connectedTo')} $_connectedCountryName'
                      '${_egressCity.isNotEmpty && _egressCity != _connectedCountryName ? ' · $_egressCity' : ''}',
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(color: c.okGreen, fontSize: 12, fontWeight: FontWeight.w600),
                    ),
                  ),
                ],
              ),
            ),
          ),
        ],
        if (_nativeState == 'DEGRADED' || _nativeState == 'RECONNECTING' || _nativeState == 'ERROR' || _lastError.isNotEmpty) ...[
          const SizedBox(height: 8),
          Center(
            child: OutlinedButton.icon(
              onPressed: () async {
                if (_serverConfig.trim().isEmpty) return;
                await AndroidVpnBridge.connect(
                  countryCode: _country.code,
                  ghostSplit: _ghostSplit,
                  serverConfig: _serverConfig,
                  killSwitch: _killSwitch,
                  survivalMode: _survivalMode,
                );
                await _refreshNativeStatus();
              },
              icon: Icon(Icons.build_circle_outlined, size: 14, color: c.accentSoft),
              label: Text('Fix connection', style: TextStyle(color: c.accentSoft, fontSize: 11)),
              style: OutlinedButton.styleFrom(
                side: BorderSide(color: c.border),
                padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
              ),
            ),
          ),
        ],
        const SizedBox(height: 14),
        InkWell(
          key: const Key('locationStrip'),
          borderRadius: BorderRadius.circular(12),
          onTap: () => _openLocationsSheet(context, c),
          child: Container(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 11),
            decoration: BoxDecoration(
              color: c.surface,
              borderRadius: BorderRadius.circular(12),
              border: Border.all(color: c.border),
            ),
            child: Row(
              children: [
                Container(
                  width: 34,
                  height: 34,
                  decoration: BoxDecoration(
                    color: c.surface2,
                    borderRadius: BorderRadius.circular(9),
                    border: Border.all(color: c.border),
                  ),
                  alignment: Alignment.center,
                  child: Text(
                    _showConnectedCountry ? _flagFor(_egressCountry) : _country.flag,
                    style: const TextStyle(fontSize: 17),
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        t('appearIn'),
                        style: TextStyle(
                          color: c.textMuted,
                          fontSize: 8.5,
                          fontWeight: FontWeight.w700,
                          letterSpacing: 1.4,
                        ),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        !_showConnectedCountry
                            ? '${_country.name} · ${_country.city}'
                            : (_country.code == 'AUTO'
                                ? '${_country.name} · $_connectedCountryName'
                                : '$_connectedCountryName${_egressCity.isNotEmpty ? ' · $_egressCity' : ''}'),
                        style: TextStyle(
                          color: c.textPrimary,
                          fontSize: 13,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ],
                  ),
                ),
                Container(
                  padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                  decoration: BoxDecoration(
                    color: c.okBg,
                    borderRadius: BorderRadius.circular(20),
                    border: Border.all(color: c.okBorder),
                  ),
                  child: Row(
                    children: [
                      Container(
                        width: 5,
                        height: 5,
                        decoration: BoxDecoration(color: c.okGreen, shape: BoxShape.circle),
                      ),
                      const SizedBox(width: 4),
                      Text(
                        _country.ping != '—' ? _country.ping : t(_country.speed.toLowerCase()),
                        style: TextStyle(color: c.okGreen, fontSize: 10),
                      ),
                    ],
                  ),
                ),
                const SizedBox(width: 6),
                Icon(Icons.chevron_right, size: 18, color: c.textMuted),
              ],
            ),
          ),
        ),
      ],
    );
  }

  Widget _buildGhostSplitTab(BuildContext context, NdColors c) {
    Widget modeSegment({
      required String title,
      required String mode,
      required ValueChanged<String> onSelect,
      required String meaning,
      required List<String> items,
      required ValueChanged<String> onToggleItem,
    }) {
      Widget segButton(String value, String label) {
        final active = mode == value;
        return Expanded(
          child: GestureDetector(
            onTap: () => onSelect(value),
            child: Container(
              padding: const EdgeInsets.symmetric(vertical: 8),
              decoration: BoxDecoration(
                color: active ? c.accent.withValues(alpha: 0.2) : Colors.transparent,
                borderRadius: BorderRadius.circular(7),
              ),
              alignment: Alignment.center,
              child: Text(
                label,
                style: TextStyle(
                  color: active ? c.accentSoft : c.textSecondary,
                  fontSize: 11.5,
                  fontWeight: active ? FontWeight.w700 : FontWeight.w500,
                ),
              ),
            ),
          ),
        );
      }

      return _Card(
        c: c,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                Text(title, style: TextStyle(color: c.textPrimary, fontSize: 13.5, fontWeight: FontWeight.w700)),
                Text('${items.length} in list', style: TextStyle(color: c.textMuted, fontSize: 11)),
              ],
            ),
            const SizedBox(height: 10),
            Container(
              padding: const EdgeInsets.all(3),
              decoration: BoxDecoration(
                color: c.surface,
                borderRadius: BorderRadius.circular(10),
                border: Border.all(color: c.border),
              ),
              child: Row(
                children: [
                  segButton('general', 'General'),
                  segButton('selective', 'Selective'),
                ],
              ),
            ),
            const SizedBox(height: 6),
            Text(meaning, style: TextStyle(color: c.textSecondary, fontSize: 11)),
            const SizedBox(height: 10),
            Wrap(
              spacing: 6,
              runSpacing: 6,
              children: _ghostPresetsFor(title).map((chip) {
                final selected = items.contains(chip);
                return GestureDetector(
                  onTap: () => onToggleItem(chip),
                  child: Container(
                    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
                    decoration: BoxDecoration(
                      color: selected ? c.accent.withValues(alpha: 0.2) : c.surface2,
                      borderRadius: BorderRadius.circular(12),
                      border: Border.all(color: selected ? c.accent : c.border),
                    ),
                    child: Text(
                      chip,
                      style: TextStyle(
                        color: selected ? c.accentSoft : c.textSecondary,
                        fontSize: 11,
                        fontWeight: selected ? FontWeight.w700 : FontWeight.w500,
                      ),
                    ),
                  ),
                );
              }).toList(),
            ),
          ],
        ),
      );
    }

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        _SectionHeader(
          c: c,
          kicker: 'SPLIT TUNNEL',
          title: t('ghostSplit'),
          sub: 'Choose what goes through the VPN and what stays direct.',
        ),
        const SizedBox(height: 12),
        _Card(
          c: c,
          child: Row(
            children: [
              Container(
                width: 34,
                height: 34,
                decoration: BoxDecoration(
                  color: c.surface2,
                  borderRadius: BorderRadius.circular(9),
                  border: Border.all(color: c.border),
                ),
                child: Icon(Icons.shield_outlined, size: 17, color: c.accent),
              ),
              const SizedBox(width: 11),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(t('ghostSplit'), style: TextStyle(color: c.textPrimary, fontSize: 13.5, fontWeight: FontWeight.w600)),
                    Text(
                      _ghostSplit ? 'On · split tunnel active' : 'Off · all traffic through VPN',
                      style: TextStyle(color: c.textSecondary, fontSize: 11),
                    ),
                  ],
                ),
              ),
              Switch(
                value: _ghostSplit,
                activeThumbColor: c.accentSoft,
                activeTrackColor: c.accent.withValues(alpha: 0.34),
                inactiveThumbColor: c.textSecondary,
                inactiveTrackColor: c.surface2,
                trackOutlineColor: WidgetStateProperty.all(Colors.transparent),
                onChanged: (v) {
                  setState(() => _ghostSplit = v);
                  AndroidVpnBridge.setGhostSplit(v);
                },
              ),
            ],
          ),
        ),
        const SizedBox(height: 10),
        modeSegment(
          title: 'Websites',
          mode: _ghostWebsitesMode,
          onSelect: (v) => setState(() => _ghostWebsitesMode = v),
          meaning: _ghostWebsitesMode == 'general'
              ? 'General: VPN everywhere except the list.'
              : 'Selective: VPN only for the list.',
          items: _ghostWebsites,
          onToggleItem: (chip) => setState(() {
            if (_ghostWebsites.contains(chip)) {
              _ghostWebsites.remove(chip);
            } else {
              _ghostWebsites.add(chip);
            }
          }),
        ),
        const SizedBox(height: 10),
        modeSegment(
          title: 'Apps',
          mode: _ghostAppsMode,
          onSelect: (v) => setState(() => _ghostAppsMode = v),
          meaning: _ghostAppsMode == 'general'
              ? 'General: VPN everywhere except the list.'
              : 'Selective: VPN only for the list.',
          items: _ghostApps,
          onToggleItem: (chip) => setState(() {
            if (_ghostApps.contains(chip)) {
              _ghostApps.remove(chip);
            } else {
              _ghostApps.add(chip);
            }
          }),
        ),
        const SizedBox(height: 10),
        Text(
          'The switch above turns Ghost Split on and off in the tunnel. Website and app lists are saved in the app.',
          style: TextStyle(color: c.textMuted, fontSize: 10.5),
        ),
      ],
    );
  }

  /// Preset one-tap bundles for a Ghost Split list section.
  List<String> _ghostPresetsFor(String title) {
    if (title == 'Apps') return const ['Maps', 'Taxi'];
    return const ['Banks', 'Gov'];
  }

  Widget _buildAccountScreen(BuildContext context, NdColors c) {
    final activeKey = _accountKey.isNotEmpty ? _accountKey : 'Pending key generation';
    final isLiveKey = _accountKey.isNotEmpty && _controlPlaneUrl.isNotEmpty;
    final planName = !_entitlementActive
        ? t('trialAccess')
        : (_paidDeviceLimit != null ? planTierName(_paidDeviceLimit!) : 'Plan');
    Widget iconBox(IconData icon, {Color? color}) => Container(
          width: 34,
          height: 34,
          decoration: BoxDecoration(
            color: c.surface2,
            borderRadius: BorderRadius.circular(9),
            border: Border.all(color: c.border),
          ),
          child: Icon(icon, size: 17, color: color ?? c.textSecondary),
        );

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        _backRow(c, 'Settings', () => setState(() => _settingsPage = 'root')),
        _SectionHeader(c: c, kicker: t('yourIdentity'), title: t('account'), sub: t('privateDesign')),
        const SizedBox(height: 12),
        _ActionRow(
          c: c,
          icon: Icons.credit_card,
          title: _entitlementActive ? 'Renew plan' : 'Choose plan',
          subtitle: 'One month of VPN access · Solo / Family / Plus / Max',
          onTap: () => setState(() => _settingsPage = 'plan'),
        ),
        const SizedBox(height: 10),
        _Card(
          c: c,
          child: Row(
            children: [
              iconBox(Icons.bolt, color: c.accent),
              const SizedBox(width: 11),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(t('remaining'), style: TextStyle(color: c.textMuted, fontSize: 9, fontWeight: FontWeight.w700, letterSpacing: 1.1)),
                    const SizedBox(height: 2),
                    Text(planName, style: TextStyle(color: c.textPrimary, fontSize: 13.5, fontWeight: FontWeight.w600)),
                    const SizedBox(height: 2),
                    Text(
                      '${_devices.length} of ${_paidDeviceLimit ?? 3} devices',
                      style: TextStyle(color: c.textSecondary, fontSize: 11),
                    ),
                  ],
                ),
              ),
              Text('$_entitlementDays ${t('days')}', style: TextStyle(color: c.accentSoft, fontSize: 13.5, fontWeight: FontWeight.w700)),
            ],
          ),
        ),
        const SizedBox(height: 10),
        _Card(
          c: c,
          child: Row(
            children: [
              iconBox(Icons.shield_outlined, color: c.accent),
              const SizedBox(width: 11),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(t('accountKey'), style: TextStyle(color: c.textMuted, fontSize: 9, fontWeight: FontWeight.w700, letterSpacing: 1.1)),
                    const SizedBox(height: 2),
                    Text(
                      _keyRevealed ? activeKey : 'ND-••••-••••-••••-••••',
                      style: TextStyle(color: c.textPrimary, fontSize: 13, fontFamily: 'monospace', fontWeight: FontWeight.w600),
                    ),
                  ],
                ),
              ),
              IconButton(
                icon: Icon(_keyRevealed ? Icons.visibility_off_outlined : Icons.visibility_outlined, size: 18, color: c.textSecondary),
                onPressed: () => setState(() => _keyRevealed = !_keyRevealed),
              ),
            ],
          ),
        ),
        const SizedBox(height: 8),
        Container(
          padding: const EdgeInsets.all(11),
          decoration: BoxDecoration(
            color: c.accent.withValues(alpha: 0.08),
            borderRadius: BorderRadius.circular(11),
            border: Border.all(color: c.accent.withValues(alpha: 0.25)),
          ),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Icon(Icons.lock_outline, size: 15, color: c.accent),
              const SizedBox(width: 9),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(isLiveKey ? 'Live Account Key' : t('previewCredential'), style: TextStyle(color: c.textPrimary, fontSize: 11.5, fontWeight: FontWeight.w700)),
                    const SizedBox(height: 2),
                    Text(
                      isLiveKey ? 'Synced with $_controlPlaneUrl' : t('sampleKeyNotice'),
                      style: TextStyle(color: c.textSecondary, fontSize: 10.5),
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
        const SizedBox(height: 10),
        _ActionRow(
          c: c,
          icon: Icons.copy,
          title: t('copyKey'),
          subtitle: t('keepRecoveryKey'),
          onTap: () {
            Clipboard.setData(ClipboardData(text: activeKey));
            ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(t('copied'))));
          },
        ),
        const SizedBox(height: 8),
        _ActionRow(
          c: c,
          icon: Icons.key_outlined,
          title: 'Enter / Restore Account Key',
          subtitle: 'Restore an existing ND-XXXX-XXXX-XXXX-XXXX key',
          onTap: () => _openRestoreKeySheet(context, c),
        ),
        const SizedBox(height: 8),
        _ActionRow(
          c: c,
          icon: Icons.qr_code_2,
          title: t('recoveryCard'),
          subtitle: t('reviewRecovery'),
          onTap: () => _showInfoSheet(
            context,
            c,
            t('recoveryCard'),
            Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(t('securityWarning'), style: TextStyle(color: c.accentSoft, fontSize: 12)),
                const SizedBox(height: 12),
                Container(
                  padding: const EdgeInsets.all(10),
                  color: Colors.white,
                  child: QrImageView(data: 'neverdark:key:$activeKey', size: 150),
                ),
                const SizedBox(height: 10),
                Text(activeKey, style: TextStyle(color: c.textPrimary, fontWeight: FontWeight.w700)),
              ],
            ),
          ),
        ),
        const SizedBox(height: 8),
        _ActionRow(
          c: c,
          icon: Icons.card_giftcard,
          title: t('redeemGift'),
          subtitle: t('previewGift'),
          onTap: () => _openGiftSheet(context, c),
        ),
        const SizedBox(height: 8),
        _ActionRow(
          c: c,
          icon: Icons.share_outlined,
          title: 'Share app & offline QR (F7)',
          subtitle: 'Share app invite or active node link',
          onTap: () => _showInfoSheet(
            context,
            c,
            'Offline Share (F7)',
            Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Container(
                  padding: const EdgeInsets.all(10),
                  color: Colors.white,
                  child: QrImageView(
                    data: _serverConfig.isNotEmpty ? _serverConfig.split('\n').first : 'neverdark://share?v=1',
                    size: 140,
                  ),
                ),
                const SizedBox(height: 10),
                Text(
                  _serverConfig.isNotEmpty ? 'Active endpoint QR' : 'neverdark://share?v=1',
                  style: TextStyle(color: c.textSecondary, fontSize: 12),
                ),
              ],
            ),
          ),
        ),
        const SizedBox(height: 14),
        Row(
          mainAxisAlignment: MainAxisAlignment.spaceBetween,
          children: [
            Text(t('devices'), style: TextStyle(color: c.textMuted, fontSize: 9.5, fontWeight: FontWeight.w700, letterSpacing: 1.4)),
            Text('${_devices.length} OF ${_paidDeviceLimit ?? 3}', style: TextStyle(color: c.textMuted, fontSize: 9.5, fontWeight: FontWeight.w700, letterSpacing: 1.2)),
          ],
        ),
        const SizedBox(height: 8),
        ..._devices.asMap().entries.map((entry) {
          final idx = entry.key;
          final parts = entry.value.split('|');
          return Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: _Card(
              c: c,
              child: Row(
                children: [
                  iconBox(Icons.devices),
                  const SizedBox(width: 11),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(idx == 0 ? t('thisDeviceName') : parts[0], style: TextStyle(color: c.textPrimary, fontWeight: FontWeight.w600)),
                        Text(parts[1], style: TextStyle(color: c.textSecondary, fontSize: 11)),
                      ],
                    ),
                  ),
                  if (idx == 0)
                    Container(
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                      decoration: BoxDecoration(
                        color: c.accent.withValues(alpha: 0.14),
                        borderRadius: BorderRadius.circular(6),
                      ),
                      child: Text(t('thisDevice'), style: TextStyle(color: c.accentSoft, fontSize: 9.5, fontWeight: FontWeight.w700)),
                    )
                  else
                    OutlinedButton(
                      style: OutlinedButton.styleFrom(
                        side: BorderSide(color: c.border),
                        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
                        minimumSize: Size.zero,
                        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(8)),
                      ),
                      onPressed: () async {
                        final deviceId = parts.length > 2 ? parts[2] : '';
                        if (deviceId.isNotEmpty && _controlPlaneUrl.isNotEmpty && _accountKey.isNotEmpty) {
                          final res = await ControlPlaneClient.removeDevice(_controlPlaneUrl, _accountKey, deviceId);
                          if (res['_ok'] != true) {
                            if (context.mounted) {
                              ScaffoldMessenger.of(context).showSnackBar(
                                SnackBar(content: Text((res['error'] as String?) ?? 'Could not remove device')),
                              );
                            }
                            return;
                          }
                        }
                        setState(() => _devices.removeAt(idx));
                      },
                      child: Text(t('remove'), style: TextStyle(color: c.textSecondary, fontSize: 11)),
                    ),
                ],
              ),
            ),
          );
        }),
        const SizedBox(height: 6),
        Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Icon(Icons.verified_user_outlined, size: 15, color: c.accent),
            const SizedBox(width: 8),
            Expanded(
              child: Text(
                'Your Account Key is separate from tunnel credentials. We never ask for an email address.',
                style: TextStyle(color: c.textSecondary, fontSize: 11),
              ),
            ),
          ],
        ),
      ],
    );
  }

  /// Back row shown at the top of a Settings sub-screen.
  Widget _backRow(NdColors c, String label, VoidCallback onBack) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 8),
      child: InkWell(
        onTap: onBack,
        borderRadius: BorderRadius.circular(8),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(Icons.chevron_left, size: 18, color: c.accent),
            Text(label, style: TextStyle(color: c.accentSoft, fontSize: 12, fontWeight: FontWeight.w700)),
          ],
        ),
      ),
    );
  }

  Widget _buildNetworkScreen(BuildContext context, NdColors c) {
    Color colorFor(String status) {
      switch (status) {
        case 'Reachable':
          return c.okGreen;
        case 'Partial':
          return c.accent;
        case 'Unreachable':
          return c.danger;
        default:
          return c.textMuted;
      }
    }

    String labelFor(String status) {
      switch (status) {
        case 'Reachable':
          return t('wxReachable');
        case 'Partial':
          return t('wxPartial');
        case 'Unreachable':
          return t('wxUnreachable');
        default:
          return t('wxNotTested');
      }
    }

    final probeTime = _lastWeatherProbe == null
        ? 'Probing...'
        : '${_lastWeatherProbe!.hour.toString().padLeft(2, '0')}:${_lastWeatherProbe!.minute.toString().padLeft(2, '0')}:${_lastWeatherProbe!.second.toString().padLeft(2, '0')}';

    final mapProbes = <String, (String, int?)>{
      for (final p in _serverProbes) p.code: (p.status, p.bestMs),
    };

    Widget serverRow(_ServerProbe p) {
      final color = colorFor(p.status);
      final connectedHere = _protected && p.routes.any((r) => r.$2 == _egressIp);
      final routeText = p.routes.isEmpty
          ? t('wxNoRoutes')
          : p.routes.map((r) => '${r.$1} ${r.$4 != null ? '${r.$4} ms' : '✕'}').join('  ·  ');
      return Padding(
        padding: const EdgeInsets.only(bottom: 8),
        child: _Card(
          c: c,
          child: Row(
            children: [
              Container(
                width: 34,
                height: 34,
                decoration: BoxDecoration(
                  color: c.surface2,
                  borderRadius: BorderRadius.circular(9),
                  border: Border.all(color: c.border),
                ),
                alignment: Alignment.center,
                child: Text(_flagFor(p.code), style: const TextStyle(fontSize: 17)),
              ),
              const SizedBox(width: 11),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Flexible(
                          child: Text(
                            p.city.isNotEmpty && p.city != p.name ? '${p.name} · ${p.city}' : p.name,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(color: c.textPrimary, fontWeight: FontWeight.w600),
                          ),
                        ),
                        if (connectedHere) ...[
                          const SizedBox(width: 6),
                          Container(
                            padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
                            decoration: BoxDecoration(
                              color: c.okBg,
                              borderRadius: BorderRadius.circular(10),
                              border: Border.all(color: c.okBorder),
                            ),
                            child: Text(t('wxConnectedNow'),
                                style: TextStyle(color: c.okGreen, fontSize: 9, fontWeight: FontWeight.w700)),
                          ),
                        ],
                      ],
                    ),
                    const SizedBox(height: 2),
                    Row(
                      children: [
                        Container(width: 5, height: 5, decoration: BoxDecoration(color: color, shape: BoxShape.circle)),
                        const SizedBox(width: 5),
                        Expanded(
                          child: Text(
                            '${labelFor(p.status)} · $routeText',
                            softWrap: true,
                            style: TextStyle(color: color, fontSize: 11),
                          ),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      );
    }

    final internetColor = _internetProbe.$1 == null
        ? c.textMuted
        : (_internetProbe.$1! ? c.okGreen : c.danger);
    final internetText = _internetProbe.$1 == null
        ? t('wxNotTested')
        : (_internetProbe.$1! ? '${t('wxOnline')} · ${_internetProbe.$2} ms' : t('wxOffline'));

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        _backRow(c, 'Settings', () => setState(() => _settingsPage = 'root')),
        _SectionHeader(c: c, kicker: t('networkConditions'), title: t('weather'), sub: t('wxSub')),
        const SizedBox(height: 12),
        _WeatherMapCard(
          c: c,
          workingLabel: t('wxReachable'),
          restrictedLabel: t('wxPartial'),
          unknownLabel: t('wxNotTested'),
          darkLabel: t('wxUnreachable'),
          probes: mapProbes,
          probing: _weatherProbing,
          lastProbeLabel: probeTime,
          onRefresh: _runWeatherProbes,
          colorFor: colorFor,
        ),
        const SizedBox(height: 14),
        Row(
          mainAxisAlignment: MainAxisAlignment.spaceBetween,
          children: [
            Text(
              t('wxServers').toUpperCase(),
              style: TextStyle(color: c.textMuted, fontSize: 9.5, fontWeight: FontWeight.w700, letterSpacing: 1.4),
            ),
            Text(
              _weatherProbing ? 'PROBING...' : '${t('wxMeasured').toUpperCase()} · $probeTime',
              style: TextStyle(color: c.accent, fontSize: 9, fontWeight: FontWeight.w700, letterSpacing: 1.0),
            ),
          ],
        ),
        const SizedBox(height: 8),
        if (_serverProbes.isEmpty)
          Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: _Card(
              c: c,
              child: Text(
                _weatherProbing ? t('wxLoading') : t('wxNoServers'),
                style: TextStyle(color: c.textSecondary, fontSize: 12),
              ),
            ),
          ),
        ..._serverProbes.map(serverRow),
        const SizedBox(height: 6),
        Text(
          t('wxYourNetwork').toUpperCase(),
          style: TextStyle(color: c.textMuted, fontSize: 9.5, fontWeight: FontWeight.w700, letterSpacing: 1.4),
        ),
        const SizedBox(height: 8),
        _Card(
          c: c,
          child: Row(
            children: [
              Container(
                width: 34,
                height: 34,
                decoration: BoxDecoration(
                  color: c.surface2,
                  borderRadius: BorderRadius.circular(9),
                  border: Border.all(color: c.border),
                ),
                alignment: Alignment.center,
                child: Icon(Icons.wifi, size: 17, color: c.textSecondary),
              ),
              const SizedBox(width: 11),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text('${t('wxYourInternet')} · $_networkLabel',
                        style: TextStyle(color: c.textPrimary, fontWeight: FontWeight.w600)),
                    const SizedBox(height: 2),
                    Text(internetText, style: TextStyle(color: internetColor, fontSize: 11)),
                  ],
                ),
              ),
            ],
          ),
        ),
        const SizedBox(height: 8),
        Text(t('wxFootnote'), style: TextStyle(color: c.textMuted, fontSize: 10.5)),
      ],
    );
  }

  Widget _buildSettingsTab(BuildContext context, NdColors c) {
    Widget iconBox(IconData icon) => Container(
          width: 32,
          height: 32,
          decoration: BoxDecoration(
            color: c.surface2,
            borderRadius: BorderRadius.circular(8),
            border: Border.all(color: c.border),
          ),
          child: Icon(icon, size: 16, color: c.textSecondary),
        );

    Widget sectionLabel(String text) => Padding(
          padding: const EdgeInsets.only(bottom: 8, top: 6),
          child: Text(
            text.toUpperCase(),
            style: TextStyle(
              color: c.textMuted,
              fontSize: 9.5,
              fontWeight: FontWeight.w700,
              letterSpacing: 1.5,
            ),
          ),
        );

    Widget settingRow({
      required IconData icon,
      required String title,
      required String subtitle,
      required Widget trailing,
      VoidCallback? onTap,
    }) {
      return InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(8),
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: 8),
          child: Row(
            children: [
              iconBox(icon),
              const SizedBox(width: 11),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      title,
                      style: TextStyle(color: c.textPrimary, fontSize: 13, fontWeight: FontWeight.w600),
                    ),
                    const SizedBox(height: 1),
                    Text(
                      subtitle,
                      style: TextStyle(color: c.textSecondary, fontSize: 10.5),
                    ),
                  ],
                ),
              ),
              const SizedBox(width: 10),
              trailing,
            ],
          ),
        ),
      );
    }

    Widget themePill() => Container(
          padding: const EdgeInsets.all(2),
          decoration: BoxDecoration(
            color: c.bg,
            borderRadius: BorderRadius.circular(8),
            border: Border.all(color: c.border),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              ('Light', t('light')),
              ('Dark', t('darkTheme')),
              ('System', t('system')),
            ].map((item) {
              final active = _themePref == item.$1;
              return GestureDetector(
                onTap: () => setState(() => _themePref = item.$1),
                child: Container(
                  padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 5),
                  decoration: BoxDecoration(
                    color: active ? c.accent.withValues(alpha: 0.22) : Colors.transparent,
                    borderRadius: BorderRadius.circular(6),
                  ),
                  child: Text(
                    item.$2,
                    style: TextStyle(
                      color: active ? c.accentSoft : c.textSecondary,
                      fontSize: 10.5,
                      fontWeight: active ? FontWeight.w700 : FontWeight.w500,
                    ),
                  ),
                ),
              );
            }).toList(),
          ),
        );

    Widget toggleSwitch(bool value, ValueChanged<bool> onChanged) => Switch(
          value: value,
          activeThumbColor: c.bg,
          activeTrackColor: c.accent,
          inactiveThumbColor: c.textSecondary,
          inactiveTrackColor: c.surface2,
          trackOutlineColor: WidgetStateProperty.all(Colors.transparent),
          onChanged: onChanged,
        );

    final accountSubtitle = _entitlementActive
        ? '${_paidDeviceLimit != null ? planTierName(_paidDeviceLimit!) : 'Plan'} · $_entitlementDays days left'
        : 'Trial · $_entitlementDays days left';
    final installedVersion = _installedAppVersion.isNotEmpty
        ? 'v$_installedAppVersion+$_installedAppBuild'
        : 'v2.0.0+39';

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        _SectionHeader(c: c, kicker: t('settingsKicker'), title: t('settings'), sub: t('settingsSubtitle')),
        const SizedBox(height: 12),
        sectionLabel('Account'),
        _Card(
          c: c,
          child: Column(
            children: [
              settingRow(
                icon: Icons.shield_outlined,
                title: 'Account',
                subtitle: accountSubtitle,
                trailing: Icon(Icons.chevron_right, size: 18, color: c.textMuted),
                onTap: () => setState(() => _settingsPage = 'account'),
              ),
            ],
          ),
        ),
        const SizedBox(height: 10),
        sectionLabel('Preferences'),
        _Card(
          c: c,
          child: Column(
            children: [
              settingRow(
                icon: Icons.language,
                title: t('language'),
                subtitle: _language,
                trailing: DropdownButton<String>(
                  value: _language,
                  isDense: true,
                  icon: const SizedBox.shrink(),
                  dropdownColor: c.surface2,
                  underline: const SizedBox.shrink(),
                  style: TextStyle(color: c.textSecondary, fontSize: 12),
                  items: kLanguages.map((l) => DropdownMenuItem(value: l, child: Text(l))).toList(),
                  onChanged: (v) {
                    if (v != null) setState(() => _language = v);
                  },
                ),
              ),
              const Divider(height: 1),
              settingRow(
                icon: Icons.dark_mode_outlined,
                title: t('appearance'),
                subtitle: _themePref,
                trailing: themePill(),
              ),
            ],
          ),
        ),
        const SizedBox(height: 10),
        sectionLabel('Connection'),
        _Card(
          c: c,
          child: Column(
            children: [
              settingRow(
                icon: Icons.power_settings_new,
                title: t('killSwitch'),
                subtitle: _killSwitch ? 'On' : 'Off',
                trailing: toggleSwitch(_killSwitch, (v) => setState(() => _killSwitch = v)),
              ),
              const Divider(height: 1),
              settingRow(
                icon: Icons.battery_saver,
                title: 'Survival mode',
                subtitle: _survivalMode[0].toUpperCase() + _survivalMode.substring(1),
                trailing: DropdownButton<String>(
                  value: _survivalMode,
                  isDense: true,
                  icon: const SizedBox.shrink(),
                  dropdownColor: c.surface2,
                  underline: const SizedBox.shrink(),
                  style: TextStyle(color: c.textSecondary, fontSize: 12),
                  items: const [
                    DropdownMenuItem(value: 'balanced', child: Text('Balanced')),
                    DropdownMenuItem(value: 'reliability', child: Text('Reliability')),
                    DropdownMenuItem(value: 'battery', child: Text('Battery')),
                  ],
                  onChanged: (v) {
                    if (v != null) setState(() => _survivalMode = v);
                  },
                ),
              ),
              const Divider(height: 1),
              settingRow(
                icon: Icons.autorenew,
                title: 'Automatic recovery',
                subtitle: _autoRecovery ? 'On · reconnect after network loss' : 'Off',
                trailing: toggleSwitch(_autoRecovery, (v) => setState(() => _autoRecovery = v)),
              ),
              const Divider(height: 1),
              settingRow(
                icon: Icons.network_cell,
                title: 'Metered network',
                subtitle: _meteredNetwork ? 'On · prefer cellular data' : 'Off',
                trailing: toggleSwitch(_meteredNetwork, (v) => setState(() => _meteredNetwork = v)),
              ),
              const Divider(height: 1),
              settingRow(
                icon: Icons.vpn_lock_outlined,
                title: 'Always-on VPN',
                subtitle: 'Open system settings',
                trailing: Icon(Icons.chevron_right, size: 18, color: c.textMuted),
                onTap: () => AndroidVpnBridge.openAlwaysOnSettings(),
              ),
              const Divider(height: 1),
              settingRow(
                icon: Icons.battery_charging_full_outlined,
                title: 'Battery optimization',
                subtitle: 'Keep tunnel alive in background',
                trailing: Icon(Icons.chevron_right, size: 18, color: c.textMuted),
                onTap: () => AndroidVpnBridge.openBatterySettings(),
              ),
            ],
          ),
        ),
        const SizedBox(height: 10),
        _Card(
          c: c,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Text(
                    'NETWORK RESILIENCE',
                    style: TextStyle(color: c.textMuted, fontSize: 9.5, fontWeight: FontWeight.w700, letterSpacing: 1.4),
                  ),
                  Text(
                    _protected ? 'LIVE NATIVE' : 'READY',
                    style: TextStyle(color: _protected ? c.okGreen : c.accent, fontSize: 9, fontWeight: FontWeight.w700, letterSpacing: 1.1),
                  ),
                ],
              ),
              const SizedBox(height: 4),
              Text(
                _protected ? _networkLabel : _resilienceSim,
                style: TextStyle(color: c.textPrimary, fontSize: 14, fontWeight: FontWeight.w700),
              ),
              const SizedBox(height: 10),
              Wrap(
                spacing: 6,
                runSpacing: 6,
                children: ['Wi-Fi', 'Mobile', 'Captive portal', 'Weak signal', 'Offline'].map((s) {
                  final active = _resilienceSim == s;
                  return GestureDetector(
                    onTap: () => setState(() => _resilienceSim = s),
                    child: Container(
                      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
                      decoration: BoxDecoration(
                        color: active ? c.accent.withValues(alpha: 0.16) : c.bg,
                        borderRadius: BorderRadius.circular(20),
                        border: Border.all(color: active ? c.accent : c.border),
                      ),
                      child: Text(
                        s,
                        style: TextStyle(
                          color: active ? c.accentSoft : c.textSecondary,
                          fontSize: 11,
                          fontWeight: active ? FontWeight.w700 : FontWeight.w500,
                        ),
                      ),
                    ),
                  );
                }).toList(),
              ),
              const SizedBox(height: 10),
              Container(
                padding: const EdgeInsets.all(11),
                decoration: BoxDecoration(
                  color: _protected ? c.okBg : c.surface2,
                  borderRadius: BorderRadius.circular(10),
                  border: Border.all(color: _protected ? c.okBorder : c.border),
                ),
                child: Row(
                  children: [
                    Container(
                      width: 7,
                      height: 7,
                      decoration: BoxDecoration(
                        color: _protected ? c.okGreen : c.textSecondary,
                        shape: BoxShape.circle,
                      ),
                    ),
                    const SizedBox(width: 9),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text('Protection state', style: TextStyle(color: c.textPrimary, fontSize: 12, fontWeight: FontWeight.w700)),
                          Text(
                            _protected ? 'Protected · $_networkLabel' : 'Not protected',
                            style: TextStyle(color: c.textSecondary, fontSize: 11),
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
              const SizedBox(height: 10),
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Text('Last transition', style: TextStyle(color: c.textSecondary, fontSize: 11)),
                  Flexible(
                    child: Text(
                      _nativeLogs.isNotEmpty ? _nativeLogs.last : '—',
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(color: c.textMuted, fontSize: 10.5),
                    ),
                  ),
                ],
              ),
            ],
          ),
        ),
        const SizedBox(height: 10),
        sectionLabel('Privacy & Security'),
        _Card(
          c: c,
          child: Column(
            children: [
              settingRow(
                icon: Icons.visibility_off_outlined,
                title: t('disguise'),
                subtitle: _disguise,
                trailing: DropdownButton<String>(
                  value: _disguise,
                  isDense: true,
                  icon: const SizedBox.shrink(),
                  dropdownColor: c.surface2,
                  underline: const SizedBox.shrink(),
                  style: TextStyle(color: c.textSecondary, fontSize: 12),
                  items: ['Default', 'Calculator', 'Notes', 'Weather']
                      .map((d) => DropdownMenuItem(value: d, child: Text(d)))
                      .toList(),
                  onChanged: (v) {
                    if (v != null) setState(() => _disguise = v);
                  },
                ),
              ),
              const Divider(height: 1),
              settingRow(
                icon: Icons.lock_outline,
                title: t('appPin'),
                subtitle: 'Panic wipe',
                trailing: Icon(Icons.chevron_right, size: 18, color: c.textMuted),
                onTap: () => _openPinSheet(context, c),
              ),
              const Divider(height: 1),
              settingRow(
                icon: Icons.public_off_outlined,
                title: t('unreachableRule'),
                subtitle: _unreachableRule,
                trailing: DropdownButton<String>(
                  value: _unreachableRule,
                  isDense: true,
                  icon: const SizedBox.shrink(),
                  dropdownColor: c.surface2,
                  underline: const SizedBox.shrink(),
                  style: TextStyle(color: c.textSecondary, fontSize: 12),
                  items: [
                    DropdownMenuItem(value: 'Ask', child: Text(t('ask'))),
                    DropdownMenuItem(value: 'Auto', child: Text(t('switchAuto'))),
                  ],
                  onChanged: (v) {
                    if (v != null) setState(() => _unreachableRule = v);
                  },
                ),
              ),
            ],
          ),
        ),
        const SizedBox(height: 10),
        sectionLabel('Network status'),
        _Card(
          c: c,
          child: Column(
            children: [
              settingRow(
                icon: Icons.public,
                title: 'Network status',
                subtitle: 'Singapore Live · London Lab',
                trailing: Icon(Icons.chevron_right, size: 18, color: c.textMuted),
                onTap: () {
                  setState(() => _settingsPage = 'network');
                  if (_lastWeatherProbe == null) _runWeatherProbes();
                },
              ),
            ],
          ),
        ),
        const SizedBox(height: 10),
        sectionLabel('Support'),
        _Card(
          c: c,
          child: Column(
            children: [
              settingRow(
                icon: Icons.analytics_outlined,
                title: 'Share diagnostics',
                subtitle: _shareDiagnostics ? 'On · include redacted tunnel telemetry' : 'Off',
                trailing: toggleSwitch(_shareDiagnostics, (v) => setState(() => _shareDiagnostics = v)),
              ),
              const Divider(height: 1),
              settingRow(
                icon: Icons.bug_report_outlined,
                title: t('exportDiagnostics'),
                subtitle: t('diagnosticsHelp'),
                trailing: Icon(Icons.chevron_right, size: 18, color: c.textMuted),
                onTap: () {
                  final logLines = _nativeLogs.isEmpty
                      ? '  (no native tunnel events yet)'
                      : _nativeLogs.map((l) => '  $l').join('\n');
                  final report = '{\n'
                      '  "appVersion": "$installedVersion",\n'
                      '  "policyVersion": "$_signedPolicyVersion",\n'
                      '  "tunnelState": "$_nativeState",\n'
                      '  "protected": $_protected,\n'
                      '  "internetState": "$_internetState",\n'
                      '  "network": "$_networkLabel",\n'
                      '  "rxBytes": $_rxBytes,\n'
                      '  "txBytes": $_txBytes,\n'
                      '  "survivalMode": "$_survivalMode",\n'
                      '  "locale": "redacted",\n'
                      '  "events": [\n$logLines\n  ]\n'
                      '}';
                  _showInfoSheet(
                    context,
                    c,
                    t('diagnosticsTitle'),
                    Column(
                      mainAxisSize: MainAxisSize.min,
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        Text(
                          report,
                          style: TextStyle(color: c.textPrimary, fontFamily: 'monospace', fontSize: 11),
                        ),
                        const SizedBox(height: 10),
                        FilledButton(
                          onPressed: () {
                            Clipboard.setData(ClipboardData(text: report));
                            Navigator.pop(context);
                          },
                          child: Text(t('copy')),
                        ),
                      ],
                    ),
                  );
                },
              ),
              const Divider(height: 1),
              settingRow(
                icon: Icons.replay,
                title: t('replayOnboarding'),
                subtitle: t('onboardingHelp'),
                trailing: Icon(Icons.chevron_right, size: 18, color: c.textMuted),
                onTap: () => setState(() {
                  _onboardingStep = 0;
                  _onboardingSavedKey = false;
                  _showOnboarding = true;
                }),
              ),
            ],
          ),
        ),
        const SizedBox(height: 10),
        sectionLabel('About'),
        _Card(
          c: c,
          child: Column(
            children: [
              settingRow(
                icon: Icons.info_outlined,
                title: 'About',
                subtitle: installedVersion,
                trailing: Icon(Icons.chevron_right, size: 18, color: c.textMuted),
                onTap: () => setState(() => _settingsPage = 'about'),
              ),
            ],
          ),
        ),
      ],
    );
  }

  Widget _buildAboutScreen(BuildContext context, NdColors c) {
    final update = _latestAppUpdate;
    final installedVersion = _installedAppVersion.isNotEmpty
        ? 'v$_installedAppVersion+$_installedAppBuild'
        : 'v2.0.0+39';
    final latestVersion = update != null && update.isUsable
        ? 'v${update.latestVersion} (build ${update.latestBuild})'
        : 'Not checked yet';
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        _backRow(c, 'Settings', () => setState(() => _settingsPage = 'root')),
        _SectionHeader(c: c, kicker: 'NEVERDARK', title: 'About', sub: 'Version, updates and details.'),
        const SizedBox(height: 16),
        Center(
          child: SvgPicture.asset(
            'assets/images/neverdark_logo_horizontal.svg',
            height: 36,
          ),
        ),
        const SizedBox(height: 16),
        _Card(
          c: c,
          child: Column(
            children: [
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Text('Installed version', style: TextStyle(color: c.textSecondary, fontSize: 12.5)),
                  Text(installedVersion, style: TextStyle(color: c.textPrimary, fontSize: 12.5, fontWeight: FontWeight.w700)),
                ],
              ),
              const SizedBox(height: 10),
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Text('Latest version', style: TextStyle(color: c.textSecondary, fontSize: 12.5)),
                  Text(latestVersion, style: TextStyle(color: c.textPrimary, fontSize: 12.5, fontWeight: FontWeight.w700)),
                ],
              ),
              if (_showUpdateCard) ...[
                const SizedBox(height: 12),
                SizedBox(
                  width: double.infinity,
                  child: FilledButton(
                    onPressed: () => AndroidVpnBridge.openUrl(update!.apkUrl),
                    child: const Text('Update'),
                  ),
                ),
              ],
              if (update != null && update.isUsable && update.releaseNotes.isNotEmpty) ...[
                const SizedBox(height: 8),
                SizedBox(
                  width: double.infinity,
                  child: OutlinedButton(
                    onPressed: () => _showWhatsNewSheet(update.releaseNotes, update.latestVersion),
                    child: const Text("What's new"),
                  ),
                ),
              ],
            ],
          ),
        ),
        const SizedBox(height: 14),
        Text(
          _protected ? 'Traffic routed through encrypted Xray TUN' : 'Android VpnService + Xray-core + Route Hunter',
          textAlign: TextAlign.center,
          style: TextStyle(color: c.textMuted, fontSize: 10.5),
        ),
        const SizedBox(height: 6),
        Text(
          'NEVERDARK VPN\n${t('otsi')}',
          textAlign: TextAlign.center,
          style: TextStyle(color: c.textMuted, fontSize: 11),
        ),
      ],
    );
  }

  Widget _buildBottomNav(NdColors c) {
    final items = [
      (Icons.power_settings_new, 'Home', const Key('navHome')),
      (Icons.call_split_outlined, 'Ghost Split', const Key('navGhostSplit')),
      (Icons.tune, 'Settings', const Key('navSettings')),
    ];
    return Container(
      height: 62,
      decoration: BoxDecoration(
        color: c.surface,
        border: Border(top: BorderSide(color: c.border)),
      ),
      child: Row(
        children: items.asMap().entries.map((entry) {
          final i = entry.key;
          final active = _tabIndex == i;
          return Expanded(
            child: InkWell(
              key: entry.value.$3,
              onTap: () {
                setState(() {
                  _tabIndex = i;
                  if (i == 2) _settingsPage = 'root';
                });
              },
              child: Column(
                mainAxisAlignment: MainAxisAlignment.center,
                children: [
                  Container(
                    padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 4),
                    decoration: BoxDecoration(
                      color: active ? c.accent.withValues(alpha: 0.14) : Colors.transparent,
                      borderRadius: BorderRadius.circular(10),
                    ),
                    child: Icon(entry.value.$1, size: 19, color: active ? c.accent : c.textMuted),
                  ),
                  const SizedBox(height: 2),
                  Text(
                    entry.value.$2,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: active ? c.accent : c.textMuted,
                      fontSize: 10,
                      fontWeight: active ? FontWeight.w700 : FontWeight.w500,
                    ),
                  ),
                ],
              ),
            ),
          );
        }).toList(),
      ),
    );
  }

  /// The London lab gateway as its own location row. It is not a
  /// production node yet: it becomes production server 2 after the gates
  /// finish, so it can be viewed but not selected.
  static const CountryItem _londonLab = CountryItem(
    name: 'London',
    flag: '🇬🇧',
    speed: 'Lab',
    city: 'NEXUS lab gateway',
    ping: '—',
    code: 'GB-LAB',
    badge: 'Lab',
  );

  /// Measured ping for a country in milliseconds, from the live server
  /// probes when available, else the listed ping, else null.
  int? _pingMsFor(CountryItem item) {
    for (final p in _serverProbes) {
      if (p.code.toUpperCase() == item.code.toUpperCase() && p.bestMs != null) {
        return p.bestMs;
      }
    }
    final m = RegExp(r'(\d+)').firstMatch(item.ping);
    return m == null ? null : int.tryParse(m.group(1)!);
  }

  void _openLocationsSheet(BuildContext context, NdColors c) {
    String query = '';
    int segment = 0; // 0 = All, 1 = Saved
    if (_serverProbes.isEmpty) {
      // Measure real pings so the Fastest section has numbers to sort by.
      unawaited(_runWeatherProbes());
    }
    showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      backgroundColor: c.surface,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setModalState) {
          final q = query.toLowerCase();
          bool matches(CountryItem item) =>
              q.isEmpty ||
              item.name.toLowerCase().contains(q) ||
              item.city.toLowerCase().contains(q);

          // Fastest first: live nodes with a measured ping, fastest first.
          final fastest = kCountryList
              .where((item) => _hasLiveNode(item.code) && _pingMsFor(item) != null && matches(item))
              .toList()
            ..sort((a, b) => _pingMsFor(a)!.compareTo(_pingMsFor(b)!));

          // All locations alphabetical. The UK entry is London, so it is
          // replaced by the dedicated London lab row after Singapore.
          final all = kCountryList.where((item) => item.code != 'GB' && matches(item)).toList()
            ..sort((a, b) => a.name.compareTo(b.name));
          final sgIndex = all.indexWhere((item) => item.code == 'SG');
          if (sgIndex >= 0 && matches(_londonLab)) {
            all.insert(sgIndex + 1, _londonLab);
          }

          CountryItem? savedItem(String name) {
            if (name == _londonLab.name) return _londonLab;
            for (final item in kCountryList) {
              if (item.name == name) return item;
            }
            return null;
          }

          final saved = _favorites.map(savedItem).whereType<CountryItem>().where(matches).toList();

          Widget sectionLabel(String text) => Padding(
                padding: const EdgeInsets.only(top: 14, bottom: 4),
                child: Text(
                  text.toUpperCase(),
                  style: TextStyle(
                    color: c.textMuted,
                    fontSize: 9.5,
                    fontWeight: FontWeight.w700,
                    letterSpacing: 1.4,
                  ),
                ),
              );

          Widget statusChip(String label, Color color, Color bg) => Container(
                padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
                decoration: BoxDecoration(
                  color: bg,
                  borderRadius: BorderRadius.circular(10),
                  border: Border.all(color: color.withValues(alpha: 0.4)),
                ),
                child: Text(label, style: TextStyle(color: color, fontSize: 9, fontWeight: FontWeight.w700)),
              );

          Widget locationRow(CountryItem item, {required bool inSavedTab}) {
            final isLondon = item.code == 'GB-LAB';
            final isSingapore = item.code == 'SG';
            final live = isSingapore || _hasLiveNode(item.code);
            final ping = _pingMsFor(item);
            final status = isLondon
                ? '178.128.41.48 · NEXUS lab gateway'
                : isSingapore
                    ? '${item.city} · Live'
                    : '${item.city} · Coming soon';
            final tile = ListTile(
              contentPadding: EdgeInsets.zero,
              leading: Text(item.flag, style: const TextStyle(fontSize: 20)),
              title: Row(
                children: [
                  Flexible(
                    child: Text(
                      item.name,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(color: live || isLondon ? c.textPrimary : c.textMuted, fontWeight: FontWeight.w600),
                    ),
                  ),
                  const SizedBox(width: 6),
                  if (isSingapore) statusChip('Live', c.okGreen, c.okBg),
                  if (isLondon) statusChip('Lab', c.accent, c.accent.withValues(alpha: 0.12)),
                ],
              ),
              subtitle: Text(
                status,
                style: TextStyle(color: isSingapore ? c.okGreen : c.textSecondary, fontSize: 11),
              ),
              trailing: Text(
                ping != null ? '$ping ms' : '—',
                style: TextStyle(color: c.textSecondary, fontSize: 11, fontWeight: FontWeight.w600),
              ),
              onTap: () {
                if (isLondon) {
                  Navigator.pop(ctx);
                  _showLabDialog(context, c);
                  return;
                }
                Navigator.pop(ctx);
                unawaited(_onCountryChanged(item));
              },
            );
            return Dismissible(
              key: ValueKey('loc_${item.code}_${inSavedTab ? 'saved' : 'all'}'),
              direction: DismissDirection.endToStart,
              background: Container(
                alignment: Alignment.centerRight,
                padding: const EdgeInsets.only(right: 16),
                color: inSavedTab ? c.danger.withValues(alpha: 0.2) : c.accent.withValues(alpha: 0.16),
                child: Icon(
                  inSavedTab ? Icons.delete_outline : Icons.star,
                  color: inSavedTab ? c.danger : c.accent,
                ),
              ),
              confirmDismiss: (_) async {
                setState(() {
                  if (inSavedTab) {
                    _favorites.remove(item.name);
                  } else if (!_favorites.contains(item.name)) {
                    _favorites.add(item.name);
                  }
                });
                setModalState(() {});
                if (context.mounted) {
                  ScaffoldMessenger.of(context).showSnackBar(
                    SnackBar(
                      content: Text(inSavedTab ? 'Removed ${item.name} from Saved' : 'Saved ${item.name}'),
                      duration: const Duration(seconds: 1),
                    ),
                  );
                }
                return false;
              },
              child: tile,
            );
          }

          return DraggableScrollableSheet(
            expand: false,
            initialChildSize: 0.8,
            builder: (ctx, scrollCtrl) => Padding(
              padding: const EdgeInsets.all(16),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Text('Locations', style: TextStyle(color: c.textPrimary, fontSize: 18, fontWeight: FontWeight.w700)),
                  const SizedBox(height: 10),
                  TextField(
                    decoration: InputDecoration(
                      hintText: t('searchCountries'),
                      prefixIcon: const Icon(Icons.search),
                      border: const OutlineInputBorder(),
                    ),
                    onChanged: (v) => setModalState(() => query = v),
                  ),
                  const SizedBox(height: 10),
                  Container(
                    padding: const EdgeInsets.all(3),
                    decoration: BoxDecoration(
                      color: c.surface2,
                      borderRadius: BorderRadius.circular(10),
                      border: Border.all(color: c.border),
                    ),
                    child: Row(
                      children: [
                        for (final entry in [(0, 'All'), (1, 'Saved')])
                          Expanded(
                            child: GestureDetector(
                              onTap: () => setModalState(() => segment = entry.$1),
                              child: Container(
                                padding: const EdgeInsets.symmetric(vertical: 8),
                                decoration: BoxDecoration(
                                  color: segment == entry.$1 ? c.accent.withValues(alpha: 0.2) : Colors.transparent,
                                  borderRadius: BorderRadius.circular(7),
                                ),
                                alignment: Alignment.center,
                                child: Text(
                                  entry.$2,
                                  style: TextStyle(
                                    color: segment == entry.$1 ? c.accentSoft : c.textSecondary,
                                    fontSize: 11.5,
                                    fontWeight: segment == entry.$1 ? FontWeight.w700 : FontWeight.w500,
                                  ),
                                ),
                              ),
                            ),
                          ),
                      ],
                    ),
                  ),
                  const SizedBox(height: 4),
                  Expanded(
                    child: ListView(
                      controller: scrollCtrl,
                      children: [
                        if (segment == 0) ...[
                          ListTile(
                            contentPadding: EdgeInsets.zero,
                            leading: const Text('✳', style: TextStyle(fontSize: 18)),
                            title: Text(t('automatic'), style: TextStyle(color: c.textPrimary, fontWeight: FontWeight.w600)),
                            subtitle: Text('Best available', style: TextStyle(color: c.textSecondary, fontSize: 11)),
                            trailing: Text('—', style: TextStyle(color: c.textSecondary, fontSize: 11, fontWeight: FontWeight.w600)),
                            onTap: () {
                              Navigator.pop(ctx);
                              unawaited(_onCountryChanged(const CountryItem(name: 'Automatic', flag: '✳', speed: 'Smart', city: 'Best available', ping: '—', code: 'AUTO')));
                            },
                          ),
                          if (fastest.isNotEmpty) ...[
                            sectionLabel('Fastest'),
                            for (final item in fastest) locationRow(item, inSavedTab: false),
                          ],
                          sectionLabel('All locations'),
                          for (final item in all) locationRow(item, inSavedTab: false),
                        ] else ...[
                          if (saved.isEmpty)
                            Padding(
                              padding: const EdgeInsets.only(top: 18),
                              child: Text(
                                'Nothing saved yet. Swipe a location left in All to save it here.',
                                style: TextStyle(color: c.textSecondary, fontSize: 12),
                              ),
                            ),
                          for (final item in saved) locationRow(item, inSavedTab: true),
                        ],
                      ],
                    ),
                  ),
                ],
              ),
            ),
          );
        },
      ),
    );
  }

  void _showLabDialog(BuildContext context, NdColors c) {
    showDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        backgroundColor: c.surface,
        title: Text('🇬🇧 London — NEXUS lab gateway', style: TextStyle(color: c.textPrimary)),
        content: Text(
          'London (178.128.41.48) is the NEXUS lab gateway. It becomes production server 2 after the gates finish, and cannot be selected yet.',
          style: TextStyle(color: c.textSecondary, fontSize: 13),
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx), child: const Text('OK')),
        ],
      ),
    );
  }

  void _showNoServerDialog(BuildContext context, NdColors c, CountryItem item) {
    final navCtx = _navKey.currentContext ?? context;
    showDialog<void>(
      context: navCtx,
      builder: (ctx) => AlertDialog(
        backgroundColor: c.surface,
        title: Text('${item.flag} ${item.name} — No Server Online', style: TextStyle(color: c.textPrimary)),
        content: Text(
          'There is currently no exit server deployed in ${item.name} on api.otsi.cc (${_backendNodes.length} live nodes).\n\nSwitching to ${item.name} without a server in ${item.name} would NOT change your IP address. Deploy a VPS exit node in ${item.name} and add it in Admin → Servers & Nodes.',
          style: TextStyle(color: c.textSecondary, fontSize: 13),
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx), child: const Text('OK')),
        ],
      ),
    );
  }

  void _openRestoreKeySheet(BuildContext context, NdColors c) {
    final ctrl = TextEditingController();
    String msg = '';
    bool busy = false;
    showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      backgroundColor: c.surface,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setModalState) => Padding(
          padding: EdgeInsets.fromLTRB(18, 18, 18, MediaQuery.of(ctx).viewInsets.bottom + 18),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Text('Enter / Restore Account Key', style: TextStyle(color: c.textPrimary, fontSize: 16, fontWeight: FontWeight.w700)),
              const SizedBox(height: 6),
              Text('Paste your ND-XXXX-XXXX-XXXX-XXXX key to restore your plan and devices.', style: TextStyle(color: c.textSecondary, fontSize: 12)),
              const SizedBox(height: 10),
              TextField(
                controller: ctrl,
                style: TextStyle(color: c.textPrimary, fontFamily: 'monospace', fontSize: 13),
                decoration: const InputDecoration(hintText: 'ND-XXXX-XXXX-XXXX-XXXX', border: OutlineInputBorder()),
              ),
              if (msg.isNotEmpty) ...[
                const SizedBox(height: 8),
                Text(msg, style: TextStyle(color: c.accentSoft, fontSize: 12)),
              ],
              const SizedBox(height: 12),
              FilledButton(
                onPressed: busy
                    ? null
                    : () async {
                        final key = ctrl.text.trim().toUpperCase();
                        if (!RegExp(r'^ND-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}$').hasMatch(key)) {
                          setModalState(() => msg = 'Enter a valid ND-XXXX-XXXX-XXXX-XXXX key');
                          return;
                        }
                        setModalState(() => busy = true);
                        final res = await ControlPlaneClient.fetchAccount(_controlPlaneUrl, key, _deviceId);
                        if (res['_ok'] == true) {
                          await ControlPlaneClient.saveAccountKey(key);
                          setState(() => _accountKey = key);
                          await _syncAccountFromBackend();
                          if (ctx.mounted) Navigator.pop(ctx);
                        } else {
                          setModalState(() {
                            busy = false;
                            msg = (res['error'] as String?) ?? 'Account key not found';
                          });
                        }
                      },
                child: Text(busy ? 'Restoring...' : 'Restore Account'),
              ),
            ],
          ),
        ),
      ),
    );
  }

  void _openGiftSheet(BuildContext context, NdColors c) {
    final ctrl = TextEditingController();
    String msg = '';
    bool busy = false;
    showModalBottomSheet<void>(
      context: context,
      backgroundColor: c.surface,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setModalState) => Padding(
          padding: const EdgeInsets.all(18),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Text(t('giftCode'), style: TextStyle(color: c.textPrimary, fontSize: 16, fontWeight: FontWeight.w700)),
              const SizedBox(height: 10),
              TextField(
                controller: ctrl,
                decoration: const InputDecoration(hintText: 'NVD-XXXX-XXXX', border: OutlineInputBorder()),
              ),
              const SizedBox(height: 10),
              FilledButton(
                onPressed: busy
                    ? null
                    : () async {
                        final code = ctrl.text.trim().toUpperCase();
                        final ok = RegExp(r'^[A-Z0-9-]{6,24}$').hasMatch(code);
                        if (!ok) {
                          setModalState(() => msg = t('invalidGift'));
                          return;
                        }
                        if (_controlPlaneUrl.isEmpty) {
                          setModalState(() => msg = 'Configure Control Plane URL in Settings to redeem vouchers.');
                          return;
                        }
                        setModalState(() => busy = true);
                        if (_accountKey.isEmpty) {
                          final reg = await ControlPlaneClient.registerAccount(_controlPlaneUrl, _deviceId);
                          if (reg['_ok'] == true && reg['key'] is String) {
                            _accountKey = reg['key'] as String;
                            await ControlPlaneClient.saveAccountKey(_accountKey);
                          }
                        }
                        try {
                          final addedDays = await PayApi.redeemCode(_controlPlaneUrl, _accountKey, code);
                          await _syncAccountFromBackend();
                          setModalState(() {
                            busy = false;
                            msg = 'Code redeemed (+$addedDays days)!';
                          });
                          return;
                        } on PayError {
                          // Fallback to legacy v1 gift voucher endpoint
                        }
                        final res = await ControlPlaneClient.redeemGift(_controlPlaneUrl, _accountKey, code);
                        setModalState(() {
                          busy = false;
                          if (res['_ok'] == true) {
                            final days = (res['daysRemaining'] as num?)?.toInt() ?? _entitlementDays;
                            setState(() {
                              _entitlementDays = days;
                              _entitlementActive = true;
                            });
                            msg = 'Redeemed! +${res['addedDays']} days ($days total).';
                          } else {
                            msg = (res['error'] as String?) ?? 'Redeem failed';
                          }
                        });
                      },
                child: Text(busy ? 'Validating...' : t('validate')),
              ),
              if (msg.isNotEmpty) ...[
                const SizedBox(height: 8),
                Text(msg, style: TextStyle(color: c.accentSoft, fontSize: 12)),
              ],
            ],
          ),
        ),
      ),
    );
  }

  void _openPinSheet(BuildContext context, NdColors c) {
    showModalBottomSheet<void>(
      context: context,
      backgroundColor: c.surface,
      builder: (ctx) => Padding(
        padding: const EdgeInsets.all(18),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(t('appPin'), style: TextStyle(color: c.textPrimary, fontSize: 16, fontWeight: FontWeight.w700)),
            const SizedBox(height: 8),
            Text('${t('eraseLocal')}: ${t('wipeLocal')}', style: TextStyle(color: c.textSecondary, fontSize: 12)),
            const SizedBox(height: 4),
            Text('${t('notRemote')}: ${t('wipeRemote')}', style: TextStyle(color: c.textSecondary, fontSize: 12)),
            const SizedBox(height: 14),
            FilledButton(
              style: FilledButton.styleFrom(backgroundColor: c.danger),
              onPressed: () {
                Navigator.pop(ctx);
                _panicWipe();
              },
              child: Text(t('testPanicWipe')),
            ),
          ],
        ),
      ),
    );
  }

  void _openServerConfigSheet(BuildContext context, NdColors c) {
    final controller = TextEditingController(text: _serverConfig);
    String? errorMsg;
    showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      backgroundColor: c.surface,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setModalState) => Padding(
          padding: EdgeInsets.fromLTRB(
            18,
            18,
            18,
            MediaQuery.of(ctx).viewInsets.bottom + 18,
          ),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Text(
                'Server Endpoint',
                style: TextStyle(color: c.textPrimary, fontSize: 16, fontWeight: FontWeight.w700),
              ),
              const SizedBox(height: 6),
              Text(
                'Paste one or more URIs (one per line: vless://, trojan://, ss://) or Xray JSON. Route Hunter will auto-select the best working path.',
                style: TextStyle(color: c.textSecondary, fontSize: 12),
              ),
              const SizedBox(height: 10),
              TextField(
                controller: controller,
                maxLines: 4,
                style: TextStyle(color: c.textPrimary, fontFamily: 'monospace', fontSize: 12),
                decoration: InputDecoration(
                  hintText: 'vless://uuid@host:443?security=reality&sni=...',
                  errorText: errorMsg,
                ),
              ),
              const SizedBox(height: 12),
              Row(
                children: [
                  Expanded(
                    child: OutlinedButton(
                      onPressed: () async {
                        setState(() {
                          _serverConfig = '';
                          _endpointLabel = '';
                        });
                        await ControlPlaneClient.saveServerConfig('', '');
                        if (ctx.mounted) Navigator.pop(ctx);
                      },
                      child: const Text('Clear'),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: FilledButton(
                      onPressed: () async {
                        final raw = controller.text.trim();
                        final res = await AndroidVpnBridge.validateConfig(raw);
                        if (res['valid'] == true) {
                          final lbl = (res['label'] as String?) ?? 'Custom Endpoint';
                          await ControlPlaneClient.saveServerConfig(raw, lbl);
                          setState(() {
                            _serverConfig = raw;
                            _endpointLabel = lbl;
                            if (_nativeState == 'CONFIG_REQUIRED') {
                              _nativeState = 'DISCONNECTED';
                              _lastError = '';
                            }
                          });
                          if (ctx.mounted) Navigator.pop(ctx);
                        } else {
                          setModalState(() {
                            errorMsg = (res['error'] as String?) ?? 'Invalid server config';
                          });
                        }
                      },
                      child: const Text('Save & Validate'),
                    ),
                  ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }

  void _showInfoSheet(BuildContext context, NdColors c, String title, Widget body) {
    showModalBottomSheet<void>(
      context: context,
      backgroundColor: c.surface,
      builder: (ctx) => Padding(
        padding: const EdgeInsets.all(18),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(title, style: TextStyle(color: c.textPrimary, fontSize: 16, fontWeight: FontWeight.w700)),
            const SizedBox(height: 12),
            body,
          ],
        ),
      ),
    );
  }

  Widget _buildOnboardingOverlay(BuildContext context, NdColors c) {
    final step = _onboardingStep;
    final savedKey = _onboardingSavedKey;
    return Container(
      color: Colors.black87,
      alignment: Alignment.bottomCenter,
      child: Container(
        padding: const EdgeInsets.all(20),
        decoration: BoxDecoration(
          color: c.surface,
          borderRadius: const BorderRadius.vertical(top: Radius.circular(24)),
          border: Border.all(color: c.border),
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(t('welcome'), style: TextStyle(color: c.textPrimary, fontSize: 17, fontWeight: FontWeight.w700)),
                ),
                IconButton(
                  icon: Icon(Icons.close, color: c.textMuted),
                  onPressed: () => setState(() => _showOnboarding = false),
                ),
              ],
            ),
            const SizedBox(height: 8),
            Row(
              children: List.generate(6, (i) {
                return Expanded(
                  child: Container(
                    height: 3,
                    margin: const EdgeInsets.symmetric(horizontal: 2),
                    color: i <= step ? c.accent : c.border,
                  ),
                );
              }),
            ),
            const SizedBox(height: 18),
            if (step == 0) ...[
              Text(t('languageLine'), style: TextStyle(color: c.textPrimary, fontSize: 16, fontWeight: FontWeight.w600)),
              const SizedBox(height: 12),
              Wrap(
                spacing: 8,
                runSpacing: 8,
                children: kLanguages.map((l) {
                  final active = _language == l;
                  return ChoiceChip(
                    label: Text(l),
                    selected: active,
                    onSelected: (_) => setState(() => _language = l),
                  );
                }).toList(),
              ),
            ] else if (step == 1) ...[
              Text(t('networkIntro'), style: TextStyle(color: c.textPrimary, fontSize: 16)),
            ] else if (step == 2) ...[
              Text(t('split'), style: TextStyle(color: c.textPrimary, fontSize: 16)),
            ] else if (step == 3) ...[
              Text(t('anonymous'), style: TextStyle(color: c.textPrimary, fontSize: 16)),
            ] else if (step == 4) ...[
              Text(t('permission'), style: TextStyle(color: c.textPrimary, fontSize: 16)),
              const SizedBox(height: 6),
              Text(t('browserNote'), style: TextStyle(color: c.textSecondary, fontSize: 12)),
            ] else ...[
              Text(t('saveKey'), style: TextStyle(color: c.textSecondary, fontSize: 13)),
              const SizedBox(height: 10),
              Container(
                padding: const EdgeInsets.all(14),
                decoration: BoxDecoration(
                  color: c.bg,
                  borderRadius: BorderRadius.circular(10),
                  border: Border.all(color: c.accent.withValues(alpha: 0.45)),
                ),
                child: Text(
                  _accountKey.isNotEmpty ? _accountKey : 'Generating key...',
                  textAlign: TextAlign.center,
                  style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w700, letterSpacing: 1.4),
                ),
              ),
              CheckboxListTile(
                contentPadding: EdgeInsets.zero,
                title: Text(t('saved'), style: TextStyle(color: c.textPrimary, fontSize: 13)),
                value: savedKey,
                onChanged: (v) => setState(() => _onboardingSavedKey = v ?? false),
              ),
            ],
            const SizedBox(height: 16),
            FilledButton(
              onPressed: (step == 5 && !savedKey)
                  ? null
                  : () async {
                      if (step == 4) {
                        await AndroidVpnBridge.prepareVpn();
                      }
                      if (!mounted) return;
                      if (step < 5) {
                        setState(() => _onboardingStep++);
                      } else {
                        await ControlPlaneClient.setOnboardingDone(true);
                        if (mounted) setState(() => _showOnboarding = false);
                      }
                    },
              child: Text(step < 5 ? (step == 4 ? t('allow') : t('continue')) : t('start')),
            ),
          ],
        ),
      ),
    );
  }
}

class _Card extends StatelessWidget {
  final NdColors c;
  final Widget child;
  const _Card({required this.c, required this.child});

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: c.border),
      ),
      child: child,
    );
  }
}

class _SectionHeader extends StatelessWidget {
  final NdColors c;
  final String kicker;
  final String title;
  final String sub;
  const _SectionHeader({required this.c, required this.kicker, required this.title, required this.sub});

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(kicker, style: TextStyle(color: c.accent, fontSize: 9, fontWeight: FontWeight.w700, letterSpacing: 1.6)),
        const SizedBox(height: 3),
        Text(title, style: TextStyle(color: c.textPrimary, fontSize: 22, fontWeight: FontWeight.w600)),
        const SizedBox(height: 2),
        Text(sub, style: TextStyle(color: c.textSecondary, fontSize: 12)),
      ],
    );
  }
}

class _ActionRow extends StatelessWidget {
  final NdColors c;
  final IconData icon;
  final String title;
  final String subtitle;
  final VoidCallback onTap;

  const _ActionRow({
    required this.c,
    required this.icon,
    required this.title,
    required this.subtitle,
    required this.onTap,
  });

  @override
  Widget build(BuildContext context) {
    return InkWell(
      borderRadius: BorderRadius.circular(12),
      onTap: onTap,
      child: _Card(
        c: c,
        child: Row(
          children: [
            Icon(icon, size: 18, color: c.accent),
            const SizedBox(width: 10),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(title, style: TextStyle(color: c.textPrimary, fontWeight: FontWeight.w600)),
                  Text(subtitle, style: TextStyle(color: c.textSecondary, fontSize: 11)),
                ],
              ),
            ),
            Icon(Icons.chevron_right, color: c.textMuted),
          ],
        ),
      ),
    );
  }
}

class _WeatherMapCard extends StatelessWidget {
  final NdColors c;
  final String workingLabel;
  final String restrictedLabel;
  final String unknownLabel;
  final String darkLabel;
  final Map<String, (String status, int? pingMs)> probes;
  final bool probing;
  final String lastProbeLabel;
  final VoidCallback onRefresh;
  final Color Function(String status) colorFor;

  const _WeatherMapCard({
    required this.c,
    required this.workingLabel,
    required this.restrictedLabel,
    required this.unknownLabel,
    required this.darkLabel,
    required this.probes,
    required this.probing,
    required this.lastProbeLabel,
    required this.onRefresh,
    required this.colorFor,
  });

  /// Rough map positions (fraction of width, height) for server countries.
  static const Map<String, (double, double)> _mapPos = {
    'US': (0.16, 0.38), 'CA': (0.17, 0.28), 'BR': (0.25, 0.67), 'GB': (0.43, 0.32),
    'UK': (0.43, 0.32), 'IE': (0.41, 0.33), 'FR': (0.46, 0.39), 'ES': (0.43, 0.44),
    'NL': (0.48, 0.32), 'DE': (0.51, 0.35), 'CH': (0.49, 0.40), 'IT': (0.52, 0.43),
    'SE': (0.52, 0.23), 'FI': (0.56, 0.21), 'NO': (0.49, 0.22), 'PL': (0.55, 0.34),
    'TR': (0.60, 0.44), 'RU': (0.66, 0.27), 'KZ': (0.68, 0.36), 'EG': (0.58, 0.50),
    'NG': (0.48, 0.60), 'ZA': (0.54, 0.80), 'AE': (0.62, 0.48), 'IN': (0.69, 0.52),
    'SG': (0.74, 0.62), 'HK': (0.78, 0.50), 'JP': (0.83, 0.39), 'AU': (0.84, 0.78),
  };

  @override
  Widget build(BuildContext context) {
    final nodes = [
      for (final code in probes.keys)
        if (_mapPos.containsKey(code)) (code, _mapPos[code]!.$1, _mapPos[code]!.$2),
    ];

    return Container(
      height: 265,
      decoration: BoxDecoration(
        color: c.surface,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: c.border),
      ),
      child: ClipRRect(
        borderRadius: BorderRadius.circular(14),
        child: Stack(
          children: [
            Positioned.fill(
              child: CustomPaint(painter: _GridPainter(c.border.withValues(alpha: 0.35))),
            ),
            Positioned.fill(
              child: DecoratedBox(
                decoration: BoxDecoration(
                  gradient: RadialGradient(
                    center: const Alignment(0.05, -0.05),
                    radius: 0.75,
                    colors: [
                      c.okGreen.withValues(alpha: 0.10),
                      Colors.transparent,
                    ],
                  ),
                ),
              ),
            ),
            Positioned(
              top: 10,
              left: 14,
              right: 10,
              child: Row(
                children: [
                  Icon(Icons.public, size: 15, color: c.textSecondary),
                  const SizedBox(width: 7),
                  Text(
                    'NEVERDARK · SERVERS',
                    style: TextStyle(
                      color: c.textSecondary,
                      fontSize: 8.5,
                      fontWeight: FontWeight.w700,
                      letterSpacing: 1.3,
                    ),
                  ),
                  const Spacer(),
                  GestureDetector(
                    onTap: probing ? null : onRefresh,
                    child: Container(
                      padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 3),
                      decoration: BoxDecoration(
                        color: c.bg.withValues(alpha: 0.75),
                        borderRadius: BorderRadius.circular(12),
                        border: Border.all(color: c.border),
                      ),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Icon(Icons.refresh, size: 11, color: probing ? c.accent : c.textSecondary),
                          const SizedBox(width: 4),
                          Text(
                            probing ? 'Probing...' : lastProbeLabel,
                            style: TextStyle(color: c.textSecondary, fontSize: 8.5, fontWeight: FontWeight.w600),
                          ),
                        ],
                      ),
                    ),
                  ),
                ],
              ),
            ),
            LayoutBuilder(
              builder: (ctx, box) {
                return Stack(
                  children: nodes.map((n) {
                    final probe = probes[n.$1] ?? ('Unknown', null);
                    final dot = colorFor(probe.$1);
                    final dx = box.maxWidth * n.$2;
                    final dy = box.maxHeight * n.$3;
                    final pingText = probe.$2 != null ? ' ${probe.$2}ms' : '';
                    return Positioned(
                      left: dx - 4,
                      top: dy - 4,
                      child: GestureDetector(
                        onTap: () {
                          ScaffoldMessenger.of(ctx).showSnackBar(
                            SnackBar(
                              duration: const Duration(seconds: 2),
                              content: Text('${n.$1}: ${probe.$1}$pingText'),
                            ),
                          );
                        },
                        child: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Container(
                              width: 7,
                              height: 7,
                              decoration: BoxDecoration(
                                color: dot,
                                shape: BoxShape.circle,
                                boxShadow: [
                                  BoxShadow(
                                    color: dot.withValues(alpha: 0.65),
                                    blurRadius: 8,
                                    spreadRadius: 1.5,
                                  ),
                                ],
                              ),
                            ),
                            const SizedBox(width: 4),
                            Text(
                              n.$1,
                              style: TextStyle(
                                color: c.textPrimary,
                                fontSize: 8.5,
                                fontWeight: FontWeight.w700,
                              ),
                            ),
                            if (pingText.isNotEmpty)
                              Text(
                                pingText,
                                style: TextStyle(
                                  color: c.textSecondary,
                                  fontSize: 7.5,
                                ),
                              ),
                          ],
                        ),
                      ),
                    );
                  }).toList(),
                );
              },
            ),
            Positioned(
              left: 14,
              right: 14,
              bottom: 10,
              child: Row(
                children: [
                  _LegendDot(color: c.okGreen, label: workingLabel, textColor: c.textSecondary),
                  const SizedBox(width: 10),
                  _LegendDot(color: c.accent, label: restrictedLabel, textColor: c.textSecondary),
                  const SizedBox(width: 10),
                  _LegendDot(color: c.textMuted, label: unknownLabel, textColor: c.textSecondary),
                  const SizedBox(width: 10),
                  _LegendDot(color: c.danger, label: darkLabel, textColor: c.textSecondary),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _LegendDot extends StatelessWidget {
  final Color color;
  final String label;
  final Color textColor;

  const _LegendDot({required this.color, required this.label, required this.textColor});

  @override
  Widget build(BuildContext context) {
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Container(width: 5, height: 5, decoration: BoxDecoration(color: color, shape: BoxShape.circle)),
        const SizedBox(width: 4),
        Text(label, style: TextStyle(color: textColor, fontSize: 8.5)),
      ],
    );
  }
}

class _GridPainter extends CustomPainter {
  final Color lineColor;
  const _GridPainter(this.lineColor);

  @override
  void paint(Canvas canvas, Size size) {
    final paint = Paint()
      ..color = lineColor
      ..strokeWidth = 0.6
      ..style = PaintingStyle.stroke;
    const step = 28.0;
    for (double x = 0; x < size.width; x += step) {
      canvas.drawLine(Offset(x, 0), Offset(x, size.height), paint);
    }
    for (double y = 0; y < size.height; y += step) {
      canvas.drawLine(Offset(0, y), Offset(size.width, y), paint);
    }
    final cx = size.width * 0.5;
    final cy = size.height * 0.5;
    final r = size.height * 0.40;
    final globePaint = Paint()
      ..color = lineColor.withValues(alpha: 0.55)
      ..strokeWidth = 0.9
      ..style = PaintingStyle.stroke;
    canvas.drawCircle(Offset(cx, cy), r, globePaint);
    canvas.drawOval(Rect.fromCenter(center: Offset(cx, cy), width: r * 1.15, height: r * 2), globePaint);
    canvas.drawLine(Offset(cx - r, cy), Offset(cx + r, cy), globePaint);
  }

  @override
  bool shouldRepaint(covariant _GridPainter oldDelegate) => false;
}

/// One NEVERDARK server as measured from this phone.
class _ServerProbe {
  final String code;
  final String name;
  final String city;
  /// (rung, host, port, connect ms or null when it could not connect)
  final List<(String, String, int, int?)> routes;

  const _ServerProbe({required this.code, required this.name, required this.city, required this.routes});

  /// Reachable: every route connects. Partial: some do. Unreachable: none.
  /// NotTested: no routes known (e.g. no active plan, so addresses are not shared).
  String get status {
    if (routes.isEmpty) return 'NotTested';
    final ok = routes.where((r) => r.$4 != null).length;
    if (ok == routes.length) return 'Reachable';
    if (ok > 0) return 'Partial';
    return 'Unreachable';
  }

  int? get bestMs {
    final ms = routes.map((r) => r.$4).whereType<int>().toList()..sort();
    return ms.isEmpty ? null : ms.first;
  }
}
