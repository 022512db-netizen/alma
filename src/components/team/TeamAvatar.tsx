import { useState } from 'react';
import almaIconUrl from '@/assets/alma-icon.png';
import { cn } from '@/lib/utils';

/**
 * Who said it. People get their Gravatar when they gave an email (the hash is
 * all that ever reaches this machine — the email stays on theirs); otherwise
 * initials on a quiet tint that stays the same for the same name, so a
 * reader learns to tell members apart by colour without a legend. The
 * team's Alma gets the app mark. Flat on purpose — an avatar is a label,
 * not a badge.
 */

const TINTS = ['oklch(0.72 0.09 30)', 'oklch(0.72 0.09 80)', 'oklch(0.72 0.09 140)', 'oklch(0.72 0.09 200)', 'oklch(0.72 0.09 260)', 'oklch(0.72 0.09 320)'];

function tintFor(name: string): string {
    let h = 0;
    for (let i = 0; i < name.length; i++) h = (h * 31 + name.charCodeAt(i)) >>> 0;
    return TINTS[h % TINTS.length];
}

function initialsOf(name: string): string {
    const words = name.trim().split(/\s+/).filter(Boolean);
    if (words.length === 0) return '?';
    // CJK names read as one glyph; latin names as first letters of two words.
    if (/[㐀-鿿]/.test(words[0])) return words[0].slice(0, 1);
    return words
        .slice(0, 2)
        .map(w => w[0]!.toUpperCase())
        .join('');
}

/** Hashes Gravatar answered 404 for — no point asking again this session. */
const missing = new Set<string>();

function gravatarUrl(hash: string, px: number): string {
    return `https://gravatar.com/avatar/${hash}?s=${px}&d=404`;
}

export function PersonAvatar({ name, avatar, size = 24, className }: { name: string; avatar?: string | null; size?: number; className?: string }) {
    const [failed, setFailed] = useState(false);
    const hash = avatar && /^[a-f0-9]{64}$/.test(avatar) && !missing.has(avatar) && !failed ? avatar : null;
    const tint = tintFor(name);
    return (
        <span
            aria-hidden
            className={cn('inline-flex shrink-0 select-none items-center justify-center overflow-hidden rounded-full font-medium leading-none', className)}
            style={{
                width: size,
                height: size,
                fontSize: Math.round(size * 0.42),
                color: tint,
                backgroundColor: `color-mix(in oklch, ${tint} 16%, transparent)`,
            }}
        >
            {hash ? (
                <img
                    src={gravatarUrl(hash, size * 2)}
                    alt=""
                    draggable={false}
                    style={{ width: size, height: size }}
                    onError={() => {
                        missing.add(hash);
                        setFailed(true);
                    }}
                />
            ) : (
                initialsOf(name)
            )}
        </span>
    );
}

export function AlmaAvatar({ size = 24, className }: { size?: number; className?: string }) {
    return (
        <span
            aria-hidden
            className={cn('inline-flex shrink-0 items-center justify-center overflow-hidden rounded-full bg-muted', className)}
            style={{ width: size, height: size }}
        >
            <img src={almaIconUrl} alt="" draggable={false} style={{ width: size, height: size }} />
        </span>
    );
}

/** A 6px presence dot — the only place online/offline is shown as colour. */
export function PresenceDot({ online, className }: { online: boolean; className?: string }) {
    return (
        <span
            aria-hidden
            className={cn('inline-block size-1.5 shrink-0 rounded-full', online ? 'bg-[oklch(0.72_0.17_150)]' : 'bg-muted-foreground/40', className)}
        />
    );
}
