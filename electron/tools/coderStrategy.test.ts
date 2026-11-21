import { describe, expect, it } from 'vitest';
import { pickCoderStrategy } from './coderStrategy';

const acp = { id: 'p1', type: 'acp', name: 'Codex' };
const env = (claude: string | null) => ({
    claudeCodePath: () => claude,
    provider: (id: string) => (id === 'p1' ? acp : null),
});

describe('pickCoderStrategy', () => {
    it('Auto runs the built-in agent even when a claude CLI is installed', () => {
        expect(pickCoderStrategy('__auto__', env('/Users/x/.local/bin/claude'))).toEqual({ kind: 'builtin', displayName: 'Built-in agent' });
        expect(pickCoderStrategy(undefined, env('/Users/x/.local/bin/claude')).kind).toBe('builtin');
        expect(pickCoderStrategy('', env('/usr/local/bin/claude')).kind).toBe('builtin');
    });

    it('Claude Code runs only when picked, and falls back with a warning when missing', () => {
        expect(pickCoderStrategy('__claude_code__', env('/usr/local/bin/claude')).kind).toBe('claude-code');
        const missing = pickCoderStrategy('__claude_code__', env(null));
        expect(missing.kind).toBe('builtin');
        expect(missing.warning).toContain('unavailable');
    });

    it('an ACP provider id runs that provider; an unknown id falls back', () => {
        const picked = pickCoderStrategy('p1', env(null));
        expect(picked.kind).toBe('acp');
        expect(picked.kind === 'acp' && picked.provider).toBe(acp);
        expect(pickCoderStrategy('gone', env('/usr/local/bin/claude'))).toMatchObject({ kind: 'builtin', warning: expect.stringContaining('not found') });
        expect(pickCoderStrategy('__builtin__', env('/usr/local/bin/claude')).kind).toBe('builtin');
    });
});
