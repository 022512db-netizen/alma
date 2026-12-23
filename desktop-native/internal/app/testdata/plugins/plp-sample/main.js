// Sample plugin for TestE2EPlpPanel: a toolbar button that opens a panel of
// the plugin's own. What the panel's page posts is written on the button's
// tooltip, and answered to the page.
const icon =
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M16 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2V8z"/><path d="M15 3v4a2 2 0 0 0 2 2h4"/></svg>';

const page = (n) => `
<h3>Notes, page ${n}</h3>
<ul id="log"></ul>
<button onclick="alma.postMessage({ add: 'milk' })">Add milk</button>
<script>
alma.onMessage((m) => {
    const li = document.createElement('li');
    li.textContent = JSON.stringify(m);
    document.getElementById('log').append(li);
});
</script>`;

export async function activate(context) {
    const panel = context.ui.createPanel({ id: 'notes', title: 'PLP notes', icon, html: page(1) });
    const button = context.ui.createToolbarButton({
        id: 'open',
        icon,
        tooltip: 'PLP open',
        onClick: ({ threadId }) => {
            panel.toggle();
            panel.postMessage({ thread: threadId ?? null });
        },
    });
    const got = panel.onMessage((m) => {
        button.tooltip = `PLP got ${JSON.stringify(m)}`;
        panel.postMessage({ saved: m });
    });
    const redraw = context.commands.register('redraw', () => {
        panel.title = 'PLP notes 2';
        panel.html = page(2);
    });
    const drop = context.commands.register('drop', () => panel.dispose());
    return { dispose: () => [got, redraw, drop, button, panel].forEach((d) => d.dispose()) };
}
