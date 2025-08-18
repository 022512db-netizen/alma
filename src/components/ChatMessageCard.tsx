import type { ChatMessage, ChatThreadWithMessages } from '@/lib/chatApi';
import { Message, MessageContent } from '@/components/ai-elements/message';
import { Response } from '@/components/ai-elements/response';
import { Reasoning, ReasoningContent, ReasoningTrigger } from '@/components/ai-elements/reasoning';

function ChatMessageContent({ message }: { message: ChatMessage }) {
    return (
        <Message from={message.message.role} key={message.id}>
            <MessageContent
                style={{
                    backgroundColor: message.message.role === 'assistant' ? 'transparent' : undefined,
                }}
            >
                {message.message.parts?.map((part, i) => {
                    switch (part.type) {
                        case 'text':
                            return <Response key={`${message.id}-${i}`}>{part.text}</Response>;
                        case 'reasoning':
                            return (
                                <Reasoning key={`${message.id}-${i}`} isStreaming={part.state === 'streaming'} duration={message.metadata.reasoningDuration}>
                                    <ReasoningTrigger />
                                    <ReasoningContent className="border-l-2 border-gray-300 pl-4">{part.text}</ReasoningContent>
                                </Reasoning>
                            );
                        case 'file':
                            if (part.mediaType.includes('image')) {
                                return <img key={`${message.id}-${i}`} src={part.url} alt="Image" className="max-w-full max-h-64 rounded-lg border mt-2" />;
                            }
                            return <div key={`${message.id}-${i}`}>Unsupported file type: {part.mediaType}</div>;
                        default:
                            return null;
                    }
                })}
            </MessageContent>
        </Message>
    );
}

interface ChatMessageProps {
    currentThread: ChatThreadWithMessages;
    message: ChatMessage;
    isLoading: boolean;
}

export function ChatMessageCard({ message }: ChatMessageProps) {
    return (
        <div className={`flex ${message.message.role === 'user' ? 'justify-end' : 'justify-start'}`}>
            <ChatMessageContent message={message} />
        </div>
    );
}
