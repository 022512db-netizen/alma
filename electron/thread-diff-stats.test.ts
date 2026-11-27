import { describe, expect, it } from 'vitest';
import { computeThreadDiffStats, lineDiffCounts } from './thread-diff-stats';

const msg = (...parts: any[]) => ({ message: { parts } });
const write = (file_path: string, content: string, state = 'done') => ({ type: 'tool-Write', state, input: { file_path, content } });
const edit = (file_path: string, old_string: string, new_string: string, replace_all?: boolean) => ({
    type: 'tool-Edit',
    state: 'output-available',
    input: { file_path, old_string, new_string, replace_all },
});

describe('computeThreadDiffStats', () => {
    // Discord: tangcuyu — the count kept growing as files were rewritten.
    it('counts a rewritten, edited file once, by its final content', () => {
        const stats = computeThreadDiffStats([
            msg(write('/f', '1\n2\n3'), edit('/g', 'a\nb\nc', 'a\nB\nc')),
            msg(write('/f', '1\n2\n3\n4'), edit('/f', '4', '4\n5'), edit('/f', '\n', '\n\n', true), edit('/g', 'x\ny', 'y\nx')),
        ]);
        expect(stats).toEqual({ additions: 11, deletions: 2, filesChanged: 2 });
    });

    it('matches the Go port fixture', () => {
        const stats = computeThreadDiffStats([
            msg(
                write('/a', '1\n2\n3'),
                write('/z', '1', 'input-available'),
                edit('/b', 'x', 'y\nz'),
                edit('/b', 'a\nb\nc', ''),
                edit('/c', '😀', 'ab'),
                edit('/c', 'ab', 'abc'),
                edit('/c', 'same', 'same'),
            ),
        ]);
        expect(stats).toEqual({ additions: 7, deletions: 6, filesChanged: 3 });
    });

    it('counts the lines an edit changed', () => {
        expect(lineDiffCounts('', '')).toEqual({ added: 0, removed: 0 });
        expect(lineDiffCounts('', 'a')).toEqual({ added: 1, removed: 0 });
        expect(lineDiffCounts('a\nb\nc', 'a\nc')).toEqual({ added: 0, removed: 1 });
        expect(lineDiffCounts('a\nb', 'b\na')).toEqual({ added: 1, removed: 1 });
        expect(lineDiffCounts('x\ny\nz', 'y\nz\nw')).toEqual({ added: 1, removed: 1 });
    });
});
