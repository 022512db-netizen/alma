import { useState } from 'react';
import { useSkills, useSkillsPath, useI18n } from '@/hooks';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { ScrollArea } from '@/components/ui/scroll-area';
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
import { Sparkles, Trash2, RefreshCw, FolderOpen, Loader2, ChevronDown, User, FolderGit2, Terminal, Store } from 'lucide-react';
import type { Skill } from '@/types/skill';

export function SkillsSettings() {
    const { t } = useI18n();
    const { skills, personalSkills, claudeCodeSkills, marketplaceSkills, projectSkills, isLoading, isRefreshing, toggleSkill, deleteSkill, refreshSkills } =
        useSkills();
    const { skillsPath } = useSkillsPath();

    const [skillToDelete, setSkillToDelete] = useState<Skill | null>(null);
    const [isDeleting, setIsDeleting] = useState(false);
    const [expandedSkill, setExpandedSkill] = useState<string | null>(null);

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
                            <code className="text-xs bg-muted px-1.5 py-0.5 rounded truncate max-w-[200px]">{skill.path}</code>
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
                        <div className="mt-2 p-3 bg-muted/50 rounded text-xs font-mono whitespace-pre-wrap max-h-[200px] overflow-auto">{skill.content}</div>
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

    return (
        <div className="space-y-4">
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

            {/* Skills List */}
            {skills.length === 0 ? (
                <div className="text-center py-12 text-muted-foreground">
                    <Sparkles size={48} className="mx-auto mb-4 opacity-50" />
                    <p className="mb-2">{t('settings.skills.noSkillsHint')}</p>
                    <p className="text-xs">{t('settings.skills.addSkillsHint')}</p>
                </div>
            ) : (
                <ScrollArea className="h-[500px] pr-4">
                    <div className="space-y-6">
                        {/* Personal Skills */}
                        {personalSkills.length > 0 && (
                            <div className="space-y-2">
                                <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
                                    <User size={14} />
                                    <span>{t('settings.skills.personalSkills')}</span>
                                    <Badge variant="secondary" className="text-xs">
                                        {personalSkills.length}
                                    </Badge>
                                </div>
                                <div className="space-y-2">{personalSkills.map(renderSkillCard)}</div>
                            </div>
                        )}

                        {/* Claude Code Skills */}
                        {claudeCodeSkills.length > 0 && (
                            <div className="space-y-2">
                                <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
                                    <Terminal size={14} />
                                    <span>{t('settings.skills.claudeCodeSkills')}</span>
                                    <Badge variant="secondary" className="text-xs">
                                        {claudeCodeSkills.length}
                                    </Badge>
                                </div>
                                <div className="space-y-2">{claudeCodeSkills.map(renderSkillCard)}</div>
                            </div>
                        )}

                        {/* Marketplace Skills */}
                        {marketplaceSkills.length > 0 && (
                            <div className="space-y-2">
                                <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
                                    <Store size={14} />
                                    <span>{t('settings.skills.marketplaceSkills')}</span>
                                    <Badge variant="secondary" className="text-xs">
                                        {marketplaceSkills.length}
                                    </Badge>
                                </div>
                                <div className="space-y-2">{marketplaceSkills.map(renderSkillCard)}</div>
                            </div>
                        )}

                        {/* Project Skills */}
                        {projectSkills.length > 0 && (
                            <div className="space-y-2">
                                <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
                                    <FolderGit2 size={14} />
                                    <span>{t('settings.skills.projectSkills')}</span>
                                    <Badge variant="secondary" className="text-xs">
                                        {projectSkills.length}
                                    </Badge>
                                </div>
                                <div className="space-y-2">{projectSkills.map(renderSkillCard)}</div>
                            </div>
                        )}
                    </div>
                </ScrollArea>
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
