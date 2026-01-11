import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { generateText } from 'ai';
import { mcpClientManager, toDnsFormat } from '../mcp-client';
import { getEffectiveToolModel } from '../tool-model';
import { parseModelString } from '../model-utils';
import { getAIModelByProviderId } from '../ai-model';
import { builtInTools } from './builtInTools';
import { getPluginToolsInfo } from './pluginTools';

// Tool type enum
const ToolType = z.enum(['builtin', 'mcp', 'plugin', 'all']);

// Input schema for tool search
const toolSearchInputSchema = z.object({
    query: z.string().min(1).describe('Search query to find tools - describe what you want to do or the type of tool you need'),
    type: ToolType.optional()
        .default('all')
        .describe('Filter by tool type: "builtin" for built-in tools, "mcp" for MCP server tools, "plugin" for plugin-registered tools, or "all" for all'),
    limit: z.number().int().positive().max(50).optional().default(20).describe('Maximum number of tools to return'),
});

// Tool result schema
const toolResultSchema = z.object({
    id: z.string(),
    name: z.string(),
    type: z.enum(['builtin', 'mcp', 'plugin']),
    description: z.string().optional(),
    serverName: z.string().optional(),
    pluginId: z.string().optional(),
    inputSchema: z.any().optional(),
});

// Output schema for tool search
const toolSearchOutputSchema = z.object({
    query: z.string(),
    found: z.number(),
    tools: z.array(toolResultSchema),
    reasoning: z.string().optional(),
    error: z.string().optional(),
});

// Built-in tool descriptions
const BUILTIN_TOOL_DESCRIPTIONS: Record<string, string> = {
    Task: 'Launch sub-agents for complex multi-step tasks - useful for complex operations requiring multiple steps',
    Bash: 'Run shell commands - useful when user asks to run commands, scripts, or system operations',
    Glob: 'Find files matching glob patterns - useful when user mentions file patterns or asks to find files',
    Grep: 'Search file contents with ripgrep - useful when user asks to search for text in files',
    Read: 'Read file contents - useful when user mentions specific files or asks about file content',
    Edit: 'Modify files using structured patches - useful when user asks to modify or edit code/files',
    Write: 'Create or overwrite files - useful when user asks to create new files',
    NotebookEdit: 'Edit Jupyter notebook cells - useful when working with .ipynb files',
    WebFetch: 'Fetch the raw contents of a URL - useful when user mentions URLs or asks to read web pages',
    WebSearch: 'Search the web for information - useful when user asks questions that require up-to-date information or research',
    TodoWrite: 'Manage TODO lists - useful when user asks to track tasks or create lists',
    BashOutput: 'Get output from running shell commands - useful for checking command results',
    KillShell: 'Terminate running shell commands - useful when user wants to stop a process',
    EnterPlanMode: 'Switch to structured planning mode - useful for complex projects requiring planning',
    ExitPlanMode: 'Return from planning mode - used after planning is complete',
    Skill: 'Invoke saved skills or workflows - useful when user references predefined skills',
    SlashCommand: 'Execute custom slash commands - useful when user types slash commands',
    Recall: 'Search and retrieve memories from past conversations - useful when user asks about previous discussions',
    ToolSearch: 'Search and discover available tools by name or description',
};

interface MCPToolInfo {
    id: string;
    name: string;
    description: string;
    serverName: string;
    inputSchema?: Record<string, unknown>;
}

/**
 * Get all available MCP tools
 */
function getMCPTools(): MCPToolInfo[] {
    const allMCPTools = mcpClientManager.getAllTools();
    return allMCPTools.map(({ serverName, tool: mcpTool }) => ({
        id: `${toDnsFormat(serverName)}__${mcpTool.name}`,
        name: mcpTool.name,
        description: mcpTool.description || `Tool from MCP server: ${serverName}`,
        serverName,
        inputSchema: mcpTool.inputSchema,
    }));
}

interface PluginToolInfo {
    id: string;
    name: string;
    pluginId: string;
    description: string;
}

/**
 * Build the tool search prompt
 */
function buildToolSearchPrompt(mcpTools: MCPToolInfo[], pluginTools: PluginToolInfo[], searchType: 'builtin' | 'mcp' | 'plugin' | 'all'): string {
    let toolDescriptions = '';

    // Add built-in tools
    if (searchType === 'builtin' || searchType === 'all') {
        const builtinDescriptions = Object.keys(builtInTools)
            .filter(name => name !== 'ToolSearch') // Exclude ToolSearch itself
            .map(name => `- ${name}: [builtin] ${BUILTIN_TOOL_DESCRIPTIONS[name] || `Built-in tool: ${name}`}`)
            .join('\n');
        toolDescriptions += `Built-in tools:\n${builtinDescriptions}`;
    }

    // Add MCP tools
    if ((searchType === 'mcp' || searchType === 'all') && mcpTools.length > 0) {
        const mcpDescriptions = mcpTools.map(tool => `- ${tool.id}: [MCP:${tool.serverName}] ${tool.description}`).join('\n');
        if (toolDescriptions) {
            toolDescriptions += '\n\n';
        }
        toolDescriptions += `MCP tools:\n${mcpDescriptions}`;
    }

    // Add plugin tools
    if ((searchType === 'plugin' || searchType === 'all') && pluginTools.length > 0) {
        const pluginDescriptions = pluginTools.map(tool => `- ${tool.id}: [plugin:${tool.pluginId}] ${tool.description}`).join('\n');
        if (toolDescriptions) {
            toolDescriptions += '\n\n';
        }
        toolDescriptions += `Plugin tools:\n${pluginDescriptions}`;
    }

    return `You are a tool search assistant. Your task is to find tools that match the user's search query.

Available tools:
${toolDescriptions}

Based on the search query, select all tools that are relevant. Return your response as a JSON object with:
- "tools": an array of tool IDs that match the search query
- "reasoning": a brief explanation of why these tools were selected

Guidelines:
1. Select tools that semantically match what the user is looking for
2. Include tools that could help accomplish the described task
3. If the query is broad, include multiple relevant tools
4. If no tools match, return an empty array
5. For MCP tools, use the full tool ID (e.g., "serverName__toolName")
6. For plugin tools, use the full tool ID (e.g., "pluginId.toolName")

Example responses:
- Query "file operations": {"tools": ["Read", "Write", "Edit", "Glob"], "reasoning": "These tools handle file reading, writing, editing, and searching"}
- Query "web scraping": {"tools": ["WebFetch", "WebSearch"], "reasoning": "WebFetch retrieves URL contents, WebSearch finds information online"}
- Query "run scripts": {"tools": ["Bash", "BashOutput"], "reasoning": "Bash executes shell commands, BashOutput retrieves their output"}
- Query "nothing related": {"tools": [], "reasoning": "No tools match this query"}`;
}

export const toolSearchTool = tool<z.infer<typeof toolSearchInputSchema>, z.infer<typeof toolSearchOutputSchema>>({
    description: `Search and discover available tools using semantic search.
Use this tool to find relevant tools when you need to:
- Discover what tools are available for a specific task
- Find MCP server tools by describing what you want to do
- Get tool definitions and input schemas before using them
- Explore capabilities across built-in and MCP tools

This tool uses AI to understand your query and find matching tools semantically.`,
    inputSchema: zodSchema(toolSearchInputSchema),
    outputSchema: zodSchema(toolSearchOutputSchema),
    execute: async ({ query, type = 'all', limit = 20 }) => {
        try {
            // Get tool model
            const toolModelResult = await getEffectiveToolModel();
            const toolModelString = toolModelResult.model ?? undefined;

            if (!toolModelString) {
                return {
                    query,
                    found: 0,
                    tools: [],
                    error: 'No tool model configured',
                };
            }

            const parsedModel = parseModelString(toolModelString);
            if (!parsedModel) {
                return {
                    query,
                    found: 0,
                    tools: [],
                    error: 'Invalid tool model format',
                };
            }

            const { providerId, modelId } = parsedModel;

            // Get AI model (handles both database and plugin providers)
            const aiModel = await getAIModelByProviderId(providerId, modelId);
            if (!aiModel) {
                return {
                    query,
                    found: 0,
                    tools: [],
                    error: 'Tool model provider not available',
                };
            }

            // Get MCP tools
            const mcpTools = getMCPTools();

            // Get plugin tools
            const pluginTools = getPluginToolsInfo();

            // Build search prompt
            const systemPrompt = buildToolSearchPrompt(mcpTools, pluginTools, type);
            const result = await generateText({
                model: aiModel,
                system: systemPrompt,
                prompt: `Search query: "${query}"\n\nFind all tools that match this query and return as JSON.`,
            });

            // Parse response
            const responseText = result.text.trim();
            let parsed: { tools?: string[]; reasoning?: string };

            try {
                const jsonMatch = responseText.match(/\{[\s\S]*\}/);
                if (jsonMatch) {
                    parsed = JSON.parse(jsonMatch[0]);
                } else {
                    parsed = JSON.parse(responseText);
                }
            } catch {
                console.warn('[ToolSearch] Failed to parse response:', responseText);
                return {
                    query,
                    found: 0,
                    tools: [],
                    error: 'Failed to parse search results',
                };
            }

            // Build result tools with full info
            const selectedToolIds = parsed.tools || [];
            const mcpToolMap = new Map(mcpTools.map(t => [t.id, t]));
            const pluginToolMap = new Map(pluginTools.map(t => [t.id, t]));
            const results: Array<z.infer<typeof toolResultSchema>> = [];

            for (const toolId of selectedToolIds) {
                if (results.length >= limit) break;

                // Check if it's a built-in tool
                if (toolId in builtInTools && toolId !== 'ToolSearch') {
                    if (type === 'builtin' || type === 'all') {
                        results.push({
                            id: toolId,
                            name: toolId,
                            type: 'builtin',
                            description: BUILTIN_TOOL_DESCRIPTIONS[toolId],
                        });
                    }
                }
                // Check if it's an MCP tool
                else if (mcpToolMap.has(toolId)) {
                    if (type === 'mcp' || type === 'all') {
                        const mcpTool = mcpToolMap.get(toolId)!;
                        results.push({
                            id: mcpTool.id,
                            name: mcpTool.name,
                            type: 'mcp',
                            description: mcpTool.description,
                            serverName: mcpTool.serverName,
                            inputSchema: mcpTool.inputSchema,
                        });
                    }
                }
                // Check if it's a plugin tool
                else if (pluginToolMap.has(toolId)) {
                    if (type === 'plugin' || type === 'all') {
                        const pluginTool = pluginToolMap.get(toolId)!;
                        results.push({
                            id: pluginTool.id,
                            name: pluginTool.name,
                            type: 'plugin',
                            description: pluginTool.description,
                            pluginId: pluginTool.pluginId,
                        });
                    }
                }
            }

            return {
                query,
                found: results.length,
                tools: results,
                reasoning: parsed.reasoning,
            };
        } catch (error) {
            const errorMessage = error instanceof Error ? error.message : 'Unknown error occurred';
            console.error('[ToolSearch] Error:', error);
            return {
                query,
                found: 0,
                tools: [],
                error: errorMessage,
            };
        }
    },
});
