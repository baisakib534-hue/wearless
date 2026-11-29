param(
    [string]$Endpoint = 'wss://wearless-node-test.onrender.com/wearless/v1',
    [string]$Key = 'wearless-test-key-2026'
)

$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$go = Join-Path $repo '.tools\go\bin\go.exe'
if (-not (Test-Path -LiteralPath $go)) { $go = 'go' }
$env:WEARLESS_ENDPOINT = $Endpoint
$env:WEARLESS_NODE_KEY = $Key
Push-Location (Join-Path $repo 'node\gateway\userspace')
try {
    & $go run .\cmd\userspace-proof 2>&1 | Tee-Object -FilePath (Join-Path $repo 'qa\gateway-proof\latest.txt')
} finally {
    Pop-Location
}
