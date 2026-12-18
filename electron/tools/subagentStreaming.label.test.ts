import { describe, expect, it } from 'vitest';
import { createSubagentContext, labelSubagentContext } from './subagentStreaming';

// The Task card names the model a subagent got (Discord: xiaoyumuxi).
describe('labelSubagentContext', () => {
    it('puts the run model and effort on the stream context', () => {
        const c = createSubagentContext('t1', 'th', 'th--p', 'call1');
        labelSubagentContext(c, 'p1:helium-2', 'high');
        expect(c).toMatchObject({ taskId: 't1', model: 'p1:helium-2', reasoningEffort: 'high' });
    });
    it('leaves out an effort the provider decides', () => {
        const c = createSubagentContext('t1', 'th', 'th--p');
        labelSubagentContext(c, ' astra-1 ', undefined);
        expect(c.model).toBe('astra-1');
        expect('reasoningEffort' in c).toBe(false);
        labelSubagentContext(null, 'x', 'y');
    });
});
