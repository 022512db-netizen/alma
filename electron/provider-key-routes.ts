/**
 * Per-model API keys inside one provider (yetone/alma-releases#894, Discord:
 * vito wang): a gateway that issues a key per model family keeps one
 * provider (one base URL, one model list) with a key route per family.
 *
 * A route is `{ id, name?, apiKey, models[], modelPatterns?[] }`. A request
 * for a model takes the first route listing it exactly, else the first whose
 * pattern (`*` wildcard, case-insensitive) matches it, else the provider's own
 * key, which also lists the models.
 *
 * Route keys are stored sealed, as the secrets table seals its values
 * ('enc:' + base64 of the keychain-key AES-GCM, 'plain:' + base64 when the
 * server has no key) and never leave the server: every provider the API
 * returns or broadcasts carries its routes with `apiKey: ''` and
 * `hasKey`. A write that sends a route back with an empty key keeps the
 * stored one.
 */
import * as electron from './headless/electron-shim';
import type { SafeStorageLike } from './headless/safe-storage';

export interface KeyRoute {
    id: string;
    name?: string;
    apiKey: string;
    models: string[];
    modelPatterns?: string[];
}

const ENC_PREFIX = 'enc:';
const PLAIN_PREFIX = 'plain:';

function storage(): SafeStorageLike {
    return (electron as unknown as { keychainSafeStorage?: SafeStorageLike }).keychainSafeStorage ?? electron.safeStorage;
}

export function sealKey(value: string, ss: SafeStorageLike = storage()): string {
    if (ss.isEncryptionAvailable()) {
        try {
            const sealed = ENC_PREFIX + ss.encryptString(value).toString('base64');
            if (openKey(sealed, ss) === value) return sealed;
        } catch {
            // fall through to the plain form
        }
    }
    return PLAIN_PREFIX + Buffer.from(value, 'utf8').toString('base64');
}

/** The key a sealed value holds, '' when it cannot be opened. */
export function openKey(stored: string, ss: SafeStorageLike = storage()): string {
    if (!stored) return '';
    try {
        if (stored.startsWith(ENC_PREFIX)) return ss.decryptString(Buffer.from(stored.slice(ENC_PREFIX.length), 'base64'));
        if (stored.startsWith(PLAIN_PREFIX)) return Buffer.from(stored.slice(PLAIN_PREFIX.length), 'base64').toString('utf8');
    } catch {
        return '';
    }
    return stored;
}

function strings(v: unknown): string[] {
    if (!Array.isArray(v)) return [];
    const out: string[] = [];
    for (const x of v) {
        const s = typeof x === 'string' ? x.trim() : '';
        if (s && !out.includes(s)) out.push(s);
    }
    return out;
}

/** The routes a stored or posted value holds (anything malformed dropped). */
export function parseKeyRoutes(v: unknown): KeyRoute[] {
    let raw = v;
    if (typeof raw === 'string') {
        try {
            raw = JSON.parse(raw);
        } catch {
            return [];
        }
    }
    if (!Array.isArray(raw)) return [];
    const out: KeyRoute[] = [];
    for (const r of raw) {
        if (!r || typeof r !== 'object') continue;
        const o = r as Record<string, unknown>;
        const id = typeof o.id === 'string' && o.id.trim() ? o.id.trim() : '';
        if (!id || out.some(x => x.id === id)) continue;
        const route: KeyRoute = { id, apiKey: typeof o.apiKey === 'string' ? o.apiKey.trim() : '', models: strings(o.models) };
        if (typeof o.name === 'string' && o.name.trim()) route.name = o.name.trim();
        const patterns = strings(o.modelPatterns);
        if (patterns.length) route.modelPatterns = patterns;
        out.push(route);
    }
    return out;
}

/**
 * The routes to store for a write: posted keys sealed, an empty key kept
 * from the stored route with the same id (dropped when there is none), null
 * for no routes.
 */
export function sealKeyRoutes(posted: unknown, stored: unknown, ss: SafeStorageLike = storage()): KeyRoute[] | null {
    if (posted === null || posted === undefined) return null;
    const before = new Map(parseKeyRoutes(stored).map(r => [r.id, r]));
    const out: KeyRoute[] = [];
    for (const r of parseKeyRoutes(posted)) {
        const apiKey = r.apiKey ? sealKey(r.apiKey, ss) : (before.get(r.id)?.apiKey ?? '');
        if (!apiKey) continue;
        out.push({ ...r, apiKey });
    }
    return out.length ? out : null;
}

function globMatch(pattern: string, model: string): boolean {
    const re = new RegExp(`^${pattern.split('*').map(p => p.replace(/[.+?^${}()|[\]\\]/g, '\\$&')).join('.*')}$`, 'i');
    return re.test(model);
}

/** The route a model takes: an exact listing first, then a pattern. */
export function keyRouteFor(routes: unknown, modelId: string): KeyRoute | undefined {
    if (!modelId) return undefined;
    const list = parseKeyRoutes(routes);
    return list.find(r => r.models.includes(modelId)) ?? list.find(r => r.modelPatterns?.some(p => globMatch(p, modelId)));
}

/** The provider a request for modelId uses: its route's key in place of the provider's. */
export function providerForModel<T extends { apiKey: string; keyRoutes?: unknown }>(provider: T, modelId: string, ss?: SafeStorageLike): T {
    if (!provider?.keyRoutes) return provider;
    const route = keyRouteFor(provider.keyRoutes, modelId);
    if (!route) return provider;
    const key = openKey(route.apiKey, ss);
    return key ? { ...provider, apiKey: key } : provider;
}

/** Routes as the API shows them: each key blanked, `hasKey` after it. */
export function publicKeyRoutes(v: unknown): unknown {
    if (!Array.isArray(v)) return v ?? null;
    return v.map(r => {
        if (!r || typeof r !== 'object' || Array.isArray(r)) return r;
        const o: Record<string, unknown> = {};
        for (const [k, val] of Object.entries(r)) o[k] = k === 'apiKey' ? '' : val;
        o.hasKey = typeof (r as Record<string, unknown>).apiKey === 'string' && (r as Record<string, unknown>).apiKey !== '';
        return o;
    });
}

/** A provider as the API shows it (routes masked); others pass through. */
export function publicProvider<T>(p: T): T {
    if (!p || typeof p !== 'object' || !('keyRoutes' in (p as object))) return p;
    const o = p as unknown as { keyRoutes?: unknown };
    if (o.keyRoutes === null || o.keyRoutes === undefined) return p;
    return { ...p, keyRoutes: publicKeyRoutes(o.keyRoutes) } as T;
}
