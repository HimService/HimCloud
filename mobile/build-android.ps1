param(
    [ValidateSet("debug", "release")]
    [string]$BuildType = "debug"
)

$ErrorActionPreference = "Stop"

$mobileDir = $PSScriptRoot
$repoRoot = Split-Path -Parent $mobileDir
$distDir = Join-Path $repoRoot "dist"

if (-not $env:ANDROID_HOME) {
    $defaultSdk = Join-Path $env:LOCALAPPDATA "Android\Sdk"
    if (Test-Path $defaultSdk) {
        $env:ANDROID_HOME = $defaultSdk
    }
}

if (-not $env:JAVA_HOME) {
    $jdkDir = Get-ChildItem "C:\Program Files\Java" -Directory -ErrorAction SilentlyContinue |
        Where-Object { $_.Name -like "jdk-*" } |
        Sort-Object Name -Descending |
        Select-Object -First 1
    if ($jdkDir) {
        $env:JAVA_HOME = $jdkDir.FullName
    }
}

Write-Host "[1/4] 建置前端資產..."
Push-Location $mobileDir
try {
    pnpm.cmd run build
    if ($LASTEXITCODE -ne 0) { throw "前端建置失敗" }

    Write-Host "[2/4] 同步 Capacitor Android 資產..."
    pnpm.cmd run cap:sync
    if ($LASTEXITCODE -ne 0) { throw "Capacitor 同步失敗" }
} finally {
    Pop-Location
}

Write-Host "[3/4] 執行 Gradle 打包 ($BuildType)..."
$androidDir = Join-Path $mobileDir "android"
Push-Location $androidDir
try {
    $task = if ($BuildType -eq "release") { "assembleRelease" } else { "assembleDebug" }
    .\gradlew.bat $task --no-daemon
    if ($LASTEXITCODE -ne 0) { throw "Gradle 打包失敗" }
} finally {
    Pop-Location
}

Write-Host "[4/4] 輸出 APK 至 dist/..."
if (-not (Test-Path $distDir)) {
    New-Item -ItemType Directory -Path $distDir | Out-Null
}

$apkSource = if ($BuildType -eq "release") {
    Join-Path $androidDir "app\build\outputs\apk\release\app-release-unsigned.apk"
} else {
    Join-Path $androidDir "app\build\outputs\apk\debug\app-debug.apk"
}

if (-not (Test-Path $apkSource)) {
    throw "找不到產出的 APK：$apkSource"
}

$apkTarget = Join-Path $distDir "MyCloud-Mobile-3.0.0-$BuildType.apk"
Copy-Item -Path $apkSource -Destination $apkTarget -Force

$hash = (Get-FileHash -Path $apkTarget -Algorithm SHA256).Hash.ToLower()
$sizeMB = [Math]::Round((Get-Item $apkTarget).Length / 1MB, 2)

Write-Host "=========================================="
Write-Host "APK 打包完成：$apkTarget"
Write-Host "檔案大小：$sizeMB MB"
Write-Host "SHA-256 ：$hash"
Write-Host "=========================================="
