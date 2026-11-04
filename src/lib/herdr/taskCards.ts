import type { UIMessage } from 'ai';

/** A herdr chat a turn handed coding work to (`alma herdr new|send`). */
export interface HerdrChatMade {
    paneId: string;
    agent: string;
    workspace: string;
    reused: boolean;
}

// The fixed line `alma herdr` prints (see electron/herdr/task.ts taskLine), first
// and last in its output. Unanchored: anything may lead it on its line (`✅ `, a
// shell prompt). iOS/Android mirror this in PersonalHerdrCard.
const LINE = /Herdr chat (started|continued): (\S+) \[([a-z]+)\] in "([^"\n]*)"/g;
// Colour codes a terminal-minded wrapper may wrap the line (or a word of it) in.
// eslint-disable-next-line no-control-regex
const ANSI = /\u001b\[[0-9;?]*[ -/]*[@-~]/g;

/** The chats `text` says were handed work, in order, each once. */
export function parseHerdrChats(text: string): HerdrChatMade[] {
    const out: HerdrChatMade[] = [];
    for (const m of text.replace(ANSI, '').matchAll(LINE)) {
        if (!out.some(o => o.paneId === m[2])) out.push({ paneId: m[2], agent: m[3], workspace: m[4], reused: m[1] === 'continued' });
    }
    return out;
}

function textOf(value: unknown): string {
    if (typeof value === 'string') return value;
    if (Array.isArray(value)) return value.map(textOf).join('\n');
    if (value && typeof value === 'object') return Object.values(value).map(textOf).join('\n');
    return '';
}

/** Every chat the turn's tool calls handed work to, in order, each once. */
export function herdrChatsInMessage(message: Pick<UIMessage, 'parts'> | null | undefined): HerdrChatMade[] {
    const out: HerdrChatMade[] = [];
    for (const part of message?.parts ?? []) {
        const p = part as { type?: string; output?: unknown };
        if (typeof p.type !== 'string' || !(p.type.startsWith('tool-') || p.type === 'dynamic-tool') || p.output === undefined) continue;
        for (const made of parseHerdrChats(textOf(p.output))) if (!out.some(o => o.paneId === made.paneId)) out.push(made);
    }
    return out;
}
