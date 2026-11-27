import * as yaml from 'yaml';
import { describe, expect, it } from 'vitest';
import { parseFrontmatter, sanitizeSkillMd } from './frontmatter-repair';

// alma-releases#730: skill extraction's "Trigger: …" left a plain
// description YAML refuses; #674: the same written by hand.
const fm =
    'name: ethercat-cycle-budget-review\ndescription: 评估某项 CPU 开销是否会破坏 EtherCAT 的实时周期：按典型周期换算。Trigger: 评估原子同步开销、EtherCAT 周期余量\nallowed-tools:\n  - Bash\n  - Read';
const skill = `---\n${fm}\n---\n# Body\n`;

describe('SKILL.md frontmatter repair', () => {
    it('reads a description holding ": "', () => {
        expect(() => yaml.parse(fm)).toThrow();
        const meta = parseFrontmatter(fm) as Record<string, unknown>;
        expect(meta.description).toMatch(/Trigger: 评估原子同步开销、EtherCAT 周期余量$/);
        expect(meta['allowed-tools']).toEqual(['Bash', 'Read']);
    });

    it('writes it quoted, the rest as it was', () => {
        const out = sanitizeSkillMd(skill);
        const m = /^---\n([\s\S]*?)\n---\n/.exec(out)!;
        expect(() => yaml.parse(m[1])).not.toThrow();
        expect(out.endsWith('---\n# Body\n')).toBe(true);
        const good = '---\nname: a\ndescription: "x: y"\n---\nbody';
        expect(sanitizeSkillMd(good)).toBe(good);
    });

    it('folds continuation lines in', () => {
        const meta = parseFrontmatter('name: a\ndescription: first line\n  then Trigger: b') as Record<string, unknown>;
        expect(meta.description).toBe('first line then Trigger: b');
    });

    it('still throws on YAML it cannot mend', () => {
        expect(() => parseFrontmatter('name: [a\n')).toThrow();
    });
});
