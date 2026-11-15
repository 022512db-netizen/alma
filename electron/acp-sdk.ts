/**
 * The ACP provider, loaded on first use: it carries its own zod and the
 * ACP schema (~7 MB of heap), and most servers never start an ACP agent.
 */
let sdk: Promise<typeof import('@mcpc-tech/acp-ai-provider')> | undefined;

export function loadAcpSdk() {
    return (sdk ??= import('@mcpc-tech/acp-ai-provider'));
}
