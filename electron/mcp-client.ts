/* eslint-disable @typescript-eslint/no-explicit-any */
import { spawn, ChildProcess } from 'child_process';
import { tool, zodSchema, type ToolSet } from 'ai';
import { z } from 'zod';
import * as fs from 'fs';
import * as path from 'path';
import { app } from 'electron';
import { EventEmitter } from 'events';
import { isMCPStdioConfig, isMCPRemoteConfig, type MCPServerConfigData, type MCPStdioConfigData, type MCPRemoteConfigData } from './database-schema';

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

// Re-use types from database-schema (exported as MCPServerConfigData)
type MCPServerConfig = MCPServerConfigData;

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

// Base interface for all MCP server instances
interface MCPServerInstanceBase {
    name: string;
    config: MCPServerConfig;
    tools: MCPTool[];
    initialized: boolean;
    pendingRequests: Map<number, { resolve: (value: any) => void; reject: (error: any) => void }>;
    requestId: number;
    lastError?: string;
}

// Stdio transport instance (command-based)
interface MCPStdioServerInstance extends MCPServerInstanceBase {
    transportType: 'stdio';
    process: ChildProcess | null;
    buffer: string;
}

// Remote transport instance (HTTP-based)
interface MCPRemoteServerInstance extends MCPServerInstanceBase {
    transportType: 'remote';
    sessionId?: string;
}

type MCPServerInstance = MCPStdioServerInstance | MCPRemoteServerInstance;

class MCPClientManager extends EventEmitter {
    private servers: Map<string, MCPServerInstance> = new Map();
    private configPath: string;
    private initialized = false;

    constructor() {
        super();
        this.configPath = path.join(app.getPath('home'), '.config', 'alma', 'mcp.json');
    }

    private formatErrorMessage(error: unknown): string {
        if (!(error instanceof Error)) {
            return String(error);
        }

        let message = error.message;

        // Include cause if available
        const cause = (error as Error & { cause?: unknown }).cause;
        if (cause instanceof Error) {
            message += ` (${cause.message})`;
        } else if (cause) {
            message += ` (${String(cause)})`;
        }

        return message;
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

        if (isMCPStdioConfig(config)) {
            await this.startStdioServer(name, config);
        } else if (isMCPRemoteConfig(config)) {
            await this.startRemoteServer(name, config);
        } else {
            console.error(`[MCP:${name}] Unknown config type`);
        }
    }

    private async startStdioServer(name: string, config: MCPStdioConfigData): Promise<void> {
        const instance: MCPStdioServerInstance = {
            transportType: 'stdio',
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
            await this.initializeStdioConnection(instance);

            // Discover tools
            await this.discoverStdioTools(instance);

            instance.initialized = true;
            instance.lastError = undefined;
            console.log(`[MCP:${name}] Server initialized with ${instance.tools.length} tools`);
        } catch (error) {
            console.error(`[MCP:${name}] Failed to start server:`, error);
            instance.lastError = this.formatErrorMessage(error);
        }
    }

    private async startRemoteServer(name: string, config: MCPRemoteConfigData): Promise<void> {
        const instance: MCPRemoteServerInstance = {
            transportType: 'remote',
            name,
            config,
            tools: [],
            initialized: false,
            pendingRequests: new Map(),
            requestId: 0,
        };

        this.servers.set(name, instance);

        try {
            // Initialize the MCP connection via HTTP
            await this.initializeRemoteConnection(instance);

            // Discover tools
            await this.discoverRemoteTools(instance);

            instance.initialized = true;
            instance.lastError = undefined;
            console.log(`[MCP:${name}] Remote server initialized with ${instance.tools.length} tools`);
        } catch (error) {
            console.error(`[MCP:${name}] Failed to start remote server:`, error);
            instance.lastError = this.formatErrorMessage(error);
        }
    }

    private handleStdout(instance: MCPStdioServerInstance, data: Buffer): void {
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

    // Stdio transport: send request via stdin
    private sendStdioRequest(instance: MCPStdioServerInstance, method: string, params?: any): Promise<any> {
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

    // Remote transport: send request via HTTP POST
    private async sendRemoteRequest(instance: MCPRemoteServerInstance, method: string, params?: any): Promise<any> {
        const config = instance.config as MCPRemoteConfigData;
        const id = ++instance.requestId;
        const request: JSONRPCRequest = {
            jsonrpc: '2.0',
            id,
            method,
            params,
        };

        const headers: Record<string, string> = {
            'Content-Type': 'application/json',
            Accept: 'application/json, text/event-stream',
            ...config.headers,
        };

        // Add session ID if we have one
        if (instance.sessionId) {
            headers['Mcp-Session-Id'] = instance.sessionId;
        }

        const response = await fetch(config.url, {
            method: 'POST',
            headers,
            body: JSON.stringify(request),
        });

        if (!response.ok) {
            throw new Error(`HTTP error: ${response.status} ${response.statusText}`);
        }

        // Check for session ID in response headers
        const sessionId = response.headers.get('Mcp-Session-Id');
        if (sessionId) {
            instance.sessionId = sessionId;
        }

        const contentType = response.headers.get('Content-Type') || '';

        // Handle SSE (Server-Sent Events) response
        if (contentType.includes('text/event-stream')) {
            return this.parseSSEResponse(response, instance);
        }

        // Handle JSON response
        const result = (await response.json()) as JSONRPCResponse;
        if (result.error) {
            throw new Error(result.error.message);
        }
        return result.result;
    }

    // Parse SSE response for streamable-http transport
    private async parseSSEResponse(response: Response, instance: MCPRemoteServerInstance): Promise<any> {
        const reader = response.body?.getReader();
        if (!reader) {
            throw new Error('No response body');
        }

        const decoder = new TextDecoder();
        let buffer = '';
        let result: any = null;
        let done = false;

        while (!done) {
            const readResult = await reader.read();
            done = readResult.done;
            const value = readResult.value;
            if (done) break;

            buffer += decoder.decode(value, { stream: true });

            // Process SSE events
            const lines = buffer.split('\n');
            buffer = lines.pop() || ''; // Keep incomplete line in buffer

            for (const line of lines) {
                if (line.startsWith('data: ')) {
                    const data = line.slice(6);
                    try {
                        const parsed = JSON.parse(data) as JSONRPCResponse;
                        if (parsed.error) {
                            throw new Error(parsed.error.message);
                        }
                        result = parsed.result;
                    } catch (e) {
                        // Ignore parse errors for incomplete data
                        console.error(`[MCP:${instance.name}] SSE parse error:`, e);
                    }
                }
            }
        }

        return result;
    }

    private async initializeStdioConnection(instance: MCPStdioServerInstance): Promise<void> {
        const result = await this.sendStdioRequest(instance, 'initialize', {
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

    // Send a notification (no response expected) for remote transport
    private async sendRemoteNotification(instance: MCPRemoteServerInstance, method: string, params?: any): Promise<void> {
        const config = instance.config as MCPRemoteConfigData;
        const notification = {
            jsonrpc: '2.0',
            method,
            params,
        };

        const headers: Record<string, string> = {
            'Content-Type': 'application/json',
            ...config.headers,
        };

        if (instance.sessionId) {
            headers['Mcp-Session-Id'] = instance.sessionId;
        }

        try {
            const response = await fetch(config.url, {
                method: 'POST',
                headers,
                body: JSON.stringify(notification),
            });

            // Check for session ID in response headers
            const sessionId = response.headers.get('Mcp-Session-Id');
            if (sessionId) {
                instance.sessionId = sessionId;
            }

            // Notifications may return 200/202/204 or even error - we don't require success
            if (!response.ok) {
                console.warn(`[MCP:${instance.name}] Notification ${method} returned ${response.status}, continuing...`);
            }
        } catch (error) {
            // Notifications are best-effort, log but don't fail
            console.warn(`[MCP:${instance.name}] Failed to send notification ${method}:`, error);
        }
    }

    private async initializeRemoteConnection(instance: MCPRemoteServerInstance): Promise<void> {
        const result = await this.sendRemoteRequest(instance, 'initialize', {
            protocolVersion: '2024-11-05',
            capabilities: {
                tools: {},
            },
            clientInfo: {
                name: 'alma',
                version: '1.0.0',
            },
        });

        console.log(`[MCP:${instance.name}] Remote initialize response:`, result);

        // Send initialized notification (best-effort, don't fail if it errors)
        await this.sendRemoteNotification(instance, 'notifications/initialized', {});
    }

    private async discoverStdioTools(instance: MCPStdioServerInstance): Promise<void> {
        const result = await this.sendStdioRequest(instance, 'tools/list', {});
        instance.tools = result.tools || [];
        console.log(
            `[MCP:${instance.name}] Discovered tools:`,
            instance.tools.map((t: MCPTool) => t.name)
        );
    }

    private async discoverRemoteTools(instance: MCPRemoteServerInstance): Promise<void> {
        const result = await this.sendRemoteRequest(instance, 'tools/list', {});
        instance.tools = result.tools || [];
        console.log(
            `[MCP:${instance.name}] Discovered remote tools:`,
            instance.tools.map((t: MCPTool) => t.name)
        );
    }

    async callTool(serverName: string, toolName: string, args: any): Promise<any> {
        const instance = this.servers.get(serverName);
        if (!instance || !instance.initialized) {
            throw new Error(`MCP server not available: ${serverName}`);
        }

        if (instance.transportType === 'stdio') {
            return this.sendStdioRequest(instance, 'tools/call', {
                name: toolName,
                arguments: args,
            });
        } else {
            return this.sendRemoteRequest(instance, 'tools/call', {
                name: toolName,
                arguments: args,
            });
        }
    }

    private stopServer(name: string): void {
        const instance = this.servers.get(name);
        if (instance && instance.transportType === 'stdio' && instance.process) {
            instance.process.kill();
            instance.process = null;
        }
        // Remote instances don't have processes to kill, just remove from map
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

    getStatus(): { name: string; initialized: boolean; toolCount: number; lastError?: string }[] {
        return Array.from(this.servers.entries()).map(([name, instance]) => ({
            name,
            initialized: instance.initialized,
            toolCount: instance.tools.length,
            lastError: instance.lastError,
        }));
    }

    async reconnectServer(name: string): Promise<{ success: boolean; error?: string }> {
        const config = this.readConfig();
        const serverConfig = config.mcpServers[name];

        if (!serverConfig) {
            return { success: false, error: `Server "${name}" not found in config` };
        }

        // Stop existing server if running
        this.stopServer(name);

        // Start the server again
        await this.startServer(name, serverConfig);

        const instance = this.servers.get(name);
        if (instance?.initialized) {
            return { success: true };
        } else {
            return { success: false, error: instance?.lastError || 'Failed to connect' };
        }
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
