import { useState, useEffect, useCallback, useRef, useMemo } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import { Card } from '@/components/ui/card';
import { Slider } from '@/components/ui/slider';
import { Checkbox } from '@/components/ui/checkbox';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { Progress } from '@/components/ui/progress';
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
import { useI18n, useAnalytics, AnalyticsEvents } from '@/hooks';
import type { AppSettings, ChatThread } from '@/types';
import { Trash2, Plus, Search, RefreshCw, Edit2, X, Check, Brain, MessageSquare, Clock, Infinity, AlertTriangle, Loader2, Download } from 'lucide-react';
import { ToolModelSelector } from './ToolModelSelector';
import { EmbeddingModelSelector } from './EmbeddingModelSelector';
import { apiClient, type RebuildProgress, type LocalEmbeddingProgress } from '@/services';

function formatBytes(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
    return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

function formatSpeed(bytesPerSec: number): string {
    return `${formatBytes(bytesPerSec)}/s`;
}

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
    const { track } = useAnalytics();
    const [memories, setMemories] = useState<Memory[]>([]);
    const [totalMemories, setTotalMemories] = useState(0);
    const [currentPage, setCurrentPage] = useState(0);
    const PAGE_SIZE = 20;
    const [stats, setStats] = useState<MemoryStats | null>(null);
    const [initialLoading, setInitialLoading] = useState(true);
    const [refreshing, setRefreshing] = useState(false);
    const [searchQuery, setSearchQuery] = useState('');
    const [searchResults, setSearchResults] = useState<(Memory & { score: number })[]>([]);
    const [rewrittenQuery, setRewrittenQuery] = useState<string | null>(null);
    const [isSearching, setIsSearching] = useState(false);
    const [searchError, setSearchError] = useState<string | null>(null);
    const [newMemoryContent, setNewMemoryContent] = useState('');
    const [isAddingMemory, setIsAddingMemory] = useState(false);
    const [addMemoryError, setAddMemoryError] = useState<string | null>(null);
    const [editingMemoryId, setEditingMemoryId] = useState<string | null>(null);
    const [editingContent, setEditingContent] = useState('');
    const [baseURL, setBaseURL] = useState<string | null>(null);
    const [threads, setThreads] = useState<ChatThread[]>([]);

    // Rebuild state
    const [rebuildProgress, setRebuildProgress] = useState<RebuildProgress>({ status: 'idle', total: 0, current: 0 });
    const [needsRebuild, setNeedsRebuild] = useState(false);
    const [isStartingRebuild, setIsStartingRebuild] = useState(false);

    // Local embedding download state
    const [embeddingDownload, setEmbeddingDownload] = useState<LocalEmbeddingProgress | null>(null);
    const wsRef = useRef<WebSocket | null>(null);
    const memoryListRef = useRef<HTMLDivElement>(null);

    const memoryVirtualizer = useVirtualizer({
        count: totalMemories || memories.length,
        getScrollElement: () => memoryListRef.current,
        estimateSize: () => 80,
        overscan: 5,
    });

    // Confirmation dialog state
    const [showEmbeddingChangeDialog, setShowEmbeddingChangeDialog] = useState(false);
    const [pendingEmbeddingModel, setPendingEmbeddingModel] = useState<string | undefined>(undefined);

    // Initialize baseURL and check if embedding rebuild is needed
    // Track memory settings viewed
    useEffect(() => {
        track(AnalyticsEvents.MEMORY_SETTINGS_VIEWED);
    }, [track]);

    useEffect(() => {
        const initBaseURL = async () => {
            if (typeof window !== 'undefined' && window.apiServer) {
                const info = await window.apiServer.getInfo();
                setBaseURL(info.baseURL);

                // Check if embedding rebuild is needed by fetching settings with needsEmbeddingRebuild flag
                try {
                    const response = await fetch(`${info.baseURL}/api/settings`);
                    if (response.ok) {
                        const data = await response.json();
                        if (data.needsEmbeddingRebuild) {
                            setNeedsRebuild(true);
                        }
                    }
                } catch (error) {
                    console.error('Failed to check embedding rebuild status:', error);
                }
            }
        };
        initBaseURL();
    }, []);

    // Setup WebSocket for rebuild progress
    useEffect(() => {
        const setupWebSocket = async () => {
            await apiClient.ensureInitialized();
            const wsURL = apiClient.getWebSocketURL('/ws/memory');
            if (!wsURL) return;

            const ws = new WebSocket(wsURL);
            wsRef.current = ws;

            ws.onmessage = event => {
                try {
                    const message = JSON.parse(event.data);
                    if (message.type === 'memory-rebuild-progress') {
                        setRebuildProgress(message.data);
                        // Reset needsRebuild and auto-hide completed message when rebuild completes
                        if (message.data.status === 'completed') {
                            setNeedsRebuild(false);
                            // Auto-hide completed message after 3 seconds
                            setTimeout(() => {
                                setRebuildProgress({ status: 'idle', total: 0, current: 0 });
                            }, 3000);
                        }
                    } else if (message.type === 'local-embedding-progress') {
                        const data = message.data as LocalEmbeddingProgress;
                        setEmbeddingDownload(data);
                        if (data.status === 'ready' || data.status === 'error') {
                            // Auto-hide after 3 seconds
                            setTimeout(() => setEmbeddingDownload(null), 3000);
                        }
                    }
                } catch (error) {
                    console.error('Failed to parse WebSocket message:', error);
                }
            };

            ws.onerror = error => {
                console.error('Memory WebSocket error:', error);
            };
        };

        setupWebSocket();

        return () => {
            if (wsRef.current) {
                wsRef.current.close();
            }
        };
    }, []);

    // Handle rebuild
    const handleRebuild = async () => {
        track(AnalyticsEvents.MEMORY_EMBEDDING_REBUILD_CLICKED);
        setIsStartingRebuild(true);
        try {
            const result = await apiClient.rebuildMemoryEmbeddings();
            if (!result.success) {
                console.error('Rebuild failed:', result.error);
            }
        } catch (error) {
            console.error('Failed to start rebuild:', error);
        } finally {
            setIsStartingRebuild(false);
        }
    };

    // Handle cancel rebuild
    const handleCancelRebuild = async () => {
        try {
            await apiClient.cancelRebuild();
        } catch (error) {
            console.error('Failed to cancel rebuild:', error);
        }
    };

    const handleMemoryUpdate = (field: keyof AppSettings['memory'], value: boolean | number | string) => {
        onUpdate({
            memory: {
                ...settings.memory,
                [field]: value,
            },
        });
    };

    // Handle embedding model selection - check if change requires rebuild and show confirmation
    const handleEmbeddingModelSelect = (value: string | undefined) => {
        // Check if model actually changed
        const currentValue = settings.memory.embeddingModel;
        if (value === currentValue) return;

        // Check if there are memories that would need rebuild
        if (stats && stats.total > 0) {
            // Show confirmation dialog
            setPendingEmbeddingModel(value);
            setShowEmbeddingChangeDialog(true);
        } else {
            // No memories, just save directly
            saveEmbeddingModel(value);
        }
    };

    // Confirm embedding model change and save
    const confirmEmbeddingModelChange = () => {
        setShowEmbeddingChangeDialog(false);
        saveEmbeddingModel(pendingEmbeddingModel);
        setPendingEmbeddingModel(undefined);
    };

    // Cancel embedding model change
    const cancelEmbeddingModelChange = () => {
        setShowEmbeddingChangeDialog(false);
        setPendingEmbeddingModel(undefined);
    };

    // Save embedding model to backend
    const saveEmbeddingModel = async (value: string | undefined) => {
        const newSettings = {
            ...settings,
            memory: {
                ...settings.memory,
                embeddingModel: value || '',
            },
        };

        // Update local state first
        onUpdate({ memory: newSettings.memory });

        // Immediately save to backend to check if rebuild is needed
        try {
            const response = await apiClient.updateSettings(newSettings);
            if (response.needsEmbeddingRebuild) {
                setNeedsRebuild(true);
                // Reset rebuild progress to show the prompt
                setRebuildProgress({ status: 'idle', total: 0, current: 0 });
            } else {
                setNeedsRebuild(false);
            }
        } catch (error) {
            console.error('Failed to save embedding model setting:', error);
        }
    };

    // Fetch memories with pagination
    const fetchMemories = useCallback(
        async (isRefresh = false, page?: number) => {
            if (!baseURL) return;
            if (isRefresh) {
                setRefreshing(true);
            }
            const pageToFetch = page ?? currentPage;
            try {
                const response = await fetch(`${baseURL}/api/memories?limit=${PAGE_SIZE}&offset=${pageToFetch * PAGE_SIZE}`);
                if (response.ok) {
                    const data = await response.json();
                    if (data.items) {
                        // Paginated response
                        setMemories(data.items);
                        setTotalMemories(data.total);
                    } else {
                        // Legacy flat array
                        setMemories(data);
                        setTotalMemories(data.length);
                    }
                }
            } catch (error) {
                console.error('Failed to fetch memories:', error);
            } finally {
                setRefreshing(false);
                setInitialLoading(false);
            }
        },
        [baseURL, currentPage]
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

    // Fetch threads by IDs for displaying titles
    const fetchThreadsByIds = useCallback(
        async (ids: string[]) => {
            if (!baseURL || ids.length === 0) {
                setThreads([]);
                return;
            }
            try {
                const response = await fetch(`${baseURL}/api/threads?ids=${ids.join(',')}`);
                if (response.ok) {
                    const data = await response.json();
                    setThreads(data);
                }
            } catch (error) {
                console.error('Failed to fetch threads:', error);
            }
        },
        [baseURL]
    );

    // Create a map for quick thread lookup
    const threadsMap = useMemo(() => new Map(threads.map(t => [t.id, t])), [threads]);

    // Load memories and stats on mount
    useEffect(() => {
        if (baseURL && settings.memory.enabled) {
            fetchMemories();
            fetchStats();
        }
    }, [baseURL, settings.memory.enabled, fetchMemories, fetchStats]);

    // Fetch only the threads referenced by loaded memories
    useEffect(() => {
        const threadIds = [...new Set(memories.map(m => m.threadId).filter((id): id is string => !!id))];
        fetchThreadsByIds(threadIds);
    }, [memories, fetchThreadsByIds]);

    // Search memories
    const handleSearch = async () => {
        if (!baseURL || !searchQuery.trim()) return;
        setIsSearching(true);
        setSearchError(null);
        setSearchResults([]);
        setRewrittenQuery(null);
        try {
            const response = await fetch(`${baseURL}/api/memories/search`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ query: searchQuery, limit: 10 }),
            });
            if (response.ok) {
                const data = await response.json();
                // API returns { results, originalQuery, rewrittenQuery }
                setSearchResults(data.results || []);
                setRewrittenQuery(data.rewrittenQuery || null);
                // Track memory search
                track(AnalyticsEvents.MEMORY_SEARCHED, {
                    results_count: data.results?.length || 0,
                });
            } else {
                const errorData = await response.json().catch(() => ({ error: response.statusText }));
                const errorMessage = errorData.error || errorData.message || `Search failed: ${response.status}`;
                const details = errorData.details ? `: ${errorData.details}` : '';
                setSearchError(`${errorMessage}${details}`);
            }
        } catch (error) {
            console.error('Failed to search memories:', error);
            setSearchError(error instanceof Error ? error.message : 'Failed to search memories');
        } finally {
            setIsSearching(false);
        }
    };

    // Add new memory
    const handleAddMemory = async () => {
        if (!baseURL || !newMemoryContent.trim()) return;
        setIsAddingMemory(true);
        setAddMemoryError(null);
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
                // Track memory added
                track(AnalyticsEvents.MEMORY_ADDED, {
                    source: 'manual',
                });
                setNewMemoryContent('');
                fetchMemories();
                fetchStats();
            } else {
                const errorData = await response.json().catch(() => ({ error: response.statusText }));
                const errorMessage = errorData.error || errorData.message || `Failed to add memory: ${response.status}`;
                const details = errorData.details ? `: ${errorData.details}` : '';
                setAddMemoryError(`${errorMessage}${details}`);
            }
        } catch (error) {
            console.error('Failed to add memory:', error);
            setAddMemoryError(error instanceof Error ? error.message : 'Failed to add memory');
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
                                    <div className="space-y-4">
                                        <label className="flex items-center gap-3">
                                            <Checkbox
                                                checked={settings.memory.queryRewriting ?? true}
                                                onCheckedChange={checked => handleMemoryUpdate('queryRewriting', !!checked)}
                                            />
                                            <span className="text-sm font-medium">{t('settings.memory.queryRewriting')}</span>
                                        </label>
                                        <p className="text-xs text-gray-500 ml-7">{t('settings.memory.queryRewritingDesc')}</p>
                                    </div>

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
                        <EmbeddingModelSelector value={settings.memory.embeddingModel} onChange={handleEmbeddingModelSelect} />

                        {/* Local embedding model download progress */}
                        {embeddingDownload && embeddingDownload.status === 'downloading' && (
                            <div className="mt-4 p-4 bg-primary/5 border border-primary/20 rounded-lg">
                                <div className="flex items-center justify-between mb-2">
                                    <span className="flex items-center gap-1.5 text-sm font-medium text-primary/80">
                                        <Download className="w-4 h-4" />
                                        {t('settings.memory.downloadingModel')}
                                    </span>
                                    <span className="text-xs text-muted-foreground">
                                        {embeddingDownload.progress}%
                                        {embeddingDownload.speed != null && embeddingDownload.speed > 0 && <> · {formatSpeed(embeddingDownload.speed)}</>}
                                    </span>
                                </div>
                                <Progress value={embeddingDownload.progress} className="h-2" />
                                {embeddingDownload.loadedBytes != null && embeddingDownload.totalBytes != null && embeddingDownload.totalBytes > 0 && (
                                    <p className="text-xs text-muted-foreground mt-1.5">
                                        {formatBytes(embeddingDownload.loadedBytes)} / {formatBytes(embeddingDownload.totalBytes)}
                                    </p>
                                )}
                            </div>
                        )}
                        {embeddingDownload && embeddingDownload.status === 'loading' && (
                            <div className="mt-4 p-4 bg-primary/5 border border-primary/20 rounded-lg">
                                <div className="flex items-center gap-2">
                                    <Loader2 className="w-4 h-4 animate-spin text-primary/70" />
                                    <span className="text-sm text-primary/80">{t('settings.memory.loadingModel')}</span>
                                </div>
                            </div>
                        )}
                        {embeddingDownload && embeddingDownload.status === 'ready' && (
                            <div className="mt-4 p-4 bg-emerald-500/5 border border-emerald-500/20 rounded-lg">
                                <div className="flex items-center gap-2">
                                    <Check className="w-5 h-5 text-emerald-600/70 dark:text-emerald-400/70" />
                                    <span className="text-sm text-emerald-700/80 dark:text-emerald-400/80">{t('settings.memory.modelReady')}</span>
                                </div>
                            </div>
                        )}
                        {embeddingDownload && embeddingDownload.status === 'error' && (
                            <div className="mt-4 p-4 bg-red-500/10 border border-red-500/30 rounded-lg">
                                <div className="flex items-start gap-3">
                                    <AlertTriangle className="w-5 h-5 text-red-500 shrink-0 mt-0.5" />
                                    <div className="flex-1">
                                        <p className="text-sm text-red-600 dark:text-red-400 font-medium">{t('settings.memory.downloadFailed')}</p>
                                        {embeddingDownload.error && <p className="text-xs text-muted-foreground mt-1">{embeddingDownload.error}</p>}
                                    </div>
                                </div>
                            </div>
                        )}

                        {/* Rebuild warning and progress */}
                        {needsRebuild && rebuildProgress.status === 'idle' && (
                            <div className="mt-4 p-4 bg-yellow-500/10 border border-yellow-500/30 rounded-lg">
                                <div className="flex items-start gap-3">
                                    <AlertTriangle className="w-5 h-5 text-yellow-500 shrink-0 mt-0.5" />
                                    <div className="flex-1">
                                        <p className="text-sm text-yellow-600 dark:text-yellow-400 font-medium">{t('settings.memory.embeddingModelChanged')}</p>
                                        <p className="text-xs text-muted-foreground mt-1">{t('settings.memory.rebuildRequired')}</p>
                                        <Button
                                            onClick={handleRebuild}
                                            disabled={isStartingRebuild}
                                            variant="outline"
                                            size="sm"
                                            className="mt-3 hover:bg-yellow-500/10 hover:border-yellow-500/50"
                                        >
                                            {isStartingRebuild ? (
                                                <>
                                                    <Loader2 className="w-4 h-4 mr-2 animate-spin" />
                                                    {t('settings.memory.starting')}
                                                </>
                                            ) : (
                                                <>
                                                    <RefreshCw className="w-4 h-4 mr-2" />
                                                    {t('settings.memory.rebuildEmbeddings')}
                                                </>
                                            )}
                                        </Button>
                                    </div>
                                </div>
                            </div>
                        )}

                        {/* Manual rebuild button (escape hatch) - shown when no warning but memories exist */}
                        {!needsRebuild && rebuildProgress.status === 'idle' && stats && stats.total > 0 && (
                            <div className="mt-4 flex items-center justify-between">
                                <p className="text-xs text-muted-foreground">{t('settings.memory.manualRebuildDesc')}</p>
                                <Button onClick={handleRebuild} disabled={isStartingRebuild} variant="outline" size="sm">
                                    {isStartingRebuild ? (
                                        <>
                                            <Loader2 className="w-4 h-4 mr-2 animate-spin" />
                                            {t('settings.memory.starting')}
                                        </>
                                    ) : (
                                        <>
                                            <RefreshCw className="w-4 h-4 mr-2" />
                                            {t('settings.memory.rebuildEmbeddings')}
                                        </>
                                    )}
                                </Button>
                            </div>
                        )}

                        {/* Rebuild in progress */}
                        {rebuildProgress.status === 'rebuilding' && (
                            <div className="mt-4 p-4 bg-primary/5 border border-primary/20 rounded-lg">
                                <div className="flex items-center justify-between mb-2">
                                    <span className="text-sm font-medium text-primary/80">{t('settings.memory.rebuilding')}</span>
                                    <span className="text-xs text-muted-foreground">
                                        {rebuildProgress.current} / {rebuildProgress.total}
                                    </span>
                                </div>
                                <Progress value={(rebuildProgress.current / rebuildProgress.total) * 100} className="h-2" />
                                <div className="flex justify-end mt-2">
                                    <Button onClick={handleCancelRebuild} variant="ghost" size="sm" className="text-muted-foreground hover:text-foreground">
                                        <X className="w-4 h-4 mr-1" />
                                        {t('settings.memory.cancel')}
                                    </Button>
                                </div>
                            </div>
                        )}

                        {/* Rebuild completed */}
                        {rebuildProgress.status === 'completed' && (
                            <div className="mt-4 p-4 bg-emerald-500/5 border border-emerald-500/20 rounded-lg">
                                <div className="flex items-center gap-2">
                                    <Check className="w-5 h-5 text-emerald-600/70 dark:text-emerald-400/70" />
                                    <span className="text-sm text-emerald-700/80 dark:text-emerald-400/80">{t('settings.memory.rebuildCompleted')}</span>
                                </div>
                            </div>
                        )}

                        {/* Rebuild error */}
                        {rebuildProgress.status === 'error' && (
                            <div className="mt-4 p-4 bg-red-500/10 border border-red-500/30 rounded-lg">
                                <div className="flex items-start gap-3">
                                    <AlertTriangle className="w-5 h-5 text-red-500 shrink-0 mt-0.5" />
                                    <div className="flex-1">
                                        <p className="text-sm text-red-600 dark:text-red-400 font-medium">{t('settings.memory.rebuildFailed')}</p>
                                        {rebuildProgress.error && <p className="text-xs text-muted-foreground mt-1">{rebuildProgress.error}</p>}
                                        <Button onClick={handleRebuild} variant="outline" size="sm" className="mt-3">
                                            <RefreshCw className="w-4 h-4 mr-2" />
                                            {t('settings.memory.retry')}
                                        </Button>
                                    </div>
                                </div>
                            </div>
                        )}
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
                            {addMemoryError && (
                                <div className="p-3 rounded-lg border border-red-500/30 bg-red-500/10">
                                    <div className="flex items-start gap-2">
                                        <AlertTriangle className="w-4 h-4 text-red-500 shrink-0 mt-0.5" />
                                        <p className="text-sm text-red-600 dark:text-red-400">{addMemoryError}</p>
                                    </div>
                                </div>
                            )}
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
                                    {isSearching ? <Loader2 className="w-4 h-4 animate-spin" /> : <Search className="w-4 h-4" />}
                                </Button>
                            </div>
                            {searchError && (
                                <div className="p-3 rounded-lg border border-red-500/30 bg-red-500/10">
                                    <div className="flex items-start gap-2">
                                        <AlertTriangle className="w-4 h-4 text-red-500 shrink-0 mt-0.5" />
                                        <p className="text-sm text-red-600 dark:text-red-400">{searchError}</p>
                                    </div>
                                </div>
                            )}
                            {rewrittenQuery && (
                                <div className="p-3 rounded-lg border border-border/40 bg-muted/30">
                                    <p className="text-xs text-muted-foreground">
                                        <span className="font-medium">{t('settings.memory.rewrittenAs')}</span>{' '}
                                        <span className="italic">"{rewrittenQuery}"</span>
                                    </p>
                                </div>
                            )}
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
                            <>
                                <div ref={memoryListRef} className="max-h-[400px] overflow-y-auto">
                                    <div
                                        style={{
                                            height: `${memoryVirtualizer.getTotalSize()}px`,
                                            width: '100%',
                                            position: 'relative',
                                        }}
                                    >
                                        {memoryVirtualizer.getVirtualItems().map(virtualRow => {
                                            const memory = memories[virtualRow.index];
                                            return (
                                                <div
                                                    key={memory.id}
                                                    data-index={virtualRow.index}
                                                    ref={memoryVirtualizer.measureElement}
                                                    style={{
                                                        position: 'absolute',
                                                        top: 0,
                                                        left: 0,
                                                        width: '100%',
                                                        transform: `translateY(${virtualRow.start}px)`,
                                                    }}
                                                >
                                                    <div className="p-4 mb-3 bg-gray-50 dark:bg-gray-800 rounded-lg border border-gray-200 dark:border-gray-700">
                                                        {editingMemoryId === memory.id ? (
                                                            <div className="space-y-3">
                                                                <Textarea
                                                                    value={editingContent}
                                                                    onChange={e => setEditingContent(e.target.value)}
                                                                    className="min-h-[80px]"
                                                                />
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
                                                                        {memory.metadata.source === 'auto'
                                                                            ? t('settings.memory.auto')
                                                                            : t('settings.memory.manual')}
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
                                                                        <span>
                                                                            {t('settings.memory.accessedTimes', { count: memory.metadata.accessCount })}
                                                                        </span>
                                                                    )}
                                                                    {(memory.threadId || memory.messageId) && (
                                                                        <Tooltip>
                                                                            <TooltipTrigger asChild>
                                                                                <span className="flex items-center gap-1 px-2 py-0.5 rounded border border-border/60 text-muted-foreground cursor-help">
                                                                                    <MessageSquare className="w-3 h-3" />
                                                                                    {t('settings.memory.fromChat')}
                                                                                    {memory.threadId && (
                                                                                        <span className="font-mono text-[10px] opacity-70">
                                                                                            #{memory.threadId.slice(-6)}
                                                                                        </span>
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
                                                                                                onClick={() =>
                                                                                                    memory.threadId && navigateToThread(memory.threadId)
                                                                                                }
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
                                                </div>
                                            );
                                        })}
                                    </div>
                                </div>
                                {totalMemories > PAGE_SIZE && (
                                    <MemoryPagination
                                        currentPage={currentPage}
                                        totalMemories={totalMemories}
                                        pageSize={PAGE_SIZE}
                                        onPageChange={newPage => {
                                            setCurrentPage(newPage);
                                            fetchMemories(false, newPage);
                                        }}
                                    />
                                )}
                            </>
                        )}
                    </Card>
                </>
            )}

            {/* Embedding Model Change Confirmation Dialog */}
            <AlertDialog open={showEmbeddingChangeDialog} onOpenChange={setShowEmbeddingChangeDialog}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{t('settings.memory.confirmEmbeddingChange')}</AlertDialogTitle>
                        <AlertDialogDescription>{t('settings.memory.confirmEmbeddingChangeDesc')}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel onClick={cancelEmbeddingModelChange}>{t('common.cancel')}</AlertDialogCancel>
                        <AlertDialogAction onClick={confirmEmbeddingModelChange}>{t('common.confirm')}</AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    );
}

function MemoryPagination({
    currentPage,
    totalMemories,
    pageSize,
    onPageChange,
}: {
    currentPage: number;
    totalMemories: number;
    pageSize: number;
    onPageChange: (page: number) => void;
}) {
    const totalPages = Math.ceil(totalMemories / pageSize);
    const rangeStart = currentPage * pageSize + 1;
    const rangeEnd = Math.min((currentPage + 1) * pageSize, totalMemories);

    return (
        <div className="flex items-center justify-between pt-4 px-1">
            <span className="text-xs text-muted-foreground">
                {rangeStart}-{rangeEnd} of {totalMemories}
            </span>
            <div className="flex gap-1">
                <Button variant="outline" size="sm" disabled={currentPage === 0} onClick={() => onPageChange(currentPage - 1)}>
                    ←
                </Button>
                <span className="flex items-center px-3 text-sm text-muted-foreground">
                    {currentPage + 1} / {totalPages}
                </span>
                <Button variant="outline" size="sm" disabled={currentPage + 1 >= totalPages} onClick={() => onPageChange(currentPage + 1)}>
                    →
                </Button>
            </div>
        </div>
    );
}
