import * as fs from 'node:fs';
import * as tls from 'node:tls';

/**
 * Custom CA bundle support (corporate networks behind TLS-intercepting
 * proxies like Zscaler). The OS trust store doesn't contain the proxy's CA,
 * so every outbound HTTPS call fails; curl users work around it with
 * --cacert. Alma resolves a PEM bundle from settings (network.caCertPath)
 * or, as a fallback, the conventional env vars, and threads it into every
 * outbound TLS path (undici dispatchers + node's https.globalAgent).
 *
 * The bundle is ADDITIVE: node's built-in roots stay trusted (the `ca` TLS
 * option REPLACES defaults, so we always prepend tls.rootCertificates).
 */

/** Settings.caCertPath first, then the conventional environment variables. */
export function resolveCaCertPath(caCertPath: string | undefined, env: NodeJS.ProcessEnv = process.env): string | undefined {
    const candidates = [caCertPath, env.SSL_CERT_FILE, env.REQUESTS_CA_BUNDLE, env.NODE_EXTRA_CA_CERTS];
    for (const c of candidates) {
        if (typeof c === 'string' && c.trim().length > 0) return c.trim();
    }
    return undefined;
}

/**
 * Load a PEM bundle and combine it with node's built-in root certificates.
 * Throws on unreadable files or files with no PEM certificate blocks —
 * callers surface the warning and fall back to default trust.
 */
export function loadCaBundle(path: string): string[] {
    const pem = fs.readFileSync(path, 'utf8');
    if (!pem.includes('BEGIN CERTIFICATE')) {
        throw new Error(`no PEM certificate blocks found in ${path}`);
    }
    return [...tls.rootCertificates, pem];
}
