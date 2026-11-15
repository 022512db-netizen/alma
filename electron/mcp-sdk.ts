/**
 * The MCP SDK, loaded on first use. Evaluating it builds hundreds of zod
 * schemas (~8 MB of heap) that a server with no MCP server configured, or
 * one behind the Go server (which runs MCP itself), never touches.
 */
export async function loadMcpSdk() {
    sdk ??= (async () => {
        const [client, stdio, streamableHttp, sse, types, auth, errors] = await Promise.all([
            import('@modelcontextprotocol/sdk/client/index.js'),
            import('@modelcontextprotocol/sdk/client/stdio.js'),
            import('@modelcontextprotocol/sdk/client/streamableHttp.js'),
            import('@modelcontextprotocol/sdk/client/sse.js'),
            import('@modelcontextprotocol/sdk/types.js'),
            import('@modelcontextprotocol/sdk/client/auth.js'),
            import('@modelcontextprotocol/sdk/server/auth/errors.js'),
        ]);
        loaded = {
            Client: client.Client,
            StdioClientTransport: stdio.StdioClientTransport,
            StreamableHTTPClientTransport: streamableHttp.StreamableHTTPClientTransport,
            SSEClientTransport: sse.SSEClientTransport,
            ResourceListChangedNotificationSchema: types.ResourceListChangedNotificationSchema,
            ResourceUpdatedNotificationSchema: types.ResourceUpdatedNotificationSchema,
            McpError: types.McpError,
            auth: auth.auth,
            InvalidGrantError: errors.InvalidGrantError,
            InvalidClientError: errors.InvalidClientError,
            ServerError: errors.ServerError,
            OAuthError: errors.OAuthError,
        };
        return loaded;
    })();
    return sdk;
}

export type McpSdk = Awaited<ReturnType<typeof loadMcpSdk>>;

let sdk: Promise<McpSdk> | undefined;
let loaded: McpSdk | undefined;

/** The SDK, for code that runs only after loadMcpSdk() (it holds a Client). */
export function mcpSdk(): McpSdk {
    if (!loaded) throw new Error('MCP SDK used before loadMcpSdk()');
    return loaded;
}
