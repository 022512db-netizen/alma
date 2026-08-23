/**
 * 结晶清单规格 — the FIXED per-type checklists (user spec, verbatim types).
 * The validator only ever checks against these; the AI can prefill values but
 * a checklist's shape is never negotiable from conversation content.
 */

export type CrystalType = 'entity' | 'concept' | 'claim' | 'process' | 'rule' | 'project';

export interface ChecklistFieldValue {
    value: string;
    /** Source anchors: alma:// URIs or message anchor references. Required for validity. */
    sources: string[];
    /** User-flagged unresolved conflict — blocks crystallization until cleared. */
    conflict?: boolean;
}

export type Checklist = Record<string, ChecklistFieldValue>;

/** field key → i18n-able label (renderer translates; key is canonical). */
export const CHECKLIST_SPECS: Record<CrystalType, string[]> = {
    // 实体／事件
    entity: ['identity', 'time', 'participants', 'source', 'status'],
    // 概念
    concept: ['definition', 'includes', 'excludes', 'examples', 'source'],
    // 主张／论证
    claim: ['statement', 'scope', 'supporting', 'opposing', 'status'],
    // 流程／Skill
    process: ['trigger', 'inputs', 'steps', 'outputs', 'failure_handling', 'permissions'],
    // 规则
    rule: ['subjects', 'conditions', 'forbidden_allowed', 'exceptions', 'stop_conditions'],
    // 项目／成果
    project: ['goal', 'scope', 'deliverables', 'version', 'source', 'rights_status'],
};

export const CRYSTAL_TYPES = Object.keys(CHECKLIST_SPECS) as CrystalType[];

export interface ValidationResult {
    ready: boolean;
    /** Required fields still missing a value or a source. */
    missing: string[];
    /** Fields carrying an unresolved conflict flag. */
    conflicted: string[];
}

/**
 * The mechanical gate: every required field has a non-empty value AND at
 * least one source, and no field carries an unresolved conflict. Nothing
 * here is heuristic — the AI cannot argue with it, and it approves nothing.
 */
export function validateChecklist(type: CrystalType | null, checklist: Checklist): ValidationResult {
    if (!type || !CHECKLIST_SPECS[type]) {
        return { ready: false, missing: ['type'], conflicted: [] };
    }
    const missing: string[] = [];
    const conflicted: string[] = [];
    for (const field of CHECKLIST_SPECS[type]) {
        const entry = checklist[field];
        if (!entry || !entry.value?.trim() || !Array.isArray(entry.sources) || entry.sources.length === 0) {
            missing.push(field);
        } else if (entry.conflict) {
            conflicted.push(field);
        }
    }
    return { ready: missing.length === 0 && conflicted.length === 0, missing, conflicted };
}
