import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';

import { streamText } from 'ai';
import type { ModelMessage, UIMessage } from 'ai';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import {
    ACTIVE_WORK_FIELDS,
    activeWorkBlockOf,
    ensureActiveWork,
    extractHardFacts,
    parseActiveWork,
    persistedActiveWorkPrompt,
    readActiveWorkFile,
    resumeHint,
    threadStateDir,
    type ActiveWorkSources,
} from './active-work';
import { MAX_HARD_FACTS_CHARS, MAX_HARD_FACTS_LINES } from './compaction-checkpoint';
import { buildEffectiveMessages } from './compaction-view';
import { compactContext, compactModelMessages, fallbackCompaction } from './context-compactor';

vi.mock('ai', async importOriginal => {
    const actual = await importOriginal<typeof import('ai')>();
    return { ...actual, streamText: vi.fn() };
});

const streamTextMock = vi.mocked(streamText);
const mockSummary = (text: string) =>
    ({ text: Promise.resolve(text), finishReason: Promise.resolve('stop'), consumeStream: async () => {} }) as unknown as ReturnType<typeof streamText>;

const LABELS = ACTIVE_WORK_FIELDS.map(([, label]) => `- **${label}:**`);

/** The hard facts of the incident thread, which must come through every compaction character for character. */
const FACTS = {
    branch: 'active-work',
    worktree: '~/dev/wt/alma-active-work',
    pane: 'w2:p6K',
    build: '202611261442',
    run: '19876543210',
    version: '0.4.1277',
    commit: '8cbf7f224',
};

let home: string;
let realHome: string | undefined;

beforeEach(() => {
    realHome = process.env.HOME;
    home = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-active-work-'));
    process.env.HOME = home;
    streamTextMock.mockReset();
});

afterEach(() => {
    process.env.HOME = realHome;
    fs.rmSync(home, { recursive: true, force: true });
});

function user(id: string, text: string): UIMessage {
    return { id, role: 'user', parts: [{ type: 'text', text }] };
}

function assistant(id: string, text: string): UIMessage {
    return { id, role: 'assistant', parts: [{ type: 'text', text }] };
}

/** A long thread: the task and its hard facts early, then a wall of unrelated chatter. */
function noisyThread(noiseTurns: number, tag = ''): UIMessage[] {
    const messages: UIMessage[] = [
        user(`u-task${tag}`, `修「上下文压缩后丢掉主要任务」这个 bug，要求彻底修。改完推 main，三端发版。`),
        assistant(
            `a-task${tag}`,
            `On it. Worktree: git worktree add ${FACTS.worktree} -b ${FACTS.branch} origin/main. ` +
                `Pane ${FACTS.pane} owns the metadata fix. Last TF build ${FACTS.build}; CI https://github.com/yetone/alma/actions/runs/${FACTS.run}; ` +
                `released version ${FACTS.version}; pushed ${FACTS.commit} to main.`
        ),
    ];
    for (let i = 0; i < noiseTurns; i++) {
        messages.push(user(`u-noise${tag}-${i}`, `Unrelated question ${i}: what is the weather like on planet ${i}? ${'lorem ipsum '.repeat(40)}`));
        messages.push(assistant(`a-noise${tag}-${i}`, `Planet ${i} is windy. ${'dolor sit amet '.repeat(40)}`));
    }
    messages.push(user(`u-last${tag}`, '继续'));
    messages.push(assistant(`a-last${tag}`, 'Continuing.'));
    return messages;
}

function expectAllFields(summary: string) {
    expect(summary.startsWith('## Active work\n')).toBe(true);
    const block = parseActiveWork(summary);
    expect(block).not.toBeNull();
    for (const [key] of ACTIVE_WORK_FIELDS) expect(block!.fields[key], key).toBeTruthy();
    for (const label of LABELS) expect(summary).toContain(label);
}

/** Every hard fact, character for character, in the Active work block (as a hard fact, or where the summarizer put it). */
function expectFactsVerbatim(summary: string) {
    const block = activeWorkBlockOf(summary);
    for (const value of Object.values(FACTS)) expect(block, value).toContain(value);
}

describe('parseActiveWork / ensureActiveWork', () => {
    const src = (over: Partial<ActiveWorkSources> = {}): ActiveWorkSources => ({ previous: null, persisted: null, formatted: '', todos: [], ...over });

    it('moves a complete block to the top unchanged and keeps the rest of the summary', () => {
        const summary = [
            '## Conversation Summary',
            '### 1. Primary Request and Intent',
            'Fix it.',
            '',
            '## Active work',
            '- **Original request:** "fix compaction"',
            '- **Done:** None',
            '- **In progress:** writing tests',
            '- **Not done (priority order):**',
            '  1. Go port',
            '  2. release',
            '- **Promised, not yet delivered:** report the changed prompt lines',
            '- **Waiting on:** None',
            '- **First next action:** `pnpm exec vitest run electron/active-work.test.ts`',
            '- **Hard facts (verbatim):**',
            '  - branch `active-work`',
        ].join('\n');
        const out = ensureActiveWork(summary, src());
        expect(out.startsWith('## Active work\n- **Original request:** "fix compaction"')).toBe(true);
        expect(out).toContain('- **Not done (priority order):**\n  1. Go port\n  2. release');
        expect(out.endsWith('## Conversation Summary\n### 1. Primary Request and Intent\nFix it.')).toBe(true);
        expect(ensureActiveWork(out, src())).toBe(out);
    });

    it('fills every field the summarizer left out, from the persisted file first, then the previous summary', () => {
        const previous = ensureActiveWork('## Active work\n- **Original request:** old ask\n- **Waiting on:** CI run 19876543210', src());
        const persisted = '## Active work\n- **Original request:** persisted ask\n- **Promised, not yet delivered:** a postmortem';
        const out = ensureActiveWork('## Conversation Summary\nstuff', src({ previous, persisted }));
        expectAllFields(out);
        const fields = parseActiveWork(out)!.fields;
        expect(fields.request).toBe('persisted ask');
        expect(fields.promises).toBe('a postmortem');
        expect(fields.waiting).toBe('CI run 19876543210');
    });

    it('takes the request from the latest real user message when nothing else has it', () => {
        const formatted =
            'USER:\n[Message sent-at: x]\nfirst ask\n\n---\n\nUSER:\nsecond ask\n\n---\n\nUSER:\n<system-reminder>\nnot the user\n</system-reminder>';
        const out = ensureActiveWork('no block', src({ formatted }));
        expect(parseActiveWork(out)!.fields.request).toContain('> second ask');
    });

    it('carries every open todo into Not done and finished ones into Done, and points the next action at the current one', () => {
        const todos = [
            { content: 'Port to Go', status: 'in_progress' },
            { content: 'Release three platforms', status: 'pending' },
            { content: 'Write the TS module', status: 'completed' },
        ];
        const out = ensureActiveWork('## Active work\n- **Not done (priority order):** 1. Port to Go', src({ todos }));
        const fields = parseActiveWork(out)!.fields;
        expect(fields.notDone).toBe('1. Port to Go\n- [todo: pending] Release three platforms');
        expect(fields.done).toBe('- [todo: completed] Write the TS module');
        expect(fields.next).toBe('Continue the open todo: Port to Go');
        expect(ensureActiveWork(out, src({ todos }))).toBe(out);
    });

    it('extracts hard facts verbatim and appends only the ones the summary lost', () => {
        const formatted = noisyThread(2)
            .map(m => `${m.role.toUpperCase()}:\n${(m.parts[0] as { text: string }).text}`)
            .join('\n\n---\n\n');
        const facts = extractHardFacts(formatted).map(f => f.value);
        for (const value of Object.values(FACTS)) expect(facts).toContain(value);
        // The summarizer wrote no Hard facts: the transcript's are appended.
        const out = ensureActiveWork(`## Active work\n- **Done:** pushed branch \`${FACTS.branch}\``, src({ formatted }));
        expectFactsVerbatim(out);
        // The branch the summary already names is not repeated.
        expect(parseActiveWork(out)!.fields.facts).not.toContain(`branch ${FACTS.branch}`);
        expect(ensureActiveWork(out, src({ formatted }))).toBe(out);
    });

    it('does not carry an old wording of a fact line the summarizer rewrote (the field must not grow every round)', () => {
        const line1 = '消息时间：2026-11-29T15:00:30.165Z（= 2026-11-29 23:00:30 Sun Asia/Shanghai, UTC+08:00）';
        const line2 = `${line1}；2026-11-29T15:00:45.457Z（"好，做第 2 步。"）`;
        const line3 = `${line2}；2026-11-29T15:01:12.977Z（咖啡）`;
        const block = (lines: string[]) =>
            `## Active work\n- **Original request:** six steps\n- **Hard facts (verbatim):**\n${lines.map(l => `  - ${l}`).join('\n')}`;
        const kept = ['`分支 aw-e2e-branch`', '约束：`每一步只做一步，做完就停`', '只在用户要求时推进'];
        let previous = ensureActiveWork(block([...kept, line1]), src({}));
        for (const next of [line2, line3]) {
            // The summarizer rewrote the time line and dropped the other three.
            previous = ensureActiveWork(block([next]), src({ previous }));
            const facts = parseActiveWork(previous)!.fields.facts!;
            expect(facts.split('\n').filter(l => l.includes('消息时间'))).toEqual([`- ${next}`]);
            for (const l of kept) expect(facts).toContain(`- ${l}`);
            expect(ensureActiveWork(previous, src({ previous }))).toBe(previous);
        }
        // A rewrite that loses an identifier keeps the old line, as written.
        const lossy = ensureActiveWork(block(['消息时间：2026-11-29T15:00:30.165Z']), src({ previous }));
        expect(parseActiveWork(lossy)!.fields.facts).toContain(`- ${line3}`);
    });

    it("leaves the transcript facts to the gap pass when the summarizer wrote Hard facts, but keeps the previous block's", () => {
        const formatted = noisyThread(2)
            .map(m => `${m.role.toUpperCase()}:\n${(m.parts[0] as { text: string }).text}`)
            .join('\n\n---\n\n');
        const previous = '## Active work\n- **Hard facts (verbatim):**\n  - Port `23017` is the e2e port\n  - `w9:p1Z`';
        const out = ensureActiveWork('## Active work\n- **Hard facts (verbatim):**\n  - e2e port: `23017`', src({ formatted, previous }));
        const facts = parseActiveWork(out)!.fields.facts!;
        for (const value of Object.values(FACTS)) expect(facts).not.toContain(value);
        // A reworded line with the same value is not added again; a lost one comes back as written.
        expect(facts.match(/23017/g)).toHaveLength(1);
        expect(facts).toContain('- `w9:p1Z`');
        expect(facts).not.toContain('``');
        expect(ensureActiveWork(out, src({ formatted, previous }))).toBe(out);
    });

    it('drops retired/finished facts and bounds Hard facts while pinning open-work handles', () => {
        const previous = [
            '## Active work',
            '- **Hard facts (verbatim):**',
            '  - Pinned worktree: `~/dev/wt/alma-keep-me` (port `23099`)',
            '  - Shipped branch: `feat/already-done` (merged)',
            '  - Retired build: `202611200100`',
            ...Array.from({ length: 20 }, (_, i) => `  - Old item ${i}: \`old-id-${String(i).padStart(2, '0')}\``),
        ].join('\n');
        const summary = [
            '## Active work',
            '- **Original request:** finish the pinned worktree',
            '- **Done:** retired `202611200100` after shipping',
            '- **In progress:** verifying `~/dev/wt/alma-keep-me`',
            '- **Hard facts (verbatim):**',
            '  - Pinned worktree: `~/dev/wt/alma-keep-me` (port `23099`)',
            ...Array.from({ length: 28 }, (_, i) => `  - New item ${i}: \`new-id-${String(i).padStart(2, '0')}\``),
        ].join('\n');
        const out = ensureActiveWork(summary, src({ previous }));
        const facts = parseActiveWork(out)!.fields.facts!;
        const lines = facts.split('\n').filter(Boolean);
        expect(lines.length).toBeLessThanOrEqual(MAX_HARD_FACTS_LINES);
        expect(facts.length).toBeLessThanOrEqual(MAX_HARD_FACTS_CHARS);
        expect(facts).toContain('~/dev/wt/alma-keep-me');
        expect(facts).toContain('23099');
        expect(facts).not.toContain('feat/already-done');
        expect(facts).not.toContain('202611200100');
        expect(ensureActiveWork(out, src({ previous }))).toBe(out);
    });

    it('renders the resume hint as an internal reminder carrying the block', () => {
        const block = activeWorkBlockOf(ensureActiveWork('## Active work\n- **First next action:** run the Go tests', src()));
        const hint = resumeHint(block, 'latest ask');
        expect(hint.startsWith('<system-reminder>\n')).toBe(true);
        expect(hint.endsWith('</system-reminder>')).toBe(true);
        expect(hint).toContain('继续未完成项，不要重新开始');
        expect(hint).toContain('- **First next action:** run the Go tests');
        expect(hint).toContain('Latest user message:\nlatest ask');
    });

    it('builds the summarizer input from the persisted block and the todo list', () => {
        expect(persistedActiveWorkPrompt(null, [])).toBe('');
        const prompt = persistedActiveWorkPrompt('<!-- x -->\n## Active work\n- **Original request:** ask', [{ content: 'Go port', status: 'pending' }]);
        expect(prompt).toMatch(/^<persisted-active-work>\n/);
        expect(prompt).toContain('- **Original request:** ask');
        expect(prompt).toContain('- [todo: pending] Go port');
    });
});

describe('compaction keeps the Active work', () => {
    const THREAD = 'thread-active-work';

    it('a long noisy thread compacted with a summarizer that forgets the task still comes out with every field and every hard fact', async () => {
        // The summarizer writes the old 9-section layout without the task state — the incident.
        streamTextMock.mockImplementation(() => mockSummary('## Conversation Summary\n\n### 1. Primary Request and Intent\nThe user asked about planets.'));
        const result = await compactContext(noisyThread(60), '', {
            targetTokenLimit: 4_000,
            keepRecentMessages: 1,
            model: {} as never,
            archiveThreadId: THREAD,
        });
        expect(result.success).toBe(true);
        expectAllFields(result.summary);
        expectFactsVerbatim(result.summary);
        expect(result.summary).toContain('## Conversation Summary\n\n### 1. Primary Request and Intent\nThe user asked about planets.');
        // Saved for the next compaction, a crash or a restart.
        const saved = readActiveWorkFile(THREAD)!;
        expect(saved).toContain('## Active work');
        expectFactsVerbatim(activeWorkBlockOf(saved));
        // This turn's own generation gets the resume hint as an extra part.
        const carrier = result.compactedMessages[0];
        expect(carrier.parts).toHaveLength(2);
        expect((carrier.parts[1] as { text: string }).text).toContain('继续未完成项，不要重新开始');
    });

    it('does not regress over a second and a third compaction', async () => {
        const todos = [
            { content: 'Port ensureActiveWork to Go', status: 'in_progress' },
            { content: 'Release desktop, iOS and Android', status: 'pending' },
        ];
        fs.mkdirSync(threadStateDir(THREAD), { recursive: true });
        fs.writeFileSync(path.join(threadStateDir(THREAD), 'todos.json'), JSON.stringify(todos));

        // 1st: a good summary with a full block; 2nd and 3rd: the summarizer forgets it.
        streamTextMock
            .mockImplementationOnce(() =>
                mockSummary(
                    [
                        '## Active work',
                        '- **Original request:** 「彻底修」压缩后丢任务',
                        '- **Done:** TS module, commit 1234abc',
                        '- **In progress:** Go port',
                        '- **Not done (priority order):**',
                        '  1. Port ensureActiveWork to Go',
                        '  2. Release desktop, iOS and Android',
                        '- **Promised, not yet delivered:** tell the user which prompt lines changed',
                        `- **Waiting on:** pane ${FACTS.pane}`,
                        '- **First next action:** `go test ./internal/compaction/`',
                        '- **Hard facts (verbatim):**',
                        '  - user constraint: 只动「任务/待办」那一段',
                        '',
                        '## Conversation Summary',
                        'round 1',
                    ].join('\n')
                )
            )
            .mockImplementation(() => mockSummary('## Conversation Summary\n\nround N'));

        let history: UIMessage[] = noisyThread(30, '-r1');
        const summaries: string[] = [];
        for (let round = 1; round <= 3; round++) {
            const result = await compactContext(history, '', { targetTokenLimit: 4_000, keepRecentMessages: 1, model: {} as never, archiveThreadId: THREAD });
            expect(result.success, `round ${round}`).toBe(true);
            expectAllFields(result.summary);
            expectFactsVerbatim(result.summary);
            const fields = parseActiveWork(result.summary)!.fields;
            expect(fields.request).toBe('「彻底修」压缩后丢任务');
            expect(fields.promises).toBe('tell the user which prompt lines changed');
            expect(fields.notDone).toContain('Port ensureActiveWork to Go');
            expect(fields.notDone).toContain('Release desktop, iOS and Android');
            expect(fields.facts).toContain('user constraint: 只动「任务/待办」那一段');
            summaries.push(result.summary);
            // The next round compacts the replayed summary plus more noise.
            history = [
                user(`carrier-${round}`, `<context_from_earlier_conversation>\n${result.summary}\n</context_from_earlier_conversation>`),
                ...noisyThread(30, `-r${round + 1}`).slice(2),
            ];
        }
        // The block does not grow round over round (the facts are not appended again).
        const blocks = summaries.map(s => activeWorkBlockOf(s).length);
        expect(blocks[2]).toBe(blocks[1]);
    });

    it('a failed summarizer mid-turn still carries the Active work into the continuation reminder', async () => {
        fs.mkdirSync(threadStateDir(THREAD), { recursive: true });
        fs.writeFileSync(
            path.join(threadStateDir(THREAD), 'active-work.md'),
            '<!-- saved -->\n## Active work\n- **Original request:** ship the fix\n- **First next action:** `pnpm verify:release --version 0.4.1278`\n'
        );
        streamTextMock.mockImplementation(() => {
            throw new Error('summarizer down');
        });
        const big = 'x'.repeat(20_000);
        const messages: ModelMessage[] = [
            { role: 'user', content: 'ship the fix' },
            { role: 'assistant', content: big },
            { role: 'user', content: 'and more' },
            { role: 'assistant', content: big },
            { role: 'user', content: '继续' },
            { role: 'assistant', content: 'ok' },
        ];
        const result = await compactModelMessages(messages, '', {
            targetTokenLimit: 8_000,
            keepRecentMessages: 1,
            model: {} as never,
            archiveThreadId: THREAD,
        });
        expect(result).not.toBeNull();
        expect(result!.summary.startsWith('## Active work\n')).toBe(true);
        const continuation = result!.messages[1].content as string;
        expect(continuation).toContain('继续未完成项，不要重新开始');
        expect(continuation).toContain('- **First next action:** `pnpm verify:release --version 0.4.1278`');
        expect(continuation).toContain('Latest user message:\n继续');
    });

    it('a truncation (no summarizer) keeps the saved Active work as its summary', () => {
        fs.mkdirSync(threadStateDir(THREAD), { recursive: true });
        fs.writeFileSync(path.join(threadStateDir(THREAD), 'active-work.md'), '## Active work\n- **Original request:** keep going\n');
        const result = fallbackCompaction(noisyThread(3), '', 1, THREAD);
        expect(result.summary.startsWith('## Active work\n- **Original request:** keep going')).toBe(true);
    });
});

describe('the first generation after a compaction', () => {
    function rows(extra: Array<{ id: string; message: UIMessage; metadata?: Record<string, unknown> }>) {
        const summary = ensureActiveWork('## Active work\n- **First next action:** run the Go tests', {
            previous: null,
            persisted: null,
            formatted: '',
            todos: [],
        });
        return [
            { id: 'r-u0', message: user('u0', 'old'), metadata: { isCompacted: true } },
            {
                id: 'r-ind',
                message: assistant('ind', '🗜️ Context Compacted'),
                metadata: { isCompactionIndicator: true, compactionSummary: summary, compactedMessageIds: ['r-u0'] },
            },
            ...extra,
        ];
    }
    const hintOf = (messages: UIMessage[]) =>
        messages[0].parts.map(p => (p as { text?: string }).text ?? '').find(t => t.includes('继续未完成项，不要重新开始')) ?? null;

    it('reads the resume hint (a model-only part of the summary, never a stored row)', () => {
        const out = buildEffectiveMessages(rows([{ id: 'r-u1', message: user('u1', '继续'), metadata: undefined }]));
        const hint = hintOf(out);
        expect(hint).toContain('- **First next action:** run the Go tests');
        // The first part is still the bare summary block the next compaction merges.
        expect((out[0].parts[0] as { text: string }).text).toMatch(/^<context_from_earlier_conversation>\n## Active work/);
    });

    it('does not read it again once the assistant has answered after the compaction', () => {
        const out = buildEffectiveMessages(
            rows([
                { id: 'r-u1', message: user('u1', '继续'), metadata: undefined },
                { id: 'r-a1', message: assistant('a1', 'Running the Go tests now.'), metadata: undefined },
                { id: 'r-u2', message: user('u2', 'thanks'), metadata: undefined },
            ])
        );
        expect(hintOf(out)).toBeNull();
    });

    it('does not read it for a mid-turn compaction, whose own turn already went on with it', () => {
        const out = rows([{ id: 'r-u1', message: user('u1', 'next'), metadata: undefined }]);
        (out[1].metadata as Record<string, unknown>).liveTurnMessageId = 'a-live';
        expect(hintOf(buildEffectiveMessages(out))).toBeNull();
    });
});

describe('todo lists survive a restart', () => {
    it('writes todos.json on every TodoWrite and reads it back in a fresh process', async () => {
        const first = await import('./tools/todoState');
        first.writeTodos(
            [
                { content: 'Port to Go', status: 'in_progress' },
                { content: 'Release', status: 'pending' },
            ],
            'thread-restart'
        );
        const file = path.join(threadStateDir('thread-restart'), 'todos.json');
        expect(JSON.parse(fs.readFileSync(file, 'utf8'))).toHaveLength(2);

        vi.resetModules();
        const fresh = await import('./tools/todoState');
        expect(fresh.getTodosForThread('thread-restart').map(t => [t.content, t.status])).toEqual([
            ['Port to Go', 'in_progress'],
            ['Release', 'pending'],
        ]);
        fresh.clearTodosForThread('thread-restart');
        expect(JSON.parse(fs.readFileSync(file, 'utf8'))).toEqual([]);
    });
});
