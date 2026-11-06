import { describe, expect, it } from 'vitest';
import { acpCompactionStatus, formatAcpCompactionFailure, isAcpCompactionStatusOnly } from './acp-compaction-status';

const chunk = (text: string) => ({ sessionUpdate: 'agent_message_chunk', content: { type: 'text', text } });

describe('acpCompactionStatus', () => {
    it('recognises the adapter start and success lines as status only', () => {
        expect(acpCompactionStatus(chunk('Compacting...'))).toEqual({ kind: 'started' });
        expect(acpCompactionStatus(chunk('\n\nCompacting completed.'))).toEqual({ kind: 'completed' });
        expect(isAcpCompactionStatusOnly(acpCompactionStatus(chunk('Compacting...')))).toBe(true);
        expect(isAcpCompactionStatusOnly(acpCompactionStatus(chunk('\n\nCompacting completed.')))).toBe(true);
    });

    it('keeps the failure line visible', () => {
        const withReason = acpCompactionStatus(chunk('\n\nCompacting failed: prompt is too long'));
        expect(withReason).toEqual({ kind: 'failed', text: 'Compacting failed: prompt is too long' });
        expect(isAcpCompactionStatusOnly(withReason)).toBe(false);
        expect(acpCompactionStatus(chunk('\n\nCompacting failed.'))).toEqual({ kind: 'failed', text: 'Compacting failed.' });
    });

    it('splits a reason code glued to the error message', () => {
        expect(acpCompactionStatus(chunk('\n\nCompacting failed: too_few_groupsPrompt is too long'))).toEqual({
            kind: 'failed',
            text: 'Compacting failed: Prompt is too long (too_few_groups)',
        });
        expect(formatAcpCompactionFailure('Compacting failed: prompt is too long')).toBe('Compacting failed: prompt is too long');
        expect(formatAcpCompactionFailure('Compacting failed: too_few_groups')).toBe('Compacting failed: too_few_groups');
        expect(formatAcpCompactionFailure('Compacting failed.')).toBe('Compacting failed.');
    });

    it('leaves ordinary model text alone', () => {
        expect(acpCompactionStatus(chunk('Compacting... the logs now'))).toBeNull();
        expect(acpCompactionStatus(chunk('The compaction completed.'))).toBeNull();
        expect(acpCompactionStatus(chunk('Compacting failed builds are common'))).toBeNull();
        expect(acpCompactionStatus({ sessionUpdate: 'agent_thought_chunk', content: { type: 'text', text: 'Compacting...' } })).toBeNull();
        expect(acpCompactionStatus({ sessionUpdate: 'usage_update', used: 0, size: 1_000_000 })).toBeNull();
        expect(acpCompactionStatus(null)).toBeNull();
    });
});
