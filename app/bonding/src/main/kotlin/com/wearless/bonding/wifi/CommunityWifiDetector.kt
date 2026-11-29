package com.wearless.bonding.wifi

/**
 * Free / community Wi-Fi auto-detection plus captive-portal handling.
 *
 * Honest-data rule: classification is derived ONLY from the inputs the caller
 * really observed (SSID, captive-portal probe outcome). "Unknown" is a valid
 * answer and is never upgraded to a guess.
 */
object CommunityWifiDetector {

    /** Well-known free/community SSID prefixes and names seen in BD/gateway contexts. */
    private val KNOWN_FREE_SSIDS = setOf(
        "link24", "govt wifi", "shikkhok", "shohoz wifi",
        "railway wifi", "airport free wifi", "free wifi", "public wifi",
    )

    enum class PortalStatus {
        /** Probe reached the real internet (204 from a known generate_204 URL). */
        ONLINE,
        /** Probe got a redirect / 200 HTML = captive portal interception. */
        CAPTIVE_PORTAL,
        /** Probe could not run (no radio / timeout). Unknown, not offline. */
        PROBE_FAILED,
    }

    data class WifiAssessment(
        val ssid: String?,
        val portalStatus: PortalStatus,
        /** True when SSID matches known free/community names. */
        val knownCommunitySsid: Boolean,
        /**
         * Whether this Wi-Fi is usable for bonding traffic right now.
         * A captive portal blocks direct traffic until the user signs in —
         * the app must prompt (open portal) before using this link.
         */
        val usableForBonding: Boolean,
        /** True when the user still needs to sign in through the portal. */
        val needsPortalLogin: Boolean,
    )

    fun assess(ssid: String?, portalStatus: PortalStatus): WifiAssessment {
        val clean = ssid?.trim()?.lowercase()
        val known = clean != null && KNOWN_FREE_SSIDS.any { clean == it || clean.startsWith(it) }
        val portal = portalStatus == PortalStatus.CAPTIVE_PORTAL
        return WifiAssessment(
            ssid = ssid?.ifBlank { null },
            portalStatus = portalStatus,
            knownCommunitySsid = known,
            usableForBonding = portalStatus == PortalStatus.ONLINE,
            needsPortalLogin = portal,
        )
    }

    /**
     * Route decision for a portal-locked community Wi-Fi: keep the link out of
     * the active set but keep probing it; other links carry traffic meanwhile.
     */
    fun bondingDecision(a: WifiAssessment): WifiDecision =
        if (a.usableForBonding) WifiDecision.INCLUDE_AS_PRIMARY
        else if (a.needsPortalLogin) WifiDecision.HOLD_PENDING_PORTAL_LOGIN
        else WifiDecision.HOLD_PROBE_UNKNOWN

    enum class WifiDecision { INCLUDE_AS_PRIMARY, HOLD_PENDING_PORTAL_LOGIN, HOLD_PROBE_UNKNOWN }

    /**
     * Classify a portal probe HTTP result. 204 => ONLINE. 200 with a body or a
     * 3xx redirect => CAPTIVE_PORTAL. Anything else => PROBE_FAILED.
     */
    fun classifyProbe(httpStatus: Int, bodyLength: Int): PortalStatus = when {
        httpStatus == 204 && bodyLength == 0 -> PortalStatus.ONLINE
        httpStatus == 200 || httpStatus in 300..399 -> PortalStatus.CAPTIVE_PORTAL
        else -> PortalStatus.PROBE_FAILED
    }
}
