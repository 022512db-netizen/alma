import { ALMA_NOTIFICATION_CLOSE, ALMA_NOTIFICATION_OPEN } from '../alma-notification-channel';

const SILENT_REPLY_RE = /^[\s"'`*_~([（【]*(?:NO_REPLY|SILENT_REPLY)[\s"'`*_~)\]）】。.]*$/i;

const CHANNEL_SOURCES: Record<string, true> = {
    feishu: true,
    lark: true,
    telegram: true,
    'telegram-group': true,
    discord: true,
    weixin: true,
    dingtalk: true,
    raft: true,
};

/**
 * Whether `text` is an explicit intentional-silence sentinel (`NO_REPLY` or
 * `SILENT_REPLY`, optionally wrapped in quotes, brackets, or light markdown)
 * that channel bridges must suppress instead of posting.
 */
export function isSilentReply(text: string | null | undefined): boolean {
    if (typeof text !== 'string') return false;
    const trimmed = text.trim();
    if (!trimmed) return false;
    return SILENT_REPLY_RE.test(trimmed);
}

/**
 * Whether a `generation_error` message came from `LLM_EMPTY_STREAM` exhaustion
 * (suppressed in group chats so routine chatter never triggers error spam).
 */
export function isEmptyStreamError(rawError: string | null | undefined): boolean {
    if (typeof rawError !== 'string') return false;
    const lower = rawError.trim().toLowerCase();
    if (!lower) return false;
    return lower.includes('llm_empty_stream') || lower.includes('llm returned empty response');
}

/**
 * Whether a turn `source` originates from an external messaging channel bridge
 * where the model may intentionally stay silent.
 */
export function isChannelSource(source: string | null | undefined): boolean {
    return typeof source === 'string' && Object.prototype.hasOwnProperty.call(CHANNEL_SOURCES, source);
}

function hasClosedNotificationTag(text: string | null | undefined): boolean {
    if (typeof text !== 'string') return false;
    const openIdx = text.indexOf(ALMA_NOTIFICATION_OPEN);
    if (openIdx === -1) return false;
    return text.indexOf(ALMA_NOTIFICATION_CLOSE, openIdx + ALMA_NOTIFICATION_OPEN.length) !== -1;
}

/**
 * Whether a channel turn ended cleanly (`finishReason === 'stop'`) after
 * emitting only a stripped `<alma_notification>` block and no visible reply
 * text. That is intentional voluntary silence, not an upstream
 * `LLM_EMPTY_STREAM` failure.
 */
export function isSilentNotificationOnlyTurn(params: {
    finishReason?: string | null;
    outputTokens?: number | null;
    rawStepText?: string | null;
    notificationOverview?: string | null;
    isChannel: boolean;
}): boolean {
    if (!params.isChannel) return false;
    if (params.finishReason !== 'stop') return false;
    if (!params.notificationOverview && !hasClosedNotificationTag(params.rawStepText)) return false;
    if (typeof params.outputTokens === 'number' && params.outputTokens === 0) return false;
    return true;
}
