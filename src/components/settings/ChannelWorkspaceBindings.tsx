import { useState } from 'react';
import i18n from '@/lib/i18n';
import useSWR from 'swr';
import { Card } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Button } from '@/components/ui/button';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { useWorkspaces } from '@/hooks/useWorkspaces';
import { FolderGit2, Plus, Trash2, ChevronsUpDown, Check } from 'lucide-react';
import { cn } from '@/lib/utils';

interface KnownChannel {
    externalChatId: string;
    label: string;
    lastActive: string;
}

interface ChannelWorkspaceBindingsProps {
    platform: 'telegram' | 'discord' | 'feishu' | 'lark' | 'weixin';
    bindings: Record<string, string>;
    onChange: (map: Record<string, string>) => void;
    channelLabel: string;
    channelPlaceholder: string;
}

async function fetchChannels(platform: string): Promise<KnownChannel[]> {
    // Use apiClient's base URL discovery
    const info = await window.apiServer?.getInfo();
    if (!info?.baseURL) return [];
    const resp = await fetch(`${info.baseURL}/api/channels/${platform}`);
    if (!resp.ok) return [];
    const data = await resp.json();
    return data.channels || [];
}

export function ChannelWorkspaceBindings({ platform, bindings, onChange, channelLabel, channelPlaceholder }: ChannelWorkspaceBindingsProps) {
    const [channelIdInput, setChannelIdInput] = useState('');
    const [selectedWorkspaceId, setSelectedWorkspaceId] = useState('');
    const [channelOpen, setChannelOpen] = useState(false);
    const { workspaces } = useWorkspaces();

    const { data: knownChannels } = useSWR<KnownChannel[]>(['known-channels', platform], () => fetchChannels(platform), {
        revalidateOnFocus: false,
        dedupingInterval: 10000,
    });

    // Filter out channels that already have a binding
    const availableChannels = (knownChannels || []).filter(ch => !bindings[ch.externalChatId]);

    const addBinding = () => {
        const id = channelIdInput.trim();
        if (id && selectedWorkspaceId && !bindings[id]) {
            onChange({ ...bindings, [id]: selectedWorkspaceId });
            setChannelIdInput('');
            setSelectedWorkspaceId('');
        }
    };

    const removeBinding = (channelId: string) => {
        const next = { ...bindings };
        delete next[channelId];
        onChange(next);
    };

    const entries = Object.entries(bindings);

    // Find the display label for a channel ID
    const getChannelLabel = (chatId: string): string => {
        const known = knownChannels?.find(ch => ch.externalChatId === chatId);
        if (known && known.label !== chatId) return `${known.label} (${chatId})`;
        return chatId;
    };

    return (
        <Card className="p-6 space-y-4">
            <div className="flex items-center gap-2">
                <FolderGit2 size={18} className="text-muted-foreground" />
                <h3 className="text-lg font-medium">{i18n.t('settings.channelBindings.title')}</h3>
            </div>
            <p className="text-xs text-muted-foreground">{i18n.t('settings.channelBindings.desc')}</p>

            {/* Add binding */}
            <div className="flex items-end gap-2">
                <div className="flex-1 space-y-1">
                    <Label className="text-xs">{channelLabel}</Label>
                    {availableChannels.length > 0 ? (
                        <Popover open={channelOpen} onOpenChange={setChannelOpen}>
                            <PopoverTrigger asChild>
                                <Button variant="outline" role="combobox" aria-expanded={channelOpen} className="w-full h-9 justify-between font-mono text-sm">
                                    {channelIdInput ? getChannelLabel(channelIdInput) : <span className="text-muted-foreground">{channelPlaceholder}</span>}
                                    <ChevronsUpDown className="ml-2 h-4 w-4 shrink-0 opacity-50" />
                                </Button>
                            </PopoverTrigger>
                            <PopoverContent className="w-[--radix-popover-trigger-width] p-0" align="start">
                                <Command>
                                    <CommandInput placeholder={i18n.t('settings.channelBindings.searchChannel', { label: channelLabel.toLowerCase() })} />
                                    <CommandList>
                                        <CommandEmpty>{i18n.t('settings.channelBindings.noChannelsFound')}</CommandEmpty>
                                        <CommandGroup>
                                            {availableChannels.map(ch => (
                                                <CommandItem
                                                    key={ch.externalChatId}
                                                    value={`${ch.label} ${ch.externalChatId}`}
                                                    onSelect={() => {
                                                        setChannelIdInput(ch.externalChatId);
                                                        setChannelOpen(false);
                                                    }}
                                                >
                                                    <Check className={cn('mr-2 h-4 w-4', channelIdInput === ch.externalChatId ? 'opacity-100' : 'opacity-0')} />
                                                    <span className="truncate">{ch.label}</span>
                                                    {ch.label !== ch.externalChatId && (
                                                        <span className="ml-auto text-xs text-muted-foreground font-mono">{ch.externalChatId}</span>
                                                    )}
                                                </CommandItem>
                                            ))}
                                        </CommandGroup>
                                    </CommandList>
                                </Command>
                                <div className="border-t p-2">
                                    <Input
                                        value={channelIdInput}
                                        onChange={e => setChannelIdInput(e.target.value)}
                                        placeholder={i18n.t('settings.channelBindings.typeIdManually')}
                                        className="font-mono text-sm h-8"
                                    />
                                </div>
                            </PopoverContent>
                        </Popover>
                    ) : (
                        <Input
                            value={channelIdInput}
                            onChange={e => setChannelIdInput(e.target.value)}
                            placeholder={channelPlaceholder}
                            className="font-mono text-sm h-9"
                        />
                    )}
                </div>
                <div className="flex-1 space-y-1">
                    <Label className="text-xs">{i18n.t('settings.channelBindings.workspace')}</Label>
                    <Select value={selectedWorkspaceId} onValueChange={setSelectedWorkspaceId}>
                        <SelectTrigger className="h-9 text-sm">
                            <SelectValue placeholder={i18n.t('settings.channelBindings.selectWorkspace')} />
                        </SelectTrigger>
                        <SelectContent>
                            {workspaces
                                .filter(w => !w.isTemporary)
                                .map(w => (
                                    <SelectItem key={w.id} value={w.id}>
                                        {w.name}
                                    </SelectItem>
                                ))}
                        </SelectContent>
                    </Select>
                </div>
                <Button size="sm" variant="outline" onClick={addBinding} disabled={!channelIdInput.trim() || !selectedWorkspaceId} className="h-9">
                    <Plus size={14} className="mr-1" />
                    {i18n.t('common.add')}
                </Button>
            </div>

            {/* Existing bindings */}
            {entries.length > 0 && (
                <div className="space-y-2">
                    {entries.map(([channelId, workspaceId]) => {
                        const workspace = workspaces.find(w => w.id === workspaceId);
                        return (
                            <div key={channelId} className="flex items-center gap-2 rounded-md border px-3 py-2">
                                <span className="text-xs flex-1 text-left truncate">{getChannelLabel(channelId)}</span>
                                <span className="text-xs text-muted-foreground mx-1">&rarr;</span>
                                <span className="text-xs flex-1 text-left truncate">{workspace?.name || workspaceId}</span>
                                <Button
                                    size="icon"
                                    variant="ghost"
                                    className="h-6 w-6 text-muted-foreground hover:text-destructive"
                                    onClick={() => removeBinding(channelId)}
                                >
                                    <Trash2 size={14} />
                                </Button>
                            </div>
                        );
                    })}
                </div>
            )}
        </Card>
    );
}
