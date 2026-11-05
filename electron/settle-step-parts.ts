/**
 * Parts of an assistant bubble whose step has FINISHED (e.g. the bubble a
 * steering fold leaves behind). Some providers never send reasoning-end for a
 * trailing reasoning block, so the UI snapshot keeps it `streaming`; once the
 * step is over that is just finished thinking. Returns null when nothing changed.
 */
export function settleFinishedStepParts<P extends { type?: string; state?: string }>(parts: readonly P[] | undefined): P[] | null {
    if (!parts?.length) return null;
    let changed = false;
    const next = parts.map(part => {
        if ((part.type === 'reasoning' || part.type === 'text') && part.state === 'streaming') {
            changed = true;
            return { ...part, state: 'done' };
        }
        return part;
    });
    return changed ? next : null;
}
