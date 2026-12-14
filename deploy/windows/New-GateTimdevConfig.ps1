<#
.SYNOPSIS
  Makes <Root>\config\gate-timdev.env: the configuration of the second dod-gate, for the Laporan DOPIMS source
  "DOPIMS Tim Dev" (the DOPIMS dev team's server: master APIMS, PT database APIMS_SAM; SAM BUs only; test data).

.DESCRIPTION
  Owner decision 14 Dec 2026. The read-only accounts (dodmin, dodgate_master_ro on that server) were made by the
  DOPIMS team; their values are read from the DOPIMS team's file (keys ALI_DODMIN_USER/PASSWORD and
  ALI_DODGATE_MASTER_USER/PASSWORD) and written to the gate configuration only. No value is ever printed. The gate
  key is the one of gate.env (DOD API calls both gates with DOD_GATE_KEY).
  The server has no SSL: sslmode disable (owner accepted). With prefer every new connection waited about 150 s for
  the refused TLS request before falling back (measured 14 Dec): switch to require once the dev team enables SSL.
  Small load on the dev team's working database: at most 4 connections, 30 s per query. Each request opens its own
  connections and closes them when done (no reuse), a read that receives nothing for 3 s is retried on a fresh
  connection (Go connections from this server to that one stall now and then, measured 14 Dec), 45 s hard limit.
  The next Deploy-DOD.ps1 / Update-DOD.ps1 installs the service DODMIN-GATE-TIMDEV (127.0.0.1:8183) from it.
  Run elevated (the config folder belongs to administrators).
#>
param(
  [string]$Root = 'D:\DODMinimal',
  [string]$Source = 'D:\DOPIMS\.env_dodgate_alibaba',
  [string]$PgHost = 'pgm-d9jull1v92y1r77xuo.pgsql.ap-southeast-5.rds.aliyuncs.com',
  [int]$PgPort = 5432,
  [string]$CompanyDb = '1471093252672196608=APIMS_SAM',
  [switch]$Force
)
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'DOD.Common.ps1')

$target = Join-Path $Root 'config\gate-timdev.env'
$gateCfg = Join-Path $Root 'config\gate.env'
if ((Test-Path $target) -and -not $Force) { Ok "$target sudah ada (pakai -Force untuk membuat ulang)."; return }
if (-not (Test-Path $Source)) { Fail "File akun DOPIMS Tim Dev tidak ada: $Source" }
if (-not (Test-Path $gateCfg)) { Fail "$gateCfg belum ada: jalankan Deploy-DOD.ps1 dulu." }

$src = Read-EnvFile $Source
$gate = Read-EnvFile $gateCfg
$missing = @('ALI_DODMIN_USER', 'ALI_DODMIN_PASSWORD', 'ALI_DODGATE_MASTER_USER', 'ALI_DODGATE_MASTER_PASSWORD') | Where-Object { -not $src[$_] }
if ($missing) { Fail "Kunci tidak ada di $Source`: $($missing -join ', ') (nilai tidak ditampilkan)." }
if (-not $gate['DOD_GATE_KEY']) { Fail "DOD_GATE_KEY tidak ada di $gateCfg." }

$lines = @(
  '# dod-gate sumber "DOPIMS Tim Dev" (server tim dev DOPIMS, hanya BU SAM, data uji). Dibuat oleh New-GateTimdevConfig.ps1.',
  "DOD_GATE_LISTEN=127.0.0.1:$($script:GateTimdevPort)",
  "DOD_GATE_KEY=$($gate['DOD_GATE_KEY'])",
  "DOD_GATE_PG_HOST=$PgHost",
  "DOD_GATE_PG_PORT=$PgPort",
  "DOD_GATE_PG_USER=$($src['ALI_DODMIN_USER'])",
  "DOD_GATE_PG_PASSWORD=$($src['ALI_DODMIN_PASSWORD'])",
  'DOD_GATE_PG_SSLMODE=disable',
  "DOD_GATE_MASTER_PG_USER=$($src['ALI_DODGATE_MASTER_USER'])",
  "DOD_GATE_MASTER_PG_PASSWORD=$($src['ALI_DODGATE_MASTER_PASSWORD'])",
  'DOD_GATE_MASTER_DB=APIMS',
  "DOD_GATE_COMPANY_DB=$CompanyDb",
  'DOD_GATE_POOL_PER_DB=2',
  'DOD_GATE_MAX_CONNS=4',
  'DOD_GATE_STATEMENT_TIMEOUT=30s',
  'DOD_GATE_CONNECT_TIMEOUT=10s',
  'DOD_GATE_POOL_REUSE=off',
  'DOD_GATE_READ_STALL=3s',
  'DOD_GATE_RUN_TIMEOUT=45s'
)
[IO.File]::WriteAllText($target, (($lines -join "`r`n") + "`r`n"), (New-Object System.Text.UTF8Encoding($false)))
$lines = $null; $src = $null; $gate = $null
Ok "Konfigurasi dibuat: $target (nilai tidak ditampilkan). Service DODMIN-GATE-TIMDEV dipasang pada deploy berikutnya."
