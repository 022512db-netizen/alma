import { useState, useEffect, useCallback } from 'react';
import useSWR from 'swr';
import type { MCPOAuthStatus } from '@/types/mcp';

/**
 * Hook for managing MCP OAuth authorization status
 */
export function useMCPOAuth(serverId: string | undefined, serverUrl?: string) {
    const [isAuthorizing, setIsAuthorizing] = useState(false);
    const [authError, setAuthError] = useState<string | null>(null);

    // Fetch OAuth status
    const {
        data: status,
        error,
        isLoading,
        mutate,
    } = useSWR<MCPOAuthStatus>(
        serverId ? ['mcp-oauth-status', serverId] : null,
        () => (serverId ? (window.mcpOAuth?.getStatus(serverId) ?? Promise.reject(new Error('mcpOAuth not available'))) : Promise.reject()),
        {
            revalidateOnFocus: false,
            dedupingInterval: 5000,
        }
    );

    // Listen for OAuth callback events
    useEffect(() => {
        if (!serverId || !window.mcpOAuth) return;

        const unsubscribe = window.mcpOAuth.onAuthCallback((callbackServerId, result) => {
            if (callbackServerId === serverId) {
                setIsAuthorizing(false);
                if (result.success) {
                    setAuthError(null);
                    // Revalidate status after successful auth
                    mutate();
                } else {
                    setAuthError(result.error ?? 'Authorization failed');
                }
            }
        });

        return unsubscribe;
    }, [serverId, mutate]);

    // Start OAuth authorization
    const startAuth = useCallback(async () => {
        if (!serverId || !serverUrl || !window.mcpOAuth) return;

        setIsAuthorizing(true);
        setAuthError(null);

        try {
            const result = await window.mcpOAuth.startAuth(serverId, serverUrl);
            if (!result.success) {
                setAuthError(result.error ?? 'Authorization failed');
                setIsAuthorizing(false);
            }
            // If success, keep isAuthorizing true until callback arrives
        } catch (err) {
            setAuthError(err instanceof Error ? err.message : 'Failed to start authorization');
            setIsAuthorizing(false);
        }
    }, [serverId, serverUrl]);

    // Revoke OAuth access
    const revokeAuth = useCallback(async () => {
        if (!serverId || !window.mcpOAuth) return;

        try {
            await window.mcpOAuth.revoke(serverId);
            setAuthError(null);
            // Revalidate status after revoke
            await mutate();
        } catch (err) {
            setAuthError(err instanceof Error ? err.message : 'Failed to revoke access');
        }
    }, [serverId, mutate]);

    // Clear error
    const clearError = useCallback(() => {
        setAuthError(null);
    }, []);

    return {
        status,
        isLoading,
        isAuthorizing,
        error: error ?? authError,
        startAuth,
        revokeAuth,
        clearError,
        mutate,
    };
}
