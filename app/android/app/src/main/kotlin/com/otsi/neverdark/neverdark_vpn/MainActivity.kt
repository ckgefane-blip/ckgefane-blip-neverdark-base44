package com.otsi.neverdark.neverdark_vpn

import android.Manifest
import android.app.Activity
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageInstaller
import android.content.pm.PackageManager
import android.net.Uri
import android.net.VpnService
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import androidx.core.app.ActivityCompat
import androidx.core.content.ContextCompat
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel
import transportmanager.Transportmanager
import java.io.File
import java.io.FileInputStream
import java.io.FileOutputStream
import java.net.HttpURLConnection
import java.net.URL
import kotlin.concurrent.thread

class MainActivity : FlutterActivity() {

    companion object {
        private const val CHANNEL = "com.otsi.neverdark/vpn"
        private const val VPN_PREPARE_REQUEST = 4041
        private const val UPDATE_INSTALL_PERMISSION_REQUEST = 4043
    }

    private var pendingPrepareResult: MethodChannel.Result? = null

    @Volatile private var updateState: String = "idle"
    @Volatile private var updatePercent: Int = 0
    @Volatile private var updateDownloadedBytes: Long = 0L
    @Volatile private var updateTotalBytes: Long = 0L
    @Volatile private var updateError: String = ""
    private var pendingInstallPermissionResult: MethodChannel.Result? = null
    private var installReceiverRegistered = false

    private val installResultReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)
            when (status) {
                PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                    @Suppress("DEPRECATION")
                    val confirmIntent = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                        intent.getParcelableExtra(Intent.EXTRA_INTENT, Intent::class.java)
                    } else {
                        intent.getParcelableExtra(Intent.EXTRA_INTENT)
                    }
                    if (confirmIntent != null) {
                        confirmIntent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                        startActivity(confirmIntent)
                    }
                }
                PackageInstaller.STATUS_SUCCESS -> {
                    updateState = "idle"
                }
                else -> {
                    UpdateCheckReceiver.clearPendingInAppUpdate(context)
                    val msg = intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE) ?: "Install failed ($status)"
                    if (status == PackageInstaller.STATUS_FAILURE_ABORTED) {
                        updateState = "cancelled"
                        updateError = ""
                    } else {
                        updateState = "error"
                        updateError = msg
                    }
                }
            }
        }
    }

    private fun ensureInstallReceiver() {
        if (installReceiverRegistered) return
        val filter = IntentFilter("com.otsi.neverdark.INSTALL_STATUS")
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            registerReceiver(installResultReceiver, filter, Context.RECEIVER_NOT_EXPORTED)
        } else {
            @Suppress("DEPRECATION")
            registerReceiver(installResultReceiver, filter)
        }
        installReceiverRegistered = true
    }

    private fun canInstallUpdates(): Boolean =
        Build.VERSION.SDK_INT < Build.VERSION_CODES.O || packageManager.canRequestPackageInstalls()

    private fun launchApkInstaller(apkFile: File) {
        if (!canInstallUpdates()) {
            updateState = "permission_required"
            return
        }
        @Suppress("DEPRECATION")
        val archive = packageManager.getPackageArchiveInfo(apkFile.path, 0)
            ?: error("The downloaded file is not a valid Android update.")
        check(archive.packageName == packageName) {
            "This update is for a different app."
        }
        @Suppress("DEPRECATION")
        val targetBuild = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            archive.longVersionCode.toInt()
        } else {
            archive.versionCode
        }
        val targetVer = archive.versionName.orEmpty()
        if (NeverdarkVpnService.isRunning) {
            try {
                startService(Intent(this, NeverdarkVpnService::class.java).apply {
                    action = NeverdarkVpnService.ACTION_DISCONNECT
                })
            } catch (_: Throwable) {
            }
        }
        ensureInstallReceiver()
        updateState = "installing"
        thread {
            var session: PackageInstaller.Session? = null
            try {
                val installer = packageManager.packageInstaller
                val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL).apply {
                    setSize(apkFile.length())
                }
                val sessionId = installer.createSession(params)
                session = installer.openSession(sessionId)
                session.openWrite("base.apk", 0, apkFile.length()).use { out ->
                    FileInputStream(apkFile).use { inp ->
                        inp.copyTo(out, 64 * 1024)
                    }
                    session.fsync(out)
                }
                val cbIntent = Intent("com.otsi.neverdark.INSTALL_STATUS").setPackage(packageName)
                val flags = PendingIntent.FLAG_UPDATE_CURRENT or
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) PendingIntent.FLAG_MUTABLE else 0
                val pi = PendingIntent.getBroadcast(this, sessionId, cbIntent, flags)
                UpdateCheckReceiver.recordPendingInAppUpdate(this, targetVer, targetBuild)
                session.commit(pi.intentSender)
            } catch (t: Throwable) {
                UpdateCheckReceiver.clearPendingInAppUpdate(this)
                session?.abandon()
                updateState = "error"
                updateError = t.localizedMessage ?: "Failed to stage APK"
            } finally {
                try { session?.close() } catch (_: Throwable) {}
            }
        }
    }

    private fun startInAppApkDownload(url: String, version: String, build: Int) {
        if (updateState == "downloading") return
        updateState = "downloading"
        updatePercent = 0
        updateDownloadedBytes = 0L
        updateTotalBytes = 0L
        updateError = ""
        thread {
            var conn: HttpURLConnection? = null
            try {
                val updatesDir = File(cacheDir, "updates").apply { mkdirs() }
                val safeVer = version.replace(Regex("[^0-9A-Za-z._-]"), "")
                val outFile = File(updatesDir, "neverdark-vpn-v${safeVer}+${build}.apk")
                val tmpFile = File(updatesDir, "neverdark-vpn-v${safeVer}+${build}.apk.tmp")

                val primaryAbi = Build.SUPPORTED_ABIS.firstOrNull() ?: ""
                val candidates = if (url.contains("neverdark-vpn-release.apk") &&
                    (primaryAbi == "arm64-v8a" || primaryAbi == "armeabi-v7a")
                ) {
                    listOf(url.replace("neverdark-vpn-release.apk", "neverdark-vpn-$primaryAbi.apk"), url)
                } else {
                    listOf(url)
                }
                var activeConn: HttpURLConnection? = null
                var code = -1
                for (candidateUrl in candidates) {
                    activeConn?.disconnect()
                    val c = (URL(candidateUrl).openConnection() as HttpURLConnection).apply {
                        connectTimeout = 15000
                        readTimeout = 30000
                        instanceFollowRedirects = true
                    }
                    activeConn = c
                    conn = c
                    code = c.responseCode
                    if (code in 200..299) break
                }
                val okConn = activeConn
                if (okConn == null || code !in 200..299) {
                    throw RuntimeException("HTTP $code")
                }
                val total = okConn.contentLengthLong.coerceAtLeast(0L)
                updateTotalBytes = total
                if (total > 0L && outFile.exists() && outFile.length() == total) {
                    updateDownloadedBytes = total
                    updatePercent = 100
                    runOnUiThread {
                        try {
                            launchApkInstaller(outFile)
                        } catch (t: Throwable) {
                            updateState = "error"
                            updateError = t.localizedMessage ?: "Failed to launch installer"
                        }
                    }
                    return@thread
                }
                okConn.inputStream.use { input ->
                    FileOutputStream(tmpFile).use { output ->
                        val buf = ByteArray(16 * 1024)
                        var copied = 0L
                        while (true) {
                            val n = input.read(buf)
                            if (n <= 0) break
                            output.write(buf, 0, n)
                            copied += n
                            updateDownloadedBytes = copied
                            if (total > 0) {
                                updatePercent = ((copied * 100L) / total).toInt().coerceIn(0, 100)
                            }
                        }
                    }
                }
                if (outFile.exists()) outFile.delete()
                if (!tmpFile.renameTo(outFile)) {
                    tmpFile.copyTo(outFile, overwrite = true)
                    tmpFile.delete()
                }
                updatePercent = 100
                runOnUiThread {
                    try {
                        launchApkInstaller(outFile)
                    } catch (t: Throwable) {
                        updateState = "error"
                        updateError = t.localizedMessage ?: "Failed to launch installer"
                    }
                }
            } catch (t: Throwable) {
                updateState = "error"
                updateError = t.localizedMessage ?: "Download failed"
            } finally {
                conn?.disconnect()
            }
        }
    }

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        handleLabNexusIntent(intent)

        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, CHANNEL)
            .setMethodCallHandler { call, result ->
                when (call.method) {
                    "prepareVpn" -> {
                        val intent = VpnService.prepare(this)
                        if (intent == null) {
                            result.success(true)
                        } else {
                            pendingPrepareResult?.success(false)
                            pendingPrepareResult = result
                            @Suppress("DEPRECATION")
                            startActivityForResult(intent, VPN_PREPARE_REQUEST)
                        }
                    }

                    "validateConfig" -> {
                        val rawConfig = call.argument<String>("serverConfig") ?: ""
                        try {
                            val label = Transportmanager.validateConfig(rawConfig)
                            result.success(mapOf("valid" to true, "label" to label))
                        } catch (t: Throwable) {
                            result.success(
                                mapOf(
                                    "valid" to false,
                                    "error" to (t.localizedMessage ?: "Invalid config")
                                )
                            )
                        }
                    }

                    "connect" -> {
                        val prepIntent = VpnService.prepare(this)
                        if (prepIntent != null) {
                            result.success(
                                mapOf(
                                    "state" to "PERMISSION_REQUIRED",
                                    "native" to true,
                                    "protected" to false
                                )
                            )
                            return@setMethodCallHandler
                        }

                        val countryCode = call.argument<String>("countryCode") ?: "DE"
                        val ghostSplit = call.argument<Boolean>("ghostSplit") ?: true
                        val serverConfig = call.argument<String>("serverConfig") ?: ""
                        val killSwitch = call.argument<Boolean>("killSwitch") ?: false
                        val survivalMode = call.argument<String>("survivalMode") ?: "reliability"

                        val serviceIntent = Intent(this, NeverdarkVpnService::class.java).apply {
                            action = NeverdarkVpnService.ACTION_CONNECT
                            putExtra(NeverdarkVpnService.EXTRA_COUNTRY_CODE, countryCode)
                            putExtra(NeverdarkVpnService.EXTRA_GHOST_SPLIT, ghostSplit)
                            putExtra(NeverdarkVpnService.EXTRA_SERVER_CONFIG, serverConfig)
                            putExtra(NeverdarkVpnService.EXTRA_KILL_SWITCH, killSwitch)
                            putExtra(NeverdarkVpnService.EXTRA_SURVIVAL_MODE, survivalMode)
                        }
                        ContextCompat.startForegroundService(this, serviceIntent)
                        result.success(NeverdarkVpnService.getStatusMap())
                    }

                    "disconnect" -> {
                        val serviceIntent = Intent(this, NeverdarkVpnService::class.java).apply {
                            action = NeverdarkVpnService.ACTION_DISCONNECT
                        }
                        startService(serviceIntent)
                        result.success(null)
                    }

                    "pauseForPortal" -> {
                        val serviceIntent = Intent(this, NeverdarkVpnService::class.java).apply {
                            action = NeverdarkVpnService.ACTION_PAUSE_PORTAL
                        }
                        startService(serviceIntent)
                        result.success(null)
                    }

                    "resumeAfterPortal" -> {
                        val serviceIntent = Intent(this, NeverdarkVpnService::class.java).apply {
                            action = NeverdarkVpnService.ACTION_RESUME_PORTAL
                        }
                        startService(serviceIntent)
                        result.success(null)
                    }

                    "setGhostSplit" -> {
                        val enabled = call.argument<Boolean>("enabled") ?: true
                        val serviceIntent = Intent(this, NeverdarkVpnService::class.java).apply {
                            action = NeverdarkVpnService.ACTION_UPDATE_GHOST_SPLIT
                            putExtra(NeverdarkVpnService.EXTRA_GHOST_SPLIT, enabled)
                        }
                        startService(serviceIntent)
                        result.success(null)
                    }

                    "getStatus" -> {
                        result.success(NeverdarkVpnService.getStatusMap())
                    }

                    "openUrl" -> {
                        val url = call.argument<String>("url") ?: ""
                        if (url.isNotEmpty()) {
                            val browserIntent = Intent(Intent.ACTION_VIEW, Uri.parse(url))
                            startActivity(browserIntent)
                            result.success(true)
                        } else {
                            result.success(false)
                        }
                    }

                    "openAlwaysOnSettings" -> {
                        try {
                            startActivity(Intent(Settings.ACTION_VPN_SETTINGS))
                            result.success(true)
                        } catch (_: Throwable) {
                            result.success(false)
                        }
                    }

                    "openBatterySettings" -> {
                        try {
                            startActivity(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
                            result.success(true)
                        } catch (_: Throwable) {
                            result.success(false)
                        }
                    }

                    "isIgnoringBatteryOptimizations" -> {
                        val pm = getSystemService(Context.POWER_SERVICE) as? PowerManager
                        val ok = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M && pm != null) {
                            pm.isIgnoringBatteryOptimizations(packageName)
                        } else true
                        result.success(ok)
                    }

                    "requestIgnoreBatteryOptimizations" -> {
                        try {
                            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
                                val intent = Intent(
                                    Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS,
                                    Uri.parse("package:$packageName"),
                                )
                                startActivity(intent)
                            }
                            result.success(true)
                        } catch (_: Throwable) {
                            try {
                                startActivity(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
                                result.success(true)
                            } catch (_: Throwable) {
                                result.success(false)
                            }
                        }
                    }

                    "consumeUpdateNotification" -> {
                        val openUpdate = intent.getBooleanExtra("openUpdate", false)
                        intent.removeExtra("openUpdate")
                        result.success(openUpdate)
                    }

                    "scheduleUpdateCheck" -> {
                        val baseUrl = call.argument<String>("baseUrl") ?: ""
                        val requested = call.argument<Boolean>("enabled")
                        val enabled = UpdateCheckReceiver.configure(this, baseUrl, requested)
                        if (enabled && Build.VERSION.SDK_INT >= 33 &&
                            ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) !=
                            PackageManager.PERMISSION_GRANTED &&
                            UpdateCheckReceiver.shouldRequestPermission(this, requested == true)
                        ) {
                            ActivityCompat.requestPermissions(
                                this,
                                arrayOf(Manifest.permission.POST_NOTIFICATIONS),
                                4042,
                            )
                        }
                        result.success(enabled)
                    }

                    "notifyAppUpdate" -> {
                        val latestVer = call.argument<String>("latestVersion") ?: ""
                        val latestBuild = call.argument<Int>("latestBuild") ?: 0
                        val apkUrl = call.argument<String>("apkUrl") ?: ""
                        UpdateCheckReceiver.showUpdateNotification(this, latestVer, latestBuild, apkUrl)
                        result.success(true)
                    }

                    "requestUpdateInstallPermission" -> {
                        when {
                            canInstallUpdates() -> result.success(true)
                            pendingInstallPermissionResult != null -> result.success(false)
                            else -> {
                                val intent = Intent(
                                    Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                                    Uri.parse("package:$packageName"),
                                )
                                pendingInstallPermissionResult = result
                                try {
                                    startActivityForResult(intent, UPDATE_INSTALL_PERMISSION_REQUEST)
                                } catch (e: android.content.ActivityNotFoundException) {
                                    pendingInstallPermissionResult = null
                                    result.error("settings_unavailable", "Could not open install settings", null)
                                }
                            }
                        }
                    }

                    "downloadAndInstallUpdate" -> {
                        val apkUrl = call.argument<String>("url") ?: ""
                        val latestVer = call.argument<String>("version") ?: ""
                        val latestBuild = call.argument<Int>("build") ?: 0
                        when {
                            apkUrl.isBlank() -> result.success("error")
                            !canInstallUpdates() -> result.success("permission_required")
                            updateState == "installing" -> result.success("installing")
                            else -> {
                                startInAppApkDownload(apkUrl, latestVer, latestBuild)
                                result.success("downloading")
                            }
                        }
                    }

                    "getUpdateDownloadState" -> {
                        result.success(
                            mapOf(
                                "state" to updateState,
                                "percent" to updatePercent,
                                "downloadedBytes" to updateDownloadedBytes,
                                "totalBytes" to updateTotalBytes,
                                "error" to updateError,
                            )
                        )
                    }

                    "nexusSetEnabled" -> {
                        NexusEngine.setEnabled(this, call.argument<Boolean>("enabled") ?: false)
                        result.success(true)
                    }

                    "nexusState" -> {
                        result.success(
                            mapOf(
                                "enabled" to NexusEngine.isEnabled(this),
                                "ready" to (NexusEngine.loadReady(this) != null),
                                "needsRenewal" to NexusEngine.needsRenewal(this),
                                "active" to NeverdarkVpnService.nexusActive,
                            )
                        )
                    }

                    "nexusProvision" -> {
                        val baseUrl = call.argument<String>("baseUrl") ?: ""
                        val accountKey = call.argument<String>("accountKey") ?: ""
                        val deviceId = call.argument<String>("deviceId") ?: ""
                        if (baseUrl.isBlank() || accountKey.isBlank() || deviceId.isBlank()) {
                            result.success(mapOf("ok" to false, "error" to "baseUrl, accountKey and deviceId required"))
                        } else {
                            thread {
                                val err = NexusEngine.provision(this, baseUrl, accountKey, deviceId)
                                runOnUiThread {
                                    result.success(mapOf("ok" to (err == null), "error" to (err ?: "")))
                                }
                            }
                        }
                    }

                    else -> result.notImplemented()
                }
            }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        handleLabNexusIntent(intent)
    }

    private fun handleLabNexusIntent(intent: Intent?) {
        if (intent?.action != NeverdarkVpnService.ACTION_LAB_ENABLE_NEXUS) return
        val svc = Intent(this, NeverdarkVpnService::class.java).apply {
            action = NeverdarkVpnService.ACTION_LAB_ENABLE_NEXUS
            putExtras(intent)
        }
        startService(svc)
    }

    override fun onDestroy() {
        if (installReceiverRegistered) {
            try {
                unregisterReceiver(installResultReceiver)
            } catch (_: Throwable) {
            }
            installReceiverRegistered = false
        }
        super.onDestroy()
    }

    override fun onResume() {
        super.onResume()
        UpdateCheckReceiver.clearUpdateCompleteNotification(this)
        if (updateState == "installing") {
            updateState = "idle"
        }
    }

    @Deprecated("Deprecated in Java")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        if (requestCode == UPDATE_INSTALL_PERMISSION_REQUEST) {
            val result = pendingInstallPermissionResult
            pendingInstallPermissionResult = null
            result?.success(canInstallUpdates())
            return
        }
        if (requestCode == VPN_PREPARE_REQUEST) {
            pendingPrepareResult?.success(resultCode == Activity.RESULT_OK)
            pendingPrepareResult = null
            return
        }
        super.onActivityResult(requestCode, resultCode, data)
    }
}
