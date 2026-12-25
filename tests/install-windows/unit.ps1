# Unit tier for install.ps1: pure functions only, no network, registry or install.
# Runs under pwsh (also on Linux) and Windows PowerShell 5.1:
#   pwsh -NoProfile -File tests/install-windows/unit.ps1
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$script:Failed = 0
$script:Passed = 0

# Compare as strings (case-sensitive); $null only equals $null.
function Confirm-Equal {
    param([string]$Name, $Want, $Got)
    $same = $false
    if ($null -eq $Want) {
        $same = ($null -eq $Got)
    }
    elseif ($null -ne $Got) {
        $same = ([string]$Want -ceq [string]$Got) -and (@($Got).Count -eq 1)
    }
    if ($same) {
        $script:Passed++
        Write-Host "ok   $Name"
    }
    else {
        $script:Failed++
        Write-Host "FAIL $Name"
        Write-Host "     want: [$Want]"
        Write-Host "     got:  [$Got]"
    }
}

# The block must throw (install.ps1 reports bad input by throwing).
# With $Contains the error message must contain that text too.
function Confirm-Throw {
    param([string]$Name, [scriptblock]$Block, [string[]]$Contains = @())
    $threw = $false
    try { & $Block | Out-Null } catch {
        $threw = $true
        foreach ($text in $Contains) {
            if (-not $_.Exception.Message.Contains($text)) { $threw = $false }
        }
    }
    if ($threw) {
        $script:Passed++
        Write-Host "ok   $Name"
    }
    else {
        $script:Failed++
        Write-Host "FAIL $Name (did not throw)"
    }
}

$repoRoot = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
$installer = Join-Path $repoRoot 'install.ps1'
. $installer

# ---- semver validity
# install.sh's regex (-[0-9A-Za-z.-]+) accepts these; install.ps1 keeps parity.
foreach ($v in @('1.0.0-01', '1.0.0-alpha..1')) {
    Confirm-Equal "semver valid like install.sh: $v" $true (Test-AgiSemver $v)
}
foreach ($v in @('0.0.0', '1.0.0', '0.30.0-0', '1.2.3-alpha.1', '1.0.0-0A.is.legal', '1.0.0+build.5', '1.2.3-rc.1+build.5', '10.20.30')) {
    Confirm-Equal "semver valid: $v" $true (Test-AgiSemver $v)
}
foreach ($v in @('', '1.0', '1', '01.0.0', '1.00.0', '1.0.00', 'v1.0.0', '1.0.0-', '1.0.0+', 'a.b.c', '1.0.0 ', '1.0.0-al_pha')) {
    Confirm-Equal "semver invalid: [$v]" $false (Test-AgiSemver $v)
}

# ---- prerelease
Confirm-Equal 'prerelease: 1.0.0-rc.1' $true (Test-AgiPrerelease '1.0.0-rc.1')
Confirm-Equal 'prerelease: 0.30.0-0.snapshot+abc' $true (Test-AgiPrerelease '0.30.0-0.snapshot+abc')
Confirm-Equal 'prerelease: 1.0.0 is not' $false (Test-AgiPrerelease '1.0.0')
Confirm-Equal 'prerelease: hyphen in build metadata is not' $false (Test-AgiPrerelease '1.0.0+a-b')

# ---- Compare-AgiSemver: semver.org precedence chain
$chain = @('1.0.0-alpha', '1.0.0-alpha.1', '1.0.0-alpha.beta', '1.0.0-beta', '1.0.0-beta.2', '1.0.0-beta.11', '1.0.0-rc.1', '1.0.0')
for ($i = 0; $i -lt ($chain.Length - 1); $i++) {
    $lo = $chain[$i]
    $hi = $chain[$i + 1]
    Confirm-Equal "compare: $lo < $hi" -1 (Compare-AgiSemver $lo $hi)
    Confirm-Equal "compare: $hi > $lo" 1 (Compare-AgiSemver $hi $lo)
}
Confirm-Equal 'compare: equal' 0 (Compare-AgiSemver '1.2.3' '1.2.3')
Confirm-Equal 'compare: build metadata ignored' 0 (Compare-AgiSemver '1.0.0+a' '1.0.0+b')
Confirm-Equal 'compare: numeric not lexical' -1 (Compare-AgiSemver '1.9.0' '1.10.0')
Confirm-Equal 'compare: major wins' 1 (Compare-AgiSemver '2.0.0' '1.99.99')
Confirm-Equal 'compare: pre-release below its release (0.30.0-0.snapshot+abc < 0.30.0+snapshot.abc)' -1 (Compare-AgiSemver '0.30.0-0.snapshot+abc' '0.30.0+snapshot.abc')
Confirm-Equal 'compare: numeric identifier below alphanumeric' -1 (Compare-AgiSemver '1.0.0-1' '1.0.0-a')
Confirm-Equal 'compare: shorter identifier list is lower' -1 (Compare-AgiSemver '1.0.0-alpha' '1.0.0-alpha.0')

# ---- Select-AgiRelease (the main line, mirrors Go pick)
$fixture = @(
    'v0.29.0', 'v0.30.0', 'v0.31.0', 'v0.31.1-dev.1', 'v0.32.0-dev.2', 'v0.32.0-dev.10',
    'v0.31.5-exp.1', 'v0.33.0-exp.3', 'v0.40.0-gueyp.1', 'v0.41.0-gueyp.dev.1',
    'v0.42.0-gueyp.exp.1', 'v0.50.0-alpha.1', 'v0.50.0-rc.1', 'v0.34.0-dev'
)
Confirm-Equal 'select: stable picks the newest stable tag' '0.31.0' (Select-AgiRelease -Tags $fixture -Line 'main' -Channel 'stable')
Confirm-Equal 'select: development picks the highest -dev.N numerically' '0.32.0-dev.10' (Select-AgiRelease -Tags $fixture -Line 'main' -Channel 'development')
Confirm-Equal 'select: experimental picks the highest -exp.N' '0.33.0-exp.3' (Select-AgiRelease -Tags $fixture -Line 'main' -Channel 'experimental')
foreach ($ch in @('stable', 'development', 'experimental')) {
    $picked = Select-AgiRelease -Tags $fixture -Line 'main' -Channel $ch
    Confirm-Equal "select: $ch never picks a gueyp, alpha, rc or counterless tag" $false ([bool]($picked -match 'gueyp|alpha|rc|-dev$'))
    Confirm-Equal "select: $ch gueyp-only list gives null" $null (Select-AgiRelease -Tags @('v0.40.0-gueyp.1', 'v0.40.0-gueyp.dev.1', 'v0.40.0-gueyp.exp.1') -Line 'main' -Channel $ch)
    Confirm-Equal "select: $ch alpha-only list gives null" $null (Select-AgiRelease -Tags @('v0.50.0-alpha.1', 'v0.50.0-rc.1', 'v0.34.0-dev') -Line 'main' -Channel $ch)
    Confirm-Equal "select: $ch below-minimum list gives null" $null (Select-AgiRelease -Tags @('v0.29.0', 'v0.26.5') -Line 'main' -Channel $ch)
}
Confirm-Equal 'select: development takes a stable of the same core over its dev tag' '0.32.0' (Select-AgiRelease -Tags @('v0.32.0', 'v0.32.0-dev.5') -Line 'main' -Channel 'development')
Confirm-Equal 'select: experimental takes a stable of the same core over its exp tag' '0.32.0' (Select-AgiRelease -Tags @('v0.32.0-exp.5', 'v0.32.0') -Line 'main' -Channel 'experimental')
Confirm-Equal 'select: development never takes an exp tag' '0.31.0' (Select-AgiRelease -Tags @('v0.31.0', 'v0.33.0-exp.3') -Line 'main' -Channel 'development')
Confirm-Equal 'select: experimental never takes a dev tag' '0.31.0' (Select-AgiRelease -Tags @('v0.31.0', 'v0.33.0-dev.3') -Line 'main' -Channel 'experimental')
Confirm-Equal 'select: build metadata is on no channel' $null (Select-AgiRelease -Tags @('v0.31.0+snapshot.abc', 'v0.31.0-dev.1+abc') -Line 'main' -Channel 'development')
Confirm-Equal 'select: leading-zero counter is on no channel' $null (Select-AgiRelease -Tags @('v0.31.0-dev.01') -Line 'main' -Channel 'development')
Confirm-Equal 'select: skips non-v and invalid tags' '0.30.1' (Select-AgiRelease -Tags @('0.99.0', 'vfoo', 'v01.0.0', 'v0.30.1') -Line 'main' -Channel 'stable')
Confirm-Equal 'select: gueyp stable picks the gueyp stable tag' '0.40.0-gueyp.1' (Select-AgiRelease -Tags $fixture -Line 'gueyp' -Channel 'stable')
Confirm-Equal 'select: gueyp development picks the highest gueyp dev tag' '0.41.0-gueyp.dev.2' (Select-AgiRelease -Tags ($fixture + 'v0.41.0-gueyp.dev.2') -Line 'gueyp' -Channel 'development')
Confirm-Equal 'select: gueyp experimental picks the gueyp exp tag' '0.42.0-gueyp.exp.1' (Select-AgiRelease -Tags $fixture -Line 'gueyp' -Channel 'experimental')
Confirm-Equal 'select: gueyp development takes a stable of the same core over its dev tag' '0.32.0-gueyp.1' (Select-AgiRelease -Tags @('v0.32.0-gueyp.1', 'v0.32.0-gueyp.dev.5') -Line 'gueyp' -Channel 'development')
Confirm-Equal 'select: gueyp development takes a stable of the same core over its dev tag listed last' '0.32.0-gueyp.1' (Select-AgiRelease -Tags @('v0.32.0-gueyp.dev.5', 'v0.32.0-gueyp.1') -Line 'gueyp' -Channel 'development')
Confirm-Equal 'select: gueyp development takes a newer dev tag over a stable' '0.32.1-gueyp.dev.1' (Select-AgiRelease -Tags @('v0.32.0-gueyp.2', 'v0.32.1-gueyp.dev.1') -Line 'gueyp' -Channel 'development')
Confirm-Equal 'select: gueyp experimental takes a stable of the same core over its exp tag' '0.32.0-gueyp.1' (Select-AgiRelease -Tags @('v0.32.0-gueyp.1', 'v0.32.0-gueyp.exp.5') -Line 'gueyp' -Channel 'experimental')
Confirm-Equal 'select: gueyp experimental takes a stable of the same core over its exp tag listed last' '0.32.0-gueyp.1' (Select-AgiRelease -Tags @('v0.32.0-gueyp.exp.5', 'v0.32.0-gueyp.1') -Line 'gueyp' -Channel 'experimental')
Confirm-Equal 'select: gueyp experimental takes a newer exp tag over a stable' '0.32.1-gueyp.exp.1' (Select-AgiRelease -Tags @('v0.32.0-gueyp.2', 'v0.32.1-gueyp.exp.1') -Line 'gueyp' -Channel 'experimental')
Confirm-Equal 'select: gueyp development takes the highest stable of the same core' '0.32.0-gueyp.10' (Select-AgiRelease -Tags @('v0.32.0-gueyp.2', 'v0.32.0-gueyp.dev.5', 'v0.32.0-gueyp.10') -Line 'gueyp' -Channel 'development')
Confirm-Equal 'select: gueyp never takes main-form tags' $null (Select-AgiRelease -Tags @('v0.31.0', 'v0.32.0-dev.2', 'v0.33.0-exp.3') -Line 'gueyp' -Channel 'development')
Confirm-Equal 'select: an unknown line has no tags' $null (Select-AgiRelease -Tags $fixture -Line 'other' -Channel 'stable')
Confirm-Equal 'select: empty list gives null' $null (Select-AgiRelease -Tags @() -Line 'main' -Channel 'stable')

# ---- Compare-AgiRelease (the cases of TestCompareRelease in internal/selfupdate that apply to one line)
Confirm-Equal 'compare release: 0.31.0 with 0.31.0-dev.2' 1 (Compare-AgiRelease 'main' '0.31.0' '0.31.0-dev.2')
Confirm-Equal 'compare release: 0.31.0-dev.2 with 0.31.0' -1 (Compare-AgiRelease 'main' '0.31.0-dev.2' '0.31.0')
Confirm-Equal 'compare release: 0.31.0-dev.10 with 0.31.0-dev.9' 1 (Compare-AgiRelease 'main' '0.31.0-dev.10' '0.31.0-dev.9')
Confirm-Equal 'compare release: 0.31.0-dev.1 with 0.31.0-dev.1' 0 (Compare-AgiRelease 'main' '0.31.0-dev.1' '0.31.0-dev.1')
Confirm-Equal 'compare release: 0.32.0-dev.1 with 0.31.0' 1 (Compare-AgiRelease 'main' '0.32.0-dev.1' '0.31.0')
Confirm-Equal 'compare release: 0.31.0-gueyp.1 with 0.31.0-gueyp.dev.3' 1 (Compare-AgiRelease 'gueyp' '0.31.0-gueyp.1' '0.31.0-gueyp.dev.3')
Confirm-Equal 'compare release: 0.31.0-gueyp.dev.3 with 0.31.0-gueyp.1' -1 (Compare-AgiRelease 'gueyp' '0.31.0-gueyp.dev.3' '0.31.0-gueyp.1')
Confirm-Equal 'compare release: 0.31.0-gueyp.1 with 0.31.0-gueyp.exp.1' 1 (Compare-AgiRelease 'gueyp' '0.31.0-gueyp.1' '0.31.0-gueyp.exp.1')
Confirm-Equal 'compare release: 0.32.0-gueyp.dev.1 with 0.31.0-gueyp.1' 1 (Compare-AgiRelease 'gueyp' '0.32.0-gueyp.dev.1' '0.31.0-gueyp.1')
Confirm-Equal 'compare release: 0.31.0-gueyp.dev.2 with 0.31.0-gueyp.dev.10' -1 (Compare-AgiRelease 'gueyp' '0.31.0-gueyp.dev.2' '0.31.0-gueyp.dev.10')
Confirm-Equal 'compare release: 0.31.0-gueyp.2 with 0.31.0-gueyp.1' 1 (Compare-AgiRelease 'gueyp' '0.31.0-gueyp.2' '0.31.0-gueyp.1')

# ---- Get-AgiTagChannel
Confirm-Equal 'tag channel: stable' 'stable' (Get-AgiTagChannel -Line 'main' -Version '0.30.0')
Confirm-Equal 'tag channel: dev' 'development' (Get-AgiTagChannel -Line 'main' -Version '0.30.0-dev.0')
Confirm-Equal 'tag channel: exp' 'experimental' (Get-AgiTagChannel -Line 'main' -Version '0.30.0-exp.12')
Confirm-Equal 'tag channel: gueyp is none' $null (Get-AgiTagChannel -Line 'main' -Version '0.30.0-gueyp.1')
Confirm-Equal 'tag channel: dev without counter is none' $null (Get-AgiTagChannel -Line 'main' -Version '0.30.0-dev')
Confirm-Equal 'tag channel: gueyp stable' 'stable' (Get-AgiTagChannel -Line 'gueyp' -Version '0.30.0-gueyp.1')
Confirm-Equal 'tag channel: gueyp dev' 'development' (Get-AgiTagChannel -Line 'gueyp' -Version '0.30.0-gueyp.dev.3')
Confirm-Equal 'tag channel: gueyp exp' 'experimental' (Get-AgiTagChannel -Line 'gueyp' -Version '0.30.0-gueyp.exp.12')
Confirm-Equal 'tag channel: main form is none on gueyp' $null (Get-AgiTagChannel -Line 'gueyp' -Version '0.30.0')
Confirm-Equal 'tag channel: main dev form is none on gueyp' $null (Get-AgiTagChannel -Line 'gueyp' -Version '0.30.0-dev.1')
Confirm-Equal 'tag channel: gueyp without counter is none' $null (Get-AgiTagChannel -Line 'gueyp' -Version '0.30.0-gueyp')
Confirm-Equal 'tag channel: gueyp leading-zero counter is none' $null (Get-AgiTagChannel -Line 'gueyp' -Version '0.30.0-gueyp.01')
Confirm-Equal 'tag channel: gueyp build metadata is none' $null (Get-AgiTagChannel -Line 'gueyp' -Version '0.30.0-gueyp.1+abc')
Confirm-Equal 'tag channel: unknown line is none' $null (Get-AgiTagChannel -Line 'Main' -Version '0.30.0')

# ---- Get-AgiLineIdentityRegexp
$idMain = 'https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/main'
$idNext = 'https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/next'
$idGueyp = 'https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/gueyp'
$reMain = Get-AgiLineIdentityRegexp 'main' '0.31.0'
$reDev = Get-AgiLineIdentityRegexp 'main' '0.31.0-dev.1'
$reGueyp = Get-AgiLineIdentityRegexp 'gueyp' '0.31.0-gueyp.1'
Confirm-Equal 'identity: a stable main release accepts main' $true ($idMain -cmatch $reMain)
Confirm-Equal 'identity: a stable main release rejects next' $false ($idNext -cmatch $reMain)
Confirm-Equal 'identity: a stable main release rejects gueyp' $false ($idGueyp -cmatch $reMain)
Confirm-Equal 'identity: a dev release accepts main' $true ($idMain -cmatch $reDev)
Confirm-Equal 'identity: a dev release accepts next' $true ($idNext -cmatch $reDev)
Confirm-Equal 'identity: a dev release rejects gueyp' $false ($idGueyp -cmatch $reDev)
Confirm-Equal 'identity: an exp release accepts the dev signers' $reDev (Get-AgiLineIdentityRegexp 'main' '0.31.0-exp.2')
foreach ($v in @('0.31.0-rc.1', '0.31.0-dev', '0.31.0-dev.01', '0.31.0+dev.1', '0.31.0-gueyp.dev.1', '')) {
    Confirm-Equal "identity: main version '$v' accepts main only" $reMain (Get-AgiLineIdentityRegexp 'main' $v)
}
Confirm-Equal 'identity name: stable main' 'release.yml@refs/heads/main' (Get-AgiLineIdentityName 'main' '0.31.0')
Confirm-Equal 'identity name: dev main' 'release.yml@refs/heads/main or next' (Get-AgiLineIdentityName 'main' '0.31.0-dev.1')
Confirm-Equal 'identity name: gueyp' 'release.yml@refs/heads/gueyp' (Get-AgiLineIdentityName 'gueyp' '0.31.0-gueyp.1')
Confirm-Equal 'identity: gueyp matches gueyp' $true ($idGueyp -cmatch $reGueyp)
Confirm-Equal 'identity: gueyp rejects main' $false ($idMain -cmatch $reGueyp)
Confirm-Equal 'identity: gueyp rejects next' $false ($idNext -cmatch $reGueyp)
Confirm-Equal 'identity: unknown line is null' $null (Get-AgiLineIdentityRegexp 'Main' '0.31.0')

# ---- Resolve-AgiChannel
Confirm-Equal 'channel: none given is empty' '' (Resolve-AgiChannel -Channel '' -ChannelGiven $false -Pre $false)
Confirm-Equal 'channel: -Pre is development' 'development' (Resolve-AgiChannel -Channel '' -ChannelGiven $false -Pre $true)
foreach ($ch in @('stable', 'development', 'experimental')) {
    Confirm-Equal "channel: -Channel $ch" $ch (Resolve-AgiChannel -Channel $ch -ChannelGiven $true -Pre $false)
}
Confirm-Throw 'channel: -Pre with -Channel' { Resolve-AgiChannel -Channel 'development' -ChannelGiven $true -Pre $true } @('give only one of -Channel and -Pre')
Confirm-Throw 'channel: -Pre with an unknown -Channel is still the one-flag error' { Resolve-AgiChannel -Channel 'x' -ChannelGiven $true -Pre $true } @('give only one of -Channel and -Pre')
Confirm-Throw 'channel: unknown value' { Resolve-AgiChannel -Channel 'nightly' -ChannelGiven $true -Pre $false } @('unknown channel: nightly (want stable, development or experimental)')
Confirm-Throw 'channel: case-sensitive' { Resolve-AgiChannel -Channel 'Stable' -ChannelGiven $true -Pre $false } @('unknown channel: Stable')
Confirm-Throw 'channel: empty value' { Resolve-AgiChannel -Channel '' -ChannelGiven $true -Pre $false } @('-Channel needs a value')

# ---- Resolve-AgiReleaseBase
Confirm-Equal 'base: https host' 'https://x' (Resolve-AgiReleaseBase 'https://x')
Confirm-Equal 'base: loopback with trailing slash stripped' 'http://127.0.0.1:8080' (Resolve-AgiReleaseBase 'http://127.0.0.1:8080/')
Confirm-Equal 'base: localhost' 'http://localhost:1' (Resolve-AgiReleaseBase 'http://localhost:1')
Confirm-Equal 'base: ipv6 loopback' 'http://[::1]:9' (Resolve-AgiReleaseBase 'http://[::1]:9')
Confirm-Throw 'base: http to a real host is refused' { Resolve-AgiReleaseBase 'http://example.com:80' }
Confirm-Throw 'base: loopback without a port is refused' { Resolve-AgiReleaseBase 'http://127.0.0.1' }
Confirm-Throw 'base: ftp is refused' { Resolve-AgiReleaseBase 'ftp://example.com' }
Confirm-Throw 'base: space is refused' { Resolve-AgiReleaseBase 'https://exa mple.com' }
Confirm-Throw 'base: quote is refused' { Resolve-AgiReleaseBase 'https://exa"mple.com' }

# ---- Get-AgiListingToken
$api = 'https://api.github.com'
Confirm-Equal 'token: GH_TOKEN wins' 'tok_a' (Get-AgiListingToken -ApiBase $api -Env @{ GH_TOKEN = 'tok_a'; GITHUB_TOKEN = 'tok_b' })
Confirm-Equal 'token: GITHUB_TOKEN fallback' 'tok_b' (Get-AgiListingToken -ApiBase $api -Env @{ GITHUB_TOKEN = 'tok_b' })
Confirm-Equal 'token: allowed punctuation' 'ghp_ab-c.d' (Get-AgiListingToken -ApiBase $api -Env @{ GH_TOKEN = 'ghp_ab-c.d' })
Confirm-Equal 'token: none set' $null (Get-AgiListingToken -ApiBase $api -Env @{})
Confirm-Equal 'token: never sent to another base' $null (Get-AgiListingToken -ApiBase 'http://127.0.0.1:1' -Env @{ GH_TOKEN = 'tok_a' })
Confirm-Equal 'token: bad characters go anonymous' $null (Get-AgiListingToken -ApiBase $api -Env @{ GH_TOKEN = 'bad token!' })

# ---- Select-AgiArch (native, registry, OS, WOW64 env, process env)
Confirm-Equal 'arch: AMD64 process env' 'amd64' (Select-AgiArch '' '' '' '' 'AMD64')
Confirm-Equal 'arch: ARM64 process env' 'arm64' (Select-AgiArch '' '' '' '' 'ARM64')
Confirm-Equal 'arch: x86 process under WOW64' 'amd64' (Select-AgiArch '' '' '' 'AMD64' 'x86')
Confirm-Equal 'arch: ARM64 emulating AMD64 via native' 'arm64' (Select-AgiArch 'ARM64' '' 'X64' '' 'AMD64')
Confirm-Equal 'arch: ARM64 emulating AMD64 via registry' 'arm64' (Select-AgiArch '' 'ARM64' 'X64' '' 'AMD64')
Confirm-Equal 'arch: OSArchitecture Arm64' 'arm64' (Select-AgiArch '' '' 'Arm64' '' 'AMD64')
Confirm-Equal 'arch: x86_64' 'amd64' (Select-AgiArch '' '' 'x86_64' '' '')
Confirm-Equal 'arch: aarch64' 'arm64' (Select-AgiArch 'aarch64' '' '' '' '')
Confirm-Throw 'arch: x86 unsupported' { Select-AgiArch '' '' '' '' 'x86' } @('unsupported architecture: x86', 'amd64 and arm64')
Confirm-Throw 'arch: all empty' { Select-AgiArch '' '' '' '' '' } @('could not detect the architecture')

# ---- Test-AgiTransientError
Confirm-Equal 'transient: sharing violation' $true (Test-AgiTransientError (New-Object System.IO.IOException('x', -2147024864)))
Confirm-Equal 'transient: lock violation' $true (Test-AgiTransientError (New-Object System.IO.IOException('x', -2147024863)))
Confirm-Equal 'transient: access denied exception' $true (Test-AgiTransientError (New-Object System.UnauthorizedAccessException('x')))
Confirm-Equal 'transient: file not found' $false (Test-AgiTransientError (New-Object System.IO.IOException('x', -2147024894)))
$innerShare = New-Object System.IO.IOException('x', -2147024864)
Confirm-Equal 'transient: wrapped sharing violation' $true (Test-AgiTransientError (New-Object System.Management.Automation.MethodInvocationException('m', $innerShare)))

# ---- Invoke-AgiRetry
$script:RetryCalls = 0
Invoke-AgiRetry {
    $script:RetryCalls++
    if ($script:RetryCalls -lt 3) { throw (New-Object System.IO.IOException('busy', -2147024864)) }
}
Confirm-Equal 'retry: transient error is retried until it passes' 3 $script:RetryCalls
$script:RetryCalls = 0
Confirm-Throw 'retry: non-transient error is rethrown at once' {
    Invoke-AgiRetry {
        $script:RetryCalls++
        throw (New-Object System.IO.IOException('gone', -2147024894))
    }
}
Confirm-Equal 'retry: non-transient error runs once' 1 $script:RetryCalls

# ---- update lock (agi.exe.updating, as self-update's acquireUpdateLock)
$lockDir = Join-Path ([IO.Path]::GetTempPath()) ('agi-unit.' + [IO.Path]::GetRandomFileName())
New-Item -ItemType Directory -Path $lockDir | Out-Null
try {
    $lock = Join-Path $lockDir 'agi.exe.updating'
    Enter-AgiUpdateLock $lock
    Confirm-Equal 'update lock: created' $true ([IO.File]::Exists($lock))
    Confirm-Throw 'update lock: a fresh lock refuses a second update' { Enter-AgiUpdateLock $lock } @('another agi update is running')
    Exit-AgiUpdateLock $lock
    Confirm-Equal 'update lock: released' $false ([IO.File]::Exists($lock))
    [IO.File]::WriteAllText($lock, '')
    [IO.File]::SetLastWriteTimeUtc($lock, [datetime]::UtcNow.AddMinutes(-11))
    Enter-AgiUpdateLock $lock
    Confirm-Equal 'update lock: a stale lock is taken over' $true (([datetime]::UtcNow - [IO.File]::GetLastWriteTimeUtc($lock)).TotalMinutes -lt 1)
    Exit-AgiUpdateLock $lock
}
finally {
    Remove-Item -LiteralPath $lockDir -Recurse -Force
}

# ---- Install-AgiFileSet (works on any OS: plain file renames)
$setDir = Join-Path ([IO.Path]::GetTempPath()) ('agi-unit.' + [IO.Path]::GetRandomFileName().Replace('.', ''))
[void](New-Item -ItemType Directory -Path (Join-Path $setDir 'src') -Force)
[void](New-Item -ItemType Directory -Path (Join-Path $setDir 'a') -Force)
[void](New-Item -ItemType Directory -Path (Join-Path $setDir 'b') -Force)
try {
    $srcA = Join-Path (Join-Path $setDir 'src') 'agi.exe'
    $srcB = Join-Path (Join-Path $setDir 'src') 'shim.exe'
    $tgtA = Join-Path (Join-Path $setDir 'a') 'agi.exe'
    $tgtB = Join-Path (Join-Path $setDir 'b') 'agi.exe'
    [IO.File]::WriteAllText($srcA, 'new-a')
    [IO.File]::WriteAllText($srcB, 'new-b')
    [IO.File]::WriteAllText($tgtA, 'old-a')
    [IO.File]::WriteAllText($tgtB, 'old-b')
    [IO.File]::WriteAllText($tgtA + '.old', 'stale')
    Install-AgiFileSet @(@($srcA, $tgtA), @($srcB, $tgtB))
    Confirm-Equal 'fileset: first target replaced' 'new-a' ([IO.File]::ReadAllText($tgtA))
    Confirm-Equal 'fileset: second target replaced' 'new-b' ([IO.File]::ReadAllText($tgtB))
    Confirm-Equal 'fileset: no .old left' 0 @(Get-ChildItem -LiteralPath (Join-Path $setDir 'a'), (Join-Path $setDir 'b') -Force | Where-Object { $_.Name -ne 'agi.exe' }).Count

    # A missing second source fails during staging, before anything is swapped;
    # the swap rollback itself is covered by e2e scenario 2c (a locked launcher).
    [IO.File]::WriteAllText($tgtA, 'keep-a')
    [IO.File]::WriteAllText($tgtB, 'keep-b')
    Confirm-Throw 'fileset: a missing source aborts' {
        Install-AgiFileSet @(@($srcA, $tgtA), @((Join-Path (Join-Path $setDir 'src') 'missing.exe'), $tgtB))
    } @('could not write to')
    Confirm-Equal 'fileset: abort keeps the first target' 'keep-a' ([IO.File]::ReadAllText($tgtA))
    Confirm-Equal 'fileset: abort keeps the second target' 'keep-b' ([IO.File]::ReadAllText($tgtB))
    Confirm-Equal 'fileset: abort leaves no .new' 0 @(Get-ChildItem -LiteralPath (Join-Path $setDir 'a'), (Join-Path $setDir 'b') -Force | Where-Object { $_.Name -ne 'agi.exe' }).Count
}
finally {
    Remove-Item -LiteralPath $setDir -Recurse -Force -ErrorAction SilentlyContinue
}

# ---- asset and URL
Confirm-Equal 'asset name amd64' 'agent-config_0.30.0_windows_amd64.zip' (Get-AgiAssetName -Version '0.30.0' -Arch 'amd64')
Confirm-Equal 'asset name arm64 pre' 'agent-config_0.30.0-0.snapshot+abc_windows_arm64.zip' (Get-AgiAssetName -Version '0.30.0-0.snapshot+abc' -Arch 'arm64')
Confirm-Equal 'download url' 'https://github.com/elvisgastelum/agent-config/releases/download/v0.30.0/checksums.txt' (Get-AgiDownloadUrl -WebBase 'https://github.com' -Repo 'elvisgastelum/agent-config' -Version '0.30.0' -File 'checksums.txt')
Confirm-Equal 'download url on a test base' 'http://127.0.0.1:5/elvisgastelum/agent-config/releases/download/v0.30.0-0/a.zip' (Get-AgiDownloadUrl -WebBase 'http://127.0.0.1:5' -Repo 'elvisgastelum/agent-config' -Version '0.30.0-0' -File 'a.zip')

# ---- Get-AgiChecksum
$asset = 'agent-config_0.30.0_windows_amd64.zip'
$hA = ('a' * 64)
$hB = ('b' * 64)
$hC = ('0123456789abcdef' * 4)
$text = (@("$hB  agent-config_0.30.0_linux_amd64.tar.gz", "$hA  $asset", "$hB  $asset.sig") -join "`n") + "`n"
Confirm-Equal 'checksum: finds the entry' $hA (Get-AgiChecksum -ChecksumsText $text -Asset $asset)
Confirm-Equal 'checksum: star name form' $hC (Get-AgiChecksum -ChecksumsText "$hC  *$asset`n" -Asset $asset)
Confirm-Equal 'checksum: uppercase hex is lowercased' $hC (Get-AgiChecksum -ChecksumsText ("$hC".ToUpperInvariant() + "  $asset`n") -Asset $asset)
Confirm-Equal 'checksum: CRLF text' $hA (Get-AgiChecksum -ChecksumsText "$hA  $asset`r`n$hB  other.zip`r`n" -Asset $asset)
Confirm-Throw 'checksum: missing entry' { Get-AgiChecksum -ChecksumsText "$hB  other.zip`n" -Asset $asset }
Confirm-Throw 'checksum: empty text' { Get-AgiChecksum -ChecksumsText '' -Asset $asset }
Confirm-Throw 'checksum: duplicate entry' { Get-AgiChecksum -ChecksumsText "$hA  $asset`n$hB  $asset`n" -Asset $asset }
Confirm-Throw 'checksum: short hash' { Get-AgiChecksum -ChecksumsText ('a' * 63 + "  $asset`n") -Asset $asset }
Confirm-Throw 'checksum: non-hex hash' { Get-AgiChecksum -ChecksumsText ('g' * 64 + "  $asset`n") -Asset $asset }

# ---- Format-AgiReceipt
$when = New-Object DateTime -ArgumentList 2026, 1, 2, 3, 4, 5, ([DateTimeKind]::Utc)
$wantReceipt = (@(
        '{',
        '  "schema": 1,',
        '  "method": "install.ps1",',
        '  "channel": "stable",',
        '  "channel_name": "stable",',
        '  "line": "main",',
        '  "version": "0.30.0",',
        '  "repo": "elvisgastelum/agent-config",',
        '  "asset": "agent-config_0.30.0_windows_amd64.zip",',
        "  `"sha256`": `"$hA`",",
        '  "signature": "cosign",',
        '  "installed_at": "2026-01-02T03:04:05Z"',
        '}'
    ) -join "`n") + "`n"
Confirm-Equal 'receipt: exact text' $wantReceipt (Format-AgiReceipt -Channel 'stable' -ChannelName 'stable' -Line 'main' -Version '0.30.0' -Repo 'elvisgastelum/agent-config' -Asset 'agent-config_0.30.0_windows_amd64.zip' -Sha256 $hA -Signature 'cosign' -InstalledAt $when)
$wantEscaped = $wantReceipt.Replace('"asset": "agent-config_0.30.0_windows_amd64.zip"', '"asset": "a\"b\\c.zip"')
Confirm-Equal 'receipt: quote and backslash are JSON-escaped' $wantEscaped (Format-AgiReceipt -Channel 'stable' -ChannelName 'stable' -Line 'main' -Version '0.30.0' -Repo 'elvisgastelum/agent-config' -Asset 'a"b\c.zip' -Sha256 $hA -Signature 'cosign' -InstalledAt $when)

$wantExp = (@(
        '{',
        '  "schema": 1,',
        '  "method": "install.ps1",',
        '  "channel": "pre",',
        '  "channel_name": "experimental",',
        '  "line": "main",',
        '  "version": "0.32.0-exp.1",',
        '  "repo": "elvisgastelum/agent-config",',
        '  "asset": "a.zip",',
        "  `"sha256`": `"$hA`",",
        '  "signature": "none",',
        '  "installed_at": "2026-01-02T03:04:05Z"',
        '}'
    ) -join "`n") + "`n"
Confirm-Equal 'receipt: pre channel with channel_name and line' $wantExp (Format-AgiReceipt -Channel 'pre' -ChannelName 'experimental' -Line 'main' -Version '0.32.0-exp.1' -Repo 'elvisgastelum/agent-config' -Asset 'a.zip' -Sha256 $hA -Signature 'none' -InstalledAt $when)

# ---- Format-AgiTarget / Read-AgiTarget
$exe = 'C:\Users\Jane Doe\.local\bin\agi.exe'
$bom = [string][char]0xFEFF
Confirm-Equal 'target: format adds one LF' ($exe + "`n") (Format-AgiTarget -AgiPath $exe)
Confirm-Equal 'target: round trip' $exe (Read-AgiTarget -Content (Format-AgiTarget -AgiPath $exe))
Confirm-Equal 'target: BOM and CRLF accepted' $exe (Read-AgiTarget -Content ($bom + $exe + "`r`n"))
Confirm-Equal 'target: no trailing newline accepted' $exe (Read-AgiTarget -Content $exe)
Confirm-Equal 'target: two lines' $null (Read-AgiTarget -Content ($exe + "`n" + $exe + "`n"))
Confirm-Equal 'target: relative path' $null (Read-AgiTarget -Content "bin\agi.exe`n")
Confirm-Equal 'target: empty' $null (Read-AgiTarget -Content '')
Confirm-Equal 'target: only a newline' $null (Read-AgiTarget -Content "`n")

# ---- Test-AgiAbsolutePath
foreach ($p in @('C:\x', 'c:/x', 'D:\Users\Jane Doe', '\\srv\share', '\\srv\share\dir')) {
    Confirm-Equal "absolute: $p" $true (Test-AgiAbsolutePath $p)
}
foreach ($p in @('x\y', '\x', 'C:x', '', 'bin', '.\x', '\\srv')) {
    Confirm-Equal "not absolute: [$p]" $false (Test-AgiAbsolutePath $p)
}

# ---- Resolve-AgiBinDir / Resolve-AgiDataDir
$envUser = @{ USERPROFILE = 'C:\Users\Jane Doe' }
Confirm-Equal 'bindir: default from USERPROFILE' 'C:\Users\Jane Doe\.local\bin' (Resolve-AgiBinDir -Dir '' -Env $envUser)
Confirm-Equal 'bindir: spaces allowed' 'C:\Program Files\agi bin' (Resolve-AgiBinDir -Dir 'C:\Program Files\agi bin' -Env $envUser)
Confirm-Equal 'bindir: trailing backslash stripped' 'C:\tools\bin' (Resolve-AgiBinDir -Dir 'C:\tools\bin\' -Env $envUser)
Confirm-Equal 'bindir: drive root kept' 'C:\' (Resolve-AgiBinDir -Dir 'C:\' -Env $envUser)
Confirm-Equal 'bindir: UNC path' '\\srv\share\bin' (Resolve-AgiBinDir -Dir '\\srv\share\bin' -Env $envUser)
Confirm-Throw 'bindir: relative refused' { Resolve-AgiBinDir -Dir 'bin' -Env $envUser }
Confirm-Throw 'bindir: no USERPROFILE and no dir' { Resolve-AgiBinDir -Dir '' -Env @{ USERPROFILE = '' } }
foreach ($bad in @('C:\a;b', 'C:\a"b', 'C:\a*b', 'C:\a?b', 'C:\a[b', 'C:\a]b', 'C:\a<b', 'C:\a>b', 'C:\a|b')) {
    Confirm-Throw "bindir: refuses $bad" { Resolve-AgiBinDir -Dir $bad -Env $envUser }
}
Confirm-Equal 'datadir: XDG_DATA_HOME wins' 'D:\xdg\agent-config' (Resolve-AgiDataDir -Env @{ XDG_DATA_HOME = 'D:\xdg'; USERPROFILE = 'C:\Users\Jane Doe' })
Confirm-Equal 'datadir: empty XDG_DATA_HOME falls back' 'C:\Users\Jane Doe\.local\share\agent-config' (Resolve-AgiDataDir -Env @{ XDG_DATA_HOME = ''; USERPROFILE = 'C:\Users\Jane Doe' })
Confirm-Equal 'datadir: unset XDG_DATA_HOME falls back' 'C:\Users\Jane Doe\.local\share\agent-config' (Resolve-AgiDataDir -Env @{ USERPROFILE = 'C:\Users\Jane Doe' })

# ---- PATH helpers
Confirm-Equal 'path: present with other case and trailing backslash' $true (Test-AgiPathEntry -PathValue 'C:\a;C:\TOOLS\BIN\;C:\b' -Dir 'c:\tools\bin')
Confirm-Equal 'path: absent' $false (Test-AgiPathEntry -PathValue 'C:\a;C:\b' -Dir 'C:\tools\bin')
Confirm-Equal 'path: empty value' $false (Test-AgiPathEntry -PathValue '' -Dir 'C:\tools\bin')
Confirm-Equal 'path add: no duplicate (case, trailing backslash)' 'C:\a;C:\Tools\Bin\' (Add-AgiPathEntry -PathValue 'C:\a;C:\Tools\Bin\' -Dir 'c:\tools\bin')
Confirm-Equal 'path add: append' 'C:\a;C:\b;C:\new' (Add-AgiPathEntry -PathValue 'C:\a;C:\b' -Dir 'C:\new')
Confirm-Equal 'path add: to empty has no leading semicolon' 'C:\new' (Add-AgiPathEntry -PathValue '' -Dir 'C:\new')
Confirm-Equal 'path remove: every equal entry, order kept' 'C:\a;C:\b;C:\c' (Remove-AgiPathEntry -PathValue 'C:\a;C:\bin;C:\b;c:\BIN\;C:\c' -Dir 'C:\bin')
Confirm-Equal 'path remove: absent leaves the value' 'C:\a;C:\b' (Remove-AgiPathEntry -PathValue 'C:\a;C:\b' -Dir 'C:\bin')
Confirm-Equal 'path remove: last entry' '' (Remove-AgiPathEntry -PathValue 'C:\bin' -Dir 'C:\bin')

$savedVar = $env:AGI_UNIT_TOOLS
$env:AGI_UNIT_TOOLS = 'C:\Tools'
try {
    Confirm-Equal 'path: %VAR% entry is expanded for the test' $true (Test-AgiPathEntry -PathValue 'C:\a;%AGI_UNIT_TOOLS%\bin' -Dir 'c:\tools\bin')
    Confirm-Equal 'path add: %VAR% entry counts as present' 'C:\a;%AGI_UNIT_TOOLS%\bin' (Add-AgiPathEntry -PathValue 'C:\a;%AGI_UNIT_TOOLS%\bin' -Dir 'C:\tools\bin')
    Confirm-Equal 'path remove: %VAR% entry is removed' 'C:\a' (Remove-AgiPathEntry -PathValue 'C:\a;%AGI_UNIT_TOOLS%\bin' -Dir 'C:\tools\bin')
}
finally {
    $env:AGI_UNIT_TOOLS = $savedVar
}

# ---- Write-AgiTextFile replaces an existing file (receipt and agi.target on reinstall)
$wtDir = Join-Path ([IO.Path]::GetTempPath()) ('agi-unit.' + [IO.Path]::GetRandomFileName())
New-Item -ItemType Directory -Path $wtDir | Out-Null
try {
    $wtFile = Join-Path $wtDir 'agi.target'
    Write-AgiTextFile -Path $wtFile -Text "first`n" -FailureMessage 'write failed'
    Write-AgiTextFile -Path $wtFile -Text "second`n" -FailureMessage 'write failed'
    Confirm-Equal 'write text file: replaces existing' "second`n" ([IO.File]::ReadAllText($wtFile))
    Confirm-Equal 'write text file: no BOM' 's' ([string][char]([IO.File]::ReadAllBytes($wtFile)[0]))
    Confirm-Equal 'write text file: no temp left' 1 @(Get-ChildItem -LiteralPath $wtDir -Force).Count
}
finally {
    Remove-Item -LiteralPath $wtDir -Recurse -Force
}

# ---- TypeScript hand-off helpers
Confirm-Equal 'shell path: git bash drive path' 'C:\Users\me\.local\share\agent-config' (ConvertFrom-AgiShellPath '/c/Users/me/.local/share/agent-config')
Confirm-Equal 'shell path: bare drive' 'D:\' (ConvertFrom-AgiShellPath '/d')
Confirm-Equal 'shell path: drive path kept' 'C:\x\y' (ConvertFrom-AgiShellPath 'C:/x/y')
Confirm-Equal 'shell path: unc kept' '\\srv\share\x' (ConvertFrom-AgiShellPath '\\srv\share\x')
Confirm-Equal 'shell path: posix path' $null (ConvertFrom-AgiShellPath '/tmp/x')
Confirm-Equal 'shell path: relative' $null (ConvertFrom-AgiShellPath 'x/y')
Confirm-Equal 'shell path: empty' $null (ConvertFrom-AgiShellPath '')

$wrapperText = "#!/bin/sh`nexport AGENT_CONFIG_HOME='/c/Users/me/.local/share/agent-config'`nexport AGENT_CONFIG_BIN_DIR='/c/Users/me/.local/bin'`nexec node '/c/Users/me/.local/share/agent-config/dist/cli.mjs' `"`$@`"`n"
$w = Read-AgiTsWrapper $wrapperText 'D:\elsewhere'
Confirm-Equal 'wrapper: home' 'C:\Users\me\.local\share\agent-config' $w.Home
Confirm-Equal 'wrapper: bin' 'C:\Users\me\.local\bin' $w.Bin
$w = Read-AgiTsWrapper ($wrapperText.Replace("export AGENT_CONFIG_BIN_DIR='/c/Users/me/.local/bin'`n", '').Replace("`n", "`r`n")) 'D:\elsewhere'
Confirm-Equal 'wrapper: CRLF, bin defaults to its directory' 'D:\elsewhere' $w.Bin
Confirm-Equal 'wrapper: no shebang' $null (Read-AgiTsWrapper ('#!/bin/bash' + $wrapperText.Substring(9)) 'D:\x')
Confirm-Equal 'wrapper: no cli.mjs' $null (Read-AgiTsWrapper $wrapperText.Replace('dist/cli.mjs', 'x.js') 'D:\x')
Confirm-Equal 'wrapper: relative home' $null (Read-AgiTsWrapper $wrapperText.Replace("HOME='/c/Users/me/.local/share/agent-config'", "HOME='rel'") 'D:\x')
Confirm-Equal 'wrapper: empty' $null (Read-AgiTsWrapper '' 'D:\x')

Confirm-Equal 'partial: checkout left' $true (Test-AgiHandoffPartial "x`nerror: the TypeScript checkout and wrappers were left: dirty`n")
Confirm-Equal 'partial: could not remove' $true (Test-AgiHandoffPartial "error: could not remove C:\x`n")
Confirm-Equal 'partial: finish-upgrade failed wins' $false (Test-AgiHandoffPartial "error: finish-upgrade failed: x`nerror: could not remove C:\x`n")
Confirm-Equal 'partial: other error' $false (Test-AgiHandoffPartial "error: something`n")

# Wrapper backup and restore (plain files; works on any OS).
$wrapDir = Join-Path ([IO.Path]::GetTempPath()) ('agi-unit.' + [IO.Path]::GetRandomFileName().Replace('.', ''))
[void](New-Item -ItemType Directory -Path (Join-Path $wrapDir 'bin') -Force)
[void](New-Item -ItemType Directory -Path (Join-Path $wrapDir 'tmp') -Force)
try {
    $wbin = Join-Path $wrapDir 'bin'
    [IO.File]::WriteAllText((Join-Path $wbin 'agent-config'), 'wrapper-a')
    [IO.File]::WriteAllText((Join-Path $wbin 'agi'), 'wrapper-agi')
    $saved = Backup-AgiWrapperSet @($wbin, $wbin) (Join-Path $wrapDir 'tmp')
    Confirm-Equal 'wrappers: two saved, the directory once' 2 @($saved).Count
    Remove-Item -LiteralPath (Join-Path $wbin 'agent-config')
    [IO.File]::WriteAllText((Join-Path $wbin 'agi'), 'changed')
    Restore-AgiWrapperSet $saved
    Confirm-Equal 'wrappers: a removed one comes back' 'wrapper-a' ([IO.File]::ReadAllText((Join-Path $wbin 'agent-config')))
    Confirm-Equal 'wrappers: an existing one is not overwritten' 'changed' ([IO.File]::ReadAllText((Join-Path $wbin 'agi')))
}
finally {
    Remove-Item -LiteralPath $wrapDir -Recurse -Force -ErrorAction SilentlyContinue
}

# Find-AgiTsInstall needs drive paths, so it runs on Windows only.
if ($env:OS -eq 'Windows_NT') {
    $findDir = Join-Path ([IO.Path]::GetTempPath()) ('agi-unit.' + [IO.Path]::GetRandomFileName().Replace('.', ''))
    try {
        $fakeProfile = Join-Path $findDir 'profile'
        $findEnv = @{ USERPROFILE = $fakeProfile }
        $t = Find-AgiTsInstall '' $findEnv
        Confirm-Equal 'find: nothing' $false $t.Found
        Confirm-Equal 'find: default bin' ($fakeProfile + '\.local\bin') $t.Bin
        $defHome = $fakeProfile + '\.local\share\agent-config'
        [void](New-Item -ItemType Directory -Path ($defHome + '\dist') -Force)
        [IO.File]::WriteAllText($defHome + '\dist\cli.mjs', '')
        $t = Find-AgiTsInstall '' $findEnv
        Confirm-Equal 'find: default checkout' $true $t.Found
        Confirm-Equal 'find: default checkout home' $defHome $t.Home

        # A wrapper on PATH with a Git Bash path to a custom checkout wins.
        $custom = Join-Path $findDir 'ts home'
        $customBin = Join-Path $findDir 'tsbin'
        [void](New-Item -ItemType Directory -Path ($custom + '\dist') -Force)
        [void](New-Item -ItemType Directory -Path $customBin -Force)
        [IO.File]::WriteAllText($custom + '\dist\cli.mjs', '')
        $posix = '/' + $custom.Substring(0, 1).ToLowerInvariant() + $custom.Substring(2).Replace('\', '/')
        $text = "#!/bin/sh`nexport AGENT_CONFIG_HOME='$posix'`nexec node '$posix/dist/cli.mjs' `"`$@`"`n"
        [IO.File]::WriteAllText((Join-Path $customBin 'model-ladder'), $text)
        $t = Find-AgiTsInstall ('C:\nowhere;' + $customBin) $findEnv
        Confirm-Equal 'find: wrapper on PATH' $true $t.Found
        Confirm-Equal 'find: wrapper home' (Get-AgiNormalPath $custom) (Get-AgiNormalPath $t.Home)
        Confirm-Equal 'find: wrapper bin' $customBin $t.Bin
    }
    finally {
        Remove-Item -LiteralPath $findDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}

# ---- static checks on install.ps1
$bytes = [IO.File]::ReadAllBytes($installer)
$badBytes = 0
foreach ($b in $bytes) {
    if (-not ($b -eq 9 -or $b -eq 10 -or ($b -ge 32 -and $b -le 126))) { $badBytes++ }
}
Confirm-Equal 'install.ps1: only ASCII, no CR' 0 $badBytes
Confirm-Equal 'install.ps1: no BOM' $false (@($bytes).Count -ge 3 -and $bytes[0] -eq 0xEF -and $bytes[1] -eq 0xBB -and $bytes[2] -eq 0xBF)
# Code, not comments or usage text: no Invoke-Expression/iex command and no
# ScriptBlock.Create call anywhere in install.ps1's syntax tree.
$parseErrors = $null
$ast = [System.Management.Automation.Language.Parser]::ParseFile($installer, [ref]$null, [ref]$parseErrors)
Confirm-Equal 'install.ps1: parses' 0 @($parseErrors).Count
$iexCalls = @($ast.FindAll({
            param($n)
            ($n -is [System.Management.Automation.Language.CommandAst]) -and
            (@('iex', 'invoke-expression') -contains ([string]$n.GetCommandName()).ToLowerInvariant())
        }, $true))
Confirm-Equal 'install.ps1: no Invoke-Expression or iex' 0 $iexCalls.Count
$createCalls = @($ast.FindAll({
            param($n)
            ($n -is [System.Management.Automation.Language.InvokeMemberExpressionAst]) -and
            ($n.Member.Extent.Text -eq 'Create') -and ($n.Expression.Extent.Text -match '(?i)scriptblock')
        }, $true))
Confirm-Equal 'install.ps1: no [scriptblock]::Create' 0 $createCalls.Count

# ---- the script's own line, and the identity its releases must carry
Confirm-Equal 'line constant' 'gueyp' $script:AgiLine
Confirm-Equal 'identity: regexp of the script line' '^https://github\.com/elvisgastelum/agent-config/\.github/workflows/release\.yml@refs/heads/gueyp$' (Get-AgiLineIdentityRegexp $script:AgiLine '0.31.0-gueyp.exp.1')
# The cases below run on the main line unless they name the gueyp line.
$script:AgiLine = 'main'

# ---- signing identity (a -dev.N release of the main line may come from main or next)
$identityRe = Get-AgiLineIdentityRegexp $script:AgiLine '0.31.0-dev.1'
Confirm-Equal 'identity: regexp constant' '^https://github\.com/elvisgastelum/agent-config/\.github/workflows/release\.yml@refs/heads/(main|next)$' $identityRe
$idBase = 'https://github.com/elvisgastelum/agent-config/.github/workflows/release.yml@refs/heads/'
Confirm-Equal 'identity: main matches' $true ($idBase + 'main' -cmatch $identityRe)
Confirm-Equal 'identity: next matches' $true ($idBase + 'next' -cmatch $identityRe)
Confirm-Equal 'identity: gueyp does not match' $false ($idBase + 'gueyp' -cmatch $identityRe)
Confirm-Equal 'identity: suffix after main does not match' $false ($idBase + 'main-x' -cmatch $identityRe)
Confirm-Equal 'identity: another repo does not match' $false (($idBase + 'main').Replace('agent-config/', 'agent-config-binary/') -cmatch $identityRe)
Confirm-Equal 'identity: a prefix does not match' $false ('x' + $idBase + 'main' -cmatch $identityRe)
$cosignArgs = @(Get-AgiCosignArgument -Bundle 'b.json' -Checksums 'sums.txt' -IdentityRegexp $identityRe)
Confirm-Equal 'cosign args: regexp flag and value' $identityRe $cosignArgs[$cosignArgs.IndexOf('--certificate-identity-regexp') + 1]
Confirm-Equal 'cosign args: no exact identity flag' $false ($cosignArgs -contains '--certificate-identity')
Confirm-Equal 'cosign args: issuer' $script:AgiOidcIssuer $cosignArgs[$cosignArgs.IndexOf('--certificate-oidc-issuer') + 1]
Confirm-Equal 'cosign args: checksums last' 'sums.txt' $cosignArgs[$cosignArgs.Count - 1]
$ghArgs = @(Get-AgiGhArgument -Archive 'a.zip' -Bundle 'b.json' -Repo 'elvisgastelum/agent-config' -IdentityRegexp $identityRe)
Confirm-Equal 'gh args: regex flag and value' $identityRe $ghArgs[$ghArgs.IndexOf('--cert-identity-regex') + 1]
Confirm-Equal 'gh args: no exact identity flag' $false ($ghArgs -contains '--cert-identity')
Confirm-Equal 'gh args: repo' 'elvisgastelum/agent-config' $ghArgs[$ghArgs.IndexOf('--repo') + 1]

# ---- release listing pages (Invoke-AgiHttp is mocked)
$agiRepoName = 'elvisgastelum/agent-config'
$page = Read-AgiReleasePage '[{"tag_name":"v0.31.0"},{"tag_name":"v0.32.0","draft":true},{"name":"no tag"}]'
Confirm-Equal 'page: drafts are counted but give no tag' '3|v0.31.0' "$($page.Count)|$($page.Tags -join ',')"
$page = Read-AgiReleasePage '[]'
Confirm-Equal 'page: empty' '0|' "$($page.Count)|$($page.Tags -join ',')"
Confirm-Throw 'page: an object is not a list' { Read-AgiReleasePage '{"message":"x"}' }
Confirm-Throw 'page: an empty body is not a list' { Read-AgiReleasePage '' }

# FakePages holds the body of each page, or a status number that fails it; a page
# after the last one is empty. HttpCalls records "<page>" or "<page>+token".
$script:FakePages = @()
$script:HttpCalls = @()
$script:RejectToken = $false
function Invoke-AgiHttp {
    param([string]$Url, [hashtable]$Headers = @{}, [bool]$Follow = $true, [string]$OutFile = '')
    $null = $Follow, $OutFile # same signature as the real function
    $prefix = "https://api.github.com/repos/$agiRepoName/releases?per_page=100&page="
    if (-not $Url.StartsWith($prefix, [StringComparison]::Ordinal)) { throw "unexpected URL $Url" }
    $number = [int]$Url.Substring($prefix.Length)
    if ($Headers.ContainsKey('Authorization')) {
        $script:HttpCalls += "$number+token"
        if ($script:RejectToken) { return [pscustomobject]@{ Status = 401; Body = $null } }
    } else {
        $script:HttpCalls += "$number"
    }
    if ($number -gt $script:FakePages.Count) { return [pscustomobject]@{ Status = 200; Body = '[]' } }
    $body = $script:FakePages[$number - 1]
    if ($body -is [int]) { return [pscustomobject]@{ Status = $body; Body = $null } }
    return [pscustomobject]@{ Status = 200; Body = $body }
}
# New-FakePage is a page of $Count releases: $Tags, then tags made from $Format.
function New-FakePage {
    param([string]$Format, [string[]]$Tags = @(), [int]$Count = 100)
    $items = @($Tags)
    for ($i = $items.Count; $i -lt $Count; $i++) { $items += ($Format -f $i) }
    return '[' + (@($items | ForEach-Object { '{"tag_name":"' + $_ + '","draft":false}' }) -join ',') + ']'
}
# Resolve-Paged returns "<version>|<calls>" of a resolve over $Pages.
function Resolve-Paged {
    param([object[]]$Pages, [string]$Channel = '', [string]$Token = '')
    $script:FakePages = $Pages
    $script:HttpCalls = @()
    $r = Resolve-AgiVersion -Pin '' -Channel $Channel -ApiBase 'https://api.github.com' -Token $Token
    return "$($r.Version)|$($script:HttpCalls -join ',')"
}
$gueypPage = New-FakePage 'v0.40.0-gueyp.{0}'
$mainPage = New-FakePage 'v0.40.{0}'
Confirm-Equal 'paging: a release on the first page needs one request' '0.31.0|1' (Resolve-Paged @((New-FakePage 'v0.40.0-gueyp.{0}' @('v0.31.0')), $mainPage))
Confirm-Equal 'paging: a short page ends the listing' '0.31.0|1' (Resolve-Paged @((New-FakePage 'v0.31.0' @() 1), $mainPage))
Confirm-Equal 'paging: main stable behind 200 gueyp releases' '0.31.0|1,2,3' (Resolve-Paged @($gueypPage, $gueypPage, (New-FakePage 'v0.31.0' @() 1)))
Confirm-Equal 'paging: a page that holds only a stable does not end a development search' '0.32.0-dev.1|1,2' (Resolve-Paged @((New-FakePage 'v0.40.0-gueyp.{0}' @('v0.31.0')), (New-FakePage 'v0.32.0-dev.1' @() 1)) 'development')
Confirm-Equal 'paging: the pick is among every page read' '0.33.0|1,2' (Resolve-Paged @((New-FakePage 'v0.40.0-gueyp.{0}' @('v0.33.0')), (New-FakePage 'v0.32.0-dev.1' @() 1)) 'development')
Confirm-Equal 'paging: TypeScript releases do not end the search' '0.30.0|1,2' (Resolve-Paged @((New-FakePage 'v0.26.{0}'), (New-FakePage 'v0.30.0' @() 1)))
Confirm-Throw 'paging: nothing after ten pages' { Resolve-Paged @(@($gueypPage) * 10 + @($mainPage)) } @('no stable agi release exists yet')
Confirm-Equal 'paging: ten pages at most' '1,2,3,4,5,6,7,8,9,10' ($script:HttpCalls -join ',')
Confirm-Throw 'paging: a failed later page is an error' { Resolve-Paged @((New-FakePage 'v0.40.0-gueyp.{0}' @('v0.31.0')), 403) 'development' } @("could not list the releases of $agiRepoName")
Confirm-Throw 'paging: a later page that is not a list is an error' { Resolve-Paged @((New-FakePage 'v0.40.0-gueyp.{0}' @('v0.31.0')), '{"message":"x"}') 'development' } @("could not list the releases of $agiRepoName")
Confirm-Equal 'paging: the token goes with every page' '0.31.0|1+token,2+token' (Resolve-Paged @($gueypPage, (New-FakePage 'v0.31.0' @() 1)) '' 'secret')
$script:RejectToken = $true
Confirm-Equal 'paging: a rejected token is sent once' '0.31.0|1+token,1,2' (Resolve-Paged @($gueypPage, (New-FakePage 'v0.31.0' @() 1)) '' 'secret')
$script:RejectToken = $false
$script:AgiLine = 'gueyp'
try {
    Confirm-Equal 'paging (gueyp line): stable behind 100 main releases' '0.31.0-gueyp.1|1,2' (Resolve-Paged @($mainPage, (New-FakePage 'v0.31.0-gueyp.1' @() 1)))
    Confirm-Equal 'paging (gueyp line): a page that holds only a stable does not end an experimental search' '0.32.0-gueyp.exp.1|1,2' (Resolve-Paged @((New-FakePage 'v0.40.{0}' @('v0.31.0-gueyp.1')), (New-FakePage 'v0.32.0-gueyp.exp.1' @() 1)) 'experimental')
}
finally {
    $script:AgiLine = 'main'
}

# ---- Resolve-AgiVersion (the tag listing is mocked)
Confirm-Equal 'resolve: repo constant' $agiRepoName $script:AgiRepo
$script:FakeTags = @{}
$script:ListCalls = @()
function Get-AgiReleaseTag {
    param([string]$ApiBase, [string]$Repo, [string]$Token, [string]$Line, [string]$Channel)
    $null = $ApiBase, $Token, $Line, $Channel # same signature as the real function; the mock only keys on $Repo
    $script:ListCalls += $Repo
    return (, @($script:FakeTags[$Repo]))
}
function Resolve-Fake {
    param([string[]]$Main, [string]$Pin = '', [string]$Channel = '')
    $script:FakeTags = @{ $agiRepoName = $Main }
    $script:ListCalls = @()
    $r = Resolve-AgiVersion -Pin $Pin -Channel $Channel -ApiBase 'http://127.0.0.1:1' -Token ''
    return "$($r.Version)|$($r.Repo)|$($r.Channel)|$($r.ChannelName)|$($r.Line)"
}
Confirm-Equal 'resolve: default is stable' "0.31.0|$agiRepoName|stable|stable|main" (Resolve-Fake -Main $fixture)
Confirm-Equal 'resolve: stable channel' "0.31.0|$agiRepoName|stable|stable|main" (Resolve-Fake -Main $fixture -Channel 'stable')
Confirm-Equal 'resolve: development channel' "0.32.0-dev.10|$agiRepoName|pre|development|main" (Resolve-Fake -Main $fixture -Channel 'development')
Confirm-Equal 'resolve: experimental channel' "0.33.0-exp.3|$agiRepoName|pre|experimental|main" (Resolve-Fake -Main $fixture -Channel 'experimental')
Confirm-Equal 'resolve: development can land on a newer stable' "0.32.0|$agiRepoName|pre|development|main" (Resolve-Fake -Main @('v0.32.0', 'v0.32.0-dev.5') -Channel 'development')
Confirm-Equal 'resolve: -Pre equals -Channel development' (Resolve-Fake -Main $fixture -Channel 'development') (Resolve-Fake -Main $fixture -Channel (Resolve-AgiChannel -Channel '' -ChannelGiven $false -Pre $true))
Confirm-Equal 'resolve: only the main repo is listed' "$agiRepoName" ($script:ListCalls -join ',')
Confirm-Throw 'resolve: stable with only dev tags fails' { Resolve-Fake -Main @('v0.31.0-dev.2') } @('no stable agi release exists yet in elvisgastelum/agent-config; run with -Channel development to install the newest development release')
Confirm-Throw 'resolve: development with only gueyp tags fails' { Resolve-Fake -Main @('v0.40.0-gueyp.1') -Channel 'development' } @('no development agi release for the main line exists yet in elvisgastelum/agent-config')
Confirm-Throw 'resolve: experimental with only dev tags fails' { Resolve-Fake -Main @('v0.31.0-dev.2') -Channel 'experimental' } @('no experimental agi release for the main line exists yet in elvisgastelum/agent-config')
Confirm-Equal 'resolve: pinned main tag keeps its version, channel derived (experimental)' "0.32.0-exp.1|$agiRepoName|pre|experimental|main" (Resolve-Fake -Main @() -Pin '0.32.0-exp.1')
Confirm-Equal 'resolve: pin with a v prefix' "0.32.0-exp.1|$agiRepoName|pre|experimental|main" (Resolve-Fake -Main @() -Pin 'v0.32.0-exp.1')
Confirm-Equal 'resolve: pinned dev tag derives development' "0.32.0-dev.4|$agiRepoName|pre|development|main" (Resolve-Fake -Main @() -Pin '0.32.0-dev.4')
Confirm-Equal 'resolve: pinned stable derives stable' "0.30.1|$agiRepoName|stable|stable|main" (Resolve-Fake -Main @() -Pin '0.30.1')
Confirm-Equal 'resolve: pinned other pre-release derives development' "0.31.0-rc.9|$agiRepoName|pre|development|main" (Resolve-Fake -Main @() -Pin '0.31.0-rc.9')
Confirm-Equal 'resolve: pinned gueyp tag derives development' "0.40.0-gueyp.1|$agiRepoName|pre|development|main" (Resolve-Fake -Main @() -Pin '0.40.0-gueyp.1')
Confirm-Equal 'resolve: CI pre snapshot pin is development' "0.30.0-0.snapshot+abc|$agiRepoName|pre|development|main" (Resolve-Fake -Main @() -Pin '0.30.0-0.snapshot+abc')
Confirm-Equal 'resolve: CI stable snapshot pin is stable' "0.30.0+snapshot.abc|$agiRepoName|stable|stable|main" (Resolve-Fake -Main @() -Pin '0.30.0+snapshot.abc')
Confirm-Equal 'resolve: exp marker without a counter pins development' "0.32.0-exp.beta|$agiRepoName|pre|development|main" (Resolve-Fake -Main @() -Pin '0.32.0-exp.beta')
Confirm-Equal 'resolve: exp after another pre-release pins development' "0.32.0-rc.1-exp.2|$agiRepoName|pre|development|main" (Resolve-Fake -Main @() -Pin '0.32.0-rc.1-exp.2')
Confirm-Equal 'resolve: exp pin with build metadata is experimental' "0.32.0-exp.1+abc|$agiRepoName|pre|experimental|main" (Resolve-Fake -Main @() -Pin '0.32.0-exp.1+abc')
Confirm-Equal 'resolve: pin does not list releases' '' ($script:ListCalls -join ',')
Confirm-Equal 'resolve: explicit channel overrides a pin (stable pin, development)' "0.30.1|$agiRepoName|pre|development|main" (Resolve-Fake -Main @() -Pin '0.30.1' -Channel 'development')
Confirm-Equal 'resolve: explicit stable overrides a pre-release pin' "0.32.0-exp.1|$agiRepoName|stable|stable|main" (Resolve-Fake -Main @() -Pin '0.32.0-exp.1' -Channel 'stable')
Confirm-Throw 'resolve: invalid pin' { Resolve-Fake -Main @() -Pin 'nope' } @('invalid version: nope')
Confirm-Throw 'resolve: pin below the minimum' { Resolve-Fake -Main @() -Pin '0.26.5' } @('predates the Go agi')

# The cases above run on the main line; an explicit gueyp line resolves its own tag forms.
$script:AgiLine = 'gueyp'
try {
    Confirm-Equal 'resolve (gueyp line): default is stable' "0.40.0-gueyp.1|$agiRepoName|stable|stable|gueyp" (Resolve-Fake -Main $fixture)
    Confirm-Equal 'resolve (gueyp line): development channel' "0.41.0-gueyp.dev.1|$agiRepoName|pre|development|gueyp" (Resolve-Fake -Main $fixture -Channel 'development')
    Confirm-Equal 'resolve (gueyp line): experimental channel' "0.42.0-gueyp.exp.1|$agiRepoName|pre|experimental|gueyp" (Resolve-Fake -Main $fixture -Channel 'experimental')
    Confirm-Equal 'resolve (gueyp line): development can land on a newer stable' "0.33.0-gueyp.1|$agiRepoName|pre|development|gueyp" (Resolve-Fake -Main @('v0.33.0-gueyp.1', 'v0.32.0-gueyp.dev.5') -Channel 'development')
    Confirm-Throw 'resolve (gueyp line): development with only main-line tags fails' { Resolve-Fake -Main @('v0.40.0', 'v0.40.0-dev.1') -Channel 'development' } @('no development agi release for the gueyp line exists yet in elvisgastelum/agent-config')
    Confirm-Equal 'resolve (gueyp line): pinned gueyp stable tag derives stable' "0.40.0-gueyp.1|$agiRepoName|stable|stable|gueyp" (Resolve-Fake -Main @() -Pin '0.40.0-gueyp.1')
    Confirm-Equal 'resolve (gueyp line): pinned gueyp dev tag derives development' "0.40.0-gueyp.dev.2|$agiRepoName|pre|development|gueyp" (Resolve-Fake -Main @() -Pin '0.40.0-gueyp.dev.2')
    Confirm-Equal 'resolve (gueyp line): pinned gueyp exp tag derives experimental' "0.40.0-gueyp.exp.1|$agiRepoName|pre|experimental|gueyp" (Resolve-Fake -Main @() -Pin '0.40.0-gueyp.exp.1')
    Confirm-Equal 'resolve (gueyp line): pinned main exp tag derives experimental' "0.32.0-exp.1|$agiRepoName|pre|experimental|gueyp" (Resolve-Fake -Main @() -Pin '0.32.0-exp.1')
}
finally {
    $script:AgiLine = 'main'
}

Write-Host ''
Write-Host "unit: $($script:Passed) passed, $($script:Failed) failed"
if ($script:Failed -gt 0) { exit 1 }
exit 0
