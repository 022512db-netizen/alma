import { memo } from 'react';
import type { ChatMessage } from '@/types/chat';
import { Message, MessageContent } from '@/components/ai-elements/message';
import { Response } from '@/components/ai-elements/response';
import { format } from 'date-fns';

interface ExportMessageProps {
    message: ChatMessage;
    showTimestamp?: boolean;
}

// Type guard for text parts
function isTextPart(part: unknown): part is { type: 'text'; text: string } {
    return typeof part === 'object' && part !== null && (part as { type?: string }).type === 'text';
}

// Type guard for file/image parts
function isFilePart(part: unknown): part is { type: 'file'; url: string; mediaType: string } {
    return typeof part === 'object' && part !== null && (part as { type?: string }).type === 'file';
}

// Extract text content from message parts
function extractTextContent(message: ChatMessage): string {
    const parts = message.message.parts;
    if (!parts || parts.length === 0) {
        return '';
    }

    return parts
        .filter(isTextPart)
        .map(part => part.text)
        .join('\n\n');
}

// Extract image URLs from message parts
function extractImages(message: ChatMessage): string[] {
    const parts = message.message.parts;
    if (!parts) return [];

    return parts
        .filter(isFilePart)
        .filter(part => part.mediaType?.includes('image'))
        .map(part => part.url);
}

export const ExportMessage = memo(function ExportMessage({ message, showTimestamp = false }: ExportMessageProps) {
    const textContent = extractTextContent(message);
    const images = extractImages(message);
    const timestamp = message.createdAt || message.timestamp;

    return (
        <div data-export-message>
            {/* Timestamp above message if enabled */}
            {showTimestamp && timestamp && <div className="text-xs text-muted-foreground mb-1 px-1">{format(new Date(timestamp), 'yyyy-MM-dd HH:mm')}</div>}

            {/* Use the same Message and MessageContent components as ChatMessageCard */}
            <Message from={message.message.role}>
                <MessageContent>
                    {/* Images */}
                    {images.length > 0 && (
                        <div className="flex flex-wrap gap-2 mb-2">
                            {images.map((url, index) => (
                                <img key={index} src={url} alt={`Attachment ${index + 1}`} className="max-w-full max-h-64 rounded-lg" />
                            ))}
                        </div>
                    )}

                    {/* Text content using the same Response component */}
                    {textContent && <Response>{textContent}</Response>}
                </MessageContent>
            </Message>
        </div>
    );
});
