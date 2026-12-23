# Opt-in Windows Credential Manager test. Use a disposable Windows account.
# Copy the three trusted binaries beside this script and supply their SHA-256
# digests from the build handoff. Never derive the expected hashes at runtime.
# This is separate from smoke-windows.ps1 because it writes real OS entries.
param(
    [switch]$DisposableAccount,
    [string]$ExpectedSHA256,
    [string]$ExpectedHarnessSHA256,
    [string]$ExpectedRollbackSHA256
)
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$report = [ordered]@{
    schema = 1
    passed = $false
    sha256 = $null
    harness_sha256 = $null
    rollback_sha256 = $null
    checks = [ordered]@{}
    failed_check = $null
    error = $null
}
$current = 'disposable_account'
try {
    if (!$DisposableAccount -or [Environment]::OSVersion.Platform -ne 'Win32NT') {
        throw 'Use -DisposableAccount only in a disposable Windows user session.'
    }
    # The OS store is shared even when HOME and USERPROFILE are overridden.
    $profilePath = [Environment]::GetFolderPath('UserProfile')
    if (!$profilePath -or (Test-Path -LiteralPath (Join-Path $profilePath '.celeste'))) {
        throw 'Use a fresh disposable account without an existing Celeste profile.'
    }
    $current = 'integrity'
    function Get-CheckedHash([string]$Path, [string]$Expected) {
        if ($Expected -notmatch '^[0-9a-f]{64}$') { throw 'Provide all three expected SHA-256 hashes.' }
        $actual = (Get-FileHash -Algorithm SHA256 -LiteralPath $Path).Hash.ToLowerInvariant()
        if ($actual -ne $Expected) { throw 'Unexpected executable digest.' }
        return $actual
    }
    $candidate = Join-Path $PSScriptRoot 'celeste.exe'
    $harness = Join-Path $PSScriptRoot 'credential-smoke.exe'
    $rollback = Join-Path $PSScriptRoot 'rollback-2.0.0.exe'
    $report.sha256 = Get-CheckedHash $candidate $ExpectedSHA256
    $report.harness_sha256 = Get-CheckedHash $harness $ExpectedHarnessSHA256
    $report.rollback_sha256 = Get-CheckedHash $rollback $ExpectedRollbackSHA256
    $report.checks.integrity = 'pass'

    $current = 'native_harness'
    $oldCandidate = $env:CELESTE_INTEGRATION_BIN
    $oldRollback = $env:CELESTE_ROLLBACK_BIN
    try {
        $env:CELESTE_INTEGRATION_BIN = $candidate
        $env:CELESTE_ROLLBACK_BIN = $rollback
        # PowerShell 5.1 wraps redirected native stderr in ErrorRecords.
        # Never return raw subprocess output, including on errors.
        $ErrorActionPreference = 'Continue'
        $outputLines = @(& $harness '-test.run=^TestNativeCredentialCLI$' '-test.v' '-test.timeout=3m' 2>&1)
        $code = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = 'Stop'
        $env:CELESTE_INTEGRATION_BIN = $oldCandidate
        $env:CELESTE_ROLLBACK_BIN = $oldRollback
    }
    foreach ($current in @('migration','reload','rotation','deletion','retention','rollback')) {
        if (@($outputLines -cmatch ("credential-check " + $current + '$')).Count -ne 1) {
            throw 'Credential check failed or incomplete. Discard the test account.'
        }
        $report.checks[$current] = 'pass'
    }
    $current = 'cleanup'
    if ($code -ne 0 -or @($outputLines -cmatch '^--- PASS: TestNativeCredentialCLI \(').Count -ne 1 -or $outputLines[-1] -cne 'PASS') {
        throw 'Harness completion or cleanup failed. Discard the test account.'
    }
    $report.checks.cleanup = 'pass'
    $report.passed = $true
} catch {
    $report.failed_check = $current
    $report.error = if ($current -eq 'native_harness') { 'Could not start the credential harness.' } else { $_.Exception.Message }
}
$report | ConvertTo-Json -Depth 4 -Compress
if (!$report.passed) { exit 1 }
exit 0
