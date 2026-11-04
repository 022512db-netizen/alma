/**
 * Coding tasks the personal agent handed to herdr, watched until they are
 * really over. A herdr chat that stops is not always finished: it may have
 * stopped to ask a question (a permission prompt, an AskUserQuestion, or a
 * turn that ends on "should I …?"). Each time a watched chat stops, the
 * personal agent is told how it stopped and what it said, and decides:
 * report the result, answer for the user, or ask the user.
 */
import fs from 'fs';
import type { HerdrChatItem } from './transcript';
import { isFreeText, moveKeys, rowOfOption, stepsTo, type PendingPrompt } from '../../src/lib/herdr/prompt';

export interface HerdrTaskWatch {
    paneId: string;
    /** The conversation that handed the task over; follow-ups report there. */
    threadId: string;
    task: string;
    workspace: string;
    agent: string;
    /** Follow-ups so far, each a time the chat stopped. */
    stops: number;
    startedAt: number;
}

export interface HerdrTaskStop {
    watch: HerdrTaskWatch;
    /** `blocked`: waiting on a prompt on screen; `done`/`idle`: the turn ended. */
    status: string;
    /** The chat's last words, its final reply. */
    lastReply: string | null;
    /** An AskUserQuestion it is waiting on, as text. */
    question: string | null;
    /** The choice on screen, when it waits on one. */
    prompt: PendingPrompt | null;
}

/** A watch gives up after this many stops, or this long, so a chat can't keep the agent talking forever. */
export const MAX_STOPS = 8;
const MAX_AGE_MS = 24 * 60 * 60 * 1000;
/** A status must hold this long to count: a chat flips through states as it answers. */
export const SETTLE_MS = 4_000;

const STOPPED = new Set(['done', 'idle', 'blocked']);

/** Whether a status change ends a stretch of work: work that ended, or anything that now waits on the user. */
export function isStop(from: string, to: string): boolean {
    if (to === 'blocked') return from !== 'blocked';
    return from === 'working' && STOPPED.has(to);
}

export class HerdrTaskWatches {
    private watches = new Map<string, HerdrTaskWatch>();

    constructor(
        private readonly file: string | null,
        private readonly now: () => number = Date.now
    ) {
        if (!file) return;
        try {
            const saved = JSON.parse(fs.readFileSync(file, 'utf8')) as HerdrTaskWatch[];
            for (const w of saved) if (w?.paneId && w.threadId) this.watches.set(w.paneId, w);
            this.sweep();
        } catch {
            /* none yet */
        }
    }

    /** Watches a chat for a task just sent to it; a task sent again to the same chat starts over. */
    watch(w: Omit<HerdrTaskWatch, 'stops' | 'startedAt'>): void {
        this.watches.set(w.paneId, { ...w, stops: 0, startedAt: this.now() });
        this.save();
    }

    get(paneId: string): HerdrTaskWatch | undefined {
        this.sweep();
        return this.watches.get(paneId);
    }

    /** Counts a stop; the watch for it, or undefined when the pane isn't watched (or no longer). */
    stopped(paneId: string): HerdrTaskWatch | undefined {
        const w = this.get(paneId);
        if (!w) return undefined;
        w.stops++;
        if (w.stops >= MAX_STOPS) this.watches.delete(paneId);
        this.save();
        return w;
    }

    unwatch(paneId: string): void {
        if (this.watches.delete(paneId)) this.save();
    }

    /** Drops watches on panes that closed. */
    keepOnly(paneIds: Set<string>): void {
        let changed = false;
        for (const id of this.watches.keys()) if (!paneIds.has(id)) changed = this.watches.delete(id) || changed;
        if (changed) this.save();
    }

    private sweep(): void {
        const now = this.now();
        for (const [id, w] of this.watches) if (now - w.startedAt > MAX_AGE_MS) this.watches.delete(id);
    }

    private save(): void {
        if (!this.file) return;
        try {
            fs.writeFileSync(this.file, JSON.stringify([...this.watches.values()]));
        } catch {
            /* a lost watch only means no follow-up */
        }
    }
}

/** The chat's last reply: the text of its final assistant message after the last user message. */
export function lastReply(items: HerdrChatItem[]): string | null {
    for (let i = items.length - 1; i >= 0; i--) {
        const it = items[i];
        if (it.kind === 'user' && !it.queued) return null;
        if (it.kind === 'assistant' && it.text?.trim()) return it.text.trim();
    }
    return null;
}

interface AskInput {
    questions?: { question?: string; header?: string; multiSelect?: boolean; options?: { label?: string; description?: string }[] }[];
}

/** An AskUserQuestion still waiting for its answer at the end of the chat, as text. */
export function pendingQuestion(items: HerdrChatItem[]): string | null {
    for (let i = items.length - 1; i >= 0; i--) {
        const it = items[i];
        if (it.kind === 'user') return null;
        if (it.kind !== 'tool' || !it.tool) continue;
        if (it.tool.name !== 'AskUserQuestion') return null;
        if (it.tool.result !== undefined) return null;
        const qs = (it.tool.input as AskInput | undefined)?.questions ?? [];
        const lines: string[] = [];
        qs.forEach((q, n) => {
            lines.push(`${qs.length > 1 ? `${n + 1}. ` : ''}${q.question ?? ''}${q.multiSelect ? ' (pick any)' : ''}`);
            for (const o of q.options ?? []) lines.push(`   - ${o.label ?? ''}${o.description ? ` — ${o.description}` : ''}`);
        });
        return lines.join('\n').trim() || null;
    }
    return null;
}

/** The choice on screen as the follow-up reads it: numbered options, the cursor's one marked. */
export function promptText(p: PendingPrompt): string {
    const rows = p.options.map(o => `${o.number}. ${o.checked === null ? '' : o.checked ? '[x] ' : '[ ] '}${o.label}${o.selected ? '   ← cursor' : ''}`);
    return [
        p.question ?? '(no question line)',
        ...(p.context?.command ? [`Command: ${p.context.command}`] : []),
        ...rows,
        ...(p.submit ? [`(then ${p.submit.label})`] : []),
    ].join('\n');
}

const clip = (s: string, n: number) => (s.length > n ? `${s.slice(0, n)}…` : s);

/** What the personal agent is asked each time a watched chat stops. */
export function stopBrief(stop: HerdrTaskStop): string {
    const w = stop.watch;
    const pane = w.paneId;
    const waits = stop.status === 'blocked' || !!stop.question || !!stop.prompt;
    const lines = [
        `[A herdr chat you handed a coding task to has stopped. Decide what it needs; nobody but you has looked at it yet.]`,
        '',
        `Chat: ${pane} [${w.agent}] in "${w.workspace}". Status now: ${stop.status}${waits ? ' (waiting on an answer)' : ''}. Stops so far: ${w.stops} of ${MAX_STOPS}.`,
        '',
        'The task you gave it:',
        clip(w.task, 4_000),
    ];
    if (stop.lastReply) lines.push('', 'Its last reply:', clip(stop.lastReply, 6_000));
    if (stop.question) lines.push('', 'It asked (AskUserQuestion, still unanswered):', stop.question);
    if (stop.prompt) lines.push('', 'On its screen, waiting for a choice:', promptText(stop.prompt));
    lines.push(
        '',
        'Decide which of these it is, and act:',
        '1. It finished the task (or gave up for good). Reply with what came of it, for the user, in 1–3 short lines in their language: the outcome, not a report about the chat. That reply is texted to them.',
        `2. It stopped to ask something or wait for a go-ahead ("should I…?", "which one?", a permission prompt, a plan to approve). Do NOT tell the user it is done. Answer it yourself, the way the user would, from the task, the conversation and sensible defaults: pick the option that keeps the task moving within what was asked. Answer a choice on screen with \`alma herdr answer --pane ${pane} --option <n>\` (add \`--text "<words>"\` for a "Type something" row); answer a question in its reply with \`alma herdr send --pane ${pane} "<answer>"\`. Then reply exactly "(no output)": you will hear from this chat again when it next stops.`,
        '3. It asks something only the user can decide: their taste or a real choice between outcomes, credentials or accounts, money, anything destructive or hard to undo (deleting data, force-pushing, publishing, releasing when the task did not say so), or the task is ambiguous enough that guessing would waste the work. Then do not answer it: reply with the question to the user, short, in their language, with the options if there are any. That reply is texted to them.',
        '',
        'Check before you answer: `alma herdr chats` shows its status now; if it is already working again, someone answered it, so reply "(no output)".'
    );
    if (w.stops >= MAX_STOPS - 1) lines.push('', 'This chat has stopped many times; unless the answer is obvious, ask the user (3) instead.');
    return lines.join('\n');
}

export type AnswerStep = { keys: string[] } | { text: string };

/**
 * The keys that answer a choice on screen, as the prompt banner presses
 * them: move to the option's row and press Enter, or type its number when
 * the cursor can't be seen. A "Type something" row gets `text` typed in
 * place of its label. A box in a multiple-choice question toggles, and the
 * question stays until `submit`. A string is why it can't be answered.
 */
export function answerSteps(p: PendingPrompt, choice: { option?: number; text?: string; submit?: boolean }): AnswerStep[] | string {
    if (choice.submit) {
        if (!p.submit) return 'this choice has no Submit row; pick an option';
        const steps = stepsTo(p, p.submit.row);
        return steps === null ? "can't see the cursor on the screen" : [{ keys: [...moveKeys(steps), 'enter'] }];
    }
    const n = choice.option;
    if (!n || n < 1 || n > p.options.length) return `pick an option from 1 to ${p.options.length}`;
    const i = n - 1;
    const option = p.options[i];
    const steps = stepsTo(p, rowOfOption(p, i));
    if (isFreeText(p, i)) {
        const words = (choice.text ?? '').trim();
        if (!words) return `option ${n} takes your own words: pass --text`;
        if (steps === null) return "can't see the cursor on the screen";
        const erase = option.label.startsWith('Type something') ? 0 : [...option.label].length;
        return [{ keys: [...moveKeys(steps), ...Array<string>(erase).fill('backspace')] }, { text: words }, ...(p.submit ? [] : [{ keys: ['enter'] }])];
    }
    return steps === null ? [{ text: option.number }] : [{ keys: [...moveKeys(steps), 'enter'] }];
}
