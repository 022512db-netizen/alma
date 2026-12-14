import { describe, expect, it, vi } from 'vitest';

vi.mock('./headless/electron-shim', () => ({ app: { getPath: () => '/tmp' } }));

import { mcpProxyEnv } from './mcp-client';

// A stdio MCP server starts with Settings → Network's proxy (Discord: xinmm).
describe('mcpProxyEnv', () => {
    it('is empty when the proxy is off, has no host, or is the system one', () => {
        expect(mcpProxyEnv(undefined)).toEqual({});
        expect(mcpProxyEnv({ enabled: false, type: 'http', host: 'h', port: 7890 })).toEqual({});
        expect(mcpProxyEnv({ enabled: true, type: 'http', host: '', port: 7890 })).toEqual({});
        expect(mcpProxyEnv({ enabled: true, type: 'system' })).toEqual({});
    });
    it('sets HTTP(S)_PROXY and keeps local and private addresses direct', () => {
        const env = mcpProxyEnv({ enabled: true, type: 'http', host: '127.0.0.1', port: 7890, bypass: '*.corp.example' });
        expect(env.HTTPS_PROXY).toBe('http://127.0.0.1:7890');
        expect(env.http_proxy).toBe('http://127.0.0.1:7890');
        expect(env.NO_PROXY).toContain('localhost');
        expect(env.NO_PROXY).toContain('192.168.0.0/16');
        expect(env.NO_PROXY).toContain('10.0.0.0/8');
        expect(env.NO_PROXY).toContain('*.corp.example');
        expect(env.ALL_PROXY).toBeUndefined();
    });
    it('carries the sign-in and sets ALL_PROXY for socks5', () => {
        const env = mcpProxyEnv({ enabled: true, type: 'socks5', host: 'h', port: '1080', username: 'u', password: 'p@ss' });
        expect(env.ALL_PROXY).toBe('socks5://u:p%40ss@h:1080');
    });
});
