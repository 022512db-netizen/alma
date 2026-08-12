/**
 * When does a registered generation count as dead?
 *
 * Reported on 0.0.958: a thread whose last turn completed at 02:52 accepted
 * Telegram messages at 03:55 and 06:50 as steering for an in-flight generation
 * that had been over for an hour. They were stored as user-steer-*, queued for
 * a turn that never came, and the model was never called — no trace rows exist
 * in that window. The guard was `activeGenerations.has(threadId)`: one map,
 * written from one place, cleared from eight, and a single path that skips a
 * delete wedges the thread for the life of the process.
 *
 * The replacement asks whether anything is actually running. The dangerous half
 * is the false positive: isGenerating is written shortly AFTER the controller is
 * registered, so a healthy generation briefly looks idle, and killing it then
 * would break Stop and steering on every turn. Hence the grace window, and
 * hence the third test below.
 *
 * Duplicated from server.ts rather than imported, because importing it starts
 * the API server.
 */

import { describe, expect, it } from 'vitest';

const GRACE_MS = 60_000;

const isLive = (o: { registered: boolean; aborted: boolean; dbIdle: boolean; msSinceFirstSeen: number }): boolean => {
    if (!o.registered) return false;
    const idleLongEnough = o.dbIdle && o.msSinceFirstSeen > GRACE_MS;
    return !o.aborted && !idleLongEnough;
};

const live = (over: Partial<Parameters<typeof isLive>[0]> = {}) => isLive({ registered: true, aborted: false, dbIdle: false, msSinceFirstSeen: 0, ...over });

describe('stale generation guard', () => {
    it('says a running generation is live', () => {
        expect(live()).toBe(true);
        expect(live({ msSinceFirstSeen: 10 * 60_000 })).toBe(true); // long turns are normal
    });

    it('says nothing registered is not live', () => {
        expect(live({ registered: false })).toBe(false);
    });

    it('protects a generation that is still starting up', () => {
        // The false positive that would matter most: the database has not caught
        // up yet, and killing this would break Stop and steering for every turn.
        expect(live({ dbIdle: true, msSinceFirstSeen: 0 })).toBe(true);
        expect(live({ dbIdle: true, msSinceFirstSeen: GRACE_MS })).toBe(true);
    });

    it('calls it dead once the database has said idle for long enough', () => {
        // The reported wedge: an hour past the end of the turn.
        expect(live({ dbIdle: true, msSinceFirstSeen: GRACE_MS + 1 })).toBe(false);
        expect(live({ dbIdle: true, msSinceFirstSeen: 60 * 60_000 })).toBe(false);
    });

    it('needs no patience for an aborted controller', () => {
        // Nothing is running behind it, whatever the database says.
        expect(live({ aborted: true })).toBe(false);
        expect(live({ aborted: true, dbIdle: false, msSinceFirstSeen: 0 })).toBe(false);
    });
});
