/**
 * Plugin Tools Integration
 *
 * This module converts plugin-registered tools to AI SDK format
 * so they can be used in chat completions alongside built-in and MCP tools.
 */

/* eslint-disable @typescript-eslint/no-explicit-any */
import { tool, zodSchema, jsonSchema } from 'ai';
import { getAllPluginTools, getPluginTool, type RegisteredPluginTool } from '../plugins/context';

/**
 * Check if a value is a Zod schema (v3 or v4)
 */
function isZodSchema(value: unknown): boolean {
    if (typeof value !== 'object' || value === null) {
        return false;
    }
    // Zod v4 has _zod property, Zod v3 has _def property with typeName
    return '_zod' in value || ('_def' in value && typeof (value as any)._def?.typeName === 'string');
}

/**
 * Convert plugin parameters to AI SDK schema format.
 * Handles both Zod schemas and plain JSON Schema objects.
 */
function convertParametersToSchema(parameters: any): any {
    if (isZodSchema(parameters)) {
        // It's a Zod schema, use zodSchema wrapper
        return zodSchema(parameters);
    } else {
        // It's a plain JSON Schema object, use jsonSchema wrapper
        return jsonSchema(parameters);
    }
}

/**
 * Convert a registered plugin tool to AI SDK tool format
 */
function convertPluginToolToAISDK(pluginTool: RegisteredPluginTool): any {
    return tool({
        description: pluginTool.description,
        inputSchema: convertParametersToSchema(pluginTool.parameters),
        execute: async (params: unknown) => {
            // Create a minimal tool context
            // TODO: Get actual threadId and messageId from the current chat context
            const context = {
                threadId: '',
                messageId: '',
                abortSignal: undefined,
            };
            return pluginTool.execute(params, context);
        },
    });
}

/**
 * Get all plugin tools converted to AI SDK format
 * Returns a record of tool name -> AI SDK tool
 */
export function getPluginToolsForAISDK(): Record<string, any> {
    const pluginTools = getAllPluginTools();
    const result: Record<string, any> = {};

    for (const pluginTool of pluginTools) {
        // Use the full ID (pluginId.toolName) as the tool name
        result[pluginTool.id] = convertPluginToolToAISDK(pluginTool);
    }

    return result;
}

/**
 * Get a specific plugin tool by ID, converted to AI SDK format
 */
export function getPluginToolForAISDK(toolId: string): any | undefined {
    const pluginTool = getPluginTool(toolId);
    if (!pluginTool) {
        return undefined;
    }
    return convertPluginToolToAISDK(pluginTool);
}

/**
 * Check if a tool ID belongs to a plugin tool
 */
export function isPluginToolId(toolId: string): boolean {
    // Plugin tool IDs contain a dot (pluginId.toolName)
    return toolId.includes('.') && getPluginTool(toolId) !== undefined;
}

/**
 * Get plugin tool info for tool search/analysis
 */
export function getPluginToolsInfo(): Array<{
    id: string;
    name: string;
    pluginId: string;
    description: string;
}> {
    const pluginTools = getAllPluginTools();
    return pluginTools.map(tool => ({
        id: tool.id,
        name: tool.id.split('.').pop() || tool.id, // Extract tool name from full ID
        pluginId: tool.pluginId,
        description: tool.description,
    }));
}
