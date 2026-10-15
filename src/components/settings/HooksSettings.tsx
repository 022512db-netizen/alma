import { useState, useCallback } from 'react';
import { useHooks, useI18n } from '@/hooks';
import type { HooksConfig, HookRuleConfig, HookCommandConfig } from '@/services/hooksApiClient';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { NumberField } from '@/components/ui/number-field';
import { Badge } from '@/components/ui/badge';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { Switch } from '@/components/ui/switch';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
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
import { Webhook, Plus, Trash2, RefreshCw, FolderOpen, ChevronDown, Loader2, Terminal } from 'lucide-react';

// Available hook events from HookDefinitions. Labels (hooks.events.<value>)
// and match hints are i18n keys, translated at render time.
const AVAILABLE_HOOKS = [
    { value: 'chat.message.willSend', matchHintKey: 'hooks.matchHints.messageContent' },
    { value: 'chat.message.didReceive', matchHintKey: '' },
    { value: 'chat.system.transform', matchHintKey: '' },
    { value: 'chat.params.transform', matchHintKey: '' },
    { value: 'tool.willExecute', matchHintKey: 'hooks.matchHints.toolName' },
    { value: 'tool.didExecute', matchHintKey: 'hooks.matchHints.toolName' },
    { value: 'tool.onError', matchHintKey: 'hooks.matchHints.toolName' },
    { value: 'thread.created', matchHintKey: '' },
    { value: 'thread.deleted', matchHintKey: '' },
    { value: 'thread.activated', matchHintKey: '' },
    { value: 'app.ready', matchHintKey: '' },
    { value: 'app.willQuit', matchHintKey: '' },
] as const;

type Translate = (key: string) => string;

function getHookLabel(t: Translate, hookName: string): string {
    return AVAILABLE_HOOKS.some(h => h.value === hookName) ? t(`hooks.events.${hookName}`) : hookName;
}

function getHookMatchHint(t: Translate, hookName: string): string {
    const key = AVAILABLE_HOOKS.find(h => h.value === hookName)?.matchHintKey;
    return key ? t(key) : '';
}

interface DeleteTarget {
    type: 'rule' | 'command';
    hookEvent: string;
    ruleIndex: number;
    commandIndex?: number;
}

export function HooksSettings() {
    const { t } = useI18n();
    const { config, configPath, isLoading, updateConfig, reload } = useHooks();
    const [expandedEvents, setExpandedEvents] = useState<Set<string>>(new Set());
    const [isReloading, setIsReloading] = useState(false);
    const [isSaving, setIsSaving] = useState(false);
    const [deleteTarget, setDeleteTarget] = useState<DeleteTarget | null>(null);
    const [newEventValue, setNewEventValue] = useState<string>('');
    const [localConfig, setLocalConfig] = useState<HooksConfig | null>(null);

    // Use localConfig if we have unsaved changes, otherwise use server config
    const effectiveConfig = localConfig ?? config;
    const hasUnsavedChanges = localConfig !== null;

    const hookEvents = Object.keys(effectiveConfig.hooks || {});
    const totalRules = Object.values(effectiveConfig.hooks || {}).reduce((sum, rules) => sum + (rules?.length ?? 0), 0);

    // ========================================================================
    // Helpers
    // ========================================================================

    const updateLocalConfig = useCallback(
        (updater: (config: HooksConfig) => HooksConfig) => {
            setLocalConfig(prev => {
                const base = prev ?? config;
                return updater({ hooks: { ...base.hooks } });
            });
        },
        [config]
    );

    const toggleEvent = (event: string) => {
        setExpandedEvents(prev => {
            const next = new Set(prev);
            if (next.has(event)) {
                next.delete(event);
            } else {
                next.add(event);
            }
            return next;
        });
    };

    // ========================================================================
    // Actions
    // ========================================================================

    const handleSave = async () => {
        if (!localConfig) return;
        setIsSaving(true);
        try {
            await updateConfig(localConfig);
            setLocalConfig(null);
        } catch (err) {
            console.error('Failed to save hooks config:', err);
        } finally {
            setIsSaving(false);
        }
    };

    const handleDiscard = () => {
        setLocalConfig(null);
    };

    const handleReload = async () => {
        setIsReloading(true);
        try {
            await reload();
            setLocalConfig(null);
        } catch (err) {
            console.error('Failed to reload hooks:', err);
        } finally {
            setIsReloading(false);
        }
    };

    const handleOpenConfigFile = () => {
        if (configPath && window.systemFile?.openExternal) {
            window.systemFile.openExternal(`file://${configPath}`);
        }
    };

    const handleAddEvent = () => {
        if (!newEventValue) return;
        updateLocalConfig(cfg => {
            if (!cfg.hooks[newEventValue]) {
                cfg.hooks[newEventValue] = [];
            }
            return cfg;
        });
        setNewEventValue('');
        setExpandedEvents(prev => new Set([...prev, newEventValue]));
    };

    const handleAddRule = (hookEvent: string) => {
        updateLocalConfig(cfg => {
            const rules = cfg.hooks[hookEvent] ?? [];
            rules.push({ matcher: '.*', hooks: [] });
            cfg.hooks[hookEvent] = rules;
            return cfg;
        });
    };

    const handleAddCommand = (hookEvent: string, ruleIndex: number) => {
        updateLocalConfig(cfg => {
            const rules = cfg.hooks[hookEvent] ?? [];
            if (rules[ruleIndex]) {
                rules[ruleIndex].hooks.push({
                    type: 'command',
                    command: '',
                    timeout: 10000,
                    enabled: true,
                });
            }
            cfg.hooks[hookEvent] = rules;
            return cfg;
        });
    };

    const handleUpdateMatcher = (hookEvent: string, ruleIndex: number, matcher: string) => {
        updateLocalConfig(cfg => {
            const rules = cfg.hooks[hookEvent] ?? [];
            if (rules[ruleIndex]) {
                rules[ruleIndex].matcher = matcher;
            }
            cfg.hooks[hookEvent] = rules;
            return cfg;
        });
    };

    const handleUpdateCommand = (hookEvent: string, ruleIndex: number, cmdIndex: number, updates: Partial<HookCommandConfig>) => {
        updateLocalConfig(cfg => {
            const rules = cfg.hooks[hookEvent] ?? [];
            const rule = rules[ruleIndex];
            if (rule?.hooks[cmdIndex]) {
                rule.hooks[cmdIndex] = { ...rule.hooks[cmdIndex], ...updates };
            }
            cfg.hooks[hookEvent] = rules;
            return cfg;
        });
    };

    const handleDeleteConfirm = () => {
        if (!deleteTarget) return;
        const { type, hookEvent, ruleIndex, commandIndex } = deleteTarget;

        updateLocalConfig(cfg => {
            const rules = cfg.hooks[hookEvent] ?? [];
            if (type === 'rule') {
                rules.splice(ruleIndex, 1);
                if (rules.length === 0) {
                    delete cfg.hooks[hookEvent];
                } else {
                    cfg.hooks[hookEvent] = rules;
                }
            } else if (type === 'command' && commandIndex !== undefined) {
                const rule = rules[ruleIndex];
                if (rule) {
                    rule.hooks.splice(commandIndex, 1);
                }
                cfg.hooks[hookEvent] = rules;
            }
            return cfg;
        });
        setDeleteTarget(null);
    };

    // ========================================================================
    // Render helpers
    // ========================================================================

    const renderCommand = (hookEvent: string, ruleIndex: number, cmd: HookCommandConfig, cmdIndex: number) => (
        <div key={cmdIndex} className="flex items-center gap-2 p-2 bg-muted/30 rounded">
            <Terminal size={14} className="shrink-0 text-muted-foreground" />
            <Input
                className="flex-1 h-8 text-xs font-mono"
                value={cmd.command}
                onChange={e => handleUpdateCommand(hookEvent, ruleIndex, cmdIndex, { command: e.target.value })}
                placeholder={t('settings.hooks.commandHint')}
            />
            <NumberField
                className="w-20 h-8 text-xs"
                min={1}
                value={cmd.timeout ?? 10000}
                onValueChange={v => handleUpdateCommand(hookEvent, ruleIndex, cmdIndex, { timeout: v })}
                title={t('settings.hooks.timeout')}
            />
            <Switch checked={cmd.enabled !== false} onCheckedChange={checked => handleUpdateCommand(hookEvent, ruleIndex, cmdIndex, { enabled: checked })} />
            <Button
                variant="ghost"
                size="icon"
                className="h-7 w-7 shrink-0 text-muted-foreground hover:text-red-500"
                onClick={() => setDeleteTarget({ type: 'command', hookEvent, ruleIndex, commandIndex: cmdIndex })}
            >
                <Trash2 size={12} />
            </Button>
        </div>
    );

    const renderRule = (hookEvent: string, rule: HookRuleConfig, ruleIndex: number) => {
        const matchHint = getHookMatchHint(t, hookEvent);
        return (
            <div key={ruleIndex} className="border rounded p-3 space-y-2">
                <div className="flex items-center gap-2">
                    <div className="flex-1">
                        <Input
                            className="h-8 text-xs font-mono"
                            value={rule.matcher ?? '.*'}
                            onChange={e => handleUpdateMatcher(hookEvent, ruleIndex, e.target.value)}
                            placeholder={t('settings.hooks.matcher')}
                        />
                        {matchHint && (
                            <p className="text-xs text-muted-foreground mt-1">
                                {t('settings.hooks.matcherHint')}: {matchHint}
                            </p>
                        )}
                    </div>
                    <Badge variant="secondary" className="text-xs shrink-0">
                        {rule.hooks.length} {t('settings.hooks.commands')}
                    </Badge>
                    <Button
                        variant="ghost"
                        size="icon"
                        className="h-7 w-7 shrink-0 text-muted-foreground hover:text-red-500"
                        onClick={() => setDeleteTarget({ type: 'rule', hookEvent, ruleIndex })}
                    >
                        <Trash2 size={12} />
                    </Button>
                </div>

                {/* Commands */}
                <div className="space-y-1.5 pl-2">
                    {rule.hooks.length === 0 ? (
                        <p className="text-xs text-muted-foreground italic py-1">{t('settings.hooks.noCommands')}</p>
                    ) : (
                        rule.hooks.map((cmd, cmdIndex) => renderCommand(hookEvent, ruleIndex, cmd, cmdIndex))
                    )}
                </div>

                <Button variant="ghost" size="sm" className="h-7 text-xs" onClick={() => handleAddCommand(hookEvent, ruleIndex)}>
                    <Plus size={12} className="mr-1" />
                    {t('settings.hooks.addCommand')}
                </Button>
            </div>
        );
    };

    const renderHookEvent = (hookEvent: string, rules: HookRuleConfig[]) => {
        const isExpanded = expandedEvents.has(hookEvent);
        return (
            <Card key={hookEvent} className="gap-2 py-3">
                <CardHeader className="pb-0 pt-0">
                    <Collapsible open={isExpanded} onOpenChange={() => toggleEvent(hookEvent)}>
                        <CollapsibleTrigger asChild>
                            <div className="flex items-center justify-between cursor-pointer">
                                <CardTitle className="text-sm flex items-center gap-2">
                                    <ChevronDown size={14} className={`transition-transform ${isExpanded ? 'rotate-180' : ''}`} />
                                    <code className="text-xs font-mono bg-muted px-1.5 py-0.5 rounded">{hookEvent}</code>
                                    <span className="text-muted-foreground font-normal">{getHookLabel(t, hookEvent)}</span>
                                </CardTitle>
                                <Badge variant="secondary" className="text-xs">
                                    {rules.length} {t('settings.hooks.rules')}
                                </Badge>
                            </div>
                        </CollapsibleTrigger>
                        <CollapsibleContent>
                            <CardContent className="pt-3 pb-0 px-0">
                                <div className="space-y-2">{rules.map((rule, idx) => renderRule(hookEvent, rule, idx))}</div>
                                <Button variant="outline" size="sm" className="mt-2 h-7 text-xs" onClick={() => handleAddRule(hookEvent)}>
                                    <Plus size={12} className="mr-1" />
                                    {t('settings.hooks.addRule')}
                                </Button>
                            </CardContent>
                        </CollapsibleContent>
                    </Collapsible>
                </CardHeader>
            </Card>
        );
    };

    // ========================================================================
    // Main render
    // ========================================================================

    if (isLoading) {
        return (
            <div className="flex items-center justify-center py-12">
                <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
            </div>
        );
    }

    // Hook events that are not yet configured
    const availableToAdd = AVAILABLE_HOOKS.filter(h => !effectiveConfig.hooks[h.value]);

    return (
        <div className="space-y-4">
            {/* Header */}
            <div className="flex items-center justify-between pr-4">
                <div>
                    <p className="text-sm text-muted-foreground">
                        {hookEvents.length === 0 ? t('settings.hooks.noHooks') : t('settings.hooks.hooksCount', { count: hookEvents.length })}
                        {totalRules > 0 && (
                            <span className="ml-1">
                                ({totalRules} {t('settings.hooks.rules')})
                            </span>
                        )}
                    </p>
                </div>
                <div className="flex items-center gap-2">
                    {hasUnsavedChanges && (
                        <>
                            <Button size="sm" variant="outline" onClick={handleDiscard}>
                                Discard
                            </Button>
                            <Button size="sm" onClick={handleSave} disabled={isSaving}>
                                {isSaving && <Loader2 size={14} className="mr-1 animate-spin" />}
                                Save
                            </Button>
                        </>
                    )}
                    <Button size="sm" variant="outline" onClick={handleReload} disabled={isReloading}>
                        <RefreshCw size={14} className={`mr-1 ${isReloading ? 'animate-spin' : ''}`} />
                        {t('settings.hooks.reload')}
                    </Button>
                    <Button size="sm" variant="outline" onClick={handleOpenConfigFile} disabled={!configPath}>
                        <FolderOpen size={14} className="mr-1" />
                        {t('settings.hooks.openFile')}
                    </Button>
                </div>
            </div>

            {/* Protocol hint */}
            <p className="text-xs text-muted-foreground pr-4">{t('settings.hooks.protocol')}</p>

            {/* Config file path */}
            {configPath && <code className="text-xs text-muted-foreground bg-muted px-2 py-1 rounded block truncate">{configPath}</code>}

            {/* Hook events list */}
            {hookEvents.length === 0 ? (
                <div className="text-center py-12 text-muted-foreground">
                    <Webhook size={48} className="mx-auto mb-4 opacity-50" />
                    <p className="mb-2">{t('settings.hooks.noHooksHint')}</p>
                    <p className="text-xs">{t('settings.hooks.addHooksHint')}</p>
                </div>
            ) : (
                <OverflowContainer className="h-[460px] pr-4">
                    <div className="space-y-2">{hookEvents.map(event => renderHookEvent(event, effectiveConfig.hooks[event] ?? []))}</div>
                </OverflowContainer>
            )}

            {/* Add hook event */}
            {availableToAdd.length > 0 && (
                <div className="flex items-center gap-2 pr-4">
                    <Select value={newEventValue} onValueChange={setNewEventValue}>
                        <SelectTrigger className="flex-1 h-8 text-xs">
                            <SelectValue placeholder={t('settings.hooks.selectEvent')} />
                        </SelectTrigger>
                        <SelectContent>
                            {availableToAdd.map(hook => (
                                <SelectItem key={hook.value} value={hook.value} className="text-xs">
                                    <code className="font-mono">{hook.value}</code>
                                    <span className="ml-2 text-muted-foreground">{getHookLabel(t, hook.value)}</span>
                                </SelectItem>
                            ))}
                        </SelectContent>
                    </Select>
                    <Button size="sm" variant="outline" onClick={handleAddEvent} disabled={!newEventValue}>
                        <Plus size={14} className="mr-1" />
                        {t('settings.hooks.addHookEvent')}
                    </Button>
                </div>
            )}

            {/* Delete confirmation dialog */}
            <AlertDialog open={!!deleteTarget} onOpenChange={open => !open && setDeleteTarget(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>
                            {deleteTarget?.type === 'rule' ? t('settings.hooks.deleteRuleConfirm') : t('settings.hooks.deleteCommandConfirm')}
                        </AlertDialogTitle>
                        <AlertDialogDescription>
                            {deleteTarget?.type === 'rule' ? t('settings.hooks.deleteRuleDesc') : t('settings.hooks.deleteCommandDesc')}
                        </AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>{t('common.cancel', 'Cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            onClick={handleDeleteConfirm}
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                        >
                            {t('common.delete', 'Delete')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    );
}
