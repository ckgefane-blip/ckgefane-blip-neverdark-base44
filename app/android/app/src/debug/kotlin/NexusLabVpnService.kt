package com.otsi.neverdark.neverdark_vpn

import android.app.Activity
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Intent
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.ParcelFileDescriptor
import android.system.Os
import android.util.Log
import android.view.View
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView
import java.io.File
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import transportmanager.NexusLabSession
import transportmanager.Transportmanager

class NexusLabActivity : Activity() {
    private lateinit var status: TextView
    private lateinit var connect: Button
    private lateinit var disconnect: Button
    private val handler = Handler(Looper.getMainLooper())
    private val refresh = object : Runnable {
        override fun run() {
            val active = NexusLabVpnService.active
            val config = File(filesDir, "nexus-lab")
            val configured = listOf("gateway", "ca.pem", "client.pem", "client.key")
                .all { File(config, it).isFile }
            status.text = when {
                !configured -> "Lab gateway setup is required."
                else -> NexusLabVpnService.status
            }
            connect.isEnabled = configured && !active
            disconnect.isEnabled = active
            handler.postDelayed(this, 500)
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        title = "NEVERDARK NEXUS Lab"
        status = TextView(this).apply { accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE }
        connect = Button(this).apply {
            text = "Connect"
            setOnClickListener {
                val permission = VpnService.prepare(this@NexusLabActivity)
                if (permission == null) launchTunnel() else startActivityForResult(permission, 1)
            }
        }
        disconnect = Button(this).apply {
            text = "Disconnect"
            setOnClickListener { stopService(Intent(this@NexusLabActivity, NexusLabVpnService::class.java)) }
        }
        setContentView(LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            val padding = (24 * resources.displayMetrics.density).toInt()
            setPadding(padding, padding, padding, padding)
            addView(status)
            addView(connect)
            addView(disconnect)
        })
    }

    override fun onStart() {
        super.onStart()
        refresh.run()
    }

    override fun onStop() {
        handler.removeCallbacks(refresh)
        super.onStop()
    }

    @Deprecated("Uses the platform VPN consent activity")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode == 1 && resultCode == RESULT_OK) launchTunnel()
    }

    private fun launchTunnel() {
        val service = Intent(this, NexusLabVpnService::class.java)
        connect.isEnabled = false
        if (Build.VERSION.SDK_INT >= 26) startForegroundService(service) else startService(service)
    }
}

class NexusLabVpnService : VpnService() {
    private val worker = Executors.newSingleThreadScheduledExecutor()
    private var tunnel: NexusLabSession? = null
    private var descriptor: ParcelFileDescriptor? = null

    companion object {
        @Volatile var active = false
            private set
        @Volatile var status = "Disconnected"
            private set
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (active) return START_NOT_STICKY
        active = true
        status = "Connecting to lab gateway…"
        startForeground(3261, notification(status))
        worker.execute {
            if (tunnel == null) {
                try {
                    openTunnel()
                } catch (error: Exception) {
                    status = "Could not connect to the lab gateway."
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
            status = "Connected to the lab gateway"
            Log.i("NexusLabVpn", "Authenticated tunnel ready for lab packets")
            getSystemService(NotificationManager::class.java).notify(3261, notification("Lab tunnel ready"))
            worker.scheduleWithFixedDelay({
                val failure = session.lastError()
                if (failure.isNotEmpty()) {
                    status = "Lab gateway connection lost."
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
        active = false
        if (status.startsWith("Connected") || status.startsWith("Connecting")) status = "Disconnected"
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
