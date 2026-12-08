import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { convertMcpServersToACPFormat, resolveMcpCommand } from './acp-session-manager';
import type { MCPServer } from './database-schema';

const server = (name: string, config: Record<string, unknown>, enabled = true) =>
    ({ id: name, name, enabled, config }) as unknown as MCPServer;

// GitHub #308: session/new's stdio servers must be ACP's McpServerStdio (env a
// list of { name, value }), and a bare command must not depend on the agent's PATH.
describe('ACP mcpServers', () => {
    it('sends stdio servers in ACP shape, with env as a list', () => {
        const [stdio, sse] = convertMcpServersToACPFormat([
            server('fs', { command: '/opt/bin/mcp-fs', args: ['-v'], env: { TOKEN: 'x', PATH: '/custom' } }),
            server('off', { command: 'x' }, false),
            server('web', { url: 'http://127.0.0.1:1/sse' }),
        ]);
        expect(stdio).toEqual({
            name: 'fs',
            command: '/opt/bin/mcp-fs',
            args: ['-v'],
            env: [
                { name: 'TOKEN', value: 'x' },
                { name: 'PATH', value: '/custom' },
            ],
        });
        expect(sse).toEqual({ type: 'sse', name: 'web', url: 'http://127.0.0.1:1/sse', headers: [] });
    });

    it('resolves a bare command on this computer and passes its PATH along', () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'acp-mcp-'));
        const bin = path.join(dir, process.platform === 'win32' ? 'mcp-tool.exe' : 'mcp-tool');
        fs.writeFileSync(bin, '#!/bin/sh\n', { mode: 0o755 });
        const env = { PATH: dir, PATHEXT: '.EXE' } as unknown as NodeJS.ProcessEnv;
        expect(resolveMcpCommand('mcp-tool', env)).toBe(bin);
        expect(resolveMcpCommand('not-there', env)).toBe('not-there');
        expect(resolveMcpCommand('./rel/x', env)).toBe('./rel/x');

        const [local] = convertMcpServersToACPFormat([server('t', { command: 'not-there-either' })]);
        expect(local).toMatchObject({ command: 'not-there-either', env: [{ name: 'PATH', value: process.env.PATH }] });
        const [remote] = convertMcpServersToACPFormat([server('t', { command: 'npx' })], { local: false });
        expect(remote).toEqual({ name: 't', command: 'npx', args: [], env: [] });
        fs.rmSync(dir, { recursive: true, force: true });
    });
});
