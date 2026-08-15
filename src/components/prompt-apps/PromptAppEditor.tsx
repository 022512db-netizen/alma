import { useState, useCallback, useEffect, useMemo, useRef } from 'react';
import i18n from '@/lib/i18n';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter } from '@/components/ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { TwemojiIcon } from '@/components/TwemojiIcon';
import { useI18n, useModels, useAnalytics, AnalyticsEvents } from '@/hooks';
import { usePromptApps } from '@/hooks/usePromptApps';
import { Plus, Trash2, ChevronDown, ChevronUp } from 'lucide-react';
import type { PromptApp, PlaceholderConfig, PlaceholderType, CreatePromptAppInput, UpdatePromptAppInput } from '@/types/prompt-app';
import { v4 as uuidv4 } from 'uuid';
import { ToolSelectorAction } from '@/components/ToolSelectorAction';
import { ReasoningEffortAction, type ReasoningEffort } from '@/components/ReasoningEffortAction';
import type { ExtendedToolSelectionMode } from '@/constants/tools';
import { AUTO_TOOL_SELECTION } from '@/constants/tools';
import { SafePromptInputModelCombobox } from '@/components/ai-elements/prompt-input';
import EmojiPicker, { EmojiStyle } from 'emoji-picker-react';

interface PromptAppEditorProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    promptApp?: PromptApp | null;
}

const PLACEHOLDER_TYPES: { value: PlaceholderType; label: string }[] = [
    { value: 'text', label: 'Text' },
    { value: 'textarea', label: 'Textarea' },
    { value: 'select', label: 'Select' },
    { value: 'number', label: 'Number' },
    { value: 'checkbox', label: 'Checkbox' },
    { value: 'date', label: 'Date' },
    { value: 'image', label: 'Image' },
    { value: 'file', label: 'File' },
];

/**
 * Safely extract model display name as a string.
 * Some providers return model.name as an object with {id, name} instead of a string.
 * This prevents "Objects are not valid as a React child" errors.
 */
function safeModelName(name: unknown, fallback: string): string {
    if (typeof name === 'string') {
        return name;
    }
    // Handle case where name is an object with id/name
    if (name && typeof name === 'object') {
        const obj = name as Record<string, unknown>;
        if (typeof obj.name === 'string') return obj.name;
        if (typeof obj.id === 'string') return obj.id;
    }
    return fallback;
}

// Parse placeholder names from template text
// Supports both {{name}} and ｛｛name｝｝ syntax
function parseTemplatePlaceholders(template: string): string[] {
    const regex = /(?:\{\{|｛｛)\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*(?:\}\}|｝｝)/g;
    const names = new Set<string>();
    let match;
    while ((match = regex.exec(template)) !== null) {
        names.add(match[1]);
    }
    return Array.from(names);
}

function createDefaultPlaceholder(name: string = ''): PlaceholderConfig {
    return {
        id: uuidv4(),
        name,
        type: 'text',
        label: name, // Use name as default label
        required: false,
    };
}

export function PromptAppEditor({ open, onOpenChange, promptApp }: PromptAppEditorProps) {
    const { t } = useI18n();
    const { models } = useModels();
    const { createPromptApp, updatePromptApp } = usePromptApps();
    const { track } = useAnalytics();
    const isEditing = !!promptApp;

    const [name, setName] = useState('');
    const [description, setDescription] = useState('');
    const [icon, setIcon] = useState('📝');
    const [promptTemplate, setPromptTemplate] = useState('');
    const [placeholders, setPlaceholders] = useState<PlaceholderConfig[]>([]);
    const [enabled, setEnabled] = useState(true);
    const [expectsImageResult, setExpectsImageResult] = useState(false);
    const [isIncognito, setIsIncognito] = useState(false);
    const [isSaving, setIsSaving] = useState(false);
    const [expandedPlaceholder, setExpandedPlaceholder] = useState<string | null>(null);
    const [emojiPickerOpen, setEmojiPickerOpen] = useState(false);

    // Shortcut configuration
    const [shortcut, setShortcut] = useState('');
    const [isRecordingShortcut, setIsRecordingShortcut] = useState(false);

    // Font size configuration
    const [fontSize, setFontSize] = useState<number | null>(null);

    // Model configuration
    const [selectedModel, setSelectedModel] = useState<string | null>(null);
    const [selectedTools, setSelectedTools] = useState<ExtendedToolSelectionMode>(AUTO_TOOL_SELECTION);
    const [selectedMCPServers, setSelectedMCPServers] = useState<string[]>([]);
    const [reasoningEffort, setReasoningEffort] = useState<ReasoningEffort>('medium');

    // Check if selected model supports tools (native function calling or via XML middleware)
    const selectedModelSupportsTools = useMemo(() => {
        if (!selectedModel || !models) return false;
        const model = models.find(m => `${m.providerId}:${m.id}` === selectedModel);
        return model?.capabilities?.functionCalling === true || model?.capabilities?.functionCallingViaXml === true;
    }, [selectedModel, models]);

    const selectedModelSupportsReasoning = useMemo(() => {
        if (!selectedModel || !models) return false;
        const model = models.find(m => `${m.providerId}:${m.id}` === selectedModel);
        return model?.capabilities?.reasoning === true;
    }, [selectedModel, models]);

    // Reset form when dialog opens or promptApp changes
    useEffect(() => {
        if (open) {
            if (promptApp) {
                setName(promptApp.name);
                setDescription(promptApp.description || '');
                setIcon(promptApp.icon || '📝');
                setPromptTemplate(promptApp.promptTemplate);
                setPlaceholders(promptApp.placeholders || []);
                setEnabled(promptApp.enabled);
                setExpectsImageResult(promptApp.expectsImageResult || false);
                setIsIncognito(promptApp.isIncognito || false);
                setSelectedModel(promptApp.model || null);
                setSelectedTools(promptApp.tools || AUTO_TOOL_SELECTION);
                setReasoningEffort(promptApp.reasoningEffort || 'medium');
                setShortcut(promptApp.shortcut || '');
                setFontSize(promptApp.fontSize ?? null);
            } else {
                setName('');
                setDescription('');
                setIcon('📝');
                setPromptTemplate('');
                setPlaceholders([]);
                setEnabled(true);
                setExpectsImageResult(false);
                setIsIncognito(false);
                setSelectedModel(null);
                setSelectedTools(AUTO_TOOL_SELECTION);
                setReasoningEffort('medium');
                setShortcut('');
                setFontSize(null);
            }
            setExpandedPlaceholder(null);
            setIsRecordingShortcut(false);
        }
    }, [open, promptApp]);

    // Auto-sync placeholders from template (debounced to avoid creating temporary placeholders while typing)
    const debounceTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    useEffect(() => {
        // Clear any pending timer
        if (debounceTimerRef.current) {
            clearTimeout(debounceTimerRef.current);
        }

        // Debounce placeholder creation by 500ms
        debounceTimerRef.current = setTimeout(() => {
            const templateNames = parseTemplatePlaceholders(promptTemplate);

            setPlaceholders(prev => {
                const existingNames = new Set(prev.map(p => p.name).filter(Boolean));

                // Find names in template that don't have a placeholder config
                const newNames = templateNames.filter(name => !existingNames.has(name));

                if (newNames.length > 0) {
                    // Add new placeholders for names found in template
                    const newPlaceholders = newNames.map(name => createDefaultPlaceholder(name));
                    return [...prev, ...newPlaceholders];
                }

                return prev;
            });
        }, 500);

        return () => {
            if (debounceTimerRef.current) {
                clearTimeout(debounceTimerRef.current);
            }
        };
    }, [promptTemplate]);

    const handleAddPlaceholder = useCallback(() => {
        const newPlaceholder = createDefaultPlaceholder();
        setPlaceholders(prev => [...prev, newPlaceholder]);
        setExpandedPlaceholder(newPlaceholder.id);
    }, []);

    const handleRemovePlaceholder = useCallback(
        (id: string) => {
            setPlaceholders(prev => prev.filter(p => p.id !== id));
            if (expandedPlaceholder === id) {
                setExpandedPlaceholder(null);
            }
        },
        [expandedPlaceholder]
    );

    const handleUpdatePlaceholder = useCallback((id: string, updates: Partial<PlaceholderConfig>) => {
        setPlaceholders(prev => prev.map(p => (p.id === id ? { ...p, ...updates } : p)));
    }, []);

    const handleInsertPlaceholder = useCallback((placeholder: PlaceholderConfig) => {
        const syntax = `{{${placeholder.name}}}`;
        setPromptTemplate(prev => prev + syntax);
    }, []);

    // Handle shortcut key recording
    const handleShortcutKeyDown = useCallback(
        (event: React.KeyboardEvent) => {
            if (!isRecordingShortcut) return;

            event.preventDefault();
            event.stopPropagation();

            // Handle Escape key to cancel recording
            if (event.key === 'Escape') {
                setIsRecordingShortcut(false);
                return;
            }

            // Handle Backspace/Delete to clear shortcut
            if (event.key === 'Backspace' || event.key === 'Delete') {
                setShortcut('');
                setIsRecordingShortcut(false);
                return;
            }

            const modifiers = [];
            if (event.metaKey) modifiers.push('Cmd');
            if (event.ctrlKey) modifiers.push('Ctrl');
            if (event.altKey) modifiers.push('Alt');
            if (event.shiftKey) modifiers.push('Shift');

            // Normalize key names
            let key = event.key;
            if (key === ' ') key = 'Space';
            else if (key.length === 1) key = key.toUpperCase();

            // Don't record modifier keys alone
            if (['Meta', 'Control', 'Alt', 'Shift'].includes(key)) return;

            // Require at least one modifier for global shortcuts
            if (modifiers.length === 0) return;

            const keybinding = `${modifiers.join('+')}+${key}`;
            setShortcut(keybinding);
            setIsRecordingShortcut(false);
        },
        [isRecordingShortcut]
    );

    const handleClearShortcut = useCallback(() => {
        setShortcut('');
    }, []);

    const handleSave = useCallback(async () => {
        if (!name.trim() || !promptTemplate.trim()) {
            return;
        }

        setIsSaving(true);
        try {
            let savedAppId: string;
            const savedName = name.trim();

            if (isEditing && promptApp) {
                const updateData: UpdatePromptAppInput = {
                    name: savedName,
                    description: description.trim() || null,
                    icon: icon || null,
                    promptTemplate: promptTemplate.trim(),
                    placeholders,
                    enabled,
                    expectsImageResult,
                    isIncognito,
                    model: selectedModel || null,
                    tools: selectedModel && selectedModelSupportsTools ? selectedTools : null,
                    reasoningEffort: selectedModel && selectedModelSupportsReasoning ? reasoningEffort : null,
                    shortcut: shortcut || null,
                    fontSize: fontSize ?? null,
                };
                await updatePromptApp(promptApp.id, updateData);
                savedAppId = promptApp.id;
            } else {
                const createData: CreatePromptAppInput = {
                    name: savedName,
                    description: description.trim() || undefined,
                    icon: icon || undefined,
                    promptTemplate: promptTemplate.trim(),
                    placeholders,
                    enabled,
                    expectsImageResult,
                    isIncognito,
                    model: selectedModel || undefined,
                    tools: selectedModel && selectedModelSupportsTools ? selectedTools : undefined,
                    reasoningEffort: selectedModel && selectedModelSupportsReasoning ? reasoningEffort : undefined,
                    shortcut: shortcut || undefined,
                    fontSize: fontSize ?? undefined,
                };
                const created = await createPromptApp(createData);
                savedAppId = created.id;

                // Track prompt app created
                track(AnalyticsEvents.PROMPT_APP_CREATED, {
                    promptAppId: created.id,
                    promptAppName: created.name,
                });
            }

            // Register or unregister the global shortcut
            if (window.promptAppRunner) {
                if (shortcut) {
                    await window.promptAppRunner.registerShortcut(savedAppId, { name: savedName, shortcut });
                } else {
                    await window.promptAppRunner.unregisterShortcut(savedAppId);
                }
            }

            onOpenChange(false);
        } catch (error) {
            console.error('Failed to save prompt app:', error);
        } finally {
            setIsSaving(false);
        }
    }, [
        name,
        description,
        icon,
        promptTemplate,
        placeholders,
        enabled,
        expectsImageResult,
        isIncognito,
        selectedModel,
        selectedTools,
        reasoningEffort,
        shortcut,
        fontSize,
        selectedModelSupportsTools,
        selectedModelSupportsReasoning,
        isEditing,
        promptApp,
        createPromptApp,
        updatePromptApp,
        onOpenChange,
        track,
    ]);

    const isValid = useMemo(() => {
        return name.trim().length > 0 && promptTemplate.trim().length > 0 && !!selectedModel;
    }, [name, promptTemplate, selectedModel]);

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="max-w-3xl max-h-[90vh] overflow-hidden flex flex-col">
                <DialogHeader>
                    <DialogTitle>{isEditing ? t('promptApps.edit') || 'Edit Prompt App' : t('promptApps.create') || 'Create Prompt App'}</DialogTitle>
                </DialogHeader>

                <div className="flex-1 overflow-y-auto space-y-6 px-6 py-4">
                    {/* Basic Info */}
                    <div className="space-y-4">
                        <div className="flex items-end gap-4">
                            {/* Icon Selector */}
                            <div className="flex flex-col gap-2">
                                <Label>{t('promptApps.editor.icon') || 'Icon'}</Label>
                                <Popover open={emojiPickerOpen} onOpenChange={setEmojiPickerOpen}>
                                    <PopoverTrigger asChild>
                                        <Button variant="outline" className="w-14 h-9">
                                            <TwemojiIcon emoji={icon} className="text-2xl" />
                                        </Button>
                                    </PopoverTrigger>
                                    <PopoverContent className="w-auto p-0 border-none shadow-lg" align="start" sideOffset={5}>
                                        <EmojiPicker
                                            emojiStyle={EmojiStyle.NATIVE}
                                            onEmojiClick={emoji => {
                                                setIcon(emoji.emoji);
                                                setEmojiPickerOpen(false);
                                            }}
                                            width={350}
                                            height={400}
                                            lazyLoadEmojis={true}
                                            searchPlaceHolder="Search emoji..."
                                            skinTonesDisabled
                                        />
                                    </PopoverContent>
                                </Popover>
                            </div>

                            {/* Name */}
                            <div className="flex-1 space-y-2">
                                <Label>{t('promptApps.editor.name') || 'Name'} *</Label>
                                <Input
                                    value={name}
                                    onChange={e => setName(e.target.value)}
                                    placeholder={t('promptApps.editor.namePlaceholder') || 'My Prompt App'}
                                />
                            </div>
                        </div>

                        {/* Description */}
                        <div className="space-y-2">
                            <Label>{t('promptApps.editor.description') || 'Description'}</Label>
                            <Input
                                value={description}
                                onChange={e => setDescription(e.target.value)}
                                placeholder={t('promptApps.editor.descriptionPlaceholder') || 'A brief description of what this app does'}
                            />
                        </div>

                        {/* Enabled Switch */}
                        <div className="flex items-center gap-2">
                            <Switch checked={enabled} onCheckedChange={setEnabled} />
                            <Label>{t('promptApps.editor.enabled') || 'Enabled'}</Label>
                        </div>

                        {/* Expects Image Result */}
                        <div className="flex items-center gap-2">
                            <Switch checked={expectsImageResult} onCheckedChange={setExpectsImageResult} />
                            <div className="flex flex-col">
                                <Label>{t('promptApps.editor.expectsImageResult') || 'Expects Image Result'}</Label>
                                <span className="text-xs text-muted-foreground">
                                    {t('promptApps.editor.expectsImageResultHint') || 'Auto-retry up to 10 times if result contains no image'}
                                </span>
                            </div>
                        </div>

                        {/* Incognito Mode */}
                        <div className="flex items-center gap-2">
                            <Switch checked={isIncognito} onCheckedChange={setIsIncognito} />
                            <div className="flex flex-col">
                                <Label>{t('promptApps.editor.incognito') || 'Incognito Mode'}</Label>
                                <span className="text-xs text-muted-foreground">
                                    {t('promptApps.editor.incognitoHint') || 'Disable memory features for threads created by this app'}
                                </span>
                            </div>
                        </div>

                        {/* Global Shortcut */}
                        <div className="space-y-2">
                            <Label>{t('promptApps.editor.shortcut') || 'Global Shortcut'}</Label>
                            <div className="flex items-center gap-2">
                                <Input
                                    value={isRecordingShortcut ? t('settings.keybindings.pressKeys') || 'Press keys...' : shortcut}
                                    readOnly
                                    onClick={() => setIsRecordingShortcut(true)}
                                    onKeyDown={handleShortcutKeyDown}
                                    onBlur={() => setIsRecordingShortcut(false)}
                                    className={`w-40 text-center cursor-pointer ${isRecordingShortcut ? 'border-blue-500 bg-blue-50 dark:bg-blue-900/20' : ''}`}
                                    placeholder={t('promptApps.editor.shortcutPlaceholder') || 'Click to set'}
                                />
                                {shortcut && (
                                    <Button variant="ghost" size="sm" onClick={handleClearShortcut} className="text-muted-foreground hover:text-foreground">
                                        <Trash2 size={14} />
                                    </Button>
                                )}
                            </div>
                            <p className="text-xs text-muted-foreground">
                                {t('promptApps.editor.shortcutHint') || 'Set a global keyboard shortcut to quickly launch this app. Press Backspace to clear.'}
                            </p>
                        </div>

                        {/* Font Size */}
                        <div className="space-y-2">
                            <Label>{t('promptApps.editor.fontSize') || 'Font Size'}</Label>
                            <Select value={fontSize?.toString() ?? 'default'} onValueChange={v => setFontSize(v === 'default' ? null : parseInt(v, 10))}>
                                <SelectTrigger className="w-32">
                                    <SelectValue placeholder={t('promptApps.editor.fontSizeDefault') || 'Default'} />
                                </SelectTrigger>
                                <SelectContent>
                                    <SelectItem value="default">{t('promptApps.editor.fontSizeDefault') || 'Default'}</SelectItem>
                                    <SelectItem value="12">12px</SelectItem>
                                    <SelectItem value="13">13px</SelectItem>
                                    <SelectItem value="14">14px</SelectItem>
                                    <SelectItem value="15">15px</SelectItem>
                                    <SelectItem value="16">16px</SelectItem>
                                    <SelectItem value="18">18px</SelectItem>
                                    <SelectItem value="20">20px</SelectItem>
                                </SelectContent>
                            </Select>
                            <p className="text-xs text-muted-foreground">
                                {t('promptApps.editor.fontSizeHint') || 'Set a custom font size for this prompt app window.'}
                            </p>
                        </div>
                    </div>

                    {/* Model Selector */}
                    <div className="space-y-2">
                        <Label>{t('promptApps.editor.model') || 'Model'} *</Label>
                        <div className="flex items-center gap-3">
                            <SafePromptInputModelCombobox
                                value={selectedModel || ''}
                                onValueChange={v => setSelectedModel(v || null)}
                                models={
                                    models?.map(model => {
                                        const safeName = safeModelName(model.name, model.id);
                                        const safeId = safeModelName(model.id, '');
                                        const safeProviderName = safeModelName(model.providerName, model.providerId);
                                        return {
                                            value: `${model.providerId}:${safeId}`,
                                            label: safeName && safeName !== safeId ? safeName : safeId,
                                            modelId: safeId,
                                            providerName: safeProviderName,
                                            providerType: model.providerType,
                                            capabilities: model.capabilities,
                                        };
                                    }) ?? []
                                }
                                placeholder={t('promptApps.editor.selectModel') || 'Select a model'}
                                showLabel
                            />
                            {selectedModel && selectedModelSupportsTools && (
                                <ToolSelectorAction
                                    selectedTools={selectedTools}
                                    onChange={setSelectedTools}
                                    selectedMCPServers={selectedMCPServers}
                                    onMCPServersChange={setSelectedMCPServers}
                                />
                            )}
                            {selectedModel && selectedModelSupportsReasoning && <ReasoningEffortAction value={reasoningEffort} onChange={setReasoningEffort} />}
                        </div>
                    </div>

                    {/* Placeholders */}
                    <div className="space-y-3">
                        <div className="flex items-center justify-between">
                            <Label>{t('promptApps.editor.placeholders') || 'Placeholders'}</Label>
                            <Button variant="outline" size="sm" onClick={handleAddPlaceholder} className="gap-1">
                                <Plus size={14} />
                                {t('promptApps.editor.addPlaceholder') || 'Add'}
                            </Button>
                        </div>

                        {placeholders.length === 0 ? (
                            <div className="text-sm text-muted-foreground text-center py-4 border border-dashed rounded-md">
                                {t('promptApps.editor.noPlaceholders') || 'No placeholders configured. Add one to make your prompt dynamic.'}
                            </div>
                        ) : (
                            <div className="space-y-2">
                                {placeholders.map(placeholder => (
                                    <PlaceholderEditor
                                        key={placeholder.id}
                                        placeholder={placeholder}
                                        expanded={expandedPlaceholder === placeholder.id}
                                        onToggleExpand={() => setExpandedPlaceholder(expandedPlaceholder === placeholder.id ? null : placeholder.id)}
                                        onUpdate={updates => handleUpdatePlaceholder(placeholder.id, updates)}
                                        onRemove={() => handleRemovePlaceholder(placeholder.id)}
                                        onInsert={() => handleInsertPlaceholder(placeholder)}
                                        t={t}
                                    />
                                ))}
                            </div>
                        )}
                    </div>

                    {/* Prompt Template */}
                    <div className="space-y-2">
                        <Label>{t('promptApps.editor.template') || 'Prompt Template'} *</Label>
                        <Textarea
                            value={promptTemplate}
                            onChange={e => setPromptTemplate(e.target.value)}
                            placeholder={
                                t('promptApps.editor.templatePlaceholder') || 'Enter your prompt template here. Use {{placeholder_name}} for dynamic values.'
                            }
                            className="min-h-[150px] font-mono text-sm"
                        />
                        <p className="text-xs text-muted-foreground">
                            {t('promptApps.editor.templateHint') || 'Use {{placeholder_name}} syntax to add dynamic placeholders that users can fill in.'}
                        </p>
                    </div>
                </div>

                <DialogFooter className="flex-shrink-0 pt-4">
                    <Button variant="outline" onClick={() => onOpenChange(false)}>
                        {t('common.cancel') || 'Cancel'}
                    </Button>
                    <Button onClick={handleSave} disabled={!isValid || isSaving}>
                        {isSaving ? t('common.loading') || 'Saving...' : isEditing ? t('common.update') || 'Update' : t('common.create') || 'Create'}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}

interface PlaceholderEditorProps {
    placeholder: PlaceholderConfig;
    expanded: boolean;
    onToggleExpand: () => void;
    onUpdate: (updates: Partial<PlaceholderConfig>) => void;
    onRemove: () => void;
    onInsert: () => void;
    t: (key: string) => string;
}

function PlaceholderEditor({ placeholder, expanded, onToggleExpand, onUpdate, onRemove, onInsert, t }: PlaceholderEditorProps) {
    return (
        <div className="border rounded-md overflow-hidden">
            <div className="flex items-center gap-2 p-2 bg-muted/50 cursor-pointer hover:bg-muted/70 transition-colors" onClick={onToggleExpand}>
                <div className="flex-1 flex items-center gap-2 min-w-0">
                    <span className="font-mono text-sm truncate">{placeholder.name || '(unnamed)'}</span>
                    <span className="text-xs text-muted-foreground px-1.5 py-0.5 bg-muted rounded">{placeholder.type}</span>
                    {placeholder.required && <span className="text-xs text-destructive">*</span>}
                </div>
                <Button
                    variant="ghost"
                    size="sm"
                    onClick={e => {
                        e.stopPropagation();
                        onInsert();
                    }}
                    className="h-7 px-2 text-xs"
                    disabled={!placeholder.name}
                >
                    Insert
                </Button>
                <Button
                    variant="ghost"
                    size="sm"
                    onClick={e => {
                        e.stopPropagation();
                        onRemove();
                    }}
                    className="h-7 w-7 p-0 text-destructive hover:text-destructive"
                >
                    <Trash2 size={14} />
                </Button>
                {expanded ? <ChevronUp size={16} /> : <ChevronDown size={16} />}
            </div>

            {expanded && (
                <div className="p-3 space-y-3 border-t">
                    <div className="grid grid-cols-2 gap-3">
                        {/* Name */}
                        <div className="space-y-1">
                            <Label className="text-xs">{t('promptApps.placeholder.name') || 'Variable Name'}</Label>
                            <Input
                                value={placeholder.name}
                                onChange={e => onUpdate({ name: e.target.value.replace(/\s/g, '_') })}
                                placeholder="variable_name"
                                className="h-8 font-mono text-sm"
                            />
                        </div>

                        {/* Type */}
                        <div className="space-y-1">
                            <Label className="text-xs">{t('promptApps.placeholder.type') || 'Type'}</Label>
                            <Select value={placeholder.type} onValueChange={(value: PlaceholderType) => onUpdate({ type: value })}>
                                <SelectTrigger className="h-8">
                                    <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                    {PLACEHOLDER_TYPES.map(type => (
                                        <SelectItem key={type.value} value={type.value}>
                                            {t(`promptApps.placeholder.${type.value}`) || type.label}
                                        </SelectItem>
                                    ))}
                                </SelectContent>
                            </Select>
                        </div>
                    </div>

                    <div className="grid grid-cols-2 gap-3">
                        {/* Label */}
                        <div className="space-y-1">
                            <Label className="text-xs">{t('promptApps.placeholder.label') || 'Display Label'}</Label>
                            <Input
                                value={placeholder.label}
                                onChange={e => onUpdate({ label: e.target.value })}
                                placeholder={i18n.t('promptApps.enterTopic')}
                                className="h-8"
                            />
                        </div>

                        {/* Placeholder text */}
                        <div className="space-y-1">
                            <Label className="text-xs">{t('promptApps.placeholder.placeholderText') || 'Placeholder Text'}</Label>
                            <Input
                                value={placeholder.placeholder || ''}
                                onChange={e => onUpdate({ placeholder: e.target.value })}
                                placeholder={i18n.t('promptApps.typeHere')}
                                className="h-8"
                            />
                        </div>
                    </div>

                    {/* Required toggle */}
                    <div className="flex items-center gap-2">
                        <Switch checked={placeholder.required} onCheckedChange={required => onUpdate({ required })} />
                        <Label className="text-xs">{t('promptApps.placeholder.required') || 'Required'}</Label>
                    </div>

                    {/* Type-specific options */}
                    {placeholder.type === 'select' && (
                        <div className="space-y-1">
                            <Label className="text-xs">{t('promptApps.placeholder.options') || 'Options (one per line)'}</Label>
                            <Textarea
                                value={(placeholder.options || []).join('\n')}
                                onChange={e => onUpdate({ options: e.target.value.split(/\r?\n/) })}
                                onBlur={e =>
                                    onUpdate({
                                        options: e.target.value
                                            .split(/\r?\n/)
                                            .map(s => s.trim())
                                            .filter(Boolean),
                                    })
                                }
                                onKeyDown={e => e.stopPropagation()}
                                placeholder="Option 1&#10;Option 2&#10;Option 3"
                                className="min-h-[80px] text-sm"
                            />
                        </div>
                    )}

                    {placeholder.type === 'number' && (
                        <div className="grid grid-cols-2 gap-3">
                            <div className="space-y-1">
                                <Label className="text-xs">{t('promptApps.placeholder.min') || 'Min'}</Label>
                                <Input
                                    type="number"
                                    value={placeholder.min ?? ''}
                                    onChange={e => onUpdate({ min: e.target.value ? Number(e.target.value) : undefined })}
                                    className="h-8"
                                />
                            </div>
                            <div className="space-y-1">
                                <Label className="text-xs">{t('promptApps.placeholder.max') || 'Max'}</Label>
                                <Input
                                    type="number"
                                    value={placeholder.max ?? ''}
                                    onChange={e => onUpdate({ max: e.target.value ? Number(e.target.value) : undefined })}
                                    className="h-8"
                                />
                            </div>
                        </div>
                    )}

                    {(placeholder.type === 'file' || placeholder.type === 'image') && (
                        <div className="grid grid-cols-2 gap-3">
                            <div className="space-y-1">
                                <Label className="text-xs">{t('promptApps.placeholder.accept') || 'Accept (MIME types)'}</Label>
                                <Input
                                    value={placeholder.accept || ''}
                                    onChange={e => onUpdate({ accept: e.target.value })}
                                    placeholder={placeholder.type === 'image' ? 'image/*' : '*/*'}
                                    className="h-8"
                                />
                            </div>
                            {placeholder.type === 'file' && (
                                <div className="flex items-center gap-2 pt-5">
                                    <Switch checked={placeholder.multiple || false} onCheckedChange={multiple => onUpdate({ multiple })} />
                                    <Label className="text-xs">{t('promptApps.placeholder.multiple') || 'Allow Multiple'}</Label>
                                </div>
                            )}
                        </div>
                    )}

                    {/* Default value for certain types */}
                    {(placeholder.type === 'text' || placeholder.type === 'textarea' || placeholder.type === 'number') && (
                        <div className="space-y-1">
                            <Label className="text-xs">{t('promptApps.placeholder.defaultValue') || 'Default Value'}</Label>
                            {placeholder.type === 'textarea' ? (
                                <Textarea
                                    value={String(placeholder.defaultValue || '')}
                                    onChange={e => onUpdate({ defaultValue: e.target.value })}
                                    className="min-h-[60px] text-sm"
                                />
                            ) : (
                                <Input
                                    type={placeholder.type === 'number' ? 'number' : 'text'}
                                    value={String(placeholder.defaultValue || '')}
                                    onChange={e => onUpdate({ defaultValue: placeholder.type === 'number' ? Number(e.target.value) : e.target.value })}
                                    className="h-8"
                                />
                            )}
                        </div>
                    )}

                    {placeholder.type === 'checkbox' && (
                        <div className="flex items-center gap-2">
                            <Switch checked={placeholder.defaultValue === true} onCheckedChange={checked => onUpdate({ defaultValue: checked })} />
                            <Label className="text-xs">{t('promptApps.placeholder.defaultChecked') || 'Default Checked'}</Label>
                        </div>
                    )}
                </div>
            )}
        </div>
    );
}
