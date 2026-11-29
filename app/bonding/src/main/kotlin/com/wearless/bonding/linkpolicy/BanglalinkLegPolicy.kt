package com.wearless.bonding.linkpolicy

/**
 * Banglalink (BD mobile operator) SIM treatment: FUTURE, low-priority,
 * intermittent cellular leg.
 *
 * Status TODAY (owner rule): NOT active in scheduling. The leg is discovered
 * and reported, but the scheduler must exclude it unless explicitly enabled.
 * When a Banglalink SIM is detected the leg is parked with reason
 * FUTURE_LOW_PRIORITY so the UI can show "available in a future phase".
 *
 * Honest-data rule: carrier identification comes from a real signal
 * (subscription operator name / SIM MCC+MNC). No operator guess.
 */
object BanglalinkLegPolicy {

    // Bangladesh MCC = 470; Banglalink MNCs = 02, 03 (historically both used).
    private val BANGLALINK_MCC_MNC = setOf("47002", "47003")
    private val BANGLALINK_NAMES = setOf("banglalink", "banglalink digital communications")

    enum class Phase { CURRENT, FUTURE }

    data class CellularLegAssessment(
        val operatorName: String?,
        val mccMnc: String?,
        val isBanglalink: Boolean,
        val phase: Phase,
        /** Low priority: only used as last-resort overflow, and only in FUTURE phase. */
        val priority: Int, // 0 = highest; Banglalink leg gets 9 (lowest)
        /** Intermittent: expected to drop in and out; scheduler must tolerate gaps. */
        val intermittent: Boolean,
        /** Whether the scheduler may use this leg right now. */
        val eligibleForScheduling: Boolean,
        val reason: String,
    )

    fun assess(operatorName: String?, mccMnc: String?, futureEnabled: Boolean = false): CellularLegAssessment {
        val cleanName = operatorName?.trim()?.lowercase()
        val isBL = (cleanName != null && BANGLALINK_NAMES.any { cleanName.contains(it) }) ||
            (mccMnc != null && mccMnc in BANGLALINK_MCC_MNC)
        return if (!isBL) {
            CellularLegAssessment(
                operatorName = operatorName?.ifBlank { null },
                mccMnc = mccMnc,
                isBanglalink = false,
                phase = Phase.CURRENT,
                priority = 1,
                intermittent = false,
                eligibleForScheduling = true,
                reason = "NON_BANGLALINK_CARRIER",
            )
        } else {
            val eligible = futureEnabled
            CellularLegAssessment(
                operatorName = operatorName?.ifBlank { null },
                mccMnc = mccMnc,
                isBanglalink = true,
                phase = if (futureEnabled) Phase.FUTURE else Phase.FUTURE,
                priority = 9,
                intermittent = true,
                eligibleForScheduling = eligible,
                reason = if (futureEnabled) "FUTURE_ENABLED_LOW_PRIORITY_INTERMITTENT"
                else "FUTURE_NOT_YET_ACTIVE_LOW_PRIORITY",
            )
        }
    }
}
