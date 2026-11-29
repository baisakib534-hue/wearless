package com.wearless.bonding.wifi

import com.wearless.bonding.linkpolicy.BanglalinkLegPolicy
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class CommunityWifiDetectorTest {

    @Test
    fun probe204IsOnlineAndUsable() {
        val a = CommunityWifiDetector.assess("HomeWifi", CommunityWifiDetector.classifyProbe(204, 0))
        assertTrue(a.usableForBonding)
        assertFalse(a.needsPortalLogin)
        assertEquals(CommunityWifiDetector.WifiDecision.INCLUDE_AS_PRIMARY, CommunityWifiDetector.bondingDecision(a))
    }

    @Test
    fun probe200HtmlIsCaptivePortal() {
        val a = CommunityWifiDetector.assess("link24", CommunityWifiDetector.classifyProbe(200, 517))
        assertTrue(a.needsPortalLogin)
        assertFalse(a.usableForBonding)
        assertEquals(CommunityWifiDetector.WifiDecision.HOLD_PENDING_PORTAL_LOGIN, CommunityWifiDetector.bondingDecision(a))
        assertTrue(a.knownCommunitySsid) // "link24" is a known free SSID
    }

    @Test
    fun redirect302IsCaptivePortal() {
        assertEquals(
            CommunityWifiDetector.PortalStatus.CAPTIVE_PORTAL,
            CommunityWifiDetector.classifyProbe(302, 0),
        )
    }

    @Test
    fun probeTimeoutIsUnknownNotOffline() {
        val a = CommunityWifiDetector.assess(null, CommunityWifiDetector.PortalStatus.PROBE_FAILED)
        assertFalse(a.usableForBonding)
        assertFalse(a.needsPortalLogin)
        assertEquals(CommunityWifiDetector.WifiDecision.HOLD_PROBE_UNKNOWN, CommunityWifiDetector.bondingDecision(a))
        assertNull(a.ssid)
    }

    @Test
    fun unknownSsidIsNotGuessedAsCommunity() {
        val a = CommunityWifiDetector.assess("MyRouter", CommunityWifiDetector.PortalStatus.ONLINE)
        assertFalse(a.knownCommunitySsid)
    }
}

class BanglalinkLegPolicyTest {

    @Test
    fun banglalinkByNameIsFutureLowPriorityNotEligibleToday() {
        val a = BanglalinkLegPolicy.assess("Banglalink", null)
        assertTrue(a.isBanglalink)
        assertFalse(a.eligibleForScheduling)
        assertEquals(9, a.priority)
        assertTrue(a.intermittent)
        assertEquals(BanglalinkLegPolicy.Phase.FUTURE, a.phase)
    }

    @Test
    fun banglalinkByMccMncDetected() {
        val a = BanglalinkLegPolicy.assess(null, "47003")
        assertTrue(a.isBanglalink)
    }

    @Test
    fun otherCarrierIsCurrentAndEligible() {
        val a = BanglalinkLegPolicy.assess("Grameenphone", "47001")
        assertFalse(a.isBanglalink)
        assertTrue(a.eligibleForScheduling)
        assertEquals(BanglalinkLegPolicy.Phase.CURRENT, a.phase)
    }

    @Test
    fun unknownCarrierNotGuessed() {
        val a = BanglalinkLegPolicy.assess(null, null)
        assertFalse(a.isBanglalink)
        assertNull(a.operatorName)
        // Unknown carrier is not punished; it is treated as a normal leg.
        assertTrue(a.eligibleForScheduling)
    }
}
