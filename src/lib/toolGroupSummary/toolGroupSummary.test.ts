import { describe, expect, it } from 'vitest';

import enLocale from '@/locales/en.json';
import zhLocale from '@/locales/zh.json';

import { computeToolGroupSummary, renderToolGroupSummary, summarizeToolGroup, toolGroupSegmentKey } from './index';
import type { NormalizedToolCall, TranslateFn } from './types';

// Minimal i18next-style translate fn backed by the real locale JSON. This also
// asserts every key the engine emits actually exists in the locale files.
function makeT(locale: Record<string, unknown>): TranslateFn {
    return (key, params) => {
        const value = key
            .split('.')
            .reduce<unknown>((acc, part) => (acc && typeof acc === 'object' ? (acc as Record<string, unknown>)[part] : undefined), locale);
        if (typeof value !== 'string') throw new Error(`missing i18n key: ${key}`);
        return value.replace(/\{\{\s*(\w+)\s*\}\}/g, (_, name) => String(params?.[name] ?? ''));
    };
}

const t = makeT(enLocale as Record<string, unknown>);
const tZh = makeT(zhLocale as Record<string, unknown>);

const read = (file: string, state = 'output-available'): NormalizedToolCall => ({ name: 'Read', input: { file_path: file }, state });
const bash = (command: string, state = 'output-available'): NormalizedToolCall => ({ name: 'Bash', input: { command }, state });
const ls = (path: string, state = 'output-available'): NormalizedToolCall => ({ name: 'LS', input: { path }, state });

describe('computeToolGroupSummary', () => {
    it('summarizes a single read with its object', () => {
        expect(summarizeToolGroup([read('/repo/MEMORY.md')], t)).toBe('Read MEMORY.md');
    });

    it('compresses paths to basename', () => {
        const s = computeToolGroupSummary([read('/a/b/c/notes.md')]);
        expect(s.decision).toMatchObject({ kind: 'single', object: 'notes.md' });
    });

    it('collapses same-group reads into a topical group phrase', () => {
        expect(summarizeToolGroup([read('/repo/MEMORY.md'), read('/repo/README.md')], t)).toBe('Review MEMORY.md');
    });

    it('renders a multi-stage phrase across two buckets (read + command)', () => {
        const s = computeToolGroupSummary([read('/repo/MEMORY.md'), ls('/repo'), bash('npm run typecheck')]);
        expect(s.decision.kind).toBe('multiStage');
        expect(renderToolGroupSummary(s, t)).toBe('read files & run checks: MEMORY.md');
    });

    it('reproduces the WorkBuddy zh screenshot string', () => {
        const s = computeToolGroupSummary([read('/repo/MEMORY.md'), ls('/repo'), bash('npm run typecheck')]);
        expect(renderToolGroupSummary(s, tZh)).toBe('查看文件、运行校验：MEMORY.md');
    });

    it('detects a waiting (approval) atom', () => {
        const s = computeToolGroupSummary([read('/repo/a.md'), bash('rm -rf x', 'approval-requested')]);
        expect(s.status).toBe('waiting');
        expect(s.decision.kind).toBe('waiting');
    });

    it('adds a running prefix while streaming', () => {
        const s = computeToolGroupSummary([read('/repo/MEMORY.md', 'input-available')], { isStreaming: true });
        expect(s.status).toBe('running');
        expect(renderToolGroupSummary(s, t)).toBe('Working on Read MEMORY.md');
    });

    it('falls back on empty groups', () => {
        const s = computeToolGroupSummary([]);
        expect(s.isFallback).toBe(true);
        expect(renderToolGroupSummary(s, t)).toBe('Continue working');
    });

    it('derives a topic from adjacent text when tools lack objects', () => {
        const s = computeToolGroupSummary([bash('ls'), bash('pwd')], { adjacentText: '接下来我来分析登录模块的问题' });
        // two command atoms → single bucket → group.command with topic from text
        expect(s.decision.kind).toBe('group');
    });

    it('maps unknown/mcp tools without throwing', () => {
        const s = computeToolGroupSummary([{ name: 'mcp__github__search', input: { query: 'x' }, state: 'output-available' }]);
        expect(renderToolGroupSummary(s, t)).toBeTruthy();
    });
});

describe('toolGroupSegmentKey', () => {
    it('is stable and order-sensitive', () => {
        expect(toolGroupSegmentKey(['a', 'b', 'c'])).toBe(toolGroupSegmentKey(['a', 'b', 'c']));
        expect(toolGroupSegmentKey(['a', 'b'])).not.toBe(toolGroupSegmentKey(['b', 'a']));
    });
});
