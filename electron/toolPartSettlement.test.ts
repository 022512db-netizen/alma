import { beforeEach, describe, expect, it } from 'vitest';
import {
    NO_TOOL_RESULT_RECORDED,
    clearSideChannelToolResults,
    deleteSideChannelToolResult,
    getSideChannelSeq,
    getSideChannelToolResult,
    recordSideChannelToolResult,
    settleUnfinishedToolPart,
} from './toolPartSettlement';

describe('settleUnfinishedToolPart', () => {
    beforeEach(() => clearSideChannelToolResults());

    // Field report: eleven Bash parts in one message, output-available with
    // output "" — the end-of-turn fixups turned "no result arrived" into "ran
    // and printed nothing", so the user could not tell whether anything ran.
    it.each(['input-available', 'input-streaming'])('never settles a part with no result as an empty success (%s)', state => {
        const part: Record<string, unknown> = { type: 'tool-Bash', toolCallId: 'call_1', state, input: { command: 'ls' } };
        const settled = settleUnfinishedToolPart(part);
        expect(settled.state).toBe('output-error');
        expect(settled.errorText).toBe(NO_TOOL_RESULT_RECORDED);
        expect('output' in settled).toBe(false);
        expect(settled.input).toEqual({ command: 'ls' });
    });

    it('treats an empty-string output as no result', () => {
        const settled = settleUnfinishedToolPart({ type: 'tool-Skill', toolCallId: 'c', state: 'input-available', output: '' });
        expect(settled.state).toBe('output-error');
    });

    it('takes the result an ACP agent reported through tool_call_update', () => {
        recordSideChannelToolResult('toolu_1', { output: { stdout: 'hello', exitCode: 0 }, isError: false });
        const side = getSideChannelToolResult('toolu_1');
        const settled = settleUnfinishedToolPart({ type: 'tool-Bash', toolCallId: 'toolu_1', state: 'input-available' }, side);
        expect(settled).toMatchObject({ state: 'output-available', output: { stdout: 'hello', exitCode: 0 } });
    });

    it('maps a failed side-channel result to output-error with its text', () => {
        const settled = settleUnfinishedToolPart({ state: 'input-available' }, { output: 'permission refused', isError: true });
        expect(settled).toMatchObject({ state: 'output-error', errorText: 'permission refused' });
    });

    it('finds a side-channel result for a deduplicated stream id', () => {
        recordSideChannelToolResult('toolu_2', { output: 'x', isError: false });
        expect(getSideChannelToolResult('toolu_2_dup_3')).toEqual({ output: 'x', isError: false });
    });

    it('keeps an output the part already carries', () => {
        const settled = settleUnfinishedToolPart({ state: 'input-available', output: 'partial' });
        expect(settled).toEqual({ state: 'output-available', output: 'partial' });
    });

    it('leaves settled and approval parts alone', () => {
        for (const state of ['output-available', 'output-error', 'approval-requested', 'permission-denied']) {
            const part = { state, output: '' };
            expect(settleUnfinishedToolPart(part)).toBe(part);
        }
    });

    it('bounds the side-channel store', () => {
        for (let i = 0; i < 2_100; i++) recordSideChannelToolResult(`id_${i}`, { output: i, isError: false });
        expect(getSideChannelToolResult('id_0')).toBeUndefined();
        expect(getSideChannelToolResult('id_2099')).toEqual({ output: 2099, isError: false });
    });

    it('filters stale cached results by minSeq and supports deletion of reused tool call ids', () => {
        const beforeSeq = getSideChannelSeq();
        recordSideChannelToolResult('reused_1', { output: 'first', isError: false });
        const afterFirst = getSideChannelSeq();
        expect(afterFirst).toBeGreaterThan(beforeSeq);

        // Entries recorded at or before minSeq are ignored for both exact and _dup_N ids.
        expect(getSideChannelToolResult('reused_1', afterFirst)).toBeUndefined();
        expect(getSideChannelToolResult('reused_1_dup_1', afterFirst)).toBeUndefined();
        expect(getSideChannelToolResult('reused_1_dup_1', afterFirst - 1)).toEqual({ output: 'first', isError: false });

        // A newer write advances seq and becomes visible past the fence.
        recordSideChannelToolResult('reused_1', { output: 'second', isError: false });
        expect(getSideChannelToolResult('reused_1_dup_1', afterFirst)).toEqual({ output: 'second', isError: false });

        // deleteSideChannelToolResult removes both the suffixed key and its base key.
        recordSideChannelToolResult('reused_2', { output: 'base', isError: false });
        recordSideChannelToolResult('reused_2_dup_1', { output: 'dup', isError: false });
        deleteSideChannelToolResult('reused_2_dup_1');
        expect(getSideChannelToolResult('reused_2')).toBeUndefined();
        expect(getSideChannelToolResult('reused_2_dup_1')).toBeUndefined();

        // clearSideChannelToolResults drops entries without resetting the monotonic sequence.
        const beforeClear = getSideChannelSeq();
        clearSideChannelToolResults();
        expect(getSideChannelSeq()).toBe(beforeClear);
        expect(getSideChannelToolResult('reused_1')).toBeUndefined();
    });
});
