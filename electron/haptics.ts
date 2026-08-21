import { spawn, type ChildProcess } from 'child_process';
import path from 'path';
import { existsSync } from 'fs';
import { fileURLToPath } from 'url';
import { app, ipcMain } from 'electron';

/**
 * Trackpad haptic feedback (macOS only).
 *
 * Electron has no NSHapticFeedbackManager binding, so a tiny Swift helper
 * (haptictool/) stays resident and performs one haptic tick per stdin line.
 * The renderer fires ticks via the `haptics:tick` IPC channel — fire-and-forget
 * `send`, not `invoke`, because a detent tick that arrives late is worse than
 * one that is dropped.
 *
 * On non-macOS platforms, machines without a Force Touch trackpad, or when the
 * helper is missing, every call is a silent no-op — haptics are garnish and
 * must never surface an error.
 */

// A tick is a SEQUENCE: comma-separated pulse names and integer delays (ms),
// e.g. "strong" or "weak,30,strong". generic/alignment/level are sanctioned
// NSHapticFeedbackManager patterns (subtle); weak/medium/strong drive the
// private MTActuator waveforms and fall back to the closest sanctioned
// pattern inside the helper. Sequences are validated token-by-token so the
// renderer can never smuggle arbitrary bytes into the helper's stdin.
const SEQUENCE_TOKEN = /^(generic|alignment|level|weak|medium|strong|\d{1,3})$/;

export function isValidHapticSequence(sequence: string): boolean {
    return sequence.length > 0 && sequence.length <= 64 && sequence.split(',').every(token => SEQUENCE_TOKEN.test(token));
}

let helper: ChildProcess | null = null;
let lastSpawnFailureAt = 0;

// Dev: ./haptictool/HapticTool.app — built by `pnpm build:haptictool`.
// Packaged: Resources/HapticTool.app — bundled by electron-builder.
function resolveHelperBinary(): string | null {
    const rel = ['HapticTool.app', 'Contents', 'MacOS', 'HapticTool'];
    const candidates: string[] = [];

    if (process.resourcesPath) {
        candidates.push(path.join(process.resourcesPath, ...rel));
    }

    try {
        const selfDir = path.dirname(fileURLToPath(import.meta.url));
        candidates.push(path.join(selfDir, '..', '..', 'haptictool', ...rel), path.join(selfDir, '..', '..', '..', 'haptictool', ...rel));
    } catch {
        // fileURLToPath can throw in some bundling scenarios; ignore.
    }

    try {
        const appRoot = app.getAppPath();
        candidates.push(path.join(appRoot, 'haptictool', ...rel), path.join(appRoot, '..', 'haptictool', ...rel));
    } catch {
        /* app not ready yet during module import */
    }

    for (const p of candidates) {
        if (existsSync(p)) return p;
    }
    return null;
}

function ensureHelper(): ChildProcess | null {
    if (process.platform !== 'darwin') return null;
    if (helper && helper.exitCode === null && !helper.killed) return helper;
    // Don't respawn-storm if the helper is missing or keeps dying.
    if (Date.now() - lastSpawnFailureAt < 30_000) return null;

    const bin = resolveHelperBinary();
    if (!bin) {
        lastSpawnFailureAt = Date.now();
        return null;
    }
    try {
        const child = spawn(bin, [], { stdio: ['pipe', 'ignore', 'ignore'] });
        child.on('exit', () => {
            if (helper === child) helper = null;
        });
        child.on('error', () => {
            if (helper === child) helper = null;
            lastSpawnFailureAt = Date.now();
        });
        helper = child;
        return helper;
    } catch {
        lastSpawnFailureAt = Date.now();
        return null;
    }
}

export function hapticTick(sequence = 'generic'): void {
    const child = ensureHelper();
    if (!child?.stdin?.writable) return;
    try {
        child.stdin.write(`${sequence}\n`);
    } catch {
        /* a dropped tick is fine */
    }
}

export function registerHaptics(): void {
    ipcMain.on('haptics:tick', (_event, sequence?: unknown) => {
        hapticTick(typeof sequence === 'string' && isValidHapticSequence(sequence) ? sequence : 'generic');
    });
    app.on('will-quit', () => {
        try {
            helper?.kill();
        } catch {
            /* already gone */
        }
        helper = null;
    });
}
