import type { ModelMessage } from 'ai';
import { describe, expect, it } from 'vitest';
import { imageOffloadAt, offloadedImageCount, offloadOldImages } from './imageOffload';

const png = (n: number) => Buffer.from(`image-${n}`).toString('base64');

function userImage(n: number): ModelMessage {
    return { role: 'user', content: [{ type: 'text', text: `look ${n}` }, { type: 'file', mediaType: 'image/png', data: png(n) }] } as ModelMessage;
}

function toolImage(n: number): ModelMessage {
    return {
        role: 'tool',
        content: [
            {
                type: 'tool-result',
                toolCallId: `c${n}`,
                toolName: 'Read',
                output: { type: 'content', value: [{ type: 'text', text: `shot ${n}` }, { type: 'file', mediaType: 'image/jpeg', data: { type: 'data', data: png(n) } }] },
            },
        ],
    } as ModelMessage;
}

const save = async (bytes: Buffer) => `/att/${bytes.toString()}.png`;

function images(messages: ModelMessage[]): string[] {
    const out: string[] = [];
    for (const m of messages) {
        if (!Array.isArray(m.content)) continue;
        for (const p of m.content as any[]) {
            if (p.type === 'file') out.push(Buffer.from(p.data, 'base64').toString());
            if (p.type === 'text' && p.text.startsWith('[An earlier image')) out.push(p.text);
            if (p.type === 'tool-result') {
                for (const b of p.output.value) {
                    if (b.type === 'file') out.push(Buffer.from(b.data.data, 'base64').toString());
                    if (b.type === 'text' && b.text.startsWith('[An earlier image')) out.push(b.text);
                }
            }
        }
    }
    return out;
}

describe('offloadedImageCount', () => {
    it('keeps everything below 16, then drops 8 at a time', () => {
        expect([0, 1, 15].map(n => offloadedImageCount(n))).toEqual([0, 0, 0]);
        expect([16, 20, 23].map(n => offloadedImageCount(n))).toEqual([8, 8, 8]);
        expect([24, 31, 32].map(n => offloadedImageCount(n))).toEqual([16, 16, 24]);
        // Never more than 15 live images, so a 20-image relay limit holds.
        for (let n = 0; n < 200; n++) expect(n - offloadedImageCount(n)).toBeLessThan(16);
    });

    it('takes the threshold from Settings: half of it goes at a time, 0 never', () => {
        expect([0, 9, 10, 15, 20].map(n => offloadedImageCount(n, 10))).toEqual([0, 0, 5, 10, 15]);
        expect([0, 16, 500].map(n => offloadedImageCount(n, 0))).toEqual([0, 0, 0]);
        for (let n = 0; n < 200; n++) expect(n - offloadedImageCount(n, 40)).toBeLessThan(40);
        expect([undefined, 'x', NaN, -3, 0, 1, 7.9, 40].map(imageOffloadAt)).toEqual([16, 16, 16, 0, 0, 2, 7, 40]);
    });
});

describe('offloadOldImages', () => {
    it('leaves a request with fewer than 16 images as it is', async () => {
        const messages = Array.from({ length: 15 }, (_, i) => userImage(i));
        expect(await offloadOldImages(messages, save)).toBe(messages);
    });

    it('sends every image when the threshold is 0', async () => {
        const messages = Array.from({ length: 40 }, (_, i) => userImage(i));
        expect(await offloadOldImages(messages, save, 0)).toBe(messages);
    });

    it('puts the oldest 8 back as saved paths, user and tool images alike', async () => {
        const messages = Array.from({ length: 16 }, (_, i) => (i % 2 ? toolImage(i) : userImage(i)));
        const out = await offloadOldImages(messages, save);
        const seen = images(out);
        expect(seen).toHaveLength(16);
        for (let i = 0; i < 8; i++) expect(seen[i]).toContain(`saved at /att/image-${i}.png`);
        for (let i = 8; i < 16; i++) expect(seen[i]).toBe(`image-${i}`);
        // The text beside an image stays.
        expect((out[0].content as any[])[0]).toEqual({ type: 'text', text: 'look 0' });
        expect((out[1].content as any[])[0].output.value[0]).toEqual({ type: 'text', text: 'shot 1' });
        // The input is not mutated.
        expect(images(messages)).toEqual(Array.from({ length: 16 }, (_, i) => `image-${i}`));
    });

    it('gives the same prefix on the next turn until the next batch', async () => {
        const at = (n: number) => offloadOldImages(Array.from({ length: n }, (_, i) => userImage(i)), save);
        const sixteen = JSON.stringify((await at(16)).slice(0, 16));
        const twentyThree = await at(23);
        expect(JSON.stringify(twentyThree.slice(0, 16))).toBe(sixteen);
        expect(images(await at(24)).filter(s => s.startsWith('['))).toHaveLength(16);
    });

    it('names a URL image by its URL, and still offloads when saving fails', async () => {
        const messages = [
            { role: 'user', content: [{ type: 'image', image: new URL('https://example.com/a.png') }] } as ModelMessage,
            ...Array.from({ length: 15 }, (_, i) => userImage(i)),
        ];
        const out = await offloadOldImages(messages, async () => {
            throw new Error('disk full');
        });
        const seen = images(out);
        expect((out[0].content as any[])[0].text).toContain('https://example.com/a.png');
        expect(seen[1]).toBe('[An earlier image was moved out of the visual context to keep this request small.]');
    });
});
