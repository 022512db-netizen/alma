import { app, BrowserWindow, ipcMain } from 'electron';
import { fileURLToPath } from 'node:url';
import path from 'node:path';
import { APIServer } from './server';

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
let settingsWin: BrowserWindow | null = null;
let apiServer: APIServer;

function createWindow() {
    win = new BrowserWindow({
        width: 1200,
        height: 800,
        minWidth: 800,
        minHeight: 600,
        transparent: true,
        frame: false,
        icon: path.join(process.env.VITE_PUBLIC, 'electron-vite.svg'),
        titleBarStyle: process.platform === 'darwin' ? 'hiddenInset' : 'hidden', // macOS uses hiddenInset to completely hide native controls
        trafficLightPosition: process.platform === 'darwin' ? { x: -100, y: -100 } : undefined, // Move macOS native traffic lights to invisible position
        titleBarOverlay:
            process.platform === 'win32'
                ? {
                      color: '#1e293b', // Windows title bar overlay color
                      symbolColor: '#ffffff', // Windows title bar button color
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

    // Listen to window focus change events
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
app.on('window-all-closed', async () => {
    if (process.platform !== 'darwin') {
        // Stop API server
        if (apiServer) {
            await apiServer.stop();
        }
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

// Window control IPC handlers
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

// Platform information IPC handler
ipcMain.handle('platform-get', () => {
    return process.platform;
});

// Window focus state IPC handler
ipcMain.handle('window-is-focused', () => {
    return win ? win.isFocused() : false;
});

// API server information IPC handler
ipcMain.handle('api-server-info', () => {
    return {
        port: apiServer ? apiServer.getPort() : null,
        baseURL: apiServer ? `http://localhost:${apiServer.getPort()}` : null,
    };
});

// Settings window management IPC handlers
ipcMain.handle('settings-window-open', (_, initialTab?: string) => {
    if (settingsWin && !settingsWin.isDestroyed()) {
        settingsWin.focus();
        // If initial tab is specified, send message to change tab
        if (initialTab) {
            settingsWin.webContents.send('settings-change-tab', initialTab);
        }
        return 'focused';
    }

    settingsWin = new BrowserWindow({
        width: 1000,
        height: 700,
        minWidth: 800,
        minHeight: 600,
        title: 'Settings',
        parent: win || undefined,
        modal: false,
        resizable: true,
        autoHideMenuBar: true,
        titleBarStyle: process.platform === 'darwin' ? 'hiddenInset' : 'default',
        trafficLightPosition: process.platform === 'darwin' ? { x: 20, y: 20 } : undefined,
        webPreferences: {
            preload: path.join(__dirname, 'preload.mjs'),
            nodeIntegration: false,
            contextIsolation: true,
        },
    });

    // Load settings page
    if (VITE_DEV_SERVER_URL) {
        settingsWin.loadURL(VITE_DEV_SERVER_URL + '#/settings');
    } else {
        settingsWin.loadFile(path.join(RENDERER_DIST, 'index.html'), {
            hash: '#/settings',
        });
    }

    // Send initial tab message after the page loads if specified
    if (initialTab) {
        settingsWin.webContents.once('did-finish-load', () => {
            settingsWin!.webContents.send('settings-change-tab', initialTab);
        });
    }

    // Open DevTools in development mode
    if (VITE_DEV_SERVER_URL) {
        settingsWin.webContents.openDevTools();
    }

    // Clean up reference when window is closed
    settingsWin.on('closed', () => {
        settingsWin = null;
    });

    return 'opened';
});

ipcMain.handle('settings-window-close', () => {
    if (settingsWin && !settingsWin.isDestroyed()) {
        settingsWin.close();
    }
});

app.whenReady().then(async () => {
    // Start API server
    apiServer = new APIServer();
    try {
        const port = await apiServer.start();
        console.log(`API server started on port ${port}`);

        // Store server info for renderer process
        process.env.API_SERVER_PORT = port.toString();
    } catch (error) {
        console.error('Failed to start API server:', error);
    }

    createWindow();
});
