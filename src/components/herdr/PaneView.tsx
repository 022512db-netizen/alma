// One pane: its chat when the agent keeps a transcript Alma can read, its
// terminal otherwise, and a switch between the two; on a remote computer, a
// way to its whole screen too. A port of the iOS
// client's AgentPaneView.

import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { ChevronDown, Monitor, RotateCw } from 'lucide-react';
import { AnimatePresence, MotionConfig, motion } from 'framer-motion';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { useI18n } from '@/hooks/useI18n';
import { cn } from '@/lib/utils';
import { LOCAL_HOST_ID } from '@/lib/herdr/backend';
import { paneRoute, screenRoute, useSelectedHost } from '@/lib/herdr/hooks';
import { useDockedSimulator } from '@/lib/herdr/simulatorLive';
import { SimulatorButton, SimulatorDock } from './RemoteSimulator';
import { restartRunning, type AgentsStore, type AgentsState } from '@/lib/herdr/agentsStore';
import { activityFor } from '@/lib/herdr/activity';
import { conversationTitle, findWorkspace, paneAgentName, paneCanRestart, paneOpensAsChat, shortCwd, type HerdrPane } from '@/lib/herdr/models';
import { ChatView } from './ChatView';
import { ScreenView } from './ScreenView';
import { useHostName } from './HostRouteLine';
import { EASE_OUT, SPRING } from './motion';

type Mode = 'chat' | 'screen';

const SEGMENTS = 'flex items-center rounded-[7px] bg-foreground/[0.045] p-0.5';
const SEGMENT = 'relative flex h-[22px] items-center rounded-[5px] px-2.5 text-[12px] transition-colors';
const SEGMENT_ON = 'text-foreground';
const SEGMENT_OFF = 'text-muted-foreground hover:text-foreground';

/** The chosen segment's raised face, which slides to the next one chosen, as iOS's segmented control does. */
function Thumb({ group }: { group: string }) {
    return (
        <motion.span
            layoutId={group}
            transition={SPRING}
            className="absolute inset-0 rounded-[5px] bg-background shadow-[0_0_0_0.5px_var(--border),0_1px_2px_rgba(0,0,0,0.05)] dark:bg-foreground/[0.1]"
        />
    );
}

const menuItem =
    'flex w-full flex-col items-start gap-0.5 rounded-md px-2.5 py-1.5 text-left outline-none hover:bg-muted focus-visible:bg-muted disabled:pointer-events-none disabled:opacity-50';

function RestartMenu({ store, pane, busy, onDone }: { store: AgentsStore; pane: HerdrPane; busy: boolean; onDone: () => void }) {
    const { t } = useI18n();
    const name = paneAgentName(pane);
    const restart = (then: string | null) => {
        store.restartAgent(pane, then);
        onDone();
    };
    return (
        <div className="flex flex-col">
            <button type="button" disabled={busy} className={menuItem} onClick={() => restart(null)}>
                <span className="flex items-center gap-2 text-[13px]">
                    <RotateCw className="size-3.5 text-muted-foreground" />
                    {t('herdr.restart.restart', { name })}
                </span>
                <span className="pl-[22px] text-[11.5px] text-muted-foreground">{t('herdr.restart.restartDetail')}</span>
            </button>
            <button type="button" disabled={busy} className={menuItem} onClick={() => restart('继续')}>
                <span className="flex items-center gap-2 text-[13px]">
                    <RotateCw className="size-3.5 text-muted-foreground" />
                    {t('herdr.restart.continue')}
                </span>
                <span className="pl-[22px] text-[11.5px] text-muted-foreground">{t('herdr.restart.continueDetail', { prompt: '继续' })}</span>
            </button>
        </div>
    );
}

export function PaneView({ store, agents, pane }: { store: AgentsStore; agents: AgentsState; pane: HerdrPane }) {
    const { t } = useI18n();
    const [mode, setMode] = useState<Mode | null>(null);
    const [menuOpen, setMenuOpen] = useState(false);
    const { host } = useSelectedHost();
    const hostName = useHostName();
    const hostID = store.backend.hostId;
    const docked = useDockedSimulator();
    const dockedHere = docked?.host === hostID ? docked : null;
    useEffect(() => setMode(null), [pane.id]);

    // Read while it is open: on arrival, whenever it moves, and on leaving.
    useEffect(() => {
        const activity = activityFor(store);
        activity.markSeen(pane.id);
        return () => activity.markSeen(pane.id);
    }, [store, pane.id, pane.agentStatus]);

    const snapshot = agents.snapshot;
    const restart = agents.restarts[pane.id];
    // herdr forgets the session for a moment while a restart has the agent
    // quit: stay on the chat through it.
    const chatCapable = paneOpensAsChat(pane) || restartRunning(restart);
    const current: Mode = mode ?? (chatCapable ? 'chat' : 'screen');
    const siblings = snapshot.panes.filter(p => p.tabID === pane.tabID);
    const subtitle = [findWorkspace(snapshot, pane.workspaceID)?.label, pane.agent ? t(`herdr.status.${pane.agentStatus}`) : null, shortCwd(pane.cwd)]
        .filter(Boolean)
        .join(' · ');

    const workspace = findWorkspace(snapshot, pane.workspaceID)?.label;
    const title = (
        <span className="flex min-w-0 items-center gap-2 text-[13px] leading-5" title={subtitle}>
            {workspace && (
                <>
                    <span className="shrink-0 text-muted-foreground">{workspace}</span>
                    <span className="shrink-0 text-[12px] text-muted-foreground/50">/</span>
                </>
            )}
            <span className="truncate font-medium">{conversationTitle(snapshot, pane)}</span>
            {paneCanRestart(pane) && <ChevronDown className="-ml-1 size-3 shrink-0 text-muted-foreground/60" />}
        </span>
    );

    return (
        <MotionConfig reducedMotion="user">
            <div className="flex h-full min-h-0">
                <div className="flex h-full min-h-0 min-w-0 flex-1 flex-col">
                    <div className="flex h-12 shrink-0 items-center gap-3 pr-[18px] pl-[22px]">
                        {paneCanRestart(pane) ? (
                            // Restarting lives here too, for an agent that is idle but stuck.
                            <Popover open={menuOpen} onOpenChange={setMenuOpen}>
                                <PopoverTrigger asChild>
                                    <button type="button" className="-ml-2 min-w-0 rounded-md px-2 py-1 text-left transition-colors hover:bg-foreground/[0.04]">
                                        {title}
                                    </button>
                                </PopoverTrigger>
                                <PopoverContent align="start" className="w-64 p-1">
                                    <RestartMenu store={store} pane={pane} busy={restartRunning(restart)} onDone={() => setMenuOpen(false)} />
                                </PopoverContent>
                            </Popover>
                        ) : (
                            <div className="min-w-0">{title}</div>
                        )}
                        <span className="flex-1" />
                        {siblings.length > 1 && (
                            <div className={SEGMENTS}>
                                {siblings.map((p, i) => (
                                    <Link
                                        key={p.id}
                                        to={paneRoute(store.backend.hostId, p.id)}
                                        title={p.title ?? undefined}
                                        className={cn(SEGMENT, 'tabular-nums', p.id === pane.id ? SEGMENT_ON : SEGMENT_OFF)}
                                    >
                                        {p.id === pane.id && <Thumb group={`herdr-pane-${pane.tabID}`} />}
                                        <span className="relative">{i + 1}</span>
                                    </Link>
                                ))}
                            </div>
                        )}
                        {chatCapable && (
                            <div role="radiogroup" aria-label={t('herdr.pane.view')} className={SEGMENTS}>
                                {(
                                    [
                                        ['chat', t('herdr.pane.chat')],
                                        ['screen', t('herdr.pane.screen')],
                                    ] as const
                                ).map(([m, label]) => (
                                    <button
                                        key={m}
                                        type="button"
                                        role="radio"
                                        aria-checked={current === m}
                                        onClick={() => setMode(m)}
                                        className={cn(SEGMENT, current === m ? SEGMENT_ON : SEGMENT_OFF)}
                                    >
                                        {current === m && <Thumb group="herdr-pane-mode" />}
                                        <span className="relative">{label}</span>
                                    </button>
                                ))}
                            </div>
                        )}
                        <SimulatorButton backend={store.backend} local={hostID === LOCAL_HOST_ID} />
                        {hostID !== LOCAL_HOST_ID && (
                            <Button asChild size="icon-sm" variant="ghost" className="-mr-1.5 text-muted-foreground hover:text-foreground">
                                <Link to={screenRoute(hostID)} title={t('herdr.remoteScreen.open', { name: hostName(host?.id === hostID ? host : null) })}>
                                    <Monitor className="size-4" />
                                </Link>
                            </Button>
                        )}
                    </div>
                    {/* Chat and screen hand over with a quick crossfade; moving between panes, done
                all day, does not animate. */}
                    <AnimatePresence initial={false} mode="wait">
                        <motion.div
                            key={current}
                            initial={{ opacity: 0 }}
                            animate={{ opacity: 1, transition: { duration: 0.18, ease: EASE_OUT } }}
                            exit={{ opacity: 0, transition: { duration: 0.08, ease: EASE_OUT } }}
                            className="flex min-h-0 flex-1 flex-col"
                        >
                            {current === 'chat' ? (
                                <ChatView key={pane.id} store={store} pane={pane} restart={restart} onShowScreen={() => setMode('screen')} />
                            ) : (
                                <ScreenView key={pane.id} store={store} pane={pane} autoFocus={mode === 'screen'} />
                            )}
                        </motion.div>
                    </AnimatePresence>
                </div>
                {dockedHere && (
                    <SimulatorDock key={dockedHere.udid} backend={store.backend} hostName={hostName(host?.id === hostID ? host : null)} target={dockedHere} />
                )}
            </div>
        </MotionConfig>
    );
}
