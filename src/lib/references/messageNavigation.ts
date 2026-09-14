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
