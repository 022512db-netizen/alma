import { useCallback, useState } from 'react';
import useSWR from 'swr';
import { toast } from 'sonner';
import { KeyRound, Plus, Trash2, Pencil, ShieldAlert } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Switch } from '@/components/ui/switch';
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
import { useI18n } from '@/hooks';
import { secretsApiClient, type SecretMeta } from '@/services';

/**
 * Secrets: write-only encrypted token store. The UI can create, annotate,
 * toggle env injection and delete — it can NEVER display a stored value
 * (there is no read path anywhere: not here, not in the API, not in the CLI).
 */
export function SecretsSettings() {
    const { t } = useI18n();
    const { data: secrets, mutate } = useSWR<SecretMeta[]>(['secrets'], () => secretsApiClient.list(), {
        revalidateOnFocus: false,
        dedupingInterval: 5000,
    });

    const [dialogOpen, setDialogOpen] = useState(false);
    const [editingName, setEditingName] = useState<string | null>(null); // null = creating
    const [name, setName] = useState('');
    const [value, setValue] = useState('');
    const [note, setNote] = useState('');
    const [envInject, setEnvInject] = useState(true);
    const [saving, setSaving] = useState(false);
    const [deleteTarget, setDeleteTarget] = useState<SecretMeta | null>(null);

    const openCreate = useCallback(() => {
        setEditingName(null);
        setName('');
        setValue('');
        setNote('');
        setEnvInject(true);
        setDialogOpen(true);
    }, []);

    const openEdit = useCallback((s: SecretMeta) => {
        setEditingName(s.name);
        setName(s.name);
        setValue(''); // write-only: an empty value means "keep the stored one"
        setNote(s.note ?? '');
        setEnvInject(s.env);
        setDialogOpen(true);
    }, []);

    const handleSave = useCallback(async () => {
        const trimmedName = name.trim();
        if (!trimmedName) return;
        setSaving(true);
        try {
            if (value) {
                await secretsApiClient.set(trimmedName, value, { note: note.trim() || null, env: envInject });
            } else if (editingName) {
                await secretsApiClient.updateMeta(editingName, { note: note.trim() || null, env: envInject });
            } else {
                return; // creating requires a value; button is disabled in that case
            }
            toast.success(t('settings.secrets.saved'));
            setDialogOpen(false);
            void mutate();
        } catch (err) {
            toast.error(err instanceof Error ? err.message : String(err));
        } finally {
            setSaving(false);
        }
    }, [name, value, note, envInject, editingName, mutate, t]);

    const handleToggleEnv = useCallback(
        async (s: SecretMeta, next: boolean) => {
            try {
                await secretsApiClient.updateMeta(s.name, { env: next });
                void mutate();
            } catch (err) {
                toast.error(err instanceof Error ? err.message : String(err));
            }
        },
        [mutate]
    );

    const handleDelete = useCallback(async () => {
        if (!deleteTarget) return;
        try {
            await secretsApiClient.remove(deleteTarget.name);
            toast.success(t('settings.secrets.deleted'));
            setDeleteTarget(null);
            void mutate();
        } catch (err) {
            toast.error(err instanceof Error ? err.message : String(err));
        }
    }, [deleteTarget, mutate, t]);

    const canSave = editingName ? true : name.trim().length > 0 && value.length > 0;

    return (
        <div className="space-y-4">
            <div>
                <h3 className="text-base font-medium">{t('settings.secrets.title')}</h3>
                <p className="mt-1 text-sm text-muted-foreground">{t('settings.secrets.description')}</p>
            </div>

            <div className="flex items-center justify-between">
                <p className="text-xs text-muted-foreground">{t('settings.secrets.cliHint')}</p>
                <Button size="sm" onClick={openCreate} className="gap-1.5">
                    <Plus size={14} />
                    {t('settings.secrets.add')}
                </Button>
            </div>

            {!secrets || secrets.length === 0 ? (
                <div className="flex flex-col items-center gap-2 rounded-lg border border-dashed py-10 text-muted-foreground">
                    <KeyRound size={20} strokeWidth={1.6} />
                    <span className="text-sm">{t('settings.secrets.empty')}</span>
                </div>
            ) : (
                <div className="divide-y rounded-lg border">
                    {secrets.map(s => (
                        <div key={s.name} className="flex items-center gap-3 px-3 py-2.5">
                            <KeyRound size={16} strokeWidth={1.6} className="shrink-0 text-muted-foreground" />
                            <div className="min-w-0 flex-1">
                                <div className="flex items-center gap-2">
                                    <span className="font-mono text-sm">{s.name}</span>
                                    {!s.encrypted && (
                                        <span className="flex items-center gap-1 text-xs text-amber-500" title={t('settings.secrets.unencrypted')}>
                                            <ShieldAlert size={12} />
                                        </span>
                                    )}
                                </div>
                                {s.note && <div className="truncate text-left text-xs text-muted-foreground">{s.note}</div>}
                            </div>
                            <label className="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
                                {s.env ? t('settings.secrets.envOn') : t('settings.secrets.envOff')}
                                <Switch checked={s.env} onCheckedChange={next => void handleToggleEnv(s, next)} />
                            </label>
                            <Button variant="ghost" size="icon-xs" onClick={() => openEdit(s)} title={t('settings.secrets.update')}>
                                <Pencil size={13} />
                            </Button>
                            <Button
                                variant="ghost"
                                size="icon-xs"
                                className="text-destructive hover:text-destructive"
                                onClick={() => setDeleteTarget(s)}
                                title={t('settings.secrets.delete')}
                            >
                                <Trash2 size={13} />
                            </Button>
                        </div>
                    ))}
                </div>
            )}

            <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
                <DialogContent>
                    <DialogHeader>
                        <DialogTitle>{editingName ?? t('settings.secrets.add')}</DialogTitle>
                        <DialogDescription>{t('settings.secrets.envInjectHint')}</DialogDescription>
                    </DialogHeader>
                    <div className="space-y-4 px-6 py-2">
                        {!editingName && (
                            <div className="space-y-1.5">
                                <label className="text-sm font-medium">{t('settings.secrets.name')}</label>
                                <Input
                                    value={name}
                                    onChange={e => setName(e.target.value.toUpperCase())}
                                    placeholder={t('settings.secrets.namePlaceholder')}
                                    className="font-mono"
                                    autoFocus
                                />
                                <p className="text-xs text-muted-foreground">{t('settings.secrets.nameHint')}</p>
                            </div>
                        )}
                        <div className="space-y-1.5">
                            <label className="text-sm font-medium">{t('settings.secrets.value')}</label>
                            <Input
                                type="password"
                                value={value}
                                onChange={e => setValue(e.target.value)}
                                placeholder={t('settings.secrets.valuePlaceholder')}
                                autoComplete="off"
                            />
                        </div>
                        <div className="space-y-1.5">
                            <label className="text-sm font-medium">{t('settings.secrets.note')}</label>
                            <Input value={note} onChange={e => setNote(e.target.value)} placeholder={t('settings.secrets.notePlaceholder')} />
                        </div>
                        <label className="flex items-center justify-between text-sm">
                            {t('settings.secrets.envInject')}
                            <Switch checked={envInject} onCheckedChange={setEnvInject} />
                        </label>
                    </div>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => setDialogOpen(false)}>
                            {t('settings.secrets.cancel')}
                        </Button>
                        <Button onClick={() => void handleSave()} disabled={!canSave || saving}>
                            {t('settings.secrets.save')}
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

            <AlertDialog open={!!deleteTarget} onOpenChange={open => !open && setDeleteTarget(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{t('settings.secrets.deleteTitle')}</AlertDialogTitle>
                        <AlertDialogDescription>{t('settings.secrets.deleteBody', { name: deleteTarget?.name ?? '' })}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>{t('settings.secrets.cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                            onClick={() => void handleDelete()}
                        >
                            {t('settings.secrets.delete')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    );
}
