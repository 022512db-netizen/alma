// The desktop's iOS simulator outside the main window: popped out into a
// window shaped like the device (the picture fills it, the title bar shows
// on hover), docked back into the main window's agent chat, and screenshots
// saved to Downloads. A simulator on this Mac needs none of it: Simulator.app
// is brought to the front instead.

import { BrowserWindow, app, clipboard, ipcMain, nativeImage } from 'electron';
import { execFile } from 'node:child_process';
import fs from 'node:fs/promises';
import path from 'node:path';
import { SIMULATOR_ID } from './simulator-driver';

export interface SimulatorTarget {
    host: string;
    udid: string;
    name?: string;
}

interface Options {
    preload: string;
    devServerURL?: string;
    rendererDist: string;
    mainWindow: () => BrowserWindow | null;
}

const UDID = SIMULATOR_ID;
/** The picture's shape until the page reports the real one: an iPhone 17 Pro in points. */
const DEFAULT_SCREEN = { width: 402, height: 874 };
const POPPED_HEIGHT = 720;

const windows = new Map<string, BrowserWindow>();

function validTarget(t: unknown): SimulatorTarget | null {
    if (!t || typeof t !== 'object') return null;
    const { host, udid, name } = t as Record<string, unknown>;
    if (typeof host !== 'string' || !/^[A-Za-z0-9_-]+$/.test(host) || typeof udid !== 'string' || !UDID.test(udid)) return null;
    return { host, udid, name: typeof name === 'string' ? name.slice(0, 120) : undefined };
}

function popOut(opts: Options, target: SimulatorTarget): void {
    const existing = windows.get(target.udid);
    if (existing && !existing.isDestroyed()) {
        existing.focus();
        return;
    }
    const height = POPPED_HEIGHT;
    const width = Math.round((height * DEFAULT_SCREEN.width) / DEFAULT_SCREEN.height);
    const win = new BrowserWindow({
        width,
        height,
        minWidth: 180,
        minHeight: 300,
        frame: false,
        transparent: process.platform === 'darwin',
        backgroundColor: process.platform === 'darwin' ? undefined : '#000000',
        hasShadow: true,
        title: target.name ?? 'Simulator',
        autoHideMenuBar: true,
        show: false,
        webPreferences: {
            preload: opts.preload,
            nodeIntegration: false,
            contextIsolation: true,
            devTools: !app.isPackaged,
        },
    });
    // The device keeps its shape however the window is resized.
    win.setAspectRatio(width / height);
    windows.set(target.udid, win);
    win.once('ready-to-show', () => !win.isDestroyed() && win.show());
    win.on('closed', () => {
        if (windows.get(target.udid) === win) windows.delete(target.udid);
    });
    const hash = `#/simulator/${encodeURIComponent(target.host)}/${encodeURIComponent(target.udid)}${target.name ? `?name=${encodeURIComponent(target.name)}` : ''}`;
    if (opts.devServerURL) void win.loadURL(opts.devServerURL + hash);
    else void win.loadFile(path.join(opts.rendererDist, 'index.html'), { hash: hash.slice(1) });
}

function timestamp(): string {
    const d = new Date();
    const p = (n: number) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} at ${p(d.getHours())}.${p(d.getMinutes())}.${p(d.getSeconds())}`;
}

export function registerSimulatorWindowIpc(opts: Options): void {
    ipcMain.handle('simulator-window-open', (_e, raw: unknown) => {
        const target = validTarget(raw);
        if (!target) return false;
        popOut(opts, target);
        return true;
    });

    // Back into the main window, next to the agent chat.
    ipcMain.handle('simulator-window-dock', (e, raw: unknown) => {
        const target = validTarget(raw);
        if (!target) return false;
        const main = opts.mainWindow();
        if (!main || main.isDestroyed()) return false;
        main.webContents.send('simulator-dock', target);
        main.show();
        main.focus();
        BrowserWindow.fromWebContents(e.sender)?.close();
        return true;
    });

    ipcMain.handle('simulator-window-pin', (e, onTop: unknown) => {
        const win = BrowserWindow.fromWebContents(e.sender);
        if (!win || win === opts.mainWindow()) return false;
        win.setAlwaysOnTop(onTop === true, 'floating');
        return win.isAlwaysOnTop();
    });

    // The page knows the device's real shape once the first frame arrives, and
    // again whenever the device turns: the long edge stays, around the same centre.
    ipcMain.handle('simulator-window-shape', (e, width: unknown, height: unknown) => {
        const win = BrowserWindow.fromWebContents(e.sender);
        if (!win || win === opts.mainWindow() || typeof width !== 'number' || typeof height !== 'number' || width <= 0 || height <= 0) return false;
        const [w, h] = win.getContentSize();
        const long = Math.max(w, h);
        const next = width >= height ? { w: long, h: Math.round((long * height) / width) } : { w: Math.round((long * width) / height), h: long };
        if (Math.abs(next.w - w) <= 1 && Math.abs(next.h - h) <= 1) return true;
        const bounds = win.getBounds();
        const cx = bounds.x + bounds.width / 2;
        const cy = bounds.y + bounds.height / 2;
        win.setAspectRatio(width / height);
        win.setMinimumSize(width >= height ? 300 : 180, width >= height ? 180 : 300);
        win.setContentSize(next.w, next.h);
        const [ow, oh] = win.getSize();
        win.setPosition(Math.round(cx - ow / 2), Math.round(cy - oh / 2));
        return true;
    });

    ipcMain.handle('simulator-open-local', () => {
        if (process.platform !== 'darwin') return false;
        return new Promise<boolean>(resolve => execFile('open', ['-a', 'Simulator'], err => resolve(!err)));
    });

    // ⌘S: to Downloads, and onto the clipboard to paste straight away.
    ipcMain.handle('simulator-save-screenshot', async (_e, dataUrl: unknown, name: unknown) => {
        if (typeof dataUrl !== 'string' || !dataUrl.startsWith('data:image/')) return null;
        const image = nativeImage.createFromDataURL(dataUrl);
        if (image.isEmpty()) return null;
        const label = (typeof name === 'string' && name ? name : 'Simulator').replace(/[/\\:*?"<>|]/g, '-').slice(0, 80);
        const file = path.join(app.getPath('downloads'), `${label} ${timestamp()}.png`);
        await fs.writeFile(file, image.toPNG());
        clipboard.writeImage(image);
        return file;
    });
}
