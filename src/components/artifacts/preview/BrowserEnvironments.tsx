/**
 * Browser environments UI: separate cookie jars for the in-app browser, like
 * Firefox containers. The small pieces the browser chrome draws; the hook
 * that edits the list is useBrowserEnvironments.ts.
 */
import { useEffect, useRef, useState } from 'react';
import { Check, Pencil, Plus, Trash2 } from 'lucide-react';
import i18n from '@/lib/i18n';
import { cn } from '@/lib/utils';
import { BROWSER_ENV_COLORS, envColorHex, type BrowserEnvironment } from '@/lib/browserEnvironments';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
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

/** The environment's color as a small flat dot; no color draws the default environment's neutral one. */
export function EnvDot({ color, className }: { color: string | undefined; className?: string }) {
    return (
        <span
            aria-hidden
            className={cn('inline-block size-2 shrink-0 rounded-full', !color && 'bg-muted-foreground/40', className)}
            style={color ? { backgroundColor: envColorHex(color) } : undefined}
        />
    );
}

/** Create or edit an environment: a name and one of the palette's colors. */
export function EnvironmentDialog({
    open,
    onOpenChange,
    env,
    nameTaken,
    defaultColor,
    onSubmit,
}: {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    /** Present when editing. */
    env?: BrowserEnvironment | null;
    nameTaken: (name: string, exceptId?: string) => boolean;
    defaultColor: string;
    onSubmit: (name: string, color: string) => void | Promise<void>;
}) {
    const [name, setName] = useState('');
    const [color, setColor] = useState(defaultColor);
    const inputRef = useRef<HTMLInputElement>(null);
    useEffect(() => {
        if (!open) return;
        setName(env?.name ?? '');
        setColor(env?.color ?? defaultColor);
        const t = setTimeout(() => inputRef.current?.focus(), 50);
        return () => clearTimeout(t);
    }, [open, env, defaultColor]);

    const trimmed = name.trim();
    const taken = !!trimmed && nameTaken(trimmed, env?.id);
    const canSubmit = !!trimmed && !taken;
    const submit = () => {
        if (!canSubmit) return;
        void onSubmit(trimmed.slice(0, 40), color);
        onOpenChange(false);
    };

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="sm:max-w-[380px]">
                <DialogHeader>
                    <DialogTitle>{i18n.t(env ? 'artifactsUi.envEditTitle' : 'artifactsUi.envNewTitle')}</DialogTitle>
                    <DialogDescription>{i18n.t('artifactsUi.envDialogDesc')}</DialogDescription>
                </DialogHeader>
                <div className="space-y-4 py-2 px-6">
                    <div>
                        <Input
                            ref={inputRef}
                            value={name}
                            maxLength={40}
                            placeholder={i18n.t('artifactsUi.envNamePlaceholder')}
                            onChange={e => setName(e.target.value)}
                            onKeyDown={e => {
                                if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                                    e.preventDefault();
                                    submit();
                                }
                            }}
                        />
                        {taken && <p className="mt-1.5 text-left text-xs text-destructive">{i18n.t('artifactsUi.envNameTaken')}</p>}
                    </div>
                    <div className="flex items-center gap-2" role="radiogroup" aria-label={i18n.t('artifactsUi.envColor')}>
                        {BROWSER_ENV_COLORS.map(c => (
                            <button
                                key={c}
                                type="button"
                                role="radio"
                                aria-checked={color === c}
                                onClick={() => setColor(c)}
                                className={cn(
                                    'flex size-6 items-center justify-center rounded-full transition-shadow',
                                    color === c ? 'ring-2 ring-offset-2 ring-offset-background' : 'hover:opacity-80'
                                )}
                                style={{ backgroundColor: envColorHex(c), ['--tw-ring-color' as string]: envColorHex(c) }}
                            >
                                {color === c && <Check className="size-3.5 text-white" />}
                            </button>
                        ))}
                    </div>
                </div>
                <DialogFooter>
                    <Button variant="ghost" onClick={() => onOpenChange(false)}>
                        {i18n.t('common.cancel')}
                    </Button>
                    <Button onClick={submit} disabled={!canSubmit}>
                        {i18n.t(env ? 'common.save' : 'artifactsUi.envCreate')}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}

/**
 * The environments list at the top of the browser's key popover: each
 * environment with edit / delete on hover, plus "New environment".
 */
export function EnvironmentsSection({
    envs,
    onNew,
    onEdit,
    onDelete,
}: {
    envs: BrowserEnvironment[];
    onNew: () => void;
    onEdit: (env: BrowserEnvironment) => void;
    onDelete: (env: BrowserEnvironment) => void;
}) {
    return (
        <div className="border-b border-border py-1">
            <div className="px-3 pt-1.5 pb-1">
                <p className="text-xs font-medium text-left">{i18n.t('artifactsUi.envSectionTitle')}</p>
                <p className="text-[11px] text-muted-foreground text-left mt-0.5">{i18n.t('artifactsUi.envSectionDesc')}</p>
            </div>
            <div className="flex min-h-8 items-center gap-2.5 px-3 text-xs">
                <EnvDot color={undefined} />
                <span className="flex-1 min-w-0 truncate text-left text-muted-foreground">{i18n.t('artifactsUi.envDefault')}</span>
            </div>
            {envs.map(env => (
                <div key={env.id} className="group flex min-h-8 items-center gap-2.5 px-3 text-xs hover:bg-muted/60">
                    <EnvDot color={env.color} />
                    <span className="flex-1 min-w-0 truncate text-left">{env.name}</span>
                    <span className="flex items-center gap-0.5 opacity-0 group-hover:opacity-100 focus-within:opacity-100 transition-opacity">
                        <Button variant="ghost" size="icon-xs" title={i18n.t('artifactsUi.envEdit')} onClick={() => onEdit(env)}>
                            <Pencil className="size-3" />
                        </Button>
                        <Button
                            variant="ghost"
                            size="icon-xs"
                            className="hover:text-destructive"
                            title={i18n.t('artifactsUi.envDelete')}
                            onClick={() => onDelete(env)}
                        >
                            <Trash2 className="size-3" />
                        </Button>
                    </span>
                </div>
            ))}
            <button
                type="button"
                onClick={onNew}
                className="flex min-h-8 w-full items-center gap-2.5 px-3 text-left text-xs text-muted-foreground hover:bg-muted hover:text-foreground focus:bg-muted focus:outline-none transition-colors"
            >
                <Plus className="size-3 shrink-0" />
                <span className="flex-1 text-left">{i18n.t('artifactsUi.envNew')}</span>
            </button>
        </div>
    );
}

export function DeleteEnvironmentDialog({
    env,
    onOpenChange,
    onConfirm,
}: {
    env: BrowserEnvironment | null;
    onOpenChange: (open: boolean) => void;
    onConfirm: (env: BrowserEnvironment) => void;
}) {
    return (
        <AlertDialog open={!!env} onOpenChange={onOpenChange}>
            <AlertDialogContent>
                <AlertDialogHeader>
                    <AlertDialogTitle>{i18n.t('artifactsUi.envDeleteTitle', { name: env?.name ?? '' })}</AlertDialogTitle>
                    <AlertDialogDescription>{i18n.t('artifactsUi.envDeleteDesc')}</AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                    <AlertDialogCancel>{i18n.t('common.cancel')}</AlertDialogCancel>
                    <AlertDialogAction
                        className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                        onClick={() => env && onConfirm(env)}
                    >
                        {i18n.t('artifactsUi.envDelete')}
                    </AlertDialogAction>
                </AlertDialogFooter>
            </AlertDialogContent>
        </AlertDialog>
    );
}
