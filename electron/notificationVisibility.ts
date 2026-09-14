/** Only the focused conversation can see its reply; other Alma windows cannot. */
export function focusedWindowShowsThread(url: string | undefined, threadId: string): boolean {
    if (!url) return false;
    try {
        const route = new URL(url).hash.slice(1).split(/[?#]/)[0];
        return decodeURIComponent(route) === `/chat/${threadId}`;
    } catch {
        return false;
    }
}
