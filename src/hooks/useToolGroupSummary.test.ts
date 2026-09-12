import { describe, expect, it } from 'vitest';

import { useToolGroupSummary } from './useToolGroupSummary';

describe('useToolGroupSummary', () => {
    it('uses the deterministic caller fallback without making a history-read request', () => {
        expect(
            useToolGroupSummary({
                messageId: 'message-1',
                toolCallIds: Array.from({ length: 11 }, (_, index) => `call-${index}`),
                sealed: true,
                enabled: true,
            })
        ).toBeNull();
    });
});
