import { describe, expect, it } from 'vitest';
import {
    allocateTokenLabel,
    dematerializeDraft,
    extractInlineReferences,
    extractReferenceUris,
    formatFileUri,
    formatInlineReference,
    formatMessageUri,
    formatModelUri,
    formatReferenceUri,
    materializeDraft,
    parsePickerQuery,
    kindForPrefix,
    REFERENCE_KIND_META,
    type ReferenceKind,
    parseReferenceUri,
    sanitizeReferenceLabel,
    segmentDraft,
    splitFileId,
    splitMessageId,
    splitModelId,
    formatArtifactUri,
    formatToolUri,
    formatMcpToolUri,
    stripInlineReferences,
    tokensInDraft,
} from './core';

describe('reference URIs', () => {
    it('round-trips simple kinds', () => {
        for (const kind of ['skill', 'agent', 'host', 'project', 'prompt', 'mcp', 'memory', 'mission', 'snippet', 'thread'] as const) {
            const uri = formatReferenceUri(kind, 'abc-123');
            const parsed = parseReferenceUri(uri);
            expect(parsed).not.toBeNull();
            expect(parsed!.kind).toBe(kind);
            expect(parsed!.id).toBe('abc-123');
            expect(parsed!.uri).toBe(uri);
        }
    });

    it('encodes unsafe characters in segments and decodes them back', () => {
        const uri = formatReferenceUri('skill', 'core 核查 规则 (v2)');
        expect(uri).not.toContain(' ');
        expect(uri).not.toContain('(');
        expect(parseReferenceUri(uri)!.id).toBe('core 核查 规则 (v2)');
    });

    it('addresses messages by slot under the shared thread namespace', () => {
        const uri = formatMessageUri('thread-1', 'thread-1--user-42');
        expect(uri).toBe('alma://thread/thread-1/message/thread-1--user-42');
        const parsed = parseReferenceUri(uri)!;
        expect(parsed.kind).toBe('message');
        expect(splitMessageId(parsed.id)).toEqual({ threadId: 'thread-1', slotId: 'thread-1--user-42' });
        // alias form normalises to the canonical one
        expect(parseReferenceUri('alma://message/thread-1/thread-1--user-42')!.uri).toBe(uri);
    });

    it('keeps legacy deep-link namespaces out of the reference grammar', () => {
        expect(parseReferenceUri('alma://thread/new')).toBeNull();
        expect(parseReferenceUri('alma://compose?text=hi')).toBeNull();
        expect(parseReferenceUri('alma://settings/skills')).toBeNull();
        expect(parseReferenceUri('https://example.com')).toBeNull();
        expect(parseReferenceUri('alma://bogus/1')).toBeNull();
    });

    it('keeps file paths as segments', () => {
        const uri = formatFileUri('ws1', 'src/lib/a b.ts');
        expect(uri).toBe('alma://file/ws1/src/lib/a%20b.ts');
        const parsed = parseReferenceUri(uri)!;
        expect(parsed.kind).toBe('file');
        expect(splitFileId(parsed.id)).toEqual({ workspaceId: 'ws1', path: 'src/lib/a b.ts' });
        expect(splitFileId(parseReferenceUri(formatFileUri('ws1', ''))!.id)).toEqual({ workspaceId: 'ws1', path: '' });
    });

    it('handles model ids containing slashes and colons', () => {
        const uri = formatModelUri('openrouter', 'anthropic/claude-opus-5:beta');
        const parsed = parseReferenceUri(uri)!;
        expect(parsed.kind).toBe('model');
        expect(splitModelId(parsed.id)).toEqual({ providerId: 'openrouter', modelId: 'anthropic/claude-opus-5:beta' });
    });

    it('ignores query and fragment tails', () => {
        expect(parseReferenceUri('alma://skill/browser#L1')!.id).toBe('browser');
        expect(parseReferenceUri('alma://skill/browser?x=1')!.id).toBe('browser');
    });
});

describe('new object kinds', () => {
    it('parses artifact URIs (thread/message/artifact)', () => {
        const uri = formatArtifactUri('t1', 't1--asst-9', 'art-abc');
        const parsed = parseReferenceUri(uri)!;
        expect(parsed.kind).toBe('artifact');
        expect(parsed.segments).toEqual(['t1', 't1--asst-9', 'art-abc']);
    });

    it('parses tool-call URIs (thread/toolCallId)', () => {
        const uri = formatToolUri('t1', 'call_123');
        const parsed = parseReferenceUri(uri)!;
        expect(parsed.kind).toBe('tool');
        expect(parsed.segments).toEqual(['t1', 'call_123']);
    });

    it('parses mcp server and mcp tool URIs', () => {
        expect(parseReferenceUri('alma://mcp/srv1')!.segments).toEqual(['srv1']);
        const toolUri = formatMcpToolUri('srv1', 'create_issue');
        const parsed = parseReferenceUri(toolUri)!;
        expect(parsed.kind).toBe('mcp');
        expect(parsed.segments).toEqual(['srv1', 'create_issue']);
    });

    it('parses single-segment kinds (task/provider/cron)', () => {
        for (const kind of ['task', 'provider', 'cron'] as const) {
            const uri = formatReferenceUri(kind, 'id-1');
            expect(parseReferenceUri(uri)!.kind).toBe(kind);
        }
    });

    it('rejects incomplete artifact/tool URIs', () => {
        expect(parseReferenceUri('alma://artifact/t1/m1')).toBeNull();
        expect(parseReferenceUri('alma://tool/t1')).toBeNull();
    });
});

describe('inline tokens', () => {
    const text = 'Let @[Researcher](alma://agent/researcher) read @[1955 专著](alma://file/ws1/docs/1955.pdf) on @[Debian VPS](alma://host/h1).';

    it('extracts tokens in order with offsets', () => {
        const refs = extractInlineReferences(text);
        expect(refs.map(r => r.label)).toEqual(['Researcher', '1955 专著', 'Debian VPS']);
        expect(refs.map(r => r.ref.kind)).toEqual(['agent', 'file', 'host']);
        expect(text.slice(refs[0].start, refs[0].end)).toBe('@[Researcher](alma://agent/researcher)');
    });

    it('dedupes uris', () => {
        const uris = extractReferenceUris('@[a](alma://skill/x) and again @[A](alma://skill/x)');
        expect(uris).toEqual(['alma://skill/x']);
    });

    it('ignores emails, bare @ and malformed tokens', () => {
        expect(extractInlineReferences('mail me@example.com @[bad](https://x) @[no uri] @[](alma://skill/x)')).toEqual([]);
    });

    it('strips back to @label', () => {
        expect(stripInlineReferences(text)).toBe('Let @Researcher read @1955 专著 on @Debian VPS.');
    });

    it('sanitises labels', () => {
        expect(sanitizeReferenceLabel(' a [b] (c)\n d ')).toBe('a b c d');
        expect(sanitizeReferenceLabel('')).toBe('untitled');
        expect(sanitizeReferenceLabel('x'.repeat(200)).length).toBeLessThanOrEqual(80);
        expect(formatInlineReference('a]b', 'alma://skill/x')).toBe('@[a b](alma://skill/x)');
    });
});

describe('composer drafts', () => {
    const tokens = [
        { label: 'Alma', uri: 'alma://project/p1', kind: 'project' as const },
        { label: 'Alma Project', uri: 'alma://project/p2', kind: 'project' as const },
        { label: 'Debian-VPS', uri: 'alma://host/h1', kind: 'host' as const },
    ];

    it('segments with longest-label precedence and CJK adjacency', () => {
        const segs = segmentDraft('在@Debian-VPS上跑@Alma Project和@Alma', tokens);
        expect(segs.map(s => (s.type === 'token' ? `T:${s.token.uri}` : `X:${s.text}`))).toEqual([
            'X:在',
            'T:alma://host/h1',
            'X:上跑',
            'T:alma://project/p2',
            'X:和',
            'T:alma://project/p1',
        ]);
    });

    it('materialises and leaves unknown @ alone', () => {
        expect(materializeDraft('ping @someone on @Debian-VPS', tokens)).toBe('ping @someone on @[Debian-VPS](alma://host/h1)');
    });

    it('recognises already materialised tokens inside a draft', () => {
        const segs = segmentDraft('x @[Debian-VPS](alma://host/h1) y', tokens);
        expect(segs.filter(s => s.type === 'token')).toHaveLength(1);
        expect(materializeDraft('x @[Debian-VPS](alma://host/h1) y', tokens)).toBe('x @[Debian-VPS](alma://host/h1) y');
    });

    it('reports only tokens present', () => {
        expect(tokensInDraft('only @Alma here', tokens).map(t => t.uri)).toEqual(['alma://project/p1']);
    });

    it('allocates unique labels', () => {
        expect(allocateTokenLabel('Alma', 'alma://project/p1', tokens)).toBe('Alma');
        expect(allocateTokenLabel('Alma', 'alma://project/p9', tokens)).toBe('Alma 2');
        expect(allocateTokenLabel('Fresh', 'alma://project/p9', tokens)).toBe('Fresh');
    });

    it('dematerialises a persisted draft', () => {
        const { text, tokens: t } = dematerializeDraft('run @[Build](alma://skill/build) and @[Build](alma://skill/build2)');
        expect(text).toBe('run @Build and @Build 2');
        expect(t.map(x => x.label)).toEqual(['Build', 'Build 2']);
    });
});

describe('picker query', () => {
    it('parses kind prefixes', () => {
        expect(parsePickerQuery('skill:brow')).toEqual({ kind: 'skill', query: 'brow' });
        expect(parsePickerQuery('vps:deb')).toEqual({ kind: 'host', query: 'deb' });
        expect(parsePickerQuery('subagent:Explore')).toEqual({ kind: 'agent', query: 'Explore' });
        expect(parsePickerQuery('sub:dev')).toEqual({ kind: 'agent', query: 'dev' });
        expect(parsePickerQuery('子代理：coder')).toEqual({ kind: 'agent', query: 'coder' });
        expect(parsePickerQuery('子agent:plan')).toEqual({ kind: 'agent', query: 'plan' });
        expect(parsePickerQuery('サブエージェント:Explore')).toEqual({ kind: 'agent', query: 'Explore' });
        expect(parsePickerQuery('субагент:Explore')).toEqual({ kind: 'agent', query: 'Explore' });
        expect(parsePickerQuery('task:run1')).toEqual({ kind: 'task', query: 'run1' });
        expect(parsePickerQuery('nope:x')).toEqual({ kind: null, query: 'nope:x' });
        expect(parsePickerQuery('plain')).toEqual({ kind: null, query: 'plain' });
    });

    it('accepts localized kind aliases and the full-width colon', () => {
        expect(parsePickerQuery('片段:x')).toEqual({ kind: 'snippet', query: 'x' });
        expect(parsePickerQuery('主机：deb')).toEqual({ kind: 'host', query: 'deb' });
        expect(parsePickerQuery('会话:')).toEqual({ kind: 'thread', query: '' });
        expect(parsePickerQuery('文件:src')).toEqual({ kind: 'file', query: 'src' });
        expect(parsePickerQuery('消息:hi')).toEqual({ kind: 'message', query: 'hi' });
        expect(parsePickerQuery('项目:alma')).toEqual({ kind: 'project', query: 'alma' });
        expect(parsePickerQuery('工具:ls')).toEqual({ kind: 'tool', query: 'ls' });
        expect(parsePickerQuery('工具调用:ls')).toEqual({ kind: 'tool', query: 'ls' });
        expect(parsePickerQuery('MCP 服务:gh')).toEqual({ kind: 'mcp', query: 'gh' });
        expect(parsePickerQuery('スニペット:x')).toEqual({ kind: 'snippet', query: 'x' });
        expect(parsePickerQuery('SKILL:brow')).toEqual({ kind: 'skill', query: 'brow' });
        expect(parsePickerQuery('看看这个:x')).toEqual({ kind: null, query: '看看这个:x' });
        expect(parsePickerQuery(':x')).toEqual({ kind: null, query: ':x' });
    });

    it('lists every kind with the first alias in English so autocompletion stays ASCII', () => {
        for (const kind of Object.keys(REFERENCE_KIND_META) as ReferenceKind[]) {
            const [first] = REFERENCE_KIND_META[kind].prefixes;
            expect(first, kind).toMatch(/^[a-z]+$/);
            expect(kindForPrefix(first)).toBe(kind);
        }
    });
});
