import { describe, expect, it } from 'vitest';
import { linkDropLines } from './link-drops';

describe('linkDropLines', () => {
    // Same lines as server-go's TestLinkDropLines.
    it('renders one line per drop, cause first', () => {
        const lines = linkDropLines({
            device: 'iPad16,3',
            drops: [
                { at: '2026-11-26T07:39:20.120Z', cause: 'heartbeat', route: 'relay', lived: 312.4, network: 'cellular', detail: 'no pong to two pings' },
                { at: '2026-11-26T07:41:02.000Z', cause: 'server-closed', route: 'relay', network: 'wifi', detail: 'close 1012 Desktop reconnected' },
                { cause: '' },
                'junk',
            ],
        });
        expect(lines).toEqual([
            'phone link drop (iPad16,3) at 2026-11-26T07:39:20.120Z: heartbeat on relay, up 312.4s, cellular — no pong to two pings',
            'phone link drop (iPad16,3) at 2026-11-26T07:41:02.000Z: server-closed on relay, wifi — close 1012 Desktop reconnected',
        ]);
    });

    it('keeps a phone string to one bounded line', () => {
        const [line] = linkDropLines({ drops: [{ cause: 'socket-error', detail: `a\nb\r\nc ${'x'.repeat(400)}` }] });
        expect(line).not.toMatch(/[\r\n]/);
        expect([...line].length).toBeLessThan(400);
        expect(linkDropLines(null)).toEqual([]);
    });
});
