import { describe, expect, it } from 'vitest';
import { buildClaudeCodeAgentEnv } from './agentSpawnEnv';

describe('buildClaudeCodeAgentEnv', () => {
    it('keeps the inherited Windows Path (System32) under a single key', () => {
        const base = {
            Path: 'C:\\WINDOWS\\system32;C:\\WINDOWS;C:\\Program Files\\nodejs\\',
            ComSpec: 'C:\\WINDOWS\\system32\\cmd.exe',
            SystemRoot: 'C:\\WINDOWS',
            APPDATA: 'C:\\Users\\u\\AppData\\Roaming',
            LOCALAPPDATA: 'C:\\Users\\u\\AppData\\Local',
        };
        const env = buildClaudeCodeAgentEnv(base, 'task-1', 'win32', 'C:\\Users\\u');
        const pathKeys = Object.keys(env).filter(k => k.toLowerCase() === 'path');
        expect(pathKeys).toEqual(['Path']);
        expect(env.Path).toBe(
            'C:\\Users\\u\\AppData\\Roaming\\npm;C:\\Users\\u\\AppData\\Local\\Programs\\nodejs;C:\\WINDOWS\\system32;C:\\WINDOWS;C:\\Program Files\\nodejs\\'
        );
        expect(env.ComSpec).toBe(base.ComSpec);
        expect(env.SystemRoot).toBe(base.SystemRoot);
        expect(env.ALMA_AGENT_ID).toBe('task-1');
    });

    it('collapses PATH/Path duplicates on Windows', () => {
        const env = buildClaudeCodeAgentEnv({ PATH: '', Path: 'C:\\WINDOWS\\system32' }, 't', 'win32', 'C:\\Users\\u');
        expect(Object.keys(env).filter(k => k.toLowerCase() === 'path')).toEqual(['Path']);
        expect(env.Path?.endsWith(';C:\\WINDOWS\\system32')).toBe(true);
    });

    it('prepends the extra dirs to PATH on POSIX and scrubs the nested-session guard', () => {
        const env = buildClaudeCodeAgentEnv({ PATH: '/usr/bin:/bin', CLAUDECODE: '1', CLAUDE_CODE_ENTRYPOINT: 'cli' }, 't', 'darwin', '/Users/u');
        expect(env.PATH).toBe('/Users/u/.local/bin:/Users/u/.local/share/mise/installs/node/22.22.0/bin:/usr/local/bin:/opt/homebrew/bin:/usr/bin:/bin');
        expect(env.CLAUDECODE).toBeUndefined();
        expect(env.CLAUDE_CODE_ENTRYPOINT).toBeUndefined();
    });
});
