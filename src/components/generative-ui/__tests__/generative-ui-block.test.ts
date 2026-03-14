import { describe, test, expect, beforeEach } from 'vitest';
import { clearGenerativeUIRegistry, registerGenerativeUIComponent, getGenerativeUIComponent } from '../registry';

describe('GenerativeUIBlock - tool input extraction', () => {
    beforeEach(() => {
        clearGenerativeUIRegistry();
    });

    test('extracts input from ToolUIPart with input field', () => {
        const part = {
            type: 'tool-invocation' as const,
            toolCallId: 'call_123',
            toolName: 'widgetRenderer',
            state: 'output-available' as const,
            input: { title: 'Test', description: 'desc', html: '<p>hi</p>' },
            output: {},
        };

        // Simulate what GenerativeUIBlock does internally
        let input: Record<string, unknown> = {};
        if ('input' in part && part.input && typeof part.input === 'object') {
            input = part.input as Record<string, unknown>;
        }

        expect(input.title).toBe('Test');
        expect(input.description).toBe('desc');
        expect(input.html).toBe('<p>hi</p>');
    });

    test('extracts input from DynamicToolUIPart with args field', () => {
        const part = {
            type: 'dynamic-tool' as const,
            toolCallId: 'call_456',
            toolName: 'pieChart',
            state: 'output-available' as const,
            args: {
                title: 'Revenue',
                description: 'Q4 breakdown',
                data: [
                    { label: 'Product A', value: 100 },
                    { label: 'Product B', value: 200 },
                ],
            },
        };

        let input: Record<string, unknown> = {};
        if ('input' in part && (part as Record<string, unknown>).input && typeof (part as Record<string, unknown>).input === 'object') {
            input = (part as Record<string, unknown>).input as Record<string, unknown>;
        } else if ('args' in part && part.args && typeof part.args === 'object') {
            input = part.args as Record<string, unknown>;
        }

        expect(input.title).toBe('Revenue');
        expect(input.description).toBe('Q4 breakdown');
        expect(Array.isArray(input.data)).toBe(true);
    });

    test('returns empty object when no input/args', () => {
        const part = {
            type: 'tool-invocation' as const,
            toolCallId: 'call_789',
            toolName: 'widget',
            state: 'input-available' as const,
        };

        let input: Record<string, unknown> = {};
        if ('input' in part && (part as Record<string, unknown>).input && typeof (part as Record<string, unknown>).input === 'object') {
            input = (part as Record<string, unknown>).input as Record<string, unknown>;
        }

        expect(Object.keys(input)).toHaveLength(0);
    });

    test('component lookup matches tool name', () => {
        const DummyComponent = (() => null) as unknown as React.ComponentType<unknown>;
        registerGenerativeUIComponent({
            name: 'widgetRenderer',
            description: 'test',
            render: DummyComponent,
        });

        const component = getGenerativeUIComponent('widgetRenderer');
        expect(component).toBeDefined();
        expect(component!.render).toBe(DummyComponent);
    });

    test('returns null for unregistered tool name', () => {
        const component = getGenerativeUIComponent('nonexistent');
        expect(component).toBeUndefined();
    });
});
