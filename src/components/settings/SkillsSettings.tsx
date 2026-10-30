import { useState, useRef, useEffect, useCallback, useMemo } from 'react';
import { useSkills, useSkillsPath, useI18n } from '@/hooks';
import { skillsApiClient } from '@/services/skillsApiClient';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { Switch } from '@/components/ui/switch';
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
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { Sparkles, Trash2, RefreshCw, FolderOpen, Loader2, ChevronDown, User, FolderGit2, Terminal, Store, Search, Package } from 'lucide-react';
import { Slider } from '@/components/ui/slider';
import { Label } from '@/components/ui/label';
import { Checkbox } from '@/components/ui/checkbox';
import type { Skill } from '@/types/skill';
import type { AppSettings } from '@/types';
import { PathChip } from './PathChip';

type SkillFolder = keyof NonNullable<AppSettings['skillFolders']>;

const SKILL_FOLDERS: { folder: SkillFolder; labelKey: string; label: string; path: string }[] = [
    { folder: 'claudeCode', labelKey: 'settings.skills.claudeCodeSkills', label: 'Claude Code Skills', path: '~/.claude/skills' },
    { folder: 'codex', labelKey: 'settings.skills.codexSkills', label: 'Codex CLI', path: '~/.codex/skills' },
    { folder: 'agents', labelKey: 'settings.skills.agentsSkills', label: 'Agent Skills', path: '~/.agents/skills' },
    { folder: 'claudePlugins', labelKey: 'settings.skills.marketplaceSkills', label: 'Marketplace Skills', path: '~/.claude/plugins' },
];

interface SkillsSettingsProps {
    settings?: AppSettings;
    onUpdate?: (updates: Partial<AppSettings>) => void;
}

export function SkillsSettings({ settings, onUpdate }: SkillsSettingsProps) {
    const { t } = useI18n();
    const {
        skills,
        bundledSkills,
        personalSkills,
        claudeCodeSkills,
        codexSkills,
        agentsSkills,
        marketplaceSkills,
        projectSkills,
        isLoading,
        isRefreshing,
        toggleSkill,
        deleteSkill,
        refreshSkills,
    } = useSkills();
    const { skillsPath } = useSkillsPath();

    const [skillToDelete, setSkillToDelete] = useState<Skill | null>(null);
    const [isDeleting, setIsDeleting] = useState(false);
    const [expandedSkill, setExpandedSkill] = useState<string | null>(null);
    const [skillContentCache, setSkillContentCache] = useState<Record<string, string>>({});
    const [loadingContent, setLoadingContent] = useState<string | null>(null);
    const [searchQuery, setSearchQuery] = useState('');
    const searchInputRef = useRef<HTMLInputElement>(null);

    // Lazy-load skill content when expanded
    useEffect(() => {
        if (!expandedSkill || skillContentCache[expandedSkill]) return;
        setLoadingContent(expandedSkill);
        skillsApiClient
            .getSkill(expandedSkill)
            .then(skill => {
                setSkillContentCache(prev => ({ ...prev, [expandedSkill]: skill.content || '' }));
            })
            .catch(() => {
                setSkillContentCache(prev => ({ ...prev, [expandedSkill]: '(Failed to load content)' }));
            })
            .finally(() => {
                setLoadingContent(prev => (prev === expandedSkill ? null : prev));
            });
    }, [expandedSkill, skillContentCache]);

    // Keyboard shortcut: "/" or Cmd/Ctrl+F to focus search
    useEffect(() => {
        const handleKeyDown = (e: KeyboardEvent) => {
            const target = e.target as HTMLElement;
            const isInputFocused = target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable;

            if (e.key === '/' && !isInputFocused) {
                e.preventDefault();
                searchInputRef.current?.focus();
            } else if (e.key === 'f' && (e.metaKey || e.ctrlKey)) {
                e.preventDefault();
                searchInputRef.current?.focus();
            }
        };
        window.addEventListener('keydown', handleKeyDown);
        return () => window.removeEventListener('keydown', handleKeyDown);
    }, []);

    const filterSkills = useCallback(
        (skillList: Skill[]) => {
            if (!searchQuery.trim()) return skillList;
            const q = searchQuery.toLowerCase();
            return skillList.filter(s => s.name.toLowerCase().includes(q) || s.description.toLowerCase().includes(q) || s.path.toLowerCase().includes(q));
        },
        [searchQuery]
    );

    // A folder turned off shows no skills right away; the list reloads without it once saved.
    const skillFolders = settings?.skillFolders;
    const folderOn = useCallback((folder: SkillFolder) => skillFolders?.[folder] !== false, [skillFolders]);
    const filteredBundled = useMemo(() => filterSkills(bundledSkills), [filterSkills, bundledSkills]);
    const filteredPersonal = useMemo(() => filterSkills(personalSkills), [filterSkills, personalSkills]);
    const filteredClaudeCode = useMemo(() => (folderOn('claudeCode') ? filterSkills(claudeCodeSkills) : []), [filterSkills, claudeCodeSkills, folderOn]);
    const filteredCodex = useMemo(() => (folderOn('codex') ? filterSkills(codexSkills) : []), [filterSkills, codexSkills, folderOn]);
    const filteredAgents = useMemo(() => (folderOn('agents') ? filterSkills(agentsSkills) : []), [filterSkills, agentsSkills, folderOn]);
    const filteredMarketplace = useMemo(() => (folderOn('claudePlugins') ? filterSkills(marketplaceSkills) : []), [filterSkills, marketplaceSkills, folderOn]);
    const filteredProject = useMemo(() => filterSkills(projectSkills), [filterSkills, projectSkills]);
    const totalFiltered =
        filteredBundled.length +
        filteredPersonal.length +
        filteredClaudeCode.length +
        filteredCodex.length +
        filteredAgents.length +
        filteredMarketplace.length +
        filteredProject.length;

    const handleDelete = async () => {
        if (!skillToDelete) return;

        setIsDeleting(true);
        try {
            await deleteSkill(skillToDelete.id);
        } catch (err) {
            console.error('Failed to delete skill:', err);
        } finally {
            setIsDeleting(false);
            setSkillToDelete(null);
        }
    };

    const handleOpenSkillsFolder = () => {
        if (skillsPath && window.systemFile?.openExternal) {
            window.systemFile.openExternal(`file://${skillsPath}`);
        }
    };

    const handleRefresh = async () => {
        try {
            await refreshSkills();
        } catch (err) {
            console.error('Failed to refresh skills:', err);
        }
    };

    const renderSkillCard = (skill: Skill) => (
        <Card key={skill.id} className="gap-2 py-3">
            <CardHeader className="pb-0 pt-0">
                <div className="flex items-start justify-between">
                    <div className="space-y-1 flex-1 min-w-0">
                        <CardTitle className="text-sm flex items-center gap-2">
                            <span className="truncate">{skill.name}</span>
                            {skill.license && (
                                <Badge variant="outline" className="text-xs shrink-0">
                                    {skill.license}
                                </Badge>
                            )}
                        </CardTitle>
                        <CardDescription className="text-xs line-clamp-2">{skill.description}</CardDescription>
                    </div>
                    <div className="flex items-center gap-2 ml-2 shrink-0">
                        <Switch checked={skill.enabled} onCheckedChange={checked => toggleSkill(skill.id, checked)} />
                    </div>
                </div>
            </CardHeader>
            <CardContent className="pt-0 pb-0">
                <Collapsible open={expandedSkill === skill.id} onOpenChange={open => setExpandedSkill(open ? skill.id : null)}>
                    <div className="flex items-center justify-between">
                        <CollapsibleTrigger asChild>
                            <Button variant="ghost" size="sm" className="h-6 px-2 text-xs text-muted-foreground">
                                <ChevronDown size={12} className={`mr-1 transition-transform ${expandedSkill === skill.id ? 'rotate-180' : ''}`} />
                                {t('settings.skills.viewContent')}
                            </Button>
                        </CollapsibleTrigger>
                        <div className="flex items-center gap-1">
                            <PathChip path={skill.path} className="max-w-[240px]" />
                            {skill.source === 'personal' && (
                                <Button
                                    variant="ghost"
                                    size="icon"
                                    className="h-6 w-6 text-muted-foreground hover:text-red-500"
                                    onClick={() => setSkillToDelete(skill)}
                                >
                                    <Trash2 size={12} />
                                </Button>
                            )}
                        </div>
                    </div>
                    <CollapsibleContent>
                        <div className="mt-2 p-3 bg-muted/50 rounded text-xs font-mono whitespace-pre-wrap max-h-[200px] overflow-auto">
                            {loadingContent === skill.id ? (
                                <Loader2 className="h-4 w-4 animate-spin text-muted-foreground" />
                            ) : (
                                (skillContentCache[skill.id] ?? skill.content ?? '')
                            )}
                        </div>
                    </CollapsibleContent>
                </Collapsible>
            </CardContent>
        </Card>
    );

    if (isLoading) {
        return (
            <div className="flex items-center justify-center py-12">
                <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
            </div>
        );
    }

    const skillExtractionEnabled = settings?.skillExtraction?.enabled ?? true;
    const skillExtractionMinToolCalls = settings?.skillExtraction?.minToolCalls ?? 5;

    const handleSkillExtractionUpdate = (field: string, value: boolean | number) => {
        if (!onUpdate) return;
        onUpdate({
            skillExtraction: {
                ...settings?.skillExtraction,
                enabled: settings?.skillExtraction?.enabled ?? true,
                minToolCalls: settings?.skillExtraction?.minToolCalls ?? 5,
                [field]: value,
            },
        });
    };

    return (
        <div className="space-y-4">
            {/* Auto Skill Extraction Settings */}
            {settings && onUpdate && (
                <Card id="skill-extraction" className="mr-4">
                    <CardHeader className="pb-3">
                        <div className="flex items-center justify-between">
                            <div className="space-y-1">
                                <CardTitle className="text-sm">{t('settings.skills.extraction.title')}</CardTitle>
                                <CardDescription className="text-xs">{t('settings.skills.extraction.description')}</CardDescription>
                            </div>
                            <Checkbox checked={skillExtractionEnabled} onCheckedChange={checked => handleSkillExtractionUpdate('enabled', !!checked)} />
                        </div>
                    </CardHeader>
                    {skillExtractionEnabled && (
                        <CardContent className="pt-0 space-y-4">
                            <div className="space-y-2">
                                <div className="flex items-center justify-between">
                                    <Label className="text-xs text-muted-foreground">{t('settings.skills.extraction.minToolCalls')}</Label>
                                    <span className="text-xs font-medium tabular-nums">{skillExtractionMinToolCalls}</span>
                                </div>
                                <Slider
                                    min={3}
                                    max={15}
                                    step={1}
                                    value={[skillExtractionMinToolCalls]}
                                    onValueChange={value => handleSkillExtractionUpdate('minToolCalls', value[0])}
                                />
                                <p className="text-[11px] text-muted-foreground">{t('settings.skills.extraction.minToolCallsHint')}</p>
                            </div>
                        </CardContent>
                    )}
                </Card>
            )}

            {/* Other tools' skill folders */}
            {settings && onUpdate && (
                <Card id="skill-folders" className="mr-4">
                    <CardHeader className="pb-3">
                        <CardTitle className="text-sm">{t('settings.skills.folders.title')}</CardTitle>
                        <CardDescription className="text-xs">{t('settings.skills.folders.description')}</CardDescription>
                    </CardHeader>
                    <CardContent className="pt-0 space-y-2">
                        {SKILL_FOLDERS.map(({ folder, labelKey, label, path }) => (
                            <div key={folder} className="flex items-center gap-3">
                                <span className="flex-1 text-left text-sm">{t(labelKey, label)}</span>
                                <PathChip path={path} className="max-w-[200px]" />
                                <Switch
                                    checked={folderOn(folder)}
                                    onCheckedChange={checked => onUpdate({ skillFolders: { ...skillFolders, [folder]: checked } })}
                                />
                            </div>
                        ))}
                    </CardContent>
                </Card>
            )}

            {/* Header */}
            <div className="flex items-center justify-between pr-4">
                <div>
                    <p className="text-sm text-muted-foreground">
                        {skills.length === 0 ? t('settings.skills.noSkills') : t('settings.skills.skillsCount', { count: skills.length })}
                    </p>
                </div>
                <div className="flex items-center gap-2">
                    <Button size="sm" variant="outline" onClick={handleRefresh} disabled={isRefreshing}>
                        <RefreshCw size={14} className={`mr-1 ${isRefreshing ? 'animate-spin' : ''}`} />
                        {t('settings.skills.refresh')}
                    </Button>
                    <Button size="sm" variant="outline" onClick={handleOpenSkillsFolder} disabled={!skillsPath}>
                        <FolderOpen size={14} className="mr-1" />
                        {t('settings.skills.openFolder')}
                    </Button>
                </div>
            </div>

            {/* Search */}
            {skills.length > 0 && (
                <div className="relative pr-4">
                    <Search size={14} className="absolute left-2.5 top-1/2 -translate-y-1/2 text-muted-foreground" />
                    <Input
                        ref={searchInputRef}
                        value={searchQuery}
                        onChange={e => setSearchQuery(e.target.value)}
                        placeholder={t('settings.skills.searchPlaceholder')}
                        className="pl-8 h-8 text-sm"
                    />
                    {searchQuery && (
                        <span className="absolute right-6 top-1/2 -translate-y-1/2 text-xs text-muted-foreground">
                            {totalFiltered}/{skills.length}
                        </span>
                    )}
                </div>
            )}

            {/* Skills List */}
            {skills.length === 0 ? (
                <div className="text-center py-12 text-muted-foreground">
                    <Sparkles size={48} className="mx-auto mb-4 opacity-50" />
                    <p className="mb-2">{t('settings.skills.noSkillsHint')}</p>
                    <p className="text-xs">{t('settings.skills.addSkillsHint')}</p>
                </div>
            ) : (
                <OverflowContainer className="h-[500px] pr-4">
                    <div className="space-y-6">
                        {/* No results */}
                        {searchQuery && totalFiltered === 0 && (
                            <div className="text-center py-8 text-muted-foreground">
                                <Search size={32} className="mx-auto mb-2 opacity-50" />
                                <p className="text-sm">{t('settings.skills.noResults')}</p>
                            </div>
                        )}

                        {/* Bundled Skills */}
                        {filteredBundled.length > 0 && (
                            <div className="space-y-2">
                                <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
                                    <Package size={14} />
                                    <span>{t('settings.skills.bundledSkills', 'Built-in Skills')}</span>
                                    <Badge variant="secondary" className="text-xs">
                                        {filteredBundled.length}
                                    </Badge>
                                </div>
                                <div className="space-y-2">{filteredBundled.map(renderSkillCard)}</div>
                            </div>
                        )}

                        {/* Personal Skills */}
                        {filteredPersonal.length > 0 && (
                            <div className="space-y-2">
                                <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
                                    <User size={14} />
                                    <span>{t('settings.skills.personalSkills')}</span>
                                    <Badge variant="secondary" className="text-xs">
                                        {filteredPersonal.length}
                                    </Badge>
                                </div>
                                <div className="space-y-2">{filteredPersonal.map(renderSkillCard)}</div>
                            </div>
                        )}

                        {/* Claude Code Skills */}
                        {filteredClaudeCode.length > 0 && (
                            <div className="space-y-2">
                                <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
                                    <Terminal size={14} />
                                    <span>{t('settings.skills.claudeCodeSkills')}</span>
                                    <Badge variant="secondary" className="text-xs">
                                        {filteredClaudeCode.length}
                                    </Badge>
                                </div>
                                <div className="space-y-2">{filteredClaudeCode.map(renderSkillCard)}</div>
                            </div>
                        )}

                        {/* Codex CLI Skills */}
                        {filteredCodex.length > 0 && (
                            <div className="space-y-2">
                                <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
                                    <Terminal size={14} />
                                    <span>{t('settings.skills.codexSkills', 'Codex CLI')}</span>
                                    <Badge variant="secondary" className="text-xs">
                                        {filteredCodex.length}
                                    </Badge>
                                </div>
                                <div className="space-y-2">{filteredCodex.map(renderSkillCard)}</div>
                            </div>
                        )}

                        {/* Agent Skills (skills.sh) */}
                        {filteredAgents.length > 0 && (
                            <div className="space-y-2">
                                <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
                                    <Terminal size={14} />
                                    <span>{t('settings.skills.agentsSkills', 'Agent Skills')}</span>
                                    <Badge variant="secondary" className="text-xs">
                                        {filteredAgents.length}
                                    </Badge>
                                </div>
                                <div className="space-y-2">{filteredAgents.map(renderSkillCard)}</div>
                            </div>
                        )}

                        {/* Marketplace Skills */}
                        {filteredMarketplace.length > 0 && (
                            <div className="space-y-2">
                                <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
                                    <Store size={14} />
                                    <span>{t('settings.skills.marketplaceSkills')}</span>
                                    <Badge variant="secondary" className="text-xs">
                                        {filteredMarketplace.length}
                                    </Badge>
                                </div>
                                <div className="space-y-2">{filteredMarketplace.map(renderSkillCard)}</div>
                            </div>
                        )}

                        {/* Project Skills */}
                        {filteredProject.length > 0 && (
                            <div className="space-y-2">
                                <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
                                    <FolderGit2 size={14} />
                                    <span>{t('settings.skills.projectSkills')}</span>
                                    <Badge variant="secondary" className="text-xs">
                                        {filteredProject.length}
                                    </Badge>
                                </div>
                                <div className="space-y-2">{filteredProject.map(renderSkillCard)}</div>
                            </div>
                        )}
                    </div>
                </OverflowContainer>
            )}

            {/* Delete Confirmation Dialog */}
            <AlertDialog open={!!skillToDelete} onOpenChange={() => setSkillToDelete(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{t('settings.skills.deleteConfirmTitle')}</AlertDialogTitle>
                        <AlertDialogDescription>{t('settings.skills.deleteConfirmDesc', { name: skillToDelete?.name })}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel disabled={isDeleting}>{t('common.cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            onClick={handleDelete}
                            disabled={isDeleting}
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                        >
                            {isDeleting ? <Loader2 size={16} className="mr-2 animate-spin" /> : <Trash2 size={16} className="mr-2" />}
                            {t('common.delete')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    );
}
