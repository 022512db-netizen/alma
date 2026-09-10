/**
 * 称呼抽取 — the LLM clerk of the passive path.
 *
 * At turn end the small model reads ONLY the user's own words (assistant
 * replies, pasted material, code and logs are stripped or skipped) and lists
 * the appellations the user used. Everything downstream — counting,
 * dispersion, thresholds, nucleation — is deterministic code in service.ts.
 * If no model is available the passive path simply pauses: the clerk can be
 * absent, the legislation process never changes.
 */
import { databaseService } from '../database-sqlite';
import { uiMessageText } from '../references/messageText';
import { getCrystalConfig, recordTermOccurrences, scanSeedsForTurn, scanSeedsSemantically, sweepIdleNuclei, type Broadcast } from './service';

export type GenerateSmallText = (system: string, prompt: string) => Promise<string | null>;

let generateSmallText: GenerateSmallText | null = null;

export function initCrystalExtractor(fn: GenerateSmallText): void {
    generateSmallText = fn;
}

const SYSTEM_PROMPT = [
    '你是一个称呼抽取器。从用户消息中提取用户用来指称具体事物的"称呼"：人名、项目名、产品名、代号、绰号、概念名、模块名等。',
    '规则：',
    '- 只提取用户自己使用的指称词，按原文形式输出（保留大小写与语言）。',
    '- 不要提取通用词（这个、那个、东西、问题、功能、方案、代码、文件等）。',
    '- 不要提取整句、动词短语或描述性从句。',
    '- 每个称呼 2-24 个字符。',
    '- 输出严格的 JSON 字符串数组，例如 ["倒后镜","Alma","结晶"]。没有可提取的就输出 []。',
    '- 只输出 JSON，不要任何解释。',
].join('\n');

/**
 * Strip everything that is not the user's own prose: fenced code, system
 * blocks, quoted/pasted walls of text (very long lines), then cap the size.
 */
export function stripToUserProse(text: string): string {
    const stripped = text
        .replace(/```[\s\S]*?```/g, ' ')
        .replace(/<system-reminder>[\s\S]*?<\/system-reminder>/g, ' ')
        .replace(/<appshot[\s\S]*?<\/appshot>/g, ' ')
        .replace(/<picked-element>[\s\S]*?<\/picked-element>/g, ' ');
    const lines = stripped.split('\n').filter(line => line.length <= 240); // pasted logs/material
    return lines.join('\n').slice(0, 1500);
}

export function parseExtractedTerms(raw: string | null): string[] {
    if (!raw) return [];
    const cleaned = raw.replace(/^```(?:json)?\s*|\s*```$/g, '').trim();
    try {
        const parsed = JSON.parse(cleaned);
        if (!Array.isArray(parsed)) return [];
        return parsed.filter((t): t is string => typeof t === 'string').slice(0, 16);
    } catch {
        return [];
    }
}

const pendingThreads = new Set<string>();

/**
 * How many unprocessed user turns one turn-end run may spend the clerk on.
 *
 * This is a TURN-end hook: the material it exists to read is the turn that
 * just ended, plus whatever steering folded into it. Everything behind that
 * is history, and history is never swept automatically — the same rule the
 * brief pipeline holds to, where the only way in is the user pointing at a
 * thread. Without this bound the first turn-end on a thread that predates
 * 结晶 backfilled the WHOLE conversation, one small-model call per user
 * message: threads were reported spending 3 and 11 unrequested tool-model
 * calls on a single turn, which is also what started tripping free-tier
 * rate limits.
 */
const MAX_TURNS_PER_RUN = 3;

/**
 * Turn-end entry: extract appellations from the user turns that just ended
 * (see MAX_TURNS_PER_RUN), feed the passive counters, run the slotted-seed
 * scans. Debounced per thread like the recipe evaluator; wholly async and
 * failure-tolerant.
 */
export function scheduleCrystalExtraction(threadId: string, broadcast: Broadcast): void {
    if (pendingThreads.has(threadId)) return;
    pendingThreads.add(threadId);
    setTimeout(() => {
        pendingThreads.delete(threadId);
        void extractForThread(threadId, broadcast).catch(err => {
            console.warn('[Crystal] extraction failed:', err instanceof Error ? err.message : err);
        });
    }, 400);
}

async function extractForThread(threadId: string, broadcast: Broadcast): Promise<void> {
    const thread = databaseService.getThreadWithMessages(threadId);
    if (!thread) return;
    const config = getCrystalConfig();

    const unprocessed = thread.messages.filter(row => row.message.role === 'user' && !databaseService.crystalAnchorProcessed(row.id));
    // The backlog is marked read rather than read: it is fenced off in one
    // cheap DB write each, so it neither costs a call now nor queues up to
    // cost one on the next turn.
    for (const stale of unprocessed.slice(0, -MAX_TURNS_PER_RUN)) {
        databaseService.crystalMarkAnchorProcessed(stale.id);
    }

    for (const row of unprocessed.slice(-MAX_TURNS_PER_RUN)) {
        const anchorId = row.id;
        databaseService.crystalMarkAnchorProcessed(anchorId);

        const rawText = uiMessageText(row.message) ?? '';
        if (!rawText.trim()) continue;
        const day = String(row.timestamp ?? new Date().toISOString()).slice(0, 10);
        const occ = { threadId, anchorId, day };

        // Active path first — lexical, works with or without a model; the
        // seeds it missed get a semantic pass IF a local embedding model is
        // already loaded (never downloads one).
        const missed = scanSeedsForTurn(rawText, occ, broadcast);
        if (config.semanticScanEnabled) await scanSeedsSemantically(missed, rawText, occ, broadcast);

        // Passive path — needs the clerk, and the user may have switched off
        // its per-turn small-model spend entirely.
        if (!config.passiveEnabled || !generateSmallText) continue;
        const prose = stripToUserProse(rawText);
        if (prose.trim().length < 4) continue;
        const raw = await generateSmallText(SYSTEM_PROMPT, prose);
        const terms = parseExtractedTerms(raw);
        if (terms.length) recordTermOccurrences(terms, occ, broadcast);
    }
    sweepIdleNuclei();
}
