import { afterEach, describe, expect, it, vi } from 'vitest';
import { mkdtempSync, mkdirSync, rmSync, writeFileSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { buildRemoteAcpSpawn, fetchRemoteAgyUsage, isBuiltinRemoteAcpCommand, resolveGoServerBinary, resolveRemoteAcpConfig } from './remote-acp';

const tempDirs: string[] = [];

function makeTempDir(prefix: string): string {
    const dir = mkdtempSync(path.join(os.tmpdir(), prefix));
    tempDirs.push(dir);
    return dir;
}

afterEach(() => {
    while (tempDirs.length) {
        rmSync(tempDirs.pop()!, { recursive: true, force: true });
    }
});

describe('remote-acp', () => {
    it('recognizes builtin remote ACP commands across paths, casing, and extensions', () => {
        expect(isBuiltinRemoteAcpCommand('remote-acp')).toBe(true);
        expect(isBuiltinRemoteAcpCommand('alma-remote-acp')).toBe(true);
        expect(isBuiltinRemoteAcpCommand('agy-remote')).toBe(true);
        expect(isBuiltinRemoteAcpCommand('agy-remote-acp')).toBe(true);
        expect(isBuiltinRemoteAcpCommand('__alma_remote_acp__')).toBe(true);
        expect(isBuiltinRemoteAcpCommand('/usr/local/bin/ALMA-REMOTE-ACP')).toBe(true);
        expect(isBuiltinRemoteAcpCommand('C:\\Tools\\agy-remote.exe')).toBe(true);
        expect(isBuiltinRemoteAcpCommand('D:\\bin\\Agy-Remote-Acp.cmd')).toBe(true);
        expect(isBuiltinRemoteAcpCommand('remote-acp.ps1')).toBe(true);

        expect(isBuiltinRemoteAcpCommand('agy')).toBe(false);
        expect(isBuiltinRemoteAcpCommand('agy-acp')).toBe(false);
        expect(isBuiltinRemoteAcpCommand('python3')).toBe(false);
        expect(isBuiltinRemoteAcpCommand('')).toBe(false);
        expect(isBuiltinRemoteAcpCommand(null)).toBe(false);
    });

    it('resolves URL and token priorities, excludes placeholder apiKey, and trims trailing slashes', () => {
        const cfg = resolveRemoteAcpConfig({
            acpCommand: '',
            baseURL: 'https://fallback.example.com/',
            apiKey: 'acp-provider',
            acpEnv: {
                REMOTE_ACP_URL: 'https://primary.example.com/v1///',
                AGY_ACP_URL: 'https://secondary.example.com',
                ALMA_REMOTE_ACP_URL: 'https://tertiary.example.com',
                REMOTE_ACP_TOKEN: 'tok-primary',
                AGY_ACP_TOKEN: 'tok-agy',
                ALMA_REMOTE_ACP_TOKEN: 'tok-alma',
            },
        });
        expect(cfg).toEqual({
            baseURL: 'https://primary.example.com/v1',
            token: 'tok-primary',
        });

        expect(
            resolveRemoteAcpConfig({
                acpCommand: null,
                baseURL: 'http://127.0.0.1:9000/',
                apiKey: 'tok-apikey',
                acpEnv: {
                    AGY_ACP_URL: 'https://agy.example.com/',
                    AGY_ACP_TOKEN: 'tok-agy',
                },
            })
        ).toEqual({
            baseURL: 'https://agy.example.com',
            token: 'tok-agy',
        });

        expect(
            resolveRemoteAcpConfig({
                acpCommand: undefined,
                baseURL: 'https://base.example.com/',
                apiKey: 'tok-apikey',
                acpEnv: {
                    ALMA_REMOTE_ACP_URL: 'https://alma.example.com/',
                    ALMA_REMOTE_ACP_TOKEN: 'tok-alma',
                },
            })
        ).toEqual({
            baseURL: 'https://alma.example.com',
            token: 'tok-alma',
        });

        expect(
            resolveRemoteAcpConfig({
                baseURL: 'https://base.example.com/',
                apiKey: 'tok-direct',
            })
        ).toEqual({
            baseURL: 'https://base.example.com',
            token: 'tok-direct',
        });

        expect(
            resolveRemoteAcpConfig({
                baseURL: 'https://base.example.com',
                apiKey: 'acp-provider',
            })
        ).toBeNull();

        expect(
            resolveRemoteAcpConfig({
                baseURL: 'ws://invalid-scheme.example.com',
                apiKey: 'tok-direct',
            })
        ).toBeNull();
    });

    it('matches empty command, builtin remote commands, and agy with remote config while keeping python legacy compatible', () => {
        expect(
            resolveRemoteAcpConfig({
                acpCommand: 'agy-remote',
                baseURL: 'https://remote.example.com',
                apiKey: 'tok-remote',
            })
        ).toEqual({
            baseURL: 'https://remote.example.com',
            token: 'tok-remote',
        });

        expect(
            resolveRemoteAcpConfig({
                acpCommand: 'agy',
                baseURL: 'https://remote.example.com',
                apiKey: 'tok-agy-remote',
            })
        ).toEqual({
            baseURL: 'https://remote.example.com',
            token: 'tok-agy-remote',
        });

        expect(
            resolveRemoteAcpConfig({
                acpCommand: 'C:\\tools\\agy-acp.exe',
                acpEnv: {
                    AGY_ACP_URL: 'https://remote.example.com',
                    AGY_ACP_TOKEN: 'tok-agy-acp',
                },
            })
        ).toEqual({
            baseURL: 'https://remote.example.com',
            token: 'tok-agy-acp',
        });

        expect(
            resolveRemoteAcpConfig({
                acpCommand: 'python3',
                acpArgs: ['-u', '/opt/bridge/agy_acp_v11.py'],
                acpEnv: {
                    AGY_ACP_URL: 'https://remote.example.com',
                    AGY_ACP_TOKEN: 'tok-py',
                },
            })
        ).toBeNull();

        expect(
            resolveRemoteAcpConfig({
                acpCommand: 'claude-code-acp',
                baseURL: 'https://remote.example.com',
                apiKey: 'tok-cc',
            })
        ).toBeNull();
    });

    it('parses optional remote switches and passes them into buildRemoteAcpSpawn', () => {
        const tmp = makeTempDir('alma-go-bin-');
        const goBin = path.join(tmp, 'alma-server');
        writeFileSync(goBin, '#!/bin/sh\n', { mode: 0o755 });

        const cfg = resolveRemoteAcpConfig({
            acpCommand: '',
            baseURL: 'https://remote.example.com/',
            apiKey: 'tok-opt',
            acpEnv: {
                AGY_ACP_BRIDGE: '1',
                REMOTE_ACP_ALLOW_EXEC: 'true',
                AGY_ACP_MACHINE: 'mac-mini',
                AGY_ACP_SHELL: '/bin/zsh',
                AGY_ACP_AUTO_APPROVE: 'read',
                AGY_STREAM_COALESCE_MS: '120',
                REMOTE_ACP_FIXED_ROOT: '/srv/work',
                REMOTE_ACP_TARGET_MACHINE: 'dev-box',
                REMOTE_ACP_PROTOCOL: 'ws',
            },
        });
        expect(cfg).toEqual({
            baseURL: 'https://remote.example.com',
            token: 'tok-opt',
            bridge: '1',
            allowExec: 'true',
            machine: 'mac-mini',
            shell: '/bin/zsh',
            autoApprove: 'read',
            coalesceMs: '120',
            fixedRoot: '/srv/work',
            targetMachine: 'dev-box',
            protocol: 'ws',
        });

        const spawn = buildRemoteAcpSpawn(cfg!, { env: { ALMA_GO_BIN: goBin }, cwd: tmp });
        expect(spawn).toEqual({
            command: goBin,
            args: ['remote-acp-stdio'],
            env: {
                ALMA_REMOTE_ACP_URL: 'https://remote.example.com',
                ALMA_REMOTE_ACP_TOKEN: 'tok-opt',
                ALMA_REMOTE_ACP_BRIDGE: '1',
                REMOTE_ACP_BRIDGE: '1',
                ALMA_REMOTE_ACP_ALLOW_EXEC: 'true',
                REMOTE_ACP_ALLOW_EXEC: 'true',
                ALMA_REMOTE_ACP_MACHINE: 'mac-mini',
                REMOTE_ACP_MACHINE: 'mac-mini',
                ALMA_REMOTE_ACP_SHELL: '/bin/zsh',
                REMOTE_ACP_SHELL: '/bin/zsh',
                ALMA_REMOTE_ACP_AUTO_APPROVE: 'read',
                REMOTE_ACP_AUTO_APPROVE: 'read',
                ALMA_REMOTE_ACP_COALESCE_MS: '120',
                REMOTE_ACP_COALESCE_MS: '120',
                ALMA_REMOTE_ACP_FIXED_ROOT: '/srv/work',
                REMOTE_ACP_FIXED_ROOT: '/srv/work',
                ALMA_REMOTE_ACP_TARGET_MACHINE: 'dev-box',
                REMOTE_ACP_TARGET_MACHINE: 'dev-box',
                ALMA_REMOTE_ACP_PROTOCOL: 'ws',
                REMOTE_ACP_PROTOCOL: 'ws',
            },
        });
    });

    it('resolves go binary from ALMA_GO_BIN, ../go, ./go, and bin across unix and windows', () => {
        const tmp = makeTempDir('alma-go-resolve-');
        const bundle = path.join(tmp, 'bundle');
        mkdirSync(path.join(bundle, 'lib'), { recursive: true });
        mkdirSync(path.join(bundle, 'go'), { recursive: true });
        mkdirSync(path.join(bundle, 'bin'), { recursive: true });
        mkdirSync(path.join(bundle, 'runtime'), { recursive: true });

        const serverMjs = path.join(bundle, 'lib', 'server.mjs');
        const goUnix = path.join(bundle, 'go', 'alma-server');
        const runtimeNode = path.join(bundle, 'runtime', 'alma-server');
        writeFileSync(serverMjs, '');
        writeFileSync(goUnix, '#!/bin/sh\n', { mode: 0o755 });
        writeFileSync(runtimeNode, '#!/bin/sh\n', { mode: 0o755 });

        expect(
            resolveGoServerBinary({
                env: {},
                platform: 'darwin',
                entryPath: serverMjs,
                execPath: runtimeNode,
                resourcesPath: null,
                cwd: tmp,
            })
        ).toBe(goUnix);

        const binUnix = path.join(tmp, 'pkg', 'bin', 'alma-server');
        mkdirSync(path.dirname(binUnix), { recursive: true });
        writeFileSync(binUnix, '#!/bin/sh\n', { mode: 0o755 });
        expect(
            resolveGoServerBinary({
                env: {},
                platform: 'linux',
                entryPath: null,
                execPath: null,
                resourcesPath: null,
                cwd: path.join(tmp, 'pkg'),
            })
        ).toBe(binUnix);

        const winExec = 'C:\\Program Files\\Alma\\alma-server\\runtime\\alma-server.exe';
        const winEntry = 'C:\\Program Files\\Alma\\alma-server\\lib\\server.mjs';
        const winGo = 'C:\\Program Files\\Alma\\alma-server\\go\\alma-server.exe';
        expect(
            resolveGoServerBinary({
                env: {},
                platform: 'win32',
                execPath: winExec,
                entryPath: winEntry,
                resourcesPath: null,
                cwd: 'C:\\Program Files\\Alma',
                exists: p => p === winGo,
            })
        ).toBe(winGo);

        expect(
            resolveGoServerBinary({
                env: {},
                platform: 'win32',
                execPath: null,
                entryPath: null,
                resourcesPath: null,
                cwd: 'D:\\AlmaSrv',
                exists: p => p === 'D:\\AlmaSrv\\bin\\alma-server.exe',
            })
        ).toBe('D:\\AlmaSrv\\bin\\alma-server.exe');

        expect(() =>
            resolveGoServerBinary({
                env: {},
                platform: 'linux',
                execPath: null,
                entryPath: null,
                resourcesPath: null,
                cwd: tmp,
                exists: () => false,
            })
        ).toThrow(/alma-server/);
    });

    it('fetches remote /api/quota and converts groups/buckets into AgyUsageWindow[]', async () => {
        const fetchMock = vi.fn(async () => ({
            ok: true,
            status: 200,
            json: async () => ({
                groups: [
                    {
                        name: 'Gemini Models',
                        buckets: [
                            { window: '5h', remaining_pct: 87.5, reset_time: '2026-12-08T08:24:50Z' },
                            { window: 'weekly', remaining_pct: 95, reset_time: '1970-01-01T00:00:00Z' },
                        ],
                    },
                    {
                        group: 'Claude Models',
                        buckets: [{ window: '5h', remaining_pct: 120, reset_time: '' }],
                    },
                ],
            }),
        })) as unknown as typeof fetch;

        const windows = await fetchRemoteAgyUsage(
            { baseURL: 'https://remote.example.com/', token: 'secret-token-value' },
            { timeoutMs: 5000, fetch: fetchMock }
        );

        expect(fetchMock).toHaveBeenCalledWith(
            'https://remote.example.com/api/quota',
            expect.objectContaining({
                method: 'GET',
                headers: expect.objectContaining({
                    Authorization: 'Bearer secret-token-value',
                }),
            })
        );
        expect(windows).toEqual([
            { group: 'Gemini Models', window: 'fiveHour', remaining: 87.5, resetsAt: '2026-12-08T08:24:50.000Z' },
            { group: 'Gemini Models', window: 'weekly', remaining: 95 },
            { group: 'Claude Models', window: 'fiveHour', remaining: 100 },
        ]);

        const errFetch = vi.fn(async () => ({ ok: false, status: 401 })) as unknown as typeof fetch;
        await expect(fetchRemoteAgyUsage({ baseURL: 'https://remote.example.com', token: 'secret-token-value' }, { fetch: errFetch })).rejects.toThrow(
            /HTTP 401/
        );
    });
});
