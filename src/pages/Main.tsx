import { useState, useCallback, useEffect, useRef, useMemo } from 'react';
import { useNavigate } from 'react-router-dom';
import { useSWRConfig } from 'swr';
import { Button } from '@/components/ui/button';
import { ChatComposer } from '@/components/ChatComposer';
import type { PromptInputTextareaRef } from '@/components/ai-elements/prompt-input';
import { AUTO_SKILL_SELECTION, type SkillSelectionMode } from '@/components/SkillSelectorAction';
import type { ReasoningEffort } from '@/components/ReasoningEffortAction';
import { newChatThreadManager as chatThreadManager, ChatThread } from '@/lib/newChatThreads';
import type { AttachmentDraft } from '@/lib/attachmentUtils';
import { useI18n, useProviders, useActivitySuggestions, useSettings, useModelsWithSync, useMCPServers, useMCPClientTools } from '@/hooks';
import { ALL_TOOL_KEYS, AUTO_TOOL_SELECTION, type ExtendedToolSelectionMode } from '@/constants/tools';
import almaLogo from '@/../public/AppIcons/alma.png';

interface PendingNewChatSubmit {
    threadId: string;
    content: string;
    attachments?: AttachmentDraft[];
    reasoningEffort?: ReasoningEffort;
}

declare global {
    interface Window {
        __pendingNewChatSubmit?: PendingNewChatSubmit;
        __pendingThreadState?: {
            threadId: string;
            selectedMCPServers?: string[];
            selectedTools?: ExtendedToolSelectionMode;
        };
    }
}

export function Main() {
    const { t } = useI18n();
    const navigate = useNavigate();
    const { mutate } = useSWRConfig();
    const { settings } = useSettings();
    const { providers, isLoading: isLoadingProviders } = useProviders();
    const { suggestions, isLoading: isLoadingSuggestions } = useActivitySuggestions();
    const { models } = useModelsWithSync();
    const { mcpServers } = useMCPServers();
    const { mcpTools: allMcpTools } = useMCPClientTools();
    const hasNoProviders = !isLoadingProviders && providers.length === 0;

    const enabledMCPToolIds = useMemo(() => {
        const enabledNames = new Set(mcpServers.filter(s => s.enabled).map(s => s.name));
        return allMcpTools.filter(t => enabledNames.has(t.serverName)).map(t => t.id);
    }, [allMcpTools, mcpServers]);

    const getDefaultToolSelection = useCallback((): ExtendedToolSelectionMode => {
        const defaultSetting = settings?.chat?.defaultToolSelection ?? 'auto';
        switch (defaultSetting) {
            case 'all':
                return [...ALL_TOOL_KEYS, ...enabledMCPToolIds];
            case 'none':
                return [];
            case 'auto':
            default:
                return AUTO_TOOL_SELECTION;
        }
    }, [settings?.chat?.defaultToolSelection, enabledMCPToolIds]);

    const getDefaultSkillSelection = useCallback((): SkillSelectionMode => {
        const defaultSetting = settings?.chat?.defaultSkillSelection ?? 'auto';
        switch (defaultSetting) {
            case 'all':
                return [];
            case 'none':
                return [];
            case 'auto':
            default:
                return AUTO_SKILL_SELECTION;
        }
    }, [settings?.chat?.defaultSkillSelection]);

    const [input, setInput] = useState('');
    const [attachedFiles, setAttachedFiles] = useState<AttachmentDraft[]>([]);
    const [isSubmitting, setIsSubmitting] = useState(false);
    const textAreaRef = useRef<PromptInputTextareaRef>(null);

    const [selectedModel, setSelectedModel] = useState<string>('');
    const [selectedTools, setSelectedTools] = useState<ExtendedToolSelectionMode>(AUTO_TOOL_SELECTION);
    const [toolsCompactView, setToolsCompactView] = useState(false);
    const [selectedMCPServers, setSelectedMCPServers] = useState<string[]>([]);
    const [reasoningEffort, setReasoningEffort] = useState<ReasoningEffort>('medium');
    const [selectedSkillIds, setSelectedSkillIds] = useState<SkillSelectionMode>(AUTO_SKILL_SELECTION);
    const [workspaceId, setWorkspaceId] = useState<string | null>(null);
    const [enableArtifacts, setEnableArtifacts] = useState(false);
    const [isIncognito, setIsIncognito] = useState(false);

    useEffect(() => {
        if (selectedModel) return;
        const def = settings?.chat?.defaultModel;
        if (def) {
            setSelectedModel(def);
        } else if (models && models.length > 0) {
            setSelectedModel(`${models[0].providerId}:${models[0].id}`);
        }
    }, [settings?.chat?.defaultModel, models, selectedModel]);

    useEffect(() => {
        setSelectedTools(getDefaultToolSelection());
    }, [getDefaultToolSelection]);

    useEffect(() => {
        setSelectedSkillIds(getDefaultSkillSelection());
    }, [getDefaultSkillSelection]);

    useEffect(() => {
        const def = settings?.general?.defaultWorkspaceId;
        if (def !== undefined) setWorkspaceId(def ?? null);
    }, [settings?.general?.defaultWorkspaceId]);

    const handleFileSelect = useCallback((file: File, dataUrl?: string, mediaType?: string, filePath?: string) => {
        setAttachedFiles(prev => [...prev, { file, dataUrl, mediaType, filePath }]);
    }, []);

    const handleImagePaste = useCallback((file: File, dataUrl: string) => {
        setAttachedFiles(prev => [...prev, { file, dataUrl, mediaType: file.type || 'image/png' }]);
    }, []);

    const handleRemoveAttachment = useCallback((index: number) => {
        setAttachedFiles(prev => prev.filter((_, i) => i !== index));
    }, []);

    const submit = useCallback(
        async (text: string, options?: { attachments?: AttachmentDraft[] }) => {
            const trimmed = text.trim();
            const attachments = options?.attachments ?? attachedFiles;
            if ((!trimmed && attachments.length === 0) || isSubmitting) return;
            setIsSubmitting(true);
            try {
                const newThread = await chatThreadManager.createThread(undefined, selectedModel || undefined, enableArtifacts);

                const updatePayload: Parameters<typeof chatThreadManager.updateThread>[1] = {
                    workspaceId: workspaceId ?? null,
                    isIncognito,
                    skillIds: selectedSkillIds,
                    tools: selectedTools,
                    toolsCompactView,
                };
                const updated = await chatThreadManager.updateThread(newThread.id, updatePayload);
                const finalThread = updated ?? newThread;

                window.__pendingThreadState = {
                    threadId: finalThread.id,
                    selectedMCPServers,
                    selectedTools,
                };
                window.__pendingNewChatSubmit = {
                    threadId: finalThread.id,
                    content: trimmed,
                    attachments: attachments.length > 0 ? attachments : undefined,
                    reasoningEffort,
                };

                await mutate(
                    'threads',
                    (currentThreads: ChatThread[] | undefined) => {
                        if (!currentThreads) return [finalThread];
                        if (currentThreads.some(t => t.id === finalThread.id)) {
                            return [finalThread, ...currentThreads.filter(t => t.id !== finalThread.id)];
                        }
                        return [finalThread, ...currentThreads];
                    },
                    { revalidate: false }
                );

                const doNavigate = () => {
                    navigate(`/chat/${finalThread.id}`);
                    setTimeout(() => {
                        chatThreadManager.focusThread(finalThread.id);
                    }, 100);
                };
                const doc = document as Document & {
                    startViewTransition?: (cb: () => void | Promise<void>) => { finished: Promise<void> };
                };
                if (typeof doc.startViewTransition === 'function') {
                    doc.startViewTransition(doNavigate);
                } else {
                    doNavigate();
                }
            } catch (error) {
                console.error('Failed to create thread:', error);
                delete window.__pendingNewChatSubmit;
                delete window.__pendingThreadState;
                setIsSubmitting(false);
            }
        },
        [
            attachedFiles,
            enableArtifacts,
            isIncognito,
            isSubmitting,
            mutate,
            navigate,
            reasoningEffort,
            selectedMCPServers,
            selectedModel,
            selectedSkillIds,
            selectedTools,
            toolsCompactView,
            workspaceId,
        ]
    );

    const handleComposerSubmit = useCallback(() => {
        submit(input);
    }, [input, submit]);

    const handlePillClick = (text: string) => {
        submit(text, { attachments: [] });
    };

    // Auto-focus the textarea on mount. Two gotchas:
    //   1. PromptInputTextarea's ref attaches via useImperativeHandle, which
    //      can land one render tick after our effect runs.
    //   2. The textarea is `disabled={!selectedModel}` inside ChatComposer,
    //      and selectedModel is initialized async from settings — focus()
    //      silently no-ops on a disabled element. So we also poll until the
    //      element is enabled.
    // We poll on rAF for up to 2s, focus once when we get a chance, then stop.
    const hasFocusedRef = useRef(false);
    useEffect(() => {
        const focus = () => {
            hasFocusedRef.current = false;
            const start = performance.now();
            const attempt = () => {
                if (hasFocusedRef.current) return;
                const node = textAreaRef.current;
                if (node && !node.disabled) {
                    node.focus();
                    if (document.activeElement === node) {
                        hasFocusedRef.current = true;
                        return;
                    }
                }
                if (performance.now() - start < 2000) {
                    requestAnimationFrame(attempt);
                }
            };
            requestAnimationFrame(attempt);
        };
        focus();
        window.addEventListener('app:focusNewChatHero', focus);
        return () => window.removeEventListener('app:focusNewChatHero', focus);
    }, []);

    // When selectedModel becomes available for the first time, the textarea
    // unfreezes — kick the focus loop again in case the initial mount missed.
    useEffect(() => {
        if (!selectedModel || hasFocusedRef.current) return;
        const node = textAreaRef.current;
        if (node && !node.disabled && document.activeElement !== node) {
            node.focus();
            if (document.activeElement === node) hasFocusedRef.current = true;
        }
    }, [selectedModel]);

    const heroDelays = useMemo(
        () => ({
            instant: '0ms',
            pillsBase: 220,
            pillsStep: 70,
        }),
        []
    );

    const showSuggestionsRow = suggestions.length > 0 || isLoadingSuggestions;

    return (
        <div className="flex h-full items-center justify-center overflow-y-auto">
            <div className="mx-auto flex w-full max-w-2xl flex-col items-center px-8 py-12">
                <img
                    src={almaLogo}
                    alt="Alma"
                    draggable={false}
                    className="hero-fade mb-6 size-24 select-none"
                    style={{ ['--hero-delay' as string]: heroDelays.instant }}
                />
                <h1
                    className="hero-fade mb-3 text-center text-4xl font-semibold tracking-tight text-foreground"
                    style={{ ['--hero-delay' as string]: heroDelays.instant, fontFamily: '"Slabo 27px", serif' }}
                >
                    {t('main.heroTitle')}
                </h1>
                <p className="hero-fade mb-8 max-w-md text-center text-sm text-muted-foreground" style={{ ['--hero-delay' as string]: heroDelays.instant }}>
                    {t('main.heroSubtitle')}
                </p>

                <div className="hero-fade w-full" style={{ ['--hero-delay' as string]: heroDelays.instant }}>
                    <ChatComposer
                        input={input}
                        onInputChange={setInput}
                        attachments={attachedFiles}
                        onFileSelect={handleFileSelect}
                        onImagePaste={handleImagePaste}
                        onRemoveAttachment={handleRemoveAttachment}
                        selectedModel={selectedModel}
                        onModelChange={setSelectedModel}
                        selectedTools={selectedTools}
                        onToolsChange={setSelectedTools}
                        selectedMCPServers={selectedMCPServers}
                        onMCPServersChange={setSelectedMCPServers}
                        toolsCompactView={toolsCompactView}
                        onToolsCompactViewChange={setToolsCompactView}
                        selectedSkillIds={selectedSkillIds}
                        onSkillsChange={setSelectedSkillIds}
                        reasoningEffort={reasoningEffort}
                        onReasoningEffortChange={setReasoningEffort}
                        workspaceId={workspaceId}
                        onWorkspaceChange={setWorkspaceId}
                        enableArtifacts={enableArtifacts}
                        onArtifactsChange={setEnableArtifacts}
                        isIncognito={isIncognito}
                        onIncognitoChange={setIsIncognito}
                        models={models}
                        threadHasMessages={false}
                        onSubmit={handleComposerSubmit}
                        isSubmitting={isSubmitting}
                        textareaPlaceholder={t('main.inputPlaceholder')}
                        textareaAutoFocus
                        textareaRef={textAreaRef}
                        className="rounded-2xl bg-muted/40"
                    />
                </div>

                {showSuggestionsRow && (
                    <div className="mt-6 w-full">
                        {isLoadingSuggestions && suggestions.length === 0 ? (
                            <div className="flex flex-wrap justify-center gap-1.5">
                                {[0, 1, 2, 3].map(i => (
                                    <div
                                        key={i}
                                        className="hero-pop h-7 w-28 rounded-full bg-muted/50"
                                        style={{
                                            ['--hero-delay' as string]: `${heroDelays.pillsBase + i * heroDelays.pillsStep}ms`,
                                        }}
                                    />
                                ))}
                            </div>
                        ) : (
                            <div className="flex flex-wrap items-center justify-center gap-1.5">
                                {suggestions.map((s, i) => (
                                    <button
                                        key={`${i}-${s}`}
                                        type="button"
                                        onClick={() => handlePillClick(s)}
                                        disabled={isSubmitting}
                                        className="hero-pop inline-flex max-w-full items-center justify-center truncate whitespace-nowrap rounded-full border border-border/40 bg-muted/40 px-3 py-1 text-xs font-medium text-foreground/80 transition-all duration-200 ease-out hover:-translate-y-px hover:border-border/70 hover:bg-muted hover:text-foreground hover:shadow-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50 active:translate-y-0 active:scale-[0.98] disabled:pointer-events-none disabled:opacity-50"
                                        style={{ ['--hero-delay' as string]: `${heroDelays.pillsBase + i * heroDelays.pillsStep}ms` }}
                                        title={s}
                                    >
                                        {s}
                                    </button>
                                ))}
                            </div>
                        )}
                    </div>
                )}

                {hasNoProviders && (
                    <div className="mt-8 flex flex-col items-center gap-3">
                        <p className="text-xs text-muted-foreground">{t('main.configureProvider')}</p>
                        <Button
                            variant="outline"
                            size="sm"
                            onClick={() => {
                                if (window.settingsWindow) {
                                    window.settingsWindow.open('providers').catch(console.error);
                                }
                            }}
                        >
                            {t('providers.configure') || 'Configure Providers'}
                        </Button>
                    </div>
                )}
            </div>
        </div>
    );
}
