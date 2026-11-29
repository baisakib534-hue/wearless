package com.wearless.bonding.proxy

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/**
 * Parses Proxifly free/community proxy lists.
 *
 * Supported input shapes (all observed in Proxifly's free API / raw lists):
 *  1. JSON array of objects: {"ip": "...", "port": 8080, "protocols": ["http","socks5"], "country": "US"}
 *  2. Current Proxifly API objects: {"protocol": "http", "ip": "...", "port": 3128, "geolocation": {"country": "US"}}
 *  3. Raw text lines: "protocol://host:port" or "host:port" (defaults to http).
 * Unknown/malformed entries are skipped, never repaired or invented.
 */
object ProxiflyParser {

    fun parse(text: String, source: String = "proxifly"): List<ProxyExit> {
        val trimmed = text.trim()
        return if (trimmed.startsWith("[")) parseJson(trimmed, source)
        else parseLines(trimmed, source)
    }

    private fun parseJson(text: String, source: String): List<ProxyExit> {
        val root = try {
            Json.parseToJsonElement(text)
        } catch (_: Exception) {
            return emptyList()
        }
        val arr = (root as? JsonArray) ?: return emptyList()
        val out = ArrayList<ProxyExit>()
        for (el in arr) {
            val obj = el as? JsonObject ?: continue
            val host = obj["ip"]?.jsonPrimitive?.content ?: continue
            val port = obj["port"]?.jsonPrimitive?.content?.toIntOrNull() ?: continue
            val protocols = obj["protocols"]?.jsonArray
                ?.mapNotNull { (it as? kotlinx.serialization.json.JsonPrimitive)?.content?.lowercase() }
                ?: obj["protocol"]?.jsonPrimitive?.content?.lowercase()?.let { listOf(it) }
                ?: listOf("http")
            val country = obj["country"]?.jsonPrimitive?.content
                ?: (obj["geolocation"] as? JsonObject)?.get("country")?.jsonPrimitive?.content
            for (p in protocols.distinct()) {
                val e = ProxyExit(p, host, port, source, country?.ifBlank { null })
                if (e.isValidShape()) out.add(e)
            }
        }
        return out
    }

    private fun parseLines(text: String, source: String): List<ProxyExit> =
        text.lineSequence()
            .map { it.trim() }
            .filter { it.isNotEmpty() && !it.startsWith("#") }
            .mapNotNull { line ->
                val e = if (line.contains("://")) {
                    val scheme = line.substringBefore("://").lowercase()
                    val rest = line.substringAfter("://")
                    val host = rest.substringBeforeLast(':')
                    val port = rest.substringAfterLast(':').toIntOrNull()
                    if (host.isBlank() || port == null) null
                    else ProxyExit(scheme, host, port, source)
                } else {
                    val host = line.substringBeforeLast(':')
                    val port = line.substringAfterLast(':').toIntOrNull()
                    if (host.isBlank() || !host.contains('.') || port == null) null
                    else ProxyExit("http", host, port, source)
                }
                if (e?.isValidShape() == true) e else null
            }
            .toList()
}

/**
 * Offline pre-download/cache mode for the exit pool. Persists the last
 * successfully fetched list as JSON plus a fetch timestamp so the app can
 * pre-download on any connectivity and use the pool offline later.
 *
 * [Store] is platform-injected (file IO on Android, memory in tests).
 */
class ProxyCache(private val store: Store) {

    interface Store {
        fun write(key: String, data: String)
        fun read(key: String): String?
    }

    data class CachedList(val exits: List<ProxyExit>, val fetchedAtMs: Long, val source: String)

    fun save(exits: List<ProxyExit>, fetchedAtMs: Long, source: String) {
        if (exits.isEmpty()) return // never overwrite a good cache with emptiness
        val sb = StringBuilder("{\"fetchedAtMs\":").append(fetchedAtMs)
            .append(",\"source\":\"").append(source).append("\",\"exits\":[")
        exits.joinTo(sb, ",") { e ->
            "{\"protocol\":\"${e.protocol}\",\"ip\":\"${e.host}\",\"port\":${e.port}" +
                (e.countryCode?.let { ",\"country\":\"$it\"" } ?: "") + "}"
        }
        sb.append("]}")
        store.write(KEY, sb.toString())
    }

    fun load(): CachedList? {
        val text = store.read(KEY) ?: return null
        return try {
            val obj = Json.parseToJsonElement(text).jsonObject
            val fetchedAt = obj["fetchedAtMs"]?.jsonPrimitive?.content?.toLongOrNull() ?: return null
            val source = obj["source"]?.jsonPrimitive?.content ?: "cache"
            val exits = (obj["exits"] as? JsonArray)?.mapNotNull { el ->
                val o = el as? JsonObject ?: return@mapNotNull null
                val host = o["ip"]?.jsonPrimitive?.content ?: return@mapNotNull null
                val port = o["port"]?.jsonPrimitive?.content?.toIntOrNull() ?: return@mapNotNull null
                val proto = o["protocol"]?.jsonPrimitive?.content?.lowercase() ?: "http"
                ProxyExit(proto, host, port, source, o["country"]?.jsonPrimitive?.content)
            } ?: emptyList()
            if (exits.isEmpty()) null else CachedList(exits, fetchedAt, source)
        } catch (_: Exception) {
            null
        }
    }

    companion object {
        const val KEY = "proxifly-pool-cache.json"
    }
}
