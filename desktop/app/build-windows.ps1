<#
.SYNOPSIS
    建置 MyCloud Desktop v2.0 Windows 正式版（Wails v2 + Go 原生核心 + 本地 Vue 3 UI）
.DESCRIPTION
    自動執行：
    1. Go 單元測試驗證
    2. Vue 3 前端型別檢查與生產建置
    3. Wails v2 編譯單一 Windows x64 執行檔（無黑框、內嵌前端資產）
    4. 產出免安裝攜帶版 ZIP 至 dist\ 並同步至 web\public\downloads\
#>
param(
    [switch]$SkipTests,
    [switch]$NSIS
)

$ErrorActionPreference = 'Stop'
$AppDir = $PSScriptRoot
$RepoRoot = Resolve-Path (Join-Path $AppDir '..\..')
$Version = '2.0.0'
$env:Path = "$env:USERPROFILE\go\bin;" + $env:Path
$env:CGO_ENABLED = '0'

Push-Location $AppDir
try {
    if (-not $SkipTests) {
        Write-Host '[1/4] 執行 Go 核心單元測試...' -ForegroundColor Cyan
        go test -v ./internal/...
        if ($LASTEXITCODE -ne 0) { throw 'Go 單元測試失敗' }
    }

    Write-Host '[2/4] 建置本地桌面專屬 Vue 3 前端...' -ForegroundColor Cyan
    Push-Location (Join-Path $AppDir 'frontend')
    try {
        if (-not (Test-Path 'node_modules')) {
            pnpm.cmd install
            if ($LASTEXITCODE -ne 0) { throw '前端相依安裝失敗' }
        }
        pnpm.cmd run build
        if ($LASTEXITCODE -ne 0) { throw '前端建置失敗' }
    } finally {
        Pop-Location
    }

    Write-Host '[3/4] 編譯 Windows x64 正式版執行檔...' -ForegroundColor Cyan
    $wailsCmd = Get-Command wails -ErrorAction SilentlyContinue
    if ($wailsCmd) {
        $wailsArgs = @('build', '-platform', 'windows/amd64', '-s', '-clean', '-ldflags', '-s -w')
        if ($NSIS) {
            $wailsArgs += '-nsis'
        }
        & wails @wailsArgs
        if ($LASTEXITCODE -ne 0) { throw 'Wails 編譯失敗' }
        $builtExe = Join-Path $AppDir 'build\bin\MyCloudDesktop.exe'
    } else {
        Write-Warning '未偵測到 wails CLI，改以標準 Go Windows GUI 模式編譯...'
        New-Item -ItemType Directory -Force -Path (Join-Path $AppDir 'build\bin') | Out-Null
        $builtExe = Join-Path $AppDir 'build\bin\MyCloudDesktop.exe'
        go build -tags 'desktop,production' -ldflags '-H windowsgui -s -w' -o $builtExe .
        if ($LASTEXITCODE -ne 0) { throw 'Go Windows GUI 編譯失敗' }
    }

    if (-not (Test-Path $builtExe)) {
        throw "找不到編譯產物：$builtExe"
    }

    Write-Host '[4/4] 封裝 Windows 正式版發布包...' -ForegroundColor Cyan
    $outFolder = Join-Path $RepoRoot "dist\MyCloud-Desktop-$Version-win-x64"
    New-Item -ItemType Directory -Force -Path $outFolder | Out-Null
    Copy-Item $builtExe (Join-Path $outFolder 'MyCloudDesktop.exe') -Force
    Copy-Item (Join-Path $AppDir 'README.md') (Join-Path $outFolder 'README.md') -Force

    $zipPath = "$outFolder.zip"
    if (Test-Path $zipPath) { Remove-Item $zipPath -Force }
    Compress-Archive -LiteralPath $outFolder -DestinationPath $zipPath -Force

    $webDownloads = Join-Path $RepoRoot 'web\public\downloads'
    New-Item -ItemType Directory -Force -Path $webDownloads | Out-Null
    Copy-Item $zipPath $webDownloads -Force

    $exeSizeMB = [Math]::Round((Get-Item $builtExe).Length / 1MB, 2)
    Write-Host "建置完成！執行檔：$builtExe ($exeSizeMB MB)" -ForegroundColor Green
    Write-Host "發布壓縮包：$zipPath" -ForegroundColor Green
} finally {
    Pop-Location
}
