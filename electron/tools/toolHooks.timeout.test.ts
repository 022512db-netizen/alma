import { describe, it, expect } from 'vitest';
import { resolveToolTimeoutMs, isLongRunningTool } from './toolHooks';

describe('per-tool wall-clock timeout (harness must not be killed at 30min)', () => {
    it('Task / harness gets the long 4-hour cap, not the 30-min one', () => {
        expect(isLongRunningTool('Task', { handoff: { harness: { enabled: true } } })).toBe(true);
        expect(resolveToolTimeoutMs('Task', { handoff: { harness: { enabled: true } } })).toBe(14_400_000);
    });
    it('subagent/workflow tools also get the long cap', () => {
        expect(resolveToolTimeoutMs('run_subagent', {})).toBe(14_400_000);
    });
    it('ordinary tools keep the 5-min default', () => {
        expect(resolveToolTimeoutMs('Read', { file_path: '/x' })).toBe(300_000);
        expect(isLongRunningTool('Read', {})).toBe(false);
    });
    it('an explicit per-call timeout is still honored (clamped)', () => {
        expect(resolveToolTimeoutMs('Bash', { command: 'x', timeout: 60_000 })).toBe(75_000);
    });
});
