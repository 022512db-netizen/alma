/**
 * POST /api/mobile-relay/link-drops: the phone's account of its links that
 * went away (ios-native Relay/LinkDropJournal.swift, Android
 * LinkDropJournal.kt), sent over the next link that comes up and written to
 * mobile-relay.log next to the Mac's own relay lines, so "the relay keeps
 * dropping" can be read in one place: the relay closed it, the phone changed
 * networks, its heartbeat found it dead, ...
 *
 * Mirrored by server-go/internal/mobilerelay/linkdrops.go (the Go server
 * answers it when it owns the relay link).
 */

export const LINK_DROPS_PATH = '/api/mobile-relay/link-drops';
const MAX_DROPS = 60;

function clip(v: unknown, n: number): string {
    if (typeof v !== 'string') return '';
    const s = v.split(/\s+/).filter(Boolean).join(' ');
    const chars = [...s];
    return chars.length > n ? `${chars.slice(0, n).join('')}…` : s;
}

export function linkDropLines(body: unknown): string[] {
    if (!body || typeof body !== 'object') return [];
    const input = body as { device?: unknown; drops?: unknown };
    const device = clip(input.device, 40);
    const drops = Array.isArray(input.drops) ? input.drops.slice(-MAX_DROPS) : [];
    const lines: string[] = [];
    for (const d of drops) {
        if (!d || typeof d !== 'object') continue;
        const o = d as Record<string, unknown>;
        const cause = clip(o.cause, 40);
        if (!cause) continue;
        let line = 'phone link drop';
        if (device) line += ` (${device})`;
        const at = clip(o.at, 40);
        if (at) line += ` at ${at}`;
        line += `: ${cause}`;
        const route = clip(o.route, 20);
        if (route) line += ` on ${route}`;
        if (typeof o.lived === 'number' && Number.isFinite(o.lived)) line += `, up ${o.lived.toFixed(1)}s`;
        const network = clip(o.network, 120);
        if (network) line += `, ${network}`;
        const detail = clip(o.detail, 300);
        if (detail) line += ` — ${detail}`;
        lines.push(line);
    }
    return lines;
}
