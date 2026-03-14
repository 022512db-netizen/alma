import { describe, test, expect, beforeEach } from 'vitest';
import {
    registerGenerativeUIComponent,
    unregisterGenerativeUIComponent,
    isGenerativeUITool,
    getGenerativeUIComponent,
    getAllGenerativeUIComponents,
    clearGenerativeUIRegistry,
    getRegistrySize,
} from '../registry';

// Dummy component for testing (just a function reference, no JSX needed)
const DummyComponent = (() => null) as unknown as React.ComponentType<unknown>;
const DummyComponent2 = (() => null) as unknown as React.ComponentType<unknown>;

describe('Generative UI Registry', () => {
    beforeEach(() => {
        clearGenerativeUIRegistry();
    });

    describe('registerGenerativeUIComponent', () => {
        test('registers a component successfully', () => {
            registerGenerativeUIComponent({
                name: 'widgetRenderer',
                description: 'Renders widgets',
                render: DummyComponent,
            });

            expect(getRegistrySize()).toBe(1);
            expect(isGenerativeUITool('widgetRenderer')).toBe(true);
        });

        test('registers multiple components', () => {
            registerGenerativeUIComponent({
                name: 'widgetRenderer',
                description: 'Renders widgets',
                render: DummyComponent,
            });
            registerGenerativeUIComponent({
                name: 'pieChart',
                description: 'Renders pie charts',
                render: DummyComponent2,
            });

            expect(getRegistrySize()).toBe(2);
            expect(isGenerativeUITool('widgetRenderer')).toBe(true);
            expect(isGenerativeUITool('pieChart')).toBe(true);
        });

        test('overwrites existing component with same name', () => {
            registerGenerativeUIComponent({
                name: 'widget',
                description: 'v1',
                render: DummyComponent,
            });
            registerGenerativeUIComponent({
                name: 'widget',
                description: 'v2',
                render: DummyComponent2,
            });

            expect(getRegistrySize()).toBe(1);
            const component = getGenerativeUIComponent('widget');
            expect(component?.description).toBe('v2');
            expect(component?.render).toBe(DummyComponent2);
        });
    });

    describe('unregisterGenerativeUIComponent', () => {
        test('removes a registered component', () => {
            registerGenerativeUIComponent({
                name: 'widget',
                description: 'test',
                render: DummyComponent,
            });

            const result = unregisterGenerativeUIComponent('widget');
            expect(result).toBe(true);
            expect(getRegistrySize()).toBe(0);
            expect(isGenerativeUITool('widget')).toBe(false);
        });

        test('returns false for non-existent component', () => {
            const result = unregisterGenerativeUIComponent('nonexistent');
            expect(result).toBe(false);
        });

        test('does not affect other components', () => {
            registerGenerativeUIComponent({
                name: 'widget1',
                description: 'test1',
                render: DummyComponent,
            });
            registerGenerativeUIComponent({
                name: 'widget2',
                description: 'test2',
                render: DummyComponent2,
            });

            unregisterGenerativeUIComponent('widget1');
            expect(getRegistrySize()).toBe(1);
            expect(isGenerativeUITool('widget1')).toBe(false);
            expect(isGenerativeUITool('widget2')).toBe(true);
        });
    });

    describe('isGenerativeUITool', () => {
        test('returns true for registered tools', () => {
            registerGenerativeUIComponent({
                name: 'widgetRenderer',
                description: 'test',
                render: DummyComponent,
            });
            expect(isGenerativeUITool('widgetRenderer')).toBe(true);
        });

        test('returns false for unregistered tools', () => {
            expect(isGenerativeUITool('widgetRenderer')).toBe(false);
            expect(isGenerativeUITool('Task')).toBe(false);
            expect(isGenerativeUITool('Bash')).toBe(false);
            expect(isGenerativeUITool('')).toBe(false);
        });

        test('is case-sensitive', () => {
            registerGenerativeUIComponent({
                name: 'widgetRenderer',
                description: 'test',
                render: DummyComponent,
            });
            expect(isGenerativeUITool('widgetRenderer')).toBe(true);
            expect(isGenerativeUITool('WidgetRenderer')).toBe(false);
            expect(isGenerativeUITool('WIDGETRENDERER')).toBe(false);
        });
    });

    describe('getGenerativeUIComponent', () => {
        test('returns the component definition', () => {
            registerGenerativeUIComponent({
                name: 'widget',
                description: 'test description',
                render: DummyComponent,
            });

            const result = getGenerativeUIComponent('widget');
            expect(result).toBeDefined();
            expect(result!.name).toBe('widget');
            expect(result!.description).toBe('test description');
            expect(result!.render).toBe(DummyComponent);
        });

        test('returns undefined for unregistered component', () => {
            const result = getGenerativeUIComponent('nonexistent');
            expect(result).toBeUndefined();
        });
    });

    describe('getAllGenerativeUIComponents', () => {
        test('returns empty array when no components registered', () => {
            const result = getAllGenerativeUIComponents();
            expect(result).toEqual([]);
        });

        test('returns all registered components', () => {
            registerGenerativeUIComponent({
                name: 'widget1',
                description: 'test1',
                render: DummyComponent,
            });
            registerGenerativeUIComponent({
                name: 'widget2',
                description: 'test2',
                render: DummyComponent2,
            });

            const result = getAllGenerativeUIComponents();
            expect(result).toHaveLength(2);
            expect(result.map(c => c.name).sort()).toEqual(['widget1', 'widget2']);
        });

        test('returns a copy (not a reference to internal state)', () => {
            registerGenerativeUIComponent({
                name: 'widget',
                description: 'test',
                render: DummyComponent,
            });

            const result1 = getAllGenerativeUIComponents();
            const result2 = getAllGenerativeUIComponents();
            expect(result1).not.toBe(result2);
        });
    });

    describe('clearGenerativeUIRegistry', () => {
        test('removes all registered components', () => {
            registerGenerativeUIComponent({
                name: 'widget1',
                description: 'test1',
                render: DummyComponent,
            });
            registerGenerativeUIComponent({
                name: 'widget2',
                description: 'test2',
                render: DummyComponent2,
            });

            clearGenerativeUIRegistry();
            expect(getRegistrySize()).toBe(0);
            expect(getAllGenerativeUIComponents()).toEqual([]);
        });

        test('is idempotent (calling twice is fine)', () => {
            clearGenerativeUIRegistry();
            clearGenerativeUIRegistry();
            expect(getRegistrySize()).toBe(0);
        });
    });

    describe('getRegistrySize', () => {
        test('returns 0 for empty registry', () => {
            expect(getRegistrySize()).toBe(0);
        });

        test('returns correct count', () => {
            registerGenerativeUIComponent({
                name: 'a',
                description: '',
                render: DummyComponent,
            });
            expect(getRegistrySize()).toBe(1);

            registerGenerativeUIComponent({
                name: 'b',
                description: '',
                render: DummyComponent,
            });
            expect(getRegistrySize()).toBe(2);

            unregisterGenerativeUIComponent('a');
            expect(getRegistrySize()).toBe(1);
        });
    });
});
