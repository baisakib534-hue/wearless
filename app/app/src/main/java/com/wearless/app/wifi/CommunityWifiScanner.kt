package com.wearless.app.wifi

import android.content.Context
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.net.wifi.WifiManager
import com.wearless.bonding.wifi.CommunityWifiDetector
import com.wearless.bonding.wifi.CommunityWifiDetector.PortalStatus
import com.wearless.bonding.wifi.CommunityWifiDetector.WifiAssessment
import java.net.HttpURLConnection
import java.net.URL

/**
 * Android glue for free/community Wi-Fi auto-detect + captive portal handling.
 * SSID from WifiManager.connectionInfo; portal probe = real GET of a
 * generate_204 endpoint with redirects followed (a portal answers 200 HTML
 * instead of the 204).
 */
class CommunityWifiScanner(context: Context) {

    private val appContext = context.applicationContext

    /** Current SSID or null. Requires location permission on API 29+; returns null when unavailable. */
    fun currentSsid(): String? = try {
        @Suppress("DEPRECATION")
        val info = (appContext.getSystemService(Context.WIFI_SERVICE) as WifiManager).connectionInfo
        val ssid = info?.ssid?.removeSurrounding("\"")
        if (ssid == null || ssid == "<unknown ssid>" || ssid.isBlank()) null else ssid
    } catch (_: Exception) {
        null
    }

    /** True when the device currently has a Wi-Fi transport network. */
    fun onWifi(): Boolean {
        val cm = appContext.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
        val net = cm.activeNetwork ?: return false
        val caps = cm.getNetworkCapabilities(net) ?: return false
        return caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)
    }

    /**
     * Real captive-portal probe against a generate_204 endpoint, HTTP (not
     * HTTPS) so the portal can intercept. Returns [PortalStatus] — never a
     * fabricated ONLINE.
     */
    fun probePortal(): PortalStatus = try {
        val conn = URL(PROBE_URL).openConnection() as HttpURLConnection
        conn.instanceFollowRedirects = false
        conn.connectTimeout = 5_000
        conn.readTimeout = 5_000
        try {
            val code = conn.responseCode
            val body = conn.inputStream?.use { it.readBytes().size } ?: 0
            CommunityWifiDetector.classifyProbe(code, body)
        } finally {
            conn.disconnect()
        }
    } catch (_: Exception) {
        PortalStatus.PROBE_FAILED
    }

    fun assess(): WifiAssessment {
        val ssid = if (onWifi()) currentSsid() else null
        val portal = if (onWifi()) probePortal() else PortalStatus.PROBE_FAILED
        return CommunityWifiDetector.assess(ssid, portal)
    }

    companion object {
        // Standard Android/gateway 204 endpoints (no PII in the path).
        const val PROBE_URL = "http://connectivitycheck.gstatic.com/generate_204"
    }
}
