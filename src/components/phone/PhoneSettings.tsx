// Phone Settings. Deliberately small: what the phone can actually decide.
//
//   Your Mac          → pairing / connection (PhoneConnectionScreen)
//   Appearance        → theme, inline
//   On this iPhone    → AI providers, only when Alma runs on the phone
//   About             → version
//
// Everything else (permissions, plugins, agents, channels, MCP, cron, …)
// belongs to the Mac and is edited there; the phone drives that Mac.

import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Bot, ChevronLeft, ChevronRight, Laptop } from 'lucide-react';
import { useI18n, useTheme } from '@/hooks';
import { NewProvidersSettings } from '@/components/settings/NewProvidersSettings';
import { cn } from '@/lib/utils';
import { PhoneConnectionScreen, PhoneFootnote, PhoneGroup, PhoneGroupLabel, PhoneRow, useConnectionSummary } from './PhoneConnectionScreen';
import './phoneI18n';

type Section = 'connection' | 'providers';

interface PhoneSettingsProps {
    /** Desktop tab id the caller asked for ('ios-connection', 'providers', …). */
    initialSection?: string | null;
    onClose: () => void;
}

function sectionFromTab(tab: string | null | undefined): Section | null {
    if (tab === 'ios-connection' || tab === 'connection') return 'connection';
    if (tab === 'providers') return 'providers';
    return null;
}

export function PhoneSettings({ initialSection, onClose }: PhoneSettingsProps) {
    const { t } = useI18n();
    const { theme, setTheme } = useTheme();
    const { conn, label: connLabel, dotClass } = useConnectionSummary();
    const [section, setSection] = useState<Section | null>(() => sectionFromTab(initialSection));
    const [mode, setMode] = useState<'local' | 'remote' | null>(null);
    const [version, setVersion] = useState<string | null>(null);

    useEffect(() => {
        const next = sectionFromTab(initialSection);
        if (next) setSection(next);
    }, [initialSection]);

    useEffect(() => {
        let cancelled = false;
        void window.almaIOSConfig?.getBackendMode().then(m => {
            if (!cancelled) setMode(m);
        });
        void window.almaApp?.getInfo?.().then(info => {
            const build = (info as { build?: string } | undefined)?.build;
            if (!cancelled && info?.version) setVersion(build ? `${info.version} (${build})` : info.version);
        });
        const onMode = (e: Event) => setMode((e as CustomEvent<'local' | 'remote'>).detail);
        window.addEventListener('alma:ios:backend-mode-changed', onMode);
        return () => {
            cancelled = true;
            window.removeEventListener('alma:ios:backend-mode-changed', onMode);
        };
    }, []);

    // Edge-swipe back on the pushed pane, matching the system gesture.
    const swipe = useRef<{ x: number; y: number; edge: boolean } | null>(null);
    const onTouchStart = (e: React.TouchEvent) => {
        const t0 = e.touches[0];
        swipe.current = { x: t0.clientX, y: t0.clientY, edge: t0.clientX <= 28 };
    };
    const onTouchEnd = (e: React.TouchEvent) => {
        const start = swipe.current;
        swipe.current = null;
        if (!start?.edge) return;
        const t0 = e.changedTouches[0];
        if (t0.clientX - start.x > 70 && Math.abs(t0.clientY - start.y) < 60) setSection(null);
    };

    const push = (s: Section) => {
        void window.almaHaptics?.selection();
        setSection(s);
    };

    const detailTitle =
        section === 'connection' ? t('phone.settings.mac', 'Your Mac') : section === 'providers' ? t('phone.settings.providers', 'AI providers') : '';
    const detail = section === 'connection' ? <PhoneConnectionScreen /> : section === 'providers' ? <NewProvidersSettings /> : null;

    const themes = [
        { id: 'system', label: t('phone.settings.themeSystem', 'System') },
        { id: 'light', label: t('phone.settings.themeLight', 'Light') },
        { id: 'dark', label: t('phone.settings.themeDark', 'Dark') },
    ] as const;

    return (
        <div className="flex h-screen w-full flex-col overflow-hidden bg-background text-foreground">
            <div className="relative flex-1 overflow-hidden">
                {/* Root */}
                <Pane pushed={section !== null} role="root">
                    <div className="flex items-end justify-between px-5 pb-2 pt-3">
                        <h1 className="text-[28px] font-bold tracking-tight">{t('phone.settings.title', 'Settings')}</h1>
                        <button type="button" onClick={onClose} className="px-1 pb-1 text-[16px] font-medium text-primary active:opacity-50">
                            {t('phone.sheet.done', 'Done')}
                        </button>
                    </div>
                    <div className="flex flex-1 flex-col gap-7 overflow-y-auto px-4 pb-[max(1.5rem,env(safe-area-inset-bottom))] pt-2">
                        <section>
                            <PhoneGroup>
                                <PhoneRow
                                    first
                                    icon={<Laptop size={20} />}
                                    title={t('phone.settings.mac', 'Your Mac')}
                                    subtitle={
                                        mode === 'remote'
                                            ? conn.peer
                                                ? `${connLabel} · ${conn.peer}`
                                                : connLabel
                                            : t('phone.settings.macNotConnected', 'Not connected')
                                    }
                                    onClick={() => push('connection')}
                                    trailing={
                                        <>
                                            {mode === 'remote' && <span className={cn('h-2 w-2 shrink-0 rounded-full', dotClass)} />}
                                            <ChevronRight size={17} className="shrink-0 text-muted-foreground/60" />
                                        </>
                                    }
                                />
                            </PhoneGroup>
                        </section>

                        <section>
                            <PhoneGroupLabel>{t('phone.settings.appearance', 'Appearance')}</PhoneGroupLabel>
                            <PhoneGroup>
                                <div className="flex items-center gap-3 px-4 py-2.5">
                                    <span className="flex-1 text-left text-[16px]">{t('phone.settings.theme', 'Theme')}</span>
                                    <div className="flex rounded-[9px] bg-muted p-[2px]">
                                        {themes.map(opt => (
                                            <button
                                                key={opt.id}
                                                type="button"
                                                onClick={() => {
                                                    if (opt.id === theme) return;
                                                    void window.almaHaptics?.selection();
                                                    setTheme(opt.id);
                                                }}
                                                className={cn(
                                                    'h-8 rounded-[7px] px-3 text-[13px] font-medium transition-colors',
                                                    theme === opt.id ? 'bg-background text-foreground shadow-sm' : 'text-muted-foreground'
                                                )}
                                            >
                                                {opt.label}
                                            </button>
                                        ))}
                                    </div>
                                </div>
                            </PhoneGroup>
                        </section>

                        {mode === 'local' && (
                            <section>
                                <PhoneGroupLabel>{t('phone.settings.onThisIphone', 'On this iPhone')}</PhoneGroupLabel>
                                <PhoneGroup>
                                    <PhoneRow
                                        first
                                        icon={<Bot size={20} />}
                                        title={t('phone.settings.providers', 'AI providers')}
                                        onClick={() => push('providers')}
                                        trailing={<ChevronRight size={17} className="shrink-0 text-muted-foreground/60" />}
                                    />
                                </PhoneGroup>
                                <PhoneFootnote>{t('phone.settings.providersDesc', 'Keys used when Alma runs on this iPhone')}</PhoneFootnote>
                            </section>
                        )}

                        <section>
                            <PhoneGroupLabel>{t('phone.settings.about', 'About')}</PhoneGroupLabel>
                            <PhoneGroup>
                                <PhoneRow
                                    first
                                    title={t('phone.settings.version', 'Version')}
                                    trailing={<span className="text-[16px] text-muted-foreground">{version ?? '—'}</span>}
                                />
                            </PhoneGroup>
                        </section>
                    </div>
                </Pane>

                {/* Pushed detail */}
                <Pane pushed={section !== null} role="detail" onTouchStart={onTouchStart} onTouchEnd={onTouchEnd}>
                    <div className="flex items-center gap-1 px-2 pb-2 pt-3">
                        <button
                            type="button"
                            onClick={() => setSection(null)}
                            className="flex items-center gap-0.5 py-1 pl-1 pr-2 text-primary active:opacity-50"
                        >
                            <ChevronLeft size={24} />
                            <span className="text-[16px]">{t('phone.settings.title', 'Settings')}</span>
                        </button>
                        <div className="flex-1 truncate text-center text-[16px] font-semibold">{detailTitle}</div>
                        <div className="w-[88px]" />
                    </div>
                    <div
                        key={section ?? 'none'}
                        className={cn('flex-1 overflow-y-auto pb-[max(1.5rem,env(safe-area-inset-bottom))] pt-2', section === 'providers' ? 'px-5' : 'px-4')}
                    >
                        {detail}
                    </div>
                </Pane>
            </div>
        </div>
    );
}

function Pane({
    pushed,
    role,
    children,
    onTouchStart,
    onTouchEnd,
}: {
    pushed: boolean;
    role: 'root' | 'detail';
    children: ReactNode;
    onTouchStart?: (e: React.TouchEvent) => void;
    onTouchEnd?: (e: React.TouchEvent) => void;
}) {
    const isRoot = role === 'root';
    return (
        <div
            className={cn('absolute inset-0 flex flex-col', !isRoot && 'bg-background')}
            onTouchStart={onTouchStart}
            onTouchEnd={onTouchEnd}
            aria-hidden={isRoot ? pushed : !pushed}
            style={{
                transform: isRoot ? (pushed ? 'translateX(-28%)' : 'translateX(0)') : pushed ? 'translateX(0)' : 'translateX(100%)',
                transition: 'transform 320ms cubic-bezier(0.32,0.72,0,1)',
                filter: isRoot && pushed ? 'brightness(0.96)' : 'none',
                boxShadow: !isRoot && pushed ? '-8px 0 24px rgba(0,0,0,0.12)' : 'none',
                pointerEvents: isRoot === !pushed ? 'auto' : 'none',
            }}
        >
            {children}
        </div>
    );
}
