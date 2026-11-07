import { Readable, Writable } from 'stream';
import { pipeline } from 'stream/promises';
import JSZip from 'jszip';
import { describe, expect, it } from 'vitest';
import { threadsJsonChunks } from './dataExportStream';

const join = (items: unknown[], toJson: (x: unknown) => unknown = x => x) => Buffer.concat([...threadsJsonChunks(items, toJson)]).toString('utf8');

describe('threadsJsonChunks', () => {
    it('matches JSON.stringify(all, null, 2) byte for byte', () => {
        const items = [
            { id: 'a', title: 'line\nbreak "quoted"', messages: [{ role: 'user', parts: [{ type: 'text', text: '多行\n文本' }] }] },
            { id: 'b', messages: [], nested: { x: [1, 2, { y: null }] } },
            { id: 'c', empty: {}, list: [] },
        ];
        expect(join(items)).toBe(JSON.stringify(items, null, 2));
        expect(join([items[0]])).toBe(JSON.stringify([items[0]], null, 2));
        expect(join([])).toBe(JSON.stringify([], null, 2));
    });

    it('builds each item only when the stream pulls it', () => {
        const built: number[] = [];
        const gen = threadsJsonChunks([1, 2, 3], n => {
            built.push(n);
            return { n };
        });
        gen.next();
        expect(built).toEqual([1]);
        gen.next();
        expect(built).toEqual([1, 2]);
    });

    it('round-trips through a streamed JSZip archive', async () => {
        const items = Array.from({ length: 50 }, (_, i) => ({ id: `t${i}`, messages: [{ text: 'x'.repeat(5000) + i }] }));
        const zip = new JSZip();
        zip.file(
            'threads.json',
            Readable.from(
                threadsJsonChunks(items, x => x),
                { objectMode: false }
            )
        );
        zip.file('manifest.json', '{}');
        // The server pipes JSZip's (readable-stream v2) output with
        // stream/promises' pipeline; do the same here.
        const chunks: Buffer[] = [];
        const sink = new Writable({
            write(chunk, _enc, cb) {
                chunks.push(chunk);
                cb();
            },
        });
        await pipeline(zip.generateNodeStream({ type: 'nodebuffer', streamFiles: true, compression: 'DEFLATE' }), sink);
        const back = await JSZip.loadAsync(Buffer.concat(chunks));
        expect(JSON.parse(await back.file('threads.json')!.async('string'))).toEqual(items);
        expect(await back.file('manifest.json')!.async('string')).toBe('{}');
    });
});
