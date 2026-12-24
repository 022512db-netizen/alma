import { createHash } from 'node:crypto';

import type { ModelMessage } from 'ai';

import { dropHollowAssistantModelMessages } from './assistant-content';

/**
 * Anthropic binds a thinking block's signature to the request that produced it:
 * the system prompt plus every message before the block. Replay the block
 * under a different prefix and the WHOLE request is refused:
 *
 *     messages.5.content.0: Invalid signature in thinking block. The block is
 *     bound to a different conversation. ... The system prompt and the earlier
 *     messages both differ from when this block was created.
 *
 * @ai-sdk/anthropic replays every signed reasoning part in the history, so any
 * turn that rewrites the prefix — a compaction, a system prompt that changed
 * since (memories, skills, routines, QuickChat guidance), a history rewrite —
 * wedged the thread on every later turn and on every Retry (user report,
 * 2026-11-05: "works at first, later it only errors").
 *
 * The rule here: a thinking block whose prefix has changed is dropped, and so
 * is every block after it (their prefixes contained the changed region, and
 * the drop itself changes them too). Blocks with an intact prefix stay, so a
 * stable thread keeps its thinking and its prompt cache. We learn a block is
 * stale three ways:
 *  - the system prompt hash recorded when the block was produced differs;
 *  - a compaction rewrote the history around it (invalidate());
 *  - the provider refused it — the error names its coordinate, and the
 *    generation retries once with that block and its successors dropped.
 *
 * Dropping the thinking of the final assistant message of an ongoing tool loop
 * is not allowed while thinking is on ("a final assistant message must start
 * with a thinking block"), so that case also reports `disableThinking`, and the
 * caller turns thinking off for the rest of that generation.
 */

/** Sentinel error message for the retry loop (see isRetryableError). */
export const THINKING_BINDING_REJECTED = 'THINKING_BINDING_REJECTED';

export function isThinkingBindingRejection(text: string): boolean {
    return /invalid signature in thinking block|bound to a different conversation|block_binding/i.test(text);
}

/** `messages.N.content.M` from the provider's message, in Anthropic's own message numbering. */
export function parseRejectedBlockCoordinate(text: string): { messageIndex: number; contentIndex: number } | null {
    const match = /messages\.(\d+)\.content\.(\d+)/.exec(text);
    return match ? { messageIndex: Number(match[1]), contentIndex: Number(match[2]) } : null;
}

/** ThinkingBindingLedger.entries: isStale's inputs for a set of signatures. */
export interface ThinkingLedgerEntries {
    invalid: string[];
    recorded: Record<string, string>;
}

/**
 * Whether the provider ties a thinking block to the prefix it was made under,
 * as Claude does. Kimi's coding plan speaks the same protocol without that
 * rule; dropping the thinking there turned thinking off after a compaction,
 * which K3.2 Flash refuses ("does not support disabled thinking mode").
 */
export function bindsThinking(providerType: string | undefined): boolean {
    return providerType !== 'kimi-coding-plan';
}

export function hashSystemPrompt(system: string): string {
    return createHash('sha256').update(system).digest('hex').slice(0, 16);
}

type AnyPart = { type?: unknown; providerOptions?: unknown; providerMetadata?: unknown };

/** The Anthropic signature (or redacted payload) a reasoning part replays as, if any. */
export function thinkingSignatureOf(part: unknown): string | undefined {
    if (!part || typeof part !== 'object' || (part as AnyPart).type !== 'reasoning') return undefined;
    for (const key of ['providerOptions', 'providerMetadata'] as const) {
        const anthropic = ((part as AnyPart)[key] as { anthropic?: { signature?: unknown; redactedData?: unknown } } | undefined)?.anthropic;
        if (typeof anthropic?.signature === 'string' && anthropic.signature) return anthropic.signature;
        if (typeof anthropic?.redactedData === 'string' && anthropic.redactedData) return anthropic.redactedData;
    }
    return undefined;
}

function signaturesIn(message: ModelMessage): string[] {
    if (message.role !== 'assistant' || !Array.isArray(message.content)) return [];
    return message.content.map(thinkingSignatureOf).filter((s): s is string => !!s);
}

/**
 * Index into `messages` of the first message of each Anthropic wire message.
 * Mirrors @ai-sdk/anthropic's groupIntoBlocks: consecutive assistant messages
 * merge, consecutive user + tool messages merge; system messages go upstream
 * as the system prompt and are not counted.
 */
export function anthropicMessageStarts(messages: ModelMessage[]): number[] {
    const starts: number[] = [];
    let current: 'user' | 'assistant' | undefined;
    messages.forEach((message, index) => {
        if (message.role === 'system') return;
        const block = message.role === 'assistant' ? 'assistant' : 'user';
        if (block !== current) {
            starts.push(index);
            current = block;
        }
    });
    return starts;
}

/**
 * Signatures the provider just refused: those at and after the coordinate it
 * named (or all of them when it named none, e.g. a gateway reworded the error).
 */
export function signaturesRejectedBy(messages: ModelMessage[], errorText: string): string[] {
    const coordinate = parseRejectedBlockCoordinate(errorText);
    const from = coordinate ? (anthropicMessageStarts(messages)[coordinate.messageIndex] ?? 0) : 0;
    return messages.slice(from).flatMap(signaturesIn);
}

/** Every signature carried by model messages. */
export function signaturesInModelMessages(messages: ModelMessage[]): string[] {
    return messages.flatMap(signaturesIn);
}

/** Every signature carried by UI messages (compaction output). */
export function signaturesInUIMessages(messages: ReadonlyArray<{ parts?: readonly unknown[] }>): string[] {
    return messages.flatMap(m => (m.parts ?? []).map(thinkingSignatureOf).filter((s): s is string => !!s));
}

const LEDGER_LIMIT = 20_000;

/** Process-wide memory of what each thinking block is bound to. */
export class ThinkingBindingLedger {
    private systemBySignature = new Map<string, string>();
    private invalid = new Set<string>();

    /** A block was just produced under this system prompt. */
    record(signature: string, systemHash: string): void {
        this.systemBySignature.delete(signature);
        this.systemBySignature.set(signature, systemHash);
        if (this.systemBySignature.size > LEDGER_LIMIT) {
            const oldest = this.systemBySignature.keys().next().value;
            if (oldest !== undefined) this.systemBySignature.delete(oldest);
        }
    }

    /** These blocks' prefix is known to have changed: never replay them again. */
    invalidate(signatures: Iterable<string>): void {
        for (const signature of signatures) {
            this.invalid.add(signature);
            if (this.invalid.size > LEDGER_LIMIT) {
                const oldest = this.invalid.values().next().value;
                if (oldest !== undefined) this.invalid.delete(oldest);
            }
        }
    }

    isStale(signature: string, systemHash: string): boolean {
        if (this.invalid.has(signature)) return true;
        const recorded = this.systemBySignature.get(signature);
        return recorded !== undefined && recorded !== systemHash;
    }

    /**
     * What isStale reads for these signatures, for a caller that hashes the
     * system prompt elsewhere (go-bridge(turnsystemtail), request build R5):
     * a signature is stale when it is `invalid`, or `recorded` under another hash.
     */
    entries(signatures: Iterable<string>): ThinkingLedgerEntries {
        const out: ThinkingLedgerEntries = { invalid: [], recorded: Object.create(null) as Record<string, string> };
        for (const signature of signatures) {
            if (this.invalid.has(signature)) out.invalid.push(signature);
            const recorded = this.systemBySignature.get(signature);
            if (recorded !== undefined) out.recorded[signature] = recorded;
        }
        return out;
    }
}

export interface DropUnboundThinkingResult {
    messages: ModelMessage[];
    /** Signed thinking blocks removed. */
    dropped: number;
    /** The open tool loop lost its thinking: the request must go with thinking off. */
    disableThinking: boolean;
}

/**
 * Drop the first stale thinking block and every thinking block after it.
 * Returns the same array instance when nothing is stale.
 */
export function dropUnboundThinking(messages: ModelMessage[], isStale: (signature: string) => boolean): DropUnboundThinkingResult {
    const firstStale = messages.findIndex(message => signaturesIn(message).some(isStale));
    if (firstStale === -1) return { messages, dropped: 0, disableThinking: false };

    // The assistant message that opens the trailing tool loop, if the request ends in one.
    let openLoopAssistant = -1;
    if (messages[messages.length - 1]?.role === 'tool') {
        for (let i = messages.length - 1; i >= 0; i--) {
            if (messages[i].role === 'assistant') {
                openLoopAssistant = i;
                break;
            }
        }
    }

    let dropped = 0;
    let disableThinking = false;
    const next = messages.map((message, index) => {
        if (index < firstStale || message.role !== 'assistant' || !Array.isArray(message.content)) return message;
        const content = message.content.filter(part => !thinkingSignatureOf(part));
        const removed = message.content.length - content.length;
        if (!removed) return message;
        dropped += removed;
        if (index === openLoopAssistant) disableThinking = true;
        return { ...message, content } as ModelMessage;
    });
    return { messages: dropHollowAssistantModelMessages(next), dropped, disableThinking };
}

/** Provider options that turn Anthropic thinking off for a step. Other providers ignore the key. */
export const THINKING_DISABLED_PROVIDER_OPTIONS: { anthropic: { thinking: { type: 'disabled' } } } = { anthropic: { thinking: { type: 'disabled' } } };

export const thinkingBindingLedger = new ThinkingBindingLedger();

/**
 * G4a: Go's turns bind their blocks in Go's ledger (server-go
 * turns/thinkledger.go). A turn streamed here merges Go's entries for its
 * history into this ledger before it checks them; a signature is produced by
 * one side only, so the merge never overrides a binding made here.
 */
let goLedger: { base: string; secret: string } | null = null;

export function useGoThinkingLedger(base: string, secret: string): void {
    goLedger = base && secret ? { base, secret } : null;
}

export async function pullGoThinkingLedger(signatures: string[]): Promise<void> {
    const server = goLedger;
    if (!server || signatures.length === 0) return;
    try {
        const res = await fetch(server.base + '/__alma_go/thinking-ledger', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': server.secret },
            body: JSON.stringify({ signatures }),
        });
        if (!res.ok) return;
        const body = (await res.json()) as Partial<ThinkingLedgerEntries> | null;
        if (Array.isArray(body?.invalid)) thinkingBindingLedger.invalidate(body.invalid.filter((s): s is string => typeof s === 'string'));
        if (body?.recorded && typeof body.recorded === 'object') {
            for (const [signature, hash] of Object.entries(body.recorded)) {
                if (typeof hash === 'string') thinkingBindingLedger.record(signature, hash);
            }
        }
    } catch {
        // Go's ledger unreachable: the turn checks what this side knows.
    }
}
