import type { Agent as HttpAgent, ClientRequest } from 'node:http';
import { HttpsProxyAgent } from 'https-proxy-agent';
import { SocksProxyAgent } from 'socks-proxy-agent';
import type { ProxySettings } from './network';

function proxyAuthority(proxy: ProxySettings): string {
    const host = proxy.host.includes(':') && !proxy.host.startsWith('[') ? `[${proxy.host}]` : proxy.host;
    const credentials = proxy.username ? `${encodeURIComponent(proxy.username)}:${encodeURIComponent(proxy.password || '')}@` : '';
    return `${credentials}${host}:${proxy.port}`;
}

export function buildProxyUrl(proxy: ProxySettings): `${'http' | 'https'}://${string}` {
    const protocol = proxy.type === 'https' ? 'https' : 'http';
    return `${protocol}://${proxyAuthority(proxy)}`;
}

class CaHttpsProxyAgent extends HttpsProxyAgent<'https:'> {
    constructor(
        proxy: URL,
        private readonly originCa: string[]
    ) {
        // Constructor CA belongs to the proxy TLS socket, not origin TLS.
        super(proxy, { ca: originCa });
    }

    override connect(request: ClientRequest, options: Parameters<HttpsProxyAgent<'https:'>['connect']>[1]) {
        return super.connect(request, options.secureEndpoint && options.ca === undefined ? { ...options, ca: this.originCa } : options);
    }
}

class CaSocksProxyAgent extends SocksProxyAgent {
    constructor(
        proxy: string,
        private readonly originCa: string[]
    ) {
        super(proxy);
    }

    override connect(request: ClientRequest, options: Parameters<SocksProxyAgent['connect']>[1]) {
        return super.connect(request, options.secureEndpoint && options.ca === undefined ? { ...options, ca: this.originCa } : options);
    }
}

/** Standard Node agent for ws/downloads; both proxy and origin TLS retain verification. */
export function createProxyNodeAgent(proxy: ProxySettings, ca?: string[]): HttpAgent | undefined {
    if (!proxy.enabled || !proxy.host || !proxy.port) return undefined;
    if (proxy.type === 'socks5') {
        const url = `socks5://${proxyAuthority(proxy)}`;
        return ca ? new CaSocksProxyAgent(url, ca) : new SocksProxyAgent(url);
    }
    const url = buildProxyUrl(proxy);
    // Don't set agent.options.ca: Node's addRequest would overwrite an explicit
    // per-request CA. Apply only a missing origin CA at the connection boundary.
    return ca ? new CaHttpsProxyAgent(new URL(url), ca) : new HttpsProxyAgent(url);
}
