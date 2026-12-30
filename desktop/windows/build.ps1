param([switch]$Test)
$ErrorActionPreference='Stop'
Push-Location (Join-Path $PSScriptRoot '..\..')
try {
    $dest='dist\MyCloud-Desktop-1.1.3-win-x64'
    if ($Test) { $dest=Join-Path $env:TEMP 'MyCloud-Drive-Smoke' }
    $sdk=Join-Path $env:USERPROFILE '.nuget\packages\microsoft.web.webview2\1.0.2420.47'
    $lib=Join-Path $sdk 'lib\net45'
    New-Item -ItemType Directory -Force -Path $dest | Out-Null
    $refs=@()
    foreach ($dll in 'Microsoft.Web.WebView2.Core.dll','Microsoft.Web.WebView2.WinForms.dll'){
        Copy-Item "$lib\$dll" $dest -Force
        $refs+="/r:$lib\$dll"
    }
    Copy-Item "$sdk\runtimes\win-x64\native\WebView2Loader.dll" $dest -Force
    Copy-Item "$sdk\LICENSE.txt","$sdk\NOTICE.txt",desktop\windows\README.txt,desktop\windows\MyCloud.exe.config $dest -Force
    $mode=@('/target:winexe')
    if($Test){$mode=@('/target:exe','/define:TEST')}
    & "$env:WINDIR\Microsoft.NET\Framework64\v4.0.30319\csc.exe" /nologo /win32manifest:desktop\windows\app.manifest @mode /platform:x64 /codepage:65001 /optimize+ /r:System.Windows.Forms.dll /r:System.Drawing.dll @refs "/out:$dest\MyCloud.exe" desktop\windows\Desktop.cs
    if ($LASTEXITCODE) { throw 'Desktop build failed' }
    if($Test){
        $proc=Start-Process "$dest\MyCloud.exe" -WindowStyle Hidden -RedirectStandardError "$dest\err.log" -RedirectStandardOutput "$dest\out.log" -PassThru
        if(!$proc.WaitForExit(25000)){throw 'WebView2 timeout'}
        Get-Content "$dest\out.log","$dest\err.log"
        if($proc.ExitCode){throw 'Desktop smoke test failed'}
    } else {
        Compress-Archive -LiteralPath $dest -DestinationPath "$dest.zip" -Force
        New-Item -ItemType Directory -Force -Path web/public/downloads | Out-Null
        Copy-Item "$dest.zip" web/public/downloads
    }
} finally { Pop-Location }

