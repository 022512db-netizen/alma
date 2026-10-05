/**
 * System Settings window locator.
 *
 * Uses CGWindowListCopyWindowInfo (does NOT require any privacy
 * permission!) to find the frame of the frontmost System Settings window.
 * We use this to anchor the permission overlay to the actual settings
 * dialog instead of a fixed screen position.
 *
 * Two backends, same output:
 *   1. A tiny compiled Swift helper (fast, ~20ms per call) when swiftc
 *      is available (Xcode CLT). Compiled once into ~/.alma/cache.
 *   2. A JXA (osascript) fallback (~300ms per call) that ships with
 *      every macOS install — so the overlay still anchors correctly on
 *      machines without developer tools.
 *
 * Returns null on non-darwin and when no settings window is found.
 *
 * Output frame is in **CoreGraphics global screen coordinates** — origin
 * at the top-left of the primary display, y growing downward. This is
 * exactly the coordinate space Electron's `BrowserWindow.setBounds` /
 * `screen` module use, so callers can plug the frame in directly.
 * (Do NOT convert to AppKit bottom-left coordinates: that was a past bug
 * that mirrored the overlay's y position to the wrong screen edge.)
 */

import { execFile, spawn } from 'child_process';
import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';

import { helperEnv } from './browserAppleScript';

const LOCATOR_SWIFT_SOURCE = `
import AppKit
import CoreGraphics
import Foundation

func main() {
    let bundleID = "com.apple.systempreferences"
    let runners = NSRunningApplication.runningApplications(withBundleIdentifier: bundleID)
    guard let app = runners.first else {
        print("{\\"ok\\":false,\\"reason\\":\\"not_running\\"}")
        return
    }

    guard let rawList = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], .zero) as? [[String: Any]] else {
        print("{\\"ok\\":false,\\"reason\\":\\"window_list_failed\\"}")
        return
    }

    let pid = app.processIdentifier
    let candidates: [CGRect] = rawList.compactMap { info in
        guard let owner = info[kCGWindowOwnerPID as String] as? pid_t, owner == pid else { return nil }
        guard let layer = info[kCGWindowLayer as String] as? Int, layer == 0 else { return nil }
        guard let bounds = info[kCGWindowBounds as String] as? [String: CGFloat] else { return nil }
        let cg = CGRect(
            x: bounds["X"] ?? 0,
            y: bounds["Y"] ?? 0,
            width: bounds["Width"] ?? 0,
            height: bounds["Height"] ?? 0
        )
        guard cg.width > 320, cg.height > 240 else { return nil }
        return cg
    }

    // Pick the largest candidate (almost always the actual settings window).
    guard let f = candidates.max(by: { $0.width * $0.height < $1.width * $1.height }) else {
        print("{\\"ok\\":false,\\"reason\\":\\"no_settings_window\\"}")
        return
    }

    // CG window bounds are already in top-left-origin global coordinates —
    // the same space Electron uses. Emit them untouched.
    let frontmost = (NSWorkspace.shared.frontmostApplication?.bundleIdentifier == bundleID)
    print("{\\"ok\\":true,\\"frontmost\\":" + (frontmost ? "true" : "false") +
          ",\\"x\\":" + String(format: "%.1f", f.minX) +
          ",\\"y\\":" + String(format: "%.1f", f.minY) +
          ",\\"width\\":" + String(format: "%.1f", f.width) +
          ",\\"height\\":" + String(format: "%.1f", f.height) + "}")
}

main()
`;

/**
 * JXA equivalent of the Swift helper. osascript ships with macOS, so this
 * path always works — it's just ~15x slower per call (process + JSContext
 * spin-up), which is still fine for a 250ms-throttled tracker.
 */
const LOCATOR_JXA_SOURCE = `
ObjC.import('Cocoa');
function run() {
    const bundleID = 'com.apple.systempreferences';
    const apps = $.NSRunningApplication.runningApplicationsWithBundleIdentifier(bundleID);
    if (apps.count == 0) return JSON.stringify({ ok: false, reason: 'not_running' });
    const pid = apps.objectAtIndex(0).processIdentifier;
    const cfList = $.CGWindowListCopyWindowInfo(
        $.kCGWindowListOptionOnScreenOnly | $.kCGWindowListExcludeDesktopElements, 0);
    const arr = ObjC.deepUnwrap(ObjC.castRefToObject(cfList)) || [];
    let best = null;
    for (const w of arr) {
        if (w.kCGWindowOwnerPID !== pid) continue;
        if (w.kCGWindowLayer !== 0) continue;
        const b = w.kCGWindowBounds;
        if (!b || b.Width < 320 || b.Height < 240) continue;
        if (!best || b.Width * b.Height > best.Width * best.Height) best = b;
    }
    if (!best) return JSON.stringify({ ok: false, reason: 'no_settings_window' });
    const front = $.NSWorkspace.sharedWorkspace.frontmostApplication.bundleIdentifier.js === bundleID;
    return JSON.stringify({ ok: true, frontmost: front, x: best.X, y: best.Y, width: best.Width, height: best.Height });
}
`;

export interface SettingsWindowFrame {
    /** CG top-left-origin global frame. Pluggable into Electron setBounds directly. */
    x: number;
    y: number;
    width: number;
    height: number;
    /** Whether System Settings is the foreground app at this moment. */
    frontmost: boolean;
}

let cachedBinary: string | null = null;
let compilingPromise: Promise<string | null> | null = null;
let swiftUnavailable = false;
let cachedJxaPath: string | null = null;

function cacheDir(): string {
    return path.join(os.homedir(), '.alma', 'cache', 'settings-window-locator');
}

function binaryPath(): string {
    return path.join(cacheDir(), 'locator');
}

async function ensureBinary(): Promise<string | null> {
    if (process.platform !== 'darwin' || swiftUnavailable) return null;
    if (cachedBinary && fs.existsSync(cachedBinary)) return cachedBinary;
    if (compilingPromise) return compilingPromise;
    compilingPromise = (async () => {
        const target = binaryPath();
        try {
            fs.mkdirSync(path.dirname(target), { recursive: true });
            const sourcePath = path.join(path.dirname(target), 'locator.swift');
            let needsCompile = !fs.existsSync(target);
            if (!fs.existsSync(sourcePath) || fs.readFileSync(sourcePath, 'utf8') !== LOCATOR_SWIFT_SOURCE) {
                fs.writeFileSync(sourcePath, LOCATOR_SWIFT_SOURCE);
                needsCompile = true;
            }
            if (!needsCompile) {
                cachedBinary = target;
                return target;
            }
            await new Promise<void>((resolve, reject) => {
                execFile('/usr/bin/swiftc', ['-O', '-o', target, sourcePath], { timeout: 30_000 }, (err, _stdout, stderr) => {
                    if (err) {
                        console.error('[settingsWindowLocator] swiftc failed:', stderr);
                        reject(err);
                    } else resolve();
                });
            });
            cachedBinary = target;
            return target;
        } catch (err) {
            console.error('[settingsWindowLocator] compile failed, falling back to JXA:', err);
            swiftUnavailable = true;
            return null;
        } finally {
            compilingPromise = null;
        }
    })();
    return compilingPromise;
}

function ensureJxaScript(): string | null {
    if (cachedJxaPath && fs.existsSync(cachedJxaPath)) return cachedJxaPath;
    try {
        const target = path.join(cacheDir(), 'locator.jxa');
        fs.mkdirSync(path.dirname(target), { recursive: true });
        if (!fs.existsSync(target) || fs.readFileSync(target, 'utf8') !== LOCATOR_JXA_SOURCE) {
            fs.writeFileSync(target, LOCATOR_JXA_SOURCE);
        }
        cachedJxaPath = target;
        return target;
    } catch (err) {
        console.error('[settingsWindowLocator] failed to write JXA fallback:', err);
        return null;
    }
}

function spawnWithTimeout(cmd: string, args: string[], timeoutMs: number): Promise<{ code: number; stdout: string; timedOut: boolean }> {
    return new Promise(resolve => {
        const child = spawn(cmd, args, { env: helperEnv() });
        let stdout = '';
        let timedOut = false;
        const t = setTimeout(() => {
            timedOut = true;
            try {
                child.kill('SIGKILL');
            } catch {
                /* already exited */
            }
        }, timeoutMs);
        child.stdout.on('data', (c: Buffer) => {
            stdout += c.toString();
        });
        child.on('error', () => {
            clearTimeout(t);
            resolve({ code: -1, stdout, timedOut });
        });
        child.on('close', code => {
            clearTimeout(t);
            resolve({ code: code ?? -1, stdout, timedOut });
        });
    });
}

function parseFrame(stdout: string): SettingsWindowFrame | null {
    try {
        const obj = JSON.parse(stdout.trim()) as Record<string, unknown>;
        if (!obj.ok) return null;
        return {
            x: Number(obj.x) || 0,
            y: Number(obj.y) || 0,
            width: Number(obj.width) || 0,
            height: Number(obj.height) || 0,
            frontmost: !!obj.frontmost,
        };
    } catch {
        return null;
    }
}

/**
 * One-shot lookup. Returns null when System Settings isn't running, no
 * window found, or both helpers fail.
 */
export async function findSystemSettingsWindow(timeoutMs = 250): Promise<SettingsWindowFrame | null> {
    if (process.platform !== 'darwin') return null;
    const bin = await ensureBinary();
    if (bin) {
        const r = await spawnWithTimeout(bin, [], timeoutMs);
        if (r.code === 0 && !r.timedOut) return parseFrame(r.stdout);
        // Binary broke (deleted mid-run, quarantine, …) — recompile next
        // call; fall through to JXA for this one.
        if (r.code !== 0 && !r.timedOut) cachedBinary = null;
    }
    const jxa = ensureJxaScript();
    if (!jxa) return null;
    const r = await spawnWithTimeout('/usr/bin/osascript', ['-l', 'JavaScript', jxa], Math.max(1000, timeoutMs));
    if (r.code !== 0 || r.timedOut) return null;
    return parseFrame(r.stdout);
}
