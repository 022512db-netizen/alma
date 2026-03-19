import { useState } from 'react';
import { useI18n } from '@/hooks';
import { useMCPClientResources, useMCPResourceContent, type MCPClientResource } from '@/hooks/useMCPClientResources';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription } from '@/components/ui/dialog';
import { Loader2, FileText, File, FolderOpen, Eye, Copy, Check } from 'lucide-react';
import { isTextContent } from '@/types/mcp';

interface MCPResourceViewerProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
}

export function MCPResourceViewer({ open, onOpenChange }: MCPResourceViewerProps) {
    const { t } = useI18n();
    const { mcpResources, isLoading } = useMCPClientResources();
    const [selectedResource, setSelectedResource] = useState<MCPClientResource | null>(null);

    // Group resources by server
    const resourcesByServer = mcpResources.reduce(
        (acc, resource) => {
            if (!acc[resource.serverName]) {
                acc[resource.serverName] = [];
            }
            acc[resource.serverName].push(resource);
            return acc;
        },
        {} as Record<string, MCPClientResource[]>
    );

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="max-w-4xl max-h-[80vh]">
                <DialogHeader>
                    <DialogTitle className="flex items-center gap-2">
                        <FolderOpen size={20} />
                        {t('settings.mcp.resources', 'MCP Resources')}
                    </DialogTitle>
                    <DialogDescription>{t('settings.mcp.resourcesDescription', 'Browse and view resources from connected MCP servers')}</DialogDescription>
                </DialogHeader>

                <div className="flex gap-4 h-[500px]">
                    {/* Resource List */}
                    <div className="w-1/3 border-r pr-4">
                        <OverflowContainer className="h-full">
                            {isLoading ? (
                                <div className="flex items-center justify-center py-8">
                                    <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
                                </div>
                            ) : mcpResources.length === 0 ? (
                                <div className="text-center py-8 text-muted-foreground">
                                    <File size={32} className="mx-auto mb-2 opacity-50" />
                                    <p className="text-sm">{t('settings.mcp.noResources', 'No resources available')}</p>
                                </div>
                            ) : (
                                <div className="space-y-4">
                                    {Object.entries(resourcesByServer).map(([serverName, resources]) => (
                                        <div key={serverName}>
                                            <h4 className="text-sm font-medium text-muted-foreground mb-2">{serverName}</h4>
                                            <div className="space-y-1">
                                                {resources.map(resource => (
                                                    <button
                                                        key={resource.id}
                                                        className={`w-full text-left px-2 py-1.5 rounded text-sm hover:bg-muted transition-colors ${
                                                            selectedResource?.id === resource.id ? 'bg-muted' : ''
                                                        }`}
                                                        onClick={() => setSelectedResource(resource)}
                                                    >
                                                        <div className="flex items-center gap-2">
                                                            <FileText size={14} className="text-muted-foreground shrink-0" />
                                                            <span className="truncate">{resource.name}</span>
                                                        </div>
                                                        {resource.mimeType && (
                                                            <Badge variant="outline" className="text-[10px] mt-1">
                                                                {resource.mimeType}
                                                            </Badge>
                                                        )}
                                                    </button>
                                                ))}
                                            </div>
                                        </div>
                                    ))}
                                </div>
                            )}
                        </OverflowContainer>
                    </div>

                    {/* Resource Content */}
                    <div className="flex-1">
                        {selectedResource ? (
                            <ResourceContentView resource={selectedResource} />
                        ) : (
                            <div className="flex items-center justify-center h-full text-muted-foreground">
                                <div className="text-center">
                                    <Eye size={32} className="mx-auto mb-2 opacity-50" />
                                    <p className="text-sm">{t('settings.mcp.selectResource', 'Select a resource to view')}</p>
                                </div>
                            </div>
                        )}
                    </div>
                </div>
            </DialogContent>
        </Dialog>
    );
}

function ResourceContentView({ resource }: { resource: MCPClientResource }) {
    const { t } = useI18n();
    const { content, isLoading, error } = useMCPResourceContent(resource.serverName, resource.uri);
    const [copied, setCopied] = useState(false);

    const handleCopy = async () => {
        if (content && isTextContent(content)) {
            await navigator.clipboard.writeText(content.text);
            setCopied(true);
            setTimeout(() => setCopied(false), 2000);
        }
    };

    if (isLoading) {
        return (
            <div className="flex items-center justify-center h-full">
                <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
            </div>
        );
    }

    if (error) {
        return (
            <div className="flex items-center justify-center h-full text-destructive">
                <p className="text-sm">{error.message}</p>
            </div>
        );
    }

    if (!content) {
        return null;
    }

    return (
        <div className="h-full flex flex-col">
            {/* Header */}
            <div className="flex items-center justify-between mb-2 pb-2 border-b">
                <div>
                    <h3 className="font-medium">{resource.name}</h3>
                    {resource.description && <p className="text-xs text-muted-foreground">{resource.description}</p>}
                </div>
                {isTextContent(content) && (
                    <Button variant="ghost" size="sm" onClick={handleCopy}>
                        {copied ? <Check size={14} className="mr-1" /> : <Copy size={14} className="mr-1" />}
                        {copied ? t('common.copied', 'Copied') : t('common.copy', 'Copy')}
                    </Button>
                )}
            </div>

            {/* Content */}
            <OverflowContainer className="flex-1 min-h-0">
                {isTextContent(content) ? (
                    <pre className="text-sm font-mono bg-muted p-3 rounded whitespace-pre-wrap break-all">{content.text}</pre>
                ) : (
                    <div className="text-center py-8 text-muted-foreground">
                        <File size={32} className="mx-auto mb-2 opacity-50" />
                        <p className="text-sm">{t('settings.mcp.binaryContent', 'Binary content cannot be displayed')}</p>
                        <p className="text-xs mt-1">
                            {content.mimeType || 'Unknown type'} - {content.blob.length} bytes (base64)
                        </p>
                    </div>
                )}
            </OverflowContainer>
        </div>
    );
}
