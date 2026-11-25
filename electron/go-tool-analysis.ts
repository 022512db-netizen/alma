/**
 * go-bridge(tool-analysis): a turn's auto tool selection (analyzeToolsForMessage)
 * runs in the Go server (server-go/internal/toolanalysis/bridge.go). Node
 * still resolves the tool model string and gathers the message, the context
 * and the MCP tools; Go builds the model, asks it and picks the tools.
 *
 * Wire: POST /__alma_go/tool-analysis answers NDJSON events: `progress`
 * (onProgress's stages), then `result`, or `fallback` when Go cannot run it.
 */
import type { ContextMessage, MCPToolInfo, ToolAnalysisProgress, ToolAnalysisResult } from './tool-analysis';
import { currentLlmSession, withSessionHeader } from './llm-session';

let goServer: { base: string; secret: string } | null = null;

export function useGoToolAnalysis(base: string, secret: string): void {
    goServer = base && secret ? { base, secret } : null;
}

export function goToolAnalysisOn(): boolean {
    return goServer !== null;
}

export interface GoToolAnalysisRequest {
    message: string;
    context: ContextMessage[];
    mcpTools: MCPToolInfo[];
    model: string;
    relayConnected: boolean;
}

/**
 * Runs one analysis in Go: its result, or null when Go hands it back
 * (fallback) and the caller runs its own. A transport failure throws.
 */
export async function runToolAnalysisInGo(
    req: GoToolAnalysisRequest,
    onProgress?: (progress: ToolAnalysisProgress) => void
): Promise<ToolAnalysisResult | null> {
    const server = goServer;
    if (!server) return null;
    const res = await fetch(server.base + '/__alma_go/tool-analysis', {
        method: 'POST',
        // The turn's chat names Go's model call as x-session-id (Magpie groups by it).
        headers: withSessionHeader({ 'Content-Type': 'application/json', 'X-Alma-Go-Secret': server.secret }, currentLlmSession()),
        body: JSON.stringify(req),
    });
    if (!res.ok || !res.body) throw new Error(`Go bridge tool-analysis: HTTP ${res.status}`);
    const decoder = new TextDecoder();
    let buffered = '';
    const reader = res.body.getReader();
    const handle = (line: string): { done: ToolAnalysisResult | null } | undefined => {
        if (!line.trim()) return undefined;
        const ev = JSON.parse(line) as Record<string, any>;
        if (ev.type === 'progress') {
            const p: ToolAnalysisProgress = { stage: ev.stage, message: ev.message };
            if (Array.isArray(ev.selectedTools)) p.selectedTools = ev.selectedTools;
            onProgress?.(p);
            return undefined;
        }
        if (ev.type === 'result') return { done: ev.result as ToolAnalysisResult };
        if (ev.type === 'fallback') {
            console.warn('[GoToolAnalysis] fallback:', ev.reason);
            return { done: null };
        }
        return undefined;
    };
    try {
        for (;;) {
            const { value, done } = await reader.read();
            if (value) buffered += decoder.decode(value, { stream: true });
            let nl: number;
            while ((nl = buffered.indexOf('\n')) >= 0) {
                const line = buffered.slice(0, nl);
                buffered = buffered.slice(nl + 1);
                const out = handle(line);
                if (out) return out.done;
            }
            if (done) break;
        }
        const out = handle(buffered);
        if (out) return out.done;
        throw new Error('Go bridge tool-analysis: stream ended without a result');
    } finally {
        reader.cancel().catch(() => {});
    }
}
