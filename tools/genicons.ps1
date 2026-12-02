<#
.SYNOPSIS
  Draws assets/icon.svg as PNGs and a Windows .ico.

.DESCRIPTION
  Uses Microsoft Edge in headless mode, which every Windows 11 machine has,
  so no image library is needed. Run it from anywhere after changing the SVG:

    ./tools/genicons.ps1

  Writes assets/png/icon-<size>.png (transparent background) and
  assets/icon.ico (16 to 256 px, PNG entries).
#>
[CmdletBinding()]
param()

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSScriptRoot
$svgPath = Join-Path $root 'assets/icon.svg'
$pngDir = Join-Path $root 'assets/png'
$icoPath = Join-Path $root 'assets/icon.ico'

# Windows uses 16 to 256 in an .ico; 512 is for the web and social previews.
$icoSizes = 16, 20, 24, 32, 40, 48, 64, 128, 256
$webSizes = , 512

function Find-Edge {
    $appPath = Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\msedge.exe' -ErrorAction SilentlyContinue
    $candidates = @(
        if ($appPath -and $appPath.PSObject.Properties['(default)']) { $appPath.'(default)' }
        "${env:ProgramFiles(x86)}\Microsoft\Edge\Application\msedge.exe"
        "$env:ProgramFiles\Microsoft\Edge\Application\msedge.exe"
    )
    $candidates += Get-ChildItem "${env:ProgramFiles(x86)}\Microsoft\Edge*\*\msedge.exe" -ErrorAction SilentlyContinue |
        Sort-Object { [version]$_.Directory.Name } -Descending -ErrorAction SilentlyContinue |
        ForEach-Object FullName
    foreach ($c in $candidates) {
        if ($c -and (Test-Path $c)) { return $c }
    }
    throw 'Microsoft Edge was not found'
}

$edge = Find-Edge
$svg64 = [Convert]::ToBase64String([IO.File]::ReadAllBytes($svgPath))
$work = Join-Path ([IO.Path]::GetTempPath()) "signal-mcp-genicons-$PID"
New-Item -ItemType Directory -Force $work, $pngDir | Out-Null

try {
    $pngs = @{}
    foreach ($size in $icoSizes + $webSizes) {
        $html = Join-Path $work "icon-$size.html"
        $out = Join-Path $pngDir "icon-$size.png"
        Set-Content -LiteralPath $html -Encoding utf8 -Value @"
<!DOCTYPE html><html><body style="margin:0;background:transparent"><img style="display:block;width:${size}px;height:${size}px" src="data:image/svg+xml;base64,$svg64"></body></html>
"@
        Remove-Item -LiteralPath $out -ErrorAction SilentlyContinue
        $edgeArgs = @(
            '--headless', '--disable-gpu', '--hide-scrollbars', '--no-first-run',
            '--default-background-color=00000000',
            "--window-size=$size,$size",
            "--user-data-dir=`"$(Join-Path $work 'profile')`"",
            "--screenshot=`"$out`"",
            "`"file:///$($html -replace '\\', '/')`""
        )
        Start-Process -FilePath $edge -ArgumentList $edgeArgs -Wait -WindowStyle Hidden
        if (-not (Test-Path $out)) { throw "size $size was not drawn" }
        $pngs[$size] = [IO.File]::ReadAllBytes($out)
        Write-Host "icon-$size.png"
    }

    # .ico with PNG entries (Windows Vista and later).
    $ms = [IO.MemoryStream]::new()
    $w = [IO.BinaryWriter]::new($ms)
    $w.Write([uint16]0); $w.Write([uint16]1); $w.Write([uint16]$icoSizes.Count)
    $offset = 6 + 16 * $icoSizes.Count
    foreach ($s in $icoSizes) {
        $dim = if ($s -ge 256) { 0 } else { $s } # 0 means 256
        $w.Write([byte]$dim); $w.Write([byte]$dim)
        $w.Write([byte]0); $w.Write([byte]0)     # no palette, reserved
        $w.Write([uint16]1); $w.Write([uint16]32) # planes, bits per pixel
        $w.Write([uint32]$pngs[$s].Length); $w.Write([uint32]$offset)
        $offset += $pngs[$s].Length
    }
    foreach ($s in $icoSizes) { $w.Write($pngs[$s]) }
    $w.Flush()
    [IO.File]::WriteAllBytes($icoPath, $ms.ToArray())
    Write-Host 'icon.ico'
}
finally {
    Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
}
