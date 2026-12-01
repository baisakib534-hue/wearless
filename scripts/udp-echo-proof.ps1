param(
    [string]$GatewayRoot = (Join-Path (Split-Path -Parent $PSScriptRoot) 'node\gateway\userspace')
)

# UDP echo proof: starts the real userspace gateway twice on localhost (private
# egress allowed, then private egress denied), relays datagrams through a local
# UDP echo server, and writes the raw output to qa/gateway-proof/udp-echo.txt.
$ErrorActionPreference = 'Continue'
$repo = Split-Path -Parent $PSScriptRoot
$go = Join-Path $repo '.tools\go\bin\go.exe'
if (-not (Test-Path -LiteralPath $go)) { $go = 'go' }
if (-not (Test-Path -LiteralPath $GatewayRoot)) { throw "gateway root not found: $GatewayRoot" }
if (-not $env:GOCACHE) { $env:GOCACHE = Join-Path $repo '.gocache' }
if (-not $env:GOMODCACHE) { $env:GOMODCACHE = Join-Path $repo '.gopath\pkg\mod' }

$output = Join-Path $repo 'qa\gateway-proof\udp-echo.txt'
New-Item -ItemType Directory -Force -Path (Split-Path -Parent $output) | Out-Null
Push-Location $GatewayRoot
try {
    $lines = & $go run .\cmd\udp-echo-proof 2>&1
    $exitCode = $LASTEXITCODE
} finally {
    Pop-Location
}
$lines | Tee-Object -FilePath $output
if ($exitCode -ne 0) { exit $exitCode }
if ($lines -match 'RESULT=FAIL') { exit 1 }
