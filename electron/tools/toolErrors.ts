export class ToolPermissionDeniedError extends Error {
    readonly code = 'TOOL_PERMISSION_DENIED';

    constructor(message: string) {
        super(message);
        this.name = 'ToolPermissionDeniedError';
    }
}

export function isToolPermissionDeniedError(error: unknown): boolean {
    if (error instanceof ToolPermissionDeniedError) {
        return true;
    }
    if (!error || typeof error !== 'object') {
        return false;
    }
    return (error as { code?: unknown }).code === 'TOOL_PERMISSION_DENIED';
}
