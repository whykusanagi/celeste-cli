# Run from a private Windows test build with .\smoke-windows.ps1
param([switch]$Json, [string]$ExpectedSHA256, [switch]$RequirePersona)
$ErrorActionPreference = 'Stop'
# Native exit codes are checked explicitly, including unavailable optional shells.
$PSNativeCommandUseErrorActionPreference = $false
$report = [ordered]@{
    schema = 1
    passed = $false
    version = $null
    sha256 = $null
    host_version = $PSVersionTable.PSVersion.ToString()
    checks = [ordered]@{}
    failed_check = $null
    error = $null
}
function Set-Result([string]$Name, [string]$Status = 'pass') {
    $report.checks[$Name] = $Status
}
$current = 'integrity'
try {
    $binary = Join-Path $PSScriptRoot 'celeste.exe'
    $line = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'SHA256SUMS') | Where-Object { $_ -match '^[0-9a-f]{64}  celeste\.exe$' }
    $report.sha256 = (Get-FileHash -Algorithm SHA256 -LiteralPath $binary).Hash.ToLowerInvariant()
    if (@($line).Count -ne 1 -or $report.sha256 -ne ($line -split ' ')[0]) { throw 'Digest mismatch' }
    if ($ExpectedSHA256 -and $report.sha256 -ne $ExpectedSHA256) { throw 'Unexpected executable digest' }
    Set-Result $current

    $workspace = Join-Path ([IO.Path]::GetTempPath()) ("Celeste smoke " + [char]0x2605 + [Guid]::NewGuid())
    $old = @{}
    $names = @('CELESTE','HOME','USERPROFILE','APPDATA','LOCALAPPDATA','CELESTE_API_KEY','CELESTE_API_ENDPOINT','CELESTE_CONFIG','CELESTE_LSP','CELESTE_PERSONA_LORE_DIR','PATH','CELESTE_TEST_KEYCHAIN','CELESTE_NO_AUTO_UPGRADE','GOPROXY','GOTOOLCHAIN','GOWORK')
    foreach ($name in $names) { $old[$name] = [Environment]::GetEnvironmentVariable($name, 'Process') }
    function Invoke-CelesteCheck {
        param([switch]$AllowUnavailable)
        # PowerShell 5.1 turns redirected native stderr into ErrorRecords.
        # Keep diagnostics out of stdout so JSON stays parseable.
        $saved = $ErrorActionPreference
        try {
            $ErrorActionPreference = 'Continue'
            $lines = @(& $binary @args 2>&1)
            $code = $LASTEXITCODE
        } finally {
            $ErrorActionPreference = $saved
        }
        $output = $lines | Where-Object { $_ -isnot [System.Management.Automation.ErrorRecord] }
        if ($code -ne 0) {
            if ($AllowUnavailable -and $output) {
                $status = $output | ConvertFrom-Json
                if ($status.state -eq 'unavailable') { return $output }
            }
            $first = $lines | Where-Object { $_ -is [System.Management.Automation.ErrorRecord] } | Select-Object -First 1
            $detail = ([string]$first -split '[\r\n]')[0].Trim()
            if (!$detail -and $output) { $detail = [string](@($output)[0]) }
            if ($detail.Length -gt 512) { $detail = $detail.Substring(0,512) }
            throw "Command failed with exit $code. $detail"
        }
        $output
    }
    function Test-ShellResult {
        param([string]$Dialect, [string]$Command, [int]$ExitCode, [string]$Expected, [switch]$Auto, [switch]$ErrorRecord)
        $options = @()
        if (-not $Auto) { $options = @('--shell', $Dialect) }
        $result = Invoke-CelesteCheck @options skill bash --command $Command | ConvertFrom-Json
        if ($null -eq $result.exit_code -or $null -eq $result.output -or $null -eq $result.timed_out -or $null -eq $result.truncated) { throw 'Incomplete tool result' }
        if ($result.shell -ne $Dialect) { throw "Expected $Dialect but skill used $($result.shell)" }
        if ($result.timed_out) { throw "$Dialect timed out running $Command" }
        if ($result.truncated) { throw "$Dialect truncated the output of $Command" }
        if ($result.output -match '#< CLIXML|<Objs\b') { throw "$Dialect injected CLIXML into the output of $Command" }
        if ($result.exit_code -ne $ExitCode) { throw "$Dialect returned $($result.exit_code), expected $ExitCode for $Command" }
        if ($ErrorRecord) {
            # Diagnostic wording depends on host version and locale.
            if ([string]::IsNullOrWhiteSpace($result.output) -or !$result.output.Contains($Expected) -or $result.output.Contains('$ProgressPreference')) {
                throw "$Dialect lost the diagnostic for $Command"
            }
            return
        }
        if ($result.output -cne $Expected) { throw "$Dialect output mismatch for $Command" }
    }
    function Test-AutoShell {
        $shell = Invoke-CelesteCheck shell --json | ConvertFrom-Json
        if ($shell.state -ne 'ready' -or $shell.source -ne 'auto' -or $shell.dialect -notin @('pwsh','powershell')) { throw "Native Windows auto-detection selected $($shell.dialect)" }
        Test-ShellResult $shell.dialect 'Write-Output hello' 0 "hello`r`n" -Auto
        Set-Result $current $shell.dialect
    }
    New-Item -ItemType Directory -Path $workspace | Out-Null
    $oldEncoding = [Console]::OutputEncoding
    Push-Location -LiteralPath $workspace
    try {
        [Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
        $env:CELESTE_CONFIG = $env:CELESTE_LSP = $env:CELESTE_PERSONA_LORE_DIR = $null
        $env:HOME = $env:USERPROFILE = $env:APPDATA = $env:LOCALAPPDATA = $workspace
        $env:CELESTE_API_KEY = $env:CELESTE_API_ENDPOINT = $null
        $env:CELESTE_TEST_KEYCHAIN = $null
        $env:CELESTE_NO_AUTO_UPGRADE = '1'
        $env:GOPROXY = $env:GOWORK = 'off'
        $env:GOTOOLCHAIN = 'local'
        $current = 'version'
        $versionLine = Invoke-CelesteCheck version
        if ($versionLine -isnot [string] -or $versionLine -notmatch '^Celeste CLI (2\.1\.0-test\.[a-zA-Z0-9_-]+) ') {
            throw 'Expected a private 2.1.0 test build'
        }
        $report.version = $Matches[1]
        # Older builds treat unknown commands as prompts. Confirm support first.
        if (-not (Invoke-CelesteCheck --help | Select-String -SimpleMatch 'tui selfcheck')) {
            throw 'This build does not support offline TUI validation'
        }
        Set-Result $current

        $current = 'tui'
        $raw = & $binary tui selfcheck --json 2>$null
        $tuiExit = $LASTEXITCODE
        $tui = $raw | ConvertFrom-Json
        if ($tui.schema -ne 1 -or $tui.version -ne $report.version) { throw 'Invalid TUI report' }
        foreach ($item in $tui.checks) {
            if ($item.passed -isnot [bool] -or !$item.passed) { throw "TUI check failed: $($item.name)" }
            Set-Result "tui.$($item.name)"
        }
        foreach ($name in @('paste_bracketed','paste_f6','image_preview_remove','image_paste','held_image_escape','paste_review_keys','selector_escape','review_resize_focus','approval_paste_guard','shell_timeout_draft')) {
            if (!$report.checks.Contains("tui.$name")) { throw "Missing TUI check: $name" }
        }
        if ($tuiExit -ne 0 -or $tui.passed -isnot [bool] -or !$tui.passed) { throw 'TUI checks failed' }
        Set-Result $current
        if ($RequirePersona) {
            $current = 'persona'
            $null = Invoke-CelesteCheck persona verify
            Set-Result $current
        } else { Set-Result 'persona' 'skipped' }
        $current = 'tree_sitter'
        $null = Invoke-CelesteCheck index selfcheck
        Set-Result $current
        $current = 'project_index'
        [IO.File]::WriteAllText((Join-Path $workspace 'sample.go'), "package example`nfunc Caller() { Callee() }`nfunc Callee() {}`n")
        $null = Invoke-CelesteCheck index
        $stats = Invoke-CelesteCheck index status --json | ConvertFrom-Json
        if ($stats.state -ne 'built' -or $stats.symbols -ne 2) { throw 'Index did not return both sample functions' }
        Set-Result $current
        $current = 'python_accessors'
        $py = @'
class Sample:
    @property
    def label(self): return self._label
    @label.setter
    def label(self, value): self._label = value

def change(sample):
    sample.label = sample.label
'@
        [IO.File]::WriteAllText((Join-Path $workspace 'sample.py'), $py)
        $null = Invoke-CelesteCheck index
        $stats = Invoke-CelesteCheck index status --json | ConvertFrom-Json
        if ($stats.symbols -ne 6 -or $stats.edges -ne 3) { throw 'Expected distinct property read and write edges beside the Go call' }
        Set-Result $current
        $env:CELESTE = 'stale-build'
        $current = 'auto_restricted_path'
        $env:PATH = Join-Path $env:SystemRoot 'System32'
        Test-AutoShell
        $current = 'shell.cache'
        $again = Invoke-CelesteCheck shell --json | ConvertFrom-Json
        if ($again.state -ne 'ready' -or $again.dialect -ne $report.checks.auto_restricted_path -or $again.cached -ne $true) {
            throw 'Repeated selection did not reuse the validated shell'
        }
        Set-Result $current
        [IO.File]::WriteAllText((Join-Path $workspace 'celeste-fixture.txt'), 'test')
        foreach ($dialect in @('powershell','pwsh')) {
            $current = $dialect
            $found = Invoke-CelesteCheck -AllowUnavailable --shell $dialect shell --json | ConvertFrom-Json
            if ($found.state -eq 'unavailable' -and $dialect -eq 'pwsh') { Set-Result $current 'unavailable'; continue }
            if ($found.state -ne 'ready' -or $found.dialect -ne $dialect) { throw "Cannot select $dialect" }
            Test-ShellResult $dialect '[Console]::Write((Get-Location).Path)' 0 $workspace
            Test-ShellResult $dialect 'Write-Output hello' 0 "hello`r`n"
            Test-ShellResult $dialect "Write-Progress -Activity test -Status running; Get-ChildItem -Name -Filter celeste-fixture.txt" 0 "celeste-fixture.txt`r`n"
            Test-ShellResult $dialect 'Write-Error boom' 1 'boom' -ErrorRecord
            Test-ShellResult $dialect "throw 'kaboom'" 1 'kaboom' -ErrorRecord
            Test-ShellResult $dialect 'Get-CelesteMissingCommand' 1 'Get-CelesteMissingCommand' -ErrorRecord
            Test-ShellResult $dialect 'if () {}' 1 'ParserError' -ErrorRecord
            Set-Result "$dialect.error_stream"
            $current = "$dialect.active_build"
            $child = Invoke-CelesteCheck --shell $dialect skill bash --command 'if ($env:CELESTE -eq ''stale-build'') { exit 9 }; celeste version' | ConvertFrom-Json
            if ($child.exit_code -ne 0 -or $child.output.Trim() -cne $versionLine) { throw 'Shell selected the wrong build' }
            Set-Result $current
            $current = $dialect
            Test-ShellResult $dialect "[Console]::Error.WriteLine('boom'); exit 3" 3 "boom`r`n"
            Test-ShellResult $dialect 'cmd.exe /d /c exit 7' 7 ''
            Set-Result $current
        }
        $current = 'shell_disabled'
        $disabled = Invoke-CelesteCheck --shell none shell --json | ConvertFrom-Json
        if ($disabled.state -ne 'disabled') { throw 'Expected disabled shell' }
        Set-Result $current
        $current = 'auto_normal_path'
        $env:PATH = $old['PATH']
        Test-AutoShell
        $current = 'bash'
        $bash = Invoke-CelesteCheck -AllowUnavailable --shell bash shell --json | ConvertFrom-Json
        if ($bash.state -eq 'ready') {
            $result = Invoke-CelesteCheck --shell bash skill bash --command 'echo test' | ConvertFrom-Json
            if ($result.shell -ne 'bash' -or $result.exit_code -ne 0 -or $result.output.Trim() -ne 'test') { throw 'Bash invocation failed' }
            Set-Result $current
        } elseif ($bash.state -eq 'unavailable') { Set-Result $current 'unavailable' }
        else { throw 'Unexpected Bash discovery result' }
        $current = 'cleanup'
    } finally {
        [Console]::OutputEncoding = $oldEncoding
        Pop-Location
        foreach ($name in $names) { [Environment]::SetEnvironmentVariable($name, $old[$name], 'Process') }
        Remove-Item -LiteralPath $workspace -Recurse -Force
    }

    $report.passed = $true
} catch {
    $report.failed_check = $current
    $report.error = $_.Exception.Message
    Set-Result $current 'fail'
}
if ($Json) {
    $report | ConvertTo-Json -Depth 5 -Compress
} else {
    Write-Output "Build $($report.version)  SHA256 $($report.sha256)"
    foreach ($item in $report.checks.GetEnumerator()) { Write-Output "$($item.Key)  $($item.Value)" }
    if ($report.passed) { Write-Output 'Offline checks passed. Verify terminal input, clipboard and the provider separately.' }
    else { Write-Output $report.error }
}
if (!$report.passed) { exit 1 }
exit 0
