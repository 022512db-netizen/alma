import type { APIServerInfo } from '@/types';

export interface Workspace {
    id: string;
    path: string;
    name: string;
    isTemporary: boolean;
    showInList: boolean;
    createdAt: string;
    updatedAt: string;
    threadCount?: number;
}

export interface CreateWorkspaceInput {
    path: string;
    name: string;
    isTemporary?: boolean;
}

export interface UpdateWorkspaceInput {
    name?: string;
    showInList?: boolean;
}

class WorkspaceAPIClient {
    private baseURL: string | null = null;

    async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;
        }
    }

    private async request<T>(endpoint: string, options: RequestInit = {}): Promise<T> {
        if (!this.baseURL) {
            await this.initialize();
        }

        if (!this.baseURL) {
            throw new Error('API server not available');
        }

        const url = `${this.baseURL}${endpoint}`;
        const response = await fetch(url, {
            headers: {
                'Content-Type': 'application/json',
                ...options.headers,
            },
            ...options,
        });

        if (!response.ok) {
            const error = await response.json().catch(() => ({ error: 'Network error' }));
            const err = new Error(error.error || `HTTP ${response.status}`) as Error & { data?: Record<string, unknown> };
            err.data = error;
            throw err;
        }

        const contentType = response.headers.get('content-type');
        if (response.status === 204 || !contentType?.includes('application/json')) {
            return null as T;
        }

        return response.json();
    }

    // Workspace CRUD
    async getWorkspaces(options?: { includeHiddenTemporary?: boolean }): Promise<Workspace[]> {
        const params = new URLSearchParams();
        if (options?.includeHiddenTemporary) {
            params.set('includeHiddenTemporary', 'true');
        }
        const queryString = params.toString();
        const endpoint = queryString ? `/api/workspaces?${queryString}` : '/api/workspaces';
        return this.request<Workspace[]>(endpoint);
    }

    async getWorkspace(id: string): Promise<Workspace> {
        return this.request<Workspace>(`/api/workspaces/${id}`);
    }

    async createWorkspace(data: CreateWorkspaceInput): Promise<Workspace> {
        return this.request<Workspace>('/api/workspaces', {
            method: 'POST',
            body: JSON.stringify(data),
        });
    }

    async updateWorkspace(id: string, data: UpdateWorkspaceInput): Promise<Workspace> {
        return this.request<Workspace>(`/api/workspaces/${id}`, {
            method: 'PUT',
            body: JSON.stringify(data),
        });
    }

    async deleteWorkspace(id: string): Promise<void> {
        await this.request(`/api/workspaces/${id}`, {
            method: 'DELETE',
        });
    }

    // Workspace file operations (for artifact sidebar)
    async getWorkspaceFiles(workspaceId: string): Promise<{ files: FileTreeNode[]; workspacePath: string }> {
        return this.request(`/api/workspaces/${workspaceId}/files`);
    }

    async getWorkspaceFileContent(workspaceId: string, filePath: string): Promise<{ content: string; language: string; path: string }> {
        // Encode each path segment separately to preserve slashes for wildcard route matching
        const encodedPath = filePath
            .split('/')
            .map(segment => encodeURIComponent(segment))
            .join('/');
        return this.request(`/api/workspaces/${workspaceId}/files/${encodedPath}`);
    }

    async touchFile(workspaceId: string, filePath: string): Promise<{ created: boolean }> {
        return this.request(`/api/workspaces/${workspaceId}/files/touch`, {
            method: 'POST',
            body: JSON.stringify({ filePath }),
        });
    }

    // Preview server operations
    async startPreview(workspaceId: string, entryFile?: string): Promise<PreviewServerInfo> {
        return this.request(`/api/workspaces/${workspaceId}/preview/start`, {
            method: 'POST',
            body: JSON.stringify({ entryFile }),
        });
    }

    async stopPreview(workspaceId: string): Promise<void> {
        await this.request(`/api/workspaces/${workspaceId}/preview/stop`, { method: 'POST' });
    }

    async getPreviewStatus(workspaceId: string): Promise<PreviewServerInfo> {
        return this.request(`/api/workspaces/${workspaceId}/preview/status`);
    }

    async getPreviewHtmlFiles(workspaceId: string): Promise<{ htmlFiles: string[] }> {
        return this.request(`/api/workspaces/${workspaceId}/preview/html-files`);
    }

    // Terminal operations
    async createTerminal(workspaceId: string): Promise<{ sessionId: string }> {
        return this.request('/api/terminal/create', {
            method: 'POST',
            body: JSON.stringify({ workspaceId }),
        });
    }

    async killTerminal(sessionId: string): Promise<void> {
        await this.request(`/api/terminal/${sessionId}`, { method: 'DELETE' });
    }

    // Get WebSocket base URL
    async getWsBaseUrl(): Promise<string> {
        if (!this.baseURL) {
            await this.initialize();
        }
        if (!this.baseURL) {
            return 'ws://localhost:23001';
        }
        return this.baseURL.replace('http://', 'ws://').replace('https://', 'wss://');
    }
}

export interface FileTreeNode {
    name: string;
    path: string;
    type: 'file' | 'directory';
    children?: FileTreeNode[];
    size?: number;
    modifiedAt?: string;
}

export interface PreviewServerInfo {
    port?: number;
    url?: string;
    status: 'stopped' | 'installing' | 'starting' | 'running' | 'error';
    projectType?: string;
    lastError?: string;
    /** Real-time log output during install/start */
    logOutput?: string;
}

export const workspaceApiClient = new WorkspaceAPIClient();
