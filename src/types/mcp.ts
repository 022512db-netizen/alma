// MCP (Model Context Protocol) Types

// Transport types supported by MCP servers
export type MCPTransport = 'stdio' | 'sse' | 'streamable-http';

// Parameter definition for MCP server installation
export interface MCPParameter {
    name: string;
    key?: string; // The key to use for replacement (e.g., APIFY_TOKEN)
    description?: string;
    placeholder?: string;
    required: boolean;
    default?: string;
}

// Installation method for an MCP server from registry
export interface MCPInstallationMethod {
    name: string;
    description?: string;
    // Config can be either a JSON string or an object in the registry
    config:
        | string
        | {
              command: string;
              args?: string[];
              env?: Record<string, string>;
          };
    prerequisites?: string[];
    parameters?: MCPParameter[];
    transports?: MCPTransport[];
}

// MCP server definition from registry
export interface MCPRegistryServer {
    id: string;
    name: string;
    description: string;
    author: string;
    url?: string;
    license?: string;
    category: string;
    tags?: string[];
    featured?: boolean;
    verified?: boolean;
    installations: MCPInstallationMethod[];
}

// Stdio transport configuration (command-based)
export interface MCPStdioConfig {
    command: string;
    args?: string[];
    env?: Record<string, string>;
}

// Remote transport type
export type MCPRemoteTransport = 'sse' | 'streamable-http';

// Remote transport configuration (HTTP-based)
export interface MCPRemoteConfig {
    url: string;
    headers?: Record<string, string>;
    transport?: MCPRemoteTransport; // 'streamable-http' (default, with SSE fallback) or 'sse' (SSE only)
}

// Installed MCP server configuration stored locally (supports both stdio and remote transports)
export type MCPServerConfig = MCPStdioConfig | MCPRemoteConfig;

// Type guards for server config
export function isStdioConfig(config: MCPServerConfig): config is MCPStdioConfig {
    return 'command' in config;
}

export function isRemoteConfig(config: MCPServerConfig): config is MCPRemoteConfig {
    return 'url' in config;
}

// Installed MCP server record
export interface MCPInstalledServer {
    id: string;
    registryId?: string; // Reference to registry server ID if installed from registry
    name: string;
    description?: string;
    config: MCPServerConfig;
    enabled: boolean;
    status: MCPServerStatus;
    lastError?: string;
    installedAt: string;
    updatedAt: string;
}

// MCP server connection status
export type MCPServerStatus = 'disconnected' | 'connecting' | 'connected' | 'error';

// MCP tool definition exposed by a server
export interface MCPTool {
    name: string;
    description?: string;
    inputSchema?: Record<string, unknown>;
}

// MCP resource annotation for metadata
export interface MCPResourceAnnotations {
    audience?: ('user' | 'assistant')[];
    priority?: number; // 0.0 to 1.0
    lastModified?: string; // ISO 8601 timestamp
}

// MCP resource definition exposed by a server
export interface MCPResource {
    uri: string;
    name: string;
    title?: string;
    description?: string;
    mimeType?: string;
    size?: number;
    annotations?: MCPResourceAnnotations;
}

// MCP resource template for dynamic URIs (RFC 6570)
export interface MCPResourceTemplate {
    uriTemplate: string;
    name: string;
    title?: string;
    description?: string;
    mimeType?: string;
    annotations?: MCPResourceAnnotations;
}

// MCP resource content - text type
export interface MCPResourceTextContent {
    uri: string;
    mimeType?: string;
    text: string;
}

// MCP resource content - binary type (base64 encoded)
export interface MCPResourceBlobContent {
    uri: string;
    mimeType?: string;
    blob: string;
}

// Union type for resource content
export type MCPResourceContent = MCPResourceTextContent | MCPResourceBlobContent;

// Type guard for text content
export function isTextContent(content: MCPResourceContent): content is MCPResourceTextContent {
    return 'text' in content;
}

// Type guard for blob content
export function isBlobContent(content: MCPResourceContent): content is MCPResourceBlobContent {
    return 'blob' in content;
}

// MCP prompt definition exposed by a server
export interface MCPPrompt {
    name: string;
    description?: string;
    arguments?: Array<{
        name: string;
        description?: string;
        required?: boolean;
    }>;
}

// MCP server capabilities (tools, resources, prompts)
export interface MCPServerCapabilities {
    tools?: MCPTool[];
    resources?: MCPResource[];
    resourceTemplates?: MCPResourceTemplate[];
    prompts?: MCPPrompt[];
    supportsResourceSubscription?: boolean;
}

// MCP server with its capabilities
export interface MCPServerWithCapabilities extends MCPInstalledServer {
    capabilities?: MCPServerCapabilities;
}

// API request/response types
export interface CreateMCPServerInput {
    registryId?: string;
    name: string;
    description?: string;
    config: MCPServerConfig;
    enabled?: boolean;
}

export interface UpdateMCPServerInput {
    name?: string;
    description?: string;
    config?: MCPServerConfig;
    enabled?: boolean;
}

// Installation request for agent-based installation
export interface MCPInstallRequest {
    registryServer: MCPRegistryServer;
    installationMethod: MCPInstallationMethod;
    parameters: Record<string, string>;
}

// Marketplace fetch response
export interface MCPMarketplaceResponse {
    servers: MCPRegistryServer[];
    lastUpdated: string;
}

// MCP OAuth status
export interface MCPOAuthStatus {
    isAuthorized: boolean;
    needsReauth: boolean;
    expiresAt?: number;
    scope?: string;
    error?: string;
}
