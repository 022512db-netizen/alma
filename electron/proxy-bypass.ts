/**
 * Proxy bypass & environment-proxy resolution shared by Node's network stack
 * (network.ts, ws-proxy-patch.ts, mcp-client.ts). Mirrors Go's
 * server-go/internal/providers/proxy_bypass.go so manual and system proxies
 * treat private/LAN hosts, NO_PROXY, and user bypass rules identically.
 */

export const DEFAULT_NO_PROXY_ENTRIES = [
    'localhost',
    '127.0.0.1',
    '::1',
    '10.0.0.0/8',
    '172.16.0.0/12',
    '192.168.0.0/16',
    '169.254.0.0/16',
    'fc00::/7',
    'fe80::/10',
    '.local',
    '.internal',
] as const;

interface ParsedTarget {
    scheme: string;
    host: string; // lowercase, brackets & trailing dot stripped
    port: number;
}

function defaultPortForScheme(scheme: string): number {
    switch (scheme) {
        case 'https':
        case 'wss':
            return 443;
        case 'socks':
        case 'socks4':
        case 'socks5':
            return 1080;
        default:
            return 80;
    }
}

function stripBracketsAndZone(host: string): string {
    let h = host.trim().toLowerCase();
    if (h.startsWith('[') && h.endsWith(']')) h = h.slice(1, -1);
    const pct = h.indexOf('%');
    if (pct >= 0) h = h.slice(0, pct);
    return h;
}

function parseIPv4(host: string): number | null {
    const parts = host.split('.');
    if (parts.length !== 4) return null;
    let out = 0;
    for (const part of parts) {
        if (!/^\d{1,3}$/.test(part)) return null;
        if (part.length > 1 && part.startsWith('0')) return null;
        const n = Number(part);
        if (n < 0 || n > 255) return null;
        out = ((out << 8) | n) >>> 0;
    }
    return out;
}

function parseIPv6(raw: string): Uint16Array | null {
    const host = stripBracketsAndZone(raw);
    if (!host.includes(':')) return null;
    const doubleColon = host.indexOf('::');
    if (doubleColon !== host.lastIndexOf('::')) return null;

    const expandSide = (side: string): number[] | null => {
        if (!side) return [];
        const tokens = side.split(':');
        const words: number[] = [];
        for (let i = 0; i < tokens.length; i++) {
            const tok = tokens[i];
            if (tok.includes('.')) {
                if (i !== tokens.length - 1) return null;
                const v4 = parseIPv4(tok);
                if (v4 === null) return null;
                words.push((v4 >>> 16) & 0xffff, v4 & 0xffff);
            } else {
                if (!/^[0-9a-f]{1,4}$/.test(tok)) return null;
                words.push(parseInt(tok, 16));
            }
        }
        return words;
    };

    if (doubleColon >= 0) {
        const left = expandSide(host.slice(0, doubleColon));
        const right = expandSide(host.slice(doubleColon + 2));
        if (!left || !right) return null;
        const missing = 8 - (left.length + right.length);
        if (missing < 1) return null;
        return Uint16Array.from([...left, ...new Array<number>(missing).fill(0), ...right]);
    }
    const full = expandSide(host);
    if (!full || full.length !== 8) return null;
    return Uint16Array.from(full);
}

/** Extract IPv4 from an IPv4-mapped IPv6 address (::ffff:a.b.c.d), else null. */
function ipv4FromMappedIPv6(v6: Uint16Array): number | null {
    if (v6[0] === 0 && v6[1] === 0 && v6[2] === 0 && v6[3] === 0 && v6[4] === 0 && v6[5] === 0xffff) {
        return (((v6[6] << 16) | v6[7]) >>> 0);
    }
    return null;
}

function isLoopbackIPv4(v4: number): boolean {
    return (v4 >>> 24) === 127;
}

function isPrivateOrLocalIPv4(v4: number): boolean {
    const a = v4 >>> 24;
    const b = (v4 >>> 16) & 0xff;
    return (
        v4 === 0 || // 0.0.0.0
        a === 127 || // 127.0.0.0/8 loopback
        a === 10 || // 10.0.0.0/8 RFC1918
        (a === 172 && b >= 16 && b <= 31) || // 172.16.0.0/12 RFC1918
        (a === 192 && b === 168) || // 192.168.0.0/16 RFC1918
        (a === 169 && b === 254) // 169.254.0.0/16 link-local
    );
}

function isLoopbackIPv6(v6: Uint16Array): boolean {
    if (v6[0] === 0 && v6[1] === 0 && v6[2] === 0 && v6[3] === 0 && v6[4] === 0 && v6[5] === 0 && v6[6] === 0 && v6[7] === 1) {
        return true;
    }
    const mapped = ipv4FromMappedIPv6(v6);
    return mapped !== null && isLoopbackIPv4(mapped);
}

function isPrivateOrLocalIPv6(v6: Uint16Array): boolean {
    // :: (unspecified) or ::1 (loopback)
    if (v6[0] === 0 && v6[1] === 0 && v6[2] === 0 && v6[3] === 0 && v6[4] === 0 && v6[5] === 0 && v6[6] === 0 && (v6[7] === 0 || v6[7] === 1)) {
        return true;
    }
    // fc00::/7 (ULA: fc00:: - fdff::)
    if ((v6[0] & 0xfe00) === 0xfc00) return true;
    // fe80::/10 (link-local)
    if ((v6[0] & 0xffc0) === 0xfe80) return true;
    const mapped = ipv4FromMappedIPv6(v6);
    return mapped !== null && isPrivateOrLocalIPv4(mapped);
}

export function isLoopbackHost(host: string): boolean {
    const h = stripBracketsAndZone(host).replace(/\.$/, '');
    if (!h) return false;
    if (h === 'localhost' || h.endsWith('.localhost')) return true;
    const v4 = parseIPv4(h);
    if (v4 !== null) return isLoopbackIPv4(v4);
    const v6 = parseIPv6(h);
    if (v6 !== null) return isLoopbackIPv6(v6);
    return false;
}

/**
 * Loopback, RFC1918 private networks, link-local, IPv6 ULA/link-local,
 * and `.local` / `.internal` intranet domains.
 */
export function isPrivateOrLocalHost(host: string): boolean {
    const h = stripBracketsAndZone(host).replace(/\.$/, '');
    if (!h) return false;
    if (h === 'localhost' || h.endsWith('.localhost') || h.endsWith('.local') || h.endsWith('.internal')) {
        return true;
    }
    const v4 = parseIPv4(h);
    if (v4 !== null) return isPrivateOrLocalIPv4(v4);
    const v6 = parseIPv6(h);
    if (v6 !== null) return isPrivateOrLocalIPv6(v6);
    return false;
}

function parseTarget(target: RequestInfo | URL): ParsedTarget | null {
    try {
        let url: URL;
        if (target instanceof URL) {
            url = target;
        } else if (typeof target === 'string') {
            url = target.includes('://') ? new URL(target) : new URL(`http://${target}`);
        } else if (typeof Request !== 'undefined' && target instanceof Request) {
            url = new URL(target.url);
        } else {
            return null;
        }
        const scheme = url.protocol.replace(/:$/, '').toLowerCase();
        const host = stripBracketsAndZone(url.hostname).replace(/\.$/, '');
        if (!host) return null;
        const port = url.port ? Number(url.port) : defaultPortForScheme(scheme);
        return { scheme, host, port: Number.isFinite(port) && port > 0 ? port : defaultPortForScheme(scheme) };
    } catch {
        return null;
    }
}

function padIPv4CIDR(raw: string): string {
    const slash = raw.indexOf('/');
    if (slash < 0) return raw;
    let ip = raw.slice(0, slash);
    const bits = raw.slice(slash + 1);
    if (ip.includes(':')) return raw;
    let dots = ip.split('.').length - 1;
    while (dots < 3) {
        ip += '.0';
        dots++;
    }
    return `${ip}/${bits}`;
}

function matchCIDR(host: string, cidrRaw: string): boolean {
    const normalized = padIPv4CIDR(cidrRaw);
    const slash = normalized.indexOf('/');
    if (slash < 0) return false;
    const netHost = stripBracketsAndZone(normalized.slice(0, slash));
    const prefix = Number(normalized.slice(slash + 1));
    if (!Number.isInteger(prefix) || prefix < 0) return false;

    const netV4 = parseIPv4(netHost);
    if (netV4 !== null) {
        if (prefix > 32) return false;
        let targetV4 = parseIPv4(host);
        if (targetV4 === null) {
            const tv6 = parseIPv6(host);
            targetV4 = tv6 ? ipv4FromMappedIPv6(tv6) : null;
        }
        if (targetV4 === null) return false;
        if (prefix === 0) return true;
        const mask = (~0 << (32 - prefix)) >>> 0;
        return (targetV4 & mask) === (netV4 & mask);
    }

    const netV6 = parseIPv6(netHost);
    if (netV6 !== null) {
        if (prefix > 128) return false;
        const targetV6 = parseIPv6(host);
        if (targetV6 === null) return false;
        let rem = prefix;
        for (let i = 0; i < 8 && rem > 0; i++) {
            const take = Math.min(16, rem);
            const mask = take === 16 ? 0xffff : (0xffff << (16 - take)) & 0xffff;
            if ((targetV6[i] & mask) !== (netV6[i] & mask)) return false;
            rem -= take;
        }
        return true;
    }

    return false;
}

function matchGlob(pattern: string, text: string): boolean {
    let pi = 0;
    let ti = 0;
    let starPi = -1;
    let starTi = 0;
    while (ti < text.length) {
        if (pi < pattern.length && (pattern[pi] === '?' || pattern[pi] === text[ti])) {
            pi++;
            ti++;
        } else if (pi < pattern.length && pattern[pi] === '*') {
            starPi = pi++;
            starTi = ti;
        } else if (starPi >= 0) {
            pi = starPi + 1;
            ti = ++starTi;
        } else {
            return false;
        }
    }
    while (pi < pattern.length && pattern[pi] === '*') pi++;
    return pi === pattern.length;
}

function matchesSingleRule(target: ParsedTarget, rawEntry: string): boolean {
    let rule = rawEntry.trim().toLowerCase();
    if (!rule) return false;
    if (rule === '*') return true;
    if (rule === '<local>') {
        return !target.host.includes('.') && parseIPv6(target.host) === null;
    }
    if (rule === '<-loopback>') return false;

    const schemeSep = rule.indexOf('://');
    if (schemeSep >= 0) {
        const ruleScheme = rule.slice(0, schemeSep);
        if (ruleScheme && ruleScheme !== target.scheme) return false;
        rule = rule.slice(schemeSep + 3);
    }

    // Strip any trailing path if someone pasted a full URL
    const slashIdx = rule.indexOf('/');
    if (slashIdx >= 0 && /^\d{1,3}$/.test(rule.slice(slashIdx + 1))) {
        return matchCIDR(target.host, rule);
    }
    if (slashIdx >= 0) {
        rule = rule.slice(0, slashIdx);
    }

    let rulePort: number | null = null;
    if (rule.startsWith('[')) {
        const close = rule.indexOf(']');
        if (close > 0) {
            const after = rule.slice(close + 1);
            rule = rule.slice(1, close);
            if (after.startsWith(':')) {
                const p = Number(after.slice(1));
                if (!Number.isInteger(p) || p <= 0) return false;
                rulePort = p;
            }
        }
    } else if (rule.includes(':') && rule.indexOf(':') === rule.lastIndexOf(':')) {
        const colon = rule.lastIndexOf(':');
        const p = Number(rule.slice(colon + 1));
        if (Number.isInteger(p) && p > 0) {
            rulePort = p;
            rule = rule.slice(0, colon);
        }
    }

    if (rulePort !== null && rulePort !== target.port) return false;
    rule = rule.replace(/\.$/, '');
    if (!rule) return false;

    // IP literal comparison (normalizes IPv6 representations)
    const ruleV6 = parseIPv6(rule);
    if (ruleV6 !== null) {
        const targetV6 = parseIPv6(target.host);
        return targetV6 !== null && ruleV6.every((w, i) => w === targetV6[i]);
    }

    if (rule.includes('*') || rule.includes('?')) {
        return matchGlob(rule, target.host);
    }

    if (rule.startsWith('.')) {
        const bare = rule.slice(1);
        return target.host === bare || target.host.endsWith(rule);
    }

    // NO_PROXY suffix semantics: `example.com` matches both `example.com` and `a.example.com`
    return target.host === rule || target.host.endsWith(`.${rule}`);
}

export function splitBypassList(list: string | undefined): string[] {
    if (!list) return [];
    return list
        .split(/[\s,;]+/)
        .map(s => s.trim())
        .filter(Boolean);
}

export function matchesBypassList(target: RequestInfo | URL, list: string | undefined): boolean {
    if (!list) return false;
    const parsed = parseTarget(target);
    if (!parsed) return false;
    for (const entry of splitBypassList(list)) {
        if (matchesSingleRule(parsed, entry)) return true;
    }
    return false;
}

/**
 * Whether `target` should bypass any configured proxy: true for loopback,
 * RFC1918/link-local/ULA private networks, `.local`/`.internal` domains,
 * `NO_PROXY`/`no_proxy` env vars, or `extraBypass` (Settings → Network).
 */
export function shouldBypassProxy(
    target: RequestInfo | URL,
    extraBypass?: string,
    env: Record<string, string | undefined> = process.env,
): boolean {
    const parsed = parseTarget(target);
    if (!parsed) return false;
    if (isPrivateOrLocalHost(parsed.host)) return true;
    const envNoProxy = env.no_proxy || env.NO_PROXY;
    if (envNoProxy && matchesBypassList(target, envNoProxy)) return true;
    if (extraBypass && matchesBypassList(target, extraBypass)) return true;
    return false;
}

function normalizeProxyEnvUri(raw: string | undefined, defaultScheme: 'http' | 'socks5'): string | null {
    const s = raw?.trim();
    if (!s) return null;
    let uri = s;
    if (!uri.includes('://')) {
        uri = `${defaultScheme}://${uri}`;
    }
    try {
        const u = new URL(uri);
        if (!u.hostname) return null;
        let proto = u.protocol.toLowerCase();
        if (proto === 'socks:' || proto === 'socks4:' || proto === 'socks4a:' || proto === 'socks5h:') {
            proto = 'socks5:';
        }
        if (proto !== 'http:' && proto !== 'https:' && proto !== 'socks5:') return null;
        const port = u.port || (proto === 'https:' ? '443' : proto === 'socks5:' ? '1080' : '80');
        const auth = u.username ? `${u.username}:${u.password}@` : '';
        const host = u.hostname.includes(':') && !u.hostname.startsWith('[') ? `[${u.hostname}]` : u.hostname;
        return `${proto}//${auth}${host}:${port}`;
    } catch {
        return null;
    }
}

/**
 * Headless fallback for `network.proxy.type === 'system'` when neither Go's
 * OS proxy service nor Electron's Chromium session is available: reads
 * `all_proxy` / `https_proxy` / `http_proxy` / `SOCKS_SERVER` and respects
 * `NO_PROXY` + private/local bypass rules (mirrors server-go/internal/sysproxy/env.go).
 */
export function resolveEnvProxy(
    target: RequestInfo | URL,
    env: Record<string, string | undefined> = process.env,
    extraBypass?: string,
): string | null {
    const parsed = parseTarget(target);
    if (!parsed) return null;
    if (shouldBypassProxy(target, extraBypass, env)) return null;
    const get = (k: string) => env[k] || env[k.toUpperCase()];
    const allProxy = normalizeProxyEnvUri(get('all_proxy'), 'http');
    if (allProxy) return allProxy;
    const isHttps = parsed.scheme === 'https' || parsed.scheme === 'wss';
    const schemeProxy = normalizeProxyEnvUri(isHttps ? get('https_proxy') : get('http_proxy'), 'http');
    if (schemeProxy) return schemeProxy;
    if (!get('http_proxy') && !get('https_proxy')) {
        return normalizeProxyEnvUri(env.SOCKS_SERVER, 'socks5');
    }
    return null;
}

/** Build the NO_PROXY value passed to child processes (MCP, etc.). */
export function buildChildNoProxy(extraBypass?: string, env: Record<string, string | undefined> = process.env): string {
    const seen = new Set<string>();
    const out: string[] = [];
    const add = (entry: string) => {
        const clean = entry.trim();
        if (!clean) return;
        const key = clean.toLowerCase();
        if (seen.has(key)) return;
        seen.add(key);
        out.push(clean);
    };
    for (const d of DEFAULT_NO_PROXY_ENTRIES) add(d);
    for (const e of splitBypassList(env.no_proxy || env.NO_PROXY)) add(e);
    for (const e of splitBypassList(extraBypass)) add(e);
    return out.join(',');
}

/** Redact credentials from a proxy description for user-facing error logs. */
export function describeProxyServer(proxy: { enabled?: boolean; type?: string; host?: string; port?: number } | null | undefined): string | null {
    if (!proxy?.enabled) return null;
    if (proxy.type === 'system') return 'system proxy';
    if (!proxy.host || !proxy.port) return null;
    const scheme = proxy.type === 'https' || proxy.type === 'socks5' ? proxy.type : 'http';
    const host = proxy.host.includes(':') && !proxy.host.startsWith('[') ? `[${proxy.host}]` : proxy.host;
    return `${scheme}://${host}:${proxy.port}`;
}
