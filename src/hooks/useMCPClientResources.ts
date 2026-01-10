import useSWR from 'swr';
import { useCallback, useEffect, useState } from 'react';
import { mcpApiClient } from '@/services/mcpApiClient';
import type { MCPResourceAnnotations, MCPResourceContent } from '@/types/mcp';

export interface MCPClientResource {
    id: string;
    serverName: string;
    uri: string;
    name: string;
    title?: string;
    description?: string;
    mimeType?: string;
    size?: number;
    annotations?: MCPResourceAnnotations;
}

export interface MCPClientResourceTemplate {
    id: string;
    serverName: string;
    uriTemplate: string;
    name: string;
    title?: string;
    description?: string;
    mimeType?: string;
    annotations?: MCPResourceAnnotations;
}

interface MCPResourcesBroadcastMessage {
    type: 'resources_list_changed' | 'resource_updated';
    data: {
        serverName: string;
        uri?: string;
    };
    timestamp: string;
}

const MCP_CLIENT_RESOURCES_KEY = '/api/mcp-client/resources';
const MCP_RESOURCE_TEMPLATES_KEY = '/api/mcp-client/resource-templates';

/**
 * Hook to get all MCP resources from connected servers.
 * Automatically revalidates when resource list changes via WebSocket.
 */
export function useMCPClientResources() {
    const { data, error, isLoading, mutate } = useSWR<{ resources: MCPClientResource[] }>(
        MCP_CLIENT_RESOURCES_KEY,
        () => mcpApiClient.getMCPClientResources(),
        {
            revalidateOnFocus: false,
            revalidateOnReconnect: true,
        }
    );

    // Listen for WebSocket notifications
    useEffect(() => {
        let ws: WebSocket | null = null;

        const connect = async () => {
            if (typeof window === 'undefined' || !window.apiServer) return;

            const info = await window.apiServer.getInfo();
            if (!info.baseURL) return;
            const wsURL = info.baseURL.replace('http://', 'ws://').replace('https://', 'wss://');
            ws = new WebSocket(`${wsURL}/ws/mcp-resources`);

            ws.onmessage = event => {
                try {
                    const message = JSON.parse(event.data) as MCPResourcesBroadcastMessage;
                    if (message.type === 'resources_list_changed') {
                        // Revalidate the resources list
                        mutate();
                    }
                } catch (e) {
                    console.error('MCP resources sync message error:', e);
                }
            };

            ws.onclose = () => {
                // Reconnect after a delay
                setTimeout(connect, 3000);
            };
        };

        connect();

        return () => {
            if (ws) {
                ws.close();
            }
        };
    }, [mutate]);

    const refresh = useCallback(async () => {
        await mcpApiClient.refreshMCPClient();
        mutate();
    }, [mutate]);

    return {
        mcpResources: data?.resources ?? [],
        isLoading,
        error,
        mutate,
        refresh,
    };
}

/**
 * Hook to get all MCP resource templates from connected servers.
 */
export function useMCPResourceTemplates() {
    const { data, error, isLoading, mutate } = useSWR<{ templates: MCPClientResourceTemplate[] }>(
        MCP_RESOURCE_TEMPLATES_KEY,
        () => mcpApiClient.getMCPResourceTemplates(),
        {
            revalidateOnFocus: false,
        }
    );

    return {
        templates: data?.templates ?? [],
        isLoading,
        error,
        mutate,
    };
}

/**
 * Hook to read content from a specific MCP resource.
 * Pass null for serverName or uri to disable fetching.
 */
export function useMCPResourceContent(serverName: string | null, uri: string | null) {
    const { data, error, isLoading, mutate } = useSWR<{ content: MCPResourceContent }>(
        serverName && uri ? ['mcp-resource-content', serverName, uri] : null,
        () => mcpApiClient.readMCPResource(serverName!, uri!),
        {
            revalidateOnFocus: false,
        }
    );

    // Listen for resource updates via WebSocket
    useEffect(() => {
        if (!serverName || !uri) return;

        let ws: WebSocket | null = null;

        const connect = async () => {
            if (typeof window === 'undefined' || !window.apiServer) return;

            const info = await window.apiServer.getInfo();
            if (!info.baseURL) return;
            const wsURL = info.baseURL.replace('http://', 'ws://').replace('https://', 'wss://');
            ws = new WebSocket(`${wsURL}/ws/mcp-resources`);

            ws.onmessage = event => {
                try {
                    const message = JSON.parse(event.data) as MCPResourcesBroadcastMessage;
                    if (message.type === 'resource_updated' && message.data.uri === uri && message.data.serverName === serverName) {
                        // Revalidate the resource content
                        mutate();
                    }
                } catch (e) {
                    console.error('MCP resources sync message error:', e);
                }
            };

            ws.onclose = () => {
                // Reconnect after a delay
                setTimeout(connect, 3000);
            };
        };

        connect();

        return () => {
            if (ws) {
                ws.close();
            }
        };
    }, [serverName, uri, mutate]);

    return {
        content: data?.content,
        isLoading,
        error,
        mutate,
    };
}

/**
 * Hook to manage resource subscriptions.
 */
export function useMCPResourceSubscription(serverName: string, uri: string) {
    const [isSubscribed, setIsSubscribed] = useState(false);
    const [isLoading, setIsLoading] = useState(false);
    const [error, setError] = useState<Error | null>(null);

    const subscribe = useCallback(async () => {
        setIsLoading(true);
        setError(null);
        try {
            await mcpApiClient.subscribeMCPResource(serverName, uri);
            setIsSubscribed(true);
        } catch (e) {
            setError(e instanceof Error ? e : new Error(String(e)));
        } finally {
            setIsLoading(false);
        }
    }, [serverName, uri]);

    const unsubscribe = useCallback(async () => {
        setIsLoading(true);
        setError(null);
        try {
            await mcpApiClient.unsubscribeMCPResource(serverName, uri);
            setIsSubscribed(false);
        } catch (e) {
            setError(e instanceof Error ? e : new Error(String(e)));
        } finally {
            setIsLoading(false);
        }
    }, [serverName, uri]);

    return {
        isSubscribed,
        isLoading,
        error,
        subscribe,
        unsubscribe,
    };
}
