package com.wearless.app.linkpolicy

import android.content.Context
import android.telephony.SubscriptionManager
import android.telephony.TelephonyManager
import com.wearless.bonding.linkpolicy.BanglalinkLegPolicy
import com.wearless.bonding.linkpolicy.BanglalinkLegPolicy.CellularLegAssessment

/**
 * Android glue: read the real SIM operator (SubscriptionManager /
 * TelephonyManager) and hand it to the bonding-module Banglalink policy.
 * Returns null when no SIM / no telephony (emulator default) — never a guess.
 */
class CellularLegReader(context: Context) {

    private val appContext = context.applicationContext

    fun read(): CellularLegAssessment? {
        return try {
        val sm = appContext.getSystemService(Context.TELEPHONY_SUBSCRIPTION_SERVICE) as? SubscriptionManager
        val tm = appContext.getSystemService(Context.TELEPHONY_SERVICE) as? TelephonyManager
        if (sm == null || tm == null) return null
        val sub = sm.activeSubscriptionInfoList?.firstOrNull() ?: return null
        val name = sm.activeSubscriptionInfoList.firstOrNull()?.carrierName?.toString()
            ?: tm.networkOperatorName
        val mccMnc = run {
            val id = sub.subscriptionId
            val smTm = tm.createForSubscriptionId(id)
            val mnc = smTm.simOperator
            mnc.ifBlank { null }
        }
        BanglalinkLegPolicy.assess(name?.takeIf { it.isNotBlank() }, mccMnc)
        } catch (_: SecurityException) {
            // Missing carrier privileges / permissions: report unknown, do not guess.
            null
        } catch (_: Exception) {
            null
        }
    }
}
