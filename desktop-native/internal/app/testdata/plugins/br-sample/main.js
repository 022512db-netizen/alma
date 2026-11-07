// Sample plugin for the /ws/plugins e2e (TestE2EBrPl*). Every answer the
// plugin receives is recorded on the status bar item and in globalThis so
// the test can read it back over GET /api/plugins/br-sample... and the item.
export async function activate(context) {
    const item = context.ui.createStatusBarItem({ id: 'br-status', alignment: 'left', priority: 10 });
    item.text = 'BR ready';
    item.tooltip = 'Run the BR sample';
    item.command = 'br-sample.greet';
    item.show();
    const greet = context.commands.register('greet', async () => {
        const name = await context.ui.showInputBox({ title: 'Your name', prompt: 'Who should BR greet?', placeholder: 'Name' });
        if (name === undefined) {
            item.text = 'BR cancelled';
            return 'cancelled';
        }
        item.text = `Hello ${name}`;
        const color = await context.ui.showQuickPick(
            [
                { label: 'Red', description: 'warm', value: 'red' },
                { label: 'Green', description: 'calm', detail: 'The colour of the accent', value: 'green' },
                { label: 'Blue', description: 'cool', value: 'blue' },
            ],
            { title: 'Pick a colour', placeholder: 'Colour' },
        );
        item.text = `Hello ${name} · ${color ?? 'none'}`;
        const ok = await context.ui.showConfirmDialog(`Greet ${name} in ${color}?`, { title: 'Confirm greeting', confirmLabel: 'Greet', cancelLabel: 'Skip' });
        item.text = `Hello ${name} · ${color ?? 'none'} · ${ok ? 'yes' : 'no'}`;
        context.ui.showNotification(`Greeted ${name}`, { type: 'success' });
        return item.text;
    });
    return { dispose() { greet.dispose?.(); item.dispose?.(); } };
}
