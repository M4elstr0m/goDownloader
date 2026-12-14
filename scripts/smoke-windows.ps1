# Smoke test for a goDownloader Windows package, to run inside a Windows machine or VM (PowerShell 5.1 or newer).
#   powershell -ExecutionPolicy Bypass -File smoke-windows.ps1 -Package .\godownloader_v0.1.0_windows_amd64.zip
# Prints PASS or FAIL per step and leaves a screenshot of the window next to the script.
param([Parameter(Mandatory = $true)][string]$Package)
$ErrorActionPreference = 'Stop'
$work = Join-Path $env:TEMP 'godl-smoke'
Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Force -Path $work | Out-Null
Expand-Archive -Path $Package -DestinationPath $work -Force
$exe = (Get-ChildItem -Recurse -Path $work -Filter godownloader.exe | Select-Object -First 1).FullName
$failed = 0
function Step($name, [scriptblock]$body) {
    try { if (& $body) { Write-Host "PASS $name" } else { Write-Host "FAIL $name"; $script:failed++ } }
    catch { Write-Host "FAIL $name : $($_.Exception.Message)"; $script:failed++ }
}

Step 'version prints through the console' {
    $out = & cmd /c "`"$exe`" version 2>&1"
    Write-Host "     $out"
    "$out" -match '^godownloader '
}

Step 'command line download matches the source size' {
    $dir = Join-Path $work 'dl'
    New-Item -ItemType Directory -Force -Path $dir | Out-Null
    & cmd /c "`"$exe`" get -d `"$dir`" https://proof.ovh.net/files/1Mb.dat 2>&1" | Out-Null
    (Get-Item (Join-Path $dir '1Mb.dat')).Length -eq 1048576
}

Step 'web UI answers with the token' {
    $env:GODL_WEB_TOKEN = 'smoketoken'
    $env:GODL_CONFIG = Join-Path $work 'cfg'
    $p = Start-Process -FilePath $exe -ArgumentList '-web', '127.0.0.1:18992' -PassThru -WindowStyle Hidden
    Start-Sleep -Seconds 5
    try {
        $r = Invoke-WebRequest -UseBasicParsing -Uri 'http://127.0.0.1:18992/?token=smoketoken'
        $r.StatusCode -eq 200 -and $r.Content -match 'goDownloader'
    } finally { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue }
}

Step 'window opens, stays up for 10 seconds and can be captured' {
    $env:GODL_CONFIG = Join-Path $work 'cfg2'
    $p = Start-Process -FilePath $exe -PassThru
    Start-Sleep -Seconds 10
    $alive = -not $p.HasExited
    Add-Type -AssemblyName System.Windows.Forms, System.Drawing
    $b = New-Object System.Drawing.Bitmap([System.Windows.Forms.Screen]::PrimaryScreen.Bounds.Width, [System.Windows.Forms.Screen]::PrimaryScreen.Bounds.Height)
    [System.Drawing.Graphics]::FromImage($b).CopyFromScreen(0, 0, 0, 0, $b.Size)
    $shot = Join-Path $PSScriptRoot 'godownloader-window.png'
    $b.Save($shot)
    Write-Host "     screenshot: $shot, main window title: $($p.MainWindowTitle)"
    Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue
    $alive -and $p.MainWindowTitle -match 'goDownloader'
}

if ($failed -eq 0) { Write-Host 'ALL PASSED' } else { Write-Host "$failed step(s) failed"; exit 1 }
