import { Suspense, lazy } from 'react';
import type { Artifact, ArtifactViewMode } from '@/types/artifact';
import { CodeRenderer } from './renderers/CodeRenderer';
import { Loader2 } from 'lucide-react';

// Lazy load heavier renderers
const HtmlRenderer = lazy(() => import('./renderers/HtmlRenderer').then(m => ({ default: m.HtmlRenderer })));
const ReactRenderer = lazy(() => import('./renderers/ReactRenderer').then(m => ({ default: m.ReactRenderer })));
const MermaidRenderer = lazy(() => import('./renderers/MermaidRenderer').then(m => ({ default: m.MermaidRenderer })));
const SvgRenderer = lazy(() => import('./renderers/SvgRenderer').then(m => ({ default: m.SvgRenderer })));
const MarkdownRenderer = lazy(() => import('./renderers/MarkdownRenderer').then(m => ({ default: m.MarkdownRenderer })));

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

export function ArtifactContent({ artifact, viewMode }: ArtifactContentProps) {
    // Always show code view if viewMode is 'code'
    if (viewMode === 'code') {
        return <CodeRenderer artifact={artifact} />;
    }

    // Preview mode - render based on artifact type
    return (
        <Suspense fallback={<LoadingFallback />}>
            {artifact.type === 'html' && <HtmlRenderer artifact={artifact} />}
            {artifact.type === 'react' && <ReactRenderer artifact={artifact} />}
            {artifact.type === 'mermaid' && <MermaidRenderer artifact={artifact} />}
            {artifact.type === 'svg' && <SvgRenderer artifact={artifact} />}
            {artifact.type === 'markdown' && <MarkdownRenderer artifact={artifact} />}
            {artifact.type === 'code' && <CodeRenderer artifact={artifact} />}
        </Suspense>
    );
}
