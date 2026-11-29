package com.wearless.app

import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.provider.Settings
import android.widget.TextView
import androidx.appcompat.app.AppCompatActivity
import androidx.lifecycle.lifecycleScope
import com.google.android.material.button.MaterialButton
import com.google.android.material.materialswitch.MaterialSwitch
import com.wearless.app.link.AndroidLinkHandle
import com.wearless.app.linkpolicy.CellularLegReader
import com.wearless.app.proxy.ProxiflyManager
import com.wearless.app.wifi.CommunityWifiScanner
import com.wearless.bonding.proxy.ExitProxyPool
import com.wearless.bonding.wifi.CommunityWifiDetector
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * Optional rotating Proxifly exit pool + free/community Wi-Fi detection +
 * Banglalink future-leg status. All numbers shown are real (fetched lists,
 * real probe outcomes, real SIM info) or the literal NOT MEASURED/UNKNOWN.
 */
class ProxyPoolActivity : AppCompatActivity() {

    private lateinit var poolEnabledSwitch: MaterialSwitch
    private lateinit var poolStatusText: TextView
    private lateinit var wifiStatusText: TextView
    private lateinit var cellStatusText: TextView
    private lateinit var preloadButton: MaterialButton
    private lateinit var validateButton: MaterialButton

    private lateinit var proxifly: ProxiflyManager
    private lateinit var wifiScanner: CommunityWifiScanner
    private var pool: ExitProxyPool? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_proxy_pool)
        setSupportActionBar(findViewById(R.id.proxyToolbar))

        proxifly = ProxiflyManager(this)
        wifiScanner = CommunityWifiScanner(this)

        poolEnabledSwitch = findViewById(R.id.poolEnabledSwitch)
        poolStatusText = findViewById(R.id.poolStatusText)
        wifiStatusText = findViewById(R.id.wifiStatusText)
        cellStatusText = findViewById(R.id.cellStatusText)
        preloadButton = findViewById(R.id.preloadButton)
        validateButton = findViewById(R.id.validateButton)

        findViewById<MaterialButton>(R.id.openPortalButton).setOnClickListener {
            // Captive portal sign-in: open the probe URL in the browser so the
            // user can complete the portal login for the community Wi-Fi.
            try {
                startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(CommunityWifiScanner.PROBE_URL)))
            } catch (_: Exception) {
            }
        }

        preloadButton.setOnClickListener { refreshPool(preDownload = true) }
        validateButton.setOnClickListener { selectValidatedExit() }
        poolEnabledSwitch.setOnCheckedChangeListener { _, checked ->
            poolStatusText.text = if (checked) getString(R.string.pool_validating)
            else getString(R.string.pool_disabled)
        }

        refreshPool(preDownload = false)
        refreshWifi()
        refreshCell()
    }

    override fun onResume() {
        super.onResume()
        refreshWifi()
    }

    private fun refreshPool(preDownload: Boolean) {
        lifecycleScope.launch(Dispatchers.IO) {
            var exits: List<com.wearless.bonding.proxy.ProxyExit>? = null
            var fetchFailed = false
            if (preDownload) {
                for (url in ProxiflyManager.LIST_URLS) {
                    exits = proxifly.preDownload(url)
                    if (exits != null) break
                }
                if (exits == null) fetchFailed = true
            }
            if (exits == null) exits = proxifly.loadCached() // offline pre-download mode
            val list = exits
            val newPool = ExitProxyPool(
                validator = proxifly.socketValidator(AndroidLinkHandle.discover(this@ProxyPoolActivity).firstOrNull()),
            )
            if (list != null) newPool.install(list)
            pool = newPool
            withContext(Dispatchers.Main) {
                if (fetchFailed && list.isNullOrEmpty()) {
                    poolStatusText.text = getString(R.string.pool_fetch_failed)
                    poolEnabledSwitch.isChecked = false
                } else if (list == null || list.isEmpty()) {
                    poolStatusText.text = getString(R.string.pool_no_list)
                    poolEnabledSwitch.isChecked = false
                } else {
                    poolEnabledSwitch.isChecked = true
                    poolStatusText.text = getString(R.string.pool_installed_n, list.size)
                }
            }
        }
    }

    private fun selectValidatedExit() {
        val p = pool ?: return
        lifecycleScope.launch(Dispatchers.IO) {
            val exit = p.selectValidated()
            val snap = p.snapshot()
            withContext(Dispatchers.Main) {
                poolStatusText.text = if (exit == null) {
                    getString(R.string.pool_depleted)
                } else {
                    getString(R.string.pool_current_exit, exit.id) +
                        " · " + getString(R.string.pool_stats,
                            snap.validatedExits, snap.quarantinedExits, snap.rotations)
                }
            }
        }
    }

    private fun refreshWifi() {
        lifecycleScope.launch(Dispatchers.IO) {
            val a = wifiScanner.assess()
            val decision = CommunityWifiDetector.bondingDecision(a)
            withContext(Dispatchers.Main) {
                wifiStatusText.text = when (a.portalStatus) {
                    CommunityWifiDetector.PortalStatus.ONLINE ->
                        getString(R.string.wifi_online, a.ssid ?: getString(R.string.unknown))
                    CommunityWifiDetector.PortalStatus.CAPTIVE_PORTAL ->
                        getString(R.string.wifi_captive, a.ssid ?: getString(R.string.unknown))
                    CommunityWifiDetector.PortalStatus.PROBE_FAILED ->
                        getString(R.string.wifi_probe_failed)
                } + when (decision) {
                    CommunityWifiDetector.WifiDecision.HOLD_PENDING_PORTAL_LOGIN ->
                        getString(R.string.wifi_hold_portal)
                    CommunityWifiDetector.WifiDecision.HOLD_PROBE_UNKNOWN ->
                        getString(R.string.wifi_hold_unknown)
                    else -> ""
                } + if (a.knownCommunitySsid) getString(R.string.wifi_community) else ""
            }
        }
    }

    private fun refreshCell() {
        val assessment = CellularLegReader(this).read()
        cellStatusText.text = if (assessment == null) {
            getString(R.string.cell_unknown)
        } else if (assessment.isBanglalink) {
            getString(R.string.cell_banglalink_future, assessment.operatorName ?: "?")
        } else {
            getString(R.string.cell_other, assessment.operatorName ?: "?")
        }
    }
}
