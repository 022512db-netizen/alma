import { JSDOM } from 'jsdom';
import { describe, expect, it } from 'vitest';
import { assembleDocument, assembleShellDocument } from '../../shared/components/generative-ui/assemble-document';

// What sendPrompt posts is a chat message: a password typed in a widget's
// form must not be in it (Discord: fan).
function page(doc: string) {
    const sent: unknown[] = [];
    const dom = new JSDOM(doc.replace(/<script[^>]*src=[^>]*><\/script>/g, ''), {
        runScripts: 'dangerously',
        beforeParse(w) {
            (w as unknown as Record<string, unknown>).ResizeObserver = class {
                observe() {}
            };
            w.postMessage = ((m: { type: string; text?: unknown }) => m.type === 'send-prompt' && sent.push(m.text)) as never;
        },
    });
    const w = dom.window;
    const type = (id: string, value: string) => {
        const f = w.document.getElementById(id) as HTMLInputElement;
        f.value = value;
        f.dispatchEvent(new w.Event('input', { bubbles: true }));
        return f;
    };
    return { w, sent, type, send: (t: unknown) => (w as unknown as { sendPrompt(t: unknown): void }).sendPrompt(t) };
}
const form = '<input id="user"><input id="pw" type="password">';
const docs = {
    document: () => page(assembleDocument(form, false)),
    shell: () => {
        const p = page(assembleShellDocument(false));
        p.w.document.getElementById('content')!.innerHTML = form;
        return p;
    },
};

describe.each(Object.entries(docs))('sendPrompt in the %s', (_, open) => {
    it('blanks out what was typed in a password field', () => {
        const { sent, type, send } = open();
        type('user', 'fan@example.com');
        type('pw', 'hunter2!');
        send('Sign in as fan@example.com with hunter2!');
        expect(sent).toEqual(['Sign in as fan@example.com with ••••••']);
    });
    it('also after the field was emptied or shown as text', () => {
        const { sent, type, send } = open();
        type('pw', 'hunter2!').value = '';
        send('hunter2!');
        type('pw', 'hunter3!').type = 'text';
        type('pw', 'hunter3!x');
        send('pw=hunter3!x');
        expect(sent).toEqual(['••••••', 'pw=••••••']);
    });
    it('leaves every other message as it is', () => {
        const { sent, send } = open();
        send('Tell me more about step 2');
        send(undefined);
        expect(sent).toEqual(['Tell me more about step 2', undefined]);
    });
});
