/**
 * A thread Alma opened to look at a herdr chat that stopped. Its result goes
 * back to the main conversation, so it stays out of the chat lists (X:
 * @khoilv); Settings → runs still opens it. Threads from before the
 * `herdrFollowUp` flag are told by their title.
 *
 * Mirrored by desktop-native hiddenFromThreadList and the iOS/Android
 * AppModel.isHerdrFollowUp.
 */
export function isHerdrFollowUpThread(t: { title: string; metadata: any }): boolean {
    const run = t.metadata?.personalRun;
    if (!run) return false;
    if (run.herdrFollowUp) return true;
    return run.kind === 'dispatch' && (t.title === 'herdr' || t.title.startsWith('herdr · '));
}
