/**
 * ACP (Agent Communication Protocol) types for frontend
 * @see https://agentclientprotocol.com/protocol/slash-commands
 */

/**
 * ACP Available Command structure
 */
export interface ACPAvailableCommand {
    name: string;
    description: string;
    input?: {
        hint: string;
    } | null;
}

/**
 * Response from GET /api/threads/:threadId/providers/:providerId/acp-commands
 */
export interface ACPCommandsResponse {
    commands: ACPAvailableCommand[];
    threadId: string;
    providerId: string;
}
