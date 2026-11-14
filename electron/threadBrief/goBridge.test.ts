import { describe, expect, it, vi } from 'vitest';
import { briefTurnEnd } from './goBridge';

describe('briefTurnEnd', () => {
    it('runs Node’s scheduler when the gate is off', () => {
        const post = vi.fn();
        const local = vi.fn();
        briefTurnEnd('', post, 't1', local);
        expect(local).toHaveBeenCalledOnce();
        expect(post).not.toHaveBeenCalled();
    });
    it('hands the turn end to Go when the gate is on, and logs a failure', async () => {
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        const post = vi.fn(async () => {
            throw new Error('down');
        });
        const local = vi.fn();
        briefTurnEnd('http://go', post, 't1', local);
        expect(post).toHaveBeenCalledWith('http://go', '/__alma_go/thread-briefs-node', { op: 'turn-end', threadId: 't1' });
        expect(local).not.toHaveBeenCalled();
        await new Promise(r => setTimeout(r, 0));
        expect(warn).toHaveBeenCalledWith('[ThreadBrief] schedule failed:', 'down');
        warn.mockRestore();
    });
});
