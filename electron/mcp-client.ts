/* eslint-disable @typescript-eslint/no-explicit-any */
import { spawn, ChildProcess } from 'child_process';
import { tool, zodSchema, type ToolSet } from 'ai';
import { z } from 'zod';
import * as fs from 'fs';
import * as path from 'path';
import { app } from 'electron';
import { EventEmitter } from 'events';

// MCP Protocol Types
interface MCPTool {
    name: string;
    description?: string;
    inputSchema: {
        type: 'object';
        properties?: Record<string, any>;
        required?: string[];
    };
}

interface MCPServerConfig {
    command: string;
    args?: string[];
    env?: Record<string, string>;
}

interface MCPConfig {
    mcpServers: Record<string, MCPServerConfig>;
}

interface JSONRPCRequest {
    jsonrpc: '2.0';
    id: number;
    method: string;
    params?: any;
}

interface JSONRPCResponse {
    jsonrpc: '2.0';
    id: number;
    result?: any;
    error?: {
        code: number;
        message: string;
        data?: any;
    };
}

interface MCPServerInstance {
    name: string;
    config: MCPServerConfig;
    process: ChildProcess | null;
    tools: MCPTool[];
    initialized: boolean;
    pendingRequests: Map<number, { resolve: (value: any) => void; reject: (error: any) => void }>;
    requestId: number;
    buffer: string;
}

class MCPClientManager extends EventEmitter {
    private servers: Map<string, MCPServerInstance> = new Map();
    private configPath: string;
    private initialized = false;

    constructor() {
        super();
        this.configPath = path.join(app.getPath('home'), '.config', 'alma', 'mcp.json');
    }

    private readConfig(): MCPConfig {
        try {
            if (fs.existsSync(this.configPath)) {
                const content = fs.readFileSync(this.configPath, 'utf-8');
                return JSON.parse(content);
            }
        } catch (error) {
            console.error('[MCP] Error reading config:', error);
        }
        return { mcpServers: {} };
    }

    getConfig(): MCPConfig {
        return this.readConfig();
    }

    getConfigPath(): string {
        return this.configPath;
    }

    saveConfig(config: MCPConfig): void {
        try {
            const configDir = path.dirname(this.configPath);
            if (!fs.existsSync(configDir)) {
                fs.mkdirSync(configDir, { recursive: true });
            }
            fs.writeFileSync(this.configPath, JSON.stringify(config, null, 2));
            console.log('[MCP] Config saved');
        } catch (error) {
            console.error('[MCP] Error saving config:', error);
            throw error;
        }
    }

    async initialize(): Promise<void> {
        if (this.initialized) return;

        const config = this.readConfig();
        console.log('[MCP] Initializing with config:', Object.keys(config.mcpServers));

        for (const [serverName, serverConfig] of Object.entries(config.mcpServers)) {
            await this.startServer(serverName, serverConfig);
        }

        this.initialized = true;
        console.log('[MCP] Initialization complete');
    }

    async refresh(): Promise<void> {
        // Stop all existing servers
        await this.stopAll();
        this.initialized = false;
        // Re-initialize
        await this.initialize();
    }

    private async startServer(name: string, config: MCPServerConfig): Promise<void> {
        console.log(`[MCP] Starting server: ${name}`);

        const instance: MCPServerInstance = {
            name,
            config,
            process: null,
            tools: [],
            initialized: false,
            pendingRequests: new Map(),
            requestId: 0,
            buffer: '',
        };

        this.servers.set(name, instance);

        try {
            // Spawn the MCP server process
            const env = { ...process.env, ...config.env };
            instance.process = spawn(config.command, config.args || [], {
                env,
                stdio: ['pipe', 'pipe', 'pipe'],
            });

            if (!instance.process.stdout || !instance.process.stdin) {
                throw new Error('Failed to get stdio streams');
            }

            // Handle stdout (JSON-RPC responses)
            instance.process.stdout.on('data', (data: Buffer) => {
                this.handleStdout(instance, data);
            });

            // Handle stderr (for debugging)
            instance.process.stderr?.on('data', (data: Buffer) => {
                console.error(`[MCP:${name}:stderr]`, data.toString());
            });

            // Handle process exit
            instance.process.on('exit', (code, signal) => {
                console.log(`[MCP:${name}] Process exited with code ${code}, signal ${signal}`);
                instance.initialized = false;
                instance.process = null;
            });

            instance.process.on('error', error => {
                console.error(`[MCP:${name}] Process error:`, error);
                instance.initialized = false;
            });

            // Initialize the MCP connection
            await this.initializeMCPConnection(instance);

            // Discover tools
            await this.discoverTools(instance);

            instance.initialized = true;
            console.log(`[MCP:${name}] Server initialized with ${instance.tools.length} tools`);
        } catch (error) {
            console.error(`[MCP:${name}] Failed to start server:`, error);
            this.stopServer(name);
        }
    }

    private handleStdout(instance: MCPServerInstance, data: Buffer): void {
        instance.buffer += data.toString();

        // Process complete JSON-RPC messages (newline delimited)
        let newlineIndex: number;
        while ((newlineIndex = instance.buffer.indexOf('\n')) !== -1) {
            const line = instance.buffer.slice(0, newlineIndex).trim();
            instance.buffer = instance.buffer.slice(newlineIndex + 1);

            if (!line) continue;

            try {
                const response = JSON.parse(line) as JSONRPCResponse;
                this.handleResponse(instance, response);
            } catch (error) {
                console.error(`[MCP:${instance.name}] Failed to parse response:`, line);
            }
        }
    }

    private handleResponse(instance: MCPServerInstance, response: JSONRPCResponse): void {
        const pending = instance.pendingRequests.get(response.id);
        if (pending) {
            instance.pendingRequests.delete(response.id);
            if (response.error) {
                pending.reject(new Error(response.error.message));
            } else {
                pending.resolve(response.result);
            }
        }
    }

    private sendRequest(instance: MCPServerInstance, method: string, params?: any): Promise<any> {
        return new Promise((resolve, reject) => {
            if (!instance.process?.stdin) {
                reject(new Error('Server not running'));
                return;
            }

            const id = ++instance.requestId;
            const request: JSONRPCRequest = {
                jsonrpc: '2.0',
                id,
                method,
                params,
            };

            instance.pendingRequests.set(id, { resolve, reject });

            const requestStr = JSON.stringify(request) + '\n';
            instance.process.stdin.write(requestStr, error => {
                if (error) {
                    instance.pendingRequests.delete(id);
                    reject(error);
                }
            });

            // Timeout after 30 seconds
            setTimeout(() => {
                if (instance.pendingRequests.has(id)) {
                    instance.pendingRequests.delete(id);
                    reject(new Error(`Request timeout: ${method}`));
                }
            }, 30000);
        });
    }

    private async initializeMCPConnection(instance: MCPServerInstance): Promise<void> {
        const result = await this.sendRequest(instance, 'initialize', {
            protocolVersion: '2024-11-05',
            capabilities: {
                tools: {},
            },
            clientInfo: {
                name: 'alma',
                version: '1.0.0',
            },
        });

        console.log(`[MCP:${instance.name}] Initialize response:`, result);

        // Send initialized notification
        if (instance.process?.stdin) {
            const notification =
                JSON.stringify({
                    jsonrpc: '2.0',
                    method: 'notifications/initialized',
                }) + '\n';
            instance.process.stdin.write(notification);
        }
    }

    private async discoverTools(instance: MCPServerInstance): Promise<void> {
        const result = await this.sendRequest(instance, 'tools/list', {});
        instance.tools = result.tools || [];
        console.log(
            `[MCP:${instance.name}] Discovered tools:`,
            instance.tools.map((t: MCPTool) => t.name)
        );
    }

    async callTool(serverName: string, toolName: string, args: any): Promise<any> {
        const instance = this.servers.get(serverName);
        if (!instance || !instance.initialized) {
            throw new Error(`MCP server not available: ${serverName}`);
        }

        const result = await this.sendRequest(instance, 'tools/call', {
            name: toolName,
            arguments: args,
        });

        return result;
    }

    private stopServer(name: string): void {
        const instance = this.servers.get(name);
        if (instance?.process) {
            instance.process.kill();
            instance.process = null;
        }
        this.servers.delete(name);
    }

    async stopAll(): Promise<void> {
        for (const name of this.servers.keys()) {
            this.stopServer(name);
        }
        this.servers.clear();
        this.initialized = false;
    }

    /**
     * Convert MCP tools to AI SDK ToolSet format
     * Uses naming convention: {serverName}__{toolName}
     */
    getMCPToolSet(): ToolSet {
        const toolSet: ToolSet = {};

        for (const [serverName, instance] of this.servers) {
            if (!instance.initialized) continue;

            for (const mcpTool of instance.tools) {
                const toolId = `${serverName}__${mcpTool.name}`;

                // Convert MCP inputSchema to Zod schema
                const zodProperties: Record<string, z.ZodTypeAny> = {};
                const required = new Set(mcpTool.inputSchema.required || []);

                if (mcpTool.inputSchema.properties) {
                    for (const [propName, propSchema] of Object.entries(mcpTool.inputSchema.properties)) {
                        let zodType = this.jsonSchemaToZod(propSchema);
                        if (!required.has(propName)) {
                            zodType = zodType.optional();
                        }
                        zodProperties[propName] = zodType;
                    }
                }

                const inputSchema = z.object(zodProperties);

                toolSet[toolId] = tool({
                    description: mcpTool.description || `Tool from MCP server: ${serverName}`,
                    inputSchema: zodSchema(inputSchema),
                    execute: async args => {
                        try {
                            const result = await this.callTool(serverName, mcpTool.name, args);
                            // MCP tool results are typically { content: [...] }
                            if (result.content && Array.isArray(result.content)) {
                                // Extract text content
                                const textContent = result.content
                                    .filter((c: any) => c.type === 'text')
                                    .map((c: any) => c.text)
                                    .join('\n');
                                return textContent || JSON.stringify(result);
                            }
                            return JSON.stringify(result);
                        } catch (error) {
                            return `Error calling MCP tool: ${error instanceof Error ? error.message : String(error)}`;
                        }
                    },
                });
            }
        }

        return toolSet;
    }

    private jsonSchemaToZod(schema: any): z.ZodTypeAny {
        if (!schema || !schema.type) {
            return z.any();
        }

        switch (schema.type) {
            case 'string': {
                let stringSchema = z.string();
                if (schema.enum) {
                    return z.enum(schema.enum as [string, ...string[]]);
                }
                if (schema.description) {
                    stringSchema = stringSchema.describe(schema.description);
                }
                return stringSchema;
            }
            case 'number':
            case 'integer': {
                let numberSchema = schema.type === 'integer' ? z.number().int() : z.number();
                if (schema.description) {
                    numberSchema = numberSchema.describe(schema.description);
                }
                return numberSchema;
            }
            case 'boolean':
                return z.boolean();
            case 'array':
                return z.array(this.jsonSchemaToZod(schema.items || {}));
            case 'object': {
                if (schema.properties) {
                    const objProps: Record<string, z.ZodTypeAny> = {};
                    const required = new Set(schema.required || []);
                    for (const [key, value] of Object.entries(schema.properties)) {
                        let propSchema = this.jsonSchemaToZod(value);
                        if (!required.has(key)) {
                            propSchema = propSchema.optional();
                        }
                        objProps[key] = propSchema;
                    }
                    return z.object(objProps);
                }
                return z.record(z.string(), z.any());
            }
            case 'null':
                return z.null();
            default:
                return z.any();
        }
    }

    getStatus(): { name: string; initialized: boolean; toolCount: number }[] {
        return Array.from(this.servers.entries()).map(([name, instance]) => ({
            name,
            initialized: instance.initialized,
            toolCount: instance.tools.length,
        }));
    }

    getServerTools(serverName: string): MCPTool[] {
        return this.servers.get(serverName)?.tools || [];
    }

    getAllTools(): { serverName: string; tool: MCPTool }[] {
        const allTools: { serverName: string; tool: MCPTool }[] = [];
        for (const [serverName, instance] of this.servers) {
            for (const tool of instance.tools) {
                allTools.push({ serverName, tool });
            }
        }
        return allTools;
    }
}

// Singleton instance
export const mcpClientManager = new MCPClientManager();
