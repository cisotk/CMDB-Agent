<#
Installs the CISOTK CMDB agent on Windows. Run it in PowerShell as administrator.

  .\packaging\install.ps1 -Api https://... -Key cmk_...
  .\packaging\install.ps1 -Remove

-Owner ana@example.com    who uses this machine, or answers for it
-Tags "paris, finance"    your own words
-Off "software"           parts never sent: software, addresses, serial

It puts one program in "Program Files\CISOTK CMDB", one file in
"ProgramData\CISOTK CMDB" and one scheduled task, which runs every hour as
LOCAL SERVICE, an account with very few rights.
#>
param([string]$Api, [string]$Key, [string]$Owner, [string]$Tags, [string]$Off, [switch]$Remove)
$ErrorActionPreference = 'Stop'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$repo = 'https://github.com/cisotk/CMDB-Agent'
$bin  = Join-Path $env:ProgramFiles 'CISOTK CMDB'
$data = Join-Path $env:ProgramData 'CISOTK CMDB'
$task = 'CISOTK CMDB agent'

$me = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
if (-not $me.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Run PowerShell as administrator.' }

if (Get-ScheduledTask -TaskName $task -ErrorAction SilentlyContinue) { Unregister-ScheduledTask -TaskName $task -Confirm:$false }
if ($Remove) {
  foreach ($d in $bin, $data) { if (Test-Path $d) { Remove-Item $d -Recurse -Force } }
  'The agent is gone. The machine stays in your CMDB until you remove it there.'
  return
}
$conf = Join-Path $data 'agent.conf'
if (-not (Test-Path $conf) -and (-not $Api -or -not $Key)) { throw 'Api and Key are needed: copy the command from the CMDB page in CISOTK.' }

# 1. The program: the one next to this script, or the release with its checksum.
New-Item -ItemType Directory -Force $bin, $data, (Join-Path $data 'state') | Out-Null
$here = Join-Path $PSScriptRoot '..\cmdb-agent.exe'
$exe  = Join-Path $bin 'cmdb-agent.exe'
if (Test-Path $here) { Copy-Item $here $exe -Force }
else {
  $arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
  $file = "cmdb-agent-windows-$arch.zip"
  $tmp  = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid())
  New-Item -ItemType Directory $tmp | Out-Null
  try {
    foreach ($f in $file, 'SHA256SUMS') { Invoke-WebRequest -UseBasicParsing "$repo/releases/latest/download/$f" -OutFile (Join-Path $tmp $f) }
    $line = Select-String -Path (Join-Path $tmp 'SHA256SUMS') -Pattern " $([regex]::Escape($file))$"
    if (-not $line) { throw 'The list of checksums does not name this file.' }
    $want = ($line.Line -split '\s+')[0]
    if ((Get-FileHash (Join-Path $tmp $file) -Algorithm SHA256).Hash -ne $want) { throw 'The download does not match its checksum.' }
    Expand-Archive (Join-Path $tmp $file) $tmp
    Copy-Item (Join-Path $tmp 'cmdb-agent.exe') $exe -Force
  } finally { Remove-Item $tmp -Recurse -Force }
}

# 2. The settings. Only administrators, the system and LOCAL SERVICE can read them.
if ($Api) {
  $l = @("api = $Api", "key = $Key")
  if ($Owner) { $l += "owner = $Owner" }
  if ($Tags)  { $l += "tags = $Tags" }
  if ($Off)   { $l += "off = $Off" }
  [IO.File]::WriteAllLines($conf, $l)
}
& icacls $data /inheritance:r /grant '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-18:(OI)(CI)F' '*S-1-5-19:(OI)(CI)R' | Out-Null
& icacls (Join-Path $data 'state') /grant '*S-1-5-19:(OI)(CI)M' | Out-Null

# 3. Every hour, not all machines at the same moment.
$when  = New-ScheduledTaskTrigger -Once -At (Get-Date).AddMinutes(1) -RepetitionInterval (New-TimeSpan -Hours 1) -RandomDelay (New-TimeSpan -Minutes 10)
$who   = New-ScheduledTaskPrincipal -UserId 'S-1-5-19' -LogonType ServiceAccount -RunLevel Limited
$how   = New-ScheduledTaskSettingsSet -StartWhenAvailable -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit (New-TimeSpan -Minutes 10)
Register-ScheduledTask -TaskName $task -Action (New-ScheduledTaskAction -Execute $exe) -Trigger $when -Principal $who -Settings $how | Out-Null
Start-ScheduledTask -TaskName $task
'Installed. The machine appears on the CMDB page within a few minutes.'
"What it sends:  & '$exe' --show"
