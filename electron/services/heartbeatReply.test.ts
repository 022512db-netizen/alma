import { describe, expect, it } from 'vitest';
import { isHeartbeatOkText, isQuietHeartbeatCompletion } from './heartbeatReply';

const msg = (...texts: string[]) => ({ parts: [{ type: 'step-start' }, ...texts.map(text => ({ type: 'text', text }))] });

describe('heartbeat all-clear', () => {
    it('recognizes the bare token and a token after a short preamble', () => {
        expect(isHeartbeatOkText('HEARTBEAT_OK')).toBe(true);
        expect(isHeartbeatOkText('  heartbeat_ok \n')).toBe(true);
        expect(isHeartbeatOkText('Checked inbox, nothing new.\n\nHEARTBEAT_OK')).toBe(true);
    });

    it('treats a real alert as an alert', () => {
        expect(isHeartbeatOkText('Your 3pm meeting moved to 4pm.')).toBe(false);
        expect(isHeartbeatOkText('')).toBe(false);
    });

    // Discord (Lutra.x): the heartbeat thread pinged on every OK round.
    it('silences only heartbeat turns that ended in the all-clear', () => {
        expect(isQuietHeartbeatCompletion('heartbeat', msg('HEARTBEAT_OK'))).toBe(true);
        expect(isQuietHeartbeatCompletion('heartbeat', msg('Disk is 95% full.'))).toBe(false);
        // A normal chat that happens to echo the token still notifies as before.
        expect(isQuietHeartbeatCompletion(undefined, msg('HEARTBEAT_OK'))).toBe(false);
        // Tool-only heartbeat turn: no text, nothing to call all-clear.
        expect(isQuietHeartbeatCompletion('heartbeat', { parts: [{ type: 'tool-Bash' }] })).toBe(false);
        expect(isQuietHeartbeatCompletion('heartbeat', null)).toBe(false);
    });
});
