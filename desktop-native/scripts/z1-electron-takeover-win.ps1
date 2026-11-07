# End-to-end check that an installed Electron Alma becomes the native app
# through Electron's own auto-update on Windows (PACKAGING.md, "Taking over
# Electron Alma"):
#
#   1. packages the native app 0.5.0 (almapack, against the fake repo in
#      z1-electron-fixture\minirepo) with its feed latest.yml pointing at a
#      local server, and the old app: Electron 38 + electron-updater 6.6.2
#      running origin's auto-updater code (z1-electron-fixture), 0.4.472,
#      published to the same local feed;
#   2. installs the old app per-user (electron-builder NSIS, /S /currentuser)
#      and runs it once with Electron state to import (window state,
#      localStorage, the alma:// handler, the login item);
#   3. it finds 0.5.0 on the feed, downloads it and quitAndInstall()s:
#      NsisUpdater runs the native installer with --updated /S --force-run;
#   4. checks: Electron's uninstall entry now says 0.5.0, its folder holds the
#      native app and no Electron files, shortcuts and alma:// point at the
#      native Alma.exe, the native app was started and runs alma-server.exe,
#      and it imported the Electron state once.
#
#   win-run -C <desktop-native> 'powershell -NoProfile -ExecutionPolicy Bypass
#     -File scripts\z1-electron-takeover-win.ps1'
#
# Nothing is published and nothing is signed. Every per-user store the apps
# write (APPDATA, LOCALAPPDATA, HOME, the server's data and port) points into
# a temporary folder; what Windows keys on the real profile (the install in
# %LOCALAPPDATA%\Programs\Alma, the HKCU uninstall entry, shortcuts, the
# alma:// class, the Run value) is checked to be absent first, or exported,
# and removed or restored afterwards.
param([int]$Port = 0, [int]$ServerPort = 0)
# Free ports by default: other runs on the test machine hold fixed ones.
function FreePort { $l = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0); $l.Start(); $n = $l.LocalEndpoint.Port; $l.Stop(); $n }
if (-not $Port) { $Port = FreePort }
if (-not $ServerPort) { $ServerPort = FreePort }
$ErrorActionPreference = 'Stop'
Set-Location (Join-Path $PSScriptRoot '..')
$wt = (Get-Location).Path
$fixture = Join-Path $PSScriptRoot 'z1-electron-fixture'
$old = '0.4.472'
$new = '0.5.0'
$guid = '53efb302-dbc3-52a1-8bb5-041beae96976'
$uninstKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\$guid"
$swKey = "HKCU:\Software\$guid"
$runKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
# The install folder and the shortcuts: the shell expands the user's folders
# from %USERPROFILE%, so once the sandbox sets it they are the sandbox's (the
# installers resolve them the same way); the real ones are checked too.
function AlmaPaths {
    @{
        inst  = Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'Programs\Alma'
        links = @(
            (Join-Path ([Environment]::GetFolderPath('Desktop')) 'Alma.lnk'),
            (Join-Path ([Environment]::GetFolderPath('Programs')) 'Alma.lnk'),
            (Join-Path ([Environment]::GetFolderPath('ApplicationData')) 'Microsoft\Internet Explorer\Quick Launch\User Pinned\TaskBar\Alma.lnk'))
    }
}
$real = AlmaPaths
$realProfile = $env:USERPROFILE
$inst = $real.inst
$links = $real.links

function Fail($msg) { throw "FAIL: $msg" }
function Step($msg) { Write-Host "== $msg" }
function Ok($msg) { Write-Host "ok: $msg" }

# Preflight: an Alma of this user is never touched.
if (Test-Path $uninstKey) { Fail "an Alma is installed for this user ($uninstKey): not touching it" }
if (Test-Path $swKey) { Fail "$swKey exists: not touching it" }
if (Test-Path $inst) { Fail "$inst exists: not touching it" }
$hadRun = $null -ne (Get-ItemProperty $runKey -Name 'com.yetone.alma' -ErrorAction SilentlyContinue)
$hadLinks = @($links | Where-Object { Test-Path $_ })
if ($hadLinks) { Fail "Alma shortcuts of this user exist: $hadLinks" }

$t = Join-Path $env:TEMP ('alma-z1-takeover-' + [guid]::NewGuid().ToString('N').Substring(0, 8))
New-Item -ItemType Directory $t | Out-Null
$urlBackup = Join-Path $t 'alma-url.reg'
$hadUrl = Test-Path 'HKCU:\Software\Classes\alma'
if ($hadUrl) { cmd /c "reg export HKCU\Software\Classes\alma `"$urlBackup`" /y >nul 2>&1" }
if ($hadUrl -and -not (Test-Path $urlBackup)) { Fail 'could not export HKCU\Software\Classes\alma' }
$server = $null
$sb = Join-Path $t 'sandbox'
$saved = @{}
foreach ($v in 'APPDATA', 'LOCALAPPDATA', 'HOME', 'USERPROFILE', 'ALMA_PORT', 'ALMA_DATA_DIR', 'Z1_SERVER_LOG', 'Z1_USERDATA', 'Z1_LOG', 'Z1_SEED', 'Z1_LOGIN', 'Z1_INSTALL', 'Z1_FEED_URL', 'Z1_OUT', 'ALMA_FA6_NO_CLI') {
    $saved[$v] = [Environment]::GetEnvironmentVariable($v, 'Process')
}
$pass = $false
try {
    Step 'build almapack and the native app'
    go build -o "$t\almapack.exe" ./cmd/almapack
    if ($LASTEXITCODE) { Fail 'go build' }
    Copy-Item -Recurse "$fixture\minirepo" "$t\minirepo"
    Push-Location "$t\minirepo"
    npm install --no-audit --no-fund --loglevel=error
    if ($LASTEXITCODE) { Fail 'npm install (minirepo)' }
    Pop-Location
    & "$t\almapack.exe" -repo "$t\minirepo" -version $new -server-patches none -vendor none -feed-url "http://127.0.0.1:$Port/" -out "$t\native"
    if ($LASTEXITCODE) { Fail "almapack $new" }
    $rel = "$t\native\release"
    Get-ChildItem $rel | Format-Table Name, Length -AutoSize | Out-String | Write-Host
    Get-Content "$rel\latest.yml" | Write-Host
    if (-not (Test-Path "$rel\alma-$new-win-x64.exe")) { Fail 'no alma-<v>-win-x64.exe' }
    if (-not (Select-String -Quiet -SimpleMatch "path: alma-$new-win-x64.exe" "$rel\latest.yml")) { Fail 'latest.yml path is not the installer' }

    Step "build the old Electron app $old"
    New-Item -ItemType Directory "$t\fx" | Out-Null
    Get-ChildItem $fixture -Exclude minirepo, node_modules, out, dist | Copy-Item -Destination "$t\fx" -Recurse
    Push-Location "$t\fx"
    npm install --no-audit --no-fund --loglevel=error
    if ($LASTEXITCODE) { Fail 'npm install (fixture)' }
    node build.mjs
    if ($LASTEXITCODE) { Fail 'esbuild' }
    $env:Z1_FEED_URL = "http://127.0.0.1:$Port/"
    $env:Z1_OUT = "$t\old"
    npx electron-builder --win --x64 --config electron-builder.config.cjs --publish never
    if ($LASTEXITCODE) { Fail 'electron-builder' }
    Pop-Location
    $setupOld = "$t\old\alma-$old-win-x64.exe"
    if (-not (Test-Path $setupOld)) { Fail "no $setupOld" }

    Step 'sandbox the per-user stores'
    foreach ($d in 'Roaming', 'Local', 'home', 'data') { New-Item -ItemType Directory "$sb\$d" | Out-Null }
    $env:APPDATA = "$sb\Roaming"
    $env:LOCALAPPDATA = "$sb\Local"
    $env:HOME = "$sb\home"
    $env:USERPROFILE = "$sb\home"
    # The app would write the alma command and add its folder to the real
    # user's PATH (HKCU\Environment), which the sandbox does not cover.
    $env:ALMA_FA6_NO_CLI = '1'
    $env:ALMA_PORT = "$ServerPort"
    $env:ALMA_DATA_DIR = "$sb\data"
    $env:Z1_SERVER_LOG = "$t\server.log"
    # Electron's appData ignores %APPDATA%: its userData (%APPDATA%\alma,
    # the package name) is set to the sandbox's.
    $env:Z1_USERDATA = "$sb\Roaming\alma"
    $env:Z1_LOG = "$t\old.log"
    # The installers expand the user's folders from %USERPROFILE% (the
    # registry's User Shell Folders say %USERPROFILE%\AppData\...), so they
    # land under the sandbox's profile; .NET's GetFolderPath does not follow.
    $swap = { param($p) if ($p.StartsWith($realProfile, 'OrdinalIgnoreCase')) { "$sb\home" + $p.Substring($realProfile.Length) } else { $p } }
    $inst = & $swap $real.inst
    $links = @($real.links | ForEach-Object { & $swap $_ })
    Ok "install folder $inst; shortcuts $($links -join ', ')"
    if (Test-Path $inst) { Fail "$inst exists" }

    Step "install $old per-user, silently"
    $p = Start-Process -FilePath $setupOld -ArgumentList '/S /currentuser' -Wait -PassThru
    if ($p.ExitCode) { Fail "old installer exit code $($p.ExitCode)" }
    $loc = (Get-ItemProperty $swKey -ErrorAction SilentlyContinue).InstallLocation
    if ($loc -ne $inst) { Fail "Electron installed into '$loc', not $inst" }
    if ((Get-ItemProperty $uninstKey).DisplayVersion -ne $old) { Fail 'no uninstall entry at the old version' }
    $before = @(Get-ChildItem $inst | Select-Object -ExpandProperty Name)
    Ok "Electron in $inst`: $($before -join ', ')"

    Step "serve $rel on 127.0.0.1:$Port"
    $js = @'
const http = require('http'), fs = require('fs'), path = require('path');
const [dir, port, log] = process.argv.slice(2);
http.createServer((req, res) => {
  const f = path.join(dir, decodeURIComponent(req.url.split('?')[0]).replace(/^\/+/, ''));
  fs.appendFileSync(log, req.method + ' ' + req.url + (req.headers.range ? ' ' + req.headers.range : '') + '\n');
  fs.stat(f, (err, st) => {
    if (err || !st.isFile()) { res.writeHead(404); return res.end(); }
    res.writeHead(200, { 'Content-Length': st.size });
    fs.createReadStream(f).pipe(res);
  });
}).listen(+port, '127.0.0.1');
'@
    Set-Content "$t\serve.js" $js
    $server = Start-Process node -ArgumentList "`"$t\serve.js`" `"$rel`" $Port `"$t\http.log`"" -PassThru -WindowStyle Hidden
    Start-Sleep 1
    $feed = ''; $why = ''
    for ($i = 0; $i -lt 40 -and $feed -notmatch 'alma-native'; $i++) {
        try { $feed = (New-Object Net.WebClient).DownloadString("http://127.0.0.1:$Port/latest.yml") } catch { $why = "$_"; Start-Sleep -Milliseconds 500 }
    }
    if ($feed -notmatch 'alma-native') { Fail "our feed is not on :$Port ($why; server exited: $($server.HasExited))" }

    Step "run ${old}: seed its state, then update"
    $env:Z1_SEED = '1'
    $env:Z1_LOGIN = if ($hadRun) { '0' } else { '1' }
    $env:Z1_INSTALL = 'now'
    $oldApp = Start-Process -FilePath "$inst\Alma.exe" -ArgumentList '--disable-gpu' -PassThru
    $deadline = (Get-Date).AddMinutes(8)
    while ($true) {
        $log = if (Test-Path $env:Z1_LOG) { Get-Content $env:Z1_LOG -Raw } else { '' }
        if ($log -match 'FAIL:') { Write-Host $log; Fail 'the old app' }
        $ver = (Get-ItemProperty $uninstKey -ErrorAction SilentlyContinue).DisplayVersion
        if ($log -match 'quitAndInstall' -and $ver -eq $new -and (Test-Path $env:Z1_SERVER_LOG)) { break }
        if ((Get-Date) -gt $deadline) { Write-Host $log; Fail "not taken over: uninstall entry '$ver'" }
        Start-Sleep -Milliseconds 500
    }
    Get-Content $env:Z1_LOG | Write-Host
    Write-Host '-- feed requests:'
    Get-Content "$t\http.log" | Write-Host
    if (-not $oldApp.HasExited) { $oldApp.WaitForExit(30000) | Out-Null }
    if (-not $oldApp.HasExited) { Fail 'the old app did not quit' }

    Step 'check the takeover'
    $u = Get-ItemProperty $uninstKey
    if ($u.DisplayVersion -ne $new) { Fail "DisplayVersion $($u.DisplayVersion)" }
    if ($u.UninstallString -notlike "*$inst\Uninstall.exe*") { Fail "UninstallString $($u.UninstallString)" }
    Ok "uninstall entry $guid`: $($u.DisplayName) $($u.DisplayVersion), $($u.UninstallString)"
    if (Test-Path $swKey) { Fail "$swKey is left" }
    $after = @(Get-ChildItem $inst | Select-Object -ExpandProperty Name)
    Ok "folder: $($after -join ', ')"
    foreach ($f in 'Uninstall Alma.exe', 'resources', 'locales', 'ffmpeg.dll', 'icudtl.dat', 'libEGL.dll', 'v8_context_snapshot.bin', 'chrome_100_percent.pak', 'LICENSES.chromium.html') {
        if (Test-Path (Join-Path $inst $f)) { Fail "Electron's $f is left" }
    }
    foreach ($f in 'Alma.exe', 'Uninstall.exe') { if (-not (Test-Path (Join-Path $inst $f))) { Fail "no $f" } }
    $vi = (Get-Item "$inst\Alma.exe").VersionInfo
    Ok "Alma.exe: $($vi.ProductName) $($vi.ProductVersion) $($vi.FileDescription)"
    $srv = Get-ChildItem -Recurse $inst -Filter 'alma-server.exe' | Select-Object -First 1
    if (-not $srv) { Fail 'no alma-server.exe' }
    Ok "alma-server.exe: $($srv.VersionInfo.ProductName) $($srv.VersionInfo.FileVersion) $($srv.VersionInfo.FileDescription)"

    $sh = New-Object -ComObject WScript.Shell
    foreach ($l in $links) {
        if (Test-Path $l) {
            $target = $sh.CreateShortcut($l).TargetPath
            if ($target -ne "$inst\Alma.exe") { Fail "$l -> $target" }
            Ok "$l -> $target"
        }
    }
    if (-not (Test-Path $links[1])) { Fail 'no Start menu shortcut' }
    if (-not (Test-Path $links[0])) { Fail 'the desktop shortcut Electron made is gone' }
    $cmd = (Get-ItemProperty 'HKCU:\Software\Classes\alma\shell\open\command' -ErrorAction SilentlyContinue).'(default)'
    if ($cmd -notlike "*$inst\Alma.exe*") { Fail "alma:// -> $cmd" }
    Ok "alma:// -> $cmd"

    # The installer's --force-run started the native app, with the env the
    # old app had: it runs alma-server on ALMA_PORT.
    $deadline = (Get-Date).AddSeconds(60)
    while ($true) {
        $running = @(Get-Process -Name Alma -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq "$inst\Alma.exe" })
        $slog = if (Test-Path $env:Z1_SERVER_LOG) { Get-Content $env:Z1_SERVER_LOG -Raw } else { '' }
        if ($running -and $slog -match 'alma-server\.exe') { break }
        if ((Get-Date) -gt $deadline) { Write-Host $slog; Fail "native app running: $($running.Count)" }
        Start-Sleep -Milliseconds 500
    }
    $health = Invoke-RestMethod "http://127.0.0.1:$ServerPort/api/health"
    if ($health.execPath -notlike "$inst\*alma-server.exe") { Fail "server execPath $($health.execPath)" }
    Ok "native Alma.exe running (pid $($running[0].Id)); /api/health from $($health.execPath)"
    # fa6: the shortcuts Electron left keep, and the Start menu one the
    # installer made gets, the AppUserModelID com.yetone.alma, which the
    # native app sets too (internal/app/fa6_aumid_windows.go).
    $shApp = New-Object -ComObject Shell.Application
    $deadline = (Get-Date).AddSeconds(20)
    while ($true) {
        $ids = @($links | Where-Object { Test-Path $_ } | ForEach-Object { "$($shApp.NameSpace((Split-Path $_)).ParseName((Split-Path -Leaf $_)).ExtendedProperty('System.AppUserModel.ID'))" })
        if ($ids.Count -ge 2 -and -not ($ids | Where-Object { $_ -ne 'com.yetone.alma' })) { break }
        if ((Get-Date) -gt $deadline) { Fail "shortcut AppUserModelIDs: $($ids -join ', ')" }
        Start-Sleep -Milliseconds 500
    }
    Ok "shortcut AppUserModelIDs: $($ids -join ', ')"

    # The import: window state converted in place (Electron's userData is
    # mygo's PathUserData here), localStorage into the native stores, the
    # login item carried over, the updater cache removed; once.
    $deadline = (Get-Date).AddSeconds(30)
    while (-not (Test-Path "$sb\Roaming\alma-native\electron-imported") -and (Get-Date) -lt $deadline) { Start-Sleep -Milliseconds 500 }
    if (-not (Test-Path "$sb\Roaming\alma-native\electron-imported")) { Fail 'no import marker' }
    $ws = Get-Content "$sb\Roaming\alma\window-state.json" -Raw | ConvertFrom-Json
    if ($ws.main.width -ne 1311 -or $ws.main.height -ne 822 -or $ws.main.x -ne 77 -or $ws.main.y -ne 55) { Fail "window state $($ws | ConvertTo-Json -Compress)" }
    Ok "window state: $($ws.main | ConvertTo-Json -Compress)"
    $prefs = Get-Content "$sb\Roaming\alma-native\ui-prefs.json" -Raw -Encoding UTF8
    foreach ($want in '"z1-a"', '"z1-b"', '你好') { if (-not $prefs.Contains($want)) { Fail "ui-prefs.json lacks $want" } }
    Ok 'localStorage: unread threads and the UTF-16 key imported'
    $cw = Get-Content "$sb\data\native-crew-panel-width.json" -Raw -ErrorAction SilentlyContinue
    if ($cw -ne '431') { Fail "crew panel width '$cw'" }
    $lsv = Get-Content "$sb\data\native-local-storage.json" -Raw -ErrorAction SilentlyContinue
    if ($lsv -notmatch '0\.4\.1') { Fail "skipped version not imported: $lsv" }
    Ok 'panel width and skipped update version imported'
    if (Test-Path "$sb\Local\alma-updater") { Fail 'the alma-updater cache is left' }
    Ok 'alma-updater cache removed'
    if (-not $hadRun) {
        $deadline = (Get-Date).AddSeconds(20)
        while ($true) {
            $rv = (Get-ItemProperty $runKey -Name 'com.yetone.alma' -ErrorAction SilentlyContinue).'com.yetone.alma'
            if ($rv -like "*$inst\Alma.exe*" -and $rv -ne "`"$inst\Alma.exe`"") { break }
            if ((Get-Date) -gt $deadline) { Fail "Run value '$rv'" }
            Start-Sleep -Milliseconds 500
        }
        Ok "login item carried over: $rv"
    }
    $pass = $true
    Write-Host "PASS: Electron $old -> native $new on Windows (NSIS takeover)"
} finally {
    Step 'clean up'
    if ($server) { Stop-Process -Id $server.Id -Force -ErrorAction SilentlyContinue }
    $ours = { param($pr) $pr.Path -and ($pr.Path.StartsWith($inst, 'OrdinalIgnoreCase') -or $pr.Path.StartsWith($t, 'OrdinalIgnoreCase')) }
    Get-Process | Where-Object { & $ours $_ } | ForEach-Object { Write-Host "kill $($_.Id) $($_.Path)"; Stop-Process -Id $_.Id -Force -ErrorAction SilentlyContinue }
    Start-Sleep 1
    foreach ($un in "$inst\Uninstall.exe", "$inst\Uninstall Alma.exe") {
        if (Test-Path $un) {
            $u = Start-Process -FilePath $un -ArgumentList "/S _?=$inst" -Wait -PassThru
            Write-Host "uninstalled with $(Split-Path -Leaf $un) (exit $($u.ExitCode))"
        }
    }
    Get-Process | Where-Object { & $ours $_ } | ForEach-Object { Stop-Process -Id $_.Id -Force -ErrorAction SilentlyContinue }
    Start-Sleep 1
    foreach ($k in $uninstKey, $swKey) { if (Test-Path $k) { Remove-Item $k -Recurse -Force; Write-Host "removed $k" } }
    if (-not $hadRun) { Remove-ItemProperty $runKey -Name 'com.yetone.alma' -ErrorAction SilentlyContinue }
    Remove-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run' -Name 'com.yetone.alma' -ErrorAction SilentlyContinue
    foreach ($l in @($links) + $real.links | Select-Object -Unique) { if (Test-Path $l) { Remove-Item $l -Force; Write-Host "removed $l" } }
    foreach ($d in @($inst, $real.inst) | Select-Object -Unique) { if (Test-Path $d) { Remove-Item -Recurse -Force $d -ErrorAction SilentlyContinue } }
    Remove-Item 'HKCU:\Software\Classes\alma' -Recurse -Force -ErrorAction SilentlyContinue
    if ($hadUrl) {
        cmd /c "reg import `"$urlBackup`" >nul 2>&1"
        Write-Host "restored HKCU\Software\Classes\alma: $((Get-ItemProperty 'HKCU:\Software\Classes\alma\shell\open\command' -ErrorAction SilentlyContinue).'(default)')"
    }
    try {
        Get-NetFirewallApplicationFilter -ErrorAction Stop | Where-Object { $_.Program -and ($_.Program.StartsWith($inst, 'OrdinalIgnoreCase') -or $_.Program.StartsWith($t, 'OrdinalIgnoreCase')) } |
            Get-NetFirewallRule | ForEach-Object { Write-Host "removed firewall rule $($_.DisplayName)"; Remove-NetFirewallRule -Name $_.Name }
    } catch { Write-Host "firewall rules: $_" }
    foreach ($v in $saved.Keys) { [Environment]::SetEnvironmentVariable($v, $saved[$v], 'Process') }
    Remove-Item -Recurse -Force $t -ErrorAction SilentlyContinue
    $left = @()
    foreach ($d in @($inst, $real.inst) | Select-Object -Unique) { if (Test-Path $d) { $left += $d } }
    if (Test-Path $t) { $left += $t }
    foreach ($k in $uninstKey, $swKey) { if (Test-Path $k) { $left += $k } }
    foreach ($l in @($links) + $real.links | Select-Object -Unique) { if (Test-Path $l) { $left += $l } }
    if (-not $hadRun -and (Get-ItemProperty $runKey -Name 'com.yetone.alma' -ErrorAction SilentlyContinue)) { $left += 'Run\com.yetone.alma' }
    if ($left) { Write-Host "LEFT BEHIND: $($left -join '; ')" } else { Write-Host 'clean: no install, keys, shortcuts or temp folder left' }
}
if (-not $pass) { exit 1 }
