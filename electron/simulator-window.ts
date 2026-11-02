// The desktop's iOS simulator outside the main window: popped out into a
// window shaped like the device (a frame with a title bar shows around it
// on hover, as in iPhone Mirroring), docked back into the main window's agent chat, and screenshots
// saved to Downloads. A simulator on this Mac needs none of it: Simulator.app
// is brought to the front instead.

import { BrowserWindow, app, clipboard, ipcMain, nativeImage, screen } from 'electron';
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
/**
 * Room around the device for its window frame, which shows on hover the way
 * iPhone Mirroring's does: a title bar above the screen to drag it by and to
 * hold the buttons, and a rim whose edges resize it. Clear the rest of the
 * time. Kept in step with FRAME in src/components/herdr/RemoteSimulator.tsx.
 */
const FRAME = { top: 36, side: 8, bottom: 8 };
const FRAME_EXTRA = { width: FRAME.side * 2, height: FRAME.top + FRAME.bottom };
/** The device's shortest edge, however small the window gets. */
const MIN_EDGE = 160;

const windows = new Map<string, BrowserWindow>();
/** Each popped-out window's screen shape (width / height), for its resizing. */
const ratios = new WeakMap<BrowserWindow, number>();
/** Where a resize drag began: the window's content bounds then. */
const resizeFrom = new WeakMap<BrowserWindow, Electron.Rectangle>();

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
    const ratio = DEFAULT_SCREEN.width / DEFAULT_SCREEN.height;
    const height = POPPED_HEIGHT;
    const width = Math.round(height * ratio);
    const win = new BrowserWindow({
        width: width + FRAME_EXTRA.width,
        height: height + FRAME_EXTRA.height,
        useContentSize: true,
        minWidth: MIN_EDGE + FRAME_EXTRA.width,
        minHeight: Math.round(MIN_EDGE / ratio) + FRAME_EXTRA.height,
        frame: false,
        transparent: process.platform === 'darwin',
        backgroundColor: process.platform === 'darwin' ? undefined : '#171717',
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
    // The device keeps its shape however the window is resized; the frame around it doesn't count.
    win.setAspectRatio(ratio, FRAME_EXTRA);
    ratios.set(win, ratio);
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
        const ratio = width / height;
        ratios.set(win, ratio);
        const [cw, ch] = win.getContentSize();
        const dw = cw - FRAME_EXTRA.width;
        const dh = ch - FRAME_EXTRA.height;
        const long = Math.max(dw, dh);
        const next = ratio >= 1 ? { w: long, h: Math.round(long / ratio) } : { w: Math.round(long * ratio), h: long };
        win.setAspectRatio(ratio, FRAME_EXTRA);
        win.setMinimumSize(
            Math.round((ratio >= 1 ? MIN_EDGE * ratio : MIN_EDGE) + FRAME_EXTRA.width),
            Math.round((ratio >= 1 ? MIN_EDGE : MIN_EDGE / ratio) + FRAME_EXTRA.height)
        );
        if (Math.abs(next.w - dw) <= 1 && Math.abs(next.h - dh) <= 1) return true;
        const b = win.getContentBounds();
        const w = next.w + FRAME_EXTRA.width;
        const h = next.h + FRAME_EXTRA.height;
        win.setContentBounds({ x: Math.round(b.x + (b.width - w) / 2), y: Math.round(b.y + (b.height - h) / 2), width: w, height: h });
        return true;
    });

    // The frame's edges and corners: the device grows or shrinks in its own
    // shape, the opposite side staying put (both sides moving evenly from a
    // bare edge's middle).
    ipcMain.handle('simulator-window-resize-start', e => {
        const win = BrowserWindow.fromWebContents(e.sender);
        if (!win || win === opts.mainWindow()) return false;
        resizeFrom.set(win, win.getContentBounds());
        return true;
    });
    ipcMain.handle('simulator-window-resize', (e, edge: unknown, dx: unknown, dy: unknown) => {
        const win = BrowserWindow.fromWebContents(e.sender);
        const from = win && resizeFrom.get(win);
        if (!win || !from || typeof edge !== 'string' || !/^(n|s|e|w|ne|nw|se|sw)$/.test(edge) || typeof dx !== 'number' || typeof dy !== 'number')
            return false;
        const ratio = ratios.get(win) ?? DEFAULT_SCREEN.width / DEFAULT_SCREEN.height;
        const dw0 = from.width - FRAME_EXTRA.width;
        const dh0 = from.height - FRAME_EXTRA.height;
        const horiz = edge.includes('e') ? dx : edge.includes('w') ? -dx : null;
        const vert = edge.includes('s') ? dy : edge.includes('n') ? -dy : null;
        const byW = horiz === null ? null : dw0 + horiz;
        const byH = vert === null ? null : (dh0 + vert) * ratio;
        let dw = byW !== null && byH !== null ? (Math.abs(byW - dw0) >= Math.abs(byH - dw0) ? byW : byH) : (byW ?? byH ?? dw0);
        const area = screen.getDisplayMatching(from).workArea;
        const minW = ratio >= 1 ? MIN_EDGE * ratio : MIN_EDGE;
        const maxW = Math.min(area.width - FRAME_EXTRA.width, (area.height - FRAME_EXTRA.height) * ratio);
        dw = Math.max(minW, Math.min(maxW, dw));
        const w = Math.round(dw + FRAME_EXTRA.width);
        const h = Math.round(dw / ratio + FRAME_EXTRA.height);
        const x = edge.includes('w') ? from.x + from.width - w : edge.includes('e') ? from.x : Math.round(from.x + (from.width - w) / 2);
        const y = edge.includes('n') ? from.y + from.height - h : edge.includes('s') ? from.y : Math.round(from.y + (from.height - h) / 2);
        win.setContentBounds({ x, y, width: w, height: h });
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
