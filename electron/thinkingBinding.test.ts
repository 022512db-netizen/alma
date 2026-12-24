import { createAnthropic } from '@ai-sdk/anthropic';
import { generateText, type ModelMessage } from 'ai';
import { describe, expect, it } from 'vitest';

type WireBody = { messages: { content: { type: string; signature?: string }[] }[]; thinking?: unknown };
const sentSignatures = (body: WireBody) =>
    body.messages
        .flatMap(m => m.content)
        .filter(c => c.type === 'thinking')
        .map(c => c.signature);

import {
    THINKING_DISABLED_PROVIDER_OPTIONS,
    ThinkingBindingLedger,
    anthropicMessageStarts,
    bindsThinking,
    dropUnboundThinking,
    hashSystemPrompt,
    isThinkingBindingRejection,
    signaturesInModelMessages,
    signaturesRejectedBy,
} from './thinkingBinding';

const PROVIDER_ERROR =
    'messages.5.content.0: Invalid signature in thinking block. The block is bound to a different conversation. ' +
    'Remove the block, or set \'thinking.block_binding.prefix_mismatch_behavior\' to "drop_block".';

const thinking = (sig: string) => ({ type: 'reasoning' as const, text: `thought ${sig}`, providerOptions: { anthropic: { signature: sig } } });
const user = (text: string): ModelMessage => ({ role: 'user', content: [{ type: 'text', text }] });
const say = (sig: string, text: string): ModelMessage => ({ role: 'assistant', content: [thinking(sig), { type: 'text', text }] });
const call = (sig: string, id: string): ModelMessage => ({
    role: 'assistant',
    content: [thinking(sig), { type: 'tool-call', toolCallId: id, toolName: 'Bash', input: { command: 'ls' } }],
});
const result = (id: string): ModelMessage => ({
    role: 'tool',
    content: [{ type: 'tool-result', toolCallId: id, toolName: 'Bash', output: { type: 'text', value: 'ok' } }],
});

/** Two finished turns, then a third mid tool loop. */
function history(): ModelMessage[] {
    return [
        user('one'), // wire 0
        say('s1', 'answer one'), // wire 1
        user('two'), // wire 2
        call('s2', 't1'), // wire 3
        result('t1'), // wire 4
        say('s3', 'answer two'), // wire 5
        user('three'), // wire 6
        call('s4', 't2'), // wire 7
        result('t2'), // wire 8
    ];
}

const SYSTEM = hashSystemPrompt('You are Alma.');

function ledgerWithAll(system = SYSTEM): ThinkingBindingLedger {
    const ledger = new ThinkingBindingLedger();
    for (const sig of ['s1', 's2', 's3', 's4']) ledger.record(sig, system);
    return ledger;
}

describe('thinking block binding', () => {
    // Kimi keeps its thinking: K3.2 Flash refuses a request with thinking off (Discord: cheer).
    it('is a rule of Claude, not of the Kimi coding plan', () => {
        expect(bindsThinking('anthropic')).toBe(true);
        expect(bindsThinking('claude-subscription')).toBe(true);
        expect(bindsThinking('custom')).toBe(true);
        expect(bindsThinking('kimi-coding-plan')).toBe(false);
    });

    it('recognises the provider refusal', () => {
        expect(isThinkingBindingRejection(PROVIDER_ERROR)).toBe(true);
        expect(isThinkingBindingRejection('messages.5.content.0: Expected thinking or redacted_thinking')).toBe(false);
    });

    it('keeps thinking whose prefix is intact — tool-use continuity and cache are untouched', () => {
        const ledger = ledgerWithAll();
        const messages = history();
        const out = dropUnboundThinking(messages, sig => ledger.isStale(sig, SYSTEM));
        expect(out.messages).toBe(messages);
        expect(out.dropped).toBe(0);
        expect(out.disableThinking).toBe(false);
    });

    it('keeps blocks it knows nothing about (after a restart the provider is the judge)', () => {
        const ledger = new ThinkingBindingLedger();
        const messages = history();
        expect(dropUnboundThinking(messages, sig => ledger.isStale(sig, SYSTEM)).messages).toBe(messages);
    });

    it('maps the provider coordinate to the refused block and everything after it', () => {
        const messages = history();
        expect(anthropicMessageStarts(messages)).toEqual([0, 1, 2, 3, 4, 5, 6, 7, 8]);
        expect(signaturesRejectedBy(messages, PROVIDER_ERROR)).toEqual(['s3', 's4']);
        // Merged wire messages: a tool result followed by a user interjection is ONE user message.
        const merged = [...history().slice(0, 5), user('btw'), say('s3', 'answer two')];
        expect(anthropicMessageStarts(merged)).toEqual([0, 1, 2, 3, 4, 6]);
        expect(signaturesRejectedBy(merged, PROVIDER_ERROR)).toEqual(['s3']);
        // No coordinate (a gateway reworded it): everything is suspect.
        expect(signaturesRejectedBy(messages, 'Invalid signature in thinking block')).toEqual(['s1', 's2', 's3', 's4']);
    });

    it('a refused block is dropped with its successors; earlier ones stay, and the request no longer carries it', () => {
        const ledger = ledgerWithAll();
        const messages = history();
        ledger.invalidate(signaturesRejectedBy(messages, PROVIDER_ERROR));
        const out = dropUnboundThinking(messages, sig => ledger.isStale(sig, SYSTEM));
        expect(signaturesInModelMessages(out.messages)).toEqual(['s1', 's2']);
        expect(out.dropped).toBe(2);
        // s4 opened the live tool loop: thinking must go off for this request.
        expect(out.disableThinking).toBe(true);
        // Content other than thinking is untouched.
        expect(out.messages[5].content).toEqual([{ type: 'text', text: 'answer two' }]);
        expect(out.messages[7].content).toEqual([{ type: 'tool-call', toolCallId: 't2', toolName: 'Bash', input: { command: 'ls' } }]);
    });

    it('a changed system prompt drops every block bound to the old one', () => {
        const ledger = ledgerWithAll(hashSystemPrompt('You are Alma. Memories: v1'));
        const now = hashSystemPrompt('You are Alma. Memories: v2');
        const messages = [...history().slice(0, 7)]; // a fresh user turn, no open loop
        const out = dropUnboundThinking(messages, sig => ledger.isStale(sig, now));
        expect(signaturesInModelMessages(out.messages)).toEqual([]);
        expect(out.disableThinking).toBe(false);
    });

    it('a stale block in the past drops the later blocks too, even ones recorded under the current prompt', () => {
        const ledger = ledgerWithAll();
        ledger.invalidate(['s2']);
        const out = dropUnboundThinking(history(), sig => ledger.isStale(sig, SYSTEM));
        expect(signaturesInModelMessages(out.messages)).toEqual(['s1']);
    });

    it('after compaction the kept history replays no stale thinking', () => {
        const ledger = ledgerWithAll();
        const compacted: ModelMessage[] = [user('<summary of turns one and two>'), ...history().slice(5, 7)];
        ledger.invalidate(signaturesInModelMessages(compacted));
        const next = [...compacted, say('s5', 'answer three')];
        ledger.record('s5', SYSTEM);
        const out = dropUnboundThinking([...next, user('four')], sig => ledger.isStale(sig, SYSTEM));
        expect(signaturesInModelMessages(out.messages)).toEqual([]);
    });

    it('drops an assistant message left with nothing but its thinking', () => {
        const ledger = new ThinkingBindingLedger();
        ledger.invalidate(['only']);
        const messages: ModelMessage[] = [user('a'), { role: 'assistant', content: [thinking('only')] }, user('b')];
        const out = dropUnboundThinking(messages, sig => ledger.isStale(sig, SYSTEM));
        expect(out.messages.map(m => m.role)).toEqual(['user', 'user']);
    });

    it('on the wire: the refused blocks are gone and thinking is off for the open loop', async () => {
        const bodies: WireBody[] = [];
        const anthropic = createAnthropic({
            apiKey: 'test',
            fetch: async (_url, init) => {
                bodies.push(JSON.parse(String(init?.body)));
                return new Response(
                    JSON.stringify({
                        id: 'msg_1',
                        type: 'message',
                        role: 'assistant',
                        model: 'claude-opus-4-5',
                        content: [{ type: 'text', text: 'done' }],
                        stop_reason: 'end_turn',
                        stop_sequence: null,
                        usage: { input_tokens: 1, output_tokens: 1 },
                    }),
                    { status: 200, headers: { 'content-type': 'application/json' } }
                );
            },
        });
        const ledger = ledgerWithAll();
        const messages = history();
        ledger.invalidate(signaturesRejectedBy(messages, PROVIDER_ERROR));
        const before = { anthropic: { thinking: { type: 'enabled', budgetTokens: 4000 } } };

        const send = async (
            prepare: (m: ModelMessage[]) => { messages?: ModelMessage[]; providerOptions?: typeof THINKING_DISABLED_PROVIDER_OPTIONS } | undefined
        ) =>
            generateText({
                model: anthropic('claude-opus-4-5'),
                system: 'You are Alma.',
                messages,
                providerOptions: before,
                prepareStep: ({ messages: m }) => prepare(m),
            } as Parameters<typeof generateText>[0]);

        // Unfixed: every signed block goes upstream.
        await send(() => undefined);
        expect(sentSignatures(bodies[0])).toEqual(['s1', 's2', 's3', 's4']);

        // Fixed: what the prepareStep hook in server.ts does.
        await send(m => {
            const out = dropUnboundThinking(m, sig => ledger.isStale(sig, SYSTEM));
            return { messages: out.messages, ...(out.disableThinking ? { providerOptions: THINKING_DISABLED_PROVIDER_OPTIONS } : {}) };
        });
        const fixed = bodies[1];
        expect(sentSignatures(fixed)).toEqual(['s1', 's2']);
        expect(fixed.thinking).toEqual({ type: 'disabled' });
    });
});
