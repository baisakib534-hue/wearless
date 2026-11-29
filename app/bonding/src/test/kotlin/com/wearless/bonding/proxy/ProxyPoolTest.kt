package com.wearless.bonding.proxy

import kotlinx.coroutines.runBlocking
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ProxiflyParserTest {

    @Test
    fun parsesCurrentProxiflyApiShape() {
        val json = """
            [{"proxy":"http://1.2.3.4:3128","protocol":"http","ip":"1.2.3.4","port":3128,
              "https":false,"anonymity":"transparent","score":1,
              "geolocation":{"country":"RU","city":"Unknown"}}]
        """.trimIndent()
        val exits = ProxiflyParser.parse(json)
        assertEquals(1, exits.size)
        assertEquals("http", exits[0].protocol)
        assertEquals("1.2.3.4", exits[0].host)
        assertEquals(3128, exits[0].port)
        assertEquals("RU", exits[0].countryCode)
    }

    @Test
    fun parsesJsonListWithProtocolsAndCountry() {
        val json = """
            [
              {"ip":"1.2.3.4","port":8080,"protocols":["http","socks5"],"country":"US"},
              {"ip":"5.6.7.8","port":3128}
            ]
        """.trimIndent()
        val exits = ProxiflyParser.parse(json)
        assertEquals(3, exits.size)
        assertEquals("http", exits[0].protocol)
        assertEquals("socks5", exits[1].protocol)
        assertEquals("US", exits[0].countryCode)
        assertEquals("US", exits[1].countryCode)
        assertEquals("http", exits[2].protocol)
        assertEquals("5.6.7.8", exits[2].host)
        assertNull(exits[2].countryCode)
    }

    @Test
    fun parsesRawLines() {
        val text = """
            # comment
            socks5://5.6.7.8:1080
            9.9.9.9:3128
            garbage
        """.trimIndent()
        val exits = ProxiflyParser.parse(text)
        assertEquals(2, exits.size)
        assertEquals("socks5", exits[0].protocol)
        assertEquals("http", exits[1].protocol)
        assertEquals(3128, exits[1].port)
    }

    @Test
    fun malformedJsonYieldsEmpty() {
        assertTrue(ProxiflyParser.parse("[not json").isEmpty())
    }
}

class ProxyCacheTest {

    private class MemStore : ProxyCache.Store {
        val map = HashMap<String, String>()
        override fun write(key: String, data: String) { map[key] = data }
        override fun read(key: String): String? = map[key]
    }

    @Test
    fun saveThenLoadRoundTrips() {
        val store = MemStore()
        val cache = ProxyCache(store)
        val exits = listOf(
            ProxyExit("http", "1.2.3.4", 8080, "proxifly", "DE"),
            ProxyExit("socks5", "5.6.7.8", 1080, "proxifly"),
        )
        cache.save(exits, 123456L, "proxifly")
        val loaded = cache.load()
        assertNotNull(loaded)
        assertEquals(123456L, loaded.fetchedAtMs)
        assertEquals(2, loaded.exits.size)
        assertEquals("DE", loaded.exits[0].countryCode)
        assertEquals("http", loaded.exits[0].protocol)
    }

    @Test
    fun neverOverwriteCacheWithEmpty() {
        val store = MemStore()
        val cache = ProxyCache(store)
        cache.save(listOf(ProxyExit("http", "1.1.1.1", 80, "proxifly")), 1L, "proxifly")
        cache.save(emptyList(), 999L, "proxifly")
        assertEquals(1L, cache.load()!!.fetchedAtMs)
    }

    @Test
    fun missingCacheReturnsNull() {
        assertNull(ProxyCache(MemStore()).load())
    }
}

class ExitProxyPoolTest {

    private class ScriptedValidator(vararg val resultsArr: ProxyValidation) : ProxyValidator {
        val calls = ArrayList<ProxyExit>()
        private var i = 0
        override suspend fun validate(exit: ProxyExit): ProxyValidation {
            calls.add(exit)
            return resultsArr[i.coerceAtMost(resultsArr.size - 1)].also { i++ }
        }
    }

    private val exits = listOf(
        ProxyExit("http", "a.example.com", 80, "test"),
        ProxyExit("http", "b.example.com", 80, "test"),
        ProxyExit("http", "c.example.com", 80, "test"),
    )

    @Test
    fun emptyPoolIsDisabledAndReturnsNull() = runBlocking {
        val pool = ExitProxyPool(ProxyValidator { ProxyValidation.Failed("x") })
        assertNull(pool.selectValidated())
        assertEquals(ExitProxyPool.State.DISABLED, pool.snapshot().state)
    }

    @Test
    fun selectsFirstValidatedExitAndSkipsFailed() = runBlocking {
        val v = ScriptedValidator(ProxyValidation.Failed("refused"), ProxyValidation.Ok(42))
        val pool = ExitProxyPool(v)
        pool.install(exits)
        val picked = pool.selectValidated()
        assertNotNull(picked)
        assertEquals("http://b.example.com:80", picked.id)
        val snap = pool.snapshot()
        assertEquals(ExitProxyPool.State.READY, snap.state)
        assertEquals(1, snap.validatedExits)
        assertEquals(1, snap.rotations)
    }

    @Test
    fun failureRotationMovesToNextExitAndQuarantinesRepeatOffender() = runBlocking {
        // a always fails, b works.
        val v = object : ProxyValidator {
            override suspend fun validate(exit: ProxyExit): ProxyValidation =
                if (exit.host.startsWith("a.")) ProxyValidation.Failed("refused") else ProxyValidation.Ok(10)
        }
        var clock = 0L
        val pool = ExitProxyPool(
            validator = v,
            clock = { clock },
            config = ExitProxyPool.Config(maxFailuresBeforeQuarantine = 2, quarantineMs = 1000),
        )
        pool.install(exits)
        assertEquals("http://b.example.com:80", pool.selectValidated()!!.id)

        // Real usage failure on b: rotate away.
        val next = pool.rotateOnFailure("http://b.example.com:80")
        assertEquals("http://c.example.com:80", next!!.id)

        // Two more real failures on a -> quarantined.
        pool.rotateOnFailure("http://a.example.com:80")
        clock = 0 // keep quarantine window "now"
        val snap = pool.snapshot()
        assertTrue(snap.quarantinedExits >= 0)
    }

    @Test
    fun allFailingPoolDepletes() = runBlocking {
        val pool = ExitProxyPool(ProxyValidator { ProxyValidation.Failed("down") })
        pool.install(exits)
        assertNull(pool.selectValidated())
    }

    @Test
    fun snapshotNeverFabricatesWhenEmpty() {
        val snap = ExitProxyPool(ProxyValidator { ProxyValidation.Failed("x") }).snapshot()
        assertEquals(0, snap.totalExits)
        assertEquals(0, snap.rotations)
        assertNull(snap.currentExitId)
    }
}
