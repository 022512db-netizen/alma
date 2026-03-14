/**
 * Generative UI - Interactive UI components in assistant message cards.
 * 1:1 reference from OpenGenerativeUI.
 *
 * Architecture:
 * - Registry: Maps tool names to React components
 * - WidgetRenderer: Sandboxed iframe for AI-generated HTML/SVG
 * - Charts: Controlled React components (PieChart, BarChart)
 * - GenerativeUIBlock: Renders matched components in ChatMessageCard
 */

// Registry
export {
    registerGenerativeUIComponent,
    unregisterGenerativeUIComponent,
    isGenerativeUITool,
    getGenerativeUIComponent,
    getAllGenerativeUIComponents,
    clearGenerativeUIRegistry,
    getRegistrySize,
} from './registry';
export type { GenerativeUIComponentDef } from './registry';

// Widget Renderer
export { WidgetRenderer } from './widget-renderer';
export type { WidgetRendererProps } from './widget-renderer';
export { assembleDocument } from './assemble-document';

// Charts
export { PieChart } from './charts/pie-chart';
export type { PieChartProps } from './charts/pie-chart';
export { BarChart } from './charts/bar-chart';
export type { BarChartProps } from './charts/bar-chart';
export { CHART_COLORS, CHART_CONFIG } from './charts/config';

// Block renderer
export { GenerativeUIBlock } from './generative-ui-block';

// Setup (call once at app startup)
export { setupDefaultGenerativeUIComponents } from './setup';
