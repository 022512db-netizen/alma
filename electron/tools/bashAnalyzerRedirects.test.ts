import { describe, expect, it } from 'vitest';
import { quickLocalAnalysis, withoutHarmlessRedirects } from './bash-analyzer';

// A redirection that writes no file is no reason to ask (Discord: flydreamu2).
describe('harmless redirections', () => {
    it.each(['ls -la 2>&1', 'git status 2>&1', 'git log -3 2>/dev/null', 'cat a.txt >&2', 'grep -r foo . 2>&1 | head', 'ls &>/dev/null', 'git diff 2>&-'])(
        '%s runs without asking',
        cmd => {
            const r = quickLocalAnalysis(cmd);
            expect(r?.needsPermission).toBe(false);
            expect(r?.mightModifyFiles).toBe(false);
            expect(r?.description).toBe(`Execute: ${cmd}`);
        }
    );

    it.each(['ls -la > out.txt', 'ls 2>&1 > out.txt', 'echo x >> ~/.zshrc', 'cat a 2>err.log', 'ls >&file', 'rm -rf build 2>&1', 'ls 2>/dev/nullx'])('%s still asks', cmd => {
        expect(quickLocalAnalysis(cmd)?.needsPermission).toBe(true);
    });

    it('keeps what follows each one', () => {
        expect(withoutHarmlessRedirects('a 2>&1|b')).toBe('a  |b');
        expect(withoutHarmlessRedirects('a 2>/dev/null; b >&2')).toBe('a  ; b  ');
    });
});
