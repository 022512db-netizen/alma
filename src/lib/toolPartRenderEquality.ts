function isRecord(value: unknown): value is Record<string, unknown> {
    return typeof value === 'object' && value !== null && !Array.isArray(value);
}

export function shallowEqualObjectValues(left: unknown, right: unknown): boolean {
    if (Object.is(left, right)) return true;
    if (!isRecord(left) || !isRecord(right)) return false;

    const leftKeys = Object.keys(left);
    const rightKeys = Object.keys(right);
    if (leftKeys.length !== rightKeys.length) return false;

    return leftKeys.every(key => Object.prototype.hasOwnProperty.call(right, key) && Object.is(left[key], right[key]));
}

/**
 * DeltaAccumulator snapshots shallow-clone tool parts and their mutable fields.
 * Compare those fields one level deep so unrelated message deltas do not redraw
 * an unchanged expanded tool, while real tool state/output changes still do.
 */
export function areToolPartsRenderEqual(left: Record<string, unknown>, right: Record<string, unknown>): boolean {
    if (Object.is(left, right)) return true;

    const leftKeys = Object.keys(left);
    const rightKeys = Object.keys(right);
    if (leftKeys.length !== rightKeys.length) return false;

    return leftKeys.every(key => {
        if (!Object.prototype.hasOwnProperty.call(right, key)) return false;
        if (key === 'input' || key === 'streamingOutput' || key === 'approvalDecision') {
            return shallowEqualObjectValues(left[key], right[key]);
        }
        return Object.is(left[key], right[key]);
    });
}
