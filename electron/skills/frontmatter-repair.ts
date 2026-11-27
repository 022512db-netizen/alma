// A SKILL.md frontmatter that YAML refuses only because a plain value holds
// ": " (`description: … Trigger: a, b`) is read the way its writer meant:
// that value, quoted. Claude Code reads such skills, people write them by
// hand (alma-releases#674), and Alma's own skill extraction wrote them
// (#730), where the save then failed and left the file behind.
// server-go/internal/skills/repair.go is the same.

import * as yaml from 'yaml';

const TOP_KEY = /^([A-Za-z_][\w.-]*):[ \t]+(\S.*)$/;
const CONTINUATION = /^[ \t]+\S/;
const LIST_ITEM = /^[ \t]*-([ \t]|$)/;
// Values YAML reads as something other than a plain scalar: leave them.
const NOT_PLAIN = /^["'|>[{&*!%@`#]/;

function needsQuotes(value: string): boolean {
    return !NOT_PLAIN.test(value) && (value.includes(': ') || value.endsWith(':'));
}

/**
 * The frontmatter with each top-level plain value that holds ": " quoted
 * (its indented continuation lines folded in, as YAML folds them); null when
 * there is none to quote.
 */
export function repairFrontmatter(src: string): string | null {
    const lines = src.split('\n');
    const out: string[] = [];
    let changed = false;
    for (let i = 0; i < lines.length; i++) {
        const m = TOP_KEY.exec(lines[i]);
        if (!m) {
            out.push(lines[i]);
            continue;
        }
        let value = m[2].trim();
        let j = i + 1;
        while (j < lines.length && CONTINUATION.test(lines[j]) && !LIST_ITEM.test(lines[j])) {
            value += ' ' + lines[j].trim();
            j++;
        }
        if (!needsQuotes(value)) {
            out.push(lines[i]);
            continue;
        }
        out.push(`${m[1]}: ${JSON.stringify(value)}`);
        changed = true;
        i = j - 1;
    }
    return changed ? out.join('\n') : null;
}

/** yaml.parse of a frontmatter, or of its repair when only that reads. */
export function parseFrontmatter(src: string): unknown {
    try {
        return yaml.parse(src);
    } catch (error) {
        const repaired = repairFrontmatter(src);
        if (repaired === null) throw error;
        try {
            return yaml.parse(repaired);
        } catch {
            throw error;
        }
    }
}

const FRONTMATTER = /^---\r?\n([\s\S]*?)\r?\n---(\r?\n|$)/;

/** A SKILL.md about to be written, with a frontmatter YAML reads as is. */
export function sanitizeSkillMd(content: string): string {
    const m = FRONTMATTER.exec(content);
    if (!m) return content;
    const src = m[1].replace(/\r\n/g, '\n');
    try {
        yaml.parse(src);
        return content;
    } catch {
        const repaired = repairFrontmatter(src);
        if (repaired === null) return content;
        try {
            yaml.parse(repaired);
        } catch {
            return content;
        }
        return `---\n${repaired}\n---${m[2]}${content.slice(m[0].length)}`;
    }
}
