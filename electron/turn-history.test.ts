import { describe, expect, it } from 'vitest';
import { turnHistoryForGo, type TurnHistoryRequest, type TurnHistoryWire } from './turn-history';

const req = (parts: any[], visionInput: boolean | undefined): TurnHistoryRequest => ({
    messages: [{ id: 'a', role: 'assistant', parts }] as any,
    tools: undefined,
    visionInput,
    galleryCacheDir: '/d/gallery_cache',
});
const wire = (r: TurnHistoryRequest, readTools: string[]): TurnHistoryWire => ({
    messages: r.messages,
    readTools,
    visionInput: r.visionInput ?? null,
    galleryCacheDir: r.galleryCacheDir,
});
const images = { imageOffloadAt: 16, attachmentsDir: '/d/attachments' };

describe('turnHistoryForGo (request build R4b)', () => {
    it('sends a history with no file part and no image as it is', () => {
        const r = req([{ type: 'text', text: 'hi' }], true);
        const w = wire(r, []);
        expect(turnHistoryForGo(r, w, images)).toBe(w);
        const blind = req([{ type: 'tool-Read' }], false);
        expect(turnHistoryForGo(blind, wire(blind, ['Read']))).toEqual(wire(blind, ['Read']));
    });

    it('sends Read images for a seeing model with the offload inputs, only when Go runs the image steps', () => {
        const r = req([{ type: 'tool-Read' }], true);
        expect(turnHistoryForGo(r, wire(r, ['Read']))).toBeUndefined();
        const w = turnHistoryForGo(r, wire(r, ['Read']), images);
        expect(w).toEqual({ ...wire(r, ['Read']), ...images });
        expect(Object.keys(w!)).toEqual(['messages', 'readTools', 'visionInput', 'galleryCacheDir', 'imageOffloadAt', 'attachmentsDir']);
    });

    it('keeps a file part in Node', () => {
        const r = req([{ type: 'tool-Read' }, { type: 'file', mediaType: 'image/png', url: 'data:image/png;base64,aGk=' }], true);
        expect(turnHistoryForGo(r, wire(r, ['Read']), images)).toBeUndefined();
    });
});
