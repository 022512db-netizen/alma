/**
 * Antigravity quota (`agy usage`): what is left of each model group's
 * five-hour and weekly limits, shown under an agy ACP provider in
 * Settings → Providers, as Claude Pro/Max shows its quota (Discord: GuanM).
 *
 * `agy usage` prints one tab-separated row per limit:
 *   Gemini Models\tWeekly Limit Remaining\t95%\t2026-12-08T08:24:50Z
 * A limit never touched resets at the epoch; that time is left out.
 */

import { execFile } from 'node:child_process';
import { augmentedAcpPath, resolveAgyCliPath } from './acp-launch';

export interface AgyUsageWindow {
    /** The model group, e.g. "Gemini Models". */
    group: string;
    /** "fiveHour" | "weekly", or the row's own label when agy adds another. */
    window: string;
    /** Percent left, 0–100. */
    remaining: number;
    /** ISO time the window resets, absent when agy has none. */
    resetsAt?: string;
}

export function parseAgyUsage(out: string): AgyUsageWindow[] {
    const rows: AgyUsageWindow[] = [];
    for (const line of out.split(/\r?\n/)) {
        const cols = line.split('\t').map(c => c.trim());
        if (cols.length < 3) continue;
        const pct = /^(\d+(?:\.\d+)?)\s*%$/.exec(cols[2]);
        if (!pct || !cols[0]) continue;
        const label = cols[1];
        const window = /five\s*hour|5\s*h/i.test(label) ? 'fiveHour' : /week/i.test(label) ? 'weekly' : label;
        const row: AgyUsageWindow = { group: cols[0], window, remaining: Math.max(0, Math.min(100, Number(pct[1]))) };
        const t = cols[3] ? Date.parse(cols[3]) : NaN;
        if (Number.isFinite(t) && t > 0) row.resetsAt = new Date(t).toISOString();
        rows.push(row);
    }
    return rows;
}

/**
 * Runs `agy usage`; rejects when agy is missing or prints no quota.
 *
 * AGY_CLI_DISABLE_AUTO_UPDATE: when its last update check is over 15
 * minutes old, agy spawns a background updater that opens a console
 * window of its own on Windows (windowsHide can't reach it), so opening an
 * Antigravity provider in Settings flashed a window (X: @Xezn_w). Chat
 * sessions (`agy acp`) still update.
 */
export function readAgyUsage(timeoutMs = 20_000): Promise<AgyUsageWindow[]> {
    const { key, value } = augmentedAcpPath();
    const bin = resolveAgyCliPath(value);
    if (!bin) return Promise.reject(new Error('agy is not installed'));
    return new Promise((resolve, reject) => {
        execFile(bin, ['usage'], { timeout: timeoutMs, windowsHide: true, env: { ...process.env, [key]: value, AGY_CLI_DISABLE_AUTO_UPDATE: 'true' } }, (err, stdout, stderr) => {
            const rows = parseAgyUsage(String(stdout ?? ''));
            if (rows.length) return resolve(rows);
            const why = String(stderr ?? '').trim().split('\n').pop() || (err instanceof Error ? err.message : 'no quota in agy usage');
            reject(new Error(why));
        });
    });
}
