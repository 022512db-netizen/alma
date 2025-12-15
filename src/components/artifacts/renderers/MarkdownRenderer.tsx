import type { Artifact } from '@/types/artifact';
import { ScrollArea } from '@/components/ui/scroll-area';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';

interface MarkdownRendererProps {
    artifact: Artifact;
}

export function MarkdownRenderer({ artifact }: MarkdownRendererProps) {
    return (
        <ScrollArea className="h-full">
            <div className="p-4 prose prose-sm dark:prose-invert max-w-none">
                <ReactMarkdown remarkPlugins={[remarkGfm]}>{artifact.content}</ReactMarkdown>
            </div>
        </ScrollArea>
    );
}
