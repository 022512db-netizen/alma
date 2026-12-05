/**
 * 合成配方表 — a PRESET, FINITE recipe table over structured events Alma
 * already records. No background agent, no continuous analysis: slots are
 * filled only from what a thread's own data shows (reference links, completed
 * tool calls, written files, attachments), evaluation runs once at the end of
 * a turn, and NOTHING calls an LLM until the user explicitly clicks 提取 —
 * extraction just prefills a composer message that references the filled
 * materials and invokes the alchemy skill.
 */
import { databaseService } from '../database-sqlite';
import type { ChatMessage, ChatThread } from '../database-schema';
import { formatMessageUri, formatReferenceUri, sanitizeReferenceLabel } from '../../shared/lib/references/core';
import { clip } from './registry';
import { uiMessageText } from './messageText';

// ---------------------------------------------------------------------------
// Signals: the structured facts a thread exposes, computed in one cheap pass.
// ---------------------------------------------------------------------------

export interface ThreadSignals {
    threadId: string;
    userTurns: number;
    /** Completed built-in tool names (Write, Edit, Bash, …). */
    toolNames: Set<string>;
    /** Completed MCP tool calls (name contains the server separator or is dynamic). */
    mcpToolNames: Set<string>;
    /** Files written/edited by tools. */
    filesWritten: string[];
    /** User-supplied attachments (file parts / path mentions in user messages). */
    attachments: string[];
    /** Reference kinds mentioned anywhere in the thread (from reference_links). */
    refKinds: Set<string>;
    /** Snippet/prompt refs = captured rules/materials. */
    hasRulesRef: boolean;
    /** The user corrected/refined across several turns. */
    corrections: number;
    /** Anchor ids of the user turns, in order (for extraction sources). */
    userAnchors: Array<{ id: string; slotId: string; text: string }>;
}

const CORRECTION_HINTS = /(不对|不是|重新|再改|改成|应该是|换成|按照|注意|修正|错了|not right|instead|actually|redo|change it|should be)/i;

function isCompletedToolPart(part: Record<string, unknown>): boolean {
    const state = typeof part.state === 'string' ? part.state : '';
    return state === 'done' || state === 'output-available';
}

export function computeThreadSignals(threadId: string): ThreadSignals | null {
    const thread = databaseService.getThreadWithMessages(threadId);
    if (!thread) return null;
    const signals: ThreadSignals = {
        threadId,
        userTurns: 0,
        toolNames: new Set(),
        mcpToolNames: new Set(),
        filesWritten: [],
        attachments: [],
        refKinds: new Set(),
        hasRulesRef: false,
        corrections: 0,
        userAnchors: [],
    };
    for (const m of thread.messages as ChatMessage[]) {
        const role = m.message.role;
        if (role === 'user') {
            signals.userTurns += 1;
            const text = uiMessageText(m.message);
            signals.userAnchors.push({ id: m.id, slotId: m.slotId || m.id, text: clip(text, 60) });
            if (signals.userTurns > 1 && CORRECTION_HINTS.test(text)) signals.corrections += 1;
            for (const part of (m.message.parts || []) as Array<Record<string, unknown>>) {
                if (part.type === 'file' && typeof part.filename === 'string') signals.attachments.push(part.filename);
            }
            continue;
        }
        if (role !== 'assistant') continue;
        for (const part of (m.message.parts || []) as Array<Record<string, unknown>>) {
            const type = typeof part.type === 'string' ? (part.type as string) : '';
            if (type === 'dynamic-tool' && isCompletedToolPart(part)) {
                signals.mcpToolNames.add(String(part.toolName ?? 'tool'));
                continue;
            }
            if (!type.startsWith('tool-') || !isCompletedToolPart(part)) continue;
            const name = type.slice('tool-'.length);
            if (name.includes('__')) signals.mcpToolNames.add(name);
            else signals.toolNames.add(name);
            if (name === 'Write' || name === 'Edit') {
                const input = part.input as { file_path?: unknown } | undefined;
                if (input && typeof input.file_path === 'string') signals.filesWritten.push(input.file_path);
            }
        }
    }
    signals.filesWritten = Array.from(new Set(signals.filesWritten));
    for (const link of databaseService.getReferenceLinksForThread(threadId)) {
        signals.refKinds.add(link.to_kind);
        if (link.to_kind === 'prompt' || link.to_kind === 'snippet') signals.hasRulesRef = true;
    }
    return signals;
}

// ---------------------------------------------------------------------------
// The recipe table (preset and finite).
// ---------------------------------------------------------------------------

export interface RecipeSlotState {
    key: string;
    label: string;
    filled: boolean;
}

export interface Recipe {
    id: string;
    title: string;
    description: string;
    slots: Array<{ key: string; label: string; filled: (s: ThreadSignals) => boolean }>;
}

export const RECIPES: Recipe[] = [
    {
        id: 'repeatable-doc-task',
        title: '可重复的文档/报表任务',
        description: '输入材料 + 多轮口径修正 + 成功产出 —— 可以提取成一个下次直接运行的任务。',
        slots: [
            { key: 'input', label: '输入材料（附件或文件引用）', filled: s => s.attachments.length > 0 || s.refKinds.has('file') },
            { key: 'rules', label: '统计/格式口径（修正轮次或规则引用）', filled: s => s.corrections >= 2 || s.hasRulesRef },
            { key: 'toolchain', label: '成功的工具链', filled: s => s.toolNames.size > 0 || s.mcpToolNames.size > 0 },
            { key: 'output', label: '最终产出（写出的文件）', filled: s => s.filesWritten.length > 0 },
        ],
    },
    {
        id: 'mcp-pipeline',
        title: '固定的 MCP 处理流程',
        description: '外部工具（MCP）+ 固定格式产出 —— 可以提取成放入新材料即可复跑的流程。',
        slots: [
            { key: 'material', label: '输入材料', filled: s => s.attachments.length > 0 || s.refKinds.has('file') || s.refKinds.has('snippet') },
            { key: 'mcp', label: '成功的 MCP 工具调用', filled: s => s.mcpToolNames.size > 0 },
            { key: 'output', label: '固定格式产出', filled: s => s.filesWritten.length > 0 },
        ],
    },
    {
        id: 'thread-to-workflow',
        title: '把这次对话提炼成工作流',
        description: '这条线程已经跑通了一件多步骤的事 —— 可以提炼成 Skill/工作流，下次一句话复用。',
        slots: [
            { key: 'depth', label: '足够的来回打磨（≥5 个用户回合）', filled: s => s.userTurns >= 5 },
            { key: 'work', label: '实际产出（文件或多种工具）', filled: s => s.filesWritten.length > 0 || s.toolNames.size + s.mcpToolNames.size >= 3 },
            { key: 'materials', label: '沉淀的材料（引用过的对象）', filled: s => s.refKinds.size > 0 },
        ],
    },
];

export interface ReadyRecipe {
    id: string;
    title: string;
    description: string;
    slots: RecipeSlotState[];
    extractPrompt: string;
}

export type RecipeStateMap = Record<string, 'notified' | 'dismissed' | 'extracted'>;

function buildExtractPrompt(recipe: Recipe, signals: ThreadSignals, thread: ChatThread): string {
    const materials: string[] = [];
    materials.push(`- 本次会话 @[${sanitizeReferenceLabel(thread.title)}](${formatReferenceUri('thread', signals.threadId)})`);
    for (const a of signals.userAnchors.slice(0, 4)) {
        materials.push(`- 关键回合 @[${sanitizeReferenceLabel(clip(a.text, 30) || '用户消息')}](${formatMessageUri(signals.threadId, a.slotId)})`);
    }
    if (signals.filesWritten.length) materials.push(`- 产出文件: ${signals.filesWritten.slice(0, 5).join(', ')}`);
    if (signals.mcpToolNames.size) materials.push(`- 用到的 MCP 工具: ${Array.from(signals.mcpToolNames).slice(0, 6).join(', ')}`);
    if (signals.toolNames.size) materials.push(`- 用到的工具: ${Array.from(signals.toolNames).slice(0, 8).join(', ')}`);
    return [
        `请把这条线程里已经跑通的「${recipe.title}」提取成一个可复用、可追溯的对象（用 alchemy 炼丹炉技能）。`,
        '',
        '材料：',
        ...materials,
        '',
        '要求：先读取上面引用的回合还原口径与流程；选择最合适的形态（Skill / 定时任务 / Agent / 计划模板）并直接创建；名字用中文、贴合任务；创建完成后给出对象的 alma:// 引用,并说明下次如何一句话使用。',
    ].join('\n');
}

/**
 * Evaluate all recipes for a thread.
 * - `fresh`: fully filled AND never surfaced — the ones a turn-end broadcast announces.
 * - `open`: fully filled and not dismissed/extracted (includes already-notified) —
 *   what the banner shows when a thread is (re)opened.
 */
export function evaluateRecipes(threadId: string): {
    fresh: ReadyRecipe[];
    open: ReadyRecipe[];
    all: Array<{ id: string; title: string; slots: RecipeSlotState[] }>;
} {
    const signals = computeThreadSignals(threadId);
    const thread = databaseService.getThreadById(threadId);
    if (!signals || !thread) return { fresh: [], open: [], all: [] };
    const state = ((thread.metadata as Record<string, unknown> | null)?.recipeState ?? {}) as RecipeStateMap;
    const fresh: ReadyRecipe[] = [];
    const open: ReadyRecipe[] = [];
    const all: Array<{ id: string; title: string; slots: RecipeSlotState[] }> = [];
    for (const recipe of RECIPES) {
        const slots = recipe.slots.map(s => ({ key: s.key, label: s.label, filled: s.filled(signals) }));
        all.push({ id: recipe.id, title: recipe.title, slots });
        if (!slots.every(s => s.filled)) continue;
        const ready: ReadyRecipe = {
            id: recipe.id,
            title: recipe.title,
            description: recipe.description,
            slots,
            extractPrompt: buildExtractPrompt(recipe, signals, thread),
        };
        if (state[recipe.id] === 'dismissed' || state[recipe.id] === 'extracted') continue;
        open.push(ready);
        if (!state[recipe.id]) fresh.push(ready);
    }
    return { fresh, open, all };
}

export function markRecipeState(threadId: string, recipeId: string, value: 'notified' | 'dismissed' | 'extracted'): void {
    const thread = databaseService.getThreadById(threadId);
    if (!thread) return;
    const metadata = { ...((thread.metadata as Record<string, unknown> | null) ?? {}) };
    const state = { ...((metadata.recipeState as RecipeStateMap | undefined) ?? {}) };
    state[recipeId] = value;
    metadata.recipeState = state;
    databaseService.updateThread(threadId, { metadata } as never, { skipUpdatedAt: true });
}

// ---------------------------------------------------------------------------
// Turn-end trigger (event-driven; nothing runs between turns).
// ---------------------------------------------------------------------------

const pendingEval = new Set<string>();

/**
 * Called from the thread_generating(false) broadcast choke point. Debounced
 * per thread via a microtask set; failures are swallowed (recipes are a hint,
 * never a hazard). Broadcasts at most one `recipe_ready` per (thread, recipe)
 * lifetime — the notified state persists in thread metadata.
 */
export function scheduleRecipeEvaluation(threadId: string, broadcast: (type: string, data: unknown) => void): void {
    if (pendingEval.has(threadId)) return;
    pendingEval.add(threadId);
    setTimeout(() => {
        pendingEval.delete(threadId);
        runRecipeEvaluation(threadId, broadcast);
    }, 250);
}

/**
 * The evaluation scheduleRecipeEvaluation's timer runs. go-bridge(recipes):
 * the Go server runs it (server-go/internal/refs/recipes.go) and hands it
 * back here (threads-rt `recipes-eval`) for a thread it cannot read exactly.
 */
export function runRecipeEvaluation(threadId: string, broadcast: (type: string, data: unknown) => void): void {
    try {
        const { fresh } = evaluateRecipes(threadId);
        for (const recipe of fresh) {
            markRecipeState(threadId, recipe.id, 'notified');
            broadcast('recipe_ready', { threadId, recipe });
        }
    } catch (err) {
        console.warn('[Recipes] evaluation failed:', err instanceof Error ? err.message : err);
    }
}

/**
 * go-bridge(recipes): with the Go server's URL (ALMA_GO_RECIPES_URL), the
 * turn end goes there, which debounces and evaluates as
 * scheduleRecipeEvaluation does; `local` (the Node scheduler) otherwise.
 */
export function recipeTurnEnd(goUrl: string, post: (base: string, path: string, body: unknown) => Promise<unknown>, threadId: string, local: () => void): void {
    if (!goUrl) return local();
    void post(goUrl, '/__alma_go/recipes-node', { op: 'turn-end', threadId }).catch(err => {
        console.warn('[Recipes] schedule failed:', err instanceof Error ? err.message : err);
    });
}
