# DriveThru build targets for Windows, where make and sh are usually missing.
# Same targets as the Makefile; keep the two in step.
#
#   powershell -ExecutionPolicy Bypass -File make.ps1 check
param(
    [Parameter(Position = 0)][ValidateSet('check', 'test', 'windows', 'linux')][string]$Target = 'check',
    [string]$Version,
    # The Enterprise edition only installs on managed computers; false builds
    # the standard edition, which installs anywhere.
    [ValidateSet('true', 'false')][string]$Enterprise = 'true',
    # New files are not stored in the user's home directory on a server, only
    # edited there; false builds without this limit.
    [ValidateSet('true', 'false')][string]$HomeNoUpload = 'true',
    # true builds without S3 (Advanced Config, Add S3 Service).
    [ValidateSet('true', 'false')][string]$DisableS3 = 'false'
)
$ErrorActionPreference = 'Stop'
$pkg = './cmd/drivethru'
$name = 'drivethru'; $tags = @()
if ($Enterprise -eq 'false') { $name = 'drivethru-standard'; $tags = @('standard') }
if ($HomeNoUpload -eq 'false') { $name += '-home-upload'; $tags += 'home_upload' }
if ($DisableS3 -eq 'true') { $name += '-no-s3'; $tags += 'no_s3' }

# Runs go with the given target OS and stops the script when it fails.
# Options are given as -name=value: Windows PowerShell drops empty arguments.
function Invoke-Go([string]$Os, [string]$Arch, [string[]]$GoArgs) {
    $env:GOOS = $Os; $env:GOARCH = $Arch
    Write-Host "GOOS=$Os GOARCH=$Arch go $GoArgs"
    & go $GoArgs
    if ($LASTEXITCODE -ne 0) { throw "go $($GoArgs[0]) failed" }
}

function Build-Exe([string]$Os, [string]$Arch, [string]$Out, [string[]]$Tags, [string]$LdExtra) {
    Invoke-Go $Os $Arch @('build', '-trimpath', "-tags=$($Tags -join ',')", '-ldflags', "-s -w -X main.version=$Version$LdExtra", '-o', $Out, $pkg)
}

$saved = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
Push-Location $PSScriptRoot
try {
    $env:CGO_ENABLED = '0' # cgofuse talks to WinFsp without cgo
    if (-not $Version) {
        $Version = git describe --tags --always --dirty
        if (-not $Version) { $Version = 'dev' }
    }
    switch ($Target) {
        'check' {
            $bad = gofmt -l .
            if ($LASTEXITCODE -ne 0) { throw 'gofmt failed' }
            if ($bad) { $bad; throw 'gofmt: the files above need formatting (gofmt -w)' }
            foreach ($t in '', ',standard,home_upload,no_s3') {
                Invoke-Go '' '' @('vet', "-tags=cmount$t", './...')
                Invoke-Go 'linux' '' @('vet', "-tags=$($t.Trim(','))", './...')
                Invoke-Go 'darwin' '' @('vet', "-tags=$($t.Trim(','))", './internal/...')
            }
            Invoke-Go '' '' @('test', '-tags=cmount', './...')
            Invoke-Go '' '' @('test', '-tags=cmount,standard,no_s3', './cmd/...', './internal/managed')
        }
        'test' { Invoke-Go '' '' @('test', '-tags=cmount', './...') }
        'windows' {
            $winver = '0.0.0'
            if ($Version -match '^v([0-9][0-9.]*)$') { $winver = $Matches[1] }
            foreach ($a in 'amd64', 'arm64') {
                Invoke-Go '' '' @('run', './cmd/drivethru-winres', '-arch', $a, '-version', $winver, '-o', "cmd/drivethru/rsrc_windows_$a.syso")
                Build-Exe 'windows' $a "dist/$name-windows-$a.exe" (@('cmount') + $tags) ' -H windowsgui'
            }
        }
        'linux' {
            foreach ($a in 'amd64', 'arm64') { Build-Exe 'linux' $a "dist/$name-linux-$a" $tags '' }
        }
    }
} finally {
    Pop-Location
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $saved
}
