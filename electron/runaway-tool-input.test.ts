import { describe, expect, it } from 'vitest';
import { findCutOffToolCallId, findCutOffToolInput } from './cut-off-tool-input';
import { RUNAWAY_WINDOW, readableUnit, repeatingUnit, runawayNudge, stopRunawayToolInput, takeRunawayToolInput } from './runaway-tool-input';

type Part = { type: string; id?: string; delta?: string; toolCallId?: string };

function streamOf(parts: Part[], onCancel?: () => void): ReadableStream<Part> {
    let i = 0;
    return new ReadableStream<Part>({
        pull(c) {
            if (i < parts.length) c.enqueue(parts[i++]);
            else c.close();
        },
        cancel() {
            onCancel?.();
        },
    });
}

async function collect(stream: ReadableStream<Part>): Promise<Part[]> {
    const out: Part[] = [];
    const reader = stream.getReader();
    for (;;) {
        const { done, value } = await reader.read();
        if (done) return out;
        out.push(value);
    }
}

function deltas(id: string, text: string, size = 100): Part[] {
    const out: Part[] = [];
    for (let i = 0; i < text.length; i += size) out.push({ type: 'tool-input-delta', id, delta: text.slice(i, i + size) });
    return out;
}

describe('repeatingUnit', () => {
    it('names the unit of a window that is one unit over and over', () => {
        expect(repeatingUnit('x'.repeat(10) + 'time '.repeat(RUNAWAY_WINDOW / 5 + 1))).toBe('time ');
        const unit = repeatingUnit('import time\n' + 'time.sleep(1)\n'.repeat(2000));
        expect(unit).not.toBeNull();
        expect(unit!.length).toBe('time.sleep(1)\n'.length);
    });

    it('lets real code through, however long', () => {
        const code = Array.from({ length: 3000 }, (_, i) => `print("line ${i}", ${(i * 7) % 13})`).join('\n');
        expect(code.length).toBeGreaterThan(RUNAWAY_WINDOW);
        expect(repeatingUnit(code)).toBeNull();
    });

    it('needs a full window of it', () => {
        expect(repeatingUnit('time'.repeat(RUNAWAY_WINDOW / 4 - 1))).toBeNull();
        expect(repeatingUnit('time'.repeat(RUNAWAY_WINDOW / 4))).toBe('time');
    });
});

describe('readableUnit', () => {
    it('starts the unit at a word', () => {
        expect(readableUnit('e tim')).toBe('time ');
        expect(readableUnit('sleep(1)\ntime.')).toBe('time.sleep(1)\n');
        expect(readableUnit('(1)\ntime.sleep')).toBe('time.sleep(1)\n');
        expect(readableUnit('b,a')).toBe('ab,');
        expect(readableUnit('ab')).toBe('ab');
    });
});

describe('stopRunawayToolInput', () => {
    it('ends the stream inside a call whose arguments keep repeating, and cancels the provider', async () => {
        let cancelled = false;
        const parts: Part[] = [
            { type: 'tool-input-start', id: 'call_1' },
            ...deltas('call_1', '{"code":"import time\\n' + 'time '.repeat(10_000)),
            { type: 'tool-input-end', id: 'call_1' },
            { type: 'finish' },
        ];
        const out = await collect(stopRunawayToolInput(streamOf(parts, () => (cancelled = true))));
        expect(out.length).toBeLessThan(parts.length);
        expect(out.some(p => p.type === 'tool-input-end' || p.type === 'finish')).toBe(false);
        const sent = out.filter(p => p.type === 'tool-input-delta').reduce((n, p) => n + p.delta!.length, 0);
        expect(sent).toBeLessThan(RUNAWAY_WINDOW + 2048);
        expect(cancelled).toBe(true);
        expect(takeRunawayToolInput('call_1')).toBe('time ');
        expect(takeRunawayToolInput('call_1')).toBeNull();
    });

    it('passes everything else through untouched', async () => {
        const code = Array.from({ length: 3000 }, (_, i) => `x${i} = ${i}`).join('\n');
        const parts: Part[] = [
            { type: 'text-delta', id: 't', delta: 'ok '.repeat(10_000) },
            { type: 'tool-input-start', id: 'call_2' },
            ...deltas('call_2', JSON.stringify({ code })),
            { type: 'tool-input-end', id: 'call_2' },
            { type: 'finish' },
        ];
        const out = await collect(stopRunawayToolInput(streamOf(parts)));
        expect(out).toEqual(parts);
        expect(takeRunawayToolInput('call_2')).toBeNull();
    });

    it('leaves the stopped call as the cut-off one, by id', () => {
        const streamed = [{ type: 'step-start' }, { type: 'tool-run_script', state: 'input-streaming', toolCallId: 'call_3' }];
        expect(findCutOffToolInput(streamed)).toBe('run_script');
        expect(findCutOffToolCallId(streamed)).toBe('call_3');
        expect(findCutOffToolCallId([{ type: 'tool-run_script', state: 'output-available', toolCallId: 'call_3' }])).toBeNull();
        expect(runawayNudge('run_script', 'time ')).toContain('"time "');
    });
});
