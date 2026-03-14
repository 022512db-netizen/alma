import type { ComponentType } from 'react';

/**
 * Generative UI Component Registry
 *
 * 1:1 reference from OpenGenerativeUI's useComponent pattern.
 * Maps tool names to React components that render interactive UI
 * inline in assistant message cards.
 */

export interface GenerativeUIComponentDef {
    /** Tool name that triggers this component (e.g. "widgetRenderer", "pieChart") */
    name: string;
    /** Description shown to AI models */
    description: string;
    /** React component to render. Receives tool input as props. */
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    render: ComponentType<any>;
}

// Module-level singleton registry
const registry = new Map<string, GenerativeUIComponentDef>();

/**
 * Register a generative UI component.
 * When the AI calls a tool with this name, the component will be rendered
 * instead of the default tool call block.
 */
export function registerGenerativeUIComponent(component: GenerativeUIComponentDef): void {
    registry.set(component.name, component);
}

/**
 * Unregister a generative UI component by name.
 */
export function unregisterGenerativeUIComponent(name: string): boolean {
    return registry.delete(name);
}

/**
 * Check if a tool name is a registered generative UI component.
 */
export function isGenerativeUITool(toolName: string): boolean {
    return registry.has(toolName);
}

/**
 * Get a registered generative UI component by name.
 */
export function getGenerativeUIComponent(name: string): GenerativeUIComponentDef | undefined {
    return registry.get(name);
}

/**
 * Get all registered generative UI component definitions.
 */
export function getAllGenerativeUIComponents(): GenerativeUIComponentDef[] {
    return Array.from(registry.values());
}

/**
 * Clear all registered components (useful for tests).
 */
export function clearGenerativeUIRegistry(): void {
    registry.clear();
}

/**
 * Get the count of registered components.
 */
export function getRegistrySize(): number {
    return registry.size;
}
