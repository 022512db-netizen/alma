import { useState, useEffect, useCallback, useRef } from 'react';
import i18n from '@/lib/i18n';
import { useVirtualizer } from '@tanstack/react-virtual';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Label } from '@/components/ui/label';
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
import { Trash2, Plus, Search, ChevronDown, ChevronRight, Upload, X, Users, Send, MessageCircle } from 'lucide-react';

interface PersonProfile {
    name: string;
    content: string;
    frontmatter: {
        telegram_id?: string;
        discord_id?: string;
        discord_username?: string;
        feishu_id?: string;
        username?: string;
    };
    hasAvatar: boolean;
}

// eslint-disable-next-line @typescript-eslint/no-unused-vars
export function PeopleSettings(_props: { settings?: unknown; onUpdate?: unknown }) {
    const [people, setPeople] = useState<PersonProfile[]>([]);
    const [loading, setLoading] = useState(true);
    const [searchQuery, setSearchQuery] = useState('');
    const [expandedPerson, setExpandedPerson] = useState<string | null>(null);
    const [editingPerson, setEditingPerson] = useState<PersonProfile | null>(null);
    const [isNew, setIsNew] = useState(false);
    const [deleteTarget, setDeleteTarget] = useState<string | null>(null);
    const [baseURL, setBaseURL] = useState<string | null>(null);

    useEffect(() => {
        const init = async () => {
            if (typeof window !== 'undefined' && window.apiServer) {
                const info = await window.apiServer.getInfo();
                setBaseURL(info.baseURL);
            }
        };
        init();
    }, []);

    const fetchPeople = useCallback(async () => {
        if (!baseURL) return;
        try {
            const res = await fetch(`${baseURL}/api/people`);
            if (res.ok) setPeople(await res.json());
        } catch (e) {
            console.error('Failed to fetch people:', e);
        } finally {
            setLoading(false);
        }
    }, [baseURL]);

    useEffect(() => {
        if (baseURL) fetchPeople();
    }, [baseURL, fetchPeople]);

    const savePerson = async () => {
        if (!baseURL || !editingPerson) return;
        const { name, content, frontmatter } = editingPerson;
        if (!name.trim()) return;
        try {
            await fetch(`${baseURL}/api/people/${encodeURIComponent(name)}`, {
                method: 'PUT',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ content, frontmatter }),
            });
            setEditingPerson(null);
            setIsNew(false);
            setExpandedPerson(name);
            fetchPeople();
        } catch (e) {
            console.error('Failed to save person:', e);
        }
    };

    const deletePerson = async (name: string) => {
        if (!baseURL) return;
        try {
            await fetch(`${baseURL}/api/people/${encodeURIComponent(name)}`, { method: 'DELETE' });
            setDeleteTarget(null);
            if (expandedPerson === name) setExpandedPerson(null);
            if (editingPerson?.name === name) {
                setEditingPerson(null);
                setIsNew(false);
            }
            fetchPeople();
        } catch (e) {
            console.error('Failed to delete person:', e);
        }
    };

    const handleAvatarUpload = async (name: string, file: File) => {
        if (!baseURL) return;
        const reader = new FileReader();
        reader.onload = async () => {
            try {
                await fetch(`${baseURL}/api/people/${encodeURIComponent(name)}/avatar`, {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ data: reader.result }),
                });
                fetchPeople();
            } catch (e) {
                console.error('Failed to upload avatar:', e);
            }
        };
        reader.readAsDataURL(file);
    };

    const handleDeleteAvatar = async (name: string) => {
        if (!baseURL) return;
        try {
            await fetch(`${baseURL}/api/people/${encodeURIComponent(name)}/avatar`, { method: 'DELETE' });
            fetchPeople();
        } catch (e) {
            console.error('Failed to delete avatar:', e);
        }
    };

    const startNew = () => {
        setEditingPerson({ name: '', content: '', frontmatter: {}, hasAvatar: false });
        setIsNew(true);
        setExpandedPerson(null);
    };

    const startEdit = (person: PersonProfile) => {
        setEditingPerson({ ...person, frontmatter: { ...person.frontmatter } });
        setIsNew(false);
    };

    const filtered = people.filter(p => p.name.toLowerCase().includes(searchQuery.toLowerCase()));

    return (
        <div className="space-y-6">
            {/* Header */}
            <Card className="p-5">
                <div className="flex items-center gap-3 mb-2">
                    <Users size={20} className="text-muted-foreground" />
                    <h3 className="text-lg font-medium">{i18n.t('settings.people.title')}</h3>
                </div>
                <p className="text-xs text-muted-foreground mb-4">{i18n.t('settings.people.description')}</p>

                <div className="flex gap-2">
                    <div className="relative flex-1">
                        <Search size={16} className="absolute left-3 top-1/2 -translate-y-1/2 text-muted-foreground" />
                        <Input
                            value={searchQuery}
                            onChange={e => setSearchQuery(e.target.value)}
                            placeholder={i18n.t('settings.people.searchPlaceholder')}
                            className="pl-9"
                        />
                    </div>
                    <Button onClick={startNew} size="sm">
                        <Plus size={16} className="mr-1" /> {i18n.t('settings.people.addPerson')}
                    </Button>
                </div>
            </Card>

            {/* New person form */}
            {isNew && editingPerson && (
                <Card className="p-5 border-primary/30">
                    <h4 className="text-sm font-medium mb-4">{i18n.t('settings.people.newPerson')}</h4>
                    <PersonForm
                        person={editingPerson}
                        onChange={setEditingPerson}
                        isNew={true}
                        onSave={savePerson}
                        onCancel={() => {
                            setEditingPerson(null);
                            setIsNew(false);
                        }}
                    />
                </Card>
            )}

            {/* People list */}
            <Card className="p-5">
                {loading ? (
                    <div className="text-center py-8 text-muted-foreground">{i18n.t('settings.people.loading')}</div>
                ) : filtered.length === 0 ? (
                    <div className="text-center py-8">
                        <Users className="w-12 h-12 mx-auto text-gray-300 dark:text-gray-600 mb-3" />
                        <p className="text-muted-foreground">{searchQuery ? i18n.t('settings.people.noSearchMatch') : i18n.t('settings.people.noPeopleYet')}</p>
                    </div>
                ) : (
                    <VirtualizedPeopleList
                        filtered={filtered}
                        expandedPerson={expandedPerson}
                        setExpandedPerson={setExpandedPerson}
                        editingPerson={editingPerson}
                        setEditingPerson={setEditingPerson}
                        isNew={isNew}
                        savePerson={savePerson}
                        startEdit={startEdit}
                        setDeleteTarget={setDeleteTarget}
                        handleAvatarUpload={handleAvatarUpload}
                        handleDeleteAvatar={handleDeleteAvatar}
                        baseURL={baseURL}
                    />
                )}
            </Card>

            {/* Delete confirmation */}
            <AlertDialog
                open={!!deleteTarget}
                onOpenChange={open => {
                    if (!open) setDeleteTarget(null);
                }}
            >
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{i18n.t('settings.people.deletePersonTitle')}</AlertDialogTitle>
                        <AlertDialogDescription>{i18n.t('settings.people.deletePersonDescription', { name: deleteTarget })}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>{i18n.t('settings.people.cancel')}</AlertDialogCancel>
                        <AlertDialogAction onClick={() => deleteTarget && deletePerson(deleteTarget)}>{i18n.t('settings.people.delete')}</AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    );
}

// --- Virtualized list sub-component ---

function VirtualizedPeopleList({
    filtered,
    expandedPerson,
    setExpandedPerson,
    editingPerson,
    setEditingPerson,
    isNew,
    savePerson,
    startEdit,
    setDeleteTarget,
    handleAvatarUpload,
    handleDeleteAvatar,
    baseURL,
}: {
    filtered: PersonProfile[];
    expandedPerson: string | null;
    setExpandedPerson: (name: string | null) => void;
    editingPerson: PersonProfile | null;
    setEditingPerson: (p: PersonProfile | null) => void;
    isNew: boolean;
    savePerson: () => void;
    startEdit: (p: PersonProfile) => void;
    setDeleteTarget: (name: string | null) => void;
    handleAvatarUpload: (name: string, file: File) => void;
    handleDeleteAvatar: (name: string) => void;
    baseURL: string | null;
}) {
    const parentRef = useRef<HTMLDivElement>(null);

    const virtualizer = useVirtualizer({
        count: filtered.length,
        getScrollElement: () => parentRef.current,
        estimateSize: index => {
            const person = filtered[index];
            // Expanded rows are taller
            if (expandedPerson === person?.name) return 400;
            return 56; // collapsed row height
        },
        overscan: 10,
    });

    // Re-measure when expanded person changes
    useEffect(() => {
        virtualizer.measure();
    }, [expandedPerson, editingPerson, virtualizer]);

    const PlatformBadgesInline = ({ fm }: { fm: PersonProfile['frontmatter'] }) => (
        <div className="flex gap-1.5 flex-wrap">
            {fm.telegram_id && (
                <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] bg-blue-500/10 text-blue-600 dark:text-blue-400 border border-blue-500/20">
                    <Send size={10} /> TG
                </span>
            )}
            {(fm.discord_id || fm.discord_username) && (
                <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] bg-indigo-500/10 text-indigo-600 dark:text-indigo-400 border border-indigo-500/20">
                    <MessageCircle size={10} /> Discord
                </span>
            )}
            {fm.feishu_id && (
                <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] bg-green-500/10 text-green-600 dark:text-green-400 border border-green-500/20">
                    <MessageCircle size={10} /> Feishu
                </span>
            )}
            {fm.username && (
                <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] bg-gray-500/10 text-gray-600 dark:text-gray-400 border border-gray-500/20">
                    @{fm.username}
                </span>
            )}
        </div>
    );

    const AvatarThumb = ({ person }: { person: PersonProfile }) => (
        <div className="w-9 h-9 rounded-full bg-muted flex items-center justify-center overflow-hidden shrink-0">
            {person.hasAvatar && baseURL ? (
                <img
                    src={`${baseURL}/api/people/${encodeURIComponent(person.name)}/avatar?t=${Date.now()}`}
                    alt={person.name}
                    className="w-full h-full object-cover"
                    loading="lazy"
                    onError={e => {
                        (e.target as HTMLImageElement).style.display = 'none';
                    }}
                />
            ) : (
                <span className="text-sm font-medium text-muted-foreground">{person.name.charAt(0).toUpperCase()}</span>
            )}
        </div>
    );

    return (
        <div ref={parentRef} className="max-h-[600px] overflow-auto">
            <div
                style={{
                    height: `${virtualizer.getTotalSize()}px`,
                    width: '100%',
                    position: 'relative',
                }}
            >
                {virtualizer.getVirtualItems().map(virtualRow => {
                    const person = filtered[virtualRow.index];
                    if (!person) return null;
                    const isExpanded = expandedPerson === person.name;
                    const isEditing = editingPerson?.name === person.name && !isNew;

                    return (
                        <div
                            key={person.name}
                            data-index={virtualRow.index}
                            ref={virtualizer.measureElement}
                            style={{
                                position: 'absolute',
                                top: 0,
                                left: 0,
                                width: '100%',
                                transform: `translateY(${virtualRow.start}px)`,
                            }}
                        >
                            <div className="border rounded-lg overflow-hidden mb-2">
                                <button
                                    className="w-full flex items-center gap-3 px-4 py-3 text-left hover:bg-muted/50 transition-colors"
                                    onClick={() => {
                                        setExpandedPerson(isExpanded ? null : person.name);
                                        if (isEditing) setEditingPerson(null);
                                    }}
                                >
                                    {isExpanded ? (
                                        <ChevronDown size={16} className="text-muted-foreground shrink-0" />
                                    ) : (
                                        <ChevronRight size={16} className="text-muted-foreground shrink-0" />
                                    )}
                                    <AvatarThumb person={person} />
                                    <div className="flex-1 min-w-0">
                                        <div className="font-medium text-sm">{person.name}</div>
                                        <PlatformBadgesInline fm={person.frontmatter} />
                                    </div>
                                </button>

                                {isExpanded && (
                                    <div className="px-4 pb-4 border-t">
                                        {isEditing ? (
                                            <div className="pt-4">
                                                <PersonForm
                                                    person={editingPerson!}
                                                    onChange={setEditingPerson}
                                                    isNew={false}
                                                    onSave={savePerson}
                                                    onCancel={() => setEditingPerson(null)}
                                                    onAvatarUpload={file => handleAvatarUpload(person.name, file)}
                                                    onAvatarDelete={() => handleDeleteAvatar(person.name)}
                                                    hasAvatar={person.hasAvatar}
                                                />
                                            </div>
                                        ) : (
                                            <div className="pt-4 space-y-3">
                                                <div className="grid grid-cols-2 gap-2 text-sm">
                                                    {person.frontmatter.telegram_id && (
                                                        <div>
                                                            <span className="text-muted-foreground">{i18n.t('settings.people.telegramId')}:</span>{' '}
                                                            <span className="font-mono">{person.frontmatter.telegram_id}</span>
                                                        </div>
                                                    )}
                                                    {person.frontmatter.discord_id && (
                                                        <div>
                                                            <span className="text-muted-foreground">{i18n.t('settings.people.discordId')}:</span>{' '}
                                                            <span className="font-mono">{person.frontmatter.discord_id}</span>
                                                        </div>
                                                    )}
                                                    {person.frontmatter.discord_username && (
                                                        <div>
                                                            <span className="text-muted-foreground">{i18n.t('settings.people.discordUsername')}:</span>{' '}
                                                            <span className="font-mono">{person.frontmatter.discord_username}</span>
                                                        </div>
                                                    )}
                                                    {person.frontmatter.feishu_id && (
                                                        <div>
                                                            <span className="text-muted-foreground">{i18n.t('settings.people.feishuId')}:</span>{' '}
                                                            <span className="font-mono">{person.frontmatter.feishu_id}</span>
                                                        </div>
                                                    )}
                                                    {person.frontmatter.username && (
                                                        <div>
                                                            <span className="text-muted-foreground">{i18n.t('settings.people.username')}:</span>{' '}
                                                            <span className="font-mono">{person.frontmatter.username}</span>
                                                        </div>
                                                    )}
                                                </div>
                                                {person.content && (
                                                    <div className="text-sm whitespace-pre-wrap bg-muted/30 rounded-md p-3">{person.content}</div>
                                                )}
                                                <div className="flex gap-2 pt-2">
                                                    <Button size="sm" variant="outline" onClick={() => startEdit(person)}>
                                                        {i18n.t('settings.people.edit')}
                                                    </Button>
                                                    <Button
                                                        size="sm"
                                                        variant="outline"
                                                        className="text-destructive hover:text-destructive"
                                                        onClick={() => setDeleteTarget(person.name)}
                                                    >
                                                        <Trash2 size={14} className="mr-1" /> {i18n.t('settings.people.delete')}
                                                    </Button>
                                                </div>
                                            </div>
                                        )}
                                    </div>
                                )}
                            </div>
                        </div>
                    );
                })}
            </div>
        </div>
    );
}

// --- Edit form sub-component ---

function PersonForm({
    person,
    onChange,
    isNew,
    onSave,
    onCancel,
    onAvatarUpload,
    onAvatarDelete,
    hasAvatar,
}: {
    person: PersonProfile;
    onChange: (p: PersonProfile) => void;
    isNew: boolean;
    onSave: () => void;
    onCancel: () => void;
    onAvatarUpload?: (file: File) => void;
    onAvatarDelete?: () => void;
    hasAvatar?: boolean;
}) {
    const updateFM = (key: string, value: string) => {
        onChange({ ...person, frontmatter: { ...person.frontmatter, [key]: value } });
    };

    return (
        <div className="space-y-4">
            <div className="space-y-2">
                <Label className="text-sm">{i18n.t('settings.people.name')}</Label>
                <Input
                    value={person.name}
                    onChange={e => onChange({ ...person, name: e.target.value })}
                    placeholder={i18n.t('settings.people.namePlaceholder')}
                    disabled={!isNew}
                    className="font-mono text-sm"
                />
            </div>

            <div className="grid grid-cols-2 gap-4">
                <div className="space-y-2">
                    <Label className="text-sm">{i18n.t('settings.people.telegramId')}</Label>
                    <Input
                        value={person.frontmatter.telegram_id || ''}
                        onChange={e => updateFM('telegram_id', e.target.value)}
                        placeholder={i18n.t('settings.people.telegramIdPlaceholder')}
                        className="font-mono text-sm"
                    />
                </div>
                <div className="space-y-2">
                    <Label className="text-sm">{i18n.t('settings.people.discordId')}</Label>
                    <Input
                        value={person.frontmatter.discord_id || ''}
                        onChange={e => updateFM('discord_id', e.target.value)}
                        placeholder={i18n.t('settings.people.discordIdPlaceholder')}
                        className="font-mono text-sm"
                    />
                </div>
                <div className="space-y-2">
                    <Label className="text-sm">{i18n.t('settings.people.discordUsername')}</Label>
                    <Input
                        value={person.frontmatter.discord_username || ''}
                        onChange={e => updateFM('discord_username', e.target.value)}
                        placeholder={i18n.t('settings.people.discordUsernamePlaceholder')}
                        className="font-mono text-sm"
                    />
                </div>
                <div className="space-y-2">
                    <Label className="text-sm">{i18n.t('settings.people.feishuId')}</Label>
                    <Input
                        value={person.frontmatter.feishu_id || ''}
                        onChange={e => updateFM('feishu_id', e.target.value)}
                        placeholder={i18n.t('settings.people.feishuIdPlaceholder')}
                        className="font-mono text-sm"
                    />
                </div>
                <div className="space-y-2">
                    <Label className="text-sm">{i18n.t('settings.people.username')}</Label>
                    <Input
                        value={person.frontmatter.username || ''}
                        onChange={e => updateFM('username', e.target.value)}
                        placeholder={i18n.t('settings.people.usernamePlaceholder')}
                        className="font-mono text-sm"
                    />
                </div>
            </div>

            <div className="space-y-2">
                <Label className="text-sm">{i18n.t('settings.people.profileContent')}</Label>
                <Textarea
                    value={person.content}
                    onChange={e => onChange({ ...person, content: e.target.value })}
                    placeholder={i18n.t('settings.people.profileContentPlaceholder')}
                    className="min-h-[120px] font-mono text-sm"
                />
            </div>

            {/* Avatar upload (only for existing people) */}
            {!isNew && onAvatarUpload && (
                <div className="space-y-2">
                    <Label className="text-sm">{i18n.t('settings.people.avatar')}</Label>
                    <div className="flex items-center gap-3">
                        <label className="cursor-pointer">
                            <input
                                type="file"
                                accept="image/*"
                                className="hidden"
                                onChange={e => {
                                    const file = e.target.files?.[0];
                                    if (file) onAvatarUpload(file);
                                    e.target.value = '';
                                }}
                            />
                            <span className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md border text-sm hover:bg-muted transition-colors">
                                <Upload size={14} /> {i18n.t('settings.people.uploadImage')}
                            </span>
                        </label>
                        {hasAvatar && onAvatarDelete && (
                            <Button size="sm" variant="ghost" className="text-destructive" onClick={onAvatarDelete}>
                                <X size={14} className="mr-1" /> {i18n.t('settings.people.removeAvatar')}
                            </Button>
                        )}
                    </div>
                </div>
            )}

            <div className="flex gap-2 pt-2">
                <Button size="sm" onClick={onSave} disabled={!person.name.trim()}>
                    {isNew ? i18n.t('settings.people.create') : i18n.t('settings.people.save')}
                </Button>
                <Button size="sm" variant="ghost" onClick={onCancel}>
                    {i18n.t('settings.people.cancel')}
                </Button>
            </div>
        </div>
    );
}
