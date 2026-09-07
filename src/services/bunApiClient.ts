import type { BunRuntimeStatus, BunExecutionConfig, BunExecutionSession, BunWsMessage } from '@/types/bun';
import { apiClient } from './apiClient';
import { fetchWithTimeout } from './fetchWithTimeout';

// Fallback for early calls before the api server bridge reports its URL.
// Never hardcode this elsewhere: on iOS/relay the real base URL is remote
// and may carry a path prefix.
const FALLBACK_API_BASE = 'http://localhost:23001';

function apiBase(): string {
    return apiClient.getBaseURL() ?? FALLBACK_API_BASE;
}

function wsBase(): string {
    return apiBase().replace(/^http/, 'ws');
}

class BunApiClient {
    /**
     * Get Bun runtime status
     */
    async getStatus(): Promise<BunRuntimeStatus> {
        const response = await fetchWithTimeout(`${apiBase()}/api/bun/status`);
        if (!response.ok) {
            throw new Error('Failed to get Bun status');
        }
        return response.json();
    }

    /**
     * Execute code in Bun sandbox
     */
    async execute(config: BunExecutionConfig): Promise<{ executionId: string }> {
        const response = await fetchWithTimeout(`${apiBase()}/api/bun/execute`, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
            },
            body: JSON.stringify(config),
        });
        if (!response.ok) {
            const data = await response.json();
            throw new Error(data.error || 'Failed to execute code');
        }
        return response.json();
    }

    /**
     * Get execution session status
     */
    async getExecution(executionId: string): Promise<BunExecutionSession> {
        const response = await fetchWithTimeout(`${apiBase()}/api/bun/executions/${executionId}`);
        if (!response.ok) {
            const data = await response.json();
            throw new Error(data.error || 'Failed to get execution');
        }
        return response.json();
    }

    /**
     * Cancel execution
     */
    async cancel(executionId: string): Promise<{ cancelled: boolean }> {
        const response = await fetchWithTimeout(`${apiBase()}/api/bun/executions/${executionId}`, {
            method: 'DELETE',
        });
        if (!response.ok) {
            const data = await response.json();
            throw new Error(data.error || 'Failed to cancel execution');
        }
        return response.json();
    }

    /**
     * Connect to WebSocket for real-time execution output
     */
    connectWs(executionId: string, onMessage: (msg: BunWsMessage) => void): WebSocket {
        const ws = new WebSocket(`${wsBase()}/ws/bun/${executionId}`);

        ws.onmessage = event => {
            try {
                const msg = JSON.parse(event.data) as BunWsMessage;
                onMessage(msg);
            } catch (error) {
                console.error('Failed to parse WebSocket message:', error);
            }
        };

        ws.onerror = error => {
            console.error('WebSocket error:', error);
        };

        return ws;
    }

    /**
     * Execute code and wait for completion with real-time output
     */
    async executeWithOutput(config: BunExecutionConfig, onOutput: (type: 'stdout' | 'stderr', data: string) => void): Promise<BunExecutionSession> {
        const { executionId } = await this.execute(config);

        return new Promise((resolve, reject) => {
            const ws = this.connectWs(executionId, msg => {
                if (msg.type === 'stdout' || msg.type === 'stderr') {
                    onOutput(msg.type, msg.data);
                } else if (msg.type === 'exit') {
                    ws.close();
                    try {
                        const result = JSON.parse(msg.data);
                        resolve({
                            id: executionId,
                            status: result.success ? 'completed' : 'error',
                            startTime: Date.now() - result.duration,
                            endTime: Date.now(),
                            result,
                        });
                    } catch {
                        this.getExecution(executionId).then(resolve).catch(reject);
                    }
                }
            });

            ws.onerror = () => {
                // Fall back to polling if WebSocket fails
                this.pollExecution(executionId).then(resolve).catch(reject);
            };
        });
    }

    /**
     * Poll execution status until completion
     */
    private async pollExecution(executionId: string): Promise<BunExecutionSession> {
        const maxAttempts = 600; // 10 minutes with 1 second intervals
        let attempts = 0;

        while (attempts < maxAttempts) {
            const session = await this.getExecution(executionId);
            if (session.status !== 'pending' && session.status !== 'running') {
                return session;
            }
            await new Promise(resolve => setTimeout(resolve, 1000));
            attempts++;
        }

        throw new Error('Execution polling timeout');
    }
}

export const bunApiClient = new BunApiClient();
