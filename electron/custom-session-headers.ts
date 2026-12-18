import { randomUUID } from 'node:crypto';

/**
 * A custom provider's headers for one conversation — server-go/internal/turns
 * sessionheaders.go withSessionHeaders.
 *
 * Command Code wants every request of a conversation to carry the same
 * CommandCode-Session-Id, and a new one for a new conversation, so its prompt
 * cache is reused (required on its subscription plans from 2026-12-23:
 * "400 session_id_required"). customHeaders are static JSON shared by every
 * chat, so (Discord: cgyy):
 *
 * - `{{sessionId}}` / `{{threadId}}` in a header's value become the chat's id;
 * - a provider on commandcode.ai gets CommandCode-Session-Id by itself, unless
 *   one is already set.
 *
 * A request with no chat behind it (a title, a provider test) gets an id of
 * its own.
 */

export const COMMAND_CODE_SESSION_HEADER = 'CommandCode-Session-Id';
const PLACEHOLDER = /\{\{\s*(?:sessionId|threadId)\s*\}\}/g;

/** Whether `baseURL` is Command Code's API (commandcode.ai or a subdomain). */
export function isCommandCodeURL(baseURL: string | null | undefined): boolean {
    if (!baseURL) return false;
    try {
        const host = new URL(baseURL).hostname.toLowerCase();
        return host === 'commandcode.ai' || host.endsWith('.commandcode.ai');
    } catch {
        return false;
    }
}

export function withSessionHeaders(
    headers: Record<string, string> | undefined,
    baseURL: string | null | undefined,
    sessionId: string | null | undefined
): Record<string, string> | undefined {
    let id = sessionId || '';
    const sid = () => (id ||= randomUUID());
    let out = headers;
    if (headers && typeof headers === 'object' && !Array.isArray(headers)) {
        for (const [k, v] of Object.entries(headers)) {
            if (typeof v !== 'string' || !v.match(PLACEHOLDER)) continue;
            out = { ...out, [k]: v.replace(PLACEHOLDER, sid) };
        }
    }
    if (isCommandCodeURL(baseURL)) {
        const lower = COMMAND_CODE_SESSION_HEADER.toLowerCase();
        const has = out && typeof out === 'object' && Object.keys(out).some(k => k.toLowerCase() === lower);
        if (!has) out = { ...(out && typeof out === 'object' ? out : {}), [COMMAND_CODE_SESSION_HEADER]: sid() };
    }
    return out;
}
