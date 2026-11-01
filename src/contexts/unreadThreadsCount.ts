/** The part of a thread the unread count needs. */
interface ThreadLike {
    id: string;
    isGenerating?: boolean;
}

/**
 * Unread threads the sidebar would show a dot for: ones still in a thread
 * list and not generating again. A mark can outlive its thread (deleted on
 * another device while this one was closed), and a count that no thread
 * explains could never be cleared. Before any list has loaded, every mark
 * counts.
 */
export function shownUnreadCount(unreadIds: ReadonlySet<string>, lists: (readonly ThreadLike[] | undefined)[]): number {
    if (unreadIds.size === 0) return 0;
    const loaded = lists.filter((l): l is readonly ThreadLike[] => Array.isArray(l));
    if (loaded.length === 0) return unreadIds.size;
    const counted = new Set<string>();
    for (const list of loaded) {
        for (const t of list) {
            if (!t.isGenerating && unreadIds.has(t.id)) counted.add(t.id);
        }
    }
    return counted.size;
}
