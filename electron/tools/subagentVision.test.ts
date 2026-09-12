import { describe, expect, it, vi } from 'vitest';
import { resolveSubagentVisionInput } from './subagentVision';

describe('resolveSubagentVisionInput', () => {
    it('inherits the parent capability when the sub-agent keeps an unidentified parent model', async () => {
        const resolver = vi.fn();

        await expect(resolveSubagentVisionInput(null, true, resolver)).resolves.toBe(true);
        expect(resolver).not.toHaveBeenCalled();
    });

    it('uses the explicit sub-agent model capability instead of the parent capability', async () => {
        const resolver = vi.fn().mockResolvedValue({ vision: true });

        await expect(resolveSubagentVisionInput('gemini:gemini-3-flash-preview', false, resolver)).resolves.toBe(true);
        expect(resolver).toHaveBeenCalledWith('gemini', 'gemini-3-flash-preview');
    });

    it('preserves an explicit false capability for a text-only sub-agent model', async () => {
        const resolver = vi.fn().mockResolvedValue({ vision: false });

        await expect(resolveSubagentVisionInput('deepseek:deepseek-chat', true, resolver)).resolves.toBe(false);
    });

    it('fails safely by inheriting the parent capability when resolution fails', async () => {
        const resolver = vi.fn().mockRejectedValue(new Error('catalog unavailable'));

        await expect(resolveSubagentVisionInput('custom:model', true, resolver)).resolves.toBe(true);
    });
});
