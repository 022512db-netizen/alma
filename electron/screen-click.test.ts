import { describe, expect, it } from 'vitest';
import { CLICK_STEP_MS, DOUBLE_CLICK_GAP_MS, buttonCode, playPointer, type PointerAction } from './screen-click';
import { BTN_LEFT, BTN_MIDDLE, BTN_RIGHT } from './wayland-pointer';

/** What the sink saw, in order: 'move', 'wait N', '+code' (press), '-code' (release). */
async function play(action: PointerAction, button = BTN_LEFT): Promise<string[]> {
    const seen: string[] = [];
    await playPointer(action, button, {
        move: () => seen.push('move'),
        button: (code, pressed) => seen.push(`${pressed ? '+' : '-'}${code}`),
        wait: async ms => {
            seen.push(`wait ${ms}`);
        },
    });
    return seen;
}

const step = `wait ${CLICK_STEP_MS}`;

describe('playPointer', () => {
    // KDE + Wayland (Discord: tangcuyu): a motion, press and release sent in
    // one instant lost most clicks in a GTK4 app; each step needs a moment.
    it('lets the pointer arrive before the press, and holds the button a moment', async () => {
        expect(await play('click')).toEqual(['move', step, `+${BTN_LEFT}`, step, `-${BTN_LEFT}`]);
    });

    it('presses the button it was given', async () => {
        expect(await play('click', BTN_RIGHT)).toEqual(['move', step, `+${BTN_RIGHT}`, step, `-${BTN_RIGHT}`]);
    });

    it('clicks twice for a double click, left button', async () => {
        expect(await play('double', BTN_RIGHT)).toEqual([
            'move',
            step,
            `+${BTN_LEFT}`,
            step,
            `-${BTN_LEFT}`,
            `wait ${DOUBLE_CLICK_GAP_MS}`,
            `+${BTN_LEFT}`,
            step,
            `-${BTN_LEFT}`,
        ]);
    });

    it('right and middle click their own buttons', async () => {
        expect(await play('right')).toEqual(['move', step, `+${BTN_RIGHT}`, step, `-${BTN_RIGHT}`]);
        expect(await play('middle')).toEqual(['move', step, `+${BTN_MIDDLE}`, step, `-${BTN_MIDDLE}`]);
    });

    it('a drag presses and lets go after the pointer arrives', async () => {
        expect(await play('down')).toEqual(['move', step, `+${BTN_LEFT}`]);
        expect(await play('up')).toEqual(['move', step, `-${BTN_LEFT}`]);
    });

    it('a move only moves, without waiting', async () => {
        expect(await play('move')).toEqual(['move']);
    });

    it('waits for a move that takes time before going on', async () => {
        const seen: string[] = [];
        await playPointer('click', BTN_LEFT, {
            move: async () => {
                await new Promise(r => setTimeout(r, 5));
                seen.push('moved');
            },
            button: (code, pressed) => seen.push(`${pressed ? '+' : '-'}${code}`),
            wait: async () => undefined,
        });
        expect(seen).toEqual(['moved', `+${BTN_LEFT}`, `-${BTN_LEFT}`]);
    });
});

describe('buttonCode', () => {
    it('names the Linux button codes', () => {
        expect(buttonCode()).toBe(BTN_LEFT);
        expect(buttonCode('left')).toBe(BTN_LEFT);
        expect(buttonCode('right')).toBe(BTN_RIGHT);
        expect(buttonCode('middle')).toBe(BTN_MIDDLE);
    });
});
