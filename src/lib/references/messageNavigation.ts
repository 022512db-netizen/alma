/** Avoid a second fragment inside HashRouter (file: URLs encode it as %23). */
export function messageReferenceRoute(threadId: string, messageId: string): string {
    return `/chat/${encodeURIComponent(threadId)}?message=${encodeURIComponent(messageId)}`;
}

export function referencedMessageTarget(search: string, hash: string): string | null {
    const value = new URLSearchParams(search).get('message');
    if (value) return value;
    if (!hash.startsWith('#msg-')) return null;
    try {
        return decodeURIComponent(hash.slice(5));
    } catch {
        return null;
    }
}
/** Let the virtualizer mount at the source, instead of racing its bottom mount. */
export function referenceInitialLocation(messageIds: string[], target?: string) {
    const index = target ? messageIds.indexOf(target) : -1;
    return { index: index < 0 ? Math.max(0, messageIds.length - 1) : index, align: index < 0 ? ('end' as const) : ('start' as const) };
}
