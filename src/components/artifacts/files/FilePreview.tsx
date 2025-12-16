import { memo } from 'react';
import { Loader2, FileCode } from 'lucide-react';
import { Prism as SyntaxHighlighter } from 'react-syntax-highlighter';
import { oneDark, oneLight } from 'react-syntax-highlighter/dist/esm/styles/prism';
import { useTheme } from '@/hooks';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { ScrollArea } from '@/components/ui/scroll-area';

export const FilePreview = memo(function FilePreview() {
    const { selectedFilePath, selectedFileContent, selectedFileLanguage, isLoadingFileContent } = useArtifactWorkspaceContext();
    const { theme } = useTheme();

    if (isLoadingFileContent) {
        return (
            <div className="h-full flex items-center justify-center">
                <Loader2 className="size-6 animate-spin text-muted-foreground" />
            </div>
        );
    }

    if (!selectedFileContent) {
        return (
            <div className="h-full flex flex-col items-center justify-center text-muted-foreground">
                <FileCode className="size-12 mb-2 opacity-50" />
                <p className="text-sm">No content to display</p>
            </div>
        );
    }

    const isDark = theme === 'dark';

    return (
        <div className="h-full flex flex-col">
            {/* File path header */}
            <div className="px-3 py-1.5 border-b border-border bg-muted/30">
                <span className="text-xs font-mono text-muted-foreground">{selectedFilePath}</span>
            </div>

            {/* Code content */}
            <ScrollArea className="flex-1">
                <SyntaxHighlighter
                    className="overflow-hidden"
                    codeTagProps={{
                        className: 'font-mono text-sm',
                    }}
                    customStyle={{
                        margin: 0,
                        padding: '1rem',
                        fontSize: '0.8125rem',
                        background: 'transparent',
                        whiteSpace: 'pre-wrap',
                        wordWrap: 'break-word',
                        overflowWrap: 'break-word',
                    }}
                    language={selectedFileLanguage || 'plaintext'}
                    showLineNumbers={true}
                    lineNumberStyle={{
                        color: 'hsl(var(--muted-foreground))',
                        paddingRight: '1rem',
                        minWidth: '2.5rem',
                        whiteSpace: 'nowrap',
                        opacity: 0.5,
                    }}
                    style={isDark ? oneDark : oneLight}
                >
                    {selectedFileContent}
                </SyntaxHighlighter>
            </ScrollArea>
        </div>
    );
});
