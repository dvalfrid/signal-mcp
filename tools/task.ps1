#!/usr/bin/env pwsh
<#
.SYNOPSIS
    Project task runner: the same commands locally and in CI.

.EXAMPLE
    ./tools/task.ps1 verify
    ./tools/task.ps1 test -Race
    ./tools/task.ps1 build -Version 0.2.0
    ./tools/task.ps1 installer -Version 0.2.0
#>
[CmdletBinding()]
param(
    [Parameter(Position = 0)]
    [ValidateSet('fmt', 'fmt-check', 'lint', 'test', 'vuln', 'tidy-check', 'verify', 'build', 'installer', 'setup')]
    [string]$Task = 'verify',

    # Run tests with the race detector (needs cgo and a C compiler; CI on Linux has both).
    [switch]$Race,

    # Version embedded in the binary by `build` (main.version).
    [string]$Version = 'dev',

    # Target for `build`, e.g. -GOOS linux -GOARCH arm64. Defaults to the host.
    [string]$GOOS = '',
    [string]$GOARCH = '',

    # Output path for `build` and `installer`.
    [string]$Out = '',

    # For `installer`: a folder that already holds signal-mcp.exe (signed in
    # a release), LICENSE, README.md and .env.example. Empty: build them.
    [string]$Src = '',

    # For `installer`: what `install-signal-cli.ps1 -Stage` made. Empty:
    # stage it now, from tools/installer-inputs.json.
    [string]$Stage = ''
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

# Pinned tools live in tools/go.mod. The argument is quoted on purpose:
# PowerShell splits an unquoted `-modfile=tools/go.mod` at the dot.
$toolsMod = '-modfile=tools/go.mod'

function Invoke-Native {
    param([string]$Exe, [string[]]$Arguments)
    Write-Host "> $Exe $($Arguments -join ' ')" -ForegroundColor DarkGray
    & $Exe @Arguments
    if ($LASTEXITCODE -ne 0) { throw "'$Exe $($Arguments -join ' ')' failed with exit code $LASTEXITCODE" }
}

function Invoke-Tool {
    param([string]$Name, [string[]]$Arguments)
    Invoke-Native 'go' (@('tool', $toolsMod, $Name) + $Arguments)
}

function Test-Tidy {
    # `go mod tidy -diff` prints the change and fails instead of writing it.
    Invoke-Native 'go' @('mod', 'tidy', '-diff')
    Push-Location tools
    try { Invoke-Native 'go' @('mod', 'tidy', '-diff') } finally { Pop-Location }
}

function Invoke-Test {
    $testArgs = @('test', '-count=1', '-coverprofile=coverage.out')
    if ($Race) { $testArgs += '-race' }
    Invoke-Native 'go' ($testArgs + @('./...'))
}

function Invoke-Build {
    $exe = if (($GOOS -eq '' -and $IsWindows) -or $GOOS -eq 'windows') { '.exe' } else { '' }
    $output = if ($Out) { $Out } else { "bin/signal-mcp$exe" }
    $env:CGO_ENABLED = '0'
    if ($GOOS) { $env:GOOS = $GOOS }
    if ($GOARCH) { $env:GOARCH = $GOARCH }
    try {
        Invoke-Native 'go' @('build', '-trimpath', "-ldflags=-s -w -X main.version=$Version", '-o', $output, './cmd/signal-mcp')
    } finally {
        Remove-Item Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue
    }
    Write-Host "Built $output ($Version)"
}

# The Windows x64 installer (installer/signal-mcp.nsi): signal-mcp, signal-cli
# and a private Java, from pinned and verified inputs. x64 only: libsignal
# has no Windows ARM64 library.
function Invoke-Installer {
    $makensis = if ($env:MAKENSIS) { $env:MAKENSIS }
    elseif (Get-Command makensis -ErrorAction SilentlyContinue) { 'makensis' }
    else { Join-Path ${env:ProgramFiles(x86)} 'NSIS/makensis.exe' }
    if (-not (Get-Command $makensis -ErrorAction SilentlyContinue)) { throw 'makensis (NSIS 3) not found: install NSIS, or set MAKENSIS' }
    # makensis reads the script in the Windows code page, so a non-ASCII
    # character shows as mojibake in the installer.
    foreach ($f in 'installer/signal-mcp.nsi', 'installer/THIRD-PARTY-NOTICES.txt') {
        $nonAscii = Select-String -Path $f -Pattern '[^\x00-\x7F]' -CaseSensitive
        if ($nonAscii) { throw "$f must be plain ASCII; line $($nonAscii[0].LineNumber) is not" }
    }

    $src = $Src
    if (-not $src) {
        $src = Join-Path $root 'bin/installer-src'
        New-Item -ItemType Directory -Force $src | Out-Null
        $installerOut = $Out
        $script:GOOS = 'windows'; $script:GOARCH = 'amd64'; $script:Out = Join-Path $src 'signal-mcp.exe'
        try { Invoke-Build } finally { $script:Out = $installerOut }
        Copy-Item LICENSE, README.md, .env.example $src
    }
    $stage = $Stage
    if (-not $stage) {
        $stage = Join-Path $root 'bin/installer-stage'
        if (Test-Path $stage) { Remove-Item -Recurse -Force $stage }
        & (Join-Path $PSScriptRoot 'install-signal-cli.ps1') -Stage $stage
    }

    # Everything the installer packs, in one folder.
    $payload = Join-Path $root 'bin/installer-payload'
    if (Test-Path $payload) { Remove-Item -Recurse -Force $payload }
    New-Item -ItemType Directory $payload | Out-Null
    foreach ($f in 'signal-mcp.exe', 'LICENSE', 'README.md', '.env.example') {
        $p = Join-Path $src $f
        if (-not (Test-Path $p)) { throw "$f is missing from $src" }
        Copy-Item $p $payload
    }
    foreach ($f in 'jre', 'signal-cli', 'signal-cli.cmd', 'signal-cli.args.in', 'versions.json') {
        $p = Join-Path $stage $f
        if (-not (Test-Path $p)) { throw "$f is missing from $stage" }
        Copy-Item -Recurse $p $payload
    }
    Copy-Item -Recurse installer/licenses $payload
    $pins = Get-Content tools/installer-inputs.json -Raw | ConvertFrom-Json
    $notices = (Get-Content installer/THIRD-PARTY-NOTICES.txt -Raw).
        Replace('{{VERSION}}', $Version).
        Replace('{{SIGNAL_CLI}}', $pins.signal_cli.version).
        Replace('{{SIGNAL_CLI_KEY}}', $pins.signal_cli.key_fingerprint).
        Replace('{{LIBSIGNAL}}', $pins.signal_cli.libsignal_version).
        Replace('{{JAVA}}', $pins.java.version)
    [IO.File]::WriteAllText((Join-Path $payload 'THIRD-PARTY-NOTICES.txt'), ($notices -replace "`r?`n", "`r`n"), [Text.Encoding]::ASCII)

    $output = if ($Out) { $Out } else { "bin/signal-mcp_${Version}_windows_amd64_setup.exe" }
    $output = [IO.Path]::GetFullPath((Join-Path $root $output))
    $fileVersion = if ($Version -match '^(\d+)\.(\d+)\.(\d+)') { "$($Matches[1]).$($Matches[2]).$($Matches[3]).0" } else { '0.0.0.0' }
    $copyright = (Get-Content LICENSE | Where-Object { $_ -like 'Copyright*' } | Select-Object -First 1)
    Invoke-Native $makensis @('-V2', "-DVERSION=$Version", "-DCOPYRIGHT=$copyright", "-DFILEVERSION=$fileVersion",
        "-DSRCDIR=$payload", "-DOUTFILE=$output", 'installer/signal-mcp.nsi')
    Write-Host "Built $output ($Version)"
}

switch ($Task) {
    'fmt'        { Invoke-Tool 'golangci-lint' @('fmt') }
    'fmt-check'  { Invoke-Tool 'golangci-lint' @('fmt', '--diff') }
    'lint'       { Invoke-Tool 'golangci-lint' @('run') }
    'test'       { Invoke-Test }
    'vuln'       { Invoke-Tool 'govulncheck' @('./...') }
    'tidy-check' { Test-Tidy }
    'build'      { Invoke-Build }
    'installer'  { Invoke-Installer }
    'setup' {
        # Build lefthook to a stable path first: the git hooks it installs
        # remember the binary's location, and `go tool` runs it from the
        # build cache, which can be cleaned.
        $exe = if ($IsWindows) { '.exe' } else { '' }
        $lefthook = Join-Path $root "bin/tools/lefthook$exe"
        Invoke-Native 'go' @('build', $toolsMod, '-o', $lefthook, 'github.com/evilmartians/lefthook/v2')
        Invoke-Native $lefthook @('install', '--force')
        # The pre-commit hook enforces this too; report it now, not at the first commit.
        Invoke-Native 'pwsh' @('-NoProfile', '-File', (Join-Path $PSScriptRoot 'check-signing.ps1'))
    }
    'verify' {
        Test-Tidy
        Invoke-Tool 'golangci-lint' @('fmt', '--diff')
        Invoke-Tool 'golangci-lint' @('run')
        Invoke-Test
        Invoke-Tool 'govulncheck' @('./...')
        Write-Host 'verify: all checks passed' -ForegroundColor Green
    }
}
