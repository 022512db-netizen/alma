import { describe, expect, it } from 'vitest';
import { aggregateThreadResources } from './aggregateThreadResources';

// eslint-disable-next-line @typescript-eslint/no-explicit-any
function bashMessage(command: string, stdout: string): any {
    return {
        id: `m-${Math.random()}`,
        message: {
            id: 'x',
            role: 'assistant',
            parts: [{ type: 'tool-Bash', state: 'done', toolCallId: 't1', input: { command }, output: { stdout } }],
        },
        metadata: {},
    };
}

describe('aggregateThreadResources server-URL harvesting', () => {
    it('collects a dev-server announcement and normalizes 0.0.0.0 to localhost', () => {
        const { outputs } = aggregateThreadResources([bashMessage('pnpm dev', 'Local: http://0.0.0.0:5173/')], null);
        expect(outputs.map(o => o.target)).toEqual(['http://localhost:5173/']);
    });

    it('ignores addresses from remote (ssh) command output', () => {
        const ss = 'LISTEN 0 128 0.0.0.0:22\nLISTEN 0 128 127.0.0.1:631';
        const { outputs } = aggregateThreadResources([bashMessage("ssh vps-alma 'sudo ss -lntp'", ss)], null);
        expect(outputs).toEqual([]);
    });

    it('ignores local network-diagnostic listings', () => {
        const ss = 'LISTEN 0.0.0.0:22\nLISTEN 127.0.0.1:631';
        const { outputs } = aggregateThreadResources([bashMessage('ss -lntp', ss)], null);
        expect(outputs).toEqual([]);
    });

    it('treats many distinct matches as a listing, not a server announcement', () => {
        const listing = ['127.0.0.1:80', '127.0.0.1:81', '127.0.0.1:82', '127.0.0.1:83'].join('\n');
        const { outputs } = aggregateThreadResources([bashMessage('cat somelog', listing)], null);
        expect(outputs).toEqual([]);
    });

    it('dedupes the same URL across repeated outputs', () => {
        const msgs = [bashMessage('pnpm dev', 'http://localhost:5173/'), bashMessage('pnpm dev', 'http://localhost:5173/')];
        const { outputs } = aggregateThreadResources(msgs, null);
        expect(outputs).toHaveLength(1);
    });
});
