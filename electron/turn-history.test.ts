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

    it('G247: sends gallery-cache file parts with files and recordAttachments when Go runs the file steps', () => {
        const gallery = 'http://localhost:23001/api/gallery/cache/';
        const r = req(
            [
                { type: 'file', mediaType: 'image/png', url: gallery + 'inline-1' },
                { type: 'file', mediaType: 'video/mp4', url: gallery + 'upload-2' },
            ],
            true
        );
        expect(turnHistoryForGo(r, wire(r, []), images)).toBeUndefined();
        const w = turnHistoryForGo(r, wire(r, []), { ...images, files: { recordAttachments: true } });
        expect(w).toEqual({ ...wire(r, []), ...images, files: true, recordAttachments: true });
        expect(Object.keys(w!)).toEqual([
            'messages',
            'readTools',
            'visionInput',
            'galleryCacheDir',
            'imageOffloadAt',
            'attachmentsDir',
            'files',
            'recordAttachments',
        ]);
        const blind = req(r.messages[0].parts as any[], false);
        expect(turnHistoryForGo(blind, wire(blind, []), { ...images, files: { recordAttachments: false } })).toBeUndefined();
        for (const bad of [
            { type: 'file', mediaType: 'application/pdf', url: gallery + 'x' },
            { type: 'file', mediaType: '', url: gallery + 'x' },
            { type: 'file', mediaType: 'image/png', url: 'data:image/png;base64,aGk=' },
            { type: 'file', mediaType: 'image/png', url: 'http://example.invalid/api/gallery/cache/x' },
            { type: 'file', mediaType: 'image/png', url: gallery + '..' },
            { type: 'file', mediaType: 'image/png', url: gallery + 'x', providerReference: 'r' },
            { type: 'reasoning-file', mediaType: 'image/png', url: gallery + 'x' },
        ]) {
            const b = req([bad], true);
            expect(turnHistoryForGo(b, wire(b, []), { ...images, files: { recordAttachments: false } })).toBeUndefined();
        }
    });
});
