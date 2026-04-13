import { ProviderConfig } from '@/services';

export interface ProviderBroadcastMessage {
    type: 'provider_created' | 'provider_updated' | 'provider_deleted';
    data: ProviderConfig | { id: string };
    timestamp: string;
}

class ProviderSyncClient {
    private baseURL: string | null = null;
    private providerSyncWs: WebSocket | null = null;
    private providerListeners = new Set<(message: ProviderBroadcastMessage) => void>();
    private reconnectTimeout: NodeJS.Timeout | null = null;
    private isConnecting = false;

    async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;

            if (this.baseURL) {
                this.connectProviderSync();
            }
        }
    }

    private connectProviderSync() {
        if (!this.baseURL) return;

        // Prevent duplicate connections
        if (this.isConnecting || (this.providerSyncWs && this.providerSyncWs.readyState === WebSocket.OPEN)) {
            return;
        }

        this.isConnecting = true;

        const wsURL = this.baseURL.replace('http://', 'ws://').replace('https://', 'wss://');
        this.providerSyncWs = new WebSocket(`${wsURL}/ws/providers`);

        this.providerSyncWs.onopen = () => {
            this.isConnecting = false;
            console.log('Provider sync WebSocket connected');
            // Clear any pending reconnection
            if (this.reconnectTimeout) {
                clearTimeout(this.reconnectTimeout);
                this.reconnectTimeout = null;
            }
        };

        this.providerSyncWs.onmessage = event => {
            try {
                const message = JSON.parse(event.data) as ProviderBroadcastMessage;
                if (message.type.startsWith('provider_')) {
                    this.handleProviderSyncMessage(message);
                }
            } catch (error) {
                console.error('Provider sync message error:', error);
            }
        };

        this.providerSyncWs.onclose = () => {
            this.isConnecting = false;
            console.log('Provider sync WebSocket disconnected');
            // Attempt to reconnect after 3 seconds
            this.scheduleReconnect();
        };

        this.providerSyncWs.onerror = error => {
            this.isConnecting = false;
            console.error('Provider sync WebSocket error:', error);
        };
    }

    private scheduleReconnect() {
        if (this.reconnectTimeout) return;

        this.reconnectTimeout = setTimeout(() => {
            // Clear the timeout ref so reconnection can be rescheduled if this attempt fails
            this.reconnectTimeout = null;
            console.log('Attempting to reconnect provider sync WebSocket...');
            this.connectProviderSync();
        }, 3000);
    }

    private handleProviderSyncMessage(message: ProviderBroadcastMessage) {
        // Notify provider listeners about changes
        this.providerListeners.forEach(listener => {
            try {
                listener(message);
            } catch (error) {
                console.error('Provider listener error:', error);
            }
        });
    }

    // Event listeners for provider changes
    addProviderListener(callback: (message: ProviderBroadcastMessage) => void): () => void {
        this.providerListeners.add(callback);
        return () => {
            this.providerListeners.delete(callback);
        };
    }

    // Cleanup
    disconnect() {
        // Close provider sync WebSocket
        if (this.providerSyncWs) {
            this.providerSyncWs.close();
            this.providerSyncWs = null;
        }

        // Clear reconnection timeout
        if (this.reconnectTimeout) {
            clearTimeout(this.reconnectTimeout);
            this.reconnectTimeout = null;
        }

        // Clear listeners
        this.providerListeners.clear();
    }
}

export const providerSyncClient = new ProviderSyncClient();
