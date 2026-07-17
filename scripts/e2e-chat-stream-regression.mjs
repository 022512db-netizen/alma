import WebSocket from 'ws';
import { execSync } from 'node:child_process';
const targets = await (await fetch('http://localhost:9222/json')).json();
const page = targets.find(t => t.type === 'page' && !/more-menu|appshot|quick-chat/.test(t.url));
const ws = new WebSocket(page.webSocketDebuggerUrl, { maxPayload: 64 * 1024 * 1024 });
await new Promise(r => ws.on('open', r));
let mid = 0; const pending = new Map();
ws.on('message', raw => { const m = JSON.parse(raw.toString()); if (m.id && pending.has(m.id)) { pending.get(m.id)(m); pending.delete(m.id); }
  else if (m.method === 'Runtime.consoleAPICalled' && m.params.type === 'error') {
    const t = m.params.args.map(a => a.value ?? a.description ?? '').join(' ');
    if (/VanishGuard/.test(t)) console.log('  !! ' + t.slice(0, 200));
  }});
const send = (method, params = {}) => new Promise(res => { const id = ++mid; pending.set(id, res); ws.send(JSON.stringify({ id, method, params })); });
const evalJs = async e => (await send('Runtime.evaluate', { expression: e, returnByValue: true })).result?.result?.value;
await send('Runtime.enable');
execSync(`osascript -e 'tell application "System Events" to set frontmost of (first process whose name is "Electron") to true'`);
await new Promise(r => setTimeout(r, 800));
console.log('visibility:', await evalJs('document.visibilityState'));

const rows = async () => await evalJs(`JSON.stringify([...document.querySelectorAll('[data-virtuoso-scroller] [data-index]')].map(r => (r.innerText||'').replace(/\\s+/g,' ').slice(0,32)))`);
const submit = async text => {
    await evalJs(`(() => { const ta=document.querySelector('textarea'); const s=Object.getOwnPropertyDescriptor(window.HTMLTextAreaElement.prototype,'value').set; s.call(ta,${JSON.stringify(text)}); ta.dispatchEvent(new Event('input',{bubbles:true})); return 1; })()`);
    await new Promise(r => setTimeout(r, 400));
    return await evalJs(`(() => { const b=document.querySelector('button.prompt-submit-button:not([disabled])'); if(!b) return 'NO-BTN'; b.click(); return 'ok'; })()`);
};
const waitIdle = async () => {
    for (let i = 0; i < 60; i++) {
        await new Promise(r => setTimeout(r, 1000));
        const streaming = await evalJs(`!!document.querySelector('button.prompt-submit-button [class*="lucide-square"], .prompt-submit-button svg[class*="square"]')`);
        if (!streaming && i > 3) return;
    }
};

// Turn 1 from main page
await evalJs(`location.hash = '#/'`);
await new Promise(r => setTimeout(r, 2000));
console.log('turn1 submit:', await submit('第一轮：报出暗号 ALPHA'));
await waitIdle();
console.log('after turn1:', await rows());

// Turn 2 in the same thread
console.log('turn2 submit:', await submit('第二轮：报出暗号 BRAVO'));
await waitIdle();
console.log('after turn2:', await rows());

// Turn 3 for good measure
console.log('turn3 submit:', await submit('第三轮：报出暗号 CHARLIE'));
await waitIdle();
console.log('after turn3:', await rows());
console.log('url:', await evalJs('location.hash'));
ws.close(); process.exit(0);

// Regression harness for the "streamed messages vanish / prior turns wiped"
// bug family (PM-120, new-chat clobber, second-turn wipe). Run against a dev
// app with CDP on :9222 and its window visible:
//   node scripts/e2e-chat-stream-regression.mjs
// PASS = every turn's user+assistant rows survive all three turns and no
// [VanishGuard] errors appear.
