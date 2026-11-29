package com.wearless.bonding.proxy

/**
 * One exit proxy in the rotating pool. Fields are only populated from a real
 * source (Proxifly list or manual entry); nothing is invented.
 */
data class ProxyExit(
    val protocol: String, // http | https | socks4 | socks5 (lowercase)
    val host: String,
    val port: Int,
    /** Where this entry came from: "proxifly", "cache", "manual". */
    val source: String,
    /** Country code when the source listed one, else null. Never guessed. */
    val countryCode: String? = null,
) {
    val id: String get() = "$protocol://$host:$port"

    fun isValidShape(): Boolean =
        host.isNotBlank() && host.contains('.') && port in 1..65535 &&
            protocol in setOf("http", "https", "socks4", "socks5")
}

/** Result of validating one exit against a real connection attempt. */
sealed class ProxyValidation {
    /** Socket connected (and optional payload check passed). Latency measured. */
    data class Ok(val latencyMs: Long) : ProxyValidation()

    /** Validation failed for a concrete reason. Never fabricated. */
    data class Failed(val reason: String) : ProxyValidation()
}

/**
 * Platform-provided validator. The Android app implements this with a real
 * socket connect (bound to the chosen link via Network.bindSocket) so
 * validation traffic follows the physical path it will actually use.
 */
fun interface ProxyValidator {
    suspend fun validate(exit: ProxyExit): ProxyValidation
}
