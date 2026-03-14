import { describe, test, expect, beforeEach } from 'vitest';
import {
    registerGenerativeUIComponent,
    unregisterGenerativeUIComponent,
    isGenerativeUITool,
    getGenerativeUIComponent,
    clearGenerativeUIRegistry,
    getRegistrySize,
    getAllGenerativeUIComponents,
} from '../registry';

// Dummy components
const WidgetRenderer = (() => null) as unknown as React.ComponentType<unknown>;
const PieChart = (() => null) as unknown as React.ComponentType<unknown>;
const BarChart = (() => null) as unknown as React.ComponentType<unknown>;

describe('Generative UI Integration', () => {
    beforeEach(() => {
        clearGenerativeUIRegistry();
    });

    describe('tool name matching in message rendering', () => {
        test('widgetRenderer tool call should be matched', () => {
            registerGenerativeUIComponent({ name: 'widgetRenderer', description: '', render: WidgetRenderer });

            // Simulate what ChatMessageCard does
            const rawToolName: string = 'widgetRenderer';
            expect(rawToolName !== 'Task').toBe(true);
            expect(rawToolName !== 'AttemptCompletion').toBe(true);
            expect(isGenerativeUITool(rawToolName)).toBe(true);
        });

        test('pieChart tool call should be matched', () => {
            registerGenerativeUIComponent({ name: 'pieChart', description: '', render: PieChart });

            expect(isGenerativeUITool('pieChart')).toBe(true);
        });

        test('barChart tool call should be matched', () => {
            registerGenerativeUIComponent({ name: 'barChart', description: '', render: BarChart });

            expect(isGenerativeUITool('barChart')).toBe(true);
        });

        test('regular tools should NOT be matched', () => {
            registerGenerativeUIComponent({ name: 'widgetRenderer', description: '', render: WidgetRenderer });
            registerGenerativeUIComponent({ name: 'pieChart', description: '', render: PieChart });
            registerGenerativeUIComponent({ name: 'barChart', description: '', render: BarChart });

            // These should fall through to normal ToolCallBlock rendering
            expect(isGenerativeUITool('Bash')).toBe(false);
            expect(isGenerativeUITool('Edit')).toBe(false);
            expect(isGenerativeUITool('Write')).toBe(false);
            expect(isGenerativeUITool('Read')).toBe(false);
            expect(isGenerativeUITool('Glob')).toBe(false);
            expect(isGenerativeUITool('Grep')).toBe(false);
            expect(isGenerativeUITool('Task')).toBe(false);
            expect(isGenerativeUITool('AttemptCompletion')).toBe(false);
            expect(isGenerativeUITool('WebSearch')).toBe(false);
        });
    });

    describe('dynamic registration/unregistration', () => {
        test('components can be registered at runtime', () => {
            expect(getRegistrySize()).toBe(0);

            registerGenerativeUIComponent({
                name: 'customWidget',
                description: 'A custom widget',
                render: WidgetRenderer,
            });

            expect(getRegistrySize()).toBe(1);
            expect(isGenerativeUITool('customWidget')).toBe(true);
        });

        test('components can be unregistered at runtime', () => {
            registerGenerativeUIComponent({
                name: 'tempWidget',
                description: 'Temporary',
                render: WidgetRenderer,
            });

            expect(isGenerativeUITool('tempWidget')).toBe(true);
            unregisterGenerativeUIComponent('tempWidget');
            expect(isGenerativeUITool('tempWidget')).toBe(false);
        });

        test('unregistering does not affect other components', () => {
            registerGenerativeUIComponent({ name: 'widgetA', description: '', render: WidgetRenderer });
            registerGenerativeUIComponent({ name: 'widgetB', description: '', render: PieChart });

            unregisterGenerativeUIComponent('widgetA');

            expect(isGenerativeUITool('widgetA')).toBe(false);
            expect(isGenerativeUITool('widgetB')).toBe(true);
            expect(getRegistrySize()).toBe(1);
        });
    });

    describe('component retrieval', () => {
        test('retrieves correct component by name', () => {
            registerGenerativeUIComponent({ name: 'widgetRenderer', description: 'Widget', render: WidgetRenderer });
            registerGenerativeUIComponent({ name: 'pieChart', description: 'Pie', render: PieChart });
            registerGenerativeUIComponent({ name: 'barChart', description: 'Bar', render: BarChart });

            const widget = getGenerativeUIComponent('widgetRenderer');
            expect(widget?.render).toBe(WidgetRenderer);

            const pie = getGenerativeUIComponent('pieChart');
            expect(pie?.render).toBe(PieChart);

            const bar = getGenerativeUIComponent('barChart');
            expect(bar?.render).toBe(BarChart);
        });

        test('getAllGenerativeUIComponents returns all components', () => {
            registerGenerativeUIComponent({ name: 'widgetRenderer', description: 'Widget', render: WidgetRenderer });
            registerGenerativeUIComponent({ name: 'pieChart', description: 'Pie', render: PieChart });

            const all = getAllGenerativeUIComponents();
            expect(all).toHaveLength(2);
            expect(all.map(c => c.name).sort()).toEqual(['pieChart', 'widgetRenderer']);
        });
    });

    describe('edge cases', () => {
        test('empty tool name is not a generative UI tool', () => {
            registerGenerativeUIComponent({ name: 'widget', description: '', render: WidgetRenderer });
            expect(isGenerativeUITool('')).toBe(false);
        });

        test('tool names with special characters work', () => {
            registerGenerativeUIComponent({ name: 'my-widget_v2', description: '', render: WidgetRenderer });
            expect(isGenerativeUITool('my-widget_v2')).toBe(true);
        });

        test('tool names are case-sensitive', () => {
            registerGenerativeUIComponent({ name: 'Widget', description: '', render: WidgetRenderer });
            expect(isGenerativeUITool('Widget')).toBe(true);
            expect(isGenerativeUITool('widget')).toBe(false);
            expect(isGenerativeUITool('WIDGET')).toBe(false);
        });

        test('registering same name twice updates the component', () => {
            registerGenerativeUIComponent({ name: 'widget', description: 'v1', render: WidgetRenderer });
            registerGenerativeUIComponent({ name: 'widget', description: 'v2', render: PieChart });

            expect(getRegistrySize()).toBe(1);
            const component = getGenerativeUIComponent('widget');
            expect(component?.description).toBe('v2');
            expect(component?.render).toBe(PieChart);
        });

        test('clear followed by re-registration works', () => {
            registerGenerativeUIComponent({ name: 'widget', description: '', render: WidgetRenderer });
            clearGenerativeUIRegistry();
            expect(getRegistrySize()).toBe(0);

            registerGenerativeUIComponent({ name: 'widget', description: '', render: WidgetRenderer });
            expect(getRegistrySize()).toBe(1);
            expect(isGenerativeUITool('widget')).toBe(true);
        });
    });

    describe('simulated message part flow', () => {
        test('handles widgetRenderer tool call with full input', () => {
            registerGenerativeUIComponent({ name: 'widgetRenderer', description: '', render: WidgetRenderer });

            // Simulate a ToolUIPart from AI SDK
            const toolPart = {
                type: 'tool-invocation' as const,
                toolCallId: 'call_abc123',
                toolName: 'widgetRenderer',
                state: 'output-available' as const,
                input: {
                    title: 'Binary Search Visualization',
                    description: 'Interactive step-through of binary search algorithm',
                    html: '<div class="binary-search"><button onclick="step()">Next Step</button></div>',
                },
                output: {},
            };

            // Simulated ChatMessageCard logic:
            const rawToolName = toolPart.toolName;

            // 1. Not a Task tool
            expect(rawToolName).not.toBe('Task');

            // 2. Not an AttemptCompletion tool
            expect(rawToolName).not.toBe('AttemptCompletion');

            // 3. IS a generative UI tool
            expect(isGenerativeUITool(rawToolName)).toBe(true);

            // 4. Get the component
            const componentDef = getGenerativeUIComponent(rawToolName);
            expect(componentDef).toBeDefined();
            expect(componentDef!.render).toBe(WidgetRenderer);

            // 5. Extract input
            const input = toolPart.input;
            expect(input.title).toBe('Binary Search Visualization');
            expect(input.html).toContain('binary-search');
        });

        test('handles pieChart tool call with chart data', () => {
            registerGenerativeUIComponent({ name: 'pieChart', description: '', render: PieChart });

            const toolPart = {
                type: 'tool-invocation' as const,
                toolCallId: 'call_xyz789',
                toolName: 'pieChart',
                state: 'output-available' as const,
                input: {
                    title: 'Market Share',
                    description: 'Q4 2024 market share breakdown',
                    data: [
                        { label: 'Company A', value: 45 },
                        { label: 'Company B', value: 30 },
                        { label: 'Others', value: 25 },
                    ],
                },
                output: {},
            };

            expect(isGenerativeUITool(toolPart.toolName)).toBe(true);
            const componentDef = getGenerativeUIComponent(toolPart.toolName);
            expect(componentDef!.render).toBe(PieChart);

            const data = toolPart.input.data;
            expect(data).toHaveLength(3);
            expect(data.reduce((sum: number, d: { value: number }) => sum + d.value, 0)).toBe(100);
        });

        test('non-generative-UI tool falls through to normal rendering', () => {
            registerGenerativeUIComponent({ name: 'widgetRenderer', description: '', render: WidgetRenderer });

            const bashToolPart = {
                type: 'tool-invocation' as const,
                toolCallId: 'call_bash_001',
                toolName: 'Bash',
                state: 'output-available' as const,
                input: { command: 'ls -la' },
                output: { stdout: 'file1.txt\nfile2.txt' },
            };

            // Should NOT match generative UI
            expect(isGenerativeUITool(bashToolPart.toolName)).toBe(false);

            // Should fall through to ToolCallBlock rendering (tested separately in ChatMessageCard)
        });
    });
});
