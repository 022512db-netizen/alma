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

/**
 * What each field asks for, in the clerk's prompt: a bare key such as
 * `excludes` or `source` left the model unsure and it answered null
 * (Discord: tangcuyu). Mirrored in server-go/internal/crystal.
 */
export const FIELD_HINTS: Record<string, string> = {
    identity: '身份——它是谁或是什么：名称与识别特征',
    time: '时间——发生或存在的时间、时间段；材料没写明时，用材料前面括号里的记录时间',
    participants: '参与者——涉及的人、组织或角色',
    source: '来源——这些信息出自哪里（哪段对话、笔记、文档或哪个人）',
    status: '状态——当前状态或进展（进行中、已完成、待验证等）',
    definition: '定义——一句话说明它是什么',
    includes: '包含范围——属于它的情况、组成部分或典型范围',
    excludes: '排除边界——不属于它的情况、容易混淆但不算它的东西',
    examples: '实例——材料里出现的具体例子',
    statement: '主张——要表达的核心论点',
    scope: '范围——适用或涵盖的范围',
    supporting: '支持材料——支持它的证据或理由',
    opposing: '反向材料——反对、质疑或限制它的证据',
    trigger: '触发——什么时候、什么条件下开始',
    inputs: '输入——需要的信息、材料或资源',
    steps: '步骤——按顺序的操作步骤',
    outputs: '输出——产出的结果',
    failure_handling: '失败处理——出错或失败时怎么办',
    permissions: '权限——需要的权限，谁可以执行',
    subjects: '适用对象——约束的人、事或场景',
    conditions: '生效条件——什么时候生效',
    forbidden_allowed: '禁止与允许——禁止什么、允许什么',
    exceptions: '例外——不适用的情况',
    stop_conditions: '停止条件——何时失效或停止',
    goal: '目标——想达成什么',
    deliverables: '交付物——产出的具体成果',
    version: '版本——版本号或阶段',
    rights_status: '权利状态——版权、授权或归属情况',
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
