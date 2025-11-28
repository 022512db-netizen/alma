import type { ChatMessage, ChatThreadWithMessages } from '@/services';
import { Message, MessageContent } from '@/components/ai-elements/message';
import { Response } from '@/components/ai-elements/response';
import { Reasoning, ReasoningContent, ReasoningTrigger } from '@/components/ai-elements/reasoning';
import { Button } from '@/components/ui/button';
import { Copy, RotateCcw, Pencil, MoreHorizontal, Check, FileIcon, FileTextIcon, DownloadIcon, GitBranch, Trash2 } from 'lucide-react';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { FileUIPart, ReasoningUIPart, TextUIPart } from 'ai';
import { useI18n } from '@/hooks';

function isRecord(value: unknown): value is Record<string, unknown> {
    return typeof value === 'object' && value !== null;
}

function isTextPart(part: unknown): part is TextUIPart {
    return isRecord(part) && part.type === 'text';
}

function isFilePart(part: unknown): part is FileUIPart {
    return isRecord(part) && part.type === 'file';
}

function isReasoningPart(part: unknown): part is ReasoningUIPart {
    return isRecord(part) && part.type === 'reasoning';
}

type MenuPosition = {
    top: number;
    left?: number;
    right?: number;
};

const hiddenMenuPosition: MenuPosition = { top: -9999, left: -9999 };

function ChatMessageContent({ message, isLoading }: { message: ChatMessage; isLoading: boolean }) {
    // Check if this is the last message and if it's streaming
    const isStreaming = isLoading && message.message.role === 'assistant';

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
                            return message.message.role === 'user' ? (
                                <div key={`${message.id}-${i}`} className="whitespace-pre-wrap break-words">
                                    {part.text}
                                </div>
                            ) : (
                                <Response key={`${message.id}-${i}`} isStreaming={isStreaming} shikiTheme={['github-light', 'github-dark']}>
                                    {part.text}
                                </Response>
                            );
                        case 'reasoning':
                            return (
                                <Reasoning key={`${message.id}-${i}`} isStreaming={part.state === 'streaming'} duration={message.metadata.reasoningDuration}>
                                    <ReasoningTrigger />
                                    <ReasoningContent className="border-l-2 border-gray-300 pl-4">{part.text}</ReasoningContent>
                                </Reasoning>
                            );
                        case 'file':
                            if (part.mediaType.includes('image')) {
                                return (
                                    <img
                                        key={`${message.id}-${i}`}
                                        src={part.url}
                                        alt="Image"
                                        className="max-w-full max-h-64 rounded-lg border mt-2 cursor-pointer hover:opacity-90 transition-opacity"
                                        onClick={async () => {
                                            if (window.systemFile?.openInPreview) {
                                                try {
                                                    console.log('Attempting to open image:', part.url);
                                                    const result = await window.systemFile.openInPreview(part.url);
                                                    console.log('Open result:', result);
                                                } catch (error) {
                                                    console.error('Failed to open image:', error);
                                                }
                                            } else {
                                                console.error('systemFile API not available');
                                            }
                                        }}
                                    />
                                );
                            } else if (part.mediaType.startsWith('text/') || (part.mediaType === 'application/json' && part.url.startsWith('data:'))) {
                                // For text files, show content preview
                                let content = '';
                                try {
                                    const dataUrlParts = part.url.split(',');
                                    if (dataUrlParts.length === 2) {
                                        const mimeInfo = dataUrlParts[0];
                                        const data = dataUrlParts[1];

                                        if (mimeInfo.includes('base64')) {
                                            // Decode base64 content
                                            content = atob(data);
                                        } else {
                                            // Plain text content (URL encoded)
                                            content = decodeURIComponent(data);
                                        }
                                    }
                                } catch (error) {
                                    console.error('Failed to decode text file content:', error);
                                    content = 'Error reading file content';
                                }

                                const fileName = (part as FileUIPart).filename || 'text file';
                                return (
                                    <div key={`${message.id}-${i}`} className="mt-2 border rounded-lg p-3 bg-muted/30">
                                        <div className="flex items-center gap-2 mb-2">
                                            <FileTextIcon className="w-4 h-4" />
                                            <span className="text-sm font-medium">{fileName}</span>
                                        </div>
                                        <pre className="text-xs bg-background/50 p-2 rounded max-h-32 overflow-y-auto whitespace-pre-wrap">
                                            {content.length > 500 ? `${content.slice(0, 500)}...` : content}
                                        </pre>
                                    </div>
                                );
                            } else {
                                // For other files, show file card with download option
                                const fileName = (part as FileUIPart).filename || 'Unknown file';

                                return (
                                    <div key={`${message.id}-${i}`} className="mt-2 border rounded-lg p-3 bg-muted/30 max-w-sm">
                                        <div className="flex items-center gap-3">
                                            <div className="p-2 bg-background/50 rounded">
                                                <FileIcon className="w-5 h-5" />
                                            </div>
                                            <div className="flex-1 min-w-0">
                                                <div className="text-sm font-medium truncate">{fileName}</div>
                                            </div>
                                            {part.url.startsWith('data:') && (
                                                <Button
                                                    size="sm"
                                                    variant="ghost"
                                                    className="p-1 h-auto"
                                                    onClick={() => {
                                                        const link = document.createElement('a');
                                                        link.href = part.url;
                                                        link.download = fileName;
                                                        link.click();
                                                    }}
                                                    title="Download file"
                                                >
                                                    <DownloadIcon className="w-4 h-4" />
                                                </Button>
                                            )}
                                        </div>
                                    </div>
                                );
                            }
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
    selectedModel?: string;
    onEditRequest?: (payload: { text: string; messageId: string; fileParts: FileUIPart[] }) => void;
    onBranchRequest?: (messageId: string) => Promise<void> | void;
    isDeleting?: boolean;
}

export function ChatMessageCard({ currentThread, message, isLoading, selectedModel, onEditRequest, onBranchRequest, isDeleting = false }: ChatMessageProps) {
    // Determine if this message is currently streaming
    const isLastMessage = currentThread.messages && currentThread.messages[currentThread.messages.length - 1]?.id === message.id;
    const messageIsStreaming = isLoading && isLastMessage && message.message.role === 'assistant';
    const isUser = message.message.role === 'user';
    const { t } = useI18n();

    const plainText = (message.message.parts || [])
        .filter(isTextPart)
        .map(p => p.text)
        .join('\n\n');

    const canCopy = plainText.trim().length > 0;
    const canRegenerate = !isUser && Boolean(selectedModel || currentThread.model);

    // More menu state
    const [menuOpen, setMenuOpen] = useState(false);
    const [menuDirection, setMenuDirection] = useState<'up' | 'down'>('down');
    const menuRef = useRef<HTMLDivElement>(null);
    const anchorRef = useRef<HTMLDivElement>(null);
    const [menuPosition, setMenuPosition] = useState<MenuPosition>(hiddenMenuPosition);

    // Copy animation states
    const [copySuccess, setCopySuccess] = useState(false);
    const [copyMarkdownSuccess, setCopyMarkdownSuccess] = useState(false);
    const [copyPlainSuccess, setCopyPlainSuccess] = useState(false);
    const [branching, setBranching] = useState(false);
    const [branchSuccess, setBranchSuccess] = useState(false);
    useEffect(() => {
        const onDocClick = (e: MouseEvent) => {
            if (!menuRef.current) return;
            if (!menuRef.current.contains(e.target as Node)) {
                setMenuOpen(false);
            }
        };
        if (menuOpen) document.addEventListener('mousedown', onDocClick);
        return () => document.removeEventListener('mousedown', onDocClick);
    }, [menuOpen]);

    useLayoutEffect(() => {
        if (!menuOpen) {
            setMenuPosition(hiddenMenuPosition);
            return;
        }

        const updatePosition = () => {
            const anchorEl = anchorRef.current;
            if (!anchorEl) return;

            const rect = anchorEl.getBoundingClientRect();
            const menuHeight = menuRef.current?.offsetHeight ?? 180;
            const gap = 8;
            const spaceBelow = window.innerHeight - rect.bottom;
            const spaceAbove = rect.top;
            const shouldOpenUp = spaceBelow < menuHeight && spaceAbove > spaceBelow;
            const direction: 'up' | 'down' = shouldOpenUp ? 'up' : 'down';
            setMenuDirection(direction);

            const rawTop = direction === 'up' ? rect.top - menuHeight - gap : rect.bottom + gap;
            const minTop = gap;
            const maxTop = Math.max(gap, window.innerHeight - menuHeight - gap);
            const safeTop = Math.min(Math.max(rawTop, minTop), maxTop);

            if (isUser) {
                setMenuPosition({ top: safeTop, right: Math.max(gap, window.innerWidth - rect.right) });
            } else {
                setMenuPosition({ top: safeTop, left: Math.max(gap, rect.left) });
            }
        };

        updatePosition();
        window.addEventListener('resize', updatePosition);
        window.addEventListener('scroll', updatePosition, true);
        return () => {
            window.removeEventListener('resize', updatePosition);
            window.removeEventListener('scroll', updatePosition, true);
        };
    }, [menuOpen, isUser]);

    const markdownText = (message.message.parts || [])
        .map(p => {
            if (isTextPart(p)) return p.text;
            if (isFilePart(p)) return `![file](${p.url})`;
            if (isReasoningPart(p)) return `> ${p.text}`;
            return '';
        })
        .filter((s): s is string => s.length > 0)
        .join('\n\n');

    const markdownToPlain = (md: string) => {
        try {
            return md
                .replace(/```[\s\S]*?```/g, m => m.replace(/```/g, ''))
                .replace(/`([^`]+)`/g, '$1')
                .replace(/!\[[^\]]*\]\([^)]*\)/g, '')
                .replace(/\[([^\]]+)\]\(([^)]+)\)/g, '$1')
                .replace(/^>\s?/gm, '')
                .replace(/^#{1,6}\s*/gm, '')
                .replace(/[*_]{1,3}([^*_]+)[*_]{1,3}/g, '$1')
                .replace(/^-\s+/gm, '• ')
                .replace(/^(\d+)\.\s+/gm, '$1) ')
                .replace(/\r/g, '')
                .trim();
        } catch {
            return md;
        }
    };

    return (
        <div
            className={`relative flex min-w-0 ${isUser ? 'justify-end' : 'justify-start'} group/message ${
                isDeleting ? 'message-smoke-out pointer-events-none' : ''
            }`}
        >
            <ChatMessageContent message={message} isLoading={messageIsStreaming} />

            {/* Hover toolbar below the bubble */}
            <div
                className={`absolute -bottom-6 ${isUser ? 'right-2' : 'left-2'} transition-opacity duration-150 ${
                    menuOpen ? 'opacity-100 pointer-events-auto' : 'opacity-0 pointer-events-none group-hover/message:opacity-100'
                }`}
            >
                <div className="pointer-events-auto flex items-center gap-1 text-muted-foreground">
                    {canCopy && (
                        <Button
                            size="sm"
                            variant="ghost"
                            className={`h-6 px-1.5 transition-all duration-200 ${copySuccess ? 'text-green-600 dark:text-green-400 scale-110' : ''}`}
                            title={t('chat.messageMenu.copy')}
                            onClick={async e => {
                                e.stopPropagation();
                                try {
                                    await navigator.clipboard.writeText(plainText);
                                    setCopySuccess(true);
                                    setTimeout(() => setCopySuccess(false), 1500);
                                } catch (err) {
                                    console.error('Copy failed:', err);
                                }
                            }}
                        >
                            {copySuccess ? <Check className="w-3.5 h-3.5" /> : <Copy className="w-3.5 h-3.5" />}
                        </Button>
                    )}

                    {!isUser && (
                        <Button
                            size="sm"
                            variant="ghost"
                            className="h-6 px-1.5"
                            title={canRegenerate ? t('chat.messageMenu.regenerate') : t('chat.messageMenu.regenerateDisabled')}
                            disabled={!canRegenerate || messageIsStreaming}
                            onClick={async e => {
                                e.stopPropagation();
                                try {
                                    const model = selectedModel || currentThread.model;
                                    if (!model) return;

                                    // If currently generating, try to stop first
                                    await chatThreadManager.stopGeneration(currentThread.id).catch(() => {});

                                    // Build context up to the parent of this assistant message
                                    const depth = (message.metadata?.depth as number) ?? currentThread.messages.findIndex(m => m.id === message.id);
                                    const parentContext = currentThread.messages.slice(0, Math.max(0, depth)).map(m => m.message);

                                    await chatThreadManager.generateResponse(currentThread.id, model, parentContext, {
                                        retryOfMessageId: message.id,
                                    });
                                } catch (err) {
                                    console.error('Regenerate failed:', err);
                                }
                            }}
                        >
                            <RotateCcw className="w-3.5 h-3.5" />
                        </Button>
                    )}

                    {isUser && (
                        <Button
                            size="sm"
                            variant="ghost"
                            className="h-6 px-1.5"
                            title={t('common.edit')}
                            onClick={e => {
                                e.stopPropagation();
                                // Move user text content into input for editing
                                if (onEditRequest) {
                                    onEditRequest({
                                        text: plainText,
                                        messageId: message.id,
                                        fileParts: (message.message.parts || []).filter(isFilePart),
                                    });
                                }
                            }}
                        >
                            <Pencil className="w-3.5 h-3.5" />
                        </Button>
                    )}

                    {/* Version switcher: prev/index/next */}
                    {typeof message.metadata?.versionCount === 'number' && (message.metadata.versionCount as number) > 1 && (
                        <div className="flex items-center gap-0.5 ml-1 text-xs text-muted-foreground">
                            <Button
                                size="sm"
                                variant="ghost"
                                className="h-6 px-1.5"
                                title={t('chat.messageMenu.previousVersion')}
                                onClick={async e => {
                                    e.stopPropagation();
                                    try {
                                        await chatThreadManager.switchMessageVersion(message.id, 'prev');
                                    } catch (err) {
                                        console.error('Switch version failed:', err);
                                    }
                                }}
                            >
                                ‹
                            </Button>
                            <span className="tabular-nums w-10 text-center">
                                {(Number(message.metadata?.versionIndex) || 0) + 1}/{message.metadata?.versionCount}
                            </span>
                            <Button
                                size="sm"
                                variant="ghost"
                                className="h-6 px-1.5"
                                title={t('chat.messageMenu.nextVersion')}
                                onClick={async e => {
                                    e.stopPropagation();
                                    try {
                                        await chatThreadManager.switchMessageVersion(message.id, 'next');
                                    } catch (err) {
                                        console.error('Switch version failed:', err);
                                    }
                                }}
                            >
                                ›
                            </Button>
                        </div>
                    )}

                    <div className="relative" ref={anchorRef}>
                        <Button
                            size="sm"
                            variant="ghost"
                            className="h-6 px-1.5"
                            title={t('chat.messageMenu.more')}
                            onClick={e => {
                                e.stopPropagation();
                                setMenuOpen(v => !v);
                            }}
                        >
                            <MoreHorizontal className="w-3.5 h-3.5" />
                        </Button>

                        {menuOpen &&
                            typeof document !== 'undefined' &&
                            createPortal(
                                <div
                                    ref={menuRef}
                                    role="menu"
                                    style={menuPosition}
                                    className={`fixed z-[2000] min-w-[200px] overflow-hidden select-none rounded-xl border border-black/10 dark:border-white/10 bg-white/70 dark:bg-neutral-900/60 supports-[backdrop-filter]:backdrop-blur-xl shadow-[0_10px_30px_rgba(0,0,0,0.15)] text-[13px] text-foreground ${
                                        menuDirection === 'up' ? 'origin-bottom' : 'origin-top'
                                    }`}
                                    onClick={e => e.stopPropagation()}
                                >
                                    <button
                                        role="menuitem"
                                        className={`w-full text-left px-3 h-8 leading-8 hover:bg-black/10 dark:hover:bg-white/10 transition-all duration-200 flex items-center gap-2 ${
                                            copyMarkdownSuccess ? 'text-green-600 dark:text-green-400' : ''
                                        }`}
                                        onClick={async () => {
                                            try {
                                                await navigator.clipboard.writeText(markdownText);
                                                setCopyMarkdownSuccess(true);
                                                setTimeout(() => {
                                                    setCopyMarkdownSuccess(false);
                                                    setMenuOpen(false);
                                                }, 800);
                                            } catch (err) {
                                                console.error('Copy markdown failed:', err);
                                            }
                                        }}
                                    >
                                        {copyMarkdownSuccess ? <Check className="w-3.5 h-3.5 flex-shrink-0" /> : <Copy className="w-3.5 h-3.5 flex-shrink-0" />}
                                        {t('chat.messageMenu.copyAsMarkdown')}
                                    </button>
                                    <button
                                        role="menuitem"
                                        className={`w-full text-left px-3 h-8 leading-8 hover:bg-black/10 dark:hover:bg-white/10 transition-all duration-200 flex items-center gap-2 ${
                                            copyPlainSuccess ? 'text-green-600 dark:text-green-400' : ''
                                        }`}
                                        onClick={async () => {
                                            try {
                                                const text = markdownToPlain(markdownText);
                                                await navigator.clipboard.writeText(text);
                                                setCopyPlainSuccess(true);
                                                setTimeout(() => {
                                                    setCopyPlainSuccess(false);
                                                    setMenuOpen(false);
                                                }, 800);
                                            } catch (err) {
                                                console.error('Copy text failed:', err);
                                            }
                                        }}
                                    >
                                        {copyPlainSuccess ? <Check className="w-3.5 h-3.5 flex-shrink-0" /> : <Copy className="w-3.5 h-3.5 flex-shrink-0" />}
                                        {t('chat.messageMenu.copyAsPlainText')}
                                    </button>
                                    {onBranchRequest && (
                                        <button
                                            role="menuitem"
                                            className={`w-full text-left px-3 h-8 leading-8 hover:bg-black/10 dark:hover:bg-white/10 transition-all duration-200 flex items-center gap-2 ${
                                                branchSuccess ? 'text-green-600 dark:text-green-400' : ''
                                            } ${branching ? 'opacity-70 cursor-not-allowed' : ''}`}
                                            disabled={branching}
                                            onClick={async () => {
                                                if (!onBranchRequest) return;
                                                setBranching(true);
                                                try {
                                                    await onBranchRequest(message.id);
                                                    setBranchSuccess(true);
                                                    setTimeout(() => {
                                                        setBranchSuccess(false);
                                                        setMenuOpen(false);
                                                    }, 800);
                                                } catch (err) {
                                                    console.error('Create branch failed:', err);
                                                } finally {
                                                    setBranching(false);
                                                }
                                            }}
                                        >
                                            {branchSuccess ? (
                                                <Check className="w-3.5 h-3.5 flex-shrink-0" />
                                            ) : (
                                                <GitBranch className="w-3.5 h-3.5 flex-shrink-0" />
                                            )}
                                            {branchSuccess
                                                ? t('chat.messageMenu.branchCreated')
                                                : branching
                                                  ? t('chat.messageMenu.creatingBranch')
                                                  : t('chat.messageMenu.createBranch')}
                                        </button>
                                    )}
                                    <div className="my-1 h-px bg-black/10 dark:bg-white/10" />
                                    <button
                                        role="menuitem"
                                        className="w-full text-left px-3 h-8 leading-8 text-red-600 dark:text-red-400 hover:bg-red-500/10 flex items-center gap-2"
                                        onClick={async () => {
                                            try {
                                                await chatThreadManager.stopGeneration(currentThread.id).catch(() => {});
                                                await chatThreadManager.deleteMessage(message.id, currentThread.id);
                                                setMenuOpen(false);
                                            } catch (err) {
                                                console.error('Delete message failed:', err);
                                            }
                                        }}
                                    >
                                        <Trash2 className="w-3.5 h-3.5 flex-shrink-0" />
                                        {t('chat.messageMenu.deleteMessage')}
                                    </button>
                                </div>,
                                document.body
                            )}
                    </div>
                </div>
            </div>
        </div>
    );
}
