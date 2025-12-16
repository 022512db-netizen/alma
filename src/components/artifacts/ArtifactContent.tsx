import { Suspense, lazy, memo, useState, useEffect } from 'react';
import type { Artifact, ArtifactViewMode } from '@/types/artifact';
import { CodeRenderer } from './renderers/CodeRenderer';
import { Loader2 } from 'lucide-react';
import { cn } from '@/lib/utils';

// Lazy load heavier renderers
const HtmlRenderer = lazy(() => import('./renderers/HtmlRenderer').then(m => ({ default: m.HtmlRenderer })));
const ReactRenderer = lazy(() => import('./renderers/ReactRenderer').then(m => ({ default: m.ReactRenderer })));
const MermaidRenderer = lazy(() => import('./renderers/MermaidRenderer').then(m => ({ default: m.MermaidRenderer })));
const SvgRenderer = lazy(() => import('./renderers/SvgRenderer').then(m => ({ default: m.SvgRenderer })));
const MarkdownRenderer = lazy(() => import('./renderers/MarkdownRenderer').then(m => ({ default: m.MarkdownRenderer })));
const ScriptRenderer = lazy(() => import('./renderers/ScriptRenderer').then(m => ({ default: m.ScriptRenderer })));

interface ArtifactContentProps {
    artifact: Artifact;
    viewMode: ArtifactViewMode;
}

function LoadingFallback() {
    return (
        <div className="flex items-center justify-center h-full">
            <Loader2 className="size-6 animate-spin text-muted-foreground" />
        </div>
    );
}

// Memoized preview renderer to avoid unnecessary re-renders
const PreviewRenderer = memo(function PreviewRenderer({ artifact }: { artifact: Artifact }) {
    return (
        <Suspense fallback={<LoadingFallback />}>
            {artifact.type === 'html' && <HtmlRenderer artifact={artifact} />}
            {artifact.type === 'react' && <ReactRenderer artifact={artifact} />}
            {artifact.type === 'mermaid' && <MermaidRenderer artifact={artifact} />}
            {artifact.type === 'svg' && <SvgRenderer artifact={artifact} />}
            {artifact.type === 'markdown' && <MarkdownRenderer artifact={artifact} />}
            {artifact.type === 'code' && <CodeRenderer artifact={artifact} />}
            {artifact.type === 'script' && <ScriptRenderer artifact={artifact} />}
        </Suspense>
    );
});

export function ArtifactContent({ artifact, viewMode }: ArtifactContentProps) {
    // Track if preview has been shown at least once (for lazy mounting)
    const [hasShownPreview, setHasShownPreview] = useState(false);

    useEffect(() => {
        if (viewMode === 'preview' && !hasShownPreview) {
            setHasShownPreview(true);
        }
    }, [viewMode, hasShownPreview]);

    // Code view is always rendered (fast)
    // Preview view is only rendered after it's been requested at least once
    return (
        <>
            <div className={cn('h-full', viewMode === 'code' ? 'block' : 'hidden')}>
                <CodeRenderer artifact={artifact} />
            </div>
            {(viewMode === 'preview' || hasShownPreview) && (
                <div className={cn('h-full', viewMode === 'preview' ? 'block' : 'hidden')}>
                    <PreviewRenderer artifact={artifact} />
                </div>
            )}
        </>
    );
}
