$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$dest = Join-Path $env:LOCALAPPDATA 'goDownloader'
New-Item -ItemType Directory -Force -Path $dest | Out-Null
Copy-Item (Join-Path $here 'godl.exe') $dest -Force
$ui = Join-Path $here 'godownloader.exe'
$hasUi = Test-Path $ui
if ($hasUi) { Copy-Item $ui $dest -Force }

$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if (($userPath -split ';') -notcontains $dest) {
    [Environment]::SetEnvironmentVariable('Path', "$userPath;$dest", 'User')
}

$menu = Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs'
$shell = New-Object -ComObject WScript.Shell
$lnk = $shell.CreateShortcut((Join-Path $menu 'goDownloader.lnk'))
if ($hasUi) {
    $lnk.TargetPath = Join-Path $dest 'godownloader.exe'
} else {
    $lnk.TargetPath = 'powershell.exe'
    $lnk.Arguments = "-NoExit -Command `"& '$dest\godl.exe' version`""
}
$lnk.WorkingDirectory = $dest
$lnk.Save()
Write-Host "Installed to $dest. Open a new terminal to use godl."
