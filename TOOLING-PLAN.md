# Wearless TOOLING-PLAN — free-provider deploy + test run (2026-11-28)

## Run contract
- Objective: prove the Wearless node and app on free Render + HuggingFace tiers, with userspace exit, real traffic, emulator proof, optional Proxifly exit pool, offline cache, Wi-Fi auto-detect, and pushed reports/release.
- All work stays in `C:\Users\sakim\OneDrive\Desktop\wifi` (repo `baisakib534-hue/wearless`).
- No paid providers, no card signup, no Cloudflare, no claude-teams.
- Secrets stay in command-line/local environment only; never in tracked files, reports, screenshots, or chat output.

## Board tasks and required tools

### 1. Claude — boss review
- Role: final reviewer; no direct implementation.
- Tools: Orca orchestration board, repo inspection, live endpoints.
- Skills: code review + deployment review.
- Deliverable: review verdict after Codex report; request rework or approve.

### 2. Codex — deployment and integration lead
- Role: deploy Render node, create/deploy HuggingFace Space, prove `/health` + WebSocket, run gateway traffic, integrate app changes, release APK.
- Tools: Orca orchestration, PowerShell/curl, Render API, HuggingFace Spaces API, Git, GitHub API/releases, Android Gradle, adb/emulator.
- Skills: deploy, systems integration, Android build/test.
- Deliverables: deploy IDs/URLs/log lines, traffic outputs, fresh APK, GitHub push + release.

### 3. jcode — app capability implementation
- Role: optional rotating proxy pool, offline pre-download/cache, Wi-Fi/community hotspot auto-detect + captive portal handling, Banglalink future-leg treatment.
- Tools: Kotlin/Go, tun2socks/gVisor, Android SDK, Gradle, adb.
- Skills: Android implementation, networking, local storage.
- Deliverables: working app features with unit/build evidence and UI screenshots where possible.

### 4. goose — provider and capability research
- Role: live docs for Render/HF Spaces, userspace exits, Proxifly validation, Bangladesh connectivity findings, BTRC/ISM rules.
- Tools: web fetch/search, curl, source inspection.
- Skills: primary-source research, technical report writing.
- Deliverables: exact findings with sources, honest unavailable/unmeasured labels.

### 5. grok-build — reproduction and bug fixing
- Role: reproduce Render TUN failure, test userspace exit, fix node/app defects found during deploy and emulator runs.
- Tools: Go build/test, Docker image build if available, Render API, adb/logcat, Gradle.
- Skills: bug diagnosis, networking, Android debugging.
- Deliverables: exact errors, fixes, test evidence.

## Evidence requirements
- Every finished item gets live proof: deploy ID/URL/log line, command output, screenshot, or test result.
- Unmeasured owner-phone gates stay `NOT MEASURED`.
- No fake success, no invented numbers.

## Final evidence (2026-11-29)

### Go gateway tests

Command:

```powershell
cd C:\Users\sakim\OneDrive\Desktop\wifi\node\gateway\userspace
go test ./...
```

Output:

```text
ok  	github.com/baisakib534-hue/wearless/node/gateway/userspace
?   	github.com/baisakib534-hue/wearless/node/gateway/userspace/cmd/userspace-proof	[no test files]
?   	github.com/baisakib534-hue/wearless/node/gateway/userspace/proof-temp	[no test files]
```

### Android build and unit tests

Command:

```powershell
cd C:\Users\sakim\OneDrive\Desktop\wifi\app
.\gradlew.bat :app:assembleDebug :app:testDebugUnitTest --console=plain
```

Output:

```text
BUILD SUCCESSFUL
39 actionable tasks: 39 up-to-date
```

### APK verification

Command:

```powershell
& "$env:LOCALAPPDATA\Android\Sdk\build-tools\34.0.0\aapt.exe" dump badging .\apk\wearless-debug.apk
```

Output:

```text
package: name='com.wearless.app' versionCode='2' versionName='0.3.0'
native-code: 'arm64-v8a' 'armeabi-v7a' 'x86' 'x86_64'
```

APK size: `139,129,830` bytes.
APK SHA-256: `817e7119e9976fdf80a949f9c43715d5670491c6f75d9efcd57d4706871a9cda`.

### Render deployment and health

Command:

```powershell
Invoke-WebRequest https://wearless-node-test.onrender.com/health
```

Output:

```text
STATUS=200
BODY=ok
```

Deploy: `dep-dc68r9oae00c73fivhc0` — `live`, commit `9f2abf10848c855d7bf4e686d69ec89154356389`.

### Emulator proof

Commands:

```powershell
adb devices
adb -s emulator-5554 shell dumpsys package com.wearless.app
powershell -NoProfile -ExecutionPolicy Bypass -File .\.goal-traffic.ps1
adb -s emulator-5554 logcat -d
```

Proof:

- `emulator-5554` online.
- `versionName=0.3.0`, `versionCode=2`.
- `ENGINE_NOT_INSTALLED` absent.
- `state=Running`, `TUN establish=true`, `userspace data plane started`.
- Counters moved: `↓ 3.9 kB · ↑ 1.2 kB · 1 flows`.
- One real TCP flow through gateway: `10.111.0.2:41686 <-> 172.67.167.49:443`.
- `host not allowed` absent after allowlist removal.

### Gateway proof

Command:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\userspace-proof.ps1
```

Output:

```text
TLS RESULT=PASS TLS_VERSION=0x0304 CIPHER=0x1301 HTTP_STATUS=200 BODY_BYTES=2262
DOWNLOAD RESULT=PASS TLS_VERSION=0x0304 CIPHER=0x1301 HTTP_STATUS=200 BODY_BYTES=3808 SHA256=da0bd9ed3f4ef6046ba391493911a36284db2515f9ee1771d4f02adeb2de8b05
```

ICMP and plaintext remain `NOT MEASURED`.

### Release

- APK stored via Git LFS because GitHub rejects blobs over 100 MB.
- GitHub release `v0.3.0` publishes `wearless-debug.apk`.
- Release asset size reported in final release verification.
- Verified release URL: `https://github.com/baisakib534-hue/wearless/releases/tag/v0.3.0`
- Asset: `wearless-debug.apk`; state `uploaded`; size `139129830`; digest `sha256:817e7119e9976fdf80a949f9c43715d5670491c6f75d9efcd57d4706871a9cda`.
