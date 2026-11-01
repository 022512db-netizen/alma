/**
 * What simulator-live.ts's socket needs from a device behind it — an iOS
 * simulator or an Android emulator — and the bits of input handling both
 * share. Imports nothing, so either driver can use it without a cycle.
 */

// A phone's screen is ~1300 px tall at most once the simulator fills it;
// a tablet's longer edge gets the same budget.
export const JPEG_MAX_EDGE = 1400;
export const JPEG_QUALITY = 0.7;
export const MAX_FPS = 60;
export const TEXT_MAX_CHARS = 64 * 1024;

/** An iOS simulator's UDID, or `android:<avd name>` for an Android emulator. */
export const SIMULATOR_ID = /^(?:[0-9A-Fa-f-]{36}|android:[A-Za-z0-9._-]{1,128})$/;

/** What a driver reports back to the socket. */
export interface SimulatorDriverEvents {
    /** A JPEG of the screen, sized in pixels. */
    frame(jpeg: Buffer, width: number, height: number): void;
    status(state: 'booting' | 'waiting' | 'live' | 'gone' | 'error', extra?: { error?: string }): void;
    /** The screen in points (iOS) or density-independent pixels (Android), and in frame pixels. */
    viewport(v: { width: number; height: number; pixelWidth: number; pixelHeight: number }): void;
    name(name: string): void;
    error(message: string): void;
}

/** One simulator or emulator behind the socket: boots it, reads its screen, takes its input. */
export interface SimulatorDriver {
    open(quality: number): void;
    /** The JPEG quality changed (the picture now goes through H.264, or no longer does). */
    setQuality(quality: number): void;
    /** A client message the socket layer did not handle itself (touch, button, key, text, …). */
    input(msg: Record<string, unknown>): void;
    /** Resend the current screen, for a client whose stills stopped. */
    requestFrame(): void;
    close(): void;
}

// ---- input helpers, shared by the drivers ----

export const num = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : 0);
export const frac = (v: unknown) => Math.min(1, Math.max(0, num(v)));
export const phaseOf = (v: unknown): 'down' | 'up' | 'move' | 'press' => (v === 'down' || v === 'up' || v === 'move' ? v : 'press');
/** HID modifier usages (224…231) from a client's `mods`. */
export const modsOf = (v: unknown): number[] => (Array.isArray(v) ? v.filter((m): m is number => typeof m === 'number' && m >= 224 && m <= 231) : []);
