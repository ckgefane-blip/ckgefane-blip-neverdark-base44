package com.otsi.neverdark.neverdark_vpn

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.net.VpnService
import android.os.Build
import android.os.ParcelFileDescriptor
import android.util.Log
import org.json.JSONObject
import transportmanager.NexusLabSession
import transportmanager.SocketProtector
import transportmanager.Transportmanager
import java.net.HttpURLConnection
import java.net.URL
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledExecutorService
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit

/**
 * Foreground Android VpnService for NEVERDARK.
 * Bridges the Android TUN interface to the Go Xray-core + tun2socks engine,
 * enforces SocketProtector, detects captive portals, and handles Wi-Fi <-> Mobile handoffs.
 */
class NeverdarkVpnService : VpnService() {

    companion object {
        private const val TAG = "NeverdarkVpnService"

        /** 0.0.0.0/0 minus 10/8, 172.16/12, 192.168/16 and 224/3 (multicast/reserved). */
        private val PUBLIC_IPV4_ROUTES = listOf(
            "0.0.0.0" to 5, "8.0.0.0" to 7, "11.0.0.0" to 8, "12.0.0.0" to 6,
            "16.0.0.0" to 4, "32.0.0.0" to 3, "64.0.0.0" to 2, "128.0.0.0" to 3,
            "160.0.0.0" to 5, "168.0.0.0" to 6, "172.0.0.0" to 12, "172.32.0.0" to 11,
            "172.64.0.0" to 10, "172.128.0.0" to 9, "173.0.0.0" to 8, "174.0.0.0" to 7,
            "176.0.0.0" to 4, "192.0.0.0" to 9, "192.128.0.0" to 11, "192.160.0.0" to 13,
            "192.169.0.0" to 16, "192.170.0.0" to 15, "192.172.0.0" to 14, "192.176.0.0" to 12,
            "192.192.0.0" to 10, "193.0.0.0" to 8, "194.0.0.0" to 7, "196.0.0.0" to 6,
            "200.0.0.0" to 5, "208.0.0.0" to 4,
        )
        private const val CHANNEL_ID = "neverdark_vpn_channel"
        private const val NOTIFICATION_ID = 1001
        private const val TUN_MTU = 1380
        private const val WATCHDOG_INTERVAL_SEC = 20L
        private const val EGRESS_CHECK_URL = "https://api.otsi.cc/v1/egress"

        const val ACTION_CONNECT = "com.otsi.neverdark.ACTION_CONNECT"
        const val ACTION_DISCONNECT = "com.otsi.neverdark.ACTION_DISCONNECT"
        const val ACTION_UPDATE_GHOST_SPLIT = "com.otsi.neverdark.ACTION_UPDATE_GHOST_SPLIT"
        const val ACTION_PAUSE_PORTAL = "com.otsi.neverdark.ACTION_PAUSE_PORTAL"
        const val ACTION_RESUME_PORTAL = "com.otsi.neverdark.ACTION_RESUME_PORTAL"

        const val EXTRA_COUNTRY_CODE = "countryCode"
        const val EXTRA_GHOST_SPLIT = "ghostSplit"
        const val EXTRA_SERVER_CONFIG = "serverConfig"
        const val EXTRA_KILL_SWITCH = "killSwitch"
        const val EXTRA_SURVIVAL_MODE = "survivalMode"

        @Volatile var isRunning: Boolean = false
            private set
        @Volatile var currentCountryCode: String = "DE"
            private set
        @Volatile var ghostSplitEnabled: Boolean = true
            private set
        @Volatile var killSwitchEnabled: Boolean = false
            private set
        @Volatile var survivalMode: String = "reliability"
            private set
        @Volatile var activeServerConfig: String = ""
            private set
        @Volatile var activeTransportLabel: String = "Wi-Fi + Mobile"
            private set
        @Volatile var internetState: String = "ONLINE"
            private set
        @Volatile var captivePortalDetected: Boolean = false
            private set
        @Volatile var pausedForPortal: Boolean = false
            private set
        @Volatile var lastServiceError: String = ""
            private set
        @Volatile var verifiedEgressIp: String = ""
            private set
        @Volatile var verifiedEgressCountry: String = ""
            private set
        @Volatile var verifiedEgressCountryName: String = ""
            private set
        @Volatile var verifiedEgressCity: String = ""
            private set
        @Volatile var countryConfirmed: Boolean = false
            private set
        @Volatile var connectionPhase: String = "DISCONNECTED"
            private set
        /** True only while the NEXUS engine (flag-gated, default off) owns the tunnel. */
        @Volatile var nexusActive: Boolean = false
            private set
        private const val NEXUS_MTU = 1280

        private val diagnosticLogs = CopyOnWriteArrayList<String>()

        fun appendLog(event: String) {
            val ts = SimpleDateFormat("HH:mm:ss", Locale.US).format(Date())
            diagnosticLogs.add("[$ts] $event")
            Log.i(TAG, event)
            while (diagnosticLogs.size > 60) {
                diagnosticLogs.removeAt(0)
            }
        }

        fun getStatusMap(): Map<String, Any> {
            val snap = try {
                Transportmanager.status()
            } catch (_: Throwable) {
                null
            }
            val nexus = nexusActive
            val goState = if (nexus) connectionPhase else (snap?.state ?: if (isRunning) "CONNECTING" else "DISCONNECTED")
            val effectiveState = when {
                pausedForPortal -> "PORTAL_PAUSED"
                captivePortalDetected && !isRunning -> "CAPTIVE_PORTAL"
                lastServiceError.isNotEmpty() && !isRunning -> if (activeServerConfig.isBlank()) "CONFIG_REQUIRED" else "ERROR"
                isRunning && connectionPhase == "RECONNECTING" -> "RECONNECTING"
                isRunning && connectionPhase == "VERIFYING" -> "VERIFYING"
                else -> goState
            }
            return mapOf(
                "native" to true,
                "state" to effectiveState,
                "phase" to connectionPhase,
                "protected" to (if (nexus) connectionPhase == "CONNECTED" else (snap?.getProtected() ?: false)),
                "protocol" to (if (nexus) "NEXUS/HTTP3" else (snap?.protocol ?: "")),
                "rung" to (if (nexus) "NEXUS" else (snap?.rung ?: "R1")),
                "endpointLabel" to (if (nexus) "NEXUS lab gateway" else (snap?.endpointLabel ?: "")),
                "rxBytes" to (snap?.rxBytes ?: 0L),
                "txBytes" to (snap?.txBytes ?: 0L),
                "latencyMs" to (snap?.latencyMs ?: 0L),
                "errorCode" to (snap?.errorCode ?: ""),
                "egressIp" to verifiedEgressIp,
                "egressCountry" to verifiedEgressCountry,
                "egressCountryName" to verifiedEgressCountryName,
                "egressCity" to verifiedEgressCity,
                "countryConfirmed" to countryConfirmed,
                "lastError" to (snap?.lastError?.takeIf { it.isNotEmpty() } ?: lastServiceError),
                "internetState" to internetState,
                "captivePortal" to captivePortalDetected,
                "pausedForPortal" to pausedForPortal,
                "networkLabel" to activeTransportLabel,
                "killSwitch" to killSwitchEnabled,
                "survivalMode" to survivalMode,
                "logs" to diagnosticLogs.toList()
            )
        }

        private val GHOST_SPLIT_PACKAGES = listOf(
            "com.google.android.apps.maps",
            "ru.rostel",
            "ru.sberbankmobile",
            "com.idamob.tinkoff.android",
            "ru.vtb24.mobilebanking.android",
            "ru.alfabank.mobile.android",
            "com.avito.android",
            "ru.ozon.app.android",
            "com.wildberries.ru",
            "ru.yandex.yandexmaps",
            "ru.yandex.taxi",
            "ru.dublgis.dgismobile"
        )
    }

    private var vpnInterface: ParcelFileDescriptor? = null
    private var connectivityManager: ConnectivityManager? = null
    private var networkCallback: ConnectivityManager.NetworkCallback? = null
    private val worker = Executors.newSingleThreadExecutor()
    private val watchdogExec: ScheduledExecutorService = Executors.newSingleThreadScheduledExecutor()
    private var watchdogTask: ScheduledFuture<*>? = null
    @Volatile private var watchdogMisses: Int = 0
    private var nexusSession: NexusLabSession? = null

    override fun onCreate() {
        super.onCreate()
        System.setProperty("java.net.preferIPv4Stack", "true")
        createNotificationChannel()
        connectivityManager = getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
        registerNetworkCallback()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_DISCONNECT -> {
                pausedForPortal = false
                lastServiceError = ""
                appendLog("Disconnect requested by user")
                worker.execute {
                    stopTunnelLocked()
                    if (activeServerConfig.isNotBlank()) {
                        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
                            stopForeground(STOP_FOREGROUND_DETACH)
                        } else {
                            @Suppress("DEPRECATION")
                            stopForeground(false)
                        }
                        updateNotification("Disconnected")
                    } else {
                        stopSelf()
                    }
                }
                return START_NOT_STICKY
            }

            ACTION_PAUSE_PORTAL -> {
                pausedForPortal = true
                appendLog("Paused tunnel for Wi-Fi captive portal sign-in (30s auto-resume)")
                worker.execute {
                    stopTunnelLocked()
                    updateNotification("Paused for Wi-Fi sign-in")
                }
                watchdogExec.schedule({
                    if (pausedForPortal && activeServerConfig.isNotBlank()) {
                        pausedForPortal = false
                        appendLog("Captive portal 30s timeout — auto-resuming tunnel")
                        worker.execute { startTunnelInternal() }
                    }
                }, 30, TimeUnit.SECONDS)
            }

            ACTION_RESUME_PORTAL -> {
                if (pausedForPortal && activeServerConfig.isNotBlank()) {
                    pausedForPortal = false
                    appendLog("Resuming tunnel after Wi-Fi sign-in")
                    worker.execute {
                        startTunnelInternal()
                    }
                }
            }

            ACTION_UPDATE_GHOST_SPLIT -> {
                val enabled = intent.getBooleanExtra(EXTRA_GHOST_SPLIT, true)
                if (ghostSplitEnabled != enabled) {
                    ghostSplitEnabled = enabled
                    appendLog("Ghost Split ${if (enabled) "enabled" else "disabled"}")
                    if (isRunning && activeServerConfig.isNotBlank()) {
                        worker.execute { startTunnelInternal() }
                    }
                }
            }

            ACTION_CONNECT, null -> {
                val nextCountry = intent?.getStringExtra(EXTRA_COUNTRY_CODE) ?: currentCountryCode
                val nextGhost = intent?.getBooleanExtra(EXTRA_GHOST_SPLIT, ghostSplitEnabled) ?: true
                val nextKill = intent?.getBooleanExtra(EXTRA_KILL_SWITCH, killSwitchEnabled) ?: false
                val nextMode = intent?.getStringExtra(EXTRA_SURVIVAL_MODE) ?: survivalMode
                val cfg = intent?.getStringExtra(EXTRA_SERVER_CONFIG)?.trim()
                val sameConfig = cfg == null || cfg == activeServerConfig
                val alreadyHealthy = isRunning && sameConfig &&
                    nextGhost == ghostSplitEnabled &&
                    nextKill == killSwitchEnabled &&
                    (try { Transportmanager.status().getProtected() } catch (_: Throwable) { false })

                currentCountryCode = nextCountry
                ghostSplitEnabled = nextGhost
                killSwitchEnabled = nextKill
                survivalMode = nextMode
                if (cfg != null) {
                    activeServerConfig = cfg
                }
                pausedForPortal = false
                lastServiceError = ""

                if (alreadyHealthy) {
                    connectionPhase = "VERIFYING"
                    appendLog("Country locked to $currentCountryCode on active tunnel")
                    updateNotification("Verifying · $currentCountryCode...")
                    watchdogExec.execute { verifyEgressOnce() }
                } else {
                    startForegroundWithNotification("Preparing tunnel ($currentCountryCode)...")
                    worker.execute { startTunnelInternal() }
                }
            }
        }
        return START_STICKY
    }

    private fun startTunnelInternal() {
        stopTunnelLocked(keepConnecting = true)
        connectionPhase = "CONNECTING"
        verifiedEgressIp = ""
        verifiedEgressCountry = ""
        verifiedEgressCountryName = ""
        verifiedEgressCity = ""
        countryConfirmed = false
        watchdogMisses = 0

        // NEXUS is opt-in (flag defaults to OFF). If it is not ready or fails
        // verification we fall through to the production Xray-core path below.
        if (NexusEngine.loadReady(this) != null) {
            if (startNexusInternal()) return
            appendLog("NEXUS unavailable; using Xray-core path")
            connectionPhase = "CONNECTING"
        }

        if (activeServerConfig.isBlank()) {
            connectionPhase = "FAILED"
            lastServiceError = "No server config imported. Paste a vless://, trojan://, ss:// URI or Xray JSON."
            appendLog("Connect blocked: CONFIG_REQUIRED")
            updateNotification("Server config required")
            return
        }

        try {
            val builder = Builder()
                .setSession("NEVERDARK ($currentCountryCode)")
                .setMtu(TUN_MTU)
                .addAddress("10.8.0.2", 32)
                .addDnsServer("1.1.1.1")
                .addDnsServer("9.9.9.9")
            // Every public IPv4 address goes through the tunnel; home/LAN ranges
            // (10/8, 172.16/12, 192.168/16) and multicast stay on the local network,
            // so printers, casting and wireless ADB keep working while connected.
            for ((addr, prefix) in PUBLIC_IPV4_ROUTES) {
                builder.addRoute(addr, prefix)
            }

            if (killSwitchEnabled) {
                builder.setBlocking(true)
            }

            try {
                builder.addDisallowedApplication(packageName)
            } catch (_: PackageManager.NameNotFoundException) {
            }

            if (ghostSplitEnabled) {
                val bypassSet = GHOST_SPLIT_PACKAGES.toMutableSet()
                try {
                    @Suppress("DEPRECATION")
                    val installed = packageManager.getInstalledApplications(0)
                    for (appInfo in installed) {
                        val p = appInfo.packageName
                        if (p != packageName && (p.startsWith("ru.") || p.contains("sberbank") || p.contains("tinkoff") || p.contains("yandex") || p.contains("gosuslugi"))) {
                            bypassSet.add(p)
                        }
                    }
                } catch (_: Throwable) {
                }
                var bypassed = 0
                for (pkg in bypassSet) {
                    try {
                        builder.addDisallowedApplication(pkg)
                        bypassed++
                    } catch (_: PackageManager.NameNotFoundException) {
                    }
                }
                appendLog("Ghost Split bypassed $bypassed local/Russian apps")
            }

            val pfd = builder.establish()
            if (pfd == null) {
                isRunning = false
                lastServiceError = "VPN permission required by Android"
                appendLog("VpnService.Builder.establish() returned null")
                updateNotification("VPN permission required")
                return
            }

            // A failed NEXUS attempt leaves its (idle) TUN open so traffic stays blocked;
            // establish() above has now replaced it, so release the old descriptor.
            try {
                vpnInterface?.close()
            } catch (_: Exception) {
            }
            val tunFd = pfd.detachFd()
            vpnInterface = null
            isRunning = true

            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.LOLLIPOP_MR1) {
                connectivityManager?.activeNetwork?.let { activeNet ->
                    try {
                        setUnderlyingNetworks(arrayOf(activeNet))
                    } catch (_: Throwable) {
                    }
                }
            }

            val protector = SocketProtector { fd -> protect(fd) }
            appendLog("Hunting best route (fd=$tunFd, mtu=$TUN_MTU, mode=$survivalMode, killSwitch=$killSwitchEnabled)")
            Transportmanager.startTunnel(tunFd, TUN_MTU, activeServerConfig, protector)

            val snap = Transportmanager.status()
            if (snap.getProtected()) {
                lastServiceError = ""
                connectionPhase = "CONNECTED"
                appendLog("Route Hunter verified ${snap.endpointLabel} (${snap.protocol}, ${snap.latencyMs}ms)")
                updateNotification("Protected · $currentCountryCode · ${snap.endpointLabel}")
                startWatchdog()
                watchdogExec.execute { verifyEgressOnce() }
            } else {
                connectionPhase = "RECONNECTING"
                val backoffMs = Transportmanager.recommendedBackoffMs(1, survivalMode)
                lastServiceError = snap.lastError ?: "Route verification failed"
                appendLog("Route Hunter degraded (backoff ${backoffMs}ms): $lastServiceError")
                updateNotification("Recovering in $currentCountryCode...")
                startWatchdog()
            }
        } catch (t: Throwable) {
            isRunning = false
            connectionPhase = "FAILED"
            lastServiceError = t.localizedMessage ?: "Tunnel start failed"
            appendLog("Tunnel error: $lastServiceError")
            Log.e(TAG, "Failed to start tunnel", t)
            updateNotification("Tunnel error")
        }
    }

    @Volatile private var nexusExpectedEgress: String = ""

    /**
     * NEXUS engine start (flag-gated). Shows CONNECTED only after the egress IP seen
     * through the tunnel equals the gateway address; otherwise returns false and the
     * caller falls back to Xray-core. The TUN is deliberately left open (nothing reads
     * it) on failure so traffic is blackholed, not exposed, until the next engine's
     * establish() replaces it.
     */
    private fun startNexusInternal(): Boolean {
        val cfg = NexusEngine.loadReady(this) ?: return false
        try {
            val builder = Builder()
                .setSession("NEVERDARK NEXUS")
                .setMtu(NEXUS_MTU)
                .addAddress(cfg.assignedIp, 32)
                .addDnsServer("1.1.1.1")
                .addDnsServer("9.9.9.9")
            for ((addr, prefix) in PUBLIC_IPV4_ROUTES) {
                builder.addRoute(addr, prefix)
            }
            // The gateway is IPv4-only: capture IPv6 and drop it so it cannot leak.
            builder.addRoute("::", 0)
            if (killSwitchEnabled) builder.setBlocking(true)
            // The app itself is NOT excluded: the egress probe must traverse the tunnel.
            // The carrier socket is protect()ed in native code, so there is no loop.
            if (ghostSplitEnabled) {
                for (pkg in GHOST_SPLIT_PACKAGES) {
                    try {
                        builder.addDisallowedApplication(pkg)
                    } catch (_: PackageManager.NameNotFoundException) {
                    }
                }
            }
            val pfd = builder.establish()
            if (pfd == null) {
                appendLog("NEXUS: VpnService.Builder.establish() returned null")
                return false
            }
            vpnInterface = pfd
            isRunning = true
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.LOLLIPOP_MR1) {
                connectivityManager?.activeNetwork?.let { net ->
                    try {
                        setUnderlyingNetworks(arrayOf(net))
                    } catch (_: Throwable) {
                    }
                }
            }
            connectionPhase = "VERIFYING"
            updateNotification("Verifying route...")
            val protector = SocketProtector { fd -> protect(fd) }
            appendLog("NEXUS starting (addr=${cfg.assignedIp}, mtu=$NEXUS_MTU)")
            nexusSession = Transportmanager.startNexus(
                pfd.fd, cfg.gateway, cfg.gatewayCa, cfg.certPem, NexusEngine.signer(), protector
            )
            nexusActive = true
            nexusExpectedEgress = cfg.gatewayHost
            if (!probeNexusEgress(cfg.gatewayHost)) {
                appendLog("NEXUS egress verification failed")
                abortNexusKeepTun()
                return false
            }
            lastServiceError = ""
            connectionPhase = "CONNECTED"
            appendLog("NEXUS verified: egress ${cfg.gatewayHost}")
            updateNotification("Protected · NEXUS · ${cfg.gatewayHost}")
            startNexusWatchdog()
            return true
        } catch (t: Throwable) {
            appendLog("NEXUS start failed: ${t.localizedMessage ?: "error"}")
            abortNexusKeepTun()
            return false
        }
    }

    private fun abortNexusKeepTun() {
        nexusActive = false
        try {
            nexusSession?.stop()
        } catch (_: Throwable) {
        }
        nexusSession = null
    }

    /** One plain request through the tunnel; true only if the egress IP is the gateway's. */
    private fun probeNexusEgress(expectedIp: String): Boolean {
        for (attempt in 1..3) {
            try {
                val conn = (URL(EGRESS_CHECK_URL).openConnection() as HttpURLConnection).apply {
                    connectTimeout = 5000
                    readTimeout = 5000
                    useCaches = false
                    setRequestProperty("Connection", "close")
                }
                try {
                    if (conn.responseCode in 200..299) {
                        val o = JSONObject(conn.inputStream.bufferedReader().use { it.readText() })
                        val ip = o.optString("ip", "")
                        if (ip == expectedIp) {
                            verifiedEgressIp = ip
                            verifiedEgressCountry = o.optString("country", "").uppercase(Locale.US)
                            verifiedEgressCountryName = o.optString("countryName", "")
                            verifiedEgressCity = o.optString("city", "")
                            countryConfirmed = true
                            return true
                        }
                        appendLog("NEXUS egress mismatch: got $ip, expected $expectedIp")
                        return false
                    }
                } finally {
                    conn.disconnect()
                }
            } catch (t: Throwable) {
                appendLog("NEXUS egress probe $attempt/3 failed: ${t.localizedMessage ?: "timeout"}")
            }
            try {
                Thread.sleep(500)
            } catch (_: InterruptedException) {
                return false
            }
        }
        return false
    }

    private fun startNexusWatchdog() {
        stopWatchdog()
        watchdogMisses = 0
        watchdogTask = watchdogExec.scheduleAtFixedRate({
            if (!isRunning || !nexusActive || pausedForPortal || internetState != "ONLINE") return@scheduleAtFixedRate
            val sessionError = try {
                nexusSession?.lastError() ?: ""
            } catch (_: Throwable) {
                "session unavailable"
            }
            val healthy = sessionError.isEmpty() && probeNexusEgress(nexusExpectedEgress)
            if (healthy) {
                watchdogMisses = 0
                if (connectionPhase != "CONNECTED") connectionPhase = "CONNECTED"
                return@scheduleAtFixedRate
            }
            watchdogMisses++
            if (sessionError.isNotEmpty() || watchdogMisses >= 3) {
                connectionPhase = "RECONNECTING"
                appendLog("NEXUS watchdog: recovering (${sessionError.ifEmpty { "$watchdogMisses misses" }})")
                updateNotification("Recovering...")
                watchdogMisses = 0
                worker.execute { if (isRunning) startTunnelInternal() }
            }
        }, WATCHDOG_INTERVAL_SEC, WATCHDOG_INTERVAL_SEC, TimeUnit.SECONDS)
    }

    private fun stopTunnelLocked(keepConnecting: Boolean = false) {
        stopWatchdog()
        nexusActive = false
        try {
            nexusSession?.stop()
        } catch (_: Throwable) {
        }
        nexusSession = null
        isRunning = keepConnecting
        connectionPhase = if (keepConnecting) "CONNECTING" else "DISCONNECTED"
        verifiedEgressIp = ""
        verifiedEgressCountry = ""
        verifiedEgressCountryName = ""
        verifiedEgressCity = ""
        countryConfirmed = false
        try {
            Transportmanager.stopTunnel()
        } catch (_: Throwable) {
        }
        try {
            vpnInterface?.close()
        } catch (_: Exception) {
        }
        vpnInterface = null
    }

    private fun startWatchdog() {
        stopWatchdog()
        watchdogTask = watchdogExec.scheduleAtFixedRate({
            if (!isRunning || pausedForPortal || internetState != "ONLINE") return@scheduleAtFixedRate
            verifyEgressOnce()
        }, WATCHDOG_INTERVAL_SEC, WATCHDOG_INTERVAL_SEC, TimeUnit.SECONDS)
    }

    private fun stopWatchdog() {
        watchdogTask?.cancel(false)
        watchdogTask = null
    }

    /**
     * One egress request through the tunnel's SOCKS inbound, on a fresh connection.
     * A fresh connection each time ("Connection: close") keeps each probe independent.
     */
    private fun fetchEgressOnce(): Pair<Int, String> {
        val socksProxy = java.net.Proxy(
            java.net.Proxy.Type.SOCKS,
            java.net.InetSocketAddress("127.0.0.1", 10808)
        )
        // Measured 2026-12-03 through sg-01 from a Russian ISP: a new TLS handshake through
        // the tunnel takes 1-11 s. 6 s marked a slow-but-working tunnel as a miss.
        val conn = (URL(EGRESS_CHECK_URL).openConnection(socksProxy) as HttpURLConnection).apply {
            connectTimeout = 15000
            readTimeout = 15000
            requestMethod = "GET"
            useCaches = false
            setRequestProperty("Connection", "close")
        }
        try {
            val code = conn.responseCode
            val body = (if (code in 200..299) conn.inputStream else conn.errorStream)
                ?.bufferedReader()?.use { it.readText() } ?: ""
            return code to body
        } finally {
            conn.disconnect()
        }
    }

    private fun verifyEgressOnce() {
        if (nexusActive) return
        if (!isRunning || pausedForPortal) return
        try {
            // One retry on a new connection before this counts as a watchdog miss.
            val (code, body) = try {
                fetchEgressOnce()
            } catch (first: Throwable) {
                appendLog("Egress probe retry after: ${first.localizedMessage ?: "error"}")
                fetchEgressOnce()
            }
            if (code in 200..299) {
                val obj = JSONObject(body)
                val ip = obj.optString("ip", "")
                val cc = obj.optString("country", "").uppercase(Locale.US)
                verifiedEgressIp = ip
                verifiedEgressCountry = cc
                // Prefer the name the control plane has for the node; fall back to
                // the phone's own name for the country code.
                verifiedEgressCountryName = obj.optString("countryName", "").ifEmpty {
                    if (cc.length == 2) Locale("", cc).getDisplayCountry(Locale.ENGLISH) else ""
                }
                verifiedEgressCity = obj.optString("city", "")
                val expected = currentCountryCode.uppercase(Locale.US)
                countryConfirmed = expected == "AUTO" || (cc.isNotEmpty() && cc == expected)
                watchdogMisses = 0
                if (countryConfirmed || expected == "AUTO") {
                    connectionPhase = "CONNECTED"
                    val place = verifiedEgressCountryName.ifEmpty { cc }
                    val label = if (place.isNotEmpty()) "$place · $ip" else ip
                    updateNotification("Protected · $label · $activeTransportLabel")
                } else {
                    connectionPhase = if (Transportmanager.status().getProtected()) "CONNECTED" else "VERIFYING"
                    appendLog("Egress check: ip=$ip cc=$cc expected=$expected")
                }
                return
            }
        } catch (t: Throwable) {
            appendLog("Watchdog probe failed: ${t.localizedMessage ?: "timeout"}")
            markConnectedIfEngineProtected()
        }

        watchdogMisses++
        if (watchdogMisses >= 3 && isRunning && internetState == "ONLINE") {
            connectionPhase = "RECONNECTING"
            appendLog("Watchdog: $watchdogMisses misses — recovering inside $currentCountryCode")
            updateNotification("Recovering in $currentCountryCode...")
            worker.execute {
                if (!isRunning) return@execute
                try {
                    Transportmanager.markCurrentRouteBroken()
                } catch (_: Throwable) {
                }
                if (activeServerConfig.isNotBlank()) {
                    startTunnelInternal()
                }
            }
            watchdogMisses = 0
        }
    }

    /**
     * Leaves VERIFYING/RECONNECTING once the engine reports the tunnel protected.
     * Before this, only a successful egress check cleared those states, so a slow or
     * failed check left the screen on "Recovering..." while traffic was flowing.
     */
    private fun markConnectedIfEngineProtected() {
        if (!isRunning) return
        if (connectionPhase != "VERIFYING" && connectionPhase != "RECONNECTING") return
        val protectedNow = try {
            Transportmanager.status().getProtected()
        } catch (_: Throwable) {
            false
        }
        if (protectedNow) {
            connectionPhase = "CONNECTED"
            val place = verifiedEgressCountryName.ifEmpty { verifiedEgressCountry }
            updateNotification(if (place.isNotEmpty()) "Protected · $place" else "Protected")
        }
    }

    private fun registerNetworkCallback() {
        val cm = connectivityManager ?: return
        if (networkCallback != null) return

        val request = NetworkRequest.Builder()
            .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
            .build()

        val callback = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                updateNetworkState(cm, network)
                appendLog("Network available: $activeTransportLabel ($internetState)")
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.LOLLIPOP_MR1) {
                    try {
                        setUnderlyingNetworks(arrayOf(network))
                    } catch (_: Throwable) {
                    }
                }
                if (isRunning) {
                    connectionPhase = "RECONNECTING"
                    worker.execute {
                        val state = Transportmanager.notifyNetworkChange()
                        appendLog("Handoff probe -> $state")
                        if (state != "CONNECTED" && state != "PROTECTED" && activeServerConfig.isNotBlank()) {
                            startTunnelInternal()
                        } else {
                            markConnectedIfEngineProtected()
                            verifyEgressOnce()
                        }
                    }
                } else if (pausedForPortal && !captivePortalDetected && internetState == "ONLINE") {
                    pausedForPortal = false
                    appendLog("Captive portal cleared; auto-resuming tunnel")
                    worker.execute { startTunnelInternal() }
                }
            }

            override fun onCapabilitiesChanged(network: Network, caps: NetworkCapabilities) {
                val prevPortal = captivePortalDetected
                updateNetworkState(cm, network, caps)
                if (captivePortalDetected && !prevPortal) {
                    appendLog("Captive portal detected on $activeTransportLabel")
                    updateNotification("Wi-Fi sign-in required")
                } else if (!captivePortalDetected && prevPortal && pausedForPortal && internetState == "ONLINE") {
                    pausedForPortal = false
                    appendLog("Wi-Fi validated; auto-resuming tunnel")
                    worker.execute { startTunnelInternal() }
                }
            }

            override fun onLost(network: Network) {
                activeTransportLabel = "Offline"
                internetState = "NO_INTERNET"
                appendLog("Underlying network lost")
                if (isRunning) {
                    updateNotification("No internet · Waiting for coverage")
                }
            }
        }

        try {
            cm.registerNetworkCallback(request, callback)
            networkCallback = callback
        } catch (e: Exception) {
            Log.w(TAG, "Unable to register NetworkCallback", e)
        }
    }

    private fun updateNetworkState(
        cm: ConnectivityManager,
        network: Network,
        providedCaps: NetworkCapabilities? = null
    ) {
        val caps = providedCaps ?: cm.getNetworkCapabilities(network) ?: return
        activeTransportLabel = when {
            caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "Wi-Fi"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "Mobile"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> "Ethernet"
            else -> "Online"
        }
        captivePortalDetected = caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_CAPTIVE_PORTAL)
        val validated = caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)
        internetState = when {
            captivePortalDetected -> "CAPTIVE_PORTAL"
            validated -> "ONLINE"
            else -> "NO_INTERNET"
        }
    }

    override fun onRevoke() {
        appendLog("VPN permission revoked by system")
        worker.execute {
            stopTunnelLocked()
            stopSelf()
        }
        super.onRevoke()
    }

    override fun onDestroy() {
        try {
            networkCallback?.let { connectivityManager?.unregisterNetworkCallback(it) }
        } catch (_: Exception) {
        }
        networkCallback = null
        worker.execute { stopTunnelLocked() }
        worker.shutdown()
        watchdogExec.shutdownNow()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
            stopForeground(STOP_FOREGROUND_REMOVE)
        } else {
            @Suppress("DEPRECATION")
            stopForeground(true)
        }
        super.onDestroy()
    }

    private fun createNotificationChannel() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val channel = NotificationChannel(
                CHANNEL_ID,
                "NEVERDARK Tunnel",
                NotificationManager.IMPORTANCE_LOW
            ).apply {
                description = "Persistent status for NEVERDARK VPN tunnel"
                setShowBadge(false)
            }
            val nm = getSystemService(NotificationManager::class.java)
            nm?.createNotificationChannel(channel)
        }
    }

    private fun buildNotification(statusText: String): Notification {
        val launchIntent = Intent(this, MainActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        val pendingIntent = PendingIntent.getActivity(
            this,
            0,
            launchIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )

        val builder = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            Notification.Builder(this, CHANNEL_ID)
        } else {
            @Suppress("DEPRECATION")
            Notification.Builder(this)
        }

        builder
            .setContentTitle("NEVERDARK")
            .setContentText(statusText)
            .setSmallIcon(android.R.drawable.ic_lock_lock)
            .setContentIntent(pendingIntent)
            .setOngoing(isRunning)

        if (pausedForPortal) {
            val resumeIntent = Intent(this, NeverdarkVpnService::class.java).apply {
                action = ACTION_RESUME_PORTAL
            }
            val resumePi = PendingIntent.getService(
                this,
                1,
                resumeIntent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            )
            builder.addAction(
                android.R.drawable.ic_media_play,
                "Resume VPN",
                resumePi
            )
        } else if (isRunning) {
            val discIntent = Intent(this, NeverdarkVpnService::class.java).apply {
                action = ACTION_DISCONNECT
            }
            val discPi = PendingIntent.getService(
                this,
                2,
                discIntent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            )
            builder.addAction(
                android.R.drawable.ic_menu_close_clear_cancel,
                "Disconnect",
                discPi
            )
        } else if (activeServerConfig.isNotBlank()) {
            val connIntent = Intent(this, NeverdarkVpnService::class.java).apply {
                action = ACTION_CONNECT
            }
            val connPi = PendingIntent.getService(
                this,
                3,
                connIntent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            )
            builder.addAction(
                android.R.drawable.ic_media_play,
                "Connect",
                connPi
            )
        }

        return builder.build()
    }

    private fun startForegroundWithNotification(statusText: String) {
        val notification = buildNotification(statusText)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            startForeground(
                NOTIFICATION_ID,
                notification,
                ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE
            )
        } else {
            startForeground(NOTIFICATION_ID, notification)
        }
    }

    private fun updateNotification(statusText: String) {
        val nm = getSystemService(NotificationManager::class.java)
        nm?.notify(NOTIFICATION_ID, buildNotification(statusText))
    }
}
