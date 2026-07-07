// Intent-based summary for a group of consecutive tool calls.
//
// Reverse-engineered and re-implemented from Tencent CodeBuddy / WorkBuddy's
// "metaFold" engine: a *deterministic*, i18n-driven summariser that turns a run
// of tool calls into a short human phrase (e.g. "Review MEMORY.md",
// "Read files & run checks: MEMORY.md"). No LLM involved — this is the instant
// placeholder + offline fallback layer. The model-generated title (when
// available) is layered on top in the UI.

/** Coarse action category ("verb bucket") a tool belongs to. */
export type GroupKey = 'read' | 'search' | 'research' | 'modify' | 'command' | 'diagnostics' | 'plan' | 'collab' | 'external' | 'other';

/** Aggregate status of a group. No "failed" — failed tools count as done. */
export type SummaryStatus = 'waiting' | 'running' | 'cancelled' | 'success';

/** Descriptor for a canonical tool, driving categorisation + object extraction. */
export interface ToolDescriptor {
    /** Internal canonical id (not shown to users). */
    canonical: string;
    /** Fine-grained category (used for distinct-category counting + waiting detection). */
    category: string;
    /** Coarse verb bucket used for grouping / phrasing. */
    group: GroupKey;
    /** i18n key for the imperative action verb ("Read", "Edit"…). */
    actionKey: string;
    /** Ordered arg field names to pull the display object from (first non-empty wins). */
    objectFields: string[];
    /** i18n key used when no object could be extracted ("Review files"…). */
    noObjectKey: string;
}

/** A single tool call normalised out of whatever the UI layer holds. */
export interface NormalizedToolCall {
    /** Raw tool name as it appears in the message (e.g. "Read", "Bash", "mcp__x__y"). */
    name: string;
    /** Tool arguments object (AI SDK v5 `input`). */
    input?: unknown;
    /** AI SDK v5 tool part `state` (e.g. "output-available", "approval-requested"). */
    state?: string;
}

/** One tool call reduced to just what the summariser needs. */
export interface ToolAtom {
    toolName: string;
    category: string;
    group: GroupKey;
    actionKey: string;
    /** Compressed display object (basename / domain / truncated), if any. */
    object?: string;
    noObjectKey: string;
    status: SummaryStatus;
}

/** The chosen phrasing shape. Rendered to a string via `renderToolGroupSummary`. */
export type SummaryDecision =
    | { kind: 'fallback' }
    | { kind: 'waiting'; object?: string; category: string }
    | { kind: 'single'; actionKey: string; object?: string; noObjectKey: string }
    | { kind: 'group'; group: GroupKey; topic?: string }
    | { kind: 'multiStage'; groups: GroupKey[]; topic: string }
    | { kind: 'categoryCount'; count: number };

export interface ToolGroupSummary {
    decision: SummaryDecision;
    status: SummaryStatus;
    /** True when no useful intent could be derived → caller shows count fallback. */
    isFallback: boolean;
}

export interface ComputeSummaryCtx {
    /** Whether the owning assistant message is still streaming. */
    isStreaming?: boolean;
    /** Adjacent assistant body text, used to derive a topic when tools have no object. */
    adjacentText?: string;
}

/** Minimal translate signature so this module stays framework-agnostic. */
export type TranslateFn = (key: string, params?: Record<string, string | number>) => string;

/** Localized model-generated group title (mirrors the persisted DB shape). */
export interface ToolGroupSummaryText {
    en: string;
    zh: string;
    ja: string;
}

/** Supported UI locales for the group title. */
export type ToolGroupLocale = keyof ToolGroupSummaryText;
