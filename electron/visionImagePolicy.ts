import { ATTACHMENT_NOTE_PREFIX } from './services/turnAttachments';
import type { ModelMessage, UserContent } from 'ai';

interface ImageFilePartLike {
    type: 'file';
    mediaType?: string;
    filename?: string;
}

function isImageFilePart(part: unknown): part is ImageFilePartLike {
    if (!part || typeof part !== 'object') return false;
    const candidate = part as { type?: string; mediaType?: string };
    return candidate.type === 'file' && typeof candidate.mediaType === 'string' && candidate.mediaType.startsWith('image/');
}

/** The path an "[Attachment saved: … is at <path>. …]" note (turnAttachments.ts) gives, if `part` is one. */
function savedPathOf(part: unknown): string | undefined {
    const text = (part as { type?: string; text?: unknown })?.type === 'text' ? (part as { text?: unknown }).text : undefined;
    if (typeof text !== 'string' || !text.startsWith(ATTACHMENT_NOTE_PREFIX)) return undefined;
    return / is at (.+?)(?: \(on this workspace's host;|\. Open it with Read)/.exec(text)?.[1];
}

export function replaceImagesWithUnsupportedNotice(messages: ModelMessage[], modelId: string, visionInput?: boolean): ModelMessage[] {
    const capability = visionInput === false ? '不支持' : '未确认支持';
    return messages.map(message => {
        if (!message || message.role !== 'user' || !Array.isArray(message.content)) return message;
        let changed = false;
        const parts = message.content;
        const content: UserContent = parts.map((part, i) => {
            if (!isImageFilePart(part)) return part;
            changed = true;
            const label = part.filename ? `「${part.filename}」` : '';
            // The image itself is on disk (processFilePartsToText saved it and put
            // the note right after it): say so, so the model can hand the path on.
            const saved = savedPathOf(parts[i + 1]);
            const where = saved
                ? `图片文件已保存在 ${saved}：需要时可以用 Read 打开（如果支持），或把这个路径交给能看图的 agent（委托 herdr / dispatch 时写进任务正文）。`
                : '';
            return {
                type: 'text' as const,
                text: `[无法查看图片${label}：当前模型 ${modelId} ${capability}图片输入，且未配置视觉模型。${where}请不要猜测图片内容。]`,
            };
        });
        return changed ? { ...message, content } : message;
    });
}

const TOOL_IMAGE_NOTICE_UNSUPPORTED = '[image not loaded: the current model has no vision capability]';
const TOOL_IMAGE_NOTICE_UNCONFIRMED = '[image not loaded: the current model is not confirmed to support image input]';

/** Inline image blocks a user message or a tool result can carry, across AI SDK shapes. */
function isImageBlock(block: unknown): boolean {
    if (!block || typeof block !== 'object') return false;
    const candidate = block as { type?: unknown; mediaType?: unknown };
    if (candidate.type === 'image' || candidate.type === 'image-data' || candidate.type === 'image-url') return true;
    if (candidate.type === 'file' || candidate.type === 'file-data' || candidate.type === 'media') {
        return typeof candidate.mediaType === 'string' && candidate.mediaType.startsWith('image/');
    }
    return false;
}

/**
 * Last line before the request leaves: a model not confirmed to see images gets
 * no image block at all, wherever it came from.
 *
 * The per-producer gates (Read / Screenshot / browser via modelCanSeeImages)
 * do not cover every producer — MCP tools and ChromeRelay screenshots inline
 * images unconditionally, and the vision-model relay leaves user images
 * untouched when its model is unavailable. One image a text-only endpoint
 * rejects (Z.AI answers 400 code 1210) is replayed on every later turn, so the
 * thread never answers again. Tool-result images fail closed, same as
 * modelCanSeeImages: only an explicit `vision === true` lets them through
 * (a provider that cannot carry them inlines the base64 as text — PM-219).
 *
 * Images the user attached are different: they go out as standard image
 * parts, and a model is only "unconfirmed" because no catalog knows it — most
 * such models (custom / relay providers, new releases) do see images. Stripping
 * them made Alma blind on exactly those models (X: @fish2lab). So they reach a
 * model unless it is known not to see (`vision === false`); an endpoint that
 * refuses them takes the IMAGE_INPUT_REJECTED retry, which withholds them and
 * remembers the model.
 *
 * Returns the same array instance when nothing was stripped.
 */
export function stripImagesForNonVisionModel(messages: ModelMessage[], visionInput: boolean | undefined): ModelMessage[] {
    if (visionInput === true) return messages;
    const keepUserImages = visionInput === undefined;
    const notice = visionInput === false ? TOOL_IMAGE_NOTICE_UNSUPPORTED : TOOL_IMAGE_NOTICE_UNCONFIRMED;
    let stripped = 0;

    const next = messages.map(message => {
        if (!message || !Array.isArray(message.content)) return message;

        if (message.role === 'user') {
            if (keepUserImages) return message;
            let changed = false;
            const content = message.content.map(part => {
                if (!isImageBlock(part)) return part;
                changed = true;
                stripped++;
                return { type: 'text' as const, text: notice };
            });
            return changed ? ({ ...message, content } as ModelMessage) : message;
        }

        if (message.role !== 'tool') return message;
        let messageChanged = false;
        const content = message.content.map(part => {
            const output = (part as { output?: { type?: unknown; value?: unknown } }).output;
            if (!output || output.type !== 'content' || !Array.isArray(output.value)) return part;
            let outputChanged = false;
            const value = output.value.map((block: unknown) => {
                if (!isImageBlock(block)) return block;
                outputChanged = true;
                stripped++;
                return { type: 'text' as const, text: notice };
            });
            if (!outputChanged) return part;
            messageChanged = true;
            return { ...(part as object), output: { ...output, value } };
        });
        return messageChanged ? ({ ...message, content } as ModelMessage) : message;
    });

    if (stripped === 0) return messages;
    console.warn(`[visionImagePolicy] stripped ${stripped} image block(s) bound for a model without confirmed vision (vision=${String(visionInput)})`);
    return next;
}

/** Whether any user message or tool result in `messages` still carries an inline image. */
export function messagesContainImages(messages: ModelMessage[]): boolean {
    for (const message of messages) {
        if (!message || !Array.isArray(message.content)) continue;
        if (message.role === 'user' && message.content.some(isImageBlock)) return true;
        if (message.role !== 'tool') continue;
        for (const part of message.content) {
            const output = (part as { output?: { type?: unknown; value?: unknown } }).output;
            if (output?.type === 'content' && Array.isArray(output.value) && output.value.some(isImageBlock)) return true;
        }
    }
    return false;
}

/** Sentinel the generation loop retries on, with images withheld from the model. */
export const IMAGE_INPUT_REJECTED = 'IMAGE_INPUT_REJECTED';

/**
 * Does a provider error read as "this endpoint does not take image input"?
 * Only consulted when the failed request actually carried images, so a loose
 * match costs at most one image-free retry. Z.AI's text-only GLM endpoints
 * answer an image block with HTTP 400 code 1210 (invalid parameter) and no
 * mention of images at all, hence the bare code.
 */
export function isImageInputRejection(errorText: string): boolean {
    if (!errorText) return false;
    if (/\b1210\b/.test(errorText)) return true;
    return /image|vision|multi-?modal|content\.?type|图片|图像|视觉/i.test(errorText);
}
