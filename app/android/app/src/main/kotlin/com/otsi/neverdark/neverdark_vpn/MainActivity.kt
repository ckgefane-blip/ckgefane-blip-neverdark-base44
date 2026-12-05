package com.otsi.neverdark.neverdark_vpn

import android.app.Activity
import android.content.Intent
import android.net.Uri
import android.net.VpnService
import android.provider.Settings
import androidx.core.content.ContextCompat
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel
import transportmanager.Transportmanager

class MainActivity : FlutterActivity() {

    companion object {
        private const val CHANNEL = "com.otsi.neverdark/vpn"
        private const val VPN_PREPARE_REQUEST = 4041
    }

    private var pendingPrepareResult: MethodChannel.Result? = null

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)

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

                    else -> result.notImplemented()
                }
            }
    }

    @Deprecated("Deprecated in Java")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        if (requestCode == VPN_PREPARE_REQUEST) {
            pendingPrepareResult?.success(resultCode == Activity.RESULT_OK)
            pendingPrepareResult = null
            return
        }
        super.onActivityResult(requestCode, resultCode, data)
    }
}
