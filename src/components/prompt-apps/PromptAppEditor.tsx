import { useState, useCallback, useEffect, useMemo, useRef } from 'react';
import twemoji from 'twemoji';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter } from '@/components/ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useI18n } from '@/hooks';
import { usePromptApps } from '@/hooks/usePromptApps';
import { Plus, Trash2, ChevronDown, ChevronUp } from 'lucide-react';
import type { PromptApp, PlaceholderConfig, PlaceholderType, CreatePromptAppInput, UpdatePromptAppInput } from '@/types/prompt-app';
import { v4 as uuidv4 } from 'uuid';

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

const DEFAULT_ICONS = ['📝', '💬', '🔄', '📧', '✨', '🎨', '📊', '🔍', '💡', '🚀', '📚', '🛠️'];

const TWEMOJI_OPTIONS = {
    className: 'twemoji',
    folder: 'svg' as const,
    ext: '.svg',
};

function TwemojiIcon({ emoji, className }: { emoji: string; className?: string }) {
    const ref = useRef<HTMLSpanElement>(null);

    useEffect(() => {
        if (ref.current) {
            twemoji.parse(ref.current, TWEMOJI_OPTIONS);
        }
    }, [emoji]);

    return (
        <span ref={ref} className={className}>
            {emoji}
        </span>
    );
}

function createDefaultPlaceholder(): PlaceholderConfig {
    return {
        id: uuidv4(),
        name: '',
        type: 'text',
        label: '',
        required: false,
    };
}

export function PromptAppEditor({ open, onOpenChange, promptApp }: PromptAppEditorProps) {
    const { t } = useI18n();
    const { createPromptApp, updatePromptApp } = usePromptApps();
    const isEditing = !!promptApp;

    const [name, setName] = useState('');
    const [description, setDescription] = useState('');
    const [icon, setIcon] = useState('📝');
    const [promptTemplate, setPromptTemplate] = useState('');
    const [placeholders, setPlaceholders] = useState<PlaceholderConfig[]>([]);
    const [enabled, setEnabled] = useState(true);
    const [isSaving, setIsSaving] = useState(false);
    const [expandedPlaceholder, setExpandedPlaceholder] = useState<string | null>(null);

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
            } else {
                setName('');
                setDescription('');
                setIcon('📝');
                setPromptTemplate('');
                setPlaceholders([]);
                setEnabled(true);
            }
            setExpandedPlaceholder(null);
        }
    }, [open, promptApp]);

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

    const handleSave = useCallback(async () => {
        if (!name.trim() || !promptTemplate.trim()) {
            return;
        }

        setIsSaving(true);
        try {
            if (isEditing && promptApp) {
                const updateData: UpdatePromptAppInput = {
                    name: name.trim(),
                    description: description.trim() || null,
                    icon: icon || null,
                    promptTemplate: promptTemplate.trim(),
                    placeholders,
                    enabled,
                };
                await updatePromptApp(promptApp.id, updateData);
            } else {
                const createData: CreatePromptAppInput = {
                    name: name.trim(),
                    description: description.trim() || undefined,
                    icon: icon || undefined,
                    promptTemplate: promptTemplate.trim(),
                    placeholders,
                    enabled,
                };
                await createPromptApp(createData);
            }
            onOpenChange(false);
        } catch (error) {
            console.error('Failed to save prompt app:', error);
        } finally {
            setIsSaving(false);
        }
    }, [name, description, icon, promptTemplate, placeholders, enabled, isEditing, promptApp, createPromptApp, updatePromptApp, onOpenChange]);

    const isValid = useMemo(() => {
        return name.trim().length > 0 && promptTemplate.trim().length > 0;
    }, [name, promptTemplate]);

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="max-w-3xl max-h-[90vh] overflow-hidden flex flex-col">
                <DialogHeader>
                    <DialogTitle>{isEditing ? t('promptApps.edit') || 'Edit Prompt App' : t('promptApps.create') || 'Create Prompt App'}</DialogTitle>
                </DialogHeader>

                <div className="flex-1 overflow-y-auto space-y-6 px-6 py-4">
                    {/* Basic Info */}
                    <div className="space-y-4">
                        <div className="flex gap-4">
                            {/* Icon Selector */}
                            <div className="space-y-2">
                                <Label>{t('promptApps.editor.icon') || 'Icon'}</Label>
                                <Select value={icon} onValueChange={setIcon}>
                                    <SelectTrigger className="w-20 h-10">
                                        <SelectValue>
                                            <TwemojiIcon emoji={icon} className="text-xl" />
                                        </SelectValue>
                                    </SelectTrigger>
                                    <SelectContent>
                                        <div className="grid grid-cols-4 gap-1 p-1">
                                            {DEFAULT_ICONS.map(emoji => (
                                                <SelectItem key={emoji} value={emoji} className="cursor-pointer">
                                                    <TwemojiIcon emoji={emoji} className="text-xl" />
                                                </SelectItem>
                                            ))}
                                        </div>
                                    </SelectContent>
                                </Select>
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
                </div>

                <DialogFooter className="flex-shrink-0">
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
                            <Input value={placeholder.label} onChange={e => onUpdate({ label: e.target.value })} placeholder="Enter topic..." className="h-8" />
                        </div>

                        {/* Placeholder text */}
                        <div className="space-y-1">
                            <Label className="text-xs">{t('promptApps.placeholder.placeholderText') || 'Placeholder Text'}</Label>
                            <Input
                                value={placeholder.placeholder || ''}
                                onChange={e => onUpdate({ placeholder: e.target.value })}
                                placeholder="Type here..."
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
                                onChange={e => onUpdate({ options: e.target.value.split('\n').filter(Boolean) })}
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
