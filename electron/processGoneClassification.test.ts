/**
 * What counts as an incident decides what we see when a user says the app
 * vanished mid-task. Reported on alma@0.0.955: `Error: type=GPU reason=killed
 * exitCode=15` — a production error report for Chromium terminating its own GPU
 * process during a normal shutdown. Noise like that is not merely untidy, it
 * buries the crashes we go looking for.
 *
 * The rule under test is the one in main.ts. It is duplicated here rather than
 * imported because importing main.ts starts an Electron app; the point is to
 * pin the decision, and the comment above each case says what it protects.
 */

import { describe, expect, it } from 'vitest';

const SIGTERM = 15;
const SIGKILL = 9;

const STATUS_DLL_INIT_FAILED_LOGOFF = -1073741205; // 0xC000026B — Windows logoff/shutdown

const isRoutineProcessExit = (reason: string, exitCode: number, isIntentionalQuit: boolean): boolean =>
    isIntentionalQuit || reason === 'clean-exit' || (reason === 'killed' && exitCode === SIGTERM) || exitCode === STATUS_DLL_INIT_FAILED_LOGOFF;

describe('process-gone classification', () => {
    it('treats the reported GPU shutdown as routine', () => {
        // The exact event from Sentry.
        expect(isRoutineProcessExit('killed', SIGTERM, false)).toBe(true);
    });

    it('keeps reporting a child the OS killed under memory pressure', () => {
        // SIGKILL was not a request. This is the evidence for the "app exits
        // mid-task" reports, so it must never be filtered out as shutdown noise.
        expect(isRoutineProcessExit('killed', SIGKILL, false)).toBe(false);
    });

    it('keeps reporting genuine crashes', () => {
        for (const reason of ['crashed', 'abnormal-exit', 'launch-failed', 'oom', 'integrity-failure']) {
            expect(isRoutineProcessExit(reason, 133, false), reason).toBe(false);
        }
    });

    it('stays quiet for anything during an intentional quit', () => {
        // Processes die in whatever order they die in while the app closes;
        // none of it is news.
        expect(isRoutineProcessExit('crashed', 133, true)).toBe(true);
        expect(isRoutineProcessExit('killed', SIGKILL, true)).toBe(true);
    });

    it('treats a clean exit as routine', () => {
        expect(isRoutineProcessExit('clean-exit', 0, false)).toBe(true);
    });

    it('treats a Windows logoff killing the GPU process as routine', () => {
        // The exact event from Sentry ALMA-42J: type=GPU reason=crashed
        // exitCode=-1073741205 (0xC000026B STATUS_DLL_INIT_FAILED_LOGOFF) —
        // the window station shutting down at user logoff, not a GPU fault.
        expect(isRoutineProcessExit('crashed', STATUS_DLL_INIT_FAILED_LOGOFF, false)).toBe(true);
    });

    it('still reports a real Windows access violation', () => {
        // 0xC0000005 STATUS_ACCESS_VIOLATION — a genuine native crash.
        expect(isRoutineProcessExit('crashed', -1073741819, false)).toBe(false);
    });
});
