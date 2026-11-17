import { describe, expect, it } from 'vitest';
import { screenCursorPlan } from './screen-cursor';

const base = { phonePointer: false, videoNative: false, videoHidesCursor: false, shotsHideCursor: false };

describe('screenCursorPlan', () => {
    it('keeps the Mac cursor in the picture in touch mode, whatever the capture', () => {
        for (const videoNative of [false, true]) {
            for (const videoHidesCursor of [false, true]) {
                const plan = screenCursorPlan({ ...base, videoNative, videoHidesCursor, shotsHideCursor: true });
                expect(plan).toEqual({ videoCursor: true, shotCursor: true, phoneDraws: false });
            }
        }
    });

    it('leaves the cursor out of the native video in mouse mode, without hiding it on the Mac', () => {
        expect(screenCursorPlan({ ...base, phonePointer: true, videoNative: true, videoHidesCursor: true })).toEqual({
            videoCursor: false,
            shotCursor: false,
            phoneDraws: true,
        });
    });

    it('leaves it out of the helper screenshots before the video is up', () => {
        expect(screenCursorPlan({ ...base, phonePointer: true, shotsHideCursor: true }).phoneDraws).toBe(true);
    });

    it('leaves the pointer to the Mac when the picture cannot leave its cursor out', () => {
        // Chromium's bridge page draws the cursor into the video.
        expect(screenCursorPlan({ ...base, phonePointer: true, videoNative: true, shotsHideCursor: true }).phoneDraws).toBe(false);
        // An older helper never says it left the cursor out.
        expect(screenCursorPlan({ ...base, phonePointer: true }).phoneDraws).toBe(false);
    });
});
