import { describe, expect, it, vi } from 'vitest';

// The end-resource cards pull unplugin-icons virtual modules that only exist
// under Vite; grouping doesn't touch them.
vi.mock('@/components/ChatMessageEndResources', () => ({
    EndResourceCards: () => null,
    deriveEndResourcesFromMessage: () => [],
    mergeEndResources: () => [],
}));
import { groupPartsForRendering } from './ChatMessageCard';

type Parts = Parameters<typeof groupPartsForRendering>[0];

// Discord (Hileb): a built-in browser screenshot "always stays shown at the
// bottom" and "follows the latest message down" while the agent keeps working.
// The screenshot image renders below the activity segment that holds its tool
// call, so a segment that kept absorbing later calls pushed the picture under
// every new row.
const tool = (name: string, id: string, output?: unknown) => ({
    type: `tool-${name}`,
    toolCallId: id,
    state: output === undefined ? 'input-available' : 'output-available',
    input: {},
    ...(output === undefined ? {} : { output }),
});

const screenshotOutput = {
    success: true,
    width: 1280,
    height: 800,
    url: 'https://example.com',
    title: 'Example',
    image_base64: '/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAAgGBgcGBQgHBwcJCQgKDBQNDAsLDBkSEw8UHRofHh0aHBwgJC4nICIsIxwcKDcpLDAxNDQ0Hyc5PTgyPC4zNDL',
};

const activityToolIds = (parts: Parts) =>
    groupPartsForRendering(parts).groups.map(g =>
        g.type === 'activity' ? g.items.map(item => (item.part as { toolCallId?: string }).toolCallId ?? item.part.type) : [g.type]
    );

describe('groupPartsForRendering — image tool results', () => {
    it('ends the activity segment at a screenshot so later tool calls do not push the image down', () => {
        const parts = [
            { type: 'step-start' },
            tool('BrowserOpen', 'open', { url: 'https://example.com', title: 'Example' }),
            { type: 'step-start' },
            tool('BrowserScreenshot', 'shot', screenshotOutput),
            { type: 'step-start' },
            tool('BrowserEval', 'eval-1', { result: '1' }),
            { type: 'step-start' },
            tool('BrowserEval', 'eval-2'),
        ] as unknown as Parts;

        expect(activityToolIds(parts)).toEqual([
            ['open', 'shot'],
            ['eval-1', 'eval-2'],
        ]);
    });

    it('also anchors a gallery-URL screenshot (renderer-slimmed output)', () => {
        const { image_base64: _b64, ...rest } = screenshotOutput;
        const parts = [
            tool('BrowserScreenshot', 'shot', { ...rest, image_url: 'http://localhost:23001/api/gallery/cache/inline-1.jpg' }),
            tool('BrowserEval', 'eval-1', { result: '1' }),
        ] as unknown as Parts;

        expect(activityToolIds(parts)).toEqual([['shot'], ['eval-1']]);
    });

    it('keeps a screenshot that is still running inside the live segment', () => {
        const parts = [tool('BrowserOpen', 'open', { url: 'x', title: '' }), tool('BrowserScreenshot', 'shot')] as unknown as Parts;
        expect(activityToolIds(parts)).toEqual([['open', 'shot']]);
    });

    it('still folds plain tool calls into one segment', () => {
        const parts = [tool('BrowserEval', 'a', { result: '1' }), { type: 'step-start' }, tool('BrowserEval', 'b', { result: '2' })] as unknown as Parts;
        expect(activityToolIds(parts)).toEqual([['a', 'b']]);
    });
});

// Discord (ferock): an ACP subagent's thinking and text (read from its Claude
// Code transcript, tagged with the Task) belong inside the Task card, not in
// the main reply.
describe('groupPartsForRendering — ACP subagent words', () => {
    it('nests text and reasoning tagged with a Task under that Task', () => {
        const parts = [
            tool('Task', 'task-1'),
            { type: 'reasoning', text: 'Check the backend first.', parentToolCallId: 'task-1' },
            { ...tool('Bash', 'bash-1', 'ok'), parentToolCallId: 'task-1' },
            { type: 'text', text: 'Deployed.', parentToolCallId: 'task-1' },
            { type: 'text', text: 'All done.' },
        ] as unknown as Parts;
        const { groups, acpChildrenByTask } = groupPartsForRendering(parts);
        expect(acpChildrenByTask.get('task-1')?.map(c => c.part.type)).toEqual(['reasoning', 'tool-Bash', 'text']);
        const flat = JSON.stringify(groups);
        expect(flat).not.toContain('Check the backend first.');
        expect(flat).not.toContain('Deployed.');
        expect(flat).toContain('All done.');
    });
});
