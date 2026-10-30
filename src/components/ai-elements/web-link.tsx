'use client';

import { isValidElement, memo, useCallback, useState, type ReactNode } from 'react';
import { Globe } from 'lucide-react';
import { cn } from '@/lib/utils';
import { useOpenHttpLink } from '@/hooks/useOpenHttpLink';
import { describeUrl, isBareUrlText, linkHost } from '@/lib/linkLabel';

// Hosts whose favicon failed at every source this session — skip straight to the
// globe glyph instead of re-requesting on every re-render / every other message.
const faviconMisses = new Set<string>();

function faviconSources(host: string): string[] {
    return [`https://www.google.com/s2/favicons?domain=${encodeURIComponent(host)}&sz=32`, `https://${host}/favicon.ico`];
}

// The site mark in front of a link. Sized off the surrounding font so it sits
// like a glyph rather than an image; falls through the sources, then to a globe.
const SiteFavicon = memo(function SiteFavicon({ host }: { host: string }) {
    const sources = faviconSources(host);
    const [index, setIndex] = useState(() => (faviconMisses.has(host) ? sources.length : 0));
    const onError = useCallback(() => {
        setIndex(i => {
            const next = i + 1;
            if (next >= sources.length) faviconMisses.add(host);
            return next;
        });
    }, [host, sources.length]);

    const glyph = 'mr-[0.35em] inline-block size-[1em] max-h-4 max-w-4 shrink-0 align-[-0.15em]';
    if (index >= sources.length) {
        return <Globe className={cn(glyph, 'opacity-60')} aria-hidden />;
    }
    return (
        <img
            src={sources[index]}
            alt=""
            loading="lazy"
            decoding="async"
            draggable={false}
            onError={onError}
            // A light plate in dark mode, so a dark mark (GitHub's) still reads.
            className={cn(glyph, 'rounded-[3px] object-contain dark:bg-white dark:p-px')}
        />
    );
});

/**
 * The plain text of a link's children, or null when the link wraps something
 * that isn't text (a badge image, say) — those keep their own look.
 */
function textOf(node: ReactNode): string | null {
    if (node == null || typeof node === 'boolean') return '';
    if (typeof node === 'string' || typeof node === 'number') return String(node);
    if (Array.isArray(node)) {
        let out = '';
        for (const child of node) {
            const t = textOf(child);
            if (t === null) return null;
            out += t;
        }
        return out;
    }
    if (isValidElement(node)) {
        const props = node.props as { src?: unknown; children?: ReactNode };
        if (node.type === 'img' || props.src) return null;
        return textOf(props.children);
    }
    return '';
}

const graphemes = typeof Intl !== 'undefined' && 'Segmenter' in Intl ? new Intl.Segmenter(undefined, { granularity: 'grapheme' }) : null;

function splitFirstGrapheme(s: string): [string, string] {
    if (graphemes) {
        const first = graphemes.segment(s)[Symbol.iterator]().next().value;
        if (first) return [first.segment, s.slice(first.segment.length)];
    }
    const [first = ''] = Array.from(s);
    return [first, s.slice(first.length)];
}

export type WebLinkProps = React.AnchorHTMLAttributes<HTMLAnchorElement> & { href: string };

/**
 * An http(s) link inside chat markdown, rendered the way Codex does it: the
 * site's favicon followed by a short clickable description, inline with the
 * sentence. A bare URL (no markdown label) gets a readable `host/page` label
 * instead of the raw address; the full URL stays in the tooltip.
 *
 * Opens through the shared click rule (built-in browser; Cmd/Ctrl+click or the
 * chat.openLinksInApp setting for the system browser).
 */
export const WebLink = memo(function WebLink({ href, className, children, title, onClick, ...props }: WebLinkProps) {
    const openHttpLink = useOpenHttpLink();
    const handleClick = useCallback(
        (e: React.MouseEvent<HTMLAnchorElement>) => {
            onClick?.(e);
            if (e.defaultPrevented) return;
            e.preventDefault();
            openHttpLink(href, e);
        },
        [href, onClick, openHttpLink]
    );

    const host = linkHost(href);
    const text = textOf(children);
    const bare = host !== null && text !== null && isBareUrlText(text, href);
    const label: ReactNode = bare ? describeUrl(href) : children;
    const showFavicon = host !== null && text !== null && (bare || text.trim().length > 0);

    // Chrome breaks lines freely around an inline image (a word joiner does not
    // help), so the favicon is glued to the label's first character with a nowrap
    // span; a short label rides along whole so it never splits across lines.
    let body: ReactNode = label;
    if (showFavicon && host) {
        const labelText = typeof label === 'string' ? label : (text ?? '');
        if (typeof label === 'string' && labelText.length > 24) {
            const [head, rest] = splitFirstGrapheme(label);
            body = (
                <>
                    <span className="whitespace-nowrap">
                        <SiteFavicon host={host} />
                        {head}
                    </span>
                    {rest}
                </>
            );
        } else if (labelText.length > 24) {
            // Rich, long label (markup inside): nothing to glue to without reflowing it.
            body = (
                <>
                    <SiteFavicon host={host} />
                    {label}
                </>
            );
        } else {
            body = (
                <span className="whitespace-nowrap">
                    <SiteFavicon host={host} />
                    {label}
                </span>
            );
        }
    }

    return (
        <a
            href={href}
            title={title ?? (bare ? undefined : href)}
            className={cn('wrap-anywhere font-medium text-primary decoration-primary/40 decoration-1 underline-offset-[3px] hover:underline', className)}
            data-streamdown="link"
            rel="noreferrer"
            target="_blank"
            onClick={handleClick}
            {...props}
        >
            {body}
        </a>
    );
});
