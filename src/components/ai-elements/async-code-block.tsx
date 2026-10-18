'use client';

import { cn } from '@/lib/utils';
import { memo, useState, useEffect, useMemo, useCallback, useContext, useRef, type ReactNode, isValidElement } from 'react';
import { createPortal } from 'react-dom';
import { highlightCode } from '@/lib/shikiHighlighter';
import { useTheme } from '@/hooks';
import i18n from '@/lib/i18n';
import { InfographicBlock } from './infographic-block';
import { StrudelBlock } from './strudel-block';
import { MermaidBlock } from './mermaid-block';
import { LanguageIcon } from './language-icon';
import { Check, Copy } from 'lucide-react';
import { useStreamingContext } from './streaming-context';
import { ArtifactWorkspaceContext } from '@/contexts/artifactWorkspaceContextDef';
import { resolveFileReference, openFileReferenceLive, looksLikeFilePath } from '@/lib/fileReference';
import { toast } from 'sonner';
import { parsePreviewUrl } from '@/lib/previewLink';
import { PreviewLinkChip } from './preview-link';
import { useOpenHttpLink } from '@/hooks/useOpenHttpLink';

// Flatten any Streamdown children shape (string, number, array, element) to text.
// The word-fade streaming wrapper can hand us array/element children instead of a
// flat string, so both the inline-code file-reference check and the code-block
// content extraction go through this.
function extractText(node: ReactNode): string {
    if (node == null || node === false || node === true) return '';
    if (typeof node === 'string') return node;
    if (typeof node === 'number') return String(node);
    if (Array.isArray(node)) return node.map(extractText).join('');
    if (isValidElement(node)) {
        const props = node.props as { children?: ReactNode } | null;
        return props && 'children' in props ? extractText(props.children) : '';
    }
    return '';
}

// Base pill styling shared by plain inline code and clickable file references.
// Text color is applied separately so `text-primary` (file ref) doesn't collide
// with `text-foreground` (plain) under Tailwind's same-specificity rules.
// Plain monospace, no filled pill: a message with a handful of identifiers
// used to read as a row of grey patches breaking up the sentence. Size is
// relative (`em`) so it follows whatever text it sits in — body, a heading, a
// tool card's `text-sm` result — instead of a fixed `text-sm`.
const INLINE_CODE_BASE = 'font-mono text-[0.9em]';

// A whole inline-code span that is one http(s) URL (`https://…`).
const INLINE_CODE_URL = /^https?:\/\/\S+$/;

// Inline code that is a URL stays code-styled but becomes a real link, so it can
// be clicked and right-click → "Open link in new tab" works. Split out so the
// link hook only mounts for the rare URL span, not every inline code.
const InlineCodeLink = memo(function InlineCodeLink({ href, className, children }: { href: string; className?: string; children?: ReactNode }) {
    const openHttpLink = useOpenHttpLink();
    return (
        <a
            href={href}
            target="_blank"
            rel="noreferrer"
            className="text-primary decoration-primary/40 underline-offset-[3px] hover:underline"
            data-streamdown="link"
            onClick={e => {
                e.preventDefault();
                openHttpLink(href, e);
            }}
        >
            <code className={cn(INLINE_CODE_BASE, 'wrap-anywhere', className)} data-streamdown="inline-code">
                {children}
            </code>
        </a>
    );
});

// Inline code. When its text names a file in the thread workspace it renders as a
// clickable pill that opens the Artifact Sidebar's Files preview — same open sequence
// as EndResourceCard. Otherwise it's ordinary inline code.
//
// Clickability is decided optimistically (path-shaped text is enough) rather than by
// resolving against the file tree at render: a freshly-generated file lags the message
// that references it (the workspace watcher syncs the tree a beat later), and a completed
// message won't re-resolve afterwards. The real lookup happens at click time against the
// live published tree, so a path-shaped string that isn't actually a file just no-ops.
const InlineCode = memo(function InlineCode({ className, children, ...props }: { className?: string; children?: ReactNode }) {
    // No useI18n() here: a long reply mounts hundreds of inline-code spans and
    // each react-i18next subscription was the single most expensive app frame
    // while bringing a row on screen. The only string needed is the pill's
    // tooltip, read straight from i18next in that branch.
    const workspaceCtx = useContext(ArtifactWorkspaceContext);
    const hasWorkspace = !!workspaceCtx;
    const text = useMemo(() => extractText(children), [children]);

    // A localhost preview URL (e.g. `http://localhost:3000`) → a one-click chip that
    // opens the Preview panel. Only inside a workspace chat, where there is one to open.
    const preview = useMemo(() => (hasWorkspace ? parsePreviewUrl(text) : null), [hasWorkspace, text]);

    // Resolve now if the tree already has it; otherwise fall back to the shape check
    // so the pill is still clickable during the tree-sync race.
    const resolvedNow = useMemo(() => {
        const tree = workspaceCtx?.fileTree;
        if (!tree || tree.length === 0) return null;
        return resolveFileReference(text, tree, workspaceCtx?.workspacePath ?? null);
    }, [text, workspaceCtx?.fileTree, workspaceCtx?.workspacePath]);

    const isFileRef = !!workspaceCtx && (!!resolvedNow || looksLikeFilePath(text));

    const openInSidebar = useCallback(() => {
        // Resolve + open against the live module snapshot, NOT the (possibly stale)
        // context closure: a completed message doesn't re-render on context change, so
        // its captured fileTree/selectFile can predate the workspace being ready.
        // Re-fetches the tree from disk before giving up; a pill that is painted as
        // a link but is not a real file says so instead of silently doing nothing.
        void openFileReferenceLive(text).then(outcome => {
            if (outcome === 'not-found') toast.error(i18n.t('chat.fileReference.notFound', { name: text.trim() }));
        });
    }, [text]);

    if (preview) {
        return <PreviewLinkChip url={preview.url} label={preview.label} className={className} />;
    }

    const trimmed = text.trim();
    if (INLINE_CODE_URL.test(trimmed)) {
        return (
            <InlineCodeLink href={trimmed} className={className}>
                {children}
            </InlineCodeLink>
        );
    }

    if (!isFileRef) {
        return (
            <code className={cn(INLINE_CODE_BASE, 'text-foreground/85', className)} data-streamdown="inline-code" {...props}>
                {children}
            </code>
        );
    }

    return (
        <code
            role="button"
            tabIndex={0}
            onClick={openInSidebar}
            onKeyDown={e => {
                if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault();
                    openInSidebar();
                }
            }}
            className={cn(
                INLINE_CODE_BASE,
                '-mx-0.5 cursor-pointer rounded px-0.5 text-primary underline-offset-2 transition-colors hover:bg-primary/10 hover:underline',
                className
            )}
            data-streamdown="inline-code"
            data-file-ref={resolvedNow?.relPath ?? text}
            title={i18n.t('chat.endResource.reviewInSidebar')}
            {...props}
        >
            {children}
        </code>
    );
});

// Pattern to extract language from className
const LANGUAGE_PATTERN = /language-([^\s]+)/;

interface CodeProps {
    node?: {
        position?: {
            start: { line: number };
            end: { line: number };
        };
    };
    className?: string;
    children?: ReactNode;
    isStreaming?: boolean;
}

interface AsyncCodeBlockProps {
    code: string;
    language: string;
    className?: string;
    isStreaming?: boolean;
}

const STREAMING_HIGHLIGHT_THROTTLE_MS = 250;

/**
 * Last highlight per language+theme, kept OUTSIDE the component.
 *
 * A streaming code block remounts every so often — measured 3 to 4 times
 * during a single 75-second generation — and component state goes with it, so
 * the block fell back to plain text until the next throttled highlight landed.
 * That is the colour "一会有一会没有": nothing was wrong with the highlight,
 * it was simply thrown away and recomputed.
 *
 * Keyed by language and theme rather than by exact content, because during
 * streaming the content is never the same twice; what survives usefully is the
 * highlight of a PREFIX of what is on screen now.
 */
const LAST_HIGHLIGHT = new Map<string, { content: string; lines: string[] }>();
const highlightCacheKey = (language: string, isDark: boolean) => `${language}|${isDark ? 'dark' : 'light'}`;

/**
 * The last highlight for this language and theme, handed over as-is.
 *
 * No prefix test here on purpose: how much of it still applies is decided line
 * by line at render, so a cached highlight that diverges halfway still colours
 * everything above the divergence. Gating the whole thing on a prefix match is
 * what left the block plain for a frame at the end of a stream.
 */
function usableCachedHighlight(language: string, isDark: boolean): { content: string; lines: string[] } | null {
    const hit = LAST_HIGHLIGHT.get(highlightCacheKey(language, isDark));
    return hit && hit.content.length > 0 ? hit : null;
}

/** Split code into rendered rows, dropping the phantom row a trailing newline leaves. */
function splitCodeLines(code: string): string[] {
    const lines = code.split('\n');
    if (lines.length > 1 && lines[lines.length - 1] === '') lines.pop();
    return lines;
}

/**
 * A blank source line comes back from Shiki as `<span class="line"></span>` —
 * an empty inline span, which gives its row NO line box (0 px), whereas the
 * plain render shows it as a non-breaking space (one full row). Blocks with
 * blank lines therefore shrank by one row per blank line the moment the async
 * highlight landed — a layout shift under the reader. Blank lines keep the
 * plain nbsp row in both states.
 */
function isBlankLineHtml(html: string | undefined): boolean {
    if (!html) return true;
    return (
        html
            .replace(/<[^>]*>/g, '')
            .replace(/&nbsp;/g, ' ')
            .trim() === ''
    );
}

function parseShikiLines(highlightedHtml: string): string[] {
    const codeMatch = highlightedHtml.match(/<code[^>]*>([\s\S]*?)<\/code>/);
    if (!codeMatch) return [];

    const codeContent = codeMatch[1];
    const lineStartRegex = /<span class="line"[^>]*>/g;
    let match;
    const starts: number[] = [];

    while ((match = lineStartRegex.exec(codeContent)) !== null) {
        starts.push(match.index);
    }

    const result: string[] = [];
    for (let i = 0; i < starts.length; i++) {
        const start = starts[i];
        const end = i + 1 < starts.length ? starts[i + 1] : codeContent.length;
        let line = codeContent.slice(start, end).trim();
        if (!line.endsWith('</span>')) {
            const lastSpanClose = line.lastIndexOf('</span>');
            if (lastSpanClose !== -1) {
                line = line.slice(0, lastSpanClose + 7);
            }
        }
        // A blank line comes back as `<span class="line"></span>` — no text,
        // therefore no line box, therefore ZERO height, while the unhighlighted
        // branch renders the same line as a non-breaking space and is 17px
        // tall. Every time
        // a throttled highlight landed, the blank lines in the block collapsed
        // and the whole thread jumped up; the next delta re-added them and it
        // jumped back down. Measured 17.06px per blank row, several times a
        // second while a code block streams.
        result.push(EMPTY_SHIKI_LINE.test(line) ? line.replace('></span>', '>&nbsp;</span>') : line);
    }

    return result;
}

/** `<span class="line">` with nothing inside it — shiki's rendering of a blank line. */
const EMPTY_SHIKI_LINE = /^<span class="line"[^>]*><\/span>$/;

/**
 * Hook to create a sticky copy button that follows the scroll container
 */
function useStickyButton(containerRef: React.RefObject<HTMLDivElement | null>, buttonRef: React.RefObject<HTMLButtonElement | null>) {
    const [stickyState, setStickyState] = useState<{ isSticky: boolean; top: number; right: number } | null>(null);
    const stickyStateRef = useRef<{ isSticky: boolean; top: number; right: number } | null>(null);
    // Store the button's right position when it's not sticky
    const buttonRightRef = useRef<number | null>(null);

    const setStickyStateIfChanged = useCallback((nextState: { isSticky: boolean; top: number; right: number } | null) => {
        const prev = stickyStateRef.current;
        const hasChanged =
            !prev ||
            !nextState ||
            prev.isSticky !== nextState.isSticky ||
            Math.abs(prev.top - nextState.top) >= 1 ||
            Math.abs(prev.right - nextState.right) >= 1;

        if (!hasChanged) {
            return;
        }

        stickyStateRef.current = nextState;
        setStickyState(nextState);
    }, []);

    useEffect(() => {
        const container = containerRef.current;
        const button = buttonRef.current;
        if (!container) return;

        // Find the scroll container (the element with overflow-y-auto)
        let scrollContainer: HTMLElement | null = container.parentElement;
        while (scrollContainer && !scrollContainer.classList.contains('overflow-y-auto')) {
            scrollContainer = scrollContainer.parentElement;
        }
        if (!scrollContainer) return;

        let animationFrameId: number | null = null;
        const STICKY_ENTER_THRESHOLD_PX = 12;
        const STICKY_EXIT_THRESHOLD_PX = 4;

        const updateStickyState = () => {
            const containerRect = container.getBoundingClientRect();
            const scrollRect = scrollContainer.getBoundingClientRect();
            const scrollContainerHeight = scrollRect.height;

            // Only enable sticky if code block is taller than the visible area
            if (containerRect.height <= scrollContainerHeight) {
                setStickyStateIfChanged(null);
                return;
            }

            // Capture button position when visible
            if (button && !stickyStateRef.current?.isSticky) {
                const buttonRect = button.getBoundingClientRect();
                buttonRightRef.current = window.innerWidth - buttonRect.right;
            }

            // Button should be sticky when:
            // 1. The container's top is above the scroll container's top
            // 2. The container's bottom is still below the scroll container's top + some padding
            const topOffset = containerRect.top - scrollRect.top;
            const bottomVisible = containerRect.bottom > scrollRect.top + 50;
            const isCurrentlySticky = Boolean(stickyStateRef.current?.isSticky);
            const shouldBeSticky = isCurrentlySticky
                ? topOffset < STICKY_EXIT_THRESHOLD_PX && bottomVisible
                : topOffset < -STICKY_ENTER_THRESHOLD_PX && bottomVisible;

            if (shouldBeSticky && buttonRightRef.current !== null) {
                setStickyStateIfChanged({
                    isSticky: true,
                    top: Math.round(scrollRect.top + 12), // Match header p-3 padding
                    right: Math.round(buttonRightRef.current),
                });
            } else {
                setStickyStateIfChanged(null);
            }
        };

        const scheduleUpdate = () => {
            if (animationFrameId !== null) return;
            animationFrameId = window.requestAnimationFrame(() => {
                animationFrameId = null;
                updateStickyState();
            });
        };

        scrollContainer.addEventListener('scroll', scheduleUpdate, { passive: true });
        window.addEventListener('resize', scheduleUpdate, { passive: true });

        // Initial check
        scheduleUpdate();

        return () => {
            if (animationFrameId !== null) {
                window.cancelAnimationFrame(animationFrameId);
                animationFrameId = null;
            }
            scrollContainer?.removeEventListener('scroll', scheduleUpdate);
            window.removeEventListener('resize', scheduleUpdate);
        };
    }, [containerRef, buttonRef, setStickyStateIfChanged]);

    return stickyState;
}

/**
 * Async code block component that uses our queue-based highlighter
 * instead of Streamdown's synchronous Shiki which blocks the main thread
 */
export const AsyncCodeBlock = memo(function AsyncCodeBlock({ code, language, className, isStreaming = false }: AsyncCodeBlockProps) {
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';
    // Seeded from the cache so a remount mid-stream keeps its colours instead
    // of dropping to plain text until the next throttled highlight lands.
    const seed = usableCachedHighlight(language, isDark);
    const [highlightedLines, setHighlightedLines] = useState<string[]>(() => seed?.lines ?? []);
    // The code the current highlight was computed from, split the same way the
    // rendered rows are, so validity can be judged line by line.
    const [highlightedSourceLines, setHighlightedSourceLines] = useState<string[]>(() => (seed ? splitCodeLines(seed.content) : []));
    const [copied, setCopied] = useState(false);
    const containerRef = useRef<HTMLDivElement>(null);
    const buttonRef = useRef<HTMLButtonElement>(null);
    const lastHighlightTimeRef = useRef(0);
    const pendingHighlightRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const highlightRequestIdRef = useRef(0);

    const stickyState = useStickyButton(containerRef, buttonRef);
    // Drop the phantom row that `split('\n')` leaves behind when the buffer
    // ends in a newline. During streaming that row appears and disappears with
    // almost every delta, and it is the highest-frequency source of the height
    // changing at all; it also isn't a line anyone wrote.
    const rawLines = useMemo(() => splitCodeLines(code), [code]);

    const handleCopy = useCallback(async () => {
        try {
            await navigator.clipboard.writeText(code);
            setCopied(true);
            setTimeout(() => setCopied(false), 2000);
        } catch (err) {
            console.error('Failed to copy code:', err);
        }
    }, [code]);

    const runHighlight = useCallback(
        (contentToHighlight: string) => {
            const requestId = ++highlightRequestIdRef.current;
            highlightCode(contentToHighlight, language, isDark)
                .then(html => {
                    if (requestId !== highlightRequestIdRef.current) return;
                    const lines = parseShikiLines(html);
                    const sourceLines = splitCodeLines(contentToHighlight);
                    // Publish before setting state: a remount that happens
                    // between now and the next paint reads this and starts
                    // coloured.
                    LAST_HIGHLIGHT.set(highlightCacheKey(language, isDark), { content: contentToHighlight, lines });
                    setHighlightedLines(lines);
                    setHighlightedSourceLines(sourceLines);
                })
                .catch(() => {
                    // Keep whatever is on screen. Discarding it turns one
                    // failed highlight into a visible flash of plain text, and
                    // the previous colours are still correct for the lines
                    // they cover.
                    if (requestId !== highlightRequestIdRef.current) return;
                });
        },
        [language, isDark]
    );

    useEffect(() => {
        if (!code) {
            // Nothing to highlight, but nothing to throw away either: the
            // code element is momentarily empty at re-parse boundaries during
            // streaming, and clearing here made the block flash plain.
            return;
        }

        if (isStreaming) {
            const now = Date.now();
            const elapsed = now - lastHighlightTimeRef.current;

            if (elapsed >= STREAMING_HIGHLIGHT_THROTTLE_MS) {
                lastHighlightTimeRef.current = now;
                runHighlight(code);
            } else {
                if (pendingHighlightRef.current) {
                    clearTimeout(pendingHighlightRef.current);
                }
                pendingHighlightRef.current = setTimeout(() => {
                    lastHighlightTimeRef.current = Date.now();
                    runHighlight(code);
                    pendingHighlightRef.current = null;
                }, STREAMING_HIGHLIGHT_THROTTLE_MS - elapsed);
            }
        } else {
            if (pendingHighlightRef.current) {
                clearTimeout(pendingHighlightRef.current);
                pendingHighlightRef.current = null;
            }
            lastHighlightTimeRef.current = Date.now();
            runHighlight(code);
        }

        return () => {
            if (pendingHighlightRef.current) {
                clearTimeout(pendingHighlightRef.current);
                pendingHighlightRef.current = null;
            }
        };
    }, [code, isStreaming, runHighlight]);

    // How many rendered lines the current highlight is allowed to cover.
    //
    // One rule for streaming and settled alike, because the old pair had a
    // cliff between them: streaming accepted a highlight whose first 100 chars
    // matched, settled demanded exact equality — so the moment `isStreaming`
    // went false, the last throttled highlight (never equal to the final code)
    // was rejected outright and EVERY line reverted to plain until the next
    // highlight resolved. Measured as a +102px jump and back on a block with
    // six blank lines, scaling with block size.
    //
    // A highlight of a strict prefix is still good for the lines it fully
    // covers; its final line may be half-typed, so that one is left plain.
    /**
     * How many leading lines the current highlight still describes — compared
     * LINE BY LINE, not as a string prefix.
     *
     * Streaming content is not append-only: measured mid-stream, a highlight of
     * 41 characters was not a prefix of the 61 characters then on screen, four
     * times in a fifteen-line block. A prefix test answers that with "nothing
     * is valid", so the whole block dropped to plain text for a frame and
     * coloured itself again a few milliseconds later — over and over, which is
     * the colour flickering on and off.
     *
     * Line-wise, a change in the middle only costs the lines from that point
     * on. The lines above it are still exactly what was highlighted, so they
     * keep their colours and nothing flashes.
     */
    const highlightedLineBudget = useMemo(() => {
        const max = Math.min(highlightedLines.length, highlightedSourceLines.length, rawLines.length);
        let i = 0;
        while (i < max && highlightedSourceLines[i] === rawLines[i]) i++;
        return i;
    }, [highlightedLines.length, highlightedSourceLines, rawLines]);

    const plainTextStyle = useMemo(
        () => ({
            color: isDark ? '#abb2bf' : '#383a42',
            backgroundColor: isDark ? '#282c34' : '#fafafa',
        }),
        [isDark]
    );

    const copyButton = (
        <button
            ref={buttonRef}
            onClick={handleCopy}
            className="flex size-6 items-center justify-center rounded transition-colors hover:bg-muted-foreground/10 hover:text-foreground"
            title={copied ? i18n.t('codeBlock.copied') : i18n.t('codeBlock.copyCode')}
        >
            {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
        </button>
    );

    return (
        <div
            ref={containerRef}
            // The whole block is ONE surface: the code background is painted on the
            // outer container so the header shares it instead of sitting on top as a
            // grey patch — the only thing separating header from code is a hairline.
            className={cn('group/code relative my-4 w-full overflow-hidden rounded-xl border border-border/60', className)}
            style={plainTextStyle}
            data-language={language}
            data-streamdown="code-block"
        >
            {language ? (
                <div
                    // Optical symmetry, kept tight: the copy button is a SQUARE (size-6,
                    // icon centered) so its hover pill can't hug the right edge; pr-1
                    // plus the button's internal centering ≈ the pl-2 left icon inset.
                    className="flex items-center justify-between border-b border-border/60 pl-2 pr-1 py-1 text-muted-foreground text-xs"
                    data-language={language}
                    data-streamdown="code-block-header"
                >
                    <span className="flex items-center gap-1.5 font-mono lowercase">
                        <LanguageIcon language={language} size={12} />
                        {language}
                    </span>
                    {!stickyState?.isSticky && copyButton}
                </div>
            ) : (
                // No language → nothing to say in a header, so there is none. The copy
                // button lives in the corner but only shows on hover/focus (GitHub-style):
                // a long line runs right under that corner, and a permanently visible
                // glyph would sit on top of the code. When shown it is painted on the
                // code background so the line beneath doesn't bleed through it.
                !stickyState?.isSticky && (
                    <div
                        // Padded to the block corner so the backdrop covers the whole
                        // first text line, not a band through the middle of the glyphs.
                        className="absolute top-0 right-0 rounded-bl p-2 text-muted-foreground opacity-0 transition-opacity group-hover/code:opacity-100 focus-within:opacity-100"
                        style={{ backgroundColor: plainTextStyle.backgroundColor }}
                        data-streamdown="code-block-header"
                    >
                        {copyButton}
                    </div>
                )
            )}
            {stickyState?.isSticky &&
                createPortal(
                    <button
                        onClick={handleCopy}
                        className="fixed z-[100] flex size-6 items-center justify-center rounded text-muted-foreground transition-colors hover:text-foreground"
                        style={{
                            top: stickyState.top,
                            right: stickyState.right,
                        }}
                        title={copied ? i18n.t('codeBlock.copied') : i18n.t('codeBlock.copyCode')}
                    >
                        {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                    </button>,
                    document.body
                )}
            <pre className={cn('p-4 text-sm overflow-x-auto', !language && 'pr-10')} style={plainTextStyle} data-streamdown="code-block-body">
                {rawLines.map((rawLine, lineIndex) => {
                    const hasHighlight = lineIndex < highlightedLineBudget;
                    return (
                        <div key={lineIndex} className="font-mono leading-[1.5] whitespace-pre">
                            {hasHighlight && !isBlankLineHtml(highlightedLines[lineIndex]) ? (
                                <span dangerouslySetInnerHTML={{ __html: highlightedLines[lineIndex] }} />
                            ) : (
                                <span>{rawLine.length > 0 ? rawLine : '\u00A0'}</span>
                            )}
                        </div>
                    );
                })}
            </pre>
        </div>
    );
});

/**
 * Custom code component for Streamdown that handles both inline code and code blocks
 * Uses async highlighting for code blocks to prevent UI blocking
 */
export const AsyncCode = memo(function AsyncCode({ node, className, children, isStreaming: isStreamingProp, ...props }: CodeProps) {
    // Use context for streaming state, with prop as fallback
    const isStreamingFromContext = useStreamingContext();
    const isStreaming = isStreamingProp ?? isStreamingFromContext;

    // Check if this is inline code (single line)
    const isInline = node?.position?.start.line === node?.position?.end.line;

    if (isInline) {
        return (
            <InlineCode className={className} {...props}>
                {children}
            </InlineCode>
        );
    }

    // Extract language from className
    const langMatch = className?.match(LANGUAGE_PATTERN);
    const language = langMatch?.[1] ?? '';

    // Extract code content from children. Streamdown (and the word-fade streaming wrapper, which
    // splits tokens into <span> elements) can hand us a <code> element whose `props.children` is an
    // ARRAY of text/element nodes rather than a flat string. The old check only read string children,
    // so any array shape fell through and rendered as an EMPTY code box — the intermittent gpt-5.5
    // "empty code block" report ("上一轮正常下一轮就空"). Recurse to flatten any node shape to text.
    const code = extractText(children);

    // Use InfographicBlock for infographic DSL
    // Use only start line as stable key — end line changes during streaming and would
    // cause React to remount the entire component on every token, producing jitter.
    if (language === 'infographic') {
        const positionKey = node?.position ? `infographic-${node.position.start.line}` : undefined;
        return <InfographicBlock key={positionKey} code={code} className={className} positionKey={positionKey} />;
    }

    // Use StrudelBlock for strudel/tidal live coding music
    if (language === 'strudel' || language === 'tidal') {
        return <StrudelBlock code={code} className={className} />;
    }

    // Render mermaid diagrams inline (beautiful-mermaid), with click-to-expand into
    // the artifact panel. Incomplete/unsupported diagrams fall back to the code block.
    if (language === 'mermaid') {
        return <MermaidBlock code={code} className={className} isStreaming={isStreaming} />;
    }

    return <AsyncCodeBlock code={code} language={language} className={className} isStreaming={isStreaming} />;
});
