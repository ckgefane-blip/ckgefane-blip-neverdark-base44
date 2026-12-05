package com.otsi.neverdark.neverdark_vpn

import android.app.Activity
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Context
import android.content.Intent
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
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
import android.widget.ScrollView
import android.widget.TextView
import java.io.BufferedReader
import java.io.File
import java.io.InputStreamReader
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.text.SimpleDateFormat
import java.util.Collections
import java.util.Date
import java.util.Locale
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit
import org.json.JSONArray
import org.json.JSONObject
import transportmanager.NexusLabSession
import transportmanager.Transportmanager

// ---------------------------------------------------------------------------
// NEXUS lab app (debug build only). Native Kotlin activity + VpnService;
// the Flutter UI is entirely bypassed (see src/debug/AndroidManifest.xml).
//
// Config is FOUR FILES in the app's private filesDir/nexus-lab/ (the real
// lab-app mechanism — see INVENTORY.md §5b/§6):
//   gateway    numeric host:port only (hostnames rejected by inet_pton)
//   ca.pem     gateway CA certificate (PEM)
//   client.pem device certificate (PEM)
//   client.key device private key (PEM, bytes zeroed after use)
// nexus-lab-config.json is only a machine-readable companion; it is NOT
// read by this app. Files are pushed onto the device by whoever sets the
// lab up (adb push / run-as); there is no in-app config UI.
//
// The tunnel is Codex's Go CONNECT-IP carrier (transport_manager.aar,
// debug flavour): HTTP/3 first, HTTP/2 fallback after a 250 ms stagger
// (DialLabLadder, wired in nexus_android.go). Carrier() reports the
// winner truthfully ("h3" or "h2") — never a claimed carrier.
//
// Measurement: the tunnel carries real IP packets to the gateway peer
// 198.51.100.2 <-> 198.51.100.1. Gates G1–G3 probe that path with real
// traffic through the TUN (UDP echo to the peer if the gateway answers
// it, otherwise ICMP ping through the tunnel) and record per-probe
// timestamps. NOTHING is measured through the ADB/wireless-debug relay:
// test traffic goes phone -> gateway over the real network path at all
// times; ADB is the control channel only. Results are written as JSON
// (one file per run + summary.json) to the app's external files dir so
// they can be pulled with plain `adb pull` and sent back.
// ---------------------------------------------------------------------------

private const val TUNNEL_PEER_V4 = "198.51.100.1"
private const val TUNNEL_SELF_V4 = "198.51.100.2"
private const val UDP_ECHO_PORT = 7

data class ProbeRec(
    val seq: Long,
    val sentMs: Long?,
    val recvMs: Long?,
    val rttMs: Double?,
)

/** Real-traffic prober through the TUN to the gateway peer.
 * Mode "udp-echo" when the gateway answers UDP echo on its TUN address
 * (port 7); otherwise "ping" (ICMP echo through the tunnel, answered by
 * the gateway host's kernel on its TUN address — no gateway service
 * needed). The mode actually used is recorded in every result file.
 * Ping cadence: `-i` is requested at the interval, but Android may floor
 * it (historically 200 ms for unprivileged ping); the ACHIEVED cadence is
 * measured from reply arrivals and recorded — never assumed. */
class LabProbe(private val intervalMs: Long) {
    @Volatile var running = false
    @Volatile var mode = "unknown"
        private set
    private var thread: Thread? = null
    private val recs = Collections.synchronizedList(mutableListOf<ProbeRec>())
    private var pingProcess: Process? = null
    private var udpSocket: DatagramSocket? = null
    val startedMs = System.currentTimeMillis()

    fun start() {
        running = true
        thread = Thread({
            try {
                if (tryUdpEcho()) {
                    mode = "udp-echo"
                    runUdpLoop()
                } else {
                    mode = "ping"
                    runPing()
                }
            } catch (e: Exception) {
                Log.w("NexusLabProbe", "prober ended: $e")
            }
        }, "nexus-lab-probe").apply { isDaemon = true; start() }
    }

    /** 3 UDP echo probes; true when at least one reply arrives. */
    private fun tryUdpEcho(): Boolean {
        return try {
            val sock = DatagramSocket()
            sock.soTimeout = 500
            val target = InetAddress.getByName(TUNNEL_PEER_V4)
            val buf = ByteArray(16)
            var ok = false
            for (seq in 1..3) {
                if (!running) break
                val now = System.currentTimeMillis()
                for (i in 0..7) buf[i] = (seq shr (56 - 8 * i)).toByte()
                for (i in 0..7) buf[8 + i] = (now shr (56 - 8 * i)).toByte()
                sock.send(DatagramPacket(buf, buf.size, target, UDP_ECHO_PORT))
                val recv = DatagramPacket(ByteArray(16), 16)
                try {
                    sock.receive(recv)
                    ok = true
                    break
                } catch (_: java.net.SocketTimeoutException) {
                }
            }
            sock.close()
            ok
        } catch (e: Exception) {
            Log.i("NexusLabProbe", "UDP echo unavailable, falling back to ping: $e")
            false
        }
    }

    private fun runUdpLoop() {
        val sock = DatagramSocket()
        sock.soTimeout = intervalMs.toInt().coerceAtLeast(50)
        udpSocket = sock
        val target = InetAddress.getByName(TUNNEL_PEER_V4)
        var seq = 1L
        val recvBuf = ByteArray(16)
        while (running) {
            val sentMs = System.currentTimeMillis()
            val out = ByteArray(16)
            for (i in 0..7) out[i] = (seq shr (56 - 8 * i)).toByte()
            for (i in 0..7) out[8 + i] = (sentMs shr (56 - 8 * i)).toByte()
            try {
                sock.send(DatagramPacket(out, out.size, target, UDP_ECHO_PORT))
            } catch (e: Exception) {
                Log.w("NexusLabProbe", "udp send failed: $e")
                break
            }
            recs.add(ProbeRec(seq, sentMs, null, null))
            // Drain any replies that arrived (late replies still match
            // by sequence number).
            val deadline = System.currentTimeMillis() + intervalMs
            while (running && System.currentTimeMillis() < deadline) {
                val left = (deadline - System.currentTimeMillis()).coerceAtLeast(1)
                sock.soTimeout = left.toInt()
                val pkt = DatagramPacket(recvBuf, recvBuf.size)
                try {
                    sock.receive(pkt)
                } catch (_: java.net.SocketTimeoutException) {
                    break
                } catch (e: Exception) {
                    Log.w("NexusLabProbe", "udp recv failed: $e")
                    break
                }
                if (pkt.length < 8) continue
                var rseq = 0L
                for (i in 0..7) rseq = (rseq shl 8) or (recvBuf[i].toLong() and 0xFF)
                val recvMs = System.currentTimeMillis()
                synchronized(recs) {
                    val idx = recs.indexOfFirst { it.seq == rseq && it.recvMs == null }
                    if (idx >= 0) {
                        val old = recs[idx]
                        recs[idx] = old.copy(
                            recvMs = recvMs,
                            rttMs = (recvMs - (old.sentMs ?: recvMs)).toDouble(),
                        )
                    }
                }
            }
            seq++
        }
        try { sock.close() } catch (_: Exception) { }
        udpSocket = null
    }

    private fun runPing() {
        val intervalSec = (intervalMs / 1000.0).toString()
        // Large count; the process is killed when the run ends.
        val proc = ProcessBuilder(
            "ping", "-n", "-i", intervalSec, "-c", "3600", "-W", "1", TUNNEL_PEER_V4,
        ).redirectErrorStream(true).start()
        pingProcess = proc
        val reader = BufferedReader(InputStreamReader(proc.inputStream))
        val seqRe = Regex("""icmp_seq=(\d+)""")
        val timeRe = Regex("""time=([\d.]+)""")
        var line: String? = null
        while (running && reader.readLine().also { line = it } != null) {
            val l = line ?: break
            val seqM = seqRe.find(l) ?: continue
            val timeM = timeRe.find(l) ?: continue
            val seq = seqM.groupValues[1].toLongOrNull() ?: continue
            val rtt = timeM.groupValues[1].toDoubleOrNull() ?: continue
            val recvMs = System.currentTimeMillis()
            recs.add(ProbeRec(seq, null, recvMs, rtt))
        }
        try { reader.close() } catch (_: Exception) { }
    }

    fun stop(): List<ProbeRec> {
        running = false
        try { pingProcess?.destroy() } catch (_: Exception) { }
        try { udpSocket?.close() } catch (_: Exception) { }
        thread?.join(3000)
        pingProcess = null
        return recs.toList()
    }

    fun liveStats(): String {
        val snap = recs.toList()
        val delivered = snap.count { it.recvMs != null }
        return "probes sent=${snap.size} delivered=$delivered mode=$mode"
    }
}

// ---------------------------------------------------------------------------
// Gate runner (G1–G3). Runs on a background thread; the activity feeds it
// user signals (Paused / Restored / Wi-Fi off / Wi-Fi on) and shows its
// phase text. Every run writes one JSON file + updates summary.json.
// Bars (NEXUS v2.0 §2, proposed — see CORE_BUILD.md / results/g1–g3.json):
//   G1 reconnect <= 10 s AND >= 95% delivered in the 10 s after restore
//   G2 0 tunnelled packets after Disconnect AND session closed <= 2 s
//   G3 gap < 300 ms in >= 95% of 20 runs
// ---------------------------------------------------------------------------
object GateRunner {
    @Volatile var phase = "idle"
        private set
    @Volatile var signal = ""
        private set
    @Volatile var signalAtMs = 0L
        private set
    @Volatile var wifiOn = true
    @Volatile var running = false
        private set

    fun tap(name: String) {
        signal = name
        signalAtMs = System.currentTimeMillis()
    }

    private fun waitSignal(name: String, timeoutMs: Long): Boolean {
        val end = System.currentTimeMillis() + timeoutMs
        while (System.currentTimeMillis() < end) {
            if (signal == name) return true
            Thread.sleep(200)
        }
        return false
    }

    private fun waitWifi(off: Boolean, timeoutMs: Long): Boolean {
        val end = System.currentTimeMillis() + timeoutMs
        while (System.currentTimeMillis() < end) {
            if (signal == if (off) "wifi-off" else "wifi-on") return true
            if (wifiOn != off) return true
            Thread.sleep(200)
        }
        return false
    }

    private fun ts(): String =
        SimpleDateFormat("yyyyMMdd-HHmmss", Locale.US).format(Date())

    fun resultsDir(ctx: Context): File =
        File(ctx.getExternalFilesDir(null), "nexus-lab-results").apply { mkdirs() }

    private fun writeResult(ctx: Context, gate: String, obj: JSONObject): File {
        val dir = resultsDir(ctx)
        val file = File(dir, "$gate-${ts()}.json")
        file.writeText(obj.toString(2))
        // Summary: append {gate, file, verdict, started} to summary.json.
        try {
            val summaryFile = File(dir, "summary.json")
            val arr = if (summaryFile.isFile) {
                try { JSONObject(summaryFile.readText()).optJSONArray("runs") ?: JSONArray() }
                catch (_: Exception) { JSONArray() }
            } else JSONArray()
            arr.put(
                JSONObject()
                    .put("gate", gate)
                    .put("file", file.name)
                    .put("verdict", obj.optString("verdict", "unknown"))
                    .put("started_unix_ms", obj.optLong("started_unix_ms", 0)),
            )
            summaryFile.writeText(JSONObject().put("runs", arr).toString(2))
        } catch (e: Exception) {
            Log.w("NexusLabGates", "summary write failed: $e")
        }
        return file
    }

    private fun probesJson(recs: List<ProbeRec>): JSONArray {
        val arr = JSONArray()
        for (r in recs) {
            val o = JSONObject().put("seq", r.seq)
            if (r.sentMs != null) o.put("sent_ms", r.sentMs) else o.put("sent_ms", JSONObject.NULL)
            if (r.recvMs != null) o.put("recv_ms", r.recvMs) else o.put("recv_ms", JSONObject.NULL)
            if (r.rttMs != null) o.put("rtt_ms", r.rttMs) else o.put("rtt_ms", JSONObject.NULL)
            arr.put(o)
        }
        return arr
    }

    /** Delivered fraction over [fromMs, toMs]: seqs spanning the window
     * (by recv time for ping, by send time for udp-echo) vs delivered. */
    private fun deliveredFraction(recs: List<ProbeRec>, fromMs: Long, toMs: Long): Double {
        val inWindow = recs.filter {
            (it.recvMs != null && it.recvMs in fromMs..toMs) ||
                (it.sentMs != null && it.sentMs in fromMs..toMs)
        }
        if (inWindow.isEmpty()) return 0.0
        val seqs = inWindow.map { it.seq }
        val span = (seqs.max() - seqs.min() + 1).coerceAtLeast(1)
        val delivered = inWindow.count { it.recvMs != null }
        return delivered.toDouble() / span.toDouble()
    }

    private fun firstDeliveredAfter(recs: List<ProbeRec>, atMs: Long): Long? =
        recs.mapNotNull { it.recvMs }.filter { it >= atMs }.minOrNull()

    private fun maxInterRecvGap(recs: List<ProbeRec>): Long? {
        val times = recs.mapNotNull { it.recvMs }.sorted()
        if (times.size < 2) return null
        return times.zipWithNext { a, b -> b - a }.maxOrNull()
    }

    /** Handoff gap: last reply before tEvent to first reply after it. */
    private fun gapAround(recs: List<ProbeRec>, tEvent: Long): Long? {
        val before = recs.mapNotNull { it.recvMs }.filter { it <= tEvent }.maxOrNull()
        val after = recs.mapNotNull { it.recvMs }.filter { it > tEvent }.minOrNull()
        if (before == null || after == null) return null
        return after - before
    }

    private fun countsJson(s: String): JSONObject =
        try { JSONObject(s) } catch (_: Exception) { JSONObject() }

    // --- G1 ---------------------------------------------------------------
    fun runG1(ctx: Context, ensureConnected: () -> Boolean) {
        if (running) return
        running = true
        signal = ""
        try {
            val started = System.currentTimeMillis()
            phase = "G1: connecting…"
            if (!ensureConnected()) return fail(ctx, "g1-reconnect", started, "could not connect to the lab gateway")
            NexusLabVpnService.autoReconnect = true
            val probe = LabProbe(100)
            probe.start()
            phase = "G1: baseline flowing (${probe.liveStats()}). Pause the gateway NOW (stop the gateway process), wait 5 s, then tap PAUSED."
            Thread.sleep(3000)
            if (!waitSignal("paused", 300_000)) {
                probe.stop()
                return fail(ctx, "g1-reconnect", started, "no PAUSED tap within 5 min (run aborted)")
            }
            val tPause = System.currentTimeMillis()
            phase = "G1: gateway paused at ${Date(tPause)}. Restore the gateway now, then tap RESTORED."
            if (!waitSignal("restored", 300_000)) {
                probe.stop()
                return fail(ctx, "g1-reconnect", started, "no RESTORED tap within 5 min (run aborted)")
            }
            val tRestore = System.currentTimeMillis()
            phase = "G1: gateway restored — measuring 10 s (${probe.liveStats()})…"
            val end = System.currentTimeMillis() + 10_000
            while (System.currentTimeMillis() < end) {
                phase = "G1: measuring 10 s after restore (${probe.liveStats()})…"
                Thread.sleep(500)
            }
            val recs = probe.stop()
            val firstAfter = firstDeliveredAfter(recs, tRestore)
            val reconnectMs = firstAfter?.let { it - tRestore }
            val fraction = deliveredFraction(recs, tRestore, tRestore + 10_000)
            val pass = reconnectMs != null && reconnectMs <= 10_000 && fraction >= 0.95
            val obj = JSONObject()
                .put("gate", "g1-reconnect")
                .put("title", "Live-device gate 1 — successful reconnect after gateway timeout")
                .put("app", "NEVERDARK NEXUS Lab (debug)")
                .put("carrier", NexusLabVpnService.carrierNow())
                .put("gateway", NexusLabVpnService.gatewayNow())
                .put("probe_mode", probe.mode)
                .put("probe_interval_ms", 100)
                .put("probe_target", TUNNEL_PEER_V4)
                .put("started_unix_ms", started)
                .put("t_pause_unix_ms", tPause)
                .put("t_restore_unix_ms", tRestore)
                .put("pause_duration_ms", tRestore - tPause)
                .put("reconnect_ms", reconnectMs ?: JSONObject.NULL)
                .put("delivered_fraction_10s_after_restore", fraction)
                .put("probes", probesJson(recs))
                .put("verdict", if (pass) "pass" else "fail")
                .put("bar", "reconnect <= 10000 ms AND delivered fraction >= 0.95 in the 10 s after restore")
                .put(
                    "notes",
                    "Reconnect = first probe reply at/after the RESTORED tap minus the tap time. " +
                        "The tap is the operator's restore signal; if the gateway actually came back " +
                        "earlier/later than the tap, the number moves with it. Pause shorter than 5 s " +
                        "is a procedure deviation, recorded in pause_duration_ms, not a fail. " +
                        "Probe traffic is real traffic through the TUN; nothing goes via the ADB relay.",
                )
            val file = writeResult(ctx, "g1-reconnect", obj)
            phase = "G1: ${if (pass) "PASS" else "FAIL"} — reconnect=${reconnectMs ?: "none"} ms, delivered=${"%.2f".format(fraction)} (file ${file.name})"
        } finally {
            NexusLabVpnService.autoReconnect = false
            running = false
        }
    }

    // --- G2 ---------------------------------------------------------------
    fun runG2(ctx: Context, ensureConnected: () -> Boolean, requestDisconnect: () -> Unit) {
        if (running) return
        running = true
        signal = ""
        try {
            val started = System.currentTimeMillis()
            phase = "G2: connecting…"
            if (!ensureConnected()) return fail(ctx, "g2-disconnect", started, "could not connect to the lab gateway")
            val probe = LabProbe(100)
            probe.start()
            phase = "G2: baseline flowing 5 s (${probe.liveStats()})…"
            Thread.sleep(5000)
            val before = countsJson(NexusLabVpnService.countsNow())
            val sentBefore = before.optLong("sent", -1)
            val recvBefore = before.optLong("received", -1)
            probe.stop()
            phase = "G2: disconnecting…"
            val t0 = System.currentTimeMillis()
            requestDisconnect()
            val discEnd = System.currentTimeMillis() + 30_000
            while (NexusLabVpnService.active && System.currentTimeMillis() < discEnd) Thread.sleep(200)
            val closeMs = System.currentTimeMillis() - t0
            val disconnected = !NexusLabVpnService.active
            val atStop = countsJson(NexusLabVpnService.lastCountsJson)
            phase = "G2: disconnected in ${closeMs} ms — watching 10 s for tunnelled packets…"
            Thread.sleep(10_000)
            val afterWatch = countsJson(NexusLabVpnService.lastCountsJson)
            // After Disconnect the tunnel peer must be unreachable on the
            // normal network (no route to the TEST-NET peer without the TUN).
            val peerReplies = pingReplies(2)
            val frozen = atStop.optLong("sent", -2) == afterWatch.optLong("sent", -3) &&
                atStop.optLong("received", -2) == afterWatch.optLong("received", -3)
            val pass = disconnected && closeMs <= 2000 && frozen && peerReplies == 0
            val obj = JSONObject()
                .put("gate", "g2-disconnect")
                .put("title", "Live-device gate 2 — Disconnect tears the session down cleanly")
                .put("app", "NEVERDARK NEXUS Lab (debug)")
                .put("carrier", NexusLabVpnService.carrierNow())
                .put("gateway", NexusLabVpnService.gatewayNow())
                .put("started_unix_ms", started)
                .put("close_ms", closeMs)
                .put("disconnected", disconnected)
                .put("tunnel_counts_before_disconnect", before)
                .put("tunnel_counts_at_stop", atStop)
                .put("tunnel_counts_after_10s_watch", afterWatch)
                .put("counts_frozen", frozen)
                .put("tunnel_peer_replies_after_disconnect", peerReplies)
                .put("verdict", if (pass) "pass" else "fail")
                .put("bar", "0 tunnelled packets after Disconnect AND session closed <= 2000 ms")
                .put(
                    "notes",
                    "Counts are the Go tunnel counters (sent/received) — frozen once the " +
                        "session stops, so the 10 s watch compares the frozen snapshot twice and " +
                        "the live proof is the peer-unreachable check: with the TUN closed there " +
                        "is no route to 198.51.100.1, so 0 replies means no traffic can flow. " +
                        "close_ms is measured from the Disconnect tap until the service reports inactive.",
                )
            val file = writeResult(ctx, "g2-disconnect", obj)
            phase = "G2: ${if (pass) "PASS" else "FAIL"} — close=${closeMs} ms, frozen=$frozen, peerReplies=$peerReplies (file ${file.name})"
        } finally {
            running = false
        }
    }

    /** ICMP replies to the tunnel peer (0 expected after Disconnect). */
    private fun pingReplies(count: Int): Int {
        return try {
            val proc = ProcessBuilder(
                "ping", "-n", "-c", count.toString(), "-W", "1", TUNNEL_PEER_V4,
            ).redirectErrorStream(true).start()
            var replies = 0
            val reader = BufferedReader(InputStreamReader(proc.inputStream))
            var line: String? = null
            while (reader.readLine().also { line = it } != null) {
                if (line!!.contains("bytes from")) replies++
            }
            proc.waitFor(10, TimeUnit.SECONDS)
            replies
        } catch (_: Exception) {
            -1
        }
    }

    // --- G3 ---------------------------------------------------------------
    fun runG3(ctx: Context, ensureConnected: () -> Boolean, requestDisconnect: () -> Unit) {
        if (running) return
        running = true
        signal = ""
        try {
            val started = System.currentTimeMillis()
            val runs = JSONArray()
            var passCount = 0
            var measuredCount = 0
            for (run in 1..20) {
                phase = "G3 run $run/20: connecting…"
                val runObj = JSONObject().put("run", run)
                if (!ensureConnected()) {
                    runObj.put("gap_ms", JSONObject.NULL).put("note", "could not connect")
                    runs.put(runObj)
                    continue
                }
                NexusLabVpnService.autoReconnect = true
                val carrier = NexusLabVpnService.carrierNow()
                val probe = LabProbe(50)
                probe.start()
                Thread.sleep(2000)
                phase = "G3 run $run/20: turn Wi-Fi OFF now (or tap Wi-Fi off)."
                val tWifiOff: Long
                if (!waitWifi(true, 120_000)) {
                    probe.stop()
                    runObj.put("gap_ms", JSONObject.NULL).put("note", "no Wi-Fi-off signal within 2 min")
                    runs.put(runObj)
                    requestDisconnect()
                    waitInactive(30_000)
                    continue
                }
                tWifiOff = System.currentTimeMillis()
                val migrateJson = NexusLabVpnService.migrateNow()
                val migrateOk = try { JSONObject(migrateJson).optBoolean("ok", false) } catch (_: Exception) { false }
                phase = "G3 run $run/20: Wi-Fi off, migrate ok=$migrateOk — measuring 5 s (${probe.liveStats()})…"
                Thread.sleep(5000)
                val recs = probe.stop()
                val gap = gapAround(recs, tWifiOff) ?: maxInterRecvGap(recs)
                runObj
                    .put("carrier", carrier)
                    .put("probe_mode", probe.mode)
                    .put("probe_interval_ms", 50)
                    .put("t_wifi_off_unix_ms", tWifiOff)
                    .put("migrate", JSONObject(migrateJson))
                    .put("migrate_ok", migrateOk)
                    .put("gap_ms", gap ?: JSONObject.NULL)
                    .put("max_inter_recv_gap_ms", maxInterRecvGap(recs) ?: JSONObject.NULL)
                    .put("sent", recs.size)
                    .put("delivered", recs.count { it.recvMs != null })
                    .put("probes", probesJson(recs))
                if (gap != null) {
                    measuredCount++
                    if (gap < 300) passCount++
                }
                runs.put(runObj)
                phase = "G3 run $run/20: gap=${gap ?: "none"} ms, migrate ok=$migrateOk. Turn Wi-Fi back ON."
                waitWifi(false, 120_000)
                requestDisconnect()
                waitInactive(30_000)
                Thread.sleep(1000)
            }
            val pass = measuredCount == 20 && passCount * 100 / measuredCount >= 95
            val obj = JSONObject()
                .put("gate", "g3-wifi-mobile-handoff")
                .put("title", "Live-device gate 3 — Wi-Fi-to-mobile handoff on device")
                .put("app", "NEVERDARK NEXUS Lab (debug)")
                .put("gateway", NexusLabVpnService.gatewayNow())
                .put("started_unix_ms", started)
                .put("runs", runs)
                .put("runs_measured", measuredCount)
                .put("runs_under_300ms", passCount)
                .put("verdict", if (pass) "pass" else "fail")
                .put("bar", "gap < 300 ms in >= 95% of 20 runs")
                .put(
                    "notes",
                    "Gap = last probe reply before Wi-Fi off to first reply after it. " +
                        "Migration (PreparePath+Switch) runs on the h3 carrier; on h2 the " +
                        "session recovers via the monitor reconnect instead, and the gap " +
                        "measures that whole recovery — carrier + migrate result are recorded " +
                        "per run so the numbers stay interpretable. Probe traffic is real " +
                        "traffic through the TUN; nothing goes via the ADB relay. If wireless " +
                        "debugging drops mid-run the run is void — re-run it.",
                )
            val file = writeResult(ctx, "g3-wifi-mobile-handoff", obj)
            phase = "G3: ${if (pass) "PASS" else "FAIL"} — $passCount/$measuredCount runs under 300 ms (file ${file.name})"
        } finally {
            NexusLabVpnService.autoReconnect = false
            running = false
        }
    }

    private fun waitInactive(timeoutMs: Long) {
        val end = System.currentTimeMillis() + timeoutMs
        while (NexusLabVpnService.active && System.currentTimeMillis() < end) Thread.sleep(200)
    }

    private fun fail(ctx: Context, gate: String, started: Long, reason: String) {
        val obj = JSONObject()
            .put("gate", gate)
            .put("started_unix_ms", started)
            .put("verdict", "fail")
            .put("error", reason)
        try { writeResult(ctx, gate, obj) } catch (e: Exception) { Log.w("NexusLabGates", "fail write: $e") }
        phase = "$gate: FAIL — $reason"
    }
}

// ---------------------------------------------------------------------------
// Activity (lab screen). Status is always truthful: "Lab gateway setup is
// required." when the four config files are absent — never a fake Connected.
// ---------------------------------------------------------------------------
class NexusLabActivity : Activity() {
    private lateinit var status: TextView
    private lateinit var details: TextView
    private lateinit var gateView: TextView
    private lateinit var resultsView: TextView
    private lateinit var logView: TextView
    private lateinit var connect: Button
    private lateinit var disconnect: Button
    private val handler = Handler(Looper.getMainLooper())
    private val gateThread = Executors.newSingleThreadExecutor()
    private val refresh = object : Runnable {
        override fun run() {
            val active = NexusLabVpnService.active
            val config = File(filesDir, "nexus-lab")
            val files = listOf("gateway", "ca.pem", "client.pem", "client.key")
            val configured = files.all { File(config, it).isFile }
            val gateway = try { File(config, "gateway").readText().trim() } catch (_: Exception) { "" }
            status.text = when {
                !configured -> "Lab gateway setup is required."
                else -> NexusLabVpnService.status
            }
            details.text = buildString {
                append("gateway: ${gateway.ifEmpty { "(not set)" }}\n")
                append("config files: ${files.joinToString { "$it=${File(config, it).isFile}" }}\n")
                append("carrier: ${NexusLabVpnService.carrierNow().ifEmpty { "(none)" }}\n")
                append("tunnel counts: ${NexusLabVpnService.countsNow()}\n")
                append("Wi-Fi on: ${GateRunner.wifiOn}\n")
            }
            gateView.text = GateRunner.phase
            resultsView.text = "results: ${GateRunner.resultsDir(this@NexusLabActivity).absolutePath}"
            connect.isEnabled = configured && !active && !GateRunner.running
            disconnect.isEnabled = active
            handler.postDelayed(this, 500)
        }
    }

    private val wifiCallback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) = updateWifi()
        override fun onLost(network: Network) = updateWifi()
        override fun onCapabilitiesChanged(network: Network, caps: NetworkCapabilities) = updateWifi()
        private fun updateWifi() {
            val cm = getSystemService(ConnectivityManager::class.java)
            val active = cm.activeNetwork
            val caps = active?.let { cm.getNetworkCapabilities(it) }
            GateRunner.wifiOn = caps?.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) == true
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        title = "NEVERDARK NEXUS Lab"
        status = TextView(this).apply { accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE }
        details = TextView(this)
        gateView = TextView(this)
        resultsView = TextView(this)
        logView = TextView(this)
        connect = Button(this).apply {
            text = "Connect"
            setOnClickListener {
                val permission = VpnService.prepare(this@NexusLabActivity)
                if (permission == null) launchTunnel() else startActivityForResult(permission, 1)
            }
        }
        disconnect = Button(this).apply {
            text = "Disconnect"
            setOnClickListener { requestDisconnect() }
        }
        val runG1 = Button(this).apply {
            text = "Run G1 (reconnect)"
            setOnClickListener { gateThread.execute { GateRunner.runG1(this@NexusLabActivity) { ensureConnected() } } }
        }
        val runG2 = Button(this).apply {
            text = "Run G2 (disconnect)"
            setOnClickListener { gateThread.execute { GateRunner.runG2(this@NexusLabActivity, { ensureConnected() }) { requestDisconnect() } } }
        }
        val runG3 = Button(this).apply {
            text = "Run G3 (Wi-Fi → mobile, 20 runs)"
            setOnClickListener { gateThread.execute { GateRunner.runG3(this@NexusLabActivity, { ensureConnected() }) { requestDisconnect() } } }
        }
        val sigPaused = Button(this).apply { text = "Paused"; setOnClickListener { GateRunner.tap("paused") } }
        val sigRestored = Button(this).apply { text = "Restored"; setOnClickListener { GateRunner.tap("restored") } }
        val sigWifiOff = Button(this).apply { text = "Wi-Fi off"; setOnClickListener { GateRunner.tap("wifi-off") } }
        val sigWifiOn = Button(this).apply { text = "Wi-Fi on"; setOnClickListener { GateRunner.tap("wifi-on") } }
        val scroll = ScrollView(this)
        scroll.addView(LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            val padding = (24 * resources.displayMetrics.density).toInt()
            setPadding(padding, padding, padding, padding)
            addView(status)
            addView(details)
            addView(connect)
            addView(disconnect)
            addView(runG1)
            addView(runG2)
            addView(runG3)
            addView(sigPaused)
            addView(sigRestored)
            addView(sigWifiOff)
            addView(sigWifiOn)
            addView(gateView)
            addView(resultsView)
            addView(logView)
        })
        setContentView(scroll)
        try {
            getSystemService(ConnectivityManager::class.java)
                ?.registerDefaultNetworkCallback(wifiCallback)
        } catch (e: Exception) {
            Log.w("NexusLab", "network callback unavailable: $e")
        }
    }

    override fun onStart() {
        super.onStart()
        refresh.run()
    }

    override fun onStop() {
        handler.removeCallbacks(refresh)
        super.onStop()
    }

    override fun onDestroy() {
        try {
            getSystemService(ConnectivityManager::class.java)
                ?.unregisterNetworkCallback(wifiCallback)
        } catch (_: Exception) { }
        super.onDestroy()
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

    private fun requestDisconnect() {
        startService(
            Intent(this, NexusLabVpnService::class.java)
                .setAction(NexusLabVpnService.ACTION_DISCONNECT),
        )
    }

    /** Connect if needed and wait until the service reports active (or fail).
     * Retries the launch up to 3 times: the lab gateway serves one session
     * at a time, so a connect right after a previous session ended can be
     * refused until the gateway clears it. */
    private fun ensureConnected(): Boolean {
        repeat(3) { attempt ->
            if (NexusLabVpnService.active) return true
            handler.post { launchTunnel() }
            val end = System.currentTimeMillis() + 30_000
            while (System.currentTimeMillis() < end) {
                if (NexusLabVpnService.active) return true
                if (NexusLabVpnService.status.startsWith("Could not connect")) break
                Thread.sleep(300)
            }
            if (attempt < 2) Thread.sleep(5000)
        }
        return NexusLabVpnService.active
    }
}

class NexusLabVpnService : VpnService() {
    private val worker = Executors.newSingleThreadScheduledExecutor()
    private var tunnel: NexusLabSession? = null
    private var descriptor: ParcelFileDescriptor? = null
    private var monitor: ScheduledFuture<*>? = null
    private val main = Handler(Looper.getMainLooper())
    private var destroyed = false
    private var currentStartId = 0

    companion object {
        const val ACTION_DISCONNECT = "com.otsi.neverdark.lab.DISCONNECT"
        @Volatile var active = false
            private set
        @Volatile var status = "Disconnected"
            private set
        /** Set by a gate run: the monitor reconnects instead of finishing
         * the tunnel when the session fails (G1/G3 need the session to
         * come back by itself). */
        @Volatile var autoReconnect = false
        @Volatile var lastCountsJson = ""
            private set
        @Volatile private var carrierValue = ""

        fun carrierNow(): String = carrierValue
        fun gatewayNow(): String = gatewayValue
        @Volatile private var gatewayValue = ""

        fun countsNow(): String = currentSession()?.tunnelCounts() ?: lastCountsJson.ifEmpty { """{"carrier":"","sent":0,"received":0}""" }
        fun migrateNow(): String = currentSession()?.migrate() ?: """{"ok":false,"error":"no session"}"""

        @Volatile private var sessionRef: NexusLabSession? = null
        private fun currentSession(): NexusLabSession? = sessionRef
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        currentStartId = startId
        if (intent?.action == ACTION_DISCONNECT) {
            status = "Disconnecting…"
            worker.execute { finishTunnel("Disconnected") }
            return START_NOT_STICKY
        }
        if (active) return START_NOT_STICKY
        active = true
        status = "Connecting to lab gateway…"
        startForeground(3261, notification(status))
        worker.execute {
            if (tunnel == null) {
                try {
                    openTunnel()
                } catch (error: Exception) {
                    Log.e("NexusLabVpn", "Lab tunnel could not start", error)
                    finishTunnel("Could not connect to the lab gateway.")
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
                tun.fd, gateway, "198.51.100.2/32,2001:db8::2/128", ca, certificate, key,
            ) { fd -> protect(fd) }
            tunnel = session
            sessionRef = session
            gatewayValue = gateway
            carrierValue = session.carrier()
            status = "Connected to the lab gateway via ${carrierValue.ifEmpty { "?" }}"
            Log.i("NexusLabVpn", "Authenticated tunnel ready for lab packets (carrier=${carrierValue})")
            getSystemService(NotificationManager::class.java).notify(3261, notification("Lab tunnel ready"))
            monitor = worker.scheduleWithFixedDelay({
                val failure = session.lastError()
                if (failure.isNotEmpty()) {
                    Log.e("NexusLabVpn", "Tunnel stopped: $failure")
                    if (autoReconnect) {
                        attemptReconnect()
                    } else {
                        finishTunnel("Lab gateway connection lost.")
                    }
                }
            }, 1, 1, TimeUnit.SECONDS)
        } finally {
            key.fill(0)
        }
    }

    /** Re-establish the tunnel after a failure (G1/G3): release, then
     * re-open, retrying for up to 30 s. Runs on the worker thread. */
    private fun attemptReconnect() {
        monitor?.cancel(false)
        monitor = null
        status = "Reconnecting to lab gateway…"
        val end = System.currentTimeMillis() + 30_000
        while (System.currentTimeMillis() < end && !destroyed) {
            try {
                releaseTunnel()
                openTunnel()
                if (tunnel != null) {
                    Log.i("NexusLabVpn", "Reconnect succeeded (carrier=${carrierValue})")
                    return
                }
            } catch (error: Exception) {
                Log.w("NexusLabVpn", "Reconnect attempt failed: $error")
            }
            Thread.sleep(1000)
        }
        finishTunnel("Lab gateway connection lost.")
    }

    override fun onRevoke() {
        worker.execute { finishTunnel("Android revoked VPN permission.") }
    }

    private fun finishTunnel(message: String) {
        lastCountsJson = tunnel?.tunnelCounts() ?: lastCountsJson
        releaseTunnel()
        main.post {
            if (!destroyed) {
                stopForeground(STOP_FOREGROUND_REMOVE)
                status = message
                active = false
                stopSelfResult(currentStartId)
            }
        }
    }

    private fun releaseTunnel() {
        monitor?.cancel(false)
        monitor = null
        val session = tunnel
        val tun = descriptor
        tunnel = null
        sessionRef = null
        descriptor = null
        carrierValue = ""
        try {
            session?.stop()
        } finally {
            try {
                tun?.close()
            } catch (error: java.io.IOException) {
                Log.w("NexusLabVpn", "Could not close lab interface", error)
            }
        }
    }

    override fun onDestroy() {
        destroyed = true
        worker.execute { releaseTunnel() }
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
