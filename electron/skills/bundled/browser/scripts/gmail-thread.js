// An open Gmail conversation, one message per entry, each with its sender.
// The user's own messages are marked [ME (the user)]: the account address is
// in the tab title ("… - me@gmail.com - Gmail"). Quoted history is cut off.
(() => {
    const me = (document.title.match(/[\w.+-]+@[\w.-]+/) || [''])[0].toLowerCase();
    const seen = new Set();
    const out = [...document.querySelectorAll('div.adn, div.kv')]
        .map(m => {
            const s = m.querySelector('span.gD[email]');
            if (!s) return null;
            const e = s.getAttribute('email').toLowerCase();
            const who = e === me ? 'ME (the user)' : `${s.getAttribute('name') || ''} <${e}>`;
            const date = m.querySelector('span.g3')?.getAttribute('title') || '';
            if (seen.has(e + date)) return null;
            seen.add(e + date);
            const text = m.querySelector('div.a3s')?.innerText || m.querySelector('.iA, .y2')?.innerText || '';
            const body = text
                .split(/\n[^\n]{0,80}于\d{4}年[^\n]*写道|\nOn [^\n]{5,120}wrote:/)[0]
                .trim()
                .slice(0, 1500);
            return `[${who}] ${date}\n${body}`;
        })
        .filter(Boolean);
    if (!out.length) return 'No open Gmail conversation in this tab (open one first).';
    return `ME = ${me || '(unknown: read the address from the tab title)'}\n\n${out.join('\n---\n')}`;
})();
