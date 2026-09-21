import fs from 'fs';
import path from 'path';

/**
 * Remembers when a phone last talked to this desktop.
 *
 * The Remote Access card used to show only the desktop↔relay link, so a user
 * who had just paired their phone saw nothing change ("did it work?"). The
 * phone never announces itself explicitly, but every request it makes — over
 * the LAN, through the plaintext relay tunnel or through the E2E tunnel — ends
 * up as an HTTP request or WebSocket upgrade on the local API server with the
 * phone's own headers intact, so the server can recognise it there.
 *
 * Recognition is by header: the iOS app can send `x-alma-client: ios/...`
 * (future builds), and every URLSession request carries the platform default
 * `User-Agent: Alma/<build> CFNetwork/<ver> Darwin/<ver>`, which no desktop
 * renderer, browser or CLI produces.
 *
 * The last-seen time survives restarts through a tiny JSON file in userData,
 * written at most every `PERSIST_INTERVAL_MS`.
 */

const PERSIST_INTERVAL_MS = 30_000;
/** A phone that made a request this recently counts as connected even without an open socket. */
export const RECENT_WINDOW_MS = 45_000;

export interface MobileClientPresenceSnapshot {
    lastSeenAt: number | null;
    liveSockets: number;
}

export function isPhoneRequest(headers: Record<string, string | string[] | undefined>): boolean {
    const client = headers['x-alma-client'];
    if (typeof client === 'string' && /^ios\b/i.test(client)) return true;
    const ua = headers['user-agent'];
    return typeof ua === 'string' && /\bCFNetwork\/[\d.]+ Darwin\//.test(ua);
}

export class MobileClientPresence {
    private lastSeenAt: number | null = null;
    private lastPersistedAt = 0;
    private liveSockets = 0;

    constructor(
        private readonly file: string | null,
        private readonly now: () => number = () => Date.now()
    ) {
        if (!file) return;
        try {
            const parsed = JSON.parse(fs.readFileSync(file, 'utf8'));
            if (typeof parsed?.lastSeenAt === 'number' && Number.isFinite(parsed.lastSeenAt)) this.lastSeenAt = parsed.lastSeenAt;
        } catch {
            /* first run */
        }
    }

    /** Call for every request whose headers pass `isPhoneRequest`. */
    touch(): void {
        const now = this.now();
        this.lastSeenAt = now;
        if (this.file && now - this.lastPersistedAt >= PERSIST_INTERVAL_MS) {
            this.lastPersistedAt = now;
            try {
                fs.mkdirSync(path.dirname(this.file), { recursive: true });
                fs.writeFileSync(this.file, JSON.stringify({ lastSeenAt: now }));
            } catch (error) {
                console.warn('[MobilePresence] Could not persist last-seen time:', error);
            }
        }
    }

    /** A phone's WebSocket opened on the local server; returns the matching close callback. */
    socketOpened(): () => void {
        this.liveSockets += 1;
        this.touch();
        let closed = false;
        return () => {
            if (closed) return;
            closed = true;
            this.liveSockets = Math.max(0, this.liveSockets - 1);
            this.lastSeenAt = this.now();
        };
    }

    snapshot(): MobileClientPresenceSnapshot {
        return { lastSeenAt: this.lastSeenAt, liveSockets: this.liveSockets };
    }
}
