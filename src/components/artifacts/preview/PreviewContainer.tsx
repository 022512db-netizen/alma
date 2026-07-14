import { memo, useState, useCallback, useRef, useEffect } from 'react';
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
} from 'lucide-react';
import { toast } from 'sonner';
import { useSetAtom, useAtomValue } from 'jotai';
import { cn } from '@/lib/utils';
import { stripAnsi } from '@/lib/stripAnsi';
import { composerPrefillAtom, makeComposerPrefill } from '@/atoms/composerPrefill';
import { pendingElementPickAtom, makePendingElementPick, previewHighlightAtom, type PickedElementPayload } from '@/atoms/elementPick';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { Button } from '@/components/ui/button';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';

// Keys that should be prevented from scrolling when preview is running (for games etc.)
const GAME_KEYS = new Set(['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight', ' ']);

// Electron webview element type
interface WebviewElement extends HTMLElement {
    src: string;
    reload: () => void;
    goBack: () => void;
    goForward: () => void;
    canGoBack: () => boolean;
    canGoForward: () => boolean;
    getURL: () => string;
    getWebContentsId: () => number;
    loadURL: (url: string) => Promise<void>;
    addEventListener: (event: string, callback: (event: Event & { url?: string }) => void) => void;
    removeEventListener: (event: string, callback: (event: Event & { url?: string }) => void) => void;
}

// In-app browser binding bridge exposed by preload (electron/preload.ts).
interface AlmaIabBridge {
    register: (workspaceId: string, webContentsId: number) => Promise<{ success: boolean; error?: string }>;
    unregister: (workspaceId: string) => Promise<{ success: boolean }>;
    startInspect?: (workspaceId: string) => Promise<{ success: boolean; error?: string }>;
    stopInspect?: (workspaceId: string) => Promise<{ success: boolean }>;
    onElementPicked?: (callback: (payload: PickedElementPayload) => void) => () => void;
    highlightElement?: (workspaceId: string, selector: string) => Promise<{ success: boolean; error?: string }>;
    clearHighlight?: (workspaceId: string) => Promise<{ success: boolean }>;
    pipShow?: (workspaceId?: string) => Promise<{ open: boolean; workspace?: string }>;
    pipHide?: () => Promise<{ open: boolean }>;
    pipStatus?: () => Promise<{ open: boolean; workspace?: string }>;
}

function getIabBridge(): AlmaIabBridge | undefined {
    return (window as unknown as { almaIab?: AlmaIabBridge }).almaIab;
}

// Persistent session partition the preview <webview> runs in. Imported browser
// cookies land here so logins persist and are reused. Must match
// PREVIEW_BROWSER_PARTITION in electron/tools/chromeProfileImporter.ts.
const PREVIEW_BROWSER_PARTITION = 'persist:alma-browser';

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

export const PreviewContainer = memo(function PreviewContainer() {
    const { previewServer, startPreview, stopPreview, workspaceId, getHtmlFiles, fileTree, isResizing } = useArtifactWorkspaceContext();
    const webviewRef = useRef<WebviewElement>(null);
    const logEndRef = useRef<HTMLDivElement>(null);
    const [webviewKey, setWebviewKey] = useState(0);
    const [htmlFiles, setHtmlFiles] = useState<string[]>([]);
    const [showFileSelector, setShowFileSelector] = useState(false);
    const [selectedHtmlFile, setSelectedHtmlFile] = useState<string | null>(null);
    const [addressBarValue, setAddressBarValue] = useState('');
    const [currentUrl, setCurrentUrl] = useState('');
    const [isLoading, setIsLoading] = useState(false);
    const addressInputRef = useRef<HTMLInputElement>(null);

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

    const [canGoBack, setCanGoBack] = useState(false);
    const [canGoForward, setCanGoForward] = useState(false);

    const setComposerPrefill = useSetAtom(composerPrefillAtom);
    const setPendingElementPick = useSetAtom(pendingElementPickAtom);
    const [isInspecting, setIsInspecting] = useState(false);
    // Mirror for webview event handlers, so they can react to the latest
    // inspect state without re-subscribing the listeners on every toggle.
    const isInspectingRef = useRef(false);
    isInspectingRef.current = isInspecting;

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
        } else {
            const r = await iab.startInspect(workspaceId);
            if (r?.success) setIsInspecting(true);
        }
    }, [isInspecting, workspaceId]);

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
    // Reflect PIP state on mount (it lives in the main process, survives remounts).
    useEffect(() => {
        const iab = getIabBridge();
        if (!iab?.pipStatus) return;
        void iab.pipStatus().then(s => setPipOpen(!!s?.open));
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
                    targetPartition: PREVIEW_BROWSER_PARTITION,
                });
                if (res.success) {
                    toast.success(`Imported ${res.imported} cookies from ${profile.appName}`, {
                        description: 'Reloading the preview so your logins take effect.',
                    });
                    setShowProfilePicker(false);
                    // Reload so the freshly-imported cookies are sent on the next request.
                    if (webviewRef.current && currentUrl) webviewRef.current.reload();
                } else {
                    toast.error('Could not import browser profile', { description: res.error });
                }
            } catch (e) {
                toast.error('Could not import browser profile', { description: e instanceof Error ? e.message : String(e) });
            } finally {
                setImportingId(null);
            }
        },
        [currentUrl]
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

    // The overlay lives inside the guest page, so a webview remount kills it —
    // drop the toggle state (and the CDP session) with it. A *full* page
    // navigation is handled in the did-navigate listener below; we deliberately
    // do NOT tear down on every currentUrl change, because an in-page navigation
    // (SPA routing / history.pushState / hash change) fires did-navigate-in-page
    // yet leaves the overlay — and the user's queued review — perfectly alive.
    useEffect(() => {
        if (!isInspecting) return;
        return () => {
            setIsInspecting(false);
            const iab = getIabBridge();
            if (workspaceId && iab?.stopInspect) void iab.stopInspect(workspaceId);
        };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [isInspecting, webviewKey, workspaceId]);

    // Hover-to-highlight: when the user hovers an element row in a chat
    // picked-elements card, draw the inspector overlay over the matching
    // element in this preview. `Overlay.highlightNode` replaces any prior
    // highlight, so switching rows just re-highlights — no clear/flicker.
    const highlightSelector = useAtomValue(previewHighlightAtom);
    useEffect(() => {
        const iab = getIabBridge();
        if (!workspaceId || !currentUrl || !iab?.highlightElement || !iab.clearHighlight) return;
        if (highlightSelector) void iab.highlightElement(workspaceId, highlightSelector);
        else void iab.clearHighlight(workspaceId);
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

    // Stop must also unload the guest page. Killing the server alone leaves the
    // already-loaded page running (timers, animations, requests) inside the
    // <webview>; clearing the URL unmounts it, destroying the WebContents so the
    // page truly stops. currentUrl isn't a dep of the auto-refresh effect below,
    // so this won't get immediately re-loaded while the server is winding down.
    const handleStop = useCallback(() => {
        void stopPreview();
        setCurrentUrl('');
        setAddressBarValue('');
    }, [stopPreview]);

    const handleRefresh = useCallback(() => {
        if (webviewRef.current) {
            webviewRef.current.reload();
        }
    }, []);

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

    // Navigate to a URL
    const navigateTo = useCallback((url: string) => {
        setCurrentUrl(url);
        setAddressBarValue(url);
        setWebviewKey(prev => prev + 1);
    }, []);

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

            navigateTo(url);
        },
        [addressBarValue, navigateTo]
    );

    // Go back in history
    const handleGoBack = useCallback(() => {
        if (webviewRef.current?.canGoBack()) {
            webviewRef.current.goBack();
        }
    }, []);

    // Go forward in history
    const handleGoForward = useCallback(() => {
        if (webviewRef.current?.canGoForward()) {
            webviewRef.current.goForward();
        }
    }, []);

    const isSecure = currentUrl.startsWith('https://');

    // Auto-refresh webview when preview becomes ready and set initial URL
    useEffect(() => {
        if (isRunning && previewUrl && currentUrl !== previewUrl) {
            setCurrentUrl(previewUrl);
            setAddressBarValue(previewUrl);
            setWebviewKey(prev => prev + 1);
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [isRunning, previewUrl]);

    // Setup webview event listeners
    useEffect(() => {
        const webview = webviewRef.current;
        if (!webview || !currentUrl) return;

        const handleDidNavigate = (event: Event & { url?: string }) => {
            if (event.url) {
                setCurrentUrl(event.url);
                setAddressBarValue(event.url);
            }
            setCanGoBack(webview.canGoBack());
            setCanGoForward(webview.canGoForward());
            setIsLoading(false);
            // A full navigation/reload (incl. dev-server HMR full reload) replaces
            // the document, so the injected inspect overlay is gone — reflect that
            // in the UI. In-page navigation keeps its own handler and is left alone.
            if (isInspectingRef.current) setIsInspecting(false);
        };

        const handleDidNavigateInPage = (event: Event & { url?: string }) => {
            if (event.url) {
                setCurrentUrl(event.url);
                setAddressBarValue(event.url);
            }
            setCanGoBack(webview.canGoBack());
            setCanGoForward(webview.canGoForward());
        };

        const handleDidStartLoading = () => {
            setIsLoading(true);
        };

        const handleDidStopLoading = () => {
            setIsLoading(false);
            setCanGoBack(webview.canGoBack());
            setCanGoForward(webview.canGoForward());
        };

        webview.addEventListener('did-navigate', handleDidNavigate);
        webview.addEventListener('did-navigate-in-page', handleDidNavigateInPage);
        webview.addEventListener('did-start-loading', handleDidStartLoading);
        webview.addEventListener('did-stop-loading', handleDidStopLoading);

        return () => {
            webview.removeEventListener('did-navigate', handleDidNavigate);
            webview.removeEventListener('did-navigate-in-page', handleDidNavigateInPage);
            webview.removeEventListener('did-start-loading', handleDidStartLoading);
            webview.removeEventListener('did-stop-loading', handleDidStopLoading);
        };
    }, [currentUrl, webviewKey]);

    // Bind this preview <webview> to the main-process in-app browser manager so the
    // agent can drive it via CDP (`alma iab` / browser skill). We report the guest
    // webContents id once the DOM is ready, and release it on teardown.
    useEffect(() => {
        const webview = webviewRef.current;
        const iab = (window as unknown as { almaIab?: AlmaIabBridge }).almaIab;
        if (!webview || !currentUrl || !workspaceId || !iab) return;

        let registered = false;
        const handleDomReady = () => {
            try {
                const id = webview.getWebContentsId();
                if (typeof id === 'number') {
                    registered = true;
                    void iab.register(workspaceId, id);
                }
            } catch {
                // webview not attached yet; ignore
            }
        };

        webview.addEventListener('dom-ready', handleDomReady);
        return () => {
            webview.removeEventListener('dom-ready', handleDomReady);
            if (registered) void iab.unregister(workspaceId);
        };
    }, [currentUrl, webviewKey, workspaceId]);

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
            {/* Browser Chrome - Control Bar */}
            <div className="flex items-center gap-2 px-2 h-9 border-b border-border bg-muted/30">
                {/* Server Controls */}
                <div className="flex items-center gap-1">
                    {!isRunning && !isStarting && !isInstalling ? (
                        <Popover open={showFileSelector} onOpenChange={setShowFileSelector}>
                            <PopoverTrigger asChild>
                                <Button variant="ghost" size="sm" className="h-6 text-xs" onClick={handleStartPreview} disabled={!workspaceId}>
                                    <Play className="size-3 mr-1" />
                                    Start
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
                                    <CommandInput placeholder="Search HTML files..." />
                                    <CommandList>
                                        <CommandEmpty>No HTML files found</CommandEmpty>
                                        <CommandGroup heading="Select entry file">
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
                            Installing...
                        </span>
                    ) : isStarting ? (
                        <span className="flex items-center gap-1 text-xs text-muted-foreground px-2">
                            <Loader2 className="size-3 animate-spin" />
                            Starting...
                        </span>
                    ) : (
                        <>
                            <button
                                className="inline-flex items-center justify-center h-6 px-1.5 text-xs text-destructive rounded-md hover:bg-destructive/10 transition-colors"
                                onClick={handleStop}
                            >
                                <Square className="size-2.5 mr-1" />
                                Stop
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
                    <Button variant="ghost" size="icon" className="size-6" onClick={handleGoBack} disabled={!canGoBack} title="Go back">
                        <ArrowLeft className="size-3.5" />
                    </Button>
                    <Button variant="ghost" size="icon" className="size-6" onClick={handleGoForward} disabled={!canGoForward} title="Go forward">
                        <ArrowRight className="size-3.5" />
                    </Button>
                    <Button variant="ghost" size="icon" className="size-6" onClick={handleRefresh} title="Refresh" disabled={!currentUrl}>
                        <RefreshCw className="size-3.5" />
                    </Button>
                    <Button
                        variant="ghost"
                        size="icon"
                        className={cn('size-6', isInspecting && 'bg-primary/15 text-primary hover:bg-primary/20 hover:text-primary')}
                        onClick={handleToggleInspect}
                        title={isInspecting ? 'Click elements to describe changes, then Send (Esc to cancel)' : 'Select elements to edit with AI'}
                        disabled={!currentUrl}
                    >
                        <SquareDashedMousePointer className="size-3.5" />
                    </Button>
                    <Popover open={showProfilePicker} onOpenChange={handleProfilePickerOpen}>
                        <PopoverTrigger asChild>
                            <Button variant="ghost" size="icon" className="size-6" title="Reuse a browser login (import cookies from Chrome, Edge, Brave…)">
                                <KeyRound className="size-3.5" />
                            </Button>
                        </PopoverTrigger>
                        <PopoverContent className="w-72 p-0" align="start">
                            <div className="px-3 py-2.5 border-b border-border">
                                <p className="text-xs font-medium text-left">Reuse a browser login</p>
                                <p className="text-[11px] text-muted-foreground text-left mt-0.5">
                                    Import cookies from a browser profile so this preview is already signed in. macOS may ask for Keychain access the first
                                    time.
                                </p>
                            </div>
                            <div className="max-h-64 overflow-y-auto py-1">
                                {profilesLoading ? (
                                    <div className="flex items-center gap-2 px-3 py-3 text-xs text-muted-foreground">
                                        <Loader2 className="size-3.5 animate-spin" />
                                        Finding browser profiles…
                                    </div>
                                ) : profiles.length === 0 ? (
                                    <div className="px-3 py-3 text-xs text-muted-foreground text-left">No Chromium-based browser profiles found.</div>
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
                    <Button
                        variant="ghost"
                        size="icon"
                        className={cn('size-6', pipOpen && 'bg-primary/15 text-primary hover:bg-primary/20 hover:text-primary')}
                        onClick={handleTogglePip}
                        title={
                            pipOpen
                                ? 'Close the floating Picture-in-Picture mirror'
                                : 'Picture in Picture — float this preview on top so you can watch it anywhere'
                        }
                        disabled={!currentUrl}
                    >
                        <PictureInPicture2 className="size-3.5" />
                    </Button>
                </div>

                {/* Address Bar */}
                <form onSubmit={handleAddressSubmit} className="flex-1 flex items-center">
                    <div className="relative flex-1 flex items-center">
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
                            placeholder="Enter URL or start a preview server..."
                            className={cn(
                                'w-full h-6 pl-7 pr-2 text-xs rounded-md',
                                'bg-muted/50 border border-transparent',
                                'focus:outline-none focus:bg-background focus:border-border',
                                'placeholder:text-muted-foreground/50',
                                'transition-colors'
                            )}
                        />
                    </div>
                </form>

                {/* External Link */}
                <Button variant="ghost" size="icon" className="size-6" onClick={handleOpenExternal} title="Open in Browser" disabled={!currentUrl}>
                    <ExternalLink className="size-3.5" />
                </Button>
            </div>

            {/* Browser Content Area */}
            <div className="flex-1 relative overflow-hidden bg-white dark:bg-neutral-900 min-h-0">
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
                {currentUrl ? (
                    <>
                        <webview
                            key={webviewKey}
                            ref={webviewRef as React.RefObject<HTMLElement>}
                            src={currentUrl}
                            // Persistent partition so imported browser cookies (logins)
                            // survive reloads and are reused across preview sessions.
                            partition={PREVIEW_BROWSER_PARTITION}
                            // Keep painting when Alma is backgrounded so the PIP mirror
                            // (and CDP frame capture) stays live while the user works elsewhere.
                            webpreferences="backgroundThrottling=false"
                            style={{
                                position: 'absolute',
                                top: 0,
                                left: 0,
                                width: '100%',
                                height: '100%',
                                border: 'none',
                            }}
                            // @ts-expect-error webview is an Electron-specific element
                            allowpopups="true"
                        />
                        {/* Overlay to prevent webview from capturing mouse events during resize */}
                        {isResizing && <div className="absolute inset-0 z-10" />}
                    </>
                ) : hasError ? (
                    <div className="h-full flex flex-col bg-background">
                        <div className="flex items-start gap-2 px-3 py-2.5 border-b border-border">
                            <AlertCircle className="size-4 shrink-0 text-destructive mt-0.5" />
                            <div className="flex-1 min-w-0 text-left">
                                <p className="text-sm font-medium text-destructive">Failed to start preview server</p>
                                <p className="text-xs text-muted-foreground truncate">{previewServer?.lastError || 'An unknown error occurred'}</p>
                            </div>
                            <div className="flex items-center gap-1.5 shrink-0">
                                <Button variant="outline" size="sm" className="h-7" onClick={handleStartPreview}>
                                    <RefreshCw className="size-3 mr-1" />
                                    Retry
                                </Button>
                                {(previewServer?.logOutput || previewServer?.lastError) && (
                                    <Button
                                        variant="outline"
                                        size="sm"
                                        className="h-7"
                                        onClick={handleSendErrorToChat}
                                        title="Send the error to the AI to diagnose and fix"
                                    >
                                        <Wand2 className="size-3 mr-1" />
                                        Fix with AI
                                    </Button>
                                )}
                            </div>
                        </div>
                        <OverflowContainer className="flex-1 min-h-0 bg-muted/30">
                            <pre className="p-3 text-xs font-mono whitespace-pre-wrap break-words text-destructive/90">
                                {stripAnsi(previewServer?.logOutput || '').trim() || previewServer?.lastError || 'No error output was captured.'}
                            </pre>
                        </OverflowContainer>
                    </div>
                ) : isInstalling || isStarting ? (
                    <div className="h-full flex flex-col bg-background">
                        <div className="flex items-center gap-2 px-3 py-2 border-b border-border">
                            {isInstalling ? (
                                <>
                                    <Download className="size-4 animate-pulse text-primary" />
                                    <span className="text-sm font-medium">Installing dependencies...</span>
                                </>
                            ) : (
                                <>
                                    <Loader2 className="size-4 animate-spin text-primary" />
                                    <span className="text-sm font-medium">Starting server...</span>
                                </>
                            )}
                        </div>
                        <OverflowContainer className="flex-1 min-h-0 bg-muted/30">
                            <pre className="p-3 text-xs font-mono whitespace-pre-wrap text-muted-foreground">
                                {logOutput || (isInstalling ? 'Preparing to install...' : 'Initializing...')}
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
                        <p className="text-sm font-medium mb-1">Ready to Browse</p>
                        <p className="text-xs text-muted-foreground/60 mb-4 max-w-[240px] text-center">
                            Enter a URL in the address bar or start a preview server
                        </p>
                        <Button variant="outline" size="sm" onClick={handleStartPreview} disabled={!workspaceId}>
                            <Play className="size-3 mr-1" />
                            Start Preview
                        </Button>
                    </div>
                )}
            </div>
        </div>
    );
});
