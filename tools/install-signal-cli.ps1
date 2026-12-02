#!/usr/bin/env pwsh
<#
.SYNOPSIS
    Installs or updates signal-cli with its own private Java runtime, for signal-mcp.

.DESCRIPTION
    Nothing is installed system-wide: no Java on PATH, no registry, no admin rights.
    Everything goes into one folder (default %LOCALAPPDATA%\Programs\signal-mcp):

        jre\            Eclipse Temurin 25 JRE, used only by signal-cli
        signal-cli\     the signal-cli release
        tmp\            signal-cli's native library is unpacked here, not in %TEMP%
        signal-cli.cmd  launcher: runs signal-cli with the private Java

    Every download is verified before it is unpacked:
      - signal-cli: GPG signature, which must be made by AsamK's key with the
        fingerprint pinned below (the key in tools/keys, also published on
        github.com/AsamK.gpg). Needs gpg: Git for Windows includes it.
      - Java: SHA-256 from the Adoptium API.

    Run it again to update (do this every month). The previous version is
    kept as signal-cli.old / jre.old until the next update.

    This script never links, registers or otherwise touches a Signal account.
    It only runs `signal-cli --version` to check the installation.

.EXAMPLE
    ./tools/install-signal-cli.ps1
    ./tools/install-signal-cli.ps1 -SignalCliVersion 0.14.10 -InstallDir D:\signal-mcp
#>
[CmdletBinding()]
param(
    # A signal-cli version like 0.14.10, or 'latest'.
    [string]$SignalCliVersion = 'latest',

    [string]$InstallDir = (Join-Path $env:LOCALAPPDATA 'Programs\signal-mcp'),

    # Java feature release; signal-cli 0.14 needs 25 or newer.
    [int]$JavaVersion = 25
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$ProgressPreference = 'SilentlyContinue' # Invoke-WebRequest is far slower with the progress bar

# AsamK's signing key. Changing this is a guardrail change: verify a new
# fingerprint from two independent sources first.
$SignalCliKeyFingerprint = 'FA10826A74907F9EC6BBB7FC2BA2CD21B5B09570'
$SignalCliKeyFile = Join-Path $PSScriptRoot 'keys/asamk-signal-cli.asc'

function Write-Step([string]$Text) { Write-Host "==> $Text" -ForegroundColor Cyan }

function Find-GpgTool([string]$Name) {
    $cmd = Get-Command $Name -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }
    $gitTool = Join-Path $env:ProgramFiles "Git\usr\bin\$Name.exe"
    if (Test-Path $gitTool) { return $gitTool }
    throw "$Name not found. Install Git for Windows (winget install Git.Git), which includes it."
}

function Get-File([string]$Url, [string]$OutFile) {
    $uri = [Uri]$Url
    if ($uri.Scheme -ne 'https' -or $uri.Host -notin @('github.com', 'api.github.com', 'api.adoptium.net')) {
        throw "Refusing to download from $($uri.Host): only github.com and api.adoptium.net are expected."
    }
    Invoke-WebRequest -Uri $Url -OutFile $OutFile -MaximumRedirection 5 -UseBasicParsing
}

function Test-SignalCliSignature([string]$Dir, [string]$Archive, [string]$Signature) {
    # gpgv only verifies: no keyring import, no gpg-agent. Git's gpg tools are
    # MSYS programs and misread Windows paths, so work in $Dir with relative
    # paths only.
    $gpg = Find-GpgTool 'gpg'
    $gpgv = Find-GpgTool 'gpgv'
    Copy-Item $SignalCliKeyFile (Join-Path $Dir 'key.asc')
    Push-Location $Dir
    try {
        & $gpg --batch --yes --dearmor --output key.gpg key.asc 2>$null
        if ($LASTEXITCODE -ne 0) { throw 'gpg could not read the signal-cli signing key.' }
        $status = & $gpgv --keyring ./key.gpg --status-fd 1 (Split-Path -Leaf $Signature) (Split-Path -Leaf $Archive) 2>$null
        $valid = $status | Where-Object { $_ -match '^\[GNUPG:\] VALIDSIG ([0-9A-F]{40})' } |
            ForEach-Object { $Matches[1] } | Select-Object -First 1
        if ($LASTEXITCODE -ne 0 -or $valid -ne $SignalCliKeyFingerprint) {
            throw "The signal-cli download is NOT signed by AsamK's key ($SignalCliKeyFingerprint). Nothing was installed."
        }
    } finally {
        Pop-Location
    }
}

function Install-Folder([string]$Staged, [string]$Name) {
    # Keep the previous version one update back, so a bad release can be
    # rolled back by hand.
    $target = Join-Path $InstallDir $Name
    $old = "$target.old"
    if (Test-Path $old) { Remove-Item -Recurse -Force $old }
    if (Test-Path $target) { Move-Item $target $old }
    Move-Item $Staged $target
}

if (-not $IsWindows -or [Environment]::Is64BitOperatingSystem -eq $false) {
    throw 'This script installs the Windows x64 build. On Linux and macOS, use your package manager or the signal-cli README.'
}

New-Item -ItemType Directory -Force $InstallDir | Out-Null
$work = Join-Path $InstallDir ".download-$PID"
New-Item -ItemType Directory $work | Out-Null

try {
    # --- signal-cli -------------------------------------------------------
    Write-Step 'Looking up signal-cli'
    $releaseUrl = if ($SignalCliVersion -eq 'latest') {
        'https://api.github.com/repos/AsamK/signal-cli/releases/latest'
    } else {
        "https://api.github.com/repos/AsamK/signal-cli/releases/tags/v$SignalCliVersion"
    }
    $release = Invoke-RestMethod -Uri $releaseUrl -UseBasicParsing
    $version = $release.tag_name.TrimStart('v')
    $archiveName = "signal-cli-$version.tar.gz"
    $archiveAsset = $release.assets | Where-Object name -EQ $archiveName
    $sigAsset = $release.assets | Where-Object name -EQ "$archiveName.asc"
    if (-not $archiveAsset -or -not $sigAsset) { throw "Release v$version has no $archiveName with a signature." }

    Write-Step "Downloading signal-cli $version"
    $archive = Join-Path $work $archiveName
    $signature = "$archive.asc"
    Get-File $archiveAsset.browser_download_url $archive
    Get-File $sigAsset.browser_download_url $signature

    Write-Step 'Verifying the GPG signature'
    Test-SignalCliSignature $work $archive $signature

    $sigStage = Join-Path $work 'signal-cli-unpacked'
    New-Item -ItemType Directory $sigStage | Out-Null
    tar -xzf $archive -C $sigStage
    if ($LASTEXITCODE -ne 0) { throw 'Unpacking signal-cli failed.' }

    # --- Java -------------------------------------------------------------
    Write-Step "Looking up Eclipse Temurin $JavaVersion JRE"
    $assets = Invoke-RestMethod -UseBasicParsing -Uri ("https://api.adoptium.net/v3/assets/latest/$JavaVersion/hotspot" +
        '?os=windows&architecture=x64&image_type=jre&vendor=eclipse')
    $pkg = $assets[0].binary.package
    $jreVersion = $assets[0].version.openjdk_version

    Write-Step "Downloading Java $jreVersion"
    $zip = Join-Path $work $pkg.name
    Get-File $pkg.link $zip
    $hash = (Get-FileHash -Algorithm SHA256 $zip).Hash
    if ($hash -ne $pkg.checksum.ToUpperInvariant()) {
        throw 'The Java download does not match its SHA-256 checksum. Nothing was installed.'
    }
    $jreStage = Join-Path $work 'jre-unpacked'
    Expand-Archive -Path $zip -DestinationPath $jreStage

    # --- Install ----------------------------------------------------------
    Write-Step "Installing into $InstallDir"
    Install-Folder (Get-ChildItem $sigStage -Directory | Select-Object -First 1).FullName 'signal-cli'
    Install-Folder (Get-ChildItem $jreStage -Directory | Select-Object -First 1).FullName 'jre'

    # signal-cli's own .bat puts ~40 jar paths on one command line, which
    # passes cmd's 8191-character limit under a long install path. Java is
    # started directly instead, with its arguments in an @argfile (no length
    # limit). The arguments are read from signal-cli's .bat, so they follow
    # the release: JVM options, classpath in its order, main class.
    $bat = Get-Content (Join-Path $InstallDir 'signal-cli\bin\signal-cli.bat')
    $jvmOpts = ($bat | Where-Object { $_ -match '^set DEFAULT_JVM_OPTS=(.*)$' } | ForEach-Object { $Matches[1] }) -replace '"', ''
    $classpath = $bat | Where-Object { $_ -match '^set CLASSPATH=(.+)$' } | ForEach-Object { $Matches[1] }
    $mainClass = $bat | Where-Object { $_ -match '-classpath "%CLASSPATH%" (\S+) %\*' } | ForEach-Object { $Matches[1] }
    if (-not $classpath -or -not $mainClass) { throw "signal-cli's start script has an unexpected layout; the launcher needs updating." }
    $appHome = (Join-Path $InstallDir 'signal-cli') -replace '\\', '/'
    $jars = $classpath.Replace('%APP_HOME%', $appHome).Replace('\', '/') -split ';'
    $missing = $jars | Where-Object { -not (Test-Path $_) }
    if ($missing) { throw "signal-cli's classpath names files that are not there: $($missing -join ', ')" }
    $argLines = @()
    if ($jvmOpts) { $argLines += ($jvmOpts -split '\s+' | Where-Object { $_ }) }
    $argLines += '-classpath', ('"' + ($jars -join ';') + '"'), $mainClass
    Set-Content -Path (Join-Path $InstallDir 'signal-cli.args') -Value $argLines -Encoding ascii

    # The launcher uses the private Java and keeps signal-cli's unpacked
    # native library out of %TEMP% (signal-cli issue #2012), clearing old
    # copies that are not in use. cmd needs CRLF line endings.
    $launcher = @(
        '@echo off'
        'setlocal'
        'set "BASE=%~dp0"'
        'set "SIGNAL_TMP=%BASE%tmp"'
        'if not exist "%SIGNAL_TMP%" mkdir "%SIGNAL_TMP%"'
        'for /d %%D in ("%SIGNAL_TMP%\libsignal*") do rmdir /s /q "%%D" 2>nul'
        '"%BASE%jre\bin\java.exe" "-Djava.io.tmpdir=%SIGNAL_TMP%" "@%BASE%signal-cli.args" %*'
    ) -join "`r`n"
    [IO.File]::WriteAllText((Join-Path $InstallDir 'signal-cli.cmd'), $launcher + "`r`n", [Text.Encoding]::ASCII)

    # Record what was installed and from where; `doctor` can read this later.
    @{
        signal_cli   = $version
        java         = $jreVersion
        installed_at = (Get-Date).ToUniversalTime().ToString('o')
        signal_cli_key = $SignalCliKeyFingerprint
    } | ConvertTo-Json | Set-Content -Path (Join-Path $InstallDir 'versions.json') -Encoding utf8
} finally {
    Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
}

Write-Step 'Checking the installation'
$launcherPath = Join-Path $InstallDir 'signal-cli.cmd'
$reported = & $launcherPath --version 2>&1 | Select-Object -Last 1
if ($LASTEXITCODE -ne 0 -or "$reported" -notmatch [regex]::Escape($version)) {
    throw "signal-cli did not start correctly: $reported"
}
Write-Host "Installed: $reported, Java $jreVersion" -ForegroundColor Green
Write-Host "Launcher:  $launcherPath"
Write-Host ''
Write-Host 'If this is the first install, link it to your account by hand (docs/design.md, section 4):'
Write-Host "  & '$launcherPath' link -n `"signal-mcp`""
