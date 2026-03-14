import { describe, test, expect, beforeEach } from 'vitest';
import { clearGenerativeUIRegistry, isGenerativeUITool, getGenerativeUIComponent, getRegistrySize, registerGenerativeUIComponent } from '../registry';
import { WidgetRenderer } from '../widget-renderer';
import { PieChart } from '../charts/pie-chart';
import { BarChart } from '../charts/bar-chart';

describe('setupDefaultGenerativeUIComponents', () => {
    beforeEach(() => {
        clearGenerativeUIRegistry();
    });

    test('registers widgetRenderer component', () => {
        registerGenerativeUIComponent({
            name: 'widgetRenderer',
            description: 'Renders interactive HTML/SVG',
            render: WidgetRenderer,
        });

        expect(isGenerativeUITool('widgetRenderer')).toBe(true);
        const component = getGenerativeUIComponent('widgetRenderer');
        expect(component).toBeDefined();
        expect(component!.name).toBe('widgetRenderer');
        expect(component!.render).toBe(WidgetRenderer);
    });

    test('registers pieChart component', () => {
        registerGenerativeUIComponent({
            name: 'pieChart',
            description: 'Displays data as a pie chart',
            render: PieChart,
        });

        expect(isGenerativeUITool('pieChart')).toBe(true);
        const component = getGenerativeUIComponent('pieChart');
        expect(component).toBeDefined();
        expect(component!.render).toBe(PieChart);
    });

    test('registers barChart component', () => {
        registerGenerativeUIComponent({
            name: 'barChart',
            description: 'Displays data as a bar chart',
            render: BarChart,
        });

        expect(isGenerativeUITool('barChart')).toBe(true);
        const component = getGenerativeUIComponent('barChart');
        expect(component).toBeDefined();
        expect(component!.render).toBe(BarChart);
    });

    test('registers all 3 default components', () => {
        registerGenerativeUIComponent({
            name: 'widgetRenderer',
            description: 'Renders interactive HTML/SVG',
            render: WidgetRenderer,
        });
        registerGenerativeUIComponent({
            name: 'pieChart',
            description: 'Displays data as a pie chart',
            render: PieChart,
        });
        registerGenerativeUIComponent({
            name: 'barChart',
            description: 'Displays data as a bar chart',
            render: BarChart,
        });

        expect(getRegistrySize()).toBe(3);
        expect(isGenerativeUITool('widgetRenderer')).toBe(true);
        expect(isGenerativeUITool('pieChart')).toBe(true);
        expect(isGenerativeUITool('barChart')).toBe(true);
    });

    test('standard tool names are NOT registered as generative UI', () => {
        // Register defaults
        registerGenerativeUIComponent({ name: 'widgetRenderer', description: '', render: WidgetRenderer });
        registerGenerativeUIComponent({ name: 'pieChart', description: '', render: PieChart });
        registerGenerativeUIComponent({ name: 'barChart', description: '', render: BarChart });

        // Standard tools should not match
        expect(isGenerativeUITool('Task')).toBe(false);
        expect(isGenerativeUITool('Bash')).toBe(false);
        expect(isGenerativeUITool('Edit')).toBe(false);
        expect(isGenerativeUITool('Write')).toBe(false);
        expect(isGenerativeUITool('Read')).toBe(false);
        expect(isGenerativeUITool('AttemptCompletion')).toBe(false);
    });
});
