import { memo, useState, useCallback, useContext, useRef, useEffect, useMemo, useLayoutEffect } from 'react';
import i18n from '@/lib/i18n';
import {
    Play,
    Square,
    RefreshCw,
    ExternalLink,
    Loader2,
    AlertCircle,
    Download,
    FileCode,
    Check,
    ArrowLeft,
    ArrowRight,
    Globe,
    Lock,
    Wand2,
    SquareDashedMousePointer,
    KeyRound,
    UserRound,
    PictureInPicture2,
    Bot,
    Maximize2,
    Minimize2,
    Paperclip,
    FileText,
    Image as ImageIcon,
    Film,
    Languages,
    MessageSquareQuote,
    Layers,
} from 'lucide-react';
import { toast } from 'sonner';
import { ArtifactWorkspaceContext } from '@/contexts/artifactWorkspaceContextDef';
import { useSetAtom, useAtomValue, useAtom } from 'jotai';
import { cn } from '@/lib/utils';
import { stripAnsi } from '@/lib/stripAnsi';
import { composerPrefillAtom, makeComposerPrefill } from '@/atoms/composerPrefill';
import { pendingElementPickAtom, makePendingElementPick, previewHighlightAtom, type PickedElementPayload } from '@/atoms/elementPick';
import {
    browserTabsAtom,
    claimTabForUser,
    isUserOwnedTab,
    makeBlankTab,
    makeTabId,
    openPopupFromTab,
    openTabInEnvironment,
    openUrlInTabs,
    tabLabel,
    type BrowserTab,
    type WorkspaceBrowserState,
} from '@/atoms/browserTabs';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { BrowserTabView, type BrowserTabHandle, type GuestSelection, type WebviewContextMenuParams } from './BrowserTabView';
import { useAddScratchReference } from '@/components/references/scratchReferences';
import { Button } from '@/components/ui/button';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { Pin, PinOff, Plus, X } from 'lucide-react';
import {
    ContextMenu,
    ContextMenuContent,
    ContextMenuItem,
    ContextMenuSeparator,
    ContextMenuSub,
    ContextMenuSubContent,
    ContextMenuSubTrigger,
    ContextMenuTrigger,
} from '@/components/ui/context-menu';
import { loadPinnedBrowserTabs, persistPinnedBrowserTabs, setTabPinned, withPinnedTabs } from '@/lib/browserTabPins';
import { DEFAULT_BROWSER_PARTITION, envColorHex, nextBrowserEnvColor, partitionForEnv, type BrowserEnvironment } from '@/lib/browserEnvironments';
import { DeleteEnvironmentDialog, EnvDot, EnvironmentDialog, EnvironmentsSection } from './BrowserEnvironments';
import { useBrowserEnvironments } from './useBrowserEnvironments';
import {
    guestTranslatorScript,
    shouldOfferTranslation,
    targetLanguageName,
    translationTargetLanguage,
    type InlineTranslationPrepared,
} from '@/lib/inlineTranslation';
import { referencesApiClient } from '@/services';
import { useSettings } from '@/hooks';
import { makeComposerSend, pendingComposerSendAtom } from '@/atoms/references';
import { normalizeSelectionActions, quickAskMessage } from '@/lib/references/selectionActions';

// Keys that should be prevented from scrolling when preview is running (for games etc.)
const GAME_KEYS = new Set(['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight', ' ']);

// In-app browser binding bridge exposed by preload (electron/preload.ts).
interface AlmaIabBridge {
    register: (workspaceId: string, webContentsId: number, meta?: { userOwned?: boolean }) => Promise<{ success: boolean; error?: string }>;
    unregister: (workspaceId: string) => Promise<{ success: boolean }>;
    startInspect?: (workspaceId: string) => Promise<{ success: boolean; error?: string }>;
    stopInspect?: (workspaceId: string) => Promise<{ success: boolean }>;
    onElementPicked?: (callback: (payload: PickedElementPayload) => void) => () => void;
    highlightElement?: (workspaceId: string, selector: string) => Promise<{ success: boolean; error?: string }>;
    highlightRegion?: (workspaceId: string, pageRect: { x: number; y: number; width: number; height: number }) => Promise<{ success: boolean; error?: string }>;
    clearHighlight?: (workspaceId: string) => Promise<{ success: boolean }>;
    pipShow?: (workspaceId?: string) => Promise<{ open: boolean; workspace?: string }>;
    pipHide?: () => Promise<{ open: boolean }>;
    pipStatus?: () => Promise<{ open: boolean; workspace?: string }>;
    reportBrowserVisible?: (workspaceId: string, visible: boolean) => void;
    onGuestOpenUrl?: (callback: (payload: { guestId: number; url: string; disposition: string }) => void) => () => void;
    // The tab strip, mirrored to phones watching the thread (electron/iab-tabs.ts).
    reportTabs?: (workspaceId: string, snapshot: unknown) => void;
    // A phone asked for a tab change; applied exactly like a click on the strip.
    onTabCommand?: (callback: (payload: { workspaceId: string; action: string; id?: string; url?: string }) => void) => () => void;
}

function getIabBridge(): AlmaIabBridge | undefined {
    return (window as unknown as { almaIab?: AlmaIabBridge }).almaIab;
}

// Persistent session partition the preview <webview> runs in. Imported browser
// cookies land here so logins persist and are reused. Must match
// PREVIEW_BROWSER_PARTITION in electron/tools/chromeProfileImporter.ts.
const GUEST_MENU_ITEM = 'flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-left transition-colors hover:bg-muted';
// One button of the selection strip — the same segment the chat and the file
// preview draw over a selection (SelectionReferenceToolbar / QuotePopup).
const STRIP_BUTTON = 'flex items-center gap-1.5 px-2 py-1 transition-colors first:rounded-l-md last:rounded-r-md hover:bg-muted disabled:opacity-60';
// A stable empty list: `?? []` would be a fresh array per render and re-run the tab-report effect.
const NO_TABS: BrowserTab[] = [];

export const PREVIEW_BROWSER_PARTITION = DEFAULT_BROWSER_PARTITION;

// Chromium-family profile importer bridge exposed by preload (electron/preload.ts).
interface ImportableProfile {
    id: string;
    source: string;
    appName: string;
    profileName: string;
    profileDirectoryName: string;
    profilePath: string;
    rootPath: string;
    hasCookies: boolean;
    gaiaName?: string;
    userName?: string;
}
interface AlmaBrowserProfileBridge {
    list: () => Promise<{ success: boolean; error?: string; profiles: ImportableProfile[] }>;
    import: (opts: {
        source: string;
        profilePath: string;
        cookieDomainAllowlist?: string[];
        targetPartition?: string;
    }) => Promise<{ success: boolean; error?: string; discovered: number; imported: number; skippedInvalid: number; failed: number }>;
}
function getBrowserProfileBridge(): AlmaBrowserProfileBridge | undefined {
    return (window as unknown as { almaBrowserProfile?: AlmaBrowserProfileBridge }).almaBrowserProfile;
}

/**
 * The segmented strip over a selection in a guest page — the same one a
 * selection in a message or a document gets, minus 引用 (the page is not a
 * message to quote back into). Sits above the first selected line, centred on
 * it, and steps below when the line is at the top of the viewport; kept inside
 * the browser pane so a selection at an edge does not push it out of view.
 */
function GuestSelectionStrip({
    selection,
    container,
    onScratch,
    onTranslate,
    actions,
    onAction,
}: {
    selection: GuestSelection;
    container: HTMLDivElement | null;
    onScratch: () => void;
    onTranslate?: () => void;
    actions: { label: string; prompt: string }[];
    onAction: (prompt: string) => void;
}) {
    const ref = useRef<HTMLDivElement>(null);
    const [size, setSize] = useState({ width: 0, height: 28 });
    useLayoutEffect(() => {
        const el = ref.current;
        if (el) setSize({ width: el.offsetWidth, height: el.offsetHeight });
    }, [selection, actions.length, onTranslate]);
    const paneWidth = container?.clientWidth ?? selection.viewport.width;
    const paneHeight = container?.clientHeight ?? selection.viewport.height;
    const { rect } = selection;
    const GAP = 8;
    const above = rect.y - GAP - size.height;
    const below = rect.y + Math.min(rect.height, 24) + GAP;
    const top = above >= 4 ? above : Math.min(below, Math.max(4, paneHeight - size.height - 4));
    const left = Math.min(Math.max(8, rect.x + rect.width / 2 - size.width / 2), Math.max(8, paneWidth - size.width - 8));
    return (
        <div
            ref={ref}
            role="toolbar"
            data-testid="guest-selection-strip"
            className={cn(
                'absolute z-30 animate-in fade-in zoom-in-95 duration-150',
                'flex items-stretch divide-x divide-border rounded-md [&>*]:whitespace-nowrap',
                'border border-border bg-popover text-xs font-medium text-popover-foreground shadow-md'
            )}
            style={{ left, top, width: 'max-content', visibility: size.width ? 'visible' : 'hidden' }}
            // The guest keeps its selection while the strip is clicked: nothing
            // here takes focus away from it before the action reads it.
            onMouseDown={e => e.preventDefault()}
        >
            <button type="button" onClick={onScratch} className={STRIP_BUTTON} aria-label={i18n.t('references.scratch.add')}>
                <Paperclip size={12} />
                <span>{i18n.t('references.scratch.add')}</span>
            </button>
            {onTranslate && (
                <button type="button" onClick={onTranslate} className={STRIP_BUTTON} aria-label={i18n.t('translate.action')}>
                    <Languages size={12} />
                    <span>{i18n.t('translate.action')}</span>
                </button>
            )}
            {actions.map(action => (
                <button key={action.label} type="button" onClick={() => onAction(action.prompt)} className={STRIP_BUTTON}>
                    <MessageSquareQuote size={12} />
                    <span>{action.label}</span>
                </button>
            ))}
        </div>
    );
}

export const PreviewContainer = memo(function PreviewContainer({ isVisible = true }: { isVisible?: boolean }) {
    // Focus mode belongs to the dock's own context (the one that owns its
    // width), so a workspace state change can't knock the preview out of it.
    const panel = useContext(ArtifactWorkspaceContext);

    // Escape leaves focus mode — the standard way out of anything that took
    // over the screen, and the only one available once the chat is hidden.
    useEffect(() => {
        if (!panel?.isFocusMode) return;
        const onKey = (e: KeyboardEvent) => {
            if (e.key === 'Escape') panel.setFocusMode(false);
        };
        window.addEventListener('keydown', onKey);
        return () => window.removeEventListener('keydown', onKey);
    }, [panel]);

    const { previewServer, startPreview, stopPreview, workspaceId, getHtmlFiles, fileTree, isResizing } = useArtifactWorkspaceContext();
    const logEndRef = useRef<HTMLDivElement>(null);
    const [htmlFiles, setHtmlFiles] = useState<string[]>([]);
    const [showFileSelector, setShowFileSelector] = useState(false);
    const [selectedHtmlFile, setSelectedHtmlFile] = useState<string | null>(null);
    const [addressBarValue, setAddressBarValue] = useState('');
    const addressInputRef = useRef<HTMLInputElement>(null);

    // ---- Multi-tab browser state -------------------------------------------
    // Tabs live in a jotai atom keyed by workspace so they survive this panel
    // unmounting (sidebar close / tab switch). Live <webview>s are owned by the
    // BrowserTabView children; the active one is bound to IabManager via CDP.
    const [browserState, setBrowserState] = useAtom(browserTabsAtom);
    const wsKey = workspaceId || '__none__';
    const wsBrowser = browserState[wsKey];
    const tabs = wsBrowser?.tabs ?? NO_TABS;
    const activeTabId = wsBrowser?.activeTabId ?? '';
    const activeTab = tabs.find(t => t.id === activeTabId);
    // The tab bound to `alma iab`: the agent's own tab while it exists, else the
    // active one. Binding the agent's tab lets it browse behind a page the user
    // is reading; binding a user page flags it `userOwned`, so main asks for a
    // separate agent tab instead of navigating the user's page away.
    const agentTabId = wsBrowser?.agentTabId;
    // A pinned tab is never the agent's, even if the agent opened it once.
    const boundTabId = agentTabId && tabs.some(t => t.id === agentTabId && !t.pinned) ? agentTabId : activeTabId;
    const boundTab = tabs.find(t => t.id === boundTabId);
    const boundUserOwned = isUserOwnedTab(boundTab);
    const tabRefs = useRef<Map<string, BrowserTabHandle>>(new Map());
    const wcIdByTab = useRef<Map<string, number>>(new Map());
    // Bumped when a tab's guest comes up or goes away, so the strip published
    // to phones carries current WebContents ids (refs alone would not re-run
    // the publish effect).
    const [wcReadyTick, setWcReadyTick] = useState(0);

    const tabsRef = useRef(tabs);
    tabsRef.current = tabs;
    // Bind one tab's guest to IabManager, flagged by who owns its page.
    const bindTab = useCallback(
        (tabId: string) => {
            const iab = getIabBridge();
            const wcId = tabId ? wcIdByTab.current.get(tabId) : undefined;
            if (!iab || !workspaceId || typeof wcId !== 'number') return;
            const t = tabsRef.current.find(x => x.id === tabId);
            void iab.register(workspaceId, wcId, { userOwned: isUserOwnedTab(t) });
        },
        [workspaceId]
    );

    const currentUrl = activeTab?.url ?? '';
    const isLoading = activeTab?.loading ?? false;

    const setWsBrowser = useCallback(
        (updater: (s: WorkspaceBrowserState) => WorkspaceBrowserState) => {
            setBrowserState(prev => {
                const cur = prev[wsKey] ?? { tabs: [], activeTabId: '' };
                return { ...prev, [wsKey]: updater(cur) };
            });
        },
        [setBrowserState, wsKey]
    );
    const updateTab = useCallback(
        (tabId: string, patch: Partial<BrowserTab>) => {
            setWsBrowser(s => ({ ...s, tabs: s.tabs.map(t => (t.id === tabId ? { ...t, ...patch } : t)) }));
        },
        [setWsBrowser]
    );

    const isRunning = previewServer?.status === 'running';
    const isStarting = previewServer?.status === 'starting';
    const isInstalling = previewServer?.status === 'installing';
    const hasError = previewServer?.status === 'error';
    const previewUrl = previewServer?.url;
    const logOutput = previewServer?.logOutput;

    // Check if index.html exists at root
    const hasRootIndexHtml = fileTree.some(node => node.name === 'index.html' && node.type === 'file');

    // Handle start preview with file selection logic
    const handleStartPreview = useCallback(async () => {
        // If index.html exists at root and no file is selected, start directly
        if (hasRootIndexHtml && !selectedHtmlFile) {
            startPreview();
            return;
        }

        // If file is already selected, start with that file
        if (selectedHtmlFile) {
            startPreview(selectedHtmlFile);
            return;
        }

        // Need to check available HTML files
        const files = await getHtmlFiles();
        setHtmlFiles(files);

        // If no HTML files found, show error
        if (files.length === 0) {
            startPreview(); // This will show the backend error
            return;
        }

        // If only one HTML file, use it directly
        if (files.length === 1) {
            startPreview(files[0]);
            return;
        }

        // Multiple HTML files - show selector
        setShowFileSelector(true);
    }, [hasRootIndexHtml, selectedHtmlFile, getHtmlFiles, startPreview]);

    // Handle file selection
    const handleSelectFile = useCallback(
        (file: string) => {
            setSelectedHtmlFile(file);
            setShowFileSelector(false);
            startPreview(file);
        },
        [startPreview]
    );

    const canGoBack = activeTab?.canGoBack ?? false;
    const canGoForward = activeTab?.canGoForward ?? false;

    const setComposerPrefill = useSetAtom(composerPrefillAtom);
    const setPendingElementPick = useSetAtom(pendingElementPickAtom);
    const [isInspecting, setIsInspecting] = useState(false);
    // Mirror for webview event handlers, so they can react to the latest
    // inspect state without re-subscribing the listeners on every toggle.
    const isInspectingRef = useRef(false);
    isInspectingRef.current = isInspecting;

    // 「加入参考」from the page: a right-click inside the guest page gets Alma's
    // own menu (the guest cannot draw ours), offering the selection, the image
    // or media under the pointer, and the whole page — each goes on the table
    // for 30 minutes without leaving the conversation.
    const addScratch = useAddScratchReference();
    const [guestMenu, setGuestMenu] = useState<WebviewContextMenuParams | null>(null);
    const containerRef = useRef<HTMLDivElement | null>(null);
    const capturePage = useCallback(async () => {
        const handle = tabRefs.current.get(activeTabId);
        if (!handle || !currentUrl) return;
        const page = await handle.executeJavaScript<{ title: string; text: string }>(
            '({ title: document.title, text: (document.body ? document.body.innerText : "").slice(0, 50000) })'
        );
        await addScratch({
            kind: 'web',
            payload: { url: currentUrl, title: page?.title || activeTab?.title || undefined, text: page?.text || undefined },
            workspaceId,
        });
    }, [activeTabId, currentUrl, activeTab?.title, addScratch, workspaceId]);
    const captureFromMenu = useCallback(
        async (what: 'selection' | 'image' | 'media' | 'page') => {
            const params = guestMenu;
            setGuestMenu(null);
            if (!params) return;
            const pageUrl = params.pageURL || currentUrl;
            const title = activeTab?.title || params.titleText || undefined;
            if (what === 'page') return capturePage();
            if (what === 'selection') return addScratch({ kind: 'text', payload: { text: params.selectionText, url: pageUrl, title }, workspaceId });
            if (what === 'image') return addScratch({ kind: 'image', payload: { url: params.srcURL }, workspaceId });
            return addScratch({ kind: 'media', payload: { url: params.srcURL, mediaType: params.mediaType === 'audio' ? 'audio/*' : 'video/*' }, workspaceId });
        },
        [guestMenu, currentUrl, activeTab?.title, capturePage, addScratch, workspaceId]
    );
    // 「翻译」 from the page: the selection is rewritten in the UI language where
    // it stands, inside the guest document, until clicked. The guest runs the
    // same translator as the chat (src/lib/inlineTranslation/core.ts,
    // serialised into it); the tool model call happens here, in the host.
    const [guestTranslating, setGuestTranslating] = useState<{ x: number; y: number } | null>(null);
    const translateGuestSelection = useCallback(
        async (at: { x: number; y: number }) => {
            const handle = tabRefs.current.get(activeTabId);
            if (!handle) return;
            const translator = guestTranslatorScript();
            const prepared = await handle.executeJavaScript<InlineTranslationPrepared | null>(
                `(() => { const t = ${translator}; const s = document.getSelection(); if (!s || s.rangeCount === 0 || s.isCollapsed) return null; return t.prepare(s.getRangeAt(0)); })()`
            );
            if (!prepared) return;
            setGuestTranslating(at);
            try {
                const translations = await referencesApiClient.translateSegments(prepared.segments, targetLanguageName(translationTargetLanguage()));
                await handle.executeJavaScript<boolean>(
                    `(() => { const t = ${translator}; const id = ${JSON.stringify(prepared.jobId)}; const ok = t.apply(id, ${JSON.stringify(translations)}); if (!ok) t.cancel(id); const s = document.getSelection(); if (s) s.removeAllRanges(); return ok; })()`
                );
            } catch (err) {
                await handle.executeJavaScript(`(() => { const t = ${translator}; t.cancel(${JSON.stringify(prepared.jobId)}); })()`);
                toast.error(err instanceof Error && err.message ? err.message : i18n.t('translate.failed'));
            } finally {
                setGuestTranslating(null);
            }
        },
        [activeTabId]
    );
    const translateFromMenu = useCallback(() => {
        const params = guestMenu;
        setGuestMenu(null);
        if (!params) return;
        return translateGuestSelection({ x: params.x, y: params.y });
    }, [guestMenu, translateGuestSelection]);
    // Selecting text in the page brings up the strip a selection in a message
    // gets (Been: 右键才能唤出加入参考, 不够直觉): 加入参考 / 翻译 / the quick-ask
    // actions from Settings › Chat. The guest preload reports the selection and
    // its rect; the strip is the host's, drawn over the <webview>.
    const [guestSelection, setGuestSelection] = useState<GuestSelection | null>(null);
    const { settings } = useSettings();
    const selectionActions = useMemo(() => normalizeSelectionActions(settings?.chat?.selectionActions), [settings?.chat?.selectionActions]);
    const setPendingSend = useSetAtom(pendingComposerSendAtom);
    const selectionSource = useCallback(() => {
        const title = activeTab?.title?.trim();
        return currentUrl ? (title ? `${title} — ${currentUrl}` : currentUrl) : null;
    }, [activeTab?.title, currentUrl]);
    const scratchSelection = useCallback(() => {
        const sel = guestSelection;
        setGuestSelection(null);
        if (!sel) return;
        void addScratch({ kind: 'text', payload: { text: sel.text, url: currentUrl || undefined, title: activeTab?.title || undefined }, workspaceId });
    }, [guestSelection, currentUrl, activeTab?.title, addScratch, workspaceId]);
    const translateSelection = useCallback(() => {
        const sel = guestSelection;
        setGuestSelection(null);
        if (!sel) return;
        void translateGuestSelection({ x: sel.rect.x, y: sel.rect.y });
    }, [guestSelection, translateGuestSelection]);
    const quickAskSelection = useCallback(
        (prompt: string) => {
            const sel = guestSelection;
            setGuestSelection(null);
            if (!sel) return;
            const source = selectionSource();
            setPendingSend(makeComposerSend(source ? `${quickAskMessage(prompt, sel.text)}\n\n— ${source}` : quickAskMessage(prompt, sel.text)));
        },
        [guestSelection, selectionSource, setPendingSend]
    );
    // The strip belongs to the active tab's page: leaving the tab, the page or
    // the browser takes it away.
    useEffect(() => {
        setGuestSelection(null);
    }, [activeTabId, isVisible]);
    useEffect(() => {
        if (!guestMenu) return;
        const onKey = (e: KeyboardEvent) => {
            if (e.key === 'Escape') setGuestMenu(null);
        };
        window.addEventListener('keydown', onKey);
        return () => window.removeEventListener('keydown', onKey);
    }, [guestMenu]);

    // Inspect mode (review mode): a picker overlay in the webview lets the user
    // click any number of elements, describing a change for each in an in-page
    // panel and queueing them up. On Send the whole batch (each element's
    // selector + CSS provenance + viewport box + the user's note) is auto-sent
    // to the chat as one message — no screenshot.
    const handleToggleInspect = useCallback(async () => {
        const iab = getIabBridge();
        if (!workspaceId || !iab?.startInspect || !iab.stopInspect) return;
        if (isInspecting) {
            setIsInspecting(false);
            await iab.stopInspect(workspaceId);
            bindTab(boundTabId);
        } else {
            // The picker works on the page the user SEES. While the agent has
            // its own tab that one is bound; hand the binding to the active tab
            // for the inspect session and give it back on stop.
            if (boundTabId !== activeTabId) bindTab(activeTabId);
            const r = await iab.startInspect(workspaceId);
            if (r?.success) setIsInspecting(true);
        }
    }, [isInspecting, workspaceId, boundTabId, activeTabId, bindTab]);

    // Browser-profile reuse: import a Chromium-family profile's cookies into the
    // preview session so the in-app browser is already logged in (parity with
    // Codex's "open browser" side panel that loads a Chrome profile).
    const [showProfilePicker, setShowProfilePicker] = useState(false);
    const [profiles, setProfiles] = useState<ImportableProfile[]>([]);
    const [profilesLoading, setProfilesLoading] = useState(false);
    const [importingId, setImportingId] = useState<string | null>(null);

    // Picture-in-Picture: pop the preview into a floating always-on-top mirror
    // so the user can watch the agent drive it while working elsewhere.
    const [pipOpen, setPipOpen] = useState(false);
    const handleTogglePip = useCallback(async () => {
        const iab = getIabBridge();
        if (!iab?.pipShow || !iab.pipHide) return;
        if (pipOpen) {
            await iab.pipHide();
            setPipOpen(false);
        } else {
            const r = await iab.pipShow(workspaceId || undefined);
            setPipOpen(!!r?.open);
        }
    }, [pipOpen, workspaceId]);
    // Reflect PIP state on mount and keep it in sync: the PIP window lives in the
    // main process and the user can close it from the window's own close button,
    // so a mount-only read would leave this toolbar button stuck "on". Reconcile
    // on a light interval and whenever the main window regains focus.
    useEffect(() => {
        const iab = getIabBridge();
        if (!iab?.pipStatus) return;
        let cancelled = false;
        const sync = () => {
            void iab.pipStatus?.().then(s => {
                if (!cancelled) setPipOpen(!!s?.open);
            });
        };
        sync();
        const interval = setInterval(sync, 2000);
        window.addEventListener('focus', sync);
        return () => {
            cancelled = true;
            clearInterval(interval);
            window.removeEventListener('focus', sync);
        };
    }, []);

    const handleProfilePickerOpen = useCallback(async (open: boolean) => {
        setShowProfilePicker(open);
        if (!open) return;
        const bridge = getBrowserProfileBridge();
        if (!bridge) return;
        setProfilesLoading(true);
        try {
            const res = await bridge.list();
            setProfiles(res.success ? res.profiles : []);
        } catch {
            setProfiles([]);
        } finally {
            setProfilesLoading(false);
        }
    }, []);

    const handleImportProfile = useCallback(
        async (profile: ImportableProfile) => {
            const bridge = getBrowserProfileBridge();
            if (!bridge) return;
            setImportingId(profile.id);
            try {
                const res = await bridge.import({
                    source: profile.source,
                    profilePath: profile.profilePath,
                    // Into the environment of the tab on screen: that is the one being signed in.
                    targetPartition: partitionForEnv(activeTab?.envId),
                });
                if (res.success) {
                    toast.success(i18n.t('artifactsUi.importedCookies', { n: res.imported, app: profile.appName }), {
                        description: i18n.t('artifactsUi.importedCookiesDesc'),
                    });
                    setShowProfilePicker(false);
                    // Reload so the freshly-imported cookies are sent on the next request.
                    if (currentUrl) tabRefs.current.get(activeTabId)?.reload();
                } else {
                    toast.error(i18n.t('artifactsUi.importProfileFailed'), { description: res.error });
                }
            } catch (e) {
                toast.error(i18n.t('artifactsUi.importProfileFailed'), { description: e instanceof Error ? e.message : String(e) });
            } finally {
                setImportingId(null);
            }
        },
        [currentUrl, activeTabId, activeTab?.envId]
    );

    useEffect(() => {
        const iab = getIabBridge();
        if (!workspaceId || !iab?.onElementPicked) return;
        const off = iab.onElementPicked(payload => {
            if (payload?.workspaceId && payload.workspaceId !== workspaceId) return;
            setIsInspecting(false);
            if (payload?.cancelled || !(payload?.items && payload.items.length)) return;
            setPendingElementPick(makePendingElementPick(payload));
        });
        return off;
    }, [workspaceId, setPendingElementPick]);

    // The inspect overlay lives inside the active tab's guest page. Switching
    // tabs (activeTabId change) rebinds IabManager to a different guest, so tear
    // down inspect mode + its CDP session. A full page navigation within a tab is
    // handled by BrowserTabView.onDidNavigate; in-page (SPA) navigation leaves
    // the overlay — and the user's queued review — alive.
    useEffect(() => {
        if (!isInspecting) return;
        return () => {
            setIsInspecting(false);
            const iab = getIabBridge();
            if (workspaceId && iab?.stopInspect) void iab.stopInspect(workspaceId);
            // Inspect borrowed the binding for the active tab; return it.
            bindTab(boundTabId);
        };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [isInspecting, activeTabId, workspaceId]);

    // Hover-to-highlight: when the user hovers an element row in a chat
    // picked-elements card, draw the inspector overlay over the matching
    // element in this preview. `Overlay.highlightNode` replaces any prior
    // highlight, so switching rows just re-highlights — no clear/flicker.
    const highlightSelector = useAtomValue(previewHighlightAtom);
    useEffect(() => {
        const iab = getIabBridge();
        if (!workspaceId || !currentUrl || !iab?.highlightElement || !iab.clearHighlight) return;
        if (highlightSelector && typeof highlightSelector === 'object' && 'pageRect' in highlightSelector) {
            // A region pick: highlight the exact drawn box, not an element.
            void iab.highlightRegion?.(workspaceId, highlightSelector.pageRect);
        } else if (typeof highlightSelector === 'string') {
            void iab.highlightElement(workspaceId, highlightSelector);
        } else {
            void iab.clearHighlight(workspaceId);
        }
    }, [highlightSelector, workspaceId, currentUrl]);

    // Clear a leftover highlight when the preview unmounts (or rebinds).
    useEffect(() => {
        return () => {
            const iab = getIabBridge();
            if (workspaceId && iab?.clearHighlight) void iab.clearHighlight(workspaceId);
        };
    }, [workspaceId]);

    // Drop the preview failure (message + log) into the chat composer so the user
    // can one-click ask the AI to fix it.
    const handleSendErrorToChat = useCallback(() => {
        const log = stripAnsi(previewServer?.logOutput || '').trim();
        const err = (previewServer?.lastError || '').trim();
        const body = [
            'The preview server failed to start. Please diagnose and fix the issue so it runs.',
            err ? `\nError: ${err}` : '',
            log ? `\nServer log:\n\`\`\`\n${log.slice(-4000)}\n\`\`\`` : '',
        ]
            .filter(Boolean)
            .join('\n');
        // autoSubmit: fire the fix request straight into the chat instead of
        // just parking it in the composer for a manual send.
        setComposerPrefill(makeComposerPrefill(body, true));
    }, [previewServer?.logOutput, previewServer?.lastError, setComposerPrefill]);

    const handleStop = useCallback(() => {
        void stopPreview();
    }, [stopPreview]);

    const handleRefresh = useCallback(() => {
        tabRefs.current.get(activeTabId)?.reload();
    }, [activeTabId]);

    const handleOpenExternal = useCallback(() => {
        if (!currentUrl) return;
        // Open in the OS default browser (shell.openExternal), not a new
        // in-app window. Fall back to window.open only if the bridge is absent.
        if (window.systemFile?.openExternal) {
            void window.systemFile.openExternal(currentUrl);
        } else {
            window.open(currentUrl, '_blank');
        }
    }, [currentUrl]);

    // Navigate the active tab. A tab with a live <webview> navigates imperatively
    // (loadURL); a blank tab gets its url set, which mounts a <webview> for it.
    const navigateActiveTo = useCallback(
        (url: string) => {
            if (!activeTabId) return;
            const handle = tabRefs.current.get(activeTabId);
            if (handle && handle.getWebContentsId() != null) {
                updateTab(activeTabId, { loading: true });
                handle.loadURL(url);
            } else {
                updateTab(activeTabId, { url, loading: true });
            }
        },
        [activeTabId, updateTab]
    );

    // Handle address bar submission
    const handleAddressSubmit = useCallback(
        (e: React.FormEvent) => {
            e.preventDefault();
            let url = addressBarValue.trim();
            if (!url) return;

            // Add protocol if missing
            if (!url.startsWith('http://') && !url.startsWith('https://')) {
                // Check if it looks like a localhost URL
                if (url.startsWith('localhost') || url.match(/^[\d.:]+/)) {
                    url = `http://${url}`;
                } else {
                    url = `https://${url}`;
                }
            }

            // Typing a URL is the person taking this tab: if it was the agent's,
            // the agent gets a fresh one next time instead of steering this one.
            setWsBrowser(s => claimTabForUser(s, activeTabId));
            navigateActiveTo(url);
        },
        [addressBarValue, activeTabId, navigateActiveTo, setWsBrowser]
    );

    const handleGoBack = useCallback(() => {
        tabRefs.current.get(activeTabId)?.goBack();
    }, [activeTabId]);

    const handleGoForward = useCallback(() => {
        tabRefs.current.get(activeTabId)?.goForward();
    }, [activeTabId]);

    const isSecure = currentUrl.startsWith('https://');

    // --- Tab lifecycle ------------------------------------------------------
    // Seed a workspace's strip: its remembered pinned tabs (lib/browserTabPins.ts)
    // plus the blank tab every strip starts with; a strip that already exists
    // only gets the pins it is missing.
    useEffect(() => {
        if (!workspaceId) return;
        const pins = loadPinnedBrowserTabs(workspaceId);
        setWsBrowser(s => withPinnedTabs(s, pins, makeTabId, makeBlankTab));
    }, [workspaceId, setWsBrowser]);
    // Remember the pinned subset whenever the strip changes. An unseeded strip
    // (no tabs yet) says nothing about pins and must not erase them.
    const liveTabs = wsBrowser?.tabs;
    useEffect(() => {
        if (!workspaceId || !liveTabs?.length) return;
        persistPinnedBrowserTabs(workspaceId, liveTabs);
    }, [workspaceId, liveTabs]);

    const handleTogglePin = useCallback(
        (tabId: string) => {
            setWsBrowser(s => {
                const tab = s.tabs.find(t => t.id === tabId);
                return tab ? setTabPinned(s, tabId, !tab.pinned) : s;
            });
        },
        [setWsBrowser]
    );

    const handleNewTab = useCallback(
        (envId?: string) => {
            const t = makeBlankTab(envId);
            setWsBrowser(s => ({ ...s, tabs: [...s.tabs, t], activeTabId: t.id }));
            setTimeout(() => addressInputRef.current?.focus(), 0);
        },
        [setWsBrowser]
    );

    // Environments (Been): separate sign-ins, like Firefox containers.
    const browserEnvs = useBrowserEnvironments();
    const envById = useMemo(() => new Map(browserEnvs.envs.map(e => [e.id, e])), [browserEnvs.envs]);
    const activeEnv = activeTab?.envId ? envById.get(activeTab.envId) : undefined;
    // The create/edit dialog; `then` runs with a freshly created environment
    // (the tab or new tab that asked for it opens in it).
    const [envDialog, setEnvDialog] = useState<{ env: BrowserEnvironment | null; then?: (env: BrowserEnvironment) => void } | null>(null);
    const [envToDelete, setEnvToDelete] = useState<BrowserEnvironment | null>(null);
    const handleOpenTabInEnv = useCallback(
        (tabId: string, envId: string | undefined) => {
            setWsBrowser(s => openTabInEnvironment(s, tabId, envId ?? 'default'));
        },
        [setWsBrowser]
    );
    const handleEnvDialogSubmit = useCallback(
        async (name: string, color: string) => {
            const dialog = envDialog;
            if (!dialog) return;
            if (dialog.env) {
                await browserEnvs.update(dialog.env.id, { name, color });
                return;
            }
            const env = await browserEnvs.create(name, color);
            dialog.then?.(env);
        },
        [envDialog, browserEnvs]
    );

    const handleSelectTab = useCallback(
        (tabId: string) => {
            setWsBrowser(s => ({ ...s, activeTabId: tabId }));
            // Inspect mode was bound to the previously-active tab.
            setIsInspecting(false);
        },
        [setWsBrowser]
    );

    const handleCloseTab = useCallback(
        (tabId: string) => {
            setWsBrowser(s => {
                const idx = s.tabs.findIndex(t => t.id === tabId);
                // A pinned tab is closed by unpinning it first, like a browser's.
                if (idx < 0 || s.tabs[idx].pinned) return s;
                const remaining = s.tabs.filter(t => t.id !== tabId);
                if (remaining.length === 0) {
                    const t = makeBlankTab();
                    return { tabs: [t], activeTabId: t.id };
                }
                let nextActive = s.activeTabId;
                if (s.activeTabId === tabId) {
                    const neighbour = s.tabs[idx + 1] ?? s.tabs[idx - 1];
                    nextActive = neighbour ? neighbour.id : remaining[0].id;
                }
                return { ...s, tabs: remaining, activeTabId: nextActive, agentTabId: s.agentTabId === tabId ? undefined : s.agentTabId };
            });
            tabRefs.current.delete(tabId);
            wcIdByTab.current.delete(tabId);
            setWcReadyTick(n => n + 1);
        },
        [setWsBrowser]
    );

    // A tab reported its (re)ready guest WebContents id. Remember it, and if this
    // is the bound tab, (re)bind it to IabManager so the agent drives it.
    const handleTabReady = useCallback(
        (tabId: string, wcId: number) => {
            wcIdByTab.current.set(tabId, wcId);
            setWcReadyTick(n => n + 1);
            if (tabId === boundTabId && workspaceId) {
                const iab = getIabBridge();
                void iab?.register(workspaceId, wcId, { userOwned: boundUserOwned });
            }
        },
        [boundTabId, boundUserOwned, workspaceId]
    );

    // A page in one of our tabs asked for a popup (target="_blank" / window.open),
    // or the person Cmd/Ctrl+clicked a link in it. Main denied the detached
    // native window and tells us which guest asked; we open the URL as a tab
    // right after that opener, like any tabbed browser (Been: the popup window
    // felt out of place next to a tab strip). Chromium reports Cmd/Ctrl+click
    // and middle-click as 'background-tab': the new tab is queued beside the
    // page without leaving it, like every browser (Been: a same-site link he
    // wanted in a second tab while he kept reading). Only the container that
    // owns the opener acts — other workspaces' panels see a guest id they never
    // registered and ignore it.
    useEffect(() => {
        const iab = getIabBridge();
        if (!iab?.onGuestOpenUrl) return;
        return iab.onGuestOpenUrl(({ guestId, url, disposition }) => {
            let openerTabId: string | undefined;
            for (const [tabId, wcId] of wcIdByTab.current) {
                if (wcId === guestId) openerTabId = tabId;
            }
            if (!openerTabId) return;
            setWsBrowser(s => openPopupFromTab(s, openerTabId, url, { background: disposition === 'background-tab' }));
        });
    }, [setWsBrowser]);

    // Tell main whether the Browser panel is currently visible to the user, so it
    // can auto-suppress the floating PIP mirror when you can already see the page
    // (and auto-show it once the panel is hidden). Report false on unmount.
    useEffect(() => {
        const iab = getIabBridge();
        if (!iab?.reportBrowserVisible || !workspaceId) return;
        iab.reportBrowserVisible(workspaceId, isVisible);
        return () => iab.reportBrowserVisible?.(workspaceId, false);
    }, [workspaceId, isVisible]);

    // Switching to (or opening) a tab always shows that tab's own URL — even if
    // the address bar is focused. Without this, opening a blank tab while the bar
    // is focused keeps the previous tab's URL, and typing appends to it (e.g.
    // "https://x.com" + "example.org" → a garbage address).
    // eslint-disable-next-line react-hooks/exhaustive-deps
    useEffect(() => setAddressBarValue(activeTab?.url ?? ''), [activeTabId]);

    // Reflect a committed URL change within the *same* tab (redirect, link click,
    // back/forward) — but never clobber what the user is actively typing.
    useEffect(() => {
        if (document.activeElement === addressInputRef.current) return;
        setAddressBarValue(activeTab?.url ?? '');
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [activeTab?.url]);

    // Bind the bound tab (see boundTabId) to IabManager (workspace-keyed);
    // rebind when it changes or its ownership does, release on unmount.
    // Exactly one tab is ever bound.
    useEffect(() => {
        if (!workspaceId) return;
        const iab = getIabBridge();
        if (!iab) return;
        const wcId = boundTabId ? wcIdByTab.current.get(boundTabId) : undefined;
        if (typeof wcId === 'number') void iab.register(workspaceId, wcId, { userOwned: boundUserOwned });
        return () => {
            void iab.unregister(workspaceId);
        };
    }, [workspaceId, boundTabId, boundUserOwned]);

    // Publish the strip for phones watching this thread: which tabs exist,
    // which is active, and each one's guest (a phone viewing a tab other than
    // the agent-bound one binds that guest under a viewer key).
    useEffect(() => {
        const iab = getIabBridge();
        if (!iab?.reportTabs || !workspaceId) return;
        iab.reportTabs(workspaceId, {
            activeTabId,
            tabs: tabs.map(t => ({
                id: t.id,
                url: t.url,
                title: t.title ?? '',
                loading: !!t.loading,
                pinned: !!t.pinned,
                agent: t.id === agentTabId && !t.pinned,
                webContentsId: wcIdByTab.current.get(t.id) ?? null,
            })),
        });
        // wcReadyTick is the guest-id change signal.
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [workspaceId, tabs, activeTabId, agentTabId, wcReadyTick]);
    // No strip once this browser unmounts (the phone falls back to the
    // workspace's bound target alone).
    useEffect(() => {
        const iab = getIabBridge();
        if (!iab?.reportTabs || !workspaceId) return;
        return () => iab.reportTabs?.(workspaceId, null);
    }, [workspaceId]);

    // Tab commands from a phone (view / close / new / navigate), applied
    // through the same handlers the strip's own clicks use.
    const tabCommandHandlers = useRef({ handleSelectTab, handleCloseTab, handleNewTab, navigateActiveTo, setWsBrowser });
    tabCommandHandlers.current = { handleSelectTab, handleCloseTab, handleNewTab, navigateActiveTo, setWsBrowser };
    useEffect(() => {
        const iab = getIabBridge();
        if (!iab?.onTabCommand || !workspaceId) return;
        return iab.onTabCommand(cmd => {
            if (cmd.workspaceId !== workspaceId) return;
            const h = tabCommandHandlers.current;
            switch (cmd.action) {
                case 'view':
                    if (cmd.id) h.handleSelectTab(cmd.id);
                    break;
                case 'close':
                    if (cmd.id) h.handleCloseTab(cmd.id);
                    break;
                case 'new':
                    if (cmd.url) h.setWsBrowser(s => openUrlInTabs(s, cmd.url as string, 'user'));
                    else h.handleNewTab();
                    break;
                case 'navigate':
                    if (!cmd.url) break;
                    // The phone typed into the active tab's address bar.
                    h.setWsBrowser(s => {
                        const target = cmd.id && s.tabs.some(t => t.id === cmd.id) ? cmd.id : s.activeTabId;
                        return claimTabForUser({ ...s, activeTabId: target }, target);
                    });
                    // navigateActiveTo reads activeTabId from render scope; let
                    // the selection above commit first.
                    setTimeout(() => tabCommandHandlers.current.navigateActiveTo(cmd.url as string), 0);
                    break;
                default:
                    break;
            }
        });
    }, [workspaceId]);

    // Open the dev-server preview when it comes up: reuse the active tab if it's
    // blank, otherwise open a dedicated tab so the user's browsing isn't clobbered.
    useEffect(() => {
        if (!isRunning || !previewUrl) return;
        setWsBrowser(s => {
            // Already open (the same file sent here again): bring it forward.
            const existing = s.tabs.find(t => t.url === previewUrl);
            if (existing) return existing.id === s.activeTabId ? s : { ...s, activeTabId: existing.id };
            const active = s.tabs.find(t => t.id === s.activeTabId);
            if (active && !active.url) {
                return { ...s, tabs: s.tabs.map(t => (t.id === active.id ? { ...t, url: previewUrl, loading: true } : t)) };
            }
            const t: BrowserTab = { ...makeBlankTab(), url: previewUrl, loading: true };
            return { ...s, tabs: [...s.tabs, t], activeTabId: t.id };
        });
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [isRunning, previewUrl]);

    // Auto-scroll log output
    useEffect(() => {
        if (logEndRef.current && logOutput) {
            logEndRef.current.scrollIntoView({ behavior: 'smooth' });
        }
    }, [logOutput]);

    // Prevent arrow keys from scrolling parent page when preview is running
    // Note: For iframe internal scrolling, the server injects an anti-scroll script into HTML
    useEffect(() => {
        if (!isRunning || !previewUrl) return;

        const handleKeyDown = (e: KeyboardEvent) => {
            if (GAME_KEYS.has(e.key) && !e.ctrlKey && !e.metaKey && !e.altKey) {
                const target = e.target as HTMLElement;
                if (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable) {
                    return;
                }
                e.preventDefault();
            }
        };

        window.addEventListener('keydown', handleKeyDown, { capture: true });
        return () => window.removeEventListener('keydown', handleKeyDown, { capture: true });
    }, [isRunning, previewUrl]);

    return (
        <div className="h-full flex flex-col bg-background">
            {/* Tab strip. It scrolls sideways when the tabs outgrow it, but shows no
                bar: overflow-x-auto makes overflow-y compute to auto as well, so a
                visible horizontal bar would eat into h-8 and grow a vertical one too.
                A plain wheel scrolls it sideways, since nothing else on a mouse can. */}
            <div
                className="flex items-center gap-0.5 px-1.5 h-8 border-b border-border bg-muted/20 overflow-x-auto overflow-y-hidden scrollbar-none"
                onWheel={e => {
                    if (e.deltaX !== 0 || e.deltaY === 0) return;
                    const strip = e.currentTarget;
                    if (strip.scrollWidth <= strip.clientWidth) return;
                    strip.scrollLeft += e.deltaY;
                }}
            >
                {tabs.map(tab => {
                    const isActive = tab.id === activeTabId;
                    const pinned = !!tab.pinned;
                    const env = tab.envId ? envById.get(tab.envId) : undefined;
                    return (
                        <ContextMenu key={tab.id}>
                            <ContextMenuTrigger asChild>
                                <div
                                    role="tab"
                                    aria-selected={isActive}
                                    onClick={() => handleSelectTab(tab.id)}
                                    onAuxClick={e => {
                                        // Middle-click closes, like a real browser.
                                        if (e.button === 1) handleCloseTab(tab.id);
                                    }}
                                    className={cn(
                                        'group relative flex items-center gap-1.5 h-6 pl-2.5 pr-1 rounded-md cursor-default select-none shrink-0 transition-colors',
                                        pinned ? 'max-w-[132px]' : 'max-w-[160px]',
                                        isActive ? 'bg-background border border-border shadow-sm' : 'hover:bg-muted/60 border border-transparent'
                                    )}
                                    title={
                                        (env ? env.name + ' · ' : '') +
                                        (tab.origin === 'agent' ? i18n.t('artifactsUi.openedByAgent') + ' · ' : '') +
                                        (tab.url || tabLabel(tab))
                                    }
                                >
                                    {/* A tab in a non-default environment carries its color along the bottom edge. */}
                                    {env && (
                                        <span
                                            aria-hidden
                                            className="pointer-events-none absolute inset-x-2 -bottom-px h-0.5 rounded-full"
                                            style={{ backgroundColor: envColorHex(env.color) }}
                                        />
                                    )}
                                    {tab.loading ? (
                                        <Loader2 className="size-3 shrink-0 animate-spin text-muted-foreground" />
                                    ) : tab.origin === 'agent' ? (
                                        <Bot className={cn('size-3 shrink-0', isActive ? 'text-foreground/70' : 'text-muted-foreground')} />
                                    ) : (
                                        <Globe className={cn('size-3 shrink-0', isActive ? 'text-foreground/70' : 'text-muted-foreground')} />
                                    )}
                                    <span className={cn('flex-1 min-w-0 truncate text-left text-xs', isActive ? 'text-foreground' : 'text-muted-foreground')}>
                                        {tabLabel(tab)}
                                    </span>
                                    {/* A pinned tab shows its pin where the close would be; clicking it lets go. */}
                                    {pinned ? (
                                        <button
                                            type="button"
                                            onClick={e => {
                                                e.stopPropagation();
                                                handleTogglePin(tab.id);
                                            }}
                                            className="flex items-center justify-center size-4 rounded shrink-0 text-muted-foreground/70 hover:bg-muted hover:text-foreground transition-colors"
                                            title={i18n.t('artifactsUi.unpinTab')}
                                        >
                                            <Pin className="size-2.5" />
                                        </button>
                                    ) : (
                                        <button
                                            type="button"
                                            onClick={e => {
                                                e.stopPropagation();
                                                handleCloseTab(tab.id);
                                            }}
                                            className={cn(
                                                'flex items-center justify-center size-4 rounded shrink-0 text-muted-foreground hover:bg-muted hover:text-foreground transition-colors',
                                                !isActive && 'opacity-0 group-hover:opacity-100'
                                            )}
                                            title={i18n.t('artifactsUi.closeTab')}
                                        >
                                            <X className="size-3" />
                                        </button>
                                    )}
                                </div>
                            </ContextMenuTrigger>
                            <ContextMenuContent className="min-w-48">
                                <ContextMenuItem className="gap-2" disabled={!tab.url} onClick={() => handleTogglePin(tab.id)}>
                                    {pinned ? <PinOff className="size-3.5" /> : <Pin className="size-3.5" />}
                                    {i18n.t(pinned ? 'artifactsUi.unpinTab' : 'artifactsUi.pinTab')}
                                </ContextMenuItem>
                                <ContextMenuSub>
                                    <ContextMenuSubTrigger className="gap-2 whitespace-nowrap">
                                        <Layers className="size-3.5" />
                                        {i18n.t(tab.url ? 'artifactsUi.envOpenIn' : 'artifactsUi.envSwitchTo')}
                                    </ContextMenuSubTrigger>
                                    <ContextMenuSubContent className="min-w-44 max-w-64">
                                        {tab.envId && (
                                            <ContextMenuItem className="gap-2" onClick={() => handleOpenTabInEnv(tab.id, undefined)}>
                                                <EnvDot color={undefined} />
                                                <span className="flex-1 truncate text-left">{i18n.t('artifactsUi.envDefault')}</span>
                                            </ContextMenuItem>
                                        )}
                                        {browserEnvs.envs
                                            .filter(e => e.id !== tab.envId)
                                            .map(e => (
                                                <ContextMenuItem key={e.id} className="gap-2" onClick={() => handleOpenTabInEnv(tab.id, e.id)}>
                                                    <EnvDot color={e.color} />
                                                    <span className="flex-1 truncate text-left">{e.name}</span>
                                                </ContextMenuItem>
                                            ))}
                                        {(tab.envId || browserEnvs.envs.some(e => e.id !== tab.envId)) && <ContextMenuSeparator />}
                                        <ContextMenuItem
                                            className="gap-2"
                                            onClick={() => setEnvDialog({ env: null, then: created => handleOpenTabInEnv(tab.id, created.id) })}
                                        >
                                            <Plus className="size-3.5" />
                                            {i18n.t('artifactsUi.envNewEllipsis')}
                                        </ContextMenuItem>
                                    </ContextMenuSubContent>
                                </ContextMenuSub>
                                <ContextMenuSeparator />
                                <ContextMenuItem className="gap-2" disabled={pinned} onClick={() => handleCloseTab(tab.id)}>
                                    <X className="size-3.5" />
                                    {i18n.t('artifactsUi.closeTab')}
                                </ContextMenuItem>
                            </ContextMenuContent>
                        </ContextMenu>
                    );
                })}
                {/* Right-click "+" for a new tab in another environment. */}
                <ContextMenu>
                    <ContextMenuTrigger asChild>
                        <button
                            type="button"
                            onClick={() => handleNewTab()}
                            className="flex items-center justify-center size-6 rounded-md shrink-0 text-muted-foreground hover:bg-muted/60 hover:text-foreground transition-colors"
                            title={i18n.t('artifactsUi.newTab')}
                        >
                            <Plus className="size-3.5" />
                        </button>
                    </ContextMenuTrigger>
                    <ContextMenuContent className="w-48">
                        <ContextMenuItem className="gap-2" onClick={() => handleNewTab()}>
                            <EnvDot color={undefined} />
                            <span className="flex-1 truncate text-left">{i18n.t('artifactsUi.envDefault')}</span>
                        </ContextMenuItem>
                        {browserEnvs.envs.map(e => (
                            <ContextMenuItem key={e.id} className="gap-2" onClick={() => handleNewTab(e.id)}>
                                <EnvDot color={e.color} />
                                <span className="flex-1 truncate text-left">{e.name}</span>
                            </ContextMenuItem>
                        ))}
                        <ContextMenuSeparator />
                        <ContextMenuItem className="gap-2" onClick={() => setEnvDialog({ env: null, then: created => handleNewTab(created.id) })}>
                            <Plus className="size-3.5" />
                            {i18n.t('artifactsUi.envNewEllipsis')}
                        </ContextMenuItem>
                    </ContextMenuContent>
                </ContextMenu>
            </div>

            {/* Browser Chrome - Control Bar. Below ~30rem the address bar (with
                the two page actions that belong beside it) drops onto its own
                line: in a narrow dock the fixed-width controls used to push
                it right out of the panel (user report). Wide docks keep the
                single browser-like row. */}
            <div className="@container flex flex-wrap items-center gap-x-2 gap-y-1.5 px-2 py-1.5 border-b border-border bg-muted/30">
                {/* Server Controls */}
                <div className="flex items-center gap-1">
                    {!isRunning && !isStarting && !isInstalling ? (
                        <Popover open={showFileSelector} onOpenChange={setShowFileSelector}>
                            <PopoverTrigger asChild>
                                <Button variant="ghost" size="sm" className="h-6 text-xs" onClick={handleStartPreview} disabled={!workspaceId}>
                                    <Play className="size-3 mr-1" />
                                    {i18n.t('artifactsUi.runDevServer')}
                                    {selectedHtmlFile && (
                                        <>
                                            <span className="mx-1 text-muted-foreground">·</span>
                                            <span className="text-muted-foreground truncate max-w-[80px]">{selectedHtmlFile}</span>
                                        </>
                                    )}
                                </Button>
                            </PopoverTrigger>
                            <PopoverContent className="w-64 p-0" align="start">
                                <Command>
                                    <CommandInput placeholder={i18n.t('artifactsUi.searchHtmlFiles')} />
                                    <CommandList>
                                        <CommandEmpty>{i18n.t('artifactsUi.noHtmlFiles')}</CommandEmpty>
                                        <CommandGroup heading={i18n.t('artifactsUi.selectEntryFile')}>
                                            {htmlFiles.map(file => (
                                                <CommandItem key={file} value={file} onSelect={() => handleSelectFile(file)}>
                                                    <FileCode className="mr-2 size-4" />
                                                    <span className="truncate">{file}</span>
                                                    {selectedHtmlFile === file && <Check className="ml-auto size-4" />}
                                                </CommandItem>
                                            ))}
                                        </CommandGroup>
                                    </CommandList>
                                </Command>
                            </PopoverContent>
                        </Popover>
                    ) : isInstalling ? (
                        <span className="flex items-center gap-1 text-xs text-muted-foreground px-2">
                            <Download className="size-3 animate-pulse" />
                            {i18n.t('artifactsUi.installing')}
                        </span>
                    ) : isStarting ? (
                        <span className="flex items-center gap-1 text-xs text-muted-foreground px-2">
                            <Loader2 className="size-3 animate-spin" />
                            {i18n.t('artifactsUi.starting')}
                        </span>
                    ) : (
                        <>
                            <button
                                className="inline-flex items-center justify-center h-6 px-1.5 text-xs text-destructive rounded-md hover:bg-destructive/10 transition-colors"
                                onClick={handleStop}
                            >
                                <Square className="size-2.5 mr-1" />
                                {i18n.t('common.stop')}
                            </button>
                            {previewServer?.projectType && (
                                <span className="text-xs text-muted-foreground bg-muted px-1.5 py-0.5 rounded">{previewServer.projectType}</span>
                            )}
                        </>
                    )}
                </div>

                <div className="h-4 w-px bg-border" />

                {/* Navigation Buttons */}
                <div className="flex items-center gap-0.5">
                    <Button variant="ghost" size="icon" className="size-6" onClick={handleGoBack} disabled={!canGoBack} title={i18n.t('artifactsUi.goBack')}>
                        <ArrowLeft className="size-3.5" />
                    </Button>
                    <Button
                        variant="ghost"
                        size="icon"
                        className="size-6"
                        onClick={handleGoForward}
                        disabled={!canGoForward}
                        title={i18n.t('artifactsUi.goForward')}
                    >
                        <ArrowRight className="size-3.5" />
                    </Button>
                    <Button variant="ghost" size="icon" className="size-6" onClick={handleRefresh} title={i18n.t('common.refresh')} disabled={!currentUrl}>
                        <RefreshCw className="size-3.5" />
                    </Button>
                    <Button
                        variant="ghost"
                        size="icon"
                        className={cn('size-6', isInspecting && 'bg-primary/15 text-primary hover:bg-primary/20 hover:text-primary')}
                        onClick={handleToggleInspect}
                        title={isInspecting ? i18n.t('artifactsUi.inspectActiveHint') : i18n.t('artifactsUi.inspectHint')}
                        disabled={!currentUrl}
                    >
                        <SquareDashedMousePointer className="size-3.5" />
                    </Button>
                    <Popover open={showProfilePicker} onOpenChange={handleProfilePickerOpen}>
                        <PopoverTrigger asChild>
                            <Button variant="ghost" size="icon" className="size-6" title={i18n.t('artifactsUi.reuseBrowserLoginTitle')}>
                                <KeyRound className="size-3.5" />
                            </Button>
                        </PopoverTrigger>
                        <PopoverContent className="w-72 p-0" align="start" onOpenAutoFocus={e => e.preventDefault()}>
                            <EnvironmentsSection
                                envs={browserEnvs.envs}
                                onNew={() => {
                                    setShowProfilePicker(false);
                                    setEnvDialog({ env: null });
                                }}
                                onEdit={env => {
                                    setShowProfilePicker(false);
                                    setEnvDialog({ env });
                                }}
                                onDelete={env => {
                                    setShowProfilePicker(false);
                                    setEnvToDelete(env);
                                }}
                            />
                            <div className="px-3 py-2.5 border-b border-border">
                                <p className="text-xs font-medium text-left">{i18n.t('artifactsUi.reuseBrowserLogin')}</p>
                                <p className="text-[11px] text-muted-foreground text-left mt-0.5">{i18n.t('artifactsUi.reuseBrowserLoginDesc')}</p>
                                {activeEnv && (
                                    <p className="flex items-center gap-1.5 text-[11px] text-muted-foreground text-left mt-1.5">
                                        <EnvDot color={activeEnv.color} />
                                        <span className="min-w-0 truncate">{i18n.t('artifactsUi.envImportInto', { name: activeEnv.name })}</span>
                                    </p>
                                )}
                            </div>
                            <div className="max-h-64 overflow-y-auto py-1">
                                {profilesLoading ? (
                                    <div className="flex items-center gap-2 px-3 py-3 text-xs text-muted-foreground">
                                        <Loader2 className="size-3.5 animate-spin" />
                                        {i18n.t('artifactsUi.findingProfiles')}
                                    </div>
                                ) : profiles.length === 0 ? (
                                    <div className="px-3 py-3 text-xs text-muted-foreground text-left">{i18n.t('artifactsUi.noProfilesFound')}</div>
                                ) : (
                                    profiles.map(profile => (
                                        <button
                                            key={profile.id}
                                            type="button"
                                            onClick={() => handleImportProfile(profile)}
                                            disabled={importingId !== null}
                                            className="w-full flex items-center gap-2.5 px-3 py-2 text-left hover:bg-muted focus:bg-muted focus:outline-none disabled:opacity-50 transition-colors"
                                        >
                                            <span className="flex size-7 shrink-0 items-center justify-center rounded-full bg-muted text-muted-foreground">
                                                <UserRound className="size-3.5" />
                                            </span>
                                            <span className="flex-1 min-w-0 text-left">
                                                <span className="block truncate text-xs font-medium">
                                                    {profile.appName}
                                                    {profile.profileName && profile.profileName !== profile.profileDirectoryName && (
                                                        <span className="text-muted-foreground font-normal"> · {profile.profileName}</span>
                                                    )}
                                                </span>
                                                <span className="block truncate text-[11px] text-muted-foreground">
                                                    {profile.userName || profile.gaiaName || profile.profileDirectoryName}
                                                </span>
                                            </span>
                                            {importingId === profile.id && <Loader2 className="size-3.5 shrink-0 animate-spin text-muted-foreground" />}
                                        </button>
                                    ))
                                )}
                            </div>
                        </PopoverContent>
                    </Popover>
                    <EnvironmentDialog
                        open={!!envDialog}
                        onOpenChange={open => {
                            if (!open) setEnvDialog(null);
                        }}
                        env={envDialog?.env}
                        nameTaken={browserEnvs.nameTaken}
                        defaultColor={nextBrowserEnvColor(browserEnvs.envs)}
                        onSubmit={handleEnvDialogSubmit}
                    />
                    <DeleteEnvironmentDialog
                        env={envToDelete}
                        onOpenChange={open => {
                            if (!open) setEnvToDelete(null);
                        }}
                        onConfirm={env => {
                            setEnvToDelete(null);
                            void browserEnvs.remove(env.id);
                        }}
                    />
                    <Button
                        variant="ghost"
                        size="icon"
                        className={cn('size-6', pipOpen && 'bg-primary/15 text-primary hover:bg-primary/20 hover:text-primary')}
                        onClick={handleTogglePip}
                        title={pipOpen ? i18n.t('artifactsUi.closePip') : i18n.t('artifactsUi.openPip')}
                        disabled={!currentUrl}
                    >
                        <PictureInPicture2 className="size-3.5" />
                    </Button>
                </div>

                {/* Address Bar */}
                <div className="flex min-w-0 flex-1 items-center gap-1 @max-[30rem]:basis-full">
                    <form onSubmit={handleAddressSubmit} className="flex min-w-0 flex-1 items-center">
                        <div className="relative flex min-w-0 flex-1 items-center">
                            <div className="absolute left-2 flex items-center pointer-events-none">
                                {currentUrl ? (
                                    isSecure ? (
                                        <Lock className="size-3 text-green-500" />
                                    ) : (
                                        <Globe className="size-3 text-muted-foreground" />
                                    )
                                ) : (
                                    <Globe className="size-3 text-muted-foreground" />
                                )}
                            </div>
                            <input
                                ref={addressInputRef}
                                type="text"
                                value={addressBarValue}
                                onChange={e => setAddressBarValue(e.target.value)}
                                // Like any browser's address bar: the click that
                                // focuses it selects the whole address (Been), and
                                // only clicks after that place the caret.
                                onMouseDown={e => {
                                    if (document.activeElement === e.currentTarget) return;
                                    e.preventDefault();
                                    e.currentTarget.focus();
                                    e.currentTarget.select();
                                }}
                                onFocus={e => e.currentTarget.select()}
                                placeholder={i18n.t('artifactsUi.addressPlaceholder')}
                                className={cn(
                                    'w-full min-w-0 h-6 pl-7 pr-2 text-xs rounded-md',
                                    'bg-muted/50 border border-transparent',
                                    'focus:outline-none focus:bg-background focus:border-border',
                                    'placeholder:text-muted-foreground/50',
                                    'transition-colors'
                                )}
                            />
                        </div>
                    </form>

                    {/* Focus mode: a side panel forces responsive layouts to their
                    narrow breakpoints, which hides exactly what you opened the
                    preview to look at. This hands the page the whole content
                    area and floats the composer over it. */}
                    {panel && (
                        <Button
                            variant="ghost"
                            size="icon"
                            className="size-6"
                            onClick={() => panel.setFocusMode(!panel.isFocusMode)}
                            title={i18n.t(panel.isFocusMode ? 'artifactsUi.exitFocusMode' : 'artifactsUi.focusMode')}
                        >
                            {panel.isFocusMode ? <Minimize2 className="size-3.5" /> : <Maximize2 className="size-3.5" />}
                        </Button>
                    )}

                    {/* 「加入参考」: the whole page onto the table */}
                    <Button
                        variant="ghost"
                        size="icon"
                        className="size-6"
                        onClick={() => void capturePage()}
                        title={i18n.t('references.scratch.addPage')}
                        disabled={!currentUrl}
                    >
                        <Paperclip className="size-3.5" />
                    </Button>

                    {/* External Link */}
                    <Button
                        variant="ghost"
                        size="icon"
                        className="size-6"
                        onClick={handleOpenExternal}
                        title={i18n.t('artifactsUi.openInBrowser')}
                        disabled={!currentUrl}
                    >
                        <ExternalLink className="size-3.5" />
                    </Button>
                </div>
            </div>

            {/* Browser Content Area */}
            <div ref={containerRef} className="flex-1 relative overflow-hidden bg-white dark:bg-neutral-900 min-h-0">
                {/* Loading indicator */}
                {isLoading && (
                    <div className="absolute top-0 left-0 right-0 h-0.5 bg-primary/20 overflow-hidden z-10">
                        <div
                            className="h-full bg-primary w-1/3"
                            style={{
                                animation: 'loading 1s ease-in-out infinite',
                            }}
                        />
                        <style>{`
                            @keyframes loading {
                                0% { transform: translateX(-100%); }
                                50% { transform: translateX(200%); }
                                100% { transform: translateX(-100%); }
                            }
                        `}</style>
                    </div>
                )}
                {/* Live browser tabs — one <webview> per tab, only the active visible.
                    Each stays mounted while its tab exists, so background tabs keep
                    their page, history and scroll. The agent's tab keeps painting
                    behind the active one so its screenshots and PIP mirror stay live. */}
                {tabs.map(tab => (
                    <BrowserTabView
                        // A <webview>'s partition is fixed once it loads: a blank
                        // tab switched to another environment needs a fresh one.
                        key={`${tab.id}:${tab.envId ?? ''}`}
                        ref={node => {
                            if (node) tabRefs.current.set(tab.id, node);
                            else tabRefs.current.delete(tab.id);
                        }}
                        tab={tab}
                        active={tab.id === activeTabId}
                        keepPainting={tab.id === boundTabId && tab.origin === 'agent'}
                        interactive={isVisible}
                        partition={partitionForEnv(tab.envId)}
                        onNavState={patch => updateTab(tab.id, patch)}
                        onReady={id => handleTabReady(tab.id, id)}
                        onDidNavigate={() => {
                            // A full navigation replaces the document, killing the inspect overlay.
                            if (tab.id === activeTabId && isInspectingRef.current) setIsInspecting(false);
                            setGuestMenu(null);
                            setGuestSelection(null);
                        }}
                        onContextMenu={params => {
                            if (tab.id !== activeTabId) return;
                            setGuestMenu(params);
                            setGuestSelection(null);
                        }}
                        onSelection={selection => {
                            if (tab.id === activeTabId && !isInspectingRef.current) setGuestSelection(selection);
                        }}
                    />
                ))}
                {guestSelection && !guestMenu && !guestTranslating && (
                    <GuestSelectionStrip
                        selection={guestSelection}
                        container={containerRef.current}
                        onScratch={scratchSelection}
                        onTranslate={shouldOfferTranslation(guestSelection.text, translationTargetLanguage()) ? translateSelection : undefined}
                        actions={selectionActions}
                        onAction={quickAskSelection}
                    />
                )}
                {guestMenu && (
                    <>
                        {/* The guest swallows clicks, so the menu's own backdrop
                            closes it — one click, like any menu. */}
                        <div className="absolute inset-0 z-20" onMouseDown={() => setGuestMenu(null)} onContextMenu={e => e.preventDefault()} />
                        <div
                            role="menu"
                            className="absolute z-30 min-w-44 rounded-md border border-border bg-popover p-1 text-xs text-popover-foreground shadow-md"
                            style={{
                                left: Math.min(guestMenu.x, Math.max(0, (containerRef.current?.clientWidth ?? 0) - 200)),
                                top: Math.min(guestMenu.y, Math.max(0, (containerRef.current?.clientHeight ?? 0) - 140)),
                            }}
                            data-testid="guest-context-menu"
                        >
                            {guestMenu.selectionText.trim() && (
                                <button type="button" className={GUEST_MENU_ITEM} onClick={() => void captureFromMenu('selection')}>
                                    <FileText className="size-3.5 shrink-0" />
                                    {i18n.t('references.scratch.addSelection')}
                                </button>
                            )}
                            {guestMenu.selectionText.trim() && shouldOfferTranslation(guestMenu.selectionText, translationTargetLanguage()) && (
                                <button type="button" className={GUEST_MENU_ITEM} onClick={() => void translateFromMenu()}>
                                    <Languages className="size-3.5 shrink-0" />
                                    {i18n.t('translate.action')}
                                </button>
                            )}
                            {guestMenu.mediaType === 'image' && guestMenu.srcURL && (
                                <button type="button" className={GUEST_MENU_ITEM} onClick={() => void captureFromMenu('image')}>
                                    <ImageIcon className="size-3.5 shrink-0" />
                                    {i18n.t('references.scratch.addImage')}
                                </button>
                            )}
                            {(guestMenu.mediaType === 'audio' || guestMenu.mediaType === 'video') && guestMenu.srcURL && (
                                <button type="button" className={GUEST_MENU_ITEM} onClick={() => void captureFromMenu('media')}>
                                    <Film className="size-3.5 shrink-0" />
                                    {i18n.t('references.scratch.addMedia')}
                                </button>
                            )}
                            <button type="button" className={GUEST_MENU_ITEM} onClick={() => void captureFromMenu('page')}>
                                <Paperclip className="size-3.5 shrink-0" />
                                {i18n.t('references.scratch.addPage')}
                            </button>
                        </div>
                    </>
                )}
                {guestTranslating && (
                    <div
                        role="status"
                        className="absolute z-30 flex items-center gap-1.5 rounded-md border border-border bg-popover px-2 py-1 text-xs text-muted-foreground shadow-md"
                        style={{
                            left: Math.min(guestTranslating.x, Math.max(0, (containerRef.current?.clientWidth ?? 0) - 120)),
                            top: Math.min(guestTranslating.y, Math.max(0, (containerRef.current?.clientHeight ?? 0) - 32)),
                        }}
                    >
                        <Loader2 className="size-3 animate-spin" />
                        {i18n.t('translate.busy')}
                    </div>
                )}
                {/* Overlay to prevent the webview from capturing mouse events during resize */}
                {isResizing && <div className="absolute inset-0 z-10" />}
                {/* Idle / error / starting overlays — shown when the active tab has no page */}
                {!currentUrl &&
                    (hasError ? (
                        <div className="h-full flex flex-col bg-background">
                            <div className="flex items-start gap-2 px-3 py-2.5 border-b border-border">
                                <AlertCircle className="size-4 shrink-0 text-destructive mt-0.5" />
                                <div className="flex-1 min-w-0 text-left">
                                    <p className="text-sm font-medium text-destructive">{i18n.t('artifactsUi.previewStartFailed')}</p>
                                    <p className="text-xs text-muted-foreground truncate">{previewServer?.lastError || i18n.t('artifactsUi.unknownError')}</p>
                                </div>
                                <div className="flex items-center gap-1.5 shrink-0">
                                    <Button variant="outline" size="sm" className="h-7" onClick={handleStartPreview}>
                                        <RefreshCw className="size-3 mr-1" />
                                        {i18n.t('artifactsUi.retry')}
                                    </Button>
                                    {(previewServer?.logOutput || previewServer?.lastError) && (
                                        <Button
                                            variant="outline"
                                            size="sm"
                                            className="h-7"
                                            onClick={handleSendErrorToChat}
                                            title={i18n.t('artifactsUi.sendErrorToAI')}
                                        >
                                            <Wand2 className="size-3 mr-1" />
                                            {i18n.t('artifactsUi.fixWithAI')}
                                        </Button>
                                    )}
                                </div>
                            </div>
                            <OverflowContainer className="flex-1 min-h-0 bg-muted/30">
                                <pre className="p-3 text-xs font-mono whitespace-pre-wrap break-words text-destructive/90">
                                    {stripAnsi(previewServer?.logOutput || '').trim() || previewServer?.lastError || i18n.t('artifactsUi.noErrorOutput')}
                                </pre>
                            </OverflowContainer>
                        </div>
                    ) : isInstalling || isStarting ? (
                        <div className="h-full flex flex-col bg-background">
                            <div className="flex items-center gap-2 px-3 py-2 border-b border-border">
                                {isInstalling ? (
                                    <>
                                        <Download className="size-4 animate-pulse text-primary" />
                                        <span className="text-sm font-medium">{i18n.t('artifactsUi.installingDeps')}</span>
                                    </>
                                ) : (
                                    <>
                                        <Loader2 className="size-4 animate-spin text-primary" />
                                        <span className="text-sm font-medium">{i18n.t('artifactsUi.startingServer')}</span>
                                    </>
                                )}
                            </div>
                            <OverflowContainer className="flex-1 min-h-0 bg-muted/30">
                                <pre className="p-3 text-xs font-mono whitespace-pre-wrap text-muted-foreground">
                                    {logOutput || (isInstalling ? i18n.t('artifactsUi.preparingInstall') : i18n.t('artifactsUi.initializing'))}
                                    <div ref={logEndRef} />
                                </pre>
                            </OverflowContainer>
                        </div>
                    ) : (
                        <div className="h-full flex flex-col items-center justify-center text-muted-foreground bg-background">
                            <div
                                className={cn(
                                    'size-20 rounded-2xl bg-gradient-to-br from-muted/80 to-muted/40 flex items-center justify-center mb-4',
                                    'border border-border/50 shadow-sm'
                                )}
                            >
                                <Globe className="size-8 opacity-40" />
                            </div>
                            <p className="text-sm font-medium mb-1">{i18n.t('artifactsUi.readyToBrowse')}</p>
                            <p className="text-xs text-muted-foreground/60 mb-4 max-w-[260px] text-center">{i18n.t('artifactsUi.readyToBrowseHint')}</p>
                            <Button variant="outline" size="sm" onClick={handleStartPreview} disabled={!workspaceId}>
                                <Play className="size-3 mr-1" />
                                {i18n.t('artifactsUi.runDevServer')}
                            </Button>
                        </div>
                    ))}
            </div>
        </div>
    );
});
