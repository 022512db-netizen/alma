import { bucketByGroup, deriveTopic, dominantBucket } from './merge';
import type { ComputeSummaryCtx, SummaryDecision, SummaryStatus, ToolAtom } from './types';

/** Aggregate status: waiting > running > all-cancelled > success. No "failed". */
function aggregateStatus(atoms: ToolAtom[], isStreaming: boolean): SummaryStatus {
    if (atoms.some(a => a.status === 'waiting')) return 'waiting';
    if (isStreaming && atoms.some(a => a.status === 'running')) return 'running';
    if (atoms.length > 0 && atoms.every(a => a.status === 'cancelled')) return 'cancelled';
    return 'success';
}

/** An atom carries useful info if it has a category or an object. */
function hasUsefulInfo(atom: ToolAtom): boolean {
    return atom.category !== 'unknown' || !!atom.object;
}

/**
 * Choose the summary shape.
 * Priority: waiting > single tool/stage > multi-stage shared topic > many
 * categories (count) > intent fallback. No "failed" branch by design.
 */
export function selectSummary(atoms: ToolAtom[], ctx: ComputeSummaryCtx): { decision: SummaryDecision; status: SummaryStatus } {
    if (atoms.length === 0) return { decision: { kind: 'fallback' }, status: 'success' };

    const status = aggregateStatus(atoms, !!ctx.isStreaming);

    if (status === 'waiting') {
        const waitingAtom = atoms.find(a => a.status === 'waiting')!;
        return { decision: { kind: 'waiting', object: waitingAtom.object, category: waitingAtom.category }, status };
    }

    const usefulAtoms = atoms.filter(hasUsefulInfo);
    if (usefulAtoms.length === 0) return { decision: { kind: 'fallback' }, status };

    if (usefulAtoms.length === 1) {
        const atom = usefulAtoms[0];
        return {
            decision: { kind: 'single', actionKey: atom.actionKey, object: atom.object, noObjectKey: atom.noObjectKey },
            status,
        };
    }

    const usefulBuckets = bucketByGroup(usefulAtoms);
    if (usefulBuckets.length === 1) {
        return { decision: { kind: 'group', group: usefulBuckets[0].group, topic: deriveTopic(usefulAtoms, ctx) }, status };
    }

    const topic = deriveTopic(usefulAtoms, ctx);
    const distinctCategories = new Set(usefulAtoms.map(a => a.category)).size;

    if (topic) {
        return {
            decision: {
                kind: 'multiStage',
                groups: usefulBuckets
                    .slice()
                    .sort((a, b) => b.atoms.length - a.atoms.length)
                    .slice(0, 2)
                    .map(b => b.group),
                topic,
            },
            status,
        };
    }

    if (distinctCategories > 3) {
        return { decision: { kind: 'categoryCount', count: distinctCategories }, status };
    }

    return { decision: { kind: 'group', group: dominantBucket(usefulBuckets).group, topic: undefined }, status };
}
