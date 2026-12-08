#Requires -Version 5.1
<#
.SYNOPSIS
  Chat display-order patrol: tasks whose seq is out of creation order, and empty ghost tasks.
.DESCRIPTION
  Background: docs/aranea-agents/review/2026-12-07-工作台对话页深度检查报告.md section 7.
  - inverted: a task whose seq is <= the max seq of earlier tasks in the same session
    (seq re-issued from 1 after a backend restart).
  - ghost: failed task with seq 0 and created_at before 2000 (shadow row written by a
    terminal event for a task that was never persisted).
  Both should be 0. Exit code 0 = clean, 1 = violations found, 2 = query failed.
  Read-only. Runs against the shared PG container teamwork-postgres, database aranea.
  NOTE: keep this file UTF-8 *with BOM*; PS5.1 decodes BOM-less .ps1 as GBK.
#>
param(
  [string]$Container = 'teamwork-postgres',
  [string]$Database = 'aranea'
)

$sql = @'
select 'inverted', count(*) from (
  select seq, max(seq) over (partition by session_id order by created_at, seq, id
                             rows between unbounded preceding and 1 preceding) as prev_max
  from tasks_v2 where seq > 0 and created_at >= '2000-01-01') x
where prev_max is not null and seq <= prev_max
union all
select 'ghost', count(*) from tasks_v2 where seq = 0 and created_at < '2000-01-01';
'@

$out = docker exec $Container psql -U postgres -d $Database -At -F '=' -c $sql
if ($LASTEXITCODE -ne 0) {
  Write-Error "query failed: $out"
  exit 2
}
$bad = 0
foreach ($line in $out) {
  $name, $n = $line -split '='
  Write-Output ("{0,-9} {1}" -f $name, $n)
  if ([int]$n -gt 0) { $bad++ }
}
if ($bad -gt 0) {
  Write-Output 'chat order patrol: FAIL (see report section 7 for the fix SQL pattern)'
  exit 1
}
Write-Output 'chat order patrol: OK'
exit 0
