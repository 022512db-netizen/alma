import { useEffect, useState } from 'react';
import useSWR from 'swr';
import { ArrowUpRight, Check, Copy, Loader2 } from 'lucide-react';
import { toast } from 'sonner';
import i18n from '@/lib/i18n';
import { apiClient } from '@/services';
import type { PluginSignInPrompt } from '@/services/apiClient';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';

/**
 * Sign-in for a plugin provider when Alma runs with no browser of its own
 * (alma-server). While a sign-in is in flight the server lists the links the
 * plugin wanted to open; the user opens them here, on their own computer. An
 * OAuth redirect to localhost then fails to load on this computer, so its
 * address is pasted back and the server finishes the sign-in with it.
 *
 * On the desktop app the server never lists a prompt and this renders nothing.
 */
export function RemoteSignInDialog({ active, providerName }: { active: boolean; providerName: string }) {
    const { data } = useSWR(active ? ['plugin-sign-in-prompts'] : null, () => apiClient.getPluginSignInPrompts(), {
        refreshInterval: 1000,
        revalidateOnFocus: false,
        dedupingInterval: 500,
    });
    const [dismissed, setDismissed] = useState<Set<string>>(() => new Set());
    const prompt = active ? data?.prompts.find(p => !dismissed.has(p.id)) : undefined;

    useEffect(() => {
        if (!active) setDismissed(new Set());
    }, [active]);

    const dismiss = (p: PluginSignInPrompt) => {
        setDismissed(prev => new Set(prev).add(p.id));
        void apiClient.cancelPluginSignIn(p.id).catch(() => {
            // Already finished on the server; nothing left to cancel.
        });
    };

    return (
        <Dialog open={!!prompt} onOpenChange={open => !open && prompt && dismiss(prompt)}>
            <DialogContent className="max-w-lg">
                {prompt && <PromptBody key={prompt.id} prompt={prompt} providerName={providerName} onCancel={() => dismiss(prompt)} />}
            </DialogContent>
        </Dialog>
    );
}

function PromptBody({ prompt, providerName, onCancel }: { prompt: PluginSignInPrompt; providerName: string; onCancel: () => void }) {
    const [copied, setCopied] = useState(false);
    const [pasted, setPasted] = useState('');
    const [submitting, setSubmitting] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const callbackHost = prompt.callbackUrl ? prompt.callbackUrl.replace(/^https?:\/\//, '') : '';

    const copyLink = async () => {
        try {
            await navigator.clipboard.writeText(prompt.url);
            setCopied(true);
            setTimeout(() => setCopied(false), 1500);
        } catch {
            // Clipboard is unavailable on a plain-http origin other than localhost.
            toast.error(i18n.t('settings.providersUi.remoteSignIn.copyFailed'));
        }
    };

    const finish = async () => {
        setSubmitting(true);
        setError(null);
        try {
            await apiClient.completePluginSignIn(prompt.id, pasted);
        } catch (err) {
            setError(err instanceof Error ? err.message : String(err));
            setSubmitting(false);
        }
    };

    return (
        <>
            <DialogHeader>
                <DialogTitle>{i18n.t('settings.providersUi.remoteSignIn.title', { name: providerName })}</DialogTitle>
                <DialogDescription>{i18n.t('settings.providersUi.remoteSignIn.description')}</DialogDescription>
            </DialogHeader>
            <div className="space-y-4 px-5 py-1">
                <div className="space-y-2">
                    <div className="text-sm font-medium">
                        {prompt.kind === 'callback' ? '1. ' : ''}
                        {i18n.t('settings.providersUi.remoteSignIn.openStep')}
                    </div>
                    <div className="flex items-center gap-2">
                        <Button asChild size="sm">
                            <a href={prompt.url} target="_blank" rel="noopener noreferrer">
                                {i18n.t('settings.providersUi.remoteSignIn.openButton')}
                                <ArrowUpRight className="ml-1 h-4 w-4" />
                            </a>
                        </Button>
                        <Button variant="ghost" size="sm" onClick={copyLink}>
                            {copied ? <Check className="mr-1.5 h-4 w-4" /> : <Copy className="mr-1.5 h-4 w-4" />}
                            {i18n.t(copied ? 'settings.providersUi.remoteSignIn.copied' : 'settings.providersUi.remoteSignIn.copyLink')}
                        </Button>
                    </div>
                </div>

                {prompt.kind === 'callback' ? (
                    <div className="space-y-2">
                        <div className="text-sm font-medium">2. {i18n.t('settings.providersUi.remoteSignIn.pasteStep')}</div>
                        <p className="text-sm text-muted-foreground">{i18n.t('settings.providersUi.remoteSignIn.pasteHint', { host: callbackHost })}</p>
                        <Input
                            value={pasted}
                            onChange={e => {
                                setPasted(e.target.value);
                                setError(null);
                            }}
                            onKeyDown={e => {
                                if (e.key === 'Enter' && pasted.trim() && !submitting) void finish();
                            }}
                            placeholder={`${prompt.callbackUrl ?? 'http://localhost'}?code=…`}
                            spellCheck={false}
                            autoComplete="off"
                            className="font-mono text-xs"
                        />
                        {error && <p className="text-sm text-destructive">{error}</p>}
                    </div>
                ) : (
                    <p className="flex items-center gap-2 text-sm text-muted-foreground">
                        <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        {i18n.t('settings.providersUi.remoteSignIn.waiting')}
                    </p>
                )}
            </div>
            <DialogFooter>
                <Button variant="ghost" size="sm" onClick={onCancel} disabled={submitting}>
                    {i18n.t('common.cancel')}
                </Button>
                {prompt.kind === 'callback' && (
                    <Button size="sm" onClick={finish} disabled={!pasted.trim() || submitting}>
                        {submitting && <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />}
                        {i18n.t('settings.providersUi.remoteSignIn.finish')}
                    </Button>
                )}
            </DialogFooter>
        </>
    );
}
