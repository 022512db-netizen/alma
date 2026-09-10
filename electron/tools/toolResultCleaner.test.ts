import { beforeEach, describe, expect, it } from 'vitest';

import {
    cleanToolResult,
    clearToolResultSafetyModeOverrides,
    extractToolResultSafetyDirective,
    getToolResultSafetyMode,
    parseToolResultSafetyMode,
    setToolResultSafetyModeOverride,
} from './toolResultCleaner';

describe('cleanToolResult', () => {
    beforeEach(() => {
        clearToolResultSafetyModeOverrides();
    });

    it('classifies tool result safety modes explicitly', () => {
        expect(getToolResultSafetyMode('Read')).toBe('exact');
        expect(getToolResultSafetyMode('ToolSearch')).toBe('exact');
        expect(getToolResultSafetyMode('Recall')).toBe('exact');
        expect(getToolResultSafetyMode('Skill')).toBe('exact');
        expect(getToolResultSafetyMode('Bash')).toBe('compact');
        expect(getToolResultSafetyMode('WebSearch')).toBe('compact');
        expect(getToolResultSafetyMode('github__search_code')).toBe('compact');
        expect(getToolResultSafetyMode('BrowserScreenshot')).toBe('passthrough');
        expect(getToolResultSafetyMode('plugin--demo--run')).toBe('exact');
    });

    it('parses description directives and allows runtime overrides', () => {
        expect(parseToolResultSafetyMode('compact')).toBe('compact');
        expect(parseToolResultSafetyMode('invalid')).toBeUndefined();

        const directive = extractToolResultSafetyDirective('Search code\n\n[alma-output-safety: exact]');
        expect(directive.mode).toBe('exact');
        expect(directive.text).toBe('Search code');

        setToolResultSafetyModeOverride('plugin--demo--run', 'compact');
        expect(getToolResultSafetyMode('plugin--demo--run')).toBe('compact');

        clearToolResultSafetyModeOverrides();
        expect(getToolResultSafetyMode('plugin--demo--run')).toBe('exact');
    });

    it('compacts bash stdout and stderr while preserving execution metadata', () => {
        const result = cleanToolResult('Bash', {
            stdout: `\u001b[31m${'line\n'.repeat(220)}`,
            stderr: 'error\n'.repeat(180),
            exitCode: 1,
            timedOut: false,
        }) as {
            stdout: string;
            stderr: string;
            exitCode: number;
            timedOut: boolean;
        };

        expect(result.exitCode).toBe(1);
        expect(result.timedOut).toBe(false);
        expect(result.stdout).not.toContain('\u001b[31m');
        expect(result.stdout).toContain('alma compacted');
        expect(result.stderr).toContain('BashOutput filter');
        expect(result.stdout.length).toBeLessThan(1_700);
        expect(result.stderr.length).toBeLessThan(1_700);
    });

    it('leaves Read output untouched so edit workflows keep exact source text', () => {
        const input = {
            content: Array.from({ length: 600 }, (_, index) => `const line${index} = ${index};`).join('\n'),
        };

        const result = cleanToolResult('Read', input);

        expect(result).toEqual(input);
    });

    it('reduces large web search payloads without dropping result structure', () => {
        const input = {
            query: 'alma rtk',
            results: Array.from({ length: 6 }, (_, index) => ({
                title: `Result ${index}`,
                url: `https://example.com/${index}`,
                snippet: 'snippet '.repeat(80),
                summary: 'summary '.repeat(80),
                markdown: `# Title ${index}\n` + 'body '.repeat(500),
            })),
        };

        const cleaned = cleanToolResult('WebSearch', input) as typeof input;

        expect(cleaned.query).toBe(input.query);
        expect(cleaned.results).toHaveLength(input.results.length);
        expect(cleaned.results[0].title).toBe(input.results[0].title);
        expect(cleaned.results[0].url).toBe(input.results[0].url);
        expect(cleaned.results[0].markdown?.length).toBeLessThan(700);
        expect(cleaned.results[0].markdown).toContain('alma compacted');
        expect(JSON.stringify(cleaned).length).toBeLessThan(JSON.stringify(input).length);
    });

    it('preserves binary screenshot payloads', () => {
        const input = {
            success: true,
            image_base64: 'a'.repeat(10_000),
            width: 1200,
            height: 800,
        };

        const cleaned = cleanToolResult('BrowserScreenshot', input);

        expect(cleaned).toEqual(input);
    });

    it("leaves a `file` content block's tagged base64 untouched", () => {
        // The current AI SDK part shape nests the payload one level down. It was
        // missing from the binary-block guard, so a long payload was walked and
        // compacted like ordinary text -- and a rewritten base64 wedges the
        // thread on every later turn (P0 0c1678ef).
        const payload = 'a'.repeat(200_000);
        const input = {
            content: [
                { type: 'text', text: 'here you go' },
                { type: 'file', mediaType: 'image/png', data: { type: 'data', data: payload } },
            ],
        };

        const cleaned = cleanToolResult('some__mcp_tool', input) as typeof input;

        expect(cleaned.content[1]).toEqual(input.content[1]);
    });

    it('still protects payloads stored in the deprecated flat shapes', () => {
        // Old rows keep the old shape and are replayed on every later turn.
        const payload = 'b'.repeat(200_000);
        const input = {
            content: [
                { type: 'image-data', mediaType: 'image/png', data: payload },
                { type: 'file-data', mediaType: 'audio/wav', data: payload },
            ],
        };

        const cleaned = cleanToolResult('some__mcp_tool', input) as typeof input;

        expect(cleaned).toEqual(input);
    });

    it('applies default compaction to long MCP string results', () => {
        const cleaned = cleanToolResult('github__search_code', 'result '.repeat(600)) as string;

        expect(typeof cleaned).toBe('string');
        expect(cleaned.length).toBeLessThan(1_200);
        expect(cleaned).toContain('alma compacted');
    });

    it('caps a runaway run_script stdout instead of sending megabytes to the model', () => {
        // User report: a 2.6M-char single-line stdout reached the model verbatim
        // (~800k context tokens in one turn) because run_script defaulted to
        // 'exact'. It must now truncate with a spill marker, generously but hard.
        const huge = 'x'.repeat(2_600_000);
        const cleaned = cleanToolResult('run_script', { success: true, stdout: huge, exitCode: 0 }) as { stdout: string };

        expect(cleaned.stdout.length).toBeLessThan(20_000);
        expect(cleaned.stdout).toContain('alma compacted');
    });

    it('keeps a normal run_script stdout intact', () => {
        const stdout = 'final answer: 42\n' + 'line\n'.repeat(50);
        const cleaned = cleanToolResult('run_script', { success: true, stdout, exitCode: 0 }) as { stdout: string };

        expect(cleaned.stdout).toContain('final answer: 42');
        expect(cleaned.stdout).not.toContain('alma compacted');
    });

    it('leaves exact structured tool outputs untouched', () => {
        const input = {
            query: 'search tools',
            found: 2,
            tools: [
                { id: 'Read', name: 'Read', type: 'builtin' },
                { id: 'Edit', name: 'Edit', type: 'builtin' },
            ],
            reasoning: 'Need exact tool ids for dynamic activation.',
        };

        const result = cleanToolResult('ToolSearch', input);

        expect(result).toEqual(input);
    });
});
