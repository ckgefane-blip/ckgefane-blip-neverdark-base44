package com.otsi.neverdark.neverdark_vpn

import android.app.Activity
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Intent
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import android.os.IBinder
import android.os.ParcelFileDescriptor
import android.system.Os
import android.util.Log
import java.io.File
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import transportmanager.NexusLabSession
import transportmanager.Transportmanager

class NexusLabActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val service = Intent(this, NexusLabVpnService::class.java)
        if (intent.action == "com.otsi.neverdark.NEXUS_STOP") {
            stopService(service)
            finish()
            return
        }
        val permission = VpnService.prepare(this)
        if (permission == null) launchTunnel() else startActivityForResult(permission, 1)
    }

    @Deprecated("Uses the platform VPN consent activity")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode == 1 && resultCode == RESULT_OK) launchTunnel() else finish()
    }

    private fun launchTunnel() {
        val service = Intent(this, NexusLabVpnService::class.java)
        if (Build.VERSION.SDK_INT >= 26) startForegroundService(service) else startService(service)
        finish()
    }
}

class NexusLabVpnService : VpnService() {
    private val worker = Executors.newSingleThreadScheduledExecutor()
    private var tunnel: NexusLabSession? = null
    private var descriptor: ParcelFileDescriptor? = null

    override fun onBind(intent: Intent): IBinder? = super.onBind(intent)

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        startForeground(3261, notification("Connecting to lab gateway"))
        worker.execute {
            if (tunnel == null) {
                try {
                    openTunnel()
                } catch (error: Exception) {
                    Log.e("NexusLabVpn", "Lab tunnel could not start", error)
                    stopSelf()
                }
            }
        }
        return START_NOT_STICKY
    }

    private fun openTunnel() {
        val config = File(filesDir, "nexus-lab")
        val gatewayFile = File(config, "gateway")
        require(gatewayFile.length() in 1..256)
        val gateway = gatewayFile.readText().trim()
        val host = gateway.substringBeforeLast(':').removePrefix("[").removeSuffix("]")
        Os.inet_pton(if (host.contains(':')) android.system.OsConstants.AF_INET6 else android.system.OsConstants.AF_INET, host)
            ?: error("Lab gateway must have a numeric address")
        require(gateway.substringAfterLast(':').toIntOrNull() in 1..65535)
        val ca = File(config, "ca.pem").readBytes()
        val certificate = File(config, "client.pem").readBytes()
        val key = File(config, "client.key").readBytes()
        try {
            val tun = Builder()
                .setSession("NEVERDARK NEXUS lab")
                .setMtu(1280)
                .addAddress("198.51.100.2", 32)
                .addAddress("2001:db8::2", 128)
                .addRoute("198.51.100.1", 32)
                .addRoute("2001:db8::1", 128)
                .establish() ?: error("Android VPN permission is required")
            descriptor = tun
            val session = Transportmanager.startNexusLab(
                tun.fd, gateway, "198.51.100.2/32,2001:db8::2/128", ca, certificate, key
            ) { fd -> protect(fd) }
            tunnel = session
            Log.i("NexusLabVpn", "Authenticated tunnel ready for lab packets")
            getSystemService(NotificationManager::class.java).notify(3261, notification("Lab tunnel ready"))
            worker.scheduleWithFixedDelay({
                val failure = session.lastError()
                if (failure.isNotEmpty()) {
                    Log.e("NexusLabVpn", "Tunnel stopped: $failure")
                    stopSelf()
                }
            }, 1, 1, TimeUnit.SECONDS)
        } finally {
            key.fill(0)
        }
    }

    override fun onRevoke() {
        stopSelf()
        super.onRevoke()
    }

    override fun onDestroy() {
        worker.execute {
            try {
                tunnel?.stop()
            } finally {
                descriptor?.close()
            }
        }
        worker.shutdown()
        super.onDestroy()
    }

    @Suppress("DEPRECATION")
    private fun notification(message: String): Notification {
        val builder = if (Build.VERSION.SDK_INT >= 26) {
            val manager = getSystemService(NotificationManager::class.java)
            manager.createNotificationChannel(NotificationChannel("nexus-lab", "NEXUS lab", NotificationManager.IMPORTANCE_LOW))
            Notification.Builder(this, "nexus-lab")
        } else {
            Notification.Builder(this)
        }
        return builder.setSmallIcon(android.R.drawable.ic_lock_lock)
            .setContentTitle("NEVERDARK NEXUS Lab")
            .setContentText(message)
            .setOngoing(true)
            .build()
    }
}

