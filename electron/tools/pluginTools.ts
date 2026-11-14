/**
 * Plugin Tools Integration
 *
 * This module converts plugin-registered tools to AI SDK format
 * so they can be used in chat completions alongside built-in and MCP tools.
 */

/* eslint-disable @typescript-eslint/no-explicit-any */
import { tool, zodSchema, jsonSchema } from 'ai';
import { getAllPluginTools, getPluginTool, type RegisteredPluginTool } from '../plugins/context';
import { extractToolResultSafetyDirective, parseToolResultSafetyMode, setToolResultSafetyModeOverride } from './toolResultCleaner';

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
/**
 * go-bridge(turns) B10: tags a converted plugin tool (wrapToolsWithHooks' spread
 * keeps it), so a Go turn accepts it and runs it through /__alma_go/turn/tool.
 * Symbol.for, so go-turn-bridge.ts reads it without importing this module.
 */
export const PLUGIN_TOOL_META = Symbol.for('alma.pluginTool');

function convertPluginToolToAISDK(pluginTool: RegisteredPluginTool, description: string): any {
    const converted: any = tool({
        description,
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
    converted[PLUGIN_TOOL_META] = { pluginId: pluginTool.pluginId, toolId: pluginTool.id };
    return converted;
}

function resolvePluginToolMetadata(pluginTool: RegisteredPluginTool): { description: string; outputSafetyMode?: ReturnType<typeof parseToolResultSafetyMode> } {
    const explicitMode = parseToolResultSafetyMode(pluginTool.outputSafetyMode);
    const { text, mode: descriptionMode } = extractToolResultSafetyDirective(pluginTool.description);

    return {
        description: text || pluginTool.description,
        outputSafetyMode: explicitMode ?? descriptionMode,
    };
}

/**
 * Prefix for plugin tool API names to distinguish from MCP tools.
 * MCP tools use 'serverName__toolName' format, so we use 'plugin--' prefix
 * with '--' separator to avoid conflicts.
 */
const PLUGIN_TOOL_PREFIX = 'plugin--';
const PLUGIN_TOOL_SEPARATOR = '--';

/**
 * Convert internal plugin tool ID to API-safe tool name.
 * API only allows [a-zA-Z0-9_-], so we use 'plugin--' prefix and '--' separator.
 * Example: 'hello-world.greet' -> 'plugin--hello-world--greet'
 */
export function pluginToolIdToApiName(toolId: string): string {
    const sanitized = toolId.replace(/[^a-zA-Z0-9_-]+/g, PLUGIN_TOOL_SEPARATOR);
    return PLUGIN_TOOL_PREFIX + sanitized;
}

/**
 * Convert API tool name back to internal plugin tool ID.
 * Example: 'plugin--hello-world--greet' -> 'hello-world.greet'
 */
export function apiNameToPluginToolId(apiName: string): string {
    if (!apiName.startsWith(PLUGIN_TOOL_PREFIX)) {
        return apiName;
    }
    return apiName.slice(PLUGIN_TOOL_PREFIX.length).replace(new RegExp(PLUGIN_TOOL_SEPARATOR, 'g'), '.');
}

/**
 * Check if an API tool name is a plugin tool (starts with 'plugin--').
 */
export function isPluginToolApiName(apiName: string): boolean {
    return apiName.startsWith(PLUGIN_TOOL_PREFIX);
}

/**
 * Get all plugin tools converted to AI SDK format
 * Returns a record of tool name -> AI SDK tool
 */
export function getPluginToolsForAISDK(): Record<string, any> {
    const pluginTools = getAllPluginTools();
    const result: Record<string, any> = {};

    for (const pluginTool of pluginTools) {
        // Use API-safe name (replace '.' with '__')
        const apiName = pluginToolIdToApiName(pluginTool.id);
        const metadata = resolvePluginToolMetadata(pluginTool);
        setToolResultSafetyModeOverride(apiName, metadata.outputSafetyMode);
        result[apiName] = convertPluginToolToAISDK(pluginTool, metadata.description);
    }

    return result;
}

/**
 * Get a specific plugin tool by ID, converted to AI SDK format.
 * Accepts both internal ID (with '.') and API name (with 'plugin--' prefix).
 */
export function getPluginToolForAISDK(toolId: string): any | undefined {
    // Try API name format first, then internal ID
    let pluginTool: RegisteredPluginTool | undefined;
    if (isPluginToolApiName(toolId)) {
        pluginTool = getPluginTool(apiNameToPluginToolId(toolId));
    } else {
        pluginTool = getPluginTool(toolId);
    }
    if (!pluginTool) {
        return undefined;
    }
    const metadata = resolvePluginToolMetadata(pluginTool);
    const apiName = pluginToolIdToApiName(pluginTool.id);
    setToolResultSafetyModeOverride(apiName, metadata.outputSafetyMode);
    return convertPluginToolToAISDK(pluginTool, metadata.description);
}

/**
 * Check if a tool ID belongs to a plugin tool.
 * Accepts both internal ID (with '.') and API name (with 'plugin--' prefix).
 */
export function isPluginToolId(toolId: string): boolean {
    // Check API format (starts with 'plugin--')
    if (isPluginToolApiName(toolId)) {
        return getPluginTool(apiNameToPluginToolId(toolId)) !== undefined;
    }
    // Check internal format (with '.')
    if (toolId.includes('.')) {
        return getPluginTool(toolId) !== undefined;
    }
    return false;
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
        description: resolvePluginToolMetadata(tool).description,
    }));
}
