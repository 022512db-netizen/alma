import { describe, expect, it } from 'vitest';
import { hasModelMarkers, stripModelMarkers, stripToolOutputMarkers } from './toolOutputMarkers';

// The exact shapes electron/tools/toolResultCleaner.ts and server.ts write.
const SPILL =
    '\n...[alma compacted 48213 chars — INCOMPLETE MODEL-VISIBLE OUTPUT; source EOF/page counts are NOT read coverage. Full output (1200 lines, 51234 bytes) saved to /Users/me/.config/alma/tool-overflow/Bash-stdout-abc.log. For full coverage, Read this existing archive with offset/limit through every page; grep/sed only establishes excerpt coverage. Do not re-fetch]...\n';
const PLAIN =
    '\n...[alma compacted 228 chars — INCOMPLETE MODEL-VISIBLE OUTPUT; no complete-read claim; rerun narrower commands or use BashOutput filter]...\n';
const STORAGE =
    '\n\n[TRUNCATED for storage: 2600000 → 50000 chars; full output saved to /tmp/tool-overflow/storage-output-x.log — read it with Read offset/limit or grep]';

describe('stripModelMarkers', () => {
    it('replaces the spill marker (with its archive path) by a plain ellipsis line', () => {
        const out = stripModelMarkers(`head line${SPILL}tail line`);
        expect(out).toBe('head line\n…\ntail line');
        expect(out).not.toMatch(/alma compacted|tool-overflow|MODEL-VISIBLE/);
    });

    it('handles the short marker and a path holding a bracket', () => {
        expect(stripModelMarkers(`a${PLAIN}b`)).toBe('a\n…\nb');
        const odd = '\n...[alma compacted 9 chars — Full output saved to /x/[weird]/y.log. Do not re-fetch]...\n';
        expect(stripModelMarkers(`a${odd}b`)).toBe('a\n…\nb');
    });

    it('drops the storage-cap suffix', () => {
        const out = stripModelMarkers(`kept text${STORAGE}`);
        expect(out).toBe('kept text\n…');
        expect(out).not.toContain('TRUNCATED');
        expect(stripModelMarkers('x\n\n[TRUNCATED for storage: 120000 chars]')).toBe('x\n…');
    });

    it('both at once: a compacted value that was then capped for storage', () => {
        const out = stripModelMarkers(`start${SPILL}middle${STORAGE}`);
        expect(out).toBe('start\n…\nmiddle\n…');
    });

    it('leaves ordinary text (and other bracketed text) alone', () => {
        const text = 'normal output [1/3] done\n[alma] is a word here';
        expect(hasModelMarkers(text)).toBe(false);
        expect(stripModelMarkers(text)).toBe(text);
    });
});

describe('stripToolOutputMarkers', () => {
    it('cleans every string of a structured output', () => {
        const output = { stdout: `out${SPILL}end`, stderr: '', exitCode: 0, nested: [{ content: `c${STORAGE}` }] };
        const cleaned = stripToolOutputMarkers(output);
        expect(cleaned).toEqual({ stdout: 'out\n…\nend', stderr: '', exitCode: 0, nested: [{ content: 'c\n…' }] });
        // The stored value is untouched: the model still needs the archive path.
        expect(output.stdout).toContain('tool-overflow');
    });

    it('returns the same reference when there is nothing to strip', () => {
        const output = { stdout: 'fine', list: ['a', 'b'] };
        expect(stripToolOutputMarkers(output)).toBe(output);
        expect(stripToolOutputMarkers(null)).toBe(null);
        expect(stripToolOutputMarkers('plain')).toBe('plain');
    });
});
