import { describe, expect, it } from 'vitest';
import { acpUserEnv, buildAcpEnv, withAcpUserEnv } from './acp-launch';

// A provider's own environment variables (Discord: Kotori0629).
describe('acpUserEnv', () => {
    it('keeps NAME → string pairs only', () => {
        expect(acpUserEnv({ CLAUDE_CONFIG_DIR: '/x/.claude-2', CLAUDE_CODE_EXECUTABLE: '/usr/local/bin/claude233', 'BAD-NAME': 'v', N: 3 })).toEqual({
            CLAUDE_CONFIG_DIR: '/x/.claude-2',
            CLAUDE_CODE_EXECUTABLE: '/usr/local/bin/claude233',
        });
        expect(acpUserEnv(null)).toBeUndefined();
        expect(acpUserEnv(['A=1'])).toBeUndefined();
        expect(acpUserEnv({})).toBeUndefined();
    });

    it('goes over the env Alma built, and wins in the spawn env', () => {
        const env = withAcpUserEnv({ ANTHROPIC_AUTH_TOKEN: 'k', ANTHROPIC_BASE_URL: 'a' }, { ANTHROPIC_BASE_URL: 'b', CLAUDE_CONFIG_DIR: '/c' });
        expect(env).toEqual({ ANTHROPIC_AUTH_TOKEN: 'k', ANTHROPIC_BASE_URL: 'b', CLAUDE_CONFIG_DIR: '/c' });
        expect(buildAcpEnv('claude-agent-acp', env).CLAUDE_CONFIG_DIR).toBe('/c');
        expect(withAcpUserEnv(undefined, null)).toBeUndefined();
    });
});
