export interface BridgeDeltaPart {
    type?: string;
    text?: string;
    toolName?: string;
    toolInvocation?: { toolName?: string };
}

export interface BridgeMessageDelta {
    type?: string;
    partType?: string;
    text?: string;
    textDelta?: string;
    part?: BridgeDeltaPart;
}

export function isBridgeRecord(value: unknown): value is Record<string, unknown> {
    return typeof value === 'object' && value !== null && !Array.isArray(value);
}

/** Decode delivery fields without coercing malformed text into chat output. */
export function toBridgeMessageDelta(value: unknown): BridgeMessageDelta | null {
    if (!isBridgeRecord(value)) return null;
    const part = isBridgeRecord(value.part) ? value.part : undefined;
    const toolInvocation = part && isBridgeRecord(part.toolInvocation) ? part.toolInvocation : undefined;
    return {
        type: typeof value.type === 'string' ? value.type : undefined,
        partType: typeof value.partType === 'string' ? value.partType : undefined,
        text: typeof value.text === 'string' ? value.text : undefined,
        textDelta: typeof value.textDelta === 'string' ? value.textDelta : undefined,
        part: part
            ? {
                  type: typeof part.type === 'string' ? part.type : undefined,
                  text: typeof part.text === 'string' ? part.text : undefined,
                  toolName: typeof part.toolName === 'string' ? part.toolName : undefined,
                  toolInvocation: toolInvocation ? { toolName: typeof toolInvocation.toolName === 'string' ? toolInvocation.toolName : undefined } : undefined,
              }
            : undefined,
    };
}

/**
 * One short line for posting a generation error into a chat. The raw error can
 * carry stacks and request dumps; a chat only needs the first line.
 */
export function summarizeBridgeError(raw: string | undefined, max = 300): string {
    const firstLine = (raw || '').split('\n').find(l => l.trim()) || '';
    const cleaned = firstLine
        .trim()
        .replace(/^(Error:\s*)+/i, '')
        .trim();
    if (!cleaned) return 'Generation failed';
    return cleaned.length > max ? `${cleaned.slice(0, max)}…` : cleaned;
}

/**
 * A bot's reply is the assistant's whole text. A turn's first row reaches the
 * bridge as a full frame (message_added) that already carries the first text
 * chunk — the server diffs every later delta against that row, so the deltas
 * never repeat it. A reply built from deltas alone lost its opening words
 * ("Short answer" → "answer"). `countedText` is, per assistant message, the
 * text already counted into `accumulatedText`, so a frame repeated for a
 * message (a retry or a continuation re-announcing it) adds only what is new.
 */
export interface BridgeReplyText {
    accumulatedText: string;
    countedText?: Map<string, string>;
}

function isReplyTextPartType(type: string | undefined): boolean {
    return type === 'text' || type === 'output_text';
}

/** The reply text one delta carries ('' when it carries none). */
export function bridgeDeltaText(delta: BridgeMessageDelta): string {
    if (delta.type === 'text_append' && isReplyTextPartType(delta.partType)) return delta.text ?? '';
    if (delta.type === 'text-delta') return delta.textDelta ?? '';
    // part_add carries a new text part with its first chunk; later chunks come as text_append.
    if (delta.type === 'part_add' && isReplyTextPartType(delta.part?.type)) return delta.part?.text ?? '';
    return '';
}

/** A delta's text, appended to the reply. */
export function addBridgeDeltaText(gen: BridgeReplyText, messageId: string | undefined, delta: BridgeMessageDelta): void {
    const text = bridgeDeltaText(delta);
    if (!text) return;
    gen.accumulatedText += text;
    if (messageId) {
        gen.countedText ??= new Map();
        gen.countedText.set(messageId, (gen.countedText.get(messageId) ?? '') + text);
    }
}

/** The text parts of a full message, joined as their deltas would have been. */
export function bridgeFrameText(message: unknown): string {
    if (!isBridgeRecord(message) || !Array.isArray(message.parts)) return '';
    let text = '';
    for (const part of message.parts) {
        if (isBridgeRecord(part) && typeof part.type === 'string' && isReplyTextPartType(part.type) && typeof part.text === 'string') text += part.text;
    }
    return text;
}

/**
 * A full-message frame (message_added's data: the stored row, `{id, message}`):
 * an assistant message's text that is not yet counted joins the reply.
 */
export function addBridgeFrameText(gen: BridgeReplyText, row: unknown): void {
    if (!isBridgeRecord(row) || typeof row.id !== 'string' || !isBridgeRecord(row.message) || row.message.role !== 'assistant') return;
    const text = bridgeFrameText(row.message);
    gen.countedText ??= new Map();
    const counted = gen.countedText.get(row.id) ?? '';
    // A frame older than what the deltas already brought adds nothing.
    if (text.length <= counted.length || !text.startsWith(counted)) return;
    gen.accumulatedText += text.slice(counted.length);
    gen.countedText.set(row.id, text);
}
