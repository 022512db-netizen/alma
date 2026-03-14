/**
 * Default generative UI component registration.
 * 1:1 reference from OpenGenerativeUI's useGenerativeUIExamples hook.
 *
 * Call setupDefaultGenerativeUIComponents() once at app startup
 * to register the built-in components (widgetRenderer, pieChart, barChart).
 */

import { registerGenerativeUIComponent } from './registry';
import { WidgetRenderer } from './widget-renderer';
import { PieChart } from './charts/pie-chart';
import { BarChart } from './charts/bar-chart';

let initialized = false;

export function setupDefaultGenerativeUIComponents(): void {
    if (initialized) return;
    initialized = true;

    registerGenerativeUIComponent({
        name: 'widgetRenderer',
        description:
            'Renders interactive HTML/SVG visualizations in a sandboxed iframe. ' +
            'Use for algorithm visualizations, diagrams, interactive widgets, ' +
            'simulations, math plots, and any visual explanation.',
        render: WidgetRenderer,
    });

    registerGenerativeUIComponent({
        name: 'pieChart',
        description: 'Controlled Generative UI that displays data as a pie chart.',
        render: PieChart,
    });

    registerGenerativeUIComponent({
        name: 'barChart',
        description: 'Controlled Generative UI that displays data as a bar chart.',
        render: BarChart,
    });
}
