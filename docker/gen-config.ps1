#Requires -Version 5.1
<#
.SYNOPSIS
  生成 Aranea Docker overlay 配置：从源仓库现行配置复制并做确定性替换。
.DESCRIPTION
  源：configs\config.yaml（当前运行真理，PORT-PLAN 治理后口径）
  目标：docker\config\config.yaml（compose 挂载到容器 /app/conf）
  替换规则（全部为字面量替换，无正则歧义）：
    1) 监听端口：8800→8810 / 9900→9910 / 8802→8812（源仓库 dev 端口 → PORT-PLAN 部署版）
    2) 中间件：127.0.0.1:5432→postgres:5432；127.0.0.1:6379→redis:6379（compose 服务名）
    3) 路径：./bin/logs → /app/logs（每容器卷挂载到宿主机 docker/volumes/logs）
    4) self_improvement.sandbox.repo_root：f:\aranea-agents → 空（容器内无仓库，降级为进程工作目录）
  幂等：每次从源配置全量重新生成。
  注意：DB 系统设置（embedding base_url、MCP/channel 回调等 localhost 出站地址）
        不在本文件作用域，切换后需在 UI/DB 改指 host.docker.internal（见 docker/migrate-data.ps1 尾注）。
.PARAMETER Target
  docker（默认）：生成容器用的 docker\config\config.yaml，规则如上。
  host：生成宿主机日常部署用的 docker\volumes\host\config.yaml（docker\host.ps1 调用）。
        只换端口（部署版）并改绑回环；中间件地址保持源配置（共享栈在宿主机侧就是
        127.0.0.1:5436 / 6382）；日志与容器共用 docker\volumes\logs。
.EXAMPLE
  powershell -ExecutionPolicy Bypass -File gen-config.ps1
  powershell -ExecutionPolicy Bypass -File gen-config.ps1 -Target host
#>
param([ValidateSet('docker', 'host')][string]$Target = 'docker')
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$src  = Join-Path $repo 'configs\config.yaml'
$dstDir = Join-Path $PSScriptRoot 'config'
if ($Target -eq 'host') { $dstDir = Join-Path $PSScriptRoot 'volumes\host' }
$dst  = Join-Path $dstDir 'config.yaml'

New-Item -ItemType Directory -Force $dstDir | Out-Null

$t = [IO.File]::ReadAllText($src, [Text.Encoding]::UTF8)

# 部署（容器与宿主机两种）都不预热沙箱：要执行代码时才建、用完即删，Docker 里平时
# 不留空转的 sbx-* 容器（Docker Desktop 不会把它们归到 aranea 分组，2026-12-07 用户
# 要求去掉）。负数 = 不预热（0 会被当成未配置而取默认 2）。
$t = [regex]::Replace($t, '(?m)^(\s*min_ready:\s*)\d+[^\r\n]*', '${1}-1                # 不预热：用时才建、用完即删')

if ($Target -eq 'host') {
  # 宿主机上有运行台（能在本机开终端），统一号段 9310-9350，只绑回环不对局域网开放（HTTP 9320 / gRPC 9321 / WS 9322）
  $t = $t.Replace('0.0.0.0:8800', '127.0.0.1:9320')
  $t = $t.Replace('0.0.0.0:9900', '127.0.0.1:9321')
  $t = $t.Replace('0.0.0.0:8802', '127.0.0.1:9322')
  $t = $t.Replace('./bin/logs', './docker/volumes/logs')
  # 日志已落文件；stdout 由 host.ps1 收进一个每次启动覆盖的小文件，只留启动报错和 panic
  $t = $t.Replace('stdout_enabled: true', 'stdout_enabled: false')
  [IO.File]::WriteAllText($dst, $t, (New-Object System.Text.UTF8Encoding($false)))
  # 同步从 web\nginx.conf 生成宿主机模式专用 nginx.conf（反代上游指向宿主机 9320）
  $nginxSrc = Join-Path $repo 'web\nginx.conf'
  $nginxDst = Join-Path $dstDir 'nginx.conf'
  $nginxText = [IO.File]::ReadAllText($nginxSrc, [Text.Encoding]::UTF8).Replace('http://aranea-admin:8810', 'http://aranea-admin:9320')
  [IO.File]::WriteAllText($nginxDst, $nginxText, (New-Object System.Text.UTF8Encoding($false)))
  Write-Host "宿主机配置已生成: $dst (nginx: $nginxDst)" -ForegroundColor Green
  return
}

# 0) 容器里没有挂仓库，自我改进的沙箱/应用补丁无处可改：容器部署保持关闭（与此前生成物一致）
$t = [regex]::Replace($t, '(?m)^(self_improvement:\s*\r?\n\s*enabled:\s*)true[^\r\n]*', '${1}false                  # 容器内无仓库，自我改进关闭（宿主机模式才开）')
# 1) 监听端口（dev → 部署版）
$t = $t.Replace('0.0.0.0:8800', '0.0.0.0:8810')
$t = $t.Replace('0.0.0.0:9900', '0.0.0.0:9910')
$t = $t.Replace('0.0.0.0:8802', '0.0.0.0:8812')
# 2) 中间件 → compose 服务名（host 侧 PG 经 pg-proxy 55432，2026-08-27 修正；兼容旧 5432）
#    共享栈（E:\teamwork\infra）host 侧为 5436 / 6382，同样替换为 compose 服务名
$t = $t.Replace('127.0.0.1:5436', 'postgres:5432').Replace('localhost:5436', 'postgres:5432')
$t = $t.Replace('127.0.0.1:6382', 'redis:6379').Replace('localhost:6382', 'redis:6379')
$t = $t.Replace('127.0.0.1:55432', 'postgres:5432').Replace('localhost:55432', 'postgres:5432')
$t = $t.Replace('127.0.0.1:5432', 'postgres:5432').Replace('localhost:5432', 'postgres:5432')
$t = $t.Replace('127.0.0.1:6379', 'redis:6379').Replace('localhost:6379', 'redis:6379')
# 3) 日志路径
$t = $t.Replace('"./bin/logs"', '"/app/logs"').Replace('./bin/logs', '/app/logs')
# 4) self_improvement 沙箱仓库根（容器内无宿主机路径）
# 不认具体路径（仓库搬过家：f:\aranea-agents → f:\myproject\aranea-agents → E:\teamwork\aranea-agents），一律清空
$t = [regex]::Replace($t, '(?m)^(\s*repo_root:\s*)"[^"]*"', '$1""')

[IO.File]::WriteAllText($dst, $t, (New-Object System.Text.UTF8Encoding($false)))
Write-Host "overlay 配置已生成: $dst" -ForegroundColor Green

# 残留检查：输出仍含 localhost/127.0.0.1 的行（应只剩注释或合法回环）
Write-Host '== 残留 localhost/127.0.0.1 检查 ==' -ForegroundColor Cyan
$hits = Select-String -Path $dst -Pattern 'localhost|127\.0\.0\.1' |
  Where-Object { $_.Line -notmatch '^\s*#' }
if ($hits) { $hits | ForEach-Object { Write-Host ("  L{0}: {1}" -f $_.LineNumber, $_.Line.Trim()) -ForegroundColor Yellow } }
else { Write-Host '  无残留' -ForegroundColor Green }
