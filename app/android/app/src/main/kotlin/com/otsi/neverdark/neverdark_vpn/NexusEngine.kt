package com.otsi.neverdark.neverdark_vpn

import android.content.Context
import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.security.keystore.StrongBoxUnavailableException
import org.json.JSONObject
import transportmanager.NexusSigner
import transportmanager.Transportmanager
import java.io.ByteArrayInputStream
import java.net.HttpURLConnection
import java.net.InetAddress
import java.net.URL
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.PrivateKey
import java.security.Signature
import java.security.cert.CertificateFactory
import java.security.cert.X509Certificate
import java.security.spec.ECGenParameterSpec

/**
 * NEXUS client identity and configuration. Everything here is behind a flag that
 * defaults to OFF; with the flag off the app behaves exactly as before.
 *
 * The device private key is generated inside the Android Keystore (StrongBox when
 * the phone has it) and never leaves it. Go only receives the public key and asks
 * Keystore to sign digests.
 */
object NexusEngine {
    private const val PREFS = "neverdark_nexus"
    private const val ALIAS = "neverdark_nexus_device_v1"
    private const val EXPIRY_MARGIN_MS = 60_000L

    class Ready(
        val gateway: String,
        val gatewayCa: ByteArray,
        val certPem: ByteArray,
        val assignedIp: String,
    ) {
        /** Host part of "host:port"; provisioning only accepts IP literals for now. */
        val gatewayHost: String get() = gateway.substringBeforeLast(':')
    }

    private fun prefs(ctx: Context) = ctx.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    fun isEnabled(ctx: Context): Boolean = prefs(ctx).getBoolean("enabled", false)

    fun setEnabled(ctx: Context, enabled: Boolean) {
        prefs(ctx).edit().putBoolean("enabled", enabled).apply()
    }

    fun carrierMode(ctx: Context): String = prefs(ctx).getString("carrierMode", "auto") ?: "auto"

    fun setCarrierMode(ctx: Context, mode: String) {
        prefs(ctx).edit().putString("carrierMode", mode).apply()
    }

    fun updateEndpoints(ctx: Context, gateway: String, gatewayCa: String?, endpoints: String?) {
        val ed = prefs(ctx).edit()
        if (gateway.isNotBlank()) ed.putString("gateway", gateway)
        if (!gatewayCa.isNullOrBlank()) ed.putString("gatewayCa", gatewayCa)
        if (!endpoints.isNullOrBlank()) ed.putString("endpoints", endpoints)
        ed.apply()
    }

    fun storeLabProvisioned(ctx: Context, gateway: String, gatewayCa: String, certPem: String, assignedIp: String) {
        val x509 = CertificateFactory.getInstance("X.509")
            .generateCertificate(ByteArrayInputStream(certPem.toByteArray())) as X509Certificate
        prefs(ctx).edit()
            .putBoolean("enabled", true)
            .putString("gateway", gateway)
            .putString("gatewayCa", gatewayCa)
            .putString("cert", certPem)
            .putString("assignedIp", assignedIp)
            .putLong("issuedAt", x509.notBefore.time)
            .putLong("notAfter", x509.notAfter.time)
            .apply()
    }

    /** Hardware-backed ECDSA P-256 signer over the Keystore key. */
    class KeystoreSigner : NexusSigner {
        override fun publicKeyDER(): ByteArray {
            val ks = ensureKey()
            return ks.getCertificate(ALIAS).publicKey.encoded
        }

        override fun sign(digest: ByteArray?): ByteArray {
            require(digest != null && digest.isNotEmpty()) { "empty digest" }
            val ks = ensureKey()
            val key = ks.getKey(ALIAS, null) as PrivateKey
            val sig = Signature.getInstance("NONEwithECDSA")
            sig.initSign(key)
            sig.update(digest)
            return sig.sign()
        }
    }

    fun signer(): NexusSigner = KeystoreSigner()

    @Synchronized
    private fun ensureKey(): KeyStore {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        if (ks.containsAlias(ALIAS)) return ks
        fun spec(strongBox: Boolean): KeyGenParameterSpec {
            val b = KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_SIGN)
                .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
                .setDigests(KeyProperties.DIGEST_NONE, KeyProperties.DIGEST_SHA256)
            if (strongBox && Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) b.setIsStrongBoxBacked(true)
            return b.build()
        }
        val gen = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, "AndroidKeyStore")
        try {
            gen.initialize(spec(strongBox = true))
            gen.generateKeyPair()
        } catch (_: StrongBoxUnavailableException) {
            gen.initialize(spec(strongBox = false))
            gen.generateKeyPair()
        } catch (_: Throwable) {
            // Some devices throw a generic ProviderException when StrongBox is missing.
            gen.initialize(spec(strongBox = false))
            gen.generateKeyPair()
        }
        return ks
    }

    /** A usable configuration only if the flag is on and the certificate is still valid. */
    fun loadReady(ctx: Context): Ready? {
        if (!isEnabled(ctx)) return null
        val p = prefs(ctx)
        val gateway = p.getString("gateway", "") ?: ""
        val ca = p.getString("gatewayCa", "") ?: ""
        val cert = p.getString("cert", "") ?: ""
        val ip = p.getString("assignedIp", "") ?: ""
        val notAfter = p.getLong("notAfter", 0L)
        if (gateway.isBlank() || ca.isBlank() || cert.isBlank() || ip.isBlank()) return null
        if (System.currentTimeMillis() + EXPIRY_MARGIN_MS >= notAfter) return null
        return Ready(gateway, ca.toByteArray(), cert.toByteArray(), ip)
    }

    /** True when the stored certificate is past half of its life or missing. */
    fun needsRenewal(ctx: Context): Boolean {
        val p = prefs(ctx)
        val notAfter = p.getLong("notAfter", 0L)
        val issuedAt = p.getLong("issuedAt", 0L)
        if (notAfter == 0L || issuedAt == 0L) return true
        return System.currentTimeMillis() >= issuedAt + (notAfter - issuedAt) / 2
    }

    /**
     * Requests a 24 h device certificate from the existing NEVERDARK control plane.
     * Returns null on success or a short error string. Blocking: call off the main thread.
     */
    fun provision(ctx: Context, baseUrl: String, accountKey: String, deviceId: String): String? {
        return try {
            val csr = Transportmanager.nexusCreateCSR(signer(), "nexus-" + deviceId.take(12))
            val body = JSONObject().put("deviceId", deviceId).put("csrPem", String(csr)).toString()
            val conn = (URL(baseUrl.trimEnd('/') + "/v1/nexus/devices/register").openConnection() as HttpURLConnection).apply {
                connectTimeout = 10_000
                readTimeout = 15_000
                requestMethod = "POST"
                doOutput = true
                setRequestProperty("Content-Type", "application/json")
                setRequestProperty("X-Account-Key", accountKey)
            }
            try {
                conn.outputStream.use { it.write(body.toByteArray()) }
                val code = conn.responseCode
                val text = (if (code in 200..299) conn.inputStream else conn.errorStream)
                    ?.bufferedReader()?.use { it.readText() } ?: ""
                if (code !in 200..299) return "register failed (HTTP $code)"
                val o = JSONObject(text)
                if (!o.optBoolean("nexusEnabled", false)) return "NEXUS is not enabled by the server"
                val gateway = o.optString("gateway", "")
                val host = gateway.substringBeforeLast(':', "")
                if (host.isEmpty() || !isIpLiteral(host)) return "gateway must be an IP:port"
                val gatewayCa = o.optString("gatewayCaPem", "")
                val certPem = o.optString("deviceCertPem", "")
                val ip = o.optString("assignedIp", "")
                if (gatewayCa.isBlank() || certPem.isBlank() || ip.isBlank()) return "incomplete register response"
                val x509 = CertificateFactory.getInstance("X.509")
                    .generateCertificate(ByteArrayInputStream(certPem.toByteArray())) as X509Certificate
                prefs(ctx).edit()
                    .putString("gateway", gateway)
                    .putString("gatewayCa", gatewayCa)
                    .putString("cert", certPem)
                    .putString("assignedIp", ip)
                    .putLong("issuedAt", x509.notBefore.time)
                    .putLong("notAfter", x509.notAfter.time)
                    .apply()
                null
            } finally {
                conn.disconnect()
            }
        } catch (t: Throwable) {
            t.localizedMessage ?: "provisioning error"
        }
    }

    private fun isIpLiteral(host: String): Boolean {
        val v4 = Regex("^(\\d{1,3}\\.){3}\\d{1,3}$").matches(host)
        return v4 && runCatching { InetAddress.getByName(host) }.isSuccess
    }
}
