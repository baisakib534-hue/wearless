package com.wearless.bonding.proxy

import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/**
 * Rotating exit-proxy pool with validation and failure rotation.
 *
 * Rules (owner spec):
 * - OPTIONAL: pool disabled = empty exits, everything passes through direct.
 * - Every exit is validated before first use; only [ProxyValidation.Ok] exits
 *   are used. Failures rotate to the next exit and are cooldown-quarantined.
 * - Honest-data rule: usage/failure counters count only real events reported
 *   via [reportResult]. Nothing is estimated.
 */
class ExitProxyPool(
    private val validator: ProxyValidator,
    private val clock: () -> Long = { System.currentTimeMillis() },
    private val config: Config = Config(),
) {
    data class Config(
        val maxFailuresBeforeQuarantine: Int = 3,
        val quarantineMs: Long = 10 * 60_000L, // 10 min
        val revalidateIntervalMs: Long = 5 * 60_000L,
        val maxRotationAttempts: Int = 8,
    )

    enum class State { DISABLED, VALIDATING, READY, DEPLETED }

    data class PoolSnapshot(
        val state: State,
        val totalExits: Int,
        val validatedExits: Int,
        val quarantinedExits: Int,
        val currentExitId: String?,
        val rotations: Long,
        val isMeasured: Boolean,
    )

    private data class Entry(
        val exit: ProxyExit,
        var validated: Boolean = false,
        var latencyMs: Long? = null,
        var failures: Int = 0,
        var quarantinedUntil: Long = 0L,
        var lastValidatedAt: Long = 0L,
    )

    private val mutex = Mutex()
    private var entries: List<Entry> = emptyList()
    private var cursor: Int = -1
    private var rotations: Long = 0

    /** Install a candidate list (parsed from Proxifly or loaded from cache). */
    suspend fun install(exits: List<ProxyExit>) {
        mutex.withLock {
            entries = exits.filter { it.isValidShape() }.map { Entry(it) }
            cursor = -1
            rotations = 0
        }
    }

    fun isEnabled(): Boolean = entries.isNotEmpty()

    /**
     * Validate up to [Config.maxRotationAttempts] candidates (skipping those in
     * quarantine) and rotate to the first that passes. Returns the selected
     * exit or null when the pool is empty / disabled / fully quarantined.
     */
    suspend fun selectValidated(): ProxyExit? = mutex.withLock {
        if (entries.isEmpty()) return null
        val now = clock()
        var attempts = 0
        var idx = cursor
        val n = entries.size
        while (attempts < config.maxRotationAttempts && attempts < n) {
            idx = (idx + 1) % n
            val entry = entries[idx]
            attempts++
            if (entry.quarantinedUntil > now) continue
            val needsValidation = !entry.validated ||
                (now - entry.lastValidatedAt) > config.revalidateIntervalMs
            if (needsValidation) {
                // Validate outside the lock would re-order; pool ops are rare
                // and cheap, hold the lock across the probe for consistency.
                when (val v = validator.validate(entry.exit)) {
                    is ProxyValidation.Ok -> {
                        entry.validated = true
                        entry.latencyMs = v.latencyMs
                        entry.lastValidatedAt = now
                        entry.failures = 0
                    }
                    is ProxyValidation.Failed -> {
                        entry.failures++
                        entry.lastValidatedAt = now
                        if (entry.failures >= config.maxFailuresBeforeQuarantine) {
                            entry.quarantinedUntil = now + config.quarantineMs
                            entry.failures = 0
                        }
                        continue
                    }
                }
            }
            cursor = idx
            rotations++
            return entries[idx].exit
        }
        null
    }

    /** Report a real usage outcome for the current exit; failures rotate next select. */
    suspend fun reportResult(exitId: String, success: Boolean) = mutex.withLock {
        val idx = entries.indexOfFirst { it.exit.id == exitId }
        if (idx < 0) return@withLock
        val entry = entries[idx]
        if (success) {
            entry.failures = 0
        } else {
            entry.failures++
            entry.validated = false // force re-probe before reuse
            entry.lastValidatedAt = 0L
            if (entry.failures >= config.maxFailuresBeforeQuarantine) {
                entry.quarantinedUntil = clock() + config.quarantineMs
                entry.failures = 0
            }
        }
    }

    /** Best-effort immediate rotation after a failure, returning the next validated exit. */
    suspend fun rotateOnFailure(exitId: String): ProxyExit? {
        reportResult(exitId, success = false)
        return selectValidated()
    }

    fun snapshot(): PoolSnapshot = PoolSnapshot(
        state = when {
            entries.isEmpty() -> State.DISABLED
            entries.count { it.quarantinedUntil > clock() } == entries.size -> State.DEPLETED
            entries.any { it.validated } -> State.READY
            else -> State.VALIDATING
        },
        totalExits = entries.size,
        validatedExits = entries.count { it.validated },
        quarantinedExits = entries.count { it.quarantinedUntil > clock() },
        currentExitId = entries.getOrNull(cursor)?.exit?.id,
        rotations = rotations,
        isMeasured = rotations > 0 || entries.isNotEmpty(),
    )
}
