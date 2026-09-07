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

export function replaceImagesWithUnsupportedNotice(messages: ModelMessage[], modelId: string, visionInput?: boolean): ModelMessage[] {
    const capability = visionInput === false ? '不支持' : '未确认支持';
    return messages.map(message => {
        if (!message || message.role !== 'user' || !Array.isArray(message.content)) return message;
        let changed = false;
        const content: UserContent = message.content.map(part => {
            if (!isImageFilePart(part)) return part;
            changed = true;
            const label = part.filename ? `「${part.filename}」` : '';
            return {
                type: 'text' as const,
                text: `[无法查看图片${label}：当前模型 ${modelId} ${capability}图片输入，且未配置视觉模型。请不要猜测图片内容。]`,
            };
        });
        return changed ? { ...message, content } : message;
    });
}
