# Remote GitHub CI only. Tests the actual packaged Wails WebView2 window and
# its application-initiated authenticated Go Snapshot call. No real network
# proxy/TUN is ever enabled; screenshots are captured if the runner exposes
# an interactive desktop.
param(
    [Parameter(Mandatory)][string]$Package,
    [Parameter(Mandatory)][string]$Report
)
$ErrorActionPreference = "Stop"
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {
    throw "Native window smoke is restricted to disposable GitHub hosted CI"
}
$Report=(New-Item -ItemType Directory -Force -Path $Report).FullName
$Package=(Resolve-Path -LiteralPath $Package).Path
$stage=Join-Path ([IO.Path]::GetTempPath()) ("veyra-react-ui-" + [guid]::NewGuid())
$binary=$null; $gui=$null; $data=Join-Path $stage "data"
$oldData=$env:VEYRA_DATA_DIR; $safeCleanup=$false
function Invoke-ScopedCTL([string[]]$Arguments,[string]$Name) {
    $proc=Start-Process -FilePath $binary -ArgumentList $Arguments -PassThru -RedirectStandardOutput (Join-Path $Report "$Name.stdout.txt") -RedirectStandardError (Join-Path $Report "$Name.stderr.txt")
    if (-not $proc.WaitForExit(12000)) { Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue; throw "Scoped CLI timed out: $Name" }
    return $proc.ExitCode
}
try {
    New-Item -ItemType Directory -Path $stage | Out-Null
    Expand-Archive -LiteralPath $Package -DestinationPath $stage
    $binary=Join-Path $stage "velora.exe"
    if (-not (Test-Path -LiteralPath $binary -PathType Leaf)) {throw "React binary not found"}
    $env:VEYRA_DATA_DIR=$data
    $stdout=Join-Path $Report "react-window.stdout.txt"
    $stderr=Join-Path $Report "react-window.stderr.txt"
    $gui=Start-Process -FilePath $binary -PassThru -RedirectStandardOutput $stdout -RedirectStandardError $stderr
    $deadline=(Get-Date).AddSeconds(45)
    $ready=$false
    do {
        if ($gui.HasExited) {throw "React desktop exited before frontend initialization: exit $($gui.ExitCode)"}
        $gui.Refresh()
        $bridge=(Test-Path -LiteralPath $stderr) -and ((Get-Content -Raw -LiteralPath $stderr) -match 'Velora React bridge ready')
        if ($gui.MainWindowHandle -ne 0 -and $bridge) {$ready=$true;break}
        Start-Sleep -Milliseconds 350
    } while ((Get-Date) -lt $deadline)
    if (-not $ready){throw "WebView2 window or authenticated React bridge did not initialize"}
    if ((Invoke-ScopedCTL @("ctl","status") "react-status") -ne 0) {throw "React client daemon IPC unavailable"}
    $status=Get-Content -Raw (Join-Path $Report "react-status.stdout.txt") | ConvertFrom-Json
    if ($status.running -or $status.system_proxy -or $status.tun_enabled -or $status.allow_lan) {throw "Unexpected network state in isolated first launch"}
    # Must confirm safe stop while engine and system proxy are both untouched.
    if ((Invoke-ScopedCTL @("ctl","stop") "react-stop") -ne 0){throw "React daemon clean stop failed"}
    $safeCleanup=$true
    try {
        Add-Type -AssemblyName System.Drawing
        Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class VeloraWindowCapture {
    [StructLayout(LayoutKind.Sequential)] public struct RECT { public int Left, Top, Right, Bottom; }
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr hWnd, out RECT r);
    [DllImport("user32.dll")] public static extern bool PrintWindow(IntPtr hWnd, IntPtr dc, uint flags);
    [DllImport("user32.dll")] public static extern bool IsZoomed(IntPtr hWnd);
    [DllImport("user32.dll")] public static extern bool IsIconic(IntPtr hWnd);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr hWnd);
    [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr hWnd,int cmd);
}
'@
        $rect=New-Object VeloraWindowCapture+RECT
        if ([VeloraWindowCapture]::GetWindowRect($gui.MainWindowHandle,[ref]$rect)) {
            $width=$rect.Right-$rect.Left; $height=$rect.Bottom-$rect.Top
            if ($width -gt 300 -and $height -gt 200 -and $width -lt 4096 -and $height -lt 2160) {
                $bitmap=New-Object System.Drawing.Bitmap($width,$height)
                try{
                    $g=[System.Drawing.Graphics]::FromImage($bitmap)
                    try{$dc=$g.GetHdc();try{$ok=[VeloraWindowCapture]::PrintWindow($gui.MainWindowHandle,$dc,2)}finally{$g.ReleaseHdc($dc)}}finally{$g.Dispose()}
                    if ($ok){$bitmap.Save((Join-Path $Report "react-native-window.png"),[System.Drawing.Imaging.ImageFormat]::Png)}
                }finally{$bitmap.Dispose()}
            }
        }
    }catch{
        "Native screenshot could not be obtained on hosted Windows; rendered browser screenshots remain separate visual evidence." | Set-Content (Join-Path $Report "react-native-capture.txt")
    }
    # The named controls are real WebView2 accessibility elements. When
    # the hosted desktop exposes them, invoke them and read actual HWND state
    # rather than treating browser fixture calls as native window tests.
    $nativeControls="native accessibility buttons unavailable; browser interaction coverage only"
    $root=$null
    function Find-WindowButton([string]$Name) {
        try {
            $condition=[System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::NameProperty,$Name)
            $root.FindFirst([System.Windows.Automation.TreeScope]::Descendants,$condition)
        } catch { $null }
    }
    function Wait-WindowCondition([scriptblock]$Predicate) {
        $until=(Get-Date).AddSeconds(5)
        do {
            if (& $Predicate) {return $true}
            Start-Sleep -Milliseconds 150
        } while ((Get-Date) -lt $until)
        return $false
    }
    try{
        Add-Type -AssemblyName UIAutomationClient
        Add-Type -AssemblyName UIAutomationTypes
        $handle=$gui.MainWindowHandle
        $root=[System.Windows.Automation.AutomationElement]::FromHandle($handle)
        [void](Wait-WindowCondition { $null -ne (Find-WindowButton "最大化") })
    }catch{
        $root=$null
    }
    if($root -and ($maximize=Find-WindowButton "最大化")){
        $maximize.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
        if(-not (Wait-WindowCondition {[VeloraWindowCapture]::IsZoomed($handle)})){throw "Custom maximize did not change native window state"}
        if(-not (Wait-WindowCondition {$null -ne (Find-WindowButton "还原窗口")})){throw "Custom restore label not synchronized with native window"}
        (Find-WindowButton "还原窗口").GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
        if(-not (Wait-WindowCondition {-not [VeloraWindowCapture]::IsZoomed($handle)})){throw "Custom restore did not restore native window state"}
        $minimize=Find-WindowButton "最小化"
        if(-not $minimize){throw "Custom minimize control missing"}
        $minimize.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
        if(-not (Wait-WindowCondition {[VeloraWindowCapture]::IsIconic($handle)})){throw "Custom minimize did not minimize native window"}
        [void][VeloraWindowCapture]::ShowWindow($handle,9)
        if(-not (Wait-WindowCondition {-not [VeloraWindowCapture]::IsIconic($handle)})){throw "Test could not restore window"}
        if(-not (Wait-WindowCondition {$null -ne (Find-WindowButton "关闭窗口")})){throw "Custom close control missing"}
        (Find-WindowButton "关闭窗口").GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
        if(-not (Wait-WindowCondition {$gui.HasExited -or -not [VeloraWindowCapture]::IsWindowVisible($handle)})){throw "Custom close neither hid nor closed window"}
        $nativeControls="custom maximize, restore, minimize and close verified against actual HWND state"
    }else{
        [void]$gui.CloseMainWindow()
    }
    "Actual packaged Wails window and authenticated first React snapshot verified; local network remained off. $nativeControls. Real device TUN is a separate gate." | Set-Content (Join-Path $Report "react-native-window-result.txt")
    # Default tray behavior may hide instead of terminate. CI never enabled a
    # core, verified 'ctl stop', and cleans up only our unique unpacked copy.
    $gui.WaitForExit(3500) | Out-Null
}
catch {
    foreach($name in @("react-window.stderr.txt","react-window.stdout.txt","react-status.stderr.txt")){
        $log=Join-Path $Report $name
        if(Test-Path -LiteralPath $log){Write-Host "--- $name ---";Get-Content -LiteralPath $log}
    }
    throw
}
finally {
    if ($binary -and (Test-Path -LiteralPath $binary)) {
        if (-not $safeCleanup) {
            try { if ((Invoke-ScopedCTL @("ctl","stop") "react-cleanup-stop") -eq 0) {$safeCleanup=$true} } catch {}
        }
        # The path is under a freshly created GUID directory on a disposable
        # runner, so no user process or other installed Velora is affected.
        $owned=@(Get-CimInstance Win32_Process -ErrorAction SilentlyContinue | Where-Object { $_.ExecutablePath -eq $binary })
        foreach($proc in $owned){Stop-Process -Id $proc.ProcessId -Force -ErrorAction SilentlyContinue}
    }
    if ($null -eq $oldData){Remove-Item Env:VEYRA_DATA_DIR -ErrorAction SilentlyContinue}else{$env:VEYRA_DATA_DIR=$oldData}
    Remove-Item -LiteralPath $stage -Recurse -Force -ErrorAction SilentlyContinue
}
