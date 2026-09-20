// "Your Mac" on the phone: the one place that owns pairing.
//
// Pairing is a camera gesture — scan the QR the Mac shows under
// Settings → Remote Access. Pasting the same link is the fallback for when
// the Mac is on another continent and someone sent the link over. There is
// no URL field: nobody types a relay origin on a phone.

import { useCallback, useEffect, useState, type ReactNode } from 'react';
import { Check, ClipboardPaste, Laptop, Loader2, Lock, QrCode, RefreshCw, Smartphone } from 'lucide-react';
import { useI18n } from '@/hooks';
import { requestPhoneReconnect, usePhoneConnection } from '@/lib/phoneConnection';
import { cn } from '@/lib/utils';
import { PhoneActionSheet } from './PhoneSheet';
import { PhoneQRScanner } from './PhoneQRScanner';
import './phoneI18n';

type Mode = 'local' | 'remote';

export function PhoneGroupLabel({ children }: { children: ReactNode }) {
    return <div className="mb-2 px-4 text-[13px] font-medium uppercase tracking-wide text-muted-foreground">{children}</div>;
}

export function PhoneGroup({ children, className }: { children: ReactNode; className?: string }) {
    return <div className={cn('overflow-hidden rounded-2xl bg-muted/40', className)}>{children}</div>;
}

export function PhoneFootnote({ children }: { children: ReactNode }) {
    return <p className="mt-2 px-4 text-[13px] leading-5 text-muted-foreground">{children}</p>;
}

interface RowProps {
    icon?: ReactNode;
    title: ReactNode;
    subtitle?: ReactNode;
    trailing?: ReactNode;
    first?: boolean;
    onClick?: () => void;
    disabled?: boolean;
    destructive?: boolean;
    /** Center the title, iOS "button row" style. */
    centered?: boolean;
}

export function PhoneRow({ icon, title, subtitle, trailing, first, onClick, disabled, destructive, centered }: RowProps) {
    const Tag = onClick ? 'button' : 'div';
    return (
        <Tag
            type={onClick ? 'button' : undefined}
            onClick={onClick}
            disabled={disabled}
            className={cn(
                'flex w-full items-center gap-3 px-4 text-left',
                subtitle ? 'py-3' : 'min-h-[50px] py-2.5',
                !first && 'border-t border-border/50',
                onClick && 'active:bg-muted disabled:active:bg-transparent',
                disabled && 'opacity-45',
                destructive && 'text-destructive'
            )}
        >
            {icon && (
                <span className={cn('flex h-7 w-7 shrink-0 items-center justify-center', destructive ? 'text-destructive' : 'text-muted-foreground')}>
                    {icon}
                </span>
            )}
            <span className={cn('flex min-w-0 flex-1 flex-col', centered ? 'items-center text-center' : 'text-left')}>
                <span className="truncate text-[16px] leading-6">{title}</span>
                {subtitle && <span className="truncate text-[13px] leading-5 text-muted-foreground">{subtitle}</span>}
            </span>
            {trailing}
        </Tag>
    );
}

export function usePairingActions() {
    const { t } = useI18n();
    const [scannerOpen, setScannerOpen] = useState(false);
    const [notice, setNotice] = useState<string | null>(null);
    const [busy, setBusy] = useState(false);

    useEffect(() => {
        if (!notice) return;
        const timer = window.setTimeout(() => setNotice(null), 3200);
        return () => window.clearTimeout(timer);
    }, [notice]);

    /** Apply a scanned/pasted link. Resolves true when it was a real pairing link. */
    const apply = useCallback(
        async (raw: string): Promise<boolean> => {
            const cfg = window.almaIOSConfig;
            if (!cfg) {
                setNotice(t('phone.pair.bridgeUnavailable', 'Pairing isn’t available in this build.'));
                return false;
            }
            const text = raw.trim();
            if (!text || !cfg.isPairingLink?.(text)) return false;
            setBusy(true);
            try {
                // Persists + reloads on success; nothing runs after this.
                const result = await cfg.applyPairingLink(text);
                return result === 'applied';
            } finally {
                setBusy(false);
            }
        },
        [t]
    );

    const scan = useCallback(() => {
        void window.almaHaptics?.selection();
        setScannerOpen(true);
    }, []);

    const paste = useCallback(async () => {
        let text = '';
        try {
            text = (await navigator.clipboard.readText()) ?? '';
        } catch {
            text = '';
        }
        if (!text.trim()) {
            setNotice(t('phone.pair.pasteEmpty', 'Nothing to paste. Copy the link from your Mac first.'));
            void window.almaHaptics?.notify('warning');
            return;
        }
        const ok = await apply(text);
        if (!ok) {
            setNotice(t('phone.pair.notPairingLink', 'That isn’t an Alma pairing link.'));
            void window.almaHaptics?.notify('warning');
        }
    }, [apply, t]);

    const onDecode = useCallback((text: string) => apply(text), [apply]);

    const scanner = (
        <PhoneQRScanner
            open={scannerOpen}
            onClose={() => setScannerOpen(false)}
            onDecode={onDecode}
            onPaste={() => {
                setScannerOpen(false);
                void paste();
            }}
        />
    );

    return { scan, paste, busy, notice, scanner };
}

export function useConnectionSummary() {
    const { t } = useI18n();
    const conn = usePhoneConnection();
    const label =
        conn.status === 'online'
            ? t('phone.drawer.connectedToMac')
            : conn.status === 'connecting'
              ? t('phone.drawer.connecting')
              : conn.status === 'error'
                ? t('phone.drawer.cantReach')
                : t('phone.drawer.offline');
    const dotClass =
        conn.status === 'online'
            ? 'bg-emerald-500'
            : conn.status === 'connecting'
              ? 'bg-amber-400'
              : conn.status === 'error'
                ? 'bg-red-500'
                : 'bg-muted-foreground/40';
    return { conn, label, dotClass };
}

export function PhoneConnectionScreen() {
    const { t } = useI18n();
    const { conn, label, dotClass } = useConnectionSummary();
    const { scan, paste, busy, notice, scanner } = usePairingActions();

    const [mode, setMode] = useState<Mode | null>(null);
    const [forgetOpen, setForgetOpen] = useState(false);
    const [e2e, setE2e] = useState<boolean | null>(null);

    useEffect(() => {
        let cancelled = false;
        (async () => {
            const cfg = window.almaIOSConfig;
            if (!cfg) return;
            const [m, pairing] = await Promise.all([cfg.getBackendMode(), cfg.getPairingInfo?.() ?? Promise.resolve(null)]);
            if (cancelled) return;
            setMode(m);
            setE2e(pairing ? pairing.e2e : null);
        })();
        return () => {
            cancelled = true;
        };
    }, []);

    const changeMode = async (next: Mode) => {
        if (next === mode) return;
        const cfg = window.almaIOSConfig;
        if (!cfg) return;
        void window.almaHaptics?.selection();
        setMode(next);
        await cfg.setBackendMode(next);
    };

    const forget = async () => {
        const cfg = window.almaIOSConfig;
        if (!cfg?.forgetPairing) return;
        void window.almaHaptics?.notify('success');
        await cfg.forgetPairing();
    };

    const canReconnect = Boolean(conn.peer) && conn.status !== 'online' && conn.status !== 'connecting';
    const paired = Boolean(conn.peer) || e2e !== null;

    return (
        <div className="flex flex-col gap-7 pb-4 pt-1">
            {mode === 'remote' && (
                <section>
                    <PhoneGroupLabel>{t('phone.pair.status', 'Status')}</PhoneGroupLabel>
                    <PhoneGroup>
                        <PhoneRow
                            first
                            icon={
                                <span className="relative flex h-7 w-7 items-center justify-center">
                                    <span className={cn('h-2.5 w-2.5 rounded-full', dotClass)} />
                                    {conn.status === 'connecting' && <span className="absolute h-2.5 w-2.5 animate-ping rounded-full bg-amber-400/60" />}
                                </span>
                            }
                            title={label}
                            subtitle={
                                conn.peer ? (conn.kind === 'relay' ? `${conn.peer} · ${t('phone.drawer.viaRelay')}` : conn.peer) : t('phone.drawer.noPeer')
                            }
                            onClick={canReconnect ? () => requestPhoneReconnect() : undefined}
                            trailing={
                                canReconnect ? (
                                    <span className="flex items-center gap-1 text-[16px] text-primary">
                                        <RefreshCw size={15} />
                                        {t('phone.pair.reconnect', 'Reconnect')}
                                    </span>
                                ) : conn.status === 'connecting' ? (
                                    <Loader2 size={16} className="animate-spin text-muted-foreground" />
                                ) : e2e ? (
                                    <span className="flex items-center gap-1 text-[13px] text-muted-foreground">
                                        <Lock size={13} />
                                        {t('phone.pair.e2e', 'End-to-end encrypted')}
                                    </span>
                                ) : null
                            }
                        />
                    </PhoneGroup>
                    {conn.error && conn.status === 'error' ? <PhoneFootnote>{conn.error}</PhoneFootnote> : null}
                </section>
            )}

            <section>
                <PhoneGroupLabel>{t('phone.pair.pairing', 'Pair')}</PhoneGroupLabel>
                <PhoneGroup>
                    <PhoneRow first icon={<QrCode size={20} />} title={t('phone.pair.scan', 'Scan QR code')} onClick={scan} disabled={busy} />
                    <PhoneRow
                        icon={busy ? <Loader2 size={18} className="animate-spin" /> : <ClipboardPaste size={20} />}
                        title={t('phone.pair.paste', 'Paste pairing link')}
                        onClick={() => void paste()}
                        disabled={busy}
                    />
                </PhoneGroup>
                <PhoneFootnote>{notice ?? t('phone.pair.scanHint', 'On your Mac, open Alma → Settings → Remote Access.')}</PhoneFootnote>
            </section>

            <section>
                <PhoneGroupLabel>{t('phone.pair.where', 'Where Alma runs')}</PhoneGroupLabel>
                <PhoneGroup>
                    {(
                        [
                            { id: 'remote', Icon: Laptop, title: 'phone.pair.mac', desc: 'phone.pair.macDesc' },
                            { id: 'local', Icon: Smartphone, title: 'phone.pair.phoneOnly', desc: 'phone.pair.phoneOnlyDesc' },
                        ] as const
                    ).map(({ id, Icon, title, desc }, i) => (
                        <PhoneRow
                            key={id}
                            first={i === 0}
                            icon={<Icon size={20} />}
                            title={t(title)}
                            subtitle={<span className="whitespace-normal">{t(desc)}</span>}
                            onClick={() => void changeMode(id)}
                            disabled={mode === null}
                            trailing={
                                <span className="flex h-5 w-5 shrink-0 items-center justify-center text-primary">
                                    {mode === id ? <Check size={18} strokeWidth={2.5} /> : null}
                                </span>
                            }
                        />
                    ))}
                </PhoneGroup>
            </section>

            {paired && (
                <section>
                    <PhoneGroup>
                        <PhoneRow first centered destructive title={t('phone.pair.forget', 'Forget this Mac')} onClick={() => setForgetOpen(true)} />
                    </PhoneGroup>
                </section>
            )}

            <PhoneActionSheet
                open={forgetOpen}
                onClose={() => setForgetOpen(false)}
                title={t('phone.pair.forgetConfirm', 'Forget this Mac?')}
                message={t('phone.pair.forgetDesc', 'You’ll scan the code again to reconnect.')}
                actions={[{ id: 'forget', label: t('phone.pair.forget', 'Forget this Mac'), destructive: true, onSelect: () => void forget() }]}
            />
            {scanner}
        </div>
    );
}
