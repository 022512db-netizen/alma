// chromeProfileImporter — reuse a Chromium-family browser's login state in the
// in-app preview browser, the way Codex/ChatGPT's "open browser" side panel does.
//
// Codex ships a patched Electron whose native `electron_browser_owl_profile_importer`
// binding reuses Chromium's own os_crypt to read another browser's cookies (behind
// the "Chrome Safe Storage" Keychain item) and writes them into the Owl browser's
// `persist:codex-browser-*` session partition. We run stock Electron, so we can't
// use that linked binding — instead we reproduce the exact scheme in userland:
//
//   1. Discover Chromium-family profiles on disk (Local State → profile.info_cache).
//   2. macOS: read the "<Browser> Safe Storage" password from the login Keychain
//      (`security find-generic-password`), derive the AES key via
//      PBKDF2-HMAC-SHA1(pw, "saltysalt", 1003, 16).
//   3. Read the profile's Cookies SQLite DB, decrypt each `v10` value with
//      AES-128-CBC (IV = 16 spaces), strip the SHA256(host_key) prefix that
//      Chrome >= v130 prepends, and inject into a target Electron session
//      partition via `session.cookies.set`.
//
// Passwords are intentionally not imported: an Electron <webview> has no password
// store to autofill from, so cookies are what actually restore "logged-in" state.
//
// Only macOS is implemented today (the Codex feature is macOS-first and the user
// base is macOS); the catalog + flow are structured so Windows/Linux key
// providers can be dropped in later.

import { execFile } from 'child_process';
import crypto from 'crypto';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { promisify } from 'util';
import { app, session } from '../headless/electron-shim';
import Database from 'better-sqlite3';

const execFileAsync = promisify(execFile);

// The session partition the preview <webview> runs in. Imported cookies land
// here so the browser reuses the source profile's logins. Mirrors Codex's
// single `persist:codex-browser-app` partition.
export const PREVIEW_BROWSER_PARTITION = 'persist:alma-browser';

export interface ImportableProfile {
    // Stable id: `${source}:${profileDirectoryName}` — what the renderer passes back.
    id: string;
    source: string; // catalog key, e.g. 'chrome' | 'edge' | 'brave' | 'arc' | 'chromium'
    appName: string; // human name, e.g. 'Google Chrome'
    profileName: string; // display name from Local State (e.g. 'Work', 'Person 1')
    profileDirectoryName: string; // on-disk dir, e.g. 'Default' | 'Profile 1'
    profilePath: string; // absolute path to the profile directory
    rootPath: string; // absolute path to the browser user-data dir
    hasCookies: boolean;
    gaiaName?: string; // signed-in account display name, if any
    userName?: string; // signed-in account email, if any
}

export interface ImportProfileOptions {
    source: string;
    profilePath: string;
    // Optional privacy filter: only import cookies whose host_key ends with one
    // of these domains (leading dot ignored). Empty/undefined = import all.
    cookieDomainAllowlist?: string[];
    // Defaults to PREVIEW_BROWSER_PARTITION.
    targetPartition?: string;
}

export interface ImportResult {
    success: boolean;
    error?: string;
    discovered: number; // cookies read from the source DB
    imported: number; // cookies successfully written to the target session
    skippedInvalid: number; // rows we couldn't decrypt / were malformed
    failed: number; // rows that threw on cookies.set
}

// Chromium-family browser catalog (macOS). Every entry shares the same on-disk
// layout and cookie-encryption scheme; only the user-data root and the Keychain
// "Safe Storage" service/account differ.
interface BrowserCatalogEntry {
    source: string;
    appName: string;
    // Relative to ~/Library/Application Support
    userDataSubpath: string;
    keychainService: string;
    keychainAccount: string;
}

const MAC_CATALOG: BrowserCatalogEntry[] = [
    { source: 'chrome', appName: 'Google Chrome', userDataSubpath: 'Google/Chrome', keychainService: 'Chrome Safe Storage', keychainAccount: 'Chrome' },
    {
        source: 'chrome-beta',
        appName: 'Google Chrome Beta',
        userDataSubpath: 'Google/Chrome Beta',
        keychainService: 'Chrome Safe Storage',
        keychainAccount: 'Chrome',
    },
    {
        source: 'chrome-canary',
        appName: 'Google Chrome Canary',
        userDataSubpath: 'Google/Chrome Canary',
        keychainService: 'Chromium Safe Storage',
        keychainAccount: 'Chromium',
    },
    { source: 'chromium', appName: 'Chromium', userDataSubpath: 'Chromium', keychainService: 'Chromium Safe Storage', keychainAccount: 'Chromium' },
    {
        source: 'edge',
        appName: 'Microsoft Edge',
        userDataSubpath: 'Microsoft Edge',
        keychainService: 'Microsoft Edge Safe Storage',
        keychainAccount: 'Microsoft Edge',
    },
    { source: 'brave', appName: 'Brave', userDataSubpath: 'BraveSoftware/Brave-Browser', keychainService: 'Brave Safe Storage', keychainAccount: 'Brave' },
    { source: 'arc', appName: 'Arc', userDataSubpath: 'Arc/User Data', keychainService: 'Arc Safe Storage', keychainAccount: 'Arc' },
    { source: 'vivaldi', appName: 'Vivaldi', userDataSubpath: 'Vivaldi', keychainService: 'Vivaldi Safe Storage', keychainAccount: 'Vivaldi' },
];

function catalogFor(source: string): BrowserCatalogEntry | undefined {
    return MAC_CATALOG.find(c => c.source === source);
}

function macUserDataRoot(entry: BrowserCatalogEntry): string {
    return path.join(os.homedir(), 'Library', 'Application Support', entry.userDataSubpath);
}

// Cookies live at <profile>/Network/Cookies (newer) or <profile>/Cookies (older).
function cookieDbPath(profilePath: string): string | null {
    const network = path.join(profilePath, 'Network', 'Cookies');
    if (fs.existsSync(network)) return network;
    const legacy = path.join(profilePath, 'Cookies');
    if (fs.existsSync(legacy)) return legacy;
    return null;
}

interface LocalStateInfoCacheEntry {
    name?: string;
    user_name?: string;
    gaia_name?: string;
}

/** Discover importable profiles across all installed Chromium-family browsers. */
export async function listImportableProfiles(): Promise<ImportableProfile[]> {
    if (process.platform !== 'darwin') return [];
    const out: ImportableProfile[] = [];

    for (const entry of MAC_CATALOG) {
        const rootPath = macUserDataRoot(entry);
        const localStatePath = path.join(rootPath, 'Local State');
        if (!fs.existsSync(localStatePath)) continue;

        // Read Local State for per-profile display names / signed-in account.
        let infoCache: Record<string, LocalStateInfoCacheEntry> = {};
        try {
            const raw = JSON.parse(fs.readFileSync(localStatePath, 'utf8'));
            infoCache = raw?.profile?.info_cache ?? {};
        } catch {
            // Corrupt Local State — still try to enumerate profile dirs below.
        }

        // Enumerate on-disk profile directories. Chrome uses 'Default' + 'Profile N';
        // fall back to whatever info_cache lists.
        const dirNames = new Set<string>(Object.keys(infoCache));
        try {
            for (const name of fs.readdirSync(rootPath)) {
                if (name === 'Default' || /^Profile \d+$/.test(name)) dirNames.add(name);
            }
        } catch {
            // unreadable root — skip
        }

        for (const dir of dirNames) {
            const profilePath = path.join(rootPath, dir);
            if (!fs.existsSync(profilePath)) continue;
            const cookieDb = cookieDbPath(profilePath);
            if (!cookieDb) continue; // no cookies → nothing to reuse
            const info = infoCache[dir] ?? {};
            out.push({
                id: `${entry.source}:${dir}`,
                source: entry.source,
                appName: entry.appName,
                profileName: info.name || dir,
                profileDirectoryName: dir,
                profilePath,
                rootPath,
                hasCookies: true,
                gaiaName: info.gaia_name || undefined,
                userName: info.user_name || undefined,
            });
        }
    }

    return out;
}

// Cache derived AES keys per keychain service for the process lifetime so we
// only trigger the one-time Keychain access prompt once per browser.
const keyCache = new Map<string, Buffer>();

/** macOS: fetch the "<Browser> Safe Storage" password and derive the AES-128 key. */
async function deriveMacKey(entry: BrowserCatalogEntry): Promise<Buffer> {
    const cached = keyCache.get(entry.keychainService);
    if (cached) return cached;

    let password: string | null = null;
    // Prefer service+account; fall back to service-only (accounts vary by build).
    for (const args of [
        ['find-generic-password', '-w', '-s', entry.keychainService, '-a', entry.keychainAccount],
        ['find-generic-password', '-w', '-s', entry.keychainService],
    ]) {
        try {
            const { stdout } = await execFileAsync('security', args, { timeout: 15_000 });
            password = stdout.trim();
            if (password) break;
        } catch {
            // try next form
        }
    }
    if (!password) {
        throw new Error(
            `Could not read "${entry.keychainService}" from your login Keychain. Grant access when macOS prompts, or make sure ${entry.appName} is installed and has been run at least once.`
        );
    }

    const key = crypto.pbkdf2Sync(password, 'saltysalt', 1003, 16, 'sha1');
    keyCache.set(entry.keychainService, key);
    return key;
}

// AES-128-CBC decrypt a Chrome `v10`/`v11` cookie value. Returns null on failure.
function decryptCookieValue(encrypted: Buffer, key: Buffer, hostKey: string): string | null {
    try {
        if (encrypted.length === 0) return '';
        const prefix = encrypted.subarray(0, 3).toString('latin1');
        if (prefix !== 'v10' && prefix !== 'v11') {
            // Unencrypted (rare) — the plaintext is in the `value` column instead.
            return null;
        }
        const iv = Buffer.alloc(16, 0x20); // 16 spaces
        const decipher = crypto.createDecipheriv('aes-128-cbc', key, iv);
        decipher.setAutoPadding(true);
        let plaintext = Buffer.concat([decipher.update(encrypted.subarray(3)), decipher.final()]);
        // Chrome >= v130 prepends a 32-byte SHA256(host_key) domain-bound hash.
        if (plaintext.length >= 32) {
            const domainHash = crypto.createHash('sha256').update(hostKey).digest();
            if (plaintext.subarray(0, 32).equals(domainHash)) {
                plaintext = plaintext.subarray(32);
            }
        }
        return plaintext.toString('utf8');
    } catch {
        return null;
    }
}

interface RawCookieRow {
    host_key: string;
    name: string;
    value: string;
    encrypted_value: Buffer;
    path: string;
    expires_utc: number;
    is_secure: number;
    is_httponly: number;
    samesite: number;
}

// Chrome samesite ints → Electron Cookie.sameSite.
function mapSameSite(v: number): 'unspecified' | 'no_restriction' | 'lax' | 'strict' {
    switch (v) {
        case 0:
            return 'no_restriction';
        case 1:
            return 'lax';
        case 2:
            return 'strict';
        default:
            return 'unspecified';
    }
}

// Chrome stores expires_utc in microseconds since 1601-01-01. Convert to Unix
// seconds; 0 (or non-persistent) → undefined (session cookie).
const WINDOWS_EPOCH_TO_UNIX_MICROS = 11_644_473_600_000_000;
function chromeTimeToUnixSeconds(expiresUtc: number): number | undefined {
    if (!expiresUtc || expiresUtc <= 0) return undefined;
    const unixMicros = expiresUtc - WINDOWS_EPOCH_TO_UNIX_MICROS;
    if (unixMicros <= 0) return undefined;
    return Math.floor(unixMicros / 1_000_000);
}

function normalizeAllowlist(list?: string[]): string[] {
    return (list ?? []).map(d => d.trim().replace(/^\./, '').toLowerCase()).filter(Boolean);
}

function hostAllowed(hostKey: string, allow: string[]): boolean {
    if (allow.length === 0) return true;
    const host = hostKey.replace(/^\./, '').toLowerCase();
    return allow.some(d => host === d || host.endsWith(`.${d}`));
}

/**
 * Import cookies from a source browser profile into the target Electron session
 * partition. On first use per browser, macOS shows a one-time Keychain prompt.
 */
export async function importProfile(opts: ImportProfileOptions): Promise<ImportResult> {
    const result: ImportResult = { success: false, discovered: 0, imported: 0, skippedInvalid: 0, failed: 0 };

    if (process.platform !== 'darwin') {
        result.error = 'Importing a browser profile is currently supported on macOS only.';
        return result;
    }

    const entry = catalogFor(opts.source);
    if (!entry) {
        result.error = `Unknown browser source: ${opts.source}`;
        return result;
    }
    const cookieDb = cookieDbPath(opts.profilePath);
    if (!cookieDb) {
        result.error = 'This profile has no cookie database (nothing to import).';
        return result;
    }

    let key: Buffer;
    try {
        key = await deriveMacKey(entry);
    } catch (e) {
        result.error = e instanceof Error ? e.message : String(e);
        return result;
    }

    // Chrome keeps the Cookies DB open (WAL); copy it so we always get a clean,
    // lock-free read even while the source browser is running.
    const tmpDb = path.join(app.getPath('temp'), `alma-cookie-import-${process.pid}-${entry.source}.db`);
    let rows: RawCookieRow[];
    try {
        fs.copyFileSync(cookieDb, tmpDb);
        // WAL sidecars, if present, carry recent writes — copy them too (best effort).
        for (const suffix of ['-wal', '-shm']) {
            const side = cookieDb + suffix;
            if (fs.existsSync(side)) {
                try {
                    fs.copyFileSync(side, tmpDb + suffix);
                } catch {
                    // best effort
                }
            }
        }
        const db = new Database(tmpDb, { readonly: true, fileMustExist: true });
        try {
            rows = db
                .prepare('SELECT host_key, name, value, encrypted_value, path, expires_utc, is_secure, is_httponly, samesite FROM cookies')
                .all() as RawCookieRow[];
        } finally {
            db.close();
        }
    } catch (e) {
        result.error = `Failed to read cookies: ${e instanceof Error ? e.message : String(e)}`;
        return result;
    } finally {
        for (const suffix of ['', '-wal', '-shm']) {
            try {
                fs.rmSync(tmpDb + suffix, { force: true });
            } catch {
                // best effort
            }
        }
    }

    const allow = normalizeAllowlist(opts.cookieDomainAllowlist);
    const targetSession = session.fromPartition(opts.targetPartition || PREVIEW_BROWSER_PARTITION);

    for (const row of rows) {
        if (!hostAllowed(row.host_key, allow)) continue;
        result.discovered++;

        let value: string | null;
        if (row.encrypted_value && row.encrypted_value.length > 0) {
            value = decryptCookieValue(row.encrypted_value, key, row.host_key);
            if (value === null) value = row.value || '';
        } else {
            value = row.value || '';
        }
        if (!row.name || !row.host_key) {
            result.skippedInvalid++;
            continue;
        }

        const secure = row.is_secure === 1;
        // host_key may be a domain (.example.com) or a host; build a matching URL.
        const bareHost = row.host_key.replace(/^\./, '');
        const url = `${secure ? 'https' : 'http'}://${bareHost}${row.path || '/'}`;
        try {
            await targetSession.cookies.set({
                url,
                name: row.name,
                value,
                // Only set domain for domain cookies (leading dot); host-only
                // cookies omit it so Electron scopes them to the exact host.
                ...(row.host_key.startsWith('.') ? { domain: row.host_key } : {}),
                path: row.path || '/',
                secure,
                httpOnly: row.is_httponly === 1,
                expirationDate: chromeTimeToUnixSeconds(row.expires_utc),
                sameSite: mapSameSite(row.samesite),
            });
            result.imported++;
        } catch {
            result.failed++;
        }
    }

    result.success = true;
    return result;
}

export interface HistoryEntry {
    url: string;
    title: string;
    visitCount: number;
    lastVisit?: number; // unix seconds
}

export interface ListHistoryOptions {
    source: string;
    profilePath: string;
    limit?: number;
    // Optional case-insensitive substring filter over url + title.
    query?: string;
}

/**
 * Read a browser profile's browsing history (the `urls` table of the History
 * SQLite DB). Not encrypted — no Keychain prompt. Mirrors Codex
 * `browser.user.history()`.
 */
export async function listHistory(opts: ListHistoryOptions): Promise<{ success: boolean; error?: string; entries: HistoryEntry[] }> {
    if (process.platform !== 'darwin') {
        return { success: false, error: 'Reading browser history is currently supported on macOS only.', entries: [] };
    }
    if (!catalogFor(opts.source)) {
        return { success: false, error: `Unknown browser source: ${opts.source}`, entries: [] };
    }
    if (typeof opts.profilePath !== 'string' || !opts.profilePath) {
        return { success: false, error: 'profilePath is required', entries: [] };
    }
    const historyDb = path.join(opts.profilePath, 'History');
    if (!fs.existsSync(historyDb)) {
        return { success: false, error: 'This profile has no History database.', entries: [] };
    }

    const limit = Math.min(Math.max(opts.limit ?? 200, 1), 5000);
    const tmpDb = path.join(app.getPath('temp'), `alma-history-${process.pid}-${opts.source}.db`);
    try {
        fs.copyFileSync(historyDb, tmpDb);
        for (const suffix of ['-wal', '-shm']) {
            const side = historyDb + suffix;
            if (fs.existsSync(side)) {
                try {
                    fs.copyFileSync(side, tmpDb + suffix);
                } catch {
                    // best effort
                }
            }
        }
        const db = new Database(tmpDb, { readonly: true, fileMustExist: true });
        try {
            const where = opts.query ? 'WHERE url LIKE ? OR title LIKE ?' : '';
            const params: unknown[] = opts.query ? [`%${opts.query}%`, `%${opts.query}%`] : [];
            const rows = db
                .prepare(`SELECT url, title, visit_count, last_visit_time FROM urls ${where} ORDER BY last_visit_time DESC LIMIT ?`)
                .all(...params, limit) as Array<{ url: string; title: string; visit_count: number; last_visit_time: number }>;
            const entries: HistoryEntry[] = rows.map(r => ({
                url: r.url,
                title: r.title || '',
                visitCount: r.visit_count,
                lastVisit: chromeTimeToUnixSeconds(r.last_visit_time),
            }));
            return { success: true, entries };
        } finally {
            db.close();
        }
    } catch (e) {
        return { success: false, error: `Failed to read history: ${e instanceof Error ? e.message : String(e)}`, entries: [] };
    } finally {
        for (const suffix of ['', '-wal', '-shm']) {
            try {
                fs.rmSync(tmpDb + suffix, { force: true });
            } catch {
                // best effort
            }
        }
    }
}
