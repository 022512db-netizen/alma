import { readUIMessageStream, type UIMessageChunk } from 'ai';
import { describe, expect, it } from 'vitest';
import { repairUIMessageChunks } from './uiMessageChunkRepair';

function streamOf(chunks: UIMessageChunk[]): ReadableStream<UIMessageChunk> {
    return new ReadableStream({
        start(controller) {
            for (const chunk of chunks) controller.enqueue(chunk);
            controller.close();
        },
    });
}

async function lastMessage(chunks: UIMessageChunk[]) {
    let last;
    for await (const message of readUIMessageStream({ stream: repairUIMessageChunks(streamOf(chunks)) })) last = message;
    return last;
}

describe('repairUIMessageChunks', () => {
    it('opens a text part on an orphan delta instead of throwing (relay streaming text under an fc_ id)', async () => {
        const message = await lastMessage([
            { type: 'start' },
            { type: 'start-step' },
            { type: 'text-delta', id: 'fc_d27c66', delta: 'Hello' },
            { type: 'text-delta', id: 'fc_d27c66', delta: ' world' },
            { type: 'text-end', id: 'fc_d27c66' },
            { type: 'finish-step' },
            { type: 'finish' },
        ]);
        expect(message?.parts.filter(p => p.type === 'text')).toEqual([expect.objectContaining({ text: 'Hello world', state: 'done' })]);
    });

    it('reopens a part that keeps streaming after a step boundary, and drops stray end chunks', async () => {
        const message = await lastMessage([
            { type: 'start' },
            { type: 'start-step' },
            { type: 'reasoning-start', id: 'r1' },
            { type: 'reasoning-delta', id: 'r1', delta: 'think' },
            { type: 'text-start', id: 't1' },
            { type: 'text-delta', id: 't1', delta: 'a' },
            { type: 'finish-step' },
            { type: 'start-step' },
            { type: 'text-delta', id: 't1', delta: 'b' },
            { type: 'text-end', id: 't1' },
            { type: 'text-end', id: 't1' },
            { type: 'reasoning-end', id: 'r1' },
            { type: 'finish-step' },
            { type: 'finish' },
        ]);
        const texts = (message?.parts ?? []).filter(p => p.type === 'text').map(p => (p as { text: string }).text);
        expect(texts).toEqual(['a', 'b']);
    });
});
