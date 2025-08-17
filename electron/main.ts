import { app, BrowserWindow, ipcMain } from 'electron';
import { fileURLToPath } from 'node:url';
import path from 'node:path';

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// The built directory structure
//
// ├─┬─┬ dist
// │ │ └── index.html
// │ │
// │ ├─┬ dist-electron
// │ │ ├── main.js
// │ │ └── preload.mjs
// │
process.env.APP_ROOT = path.join(__dirname, '..');

// 🚧 Use ['ENV_NAME'] avoid vite:define plugin - Vite@2.x
export const VITE_DEV_SERVER_URL = process.env['VITE_DEV_SERVER_URL'];
export const MAIN_DIST = path.join(process.env.APP_ROOT, 'dist-electron');
export const RENDERER_DIST = path.join(process.env.APP_ROOT, 'dist');

process.env.VITE_PUBLIC = VITE_DEV_SERVER_URL ? path.join(process.env.APP_ROOT, 'public') : RENDERER_DIST;

let win: BrowserWindow | null;

function createWindow() {
    win = new BrowserWindow({
        width: 1200,
        height: 800,
        minWidth: 800,
        minHeight: 600,
        icon: path.join(process.env.VITE_PUBLIC, 'electron-vite.svg'),
        titleBarStyle: process.platform === 'darwin' ? 'hiddenInset' : 'hidden', // macOS 使用 hiddenInset 完全隐藏原生控件
        trafficLightPosition: process.platform === 'darwin' ? { x: -100, y: -100 } : undefined, // 将 macOS 原生红绿灯移到不可见位置
        titleBarOverlay:
            process.platform === 'win32'
                ? {
                      color: '#1e293b', // Windows 标题栏覆盖颜色
                      symbolColor: '#ffffff', // Windows 标题栏按钮颜色
                      height: 40,
                  }
                : undefined,
        webPreferences: {
            preload: path.join(__dirname, 'preload.mjs'),
            nodeIntegration: false,
            contextIsolation: true,
        },
    });

    // Test active push message to Renderer-process.
    win.webContents.on('did-finish-load', () => {
        win?.webContents.send('main-process-message', new Date().toLocaleString());
    });

    if (VITE_DEV_SERVER_URL) {
        win.loadURL(VITE_DEV_SERVER_URL);
    } else {
        // win.loadFile('dist/index.html')
        win.loadFile(path.join(RENDERER_DIST, 'index.html'));
    }

    // Open DevTools automatically in development mode
    if (VITE_DEV_SERVER_URL) {
        win.webContents.openDevTools();
    }

    // 监听窗口焦点变化事件
    win.on('focus', () => {
        win?.webContents.send('window-focus-changed', true);
    });

    win.on('blur', () => {
        win?.webContents.send('window-focus-changed', false);
    });
}

// Quit when all windows are closed, except on macOS. There, it's common
// for applications and their menu bar to stay active until the user quits
// explicitly with Cmd + Q.
app.on('window-all-closed', () => {
    if (process.platform !== 'darwin') {
        app.quit();
        win = null;
    }
});

app.on('activate', () => {
    // On OS X it's common to re-create a window in the app when the
    // dock icon is clicked and there are no other windows open.
    if (BrowserWindow.getAllWindows().length === 0) {
        createWindow();
    }
});

// 窗口控制 IPC 处理程序
ipcMain.handle('window-minimize', () => {
    if (win) {
        win.minimize();
    }
});

ipcMain.handle('window-maximize', () => {
    if (win) {
        if (win.isMaximized()) {
            win.unmaximize();
            return false;
        } else {
            win.maximize();
            return true;
        }
    }
    return false;
});

ipcMain.handle('window-close', () => {
    if (win) {
        win.close();
    }
});

ipcMain.handle('window-is-maximized', () => {
    return win ? win.isMaximized() : false;
});

// 平台信息 IPC 处理程序
ipcMain.handle('platform-get', () => {
    return process.platform;
});

// 窗口焦点状态 IPC 处理程序
ipcMain.handle('window-is-focused', () => {
    return win ? win.isFocused() : false;
});

app.whenReady().then(createWindow);
