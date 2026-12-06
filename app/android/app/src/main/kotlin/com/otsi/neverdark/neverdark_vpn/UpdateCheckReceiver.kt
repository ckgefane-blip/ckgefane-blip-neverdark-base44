package com.otsi.neverdark.neverdark_vpn

import android.Manifest
import android.app.AlarmManager
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URL
import kotlin.concurrent.thread

class UpdateCheckReceiver : BroadcastReceiver() {

    companion object {
        const val ACTION_CHECK_UPDATE = "com.otsi.neverdark.ACTION_CHECK_UPDATE"
        private const val PREFS_NAME = "nd_update_prefs"
        private const val CHANNEL_ID = "neverdark_updates"
        private const val NOTIF_ID = 4102

        fun saveConfigAndSchedule(
            context: Context,
            baseUrl: String,
            installedVersion: String,
            installedBuild: Int,
        ) {
            if (baseUrl.isBlank() || installedVersion.isBlank()) return
            context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE).edit()
                .putString("baseUrl", baseUrl.trimEnd('/'))
                .putString("installedVersion", installedVersion)
                .putInt("installedBuild", installedBuild)
                .apply()

            val alarm = context.getSystemService(Context.ALARM_SERVICE) as? AlarmManager ?: return
            val intent = Intent(context, UpdateCheckReceiver::class.java).apply {
                action = ACTION_CHECK_UPDATE
            }
            val pi = PendingIntent.getBroadcast(
                context,
                NOTIF_ID,
                intent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )
            alarm.setInexactRepeating(
                AlarmManager.RTC_WAKEUP,
                System.currentTimeMillis() + AlarmManager.INTERVAL_HALF_DAY / 2,
                AlarmManager.INTERVAL_HALF_DAY / 2,
                pi,
            )
        }

        fun showUpdateNotification(
            context: Context,
            latestVersion: String,
            latestBuild: Int,
            apkUrl: String,
        ) {
            if (apkUrl.isBlank() || latestVersion.isBlank()) return
            if (Build.VERSION.SDK_INT >= 33 &&
                ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) !=
                PackageManager.PERMISSION_GRANTED
            ) {
                return
            }

            val prefs = context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
            val tag = "$latestVersion+$latestBuild"
            if (prefs.getString("lastNotifiedTag", "") == tag) return
            prefs.edit().putString("lastNotifiedTag", tag).apply()

            val nm = context.getSystemService(Context.NOTIFICATION_SERVICE) as? NotificationManager ?: return
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                val channel = NotificationChannel(
                    CHANNEL_ID,
                    "App Updates",
                    NotificationManager.IMPORTANCE_HIGH,
                ).apply {
                    description = "Notifications when a new NEVERDARK version is available"
                }
                nm.createNotificationChannel(channel)
            }

            val tapIntent = Intent(context, MainActivity::class.java).apply {
                flags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
                putExtra("openUpdate", true)
            }
            val tapPending = PendingIntent.getActivity(
                context,
                NOTIF_ID + 1,
                tapIntent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )

            val notification = NotificationCompat.Builder(context, CHANNEL_ID)
                .setSmallIcon(R.mipmap.ic_launcher)
                .setContentTitle("NEVERDARK Update Available")
                .setContentText("Version $latestVersion (build $latestBuild) is ready — tap to update")
                .setPriority(NotificationCompat.PRIORITY_HIGH)
                .setAutoCancel(true)
                .setContentIntent(tapPending)
                .build()

            nm.notify(NOTIF_ID, notification)
        }

        private fun isNewer(
            latestVer: String,
            latestBuild: Int,
            curVer: String,
            curBuild: Int,
        ): Boolean {
            val a = latestVer.split(".").map { it.toIntOrNull() ?: 0 }
            val b = curVer.split(".").map { it.toIntOrNull() ?: 0 }
            val len = maxOf(a.size, b.size)
            for (i in 0 until len) {
                val av = if (i < a.size) a[i] else 0
                val bv = if (i < b.size) b[i] else 0
                if (av != bv) return av > bv
            }
            return latestBuild > curBuild
        }
    }

    override fun onReceive(context: Context, intent: Intent) {
        val prefs = context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
        val baseUrl = prefs.getString("baseUrl", "") ?: ""
        val curVer = prefs.getString("installedVersion", "") ?: ""
        val curBuild = prefs.getInt("installedBuild", 0)
        if (baseUrl.isBlank() || curVer.isBlank()) return

        val pending = goAsync()
        thread {
            try {
                val conn = (URL("$baseUrl/v1/policy").openConnection() as HttpURLConnection).apply {
                    connectTimeout = 8000
                    readTimeout = 8000
                }
                if (conn.responseCode in 200..299) {
                    val body = conn.inputStream.bufferedReader().readText()
                    val root = JSONObject(body)
                    val policy = root.optJSONObject("policy") ?: root
                    val appUpdate = policy.optJSONObject("appUpdate")
                    if (appUpdate != null) {
                        val latestVer = appUpdate.optString("latestAppVersion", "")
                            .ifEmpty { appUpdate.optString("latestVersion", "") }
                        val latestBuild = appUpdate.optInt("latestAppBuild", 0)
                            .let { if (it > 0) it else appUpdate.optInt("latestBuild", 0) }
                        val apkUrl = appUpdate.optString("apkUrl", "")
                        if (isNewer(latestVer, latestBuild, curVer, curBuild)) {
                            showUpdateNotification(context, latestVer, latestBuild, apkUrl)
                        }
                    }
                }
                conn.disconnect()
            } catch (_: Throwable) {
                // Silent background retry on next alarm
            } finally {
                pending.finish()
            }
        }
    }
}
