import { describe, expect, it } from 'vitest';
import { HerdrCoreIds, machineIdOf, meshOf, readCoreIds } from './core-ids';

// hc 0.1.23's answers: hello's own core, machine.list's other cores.
const HELLO = { version: '0.1.23', core: { id: 'aaa', name: 'hq' }, features: [] };
const LISTED = {
    machines: [
        { name: 'box', id: 'bbb', host: 'studio', target: 'me@studio', state: 'connected' },
        { name: 'wsl-ubuntu', id: 'ccc', host: 'pc', target: 'wsl.exe -d Ubuntu -e sh -c', state: 'connected' },
    ],
};

describe('core ids (X: @Orz_C)', () => {
    it('names the core each terminal lives on', () => {
        const ids = readCoreIds(HELLO, LISTED);
        expect(machineIdOf('t7', ids)).toBe('aaa');
        expect(machineIdOf('box/t7', ids)).toBe('bbb');
        expect(machineIdOf('wsl-ubuntu/t2', ids)).toBe('ccc');
        expect(machineIdOf('gone/t1', ids)).toBeNull();
    });

    it('knows nothing from an hc that does not say', () => {
        const ids = readCoreIds({ features: [] }, { machines: [{ name: 'box', target: 'me@studio' }] });
        expect(machineIdOf('t7', ids)).toBeNull();
        expect(machineIdOf('box/t7', ids)).toBeNull();
        expect(machineIdOf('t7', readCoreIds(null, null))).toBeNull();
    });

    it('asks in the background, reports a change once, and keeps what a failed ask had', async () => {
        let now = 0;
        let fail = false;
        const asked: string[] = [];
        let changes = 0;
        const ids = new HerdrCoreIds(
            async method => {
                asked.push(method);
                if (fail) throw new Error('herdr_unavailable');
                return method === 'hello' ? HELLO : LISTED;
            },
            () => changes++,
            () => now
        );
        // Not known yet: read without waiting.
        expect(ids.of('box/t7')).toBeNull();
        await ids.refresh();
        expect(changes).toBe(1);
        expect(ids.of('box/t7')).toBe('bbb');
        expect(ids.of('t7')).toBe('aaa');
        const before = asked.length;
        now = 30_000;
        ids.of('t7');
        expect(asked.length).toBe(before);
        // Asked again after a minute: the same answer is no change.
        now = 61_000;
        ids.of('t7');
        await ids.refresh();
        expect(asked.length).toBe(before + 2);
        expect(changes).toBe(1);
        // hc down for a moment: the ids stay.
        fail = true;
        now = 200_000;
        await ids.refresh();
        expect(ids.of('box/t7')).toBe('bbb');
        expect(changes).toBe(1);
    });

    it('asks again soon for a machine it has not heard of', async () => {
        let now = 0;
        let asks = 0;
        const ids = new HerdrCoreIds(
            async method => {
                if (method === 'hello') asks++;
                return method === 'hello' ? HELLO : LISTED;
            },
            () => {},
            () => now
        );
        await ids.refresh();
        now = 11_000;
        expect(ids.of('new/t1')).toBeNull();
        expect(asks).toBe(2);
    });
});

describe('meshOf', () => {
    it('keys a terminal as the phone does, on every computer of the mesh', () => {
        // B's own t7, and A's `box/t7` for the same terminal.
        expect(meshOf('t7', 'core-b')).toEqual({ core: 'core-b', key: 'core-b|t7', own: true });
        expect(meshOf('box/t7', 'core-b')).toEqual({ core: 'core-b', key: 'core-b|t7', own: false });
        expect(meshOf('box/t7', null)).toBeNull();
    });
});
