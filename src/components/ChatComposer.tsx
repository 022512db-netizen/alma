import { type ReactNode, type Ref, type FormEvent, useMemo } from 'react';
import {
    PromptInput,
    PromptInputAttachments,
    PromptInputFileUpload,
    PromptInputSubmit,
    PromptInputTextarea,
    type PromptInputTextareaRef,
    PromptInputToolbar,
    PromptInputTools,
    SafePromptInputModelCombobox,
    type SkillToken,
} from '@/components/ai-elements/prompt-input';
import { SpeechInputAction } from '@/components/SpeechInputAction';
import { WorkspaceSelectorAction } from '@/components/WorkspaceSelectorAction';
import { ToolSelectorAction } from '@/components/ToolSelectorAction';
import { SkillSelectorAction, type SkillSelectionMode } from '@/components/SkillSelectorAction';
import { ReasoningEffortAction, type ReasoningEffort } from '@/components/ReasoningEffortAction';
import { IncognitoAction } from '@/components/IncognitoAction';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import type { AttachmentDraft } from '@/lib/attachmentUtils';
import type { ExtendedToolSelectionMode } from '@/constants/tools';
import { buildModelOptions } from '@/lib/modelUtils';
import type { ModelWithProvider } from '@/services';
import { useI18n, useSettings } from '@/hooks';
import { cn } from '@/lib/utils';

const DEFAULT_ACCEPT = 'image/*,.pdf,.doc,.docx,.txt,.md,.json,.csv';
const DEFAULT_MAX_SIZE_MB = 10;

export interface ChatComposerProps {
    // Form state
    input: string;
    onInputChange: (value: string) => void;
    attachments: AttachmentDraft[];
    onFileSelect: (file: File, dataUrl?: string, mediaType?: string, filePath?: string) => void;
    onImagePaste?: (file: File, dataUrl: string) => void;
    onRemoveAttachment: (index: number) => void;

    // Toolbar state
    selectedModel: string;
    onModelChange: (value: string) => void;
    selectedTools: ExtendedToolSelectionMode;
    onToolsChange: (tools: ExtendedToolSelectionMode) => void;
    selectedMCPServers: string[];
    onMCPServersChange: (servers: string[]) => void;
    toolsCompactView: boolean;
    onToolsCompactViewChange: (compact: boolean) => void;
    selectedSkillIds: SkillSelectionMode;
    onSkillsChange: (skills: SkillSelectionMode) => void;
    reasoningEffort: ReasoningEffort;
    onReasoningEffortChange: (effort: ReasoningEffort) => void;
    workspaceId?: string | null;
    onWorkspaceChange: (id: string | null) => void;
    enableArtifacts: boolean;
    onArtifactsChange: (enabled: boolean) => void;
    isIncognito: boolean;
    onIncognitoChange: (incog: boolean) => void;

    // Capability + display
    models: ModelWithProvider[] | null | undefined;
    threadHasMessages?: boolean;

    // Submit
    onSubmit: () => void;
    isSubmitting?: boolean;
    isStreaming?: boolean;
    onStop?: () => void;
    errorMode?: boolean;

    // Behavior knobs
    acceptedFileTypes?: string;
    maxSizeInMB?: number;
    textareaPlaceholder?: string;
    textareaMinHeight?: number;
    textareaMaxHeight?: number;
    textareaResizable?: boolean;
    textareaAutoFocus?: boolean;
    textareaRef?: Ref<PromptInputTextareaRef>;
    textareaSkillTokens?: SkillToken[];
    onTextareaHeightChange?: (h: number) => void;

    // Slots — consumers extend the toolbar without re-implementing it
    toolsExtras?: ReactNode;
    rightExtras?: ReactNode;
    overlay?: ReactNode;
    children?: ReactNode; // rendered inside the form after the toolbar (slash pickers, etc.)

    // Class hooks
    className?: string;
    formClassName?: string;
}

/**
 * The single source of truth for the chat composer UI. Both the new-chat
 * hero (src/pages/Main.tsx) and the active-thread page (src/pages/Chat.tsx)
 * render this. State stays controlled in the parent so persistence / side
 * effects / slash-command logic remain page-specific.
 *
 * Slots:
 *   • overlay      — absolute element behind/over the form (e.g. Christmas snow)
 *   • toolsExtras  — appended to the left toolbar after the model combobox
 *   • rightExtras  — prepended to the right action group (before Incognito)
 *   • children     — rendered inside the form below the toolbar (slash pickers)
 */
export function ChatComposer({
    input,
    onInputChange,
    attachments,
    onFileSelect,
    onImagePaste,
    onRemoveAttachment,

    selectedModel,
    onModelChange,
    selectedTools,
    onToolsChange,
    selectedMCPServers,
    onMCPServersChange,
    toolsCompactView,
    onToolsCompactViewChange,
    selectedSkillIds,
    onSkillsChange,
    reasoningEffort,
    onReasoningEffortChange,
    workspaceId,
    onWorkspaceChange,
    enableArtifacts,
    onArtifactsChange,
    isIncognito,
    onIncognitoChange,

    models,
    threadHasMessages = false,

    onSubmit,
    isSubmitting = false,
    isStreaming = false,
    onStop,
    errorMode = false,

    acceptedFileTypes = DEFAULT_ACCEPT,
    maxSizeInMB = DEFAULT_MAX_SIZE_MB,
    textareaPlaceholder,
    textareaMinHeight = 64,
    textareaMaxHeight = 280,
    textareaResizable = true,
    textareaAutoFocus = false,
    textareaRef,
    textareaSkillTokens,
    onTextareaHeightChange,

    toolsExtras,
    rightExtras,
    overlay,
    children,

    className,
    formClassName,
}: ChatComposerProps) {
    const { t } = useI18n();
    const { settings } = useSettings();

    const selectedModelMeta = useMemo(() => {
        if (!selectedModel || !models) return null;
        return models.find(m => `${m.providerId}:${m.id}` === selectedModel) ?? null;
    }, [selectedModel, models]);

    const supportsTools = selectedModelMeta?.capabilities?.functionCalling === true || selectedModelMeta?.capabilities?.functionCallingViaXml === true;
    const supportsReasoning = selectedModelMeta?.capabilities?.reasoning === true;

    const modelOptions = useMemo(() => buildModelOptions(models), [models]);

    const placeholder = textareaPlaceholder ?? t('chat.typing');

    const canSubmit = (input.trim().length > 0 || attachments.length > 0) && !!selectedModel && !isSubmitting && !isStreaming;

    const handleFormSubmit = (e: FormEvent<HTMLFormElement>) => {
        e.preventDefault();
        onSubmit();
    };

    const submitStatus = isSubmitting ? 'submitted' : errorMode ? 'error' : 'ready';

    return (
        <div className={cn('composer-shared relative', className)} data-appshot-drop-target="true">
            {overlay}
            <PromptInput
                onSubmit={handleFormSubmit}
                onFileDrop={onFileSelect}
                accept={acceptedFileTypes}
                maxSizeInMB={maxSizeInMB}
                className={cn('relative bg-transparent', formClassName)}
            >
                <PromptInputAttachments attachments={attachments} onRemove={onRemoveAttachment} />
                <PromptInputTextarea
                    ref={textareaRef}
                    value={input}
                    onChange={e => onInputChange(e.target.value)}
                    onImagePaste={onImagePaste}
                    placeholder={placeholder}
                    disabled={!selectedModel}
                    resizable={textareaResizable}
                    minHeight={textareaMinHeight}
                    maxHeight={textareaMaxHeight}
                    autoFocus={textareaAutoFocus}
                    onHeightChange={onTextareaHeightChange}
                    submitKey={settings?.keybindings?.sendMessage}
                    useSystemCaret={settings?.ui?.useSystemCaret}
                    skillTokens={textareaSkillTokens}
                />
                <PromptInputToolbar>
                    <PromptInputTools>
                        <PromptInputFileUpload
                            onFileSelect={onFileSelect}
                            disabled={!selectedModel || isStreaming || isSubmitting}
                            accept={acceptedFileTypes}
                            maxSizeInMB={maxSizeInMB}
                        />
                        {supportsTools && (
                            <WorkspaceSelectorAction
                                currentWorkspaceId={workspaceId}
                                threadHasMessages={threadHasMessages}
                                onWorkspaceChange={onWorkspaceChange}
                                disabled={isStreaming || isSubmitting}
                                enableArtifacts={enableArtifacts}
                                onArtifactsChange={onArtifactsChange}
                            />
                        )}
                        {supportsTools && (
                            <ToolSelectorAction
                                selectedTools={selectedTools}
                                onChange={onToolsChange}
                                selectedMCPServers={selectedMCPServers}
                                onMCPServersChange={onMCPServersChange}
                                isCompactView={toolsCompactView}
                                onCompactViewChange={onToolsCompactViewChange}
                            />
                        )}
                        {supportsTools && (
                            <SkillSelectorAction selectedSkillIds={selectedSkillIds} onChange={onSkillsChange} disabled={isStreaming || isSubmitting} />
                        )}
                        {supportsReasoning && (
                            <ReasoningEffortAction value={reasoningEffort} onChange={onReasoningEffortChange} disabled={isStreaming || isSubmitting} />
                        )}
                        <SafePromptInputModelCombobox value={selectedModel} onValueChange={onModelChange} models={modelOptions} />
                        {toolsExtras}
                    </PromptInputTools>
                    <div className="ml-auto flex shrink-0 items-center gap-1 pr-0.5">
                        {rightExtras}
                        <IncognitoAction value={isIncognito} onChange={onIncognitoChange} disabled={isStreaming || isSubmitting} />
                        <SpeechInputAction
                            onTranscript={text => {
                                onInputChange(input ? `${input} ${text}` : text);
                            }}
                            disabled={isStreaming || isSubmitting}
                        />
                        {isStreaming && onStop ? (
                            <Tooltip>
                                <TooltipTrigger asChild>
                                    <PromptInputSubmit className="prompt-submit-button" status="streaming" type="button" onClick={onStop} />
                                </TooltipTrigger>
                                <TooltipContent side="top">
                                    <span>{t('chat.stopGeneration')}</span>
                                </TooltipContent>
                            </Tooltip>
                        ) : (
                            <PromptInputSubmit className="prompt-submit-button" status={submitStatus} disabled={!canSubmit} aria-label={t('chat.send')} />
                        )}
                    </div>
                </PromptInputToolbar>
                {children}
            </PromptInput>
        </div>
    );
}
