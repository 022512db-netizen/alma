export const MAX_SIDEBAR_PINNED_THREADS = 3;

export function parseSidebarPinSlot(value: unknown): number | null | undefined {
    if (value === null) return null;
    if (typeof value !== 'number' || !Number.isInteger(value) || value < 1 || value > MAX_SIDEBAR_PINNED_THREADS) return undefined;
    return value;
}

export function firstAvailableSidebarPinSlot(slots: Array<number | null | undefined>): number | null {
    const used = new Set(slots.filter((slot): slot is number => typeof slot === 'number'));
    for (let slot = 1; slot <= MAX_SIDEBAR_PINNED_THREADS; slot += 1) {
        if (!used.has(slot)) return slot;
    }
    return null;
}
