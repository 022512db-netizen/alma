/**
 * Turn begin S1: a first turn's session-workspace slug
 * (generateSlugFromUserMessage) is asked of the tool model by the Go server
 * (server-go/internal/threadshttp/slug.go).
 *
 * Wire: POST /__alma_go/turn/slug {text, sessionId?} (the turn's chat,
 * currentLlmSession: Go's call names it as x-session-id) answers
 * {slug: string|null} (Go asked the tool model; null = slugify locally, as Node's null) or
 * {fallback: reason} (nothing was sent; the caller runs its own).
 */

import { currentLlmSession } from './llm-session';

let goServer: { base: string; secret: string } | null = null;

export function useGoSlug(base: string, secret: string): void {
    goServer = base && secret ? { base, secret } : null;
}

/** undefined when the caller generates the slug itself. */
export async function generateSlugInGo(text: string): Promise<string | null | undefined> {
    const server = goServer;
    if (!server) return undefined;
    try {
        const res = await fetch(server.base + '/__alma_go/turn/slug', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': server.secret },
            body: JSON.stringify({ text, sessionId: currentLlmSession() }),
        });
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const out = (await res.json()) as { slug?: string | null; fallback?: string };
        if (typeof out.slug === 'string' || out.slug === null) return out.slug;
        if (out.fallback) console.log('[GoSlug] fallback:', out.fallback);
        return undefined;
    } catch (error) {
        console.warn('[GoSlug] bridge failed, generating the slug here:', error);
        return undefined;
    }
}
