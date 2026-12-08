# Installs the built shard.exe and adds it to the Start Menu.
# Run `wails build` in cmd/shard first. Re-run after each build to update.
#   powershell -ExecutionPolicy Bypass -File scripts\install.ps1 [-Dir D:\Programs\shard]
param(
    [string]$Dir = 'D:\Programs\shard'
)
$ErrorActionPreference = 'Stop'

$src = Join-Path $PSScriptRoot '..\cmd\shard\build\bin\shard.exe' | Resolve-Path
$dst = Join-Path $Dir 'shard.exe'

# After Quit, shard can take a few seconds to close its connections and
# remove its port mapping, so give it time before calling it still running.
$deadline = (Get-Date).AddSeconds(20)
while ($running = Get-Process shard -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $dst }) {
    if ((Get-Date) -gt $deadline) {
        throw "shard is running from $dst. Quit it from the tray icon, then run this again."
    }
    Start-Sleep -Milliseconds 500
}

New-Item -ItemType Directory -Force $Dir | Out-Null
Copy-Item $src $dst -Force

$lnk = Join-Path ([Environment]::GetFolderPath('Programs')) 'shard.lnk'
$shell = New-Object -ComObject WScript.Shell
$sc = $shell.CreateShortcut($lnk)
$sc.TargetPath = $dst
$sc.WorkingDirectory = $Dir
$sc.IconLocation = "$dst,0"
$sc.Description = 'shard torrent client'
$sc.Save()

Write-Host "Installed $dst"
Write-Host "Start Menu shortcut: $lnk"
