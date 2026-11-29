# Wearless v0.3.0 gateway proof

Date: 2026-11-29
Commit: `9f2abf10848c855d7bf4e686d69ec89154356389`
Render service: `srv-dc2i5oc0916s73a73d10` (`https://wearless-node-test.onrender.com`)
Render deploy: `dep-dc68r9oae00c73fivhc0` — `live`, commit `9f2abf10848c855d7bf4e686d69ec89154356389`
Protocol: WebSocket over TLS carrying TCP `CONNECT`; userspace exit; no server TUN.
Render plan: `free`; autoDeploy enabled for `main`; no card, no paid provider.

## Commands

```powershell
cd C:\Users\sakim\OneDrive\Desktop\wifi
$r=Invoke-WebRequest -Uri 'https://wearless-node-test.onrender.com/health' -UseBasicParsing -TimeoutSec 30
"STATUS=$($r.StatusCode)"
"BODY=$($r.Content)"

powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\userspace-proof.ps1
```

## Health result

```text
STATUS=200
BODY=ok
```

## Gateway proof output

Saved at `qa/gateway-proof/latest.txt`.

```text
gateway wss://wearless-node-test.onrender.com/wearless/v1
ICMP RESULT=NOT_MEASURED
ICMP_REASON=unsupported by TCP CONNECT protocol
PLAINTEXT RESULT=NOT_MEASURED
PLAINTEXT_REASON=not measured; proof intentionally exercises TCP CONNECT over TLS only
TLS_CONNECT_RTT_MS=357.489
TLS_HANDSHAKE_MS=719.135
TLS RESULT=PASS TLS_VERSION=0x0304 CIPHER=0x1301 HTTP_STATUS=200 BODY_BYTES=2262
DOWNLOAD_RTT_MS=300.832
DOWNLOAD_HANDSHAKE_MS=663.583
DOWNLOAD RESULT=PASS TLS_VERSION=0x0304 CIPHER=0x1301 HTTP_STATUS=200 BODY_BYTES=3808 SHA256=da0bd9ed3f4ef6046ba391493911a36284db2515f9ee1771d4f02adeb2de8b05
```

## Verdict

- Free Render node live on commit `9f2abf10848c855d7bf4e686d69ec89154356389`.
- TLS 1.3 (`0x0304`), AES_128_GCM (`0x1301`).
- HTTP `200` through the gateway.
- Download `3,808` bytes; SHA-256 `da0bd9ed3f4ef6046ba391493911a36284db2515f9ee1771d4f02adeb2de8b05`.
- Server TUN is not needed: gateway terminates WebSocket, translates TCP `CONNECT`, and dials ordinary sockets.
- UDP cannot be carried by this TCP `CONNECT` protocol; `ICMP` and plaintext stay `NOT MEASURED`.
- Earlier `WEARLESS_ALLOWED_HOSTS` environment variable is removed from `render.yaml` and from the live Render service. Live service environment contains only `WEARLESS_NODE_KEY`.
