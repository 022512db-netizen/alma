// A pane's latest turn, as the sidebar shows it under the tab's title.

import { describe, expect, it } from 'vitest';
import { imagePathsIn, latestTask, parseSnapshot } from './models';

const snapshot = (extra: Record<string, unknown>) =>
    parseSnapshot({
        panes: [{ pane_id: 'w1:p1', workspace_id: 'w1', tab_id: 'w1:t1', agent: 'claude', terminal_title_stripped: '✳ Fix the toast', ...extra }],
    });

describe('latestTask', () => {
    it('is the turn title the host sends', () => {
        const [p] = snapshot({ turn_title: 'Sidebar shows the latest task' }).panes;
        expect(p.turnTitle).toBe('Sidebar shows the latest task');
        expect(latestTask(p, 'Fix the toast')).toBe('Sidebar shows the latest task');
    });

    it('is nothing from an older host, or when it only repeats the title', () => {
        expect(latestTask(snapshot({}).panes[0], 'Fix the toast')).toBeNull();
        expect(latestTask(snapshot({ turn_title: 'Fix the toast' }).panes[0], 'Fix the toast')).toBeNull();
    });
});

describe('imagePathsIn', () => {
    it('finds a path after CJK punctuation, and stops at it', () => {
        expect(imagePathsIn('- 全开：/private/tmp/a-b/wide-top.png\n- 半开：/tmp/book.png。')).toEqual(['/private/tmp/a-b/wide-top.png', '/tmp/book.png']);
        expect(imagePathsIn('截图在 `/tmp/a.png`，和 ~/Desktop/b.JPG')).toEqual(['/tmp/a.png', '~/Desktop/b.JPG']);
        expect(imagePathsIn('(/tmp/x.webp)')).toEqual(['/tmp/x.webp']);
    });

    it("leaves URLs, words and other files alone", () => {
        expect(imagePathsIn('https://example.com/a.png and src/b.png and /tmp/a.png.bak and /tmp/notes.txt')).toEqual([]);
    });
});
