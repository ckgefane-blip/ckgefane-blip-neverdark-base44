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
        private const val NOTIF_COMPLETE_ID = 4103
        private const val PREF_PENDING_BUILD = "pendingInAppUpdateBuild"
        private const val PREF_PENDING_VER = "pendingInAppUpdateVersion"

        private fun prefs(context: Context) =
            context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)

        fun recordPendingInAppUpdate(context: Context, version: String, build: Int) {
            if (build <= 0) return
            // Use commit() so the target build is durably flushed before Android
            // kills this process during PackageInstaller self-replacement.
            prefs(context).edit()
                .putString(PREF_PENDING_VER, version)
                .putInt(PREF_PENDING_BUILD, build)
                .commit()
        }

        fun clearPendingInAppUpdate(context: Context) {
            prefs(context).edit()
                .remove(PREF_PENDING_VER)
                .remove(PREF_PENDING_BUILD)
                .apply()
        }

        fun clearUpdateCompleteNotification(context: Context) {
            context.getSystemService(NotificationManager::class.java)?.cancel(NOTIF_COMPLETE_ID)
        }

        private fun showUpdateCompleteNotification(
            context: Context,
            version: String,
            build: Int,
        ) {
            if (Build.VERSION.SDK_INT >= 33 &&
                ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) !=
                PackageManager.PERMISSION_GRANTED
            ) {
                return
            }
            val nm = context.getSystemService(Context.NOTIFICATION_SERVICE) as? NotificationManager ?: return
            if (!nm.areNotificationsEnabled()) return
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                val channel = NotificationChannel(
                    CHANNEL_ID,
                    "App Updates",
                    NotificationManager.IMPORTANCE_HIGH,
                ).apply {
                    description = "Notifications when a new NEVERDARK version is available or installed"
                }
                nm.createNotificationChannel(channel)
                if (nm.getNotificationChannel(CHANNEL_ID)?.importance == NotificationManager.IMPORTANCE_NONE) return
            }

            val openIntent = Intent(context, MainActivity::class.java).apply {
                flags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
                putExtra("updateCompleted", true)
            }
            val openPending = PendingIntent.getActivity(
                context,
                NOTIF_COMPLETE_ID + 1,
                openIntent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )

            val label = if (version.isNotBlank() && build > 0) {
                "Version $version (build $build) is installed."
            } else {
                "Your update is installed."
            }
            val notification = NotificationCompat.Builder(context, CHANNEL_ID)
                .setSmallIcon(R.mipmap.ic_launcher)
                .setContentTitle("NEVERDARK Updated")
                .setContentText("$label Tap to open NEVERDARK.")
                .setPriority(NotificationCompat.PRIORITY_HIGH)
                .setAutoCancel(true)
                .setContentIntent(openPending)
                .addAction(0, "Open NEVERDARK", openPending)
                .build()

            nm.notify(NOTIF_COMPLETE_ID, notification)
        }

        fun shouldRequestPermission(context: Context, userEnabled: Boolean): Boolean {
            val prefs = prefs(context)
            if (!userEnabled && prefs.getBoolean("askedPermission", false)) return false
            prefs.edit().putBoolean("askedPermission", true).apply()
            return true
        }

        fun configure(context: Context, baseUrl: String, requested: Boolean?): Boolean {
            val prefs = prefs(context)
            val enabled = requested ?: prefs.getBoolean("enabled", true)
            prefs.edit().putString("baseUrl", baseUrl.trimEnd('/'))
                .putBoolean("enabled", enabled).apply()
            schedule(context, reset = requested != null)
            return enabled
        }

        private fun schedule(context: Context, reset: Boolean = false) {
            val prefs = prefs(context)
            val alarm = context.getSystemService(AlarmManager::class.java)
            val intent = Intent(context, UpdateCheckReceiver::class.java).apply {
                action = ACTION_CHECK_UPDATE
            }
            val existing = PendingIntent.getBroadcast(
                context, NOTIF_ID, intent,
                PendingIntent.FLAG_NO_CREATE or PendingIntent.FLAG_IMMUTABLE,
            )
            if (!prefs.getBoolean("enabled", true)) {
                existing?.let {
                    alarm.cancel(it)
                    it.cancel()
                }
                context.getSystemService(NotificationManager::class.java).cancel(NOTIF_ID)
                return
            }
            if (prefs.getString("baseUrl", "").isNullOrBlank() || (existing != null && !reset)) return
            val pi = PendingIntent.getBroadcast(context, NOTIF_ID, intent, PendingIntent.FLAG_IMMUTABLE)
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
            if (!prefs.getBoolean("enabled", true)) return
            val tag = "$latestVersion+$latestBuild"
            if (prefs.getString("lastNotifiedTag", "") == tag) return

            val nm = context.getSystemService(Context.NOTIFICATION_SERVICE) as? NotificationManager ?: return
            if (!nm.areNotificationsEnabled()) return
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                val channel = NotificationChannel(
                    CHANNEL_ID,
                    "App Updates",
                    NotificationManager.IMPORTANCE_HIGH,
                ).apply {
                    description = "Notifications when a new NEVERDARK version is available"
                }
                nm.createNotificationChannel(channel)
                if (nm.getNotificationChannel(CHANNEL_ID)?.importance == NotificationManager.IMPORTANCE_NONE) return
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
            prefs.edit().putString("lastNotifiedTag", tag).apply()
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
        when (intent.action) {
            Intent.ACTION_BOOT_COMPLETED, Intent.ACTION_MY_PACKAGE_REPLACED -> {
                schedule(context, reset = true)
                if (intent.action == Intent.ACTION_MY_PACKAGE_REPLACED) {
                    context.getSystemService(NotificationManager::class.java)?.cancel(NOTIF_ID)
                    val p = prefs(context)
                    val targetBuild = p.getInt(PREF_PENDING_BUILD, 0)
                    if (targetBuild > 0) {
                        val targetVer = p.getString(PREF_PENDING_VER, "").orEmpty()
                        clearPendingInAppUpdate(context)
                        try {
                            @Suppress("DEPRECATION")
                            val installed = context.packageManager.getPackageInfo(context.packageName, 0)
                            @Suppress("DEPRECATION")
                            val curBuild = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                                installed.longVersionCode.toInt()
                            } else {
                                installed.versionCode
                            }
                            if (curBuild >= targetBuild) {
                                showUpdateCompleteNotification(
                                    context,
                                    installed.versionName ?: targetVer,
                                    curBuild,
                                )
                            }
                        } catch (_: Throwable) {
                            // Never crash receiver after package replace
                        }
                    }
                }
                return
            }
            ACTION_CHECK_UPDATE -> Unit
            else -> return
        }
        val prefs = prefs(context)
        if (!prefs.getBoolean("enabled", true)) return
        val baseUrl = prefs.getString("baseUrl", "").orEmpty()
        @Suppress("DEPRECATION")
        val installed = context.packageManager.getPackageInfo(context.packageName, 0)
        val curVer = installed.versionName.orEmpty()
        @Suppress("DEPRECATION")
        val curBuild = installed.versionCode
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
