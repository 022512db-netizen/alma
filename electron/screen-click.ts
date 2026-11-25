/**
 * One pointer action from the phone, played out as a person's hand would:
 * the pointer arrives, then the button goes down, then up — each a moment
 * after the one before.
 *
 * Sent in the same instant (a motion, a press and a release one after
 * another), a native Wayland app on KWin loses most of the clicks: in a GTK4
 * window on Plasma 6, nine taps on nine buttons gave four or five digits, and
 * a gap after the motion alone, or between press and release alone, still
 * lost some. With both gaps every tap landed (Discord: tangcuyu, "KDE +
 * Wayland: 可以看到远程桌面，但是无法操作鼠标进行点击").
 */

import { BTN_LEFT, BTN_MIDDLE, BTN_RIGHT } from './wayland-pointer';

/** The pause after the pointer arrives and between press and release. 15ms was enough on the test machine. */
export const CLICK_STEP_MS = 20;
/** Between the two clicks of a double click. */
export const DOUBLE_CLICK_GAP_MS = 30;

export type PointerAction = 'move' | 'down' | 'up' | 'click' | 'double' | 'right' | 'middle';

export interface PointerSink {
    /** Puts the pointer where the action happens. */
    move(): unknown;
    button(code: number, pressed: boolean): void;
    wait(ms: number): Promise<void>;
}

export function buttonCode(button?: string): number {
    return button === 'right' ? BTN_RIGHT : button === 'middle' ? BTN_MIDDLE : BTN_LEFT;
}

export async function playPointer(action: PointerAction, button: number, sink: PointerSink): Promise<void> {
    await sink.move();
    if (action === 'move') return;
    await sink.wait(CLICK_STEP_MS);
    const click = async (code: number) => {
        sink.button(code, true);
        await sink.wait(CLICK_STEP_MS);
        sink.button(code, false);
    };
    switch (action) {
        case 'down':
            sink.button(button, true);
            return;
        case 'up':
            sink.button(button, false);
            return;
        case 'click':
            return click(button);
        case 'double':
            await click(BTN_LEFT);
            await sink.wait(DOUBLE_CLICK_GAP_MS);
            return click(BTN_LEFT);
        case 'right':
            return click(BTN_RIGHT);
        case 'middle':
            return click(BTN_MIDDLE);
    }
}
