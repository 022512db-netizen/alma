import useSWR from 'swr';
import { useCallback } from 'react';
import { mcpApiClient } from '@/services/mcpApiClient';

export interface MCPClientTool {
    id: string;
    serverName: string;
    name: string;
    description?: string;
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    inputSchema: any;
}

// One empty list for every render, so callers' memos and effects don't rerun while the tools load.
const NO_TOOLS: MCPClientTool[] = [];

export interface MCPClientStatus {
    name: string;
    initialized: boolean;
    toolCount: number;
}

const MCP_CLIENT_TOOLS_KEY = '/api/mcp-client/tools';
const MCP_CLIENT_STATUS_KEY = '/api/mcp-client/status';

export function useMCPClientTools() {
    const { data, error, isLoading, mutate } = useSWR<{ tools: MCPClientTool[] }>(MCP_CLIENT_TOOLS_KEY, () => mcpApiClient.getMCPClientTools(), {
        revalidateOnFocus: false,
        revalidateOnReconnect: true,
    });

    const refresh = useCallback(async () => {
        await mcpApiClient.refreshMCPClient();
        mutate();
    }, [mutate]);

    return {
        mcpTools: data?.tools ?? NO_TOOLS,
        isLoading,
        error,
        mutate,
        refresh,
    };
}

export function useMCPClientStatus() {
    const { data, error, isLoading, mutate } = useSWR<{ servers: MCPClientStatus[] }>(MCP_CLIENT_STATUS_KEY, () => mcpApiClient.getMCPClientStatus(), {
        revalidateOnFocus: false,
        revalidateOnReconnect: true,
    });

    const refresh = useCallback(async () => {
        const result = await mcpApiClient.refreshMCPClient();
        mutate({ servers: result.servers });
        return result;
    }, [mutate]);

    return {
        mcpStatus: data?.servers ?? [],
        isLoading,
        error,
        mutate,
        refresh,
    };
}
