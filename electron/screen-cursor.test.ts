import { describe, expect, it } from 'vitest';
import { screenCursorPlan } from './screen-cursor';

const base = { phonePointer: false, videoNative: false, videoHidesCursor: false, shotsHideCursor: false };

describe('screenCursorPlan', () => {
    it('keeps the Mac cursor in the picture in touch mode, whatever the capture', () => {
        for (const videoNative of [false, true]) {
            for (const videoHidesCursor of [false, true]) {
                const plan = screenCursorPlan({ ...base, videoNative, videoHidesCursor, shotsHideCursor: true });
                expect(plan).toEqual({ videoCursor: true, shotCursor: true, hideMacCursor: false });
            }
        }
    });

    it('leaves the cursor out of the native video in mouse mode, without hiding it on the Mac', () => {
        expect(screenCursorPlan({ ...base, phonePointer: true, videoNative: true, videoHidesCursor: true })).toEqual({
            videoCursor: false,
            shotCursor: false,
            hideMacCursor: false,
        });
    });

    it('leaves it out of the helper screenshots before the video is up', () => {
        expect(screenCursorPlan({ ...base, phonePointer: true, shotsHideCursor: true }).hideMacCursor).toBe(false);
    });

    it('falls back to hiding the Mac cursor when the picture cannot leave it out', () => {
        // Chromium's bridge page draws the cursor into the video.
        expect(screenCursorPlan({ ...base, phonePointer: true, videoNative: true, shotsHideCursor: true }).hideMacCursor).toBe(true);
        // An older helper never says it left the cursor out.
        expect(screenCursorPlan({ ...base, phonePointer: true }).hideMacCursor).toBe(true);
    });
});
