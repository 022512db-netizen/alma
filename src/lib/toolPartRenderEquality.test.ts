import { describe, expect, it } from 'vitest';
import { areToolPartsRenderEqual } from './toolPartRenderEquality';

const basePart = {
    type: 'tool-WebSearch',
    toolCallId: 'call-1',
    state: 'input-available',
    input: { query: 'alma electron' },
    streamingOutput: { stdout: '', stderr: '' },
};

describe('areToolPartsRenderEqual', () => {
    it('treats accumulator-style shallow clones as render-equal', () => {
        expect(
            areToolPartsRenderEqual(basePart, {
                ...basePart,
                input: { ...basePart.input },
                streamingOutput: { ...basePart.streamingOutput },
            })
        ).toBe(true);
    });

    it('detects changes to tool input, streaming output, state, and output', () => {
        expect(areToolPartsRenderEqual(basePart, { ...basePart, input: { query: 'different query' } })).toBe(false);
        expect(areToolPartsRenderEqual(basePart, { ...basePart, streamingOutput: { stdout: 'new line', stderr: '' } })).toBe(false);
        expect(areToolPartsRenderEqual(basePart, { ...basePart, state: 'output-available' })).toBe(false);
        expect(areToolPartsRenderEqual(basePart, { ...basePart, output: { results: [] } })).toBe(false);
    });
});
