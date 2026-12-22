# Veyra Windows 单文件桌面程序 (.exe) 一键打包脚本
# 用法：在 Windows PowerShell 中运行 .\scripts\build-windows.ps1
# 如需启用 QUIC / Hysteria2 / TUIC / WireGuard / gVisor：.\scripts\build-windows.ps1 -FullTags

param(
    [switch]$FullTags
)

$ErrorActionPreference = "Stop"

New-Item -ItemType Directory -Force -Path "dist" | Out-Null

$env:GOOS = "windows"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"

$ldflags = "-s -w -H=windowsgui"
$args = @("build", "-trimpath", "-ldflags", $ldflags)

if ($FullTags) {
    Write-Host "[Veyra] 正在构建完整协议版 Windows 桌面程序 (with_quic,with_utls,with_wireguard,with_gvisor,with_clash_api)..." -ForegroundColor Cyan
    $args += @("-tags", "with_quic,with_utls,with_wireguard,with_gvisor,with_clash_api")
} else {
    Write-Host "[Veyra] 正在构建标准纯 Go Windows 桌面程序..." -ForegroundColor Cyan
    $args += @("-tags", "with_clash_api")
}

$args += @("-o", "dist/veyra.exe", "./cmd/veyra")

& go @args

if ($LASTEXITCODE -ne 0) {
    throw "构建失败，退出码 $LASTEXITCODE"
}

$sizeMB = [math]::Round((Get-Item "dist/veyra.exe").Length / 1MB, 2)
Write-Host "[Veyra] 构建成功：dist\veyra.exe ($sizeMB MB)" -ForegroundColor Green
Write-Host "[Veyra] 直接双击 dist\veyra.exe 即可运行（无控制台黑框、自定义无边框窗口）。" -ForegroundColor Green
