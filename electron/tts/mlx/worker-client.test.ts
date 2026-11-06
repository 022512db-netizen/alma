import { EventEmitter } from 'events';
import { PassThrough } from 'stream';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MlxWorkerClient } from './worker-client';

class FakeChild extends EventEmitter {
    stdin = new PassThrough();
    stdout = new PassThrough();
    stderr = new PassThrough();
    killed = false;
    requests: { id: number; text: string }[] = [];
    constructor() {
        super();
        let buf = '';
        this.stdin.on('data', d => {
            buf += String(d);
            const lines = buf.split('\n');
            buf = lines.pop() ?? '';
            for (const l of lines) if (l) this.requests.push(JSON.parse(l));
            this.emit('request');
        });
    }
    say(obj: unknown) {
        this.stdout.write(JSON.stringify(obj) + '\n');
    }
    kill() {
        this.killed = true;
        setImmediate(() => this.emit('exit', null));
        return true;
    }
}

function make(opts: Partial<ConstructorParameters<typeof MlxWorkerClient>[0]> = {}) {
    const children: FakeChild[] = [];
    const spawn = vi.fn(() => {
        const c = new FakeChild();
        children.push(c);
        return c;
    });
    const client = new MlxWorkerClient({
        launch: () => ({ command: 'python3', args: ['w.py'], env: {} as NodeJS.ProcessEnv }),
        spawn: spawn as never,
        log: () => {},
        ...opts,
    });
    return { client, spawn, children };
}

const pcm = (values: number[]) => Buffer.from(new Float32Array(values).buffer).toString('base64');

afterEach(() => vi.useRealTimers());

describe('MlxWorkerClient', () => {
    it('waits for ready, then returns float PCM per sentence', async () => {
        const { client, children } = make();
        const started = client.start();
        children[0].say({ event: 'ready', sampleRate: 24000 });
        await started;
        expect(client.running).toBe(true);

        const p = client.synth('你好。');
        await new Promise(r => children[0].once('request', r));
        const req = children[0].requests[0];
        expect(req.text).toBe('你好。');
        children[0].say({ id: req.id, ok: true, sampleRate: 24000, pcm: pcm([0.25, -0.5]) });
        const r = await p;
        expect(r.sampleRate).toBe(24000);
        expect(Array.from(r.samples)).toEqual([0.25, -0.5]);
        client.stop();
    });

    it('ignores library noise on stdout', async () => {
        const { client, children } = make();
        const started = client.start();
        children[0].stdout.write('Fetching 10 files: 100%\n');
        children[0].say({ event: 'ready', sampleRate: 24000 });
        await expect(started).resolves.toBeUndefined();
        client.stop();
    });

    it('rejects the load on a fatal event, and starts afresh next time', async () => {
        const { client, children, spawn } = make();
        const started = client.start();
        children[0].say({ event: 'fatal', error: 'ValueError: Model type cosyvoice2 not supported' });
        await expect(started).rejects.toThrow('not supported');
        const again = client.start();
        expect(spawn).toHaveBeenCalledTimes(2);
        children[1].say({ event: 'ready', sampleRate: 24000 });
        await again;
        client.stop();
    });

    it('rejects when the launch config cannot be built (engine not installed)', async () => {
        const { client, spawn } = make({
            launch: () => {
                throw new Error('cosyvoice2 model is not installed');
            },
        });
        await expect(client.start()).rejects.toThrow('not installed');
        expect(spawn).not.toHaveBeenCalled();
    });

    it('rejects everything in flight when the worker dies', async () => {
        const { client, children } = make();
        const started = client.start();
        children[0].say({ event: 'ready', sampleRate: 24000 });
        await started;
        const p = client.synth('一。');
        await new Promise(r => children[0].once('request', r));
        children[0].emit('exit', 1);
        await expect(p).rejects.toThrow('exited');
        expect(client.running).toBe(false);
    });

    it('passes a per-sentence error through', async () => {
        const { client, children } = make();
        const started = client.start();
        children[0].say({ event: 'ready', sampleRate: 24000 });
        await started;
        const p = client.synth('一。');
        await new Promise(r => children[0].once('request', r));
        children[0].say({ id: children[0].requests[0].id, ok: false, error: 'RuntimeError: boom' });
        await expect(p).rejects.toThrow('boom');
        client.stop();
    });

    it('times out a load that never finishes and kills the worker', async () => {
        vi.useFakeTimers();
        const { client, children } = make({ loadTimeoutMs: 1000 });
        const started = client.start();
        vi.advanceTimersByTime(1001);
        await expect(started).rejects.toThrow('too long');
        expect(children[0].killed).toBe(true);
    });

    it('times out a stuck sentence and stops the worker', async () => {
        const { client, children } = make({ synthTimeoutMs: 20 });
        const started = client.start();
        children[0].say({ event: 'ready', sampleRate: 24000 });
        await started;
        await expect(client.synth('一。')).rejects.toThrow('timed out');
        expect(children[0].killed).toBe(true);
    });

    it('stops after a quiet spell', async () => {
        const { client, children } = make({ idleMs: 20 });
        const started = client.start();
        children[0].say({ event: 'ready', sampleRate: 24000 });
        await started;
        const p = client.synth('一。');
        await new Promise(r => children[0].once('request', r));
        children[0].say({ id: children[0].requests[0].id, ok: true, sampleRate: 24000, pcm: pcm([0]) });
        await p;
        await new Promise(r => setTimeout(r, 60));
        expect(children[0].killed).toBe(true);
        expect(client.running).toBe(false);
    });

    it('stops a warmed-up worker nobody used', async () => {
        const { client, children } = make({ idleMs: 20 });
        const started = client.start();
        children[0].say({ event: 'ready', sampleRate: 24000 });
        await started;
        await new Promise(r => setTimeout(r, 60));
        expect(children[0].killed).toBe(true);
    });
});
