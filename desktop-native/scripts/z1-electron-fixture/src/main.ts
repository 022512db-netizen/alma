// The "old" Electron Alma of the takeover e2e (scripts/z1-electron-takeover-*):
// appId com.yetone.alma, productName Alma, and origin's own updater code
// (src/electron/*, copied verbatim from origin/main electron/), driven the
// way the app's updater dialog drives it: check, download, then
// quitAndInstall() (= electron-updater quitAndInstall(true, true)), or a
// plain quit to take the install-on-quit path.
//
// Environment:
//   Z1_USERDATA   userData folder (sandbox; never the real one)
//   Z1_LOG        file this process appends its progress to
//   Z1_SEED=1     write Electron state first: window-state.json and
//                 localStorage under userData (and, on Windows, the alma://
//                 handler and, with Z1_LOGIN=1, the login item)
//   Z1_INSTALL    now (default): quitAndInstall(); quit: app.quit() once
//                 downloaded (autoInstallOnAppQuit); none: stop there
import { app, autoUpdater as squirrel, BrowserWindow, session } from 'electron';
import { appendFileSync, mkdirSync, writeFileSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { initializeAutoUpdater, getLastAutoUpdateStatus, downloadUpdate, quitAndInstall } from './electron/auto-updater';

// macOS: electron-updater reports the download done while Squirrel.Mac is
// still fetching and verifying the zip from its proxy; a quit before
// Squirrel's own update-downloaded installs nothing. (A person clicking
// "restart" minutes later never sees this; the e2e quits at once.)
let squirrelReady = process.platform !== 'darwin';
if (!squirrelReady) {
    squirrel.on('update-downloaded', () => {
        squirrelReady = true;
        log('Squirrel.Mac staged the update');
    });
    squirrel.on('error', (e) => log(`Squirrel.Mac error: ${e?.message ?? e}`));
}

const userData = process.env.Z1_USERDATA;
if (userData) app.setPath('userData', userData);

function log(line: string) {
    const msg = `${new Date().toISOString()} [old ${app.getVersion()}] ${line}`;
    console.log(msg);
    if (process.env.Z1_LOG) appendFileSync(process.env.Z1_LOG, msg + '\n');
}

async function seed() {
    const dir = app.getPath('userData');
    mkdirSync(dir, { recursive: true });
    writeFileSync(join(dir, 'window-state.json'), JSON.stringify({ width: 1311, height: 822, x: 77, y: 55, isMaximized: false }, null, 2));
    writeFileSync(join(dir, 'quick-chat-window-state.json'), JSON.stringify({ width: 640, height: 420 }));
    const win = new BrowserWindow({ show: false, webPreferences: { offscreen: false } });
    await win.loadFile(join(dirname(fileURLToPath(import.meta.url)), '..', 'index.html'));
    const origin = await win.webContents.executeJavaScript(`
        localStorage.setItem('alma.unreadThreadIds', JSON.stringify(['z1-a', 'z1-b']));
        localStorage.setItem('alma-show-external-threads', 'true');
        localStorage.setItem('debug-panel-geometry', JSON.stringify({ x: 12, y: 34, width: 610, height: 400 }));
        localStorage.setItem('agent-crew-panel-width', '431');
        localStorage.setItem('草稿', '你好');
        localStorage.setItem('alma-update-badge-skipped-version', '0.4.1');
        location.origin`);
    session.defaultSession.flushStorageData();
    await new Promise(r => setTimeout(r, 1500));
    win.destroy();
    log(`seeded window state and localStorage (${origin}) in ${dir}`);
    if (process.platform === 'win32') {
        app.setAppUserModelId('com.yetone.alma');
        log(`alma:// handler: ${app.setAsDefaultProtocolClient('alma')}`);
        if (process.env.Z1_LOGIN === '1') {
            app.setLoginItemSettings({ openAtLogin: true, openAsHidden: false });
            log(`login item: ${app.getLoginItemSettings().openAtLogin}`);
        }
    }
}

app.on('window-all-closed', () => {
    /* stay up: the updater runs without windows */
});

app.whenReady().then(async () => {
    log(`started: exe ${app.getPath('exe')} packaged ${app.isPackaged} userData ${app.getPath('userData')}`);
    if (process.env.Z1_SEED === '1') await seed();
    const mode = process.env.Z1_INSTALL || 'now';
    initializeAutoUpdater();
    let last = '';
    let downloading = false;
    const deadline = Date.now() + 10 * 60_000;
    const timer = setInterval(async () => {
        const s = getLastAutoUpdateStatus();
        const line = `${s.status}${s.version ? ' ' + s.version : ''}${s.detail ? ': ' + s.detail : ''}`;
        if (line !== last && s.status !== 'downloading') log(`status ${line}`);
        last = line;
        if (Date.now() > deadline || s.status === 'error' || s.status === 'update-not-available' || s.status === 'unsupported') {
            clearInterval(timer);
            log(`FAIL: ${line}`);
            app.exit(3);
            return;
        }
        if (s.status === 'update-available' && !downloading) {
            downloading = true;
            const r = await downloadUpdate();
            log(`downloadUpdate: ${JSON.stringify(r)}`);
        }
        if (s.status === 'update-downloaded' && squirrelReady) {
            clearInterval(timer);
            if (mode === 'quit') {
                log('quitting: install on quit');
                app.quit();
            } else if (mode === 'now') {
                log('quitAndInstall');
                quitAndInstall();
            } else {
                app.exit(0);
            }
        }
    }, 250);
});
