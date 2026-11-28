/**
 * Magpie (a local model gateway) tells which app a request came from by the
 * token it gave that app ("magpie-alma") or else by the User-Agent's first
 * name. Alma's model requests go out as the AI SDK's ("ai-sdk/openai/…"),
 * so an Alma Server on another machine, which reaches Magpie with one of its
 * gateway keys ("sk-magpie-…"), was filed under some other name (Discord:
 * dalek — Alma Server with the Android app showed as not Alma). A request
 * that carries a Magpie gateway key names Alma first; nothing else changes.
 */
export function magpieAgentUserAgent(headers: Headers, version: string): string | null {
    const bearer = headers.get('authorization')?.replace(/^bearer\s+/i, '');
    const keys = [bearer, headers.get('x-api-key'), headers.get('x-goog-api-key')];
    if (!keys.some(k => k?.trim().startsWith('sk-magpie-'))) return null;
    const ua = headers.get('user-agent')?.trim() ?? '';
    if (/^alma\b/i.test(ua)) return null;
    const alma = version ? `Alma/${version}` : 'Alma';
    return ua ? `${alma} ${ua}` : alma;
}
