package com.wearless.app.proxy

import android.content.Context
import com.wearless.app.link.AndroidLinkHandle
import com.wearless.bonding.proxy.ProxyCache
import com.wearless.bonding.proxy.ProxyExit
import com.wearless.bonding.proxy.ProxyValidation
import com.wearless.bonding.proxy.ProxyValidator
import java.io.File
import java.net.HttpURLConnection
import java.net.InetSocketAddress
import java.net.Socket
import java.net.URL

/**
 * Android glue for the Proxifly exit pool: real HTTP fetch of the community
 * list, real socket validation bound to the chosen link, and an on-disk
 * offline pre-download cache (app-private dir, no permissions needed).
 */
class ProxiflyManager(context: Context) {

    private val appContext = context.applicationContext
    private val cacheDir = File(appContext.filesDir, "proxy-cache").apply { mkdirs() }

    val cache = ProxyCache(object : ProxyCache.Store {
        override fun write(key: String, data: String) {
            File(cacheDir, key).writeText(data)
        }

        override fun read(key: String): String? {
            val f = File(cacheDir, key)
            return if (f.exists()) f.readText() else null
        }
    })

    /** Real fetch of the Proxifly free/community list. Returns null on failure — never fake data. */
    fun fetchList(urlString: String): List<ProxyExit>? {
        return try {
        val conn = URL(urlString).openConnection() as HttpURLConnection
        conn.connectTimeout = 10_000
        conn.readTimeout = 15_000
        try {
            if (conn.responseCode != 200) return null
            val body = conn.inputStream.bufferedReader().use { it.readText() }
            val exits = com.wearless.bonding.proxy.ProxiflyParser.parse(body)
            exits.ifEmpty { null }
        } finally {
            conn.disconnect()
        }
        } catch (_: Exception) {
            null
        }
    }

    /** Save to the offline pre-download cache after a successful fetch. */
    fun preDownload(urlString: String): List<ProxyExit>? {
        val exits = fetchList(urlString) ?: return null
        cache.save(exits, System.currentTimeMillis(), "proxifly")
        return exits
    }

    /** Load the last pre-downloaded list for offline use. */
    fun loadCached(): List<ProxyExit> = cache.load()?.exits ?: emptyList()

    /**
     * Real validator: TCP connect to the proxy host:port through the given
     * link (Network.bindSocket so the probe follows the physical path), then
     * an HTTP CONNECT attempt for http proxies. Latency is measured.
     */
    fun socketValidator(link: AndroidLinkHandle?): ProxyValidator = ProxyValidator { exit ->
        val start = System.currentTimeMillis()
        val socket = Socket()
        try {
            link?.bindSocket(socket) // bind to the physical network before connect
            socket.tcpNoDelay = true
            socket.connect(InetSocketAddress(exit.host, exit.port), 5_000)
            val latency = System.currentTimeMillis() - start
            // Extra check for http: send a minimal CONNECT and expect an HTTP status line.
            if (exit.protocol == "http") {
                socket.getOutputStream().apply {
                    write("CONNECT connectivitycheck.gstatic.com:443 HTTP/1.1\r\nHost: connectivitycheck.gstatic.com:443\r\n\r\n".toByteArray())
                    flush()
                }
                val reader = socket.getInputStream().bufferedReader()
                val statusLine = reader.readLine() ?: throw java.io.IOException("no status line")
                if (!statusLine.startsWith("HTTP/")) throw java.io.IOException("not a proxy: $statusLine")
            }
            ProxyValidation.Ok(latency)
        } catch (e: Exception) {
            ProxyValidation.Failed(e.javaClass.simpleName + ": " + (e.message ?: ""))
        } finally {
            try { socket.close() } catch (_: Exception) {}
        }
    }

    companion object {
        // Proxifly free community list endpoints (documented public API).
        val LIST_URLS = listOf(
            "https://api.proxifly.dev/proxy?protocol=http&quantity=20&format=json",
            "https://api.proxifly.dev/proxy?format=text",
            "https://raw.githubusercontent.com/proxifly/free-proxy-list/main/proxies/protocols/http/data.json",
        )
    }
}
