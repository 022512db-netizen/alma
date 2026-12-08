import fs from 'fs';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { parsePrompt } from '../../shared/lib/herdr/prompt';
import { waitsOnPerson } from './core-status';

// A HERDR Core note typed into a lead Claude carries a child's last lines: its numbered choice and "Esc to
// cancel" are the child's, not a dialog on this screen (X: @Orz_C). desktop-native's prompt_hc_test.go.
const screen = `⏺ Started t7 on the build.

❯ <hc>t7 build exited (exit 0). Last lines:
  Do you want to proceed?
  ❯ 1. Yes
    2. No
  Esc to cancel
  Read: hc read t7</hc>
────────────────────────────────────────
❯ 
────────────────────────────────────────
`;

describe('HERDR Core notes', () => {
    it('are no dialog', () => {
        expect(waitsOnPerson(screen)).toBe(false);
        expect(parsePrompt(screen)).toBeNull();
        // The same rows unquoted, where a dialog stands: in the input box's place.
        const bare = screen.replace('<hc>', '').replace('</hc>', '').replace(/─+\n❯ \n─+\n$/, '');
        expect(waitsOnPerson(bare)).toBe(true);
        expect(parsePrompt(bare)).not.toBeNull();
        // Left above the input box, they are the transcript's (X: @Orz_C).
        const above = screen.replace('<hc>', '').replace('</hc>', '');
        expect(waitsOnPerson(above)).toBe(false);
        expect(parsePrompt(above)).toBeNull();
    });

    it('end at the input box when cut off', () => {
        const cut = '❯ <hc from="t6k">pick one:\n  1. Yes\n  2. No\n  Enter to confirm\n────────────────\n❯ \n────────────────\n';
        expect(waitsOnPerson(cut)).toBe(false);
        expect(parsePrompt(cut)).toBeNull();
    });

    it('leave the dialog under them', () => {
        const ansi = fs.readFileSync(
            path.join(__dirname, '../../desktop-native/internal/herdr/testdata/ask-screens/cjk-56x47-core.ansi'),
            'utf8',
        );
        // eslint-disable-next-line no-control-regex
        const plain = ansi.replace(/\x1b\[[0-9;?]*[a-zA-Z]/g, '').replace(/\x1b\][^\x07]*\x07/g, '');
        const p = parsePrompt(plain);
        expect(p?.options.length).toBeGreaterThanOrEqual(4);
        expect(p?.options[0].label.startsWith('Android')).toBe(true);
    });
});
