import { EventEmitter } from 'node:events';
import { describe, expect, it } from 'vitest';
import { BEGIN_SYNCHRONIZED_UPDATE as BSU, END_SYNCHRONIZED_UPDATE as ESU, withSynchronizedOutput } from './synchronized-output.js';

class FakeStdout extends EventEmitter {
    rows = 24;
    columns = 80;
    isTTY = true;
    writes: unknown[][] = [];
    write(...args: unknown[]): boolean {
        this.writes.push(args);
        return true;
    }
}

describe('withSynchronizedOutput', () => {
    it('brackets every string write so a clear + redraw paints as one frame', () => {
        const real = new FakeStdout();
        const out = withSynchronizedOutput(real as unknown as NodeJS.WriteStream);

        const frame = '\x1b[2J\x1b[3J\x1b[H' + 'line 1\nline 2\n';
        out.write(frame);
        out.write('next', 'utf8');

        expect(real.writes).toEqual([[BSU + frame + ESU], [BSU + 'next' + ESU, 'utf8']]);
    });

    it('brackets Buffer writes and keeps the callback', () => {
        const real = new FakeStdout();
        const out = withSynchronizedOutput(real as unknown as NodeJS.WriteStream);
        const cb = () => {};

        out.write(Buffer.from('abc'), cb);

        const [chunk, passedCb] = real.writes[0];
        expect(Buffer.isBuffer(chunk)).toBe(true);
        expect((chunk as Buffer).toString()).toBe(BSU + 'abc' + ESU);
        expect(passedCb).toBe(cb);
    });

    it('leaves empty writes alone', () => {
        const real = new FakeStdout();
        const out = withSynchronizedOutput(real as unknown as NodeJS.WriteStream);

        out.write('');

        expect(real.writes).toEqual([['']]);
    });

    it('forwards size, TTY flags and resize events to the real stream', () => {
        const real = new FakeStdout();
        const out = withSynchronizedOutput(real as unknown as NodeJS.WriteStream);
        let resized = 0;
        const onResize = () => resized++;

        expect(out.rows).toBe(24);
        expect(out.columns).toBe(80);
        expect(out.isTTY).toBe(true);

        out.on('resize', onResize);
        real.rows = 40;
        real.emit('resize');
        expect(resized).toBe(1);
        expect(out.rows).toBe(40);

        out.off('resize', onResize);
        real.emit('resize');
        expect(resized).toBe(1);
        expect(real.listenerCount('resize')).toBe(0);
    });
});
