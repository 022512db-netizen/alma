import { describe, expect, it } from 'vitest';
import { gateTurnToolSet, turnCatalogForChosen, turnChosenToolKeys } from './turn-tool-set';

const catalog = { Bash: 1, Skill: 2, ToolSearch: 3, Write: 4, Read: 5 };
const auto = { threadSkillIds: '__auto__', defaultSkillSelection: 'auto', effectiveSkillIds: [] as string[] };

describe('turn-tool-set (G7 step 4)', () => {
    it('picks tools by hand only outside ACP and without Auto', () => {
        expect(turnChosenToolKeys(['Bash'], false)).toEqual(['Bash']);
        expect(turnChosenToolKeys(['Bash'], true)).toBeNull();
        expect(turnChosenToolKeys(['__auto__', 'Bash'], false)).toBeNull();
        expect(turnChosenToolKeys(undefined, false)).toBeNull();
        expect(Object.keys(turnCatalogForChosen(catalog, ['Bash'])!)).not.toContain('ToolSearch');
        expect(turnCatalogForChosen(catalog, null)).toBe(catalog);
    });

    it('gates in prepare order: skill gate, keys over the gated names, then the picked tools', async () => {
        const seen: (string[] | null)[] = [];
        const off = await gateTurnToolSet(catalog, {
            skillGate: { threadSkillIds: [], defaultSkillSelection: 'auto', effectiveSkillIds: [] },
            chosenToolKeys: null,
            skillRequiredTools: [],
            artifacts: false,
            acp: false,
            keys: names => (seen.push(names), { effectiveToolKeys: ['Bash'], initialActiveTools: ['Bash'] }),
        });
        expect(seen[0]).toEqual(['Bash', 'ToolSearch', 'Write', 'Read']);
        expect(off.skillAllow).toEqual([]);
        expect(off.keys).toEqual({ effectiveToolKeys: ['Bash'], initialActiveTools: ['Bash'] });

        const picked = await gateTurnToolSet(turnCatalogForChosen(catalog, ['Read']), {
            skillGate: auto,
            chosenToolKeys: ['Read'],
            skillRequiredTools: [],
            artifacts: false,
            acp: false,
            keys: () => ({ effectiveToolKeys: ['Read', 'Write'], initialActiveTools: ['Read', 'Write'] }),
        });
        expect(Object.keys(picked.selectedTools!)).not.toContain('Write');
        expect(picked.keys!.effectiveToolKeys).toEqual(['Read']);
        expect(picked.skillAllow).toBeNull();

        const acp = await gateTurnToolSet(catalog, { skillGate: auto, chosenToolKeys: null, skillRequiredTools: [], artifacts: false, acp: true, keys: () => { throw new Error('no keys for ACP'); } });
        expect(acp.keys).toBeUndefined();
        expect(acp.selectedTools).toBe(catalog);
    });
});
