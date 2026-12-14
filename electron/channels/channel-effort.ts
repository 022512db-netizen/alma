import type { ReasoningEffort } from '../database-schema';

/**
 * A chat channel's own thinking effort (Settings → Channels → <channel> →
 * Reasoning effort). The bridges send only a model with each turn, so a
 * Telegram / Feishu / Discord chat ran on the thread's stored effort with no
 * way to pick one (Discord: SleepyJoe). The server fills the turn's effort
 * from the channel's setting when the bridge sent none; empty keeps the
 * thread's own.
 */
const CHANNEL_SECTION_BY_SOURCE: Record<string, string> = {
    telegram: 'telegram',
    'telegram-group': 'telegram',
    discord: 'discord',
    feishu: 'feishu',
    lark: 'lark',
    weixin: 'weixin',
    raft: 'raft',
};

const EFFORTS: ReadonlySet<string> = new Set(['off', 'low', 'medium', 'high', 'xhigh', 'max', 'ultra', 'persistent']);

/** `settings` is the parsed settings object, or a getter for it (read only for a channel's turn). */
export function channelReasoningEffort(source: unknown, settings: unknown | (() => unknown)): ReasoningEffort | undefined {
    if (typeof source !== 'string') return undefined;
    const section = CHANNEL_SECTION_BY_SOURCE[source];
    if (!section) return undefined;
    if (typeof settings === 'function') {
        try {
            settings = (settings as () => unknown)();
        } catch {
            return undefined;
        }
    }
    if (!settings || typeof settings !== 'object') return undefined;
    const v = (settings as Record<string, { reasoningEffort?: unknown } | undefined>)[section]?.reasoningEffort;
    return typeof v === 'string' && EFFORTS.has(v) ? (v as ReasoningEffort) : undefined;
}
