import { useState, useEffect, useCallback } from 'react';
import { Card } from '@/components/ui/card';
import { Slider } from '@/components/ui/slider';
import { Checkbox } from '@/components/ui/checkbox';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { useI18n } from '@/hooks';
import type { AppSettings, ChatThread } from '@/types';
import { Trash2, Plus, Search, RefreshCw, Edit2, X, Check, Brain, MessageSquare, Clock, Infinity } from 'lucide-react';
import { ToolModelSelector } from './ToolModelSelector';
import { EmbeddingModelSelector } from './EmbeddingModelSelector';

interface MemorySettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
    onNavigateToProviders?: () => void;
}

interface Memory {
    id: string;
    content: string;
    metadata: {
        source?: string;
        tags?: string[];
        importance?: number;
        accessCount?: number;
        lastAccessedAt?: string;
        durability?: 'permanent' | 'temporary';
    };
    threadId?: string;
    messageId?: string;
    createdAt: string;
    updatedAt: string;
}

interface MemoryStats {
    total: number;
    bySource: Record<string, number>;
    byThread: Record<string, number>;
}

export function MemorySettings({ settings, onUpdate, onNavigateToProviders }: MemorySettingsProps) {
    const { t } = useI18n();
    const [memories, setMemories] = useState<Memory[]>([]);
    const [stats, setStats] = useState<MemoryStats | null>(null);
    const [initialLoading, setInitialLoading] = useState(true);
    const [refreshing, setRefreshing] = useState(false);
    const [searchQuery, setSearchQuery] = useState('');
    const [searchResults, setSearchResults] = useState<(Memory & { score: number })[]>([]);
    const [isSearching, setIsSearching] = useState(false);
    const [newMemoryContent, setNewMemoryContent] = useState('');
    const [isAddingMemory, setIsAddingMemory] = useState(false);
    const [editingMemoryId, setEditingMemoryId] = useState<string | null>(null);
    const [editingContent, setEditingContent] = useState('');
    const [baseURL, setBaseURL] = useState<string | null>(null);
    const [threads, setThreads] = useState<ChatThread[]>([]);

    // Initialize baseURL
    useEffect(() => {
        const initBaseURL = async () => {
            if (typeof window !== 'undefined' && window.apiServer) {
                const info = await window.apiServer.getInfo();
                setBaseURL(info.baseURL);
            }
        };
        initBaseURL();
    }, []);

    const handleMemoryUpdate = (field: keyof AppSettings['memory'], value: boolean | number | string) => {
        onUpdate({
            memory: {
                ...settings.memory,
                [field]: value,
            },
        });
    };

    // Fetch all memories
    const fetchMemories = useCallback(
        async (isRefresh = false) => {
            if (!baseURL) return;
            if (isRefresh) {
                setRefreshing(true);
            }
            try {
                const response = await fetch(`${baseURL}/api/memories`);
                if (response.ok) {
                    const data = await response.json();
                    setMemories(data);
                }
            } catch (error) {
                console.error('Failed to fetch memories:', error);
            } finally {
                setRefreshing(false);
                setInitialLoading(false);
            }
        },
        [baseURL]
    );

    // Fetch stats
    const fetchStats = useCallback(async () => {
        if (!baseURL) return;
        try {
            const response = await fetch(`${baseURL}/api/memories/stats`);
            if (response.ok) {
                const data = await response.json();
                setStats(data);
            }
        } catch (error) {
            console.error('Failed to fetch memory stats:', error);
        }
    }, [baseURL]);

    // Fetch threads for displaying titles
    const fetchThreads = useCallback(async () => {
        if (!baseURL) return;
        try {
            const response = await fetch(`${baseURL}/api/threads`);
            if (response.ok) {
                const data = await response.json();
                setThreads(data);
            }
        } catch (error) {
            console.error('Failed to fetch threads:', error);
        }
    }, [baseURL]);

    // Create a map for quick thread lookup
    const threadsMap = new Map(threads.map(t => [t.id, t]));

    // Load memories, stats and threads on mount
    useEffect(() => {
        if (baseURL && settings.memory.enabled) {
            fetchMemories();
            fetchStats();
            fetchThreads();
        }
    }, [baseURL, settings.memory.enabled, fetchMemories, fetchStats, fetchThreads]);

    // Search memories
    const handleSearch = async () => {
        if (!baseURL || !searchQuery.trim()) return;
        setIsSearching(true);
        try {
            const response = await fetch(`${baseURL}/api/memories/search`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ query: searchQuery, limit: 10 }),
            });
            if (response.ok) {
                const data = await response.json();
                setSearchResults(data);
            }
        } catch (error) {
            console.error('Failed to search memories:', error);
        } finally {
            setIsSearching(false);
        }
    };

    // Add new memory
    const handleAddMemory = async () => {
        if (!baseURL || !newMemoryContent.trim()) return;
        setIsAddingMemory(true);
        try {
            const response = await fetch(`${baseURL}/api/memories`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({
                    content: newMemoryContent,
                    metadata: { source: 'manual' },
                }),
            });
            if (response.ok) {
                setNewMemoryContent('');
                fetchMemories();
                fetchStats();
            }
        } catch (error) {
            console.error('Failed to add memory:', error);
        } finally {
            setIsAddingMemory(false);
        }
    };

    // Update memory
    const handleUpdateMemory = async (id: string) => {
        if (!baseURL || !editingContent.trim()) return;
        try {
            const response = await fetch(`${baseURL}/api/memories/${id}`, {
                method: 'PUT',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ content: editingContent }),
            });
            if (response.ok) {
                setEditingMemoryId(null);
                setEditingContent('');
                fetchMemories();
            }
        } catch (error) {
            console.error('Failed to update memory:', error);
        }
    };

    // Delete memory
    const handleDeleteMemory = async (id: string) => {
        if (!baseURL) return;
        try {
            const response = await fetch(`${baseURL}/api/memories/${id}`, {
                method: 'DELETE',
            });
            if (response.ok) {
                fetchMemories();
                fetchStats();
            }
        } catch (error) {
            console.error('Failed to delete memory:', error);
        }
    };

    // Clear all memories
    const handleClearAll = async () => {
        if (!baseURL) return;
        if (!confirm(t('settings.memory.clearAllConfirm'))) return;
        try {
            const response = await fetch(`${baseURL}/api/memories`, {
                method: 'DELETE',
            });
            if (response.ok) {
                fetchMemories();
                fetchStats();
            }
        } catch (error) {
            console.error('Failed to clear memories:', error);
        }
    };

    const startEditing = (memory: Memory) => {
        setEditingMemoryId(memory.id);
        setEditingContent(memory.content);
    };

    const cancelEditing = () => {
        setEditingMemoryId(null);
        setEditingContent('');
    };

    const formatDate = (dateStr: string) => {
        return new Date(dateStr).toLocaleString();
    };

    // Navigate to thread in main window
    const navigateToThread = (threadId: string) => {
        if (window.quickChatWindow) {
            window.quickChatWindow.expand(threadId);
        }
    };

    return (
        <div className="space-y-6">
            {/* Memory Master Toggle */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.memory.memoryFeature')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.memory.enabled} onCheckedChange={checked => handleMemoryUpdate('enabled', !!checked)} />
                        <span className="text-sm font-medium">{t('settings.memory.enableMemory')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.memory.enableMemoryDesc')}</p>
                </div>
            </Card>

            {/* Memory Options - only show when enabled */}
            {settings.memory.enabled && (
                <>
                    {/* Auto Retrieve */}
                    <Card className="p-6">
                        <h3 className="text-lg font-medium mb-4">{t('settings.memory.retrieval')}</h3>
                        <div className="space-y-6">
                            <div className="space-y-4">
                                <label className="flex items-center gap-3">
                                    <Checkbox
                                        checked={settings.memory.autoRetrieve}
                                        onCheckedChange={checked => handleMemoryUpdate('autoRetrieve', !!checked)}
                                    />
                                    <span className="text-sm font-medium">{t('settings.memory.autoRetrieve')}</span>
                                </label>
                                <p className="text-xs text-gray-500 ml-7">{t('settings.memory.autoRetrieveDesc')}</p>
                            </div>

                            {settings.memory.autoRetrieve && (
                                <div className="space-y-6 ml-7">
                                    <div>
                                        <label className="block text-sm font-medium mb-2">
                                            {t('settings.memory.maxRetrievedMemories')}: {settings.memory.maxRetrievedMemories}
                                        </label>
                                        <Slider
                                            min={1}
                                            max={20}
                                            step={1}
                                            value={[settings.memory.maxRetrievedMemories]}
                                            onValueChange={value => handleMemoryUpdate('maxRetrievedMemories', value[0])}
                                            className="w-full"
                                        />
                                        <p className="text-xs text-gray-500 mt-1">{t('settings.memory.maxRetrievedMemoriesDesc')}</p>
                                    </div>

                                    <div>
                                        <label className="block text-sm font-medium mb-2">
                                            {t('settings.memory.similarityThreshold')}: {Math.round(settings.memory.similarityThreshold * 100)}%
                                        </label>
                                        <Slider
                                            min={0}
                                            max={1}
                                            step={0.05}
                                            value={[settings.memory.similarityThreshold]}
                                            onValueChange={value => handleMemoryUpdate('similarityThreshold', value[0])}
                                            className="w-full"
                                        />
                                        <div className="flex justify-between text-xs text-gray-500 mt-1">
                                            <span>{t('settings.memory.looseMatch')}</span>
                                            <span>{t('settings.memory.strictMatch')}</span>
                                        </div>
                                        <p className="text-xs text-gray-500 mt-1">{t('settings.memory.similarityThresholdDesc')}</p>
                                    </div>
                                </div>
                            )}
                        </div>
                    </Card>

                    {/* Auto Summarize */}
                    <Card className="p-6">
                        <h3 className="text-lg font-medium mb-4">{t('settings.memory.summarization')}</h3>
                        <div className="space-y-4">
                            <label className="flex items-center gap-3">
                                <Checkbox checked={settings.memory.autoSummarize} onCheckedChange={checked => handleMemoryUpdate('autoSummarize', !!checked)} />
                                <span className="text-sm font-medium">{t('settings.memory.autoSummarize')}</span>
                            </label>
                            <p className="text-xs text-gray-500 ml-7">{t('settings.memory.autoSummarizeDesc')}</p>
                        </div>
                    </Card>

                    {/* Memory Tool Model */}
                    <Card className="p-6">
                        <h3 className="text-lg font-medium mb-2">{t('settings.toolModel.memoryToolModel')}</h3>
                        <p className="text-xs text-gray-500 mb-4">{t('settings.toolModel.memoryToolModelDesc')}</p>
                        <ToolModelSelector
                            value={settings.memory.toolModel}
                            onChange={value => handleMemoryUpdate('toolModel', value || '')}
                            placeholder={t('settings.toolModel.useDefault')}
                            showProviderGuide={false}
                            onNavigateToProviders={onNavigateToProviders}
                        />
                    </Card>

                    {/* Memory Embedding Model */}
                    <Card className="p-6">
                        <h3 className="text-lg font-medium mb-2">{t('settings.memory.embeddingModel')}</h3>
                        <p className="text-xs text-gray-500 mb-4">{t('settings.memory.embeddingModelDesc')}</p>
                        <EmbeddingModelSelector value={settings.memory.embeddingModel} onChange={value => handleMemoryUpdate('embeddingModel', value || '')} />
                    </Card>

                    {/* Memory Statistics */}
                    {stats && (
                        <Card className="p-6">
                            <h3 className="text-lg font-medium mb-4">{t('settings.memory.statistics')}</h3>
                            <div className="grid grid-cols-3 gap-4">
                                <div className="text-center p-4 rounded-lg border border-border/40">
                                    <div className="text-2xl font-medium text-foreground">{stats.total}</div>
                                    <div className="text-xs text-muted-foreground mt-1">{t('settings.memory.totalMemories')}</div>
                                </div>
                                <div className="text-center p-4 rounded-lg border border-border/40">
                                    <div className="text-2xl font-medium text-foreground">{stats.bySource['auto'] || 0}</div>
                                    <div className="text-xs text-muted-foreground mt-1">{t('settings.memory.autoGenerated')}</div>
                                </div>
                                <div className="text-center p-4 rounded-lg border border-border/40">
                                    <div className="text-2xl font-medium text-foreground">{stats.bySource['manual'] || 0}</div>
                                    <div className="text-xs text-muted-foreground mt-1">{t('settings.memory.manuallyAdded')}</div>
                                </div>
                            </div>
                        </Card>
                    )}

                    {/* Add New Memory */}
                    <Card className="p-6">
                        <h3 className="text-lg font-medium mb-4">{t('settings.memory.addMemory')}</h3>
                        <div className="space-y-4">
                            <Textarea
                                value={newMemoryContent}
                                onChange={e => setNewMemoryContent(e.target.value)}
                                placeholder={t('settings.memory.addMemoryPlaceholder')}
                                className="min-h-[100px]"
                            />
                            <Button onClick={handleAddMemory} disabled={isAddingMemory || !newMemoryContent.trim()} className="w-full">
                                <Plus className="w-4 h-4 mr-2" />
                                {isAddingMemory ? t('settings.memory.adding') : t('settings.memory.addMemoryButton')}
                            </Button>
                        </div>
                    </Card>

                    {/* Search Memories */}
                    <Card className="p-6">
                        <h3 className="text-lg font-medium mb-4">{t('settings.memory.searchMemories')}</h3>
                        <div className="space-y-4">
                            <div className="flex gap-2">
                                <Input
                                    value={searchQuery}
                                    onChange={e => setSearchQuery(e.target.value)}
                                    placeholder={t('settings.memory.searchPlaceholder')}
                                    onKeyDown={e => e.key === 'Enter' && handleSearch()}
                                />
                                <Button onClick={handleSearch} disabled={isSearching || !searchQuery.trim()}>
                                    <Search className="w-4 h-4" />
                                </Button>
                            </div>
                            {searchResults.length > 0 && (
                                <div className="space-y-2 mt-4">
                                    <h4 className="text-sm font-medium text-muted-foreground">
                                        {t('settings.memory.searchResults')} ({searchResults.length})
                                    </h4>
                                    {searchResults.map(memory => (
                                        <div key={memory.id} className="p-3 rounded-lg border border-border/60">
                                            <div className="flex justify-between items-start">
                                                <p className="text-sm flex-1">{memory.content}</p>
                                                <div className="flex items-center gap-2 ml-2">
                                                    <span
                                                        className={`flex items-center gap-1 px-1.5 py-0.5 rounded border text-xs ${
                                                            memory.metadata.durability === 'temporary'
                                                                ? 'border-stone-200/50 dark:border-stone-700/40 text-stone-400 dark:text-stone-500 bg-stone-50/30 dark:bg-stone-800/20'
                                                                : 'border-slate-200/50 dark:border-slate-700/40 text-slate-400 dark:text-slate-500 bg-slate-50/30 dark:bg-slate-800/20'
                                                        }`}
                                                    >
                                                        {memory.metadata.durability === 'temporary' ? (
                                                            <Clock className="w-3 h-3" />
                                                        ) : (
                                                            <Infinity className="w-3 h-3" />
                                                        )}
                                                    </span>
                                                    <span className="text-xs text-muted-foreground whitespace-nowrap">
                                                        {Math.round(memory.score * 100)}% {t('settings.memory.match')}
                                                    </span>
                                                </div>
                                            </div>
                                        </div>
                                    ))}
                                </div>
                            )}
                        </div>
                    </Card>

                    {/* Memory List */}
                    <Card className="p-6">
                        <div className="flex justify-between items-center mb-4">
                            <h3 className="text-lg font-medium">{t('settings.memory.memoryList')}</h3>
                            <div className="flex gap-2">
                                <Button variant="outline" size="sm" onClick={() => fetchMemories(true)} disabled={refreshing}>
                                    <RefreshCw className={`w-4 h-4 ${refreshing ? 'animate-spin' : ''}`} />
                                </Button>
                                <Button variant="destructive" size="sm" onClick={handleClearAll} disabled={memories.length === 0}>
                                    <Trash2 className="w-4 h-4 mr-1" />
                                    {t('settings.memory.clearAll')}
                                </Button>
                            </div>
                        </div>

                        {initialLoading ? (
                            <div className="text-center py-8 text-gray-500">{t('settings.memory.loading')}</div>
                        ) : memories.length === 0 ? (
                            <div className="text-center py-8">
                                <Brain className="w-12 h-12 mx-auto text-gray-300 dark:text-gray-600 mb-3" />
                                <p className="text-gray-500">{t('settings.memory.noMemories')}</p>
                            </div>
                        ) : (
                            <div className="space-y-3 max-h-[400px] overflow-y-auto">
                                {memories.map(memory => (
                                    <div key={memory.id} className="p-4 bg-gray-50 dark:bg-gray-800 rounded-lg border border-gray-200 dark:border-gray-700">
                                        {editingMemoryId === memory.id ? (
                                            <div className="space-y-3">
                                                <Textarea value={editingContent} onChange={e => setEditingContent(e.target.value)} className="min-h-[80px]" />
                                                <div className="flex gap-2 justify-end">
                                                    <Button variant="ghost" size="sm" onClick={cancelEditing}>
                                                        <X className="w-4 h-4" />
                                                    </Button>
                                                    <Button size="sm" onClick={() => handleUpdateMemory(memory.id)}>
                                                        <Check className="w-4 h-4" />
                                                    </Button>
                                                </div>
                                            </div>
                                        ) : (
                                            <>
                                                <div className="flex justify-between items-start mb-2">
                                                    <p className="text-sm flex-1 pr-4">{memory.content}</p>
                                                    <div className="flex gap-1">
                                                        <Button
                                                            variant="ghost"
                                                            size="sm"
                                                            onClick={() => startEditing(memory)}
                                                            className="h-8 w-8 p-0 text-muted-foreground hover:text-foreground"
                                                        >
                                                            <Edit2 className="w-4 h-4" />
                                                        </Button>
                                                        <Button
                                                            variant="ghost"
                                                            size="sm"
                                                            onClick={() => handleDeleteMemory(memory.id)}
                                                            className="h-8 w-8 p-0 text-muted-foreground hover:text-destructive"
                                                        >
                                                            <Trash2 className="w-4 h-4" />
                                                        </Button>
                                                    </div>
                                                </div>
                                                <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                                                    <span className="px-2 py-0.5 rounded border border-border/60 text-muted-foreground">
                                                        {memory.metadata.source === 'auto' ? t('settings.memory.auto') : t('settings.memory.manual')}
                                                    </span>
                                                    <Tooltip>
                                                        <TooltipTrigger asChild>
                                                            <span
                                                                className={`flex items-center gap-1 px-2 py-0.5 rounded border cursor-help ${
                                                                    memory.metadata.durability === 'temporary'
                                                                        ? 'border-stone-200/50 dark:border-stone-700/40 text-stone-400 dark:text-stone-500 bg-stone-50/30 dark:bg-stone-800/20'
                                                                        : 'border-slate-200/50 dark:border-slate-700/40 text-slate-400 dark:text-slate-500 bg-slate-50/30 dark:bg-slate-800/20'
                                                                }`}
                                                            >
                                                                {memory.metadata.durability === 'temporary' ? (
                                                                    <Clock className="w-3 h-3" />
                                                                ) : (
                                                                    <Infinity className="w-3 h-3" />
                                                                )}
                                                                {memory.metadata.durability === 'temporary'
                                                                    ? t('settings.memory.temporary')
                                                                    : t('settings.memory.permanent')}
                                                            </span>
                                                        </TooltipTrigger>
                                                        <TooltipContent>
                                                            {memory.metadata.durability === 'temporary'
                                                                ? t('settings.memory.temporaryDesc')
                                                                : t('settings.memory.permanentDesc')}
                                                        </TooltipContent>
                                                    </Tooltip>
                                                    <span>{formatDate(memory.createdAt)}</span>
                                                    {memory.metadata.accessCount && memory.metadata.accessCount > 0 && (
                                                        <span>{t('settings.memory.accessedTimes', { count: memory.metadata.accessCount })}</span>
                                                    )}
                                                    {(memory.threadId || memory.messageId) && (
                                                        <Tooltip>
                                                            <TooltipTrigger asChild>
                                                                <span className="flex items-center gap-1 px-2 py-0.5 rounded border border-border/60 text-muted-foreground cursor-help">
                                                                    <MessageSquare className="w-3 h-3" />
                                                                    {t('settings.memory.fromChat')}
                                                                    {memory.threadId && (
                                                                        <span className="font-mono text-[10px] opacity-70">#{memory.threadId.slice(-6)}</span>
                                                                    )}
                                                                </span>
                                                            </TooltipTrigger>
                                                            <TooltipContent>
                                                                <div className="space-y-1.5 text-xs">
                                                                    {memory.threadId && (
                                                                        <div className="flex items-center gap-2">
                                                                            <span className="text-muted-foreground">Thread:</span>
                                                                            <button
                                                                                onClick={() => navigateToThread(memory.threadId!)}
                                                                                className="text-foreground hover:underline truncate max-w-[180px]"
                                                                            >
                                                                                {threadsMap.get(memory.threadId)?.title || memory.threadId}
                                                                            </button>
                                                                        </div>
                                                                    )}
                                                                    {memory.messageId && (
                                                                        <div className="flex items-center gap-2">
                                                                            <span className="text-muted-foreground">Message:</span>
                                                                            <button
                                                                                onClick={() => memory.threadId && navigateToThread(memory.threadId)}
                                                                                className="font-mono text-[10px] text-foreground hover:underline"
                                                                            >
                                                                                #{memory.messageId.slice(-8)}
                                                                            </button>
                                                                        </div>
                                                                    )}
                                                                </div>
                                                            </TooltipContent>
                                                        </Tooltip>
                                                    )}
                                                </div>
                                            </>
                                        )}
                                    </div>
                                ))}
                            </div>
                        )}
                    </Card>

                    {/* Requirements Notice */}
                    <Card className="p-6 border-amber-500/30 dark:border-amber-400/20">
                        <h3 className="text-lg font-medium mb-2 text-amber-700 dark:text-amber-400/80">{t('settings.memory.requirements')}</h3>
                        <p className="text-sm text-muted-foreground">{t('settings.memory.requirementsDesc')}</p>
                    </Card>
                </>
            )}
        </div>
    );
}
