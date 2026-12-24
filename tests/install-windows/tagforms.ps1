# Tag forms of the release line install.ps1 ships against signed local releases (Windows only).
# The line is read from install.ps1's $script:AgiLine. CI runs it once under pwsh and once under
# Windows PowerShell 5.1 (.github/workflows/install.yml); the shell running this script also runs
# install.ps1.
#
# -Staged is the TestStageSignedReleases output: trusted_root.json and one dist directory per
# release. Main line: 0.30.1, 0.31.0-dev.1, 0.31.0-exp.1, 0.30.0 signed for the main line;
# 0.31.0-dev.2 signed for refs/heads/gueyp and stable 0.30.2 signed for refs/heads/next.
# Gueyp line: 0.30.1-gueyp.1, 0.31.0-gueyp.dev.1, 0.31.0-gueyp.exp.1,
# 0.30.0-gueyp.exp.1, 0.30.0-gueyp.1 signed for refs/heads/gueyp;
# 0.31.0-gueyp.dev.2 signed for refs/heads/main. -CosignDir holds the test cosign.exe. Each
# install runs with -RequireSignature and its own -BinDir. On the gueyp line the rollback pin of
# 0.30.0-gueyp.exp.1 is followed by `agi self-update --channel experimental --dry-run`, which
# must find 0.31.0-gueyp.exp.1.
param(
    [Parameter(Mandatory = $true)][string]$Staged,
    [Parameter(Mandatory = $true)][string]$ReleaseServer,
    [Parameter(Mandatory = $true)][string]$CosignDir
)
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

if ($env:OS -ne 'Windows_NT') { throw 'tagforms.ps1 runs on Windows only' }

$repoRoot = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
$installer = Join-Path $repoRoot 'install.ps1'
$lineMatch = [regex]::Match([IO.File]::ReadAllText($installer), "(?m)^\`$script:AgiLine = '([a-z]+)'\r?$")
if (-not $lineMatch.Success) { throw 'tagforms: cannot read $script:AgiLine from install.ps1' }
$agiLine = $lineMatch.Groups[1].Value
if ($agiLine -ne 'main' -and $agiLine -ne 'gueyp') { throw "tagforms: install.ps1 has no known `$script:AgiLine (got '$agiLine')" }
$Staged = (Resolve-Path -LiteralPath $Staged).Path
$ReleaseServer = (Resolve-Path -LiteralPath $ReleaseServer).Path
$CosignDir = (Resolve-Path -LiteralPath $CosignDir).Path
$shell = (Get-Process -Id $PID).Path
$shellName = [IO.Path]::GetFileNameWithoutExtension($shell)

function Confirm-That([bool]$Condition, [string]$Message) {
    if (-not $Condition) { throw "tagforms FAIL ($shellName): $Message" }
}

# Run a program with extra process environment variables, restore them afterwards, and return
# its exit code and output. stderr is merged as error records and split off again, so it never
# turns into a PowerShell error (Windows PowerShell 5.1 throws on them under Stop).
function Invoke-Native([string]$Exe, [string[]]$ArgList, [hashtable]$EnvVars) {
    $saved = @{}
    foreach ($name in $EnvVars.Keys) {
        $saved[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
        [Environment]::SetEnvironmentVariable($name, $EnvVars[$name], 'Process')
    }
    $savedPreference = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try {
        $out = & $Exe @ArgList 2>&1
        $code = $LASTEXITCODE
    }
    finally {
        $ErrorActionPreference = $savedPreference
        foreach ($name in $saved.Keys) {
            [Environment]::SetEnvironmentVariable($name, $saved[$name], 'Process')
        }
    }
    $outLines = @()
    $errLines = @()
    foreach ($item in @($out)) {
        if ($item -is [System.Management.Automation.ErrorRecord]) {
            $errLines += $item.Exception.Message
        } else {
            $outLines += "$item"
        }
    }
    $stdout = $outLines -join "`n"
    $stderr = $errLines -join "`n"
    $combined = $stdout + "`n" + $stderr
    Write-Host "--- $Exe $($ArgList -join ' ') (exit $code)"
    Write-Host $combined
    return [pscustomobject]@{ Code = $code; Stdout = $stdout.Trim(); Output = $combined }
}

$script:Servers = @()

# Start releaseserver with one -dir per release (newest first) and return its base URL.
function Start-ReleaseServer([string[]]$DistDirs, [string]$Name) {
    $urlFile = Join-Path $script:Root "$Name.url"
    $argList = @()
    foreach ($d in $DistDirs) { $argList += @('-dir', ('"{0}"' -f $d)) }
    $argList += @('-url-file', ('"{0}"' -f $urlFile))
    $proc = Start-Process -FilePath $ReleaseServer -ArgumentList $argList -PassThru -WindowStyle Hidden `
        -RedirectStandardOutput (Join-Path $script:Root "$Name.out.log") `
        -RedirectStandardError (Join-Path $script:Root "$Name.err.log")
    $script:Servers += $proc
    $deadline = (Get-Date).AddSeconds(60)
    while (-not (Test-Path -LiteralPath $urlFile)) {
        if ($proc.HasExited) {
            $errText = [IO.File]::ReadAllText((Join-Path $script:Root "$Name.err.log"))
            throw "release server $Name exited early: $errText"
        }
        if ((Get-Date) -gt $deadline) { throw "release server $Name did not write $urlFile within 60 s" }
        Start-Sleep -Milliseconds 200
    }
    $url = ([IO.File]::ReadAllText($urlFile)).Trim()
    Write-Host "release server $Name serves $($DistDirs -join ', ') at $url"
    return $url
}

# Run install.ps1 as a child of the shell under test, signature required.
function Invoke-Installer([string[]]$ScriptArgs, [string]$BaseUrl, [string]$BinDir) {
    $all = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $installer) + $ScriptArgs + @('-RequireSignature', '-BinDir', $BinDir)
    $envVars = @{
        XDG_DATA_HOME                = (Join-Path $script:Root 'data')
        GH_CONFIG_DIR                = (Join-Path $script:Root 'ghconfig')
        GH_TOKEN                     = $null
        GITHUB_TOKEN                 = $null
        AGI_VERSION                  = $null
        AGENT_CONFIG_BIN_DIR         = $null
        AGI_RELEASE_BASE_URL         = $BaseUrl
        AGI_TEST_COSIGN_TRUSTED_ROOT = (Join-Path $Staged 'trusted_root.json')
        PATH                         = "$CosignDir;$env:PATH"
    }
    return Invoke-Native $shell $all $envVars
}

$script:Count = 0
function New-BinDir {
    $script:Count++
    return (Join-Path $script:Root "bin-$script:Count")
}

# The signers install.ps1 names for a version.
function Get-ExpectedIdentity([string]$Version) {
    if ($agiLine -ceq 'gueyp') { return 'release.yml@refs/heads/gueyp' }
    if ($Version -cmatch '-(dev|exp)\.') { return 'release.yml@refs/heads/main or next' }
    return 'release.yml@refs/heads/main'
}

# One install that must be refused for its signature and leave nothing behind.
function Confirm-Refused([string]$Label, [string]$BaseUrl, [string[]]$ScriptArgs) {
    $bin = New-BinDir
    $r = Invoke-Installer $ScriptArgs $BaseUrl $bin
    Confirm-That ($r.Code -ne 0) "${Label}: install.ps1 succeeded, want a refusal"
    Confirm-That ($r.Output.Contains('signature verification of checksums.txt failed')) "${Label}: output lacks the verification failure"
    Confirm-That (-not (Test-Path -LiteralPath (Join-Path $bin 'agi.exe'))) "${Label}: agi.exe was installed"
    Confirm-That (-not (Test-Path -LiteralPath (Join-Path $bin 'agi.receipt.json'))) "${Label}: a receipt was written"
    Write-Host "ok: $Label refused"
}

# One install that must succeed and leave a cosign-verified receipt for $Want.
function Confirm-Install([string]$Label, [string]$Want, [string]$BaseUrl, [string[]]$ScriptArgs) {
    $bin = New-BinDir
    $identity = Get-ExpectedIdentity $Want
    $r = Invoke-Installer $ScriptArgs $BaseUrl $bin
    Confirm-That ($r.Code -eq 0) "${Label}: install.ps1 exited $($r.Code), want 0"
    Confirm-That ($r.Output.Contains("verifying the signature of checksums.txt with cosign (identity $identity)")) "${Label}: output lacks the cosign verification line naming $identity"
    $receiptPath = Join-Path $bin 'agi.receipt.json'
    Confirm-That (Test-Path -LiteralPath $receiptPath) "${Label}: no receipt at $receiptPath"
    $receipt = ConvertFrom-Json -InputObject ([IO.File]::ReadAllText($receiptPath))
    Confirm-That ($receipt.version -ceq $Want) "${Label}: receipt version is [$($receipt.version)], want [$Want]"
    Confirm-That ($receipt.signature -ceq 'cosign') "${Label}: receipt signature is [$($receipt.signature)], want [cosign]"
    $v = Invoke-Native (Join-Path $bin 'agi.exe') @('--version') @{}
    Confirm-That ($v.Code -eq 0) "${Label}: agi.exe --version exited $($v.Code)"
    Write-Host "ok: $Label -> $Want"
}

$baseTemp = $env:RUNNER_TEMP
if ([string]::IsNullOrEmpty($baseTemp)) { $baseTemp = [IO.Path]::GetTempPath() }
$script:Root = Join-Path $baseTemp ('tagforms-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $script:Root | Out-Null

try {
    if ($agiLine -eq 'main') {
        $mainUrl = Start-ReleaseServer @(
            (Join-Path $Staged '0.31.0-exp.1'), (Join-Path $Staged '0.31.0-dev.1'),
            (Join-Path $Staged '0.30.1'), (Join-Path $Staged '0.30.0')) 'main'
        $otherUrl = Start-ReleaseServer @((Join-Path $Staged '0.31.0-dev.2')) 'other'

        Confirm-Install 'no channel' '0.30.1' $mainUrl @()
        Confirm-Install '-Channel development' '0.31.0-dev.1' $mainUrl @('-Channel', 'development')
        Confirm-Install '-Pre' '0.31.0-dev.1' $mainUrl @('-Pre')
        Confirm-Install '-Channel experimental' '0.31.0-exp.1' $mainUrl @('-Channel', 'experimental')
        Confirm-Install '-Version 0.30.0 (earlier main tag pinned)' '0.30.0' $mainUrl @('-Version', '0.30.0')
        $refused = 'gueyp-signed release'
    }
    else {
        $mainUrl = Start-ReleaseServer @(
            (Join-Path $Staged '0.31.0-gueyp.exp.1'), (Join-Path $Staged '0.31.0-gueyp.dev.1'),
            (Join-Path $Staged '0.30.1-gueyp.1'), (Join-Path $Staged '0.30.0-gueyp.exp.1'),
            (Join-Path $Staged '0.30.0-gueyp.1')) 'main'
        $otherUrl = Start-ReleaseServer @((Join-Path $Staged '0.31.0-gueyp.dev.2')) 'other'

        Confirm-Install 'no channel' '0.30.1-gueyp.1' $mainUrl @()
        Confirm-Install '-Channel development' '0.31.0-gueyp.dev.1' $mainUrl @('-Channel', 'development')
        Confirm-Install '-Pre' '0.31.0-gueyp.dev.1' $mainUrl @('-Pre')
        Confirm-Install '-Channel experimental' '0.31.0-gueyp.exp.1' $mainUrl @('-Channel', 'experimental')
        Confirm-Install '-Version 0.30.0-gueyp.1 (earlier gueyp tag pinned)' '0.30.0-gueyp.1' $mainUrl @('-Version', '0.30.0-gueyp.1')
        # Rollback (docs/release.md): pin the earlier experimental tag, then self-update on the
        # experimental channel finds the newer one.
        Confirm-Install '-Version 0.30.0-gueyp.exp.1 (rollback pin)' '0.30.0-gueyp.exp.1' $mainUrl @('-Version', '0.30.0-gueyp.exp.1')
        $rollbackBin = Join-Path $script:Root "bin-$script:Count"
        $check = Invoke-Native (Join-Path $rollbackBin 'agi.exe') @('self-update', '--channel', 'experimental', '--dry-run', '--json') @{
            XDG_DATA_HOME        = (Join-Path $script:Root 'data')
            GH_TOKEN             = $null
            GITHUB_TOKEN         = $null
            AGI_RELEASE_BASE_URL = $mainUrl
        }
        Confirm-That ($check.Code -eq 0) "rollback: agi.exe self-update --dry-run exited $($check.Code): $($check.Output)"
        Confirm-That ($check.Output.Contains('"version": "0.31.0-gueyp.exp.1"')) "rollback: self-update did not find 0.31.0-gueyp.exp.1: $($check.Output)"
        Confirm-That ($check.Output.Contains('"available": true')) "rollback: self-update reports no update available: $($check.Output)"
        Write-Host 'ok: rollback pin 0.30.0-gueyp.exp.1 -> self-update --channel experimental finds 0.31.0-gueyp.exp.1'
        $refused = 'main-signed release'
    }

    # A bundle signed for the other line's branch is not an identity of this line.
    Confirm-Refused $refused $otherUrl @('-Channel', 'development')
    if ($agiLine -ceq 'main') {
        # next signs only -dev.N and -exp.N, never a stable release.
        $nextUrl = Start-ReleaseServer @((Join-Path $Staged '0.30.2')) 'next-stable'
        Confirm-Refused 'next-signed stable release' $nextUrl @()
    }

    Write-Host ''
    Write-Host "tagforms: all cases passed ($shellName)"
}
finally {
    foreach ($p in $script:Servers) {
        if (-not $p.HasExited) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue }
    }
    Remove-Item -LiteralPath $script:Root -Recurse -Force -ErrorAction SilentlyContinue
}
