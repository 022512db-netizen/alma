import { describe, expect, it } from 'vitest';
import {
    buildChildNoProxy,
    describeProxyServer,
    isLoopbackHost,
    isPrivateOrLocalHost,
    matchesBypassList,
    resolveEnvProxy,
    shouldBypassProxy,
} from './proxy-bypass';

describe('proxy-bypass', () => {
    it('recognizes loopback and RFC1918 / link-local / ULA / local domains (Discord: yuancjun)', () => {
        for (const h of ['localhost', 'api.localhost', '127.0.0.1', '127.0.1.1', '::1', '[::1]', '::ffff:127.0.0.1']) {
            expect(isLoopbackHost(h)).toBe(true);
            expect(isPrivateOrLocalHost(h)).toBe(true);
        }
        for (const url of [
            'http://10.0.0.5:8080/v1',
            'http://172.16.3.4:1234/v1',
            'http://172.31.255.254:1234/v1',
            'http://192.168.1.233:5566/v1',
            'http://169.254.1.1:1234/v1',
            'http://[fc00::1]:8000/v1',
            'http://[fd12:3456::1]:8000/v1',
            'http://[fe80::1]:8000/v1',
            'http://[::ffff:192.168.1.10]:8000/v1',
            'http://magpie.internal:8000/v1',
            'http://ollama.local:11434/v1',
        ]) {
            expect(shouldBypassProxy(url, undefined, {})).toBe(true);
        }
        for (const url of [
            'https://api.openai.com/v1/chat/completions',
            'http://172.15.0.1:8080/v1',
            'http://172.32.0.1:8080/v1',
            'http://8.8.8.8:443/',
            'https://[2606:4700:4700::1111]/',
        ]) {
            expect(shouldBypassProxy(url, undefined, {})).toBe(false);
        }
    });

    it('honors NO_PROXY / no_proxy and configured bypass rules including CIDR, suffixes, wildcards, ports and <local>', () => {
        const env = { NO_PROXY: 'llm.corp.example, .myorg.net, 100.64.0.0/10, 2001:db8::/32, specific.host:8443, <local>' };
        expect(shouldBypassProxy('https://llm.corp.example/v1', undefined, env)).toBe(true);
        expect(shouldBypassProxy('https://sub.llm.corp.example/v1', undefined, env)).toBe(true);
        expect(shouldBypassProxy('https://api.myorg.net/v1', undefined, env)).toBe(true);
        expect(shouldBypassProxy('http://100.64.1.2:8000/v1', undefined, env)).toBe(true);
        expect(shouldBypassProxy('http://100.128.0.1:8000/v1', undefined, env)).toBe(false);
        expect(shouldBypassProxy('http://[2001:db8::42]:8000/v1', undefined, env)).toBe(true);
        expect(shouldBypassProxy('https://specific.host:8443/v1', undefined, env)).toBe(true);
        expect(shouldBypassProxy('https://specific.host:9000/v1', undefined, env)).toBe(false);
        expect(shouldBypassProxy('http://intranet:8080/v1', undefined, env)).toBe(true);
        expect(shouldBypassProxy('https://api.anthropic.com/v1', undefined, env)).toBe(false);

        // User-configured Settings → Network bypass list
        expect(matchesBypassList('https://gw.private.company/v1', '*.private.company; 198.51.100.0/24')).toBe(true);
        expect(matchesBypassList('http://198.51.100.5/v1', '*.private.company; 198.51.100.0/24')).toBe(true);
        expect(matchesBypassList('https://api.openai.com/v1', '*')).toBe(true);
    });

    it('resolves environment proxies for headless system mode while bypassing private hosts and NO_PROXY', () => {
        const env = {
            HTTP_PROXY: 'http://127.0.0.1:8899',
            HTTPS_PROXY: 'http://127.0.0.1:8899',
            NO_PROXY: 'custom.bypass.example',
        };
        expect(resolveEnvProxy('https://api.openai.com/v1', env)).toBe('http://127.0.0.1:8899');
        expect(resolveEnvProxy('http://192.168.1.233:5566/v1', env)).toBeNull();
        expect(resolveEnvProxy('https://custom.bypass.example/v1', env)).toBeNull();
        expect(resolveEnvProxy('https://api.openai.com/v1', { ALL_PROXY: 'socks5h://127.0.0.1:1080' })).toBe('socks5://127.0.0.1:1080');
        expect(resolveEnvProxy('https://api.openai.com/v1', { SOCKS_SERVER: '127.0.0.1:1080' })).toBe('socks5://127.0.0.1:1080');
    });

    it('builds child NO_PROXY with private networks, env NO_PROXY, and user bypass', () => {
        const noProxy = buildChildNoProxy('*.corp.example', { NO_PROXY: 'localhost,custom.lan' });
        expect(noProxy).toContain('localhost');
        expect(noProxy).toContain('192.168.0.0/16');
        expect(noProxy).toContain('10.0.0.0/8');
        expect(noProxy).toContain('.internal');
        expect(noProxy).toContain('custom.lan');
        expect(noProxy).toContain('*.corp.example');
    });

    it('redacts credentials when describing proxy servers', () => {
        expect(describeProxyServer({ enabled: true, type: 'http', host: '127.0.0.1', port: 8899 })).toBe('http://127.0.0.1:8899');
        expect(describeProxyServer({ enabled: true, type: 'system' })).toBe('system proxy');
        expect(describeProxyServer({ enabled: false, type: 'http', host: '127.0.0.1', port: 8899 })).toBeNull();
    });
});
