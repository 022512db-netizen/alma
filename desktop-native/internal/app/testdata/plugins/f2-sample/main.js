// Sample plugin for the plugin UI host v2 e2e (TestE2EF2Pl*). None of its
// commands is in the manifest: they exist only through
// context.commands.register, as a runtime-registered command does. Each
// outcome is written on the 'f2-status' status bar item.
export async function activate(context) {
    const item = context.ui.createStatusBarItem({ id: 'f2-status', alignment: 'right', priority: 5 });
    item.text = 'F2 ready';
    item.tooltip = 'F2 sample';
    item.show();

    let step = null; // resolves the progress task's current wait
    const wait = () => new Promise((resolve) => { step = resolve; });

    const many = context.commands.register('pickMany', {
        title: 'Pick fruit', description: 'Multi-select quick pick',
        handler: async () => {
        const picked = await context.ui.showQuickPick(
            [
                { label: 'Apples', description: 'red', value: 'apple' },
                { label: 'Bananas', description: 'yellow', detail: 'Ripe in a week', value: 'banana' },
                { label: 'Cherries', description: 'dark', value: 'cherry' },
            ],
            { title: 'Pick fruit', placeholder: 'Any number of them', canSelectMany: true },
        );
        item.text = `F2 many: ${picked === undefined ? 'cancelled' : JSON.stringify(picked)}`;
        return picked ?? null;
    } });

    const progress = context.commands.register('progress', {
        title: 'Import notes', description: 'withProgress with a Cancel',
        handler: async () => {
        item.text = 'F2 progress: running';
        const out = await context.ui.withProgress({ title: 'Importing notes', cancellable: true }, async (p, token) => {
            for (let i = 1; i <= 3; i++) {
                await wait();
                if (token.isCancellationRequested) return 'cancelled';
                p.report({ message: `Step ${i} of 3`, increment: 30 });
            }
            await wait();
            return token.isCancellationRequested ? 'cancelled' : 'done';
        });
        item.text = `F2 progress: ${out}`;
        return out;
    } });

    // Moves the progress task on; the task checks its token after each step.
    const next = context.commands.register('step', async () => {
        const s = step;
        step = null;
        if (s) s();
        return !!s;
    });

    const notify = context.commands.register('notify', {
        title: 'Notify',
        handler: async () => {
        for (const type of ['info', 'success', 'warning', 'error']) {
            context.ui.showNotification(`F2 ${type} notification`, { type, duration: 0 });
        }
        return true;
    } });

    return { dispose() { for (const d of [many, progress, next, notify, item]) d.dispose?.(); } };
}
