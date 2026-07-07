import { truncateObject } from './extract';
import type { ComputeSummaryCtx, GroupKey, ToolAtom } from './types';

export interface GroupBucket {
    group: GroupKey;
    atoms: ToolAtom[];
}

const ADJACENT_TOPIC_MAX_ZH = 10;
const TOPIC_BODY_OVERLAP_RATIO = 0.7;
const TOPIC_BLACKLIST = /^(任务|工作|内容|流程|过程|步骤|结果|信息|数据|状态|task|work|content|process|step|result|info|data|status)$/i;

const LEADING_FILLERS = [
    '现在',
    '接下来',
    '然后',
    '我先',
    '我来',
    '我会',
    '我将',
    '让我',
    '正在',
    '已经',
    '已',
    '好的',
    '首先',
    '稍等',
    '请稍等',
    '马上',
    '立即',
    '下面',
    '下一步',
];
const TRAILING_MODIFIERS = ['已完成', '已经完成', '完成了', '已结束', '已就绪', '准备就绪'];

/** Group atoms into buckets preserving first-seen order. */
export function bucketByGroup(atoms: ToolAtom[]): GroupBucket[] {
    const buckets: GroupBucket[] = [];
    const indexByGroup = new Map<GroupKey, number>();
    for (const atom of atoms) {
        const existing = indexByGroup.get(atom.group);
        if (existing != null) buckets[existing].atoms.push(atom);
        else {
            indexByGroup.set(atom.group, buckets.length);
            buckets.push({ group: atom.group, atoms: [atom] });
        }
    }
    return buckets;
}

/** The bucket with the most atoms (first-seen wins ties). */
export function dominantBucket(buckets: GroupBucket[]): GroupBucket {
    return buckets.reduce((best, cur) => (cur.atoms.length > best.atoms.length ? cur : best), buckets[0]);
}

function stripLeadingFillers(s: string): string {
    let cur = s;
    for (let i = 0; i < 3; i++) {
        let matched = false;
        for (const word of LEADING_FILLERS) {
            if (cur.startsWith(word)) {
                cur = cur.slice(word.length).replace(/^[，,、:：\s]+/, '');
                matched = true;
                break;
            }
        }
        if (!matched) break;
    }
    return cur;
}

function stripTrailingModifiers(s: string): string {
    let cur = s;
    for (const word of TRAILING_MODIFIERS) {
        if (cur.endsWith(word)) {
            cur = cur.slice(0, -word.length);
            break;
        }
    }
    return cur.trim();
}

/** Extract the first "informative" keyword phrase from a clause. */
function extractKeyPhrase(clause: string): string | undefined {
    let cur = stripLeadingFillers(clause).trim();
    if (!cur) return undefined;
    const introMatch = cur.match(/^(?:找到了?|获取到|拿到了?|发现|看到|读到|确认了?|查到了?)\s*[:：]\s*(.+)/);
    if (introMatch) cur = introMatch[1].trim();
    const phrase = cur.split(/[，,、:：\s]/)[0].trim();
    if (!phrase) return undefined;
    const trimmed = stripTrailingModifiers(phrase).trim();
    if (!trimmed || trimmed.length < 2) return undefined;
    if (TOPIC_BLACKLIST.test(trimmed)) return undefined;
    return /[一-鿿]/.test(trimmed) && trimmed.length > ADJACENT_TOPIC_MAX_ZH ? `${trimmed.slice(0, ADJACENT_TOPIC_MAX_ZH)}…` : truncateObject(trimmed);
}

/** Derive a short topic from adjacent body text (keyword-ised). */
function topicFromAdjacentText(adjacentText?: string): string | undefined {
    if (!adjacentText) return undefined;
    const cleaned = adjacentText
        .replace(/```[\s\S]*?```/g, ' ')
        .replace(/[`*#>-]/g, ' ')
        .replace(/\s+/g, ' ')
        .trim();
    if (!cleaned) return undefined;
    const firstClause = cleaned.split(/[。．.!！?？;；\n]/)[0].trim();
    if (firstClause.length < 2) return undefined;
    const topic = extractKeyPhrase(firstClause);
    if (!topic) return undefined;
    const topicCore = topic.replace(/…$/, '');
    if (topicCore === firstClause) return undefined;
    if (firstClause.length >= 6 && topicCore.length / firstClause.length >= TOPIC_BODY_OVERLAP_RATIO) return undefined;
    return topic;
}

/** Derive a shared topic: prefer a tool object, else adjacent body text. */
export function deriveTopic(atoms: ToolAtom[], ctx: ComputeSummaryCtx): string | undefined {
    const objects = atoms.map(a => a.object).filter((o): o is string => !!o);
    if (objects.length > 0) return truncateObject(objects[0]);
    return topicFromAdjacentText(ctx.adjacentText);
}
