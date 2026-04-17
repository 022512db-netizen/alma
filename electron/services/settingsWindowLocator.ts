/**
 * System Settings window locator.
 *
 * Tiny Swift helper that uses CGWindowListCopyWindowInfo (does NOT require
 * any privacy permission!) to find the frame of the frontmost System
 * Settings window. We use this to anchor the Permiso-style permission
 * overlay to the actual settings dialog instead of a fixed screen position.
 *
 * Returns null on non-darwin and when no settings window is found.
 *
 * Output frame is in **AppKit screen coordinates** (origin bottom-left,
 * matching Electron's `BrowserWindow.setBounds`) so callers can plug it
 * straight into Electron without conversion.
 */

import { execFile, spawn } from 'child_process';
import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';

const LOCATOR_SWIFT_SOURCE = `
import AppKit
import CoreGraphics
import Foundation

// Convert a CG-coordinate frame (origin top-left of the primary display)
// to AppKit-coordinate (origin bottom-left of the screen containing the
// frame's center). This is what Electron's setBounds expects.
func appKitFrame(_ cgFrame: CGRect) -> CGRect {
    let center = CGPoint(x: cgFrame.midX, y: cgFrame.midY)

    // Find the screen the frame mostly lives on.
    var bestScreen: NSScreen? = nil
    var bestArea: CGFloat = -1
    for screen in NSScreen.screens {
        guard let number = screen.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber else { continue }
        let displayID = CGDirectDisplayID(number.uint32Value)
        let bounds = CGDisplayBounds(displayID)
        let inter = bounds.intersection(cgFrame)
        let area = inter.width * inter.height
        if area > bestArea {
            bestArea = area
            bestScreen = screen
        }
        // Also handle "center inside" as a tiebreaker for tiny intersections.
        if bounds.contains(center) && bestArea <= 0 {
            bestScreen = screen
        }
    }

    let screen = bestScreen ?? NSScreen.main
    guard let s = screen,
          let number = s.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber
    else {
        return cgFrame
    }
    let displayID = CGDirectDisplayID(number.uint32Value)
    let cgScreen = CGDisplayBounds(displayID)
    let localY = cgFrame.minY - cgScreen.minY
    let localX = cgFrame.minX - cgScreen.minX
    return CGRect(
        x: s.frame.minX + localX,
        y: s.frame.maxY - localY - cgFrame.height,
        width: cgFrame.width,
        height: cgFrame.height
    )
}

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
    let candidates: [(CGRect, Int)] = rawList.compactMap { info in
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
        let order = (info[kCGWindowNumber as String] as? Int) ?? 0
        return (cg, order)
    }

    // Pick the largest candidate (almost always the actual settings window).
    guard let chosen = candidates.max(by: { $0.0.width * $0.0.height < $1.0.width * $1.0.height }) else {
        print("{\\"ok\\":false,\\"reason\\":\\"no_settings_window\\"}")
        return
    }

    let f = appKitFrame(chosen.0)
    let frontmost = (NSWorkspace.shared.frontmostApplication?.bundleIdentifier == bundleID)
    print("{\\"ok\\":true,\\"frontmost\\":" + (frontmost ? "true" : "false") +
          ",\\"x\\":" + String(format: "%.1f", f.minX) +
          ",\\"y\\":" + String(format: "%.1f", f.minY) +
          ",\\"width\\":" + String(format: "%.1f", f.width) +
          ",\\"height\\":" + String(format: "%.1f", f.height) + "}")
}

main()
`;

export interface SettingsWindowFrame {
    /** AppKit-coordinate frame (origin bottom-left). Pluggable into Electron setBounds. */
    x: number;
    y: number;
    width: number;
    height: number;
    /** Whether System Settings is the foreground app at this moment. */
    frontmost: boolean;
}

let cachedBinary: string | null = null;
let compilingPromise: Promise<string | null> | null = null;

function binaryPath(): string {
    return path.join(os.homedir(), '.alma', 'cache', 'settings-window-locator', 'locator');
}

async function ensureBinary(): Promise<string | null> {
    if (process.platform !== 'darwin') return null;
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
            console.error('[settingsWindowLocator] compile failed:', err);
            return null;
        } finally {
            compilingPromise = null;
        }
    })();
    return compilingPromise;
}

function spawnWithTimeout(cmd: string, args: string[], timeoutMs: number): Promise<{ code: number; stdout: string; timedOut: boolean }> {
    return new Promise(resolve => {
        const child = spawn(cmd, args);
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

/**
 * One-shot lookup. Returns null when System Settings isn't running, no
 * window found, or the helper fails. Hard-capped at 200ms.
 */
export async function findSystemSettingsWindow(timeoutMs = 200): Promise<SettingsWindowFrame | null> {
    if (process.platform !== 'darwin') return null;
    const bin = await ensureBinary();
    if (!bin) return null;
    const r = await spawnWithTimeout(bin, [], timeoutMs);
    if (r.code !== 0 || r.timedOut) return null;
    try {
        const obj = JSON.parse(r.stdout.trim()) as Record<string, unknown>;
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
