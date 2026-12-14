$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$dest = Join-Path $env:LOCALAPPDATA 'goDownloader'
New-Item -ItemType Directory -Force -Path $dest | Out-Null
Copy-Item (Join-Path $here 'godownloader.exe') $dest -Force

$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if (($userPath -split ';') -notcontains $dest) {
    [Environment]::SetEnvironmentVariable('Path', "$userPath;$dest", 'User')
}

$menu = Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs'
$shell = New-Object -ComObject WScript.Shell
$lnk = $shell.CreateShortcut((Join-Path $menu 'goDownloader.lnk'))
$lnk.TargetPath = Join-Path $dest 'godownloader.exe'
$lnk.WorkingDirectory = $dest
$lnk.Save()
Write-Host "Installed to $dest. Run godownloader from the Start menu, or 'godownloader get <url>' in a new terminal."
