import useSWR from 'swr';
import { useCallback, useMemo, useState } from 'react';
import type { MCPRegistryServer, MCPMarketplaceResponse } from '@/types/mcp';
import { mcpApiClient } from '@/services/mcpApiClient';

const MCP_MARKETPLACE_KEY = '/api/mcp-marketplace';

export function useMCPMarketplace() {
    const [searchQuery, setSearchQuery] = useState('');
    const [selectedCategory, setSelectedCategory] = useState<string | null>(null);

    const { data, error, isLoading, mutate } = useSWR<MCPMarketplaceResponse>(MCP_MARKETPLACE_KEY, () => mcpApiClient.getMCPMarketplace(), {
        revalidateOnFocus: false,
        dedupingInterval: 60000, // Cache for 1 minute
    });

    const categories = useMemo(() => {
        if (!data?.servers) return [];
        const cats = new Set<string>();
        data.servers.forEach(server => {
            if (server.category) {
                cats.add(server.category);
            }
        });
        return Array.from(cats).sort();
    }, [data?.servers]);

    const filteredServers = useMemo(() => {
        if (!data?.servers) return [];

        let servers = data.servers;

        // Filter by category
        if (selectedCategory) {
            servers = servers.filter(server => server.category === selectedCategory);
        }

        // Filter by search query
        if (searchQuery.trim()) {
            const query = searchQuery.toLowerCase();
            servers = servers.filter(
                server =>
                    server.name?.toLowerCase().includes(query) ||
                    server.description?.toLowerCase().includes(query) ||
                    server.tags?.some(tag => tag.toLowerCase().includes(query)) ||
                    server.author?.toLowerCase().includes(query)
            );
        }

        // Sort: featured first, then verified, then alphabetically
        return servers.sort((a, b) => {
            if (a.featured && !b.featured) return -1;
            if (!a.featured && b.featured) return 1;
            if (a.verified && !b.verified) return -1;
            if (!a.verified && b.verified) return 1;
            return (a.name || '').localeCompare(b.name || '');
        });
    }, [data?.servers, selectedCategory, searchQuery]);

    const installViaAgent = useCallback(
        async (registryServer: MCPRegistryServer, installationMethod: MCPRegistryServer['installations'][0], parameters: Record<string, string>) => {
            return mcpApiClient.installMCPServerViaAgent(registryServer, installationMethod, parameters);
        },
        []
    );

    return {
        servers: filteredServers,
        allServers: data?.servers ?? [],
        categories,
        selectedCategory,
        setSelectedCategory,
        searchQuery,
        setSearchQuery,
        isLoading,
        error,
        lastUpdated: data?.lastUpdated,
        mutate,
        installViaAgent,
    };
}
