import { Children, cloneElement, Fragment, isValidElement, type FC, type ReactNode } from 'react';

// Word-level fade-in via Streamdown `components` overrides. Walking the React
// children tree gives React stable per-position keys, so existing words keep
// their DOM nodes while only newly appearing words animate.

type WordSegmenter = { segment(input: string): Iterable<{ segment: string; isWordLike?: boolean }> };
const SegmenterCtor = (Intl as unknown as { Segmenter?: new (locale: string, opts: { granularity: string }) => WordSegmenter }).Segmenter;
const segmenter: WordSegmenter | null = SegmenterCtor ? new SegmenterCtor('zh', { granularity: 'word' }) : null;

const isWhitespace = (s: string) => /^\s+$/.test(s);

const splitText = (value: string): Array<{ value: string; fade: boolean }> => {
    if (!value) return [];
    if (!segmenter) {
        return value
            .split(/(\s+)/)
            .filter(Boolean)
            .map(v => ({ value: v, fade: !isWhitespace(v) }));
    }

    const out: Array<{ value: string; fade: boolean }> = [];
    for (const seg of segmenter.segment(value)) {
        if (!seg.segment) continue;
        out.push({ value: seg.segment, fade: !isWhitespace(seg.segment) });
    }
    return out;
};

const renderTextAsSpans = (text: string): ReactNode => {
    const parts = splitText(text);
    if (parts.length === 0) return text;

    return parts.map((part, i) => {
        if (!part.fade) return <Fragment key={`t${i}`}>{part.value}</Fragment>;
        return (
            <span key={`w${i}`} className="alma-fade-word">
                {part.value}
            </span>
        );
    });
};

const SKIP_TAGS = new Set(['code', 'pre', 'math', 'mjx-container', 'svg']);

export const fadeWalk = (node: ReactNode): ReactNode => {
    if (node === null || node === undefined || typeof node === 'boolean') return node;
    if (typeof node === 'string') return renderTextAsSpans(node);
    if (typeof node === 'number') return node;

    if (Array.isArray(node)) {
        return Children.map(node, (child, i) => <Fragment key={i}>{fadeWalk(child)}</Fragment>);
    }

    if (isValidElement(node)) {
        const props = node.props as { children?: ReactNode } | undefined;
        if (typeof node.type === 'string' && SKIP_TAGS.has(node.type)) return node;
        if (props?.children !== undefined) {
            return cloneElement(node, undefined, fadeWalk(props.children));
        }
    }

    return node;
};

const FADE_TAGS = ['p', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'li', 'strong', 'em', 'blockquote'] as const;
type FadeTag = (typeof FADE_TAGS)[number];

// eslint-disable-next-line @typescript-eslint/no-explicit-any
const makeFader = (Tag: FadeTag): FC<any> => {
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    const Component: FC<any> = ({ children, ...rest }) => {
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const TagAny = Tag as any;
        return <TagAny {...rest}>{fadeWalk(children)}</TagAny>;
    };
    Component.displayName = `Fade(${Tag})`;
    return Component;
};

// eslint-disable-next-line @typescript-eslint/no-explicit-any
export const fadeComponents: Record<FadeTag, FC<any>> = Object.fromEntries(FADE_TAGS.map(tag => [tag, makeFader(tag)])) as Record<
    FadeTag,
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    FC<any>
>;
