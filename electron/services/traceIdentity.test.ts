/**
 * Traces exist to be counted, so the fields they are counted by have to mean
 * one thing. Both cases below are real rows reported on 0.0.964.
 */

import { describe, expect, it } from 'vitest';
import { normalizeTraceProviderId, normalizeTurnEndReason } from './traceIdentity';

describe('normalizeTraceProviderId', () => {
    it('repairs the reported grok id', () => {
        // 136 rows said this; 9 rows said the right thing. Same provider.
        expect(normalizeTraceProviderId('plugin-plugin:xai-grok-auth:xai-grok.chat')).toBe('plugin:xai-grok-auth:xai-grok');
    });

    it('leaves an already-correct id alone', () => {
        // The 1192 codex rows must not move.
        expect(normalizeTraceProviderId('plugin:openai-codex-auth:openai-codex')).toBe('plugin:openai-codex-auth:openai-codex');
        expect(normalizeTraceProviderId('anthropic')).toBe('anthropic');
    });

    it('strips the SDK model-kind suffixes', () => {
        expect(normalizeTraceProviderId('openai.responses')).toBe('openai');
        expect(normalizeTraceProviderId('anthropic.messages')).toBe('anthropic');
    });

    it('unwraps however many prefixes accumulated', () => {
        expect(normalizeTraceProviderId('plugin-plugin-plugin:x:y.chat')).toBe('plugin:x:y');
    });

    it('does not eat a provider whose name merely contains the word', () => {
        expect(normalizeTraceProviderId('plugin:my-plugin-hub:model')).toBe('plugin:my-plugin-hub:model');
    });

    it('returns null rather than an empty string', () => {
        expect(normalizeTraceProviderId('')).toBeNull();
        expect(normalizeTraceProviderId(null)).toBeNull();
        expect(normalizeTraceProviderId('   ')).toBeNull();
    });
});

describe('normalizeTurnEndReason', () => {
    it('collapses the reported split', () => {
        // openai/codex said tool-calls, z.ai/grok said tool_calls, same event.
        expect(normalizeTurnEndReason('tool_calls')).toBe('tool-calls');
        expect(normalizeTurnEndReason('tool-calls')).toBe('tool-calls');
    });

    it('folds the other spellings of the same outcomes', () => {
        expect(normalizeTurnEndReason('function_call')).toBe('tool-calls');
        expect(normalizeTurnEndReason('max_tokens')).toBe('length');
        expect(normalizeTurnEndReason('STOPPED')).toBe('stop');
        expect(normalizeTurnEndReason('content_filtered')).toBe('content-filter');
    });

    it('keeps the reasons that already agree', () => {
        for (const r of ['stop', 'length', 'error', 'aborted', 'unrecorded']) {
            expect(normalizeTurnEndReason(r), r).toBe(r);
        }
    });

    it('passes through an unknown reason instead of inventing one', () => {
        // Losing a reason nobody anticipated would be worse than an odd value.
        expect(normalizeTurnEndReason('provider_specific_thing')).toBe('provider-specific-thing');
    });

    it('returns null for nothing', () => {
        expect(normalizeTurnEndReason('')).toBeNull();
        expect(normalizeTurnEndReason(undefined)).toBeNull();
    });
});
