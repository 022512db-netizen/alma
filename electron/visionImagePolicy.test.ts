import type { ModelMessage } from 'ai';
import { describe, expect, it } from 'vitest';
import { ImageRejectionMemory, isImageInputRejection, messagesContainImages, stripImagesForNonVisionModel } from './visionImagePolicy';

const toolImageMessage = (block: Record<string, unknown>): ModelMessage =>
    ({
        role: 'tool',
        content: [
            {
                type: 'tool-result',
                toolCallId: 'call_1',
                toolName: 'mcp__playwright__screenshot',
                output: { type: 'content', value: [{ type: 'text', text: 'Screenshot' }, block] },
            },
        ],
    }) as ModelMessage;

type Block = { type: string; text?: string };
const toolOutput = (message: ModelMessage): Block[] => (message.content as unknown as Array<{ output: { value: Block[] } }>)[0].output.value;
const userParts = (message: ModelMessage): Block[] => message.content as unknown as Block[];

const imageBlock = { type: 'file', data: { type: 'data', data: 'iVBORw0KGgo=' }, mediaType: 'image/png' };

describe('stripImagesForNonVisionModel', () => {
    it('keeps images for a model confirmed to see them', () => {
        const messages = [toolImageMessage(imageBlock)];
        expect(stripImagesForNonVisionModel(messages, true)).toBe(messages);
    });

    it('replaces tool-result images with a notice when vision is unknown or false', () => {
        for (const vision of [undefined, false]) {
            const out = stripImagesForNonVisionModel([toolImageMessage(imageBlock)], vision);
            const value = toolOutput(out[0]);
            expect(value[0]).toEqual({ type: 'text', text: 'Screenshot' });
            expect(value[1].type).toBe('text');
            expect(value[1].text).toContain('image not loaded');
            expect(JSON.stringify(out)).not.toContain('iVBORw0KGgo');
        }
    });

    it('covers the legacy image-data / media block shapes', () => {
        for (const block of [
            { type: 'image-data', data: 'iVBORw0KGgo=', mediaType: 'image/png' },
            { type: 'media', data: 'iVBORw0KGgo=', mediaType: 'image/jpeg' },
            { type: 'image-url', url: 'https://example.com/a.png' },
        ]) {
            const out = stripImagesForNonVisionModel([toolImageMessage(block)], false);
            expect(toolOutput(out[0])[1].type).toBe('text');
        }
    });

    it('lets user images through to a model merely not confirmed to see them', () => {
        const user: ModelMessage = {
            role: 'user',
            content: [
                { type: 'text', text: 'what is this' },
                { type: 'file', data: 'data:image/png;base64,iVBORw0KGgo=', mediaType: 'image/png' },
            ],
        };
        const messages = [user, toolImageMessage(imageBlock)];
        const out = stripImagesForNonVisionModel(messages, undefined);
        expect(out[0]).toBe(user);
        expect(toolOutput(out[1])[1].text).toContain('image not loaded');
    });

    it('strips user image parts the vision relay left untouched', () => {
        const user: ModelMessage = {
            role: 'user',
            content: [
                { type: 'text', text: 'what is this' },
                { type: 'file', data: 'data:image/png;base64,iVBORw0KGgo=', mediaType: 'image/png' },
                { type: 'image', image: 'data:image/png;base64,iVBORw0KGgo=' },
            ],
        };
        const out = stripImagesForNonVisionModel([user], false);
        expect(userParts(out[0]).map(p => p.type)).toEqual(['text', 'text', 'text']);
    });

    it('leaves non-image files and image-free histories alone', () => {
        const pdf = toolImageMessage({ type: 'file', data: { type: 'data', data: 'JVBERi0=' }, mediaType: 'application/pdf' });
        const messages: ModelMessage[] = [{ role: 'user', content: 'hi' }, pdf];
        expect(stripImagesForNonVisionModel(messages, false)).toBe(messages);
    });
});

describe('messagesContainImages / isImageInputRejection', () => {
    it('detects images in tool results and user content only', () => {
        expect(messagesContainImages([toolImageMessage(imageBlock)])).toBe(true);
        expect(messagesContainImages(stripImagesForNonVisionModel([toolImageMessage(imageBlock)], false))).toBe(false);
        expect(messagesContainImages([{ role: 'user', content: 'hi' }])).toBe(false);
    });

    it('recognizes Z.AI 1210 and image-related provider errors', () => {
        expect(isImageInputRejection('Bad Request: {"error":{"code":"1210","message":"API 调用参数有误，请检查文档。"}}')).toBe(true);
        expect(isImageInputRejection('Invalid content type: image_url is not supported by this model')).toBe(true);
        expect(isImageInputRejection('Invalid API key')).toBe(false);
        expect(isImageInputRejection('')).toBe(false);
    });
});

describe('ImageRejectionMemory (Discord: cheer, alma-releases#68)', () => {
    const M = 'deepseek:deepseek-flash';

    it('clears a status-only refusal when the image-free retry fails the same way', () => {
        const mem = new ImageRejectionMemory();
        mem.reject(M, false);
        expect(mem.has(M)).toBe(true);
        expect(mem.attemptFailed(M, false, 400)).toBe(true);
        expect(mem.has(M)).toBe(false);
    });

    it('keeps a status-only refusal the image-free retry got through', () => {
        const mem = new ImageRejectionMemory();
        mem.reject(M, false);
        mem.attemptSucceeded(M);
        expect(mem.attemptFailed(M, false, 400)).toBe(false);
        expect(mem.has(M)).toBe(true);
    });

    it('keeps a refusal whose error named the images, and one an outage interrupted', () => {
        const mem = new ImageRejectionMemory();
        mem.reject(M, true);
        expect(mem.attemptFailed(M, false, 400)).toBe(false);
        expect(mem.has(M)).toBe(true);

        const other = 'p:m';
        mem.reject(other, false);
        expect(mem.attemptFailed(other, false, 503)).toBe(false);
        expect(mem.has(other)).toBe(true);
    });

    it('forgets a model whose options the user edited', () => {
        const mem = new ImageRejectionMemory();
        mem.reject(M, true);
        mem.forget(M);
        expect(mem.has(M)).toBe(false);
    });
});
