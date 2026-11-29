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
