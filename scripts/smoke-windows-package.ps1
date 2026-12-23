# CI only. Actual Windows binary + isolated daemon/IPC, not interactive GUI.
param(
    [Parameter(Mandatory)][string]$Package,
    [Parameter(Mandatory)][string]$Report
)
$ErrorActionPreference = "Stop"
$Report = (New-Item -ItemType Directory -Force -Path $Report).FullName
$Package = (Resolve-Path -LiteralPath $Package).Path
$stage = Join-Path ([IO.Path]::GetTempPath()) ("veyra-package-smoke-" + [guid]::NewGuid())
$daemon = $null
try {
    New-Item -ItemType Directory -Path $stage | Out-Null
    Expand-Archive -LiteralPath $Package -DestinationPath $stage
    $binary = Join-Path $stage "velora.exe"
    if (-not (Test-Path -LiteralPath $binary -PathType Leaf)) { throw "Missing packaged velora.exe" }
    # Verify the real archive has only the executable and complete notices.
    $entries = @(Get-ChildItem -LiteralPath $stage -Force)
    if ($entries.Count -ne 2 -or (Test-Path -LiteralPath (Join-Path $stage "licenses"))) { throw "Unexpected package contents; expected just velora.exe and LICENSES.txt" }
    $noticePath = Join-Path $stage "LICENSES.txt"
    if (-not (Test-Path -LiteralPath $noticePath -PathType Leaf)) { throw "Missing consolidated licenses" }
    $notice = Get-Content -Raw -Encoding UTF8 -LiteralPath $noticePath
    if ($notice -notmatch '(?m)^Velora-LICENSE\r?$' -or $notice -notmatch '(?m)^THIRD_PARTY_NOTICES\.md\r?$' -or $notice -notmatch 'github\.com_sagernet_sing-box@[^/\r\n]+/LICENSE' -or $notice -notmatch 'Exact source: https://github\.com/rwerplus/veyra/tree/[0-9a-f]{40}') { throw "Consolidated licenses omitted mandatory source/notice sections" }
    $env:VEYRA_DATA_DIR = Join-Path $stage "data"
    function Invoke-Client([string[]]$Arguments, [string]$Name) {
        $proc = Start-Process -FilePath $binary -ArgumentList $Arguments -PassThru -RedirectStandardOutput (Join-Path $Report "$Name.stdout.txt") -RedirectStandardError (Join-Path $Report "$Name.stderr.txt")
        if (-not $proc.WaitForExit(15000)) {
            Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue
            throw "Packaged CLI timed out: $Name"
        }
        return $proc.ExitCode
    }
    if ((Invoke-Client @("--version") "version") -ne 0) { throw "Packaged version command failed" }
    if ((Get-Content -Raw (Join-Path $Report "version.stdout.txt")) -notmatch '^velora\s+') { throw "Version output missing" }
    # Real packaged GUI-subsystem executable must support the isolated worker's
    # inherited stdin/stdout; console-only go test subprocesses do not prove this.
    $workerIn = Join-Path $stage "worker-input.json"
    $workerOut = Join-Path $Report "worker.stdout.json"
    $workerErr = Join-Path $Report "worker.stderr.txt"
    $sample = '{"trusted":true,"config":{"rules":[]},"script":"function main(c){c.rules.push(''MATCH,DIRECT'');return c;}","profile_name":"qa"}'
    [IO.File]::WriteAllText($workerIn, $sample, [Text.UTF8Encoding]::new($false))
    $worker = Start-Process -FilePath $binary -ArgumentList "__overlay-js-worker" -PassThru -RedirectStandardInput $workerIn -RedirectStandardOutput $workerOut -RedirectStandardError $workerErr
    if (-not $worker.WaitForExit(10000)) { Stop-Process -Id $worker.Id -Force -ErrorAction SilentlyContinue; throw "Packaged JS worker timed out" }
    if ($worker.ExitCode -ne 0) { throw "Packaged JS worker failed" }
    $result = Get-Content -Raw $workerOut | ConvertFrom-Json
    if ($result.config.rules[0] -ne "MATCH,DIRECT" -or (Test-Path -LiteralPath $env:VEYRA_DATA_DIR)) { throw "Worker output invalid or daemon state created" }
    $daemon = Start-Process -FilePath $binary -ArgumentList "daemon" -PassThru -RedirectStandardOutput (Join-Path $Report "daemon.stdout.txt") -RedirectStandardError (Join-Path $Report "daemon.stderr.txt")
    $ready = $false
    for ($n=1; $n -le 15; $n++) {
        if ($daemon.HasExited) { throw "Packaged daemon exited early (code $($daemon.ExitCode))" }
        if ((Invoke-Client @("ctl","status") "status") -eq 0) {
            $status = Get-Content -Raw (Join-Path $Report "status.stdout.txt") | ConvertFrom-Json
            if ($status.running -ne $false -or $status.system_proxy -ne $false) { throw "Unexpected running or system proxy state" }
            $ready = $true
            break
        }
        Start-Sleep -Seconds 1
    }
    if (-not $ready) { throw "Packaged daemon IPC not ready" }
    "Packaged Windows executable/version/daemon IPC passed. Interactive UI NOT verified." | Set-Content (Join-Path $Report "package-smoke-result.txt")
}
catch {
    # Fail loudly with the packaged executable's actual error, rather than
    # forcing a download of the QA report solely to diagnose startup failures.
    foreach ($name in @("version.stderr.txt", "daemon.stderr.txt", "status.stderr.txt")) {
        $log = Join-Path $Report $name
        if (Test-Path -LiteralPath $log) {
            Write-Host "--- $name ---"
            Get-Content -LiteralPath $log | Write-Host
        }
    }
    throw
}
finally {
    if ($null -ne $daemon -and -not $daemon.HasExited) {
        # No proxy was started: terminate only the exact isolated CI daemon.
        Stop-Process -Id $daemon.Id -Force -ErrorAction SilentlyContinue
        $daemon.WaitForExit(5000) | Out-Null
    }
    Remove-Item -LiteralPath $stage -Recurse -Force -ErrorAction SilentlyContinue
}
