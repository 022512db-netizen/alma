import { chatApiClient, type ChatMessage } from '@/services';
import { isSilentReply } from '@/lib/noOutputReply';
import { isHiddenDuplicateReply } from '@/lib/duplicateReply';
import { dataUrlToBlobUrlAsync, releaseBlobUrl } from '@/lib/imageBlobUrl';
import { readImageDimensionsFromDataUrl, recallImageDimensions, rememberImageDimensions, reservedImageBox } from '@/lib/imageDimensions';
import { ToolResultImage } from '@/components/ai-elements/tool-result-image';
import i18n from '@/lib/i18n';
import { useSettings } from '@/hooks/useSettings';
import { useOpenHttpLink } from '@/hooks/useOpenHttpLink';
import { useLiveHeightFloor } from '@/hooks/useLiveHeightFloor';
import isEqual from 'react-fast-compare';
import { SkillExtractionCard } from '@/components/SkillExtractionCard';
import { AskUserQuestionResultCard } from '@/components/AskUserQuestionCard';
import { normalizeToolName } from '@/lib/toolGroupSummary/toolRegistry';
import { Message, MessageContent } from '@/components/ai-elements/message';
import { Response } from '@/components/ai-elements/response';
import { ResponseWithCitations } from '@/components/ai-elements/response-with-citations';
import { Reasoning, ReasoningContent, ReasoningTrigger } from '@/components/ai-elements/reasoning';
import {
    Tool as ToolCollapsible,
    ToolContent,
    ToolHeader,
    ToolInput,
    ToolOutput,
    BashToolContent,
    PtcLiveCalls,
    extractToolImagePayload,
} from '@/components/ai-elements/tool';
import { ActivitySegment, ActivityOrb } from '@/components/ai-elements/activity-segment';
import { TaskOutputToolBlock, TaskToolBlock } from '@/components/ai-elements/task-tool';
import { AttemptCompletionBlock } from '@/components/ai-elements/attempt-completion-block';
import { getCompletionPartText, isAttemptCompletionToolName } from '@/lib/completionResult';
import type { SubagentMessage } from '@/types/streaming';
import { WebSearchSources } from '@/components/ai-elements/web-search-sources';
import { EndResourceCards, deriveEndResourcesFromMessage, mergeEndResources } from '@/components/ChatMessageEndResources';
import { HerdrChatCards } from '@/components/herdr/HerdrChatCards';
import { herdrChatsInMessage } from '@/lib/herdr/taskCards';
import { PersonalNoticeActions } from '@/components/personal/PersonalNoticeActions';
import { ArtifactWorkspaceContext } from '@/contexts/artifactWorkspaceContextDef';
import type { WebSearchResultItem } from '@/types/chat';
import { collectWebSearchResults } from '@/lib/webSearchUtils';
import { Button } from '@/components/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { CompactionDivider } from '@/components/CompactionDivider';
import { RecoveryDivider } from '@/components/RecoveryDivider';
import { isRecoveryInjected } from '@/lib/recoveryMessage';
import { cn } from '@/lib/utils';
import { ContextInjectIcon } from '@/components/icons/ContextInjectIcon';
import { messageSendTime } from '@/lib/conversationTime';
import { stripAnsi } from '@/lib/stripAnsi';
import { promoteTrailingReasoningToAnswer } from '@/lib/trailingReasoningAnswer';
import { writeTextToClipboard, copyImageFromUrlToClipboard } from '@/lib/clipboard';
import { parseArtifactsWithCleanText } from '@/lib/artifactParser';
import { useTtsStatus, toggleSpeak, prewarmTtsForText, speakOnce } from '@/lib/ttsPlayer';
import { ArtifactIndicator } from '@/components/artifacts';
import { ChristmasControl, CHRISTMAS_MARKER } from '@/components/ChristmasEffects';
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
    AtSign,
    Link2,
    Trash2,
    ExternalLink,
    Save,
    Paperclip,
    Info,
    Brain,
    Wrench,
    Wand2,
    SquareDashedMousePointer,
    Undo2,
    ShieldAlert,
    ChevronDown,
    Activity,
    Volume2,
    Loader2,
} from 'lucide-react';
import { PersonAvatar } from '@/components/team/TeamAvatar';
import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
} from '@/components/ui/alert-dialog';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import type { AgentOpTraceResult } from '@/services/chatApiClient';
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group';
import { Label } from '@/components/ui/label';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import {
    memo,
    useCallback,
    useContext,
    useEffect,
    useLayoutEffect,
    useMemo,
    useRef,
    useState,
    type ComponentProps,
    type KeyboardEvent as ReactKeyboardEvent,
} from 'react';
import { createPortal } from 'react-dom';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import remarkBreaks from 'remark-breaks';
import { remarkUserFilePaths } from '@/lib/remarkUserFilePaths';
import { openFileReferenceLive } from '@/lib/fileReference';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { toast } from 'sonner';
import { ReactionChips, ReactionPickerButton } from './MessageReactions';
import { useMessageReactions, useTouchLongPress } from '@/hooks/useMessageReactions';

/** Open a gallery-cached attachment in the sidebar preview; falls back to the system opener. */
async function openAttachmentInSidebar(url: string) {
    const abs = await workspaceApiClient.resolveAttachmentPath(url);
    if (abs && (await openFileReferenceLive(abs)) === 'opened') return;
    // No workspace sidebar here, or the cache file is gone — hand the URL to the system instead.
    window.systemFile?.openExternal?.(url).catch(() => {
        // Nothing more to try; the card simply stays put.
    });
}
import remarkMath from 'remark-math';
import rehypeKatex from 'rehype-katex';
// Streamdown only loads KaTeX's stylesheet once it renders math itself, so a
// prompt bubble with math in a thread whose replies had none showed every
// formula twice (the glyphs plus the unhidden MathML text: "𝑛n").
import 'katex/dist/katex.min.css';
import { DynamicToolUIPart, FileUIPart, ReasoningUIPart, TextUIPart, ToolUIPart, isToolUIPart } from 'ai';
import { resolveSkillNames } from '@/lib/skillNames';
import { useI18n, usePendingToolApprovalsByThread, useResolvedToolApprovalsByThread, useSkills } from '@/hooks';
import { MessageReplyQuote } from '@/components/chat/MessageReply';
import { useMessageReplyMenu } from '@/components/chat/useMessageReplyMenu';
import type { PendingToolApproval, ResolvedToolApproval } from '@/hooks/usePendingToolApprovals';
import type { ExtendedToolSelectionMode } from '@/constants/tools';
import { AUTO_TOOL_SELECTION } from '@/constants/tools';
import type { ReasoningEffort } from '@/components/ReasoningEffortAction';
import { UserMessageQuote } from '@/components/UserMessageQuote';
import { parseQuoteFromText } from '@/atoms/quote';
import { stripAppshotBlocks } from '@/atoms/appshot';
import { segmentUserText } from '@/lib/references/userText';
import { ReferenceChip } from '@/components/references/ReferenceChip';
import { useSetAtom } from 'jotai';
import { makeReferenceInsert, pendingReferenceInsertAtom } from '@/atoms/references';
import { MessageReferencesDialog } from '@/components/references/MessageReferencesDialog';
import { useAddScratchReference } from '@/components/references/scratchReferences';
import { referencesApiClient } from '@/services';
import { formatMessageUri, sanitizeReferenceLabel, stripInlineReferences } from '@/lib/references/core';
import { stripElementPickBlocks, PICKED_ELEMENTS_MARKER, previewHighlightAtom, type PickedElementCardItem } from '@/atoms/elementPick';
import { StreamingErrorBoundary } from '@/components/ErrorBoundary';
import { isGenerativeUITool } from '@/components/generative-ui';
import { GenerativeUIBlock } from '@/components/generative-ui/generative-ui-block';
import { collectTaskSubagentMessages } from '@/lib/subagentMessageUtils';
import { areToolPartsRenderEqual, shallowEqualObjectValues } from '@/lib/toolPartRenderEquality';
import { GFM_OPTIONS } from '@/lib/markdownGfm';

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

function getTaskToolTaskId(output: unknown): string | undefined {
    return output && typeof output === 'object' && 'taskId' in output && typeof output.taskId === 'string' ? output.taskId : undefined;
}

// Image component with loading state and legacy data URL support.
// The box is reserved at the image's final size before it loads whenever the
// size is knowable (base64 header sniff for data URLs; remembered natural size
// for URLs we've seen before), so rows don't grow under the reader.
const OptimizedImage = ({
    src,
    alt,
    className,
    maxHeight = '60vh',
    onClick,
    onContextMenu,
}: {
    src: string;
    alt: string;
    className?: string;
    /** CSS length the image must not exceed in height (mirrors the `max-h-*` utility in className). */
    maxHeight?: string;
    onClick?: () => void;
    onContextMenu?: (event: React.MouseEvent<HTMLImageElement>) => void;
}) => {
    const isDataUrl = src.startsWith('data:');
    const [blobUrl, setBlobUrl] = useState<string | null>(null);
    const dimsKey = isDataUrl ? `${src.length}_${src.slice(0, 96)}` : src;
    const dims = useMemo(() => (isDataUrl ? readImageDimensionsFromDataUrl(src) : null) ?? recallImageDimensions(dimsKey), [src, isDataUrl, dimsKey]);

    // Convert data URL to blob URL to avoid blocking the main thread
    useEffect(() => {
        if (!isDataUrl) {
            setBlobUrl(null);
            return;
        }

        let cancelled = false;
        let acquired = false;
        setBlobUrl(null);
        dataUrlToBlobUrlAsync(src).then(url => {
            if (!url) return;
            if (cancelled) {
                releaseBlobUrl(src);
                return;
            }
            acquired = true;
            setBlobUrl(url);
        });
        return () => {
            cancelled = true;
            if (acquired) releaseBlobUrl(src);
        };
    }, [src, isDataUrl]);

    const displaySrc = isDataUrl ? blobUrl : src;
    const remember = (e: React.SyntheticEvent<HTMLImageElement>) =>
        rememberImageDimensions(dimsKey, { width: e.currentTarget.naturalWidth, height: e.currentTarget.naturalHeight });

    if (dims) {
        // Wrapper owns the exact final box; the <img> just fills it.
        return (
            <span className={cn('block overflow-hidden bg-muted/40', className)} style={reservedImageBox(dims, maxHeight)} onClick={onClick}>
                {displaySrc && <img src={displaySrc} alt={alt} className="block h-full w-full object-contain" onContextMenu={onContextMenu} decoding="async" />}
            </span>
        );
    }

    // Unknown size (remote URL never seen before, or a data URL we can't sniff).
    if (!displaySrc) {
        return <div className={cn('bg-muted rounded-lg', className)} style={{ width: 256, height: 192 }} />;
    }

    return (
        <img
            src={displaySrc}
            alt={alt}
            className={className}
            style={{ maxHeight }}
            onClick={onClick}
            onContextMenu={onContextMenu}
            decoding="async"
            onLoad={remember}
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
    | { type: 'reasoning-with-images'; reasoningPart: ReasoningUIPart; imageParts: FileUIPart[]; startIndex: number }
    | { type: 'tool-group'; toolParts: Array<{ part: UIPart; index: number }>; startIndex: number }
    // A run of reasoning + plain tool calls rendered as one ActivitySegment
    // (the collapsed inner-monologue redesign). Interactive/standalone tools
    // (Task, AskUserQuestion, GenerativeUI, …) never join a segment.
    | { type: 'activity'; items: Array<{ part: UIPart; index: number }>; startIndex: number };

// Threshold: when a message has more than this many consecutive tool calls, auto-collapse them

/**
 * Transforms raw text parts containing <think>...</think> tags into ReasoningUIParts.
 * This ensures that models that stream reasoning as raw text get proper collapsible UI.
 */
function parseThinkTags(parts: UIPart[]): UIPart[] {
    const transformed: UIPart[] = [];
    const regex = /(?:<think>)([\s\S]*?)(?:<\/think>|$)/g;

    for (const part of parts) {
        if (!isTextPart(part) || typeof part.text !== 'string') {
            transformed.push(part);
            continue;
        }

        const text = part.text;
        let lastIndex = 0;
        let match;
        let foundThink = false;

        while ((match = regex.exec(text)) !== null) {
            foundThink = true;
            if (match.index > lastIndex) {
                const beforeText = text.substring(lastIndex, match.index);
                if (beforeText) {
                    transformed.push({ ...part, text: beforeText });
                }
            }

            const reasoningText = match[1];
            const isUnclosed = match[0].indexOf('</think>') === -1;

            transformed.push({
                type: 'reasoning',
                text: reasoningText,
                details: [],
                state: isUnclosed ? 'streaming' : 'complete',
            } as ReasoningUIPart);

            lastIndex = match.index + match[0].length;
        }

        if (!foundThink) {
            transformed.push(part);
        } else if (lastIndex < text.length) {
            const remainingText = text.substring(lastIndex);
            if (remainingText) {
                transformed.push({ ...part, text: remainingText });
            }
        }
    }

    return transformed;
}

type AcpChildrenByTask = Map<string, Array<{ part: UIPart; index: number }>>;

function getPartToolCallId(part: unknown): string | undefined {
    const id = (part as { toolCallId?: unknown })?.toolCallId;
    return typeof id === 'string' && id ? id : undefined;
}

/**
 * ACP subagent nesting: tool parts tagged with `parentToolCallId` (from
 * acp-extension-claude's forwarded parent_tool_use_id) belong INSIDE their parent
 * Task card. Compute the message-wide map (parent Task id → child parts) and the set
 * of child tool call ids so they can be excluded from top-level grouping. Message-wide
 * (not per-group) because an async/background subagent's tool calls are interleaved
 * with agent text and land in different tool groups than the Task.
 */
function buildAcpChildMap(parts: NonNullable<ChatMessage['message']['parts']>): {
    acpChildrenByTask: AcpChildrenByTask;
    childToolCallIds: Set<string>;
    childPartIndexes: Set<number>;
} {
    const taskToolCallIds = new Set<string>();
    for (const part of parts) {
        if (isToolUIPart(part) || isDynamicToolPart(part)) {
            if (extractRawToolName(part as ToolUIPart | DynamicToolUIPart) === 'Task') {
                const id = getPartToolCallId(part);
                if (id) taskToolCallIds.add(id);
            }
        }
    }
    const acpChildrenByTask: AcpChildrenByTask = new Map();
    const childToolCallIds = new Set<string>();
    const childPartIndexes = new Set<number>();
    parts.forEach((part, index) => {
        // The subagent's own text and thinking, read from its transcript on the
        // server (acp-extension-claude forwards only its tool calls).
        const subagentWords = isRecord(part) && (part.type === 'text' || part.type === 'reasoning');
        if (!(isToolUIPart(part) || isDynamicToolPart(part) || subagentWords)) return;
        const parentId = (part as { parentToolCallId?: unknown }).parentToolCallId;
        // Only nest when the parent Task is actually present in this message.
        if (typeof parentId === 'string' && parentId && taskToolCallIds.has(parentId)) {
            const id = subagentWords ? undefined : getPartToolCallId(part);
            if (id) childToolCallIds.add(id);
            childPartIndexes.add(index);
            const arr = acpChildrenByTask.get(parentId) ?? [];
            arr.push({ part: part as UIPart, index });
            acpChildrenByTask.set(parentId, arr);
        }
    });
    return { acpChildrenByTask, childToolCallIds, childPartIndexes };
}

/** Wrap ACP subagent child tool parts as a synthetic subagent message for TaskToolBlock. */
function buildAcpSubagentMessages(
    acpChildParts: Array<{ part: UIPart; index: number }> | undefined,
    taskId: string | undefined,
    toolCallId: string,
    messageId: string
): SubagentMessage[] {
    if (!acpChildParts || acpChildParts.length === 0) return [];
    return [
        {
            taskId: taskId ?? toolCallId,
            message: {
                id: `${messageId}-acp-sub-${toolCallId}`,
                role: 'assistant',
                parts: acpChildParts.map(child => child.part),
            } as unknown as SubagentMessage['message'],
            isStreaming: false,
        } as SubagentMessage,
    ];
}

/**
 * AskUserQuestion always renders as its own standalone block (never folded into a
 * collapsed "N tool calls" group), so the answer summary the user submitted stays
 * visible in the thread instead of hiding behind a group header.
 */
/**
 * Tools that render as their own standalone block and never fold into an
 * ActivitySegment: subagent cards, interactive question cards, generative UI,
 * completion summaries.
 */
function isStandaloneToolPart(part: UIPart): boolean {
    if (!(isToolUIPart(part) || isDynamicToolPart(part))) return false;
    const raw = extractRawToolName(part as ToolUIPart | DynamicToolUIPart);
    if (raw === 'Task' || isAttemptCompletionToolName(raw)) return true;
    if (isGenerativeUITool(raw)) return true;
    return normalizeToolName(raw) === 'ask_user_question';
}

/**
 * A finished tool call whose result is an image (BrowserScreenshot, Read on an
 * image, MCP image content). Its picture renders right below the activity
 * segment that holds it, so the segment must END at this call — otherwise the
 * live segment keeps absorbing later tool calls and the screenshot is pushed
 * under each new row, trailing the bottom of the reply instead of staying
 * where it was taken.
 */
function isImageResultToolPart(part: UIPart): boolean {
    if (!(isToolUIPart(part) || isDynamicToolPart(part))) return false;
    return extractToolImagePayload('output' in part ? part.output : undefined) !== null;
}

// eslint-disable-next-line react-refresh/only-export-components
export function groupPartsForRendering(originalParts: NonNullable<ChatMessage['message']['parts']>): {
    groups: GroupedPart[];
    acpChildrenByTask: AcpChildrenByTask;
} {
    const parts = parseThinkTags(originalParts);
    const { acpChildrenByTask, childToolCallIds, childPartIndexes } = buildAcpChildMap(parts);
    const groups: GroupedPart[] = [];
    // The open activity segment: consecutive reasoning + plain tool calls fold
    // into one segment; any other part type closes it.
    let activity: { items: Array<{ part: UIPart; index: number }>; startIndex: number } | null = null;
    const flushActivity = () => {
        if (activity && activity.items.length > 0) {
            groups.push({ type: 'activity', items: activity.items, startIndex: activity.startIndex });
        }
        activity = null;
    };
    const pushActivityItem = (part: UIPart, index: number) => {
        if (!activity) activity = { items: [], startIndex: index };
        activity.items.push({ part, index });
    };
    let i = 0;

    while (i < parts.length) {
        const part = parts[i];

        // ACP subagent child tool parts render nested inside their Task card, so skip
        // them here — they must not form their own top-level group / single tool.
        const partToolCallId = isToolUIPart(part) || isDynamicToolPart(part) ? getPartToolCallId(part) : undefined;
        if ((partToolCallId && childToolCallIds.has(partToolCallId)) || childPartIndexes.has(i)) {
            i++;
            continue;
        }

        // step-start markers are invisible separators — they must not split an
        // activity segment (that's what caused stacks of "1 tool used" rows).
        if (isRecord(part) && (part as { type?: string }).type === 'step-start') {
            i++;
            continue;
        }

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

            if (thinkingImages.length > 0) {
                // Rare image-thinking case keeps the dedicated reasoning block.
                flushActivity();
                groups.push({
                    type: 'reasoning-with-images',
                    reasoningPart: part,
                    imageParts: thinkingImages,
                    startIndex: i,
                });
                i = i + 1 + thinkingImages.length;
            } else {
                pushActivityItem(part, i);
                i++;
            }
        } else if (isToolUIPart(part) || isDynamicToolPart(part)) {
            if (isStandaloneToolPart(part)) {
                flushActivity();
                groups.push({ type: 'single', part, index: i });
            } else {
                pushActivityItem(part, i);
                // The image renders below its segment: close the segment here
                // so the picture stays at the point it was taken.
                if (isImageResultToolPart(part)) flushActivity();
            }
            i++;
        } else {
            // Skip interior empty text parts. Multi-step turns emit blank text parts
            // between reasoning/tool steps; each still renders a py-2 wrapper (a ~13px
            // phantom block + its space-y gaps) that breaks the uniform vertical rhythm.
            // Keep a trailing empty text part so the streaming cursor still has an anchor.
            if (isTextPart(part) && !part.text.trim() && i !== parts.length - 1) {
                i++;
                continue;
            }
            flushActivity();
            groups.push({ type: 'single', part, index: i });
            i++;
        }
    }
    flushActivity();

    return { groups, acpChildrenByTask };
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

function getToolExecutionDuration(part: ToolUIPart | DynamicToolUIPart): number | undefined {
    const candidate = (part as { executionDurationMs?: unknown }).executionDurationMs;
    return typeof candidate === 'number' && Number.isFinite(candidate) ? candidate : undefined;
}

/**
 * Safely extract raw tool name from a tool part.
 * Some providers return toolName as an object with {id, name} instead of a string.
 */
function extractRawToolName(part: ToolUIPart | DynamicToolUIPart): string {
    if (part.type === 'dynamic-tool') {
        const rawToolName = part.toolName;
        if (typeof rawToolName === 'string') {
            return rawToolName || 'dynamic-tool';
        }
        // Handle case where toolName is an object with id/name
        if (rawToolName && typeof rawToolName === 'object') {
            const obj = rawToolName as Record<string, unknown>;
            if (typeof obj.name === 'string') return obj.name;
            if (typeof obj.id === 'string') return obj.id;
        }
        return 'dynamic-tool';
    }
    return part.type.replace(/^tool-/, '');
}

function getToolExecutionStartedAt(part: ToolUIPart | DynamicToolUIPart): number | undefined {
    const candidate = (part as { executionStartedAt?: unknown }).executionStartedAt;
    return typeof candidate === 'number' && Number.isFinite(candidate) ? candidate : undefined;
}

const TOOL_CALL_DUPLICATE_SUFFIX_RE = /_dup_\d+$/;

function canonicalizeToolCallId(toolCallId: string): string {
    return toolCallId.replace(TOOL_CALL_DUPLICATE_SUFFIX_RE, '');
}

function getApprovalToolCallId(approval: PendingToolApproval): string | undefined {
    const toolCallId = approval.metadata?.toolCallId;
    return typeof toolCallId === 'string' && toolCallId.trim() ? toolCallId : undefined;
}

type PersistedApprovalDecision = {
    action: 'allow_once' | 'allow_always' | 'deny' | 'deny_with_reason';
    reason?: string;
    decidedAt?: number;
};

function getPersistedApprovalDecision(part: ToolUIPart | DynamicToolUIPart): PersistedApprovalDecision | null {
    const rawDecision = (part as { approvalDecision?: unknown }).approvalDecision;
    if (!rawDecision || typeof rawDecision !== 'object') {
        return null;
    }

    const action = (rawDecision as { action?: unknown }).action;
    if (action !== 'allow_once' && action !== 'allow_always' && action !== 'deny' && action !== 'deny_with_reason') {
        return null;
    }

    const reason = (rawDecision as { reason?: unknown }).reason;
    const decidedAt = (rawDecision as { decidedAt?: unknown }).decidedAt;

    return {
        action,
        reason: typeof reason === 'string' && reason.trim() ? reason : undefined,
        decidedAt: typeof decidedAt === 'number' && Number.isFinite(decidedAt) ? decidedAt : undefined,
    };
}

function formatApprovalDecisionLabel(action: PersistedApprovalDecision['action']): string {
    switch (action) {
        case 'allow_always':
            return i18n.t('chat.toolPermission.alwaysAllow');
        case 'allow_once':
            return i18n.t('chat.toolPermission.allowOnce');
        case 'deny_with_reason':
            return i18n.t('chat.toolPermission.denyWithReason');
        case 'deny':
            return i18n.t('chat.toolPermission.deny');
        default:
            return action;
    }
}

function toPersistedApprovalDecision(resolution: ResolvedToolApproval): PersistedApprovalDecision {
    return {
        action: resolution.action,
        reason: typeof resolution.reason === 'string' && resolution.reason.trim() ? resolution.reason : undefined,
        decidedAt: resolution.decidedAt,
    };
}

function formatDuration(ms: number): string {
    if (ms >= 1000) {
        const seconds = ms / 1000;
        return seconds >= 10 ? `${Math.round(seconds)} s` : `${seconds.toFixed(1)} s`;
    }
    return `${ms} ms`;
}

// Module-level map so fallback start times survive component remounts (e.g. tool group collapse/expand)
const _toolFallbackStartTimes = new Map<string, number>();

function useLiveToolDuration(part: ToolUIPart | DynamicToolUIPart): number | undefined {
    const reportedDuration = getToolExecutionDuration(part);
    const executionStartedAt = getToolExecutionStartedAt(part);
    const [liveDuration, setLiveDuration] = useState<number | undefined>(reportedDuration);
    const intervalRef = useRef<number | null>(null);

    useEffect(() => {
        setLiveDuration(reportedDuration);
        // Clear fallback when we have final duration
        if (reportedDuration != null) {
            _toolFallbackStartTimes.delete(part.toolCallId);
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
            // Backward compatibility: use module-level map to persist across remounts
            if (!_toolFallbackStartTimes.has(part.toolCallId)) {
                _toolFallbackStartTimes.set(part.toolCallId, performance.now());
            }
            const fallbackStart = _toolFallbackStartTimes.get(part.toolCallId)!;
            getElapsed = () => Math.max(0, Math.round(performance.now() - fallbackStart));
        }

        const updateDuration = () => {
            setLiveDuration(getElapsed());
        };

        updateDuration(); // Update immediately
        // The label only displays tenths of a second below 10s and whole
        // seconds afterwards. Updating the entire tool card 8x/sec creates
        // needless work while its output is already streaming.
        intervalRef.current = window.setInterval(updateDuration, 1000);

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

type MenuDetailKind = 'usage' | 'context';
type MenuDirection = 'up' | 'down';

type ImageContextMenuState = {
    top: number;
    left: number;
    direction: MenuDirection;
    url: string;
    filename?: string;
};

function getSafeMenuPosition(clientX: number, clientY: number): { left: number; top: number; direction: MenuDirection } {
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
}

/**
 * Convert absolute file paths in tool names to relative paths.
 * Tool names from ACP providers often include full paths like "Edit /Users/.../artifacts/{id}/src/file.jsx"
 * This function converts them to "Edit src/file.jsx" for better readability.
 */
function formatToolNameWithRelativePath(toolName: unknown): string {
    // Guard against non-string input (can happen with dynamic tool parts)
    if (typeof toolName !== 'string') {
        // Handle case where toolName is an object with id/name (some providers return this)
        if (toolName && typeof toolName === 'object') {
            const obj = toolName as Record<string, unknown>;
            if (typeof obj.name === 'string') return obj.name;
            if (typeof obj.id === 'string') return obj.id;
        }
        return String(toolName ?? 'unknown');
    }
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

// --- Collapsed Tool Group ---
// Module-level map to persist collapsed state across virtual list unmount/mount cycles
const toolGroupCollapsedState = new Map<string, boolean>();

interface CollapsedToolGroupProps {
    messageId: string;
    toolParts: Array<{ part: UIPart; index: number }>;
    startIndex: number;
    isStreaming?: boolean;
    pendingApprovalByToolCallId: Map<string, PendingToolApproval>;
    optimisticApprovalDecisionByToolCallId: Map<string, PersistedApprovalDecision>;
    isLastGroup?: boolean;
    messageRole?: string;
    subagentMessages?: Map<string, SubagentMessage>;
    acpChildrenByTask?: AcpChildrenByTask;
    onResumeInterruptedTask?: (taskId: string) => Promise<void> | void;
    threadId?: string;
}

const CollapsedToolGroup = memo(function CollapsedToolGroup({
    messageId,
    toolParts,
    startIndex,
    isStreaming,
    pendingApprovalByToolCallId,
    optimisticApprovalDecisionByToolCallId,
    isLastGroup,
    messageRole,
    subagentMessages,
    acpChildrenByTask,
    onResumeInterruptedTask,
    threadId,
}: CollapsedToolGroupProps) {
    const stateKey = `${messageId}-toolgroup-${startIndex}`;

    // ACP subagent child tool parts are already excluded from `toolParts` upstream
    // (groupPartsForRendering), and their nesting map (`acpChildrenByTask`) is passed in
    // message-wide — so here `toolParts` are all top-level.

    // Default: collapse when there are 2+ tool calls
    const [isCollapsed, setIsCollapsed] = useState(() => {
        return toolGroupCollapsedState.get(stateKey) ?? toolParts.length > 1;
    });

    // Persist collapsed state
    const handleToggle = useCallback(() => {
        setIsCollapsed(prev => {
            const next = !prev;
            toolGroupCollapsedState.set(stateKey, next);
            return next;
        });
    }, [stateKey]);

    // Count completed / running / error tools
    const summary = useMemo(() => {
        let completed = 0;
        let running = 0;
        let error = 0;
        for (const { part } of toolParts) {
            if (isToolUIPart(part) || isDynamicToolPart(part)) {
                const p = part as ToolUIPart | DynamicToolUIPart;
                if (p.state === 'output-available') completed++;
                else if (p.state === 'output-error' || p.state === 'output-denied') error++;
                else running++;
            }
        }
        return { completed, running, error, total: toolParts.length };
    }, [toolParts]);

    // Show collapsible header when there are 2+ tool calls
    const showHeader = toolParts.length > 1;

    const showCollapsedCursor = isStreaming && isLastGroup && messageRole === 'assistant';

    if (isCollapsed && showHeader) {
        return (
            <div className={cn(showCollapsedCursor && 'with-streaming-cursor')}>
                <button
                    type="button"
                    className="group flex w-full min-w-[300px] items-center gap-2 rounded-lg -ml-2.5 px-2.5 py-2 text-sm text-muted-foreground transition-colors duration-150 hover:bg-muted/50"
                    onClick={handleToggle}
                >
                    <Wrench className="size-4 shrink-0 text-muted-foreground" />
                    <span className="font-medium">{summary.total} tool calls</span>
                    <span className="flex items-center gap-1.5 text-xs">
                        {summary.completed > 0 && (
                            <span className="inline-flex items-center gap-1 text-emerald-600/60 dark:text-emerald-400/50">✓ {summary.completed}</span>
                        )}
                        {summary.running > 0 && (
                            <span className="inline-flex items-center gap-1 text-amber-600/60 dark:text-amber-400/50">⏳ {summary.running}</span>
                        )}
                        {summary.error > 0 && <span className="inline-flex items-center gap-1 text-red-600/60 dark:text-red-400/50">✗ {summary.error}</span>}
                    </span>
                    <ChevronDown className="size-4 shrink-0 text-muted-foreground ml-auto" />
                </button>
            </div>
        );
    }

    return (
        <div className="min-w-[300px] space-y-2">
            {showHeader && (
                <button
                    type="button"
                    className="group flex w-full items-center gap-2 rounded-lg -ml-2.5 px-2.5 py-2 text-sm text-muted-foreground transition-colors duration-150 hover:bg-muted/50"
                    onClick={handleToggle}
                >
                    <Wrench className="size-4 shrink-0 text-muted-foreground" />
                    <span className="font-medium">{summary.total} tool calls</span>
                    <ChevronDown className="size-4 shrink-0 text-muted-foreground ml-auto rotate-180" />
                </button>
            )}
            {toolParts.map(({ part, index: i }) => {
                if (!(isToolUIPart(part) || isDynamicToolPart(part))) return null;
                const toolPart = part as ToolUIPart | DynamicToolUIPart;
                const showCursor = isStreaming && isLastGroup && messageRole === 'assistant' && i === toolParts[toolParts.length - 1].index;

                const rawToolName = extractRawToolName(toolPart);
                if (rawToolName === 'Task') {
                    const toolOutput = 'output' in toolPart ? toolPart.output : undefined;
                    const taskId = getTaskToolTaskId(toolOutput);
                    const taskSubagentMessages = collectTaskSubagentMessages(subagentMessages, {
                        taskId,
                        parentToolCallId: toolPart.toolCallId,
                    });
                    // ACP (claude-code-acp / acp-extension-claude): the subagent's inner tool
                    // calls arrive as sibling tool parts tagged with parentToolCallId. Wrap them
                    // (gathered message-wide) as a synthetic subagent message so the Task card
                    // renders them nested, just like native subagent transcripts.
                    const acpSubagentMessages = buildAcpSubagentMessages(acpChildrenByTask?.get(toolPart.toolCallId), taskId, toolPart.toolCallId, messageId);
                    const combinedSubagentMessages = [...taskSubagentMessages, ...acpSubagentMessages];
                    return (
                        <div key={`${messageId}-${i}`} className={showCursor ? 'with-streaming-cursor' : undefined}>
                            <TaskToolBlock
                                part={toolPart as ToolUIPart}
                                subagentMessages={combinedSubagentMessages}
                                messageStreaming={isStreaming}
                                onResumeTask={onResumeInterruptedTask}
                            />
                        </div>
                    );
                }

                if (rawToolName === 'TaskOutput') {
                    // The sibling Task card already renders the subagent transcript (keyed by the same
                    // task_id). Re-rendering the whole transcript here for every TaskOutput poll
                    // duplicated the conversation N times and made virtua thrash item heights (the
                    // "two identical conversations + jumping UI" bug). TaskOutput now shows only its
                    // own result summary; the Task card stays the single owner of the transcript.
                    return (
                        <div key={`${messageId}-${i}`} className={showCursor ? 'with-streaming-cursor' : undefined}>
                            <TaskOutputToolBlock part={toolPart as ToolUIPart} />
                        </div>
                    );
                }

                if (isAttemptCompletionToolName(rawToolName)) {
                    return (
                        <div key={`${messageId}-${i}`} className={showCursor ? 'with-streaming-cursor' : undefined}>
                            <AttemptCompletionBlock part={toolPart} />
                        </div>
                    );
                }

                // Check if this is a registered Generative UI component
                if (isGenerativeUITool(rawToolName)) {
                    return (
                        <div key={`${messageId}-${i}`} className={showCursor ? 'with-streaming-cursor' : undefined}>
                            <GenerativeUIBlock part={toolPart} toolName={rawToolName} />
                        </div>
                    );
                }

                return (
                    <div key={`${messageId}-${i}`} className={showCursor ? 'with-streaming-cursor' : undefined}>
                        <ToolCallBlock
                            part={toolPart}
                            threadId={threadId}
                            approval={
                                pendingApprovalByToolCallId.get(toolPart.toolCallId) ??
                                pendingApprovalByToolCallId.get(canonicalizeToolCallId(toolPart.toolCallId))
                            }
                            optimisticApprovalDecision={
                                optimisticApprovalDecisionByToolCallId.get(toolPart.toolCallId) ??
                                optimisticApprovalDecisionByToolCallId.get(canonicalizeToolCallId(toolPart.toolCallId))
                            }
                        />
                    </div>
                );
            })}
        </div>
    );
});

interface ToolCallBlockProps {
    part: ToolUIPart | DynamicToolUIPart;
    approval?: PendingToolApproval;
    optimisticApprovalDecision?: PersistedApprovalDecision;
    /** Enables annotate-to-edit in the lightbox for inline image results. */
    threadId?: string;
    /** The parent (ActivitySegment) already renders image results — don't double them here. */
    suppressInlineImages?: boolean;
    /** Segment context: render only the tool's CONTENT (input/output/diff), no
     * card header — the segment's terse row IS the header. Content arrives open. */
    headless?: boolean;
}

function areToolCallBlockPropsEqual(left: ToolCallBlockProps, right: ToolCallBlockProps): boolean {
    return (
        left.threadId === right.threadId &&
        left.suppressInlineImages === right.suppressInlineImages &&
        left.headless === right.headless &&
        areToolPartsRenderEqual(left.part as unknown as Record<string, unknown>, right.part as unknown as Record<string, unknown>) &&
        shallowEqualObjectValues(left.approval, right.approval) &&
        shallowEqualObjectValues(left.optimisticApprovalDecision, right.optimisticApprovalDecision)
    );
}

const ToolCallBlock = memo(function ToolCallBlock({
    part,
    approval,
    optimisticApprovalDecision,
    threadId,
    suppressInlineImages,
    headless,
}: ToolCallBlockProps) {
    const rawToolName = extractRawToolName(part);
    const toolName = formatToolNameWithRelativePath(rawToolName);
    const persistedApprovalDecision = getPersistedApprovalDecision(part);
    const [localOptimisticApprovalDecision, setLocalOptimisticApprovalDecision] = useState<PersistedApprovalDecision | undefined>(undefined);
    const effectiveApprovalDecision = persistedApprovalDecision ?? localOptimisticApprovalDecision ?? optimisticApprovalDecision;
    const metadata: Array<{ label: string; value: string }> = [{ label: 'Call ID', value: part.toolCallId }];
    if ('providerExecuted' in part && typeof part.providerExecuted === 'boolean') {
        metadata.push({ label: 'Executed by provider', value: part.providerExecuted ? 'yes' : 'no' });
    }
    const durationMs = useLiveToolDuration(part);
    const formattedDuration = typeof durationMs === 'number' ? formatDuration(durationMs) : undefined;
    if (formattedDuration) {
        metadata.push({ label: 'Duration', value: formattedDuration });
    }

    const { settings } = useSettings();
    const toolCardDefaultExpand = settings?.ui?.toolCardDefaultExpand ?? 'auto';
    const isBashTool = toolName === 'Bash';
    const isAutoExpandTool = toolName === 'Edit' || toolName === 'Write' || isBashTool;
    const settingsAutoExpand = toolCardDefaultExpand === 'always' ? true : toolCardDefaultExpand === 'never' ? false : isAutoExpandTool;
    const shouldAutoExpand = headless ? true : settingsAutoExpand;
    const isDangerApproval = approval?.type === 'danger';
    const [isRespondingApproval, setIsRespondingApproval] = useState(false);
    const [showDenyReasonInput, setShowDenyReasonInput] = useState(false);
    const [denyReason, setDenyReason] = useState('');

    useEffect(() => {
        setShowDenyReasonInput(false);
        setDenyReason('');
    }, [approval?.requestId]);

    useEffect(() => {
        setLocalOptimisticApprovalDecision(undefined);
    }, [approval?.requestId]);

    const respondApproval = useCallback(
        async (response: boolean | { action: 'allow_once' | 'allow_always' | 'deny' | 'deny_with_reason'; reason?: string }) => {
            if (!approval || isRespondingApproval) return;
            const decidedAt = Date.now();
            if (typeof response === 'boolean') {
                setLocalOptimisticApprovalDecision({
                    action: response ? 'allow_once' : 'deny',
                    decidedAt,
                });
            } else {
                setLocalOptimisticApprovalDecision({
                    action: response.action,
                    reason: typeof response.reason === 'string' && response.reason.trim() ? response.reason : undefined,
                    decidedAt,
                });
            }
            setIsRespondingApproval(true);
            try {
                await window.toolApprovalDialog?.respond(approval.requestId, response);
            } catch (error) {
                setLocalOptimisticApprovalDecision(undefined);
                console.error('[ToolCallBlock] Failed to respond to tool approval:', error);
            } finally {
                setIsRespondingApproval(false);
            }
        },
        [approval, isRespondingApproval]
    );

    // AskUserQuestion renders a dedicated, always-visible answer summary (which
    // option the user submitted) instead of the generic collapsible JSON block —
    // the interactive card is dismissed once answered, so this is the durable,
    // in-thread record of the user's choice.
    const isAskUserQuestion = normalizeToolName(rawToolName) === 'ask_user_question';

    // Image results (Read on an image file, screenshots, MCP image content)
    // render inline below the card so the user sees them without expanding.
    const partOutput = 'output' in part ? part.output : undefined;
    const rawInlineImages = useMemo(() => extractToolImagePayload(partOutput), [partOutput]);
    const inlineImages = suppressInlineImages ? null : rawInlineImages;

    return (
        <div className="space-y-2 min-w-[300px]">
            {isAskUserQuestion ? (
                <AskUserQuestionResultCard
                    toolCallId={part.toolCallId}
                    input={'input' in part ? part.input : undefined}
                    output={'output' in part ? part.output : undefined}
                    state={part.state}
                />
            ) : (
                <ToolCollapsible defaultOpen={shouldAutoExpand}>
                    {!headless && (
                        <ToolHeader
                            type={toolName}
                            state={part.state}
                            durationLabel={formattedDuration}
                            toolName={toolName}
                            input={'input' in part ? part.input : undefined}
                        />
                    )}
                    {isBashTool ? (
                        <BashToolContent
                            input={'input' in part ? part.input : undefined}
                            output={'output' in part ? part.output : undefined}
                            errorText={'errorText' in part ? part.errorText : undefined}
                            streamingOutput={
                                'streamingOutput' in part ? (part as { streamingOutput?: { stdout: string; stderr: string } }).streamingOutput : undefined
                            }
                            isStreaming={part.state === 'input-available'}
                            bare={headless}
                        />
                    ) : (
                        <ToolContent>
                            <ToolInput
                                input={'input' in part ? part.input : undefined}
                                output={'output' in part ? part.output : undefined}
                                toolName={toolName}
                                bareDiff={headless}
                            />
                            {toolName === 'run_script' && part.state === 'input-available' && <PtcLiveCalls toolCallId={part.toolCallId} />}
                            {/* Headless Edit/Write shows ONLY the diff (ToolInput above) —
                                the raw result JSON and call metadata are noise there.
                                Errors still surface. */}
                            {!(headless && (toolName === 'Edit' || toolName === 'Write') && !('errorText' in part && part.errorText)) && (
                                <>
                                    <ToolOutput
                                        output={'output' in part ? part.output : undefined}
                                        errorText={'errorText' in part ? part.errorText : undefined}
                                        toolName={toolName}
                                        // The image is already on screen: below this card, or —
                                        // with suppressInlineImages — below the activity segment.
                                        // Expanding the card must not draw it a second time.
                                        suppressImages={!!rawInlineImages}
                                        defaultCollapsed={(toolName === 'Edit' || toolName === 'Write') && !headless}
                                        streamingOutput={
                                            'streamingOutput' in part
                                                ? (part as { streamingOutput?: { stdout: string; stderr: string } }).streamingOutput
                                                : undefined
                                        }
                                        isStreaming={part.state === 'input-available'}
                                    />
                                    {!headless && metadata.length > 0 && (
                                        <div className="flex flex-wrap gap-4 px-4 pb-4 text-xs text-muted-foreground">
                                            {metadata.map(item => (
                                                <span key={`${part.toolCallId}-${item.label}`}>
                                                    {item.label}: <span className="font-mono text-foreground">{item.value}</span>
                                                </span>
                                            ))}
                                        </div>
                                    )}
                                </>
                            )}
                        </ToolContent>
                    )}
                </ToolCollapsible>
            )}
            {inlineImages && (
                <div className="space-y-2">
                    {inlineImages.images.map((img, idx) => (
                        <ToolResultImage
                            key={idx}
                            base64={img.base64}
                            url={img.url}
                            mime={img.mime}
                            alt={inlineImages.caption || 'Tool image result'}
                            className="max-w-full max-h-[60vh] cursor-pointer rounded-lg border object-contain transition-opacity hover:opacity-90"
                            onClick={src => {
                                window.lightboxWindow
                                    ?.open({
                                        images: [{ id: `${part.toolCallId}-img-${idx}`, mediaType: img.mime, url: src, threadId }],
                                        currentIndex: 0,
                                    })
                                    .catch(error => console.error('Failed to open tool image in lightbox:', error));
                            }}
                        />
                    ))}
                </div>
            )}
            {approval && !effectiveApprovalDecision && (
                <div
                    className={cn(
                        'rounded-xl border px-3.5 py-3 backdrop-blur-[1px] shadow-[0_2px_6px_rgba(15,23,42,0.08),0_6px_18px_rgba(15,23,42,0.06),inset_0_1px_0_rgba(255,255,255,0.05)]',
                        isDangerApproval
                            ? 'border-destructive/35 bg-gradient-to-br from-destructive/[0.085] via-background/96 to-background/90'
                            : 'border-border/75 bg-gradient-to-br from-background/96 via-background/92 to-muted/35'
                    )}
                >
                    <div className="flex items-start gap-2">
                        <div
                            className={cn(
                                'mt-0.5 flex size-6 shrink-0 items-center justify-center rounded-md border',
                                isDangerApproval ? 'border-destructive/35 bg-destructive/12 text-destructive' : 'border-primary/30 bg-primary/12 text-primary'
                            )}
                        >
                            <ShieldAlert className="size-3.5" />
                        </div>
                        <div className="min-w-0 flex-1">
                            <div className="text-[11px] font-medium uppercase tracking-[0.12em] text-muted-foreground/80">
                                {i18n.t('chat.permissionRequest')}
                            </div>
                            <div className="mt-0.5 text-sm font-semibold leading-tight">
                                {approval.title || i18n.t('chat.toolPermission.toolPermissionRequired')}
                            </div>
                            <pre className="mt-2 max-h-36 overflow-y-auto whitespace-pre-wrap break-words rounded-lg border border-border/60 bg-background/45 px-2.5 py-2 text-[12px] leading-relaxed text-foreground/85">
                                {approval.message}
                            </pre>
                            {showDenyReasonInput && (
                                <input
                                    type="text"
                                    value={denyReason}
                                    onChange={event => setDenyReason(event.target.value)}
                                    placeholder={i18n.t('chat.denialReasonPlaceholder')}
                                    className={cn(
                                        'mt-2 h-9 w-full rounded-lg border bg-background/70 px-3 text-xs text-foreground placeholder:text-muted-foreground/70',
                                        'focus-visible:outline-none focus-visible:ring-2',
                                        isDangerApproval
                                            ? 'border-destructive/35 focus-visible:ring-destructive/35'
                                            : 'border-primary/30 focus-visible:ring-primary/30'
                                    )}
                                    disabled={isRespondingApproval}
                                />
                            )}
                            <div className="mt-2.5 flex flex-wrap justify-end gap-2">
                                <Button
                                    size="sm"
                                    variant="outline"
                                    disabled={isRespondingApproval}
                                    className="h-9 rounded-lg border-destructive/35 bg-background/55 px-4 text-sm font-semibold text-destructive shadow-[0_1px_3px_rgba(15,23,42,0.08),0_3px_8px_rgba(15,23,42,0.05),inset_0_1px_0_rgba(255,255,255,0.04)] hover:border-destructive/55 hover:bg-destructive/12"
                                    onClick={() => {
                                        void respondApproval({ action: 'deny' });
                                    }}
                                >
                                    {approval.cancelLabel || i18n.t('chat.toolPermission.deny')}
                                </Button>
                                <Button
                                    size="sm"
                                    variant="outline"
                                    disabled={isRespondingApproval || (showDenyReasonInput && !denyReason.trim())}
                                    className={cn(
                                        'h-9 rounded-lg px-4 text-sm font-semibold shadow-[0_1px_3px_rgba(15,23,42,0.08),0_3px_8px_rgba(15,23,42,0.05),inset_0_1px_0_rgba(255,255,255,0.04)]',
                                        showDenyReasonInput
                                            ? 'border-primary/35 bg-primary/12 text-primary hover:bg-primary/18'
                                            : 'border-border/75 bg-background/55 text-foreground/85 hover:bg-muted/65'
                                    )}
                                    onClick={() => {
                                        if (!showDenyReasonInput) {
                                            setShowDenyReasonInput(true);
                                            return;
                                        }
                                        const trimmedReason = denyReason.trim();
                                        if (!trimmedReason) return;
                                        void respondApproval({ action: 'deny_with_reason', reason: trimmedReason });
                                    }}
                                >
                                    {showDenyReasonInput ? i18n.t('chat.toolPermission.submitDenyReason') : i18n.t('chat.toolPermission.denyWithReason')}
                                </Button>
                                <Button
                                    size="sm"
                                    variant={approval.type === 'danger' ? 'destructive' : 'default'}
                                    disabled={isRespondingApproval}
                                    className="h-9 rounded-lg px-4 text-sm font-semibold shadow-[0_1px_3px_rgba(15,23,42,0.12),0_3px_8px_rgba(15,23,42,0.08),inset_0_1px_0_rgba(255,255,255,0.06)]"
                                    onClick={() => {
                                        void respondApproval({ action: 'allow_once' });
                                    }}
                                >
                                    {approval.confirmLabel || i18n.t('chat.toolPermission.allow')}
                                </Button>
                                <Button
                                    size="sm"
                                    variant="outline"
                                    disabled={isRespondingApproval}
                                    className="h-9 rounded-lg border-primary/35 bg-primary/12 px-4 text-sm font-semibold text-primary shadow-[0_1px_3px_rgba(15,23,42,0.08),0_3px_8px_rgba(15,23,42,0.05),inset_0_1px_0_rgba(255,255,255,0.04)] hover:bg-primary/20"
                                    onClick={() => {
                                        void respondApproval({ action: 'allow_always' });
                                    }}
                                >
                                    {i18n.t('chat.toolPermission.alwaysAllow')}
                                </Button>
                            </div>
                        </div>
                    </div>
                </div>
            )}
            {effectiveApprovalDecision && (
                <div className="flex items-center gap-1.5 -ml-2.5 px-2.5 py-2">
                    {effectiveApprovalDecision.action === 'deny' || effectiveApprovalDecision.action === 'deny_with_reason' ? (
                        <ShieldAlert className="size-3 shrink-0 text-destructive" />
                    ) : (
                        <Check className="size-3 shrink-0 text-emerald-500" />
                    )}
                    <span className="text-xs text-muted-foreground">{formatApprovalDecisionLabel(effectiveApprovalDecision.action)}</span>
                    {effectiveApprovalDecision.reason && <span className="text-xs text-muted-foreground/70">· {effectiveApprovalDecision.reason}</span>}
                </div>
            )}
        </div>
    );
}, areToolCallBlockPropsEqual);

// Memoized text part renderer
interface TextPartProps {
    messageId: string;
    partIndex: number;
    text: string;
    isUser: boolean;
    isStreaming: boolean;
    artifacts: Artifact[];
    searchResults?: WebSearchResultItem[];
    slashSelectedSkills?: Array<{ id: string; name: string }>;
}

// Delayed Christmas control to avoid conflicts with streaming markdown renderer
const DelayedChristmasControl = memo(function DelayedChristmasControl() {
    const [show, setShow] = useState(false);

    useEffect(() => {
        const timer = setTimeout(() => setShow(true), 150);
        return () => clearTimeout(timer);
    }, []);

    if (!show) return null;
    return <ChristmasControl />;
});

// Helper to render text with Christmas marker replaced by ChristmasControl component
function renderTextWithChristmasControl(text: string, renderContent: (content: string, key: string) => React.ReactNode, baseKey: string): React.ReactNode {
    if (!text.includes(CHRISTMAS_MARKER)) {
        return renderContent(text, baseKey);
    }

    const parts = text.split(CHRISTMAS_MARKER);
    return (
        <>
            {parts.map((part, index) => (
                <span key={`${baseKey}-christmas-${index}`}>
                    {part && renderContent(part, `${baseKey}-part-${index}`)}
                    {index < parts.length - 1 && <DelayedChristmasControl />}
                </span>
            ))}
        </>
    );
}

// Some models (notably Claude via the subscription CLI) occasionally *narrate* a
// tool call as literal italic text like `*[Tool: bash]*` instead of emitting a real
// tool call. Those lines carry no content and render as noise — drop standalone ones
// so the message reads cleanly. Real tool calls render as their own cards.
const TOOL_PLACEHOLDER_LINE_RE = /^[ \t]*\*?[ \t]*\[Tool:[ \t]*[\w.\- ]+\][ \t]*\*?[ \t]*$/gm;
function stripToolPlaceholderLines(text: string): string {
    if (!text.includes('[Tool:')) return text;
    return text.replace(TOOL_PLACEHOLDER_LINE_RE, '').replace(/\n{3,}/g, '\n\n');
}

// System reminders (e.g. background-task-finished notices, injected context) arrive
// as `<system-reminder>…</system-reminder>` blocks inside a message. Rendered raw
// they look like garbage (tags + ANSI codes). Show them as a tidy, collapsible note.
const SYSTEM_REMINDER_RE = /<system-reminder>([\s\S]*?)<\/system-reminder>/g;

function splitSystemReminders(text: string): Array<{ type: 'text' | 'reminder'; content: string }> {
    const out: Array<{ type: 'text' | 'reminder'; content: string }> = [];
    let last = 0;
    let m: RegExpExecArray | null;
    SYSTEM_REMINDER_RE.lastIndex = 0;
    while ((m = SYSTEM_REMINDER_RE.exec(text)) !== null) {
        if (m.index > last) out.push({ type: 'text', content: text.slice(last, m.index) });
        out.push({ type: 'reminder', content: m[1] });
        last = m.index + m[0].length;
    }
    if (last < text.length) out.push({ type: 'text', content: text.slice(last) });
    return out;
}

const SystemReminderNote = memo(function SystemReminderNote({ content }: { content: string }) {
    const [open, setOpen] = useState(false);
    const clean = stripAnsi(content).trim();
    const summary =
        clean
            .split('\n')
            .map(l => l.trim())
            .filter(Boolean)[0] || 'System note';
    return (
        <div className="my-1.5 select-text rounded-md border border-border/60 bg-muted/40 text-xs not-prose">
            <button
                type="button"
                onClick={() => setOpen(v => !v)}
                className="flex w-full items-center gap-1.5 px-2.5 py-1.5 text-left text-muted-foreground transition-colors hover:text-foreground"
            >
                <Info className="size-3.5 shrink-0 opacity-70" />
                <span className="shrink-0 font-medium">{i18n.t('chat.systemNote')}</span>
                {!open && <span className="flex-1 truncate text-left opacity-60">{summary}</span>}
                <ChevronDown className={cn('ml-auto size-3.5 shrink-0 opacity-60 transition-transform', !open && '-rotate-90')} />
            </button>
            {open && (
                <pre className="max-h-72 overflow-auto whitespace-pre-wrap break-words border-t border-border/60 px-2.5 py-2 font-mono text-[11px] leading-relaxed text-muted-foreground">
                    {clean}
                </pre>
            )}
        </div>
    );
});

const isLightHex = (hex: string) => {
    const c = hex.replace('#', '');
    if (c.length < 6) return false;
    const r = parseInt(c.slice(0, 2), 16);
    const g = parseInt(c.slice(2, 4), 16);
    const b = parseInt(c.slice(4, 6), 16);
    return 0.299 * r + 0.587 * g + 0.114 * b > 160;
};

interface ImageEditMeta {
    r: Array<{ i: number; c: string; l: string }>;
    n?: string;
}

// Parse the `alma-image-edit:{json}` / `alma-mermaid-edit:{json}` marker the annotate-to-edit
// flows put on a system-reminder's first line. Drives an elegant card instead of raw
// "edit this…" markdown + a System note. `mermaid` distinguishes diagram-source edits.
function parseImageEditMeta(reminderContent: string): (ImageEditMeta & { mermaid: boolean }) | null {
    const trimmed = reminderContent.trimStart();
    const prefix = ['alma-image-edit:', 'alma-mermaid-edit:'].find(p => trimmed.startsWith(p));
    if (!prefix) return null;
    try {
        const data = JSON.parse(trimmed.slice(prefix.length).split('\n')[0]) as ImageEditMeta;
        return Array.isArray(data.r) ? { ...data, mermaid: prefix === 'alma-mermaid-edit:' } : null;
    } catch {
        return null;
    }
}

const ImageEditMessageCard = memo(function ImageEditMessageCard({ meta, title }: { meta: ImageEditMeta; title: string }) {
    return (
        <div className="not-prose my-2 rounded-xl border border-border bg-card/40 p-3">
            <div className="mb-2.5 flex items-center gap-2">
                <span className="flex size-6 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary">
                    <SquareDashedMousePointer className="size-3.5" />
                </span>
                <span className="text-sm font-medium text-foreground">{title}</span>
            </div>
            <div className="space-y-1.5">
                {meta.r.map(region => (
                    <div key={region.i} className="flex items-start gap-2">
                        <span
                            className="mt-px flex size-5 shrink-0 items-center justify-center rounded-full text-[11px] font-bold"
                            style={{ backgroundColor: region.c, color: isLightHex(region.c) ? '#111' : '#fff' }}
                        >
                            {region.i}
                        </span>
                        <span className="text-sm leading-relaxed text-foreground">{region.l}</span>
                    </div>
                ))}
            </div>
            {meta.n && <p className="mt-2 border-t border-border/60 pt-2 text-xs text-muted-foreground">{meta.n}</p>}
        </div>
    );
});

interface PickedElementsMeta {
    els: PickedElementCardItem[];
}

// Parse the `alma-picked-elements:{json}` marker the preview element-picker puts
// on a system-reminder line — drives a rich element card instead of raw text.
function parsePickedElementsMeta(reminderContent: string): PickedElementsMeta | null {
    const trimmed = reminderContent.trimStart();
    if (!trimmed.startsWith(PICKED_ELEMENTS_MARKER)) return null;
    try {
        const data = JSON.parse(trimmed.slice(PICKED_ELEMENTS_MARKER.length).split('\n')[0]) as PickedElementsMeta;
        return Array.isArray(data.els) && data.els.length > 0 ? data : null;
    } catch {
        return null;
    }
}

// The elements the user marked in the preview browser, rendered as an elegant
// card in their message bubble (element chip + source + the requested change).
const PickedElementsCard = memo(function PickedElementsCard({ meta }: { meta: PickedElementsMeta }) {
    const multi = meta.els.length > 1;
    // Hovering a row lights up the matching element in the artifact preview.
    const setHighlight = useSetAtom(previewHighlightAtom);
    return (
        <div className="not-prose my-2 rounded-xl border border-border bg-card/40 p-3" onMouseLeave={() => setHighlight(null)}>
            <div className="mb-2.5 flex items-center gap-2">
                <span className="flex size-6 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary">
                    <SquareDashedMousePointer className="size-3.5" />
                </span>
                <span className="text-sm font-medium text-foreground">{multi ? `${meta.els.length} element edits` : 'Element edit'}</span>
            </div>
            <div className="space-y-1">
                {meta.els.map((el, i) => (
                    <div
                        key={i}
                        className={cn(
                            '-mx-1.5 flex items-start gap-2.5 rounded-lg px-1.5 py-1 transition-colors',
                            el.sel && 'cursor-default hover:bg-muted/50'
                        )}
                        onMouseEnter={() => setHighlight(el.p ? { presentation: el.p } : el.r ? { pageRect: el.r } : (el.sel ?? null))}
                    >
                        {multi && (
                            <span className="mt-0.5 flex size-5 shrink-0 items-center justify-center rounded-full bg-primary/10 text-[11px] font-semibold text-primary">
                                {i + 1}
                            </span>
                        )}
                        {el.sh && (
                            // What they actually marked. `h1 :19 102×28` is
                            // precise and unreadable; the picture is the part
                            // that needs no decoding.
                            //
                            // `contain`, not `cover`: picks are usually far
                            // wider than tall (a heading, a button, a row), and
                            // cropping one to a square shows its left third —
                            // which is exactly the part that makes it
                            // unrecognisable. Letterboxing keeps the whole
                            // thing, small but complete.
                            <img
                                src={el.sh}
                                alt=""
                                loading="lazy"
                                className="mt-0.5 h-11 w-16 shrink-0 rounded-md border border-border/60 bg-muted/30 object-contain p-0.5"
                            />
                        )}
                        <div className="min-w-0 flex-1 text-left">
                            <div className="flex flex-wrap items-center gap-1.5">
                                <code className="rounded-md bg-muted px-1.5 py-0.5 font-mono text-xs text-foreground">{el.l}</code>
                                {el.src && <span className="truncate font-mono text-[11px] text-muted-foreground">{el.src}</span>}
                                {el.b && <span className="rounded bg-muted/60 px-1 py-px font-mono text-[10px] text-muted-foreground">{el.b}</span>}
                            </div>
                            {el.n && <p className="mt-1 text-sm leading-relaxed text-foreground/90">{el.n}</p>}
                        </div>
                    </div>
                ))}
            </div>
        </div>
    );
});

const MemoizedTextPart = memo(function MemoizedTextPart({
    messageId,
    partIndex,
    text,
    isUser,
    isStreaming,
    artifacts,
    searchResults = [],
    slashSelectedSkills,
}: TextPartProps) {
    const { t } = useI18n();
    const { settings } = useSettings();
    // Message ids are `${threadId}--${uiMessageId}`; chips use it to de-emphasise self-backlinks.
    const threadIdForRefs = messageId.includes('--') ? messageId.slice(0, messageId.indexOf('--')) : null;
    // Render the user's prompt math the same way the assistant reply does, so
    // `$x$` / `$$…$$` / `\underline{\qquad}` show as real formulas instead of raw
    // LaTeX source. Honors the same singleDollarTextMath setting as <Response>.
    const singleDollarTextMath = settings?.chat?.singleDollarTextMath ?? false;
    const userRemarkPlugins = useMemo(
        () =>
            [[remarkGfm, GFM_OPTIONS], remarkBreaks, [remarkMath, { singleDollarTextMath }], remarkUserFilePaths] as ComponentProps<
                typeof ReactMarkdown
            >['remarkPlugins'],
        [singleDollarTextMath]
    );
    const userRehypePlugins = useMemo(() => [rehypeKatex] as ComponentProps<typeof ReactMarkdown>['rehypePlugins'], []);
    // Links the user pasted open the same way the assistant's do: in the
    // dock's built-in browser (Cmd/Ctrl+click or chat.openLinksInApp for the
    // system browser) — one click rule for the whole thread.
    const openHttpLink = useOpenHttpLink();
    const userLinkComponents = useMemo(
        () => ({
            a: ({ href, children, 'data-file-path': filePath }: { href?: string; children?: React.ReactNode; 'data-file-path'?: string }) =>
                filePath ? (
                    // An absolute path the user typed (remarkUserFilePaths): opens in the
                    // sidebar preview, outside the project included — same as the
                    // assistant's inline-code path pills.
                    <a
                        role="button"
                        tabIndex={0}
                        title={i18n.t('chat.endResource.reviewInSidebar')}
                        className="cursor-pointer break-all text-current underline decoration-current/50 underline-offset-2 transition-colors hover:decoration-current"
                        onClick={e => {
                            e.preventDefault();
                            void openFileReferenceLive(filePath).then(outcome => {
                                if (outcome === 'not-found') toast.error(i18n.t('chat.fileReference.notFound', { name: filePath }));
                            });
                        }}
                        onKeyDown={e => {
                            if (e.key !== 'Enter' && e.key !== ' ') return;
                            e.preventDefault();
                            void openFileReferenceLive(filePath);
                        }}
                    >
                        {children}
                    </a>
                ) : (
                    <a
                        href={href}
                        target="_blank"
                        rel="noopener noreferrer"
                        // The bubble's own text color: the light theme fills the
                        // bubble with --primary, so text-primary vanished into it.
                        className="text-current underline decoration-current/50 underline-offset-2 transition-colors hover:decoration-current"
                        onClick={e => {
                            if (href && (href.startsWith('http://') || href.startsWith('https://'))) {
                                e.preventDefault();
                                openHttpLink(href, e);
                            }
                        }}
                    >
                        {children}
                    </a>
                ),
        }),
        [openHttpLink]
    );
    if (isUser) {
        // Parse quote from user message
        const { quote, remainingText: afterQuote } = parseQuoteFromText(text);
        // Hide Appshot AX-context blocks — they ride along in the submitted
        // message so the LLM has full window text (including scrolled-offscreen
        // content), but the user shouldn't see the raw XML in their bubble.
        // The screenshot itself is rendered separately by ChatMessageCard's
        // file-part handling.
        // <picked-element> blocks (preview-browser element picks) ride along
        // the same way and are hidden from the bubble too.
        const remainingText = stripElementPickBlocks(stripAppshotBlocks(afterQuote));

        // Render text with inline skill badges if present
        const renderUserText = (content: string) => {
            const skillNameSet = new Set((slashSelectedSkills ?? []).map(s => s.name));
            const segments = segmentUserText(content, skillNameSet);
            const inlineOnly = segments.length > 1 || segments[0]?.type !== 'text';

            if (!inlineOnly) {
                return (
                    <ReactMarkdown
                        // remarkBreaks: keep the user's single line-breaks (we no longer rely on the
                        // wrapper's whitespace-pre-wrap, which turned a rich-markdown prompt's
                        // inter-block source newlines into huge visible blank gaps). Paragraphs render
                        // as real blocks so multi-section prompts space normally instead of merging.
                        remarkPlugins={userRemarkPlugins}
                        rehypePlugins={userRehypePlugins}
                        components={{
                            p: ({ children }) => <p className="[&:not(:first-child)]:mt-2">{children}</p>,
                            strong: ({ children }) => <strong className="font-semibold">{children}</strong>,
                            em: ({ children }) => <em>{children}</em>,
                            code: ({ children }) => <code className="rounded bg-muted text-foreground px-1.5 py-0.5 font-mono text-sm">{children}</code>,
                            ...userLinkComponents,
                        }}
                    >
                        {content}
                    </ReactMarkdown>
                );
            }

            // Mixed content: markdown runs interleaved with <skill> badges and
            // @[label](alma://…) reference chips, kept in one inline flow.
            return segments.map((segment, i) => {
                if (segment.type === 'skill') {
                    return (
                        <span
                            key={i}
                            className="inline-flex items-baseline gap-0.5 rounded border border-current/30 bg-current/10 px-1 py-px text-xs font-medium text-current align-baseline"
                        >
                            <Wand2 className="size-3 self-center" />
                            {segment.content}
                        </span>
                    );
                }
                if (segment.type === 'ref') {
                    return <ReferenceChip key={i} uri={segment.uri} label={segment.label} variant="inline" currentThreadId={threadIdForRefs} />;
                }
                return (
                    <ReactMarkdown
                        key={i}
                        // Keep paragraphs inline here so skill badges stay in the text flow; remarkBreaks
                        // preserves line breaks now that the wrapper no longer sets whitespace-pre-wrap.
                        remarkPlugins={userRemarkPlugins}
                        rehypePlugins={userRehypePlugins}
                        components={{
                            p: ({ children }) => <span className="inline">{children}</span>,
                            strong: ({ children }) => <strong className="font-semibold">{children}</strong>,
                            em: ({ children }) => <em>{children}</em>,
                            code: ({ children }) => <code className="rounded bg-muted text-foreground px-1.5 py-0.5 font-mono text-sm">{children}</code>,
                            ...userLinkComponents,
                        }}
                    >
                        {segment.content}
                    </ReactMarkdown>
                );
            });
        };

        const reminderSegments = splitSystemReminders(remainingText);

        // Annotate-to-edit messages render as an elegant card (colored numbered regions) instead of
        // the raw "edit this image…" markdown + the System note chip. The AI still gets the full text.
        const editMeta = reminderSegments.reduce<(ImageEditMeta & { mermaid: boolean }) | null>(
            (found, seg) => found || (seg.type === 'reminder' ? parseImageEditMeta(seg.content) : null),
            null
        );
        if (editMeta) {
            return (
                <div key={`${messageId}-${partIndex}`} className="break-words">
                    {quote && <UserMessageQuote quote={quote} />}
                    <ImageEditMessageCard meta={editMeta} title={editMeta.mermaid ? t('chat.mermaidAnnotate.cardTitle') : t('chat.imageAnnotate.button')} />
                </div>
            );
        }

        return (
            <div key={`${messageId}-${partIndex}`} className="break-words max-w-none">
                {quote && <UserMessageQuote quote={quote} />}
                {reminderSegments.map((seg, i) => {
                    if (seg.type === 'reminder') {
                        const picked = parsePickedElementsMeta(seg.content);
                        if (picked) return <PickedElementsCard key={`pe-${i}`} meta={picked} />;
                        return <SystemReminderNote key={`sr-${i}`} content={seg.content} />;
                    }
                    return seg.content.trim() ? <div key={`t-${i}`}>{renderUserText(seg.content)}</div> : null;
                })}
            </div>
        );
    }

    const baseKey = `${messageId}-${partIndex}`;

    // Wrap assistant message content in StreamingErrorBoundary to prevent white screen crashes
    // This provides a second layer of protection (in addition to Streamdown-level error boundary)
    const renderContent = () => {
        const displayText = stripToolPlaceholderLines(text);
        // For assistant messages with artifacts, use TextWithArtifacts to render inline indicators
        if (artifacts.length > 0) {
            return renderTextWithChristmasControl(
                displayText,
                (content, key) => <TextWithArtifacts key={key} text={content} artifacts={artifacts} isStreaming={isStreaming} searchResults={searchResults} />,
                baseKey
            );
        }
        // Use ResponseWithCitations when we have search results
        if (searchResults.length > 0) {
            return renderTextWithChristmasControl(
                displayText,
                (content, key) => (
                    <ResponseWithCitations key={key} isStreaming={isStreaming} shikiTheme={DEFAULT_SHIKI_THEME} searchResults={searchResults}>
                        {content}
                    </ResponseWithCitations>
                ),
                baseKey
            );
        }
        return renderTextWithChristmasControl(
            displayText,
            (content, key) => (
                <Response key={key} isStreaming={isStreaming} shikiTheme={DEFAULT_SHIKI_THEME}>
                    {content}
                </Response>
            ),
            baseKey
        );
    };

    return (
        <StreamingErrorBoundary>
            <div className="py-2">{renderContent()}</div>
        </StreamingErrorBoundary>
    );
});

// Memoized image file part renderer
interface ImageFilePartProps {
    messageId: string;
    partIndex: number;
    url: string;
    filename?: string;
    onImageClick: (url: string, filename?: string) => void;
    onContextMenu: (event: React.MouseEvent<HTMLImageElement>, url: string, filename?: string) => void;
    onAnnotate?: (url: string, filename?: string) => void;
}

const MemoizedImageFilePart = memo(function MemoizedImageFilePart({
    messageId,
    partIndex,
    url,
    filename,
    onImageClick,
    onContextMenu,
    onAnnotate,
}: ImageFilePartProps) {
    const { t } = useI18n();
    return (
        <div className="relative inline-block my-2 group/img">
            <OptimizedImage
                key={`${messageId}-${partIndex}`}
                src={url}
                alt="Image"
                maxHeight="60vh"
                className="max-w-full max-h-[60vh] rounded-lg border cursor-pointer hover:opacity-90 transition-opacity"
                onClick={() => onImageClick(url, filename)}
                onContextMenu={event => onContextMenu(event, url, filename)}
            />
            {onAnnotate && (
                <button
                    type="button"
                    onClick={e => {
                        e.stopPropagation();
                        onAnnotate(url, filename);
                    }}
                    title={t('chat.imageAnnotate.imageButtonTitle')}
                    className="absolute top-2 right-2 flex items-center gap-1 rounded-md bg-black/60 px-2 py-1 text-xs text-white opacity-0 backdrop-blur-sm transition-opacity group-hover/img:opacity-100 hover:bg-black/80"
                >
                    <Wand2 className="size-3.5" />
                    {t('chat.imageAnnotate.button')}
                </button>
            )}
        </div>
    );
});

interface ChatMessageContentProps {
    threadId: string;
    message: ChatMessage;
    isLoading: boolean;
    animateUserEntry?: 'full' | 'sheen-only' | 'none';
    enableArtifacts?: boolean;
    autoSelectedTools?: string[];
    autoSelectedSkills?: string[];
    retrievedMemories?: Array<{ id: string; content: string }>;
    subagentMessages?: Map<string, SubagentMessage>;
    onResumeInterruptedTask?: (taskId: string) => Promise<void> | void;
}

const ChatMessageContent = memo(function ChatMessageContent({
    threadId,
    message,
    isLoading,
    animateUserEntry = 'none',
    enableArtifacts = false,
    autoSelectedTools: streamingAutoSelectedTools,
    autoSelectedSkills: streamingAutoSelectedSkills,
    retrievedMemories: streamingRetrievedMemories,
    subagentMessages,
    onResumeInterruptedTask,
}: ChatMessageContentProps) {
    // Check if this is the last message and if it's streaming
    const isStreaming = isLoading && message.message.role === 'assistant';

    const { t } = useI18n();
    const { addArtifacts } = useArtifactPanelContext();
    const pendingToolApprovalsByThread = usePendingToolApprovalsByThread();
    const resolvedToolApprovalsByThread = useResolvedToolApprovalsByThread();

    const pendingApprovalByToolCallId = useMemo(() => {
        const threadApprovals = pendingToolApprovalsByThread.get(threadId) ?? [];
        const map = new Map<string, PendingToolApproval>();
        for (const approval of threadApprovals) {
            const toolCallId = getApprovalToolCallId(approval);
            if (!toolCallId) continue;
            if (!map.has(toolCallId)) {
                map.set(toolCallId, approval);
            }
            const canonicalToolCallId = canonicalizeToolCallId(toolCallId);
            if (!map.has(canonicalToolCallId)) {
                map.set(canonicalToolCallId, approval);
            }
        }
        return map;
    }, [pendingToolApprovalsByThread, threadId]);

    const optimisticApprovalDecisionByToolCallId = useMemo(() => {
        const threadApprovals = resolvedToolApprovalsByThread.get(threadId) ?? [];
        const map = new Map<string, PersistedApprovalDecision>();
        for (const approval of threadApprovals) {
            const decision = toPersistedApprovalDecision(approval);
            map.set(approval.toolCallId, decision);
            map.set(canonicalizeToolCallId(approval.toolCallId), decision);
        }
        return map;
    }, [resolvedToolApprovalsByThread, threadId]);

    // Use streaming values when available (during generation), otherwise fall back to persisted metadata
    // Note: streamingAutoSelectedTools/streamingRetrievedMemories may still be set briefly after streaming ends
    // but before metadata is updated, so we prioritize them over empty metadata
    const autoSelectedTools = streamingAutoSelectedTools?.length ? streamingAutoSelectedTools : message.metadata.autoSelectedTools;
    // autoSelectedSkills from streaming or persisted metadata
    const autoSelectedSkills = streamingAutoSelectedSkills?.length ? streamingAutoSelectedSkills : message.metadata.autoSelectedSkills;
    // usedMemories from persisted metadata (after generation completes)
    const usedMemories = message.metadata.usedMemories;
    // retrievedMemories from WebSocket (during streaming), fall back to persisted usedMemories
    const displayMemories = streamingRetrievedMemories?.length ? streamingRetrievedMemories : usedMemories;
    const [imageMenuState, setImageMenuState] = useState<ImageContextMenuState | null>(null);
    const imageMenuRef = useRef<HTMLDivElement | null>(null);
    const addScratchReference = useAddScratchReference();

    const hideImageMenu = useCallback(() => {
        setImageMenuState(null);
    }, []);

    // Memoized so MemoizedImageFilePart's React.memo can short-circuit re-renders
    // while the streaming assistant message updates around image parts.
    const handleImageContextMenu = useCallback((event: React.MouseEvent<HTMLImageElement>, url: string, filename?: string) => {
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
    }, []);

    const openImageInLightbox = useCallback(
        async (url: string, filename?: string, opts?: { annotate?: boolean }) => {
            if (typeof window === 'undefined' || !window.lightboxWindow?.open) return;
            try {
                await window.lightboxWindow.open({
                    images: [
                        {
                            id: url,
                            mediaType: 'image/png',
                            filename,
                            threadId, // needed for annotate-to-edit (sends the edit back to this thread)
                            url,
                        },
                    ],
                    currentIndex: 0,
                    annotate: opts?.annotate,
                });
            } catch (error) {
                console.error('Failed to open image in lightbox:', error);
            }
        },
        [threadId]
    );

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

    const handleImageMenuAction = async (action: 'copy' | 'open' | 'save' | 'scratch') => {
        if (!imageMenuState) return;
        const { url, filename } = imageMenuState;
        try {
            if (action === 'scratch') {
                // 「加入参考」: the server keeps its own copy, so the row outlives
                // the gallery cache for its 30 minutes.
                await addScratchReference({ kind: 'image', label: filename, payload: { url, filename }, threadId: message.threadId });
            } else if (action === 'copy') {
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
                      className="message-menu fixed z-[2050] min-w-[200px] overflow-hidden select-none rounded-xl border bg-popover/95 p-1 supports-[backdrop-filter]:backdrop-blur-xl shadow-md text-ui-sm text-popover-foreground [&>button]:rounded-md [&>button]:mb-0.5 [&>button:last-child]:mb-0"
                      onClick={event => event.stopPropagation()}
                      onContextMenu={event => event.preventDefault()}
                  >
                      <button
                          className="w-full text-left px-3 h-9 leading-9 hover:bg-muted/50 transition-all duration-200 flex items-center gap-2"
                          onClick={() => handleImageMenuAction('copy')}
                      >
                          <Copy className="w-3.5 h-3.5 flex-shrink-0" />
                          {t('chat.imageMenu.copyImage')}
                      </button>
                      <button
                          className="w-full text-left px-3 h-9 leading-9 hover:bg-muted/50 transition-all duration-200 flex items-center gap-2"
                          onClick={() => handleImageMenuAction('open')}
                      >
                          <ExternalLink className="w-3.5 h-3.5 flex-shrink-0" />
                          {t('chat.imageMenu.openImage')}
                      </button>
                      <button
                          className="w-full text-left px-3 h-9 leading-9 hover:bg-muted/50 transition-all duration-200 flex items-center gap-2"
                          onClick={() => handleImageMenuAction('save')}
                      >
                          <Save className="w-3.5 h-3.5 flex-shrink-0" />
                          {t('chat.imageMenu.saveImage')}
                      </button>
                      <button
                          className="w-full text-left px-3 h-9 leading-9 hover:bg-muted/50 transition-all duration-200 flex items-center gap-2"
                          onClick={() => handleImageMenuAction('scratch')}
                      >
                          <Paperclip className="w-3.5 h-3.5 flex-shrink-0" />
                          {t('references.scratch.addImage')}
                      </button>
                  </div>,
                  document.body
              )
            : null;

    // Parse artifacts from assistant messages (with streaming support for incomplete artifacts)
    // Also get cleaned text with artifact code blocks removed
    // NOTE: When enableArtifacts is true, we use the new workspace-based artifact system
    // where the AI creates real files using tools, so we skip inline artifact parsing
    const { artifacts, cleanedTextParts } = useMemo(() => {
        const start = performance.now();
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
        const duration = performance.now() - start;
        if (duration > 5) {
            console.warn(`[ChatMessageCard] Artifact parsing took ${duration.toFixed(0)}ms for ${message.id} (${fullText.length} chars)`);
        }
        // If we found artifacts, create cleaned text parts
        if (parsed.length > 0 && cleanText !== fullText) {
            return {
                artifacts: parsed,
                cleanedTextParts: cleanText ? [{ type: 'text' as const, text: cleanText }] : [],
            };
        }
        return { artifacts: parsed, cleanedTextParts: null };
    }, [enableArtifacts, message.message.parts, message.message.role, message.id, isStreaming]);

    // Keep the artifact list in sync, but never auto-open the panel — opening is user-driven only.
    useEffect(() => {
        if (artifacts.length === 0) return;
        addArtifacts(artifacts);
    }, [artifacts, addArtifacts]);

    // Collect all WebSearch results from tool parts
    const allSearchResults = useMemo(() => {
        const parts = message.message.parts;
        if (!parts || message.message.role !== 'assistant') return [];
        return collectWebSearchResults(parts as Array<ToolUIPart | DynamicToolUIPart | { type: string; [key: string]: unknown }>);
    }, [message.message.parts, message.message.role]);

    // End-resources: cards under assistant messages for files written/edited this turn,
    // plus any explicit resources skills have stuffed into metadata.endResources.
    // Workspace context may be unavailable in non-main render sites (export, prompt-app); null falls back to absolute-only paths.
    const workspaceCtx = useContext(ArtifactWorkspaceContext);
    const workspacePath = workspaceCtx?.workspacePath ?? null;
    const allEndResources = useMemo(() => {
        if (isStreaming || message.message.role !== 'assistant') return [];
        const derived = deriveEndResourcesFromMessage(message.message, workspacePath);
        return mergeEndResources(message.metadata?.endResources, derived);
    }, [isStreaming, message.message, message.metadata?.endResources, workspacePath]);
    // herdr chats this turn handed coding work to (`alma herdr new|send`): each a card that opens it.
    const herdrChats = useMemo(
        () => (isStreaming || message.message.role !== 'assistant' ? [] : herdrChatsInMessage(message.message)),
        [isStreaming, message.message]
    );

    // A turn cut off by Stop ends in unfinished thinking, not an answer.
    const stopped = message.metadata?.stopped === true;
    const turnEndReason = message.metadata?.turnEndReason;
    // Memoize grouped parts to avoid recalculating on every render
    // Use cleaned text parts when artifacts are present to avoid duplicate rendering
    const groupedParts = useMemo(() => {
        const originalParts = message.message.parts;
        if (!originalParts) return null;

        // If we have cleaned text parts (artifact content removed), use them for text content
        if (cleanedTextParts !== null) {
            // Replace text parts with cleaned text while preserving original order
            // Since cleanedTextParts combines all text parts into one, we insert it at the first text part's position
            const parts: typeof originalParts = [];
            let cleanedTextInserted = false;

            for (const part of originalParts) {
                if (isTextPart(part)) {
                    // Insert cleaned text parts at the position of the first text part
                    if (!cleanedTextInserted) {
                        parts.push(...cleanedTextParts);
                        cleanedTextInserted = true;
                    }
                    // Skip other text parts as they've been merged into cleanedTextParts
                } else {
                    parts.push(part);
                }
            }

            // If no text parts were found in original (shouldn't happen), append cleaned text
            if (!cleanedTextInserted && cleanedTextParts.length > 0) {
                parts.push(...cleanedTextParts);
            }

            return groupPartsForRendering(isStreaming ? parts : promoteTrailingReasoningToAnswer(parts, { stopped, turnEndReason }));
        }

        return groupPartsForRendering(isStreaming ? originalParts : promoteTrailingReasoningToAnswer(originalParts, { stopped, turnEndReason }));
    }, [message.message.parts, cleanedTextParts, isStreaming, stopped, turnEndReason]);

    // While a subagent card is the live thing, the activity orb yields (never
    // two "in progress" cues stacked on top of each other).
    const hasRunningSubagentTask = useMemo(() => {
        const parts = message.message.parts;
        if (!Array.isArray(parts)) return false;
        return parts.some(p => {
            if (!(isToolUIPart(p) || isDynamicToolPart(p))) return false;
            const tp = p as ToolUIPart | DynamicToolUIPart;
            if (extractRawToolName(tp) !== 'Task') return false;
            return tp.state === 'input-streaming' || tp.state === 'input-available';
        });
    }, [message.message.parts]);

    // An empty shell: nothing renderable yet (fresh assistant row whose parts
    // haven't arrived). Chrome like the stats indicator must not show above it.
    const messageContentEmpty =
        !groupedParts ||
        groupedParts.groups.length === 0 ||
        (groupedParts.groups.length === 1 &&
            groupedParts.groups[0].type === 'single' &&
            isTextPart(groupedParts.groups[0].part) &&
            !groupedParts.groups[0].part.text.trim());

    // Liveness rule: right after submit, before anything renders, the orb is
    // the one visibly-alive thing.
    const showSketchingOrb = message.message.role === 'assistant' && isStreaming && messageContentEmpty;

    // The live message may only grow: a bottom-anchored thread bounces on every
    // shrink of the block above the bottom (rail phase swaps, segment fold-back,
    // the sketching orb giving way to the first part). See useLiveHeightFloor.
    const liveBodyRef = useRef<HTMLDivElement>(null);
    const liveContentRef = useRef<HTMLDivElement>(null);
    useLiveHeightFloor(liveBodyRef, liveContentRef, isStreaming);

    return (
        <>
            <Message from={message.message.role}>
                <MessageContent
                    bodyRef={liveBodyRef}
                    contentRef={liveContentRef}
                    className={
                        animateUserEntry === 'full' ? 'message-user-entry' : animateUserEntry === 'sheen-only' ? 'message-user-sheen-continue' : undefined
                    }
                    isStreaming={isStreaming}
                    style={{
                        backgroundColor: message.message.role === 'assistant' ? 'transparent' : undefined,
                    }}
                >
                    {showSketchingOrb && <ActivityOrb label="Sketching things out" />}
                    {groupedParts && (
                        <div className="space-y-2">
                            {groupedParts.groups.map((group, groupIndex) => {
                                // Check if this is the last group in the rendered parts
                                const isLastGroup = groupIndex === groupedParts.groups.length - 1;

                                if (group.type === 'reasoning-with-images') {
                                    const { reasoningPart, imageParts, startIndex } = group;
                                    const hasImages = imageParts.length > 0;
                                    // Only show tools/memories indicator on the first reasoning block
                                    // that is the first meaningful part of the ORIGINAL message
                                    // (skip step-start parts when checking)
                                    const originalFirstMeaningfulPart = message.message.parts?.find(p => isRecord(p) && p.type !== 'step-start');
                                    const isOriginalFirstPartReasoning = isReasoningPart(originalFirstMeaningfulPart);
                                    const firstReasoningGroupIndex = groupedParts!.groups.findIndex(g => g.type === 'reasoning-with-images');
                                    const isFirstReasoningGroup = groupIndex === firstReasoningGroupIndex;
                                    // The persistent top indicator row now owns this info — passing it
                                    // again here would render it twice.
                                    const showToolsMemories = false && isFirstReasoningGroup && isOriginalFirstPartReasoning;
                                    const reasoningIsStreaming = reasoningPart.state === 'streaming' && isStreaming;
                                    // Show streaming cursor after completed reasoning when it's the last group
                                    const showCursorAfterReasoning =
                                        isStreaming && isLastGroup && !reasoningIsStreaming && message.message.role === 'assistant';

                                    return (
                                        <div key={`${message.id}-${startIndex}`} className={showCursorAfterReasoning ? 'with-streaming-cursor' : undefined}>
                                            <Reasoning
                                                isStreaming={reasoningIsStreaming}
                                                duration={message.metadata.reasoningDuration}
                                                autoSelectedTools={showToolsMemories ? autoSelectedTools : undefined}
                                                autoSelectedSkills={showToolsMemories ? autoSelectedSkills : undefined}
                                                autoSelectedSkillNames={showToolsMemories ? message.metadata.autoSelectedSkillNames : undefined}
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
                                                                    maxHeight="16rem"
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
                                        </div>
                                    );
                                }

                                // ActivitySegment: a run of reasoning + plain tool calls as one
                                // collapsed inner-monologue unit (phase avatars + rail).
                                if (group.type === 'activity') {
                                    const segLive = isStreaming && isLastGroup && message.message.role === 'assistant';
                                    const forcedOpen = new Set<string>();
                                    for (const { part: p } of group.items) {
                                        if (isToolUIPart(p) || isDynamicToolPart(p)) {
                                            const id = (p as ToolUIPart | DynamicToolUIPart).toolCallId;
                                            if (pendingApprovalByToolCallId.get(id) ?? pendingApprovalByToolCallId.get(canonicalizeToolCallId(id))) {
                                                forcedOpen.add(id);
                                            }
                                        }
                                    }
                                    const segKey = `${message.id}-activity-${group.startIndex}`;
                                    // Image tool results (Read on an image, screenshots) stay
                                    // visible outside the segment — never folded away.
                                    // Dedup: if the same file also appears as a sent image
                                    // part in this message (send-file), don't render it twice.
                                    const sentImageNames = new Set<string>();
                                    for (const mp of message.message.parts ?? []) {
                                        if (isImageFilePart(mp) && typeof (mp as FileUIPart).filename === 'string') {
                                            sentImageNames.add((mp as FileUIPart).filename!.toLowerCase());
                                        }
                                    }
                                    const segmentImages: React.ReactNode[] = [];
                                    for (const { part: p, index: pi } of group.items) {
                                        if (!(isToolUIPart(p) || isDynamicToolPart(p))) continue;
                                        const readPath = (p as { input?: { file_path?: unknown } }).input?.file_path;
                                        if (typeof readPath === 'string' && sentImageNames.has(readPath.split('/').pop()?.toLowerCase() ?? '')) {
                                            continue;
                                        }
                                        const payload = extractToolImagePayload('output' in p ? p.output : undefined);
                                        if (!payload) continue;
                                        payload.images.forEach((img, k) => {
                                            segmentImages.push(
                                                <ToolResultImage
                                                    key={`${segKey}-img-${pi}-${k}`}
                                                    base64={img.base64}
                                                    url={img.url}
                                                    mime={img.mime}
                                                    alt={payload.caption || 'Tool image result'}
                                                    className="max-w-full max-h-[60vh] cursor-pointer rounded-lg border object-contain transition-opacity hover:opacity-90"
                                                    onClick={src => {
                                                        window.lightboxWindow
                                                            ?.open({
                                                                images: [{ id: `${segKey}-img-${pi}-${k}`, mediaType: img.mime, url: src, threadId }],
                                                                currentIndex: 0,
                                                            })
                                                            .catch(error => console.error('Failed to open tool image in lightbox:', error));
                                                    }}
                                                />
                                            );
                                        });
                                    }
                                    return (
                                        <div key={segKey} className="space-y-2">
                                            <ActivitySegment
                                                segmentKey={segKey}
                                                messageId={message.id}
                                                items={group.items}
                                                isLive={segLive}
                                                holdOpen={isStreaming && message.message.role === 'assistant'}
                                                thinkingSeconds={
                                                    typeof message.metadata.reasoningDuration === 'number'
                                                        ? Math.max(1, Math.round(message.metadata.reasoningDuration))
                                                        : undefined
                                                }
                                                suppressOrb={hasRunningSubagentTask}
                                                forcedOpenToolCallIds={forcedOpen}
                                                renderFullPart={({ part: p }) => {
                                                    if (!(isToolUIPart(p) || isDynamicToolPart(p))) return null;
                                                    const toolPart = p as ToolUIPart | DynamicToolUIPart;
                                                    if (extractRawToolName(toolPart) === 'TaskOutput') {
                                                        return <TaskOutputToolBlock part={toolPart as ToolUIPart} />;
                                                    }
                                                    return (
                                                        <ToolCallBlock
                                                            part={toolPart}
                                                            threadId={threadId}
                                                            suppressInlineImages
                                                            headless
                                                            approval={
                                                                pendingApprovalByToolCallId.get(toolPart.toolCallId) ??
                                                                pendingApprovalByToolCallId.get(canonicalizeToolCallId(toolPart.toolCallId))
                                                            }
                                                            optimisticApprovalDecision={
                                                                optimisticApprovalDecisionByToolCallId.get(toolPart.toolCallId) ??
                                                                optimisticApprovalDecisionByToolCallId.get(canonicalizeToolCallId(toolPart.toolCallId))
                                                            }
                                                        />
                                                    );
                                                }}
                                            />
                                            {segmentImages.length > 0 && <div className="space-y-2">{segmentImages}</div>}
                                        </div>
                                    );
                                }

                                // Handle tool-group (collapsed batch of consecutive tool calls)
                                if (group.type === 'tool-group') {
                                    return (
                                        <CollapsedToolGroup
                                            key={`${message.id}-toolgroup-${group.startIndex}`}
                                            messageId={message.id}
                                            toolParts={group.toolParts}
                                            startIndex={group.startIndex}
                                            isStreaming={isStreaming}
                                            pendingApprovalByToolCallId={pendingApprovalByToolCallId}
                                            optimisticApprovalDecisionByToolCallId={optimisticApprovalDecisionByToolCallId}
                                            isLastGroup={isLastGroup}
                                            messageRole={message.message.role}
                                            subagentMessages={subagentMessages}
                                            acpChildrenByTask={groupedParts.acpChildrenByTask}
                                            onResumeInterruptedTask={onResumeInterruptedTask}
                                            threadId={threadId}
                                        />
                                    );
                                }

                                // At this point, group must be 'single' type (reasoning-with-images and tool-group returned above)
                                if (group.type !== 'single') return null;
                                const { part, index: i } = group;

                                if (isToolUIPart(part) || isDynamicToolPart(part)) {
                                    // Show streaming cursor after the last tool call if it's the last group
                                    const showCursor = isStreaming && isLastGroup && message.message.role === 'assistant';

                                    // Check if this is a Task tool
                                    const rawToolName = extractRawToolName(part);
                                    if (rawToolName === 'Task') {
                                        const toolOutput = 'output' in part ? part.output : undefined;
                                        const taskId = getTaskToolTaskId(toolOutput);
                                        const taskSubagentMessages = collectTaskSubagentMessages(subagentMessages, {
                                            taskId,
                                            parentToolCallId: part.toolCallId,
                                        });
                                        // ACP subagent inner tool calls (gathered message-wide) nest here too —
                                        // a lone Task followed by agent text renders via this 'single' path.
                                        const acpSubagentMessages = buildAcpSubagentMessages(
                                            groupedParts.acpChildrenByTask.get(part.toolCallId),
                                            taskId,
                                            part.toolCallId,
                                            message.id
                                        );
                                        const combinedSubagentMessages = [...taskSubagentMessages, ...acpSubagentMessages];

                                        return (
                                            <div key={`${message.id}-${i}`} className={showCursor ? 'with-streaming-cursor' : undefined}>
                                                <TaskToolBlock
                                                    part={part as ToolUIPart}
                                                    subagentMessages={combinedSubagentMessages}
                                                    messageStreaming={isStreaming}
                                                    onResumeTask={onResumeInterruptedTask}
                                                />
                                            </div>
                                        );
                                    }

                                    if (rawToolName === 'TaskOutput') {
                                        // See the note on the other TaskOutput branch: the Task card is the
                                        // single owner of the subagent transcript. Rendering it again per
                                        // TaskOutput poll duplicated the conversation and thrashed heights.
                                        return (
                                            <div key={`${message.id}-${i}`} className={showCursor ? 'with-streaming-cursor' : undefined}>
                                                <TaskOutputToolBlock part={part as ToolUIPart} />
                                            </div>
                                        );
                                    }

                                    // Check if this is an AttemptCompletion tool
                                    if (isAttemptCompletionToolName(rawToolName)) {
                                        return (
                                            <div key={`${message.id}-${i}`} className={showCursor ? 'with-streaming-cursor' : undefined}>
                                                <AttemptCompletionBlock part={part} />
                                            </div>
                                        );
                                    }

                                    // Check if this is a registered Generative UI component
                                    if (isGenerativeUITool(rawToolName)) {
                                        return (
                                            <div key={`${message.id}-${i}`} className={showCursor ? 'with-streaming-cursor' : undefined}>
                                                <GenerativeUIBlock part={part} toolName={rawToolName} />
                                            </div>
                                        );
                                    }

                                    return (
                                        <div key={`${message.id}-${i}`} className={showCursor ? 'with-streaming-cursor' : undefined}>
                                            <ToolCallBlock
                                                part={part}
                                                threadId={threadId}
                                                approval={
                                                    pendingApprovalByToolCallId.get(part.toolCallId) ??
                                                    pendingApprovalByToolCallId.get(canonicalizeToolCallId(part.toolCallId))
                                                }
                                                optimisticApprovalDecision={
                                                    optimisticApprovalDecisionByToolCallId.get(part.toolCallId) ??
                                                    optimisticApprovalDecisionByToolCallId.get(canonicalizeToolCallId(part.toolCallId))
                                                }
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
                                                slashSelectedSkills={message.message.role === 'user' ? message.metadata?.slashSelectedSkills : undefined}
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
                                                    onAnnotate={(url, filename) => openImageInLightbox(url, filename, { annotate: true })}
                                                />
                                            );
                                        } else if (
                                            part.mediaType.startsWith('text/') ||
                                            (part.mediaType === 'application/json' && part.url.startsWith('data:'))
                                        ) {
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

                                            // A cached attachment (a dropped PDF) resolves to a file on disk, so the card
                                            // opens it in the sidebar preview — no need to ask about it first.
                                            const previewable = part.url.includes('/api/gallery/cache/');
                                            return (
                                                <div
                                                    key={`${message.id}-${i}`}
                                                    {...(previewable
                                                        ? {
                                                              role: 'button',
                                                              tabIndex: 0,
                                                              title: i18n.t('chat.endResource.reviewInSidebar'),
                                                              onClick: () => void openAttachmentInSidebar(part.url),
                                                              onKeyDown: (e: ReactKeyboardEvent) => {
                                                                  if (e.key !== 'Enter' && e.key !== ' ') return;
                                                                  e.preventDefault();
                                                                  void openAttachmentInSidebar(part.url);
                                                              },
                                                          }
                                                        : {})}
                                                    className={cn(
                                                        'mt-2 border rounded-lg p-3 bg-muted/30 max-w-sm',
                                                        previewable && 'cursor-pointer transition-colors hover:bg-muted/60'
                                                    )}
                                                >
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
                                                                onClick={e => {
                                                                    e.stopPropagation();
                                                                    const link = document.createElement('a');
                                                                    link.href = part.url;
                                                                    link.download = fileName;
                                                                    link.click();
                                                                }}
                                                                title={i18n.t('chat.downloadFile')}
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
                        </div>
                    )}
                    {/* Fallback streaming cursor when assistant message has no rendered content yet */}
                    {isStreaming && (!groupedParts || groupedParts.groups.length === 0) && <div className="with-streaming-cursor" />}
                    {/* Summary of all WebSearch sources at the bottom of assistant messages */}
                    {message.message.role === 'assistant' && allSearchResults.length > 0 && !isStreaming && (
                        <div className="mt-4 pt-3 border-t border-border/50">
                            <WebSearchSources results={allSearchResults} />
                        </div>
                    )}
                    {/* Files/websites this assistant turn touched — derived from tool-Write/Edit parts plus any explicit metadata.endResources. */}
                    {message.message.role === 'assistant' && allEndResources.length > 0 && !isStreaming && (
                        <EndResourceCards resources={allEndResources} workspacePath={workspacePath} />
                    )}
                    {herdrChats.length > 0 && <HerdrChatCards chats={herdrChats} />}
                    {/* Approve / decline for a request a background run is holding (personal agent). */}
                    {message.metadata?.personal?.type === 'approval' && !isStreaming && <PersonalNoticeActions meta={message.metadata.personal} />}
                </MessageContent>
            </Message>
            {imageMenuPortal}
        </>
    );
});

interface ChatMessageProps {
    threadId: string;
    threadModel?: string;
    enableArtifacts?: boolean;
    isLastMessage: boolean;
    nextAssistantMessage?: ChatMessage;
    message: ChatMessage;
    isLoading: boolean;
    selectedModel?: string;
    selectedTools?: ExtendedToolSelectionMode;
    selectedMCPServers?: string[];
    reasoningEffort?: ReasoningEffort;
    autoSelectedTools?: string[];
    autoSelectedSkills?: string[];
    retrievedMemories?: Array<{ id: string; content: string }>;
    skillExtraction?: { stage: import('@/types/chat').SkillExtractionStage; message: string; extractedSkill?: import('@/types/chat').ExtractedSkillInfo };
    onViewExtractedSkill?: (skillId: string) => void;
    subagentMessages?: Map<string, SubagentMessage>;
    onEditRequest?: (payload: { text: string; messageId: string; fileParts: FileUIPart[] }) => void;
    onBranchRequest?: (messageId: string) => Promise<void> | void;
    onRetryStart?: (messageId: string) => void;
    onRollbackRequest?: (messageId: string, mode: 'files-only' | 'files-and-messages') => Promise<void> | void;
    isDeleting?: boolean;
    /**
     * Whether this message belongs to the turn that is generating right now
     * (the prompt being answered or the reply streaming). Only deleting such a
     * message stops generation; deleting an older message must not interrupt
     * the reply. Left undefined, deletion always stops generation.
     */
    isInLiveTurn?: boolean;
}

/**
 * A background run's "（无输出）" notice says nothing: render nothing. The
 * server no longer posts these; this hides ones stored before it stopped.
 * The message stays in the list (thread state is untouched), only unseen.
 */
export const ChatMessageCard = memo(function ChatMessageCard(props: ChatMessageProps) {
    // Also a turn the model answered with nothing but "（无输出）": while it
    // streams it is held back if it may still turn out to be that, so it
    // never shows and then vanishes.
    const streaming = props.isLastMessage && props.isLoading;
    if (isSilentReply(props.message.message, props.message.metadata as Record<string, unknown> | undefined, { streaming })) return null;
    // A reply the server marked as restating the one before it: one bubble, not two.
    if (isHiddenDuplicateReply(props.message.message, props.message.metadata as Record<string, unknown> | undefined)) return null;
    return <ChatMessageCardBody {...props} />;
});

const ChatMessageCardBody = memo(function ChatMessageCardBody({
    threadId,
    threadModel,
    enableArtifacts,
    isLastMessage,
    nextAssistantMessage,
    message,
    isLoading,
    selectedModel,
    selectedTools = [],
    selectedMCPServers = [],
    reasoningEffort,
    autoSelectedTools,
    autoSelectedSkills,
    retrievedMemories,
    skillExtraction,
    onViewExtractedSkill,
    subagentMessages,
    onEditRequest,
    onBranchRequest,
    onRetryStart,
    onRollbackRequest,
    isDeleting = false,
    isInLiveTurn,
}: ChatMessageProps) {
    const renderStart = performance.now();

    // Determine if this message is currently streaming
    const messageIsStreaming = isLoading && isLastMessage && message.message.role === 'assistant';
    const showHoverToolbar = !messageIsStreaming;
    const isUser = message.message.role === 'user';
    const { t, getCurrentLanguage } = useI18n();
    const modelForGeneration = selectedModel || threadModel;

    // Lazy-init so the value is computed once per message instance and locked
    // for its lifetime: subsequent re-renders won't accidentally toggle the
    // entry animation on/off as time passes.
    //   'full'        → floatIn + sheen (default for fresh user messages)
    //   'sheen-only'  → sheen only (no floatIn movement); used when the
    //                   message arrived via Main.tsx's new-chat handshake.
    //                   The preview already played the slide-up; the sheen
    //                   sweeps the bubble once on the chat side and then ends.
    //   'none'        → no animation (old messages, non-user messages, etc.).
    const [animateUserEntry] = useState<'full' | 'sheen-only' | 'none'>(() => {
        if (!isUser) return 'none';
        const timestampSource = message.createdAt || message.timestamp;
        if (!timestampSource) return 'none';
        const createdAtMs = new Date(timestampSource).getTime();
        if (Number.isNaN(createdAtMs)) return 'none';
        const diff = Date.now() - createdAtMs;
        if (diff > 4000 && diff >= 0) return 'none';
        // `fromNewChatPreview` is set by Main.tsx on the optimistic user
        // message during the new-chat handshake — the preview bubble already
        // played the slide-up, so replaying floatIn here would push the
        // bubble down and bounce it back up after the user already saw it
        // land. Just sweep the sheen.
        // VirtualizedMessageList keys user messages by `user-d${depth}` so
        // optimistic and real share the same React identity — this lazy
        // init runs once with the optimistic data, even after the swap.
        if (message.metadata?.fromNewChatPreview) {
            return 'sheen-only';
        }
        return 'full';
    });

    const plainText = useMemo(
        () =>
            (message.message.parts || [])
                .map(p => (isTextPart(p) ? p.text : getCompletionPartText(p)))
                .filter((s): s is string => !!s)
                .join('\n\n'),
        [message.message.parts]
    );

    const replyMenu = useMessageReplyMenu({ threadId, messageId: message.id, role: message.message.role, text: plainText, disabled: messageIsStreaming });
    const canCopy = plainText.trim().length > 0;
    const canGenerate = Boolean(modelForGeneration);

    // On-device "Read Aloud" (sherpa-onnx) state for this message.
    const { settings: ttsSettings } = useSettings();
    const ttsId = String(message.id ?? '');
    const ttsStatus = useTtsStatus(ttsId);
    const canReadAloud = !isUser && canCopy && !messageIsStreaming;

    // Auto-read the reply aloud when it finishes generating, if enabled. Fire
    // only on the streaming→done transition for the last assistant message —
    // never when an already-complete message mounts (thread open / switch).
    const autoReadEnabled = ttsSettings?.tts?.autoReadReplies ?? false;
    const prevStreamingRef = useRef(messageIsStreaming);
    useEffect(() => {
        const wasStreaming = prevStreamingRef.current;
        prevStreamingRef.current = messageIsStreaming;
        if (isUser || !autoReadEnabled || !isLastMessage) return;
        if (wasStreaming && !messageIsStreaming && plainText.trim()) {
            void speakOnce(plainText);
        }
    }, [messageIsStreaming, autoReadEnabled, isLastMessage, isUser, plainText]);

    const nextAssistantResponse = nextAssistantMessage;

    // Emoji reactions (MessageReactions.tsx). Not on a streaming row or an
    // optimistic placeholder the server hasn't stored yet.
    const canReact = !messageIsStreaming && !isDeleting && !message.id.startsWith('optimistic');
    const { reactions, toggle: toggleReaction } = useMessageReactions(message.id, message.metadata?.reactions);
    const [reactionPickerOpen, setReactionPickerOpen] = useState(false);
    const openReactionPicker = useCallback(() => setReactionPickerOpen(true), []);
    const longPressHandlers = useTouchLongPress(openReactionPicker, canReact);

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
    // "Reference this message": drop a slot-addressed @token into the composer.
    const setPendingReferenceInsert = useSetAtom(pendingReferenceInsertAtom);
    const handleReferenceMessage = useCallback(() => {
        const text = (message.message.parts || [])
            .map(p => (isTextPart(p) ? p.text : getCompletionPartText(p)))
            .filter((s): s is string => !!s)
            .join('\n');
        const firstLine = stripInlineReferences(stripElementPickBlocks(stripAppshotBlocks(text)))
            .split('\n')
            .map(l => l.trim())
            .find(Boolean);
        const label = sanitizeReferenceLabel((firstLine || `${message.message.role} message`).slice(0, 40));
        setPendingReferenceInsert(makeReferenceInsert({ label, uri: formatMessageUri(message.threadId, message.slotId || message.id), kind: 'message' }));
        setMenuOpen(false);
    }, [message, setPendingReferenceInsert]);

    // "引用关系": who references THIS message (target-end discovery). The count
    // is fetched only while the three-dot menu is open, so it costs nothing per
    // render / per message in the list.
    const messageSlotUri = formatMessageUri(message.threadId, message.slotId || message.id);
    const [msgRefsDialogOpen, setMsgRefsDialogOpen] = useState(false);
    const [msgRefsCount, setMsgRefsCount] = useState<number | null>(null);
    useEffect(() => {
        if (!menuOpen) return;
        let cancelled = false;
        referencesApiClient
            .backlinkCounts([messageSlotUri])
            .then(counts => {
                if (!cancelled) setMsgRefsCount(counts[messageSlotUri] ?? 0);
            })
            .catch(() => {});
        return () => {
            cancelled = true;
        };
    }, [menuOpen, messageSlotUri]);
    const [branchSuccess, setBranchSuccess] = useState(false);
    // Rollback states
    const [rollbackDialogOpen, setRollbackDialogOpen] = useState(false);
    const [rollbackMode, setRollbackMode] = useState<'files-only' | 'files-and-messages'>('files-only');
    const [rollingBack, setRollingBack] = useState(false);
    const [rollbackSuccess, setRollbackSuccess] = useState(false);
    // Trace ("View trace") states — fetched lazily when the dialog opens
    const [traceDialogOpen, setTraceDialogOpen] = useState(false);
    const [traceData, setTraceData] = useState<AgentOpTraceResult | null>(null);
    const [traceLoading, setTraceLoading] = useState(false);
    const [traceError, setTraceError] = useState<string | null>(null);
    const loadTrace = useCallback(async () => {
        setTraceLoading(true);
        setTraceError(null);
        try {
            const result = await chatApiClient.getMessageTrace(message.id);
            if (!result) {
                setTraceData(null);
                setTraceError(t('chat.trace.none'));
            } else {
                setTraceData(result);
            }
        } catch (err) {
            setTraceError(err instanceof Error ? err.message : String(err));
        } finally {
            setTraceLoading(false);
        }
    }, [message.id, t]);
    // Rollback button now shows on USER messages (not assistant messages)
    // "Rollback to this message" = restore state BEFORE the assistant responded to this user message
    const hasSnapshotId = isUser && !!message.metadata?.snapshotId;
    // Hover flyouts off the more-menu: "Usage" (token rows) and "Context"
    // (what was injected before the request went out). One flyout at a time.
    const usageButtonRef = useRef<HTMLButtonElement | null>(null);
    const contextButtonRef = useRef<HTMLButtonElement | null>(null);
    const usagePopoverRef = useRef<HTMLDivElement | null>(null);
    const usageHoverTimeoutRef = useRef<number | null>(null);
    const [usagePopoverPosition, setUsagePopoverPosition] = useState<{ kind: MenuDetailKind; top: number; left: number } | null>(null);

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
        if (!messageIsStreaming) return;
        setMenuOpen(false);
        setUsagePopoverPosition(null);
        setMemoryPopoverPosition(null);
        setMemoryPopoverVisible(false);
        setMemoryPopoverClosing(false);
    }, [messageIsStreaming]);

    // Check for compaction messages
    const isCompactionIndicator = message.metadata?.isCompactionIndicator === true;
    const isCompactionSummary = message.metadata?.isCompactionSummary === true;
    // The personal agent reminding Alma to keep a promise: not something the user said.
    const isPersonalNudge = message.message.role === 'user' && (message.metadata as Record<string, unknown> | undefined)?.personalNudge === true;
    // Startup recovery's injected turn: a chip, never the envelope and its tool JSON.
    const isRecovery = isRecoveryInjected(message.message, message.metadata as Record<string, unknown> | undefined);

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

            // Only stop when something is actually generating. On an idle thread
            // the server's stop handler still broadcasts thread_generating:false
            // (deliberately, to unstick stale STOP buttons) — and that broadcast
            // hit Chat's completion handler, clearing retryingMessageId ~50ms
            // after retry start: the hidden messages flashed back until the new
            // version finally landed.
            if (isLoading) {
                await chatThreadManager.stopGeneration(threadId).catch(() => {});
            }
            // Retry mode: pass null for userMessage, backend will read messages from DB up to retryOfMessageId
            await chatThreadManager.generateResponse(threadId, modelForGeneration, null, {
                retryOfMessageId: targetMessage.id,
                tools: toolsForApi,
                reasoningEffort,
                enabledMCPServerIds: selectedMCPServers,
            });
        },
        [threadId, modelForGeneration, selectedTools, selectedMCPServers, reasoningEffort, onRetryStart, isLoading]
    );

    const retryFromConversationEnd = useCallback(async () => {
        if (!modelForGeneration) return;
        // Optimistically set loading state immediately (no specific message to retry)
        onRetryStart?.('');
        // Convert ToolSelectionMode to array for API
        const toolsForApi = selectedTools === AUTO_TOOL_SELECTION ? [AUTO_TOOL_SELECTION] : selectedTools;
        // See retryAssistantMessage: stopping an idle thread broadcasts a
        // spurious thread_generating:false that resets the retry UI state.
        if (isLoading) {
            await chatThreadManager.stopGeneration(threadId).catch(() => {});
        }
        // Generate new response from conversation end - no retryOfMessageId needed
        // Backend will read all messages from activePath and generate a new response.
        // `regenerate` lets the server supersede a turn still running there: isLoading
        // lags after a network error, and repeated clicks otherwise ran in parallel.
        await chatThreadManager.generateResponse(threadId, modelForGeneration, null, {
            regenerate: true,
            tools: toolsForApi,
            reasoningEffort,
            enabledMCPServerIds: selectedMCPServers,
        });
    }, [threadId, modelForGeneration, selectedTools, selectedMCPServers, reasoningEffort, onRetryStart, isLoading]);

    const handleResumeInterruptedTask = useCallback(async (taskId: string) => {
        await chatApiClient.resumeAgentTask(taskId);
    }, []);

    const markdownText = (message.message.parts || [])
        .map(p => {
            if (isTextPart(p)) return p.text;
            if (isFilePart(p)) return `![file](${p.url})`;
            if (isReasoningPart(p)) return `> ${p.text}`;
            return getCompletionPartText(p) ?? '';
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
    // Cache hit rate = provider-reported cached input tokens / total input tokens.
    // Shown even when it's 0% (a cache miss / first turn is informative), but hidden
    // when the provider didn't report cache reads at all.
    const formatCacheHitRateValue = (cached?: number | null, input?: number | null) => {
        if (typeof cached !== 'number' || typeof input !== 'number' || Number.isNaN(cached) || Number.isNaN(input) || input <= 0 || cached < 0) {
            return 'N/A';
        }
        const rate = Math.min(100, (cached / input) * 100);
        return `${rate.toFixed(1)}%`;
    };

    const turnEndReason = !isUser ? message.metadata?.turnEndReason : undefined;

    // Injected context: streaming values while generating, persisted metadata after.
    const { enabledSkills } = useSkills();
    const contextMemories = retrievedMemories?.length ? retrievedMemories : usedMemories;
    const contextTools = autoSelectedTools?.length ? autoSelectedTools : message.metadata?.autoSelectedTools || [];
    const contextSkills = useMemo(() => {
        const ids = autoSelectedSkills?.length ? autoSelectedSkills : message.metadata?.autoSelectedSkills || [];
        return resolveSkillNames(ids, enabledSkills, message.metadata?.autoSelectedSkills, message.metadata?.autoSelectedSkillNames);
    }, [autoSelectedSkills, message.metadata?.autoSelectedSkills, message.metadata?.autoSelectedSkillNames, enabledSkills]);
    const hasContext = !isUser && (contextMemories.length > 0 || contextTools.length > 0 || contextSkills.length > 0);
    const contextCounts = [
        contextMemories.length > 0 && t('chat.memory.retrievedCount', { count: contextMemories.length }),
        contextTools.length > 0 && t('chat.tools.selectedCount', { count: contextTools.length }),
        contextSkills.length > 0 && t('chat.skills.selectedCount', { count: contextSkills.length }),
    ].filter((label): label is string => typeof label === 'string');

    const usageRows = usageStats
        ? [
              { key: 'inputTokens', label: t('chat.messageMenu.inputTokens'), value: formatTokenValue(usageStats.inputTokens) },
              { key: 'outputTokens', label: t('chat.messageMenu.outputTokens'), value: formatTokenValue(usageStats.outputTokens) },
              { key: 'cacheRead', label: t('chat.messageMenu.cacheRead'), value: formatTokenValue(usageStats.cachedInputTokens) },
              {
                  key: 'cacheHitRate',
                  label: t('chat.messageMenu.cacheHitRate'),
                  value: formatCacheHitRateValue(usageStats.cachedInputTokens, usageStats.inputTokens),
              },
              { key: 'cacheWrite', label: t('chat.messageMenu.cacheWrite'), value: formatTokenValue(usageStats.cacheWriteInputTokens) },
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
        const gap = 12;
        const width = Math.min(292, window.innerWidth - gap * 2);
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
    }, [hasMemories, cancelScheduledHideMemoryDetail, computeMemoryPopoverPosition]);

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

    const computeUsagePopoverPosition = useCallback(
        (kind: MenuDetailKind) => {
            const button = kind === 'usage' ? usageButtonRef.current : contextButtonRef.current;
            if (typeof window === 'undefined' || !button) {
                return;
            }
            const rect = button.getBoundingClientRect();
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
            setUsagePopoverPosition({ kind, top, left });
        },
        [isUser]
    );

    const handleUsageMouseEnter = useCallback(() => {
        if (!usageRows.length) return;
        cancelScheduledHideUsageDetail();
        computeUsagePopoverPosition('usage');
    }, [usageRows.length, cancelScheduledHideUsageDetail, computeUsagePopoverPosition]);

    const handleContextMouseEnter = useCallback(() => {
        if (!hasContext) return;
        cancelScheduledHideUsageDetail();
        computeUsagePopoverPosition('context');
    }, [hasContext, cancelScheduledHideUsageDetail, computeUsagePopoverPosition]);

    const handleUsageMouseLeave = useCallback(() => {
        scheduleHideUsageDetail();
    }, [scheduleHideUsageDetail]);

    const handleUsageDetailMouseEnter = useCallback(() => {
        cancelScheduledHideUsageDetail();
    }, [cancelScheduledHideUsageDetail]);

    const handleUsageDetailMouseLeave = useCallback(() => {
        scheduleHideUsageDetail();
    }, [scheduleHideUsageDetail]);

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

    // The flyout is centered on its menu item; a tall one (a long context
    // list) would run past the viewport edge and look cropped. Measure after
    // paint and nudge it back inside.
    useLayoutEffect(() => {
        if (typeof window === 'undefined' || !usagePopoverPosition || !usagePopoverRef.current) return;
        const gap = 12;
        const rect = usagePopoverRef.current.getBoundingClientRect();
        let delta = 0;
        if (rect.top < gap) delta = gap - rect.top;
        else if (rect.bottom > window.innerHeight - gap) delta = window.innerHeight - gap - rect.bottom;
        if (Math.abs(delta) < 0.5) return;
        setUsagePopoverPosition(prev => (prev ? { ...prev, top: prev.top + delta } : prev));
    }, [usagePopoverPosition]);

    const usageDetailPortal =
        usagePopoverPosition && (usagePopoverPosition.kind === 'usage' ? usageRows.length > 0 : hasContext) && typeof document !== 'undefined'
            ? createPortal(
                  <div
                      ref={usagePopoverRef}
                      role="status"
                      className="fixed z-[2100] w-[240px] max-h-[calc(100vh-24px)] overflow-y-auto select-none rounded-xl border bg-popover/95 supports-[backdrop-filter]:backdrop-blur-xl shadow-md text-xs text-popover-foreground"
                      style={{ top: usagePopoverPosition.top, left: usagePopoverPosition.left, transform: 'translateY(-50%)' }}
                      onMouseEnter={handleUsageDetailMouseEnter}
                      onMouseLeave={handleUsageDetailMouseLeave}
                  >
                      {usagePopoverPosition.kind === 'usage' ? (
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
                      ) : (
                          <div className="divide-y divide-border/70">
                              {contextMemories.length > 0 && (
                                  <section className="px-4 py-3">
                                      <div className="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
                                          {t('chat.memory.retrievedCount', { count: contextMemories.length })}
                                      </div>
                                      <ul className="mt-2 space-y-1.5">
                                          {contextMemories.map((memory, index) => (
                                              <li key={memory.id || index} className="line-clamp-2 leading-[1.5] text-foreground/75">
                                                  {memory.content}
                                              </li>
                                          ))}
                                      </ul>
                                  </section>
                              )}
                              {contextTools.length > 0 && (
                                  <section className="px-4 py-3">
                                      <div className="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
                                          {t('chat.tools.selectedCount', { count: contextTools.length })}
                                      </div>
                                      <ul className="mt-2 space-y-1 text-foreground/75">
                                          {contextTools.map(tool => (
                                              <li key={tool}>{t(`chat.tools.items.${tool}.label`, tool)}</li>
                                          ))}
                                      </ul>
                                  </section>
                              )}
                              {contextSkills.length > 0 && (
                                  <section className="px-4 py-3">
                                      <div className="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
                                          {t('chat.skills.selectedCount', { count: contextSkills.length })}
                                      </div>
                                      <ul className="mt-2 space-y-1 text-foreground/75">
                                          {contextSkills.map(name => (
                                              <li key={name}>{name}</li>
                                          ))}
                                      </ul>
                                  </section>
                              )}
                          </div>
                      )}
                  </div>,
                  document.body
              )
            : null;

    const memoryDetailPortal =
        memoryPopoverPosition && hasMemories && memoryPopoverVisible && typeof document !== 'undefined'
            ? createPortal(
                  <div
                      ref={memoryPopoverRef}
                      id={`memory-popover-${message.id}`}
                      role="tooltip"
                      className={cn(
                          'memory-popover fixed z-[2100] w-[292px] max-w-[calc(100vw-24px)] max-h-[320px] overflow-y-auto rounded-xl border border-border/80 bg-popover text-popover-foreground shadow-lg',
                          memoryPopoverClosing && 'closing'
                      )}
                      style={{ top: memoryPopoverPosition.top, left: memoryPopoverPosition.left }}
                      onMouseEnter={handleMemoryDetailMouseEnter}
                      onMouseLeave={handleMemoryDetailMouseLeave}
                  >
                      <div className="divide-y divide-border/70">
                          {usedMemories.length > 0 && (
                              <section className="px-3.5 py-3">
                                  <div className="flex items-center gap-1.5 text-muted-foreground">
                                      <Brain className="size-3" />
                                      <h3 className="text-[10px] font-semibold uppercase tracking-[0.08em]">{t('chat.messageMenu.usedMemories')}</h3>
                                  </div>
                                  <div className="mt-2 space-y-2">
                                      {usedMemories.map((memory, index) => (
                                          <div
                                              key={memory.id || index}
                                              className="relative pl-2.5 text-xs leading-[1.5] text-foreground/75 before:absolute before:left-0 before:top-[0.45rem] before:size-[3px] before:rounded-full before:bg-muted-foreground/40"
                                          >
                                              {memory.content}
                                          </div>
                                      ))}
                                  </div>
                              </section>
                          )}
                          {createdMemories.length > 0 && (
                              <section className="px-3.5 py-3">
                                  <div className="flex items-center gap-1.5 text-emerald-600 dark:text-emerald-400">
                                      <Wand2 className="size-3" />
                                      <h3 className="text-[10px] font-semibold uppercase tracking-[0.08em]">{t('chat.messageMenu.createdMemories')}</h3>
                                  </div>
                                  <div className="mt-2 space-y-2">
                                      {createdMemories.map((memory, index) => (
                                          <div
                                              key={memory.id || index}
                                              className="relative pl-2.5 text-xs leading-[1.5] text-foreground/75 before:absolute before:left-0 before:top-[0.45rem] before:size-[3px] before:rounded-full before:bg-emerald-500/50"
                                          >
                                              {memory.content}
                                          </div>
                                      ))}
                                  </div>
                              </section>
                          )}
                          {deletedMemories.length > 0 && (
                              <section className="px-3.5 py-3">
                                  <div className="flex items-center gap-1.5 text-red-600 dark:text-red-400">
                                      <Trash2 className="size-3" />
                                      <h3 className="text-[10px] font-semibold uppercase tracking-[0.08em]">{t('chat.messageMenu.deletedMemories')}</h3>
                                  </div>
                                  <div className="mt-2 space-y-2">
                                      {deletedMemories.map((memory, index) => (
                                          <div
                                              key={memory.id || index}
                                              className="relative pl-2.5 text-xs leading-[1.5] text-muted-foreground line-through decoration-red-500/30 before:absolute before:left-0 before:top-[0.45rem] before:size-[3px] before:rounded-full before:bg-red-500/50"
                                          >
                                              {memory.content}
                                          </div>
                                      ))}
                                  </div>
                              </section>
                          )}
                      </div>
                  </div>,
                  document.body
              )
            : null;

    // Hide compaction summary messages (they're only for AI context)
    if (isCompactionSummary || isPersonalNudge) {
        return null;
    }

    if (isRecovery) {
        return <RecoveryDivider />;
    }

    // Render compaction indicator as a refined divider (click-to-expand summary)
    if (isCompactionIndicator) {
        const compactedCount = message.metadata?.compactedMessageCount ?? 0;
        const originalTokens = message.metadata?.originalTokens ?? 0;
        const compactedTokens = message.metadata?.compactedTokens ?? 0;
        const savedTokens = originalTokens - compactedTokens;
        const summaryContent = message.metadata?.compactionSummary ?? '';

        return <CompactionDivider compactedCount={compactedCount} savedTokens={savedTokens} summary={summaryContent} />;
    }

    const renderDuration = performance.now() - renderStart;
    if (renderDuration > 10) {
        console.warn(`[ChatMessageCard] Render took ${renderDuration.toFixed(0)}ms for message ${message.id}`);
    }

    // Agents this turn dispatched with run_in_background that are still going
    // (`subagentMessages` is already this message's own slice). The turn itself
    // has ended, but the work has not: BGResume picks the thread back up when
    // they finish, so the footer must not read as "done".
    const runningBackgroundAgents = (() => {
        if (isUser || messageIsStreaming || !subagentMessages) return 0;
        let count = 0;
        for (const subagent of subagentMessages.values()) {
            if (subagent.isStreaming) count++;
        }
        return count;
    })();

    // Total wall-clock for the run ("Worked for 1m 34s") — assistant turns that
    // actually did agent work. Sits on the action-toolbar row, always visible.
    const workedForLabel = (() => {
        if (isUser || messageIsStreaming || runningBackgroundAgents > 0) return null;
        const parts = message.message.parts;
        if (!Array.isArray(parts) || !parts.some(p => isToolUIPart(p) || isDynamicToolPart(p))) return null;
        const usage = message.metadata.usage;
        const ms = (usage?.timeToFirstTokenMs ?? 0) + (usage?.streamingDurationMs ?? 0);
        if (ms < 1000) return null;
        const totalSeconds = Math.round(ms / 1000);
        if (totalSeconds < 60) return `${totalSeconds}s`;
        return `${Math.floor(totalSeconds / 60)}m ${totalSeconds % 60}s`;
    })();

    // Send time rides on the hover toolbar next to the actions — showing it
    // above every bubble read as chrome, not conversation.
    const sentAt = (() => {
        const date = messageSendTime(message);
        if (!date) return null;
        const locale = getCurrentLanguage();
        return {
            iso: date.toISOString(),
            short: date.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' }),
            full: date.toLocaleString(locale, { dateStyle: 'full', timeStyle: 'medium' }),
        };
    })();
    // Same box height as the size="icon" buttons beside it (size-7), so its
    // tooltip anchors at the same top edge as theirs — as bare inline text the
    // tooltip hung a few px lower than its neighbours'.
    const sentAtLabel = sentAt && (
        <Tooltip>
            <TooltipTrigger asChild>
                <time dateTime={sentAt.iso} className="inline-flex h-7 shrink-0 cursor-default select-none items-center px-1 text-[11px] tabular-nums">
                    {sentAt.short}
                </time>
            </TooltipTrigger>
            <TooltipContent>{sentAt.full}</TooltipContent>
        </Tooltip>
    );

    return (
        <div
            className={`relative flex flex-col min-w-0 ${isUser ? 'justify-end' : 'justify-start'} group/message ${
                isDeleting ? 'message-smoke-out pointer-events-none' : ''
            }`}
            onContextMenu={replyMenu.onContextMenu}
        >
            {replyMenu.menu}
            {isUser && message.metadata?.teamAuthor && (
                // A teammate's post in a shared thread: say who, above their bubble.
                <div className="mb-1 flex flex-col items-end gap-1 px-2 text-xs text-muted-foreground">
                    <div className="flex items-center gap-1.5">
                        <PersonAvatar name={message.metadata.teamAuthor.name} avatar={message.metadata.teamAuthor.avatar} size={16} />
                        <span className="truncate">{message.metadata.teamAuthor.name}</span>
                    </div>
                    {message.metadata.quote && (
                        <div className="line-clamp-3 max-w-[80%] whitespace-pre-wrap border-l-2 border-border pl-2 text-left">{message.metadata.quote}</div>
                    )}
                </div>
            )}
            {message.metadata?.replyTo && <MessageReplyQuote replyTo={message.metadata.replyTo} threadId={threadId} align={isUser ? 'end' : 'start'} />}
            <div className="flex min-w-0 flex-col" {...longPressHandlers}>
                <ChatMessageContent
                    threadId={threadId}
                    message={message}
                    isLoading={messageIsStreaming}
                    animateUserEntry={isDeleting ? 'none' : animateUserEntry}
                    enableArtifacts={enableArtifacts}
                    autoSelectedTools={autoSelectedTools}
                    autoSelectedSkills={autoSelectedSkills}
                    retrievedMemories={retrievedMemories}
                    subagentMessages={subagentMessages}
                    onResumeInterruptedTask={handleResumeInterruptedTask}
                />
            </div>

            <ReactionChips reactions={reactions} onToggle={toggleReaction} alignEnd={isUser} />

            {/* Skill extraction card for assistant messages */}
            {!isUser && skillExtraction && skillExtraction.stage !== 'skipped' && (
                <div className="px-4 mt-2 max-w-[min(85%,640px)]">
                    <SkillExtractionCard
                        stage={skillExtraction.stage}
                        message={skillExtraction.message}
                        extractedSkill={skillExtraction.extractedSkill}
                        onViewSkill={onViewExtractedSkill}
                    />
                </div>
            )}

            {/* Toolbar row below the bubble: always-visible run duration + hover-revealed actions */}
            <div className={`mt-3 px-2 flex ${isUser ? 'items-end justify-end' : 'items-center gap-3'}`}>
                {runningBackgroundAgents > 0 ? (
                    <span className="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground" data-testid="background-agents-running">
                        <Loader2 className="size-3.5 animate-spin" />
                        {t('chat.backgroundAgentsRunning', { count: runningBackgroundAgents })}
                    </span>
                ) : (
                    workedForLabel && (
                        <span className="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
                            <Activity className="size-3.5" />
                            {t('chat.workedFor', { duration: workedForLabel })}
                        </span>
                    )
                )}
                <div
                    // Hidden = `visibility:hidden`, not just `opacity:0`: an
                    // opacity-0 row is still painted into its layer, and on
                    // Windows a stale strip of it (the bottom few px of the
                    // send time) could survive the fade-out when the mouse left
                    // for the composer (Discord report). visibility takes the
                    // row out of painting altogether once the fade has run —
                    // the 150ms delay applies only on the way out, so hover
                    // still fades it in from the first frame.
                    className={cn(
                        'flex items-center gap-1 text-muted-foreground',
                        !showHoverToolbar
                            ? 'invisible opacity-0 pointer-events-none'
                            : menuOpen || memoryPopoverVisible || reactionPickerOpen
                              ? 'visible opacity-100 pointer-events-auto [transition:opacity_150ms]'
                              : 'invisible opacity-0 pointer-events-none [transition:opacity_150ms,visibility_0s_150ms] group-hover/message:visible group-hover/message:opacity-100 group-hover/message:pointer-events-auto group-hover/message:[transition:opacity_150ms]',
                        memoryPopoverVisible && 'memory-popover-open'
                    )}
                >
                    {isUser && sentAtLabel}
                    {hasMemories && (
                        <Button
                            ref={memoryButtonRef}
                            size="icon"
                            variant="ghost"
                            className="text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:bg-muted focus-visible:text-foreground"
                            aria-label={t('chat.messageMenu.memory')}
                            aria-expanded={memoryPopoverVisible}
                            aria-controls={`memory-popover-${message.id}`}
                            onMouseEnter={handleMemoryMouseEnter}
                            onMouseLeave={handleMemoryMouseLeave}
                            onFocus={handleMemoryMouseEnter}
                            onBlur={handleMemoryMouseLeave}
                            onClick={e => {
                                e.stopPropagation();
                            }}
                        >
                            <Brain className="size-3" />
                        </Button>
                    )}

                    {canReact && (
                        <ReactionPickerButton open={reactionPickerOpen} onOpenChange={setReactionPickerOpen} reactions={reactions} onPick={toggleReaction} />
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

                    {canReadAloud && (
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <Button
                                    size="icon"
                                    variant="ghost"
                                    className={`transition-all duration-200 ${ttsStatus === 'playing' ? 'text-primary' : ''}`}
                                    onMouseEnter={() => prewarmTtsForText(plainText)}
                                    onClick={e => {
                                        e.stopPropagation();
                                        void toggleSpeak(ttsId, plainText);
                                    }}
                                >
                                    {ttsStatus === 'loading' ? <Loader2 className="size-3 animate-spin" /> : <Volume2 className="size-3" />}
                                </Button>
                            </TooltipTrigger>
                            <TooltipContent>{ttsStatus === 'idle' ? t('chat.messageMenu.readAloud') : t('chat.messageMenu.stopReading')}</TooltipContent>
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
                                    {(usageRows.length > 0 || hasContext || turnEndReason) && (
                                        <>
                                            {hasContext && (
                                                <button
                                                    ref={contextButtonRef}
                                                    role="menuitem"
                                                    type="button"
                                                    className="w-full text-left px-3 h-8 leading-8 hover:bg-muted/50 transition-all duration-200 flex items-center gap-2 text-muted-foreground"
                                                    onMouseEnter={handleContextMouseEnter}
                                                    onMouseLeave={handleUsageMouseLeave}
                                                    onFocus={handleContextMouseEnter}
                                                    onBlur={handleUsageMouseLeave}
                                                    onClick={e => {
                                                        e.preventDefault();
                                                        e.stopPropagation();
                                                    }}
                                                >
                                                    <ContextInjectIcon className="w-3.5 h-3.5 flex-shrink-0" />
                                                    <span className="flex-1 text-left">{t('chat.messageMenu.context')}</span>
                                                    <span className="text-[10px] tabular-nums text-muted-foreground/70">{contextCounts.join(' · ')}</span>
                                                </button>
                                            )}
                                            {usageRows.length > 0 && (
                                                <button
                                                    ref={usageButtonRef}
                                                    role="menuitem"
                                                    type="button"
                                                    className="w-full text-left px-3 h-8 leading-8 hover:bg-muted/50 transition-all duration-200 flex items-center gap-2 text-muted-foreground"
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
                                            )}
                                            {turnEndReason && (
                                                <div
                                                    role="menuitem"
                                                    className="w-full text-left px-3 h-8 leading-8 flex items-center gap-2 text-muted-foreground"
                                                >
                                                    <span
                                                        className={`inline-block h-2 w-2 rounded-full flex-shrink-0 ${
                                                            // Map raw provider finish reasons to indicator colors
                                                            // Green: normal stop (OpenAI: stop, Anthropic: end_turn, Google: STOP, stop_sequence)
                                                            // Amber: token limit (OpenAI: length, Anthropic: max_tokens, Google: MAX_TOKENS)
                                                            // Blue: tool use (OpenAI: tool_calls, Anthropic: tool_use)
                                                            // Orange: content filter (OpenAI: content_filter, Google: SAFETY, RECITATION)
                                                            // Red: error
                                                            /^(stop|end_turn|STOP|stop_sequence)$/.test(turnEndReason)
                                                                ? 'bg-emerald-500'
                                                                : /^(length|max_tokens|MAX_TOKENS)$/.test(turnEndReason)
                                                                  ? 'bg-amber-500'
                                                                  : /^(tool_calls|tool_use|function_call)$/.test(turnEndReason)
                                                                    ? 'bg-sky-500'
                                                                    : /^(content_filter|SAFETY|RECITATION)$/.test(turnEndReason)
                                                                      ? 'bg-orange-500'
                                                                      : /^error$/.test(turnEndReason)
                                                                        ? 'bg-destructive'
                                                                        : 'bg-muted-foreground/50'
                                                        }`}
                                                    />
                                                    <span className="text-muted-foreground/70">{t('chat.messageMenu.turnEndReason')}</span>
                                                    <span className="ml-auto font-mono text-xs text-foreground">{turnEndReason}</span>
                                                </div>
                                            )}
                                            <div className="my-1 h-px bg-border" />
                                        </>
                                    )}
                                    <button
                                        role="menuitem"
                                        className={`w-full text-left px-3 h-8 leading-8 hover:bg-muted/50 transition-all duration-200 flex items-center gap-2 ${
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
                                        className={`w-full text-left px-3 h-8 leading-8 hover:bg-muted/50 transition-all duration-200 flex items-center gap-2 ${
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
                                    <button
                                        role="menuitem"
                                        className="w-full text-left px-3 h-8 leading-8 hover:bg-muted/50 transition-all duration-200 flex items-center gap-2"
                                        onClick={handleReferenceMessage}
                                    >
                                        <AtSign className="w-3.5 h-3.5 flex-shrink-0" />
                                        {t('references.actions.referenceMessage')}
                                    </button>
                                    <button
                                        role="menuitem"
                                        className="w-full text-left px-3 h-8 leading-8 hover:bg-muted/50 transition-all duration-200 flex items-center gap-2"
                                        onClick={() => {
                                            setMsgRefsDialogOpen(true);
                                            setMenuOpen(false);
                                        }}
                                    >
                                        <Link2 className="w-3.5 h-3.5 flex-shrink-0" />
                                        <span className="flex-1">{t('references.messageRefs.menuItem')}</span>
                                        {msgRefsCount != null && msgRefsCount > 0 && (
                                            <span className="rounded bg-muted px-1 text-[10px] text-muted-foreground">{msgRefsCount}</span>
                                        )}
                                    </button>
                                    {onBranchRequest && (
                                        <button
                                            role="menuitem"
                                            className={`w-full text-left px-3 h-8 leading-8 hover:bg-muted/50 transition-all duration-200 flex items-center gap-2 ${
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
                                    {hasSnapshotId && onRollbackRequest && (
                                        <button
                                            role="menuitem"
                                            className={`w-full text-left px-3 h-8 leading-8 hover:bg-muted/50 transition-all duration-200 flex items-center gap-2 ${
                                                rollbackSuccess ? 'text-green-600 dark:text-green-400' : ''
                                            }`}
                                            onClick={() => {
                                                setMenuOpen(false);
                                                setRollbackDialogOpen(true);
                                            }}
                                        >
                                            {rollbackSuccess ? (
                                                <Check className="w-3.5 h-3.5 flex-shrink-0" />
                                            ) : (
                                                <Undo2 className="w-3.5 h-3.5 flex-shrink-0" />
                                            )}
                                            {t('chat.messageMenu.rollback')}
                                        </button>
                                    )}
                                    {!isUser && (
                                        <button
                                            role="menuitem"
                                            className="w-full text-left px-3 h-8 leading-8 hover:bg-muted/50 transition-all duration-200 flex items-center gap-2"
                                            onClick={() => {
                                                setMenuOpen(false);
                                                setTraceDialogOpen(true);
                                                loadTrace();
                                            }}
                                        >
                                            <Activity className="w-3.5 h-3.5 flex-shrink-0" />
                                            {t('chat.messageMenu.viewTrace')}
                                        </button>
                                    )}
                                    <div className="my-1 h-px bg-border" />
                                    <button
                                        role="menuitem"
                                        className="w-full text-left px-3 h-8 leading-8 text-destructive hover:bg-destructive/10 flex items-center gap-2"
                                        onClick={async () => {
                                            try {
                                                if (isInLiveTurn ?? true) {
                                                    await chatThreadManager.stopGeneration(threadId).catch(() => {});
                                                }
                                                await chatThreadManager.deleteMessage(message.id, threadId);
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
                    {!isUser && sentAtLabel}
                </div>
            </div>
            {showHoverToolbar && usageDetailPortal}
            {showHoverToolbar && memoryDetailPortal}
            <MessageReferencesDialog
                open={msgRefsDialogOpen}
                onOpenChange={setMsgRefsDialogOpen}
                messageUri={messageSlotUri}
                currentThreadId={message.threadId}
            />
            {/* Rollback Dialog */}
            <AlertDialog open={rollbackDialogOpen} onOpenChange={setRollbackDialogOpen}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{t('chat.rollback.title')}</AlertDialogTitle>
                        <AlertDialogDescription>{t('chat.rollback.description')}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <div className="py-4">
                        <RadioGroup value={rollbackMode} onValueChange={(value: 'files-only' | 'files-and-messages') => setRollbackMode(value)}>
                            <div className="flex items-center space-x-2 mb-3">
                                <RadioGroupItem value="files-only" id="files-only" />
                                <Label htmlFor="files-only" className="cursor-pointer">
                                    <div className="font-medium">{t('chat.rollback.filesOnly')}</div>
                                    <div className="text-sm text-muted-foreground">{t('chat.rollback.filesOnlyDescription')}</div>
                                </Label>
                            </div>
                            <div className="flex items-center space-x-2">
                                <RadioGroupItem value="files-and-messages" id="files-and-messages" />
                                <Label htmlFor="files-and-messages" className="cursor-pointer">
                                    <div className="font-medium">{t('chat.rollback.filesAndMessages')}</div>
                                    <div className="text-sm text-muted-foreground">{t('chat.rollback.filesAndMessagesDescription')}</div>
                                </Label>
                            </div>
                        </RadioGroup>
                    </div>
                    <AlertDialogFooter>
                        <AlertDialogCancel disabled={rollingBack}>{t('common.cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            disabled={rollingBack}
                            onClick={async e => {
                                e.preventDefault();
                                if (!onRollbackRequest) return;
                                setRollingBack(true);
                                try {
                                    await onRollbackRequest(message.id, rollbackMode);
                                    setRollbackSuccess(true);
                                    setTimeout(() => {
                                        setRollbackSuccess(false);
                                        setRollbackDialogOpen(false);
                                    }, 800);
                                } catch (err) {
                                    console.error('Rollback failed:', err);
                                } finally {
                                    setRollingBack(false);
                                }
                            }}
                        >
                            {rollingBack ? t('chat.rollback.rollingBack') : t('chat.rollback.confirm')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
            {/* Trace ("View trace") dialog — the Execution Snapshot for this turn */}
            <Dialog open={traceDialogOpen} onOpenChange={setTraceDialogOpen}>
                <DialogContent className="max-w-2xl">
                    <DialogHeader>
                        <DialogTitle className="flex items-center gap-2">
                            <Activity className="w-4 h-4" />
                            {t('chat.trace.title')}
                        </DialogTitle>
                    </DialogHeader>
                    <div className="px-6 pb-2 max-h-[70vh] overflow-y-auto">
                        {traceLoading ? (
                            <div className="py-10 text-center text-sm text-muted-foreground">{t('chat.trace.loading')}</div>
                        ) : traceError || !traceData ? (
                            <div className="py-10 text-center text-sm text-muted-foreground">{traceError || t('chat.trace.none')}</div>
                        ) : (
                            <div className="space-y-3">
                                {/* Summary header */}
                                <div className="rounded-lg border bg-muted/30 p-3 space-y-2">
                                    <div className="flex items-center gap-2 flex-wrap text-ui-sm">
                                        <span className="font-mono text-xs text-foreground">{traceData.op.model || '—'}</span>
                                        <span
                                            className={`ml-auto inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs ${
                                                traceData.op.status === 'completed'
                                                    ? 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-400'
                                                    : traceData.op.status === 'error'
                                                      ? 'bg-destructive/15 text-destructive'
                                                      : traceData.op.status === 'aborted'
                                                        ? 'bg-amber-500/15 text-amber-600 dark:text-amber-400'
                                                        : 'bg-muted text-muted-foreground'
                                            }`}
                                        >
                                            {traceData.op.status}
                                        </span>
                                    </div>
                                    <div className="flex items-center gap-2 text-xs text-muted-foreground">
                                        <span className={`inline-block h-2 w-2 rounded-full ${traceReasonDotClass(traceData.op.turnEndReason)}`} />
                                        <span className="font-mono text-foreground">{traceData.op.turnEndReason}</span>
                                        <span className="text-muted-foreground/60">({traceData.op.turnEndReasonSource})</span>
                                        <span className="ml-auto">
                                            {traceData.op.stepCount} {t('chat.trace.steps')} · {(traceData.op.durationMs / 1000).toFixed(1)}s ·{' '}
                                            {fmtTok(traceData.op.totalTokens)} tok · ctx {fmtTok(traceData.op.contextTokens)}
                                        </span>
                                    </div>
                                    {traceData.op.errorMessage && (
                                        <div className="text-xs text-destructive font-mono break-all">{traceData.op.errorMessage}</div>
                                    )}
                                </div>
                                {/* Per-step list */}
                                <div className="space-y-2">
                                    {traceData.steps.map(s => (
                                        <div key={s.id} className="rounded-lg border p-2.5 text-xs">
                                            <div className="flex items-center gap-2">
                                                <span className="font-mono text-muted-foreground">#{s.seq}</span>
                                                <span
                                                    className={`inline-flex items-center gap-1 rounded px-1.5 py-0.5 ${
                                                        s.stepType === 'call_tool'
                                                            ? 'bg-sky-500/15 text-sky-600 dark:text-sky-400'
                                                            : 'bg-muted text-muted-foreground'
                                                    }`}
                                                >
                                                    {s.stepType === 'call_tool' ? <Wrench className="w-3 h-3" /> : <Brain className="w-3 h-3" />}
                                                    {s.stepType}
                                                </span>
                                                {s.rawFinishReason && (
                                                    <span className="inline-flex items-center gap-1 font-mono text-muted-foreground">
                                                        <span className={`inline-block h-1.5 w-1.5 rounded-full ${traceReasonDotClass(s.rawFinishReason)}`} />
                                                        {s.rawFinishReason}
                                                    </span>
                                                )}
                                                <span className="ml-auto text-muted-foreground/70">
                                                    in {fmtTok(s.inputTokens)} · out {fmtTok(s.outputTokens)} · {(s.durationMs / 1000).toFixed(1)}s
                                                </span>
                                            </div>
                                            {s.toolNames && s.toolNames.length > 0 && (
                                                <div className="mt-1.5 flex flex-wrap gap-1">
                                                    {s.toolNames.map((n, i) => (
                                                        <span key={i} className="rounded bg-sky-500/10 text-sky-600 dark:text-sky-400 px-1.5 py-0.5 font-mono">
                                                            {n}
                                                        </span>
                                                    ))}
                                                </div>
                                            )}
                                            {s.textPreview && <div className="mt-1.5 text-muted-foreground line-clamp-2 text-left">{s.textPreview}</div>}
                                        </div>
                                    ))}
                                </div>
                            </div>
                        )}
                    </div>
                </DialogContent>
            </Dialog>
        </div>
    );
}, isEqual);

// Map a raw provider finish reason to an indicator color (shared by the trace
// dialog header and per-step rows). Mirrors the inline logic in the ... menu.
function traceReasonDotClass(reason: string): string {
    if (/^(stop|end_turn|STOP|stop_sequence)$/.test(reason)) return 'bg-emerald-500';
    if (/^(length|max_tokens|MAX_TOKENS)$/.test(reason)) return 'bg-amber-500';
    if (/^(tool_calls|tool_use|function_call)$/.test(reason)) return 'bg-sky-500';
    if (/^(content_filter|SAFETY|RECITATION)$/.test(reason)) return 'bg-orange-500';
    if (/^error$/.test(reason)) return 'bg-destructive';
    return 'bg-muted-foreground/50';
}

// Compact token formatter (1480 → "1.5k").
function fmtTok(n: number): string {
    return n >= 1000 ? `${(n / 1000).toFixed(1)}k` : `${n}`;
}
