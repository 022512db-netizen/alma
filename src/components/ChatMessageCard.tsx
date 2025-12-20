import type { ChatMessage, ChatThreadWithMessages } from '@/services';
import { Message, MessageContent } from '@/components/ai-elements/message';
import { Response } from '@/components/ai-elements/response';
import { ResponseWithCitations } from '@/components/ai-elements/response-with-citations';
import { Reasoning, ReasoningContent, ReasoningTrigger } from '@/components/ai-elements/reasoning';
import { Tool as ToolCollapsible, ToolContent, ToolHeader, ToolInput, ToolOutput, type ToolState } from '@/components/ai-elements/tool';
import { ToolPermission } from '@/components/ai-elements/tool-permission';
import { WebSearchSources } from '@/components/ai-elements/web-search-sources';
import type { ToolPermissionRequest, PermissionDecisionAction, WebSearchResultItem } from '@/types/chat';
import { collectWebSearchResults } from '@/lib/webSearchUtils';
import { Button } from '@/components/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { cn } from '@/lib/utils';
import { writeTextToClipboard, copyImageFromUrlToClipboard } from '@/lib/clipboard';
import { parseArtifactsWithCleanText } from '@/lib/artifactParser';
import { ArtifactIndicator } from '@/components/artifacts';
import { useArtifactPanelContext } from '@/contexts/useArtifactPanelContext';
import type { Artifact } from '@/types/artifact';
import {
    Copy,
    RotateCcw,
    Pencil,
    MoreHorizontal,
    Check,
    FileIcon,
    FileTextIcon,
    DownloadIcon,
    GitBranch,
    Trash2,
    ExternalLink,
    Save,
    Info,
    Brain,
    Wrench,
} from 'lucide-react';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { DynamicToolUIPart, FileUIPart, ReasoningUIPart, TextUIPart, ToolUIPart, isToolUIPart } from 'ai';
import { useI18n, useAnalytics, AnalyticsEvents } from '@/hooks';
import { useSidebarContext } from '@/contexts/useSidebarContext';
import type { ExtendedToolSelectionMode } from '@/constants/tools';
import { AUTO_TOOL_SELECTION } from '@/constants/tools';
import type { ReasoningEffort } from '@/components/ReasoningEffortAction';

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

function isImageFilePart(part: unknown): part is FileUIPart {
    return isFilePart(part) && part.mediaType.includes('image');
}

// Global cache for Blob URLs to avoid repeated Base64 conversions
// Key: hash of data URL (first 100 chars + length), Value: blob URL
const blobUrlCache = new Map<string, string>();
const blobUrlRefCounts = new Map<string, number>();

function getDataUrlCacheKey(dataUrl: string): string {
    // Use prefix + length as cache key to avoid storing huge data URLs as keys
    return `${dataUrl.slice(0, 100)}_${dataUrl.length}`;
}

// Convert base64 data URL to Blob directly (faster than fetch for large data URLs)
function dataUrlToBlob(dataUrl: string): Blob | null {
    try {
        const [header, base64Data] = dataUrl.split(',');
        if (!base64Data) return null;

        const mimeMatch = header.match(/data:([^;]+)/);
        const mimeType = mimeMatch ? mimeMatch[1] : 'application/octet-stream';

        const binaryString = atob(base64Data);
        const len = binaryString.length;
        const bytes = new Uint8Array(len);
        for (let i = 0; i < len; i++) {
            bytes[i] = binaryString.charCodeAt(i);
        }

        return new Blob([bytes], { type: mimeType });
    } catch {
        return null;
    }
}

// Convert data URL to Blob URL asynchronously with caching
async function dataUrlToBlobUrlAsync(dataUrl: string): Promise<string | null> {
    const cacheKey = getDataUrlCacheKey(dataUrl);

    // Check cache first
    const cached = blobUrlCache.get(cacheKey);
    if (cached) {
        blobUrlRefCounts.set(cacheKey, (blobUrlRefCounts.get(cacheKey) || 0) + 1);
        return cached;
    }

    try {
        // Use direct base64 decoding instead of fetch (faster for large data URLs)
        // Yield to the event loop to avoid blocking UI
        await new Promise(resolve => setTimeout(resolve, 0));

        const blob = dataUrlToBlob(dataUrl);
        if (!blob) {
            throw new Error('Failed to decode data URL');
        }
        const blobUrl = URL.createObjectURL(blob);

        // Cache the result
        blobUrlCache.set(cacheKey, blobUrl);
        blobUrlRefCounts.set(cacheKey, 1);

        return blobUrl;
    } catch {
        return null;
    }
}

// Release a cached blob URL (decrement ref count, revoke if zero)
function releaseBlobUrl(dataUrl: string): void {
    const cacheKey = getDataUrlCacheKey(dataUrl);
    const refCount = blobUrlRefCounts.get(cacheKey) || 0;

    if (refCount <= 1) {
        const blobUrl = blobUrlCache.get(cacheKey);
        if (blobUrl) {
            URL.revokeObjectURL(blobUrl);
            blobUrlCache.delete(cacheKey);
            blobUrlRefCounts.delete(cacheKey);
        }
    } else {
        blobUrlRefCounts.set(cacheKey, refCount - 1);
    }
}

// Optimized image component that converts data URL to blob URL for better performance
const OptimizedImage = ({
    src,
    alt,
    className,
    onClick,
    onContextMenu,
    loading = 'lazy',
}: {
    src: string;
    alt: string;
    className?: string;
    onClick?: () => void;
    onContextMenu?: (event: React.MouseEvent<HTMLImageElement>) => void;
    loading?: 'lazy' | 'eager';
}) => {
    // Check cache immediately on render to avoid flash of data URL
    const cacheKey = getDataUrlCacheKey(src);
    const cachedUrl = blobUrlCache.get(cacheKey);
    const [blobUrl, setBlobUrl] = useState<string | null>(cachedUrl || null);
    const [isLoaded, setIsLoaded] = useState(false);
    const srcRef = useRef<string>(src);
    const isDataUrl = src.startsWith('data:');
    const isConvertingRef = useRef(false);

    useEffect(() => {
        if (!isDataUrl) return;

        // Skip if src hasn't changed and we already have a blobUrl
        if (srcRef.current === src && blobUrl) {
            return;
        }

        // Skip if already converting the same src
        if (srcRef.current === src && isConvertingRef.current) {
            return;
        }

        srcRef.current = src;

        // Check cache first - if already cached, just update state
        const cached = blobUrlCache.get(cacheKey);
        if (cached) {
            if (blobUrl !== cached) {
                setBlobUrl(cached);
            }
            blobUrlRefCounts.set(cacheKey, (blobUrlRefCounts.get(cacheKey) || 0) + 1);
            return;
        }

        let cancelled = false;
        isConvertingRef.current = true;

        // Convert data URL to blob URL asynchronously with caching
        dataUrlToBlobUrlAsync(src).then(url => {
            isConvertingRef.current = false;
            if (!cancelled && url && srcRef.current === src) {
                setBlobUrl(url);
            }
        });

        return () => {
            cancelled = true;
        };
    }, [src, isDataUrl, cacheKey, blobUrl]);

    // Release blob URL only when component unmounts
    useEffect(() => {
        return () => {
            if (srcRef.current) {
                releaseBlobUrl(srcRef.current);
            }
        };
    }, []);

    // Use blob URL if ready, otherwise use original src (data URL or regular URL)
    const displaySrc = blobUrl || src;

    // Reset loaded state when src changes
    const prevDisplaySrcRef = useRef<string>(displaySrc);
    useEffect(() => {
        if (prevDisplaySrcRef.current !== displaySrc) {
            setIsLoaded(false);
            prevDisplaySrcRef.current = displaySrc;
        }
    }, [displaySrc]);

    return (
        <img
            src={displaySrc}
            alt={alt}
            className={`${className || ''} ${isLoaded ? '' : 'invisible'}`}
            onClick={onClick}
            onContextMenu={onContextMenu}
            loading={loading}
            onLoad={() => setIsLoaded(true)}
        />
    );
};

/**
 * Groups message parts to handle the AI SDK bug where image file parts
 * appear interleaved with reasoning parts instead of after them.
 *
 * Due to the AI SDK bug (https://github.com/vercel/ai/issues/10595), we cannot
 * reliably distinguish between thinking/preview images and output images.
 * As a workaround:
 * - If there are 2+ images after reasoning, the first one is treated as a thinking
 *   preview image (inside reasoning block), and the rest are output images (outside).
 * - If there is only 1 image after reasoning, it's treated as the final output image (outside).
 */
type UIPart = NonNullable<ChatMessage['message']['parts']>[number];
type GroupedPart =
    | { type: 'single'; part: UIPart; index: number }
    | { type: 'reasoning-with-images'; reasoningPart: ReasoningUIPart; imageParts: FileUIPart[]; startIndex: number };

function groupPartsForRendering(parts: NonNullable<ChatMessage['message']['parts']>): GroupedPart[] {
    const groups: GroupedPart[] = [];
    let i = 0;

    while (i < parts.length) {
        const part = parts[i];

        if (isReasoningPart(part)) {
            // Count consecutive images after reasoning
            const allImageParts: FileUIPart[] = [];
            let j = i + 1;

            while (j < parts.length && isImageFilePart(parts[j])) {
                allImageParts.push(parts[j] as FileUIPart);
                j++;
            }

            // If there are 2+ images, first one goes inside reasoning as preview
            // If there's only 1 image, it's the final output - keep it outside
            const thinkingImages: FileUIPart[] = allImageParts.length >= 2 ? [allImageParts[0]] : [];
            const skipCount = thinkingImages.length;

            groups.push({
                type: 'reasoning-with-images',
                reasoningPart: part,
                imageParts: thinkingImages,
                startIndex: i,
            });

            // Skip past reasoning and thinking images only
            i = i + 1 + skipCount;
        } else {
            groups.push({ type: 'single', part, index: i });
            i++;
        }
    }

    return groups;
}

// Default shiki theme tuple used throughout the component
const DEFAULT_SHIKI_THEME: ['one-light', 'one-dark-pro'] = ['one-light', 'one-dark-pro'];

// Helper component to render text with inline artifact indicators
interface TextWithArtifactsProps {
    text: string;
    artifacts: Artifact[];
    isStreaming?: boolean;
    searchResults?: WebSearchResultItem[];
}

function TextWithArtifacts({ text, artifacts, isStreaming, searchResults = [] }: TextWithArtifactsProps) {
    // Use a non-global regex for test() to avoid lastIndex issues
    const hasPlaceholders = /<!--artifact:([a-zA-Z0-9-]+)-->/.test(text);

    // Helper to render text with or without citations
    const renderText = (content: string, key: string, streaming?: boolean) => {
        if (searchResults.length > 0) {
            return (
                <ResponseWithCitations key={key} isStreaming={streaming} shikiTheme={DEFAULT_SHIKI_THEME} searchResults={searchResults}>
                    {content}
                </ResponseWithCitations>
            );
        }
        return (
            <Response key={key} isStreaming={streaming} shikiTheme={DEFAULT_SHIKI_THEME}>
                {content}
            </Response>
        );
    };

    // If no placeholders, render normally
    if (!hasPlaceholders) {
        return renderText(text, 'text-0', isStreaming);
    }

    // Create a map of artifact IDs to artifacts for quick lookup
    const artifactMap = new Map(artifacts.map(a => [a.id, a]));

    // Split text by placeholders and render with inline indicators
    const parts: React.ReactNode[] = [];
    let lastIndex = 0;
    // Create a fresh global regex for exec() loop
    const regex = /<!--artifact:([a-zA-Z0-9-]+)-->/g;
    let match;

    while ((match = regex.exec(text)) !== null) {
        // Add text before the placeholder
        if (match.index > lastIndex) {
            const textBefore = text.slice(lastIndex, match.index);
            parts.push(renderText(textBefore, `text-${lastIndex}`));
        }

        // Add the artifact indicator
        const artifactId = match[1];
        const artifact = artifactMap.get(artifactId);
        if (artifact) {
            parts.push(
                <div key={`artifact-${artifactId}`} className="my-3">
                    <ArtifactIndicator artifact={artifact} />
                </div>
            );
        }

        lastIndex = match.index + match[0].length;
    }

    // Add remaining text after the last placeholder
    if (lastIndex < text.length) {
        const textAfter = text.slice(lastIndex);
        parts.push(renderText(textAfter, `text-${lastIndex}`, isStreaming));
    }

    return <>{parts}</>;
}

function isDynamicToolPart(part: unknown): part is DynamicToolUIPart {
    return isRecord(part) && part.type === 'dynamic-tool';
}

// Helper to check if a tool part has a permission request
function hasPermissionRequest(part: ToolUIPart | DynamicToolUIPart): boolean {
    return isRecord(part) && 'permissionRequest' in part && part.permissionRequest != null;
}

// Helper to get permission request from a tool part
function getPermissionRequest(part: ToolUIPart | DynamicToolUIPart): ToolPermissionRequest | undefined {
    if (hasPermissionRequest(part)) {
        return (part as unknown as { permissionRequest?: ToolPermissionRequest }).permissionRequest;
    }
    return undefined;
}

// Helper to get the effective state (including permission-requested and permission-denied)
function getToolPartState(part: ToolUIPart | DynamicToolUIPart): ToolState {
    if (hasPermissionRequest(part)) {
        const permission = getPermissionRequest(part);
        if (permission) {
            if (permission.decision === 'pending') {
                return 'permission-requested';
            }
            if (permission.decision === 'denied') {
                return 'permission-denied';
            }
        }
    }
    return part.state;
}

function getToolExecutionDuration(part: ToolUIPart | DynamicToolUIPart): number | undefined {
    const candidate = (part as { executionDurationMs?: unknown }).executionDurationMs;
    return typeof candidate === 'number' && Number.isFinite(candidate) ? candidate : undefined;
}

function getToolExecutionStartedAt(part: ToolUIPart | DynamicToolUIPart): number | undefined {
    const candidate = (part as { executionStartedAt?: unknown }).executionStartedAt;
    return typeof candidate === 'number' && Number.isFinite(candidate) ? candidate : undefined;
}

function formatDuration(ms: number): string {
    if (ms >= 1000) {
        const seconds = ms / 1000;
        return seconds >= 10 ? `${Math.round(seconds)} s` : `${seconds.toFixed(1)} s`;
    }
    return `${ms} ms`;
}

function useLiveToolDuration(part: ToolUIPart | DynamicToolUIPart): number | undefined {
    const reportedDuration = getToolExecutionDuration(part);
    const executionStartedAt = getToolExecutionStartedAt(part);
    const [liveDuration, setLiveDuration] = useState<number | undefined>(reportedDuration);
    const intervalRef = useRef<number | null>(null);
    // Fallback start time for backward compatibility (old messages without executionStartedAt)
    const fallbackStartTimeRef = useRef<number | null>(null);

    useEffect(() => {
        setLiveDuration(reportedDuration);
        // Clear fallback when we have final duration
        if (reportedDuration != null) {
            fallbackStartTimeRef.current = null;
        }
    }, [part.toolCallId, reportedDuration]);

    useEffect(() => {
        if (typeof window === 'undefined') {
            return;
        }

        // If we have the final duration, no need to calculate live
        if (reportedDuration != null) {
            if (intervalRef.current !== null) {
                window.clearInterval(intervalRef.current);
                intervalRef.current = null;
            }
            return;
        }

        // Only calculate live duration when tool is executing
        if (part.state !== 'input-available') {
            if (intervalRef.current !== null) {
                window.clearInterval(intervalRef.current);
                intervalRef.current = null;
            }
            return;
        }

        if (intervalRef.current !== null) {
            window.clearInterval(intervalRef.current);
            intervalRef.current = null;
        }

        // Determine the start time to use
        let getElapsed: () => number;

        if (executionStartedAt != null) {
            // Use server-provided timestamp (persisted across remounts)
            getElapsed = () => Math.max(0, Math.round(Date.now() - executionStartedAt));
        } else {
            // Backward compatibility: use local fallback for old messages without executionStartedAt
            if (fallbackStartTimeRef.current == null) {
                fallbackStartTimeRef.current = performance.now();
            }
            const fallbackStart = fallbackStartTimeRef.current;
            getElapsed = () => Math.max(0, Math.round(performance.now() - fallbackStart));
        }

        const updateDuration = () => {
            setLiveDuration(getElapsed());
        };

        updateDuration(); // Update immediately
        intervalRef.current = window.setInterval(updateDuration, 120);

        return () => {
            if (intervalRef.current !== null) {
                window.clearInterval(intervalRef.current);
                intervalRef.current = null;
            }
        };
    }, [part.state, part.toolCallId, reportedDuration, executionStartedAt]);

    return liveDuration;
}

type MenuPosition = {
    top: number;
    left?: number;
    right?: number;
};

const hiddenMenuPosition: MenuPosition = { top: -9999, left: -9999 };

type MenuDirection = 'up' | 'down';

type ImageContextMenuState = {
    top: number;
    left: number;
    direction: MenuDirection;
    url: string;
    filename?: string;
};

const USER_MESSAGE_ENTRY_WINDOW_MS = 4000;

/**
 * Convert absolute file paths in tool names to relative paths.
 * Tool names from ACP providers often include full paths like "Edit /Users/.../artifacts/{id}/src/file.jsx"
 * This function converts them to "Edit src/file.jsx" for better readability.
 */
function formatToolNameWithRelativePath(toolName: string): string {
    // Pattern: tool action followed by an absolute path
    // e.g., "Edit /Users/me/Library/Application Support/alma/artifacts/abc123/src/main.jsx"
    const match = toolName.match(/^(\w+)\s+(\/[^\s].*)$/);
    if (!match) {
        return toolName;
    }

    const [, action, absolutePath] = match;

    // Check if it's an artifact workspace path and extract relative path
    // Pattern: .../artifacts/{workspaceId}/... or .../workspaces/{workspaceId}/...
    const artifactMatch = absolutePath.match(/(?:\/artifacts\/|\/workspaces\/)[^/]+\/(.+)$/);
    if (artifactMatch) {
        return `${action} ${artifactMatch[1]}`;
    }

    // For other absolute paths, try to show just the filename or last parts
    const parts = absolutePath.split('/');
    if (parts.length > 3) {
        // Show last 2-3 meaningful path segments
        const meaningfulParts = parts.filter(p => p && p !== '...');
        if (meaningfulParts.length > 3) {
            return `${action} .../${meaningfulParts.slice(-3).join('/')}`;
        }
    }

    return toolName;
}

interface ToolCallBlockProps {
    part: ToolUIPart | DynamicToolUIPart;
    pendingPermissionRequests?: Map<string, ToolPermissionRequest>;
    onPermissionDecision?: (toolCallId: string, decision: PermissionDecisionAction, reason?: string) => void;
}

const ToolCallBlock = memo(function ToolCallBlock({ part, pendingPermissionRequests, onPermissionDecision }: ToolCallBlockProps) {
    const rawToolName = part.type === 'dynamic-tool' ? part.toolName || 'dynamic-tool' : part.type.replace(/^tool-/, '');
    const toolName = formatToolNameWithRelativePath(rawToolName);
    const metadata: Array<{ label: string; value: string }> = [{ label: 'Call ID', value: part.toolCallId }];
    if ('providerExecuted' in part && typeof part.providerExecuted === 'boolean') {
        metadata.push({ label: 'Executed by provider', value: part.providerExecuted ? 'yes' : 'no' });
    }
    const durationMs = useLiveToolDuration(part);
    const formattedDuration = typeof durationMs === 'number' ? formatDuration(durationMs) : undefined;
    if (formattedDuration) {
        metadata.push({ label: 'Duration', value: formattedDuration });
    }

    // Get permission request - check both the part itself and the pending requests map
    const partPermissionRequest = getPermissionRequest(part);
    const pendingPermissionRequest = pendingPermissionRequests?.get(part.toolCallId);
    const permissionRequest = partPermissionRequest || pendingPermissionRequest;

    // Calculate effective state based on permission request
    const effectiveState = permissionRequest
        ? permissionRequest.decision === 'pending'
            ? 'permission-requested'
            : permissionRequest.decision === 'denied'
              ? 'permission-denied'
              : getToolPartState(part)
        : getToolPartState(part);
    const [isSubmittingDecision, setIsSubmittingDecision] = useState(false);

    const handlePermissionDecision = useCallback(
        async (toolCallId: string, decision: PermissionDecisionAction, reason?: string) => {
            if (onPermissionDecision) {
                setIsSubmittingDecision(true);
                try {
                    await onPermissionDecision(toolCallId, decision, reason);
                } finally {
                    setIsSubmittingDecision(false);
                }
            }
        },
        [onPermissionDecision]
    );

    return (
        <div className="space-y-2">
            <ToolCollapsible defaultOpen={false}>
                <ToolHeader type={toolName} state={effectiveState} durationLabel={formattedDuration} />
                <ToolContent>
                    <ToolInput input={'input' in part ? part.input : undefined} />
                    <ToolOutput output={'output' in part ? part.output : undefined} errorText={'errorText' in part ? part.errorText : undefined} />
                    {metadata.length > 0 && (
                        <div className="flex flex-wrap gap-4 px-4 pb-4 text-xs text-muted-foreground">
                            {metadata.map(item => (
                                <span key={`${part.toolCallId}-${item.label}`}>
                                    {item.label}: <span className="font-mono text-foreground">{item.value}</span>
                                </span>
                            ))}
                        </div>
                    )}
                </ToolContent>
            </ToolCollapsible>
            {/* Permission request UI - rendered below the tool */}
            {permissionRequest && (
                <ToolPermission
                    permissionRequest={permissionRequest}
                    toolCallId={part.toolCallId}
                    onDecision={onPermissionDecision ? handlePermissionDecision : undefined}
                    disabled={isSubmittingDecision}
                />
            )}
        </div>
    );
}, toolCallBlockPropsAreEqual);

// Custom comparison for ToolCallBlock to avoid re-renders during streaming
function toolCallBlockPropsAreEqual(prevProps: ToolCallBlockProps, nextProps: ToolCallBlockProps): boolean {
    // Always compare by toolCallId first
    if (prevProps.part.toolCallId !== nextProps.part.toolCallId) {
        return false;
    }

    // Compare state - this is critical for showing execution progress
    if (prevProps.part.state !== nextProps.part.state) {
        return false;
    }

    // For streaming input, we want to avoid re-renders on every character
    // Only re-render if input reference changes AND we're not in input-streaming state
    // During input-streaming, the ToolInput component handles its own display
    if (prevProps.part.state === 'input-streaming' && nextProps.part.state === 'input-streaming') {
        // During streaming, only update if output appears
        if ('output' in prevProps.part !== 'output' in nextProps.part) {
            return false;
        }
        // Skip input comparison during streaming to avoid excessive re-renders
        return prevProps.pendingPermissionRequests === nextProps.pendingPermissionRequests;
    }

    // Compare input for non-streaming states
    if ('input' in prevProps.part && 'input' in nextProps.part) {
        if (prevProps.part.input !== nextProps.part.input) {
            return false;
        }
    }

    // Compare output
    if ('output' in prevProps.part !== 'output' in nextProps.part) {
        return false;
    }
    if ('output' in prevProps.part && 'output' in nextProps.part) {
        if (prevProps.part.output !== nextProps.part.output) {
            return false;
        }
    }

    // Compare error
    if ('errorText' in prevProps.part !== 'errorText' in nextProps.part) {
        return false;
    }
    if ('errorText' in prevProps.part && 'errorText' in nextProps.part) {
        if (prevProps.part.errorText !== nextProps.part.errorText) {
            return false;
        }
    }

    // Compare pending permission requests
    if (prevProps.pendingPermissionRequests !== nextProps.pendingPermissionRequests) {
        return false;
    }

    return true;
}

// Memoized text part renderer
interface TextPartProps {
    messageId: string;
    partIndex: number;
    text: string;
    isUser: boolean;
    isStreaming: boolean;
    artifacts: Artifact[];
    searchResults?: WebSearchResultItem[];
}

const MemoizedTextPart = memo(
    function MemoizedTextPart({ messageId, partIndex, text, isUser, isStreaming, artifacts, searchResults = [] }: TextPartProps) {
        if (isUser) {
            return (
                <div key={`${messageId}-${partIndex}`} className="whitespace-pre-wrap break-words">
                    {text}
                </div>
            );
        }
        // For assistant messages with artifacts, use TextWithArtifacts to render inline indicators
        if (artifacts.length > 0) {
            return (
                <TextWithArtifacts
                    key={`${messageId}-${partIndex}`}
                    text={text}
                    artifacts={artifacts}
                    isStreaming={isStreaming}
                    searchResults={searchResults}
                />
            );
        }
        // Use ResponseWithCitations when we have search results
        if (searchResults.length > 0) {
            return (
                <ResponseWithCitations
                    key={`${messageId}-${partIndex}`}
                    isStreaming={isStreaming}
                    shikiTheme={DEFAULT_SHIKI_THEME}
                    searchResults={searchResults}
                >
                    {text}
                </ResponseWithCitations>
            );
        }
        return (
            <Response key={`${messageId}-${partIndex}`} isStreaming={isStreaming} shikiTheme={DEFAULT_SHIKI_THEME}>
                {text}
            </Response>
        );
    },
    (prevProps, nextProps) => {
        // Always re-render when isStreaming changes (critical for cursor display)
        if (prevProps.isStreaming !== nextProps.isStreaming) {
            return false;
        }
        // Re-render when text changes
        if (prevProps.text !== nextProps.text) {
            return false;
        }
        // Re-render when artifacts count changes
        if (prevProps.artifacts.length !== nextProps.artifacts.length) {
            return false;
        }
        // Re-render when search results change
        if (prevProps.searchResults?.length !== nextProps.searchResults?.length) {
            return false;
        }
        return true;
    }
);

// Memoized image file part renderer
interface ImageFilePartProps {
    messageId: string;
    partIndex: number;
    url: string;
    filename?: string;
    onImageClick: (url: string, filename?: string) => void;
    onContextMenu: (event: React.MouseEvent<HTMLImageElement>, url: string, filename?: string) => void;
}

const MemoizedImageFilePart = memo(function MemoizedImageFilePart({ messageId, partIndex, url, filename, onImageClick, onContextMenu }: ImageFilePartProps) {
    return (
        <OptimizedImage
            key={`${messageId}-${partIndex}`}
            src={url}
            alt="Image"
            className="max-w-full max-h-64 rounded-lg border my-2 cursor-pointer hover:opacity-90 transition-opacity"
            onClick={() => onImageClick(url, filename)}
            onContextMenu={event => onContextMenu(event, url, filename)}
        />
    );
});

interface ChatMessageContentProps {
    message: ChatMessage;
    isLoading: boolean;
    animateUserEntry?: boolean;
    enableArtifacts?: boolean;
    autoSelectedTools?: string[];
    retrievedMemories?: Array<{ id: string; content: string }>;
    pendingPermissionRequests?: Map<string, ToolPermissionRequest>;
    onPermissionDecision?: (toolCallId: string, decision: PermissionDecisionAction, reason?: string) => void;
}

const ChatMessageContent = memo(function ChatMessageContent({
    message,
    isLoading,
    animateUserEntry = false,
    enableArtifacts = false,
    autoSelectedTools: streamingAutoSelectedTools,
    retrievedMemories: streamingRetrievedMemories,
    pendingPermissionRequests,
    onPermissionDecision,
}: ChatMessageContentProps) {
    // Check if this is the last message and if it's streaming
    const isStreaming = isLoading && message.message.role === 'assistant';
    const { t } = useI18n();
    const { collapsed: sidebarCollapsed, width: sidebarWidth } = useSidebarContext();
    const { openArtifact, addArtifacts, clearArtifacts } = useArtifactPanelContext();

    // Use streaming values when available (during generation), otherwise fall back to persisted metadata
    const autoSelectedTools = isStreaming && streamingAutoSelectedTools ? streamingAutoSelectedTools : message.metadata.autoSelectedTools;
    // usedMemories from persisted metadata (after generation completes)
    const usedMemories = message.metadata.usedMemories;
    // retrievedMemories from WebSocket (during streaming)
    const displayMemories = isStreaming && streamingRetrievedMemories?.length ? streamingRetrievedMemories : usedMemories;
    const [imageMenuState, setImageMenuState] = useState<ImageContextMenuState | null>(null);
    const imageMenuRef = useRef<HTMLDivElement | null>(null);

    const hideImageMenu = useCallback(() => {
        setImageMenuState(null);
    }, []);

    const getSafeMenuPosition = (clientX: number, clientY: number): { left: number; top: number; direction: MenuDirection } => {
        if (typeof window === 'undefined') {
            return { left: clientX, top: clientY, direction: 'down' };
        }

        const MENU_WIDTH = 220;
        const MENU_HEIGHT = 120;
        const PADDING = 12;
        const POINTER_OFFSET = 8;

        let left = clientX;
        if (left + MENU_WIDTH + PADDING > window.innerWidth) {
            left = Math.max(PADDING, window.innerWidth - MENU_WIDTH - PADDING);
        }

        const needsToOpenUp = clientY + MENU_HEIGHT + POINTER_OFFSET + PADDING > window.innerHeight;
        const direction: MenuDirection = needsToOpenUp ? 'up' : 'down';
        const rawTop = needsToOpenUp ? clientY - MENU_HEIGHT - POINTER_OFFSET : clientY + POINTER_OFFSET;
        const minTop = PADDING;
        const maxTop = Math.max(PADDING, window.innerHeight - MENU_HEIGHT - PADDING);
        const top = Math.min(Math.max(rawTop, minTop), maxTop);

        return { left, top, direction };
    };

    const handleImageContextMenu = (event: React.MouseEvent<HTMLImageElement>, url: string, filename?: string) => {
        event.preventDefault();
        event.stopPropagation();

        const { clientX, clientY } = event;
        const { left, top, direction } = getSafeMenuPosition(clientX, clientY);

        setImageMenuState({
            url,
            filename,
            left,
            top,
            direction,
        });
    };

    const openImageInLightbox = async (url: string, filename?: string) => {
        if (typeof window === 'undefined' || !window.lightboxWindow?.open) return;
        try {
            await window.lightboxWindow.open({
                images: [
                    {
                        id: url,
                        mediaType: 'image/png',
                        filename,
                        url,
                    },
                ],
                currentIndex: 0,
            });
        } catch (error) {
            console.error('Failed to open image in lightbox:', error);
        }
    };

    const fetchImageBlob = async (url: string) => {
        const response = await fetch(url);
        if (!response.ok) {
            throw new Error('Failed to fetch image data');
        }
        return response.blob();
    };

    const copyImageToClipboard = async (url: string) => {
        const success = await copyImageFromUrlToClipboard(url);
        if (!success) {
            throw new Error('Failed to copy image to clipboard');
        }
    };

    const getDownloadFileName = (filename?: string, blob?: Blob) => {
        if (filename && filename.includes('.')) return filename;
        if (filename && !filename.includes('.') && blob?.type) {
            const extension = blob.type.split('/')[1]?.split('+')[0];
            return extension ? `${filename}.${extension}` : filename;
        }
        if (blob?.type) {
            const extension = blob.type.split('/')[1]?.split('+')[0] || 'png';
            return `image-${Date.now()}.${extension}`;
        }
        return `image-${Date.now()}.png`;
    };

    const saveImageToDisk = async (url: string, filename?: string) => {
        if (typeof document === 'undefined') return;
        const blob = await fetchImageBlob(url);
        const objectUrl = URL.createObjectURL(blob);
        const downloadName = getDownloadFileName(filename, blob);

        const link = document.createElement('a');
        link.href = objectUrl;
        link.download = downloadName;
        document.body.appendChild(link);
        link.click();
        document.body.removeChild(link);
        URL.revokeObjectURL(objectUrl);
    };

    const handleImageMenuAction = async (action: 'copy' | 'open' | 'save') => {
        if (!imageMenuState) return;
        const { url, filename } = imageMenuState;
        try {
            if (action === 'copy') {
                await copyImageToClipboard(url);
            } else if (action === 'open') {
                await openImageInLightbox(url, filename);
            } else if (action === 'save') {
                await saveImageToDisk(url, filename);
            }
        } catch (error) {
            console.error('Image action failed:', error);
        } finally {
            hideImageMenu();
        }
    };

    useEffect(() => {
        if (!imageMenuState) return;
        if (typeof window === 'undefined' || typeof document === 'undefined') return;

        const handleMouseDown = (event: MouseEvent) => {
            if (imageMenuRef.current && !imageMenuRef.current.contains(event.target as Node)) {
                hideImageMenu();
            }
        };

        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape') {
                hideImageMenu();
            }
        };

        const handleScroll = () => hideImageMenu();

        document.addEventListener('mousedown', handleMouseDown);
        window.addEventListener('scroll', handleScroll, true);
        window.addEventListener('resize', hideImageMenu);
        window.addEventListener('keydown', handleKeyDown);

        return () => {
            document.removeEventListener('mousedown', handleMouseDown);
            window.removeEventListener('scroll', handleScroll, true);
            window.removeEventListener('resize', hideImageMenu);
            window.removeEventListener('keydown', handleKeyDown);
        };
    }, [imageMenuState, hideImageMenu]);

    const imageMenuPortal =
        imageMenuState && typeof document !== 'undefined'
            ? createPortal(
                  <div
                      ref={imageMenuRef}
                      role="menu"
                      style={{ top: imageMenuState.top, left: imageMenuState.left }}
                      data-direction={imageMenuState.direction}
                      className="message-menu fixed z-[2050] min-w-[200px] overflow-hidden select-none rounded-xl border bg-popover/95 supports-[backdrop-filter]:backdrop-blur-xl shadow-md text-ui-sm text-popover-foreground"
                      onClick={event => event.stopPropagation()}
                      onContextMenu={event => event.preventDefault()}
                  >
                      <button
                          className="w-full text-left px-3 h-9 leading-9 hover:bg-primary/15 dark:hover:bg-primary/25 transition-all duration-200 flex items-center gap-2"
                          onClick={() => handleImageMenuAction('copy')}
                      >
                          <Copy className="w-3.5 h-3.5 flex-shrink-0" />
                          {t('chat.imageMenu.copyImage')}
                      </button>
                      <button
                          className="w-full text-left px-3 h-9 leading-9 hover:bg-primary/15 dark:hover:bg-primary/25 transition-all duration-200 flex items-center gap-2"
                          onClick={() => handleImageMenuAction('open')}
                      >
                          <ExternalLink className="w-3.5 h-3.5 flex-shrink-0" />
                          {t('chat.imageMenu.openImage')}
                      </button>
                      <button
                          className="w-full text-left px-3 h-9 leading-9 hover:bg-primary/15 dark:hover:bg-primary/25 transition-all duration-200 flex items-center gap-2"
                          onClick={() => handleImageMenuAction('save')}
                      >
                          <Save className="w-3.5 h-3.5 flex-shrink-0" />
                          {t('chat.imageMenu.saveImage')}
                      </button>
                  </div>,
                  document.body
              )
            : null;

    // Check if message has reasoning parts
    const hasReasoningPart = useMemo(() => {
        const parts = message.message.parts;
        if (!parts) return false;
        return parts.some(isReasoningPart);
    }, [message.message.parts]);

    // Parse artifacts from assistant messages (with streaming support for incomplete artifacts)
    // Also get cleaned text with artifact code blocks removed
    // NOTE: When enableArtifacts is true, we use the new workspace-based artifact system
    // where the AI creates real files using tools, so we skip inline artifact parsing
    const { artifacts, cleanedTextParts } = useMemo(() => {
        if (enableArtifacts || message.message.role !== 'assistant') {
            return { artifacts: [], cleanedTextParts: null };
        }
        const textParts = message.message.parts?.filter(isTextPart) || [];
        const fullText = textParts.map(p => p.text).join('\n');
        if (!fullText) {
            return { artifacts: [], cleanedTextParts: null };
        }
        // Use streaming mode when the message is being streamed to detect incomplete artifacts
        const { artifacts: parsed, cleanText } = parseArtifactsWithCleanText(fullText, message.id, isStreaming);
        // If we found artifacts, create cleaned text parts
        if (parsed.length > 0 && cleanText !== fullText) {
            return {
                artifacts: parsed,
                cleanedTextParts: cleanText ? [{ type: 'text' as const, text: cleanText }] : [],
            };
        }
        return { artifacts: parsed, cleanedTextParts: null };
    }, [enableArtifacts, message.message.parts, message.message.role, message.id, isStreaming]);

    // Track if we've already opened artifacts panel for this message
    const artifactsPanelOpenedRef = useRef<string | null>(null);

    // Auto-open artifacts panel when artifacts are first detected, and update on subsequent changes
    useEffect(() => {
        if (artifacts.length === 0) return;

        // First time seeing artifacts for this message - open the panel
        if (artifactsPanelOpenedRef.current !== message.id) {
            artifactsPanelOpenedRef.current = message.id;
            clearArtifacts();
            addArtifacts(artifacts);
            openArtifact(artifacts[0]);
        } else {
            // Subsequent updates - just update the artifacts content
            addArtifacts(artifacts);
        }
    }, [artifacts, message.id, addArtifacts, clearArtifacts, openArtifact]);

    // Collect all WebSearch results from tool parts
    const allSearchResults = useMemo(() => {
        const parts = message.message.parts;
        if (!parts || message.message.role !== 'assistant') return [];
        return collectWebSearchResults(parts as Array<ToolUIPart | DynamicToolUIPart | { type: string; [key: string]: unknown }>);
    }, [message.message.parts, message.message.role]);

    // Memoize grouped parts to avoid recalculating on every render
    // Use cleaned text parts when artifacts are present to avoid duplicate rendering
    const groupedParts = useMemo(() => {
        const originalParts = message.message.parts;
        if (!originalParts) return null;

        // If we have cleaned text parts (artifact content removed), use them for text content
        if (cleanedTextParts !== null) {
            // Replace text parts with cleaned text, keep other parts (tools, files, reasoning, etc.)
            const nonTextParts = originalParts.filter(p => !isTextPart(p));
            const parts = [...cleanedTextParts, ...nonTextParts];
            return groupPartsForRendering(parts as typeof originalParts);
        }

        return groupPartsForRendering(originalParts);
    }, [message.message.parts, cleanedTextParts]);

    // Show tools/memories indicator for assistant messages without reasoning
    const showToolsMemoriesIndicator =
        message.message.role === 'assistant' &&
        !hasReasoningPart &&
        ((autoSelectedTools && autoSelectedTools.length > 0) || (displayMemories && displayMemories.length > 0));

    return (
        <>
            <Message from={message.message.role}>
                <MessageContent
                    className={animateUserEntry ? 'message-user-entry' : undefined}
                    isStreaming={isStreaming}
                    style={{
                        backgroundColor: message.message.role === 'assistant' ? 'transparent' : undefined,
                    }}
                >
                    {/* Tools/Memories indicator for messages without reasoning */}
                    {showToolsMemoriesIndicator && (
                        <div className="flex items-center gap-3 text-muted-foreground text-sm mb-2">
                            {displayMemories && displayMemories.length > 0 && (
                                <Tooltip>
                                    <TooltipTrigger asChild>
                                        <span
                                            className="inline-flex items-center gap-1 text-primary cursor-help underline decoration-dotted underline-offset-2"
                                            onClick={e => e.stopPropagation()}
                                        >
                                            <Brain className="size-3" />
                                            {t('chat.memory.retrievedCount', { count: displayMemories.length })}
                                        </span>
                                    </TooltipTrigger>
                                    <TooltipContent
                                        side="top"
                                        className="max-w-sm"
                                        collisionPadding={{ left: sidebarCollapsed ? 10 : sidebarWidth + 20, right: 10, top: 10, bottom: 10 }}
                                    >
                                        <div className="text-xs">
                                            <p className="font-medium mb-1">{t('chat.memory.retrievedMemories')}</p>
                                            <ul className="space-y-1.5">
                                                {displayMemories.map(memory => (
                                                    <li key={memory.id} className="text-muted-foreground line-clamp-2">
                                                        {memory.content}
                                                    </li>
                                                ))}
                                            </ul>
                                        </div>
                                    </TooltipContent>
                                </Tooltip>
                            )}
                            {autoSelectedTools && autoSelectedTools.length > 0 && (
                                <Tooltip>
                                    <TooltipTrigger asChild>
                                        <span
                                            className="inline-flex items-center gap-1 text-primary cursor-help underline decoration-dotted underline-offset-2"
                                            onClick={e => e.stopPropagation()}
                                        >
                                            <Wrench className="size-3" />
                                            {t('chat.tools.selectedCount', { count: autoSelectedTools.length })}
                                        </span>
                                    </TooltipTrigger>
                                    <TooltipContent side="top" className="max-w-xs">
                                        <div className="text-xs">
                                            <p className="font-medium mb-1">{t('chat.tools.autoSelectedTools')}</p>
                                            <ul className="list-disc list-inside space-y-0.5">
                                                {autoSelectedTools.map(tool => (
                                                    <li key={tool}>{t(`chat.tools.items.${tool}.label`, tool)}</li>
                                                ))}
                                            </ul>
                                        </div>
                                    </TooltipContent>
                                </Tooltip>
                            )}
                        </div>
                    )}
                    {groupedParts &&
                        groupedParts.map((group, groupIndex) => {
                            // Check if this is the last group in the rendered parts
                            const isLastGroup = groupIndex === groupedParts.length - 1;

                            if (group.type === 'reasoning-with-images') {
                                const { reasoningPart, imageParts, startIndex } = group;
                                const hasImages = imageParts.length > 0;
                                // Only show tools/memories indicator on the first reasoning block
                                // that is the first meaningful part of the ORIGINAL message
                                // (skip step-start parts when checking)
                                const originalFirstMeaningfulPart = message.message.parts?.find(p => isRecord(p) && p.type !== 'step-start');
                                const isOriginalFirstPartReasoning = isReasoningPart(originalFirstMeaningfulPart);
                                const firstReasoningGroupIndex = groupedParts!.findIndex(g => g.type === 'reasoning-with-images');
                                const isFirstReasoningGroup = groupIndex === firstReasoningGroupIndex;
                                const showToolsMemories = isFirstReasoningGroup && isOriginalFirstPartReasoning;

                                return (
                                    <Reasoning
                                        key={`${message.id}-${startIndex}`}
                                        isStreaming={reasoningPart.state === 'streaming'}
                                        duration={message.metadata.reasoningDuration}
                                        autoSelectedTools={showToolsMemories ? autoSelectedTools : undefined}
                                        memories={showToolsMemories ? displayMemories : undefined}
                                    >
                                        <ReasoningTrigger />
                                        <ReasoningContent className="border-l-2 border-gray-300 pl-4" rawContent={hasImages}>
                                            {hasImages ? (
                                                <>
                                                    <Response className="grid gap-2">{reasoningPart.text}</Response>
                                                    {imageParts.map((imgPart, imgIdx) => (
                                                        <OptimizedImage
                                                            key={`${message.id}-${startIndex}-img-${imgIdx}`}
                                                            src={imgPart.url}
                                                            alt="Thinking image"
                                                            className="max-w-full max-h-64 rounded-lg border mt-2 cursor-pointer hover:opacity-90 transition-opacity"
                                                            onClick={() => openImageInLightbox(imgPart.url, imgPart.filename)}
                                                            onContextMenu={event => handleImageContextMenu(event, imgPart.url, imgPart.filename)}
                                                        />
                                                    ))}
                                                </>
                                            ) : (
                                                reasoningPart.text
                                            )}
                                        </ReasoningContent>
                                    </Reasoning>
                                );
                            }

                            const { part, index: i } = group;

                            if (isToolUIPart(part) || isDynamicToolPart(part)) {
                                // Show streaming cursor after the last tool call if it's the last group
                                const showCursor = isStreaming && isLastGroup && message.message.role === 'assistant';
                                return (
                                    <div key={`${message.id}-${i}`} className={showCursor ? 'with-streaming-cursor' : undefined}>
                                        <ToolCallBlock
                                            part={part}
                                            pendingPermissionRequests={pendingPermissionRequests}
                                            onPermissionDecision={onPermissionDecision}
                                        />
                                    </div>
                                );
                            }

                            switch (part.type) {
                                case 'text': {
                                    // Show streaming cursor only if this text part is the LAST group
                                    const showCursor = isStreaming && isLastGroup;
                                    return (
                                        <MemoizedTextPart
                                            key={`${message.id}-${i}`}
                                            messageId={message.id}
                                            partIndex={i}
                                            text={part.text}
                                            isUser={message.message.role === 'user'}
                                            isStreaming={showCursor}
                                            artifacts={artifacts}
                                            searchResults={allSearchResults}
                                        />
                                    );
                                }
                                case 'file':
                                    if (part.mediaType.includes('image')) {
                                        const filePart = part as FileUIPart;
                                        return (
                                            <MemoizedImageFilePart
                                                key={`${message.id}-${i}`}
                                                messageId={message.id}
                                                partIndex={i}
                                                url={part.url}
                                                filename={filePart.filename}
                                                onImageClick={openImageInLightbox}
                                                onContextMenu={handleImageContextMenu}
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
                    {/* Summary of all WebSearch sources at the bottom of assistant messages */}
                    {message.message.role === 'assistant' && allSearchResults.length > 0 && !isStreaming && (
                        <div className="mt-4 pt-3 border-t border-border/50">
                            <WebSearchSources results={allSearchResults} />
                        </div>
                    )}
                </MessageContent>
            </Message>
            {imageMenuPortal}
        </>
    );
}, chatMessageContentPropsAreEqual);

// Custom comparison for ChatMessageContent - optimized for streaming performance
function chatMessageContentPropsAreEqual(prevProps: ChatMessageContentProps, nextProps: ChatMessageContentProps): boolean {
    // Always re-render if message ID changes
    if (prevProps.message.id !== nextProps.message.id) {
        return false;
    }

    // Always re-render when loading state changes (critical for cursor display)
    if (prevProps.isLoading !== nextProps.isLoading) {
        return false;
    }

    // Check animation state
    if (prevProps.animateUserEntry !== nextProps.animateUserEntry) {
        return false;
    }

    // Check artifacts mode
    if (prevProps.enableArtifacts !== nextProps.enableArtifacts) {
        return false;
    }

    // Check parts reference - this catches most content changes
    if (prevProps.message.message.parts !== nextProps.message.message.parts) {
        return false;
    }

    // Check updatedAt for completed messages
    if (prevProps.message.updatedAt !== nextProps.message.updatedAt) {
        return false;
    }

    // Check permission requests
    if (prevProps.pendingPermissionRequests !== nextProps.pendingPermissionRequests) {
        return false;
    }

    // Check streaming metadata
    if (prevProps.autoSelectedTools !== nextProps.autoSelectedTools) {
        return false;
    }
    if (prevProps.retrievedMemories !== nextProps.retrievedMemories) {
        return false;
    }

    return true;
}

interface ChatMessageProps {
    currentThread: ChatThreadWithMessages;
    message: ChatMessage;
    isLoading: boolean;
    selectedModel?: string;
    selectedTools?: ExtendedToolSelectionMode;
    selectedMCPServers?: string[];
    reasoningEffort?: ReasoningEffort;
    autoSelectedTools?: string[];
    retrievedMemories?: Array<{ id: string; content: string }>;
    pendingPermissionRequests?: Map<string, ToolPermissionRequest>;
    onEditRequest?: (payload: { text: string; messageId: string; fileParts: FileUIPart[] }) => void;
    onBranchRequest?: (messageId: string) => Promise<void> | void;
    onRetryStart?: (messageId: string) => void;
    onPermissionDecision?: (toolCallId: string, decision: PermissionDecisionAction, reason?: string) => void;
    isDeleting?: boolean;
}

export const ChatMessageCard = memo(function ChatMessageCard({
    currentThread,
    message,
    isLoading,
    selectedModel,
    selectedTools = [],
    selectedMCPServers = [],
    reasoningEffort,
    autoSelectedTools,
    retrievedMemories,
    pendingPermissionRequests,
    onEditRequest,
    onBranchRequest,
    onRetryStart,
    onPermissionDecision,
    isDeleting = false,
}: ChatMessageProps) {
    // Determine if this message is currently streaming
    const isLastMessage = currentThread.messages && currentThread.messages[currentThread.messages.length - 1]?.id === message.id;
    const messageIndex = currentThread.messages.findIndex(m => m.id === message.id);
    const messageIsStreaming = isLoading && isLastMessage && message.message.role === 'assistant';
    const isUser = message.message.role === 'user';
    const { t } = useI18n();
    const { track } = useAnalytics();
    const modelForGeneration = selectedModel || currentThread.model;

    const animateUserEntry = useMemo(() => {
        if (!isUser) return false;
        const timestampSource = message.createdAt || message.timestamp;
        if (!timestampSource) return false;
        const createdAtMs = new Date(timestampSource).getTime();
        if (Number.isNaN(createdAtMs)) return false;
        const diff = Date.now() - createdAtMs;
        return diff <= USER_MESSAGE_ENTRY_WINDOW_MS || diff < 0;
    }, [isUser, message.createdAt, message.timestamp]);

    const plainText = (message.message.parts || [])
        .filter(isTextPart)
        .map(p => p.text)
        .join('\n\n');

    const canCopy = plainText.trim().length > 0;
    const canGenerate = Boolean(modelForGeneration);

    const nextAssistantResponse = useMemo(() => {
        if (!isUser || messageIndex === -1) return undefined;
        for (let i = messageIndex + 1; i < currentThread.messages.length; i += 1) {
            const candidate = currentThread.messages[i];
            if (candidate.message.role === 'user') break;
            if (candidate.message.role === 'assistant') {
                return candidate;
            }
        }
        return undefined;
    }, [currentThread.messages, isUser, messageIndex]);

    // More menu state
    const [menuOpen, setMenuOpen] = useState(false);
    const [menuDirection, setMenuDirection] = useState<MenuDirection>('down');
    const menuRef = useRef<HTMLDivElement>(null);
    const anchorRef = useRef<HTMLDivElement>(null);
    const [menuPosition, setMenuPosition] = useState<MenuPosition>(hiddenMenuPosition);

    // Copy animation states
    const [copySuccess, setCopySuccess] = useState(false);
    const [copyMarkdownSuccess, setCopyMarkdownSuccess] = useState(false);
    const [copyPlainSuccess, setCopyPlainSuccess] = useState(false);
    const [branching, setBranching] = useState(false);
    const [branchSuccess, setBranchSuccess] = useState(false);
    const usageButtonRef = useRef<HTMLButtonElement | null>(null);
    const usagePopoverRef = useRef<HTMLDivElement | null>(null);
    const usageHoverTimeoutRef = useRef<number | null>(null);
    const [usagePopoverPosition, setUsagePopoverPosition] = useState<{ top: number; left: number } | null>(null);

    // Memory popover state
    const memoryButtonRef = useRef<HTMLButtonElement | null>(null);
    const memoryPopoverRef = useRef<HTMLDivElement | null>(null);
    const memoryHoverTimeoutRef = useRef<number | null>(null);
    const [memoryPopoverPosition, setMemoryPopoverPosition] = useState<{ top: number; left: number } | null>(null);
    const [memoryPopoverVisible, setMemoryPopoverVisible] = useState(false);
    const [memoryPopoverClosing, setMemoryPopoverClosing] = useState(false);

    // Get memory info from message metadata
    const usedMemories = message.metadata?.usedMemories || [];
    const createdMemories = message.metadata?.createdMemories || [];
    const deletedMemories = message.metadata?.deletedMemories || [];
    const hasMemories = usedMemories.length > 0 || createdMemories.length > 0 || deletedMemories.length > 0;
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

    const retryAssistantMessage = useCallback(
        async (targetMessage: ChatMessage) => {
            if (!modelForGeneration) return;
            // Optimistically set loading state immediately with the message being retried
            onRetryStart?.(targetMessage.id);

            // Convert ToolSelectionMode to array for API
            const toolsForApi = selectedTools === AUTO_TOOL_SELECTION ? [AUTO_TOOL_SELECTION] : selectedTools;

            await chatThreadManager.stopGeneration(currentThread.id).catch(() => {});
            // Retry mode: pass null for userMessage, backend will read messages from DB up to retryOfMessageId
            await chatThreadManager.generateResponse(currentThread.id, modelForGeneration, null, {
                retryOfMessageId: targetMessage.id,
                tools: toolsForApi,
                reasoningEffort,
                enabledMCPServerIds: selectedMCPServers,
            });
        },
        [currentThread.id, modelForGeneration, selectedTools, selectedMCPServers, reasoningEffort, onRetryStart]
    );

    const retryFromConversationEnd = useCallback(async () => {
        if (!modelForGeneration) return;
        // Optimistically set loading state immediately (no specific message to retry)
        onRetryStart?.('');
        // Convert ToolSelectionMode to array for API
        const toolsForApi = selectedTools === AUTO_TOOL_SELECTION ? [AUTO_TOOL_SELECTION] : selectedTools;
        await chatThreadManager.stopGeneration(currentThread.id).catch(() => {});
        // Generate new response from conversation end - no retryOfMessageId needed
        // Backend will read all messages from activePath and generate a new response
        await chatThreadManager.generateResponse(currentThread.id, modelForGeneration, null, {
            tools: toolsForApi,
            reasoningEffort,
            enabledMCPServerIds: selectedMCPServers,
        });
    }, [currentThread.id, modelForGeneration, selectedTools, selectedMCPServers, reasoningEffort, onRetryStart]);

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

    const usageStats = !isUser ? message.metadata?.usage : undefined;
    const formatTokenValue = (value?: number | null) => {
        if (typeof value !== 'number' || Number.isNaN(value) || value < 0) {
            return 'N/A';
        }
        return value.toLocaleString();
    };
    const formatDurationValue = (value?: number | null) => {
        if (typeof value !== 'number' || Number.isNaN(value) || value < 0) {
            return 'N/A';
        }
        return formatDuration(Math.round(value));
    };
    const formatTokensPerSecondValue = (value?: number | null) => {
        if (typeof value !== 'number' || Number.isNaN(value) || value <= 0) {
            return 'N/A';
        }
        return value >= 10 ? value.toFixed(1) : value.toFixed(2);
    };

    const usageRows = usageStats
        ? [
              { key: 'inputTokens', label: t('chat.messageMenu.inputTokens'), value: formatTokenValue(usageStats.inputTokens) },
              { key: 'outputTokens', label: t('chat.messageMenu.outputTokens'), value: formatTokenValue(usageStats.outputTokens) },
              { key: 'totalTokens', label: t('chat.messageMenu.totalTokens'), value: formatTokenValue(usageStats.totalTokens) },
              { key: 'ttft', label: t('chat.messageMenu.timeToFirstToken'), value: formatDurationValue(usageStats.timeToFirstTokenMs) },
              { key: 'tps', label: t('chat.messageMenu.tokensPerSecond'), value: formatTokensPerSecondValue(usageStats.tokensPerSecond) },
          ].filter(row => row.value !== 'N/A')
        : [];

    // Memory popover event handlers
    const cancelScheduledHideMemoryDetail = useCallback(() => {
        if (typeof window === 'undefined') return;
        if (memoryHoverTimeoutRef.current !== null) {
            window.clearTimeout(memoryHoverTimeoutRef.current);
            memoryHoverTimeoutRef.current = null;
        }
        setMemoryPopoverClosing(false);
    }, []);

    const scheduleHideMemoryDetail = useCallback(() => {
        if (typeof window === 'undefined') return;
        // Clear any existing timeout without resetting closing state
        if (memoryHoverTimeoutRef.current !== null) {
            window.clearTimeout(memoryHoverTimeoutRef.current);
            memoryHoverTimeoutRef.current = null;
        }
        // Delay before starting close animation to allow mouse to move to popover
        memoryHoverTimeoutRef.current = window.setTimeout(() => {
            // Start closing animation
            setMemoryPopoverClosing(true);
            memoryHoverTimeoutRef.current = window.setTimeout(() => {
                memoryHoverTimeoutRef.current = null;
                setMemoryPopoverPosition(null);
                setMemoryPopoverVisible(false);
                setMemoryPopoverClosing(false);
            }, 150); // Animation duration
        }, 80); // Delay before starting animation
    }, []);

    const computeMemoryPopoverPosition = useCallback(() => {
        if (typeof window === 'undefined' || !memoryButtonRef.current) {
            return;
        }
        const rect = memoryButtonRef.current.getBoundingClientRect();
        const gap = 10;
        const width = 280;
        const preferRight = !isUser;
        const canPlaceRight = rect.right + gap + width <= window.innerWidth - gap;
        const canPlaceLeft = rect.left - gap - width >= gap;
        let placeRight = preferRight;
        if (preferRight) {
            if (!canPlaceRight && canPlaceLeft) {
                placeRight = false;
            }
        } else if (!canPlaceLeft && canPlaceRight) {
            placeRight = true;
        } else if (canPlaceLeft) {
            placeRight = false;
        }
        if (!canPlaceRight && !canPlaceLeft) {
            placeRight = true;
        }

        let left = placeRight ? rect.right + gap : rect.left - gap - width;
        const maxLeft = Math.max(gap, window.innerWidth - width - gap);
        left = Math.min(Math.max(left, gap), maxLeft);
        const top = Math.min(Math.max(rect.top + rect.height / 2, gap), window.innerHeight - gap);
        setMemoryPopoverPosition({ top, left });
        setMemoryPopoverVisible(true);
    }, [isUser]);

    const handleMemoryMouseEnter = useCallback(() => {
        if (!hasMemories) return;
        cancelScheduledHideMemoryDetail();
        computeMemoryPopoverPosition();
        track(AnalyticsEvents.MEMORY_CARD_VIEWED, {
            used_memories_count: usedMemories.length,
            created_memories_count: createdMemories.length,
            deleted_memories_count: deletedMemories.length,
        });
    }, [
        hasMemories,
        cancelScheduledHideMemoryDetail,
        computeMemoryPopoverPosition,
        track,
        usedMemories.length,
        createdMemories.length,
        deletedMemories.length,
    ]);

    const handleMemoryMouseLeave = useCallback(() => {
        if (!hasMemories) return;
        scheduleHideMemoryDetail();
    }, [hasMemories, scheduleHideMemoryDetail]);

    const handleMemoryDetailMouseEnter = useCallback(() => {
        cancelScheduledHideMemoryDetail();
    }, [cancelScheduledHideMemoryDetail]);

    const handleMemoryDetailMouseLeave = useCallback(() => {
        if (!hasMemories) return;
        // Don't close if user is selecting text
        const selection = window.getSelection();
        if (selection && selection.toString().length > 0) {
            return;
        }
        scheduleHideMemoryDetail();
    }, [hasMemories, scheduleHideMemoryDetail]);

    useEffect(() => {
        return () => {
            cancelScheduledHideMemoryDetail();
        };
    }, [cancelScheduledHideMemoryDetail]);

    useEffect(() => {
        if (typeof window === 'undefined' || !memoryPopoverPosition) return;
        const handleDismiss = (e: Event) => {
            // Don't dismiss if scrolling inside the popover
            if (memoryPopoverRef.current && memoryPopoverRef.current.contains(e.target as Node)) {
                return;
            }
            cancelScheduledHideMemoryDetail();
            setMemoryPopoverPosition(null);
            setMemoryPopoverVisible(false);
            setMemoryPopoverClosing(false);
        };
        const handleMouseDown = (e: MouseEvent) => {
            // Close popover if clicking outside (handles case when text was selected)
            if (memoryPopoverRef.current && !memoryPopoverRef.current.contains(e.target as Node)) {
                // Also check if not clicking on memory button
                if (memoryButtonRef.current && !memoryButtonRef.current.contains(e.target as Node)) {
                    scheduleHideMemoryDetail();
                }
            }
        };
        window.addEventListener('scroll', handleDismiss, true);
        window.addEventListener('resize', handleDismiss);
        window.addEventListener('mousedown', handleMouseDown);
        return () => {
            window.removeEventListener('scroll', handleDismiss, true);
            window.removeEventListener('resize', handleDismiss);
            window.removeEventListener('mousedown', handleMouseDown);
        };
    }, [memoryPopoverPosition, cancelScheduledHideMemoryDetail, scheduleHideMemoryDetail]);

    const cancelScheduledHideUsageDetail = useCallback(() => {
        if (typeof window === 'undefined') return;
        if (usageHoverTimeoutRef.current !== null) {
            window.clearTimeout(usageHoverTimeoutRef.current);
            usageHoverTimeoutRef.current = null;
        }
    }, []);

    const scheduleHideUsageDetail = useCallback(() => {
        if (typeof window === 'undefined') return;
        cancelScheduledHideUsageDetail();
        usageHoverTimeoutRef.current = window.setTimeout(() => {
            usageHoverTimeoutRef.current = null;
            setUsagePopoverPosition(null);
        }, 80);
    }, [cancelScheduledHideUsageDetail]);

    const computeUsagePopoverPosition = useCallback(() => {
        if (typeof window === 'undefined' || !usageButtonRef.current) {
            return;
        }
        const rect = usageButtonRef.current.getBoundingClientRect();
        const gap = 10;
        const width = 240;
        const preferRight = !isUser;
        const canPlaceRight = rect.right + gap + width <= window.innerWidth - gap;
        const canPlaceLeft = rect.left - gap - width >= gap;
        let placeRight = preferRight;
        if (preferRight) {
            if (!canPlaceRight && canPlaceLeft) {
                placeRight = false;
            }
        } else if (!canPlaceLeft && canPlaceRight) {
            placeRight = true;
        } else if (canPlaceLeft) {
            placeRight = false;
        }
        if (!canPlaceRight && !canPlaceLeft) {
            placeRight = true;
        }

        let left = placeRight ? rect.right + gap : rect.left - gap - width;
        const maxLeft = Math.max(gap, window.innerWidth - width - gap);
        left = Math.min(Math.max(left, gap), maxLeft);
        const top = Math.min(Math.max(rect.top + rect.height / 2, gap), window.innerHeight - gap);
        setUsagePopoverPosition({ top, left });
    }, [isUser]);

    const handleUsageMouseEnter = useCallback(() => {
        if (!usageRows.length) return;
        cancelScheduledHideUsageDetail();
        computeUsagePopoverPosition();
    }, [usageRows.length, cancelScheduledHideUsageDetail, computeUsagePopoverPosition]);

    const handleUsageMouseLeave = useCallback(() => {
        if (!usageRows.length) return;
        scheduleHideUsageDetail();
    }, [usageRows.length, scheduleHideUsageDetail]);

    const handleUsageDetailMouseEnter = useCallback(() => {
        cancelScheduledHideUsageDetail();
    }, [cancelScheduledHideUsageDetail]);

    const handleUsageDetailMouseLeave = useCallback(() => {
        if (!usageRows.length) return;
        scheduleHideUsageDetail();
    }, [usageRows.length, scheduleHideUsageDetail]);

    useEffect(() => {
        if (!menuOpen) {
            cancelScheduledHideUsageDetail();
            setUsagePopoverPosition(null);
        }
    }, [menuOpen, cancelScheduledHideUsageDetail]);

    useEffect(() => {
        return () => {
            cancelScheduledHideUsageDetail();
        };
    }, [cancelScheduledHideUsageDetail]);

    useEffect(() => {
        if (typeof window === 'undefined' || !usagePopoverPosition) return;
        const handleDismiss = () => {
            cancelScheduledHideUsageDetail();
            setUsagePopoverPosition(null);
        };
        window.addEventListener('scroll', handleDismiss, true);
        window.addEventListener('resize', handleDismiss);
        return () => {
            window.removeEventListener('scroll', handleDismiss, true);
            window.removeEventListener('resize', handleDismiss);
        };
    }, [usagePopoverPosition, cancelScheduledHideUsageDetail]);

    const usageDetailPortal =
        usagePopoverPosition && usageRows.length > 0 && typeof document !== 'undefined'
            ? createPortal(
                  <div
                      ref={usagePopoverRef}
                      role="status"
                      className="fixed z-[2100] w-[240px] select-none rounded-xl border bg-popover/95 supports-[backdrop-filter]:backdrop-blur-xl shadow-md text-xs text-popover-foreground"
                      style={{ top: usagePopoverPosition.top, left: usagePopoverPosition.left, transform: 'translateY(-50%)' }}
                      onMouseEnter={handleUsageDetailMouseEnter}
                      onMouseLeave={handleUsageDetailMouseLeave}
                  >
                      <div className="px-4 py-3">
                          <div className="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">{t('chat.messageMenu.usage')}</div>
                          <div className="mt-2 flex flex-col gap-2 text-sm">
                              {usageRows.map(row => (
                                  <div key={row.key} className="flex items-center justify-between gap-3">
                                      <span className="text-muted-foreground">{row.label}</span>
                                      <span className="font-mono text-foreground">{row.value}</span>
                                  </div>
                              ))}
                          </div>
                      </div>
                  </div>,
                  document.body
              )
            : null;

    const memoryDetailPortal =
        memoryPopoverPosition && hasMemories && memoryPopoverVisible && typeof document !== 'undefined'
            ? createPortal(
                  <div
                      ref={memoryPopoverRef}
                      role="status"
                      className={cn(
                          'memory-popover fixed z-[2100] w-[280px] max-h-[320px] overflow-y-auto rounded-xl border bg-popover text-popover-foreground shadow-md text-xs',
                          memoryPopoverClosing && 'closing'
                      )}
                      style={{ top: memoryPopoverPosition.top, left: memoryPopoverPosition.left }}
                      onMouseEnter={handleMemoryDetailMouseEnter}
                      onMouseLeave={handleMemoryDetailMouseLeave}
                  >
                      <div className="px-4 py-3 flex flex-col gap-3">
                          {usedMemories.length > 0 && (
                              <div>
                                  <div className="text-[11px] font-semibold uppercase tracking-wide text-violet-500/70 dark:text-violet-400/60 flex items-center gap-1.5">
                                      <Brain className="size-3" />
                                      {t('chat.messageMenu.usedMemories')}
                                  </div>
                                  <div className="mt-2 flex flex-col gap-2">
                                      {usedMemories.map((memory, index) => (
                                          <div
                                              key={memory.id || index}
                                              className="text-sm text-foreground/80 leading-relaxed border-l-2 border-violet-400/30 dark:border-violet-500/30 pl-2"
                                          >
                                              {memory.content}
                                          </div>
                                      ))}
                                  </div>
                              </div>
                          )}
                          {createdMemories.length > 0 && (
                              <div>
                                  <div className="text-[11px] font-semibold uppercase tracking-wide text-emerald-600/70 dark:text-emerald-400/60 flex items-center gap-1.5">
                                      <Brain className="size-3" />
                                      {t('chat.messageMenu.createdMemories')}
                                  </div>
                                  <div className="mt-2 flex flex-col gap-2">
                                      {createdMemories.map((memory, index) => (
                                          <div
                                              key={memory.id || index}
                                              className="text-sm text-foreground/80 leading-relaxed border-l-2 border-emerald-400/30 dark:border-emerald-500/30 pl-2"
                                          >
                                              {memory.content}
                                          </div>
                                      ))}
                                  </div>
                              </div>
                          )}
                          {deletedMemories.length > 0 && (
                              <div>
                                  <div className="text-[11px] font-semibold uppercase tracking-wide text-red-500 dark:text-red-400 flex items-center gap-1.5">
                                      <Brain className="size-3" />
                                      {t('chat.messageMenu.deletedMemories')}
                                  </div>
                                  <div className="mt-2 flex flex-col gap-2">
                                      {deletedMemories.map((memory, index) => (
                                          <div
                                              key={memory.id || index}
                                              className="text-sm text-foreground/80 leading-relaxed border-l-2 border-red-300 dark:border-red-600 pl-2 line-through opacity-70"
                                          >
                                              {memory.content}
                                          </div>
                                      ))}
                                  </div>
                              </div>
                          )}
                      </div>
                  </div>,
                  document.body
              )
            : null;

    return (
        <div
            className={`relative flex flex-col min-w-0 ${isUser ? 'justify-end' : 'justify-start'} group/message ${
                isDeleting ? 'message-smoke-out pointer-events-none' : ''
            }`}
        >
            <ChatMessageContent
                message={message}
                isLoading={messageIsStreaming}
                animateUserEntry={!isDeleting && animateUserEntry}
                enableArtifacts={currentThread.enableArtifacts}
                autoSelectedTools={autoSelectedTools}
                retrievedMemories={retrievedMemories}
                pendingPermissionRequests={pendingPermissionRequests}
                onPermissionDecision={onPermissionDecision}
            />

            {/* Hover toolbar below the bubble */}
            <div
                className={`px-2 ${isUser ? 'flex items-end justify-end' : ''} transition-opacity duration-150 ${
                    menuOpen || memoryPopoverVisible ? 'opacity-100 pointer-events-auto' : 'opacity-0 pointer-events-none group-hover/message:opacity-100'
                }`}
            >
                <div className={cn('pointer-events-auto flex items-center gap-1 text-muted-foreground', memoryPopoverVisible && 'memory-popover-open')}>
                    {hasMemories && (
                        <Button
                            ref={memoryButtonRef}
                            size="icon"
                            variant="ghost"
                            className="text-muted-foreground"
                            onMouseEnter={handleMemoryMouseEnter}
                            onMouseLeave={handleMemoryMouseLeave}
                            onClick={e => {
                                e.stopPropagation();
                            }}
                        >
                            <Brain className="size-3" />
                        </Button>
                    )}

                    {canCopy && (
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <Button
                                    size="icon"
                                    variant="ghost"
                                    className={`transition-all duration-200 ${copySuccess ? 'text-green-600 dark:text-green-400 scale-110' : ''}`}
                                    onClick={async e => {
                                        e.stopPropagation();
                                        try {
                                            await writeTextToClipboard(plainText);
                                            setCopySuccess(true);
                                            setTimeout(() => setCopySuccess(false), 1500);
                                        } catch (err) {
                                            console.error('Copy failed:', err);
                                        }
                                    }}
                                >
                                    {copySuccess ? <Check className="size-3" /> : <Copy className="size-3" />}
                                </Button>
                            </TooltipTrigger>
                            <TooltipContent>{t('chat.messageMenu.copy')}</TooltipContent>
                        </Tooltip>
                    )}

                    {!isUser && (
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <Button
                                    size="icon"
                                    variant="ghost"
                                    disabled={!canGenerate || messageIsStreaming}
                                    onClick={async e => {
                                        e.stopPropagation();
                                        try {
                                            await retryAssistantMessage(message);
                                        } catch (err) {
                                            console.error('Regenerate failed:', err);
                                        }
                                    }}
                                >
                                    <RotateCcw className="size-3" />
                                </Button>
                            </TooltipTrigger>
                            <TooltipContent>{canGenerate ? t('chat.messageMenu.regenerate') : t('chat.messageMenu.regenerateDisabled')}</TooltipContent>
                        </Tooltip>
                    )}

                    {isUser && (nextAssistantResponse || isLastMessage) && (
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <Button
                                    size="icon"
                                    variant="ghost"
                                    disabled={!canGenerate}
                                    onClick={async e => {
                                        e.stopPropagation();
                                        if (!canGenerate) return;
                                        try {
                                            if (nextAssistantResponse) {
                                                await retryAssistantMessage(nextAssistantResponse);
                                            } else if (isLastMessage) {
                                                await retryFromConversationEnd();
                                            }
                                        } catch (err) {
                                            console.error('Regenerate failed:', err);
                                        }
                                    }}
                                >
                                    <RotateCcw className="size-3" />
                                </Button>
                            </TooltipTrigger>
                            <TooltipContent>{t('chat.messageMenu.regenerate')}</TooltipContent>
                        </Tooltip>
                    )}

                    {isUser && (
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <Button
                                    size="icon"
                                    variant="ghost"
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
                                    <Pencil className="size-3" />
                                </Button>
                            </TooltipTrigger>
                            <TooltipContent>{t('common.edit')}</TooltipContent>
                        </Tooltip>
                    )}

                    {/* Version switcher: prev/index/next */}
                    {typeof message.metadata?.versionCount === 'number' && (message.metadata.versionCount as number) > 1 && (
                        <div className="flex items-center gap-0.5 ml-1 text-xs text-muted-foreground">
                            <Tooltip>
                                <TooltipTrigger asChild>
                                    <Button
                                        size="icon"
                                        variant="ghost"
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
                                </TooltipTrigger>
                                <TooltipContent>{t('chat.messageMenu.previousVersion')}</TooltipContent>
                            </Tooltip>
                            <span className="tabular-nums w-10 text-center">
                                {(Number(message.metadata?.versionIndex) || 0) + 1}/{message.metadata?.versionCount}
                            </span>
                            <Tooltip>
                                <TooltipTrigger asChild>
                                    <Button
                                        size="icon"
                                        variant="ghost"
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
                                </TooltipTrigger>
                                <TooltipContent>{t('chat.messageMenu.nextVersion')}</TooltipContent>
                            </Tooltip>
                        </div>
                    )}

                    <div className="relative" ref={anchorRef}>
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <Button
                                    size="icon"
                                    variant="ghost"
                                    onClick={e => {
                                        e.stopPropagation();
                                        setMenuOpen(v => !v);
                                    }}
                                >
                                    <MoreHorizontal className="size-3" />
                                </Button>
                            </TooltipTrigger>
                            <TooltipContent>{t('chat.messageMenu.more')}</TooltipContent>
                        </Tooltip>

                        {menuOpen &&
                            typeof document !== 'undefined' &&
                            createPortal(
                                <div
                                    ref={menuRef}
                                    role="menu"
                                    style={menuPosition}
                                    data-direction={menuDirection}
                                    className={`message-menu fixed z-[2000] min-w-[200px] overflow-hidden select-none rounded-xl border bg-popover/95 supports-[backdrop-filter]:backdrop-blur-xl shadow-md text-ui-sm text-popover-foreground ${
                                        menuDirection === 'up' ? 'origin-bottom' : 'origin-top'
                                    }`}
                                    onClick={e => e.stopPropagation()}
                                >
                                    {usageRows.length > 0 && (
                                        <>
                                            <button
                                                ref={usageButtonRef}
                                                role="menuitem"
                                                type="button"
                                                className="w-full text-left px-3 h-8 leading-8 hover:bg-primary/15 dark:hover:bg-primary/25 transition-all duration-200 flex items-center gap-2 text-muted-foreground"
                                                onMouseEnter={handleUsageMouseEnter}
                                                onMouseLeave={handleUsageMouseLeave}
                                                onFocus={handleUsageMouseEnter}
                                                onBlur={handleUsageMouseLeave}
                                                onClick={e => {
                                                    e.preventDefault();
                                                    e.stopPropagation();
                                                }}
                                            >
                                                <Info className="w-3.5 h-3.5 flex-shrink-0" />
                                                {t('chat.messageMenu.usage')}
                                            </button>
                                            <div className="my-1 h-px bg-border" />
                                        </>
                                    )}
                                    <button
                                        role="menuitem"
                                        className={`w-full text-left px-3 h-8 leading-8 hover:bg-primary/15 dark:hover:bg-primary/25 transition-all duration-200 flex items-center gap-2 ${
                                            copyMarkdownSuccess ? 'text-green-600 dark:text-green-400' : ''
                                        }`}
                                        onClick={async () => {
                                            try {
                                                await writeTextToClipboard(markdownText);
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
                                        className={`w-full text-left px-3 h-8 leading-8 hover:bg-primary/15 dark:hover:bg-primary/25 transition-all duration-200 flex items-center gap-2 ${
                                            copyPlainSuccess ? 'text-green-600 dark:text-green-400' : ''
                                        }`}
                                        onClick={async () => {
                                            try {
                                                const text = markdownToPlain(markdownText);
                                                await writeTextToClipboard(text);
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
                                            className={`w-full text-left px-3 h-8 leading-8 hover:bg-primary/15 dark:hover:bg-primary/25 transition-all duration-200 flex items-center gap-2 ${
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
                                    <div className="my-1 h-px bg-border" />
                                    <button
                                        role="menuitem"
                                        className="w-full text-left px-3 h-8 leading-8 text-destructive hover:bg-destructive/10 flex items-center gap-2"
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
            {usageDetailPortal}
            {memoryDetailPortal}
        </div>
    );
}, chatMessageCardPropsAreEqual);

// Helper to check if only tool input is streaming (no text content updates needed)
function isOnlyToolInputStreaming(parts: NonNullable<ChatMessage['message']['parts']> | undefined): boolean {
    if (!parts || parts.length === 0) return false;

    // Check if there's any tool part that's input-streaming
    const hasInputStreaming = parts.some(
        part => (part.type.startsWith('tool-') || part.type === 'dynamic-tool') && (part as { state?: string }).state === 'input-streaming'
    );

    if (!hasInputStreaming) return false;

    // Check if there are any text/reasoning parts that are still streaming (not 'done')
    // If so, we need to re-render to show the text updates
    const hasStreamingText = parts.some(part => (part.type === 'text' || part.type === 'reasoning') && (part as { state?: string }).state !== 'done');

    // Only skip re-render if tool input is streaming AND no text is streaming
    return !hasStreamingText;
}

// Custom comparison function for ChatMessageCard memo
function chatMessageCardPropsAreEqual(prevProps: ChatMessageProps, nextProps: ChatMessageProps): boolean {
    // Always re-render if message ID changes
    if (prevProps.message.id !== nextProps.message.id) {
        return false;
    }

    // Check if message content changed by comparing updatedAt
    if (prevProps.message.updatedAt !== nextProps.message.updatedAt) {
        return false;
    }

    // Check if message parts reference changed (for streaming updates)
    if (prevProps.message.message.parts !== nextProps.message.message.parts) {
        // Optimization: Skip re-render if only tool input is streaming
        // Tool input content changes don't need immediate visual updates
        // (the tool is collapsed by default, and ToolCallBlock handles its own memo)
        const prevParts = prevProps.message.message.parts;
        const nextParts = nextProps.message.message.parts;

        // If both are in tool input streaming state, skip the re-render
        if (isOnlyToolInputStreaming(prevParts) && isOnlyToolInputStreaming(nextParts)) {
            // But still check if the number of parts changed (new tool started)
            if (prevParts?.length === nextParts?.length) {
                // Check if any tool state changed (input-streaming -> input-available means execution started)
                const statesMatch = prevParts?.every((prevPart, i) => {
                    const nextPart = nextParts?.[i];
                    if (!nextPart) return false;
                    // Only compare state for tool parts
                    if (prevPart.type.startsWith('tool-') || prevPart.type === 'dynamic-tool') {
                        return (prevPart as { state?: string }).state === (nextPart as { state?: string }).state;
                    }
                    return true;
                });
                if (statesMatch) {
                    // Skip re-render - tool input is just streaming more content
                    // The actual content will be shown when user expands the tool
                    return true;
                }
            }
        }
        return false;
    }

    // Check loading state
    if (prevProps.isLoading !== nextProps.isLoading) {
        return false;
    }

    // Check deleting state
    if (prevProps.isDeleting !== nextProps.isDeleting) {
        return false;
    }

    // Check thread-related properties that affect rendering
    // Only compare what's actually used: id, model, and messages length (for isLastMessage calculation)
    if (prevProps.currentThread.id !== nextProps.currentThread.id) {
        return false;
    }
    if (prevProps.currentThread.model !== nextProps.currentThread.model) {
        return false;
    }
    if (prevProps.currentThread.enableArtifacts !== nextProps.currentThread.enableArtifacts) {
        return false;
    }
    if (prevProps.currentThread.messages.length !== nextProps.currentThread.messages.length) {
        return false;
    }

    // Check if the message is still the last message (important for streaming indicator)
    const prevIsLast = prevProps.currentThread.messages[prevProps.currentThread.messages.length - 1]?.id === prevProps.message.id;
    const nextIsLast = nextProps.currentThread.messages[nextProps.currentThread.messages.length - 1]?.id === nextProps.message.id;
    if (prevIsLast !== nextIsLast) {
        return false;
    }

    // Check selected model
    if (prevProps.selectedModel !== nextProps.selectedModel) {
        return false;
    }

    // Check reasoning effort
    if (prevProps.reasoningEffort !== nextProps.reasoningEffort) {
        return false;
    }

    // Check arrays by reference (these are typically stable or undefined)
    if (prevProps.autoSelectedTools !== nextProps.autoSelectedTools) {
        return false;
    }
    if (prevProps.retrievedMemories !== nextProps.retrievedMemories) {
        return false;
    }
    if (prevProps.selectedTools !== nextProps.selectedTools) {
        return false;
    }
    if (prevProps.selectedMCPServers !== nextProps.selectedMCPServers) {
        return false;
    }

    // Check pending permission requests (Map reference)
    if (prevProps.pendingPermissionRequests !== nextProps.pendingPermissionRequests) {
        return false;
    }

    // Callbacks are typically stable due to useCallback, but check reference anyway
    if (prevProps.onEditRequest !== nextProps.onEditRequest) {
        return false;
    }
    if (prevProps.onBranchRequest !== nextProps.onBranchRequest) {
        return false;
    }
    if (prevProps.onRetryStart !== nextProps.onRetryStart) {
        return false;
    }
    if (prevProps.onPermissionDecision !== nextProps.onPermissionDecision) {
        return false;
    }

    return true;
}
