import useSWR from 'swr';
import { useCallback, useState } from 'react';
import type { MCPInstalledServer, CreateMCPServerInput, UpdateMCPServerInput } from '@/types/mcp';
import { mcpApiClient } from '@/services/mcpApiClient';

const MCP_SERVERS_KEY = '/api/mcp-servers';
// One empty list for every render, so callers' memos and effects don't rerun while the servers load.
const NO_SERVERS: MCPInstalledServer[] = [];

export function useMCPServers() {
    const { data, error, isLoading, mutate } = useSWR<MCPInstalledServer[]>(MCP_SERVERS_KEY, () => mcpApiClient.getMCPServers(), {
        revalidateOnFocus: false,
    });
    const [reconnectingServers, setReconnectingServers] = useState<Set<string>>(new Set());

    const createMCPServer = useCallback(
        async (input: CreateMCPServerInput) => {
            const newServer = await mcpApiClient.createMCPServer(input);
            // Optimistically add the new server with 'connecting' status
            mutate(current => (current ? [...current, newServer] : [newServer]), false);

            // Poll to get the actual connection status
            // The background refresh() takes time to connect (up to 30s for remote servers)
            const pollForStatus = async (attempts: number) => {
                if (attempts <= 0) return;

                await new Promise(resolve => setTimeout(resolve, 2000));
                const servers = await mutate();
                const server = servers?.find(s => s.name === newServer.name);

                // Keep polling if still connecting
                if (server?.status === 'connecting') {
                    pollForStatus(attempts - 1);
                }
            };

            // Start polling (max 20 attempts = 40 seconds)
            pollForStatus(20);

            return newServer;
        },
        [mutate]
    );

    const updateMCPServer = useCallback(
        async (id: string, input: UpdateMCPServerInput) => {
            const updatedServer = await mcpApiClient.updateMCPServer(id, input);
            mutate(current => current?.map(server => (server.id === id ? updatedServer : server)), false);
            return updatedServer;
        },
        [mutate]
    );

    const deleteMCPServer = useCallback(
        async (id: string) => {
            await mcpApiClient.deleteMCPServer(id);
            mutate(current => current?.filter(server => server.id !== id), false);
        },
        [mutate]
    );

    const toggleMCPServer = useCallback(
        async (id: string, enabled: boolean) => {
            const updatedServer = await mcpApiClient.updateMCPServer(id, { enabled });
            mutate(current => current?.map(server => (server.id === id ? updatedServer : server)), false);
            return updatedServer;
        },
        [mutate]
    );

    const reconnectMCPServer = useCallback(
        async (name: string) => {
            setReconnectingServers(prev => new Set(prev).add(name));
            try {
                const result = await mcpApiClient.reconnectMCPServer(name);
                return result;
            } finally {
                // Always revalidate the server list to get updated status (including lastError)
                await mutate();
                setReconnectingServers(prev => {
                    const next = new Set(prev);
                    next.delete(name);
                    return next;
                });
            }
        },
        [mutate]
    );

    const enabledServers = data?.filter(server => server.enabled) ?? [];

    return {
        mcpServers: data ?? NO_SERVERS,
        enabledMCPServers: enabledServers,
        isLoading,
        error,
        mutate,
        createMCPServer,
        updateMCPServer,
        deleteMCPServer,
        toggleMCPServer,
        reconnectMCPServer,
        reconnectingServers,
    };
}

export function useMCPServer(id: string | undefined) {
    const { data, error, isLoading, mutate } = useSWR<MCPInstalledServer>(
        id ? `/api/mcp-servers/${id}` : null,
        () => (id ? mcpApiClient.getMCPServer(id) : Promise.reject()),
        {
            revalidateOnFocus: false,
        }
    );

    return {
        mcpServer: data,
        isLoading,
        error,
        mutate,
    };
}
