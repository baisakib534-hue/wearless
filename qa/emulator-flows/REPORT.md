# Wearless v0.3.0 Android emulator QA

Date: 2026-11-29
Device: `wearless_aosp` (`emulator-5554`, Android 14, x86_64)
Package: `com.wearless.app/.MainActivity`
App: `versionName='0.3.0'`, `versionCode='2'`
APK: `C:\Users\sakim\OneDrive\Desktop\wifi\apk\wearless-debug.apk`
APK size: `139,129,830` bytes
APK SHA-256: `817e7119e9976fdf80a949f9c43715d5670491c6f75d9efcd57d4706871a9cda`
Native ABIs: `arm64-v8a`, `armeabi-v7a`, `x86`, `x86_64`
Render: free plan, `dep-dc68r9oae00c73fivhc0`, commit `9f2abf10848c855d7bf4e686d69ec89154356389`, `/health` `200 ok`.

## Commands and exact outputs

```powershell
cd C:\Users\sakim\OneDrive\Desktop\wifi
& "$env:LOCALAPPDATA\Android\Sdk\platform-tools\adb.exe" devices
```

```text
List of devices attached
emulator-5554	device
```

```powershell
& "$env:LOCALAPPDATA\Android\Sdk\platform-tools\adb.exe" -s emulator-5554 shell dumpsys package com.wearless.app | Select-String -Pattern 'versionName|versionCode'
```

```text
versionCode=2 minSdk=26 targetSdk=34
versionName=0.3.0
```

```powershell
& "$env:LOCALAPPDATA\Android\Sdk\build-tools\34.0.0\aapt.exe" dump badging .\apk\wearless-debug.apk | Select-String -Pattern "^package:|native-code:"
```

```text
package: name='com.wearless.app' versionCode='2' versionName='0.3.0' platformBuildVersionName='14'
platformBuildVersionCode='34' compileSdkVersion='34' compileSdkVersionCodename='14'
native-code: 'arm64-v8a' 'armeabi-v7a' 'x86' 'x86_64'
```

## Fresh connected-state proof

Evidence:

- Screenshot: `qa/emulator-flows/v03-connected.png`
- Logcat: `qa/emulator-flows/v03-connected.logcat.txt`

Exact logcat lines:

```text
11-29 22:33:05.304  3733  3733 I WearlessTunnel: service start: enginePresent=true action=com.wearless.app.vpn.START
11-29 22:33:06.037  3733  3733 I WearlessTunnel: startTunnel: server=wearless-node-test.onrender.com links=[wifi]
11-29 22:33:06.098  3733  3733 I WearlessBond: start result=true state=Running
11-29 22:33:06.230  3733  3733 I WearlessTunnel: startTunnel: TUN establish=true
11-29 22:33:06.230  3733  3733 I WearlessTunnel: startTunnel: starting userspace data plane fd=104
11-29 22:33:06.789  3733  3733 I WearlessTunnel: startTunnel: userspace data plane started
11-29 22:33:06.962  3733  3733 I WearlessUI: renderState: Running
```

`ENGINE_NOT_INSTALLED` absent from connected log. App reaches `Running`, Android VpnService TUN is established, and userspace data plane starts.

## Real browser traffic and moving counters

Commands:

```powershell
cd C:\Users\sakim\OneDrive\Desktop\wifi
powershell -NoProfile -ExecutionPolicy Bypass -File .\.goal-traffic.ps1
```

Script behavior: open `https://example.com/`, wait 15 seconds, capture browser screenshot, return to app, wait 3 seconds, capture counters screenshot.

Output:

```text
Starting: Intent { act=android.intent.action.VIEW dat=https://example.com/... }
Warning: Activity not started, its current task has been brought to the front
Starting: Intent { cmp=com.wearless.app/.MainActivity }
Warning: Activity not started, its current task has been brought to the front
done
```

Counter evidence: `qa/emulator-flows/v03-traffic-counters.png`.

Exact on-screen values:

```text
↓ 3.9 kB · ↑ 1.2 kB · 1 flows
```

Gateway flow line from `qa/emulator-flows/v03-allowlist-removed.logcat.txt`:

```text
11-29 22:58:34.099  3733  4196 E GoLog   : {"level":"info","ts":1795982314.0542743,"caller":"tunnel/tcp.go:42","msg":"[TCP] 10.111.0.2:41686 <-> 172.67.167.49:443"}
```

`host not allowed` is absent from `qa/emulator-flows/v03-allowlist-removed.logcat.txt`.

Before removing `WEARLESS_ALLOWED_HOSTS`, gateway rejected ordinary public hosts:

```text
wearless: gateway rejected CONNECT 74.125.130.102:443: host not allowed: 74.125.130.102
wearless: gateway rejected CONNECT 74.125.130.113:443: host not allowed: 74.125.130.113
```

Live `WEARLESS_ALLOWED_HOSTS` was deleted; render manifest no longer defines it; commit `9f2abf10848c855d7bf4e686d69ec89154356389` was deployed.

## Proxy-pool proof

Evidence:

- `qa/emulator-flows/v03-proxy-pool-open.png`
- `qa/emulator-flows/v03-proxy-pool-predownload.png`
- `qa/emulator-flows/v03-proxy-pool-validate.png`
- `qa/emulator-flows/v03-proxy-pool.logcat.txt`
- `qa/emulator-flows/proxy-pool-open-ui.xml`
- `qa/emulator-flows/proxy-pool-predownload-ui.xml`
- `qa/emulator-flows/proxy-pool-validate-ui.xml`

Exact UI values:

```text
Pool installed: 20 candidate exits.
Current exit: http://165.99.100.31:8080 · · validated 1 · quarantined 0 · rotations 1
```

## Emulator limits and unmeasured items

```text
Probe could not run — status unknown.Held until probe succeeds.
SIM / carrier unknown — not measured.
```

- Emulator Wi-Fi probe: `NOT MEASURED`.
- Emulator cellular/SIM/carrier: `NOT MEASURED`.
- Physical hotspot captive portal: `NOT MEASURED`; needs owner's real phone.
- Physical Banglalink cellular leg: `NOT MEASURED`; needs owner's real phone.
- Real-device counters over real Wi-Fi/cellular: `NOT MEASURED`; needs owner's real phone.

## Owner-only physical phone steps

1. Install `wearless-debug.apk` from GitHub release `v0.3.0`.
2. Allow VPN and notification permissions when prompted.
3. Start Wearless; confirm state `Running`.
4. Open a normal HTTPS site and watch download/upload counters move.
5. Connect phone to a community/free Wi-Fi network; run probe and portal sign-in.
6. Insert/enable Banglalink SIM and record carrier + real cellular leg result.
7. Capture screenshots and carrier status; report exact numbers for final real-device report.
