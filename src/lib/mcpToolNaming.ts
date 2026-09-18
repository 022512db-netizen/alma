/**
 * The server half of an MCP tool id (`<server>__<tool>`), as the main process
 * builds it in electron/mcp-client.ts (`toDnsFormat`). A project's MCP
 * allow-list is matched against this form, not the display name, so any UI
 * that offers servers to allow-list has to hand out the same spelling.
 * Keep in step with `toDnsFormat` there.
 */
export function mcpServerToolPrefix(serverName: string): string {
    return serverName
        .toLowerCase()
        .replace(/[^a-z0-9-]/g, '-')
        .replace(/-+/g, '-')
        .replace(/^-|-$/g, '');
}
