import type { MCPInstalledServer, MCPRegistryServer, MCPMarketplaceResponse, CreateMCPServerInput, UpdateMCPServerInput } from '@/types/mcp';
import type { APIServerInfo } from '@/types';

class MCPAPIClient {
    private baseURL: string | null = null;

    async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;
        }
    }

    private async request<T>(endpoint: string, options: RequestInit = {}): Promise<T> {
        if (!this.baseURL) {
            await this.initialize();
        }

        if (!this.baseURL) {
            throw new Error('API server not available');
        }

        const url = `${this.baseURL}${endpoint}`;
        const response = await fetch(url, {
            headers: {
                'Content-Type': 'application/json',
                ...options.headers,
            },
            ...options,
        });

        if (!response.ok) {
            const error = await response.json().catch(() => ({ error: 'Network error' }));
            throw new Error(error.error || `HTTP ${response.status}`);
        }

        const contentType = response.headers.get('content-type');
        if (response.status === 204 || !contentType?.includes('application/json')) {
            return null as T;
        }

        return response.json();
    }

    // MCP Servers CRUD
    async getMCPServers(): Promise<MCPInstalledServer[]> {
        return this.request<MCPInstalledServer[]>('/api/mcp-servers');
    }

    async getMCPServer(id: string): Promise<MCPInstalledServer> {
        return this.request<MCPInstalledServer>(`/api/mcp-servers/${id}`);
    }

    async createMCPServer(data: CreateMCPServerInput): Promise<MCPInstalledServer> {
        return this.request<MCPInstalledServer>('/api/mcp-servers', {
            method: 'POST',
            body: JSON.stringify(data),
        });
    }

    async updateMCPServer(id: string, data: UpdateMCPServerInput): Promise<MCPInstalledServer> {
        return this.request<MCPInstalledServer>(`/api/mcp-servers/${id}`, {
            method: 'PUT',
            body: JSON.stringify(data),
        });
    }

    async deleteMCPServer(id: string): Promise<void> {
        await this.request(`/api/mcp-servers/${id}`, {
            method: 'DELETE',
        });
    }

    // MCP Marketplace
    async getMCPMarketplace(): Promise<MCPMarketplaceResponse> {
        return this.request<MCPMarketplaceResponse>('/api/mcp-marketplace');
    }

    // Install via agent
    async installMCPServerViaAgent(
        registryServer: MCPRegistryServer,
        installationMethod: MCPRegistryServer['installations'][0],
        parameters: Record<string, string>
    ): Promise<{ success: boolean; threadId: string; message: string }> {
        return this.request('/api/mcp-servers/install-via-agent', {
            method: 'POST',
            body: JSON.stringify({
                registryServer,
                installationMethod,
                parameters,
            }),
        });
    }

    // MCP Client (live server connections)
    async getMCPClientStatus(): Promise<{
        servers: Array<{ name: string; initialized: boolean; toolCount: number }>;
    }> {
        return this.request('/api/mcp-client/status');
    }

    async getMCPClientTools(): Promise<{
        tools: Array<{
            id: string;
            serverName: string;
            name: string;
            description?: string;
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            inputSchema: any;
        }>;
    }> {
        return this.request('/api/mcp-client/tools');
    }

    async refreshMCPClient(): Promise<{
        success: boolean;
        servers: Array<{ name: string; initialized: boolean; toolCount: number }>;
    }> {
        return this.request('/api/mcp-client/refresh', {
            method: 'POST',
        });
    }
}

export const mcpApiClient = new MCPAPIClient();
