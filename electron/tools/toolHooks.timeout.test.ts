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
        expect(resolveToolTimeoutMs('Bash', { command: 'x', timeout_ms: 60_000 })).toBe(75_000);
        expect(resolveToolTimeoutMs('srv__echo', { timeout: 60_000 })).toBe(75_000);
    });
    it("an MCP tool's timeout in seconds is not taken for milliseconds", () => {
        expect(resolveToolTimeoutMs('srv__echo', { timeout: 60 })).toBe(75_000);
        expect(resolveToolTimeoutMs('srv__echo', { timeout: 999 })).toBe(1_014_000);
        // 1800 may be half an hour or 1.8 seconds.
        expect(resolveToolTimeoutMs('srv__echo', { timeout: 1_800 })).toBe(300_000);
    });
    it("run_script's own timeout_ms is honored too", () => {
        expect(resolveToolTimeoutMs('run_script', { code: 'x', timeout_ms: 600_000 })).toBe(615_000);
        expect(resolveToolTimeoutMs('run_script', { code: 'x' })).toBe(300_000);
    });
});
