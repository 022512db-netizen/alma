/**
 * Browser environments: separate cookie jars / storage for the in-app browser,
 * like Firefox containers. Each environment is its own Electron session
 * partition, so the same site can be signed in to different accounts side by
 * side. The default environment is the partition the browser has always used,
 * so existing sign-ins stay where they are.
 *
 * Shared by the renderer (which picks a tab's <webview> partition) and the
 * main process (which applies proxy settings, clears a deleted environment's
 * data, and lets the agent pick an environment by name).
 */

export const DEFAULT_BROWSER_ENV_ID = 'default';
export const DEFAULT_BROWSER_PARTITION = 'persist:alma-browser';
const ENV_PARTITION_PREFIX = 'persist:alma-browser-env-';

export interface BrowserEnvironment {
    id: string;
    name: string;
    /** One of BROWSER_ENV_COLORS. */
    color: string;
}

/** A restrained palette that reads on light and dark backgrounds. */
export const BROWSER_ENV_COLORS = ['blue', 'green', 'orange', 'red', 'purple', 'pink', 'teal', 'yellow'] as const;
export type BrowserEnvColor = (typeof BROWSER_ENV_COLORS)[number];

export const BROWSER_ENV_COLOR_HEX: Record<BrowserEnvColor, string> = {
    blue: '#3b82f6',
    green: '#22a55b',
    orange: '#f08c2e',
    red: '#e5484d',
    purple: '#8e5cd9',
    pink: '#e2559c',
    teal: '#14a3a3',
    yellow: '#d6a616',
};

export function envColorHex(color: string | undefined): string {
    return BROWSER_ENV_COLOR_HEX[(color as BrowserEnvColor) ?? 'blue'] ?? BROWSER_ENV_COLOR_HEX.blue;
}

const ENV_ID_RE = /^[a-z0-9-]{1,40}$/;

/** The partition a tab in this environment loads in. Unknown or missing ids fall back to the default. */
export function partitionForEnv(envId: string | undefined | null): string {
    if (!envId || envId === DEFAULT_BROWSER_ENV_ID || !ENV_ID_RE.test(envId)) return DEFAULT_BROWSER_PARTITION;
    return ENV_PARTITION_PREFIX + envId;
}

/** Whether a session partition belongs to the in-app browser (any environment). */
export function isBrowserPartition(partition: string): boolean {
    return partition === DEFAULT_BROWSER_PARTITION || partition.startsWith(ENV_PARTITION_PREFIX);
}

/** Sanitizes whatever settings hold into a usable list (drops bad rows, duplicate ids and names). */
export function normalizeBrowserEnvironments(raw: unknown): BrowserEnvironment[] {
    if (!Array.isArray(raw)) return [];
    const out: BrowserEnvironment[] = [];
    const ids = new Set<string>([DEFAULT_BROWSER_ENV_ID]);
    const names = new Set<string>();
    for (const row of raw) {
        if (!row || typeof row !== 'object') continue;
        const { id, name, color } = row as Record<string, unknown>;
        if (typeof id !== 'string' || !ENV_ID_RE.test(id) || ids.has(id)) continue;
        const trimmed = typeof name === 'string' ? name.trim().slice(0, 40) : '';
        if (!trimmed || names.has(trimmed.toLowerCase())) continue;
        ids.add(id);
        names.add(trimmed.toLowerCase());
        out.push({ id, name: trimmed, color: typeof color === 'string' && color in BROWSER_ENV_COLOR_HEX ? color : 'blue' });
    }
    return out;
}

/** Finds an environment by id or (case-insensitive) name. `default` names the default environment. */
export function findBrowserEnvironment(envs: BrowserEnvironment[], idOrName: string): BrowserEnvironment | 'default' | null {
    const key = idOrName.trim().toLowerCase();
    if (!key || key === DEFAULT_BROWSER_ENV_ID) return 'default';
    return envs.find(e => e.id === key) ?? envs.find(e => e.name.toLowerCase() === key) ?? null;
}

/** A fresh id that is not in use. */
export function makeBrowserEnvId(envs: BrowserEnvironment[]): string {
    for (;;) {
        const id = Math.random().toString(36).slice(2, 10);
        if (!envs.some(e => e.id === id)) return id;
    }
}

/** The next color not yet taken, cycling once every color is used. */
export function nextBrowserEnvColor(envs: BrowserEnvironment[]): BrowserEnvColor {
    const used = new Set(envs.map(e => e.color));
    return BROWSER_ENV_COLORS.find(c => !used.has(c)) ?? BROWSER_ENV_COLORS[envs.length % BROWSER_ENV_COLORS.length];
}
