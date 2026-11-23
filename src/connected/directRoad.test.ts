// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';

interface FakeOpts {
    directUrl?: string;
    onStateChange?: (state: string, error?: string) => void;
}
const made = vi.hoisted(() => ({ clients: [] as Array<{ opts: FakeOpts; sent: string[] }>, directAnswers: false, readyThenDrop: false }));

vi.mock('@capacitor/preferences', () => ({ Preferences: { get: async () => ({ value: null }), set: async () => {}, remove: async () => {} } }));
vi.mock('@/lib/phoneConnection', () => ({ registerPhoneReconnect: () => {}, setPhoneConnectionState: () => {} }));
vi.mock('@/lib/relayE2E/client', () => ({
    RelayE2EClient: class {
        state = 'closed';
        sent: string[] = [];
        constructor(public opts: FakeOpts) {
            made.clients.push(this);
        }
        getState() {
            return this.state;
        }
        private set(s: string) {
            this.state = s;
            this.opts.onStateChange?.(s);
        }
        async connect() {
            if (this.state === 'ready') return;
            this.set('connecting');
            if (this.opts.directUrl && !made.directAnswers) {
                this.set('error');
                throw new Error('Failed to open relay tunnel');
            }
            this.set('ready');
        }
        async fetch(path: string) {
            await this.connect();
            this.sent.push(path);
            if (this.opts.directUrl && made.readyThenDrop) {
                this.set('closed');
                throw new Error('Relay tunnel closed');
            }
            return new Response(this.opts.directUrl ? 'direct' : 'relay');
        }
        openWebSocket() {
            return {};
        }
        close() {
            this.set('closed');
        }
    },
}));

import { installE2EBridge } from '../../ios/src/relay-e2e/bridge';
import { setSessionE2EConfig } from '../../ios/src/relay-e2e/config';

describe('handoff window LAN-direct road (Discord: jym)', () => {
    it('dials the LAN socket first, takes the relay when it fails, and never resends a request the LAN carried', async () => {
        installE2EBridge();
        const direct = 'ws://192.168.1.20:23003/__alma_e2e__';

        made.directAnswers = true;
        setSessionE2EConfig('https://relay.test', 'k'.repeat(43), direct);
        expect(await (await fetch('https://alma-e2e.local/api/threads')).text()).toBe('direct');
        expect(made.clients.at(-1)?.opts.directUrl).toBe(direct);

        // The handshake fails: the request goes through the relay, once.
        made.clients = [];
        made.directAnswers = false;
        setSessionE2EConfig('https://relay.test', 'k'.repeat(43), direct);
        expect(await (await fetch('https://alma-e2e.local/api/threads')).text()).toBe('relay');
        expect(made.clients.map(c => [c.opts.directUrl ?? 'relay', c.sent.length])).toEqual([
            [direct, 0],
            ['relay', 1],
        ]);
        // The rest of the session stays on the relay.
        expect(await (await fetch('https://alma-e2e.local/api/settings')).text()).toBe('relay');
        expect(made.clients).toHaveLength(2);

        // A request the LAN road carried before it dropped is not sent again.
        made.clients = [];
        made.directAnswers = true;
        made.readyThenDrop = true;
        setSessionE2EConfig('https://relay.test', 'k'.repeat(43), direct);
        await expect(fetch('https://alma-e2e.local/api/messages', { method: 'POST', body: '{}' })).rejects.toThrow('Relay tunnel closed');
        expect(made.clients.map(c => [c.opts.directUrl ?? 'relay', c.sent.length])).toEqual([
            [direct, 1],
            ['relay', 0],
        ]);
    });
});
