import { describe, expect, it } from 'vitest';
import { modelDisplayName } from './model-display-name';

// The names Magpie wrote into Alma for three routing groups with no name of
// their own, beside a model's ordinary label (X: @Orz_C).
const magpieModels = [
    { id: 'group/fast', name: ' · routing group' },
    { id: 'group/cheap', name: '· routing group' },
    { id: 'auto/deepseek-flash', name: ' · routing group' },
    { id: 'opencode-go/deepseek-v4-pro', name: 'DeepSeek V4 Pro · OpenCode Go' },
];

describe('modelDisplayName', () => {
    it('names a routing group with no name of its own by its id', () => {
        expect(magpieModels.map(m => modelDisplayName(m.name, m.id))).toEqual([
            'fast · routing group',
            'cheap · routing group',
            'deepseek-flash · routing group',
            'DeepSeek V4 Pro · OpenCode Go',
        ]);
    });

    it('keeps every group apart', () => {
        const names = magpieModels.slice(0, 3).map(m => modelDisplayName(m.name, m.id));
        expect(new Set(names).size).toBe(3);
    });

    it('leaves a named group and a plain name as they are', () => {
        expect(modelDisplayName('Fast · routing group', 'group/fast')).toBe('Fast · routing group');
        expect(modelDisplayName('GPT-6 Sol', 'gpt-6-sol')).toBe('GPT-6 Sol');
    });

    it('falls back to the whole id for a blank name or a source with no name', () => {
        expect(modelDisplayName('', 'group/fast')).toBe('group/fast');
        expect(modelDisplayName('   ', 'm')).toBe('m');
        expect(modelDisplayName(undefined, 'm')).toBe('m');
        expect(modelDisplayName(null, 'm')).toBe('m');
        expect(modelDisplayName(' · ', 'group/fast')).toBe('group/fast');
        expect(modelDisplayName(' · OpenCode Go', 'opencode-go/x')).toBe('opencode-go/x · OpenCode Go');
    });
});
