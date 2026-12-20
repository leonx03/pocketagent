# Install pstack for /potato in one local checkout, outside git.
#   powershell -ExecutionPolicy Bypass -File install.ps1 C:\src\pocketagent
param([Parameter(Mandatory)][string]$Repo)
$ErrorActionPreference = 'Stop'
$Commit = '2fe20ae5594afb9531310e2757d2b9b07d931124'
$Repo = (git -C $Repo rev-parse --show-toplevel).Trim()
$dest = Join-Path $Repo '.claude/pstack'
$tmp = Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid())
try {
  git init -q "$tmp"
  git -C "$tmp" remote add origin https://github.com/cursor/plugins.git
  git -C "$tmp" sparse-checkout set --no-cone /harness/pstack/claude-code/
  git -C "$tmp" -c core.autocrlf=false fetch -q --depth 1 --filter=blob:none origin $Commit
  git -C "$tmp" -c core.autocrlf=false -c advice.detachedHead=false checkout -q FETCH_HEAD
  if ((git -C "$tmp" rev-parse HEAD).Trim() -ne $Commit) { throw "pstack is not at $Commit" }
  if (Test-Path $dest) { Remove-Item -Recurse -Force $dest }
  New-Item -ItemType Directory -Force $dest, (Join-Path $Repo '.claude/skills/potato') | Out-Null
  Copy-Item -Recurse -Force (Join-Path $tmp 'harness/pstack/claude-code/*') $dest
  foreach ($p in 'skills/setup-pstack', '.claude-plugin', 'plugin.json') {
    $x = Join-Path $dest $p; if (Test-Path $x) { Remove-Item -Recurse -Force $x }
  }
  Get-ChildItem (Join-Path $dest 'skills') -Directory | ForEach-Object {
    $f = Join-Path $_.FullName 'SKILL.md'
    if (-not (Select-String -Quiet -Pattern '^disable-model-invocation: true' $f)) { throw "can start on its own: $f" }
  }
  Copy-Item -Force (Join-Path $PSScriptRoot 'potato/SKILL.md') (Join-Path $Repo '.claude/skills/potato/SKILL.md')
  $ex = (git -C $Repo rev-parse --path-format=absolute --git-path info/exclude).Trim()
  $have = if (Test-Path $ex) { Get-Content $ex } else { @() }
  foreach ($p in '/.claude/pstack/', '/.claude/skills/potato/') { if ($have -notcontains $p) { Add-Content $ex $p } }
  "pstack at $Commit in $dest; type /potato in Claude Code"
} finally { Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue }
