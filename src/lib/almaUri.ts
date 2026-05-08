// Internal deep-link scheme for Alma. Assistant messages can produce
// `alma://...` links that render as clickable cards in chat and route the
// user to in-app destinations. The model is told which patterns are valid
// in the system prompt; this module is the single source of truth for
// parsing and validation on the renderer side.

export type AlmaUri =
    | { kind: 'thread'; id: string; messageId?: string }
    | { kind: 'thread-new' }
    | { kind: 'compose'; text?: string; thread?: string }
    | { kind: 'settings'; section?: string; anchor?: string };

export type AlmaUriResult = { ok: true; value: AlmaUri } | { ok: false; reason: string };

// Hard caps so a malicious or malformed link can't blow up the UI.
const MAX_RAW_LENGTH = 8192;
const MAX_TEXT_LENGTH = 4096;
const MAX_ID_LENGTH = 128;

const VALID_SETTINGS_SECTIONS = new Set([
    'general',
    'providers',
    'agents',
    'channels',
    'workspace',
    'chat',
    'rtkSavings',
    'prompts',
    'memory',
    'activity',
    'computer-use',
    'mcp',
    'skills',
    'plugins',
    'hooks',
    'whisper',
    'tts',
    'people',
    'websearch',
    'chromeRelay',
    'ui',
    'themeConfig',
    'network',
    'keybindings',
    'data',
    'permissions',
    'usage',
    'about',
]);

export function isAlmaUri(href: string | undefined | null): boolean {
    return typeof href === 'string' && href.toLowerCase().startsWith('alma://');
}

export function parseAlmaUri(raw: string): AlmaUriResult {
    if (!raw || raw.length > MAX_RAW_LENGTH) {
        return { ok: false, reason: 'invalid length' };
    }
    if (!isAlmaUri(raw)) {
        return { ok: false, reason: 'not an alma:// uri' };
    }

    let url: URL;
    try {
        url = new URL(raw);
    } catch {
        return { ok: false, reason: 'malformed uri' };
    }

    // For alma://<host>/<path>, URL gives us host = first segment, pathname = rest.
    const host = url.host.toLowerCase();
    const pathSegments = url.pathname.split('/').filter(Boolean);

    switch (host) {
        case 'thread': {
            if (pathSegments.length === 0 || pathSegments[0] === 'new') {
                return { ok: true, value: { kind: 'thread-new' } };
            }
            const id = pathSegments[0];
            if (id.length > MAX_ID_LENGTH) {
                return { ok: false, reason: 'thread id too long' };
            }
            // alma://thread/<id>/message/<messageId>
            if (pathSegments.length >= 3 && pathSegments[1] === 'message') {
                const messageId = pathSegments[2];
                if (messageId.length > MAX_ID_LENGTH) {
                    return { ok: false, reason: 'message id too long' };
                }
                return { ok: true, value: { kind: 'thread', id, messageId } };
            }
            return { ok: true, value: { kind: 'thread', id } };
        }
        case 'compose': {
            const text = url.searchParams.get('text') ?? undefined;
            const thread = url.searchParams.get('thread') ?? undefined;
            if (text !== undefined && text.length > MAX_TEXT_LENGTH) {
                return { ok: false, reason: 'compose text too long' };
            }
            if (thread !== undefined && thread.length > MAX_ID_LENGTH) {
                return { ok: false, reason: 'thread id too long' };
            }
            return { ok: true, value: { kind: 'compose', text, thread } };
        }
        case 'settings': {
            if (pathSegments.length === 0) {
                const anchor = url.hash ? url.hash.slice(1) : undefined;
                return { ok: true, value: { kind: 'settings', anchor } };
            }
            const section = pathSegments[0];
            if (!VALID_SETTINGS_SECTIONS.has(section)) {
                return { ok: false, reason: `unknown settings section: ${section}` };
            }
            const anchor = url.hash ? url.hash.slice(1) : undefined;
            return { ok: true, value: { kind: 'settings', section, anchor } };
        }
        default:
            return { ok: false, reason: `unsupported namespace: ${host}` };
    }
}

// Settings sections exposed for the system prompt builder so the list stays in
// sync between the parser and what the model is told.
export function getValidSettingsSections(): string[] {
    return Array.from(VALID_SETTINGS_SECTIONS);
}
