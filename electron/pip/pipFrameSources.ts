/**
 * Frame sources for the PIP stack.
 *
 * Codex publishes two content kinds into its native panel: per-action browser
 * screenshots, and a live remote CALayer for Computer Use. Alma cannot host a
 * remote layer, so both kinds are frame streams here:
 *
 *  - `browser` reads the CDP screencast iabManager already buffers (frames
 *    arrive only when the page paints, so the poll is just a memory read).
 *  - `computer` runs a capture pump against the Swift computer-use daemon's
 *    `shot_display` — the same capture path the Activity Recorder uses. It runs
 *    ONLY while a computer presentation is live, and the JPEG never touches the
 *    main process's event loop for encoding (the daemon encodes).
 */

import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { getPipItem, onPipClosed, fitPipToContent } from './pipStack';
import { msSinceLastComputerUseAction } from './computerUseActivityClock';
// Static import on purpose: a dynamic import inside the capture tick can leave a
// never-settling promise, which pins `inFlight` and silently freezes the pump.
import { computerUseManager } from '../tools/computerUseManager';

/**
 * Cadence for the desktop pump. Deliberately modest: the pump and the agent's
 * own automation share ONE Swift daemon, and a fast screenshot loop starves the
 * AX traversals the agent depends on. 3fps still reads as live.
 */
const COMPUTER_FPS = 3;
/**
 * Right after an action the agent is doing its own (often heavy) daemon work.
 * Skip captures inside this window so watching never slows down the actual task.
 */
const YIELD_TO_ACTION_MS = 1_200;
const COMPUTER_MAX_WIDTH = 1024;
const COMPUTER_QUALITY = 0.5;

interface ComputerPump {
    timer: NodeJS.Timeout;
    latest?: string;
    outPath: string;
    inFlight: boolean;
    inFlightSince?: number;
    /** Agent pointer position reported with the latest frame. */
    cursor?: { x: number; y: number };
    /** Consecutive capture failures — drives rate-limited logging. */
    failures?: number;
}

/** A single capture must never outlive this — past it the tick is abandoned. */
const CAPTURE_WATCHDOG_MS = 4_000;

const computerPumps = new Map<string, ComputerPump>();

function pumpOutPath(itemId: string): string {
    const safe = itemId.replace(/[^a-zA-Z0-9_-]+/g, '_');
    return path.join(os.tmpdir(), `alma-pip-${safe}.jpg`);
}

/**
 * Start (idempotent) the capture pump backing a `computer` presentation.
 *
 * Scope follows the operated unit, the way Codex scopes a browser presentation
 * to the tab being driven: when the agent is working inside a specific app, the
 * pump captures THAT APP'S window (`shot` with bundle/pid). The whole display is
 * only captured when no app is targeted yet, or when the app has no capturable
 * window (minimized, agent working across apps). Besides matching what the user
 * actually wants to watch, this keeps the rest of their desktop out of the mirror.
 */
export function ensureComputerPump(itemId: string, displayId?: number): void {
    if (computerPumps.has(itemId)) return;
    const outPath = pumpOutPath(itemId);
    const pump: ComputerPump = {
        outPath,
        inFlight: false,
        timer: setInterval(
            async () => {
                // Never queue captures — drop frames instead. The watchdog below
                // makes sure a wedged capture can't pin this flag forever
                // (that failure mode freezes the PIP with no error at all).
                if (pump.inFlight) {
                    if (Date.now() - (pump.inFlightSince ?? 0) > CAPTURE_WATCHDOG_MS) {
                        console.warn('[PIP] desktop capture wedged past watchdog — dropping it and retrying');
                        pump.inFlight = false;
                    }
                    return;
                }
                // Yield the daemon to the agent's own action; the panel simply
                // holds its last frame for a beat.
                if (msSinceLastComputerUseAction() < YIELD_TO_ACTION_MS) return;
                pump.inFlight = true;
                pump.inFlightSince = Date.now();
                try {
                    // Re-read the target every tick: the agent can switch apps
                    // mid-session and the mirror must follow it.
                    const item = getPipItem(itemId);
                    const bundle = item?.targetBundle;
                    const pid = item?.targetPid;
                    let shot: { width: number; height: number; data?: string; cursor?: { x: number; y: number } } | null = null;
                    if (bundle || typeof pid === 'number') {
                        try {
                            shot = await computerUseManager.shot({
                                out: outPath,
                                max_width: COMPUTER_MAX_WIDTH,
                                ...(bundle ? { bundle } : {}),
                                ...(typeof pid === 'number' ? { pid } : {}),
                            });
                        } catch {
                            // No capturable window right now (minimized, just
                            // launched, no windows) — fall back to the display so
                            // the panel keeps showing something truthful.
                            shot = null;
                        }
                    }
                    if (!shot) {
                        shot = await computerUseManager.shotDisplay({
                            out: outPath,
                            max_width: COMPUTER_MAX_WIDTH,
                            quality: COMPUTER_QUALITY,
                            inline: true,
                            ...(typeof displayId === 'number' ? { display_id: displayId } : {}),
                        });
                    }
                    // Reshape the panel to the source's aspect once — an ultrawide
                    // desktop (or a tall app window) letterboxed into the default
                    // box is unreadable.
                    fitPipToContent(itemId, shot.width, shot.height);
                    // The agent's pointer is drawn INSIDE this panel rather than
                    // on the user's desktop — see ActionCursor.swift.
                    pump.cursor = shot.cursor;
                    pump.latest = shot.data ?? (await fs.promises.readFile(outPath)).toString('base64');
                    pump.failures = 0;
                } catch (err) {
                    // A capture can fail transiently (screen locked, permission
                    // revoked mid-session) — keep the last good frame and retry.
                    // But NEVER fail silently: a permanently broken pump renders
                    // as an unexplained empty PIP. Log the first failure and then
                    // every ~5s so the cause is always in the log.
                    pump.failures = (pump.failures ?? 0) + 1;
                    if (pump.failures === 1 || pump.failures % (COMPUTER_FPS * 5) === 0) {
                        console.warn(`[PIP] desktop capture failed (${pump.failures}x): ${err instanceof Error ? err.message : String(err)}`);
                    }
                } finally {
                    pump.inFlight = false;
                }
            },
            Math.round(1000 / COMPUTER_FPS)
        ),
    };
    computerPumps.set(itemId, pump);
}

export function stopComputerPump(itemId: string): void {
    const pump = computerPumps.get(itemId);
    if (!pump) return;
    clearInterval(pump.timer);
    computerPumps.delete(itemId);
    try {
        fs.unlinkSync(pump.outPath);
    } catch {
        // best effort
    }
}

export function stopAllComputerPumps(): void {
    for (const id of [...computerPumps.keys()]) stopComputerPump(id);
}

// A closed panel must not leave a capture pump running.
onPipClosed(() => stopAllComputerPumps());

export interface PipFrame {
    success: boolean;
    image_base64?: string;
    /** Where the agent last acted, as 0…1 fractions of this frame. */
    cursor?: { x: number; y: number };
    url?: string;
    title?: string;
    error?: string;
}

/** Resolve the current frame for a presentation. Called by `/api/pip/frame`. */
export async function pipFrameFor(itemId: string): Promise<PipFrame> {
    const item = getPipItem(itemId);
    if (!item) return { success: false, error: 'No such PIP item' };

    if (item.kind === 'computer') {
        ensureComputerPump(item.id, item.displayId);
        const pump = computerPumps.get(item.id);
        if (pump?.latest) return { success: true, image_base64: pump.latest, title: item.label, cursor: pump.cursor };
        return { success: false, error: 'Waiting for the first desktop frame' };
    }

    const { iabManager } = await import('../tools/iabManager');
    const frame = await iabManager.pipFrame(item.workspace);
    // The browser source reports no dimensions, so read them off the JPEG —
    // otherwise a page keeps whatever aspect the previous source left behind.
    if (frame.success && frame.image_base64) {
        const size = jpegSize(frame.image_base64);
        if (size) fitPipToContent(item.id, size.width, size.height);
    }
    return frame;
}

/**
 * Width/height from a JPEG's first SOF marker. Only the header is decoded (a few
 * hundred bytes), never the image — this runs on the PIP's poll path.
 */
function jpegSize(base64: string): { width: number; height: number } | null {
    try {
        const buf = Buffer.from(base64.slice(0, 8192), 'base64');
        if (buf[0] !== 0xff || buf[1] !== 0xd8) return null;
        let i = 2;
        while (i + 9 < buf.length) {
            if (buf[i] !== 0xff) {
                i++;
                continue;
            }
            const marker = buf[i + 1];
            // SOF0..SOF15, skipping the non-frame markers in that range.
            if (marker >= 0xc0 && marker <= 0xcf && marker !== 0xc4 && marker !== 0xc8 && marker !== 0xcc) {
                return { height: buf.readUInt16BE(i + 5), width: buf.readUInt16BE(i + 7) };
            }
            i += 2 + buf.readUInt16BE(i + 2);
        }
    } catch {
        // malformed / truncated header — leave the panel as it is
    }
    return null;
}
