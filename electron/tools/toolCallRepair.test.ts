import { describe, expect, it } from 'vitest';
import { streamText, tool, zodSchema } from 'ai';
import { MockLanguageModelV3 } from 'ai/test';
import { z } from 'zod';

import { healToolInput, resolveToolName, getToolInputJsonSchema, repairToolCall } from './toolCallRepair';
import { grepTool } from './grep';
import { globTool } from './glob';
import { readTool } from './read';
import { webFetchTool } from './webFetch';

const schemaOf = (tool: unknown) => getToolInputJsonSchema(tool);

describe('healToolInput', () => {
    it('coerces stringified numbers for Grep head_limit/offset', () => {
        const { input, changed } = healToolInput(schemaOf(grepTool), { pattern: 'foo', head_limit: '50', offset: '10' }, 'Grep');
        expect(changed).toBe(true);
        expect(input).toMatchObject({ pattern: 'foo', head_limit: 50, offset: 10 });
    });

    it('renames Glob glob_pattern/target_directory and coerces limit', () => {
        const { input, changed } = healToolInput(schemaOf(globTool), { glob_pattern: '**/*.ts', target_directory: 'src', limit: '5' }, 'Glob');
        expect(changed).toBe(true);
        expect(input).toMatchObject({ pattern: '**/*.ts', path: 'src', limit: 5 });
        expect(input).not.toHaveProperty('glob_pattern');
        expect(input).not.toHaveProperty('target_directory');
    });

    it('renames Read path -> file_path and coerces offset/limit', () => {
        const { input, changed } = healToolInput(schemaOf(readTool), { path: '/tmp/a.ts', offset: '5', limit: '100' }, 'Read');
        expect(changed).toBe(true);
        expect(input).toMatchObject({ file_path: '/tmp/a.ts', offset: 5, limit: 100 });
        expect(input).not.toHaveProperty('path');
    });

    it('fills missing required WebFetch prompt with a safe fallback', () => {
        const { input, changed, notes } = healToolInput(schemaOf(webFetchTool), { url: 'https://example.com' }, 'WebFetch');
        expect(changed).toBe(true);
        expect(typeof input.prompt).toBe('string');
        expect((input.prompt as string).length).toBeGreaterThan(0);
        expect(notes.some(n => n.includes('prompt'))).toBe(true);
    });

    it('does not rename keys that are already valid schema properties', () => {
        // Grep has a real `path` param — it must NOT be aliased to file_path.
        const { input, changed } = healToolInput(schemaOf(grepTool), { pattern: 'foo', path: 'src' }, 'Grep');
        expect(changed).toBe(false);
        expect(input).toMatchObject({ pattern: 'foo', path: 'src' });
    });

    it('does not overwrite an existing value when renaming', () => {
        const { input } = healToolInput(schemaOf(readTool), { file_path: '/real.ts', path: '/wrong.ts' }, 'Read');
        expect(input.file_path).toBe('/real.ts');
    });

    it('matches camelCase key variants against snake_case schema properties', () => {
        const { input, changed } = healToolInput(schemaOf(readTool), { filePath: '/tmp/a.ts' }, 'Read');
        expect(changed).toBe(true);
        expect(input).toMatchObject({ file_path: '/tmp/a.ts' });
    });

    it('accepts stringified JSON input (streamText repair path)', () => {
        const { input, changed } = healToolInput(schemaOf(readTool), '{"path": "/tmp/a.ts", "limit": "20"}', 'Read');
        expect(changed).toBe(true);
        expect(input).toMatchObject({ file_path: '/tmp/a.ts', limit: 20 });
    });

    it('coerces string booleans and fixes enum casing', () => {
        const schema = getToolInputJsonSchema({
            inputSchema: zodSchema(
                z.object({
                    flag: z.boolean().optional(),
                    mode: z.enum(['content', 'count']).optional(),
                })
            ),
        });
        const { input, changed } = healToolInput(schema, { flag: 'true', mode: 'Content' });
        expect(changed).toBe(true);
        expect(input).toMatchObject({ flag: true, mode: 'content' });
    });

    it('leaves non-numeric strings alone for numeric params', () => {
        const { input, changed } = healToolInput(schemaOf(grepTool), { pattern: 'foo', head_limit: 'lots' }, 'Grep');
        expect(changed).toBe(false);
        expect(input.head_limit).toBe('lots');
    });

    it('recovers empty string input as an empty object', () => {
        const { input, changed } = healToolInput(schemaOf(grepTool), '', 'Grep');
        expect(changed).toBe(true);
        expect(input).toEqual({});
    });

    it('returns unchanged input when there is nothing to heal', () => {
        const { changed } = healToolInput(schemaOf(readTool), { file_path: '/tmp/a.ts', offset: 1 }, 'Read');
        expect(changed).toBe(false);
    });
});

describe('resolveToolName', () => {
    const available = ['Read', 'Write', 'Grep', 'Glob', 'WebFetch', 'Bash'];

    it('resolves case/separator variants', () => {
        expect(resolveToolName('grep', available)).toBe('Grep');
        expect(resolveToolName('web_fetch', available)).toBe('WebFetch');
        expect(resolveToolName('webfetch', available)).toBe('WebFetch');
    });

    it('resolves namespaced names Gemini sometimes sends', () => {
        expect(resolveToolName('default_api:Read', available)).toBe('Read');
        expect(resolveToolName('functions.web_fetch', available)).toBe('WebFetch');
        expect(resolveToolName('default_api:Nope', available)).toBeNull();
    });

    it('resolves curated aliases', () => {
        expect(resolveToolName('read_file', available)).toBe('Read');
        expect(resolveToolName('fetch', available)).toBe('WebFetch');
        expect(resolveToolName('shell', available)).toBe('Bash');
    });

    it('returns null for unknown names', () => {
        expect(resolveToolName('LaunchMissiles', available)).toBeNull();
    });
});

describe('repairToolCall', () => {
    const tools = { Read: readTool, Grep: grepTool } as never;
    const inputSchema = async ({ toolName }: { toolName: string }) => {
        const tool = (tools as Record<string, unknown>)[toolName];
        return schemaOf(tool) as never;
    };
    const invalidInputError = { name: 'AI_InvalidToolInputError' } as never;

    it('repairs wrong param names and string numbers', async () => {
        const repaired = await repairToolCall({
            instructions: undefined,
            system: undefined,
            messages: [],
            toolCall: {
                type: 'tool-call',
                toolCallId: 'call_1',
                toolName: 'Read',
                input: JSON.stringify({ path: '/tmp/a.ts', offset: '5' }),
            },
            tools,
            inputSchema,
            error: invalidInputError,
        });
        expect(repaired).not.toBeNull();
        expect(JSON.parse(repaired!.input)).toMatchObject({ file_path: '/tmp/a.ts', offset: 5 });
    });

    it('returns null when nothing is repairable', async () => {
        const repaired = await repairToolCall({
            instructions: undefined,
            system: undefined,
            messages: [],
            toolCall: {
                type: 'tool-call',
                toolCallId: 'call_2',
                toolName: 'Grep',
                input: JSON.stringify({ head_limit: 'lots' }),
            },
            tools,
            inputSchema,
            error: invalidInputError,
        });
        expect(repaired).toBeNull();
    });

    it('heals a malformed tool call end-to-end through streamText', async () => {
        const received: unknown[] = [];
        const fakeRead = tool({
            description: 'fake read',
            inputSchema: zodSchema(
                z.object({
                    file_path: z.string(),
                    limit: z.number().int().optional(),
                })
            ),
            execute: async input => {
                received.push(input);
                return 'ok';
            },
        });

        const model = new MockLanguageModelV3({
            doStream: async () => ({
                stream: new ReadableStream({
                    start(controller) {
                        controller.enqueue({ type: 'stream-start', warnings: [] });
                        controller.enqueue({
                            type: 'tool-call',
                            toolCallId: 'call_e2e',
                            toolName: 'Read',
                            // wrong key name + stringified number, as composer-2.5-fast emits
                            input: JSON.stringify({ path: '/tmp/a.ts', limit: '20' }),
                        });
                        controller.enqueue({
                            type: 'finish',
                            finishReason: { unified: 'tool-calls', raw: 'tool-calls' },
                            usage: {
                                inputTokens: { total: 1, noCache: 1, cacheRead: undefined, cacheWrite: undefined },
                                outputTokens: { total: 1, text: 1, reasoning: undefined },
                            },
                        });
                        controller.close();
                    },
                }),
            }),
        });

        const result = streamText({
            model,
            prompt: 'read the file',
            tools: { Read: fakeRead },
            repairToolCall,
        });
        await result.consumeStream();

        expect(received).toEqual([{ file_path: '/tmp/a.ts', limit: 20 }]);
    });
});
