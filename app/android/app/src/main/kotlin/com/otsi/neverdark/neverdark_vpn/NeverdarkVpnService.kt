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
        private const val TUN_MTU = 1400
        private const val WATCHDOG_INTERVAL_SEC = 15L
        private const val HANDOFF_DEBOUNCE_MS = 300L
        private const val EGRESS_CHECK_URL = "https://api.otsi.cc/v1/egress"

        const val ACTION_CONNECT = "com.otsi.neverdark.ACTION_CONNECT"
        const val ACTION_DISCONNECT = "com.otsi.neverdark.ACTION_DISCONNECT"
        const val ACTION_UPDATE_GHOST_SPLIT = "com.otsi.neverdark.ACTION_UPDATE_GHOST_SPLIT"
        const val ACTION_PAUSE_PORTAL = "com.otsi.neverdark.ACTION_PAUSE_PORTAL"
        const val ACTION_RESUME_PORTAL = "com.otsi.neverdark.ACTION_RESUME_PORTAL"
        const val ACTION_LAB_ENABLE_NEXUS = "com.otsi.neverdark.ACTION_LAB_ENABLE_NEXUS"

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
        @Volatile var nexusCarrierLabel: String = "NEXUS/H3"
            private set
        private const val NEXUS_MTU = 1160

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
                "engine" to (if (nexus) "NEXUS" else "Xray"),
                "protocol" to (if (nexus) nexusCarrierLabel else (snap?.protocol ?: "")),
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
    private var handoffTask: ScheduledFuture<*>? = null
    @Volatile private var lastPhysicalNetHandle: Long = -1L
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
                if (pausedForPortal && (activeServerConfig.isNotBlank())) {
                    pausedForPortal = false
                    appendLog("Resuming tunnel after Wi-Fi sign-in")
                    startForegroundWithNotification("Resuming tunnel...")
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

            ACTION_LAB_ENABLE_NEXUS -> {
                intent.getStringExtra("carrierMode")?.let { mode ->
                    NexusEngine.setCarrierMode(this, mode)
                    appendLog("NEXUS carrierMode=$mode")
                    if (!intent.hasExtra("enabled")) return START_NOT_STICKY
                }
                val enable = intent.getBooleanExtra("enabled", false)
                if (!enable) {
                    NexusEngine.setEnabled(this, false)
                    appendLog("NEXUS lab flag disabled")
                    return START_NOT_STICKY
                }
                val gw = intent.getStringExtra("gateway") ?: ""
                val gwCaB64 = intent.getStringExtra("gatewayCaB64") ?: ""
                val certB64 = intent.getStringExtra("certB64") ?: ""
                val ip = intent.getStringExtra("assignedIp") ?: ""
                val eps = intent.getStringExtra("endpoints")
                if (gw.isNotBlank() && gwCaB64.isNotBlank() && certB64.isNotBlank() && ip.isNotBlank()) {
                    val ca = String(android.util.Base64.decode(gwCaB64, android.util.Base64.DEFAULT))
                    val cert = String(android.util.Base64.decode(certB64, android.util.Base64.DEFAULT))
                    NexusEngine.storeLabProvisioned(this, gw, ca, cert, ip)
                    if (!eps.isNullOrBlank()) NexusEngine.updateEndpoints(this, gw, ca, eps)
                    appendLog("NEXUS lab provisioned for $gw ($ip)")
                } else if (gw.isNotBlank() || !eps.isNullOrBlank() || gwCaB64.isNotBlank()) {
                    val ca = if (gwCaB64.isNotBlank()) String(android.util.Base64.decode(gwCaB64, android.util.Base64.DEFAULT)) else null
                    NexusEngine.updateEndpoints(this, gw, ca, eps)
                    NexusEngine.setEnabled(this, true)
                    appendLog("NEXUS endpoints updated: ${eps ?: gw}")
                } else {
                    val csr = Transportmanager.nexusCreateCSR(NexusEngine.signer(), "nexus-lab-phone")
                    val csrB64 = android.util.Base64.encodeToString(csr, android.util.Base64.NO_WRAP)
                    appendLog("LAB_CSR_B64=$csrB64")
                }
                return START_NOT_STICKY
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

        if (activeServerConfig.isBlank()) {
            stopTunnelLocked()
            connectionPhase = "FAILED"
            lastServiceError = "No server config imported. Paste a vless://, trojan://, ss:// URI or Xray JSON."
            appendLog("Connect blocked: CONFIG_REQUIRED")
            updateNotification("Server config required")
            return
        }

        var pfd: ParcelFileDescriptor? = null
        try {
            pfd = buildUnifiedTun()
            if (pfd == null) {
                stopTunnelLocked()
                connectionPhase = "FAILED"
                lastServiceError = "VPN permission required by Android"
                appendLog("VpnService.Builder.establish() returned null")
                updateNotification("VPN permission required")
                return
            }

            val tunFd = pfd.detachFd()
            pfd = null
            vpnInterface = null
            isRunning = true

            val protector = SocketProtector { fd ->
                val ok = protect(fd)
                Log.i(TAG, "protect(fd=$fd) -> $ok")
                ok
            }
            appendLog("Hunting best route (fd=$tunFd, mtu=$TUN_MTU, mode=$survivalMode, killSwitch=$killSwitchEnabled)")
            Transportmanager.startTunnel(tunFd, TUN_MTU, activeServerConfig, protector)

            val snap = Transportmanager.status()
            if (snap.getProtected()) {
                lastServiceError = ""
                connectionPhase = "CONNECTED"
                appendLog("Route Hunter verified ${snap.endpointLabel} (${snap.protocol}, ${snap.latencyMs}ms)")
                updateNotification("Protected · Xray · $currentCountryCode · ${snap.endpointLabel}")
                startWatchdog()
                watchdogExec.execute { verifyEgressOnce() }
            } else {
                stopWatchdog()
                lastServiceError = snap.lastError ?: "Route verification failed"
                appendLog("Route Hunter failed: $lastServiceError")
                if (killSwitchEnabled) {
                    connectionPhase = "RECOVERING"
                    updateNotification("Recovering in $currentCountryCode...")
                } else {
                    stopTunnelLocked()
                    connectionPhase = "FAILED"
                    updateNotification("Connection failed")
                }
            }
        } catch (t: Throwable) {
            stopWatchdog()
            try {
                pfd?.close()
            } catch (_: Exception) {
            }
            lastServiceError = t.localizedMessage ?: "Tunnel start failed"
            appendLog("Tunnel error: $lastServiceError")
            Log.e(TAG, "Failed to start tunnel", t)
            if (killSwitchEnabled) {
                connectionPhase = "RECOVERING"
                updateNotification("Recovering in $currentCountryCode...")
            } else {
                stopTunnelLocked()
                connectionPhase = "FAILED"
                updateNotification("Tunnel error")
            }
        }
    }

    @Volatile private var nexusExpectedEgress: String = ""
    @Volatile private var nexusLastGwStats: String = "gwSession=none gwRxPkts=0 gwTxPkts=0 gwRxBytes=0 gwTxBytes=0"

    /**
     * NEXUS engine start (flag-gated). Shows CONNECTED only after the in-tunnel
     * liveness + egress check passes within the 3 s gate; otherwise closes the
     * carrier, logs one structured attempt line, rotates to the next endpoint if
     * configured, or falls back to Xray-core.
     */
    private fun startNexusInternal(): Boolean {
        val cfg = NexusEngine.loadReady(this) ?: return false
        val endpoints = getSharedPreferences("neverdark_nexus", MODE_PRIVATE)
            .getString("endpoints", null)
            ?.split(",")
            ?.map { it.trim() }
            ?.filter { it.isNotEmpty() }
            ?.takeIf { it.isNotEmpty() }
            ?: listOf(cfg.gateway)

        for (ep in endpoints) {
            val epHost = ep.substringBeforeLast(':')
            try {
                val cm = connectivityManager
                @Suppress("DEPRECATION")
                val physicalNet = cm?.allNetworks?.firstOrNull { net ->
                    val caps = cm.getNetworkCapabilities(net)
                    caps != null &&
                        caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET) &&
                        !caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)
                }
                connectionPhase = "VERIFYING"
                updateNotification("Verifying route (NEXUS)...")
                val protector = SocketProtector { fd ->
                    val ok = protect(fd)
                    if (ok && physicalNet != null && Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
                        try {
                            val dup = android.os.ParcelFileDescriptor.fromFd(fd)
                            physicalNet.bindSocket(dup.fileDescriptor)
                            dup.close()
                        } catch (_: Throwable) {
                        }
                    }
                    ok
                }
                val mode = NexusEngine.carrierMode(this)
                appendLog("NEXUS dialing (addr=${cfg.assignedIp}, mtu=$NEXUS_MTU, mode=$mode, endpoint=$ep, net=$physicalNet)")
                val dialed = Transportmanager.dialNexusSession(
                    ep, cfg.gatewayCa, cfg.certPem, NexusEngine.signer(), protector, mode
                )
                nexusSession = dialed

                val builder = Builder()
                    .setSession("NEVERDARK NEXUS")
                    .setMtu(NEXUS_MTU)
                    .addAddress(cfg.assignedIp, 32)
                    .addDnsServer("1.1.1.1")
                    .addDnsServer("9.9.9.9")
                for ((addr, prefix) in PUBLIC_IPV4_ROUTES) {
                    builder.addRoute(addr, prefix)
                }
                if (killSwitchEnabled) builder.setBlocking(true)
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
                    appendLog("NEXUS attempt: carrier=none endpoint=$ep ok=false firstReturnMs=-1 reason=tun_establish_null")
                    abortNexusKeepTun()
                    return false
                }
                vpnInterface = pfd
                isRunning = true
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.LOLLIPOP_MR1 && physicalNet != null) {
                    try {
                        setUnderlyingNetworks(arrayOf(physicalNet))
                    } catch (_: Throwable) {
                    }
                }
                dialed.attachTUN(pfd.fd)
                val carrier = try { nexusSession?.carrier() ?: "h3" } catch (_: Throwable) { "h3" }
                nexusCarrierLabel = "NEXUS/${carrier.uppercase(Locale.US)}"
                nexusActive = true
                nexusExpectedEgress = epHost
                nexusLastGwStats = "gwSession=none gwRxPkts=0 gwTxPkts=0 gwRxBytes=0 gwTxBytes=0"
                var ok = probeNexusEgress(epHost)
                if (ok) {
                    // Confirm tunnel does not stall right after Android activates tun0 (+1.5s).
                    Thread.sleep(1500)
                    ok = probeNexusEgress(epHost)
                }
                val st = try { nexusSession?.stats() ?: "" } catch (_: Throwable) { "" }
                val le = try { nexusSession?.lastError() ?: "" } catch (_: Throwable) { "" }
                if (!ok) {
                    val reason = le.ifEmpty { "liveness_or_egress_timeout_3s" }
                    appendLog("NEXUS attempt: carrier=$carrier endpoint=$ep ok=false $st $nexusLastGwStats reason=$reason")
                    abortNexusKeepTun()
                    continue
                }
                appendLog("NEXUS attempt: carrier=$carrier endpoint=$ep ok=true $st $nexusLastGwStats reason=ok")
                lastServiceError = ""
                connectionPhase = "CONNECTED"
                updateNotification("Protected · NEXUS ($carrier) · $epHost")
                startNexusWatchdog()
                return true
            } catch (t: Throwable) {
                appendLog("NEXUS attempt: carrier=err endpoint=$ep ok=false reason=${t.localizedMessage ?: "error"}")
                abortNexusKeepTun()
            }
        }
        return false
    }

    private fun abortNexusKeepTun() {
        nexusActive = false
        try {
            nexusSession?.stop()
        } catch (_: Throwable) {
        }
        nexusSession = null
    }

    /**
     * In-tunnel liveness + egress gate (3 s total budget). Queries the gateway's
     * own in-tunnel endpoint (http://198.51.100.1/egress) bound directly to the
     * TRANSPORT_VPN Network, proving end-to-end carrier + TUN + gateway round-trip
     * and fetching gateway session counters without any third-party dependency.
     */
    private fun probeNexusEgress(expectedIp: String): Boolean {
        val cm = connectivityManager
        // Wait briefly for Android to finish plumbing 198.51.100.2 onto the VPN network
        // so the first probe doesn't source from 192.168.1.x and burn the budget.
        val readyDeadline = System.currentTimeMillis() + 1_500L
        var vpnNet: android.net.Network? = null
        while (System.currentTimeMillis() < readyDeadline) {
            @Suppress("DEPRECATION")
            val cand = cm?.allNetworks?.firstOrNull { net ->
                cm.getNetworkCapabilities(net)?.hasTransport(NetworkCapabilities.TRANSPORT_VPN) == true &&
                    cm.getLinkProperties(net)?.linkAddresses?.any { it.address?.hostAddress?.startsWith("198.51.100.") == true } == true
            }
            if (cand != null) {
                vpnNet = cand
                break
            }
            try { Thread.sleep(100) } catch (_: InterruptedException) { return false }
        }
        val deadline = System.currentTimeMillis() + 6_000L
        var attempt = 0
        while (System.currentTimeMillis() < deadline) {
            attempt++
            try {
                @Suppress("DEPRECATION")
                val net = vpnNet ?: cm?.allNetworks?.firstOrNull { n ->
                    cm.getNetworkCapabilities(n)?.hasTransport(NetworkCapabilities.TRANSPORT_VPN) == true
                }
                if (net == null) {
                    Thread.sleep(250)
                    continue
                }
                val rawSock = net.socketFactory.createSocket()
                try {
                    val remaining = (deadline - System.currentTimeMillis()).coerceIn(500L, 4_000L).toInt()
                    rawSock.soTimeout = remaining
                    rawSock.connect(java.net.InetSocketAddress("198.51.100.1", 80), remaining)
                    rawSock.outputStream.write("GET /egress HTTP/1.1\r\nHost: 198.51.100.1\r\nConnection: close\r\n\r\n".toByteArray())
                    rawSock.outputStream.flush()
                    val respText = rawSock.inputStream.bufferedReader().use { it.readText() }
                    val jsonBody = respText.substringAfter("\r\n\r\n", "")
                    val o = JSONObject(jsonBody)
                    val ip = o.optString("ip", "")
                    val sid = o.optString("session_id", "none")
                    val rxPkts = o.optLong("rx_packets", 0)
                    val txPkts = o.optLong("tx_packets", 0)
                    val rxBytes = o.optLong("rx_bytes", 0)
                    val txBytes = o.optLong("tx_bytes", 0)
                    nexusLastGwStats = "gwSession=$sid gwRxPkts=$rxPkts gwTxPkts=$txPkts gwRxBytes=$rxBytes gwTxBytes=$txBytes"
                    if (ip == expectedIp) {
                        verifiedEgressIp = ip
                        countryConfirmed = true
                        return true
                    }
                    appendLog("NEXUS egress mismatch on $net: got $ip, expected $expectedIp")
                    return false
                } finally {
                    try { rawSock.close() } catch (_: Throwable) {}
                }
            } catch (t: Throwable) {
                appendLog("NEXUS liveness probe $attempt failed: ${t.localizedMessage ?: t.javaClass.simpleName}")
            }
            try {
                Thread.sleep(300)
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

    private fun findPhysicalNetwork(cm: ConnectivityManager?): Network? {
        if (cm == null) return null
        val candidates = cm.allNetworks
        var fallback: Network? = null
        for (net in candidates) {
            val caps = cm.getNetworkCapabilities(net) ?: continue
            if (!caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)) continue
            if (!caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)) continue
            if (caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)) {
                return net
            }
            if (fallback == null) fallback = net
        }
        return fallback
    }

    private fun buildUnifiedTun(): ParcelFileDescriptor? {
        val builder = Builder()
            .setSession("NEVERDARK ($currentCountryCode)")
            .setMtu(TUN_MTU)
            .addAddress("10.8.0.2", 32)
            .addDnsServer("1.1.1.1")
            .addDnsServer("9.9.9.9")
        // Every public IPv4 address goes through the tunnel; home/LAN ranges
        // (10/8, 172.16/12, 192.168/16) and multicast stay on the local network.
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
        return builder.establish()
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
            connectTimeout = 5000
            readTimeout = 5000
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

    private fun probeSocksLivenessFallback(): Boolean {
        val socksProxy = java.net.Proxy(
            java.net.Proxy.Type.SOCKS,
            java.net.InetSocketAddress("127.0.0.1", 10808)
        )
        return try {
            val conn = (URL("https://www.gstatic.com/generate_204").openConnection(socksProxy) as HttpURLConnection).apply {
                connectTimeout = 5000
                readTimeout = 5000
                requestMethod = "GET"
                useCaches = false
                setRequestProperty("Connection", "close")
            }
            try {
                conn.responseCode in 200..299
            } finally {
                conn.disconnect()
            }
        } catch (_: Throwable) {
            false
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
            val engineProtected = try {
                Transportmanager.status().getProtected()
            } catch (_: Throwable) {
                false
            }
            // Only treat lightweight 204 as alive when the engine is ALREADY
            // Go-verified CONNECTED/protected; never mask a failed/degraded tunnel.
            if (engineProtected && connectionPhase == "CONNECTED" && probeSocksLivenessFallback()) {
                watchdogMisses = 0
                return
            }
        }

        watchdogMisses++
        if (watchdogMisses >= 2 && isRunning && internetState == "ONLINE") {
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
                val netHandle = network.networkHandle
                val changed = lastPhysicalNetHandle != -1L && lastPhysicalNetHandle != netHandle
                lastPhysicalNetHandle = netHandle
                appendLog("Network available: $activeTransportLabel ($internetState, handle=$netHandle)")
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.LOLLIPOP_MR1) {
                    try {
                        setUnderlyingNetworks(arrayOf(network))
                    } catch (_: Throwable) {
                    }
                }
                if (isRunning) {
                    if (!changed && connectionPhase == "CONNECTED") return
                    connectionPhase = "RECONNECTING"
                    handoffTask?.cancel(false)
                    handoffTask = watchdogExec.schedule({
                        worker.execute {
                            if (!isRunning) return@execute
                            val state = Transportmanager.notifyNetworkChange()
                            appendLog("Handoff probe -> $state")
                            if (state != "CONNECTED" && state != "PROTECTED" && activeServerConfig.isNotBlank()) {
                                startTunnelInternal()
                            } else {
                                markConnectedIfEngineProtected()
                                verifyEgressOnce()
                            }
                        }
                    }, HANDOFF_DEBOUNCE_MS, TimeUnit.MILLISECONDS)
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

    private fun notificationLocationLabel(): String {
        if (verifiedEgressCity.isNotEmpty() && verifiedEgressCountryName.isNotEmpty()) {
            return "$verifiedEgressCity, $verifiedEgressCountryName"
        }
        if (verifiedEgressCountryName.isNotEmpty()) {
            return verifiedEgressCountryName
        }
        if (nexusActive) {
            return "London, United Kingdom (Lab)"
        }
        return when (currentCountryCode.uppercase(Locale.US)) {
            "SG" -> "Singapore"
            "GB", "UK" -> "London, United Kingdom"
            "DE" -> "Germany"
            "NL" -> "Netherlands"
            "US" -> "United States"
            "AUTO" -> "Fastest"
            else -> {
                val cc = currentCountryCode.uppercase(Locale.US)
                if (cc.length == 2) Locale("", cc).getDisplayCountry(Locale.ENGLISH).ifEmpty { cc } else cc
            }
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
            .setContentTitle(statusText)
            .setContentText("Current location: ${notificationLocationLabel()}")
            .setSmallIcon(android.R.drawable.ic_lock_lock)
            .setContentIntent(pendingIntent)
            .setOnlyAlertOnce(true)
            .setOngoing(isRunning)

        if (pausedForPortal) {
            val resumeIntent = Intent(this, NeverdarkVpnService::class.java).apply {
                action = ACTION_RESUME_PORTAL
            }
            val resumePi = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                PendingIntent.getForegroundService(
                    this,
                    1,
                    resumeIntent,
                    PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
                )
            } else {
                PendingIntent.getService(
                    this,
                    1,
                    resumeIntent,
                    PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
                )
            }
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
            val connPi = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                PendingIntent.getForegroundService(
                    this,
                    3,
                    connIntent,
                    PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
                )
            } else {
                PendingIntent.getService(
                    this,
                    3,
                    connIntent,
                    PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
                )
            }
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
