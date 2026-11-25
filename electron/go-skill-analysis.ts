/**
 * go-bridge(skill-analysis): a turn's auto skill selection (analyzeSkillsForMessage)
 * runs in the Go server (server-go/internal/toolanalysis/skills.go). Node
 * still resolves the tool model string and lists the skills; Go builds the
 * model, asks it and resolves the ids it names.
 *
 * Wire: POST /__alma_go/skill-analysis answers NDJSON events: `progress`
 * (onProgress's stages), then `result`, or `fallback` when Go cannot run it.
 */
import type { ContextMessage, SkillAnalysisProgress, SkillAnalysisResult, SkillInfo } from './skill-analysis';
import { currentLlmSession, withSessionHeader } from './llm-session';

let goServer: { base: string; secret: string } | null = null;

export function useGoSkillAnalysis(base: string, secret: string): void {
    goServer = base && secret ? { base, secret } : null;
}

export function goSkillAnalysisOn(): boolean {
    return goServer !== null;
}

export interface GoSkillAnalysisRequest {
    message: string;
    skills: SkillInfo[];
    context: ContextMessage[];
    model: string;
}

/**
 * Runs one analysis in Go: its result, or null when Go hands it back
 * (fallback) and the caller runs its own. A transport failure throws.
 */
export async function runSkillAnalysisInGo(
    req: GoSkillAnalysisRequest,
    onProgress?: (progress: SkillAnalysisProgress) => void
): Promise<SkillAnalysisResult | null> {
    const server = goServer;
    if (!server) return null;
    const res = await fetch(server.base + '/__alma_go/skill-analysis', {
        method: 'POST',
        // The turn's chat names Go's model call as x-session-id (Magpie groups by it).
        headers: withSessionHeader({ 'Content-Type': 'application/json', 'X-Alma-Go-Secret': server.secret }, currentLlmSession()),
        body: JSON.stringify(req),
    });
    if (!res.ok || !res.body) throw new Error(`Go bridge skill-analysis: HTTP ${res.status}`);
    const decoder = new TextDecoder();
    let buffered = '';
    const reader = res.body.getReader();
    const handle = (line: string): { done: SkillAnalysisResult | null } | undefined => {
        if (!line.trim()) return undefined;
        const ev = JSON.parse(line) as Record<string, any>;
        if (ev.type === 'progress') {
            const p: SkillAnalysisProgress = { stage: ev.stage, message: ev.message };
            if (Array.isArray(ev.selectedSkills)) p.selectedSkills = ev.selectedSkills;
            onProgress?.(p);
            return undefined;
        }
        if (ev.type === 'result') return { done: ev.result as SkillAnalysisResult };
        if (ev.type === 'fallback') {
            console.warn('[GoSkillAnalysis] fallback:', ev.reason);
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
        throw new Error('Go bridge skill-analysis: stream ended without a result');
    } finally {
        reader.cancel().catch(() => {});
    }
}
