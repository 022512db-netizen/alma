/**
 * The tool cookie jar of the headless server (desktop-native).
 *
 * In Electron, WebFetch/WebSearch run in the `persist:alma-browser`
 * partition, and main.ts copies the sign-in windows' cookies into it
 * (syncAllCookiesToToolSessions) and imports/exports/clears Xiaohongshu's
 * (xiaohongshu-*-cookies). The headless server has no Electron session:
 * the native app owns the web views and the sign-in windows, so it pushes
 * their cookies here, and headless WebFetch sends the matching ones.
 *
 * Cookies use the cookie-editor.com shape main.ts exports. The jar is
 * persisted to <userData>/tool-cookies.json (0600).
 */
import { app } from './headless/electron-shim';
import type { Express, Request } from 'express';
import fs from 'node:fs';
import path from 'node:path';

export interface ToolCookie {
    name: string;
    value: string;
    domain: string;
    path: string;
    secure: boolean;
    httpOnly: boolean;
    hostOnly?: boolean;
    /** Seconds since the epoch; absent for a session cookie. */
    expirationDate?: number;
    sameSite?: 'no_restriction' | 'lax' | 'strict' | 'unspecified';
}

const bare = (d: string) => (d.startsWith('.') ? d.substring(1) : d).toLowerCase();

/** Electron's cookies.get({domain}): the domain itself and its subdomains. */
export const cookieDomainMatches = (cookieDomain: string, filter: string): boolean => {
    const d = bare(cookieDomain);
    const f = bare(filter);
    return d === f || d.endsWith('.' + f);
};

const keyOf = (c: ToolCookie) => `${c.name}\u0000${bare(c.domain)}\u0000${c.path || '/'}`;

class ToolCookieJar {
    private cookies: ToolCookie[] | null = null;

    private file(): string {
        const dir = app?.getPath ? app.getPath('userData') : process.cwd();
        return path.join(dir, 'tool-cookies.json');
    }

    private load(): ToolCookie[] {
        if (this.cookies) return this.cookies;
        try {
            const parsed = JSON.parse(fs.readFileSync(this.file(), 'utf8'));
            this.cookies = Array.isArray(parsed) ? parsed : [];
        } catch {
            this.cookies = [];
        }
        const now = Date.now() / 1000;
        this.cookies = this.cookies.filter(c => !c.expirationDate || c.expirationDate > now);
        return this.cookies;
    }

    private save(): void {
        try {
            fs.mkdirSync(path.dirname(this.file()), { recursive: true });
            fs.writeFileSync(this.file(), JSON.stringify(this.cookies ?? []), { mode: 0o600 });
        } catch (e) {
            console.error('[ToolCookies] Failed to save:', e);
        }
    }

    /**
     * Drops the in-memory jar: the next use reads tool-cookies.json again.
     * The Go server owns the file when it serves /api/tool-cookies and calls
     * this after each write (registerToolCookieGoBridge).
     */
    invalidate(): void {
        this.cookies = null;
    }

    list(domain?: string): ToolCookie[] {
        const all = this.load();
        return domain ? all.filter(c => cookieDomainMatches(c.domain, domain)) : [...all];
    }

    /** Upserts by name/domain/path; skips what main.ts's import skips. */
    set(input: unknown[]): number {
        const all = this.load();
        const index = new Map(all.map((c, i) => [keyOf(c), i]));
        let count = 0;
        for (const raw of input) {
            const c = raw as Partial<ToolCookie>;
            if (!c || !c.name || c.value === undefined || !c.domain) continue;
            const sameSite = c.sameSite === 'lax' || c.sameSite === 'strict' || c.sameSite === 'no_restriction' ? c.sameSite : 'unspecified';
            const cookie: ToolCookie = {
                name: String(c.name),
                value: String(c.value),
                domain: String(c.domain),
                path: c.path || '/',
                secure: !!c.secure,
                httpOnly: !!c.httpOnly,
                hostOnly: c.hostOnly ?? !String(c.domain).startsWith('.'),
                expirationDate: typeof c.expirationDate === 'number' && c.expirationDate > 0 ? c.expirationDate : undefined,
                sameSite,
            };
            const k = keyOf(cookie);
            const at = index.get(k);
            if (at === undefined) {
                index.set(k, all.length);
                all.push(cookie);
            } else {
                all[at] = cookie;
            }
            count++;
        }
        this.save();
        return count;
    }

    remove(domain?: string): number {
        const all = this.load();
        const keep = domain ? all.filter(c => !cookieDomainMatches(c.domain, domain)) : [];
        const cleared = all.length - keep.length;
        this.cookies = keep;
        this.save();
        return cleared;
    }

    /** The Cookie header a request to `url` sends, or '' for none. */
    headerFor(url: string): string {
        let u: URL;
        try {
            u = new URL(url);
        } catch {
            return '';
        }
        if (u.protocol !== 'http:' && u.protocol !== 'https:') return '';
        const host = u.hostname.toLowerCase();
        const now = Date.now() / 1000;
        const sent = this.load().filter(c => {
            const d = bare(c.domain);
            const hostOk = c.hostOnly ? host === d : host === d || host.endsWith('.' + d);
            if (!hostOk) return false;
            if (c.secure && u.protocol !== 'https:') return false;
            if (c.expirationDate && c.expirationDate <= now) return false;
            const p = c.path || '/';
            return u.pathname === p || u.pathname.startsWith(p.endsWith('/') ? p : p + '/');
        });
        // RFC 6265: longer paths first.
        sent.sort((a, b) => (b.path || '/').length - (a.path || '/').length);
        return sent.map(c => `${c.name}=${c.value}`).join('; ');
    }
}

export const toolCookieJar = new ToolCookieJar();

/**
 * go-bridge(tool-cookies): the Go server wrote tool-cookies.json; drop this
 * process's copy so headless WebFetch sends the new cookies
 * (server-go/PLAN.md "B13").
 */
export function registerToolCookieGoBridge(app: Express, authorized: (req: Request) => boolean, jar: Pick<ToolCookieJar, 'invalidate'> = toolCookieJar): void {
    app.post('/__alma_go/tool-cookies', (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        jar.invalidate();
        res.json({ ok: true });
    });
}
