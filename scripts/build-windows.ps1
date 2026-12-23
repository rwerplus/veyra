# Velora Windows 单文件桌面程序 (.exe) 一键打包脚本
# 用法：在 Windows PowerShell 中运行 .\scripts\build-windows.ps1
# 如需启用 QUIC / Hysteria2 / TUIC / WireGuard / gVisor：.\scripts\build-windows.ps1 -FullTags

param(
    [switch]$FullTags,
    [switch]$LegacyUI
)

$ErrorActionPreference = "Stop"

New-Item -ItemType Directory -Force -Path "dist" | Out-Null

$uiTags = "reactui,desktop,production"
if ($LegacyUI) {
    $uiTags = ""
} else {
    Write-Host "[Velora] 正在构建前端界面 (frontend/dist)..." -ForegroundColor Cyan
    Push-Location frontend
    try {
        if (-not (Test-Path "node_modules")) { npm ci --ignore-scripts --no-fund --no-audit }
        npm run build
        if ($LASTEXITCODE -ne 0) { throw "前端构建失败" }
    } finally {
        Pop-Location
    }
}

$env:GOOS = "windows"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"

$ldflags = "-s -w -H=windowsgui"
$args = @("build", "-trimpath", "-ldflags", $ldflags)

$protoTags = "with_quic,with_utls,with_wireguard,with_gvisor,with_clash_api"
if (-not $FullTags -and $LegacyUI) {
    $protoTags = "with_clash_api"
}
$allTags = if ($uiTags) { "$protoTags,$uiTags" } else { $protoTags }
Write-Host "[Velora] 正在构建 Windows 桌面程序 ($allTags)..." -ForegroundColor Cyan
$args += @("-tags", $allTags, "-o", "dist/velora.exe", "./cmd/veyra")

& go @args

if ($LASTEXITCODE -ne 0) {
    throw "构建失败，退出码 $LASTEXITCODE"
}

$sizeMB = [math]::Round((Get-Item "dist/velora.exe").Length / 1MB, 2)
Write-Host "[Velora] 构建成功：dist\velora.exe ($sizeMB MB)" -ForegroundColor Green
Write-Host "[Velora] 直接双击 dist\velora.exe 即可运行。" -ForegroundColor Green
