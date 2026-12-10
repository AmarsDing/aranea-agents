#Requires -Version 5.1
<#
.SYNOPSIS
  宿主机模式：后端以 Windows 原生 bin\admin.exe 运行，容器只留 aranea-web 与 aranea-egress-proxy。
.DESCRIPTION
  运行台（/fleet）的终端起在后端所在的机器上，所以日常后端要跑在宿主机上才能用。
  方案与取舍：E:\teamwork\docs\aranea-agents\plan\2026-11-19-运行台宿主机部署方案.md

  up        预检 → 生成宿主机配置 → 编译 → 停容器后端 → 起 exe → web 切到宿主机 → 等 /healthz
  build     只生成配置并编译到 bin\host-new\（不影响正在跑的后端；下次 up -SkipBuild 时换上）
  down      停 exe（容器不动）
  rollback  停 exe → docker compose up -d（不带覆盖文件），回到容器后端
  status    进程 / 健康状态
  autostart 注册「登录时自动启动」计划任务（取消：Unregister-ScheduledTask AraneaHostAdmin）
            run 会一直等共享栈就绪（Docker Desktop 没在跑就拉起它，ARANEA_HOST_START_DOCKER=0 可禁止），
            admin.exe 意外退出 15 秒后重启；流水账在 docker\volumes\host\autostart.log
  run       前台运行后端（给计划任务和 up 用，一般不手动调）
.EXAMPLE
  powershell -ExecutionPolicy Bypass -File docker\host.ps1 -Action up
  powershell -ExecutionPolicy Bypass -File docker\host.ps1 -Action up -SkipBuild
  powershell -ExecutionPolicy Bypass -File docker\host.ps1 -Action rollback
#>
param(
  [Parameter(Mandatory = $true)][ValidateSet('up', 'build', 'down', 'rollback', 'status', 'autostart', 'run')][string]$Action,
  [switch]$SkipBuild
)
$ErrorActionPreference = 'Stop'
$repo     = Split-Path $PSScriptRoot -Parent
$exe      = Join-Path $repo 'bin\admin.exe'
$stage    = Join-Path $repo 'bin\host-new'
$conf     = Join-Path $PSScriptRoot 'volumes\host\config.yaml'
$taskName = 'AraneaHostAdmin'
$runArgs  = "-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File `"$PSCommandPath`" -Action run"
$composeBase = @('compose', '--project-directory', $repo, '-f', (Join-Path $repo 'docker-compose.yaml'))
$composeHost = $composeBase + @('-f', (Join-Path $PSScriptRoot 'docker-compose.host.yaml'))

# 与 dev-up.ps1 同款：PS5.1 + EAP=Stop 下原生命令写 stderr 会抛错，只按退出码判成败。
function Invoke-Native {
  $cmd = $args[0]
  $rest = @()
  if ($args.Count -gt 1) { $rest = $args[1..($args.Count - 1)] }
  $prev = $ErrorActionPreference
  $ErrorActionPreference = 'Continue'
  try {
    & $cmd @rest 2>&1 | ForEach-Object { Write-Host "$_" }
    return $LASTEXITCODE
  } finally {
    $ErrorActionPreference = $prev
  }
}

function Get-Admin { Get-Process -Name admin -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exe } }

function Test-Http($url) {
  try { return ((Invoke-WebRequest -Uri $url -UseBasicParsing -TimeoutSec 5).StatusCode -eq 200) } catch { return $false }
}

function Wait-Healthy($url, $seconds) {
  $deadline = (Get-Date).AddSeconds($seconds)
  while (-not (Test-Http $url)) {
    if ((Get-Date) -gt $deadline) { return $false }
    Start-Sleep -Seconds 3
  }
  return $true
}

# 工作区 AGENTS.md §8.1-3：启动前校验共享栈，不自己起中间件。
function Test-Infra {
  foreach ($c in 'teamwork-postgres', 'teamwork-redis') {
    $s = cmd /c "docker inspect -f {{.State.Health.Status}} $c 2>nul"
    if ($s -ne 'healthy') { return $false }
  }
  return (Test-Http 'http://127.0.0.1:8222/healthz')
}

function Import-DotEnv {
  # 只取后端要用的键，值不打印。缺 KRATOS_AUTH_SECRET 时后端会悄悄改用本机开发密钥，
  # 已签发的会话全部失效，所以缺了必须硬失败。
  $need = 'KRATOS_AUTH_SECRET', 'ARANEA_TWINOPENAPI_TOKEN', 'TWIN_API_KEY'
  $want = $need + 'ARANEA_ARTIFACT_PUBLIC_BASE', 'ARANEA_OFFICE_JWT_SECRET', 'ARANEA_OFFICE_PROVIDER'
  foreach ($line in [IO.File]::ReadAllLines((Join-Path $repo '.env'), [Text.Encoding]::UTF8)) {
    if ($line -match '^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*?)\s*$' -and $want -contains $Matches[1]) {
      $k = $Matches[1]
      $v = $Matches[2]
      if ($v.Length -ge 2 -and (($v[0] -eq '"' -and $v[-1] -eq '"') -or ($v[0] -eq "'" -and $v[-1] -eq "'"))) {
        $v = $v.Substring(1, $v.Length - 2)
      }
      Set-Item -Path "env:$k" -Value $v
    }
  }
  foreach ($k in $need) {
    if (-not [Environment]::GetEnvironmentVariable($k)) { throw ".env 缺少 $k" }
  }
}

function Build-Host {
  & (Join-Path $PSScriptRoot 'gen-config.ps1') -Target host
  if (-not (Select-String -Path $conf -SimpleMatch '127.0.0.1:5436' -Quiet)) {
    throw '生成的配置没有指向共享栈 PG（127.0.0.1:5436）：configs\config.yaml 被改回去了？'
  }
  if ($SkipBuild) { return }
  if (-not (Get-Command go -ErrorAction SilentlyContinue)) { throw 'PATH 上找不到 go（或加 -SkipBuild）' }
  Push-Location $repo
  try {
    $version = (git describe --tags --always 2>$null); if (-not $version) { $version = 'host' }
    $commit  = (git rev-parse HEAD 2>$null);           if (-not $commit)  { $commit  = 'unknown' }
    $buildDate = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
    $ldflags = "-X main.Version=$version -X main.Commit=$commit -X main.BuildDate=$buildDate"
    New-Item -ItemType Directory -Force $stage | Out-Null
    Write-Host '编译 admin / fleetctl / acp-shim (windows/amd64)...' -ForegroundColor Cyan
    # 先编到 bin\host-new\：正在跑的 exe 被 Windows 锁着，不能原地覆盖。
    # timetzdata：Windows 没有系统时区库，按名字取时区（Asia/Shanghai 的定时任务）要靠内嵌数据。
    $rc = Invoke-Native go build -tags 'pgvector,timetzdata' -ldflags $ldflags -o "$stage\" .\cmd\admin .\cmd\fleetctl .\cmd\acp-shim-deepseek .\cmd\acp-shim-grok
    if ($rc -ne 0) { throw "go build 失败（$rc）" }
  } finally {
    Pop-Location
  }
}

# 自启与监护的流水账（进程起停、等 Docker），排查「后端怎么没起来」用。
function Write-AutostartLog([string]$Message) {
  $line = '{0} {1}' -f (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'), $Message
  try { Add-Content -Encoding UTF8 -Path (Join-Path $PSScriptRoot 'volumes\host\autostart.log') -Value $line } catch {}
}

# 本机 Docker Desktop 关了登录自启（设置与 Windows 启动项都关着），而后端离不开
# 共享栈：Docker Desktop 没在跑就拉起它一次。设 ARANEA_HOST_START_DOCKER=0 可禁止。
function Start-DockerDesktopIfStopped {
  if ($env:ARANEA_HOST_START_DOCKER -eq '0') { return $false }
  if (Get-Process -Name 'Docker Desktop' -ErrorAction SilentlyContinue) { return $false }
  $candidates = @()
  $runKey = (Get-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -ErrorAction SilentlyContinue).'Docker Desktop'
  if ($runKey) { $candidates += $runKey.Trim().Trim('"') }
  $candidates += 'F:\Docker\Docker\Docker Desktop.exe'
  if ($env:ProgramFiles) { $candidates += (Join-Path $env:ProgramFiles 'Docker\Docker\Docker Desktop.exe') }
  $dd = $candidates | Where-Object { $_ -and (Test-Path $_) } | Select-Object -First 1
  if (-not $dd) { Write-AutostartLog 'Docker Desktop 未运行，也找不到安装位置'; return $false }
  Start-Process -FilePath $dd
  Write-AutostartLog "Docker Desktop 未运行，已启动：$dd"
  return $true
}

# 登录自启或意外退出后：一直等到共享栈就绪（不设上限，Docker 可能要几十分钟才起来），
# 每 5 分钟记一笔。
function Wait-SharedStack {
  if (Test-Infra) { return }
  Write-AutostartLog '共享栈未就绪，开始等待'
  $null = Start-DockerDesktopIfStopped
  $since = Get-Date; $nextNote = $since.AddMinutes(5)
  while (-not (Test-Infra)) {
    Start-Sleep -Seconds 5
    if ((Get-Date) -gt $nextNote) {
      Write-AutostartLog ('仍在等共享栈（已等 {0:N0} 分钟）' -f ((Get-Date) - $since).TotalMinutes)
      $nextNote = (Get-Date).AddMinutes(5)
    }
  }
  Write-AutostartLog ('共享栈就绪（等了 {0:N0} 秒）' -f ((Get-Date) - $since).TotalSeconds)
}

# 监护进程 = 正在执行 -Action run 的 powershell。Stop-Admin 要先结束它，
# 否则主动停掉的后端会被它当成意外退出又拉起来。
function Stop-RunSupervisor {
  $me = [regex]::Escape($PSCommandPath)
  Get-CimInstance Win32_Process -Filter "Name='powershell.exe' OR Name='pwsh.exe'" -ErrorAction SilentlyContinue |
    Where-Object { $_.ProcessId -ne $PID -and $_.CommandLine -match $me -and $_.CommandLine -match '-Action\s+run' } |
    ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
}

function Publish-Stage {
  if (-not (Test-Path (Join-Path $stage 'admin.exe'))) { return }
  Get-ChildItem $stage -Filter *.exe | ForEach-Object { Move-Item $_.FullName (Join-Path $repo 'bin') -Force }
  Remove-Item $stage
}

function Stop-Admin {
  # 先停计划任务实例：它是 run 的父进程，不停的话会按失败重启策略把后端再拉起来。
  $t = Get-ScheduledTask -TaskName $taskName -ErrorAction SilentlyContinue
  if ($t -and $t.State -eq 'Running') { Stop-ScheduledTask -TaskName $taskName }
  # 不经计划任务（WMI 兜底）起的监护进程不会随任务结束，单独结束它。
  Stop-RunSupervisor
  # 先尝试优雅关闭（CloseMainWindow + 不带 /F 的 taskkill /T），等待短窗口让进程落盘收尾；
  # 仅在宽限期后仍存活时升级到强制终止（taskkill /F /T）。
  $procs = @(Get-Admin)
  if ($procs.Count -gt 0) {
    foreach ($p in $procs) {
      try { $null = $p.CloseMainWindow() } catch {}
      cmd /c "taskkill /T /PID $($p.Id) >nul 2>&1"
    }
    $graceDeadline = (Get-Date).AddSeconds(5)
    while ((Get-Admin) -and (Get-Date) -lt $graceDeadline) { Start-Sleep -Milliseconds 250 }
  }
  foreach ($p in @(Get-Admin)) {
    Stop-Process -Id $p.Id -ErrorAction SilentlyContinue
    cmd /c "taskkill /F /T /PID $($p.Id) >nul 2>&1"
  }
  $deadline = (Get-Date).AddSeconds(10)
  while ((Get-Admin) -and (Get-Date) -lt $deadline) { Start-Sleep -Milliseconds 300 }
  if (Get-Admin) { throw 'admin.exe 停不掉，请手动结束后重试' }
}

function Rotate-ConsoleLog {
  param(
    [string]$Path,
    [int64]$MaxBytes = 20MB,
    [int]$KeepBackups = 3
  )
  if (-not (Test-Path $Path)) { return }
  $item = Get-Item $Path -ErrorAction SilentlyContinue
  if (-not $item -or $item.Length -le $MaxBytes) { return }
  for ($i = $KeepBackups; $i -ge 1; $i--) {
    $dst = "$Path.$i"
    if ($i -eq $KeepBackups -and (Test-Path $dst)) {
      Remove-Item $dst -Force -ErrorAction SilentlyContinue
    }
    $src = if ($i -eq 1) { $Path } else { "$Path.$($i - 1)" }
    if (Test-Path $src) {
      Move-Item -Path $src -Destination $dst -Force
    }
  }
}

function Start-Backend {
  # 必须用干净的用户环境起后端：运行台终端会继承后端的环境变量，从别的工具
  # （IDE、Claude Code 会话）里直接起，会把它们的变量带进 agent 终端。
  # 计划任务和 WMI 派生的进程拿的是用户登录时的环境，不继承调用方。
  $t = Get-ScheduledTask -TaskName $taskName -ErrorAction SilentlyContinue
  if ($t) {
    if ($t.State -eq 'Disabled') { Enable-ScheduledTask -TaskName $taskName | Out-Null }
    Start-ScheduledTask -TaskName $taskName
  } else {
    $r = ([wmiclass]'Win32_Process').Create("powershell.exe $runArgs", $repo)
    if ($r.ReturnValue -ne 0) { throw "启动失败（Win32_Process.Create 返回 $($r.ReturnValue)）" }
  }
}

function Wait-Stack {
  Write-Host '等待 /healthz（含启动迁移，最长 180s）...' -ForegroundColor Cyan
  if (-not (Wait-Healthy 'http://127.0.0.1:9320/healthz' 180)) { throw '后端 /healthz (9320) 180s 未就绪' }
  if (-not (Wait-Healthy 'http://127.0.0.1:9310/healthz' 60)) { throw '后端已就绪，但经 aranea-web（9310）访问不通' }
  Write-Host '9320 与 9310 的 /healthz 都已就绪' -ForegroundColor Green
}

switch ($Action) {
  'build' { Build-Host }

  'up' {
    foreach ($t in 'git', 'docker') {
      if (-not (Get-Command $t -ErrorAction SilentlyContinue)) { throw "PATH 上找不到 $t" }
    }
    if (-not (Test-Infra)) {
      throw '共享栈未就绪：teamwork-postgres / teamwork-redis 需 healthy，127.0.0.1:8222/healthz 需可达（先起 E:\teamwork\infra）'
    }
    Import-DotEnv   # 只为在停容器之前发现 .env 缺项；真正给后端用的那次在 run 里
    Build-Host
    if (-not (Test-Path (Join-Path $stage 'admin.exe')) -and -not (Test-Path $exe)) { throw '没有可用的 admin.exe，去掉 -SkipBuild 重试' }
    # 容器期间新写的数据文件补到仓库根 data\（只增不删；robocopy 退出码 <8 为成功）
    robocopy (Join-Path $PSScriptRoot 'volumes\data') (Join-Path $repo 'data') /E /XO /NFL /NDL /NJH /NJS | Out-Null
    if ($LASTEXITCODE -ge 8) { throw "data 同步失败（robocopy $LASTEXITCODE）" }
    # 为离线 ONLYOFFICE 容器准备常用中文字体目录（挂载到 /usr/share/fonts/truetype/custom:ro）
    $ooFontDir = Join-Path $PSScriptRoot 'volumes\onlyoffice\fonts'
    New-Item -ItemType Directory -Force $ooFontDir | Out-Null
    foreach ($fn in 'msyh.ttc','msyhbd.ttc','msyhl.ttc','simsun.ttc','simhei.ttf','simkai.ttf','simfang.ttf','Deng.ttf','Dengb.ttf','calibri.ttf','calibrib.ttf','arial.ttf','arialbd.ttf','times.ttf','timesbd.ttf') {
      $srcFont = Join-Path $env:WINDIR "Fonts\$fn"
      $dstFont = Join-Path $ooFontDir $fn
      if ((Test-Path $srcFont) -and -not (Test-Path $dstFont)) {
        Copy-Item -Path $srcFont -Destination $dstFont -Force -ErrorAction SilentlyContinue
      }
    }

    # ---- 从这里起后端中断，到 /healthz 就绪为止 ----
    Stop-Admin
    cmd /c 'docker stop aranea-admin >nul 2>&1'
    Publish-Stage
    Start-Backend
    $rc = Invoke-Native docker @composeHost up -d
    if ($rc -ne 0) { throw "compose up 失败（$rc）" }
    try { Wait-Stack } catch {
      Write-Host "启动输出见 $PSScriptRoot\volumes\host\admin.console.log；回退：host.ps1 -Action rollback" -ForegroundColor Yellow
      throw
    }
  }

  'down' { Stop-Admin }

  'rollback' {
    Stop-Admin
    # 不禁用的话下次登录计划任务又会来抢 9320
    if (Get-ScheduledTask -TaskName $taskName -ErrorAction SilentlyContinue) { Disable-ScheduledTask -TaskName $taskName | Out-Null }
    $rc = Invoke-Native docker @composeBase up -d
    if ($rc -ne 0) { throw "compose up 失败（$rc）" }
    Wait-Stack
  }

  'status' {
    $p = Get-Admin
    if ($p) { "宿主机后端：admin.exe PID $($p.Id)，启动于 $($p.StartTime)" } else { '宿主机后端：未运行' }
    "容器 aranea-admin：$(cmd /c 'docker inspect -f {{.State.Status}} aranea-admin 2>nul')"
    $t = Get-ScheduledTask -TaskName $taskName -ErrorAction SilentlyContinue
    if ($t) { "登录自启任务 ${taskName}：$($t.State)" } else { "登录自启任务 ${taskName}：未注册" }
    "9320 /healthz：$(Test-Http 'http://127.0.0.1:9320/healthz')    9310 /healthz：$(Test-Http 'http://127.0.0.1:9310/healthz')"
  }

  'autostart' {
    $me  = [Security.Principal.WindowsIdentity]::GetCurrent().Name
    $act = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument $runArgs -WorkingDirectory $repo
    $trg = New-ScheduledTaskTrigger -AtLogOn -User $me
    # 交互式登录身份：agent 命令行要用到你的 PATH、登录状态和 git 凭据，不能当系统服务跑
    $prn = New-ScheduledTaskPrincipal -UserId $me -LogonType Interactive -RunLevel Limited
    # 不限时长（默认 72 小时会被杀）。「失败重启」只在任务启动失败时生效，不管退出码；
    # admin.exe 意外退出由 run 里的监护循环重启。
    $set = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -MultipleInstances IgnoreNew -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)
    Register-ScheduledTask -TaskName $taskName -Action $act -Trigger $trg -Principal $prn -Settings $set -Force | Out-Null
    Write-Host "已注册登录自启任务 $taskName" -ForegroundColor Green
  }

  'run' {
    if (-not (Test-Path $exe))  { throw "找不到 $exe，先执行 -Action up" }
    if (-not (Test-Path $conf)) { throw "找不到 $conf，先执行 -Action up" }
    # 已有实例（手动 up 起的或另一次触发）就安静退出，不算失败。
    if (Get-Admin) { Write-AutostartLog 'admin.exe 已在运行，本次触发跳过'; exit 0 }
    Write-AutostartLog '自启开始'
    # 登录自启时 Docker 可能还没起来（2026-12-07：注销后重新登录，Docker 27 分钟后
    # 才被手动打开，原来的 10 分钟上限直接放弃，计划任务对非零退出又不重试）。
    Wait-SharedStack
    if (Get-NetTCPConnection -LocalPort 9320 -State Listen -ErrorAction SilentlyContinue) {
      throw '9320 已被占用（容器后端还在跑？用 -Action up 切换）'
    }
    Import-DotEnv
    # 以下与 docker-compose.yaml 的 admin.environment 保持一致。有意的差异只有三处：
    # 宿主机地址用回环、pprof 显式绑回环、文件工具根目录（不设会落到仓库根，能读到 .env 和源码）。
    $env:DEPLOY_ENV = 'dev'
    $env:DAO_VECTOR_PGVECTOR = '1'
    $env:TWIN_GATEWAY_URL = 'http://127.0.0.1:8000'
    $env:GNS3_AGENT_URL = 'http://127.0.0.1:18081'
    $env:ARANEA_OUTBOUND_ALLOW_HOSTS = 'host.docker.internal,127.0.0.1,localhost,192.168.1.79,aranea-onlyoffice,aranea-collabora'
    if (-not $env:ARANEA_OFFICE_PROVIDER) { $env:ARANEA_OFFICE_PROVIDER = 'auto' }
    $env:ARANEA_ONLYOFFICE_PUBLIC_URL = 'http://127.0.0.1:9324'
    $env:ARANEA_ONLYOFFICE_INTERNAL_URL = 'http://127.0.0.1:9324'
    $env:ARANEA_COLLABORA_PUBLIC_URL = 'http://127.0.0.1:9325'
    $env:ARANEA_COLLABORA_INTERNAL_URL = 'http://127.0.0.1:9325'
    $env:ARANEA_OFFICE_CALLBACK_BASE_URL = 'http://host.docker.internal:9320'
    # DGX Spark (192.168.1.79:8101) 离线统一记忆模型底座（BGE-M3 + BGE-Reranker-v2-M3 + SigLIP2 + Laya 影子采集）
    $env:KRATOS_KNOWLEDGE_EMBED_PROVIDER = 'openai'
    $env:KRATOS_KNOWLEDGE_EMBED_BASE_URL = 'http://192.168.1.79:8101'
    $env:KRATOS_KNOWLEDGE_EMBED_MODEL = 'BAAI/bge-m3'
    $env:KRATOS_KNOWLEDGE_EMBED_DIM = '1024'
    $env:KRATOS_KNOWLEDGE_EMBED_API_KEY = 'offline-spark'
    $env:ARANEA_EMBEDDER_EPOCH = 'spark:bge-m3:1024:v1'
    $env:KRATOS_MEMORY_RERANKER = 'infinity'
    $env:KRATOS_MEMORY_RERANKER_BASE_URL = 'http://192.168.1.79:8101'
    $env:KRATOS_MEMORY_RERANKER_MODEL = 'Qwen/Qwen3-Reranker-0.6B'
    # Knowledge search rerank (2026-12-08), same Spark model as memory; see docker-compose.yaml.
    # On: with the lexical-leg fix and the fused-list trim before rerank, auto mode is 0.86s median / 1.49s p95,
    # under the 2s agent knowledge prefetch timeout. Set 'off' if either regresses.
    $env:KRATOS_KNOWLEDGE_RERANKER = 'infinity'
    $env:INFINITY_RERANK_ENDPOINT = 'http://192.168.1.79:8101/rerank'
    $env:INFINITY_RERANK_MODEL = 'Qwen/Qwen3-Reranker-0.6B'
    $env:ARANEA_CROSSMODAL_EMBED_URL = 'http://192.168.1.79:8101/v1/crossmodal/embeddings'
    $env:ARANEA_CROSSMODAL_EMBED_MODEL = 'google/siglip2-base-patch16-384'
    $env:ARANEA_CROSSMODAL_RERANK_URL = 'http://192.168.1.79:8101/v1/crossmodal/rerank'
    $env:ARANEA_CROSSMODAL_RERANK_MODEL = 'hybrid:crossmodal+text-reranker'
    $env:ARANEA_GRAPHIFY_ROOT = 'E:\teamwork\temp'
    $env:ARANEA_MEM_SHADOW = 'on'
    # JEV 影子问 Spark :8103 上的微调版 laya v2（12-09）；回到原版把 URL 改回 :8101、EPOCH 改回 spark:laya-multilingual:v1
    $env:ARANEA_JEV_URL = 'http://192.168.1.79:8103'
    $env:ARANEA_JEV_MODEL = 'aranea-laya-ml:v2'
    $env:ARANEA_JEV_EPOCH = 'spark:aranea-laya-ml:v2'
    $env:KRATOS_HTTP_EXTRA_CORS_ORIGINS = 'http://127.0.0.1:9310,http://localhost:9310,http://127.0.0.1:9311,http://localhost:9311,http://127.0.0.1:9320,http://127.0.0.1:9324,http://127.0.0.1:9325'
    $env:ARANEA_PPROF_ADDR = '127.0.0.1:8813'
    $env:ARANEA_L0_SNAPSHOT = 'force'
    $env:CODE_EXECUTOR_BACKEND = 'docker'
    $env:CODE_EXECUTOR_DOCKER_IMAGE = 'python:3.11-slim'
    $env:ARANEA_WORKSPACE_ROOT = 'E:\teamwork\temp\aranea-agents\runtime\workspace'
    $env:ARANEA_BROWSER_OUTPUT_DIR = 'E:\teamwork\temp\aranea-agents\runtime\playwright'
    # 宿主机模式就是单机本地部署：打开制品所在文件夹、资料页「用本机程序打开」和建库选本机文件夹
    $env:FEATURES_LOCAL_REVEAL_ENABLED = 'true'
    # 运行台「CLI 工具」一键安装的落盘根目录（npm 包在 <根>\npm，Cursor / TRAE 在 <根>\<id>）
    $env:ARANEA_FLEET_CLI_ROOT = 'D:\Program Files\CLI'
    New-Item -ItemType Directory -Force $env:ARANEA_WORKSPACE_ROOT | Out-Null
    New-Item -ItemType Directory -Force $env:ARANEA_BROWSER_OUTPUT_DIR | Out-Null
    # 工作目录必须是仓库根：internal\scenario、configs\workflows、data\ 都按相对路径找。
    # 相对路径不含空格，交给 cmd 做重定向可以不加引号。
    Set-Location $repo
    # 监护循环：admin.exe 意外退出就重启。主动停止（up/down/rollback 走 Stop-Admin）
    # 会先结束本进程，走不到重启这一步；注销时整个会话结束，下次登录由计划任务重来。
    # 计划任务的「失败重启」只管启动失败，不管进程退出码，所以重启只能放在这里。
    $consoleLog = Join-Path $PSScriptRoot 'volumes\host\admin.console.log'
    $quickExits = 0
    while ($true) {
      Rotate-ConsoleLog -Path $consoleLog -MaxBytes 20MB -KeepBackups 3
      Write-AutostartLog 'admin.exe 启动'
      $started = Get-Date
      cmd /c 'bin\admin.exe -conf docker\volumes\host\config.yaml > docker\volumes\host\admin.console.log 2>&1'
      $code = $LASTEXITCODE
      $ranSeconds = ((Get-Date) - $started).TotalSeconds
      Write-AutostartLog ('admin.exe 退出：代码 {0}，运行 {1:N0} 秒' -f $code, $ranSeconds)
      # 下次启动会覆盖控制台日志，先留一份退出前的输出。
      Copy-Item $consoleLog (Join-Path $PSScriptRoot 'volumes\host\admin.console.last-exit.log') -Force -ErrorAction SilentlyContinue
      if ($ranSeconds -lt 120) { $quickExits++ } else { $quickExits = 0 }
      $pause = if ($quickExits -ge 5) { 300 } else { 15 }
      Write-AutostartLog "$pause 秒后重启（连续快速退出 $quickExits 次）"
      Start-Sleep -Seconds $pause
      Wait-SharedStack
      if (Get-Admin) { Write-AutostartLog '已有 admin.exe 在运行，监护退出'; exit 0 }
      while (Get-NetTCPConnection -LocalPort 9320 -State Listen -ErrorAction SilentlyContinue) {
        Write-AutostartLog '9320 被别的进程占用，30 秒后再看'
        Start-Sleep -Seconds 30
        if (Get-Admin) { exit 0 }
      }
    }
  }
}
