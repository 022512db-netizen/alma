import { describe, expect, it, vi } from 'vitest';

vi.mock('./tool-model', () => ({ getEffectiveToolModel: vi.fn() }));
vi.mock('./model-utils', () => ({ parseModelString: vi.fn() }));
vi.mock('./ai-model', () => ({ getAIModelByProviderId: vi.fn() }));
vi.mock('./skills/skillsManager', () => ({ skillsManager: { getAllSkills: () => [], getSkillByName: () => undefined } }));

import { buildConversationSummary, isToolCallPart } from './skill-extraction';

describe('isToolCallPart', () => {
    it("counts AI SDK 5 'tool-<name>' and 'dynamic-tool' parts and legacy 'tool-invocation'", () => {
        expect(isToolCallPart({ type: 'tool-Bash', toolCallId: 'c1', state: 'output-available' })).toBe(true);
        expect(isToolCallPart({ type: 'dynamic-tool', toolName: 'mcp_x', toolCallId: 'c2' })).toBe(true);
        expect(isToolCallPart({ type: 'tool-invocation', toolInvocation: { toolName: 'Read' } })).toBe(true);
    });

    it('ignores every other part', () => {
        for (const part of [{ type: 'text', text: 'x' }, { type: 'reasoning' }, { type: 'step-start' }, { type: 'file' }, { type: 3 }, null, undefined, 3, 'tool-x']) {
            expect(isToolCallPart(part)).toBe(false);
        }
    });
});

describe('buildConversationSummary', () => {
    it('names the tools of AI SDK 5 parts', () => {
        const summary = buildConversationSummary([
            { role: 'user', parts: [{ type: 'text', text: 'list files' }] },
            {
                role: 'assistant',
                parts: [
                    { type: 'tool-Bash', toolCallId: 'c1', state: 'output-available', input: {}, output: 'a' },
                    { type: 'dynamic-tool', toolName: 'mcp_fetch', toolCallId: 'c2', state: 'output-available', input: {}, output: 'b' },
                    { type: 'tool-invocation', toolInvocation: { toolName: 'Read' } },
                    { type: 'text', text: 'done' },
                ],
            },
        ] as any);
        expect(summary).toContain('**Tool:** Bash');
        expect(summary).toContain('**Tool:** mcp_fetch');
        expect(summary).toContain('**Tool:** Read');
        expect(summary).toContain('**Assistant:** done');
    });
});
