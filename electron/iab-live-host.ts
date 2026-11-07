/**
 * The phone's live browser (`/ws/iab/<threadId>`) for the native desktop app.
 *
 * In Electron, iab-live.ts serves the phone's Browser tab from the sidebar
 * <webview> (CDP screencast frames, CDP input, the renderer's tab strip).
 * The native app runs this server headless and draws its own web views, so
 * while its host (iab-native-host.ts, /ws/iab-host) is connected the phone
 * socket is relayed to it instead: the host speaks iab-live.ts's wire
 * protocol message for message, and this module only multiplexes sockets
 * over the one host connection. With no host connected at the moment the
 * phone connects, server.ts keeps calling attachIabLiveSocket as before.
 *
 * Wire on the host socket (JSON text frames, beside iab-native-host's):
 *   server -> host : {type:'live_open', sid, threadId, workspaceId}
 *                    {type:'live', sid, msg}       // a phone -> mac message
 *                    {type:'live_close', sid}
 *   host -> server : {type:'live', sid, msg}       // a mac -> phone message
 *
 * The server keeps iab-live.ts's back-pressure rule (a frame is skipped
 * while the phone socket has more than MAX_BUFFERED_BYTES unsent). The
 * WebRTC upgrade goes to the host as well (it encodes the video itself):
 * `rtc_start` is forwarded with the ICE servers this server fetched for it
 * ({type:'rtc_start', relayOnly, iceServers}, empty when none came), and
 * the host applies iab-live.ts's STUN fallback and relay-only check.
 * When the host goes away every relayed phone gets `status{bound:false}`
 * and an empty strip; a host that comes back gets `live_open` for each
 * phone still connected.
 */
import { WebSocket } from 'ws';
import { databaseService } from './database-sqlite';

// Same limit as iab-live.ts: past this much unsent data the viewer is behind.
const MAX_BUFFERED_BYTES = 1_500_000;

function workspaceForThread(threadId: string): string | undefined {
    try {
        const thread = databaseService.getThreadById(threadId);
        if (!thread) return undefined;
        return (thread.enableArtifacts && thread.artifactWorkspaceId ? thread.artifactWorkspaceId : thread.workspaceId) ?? undefined;
    } catch {
        return undefined;
    }
}

interface LivePhone {
    ws: WebSocket;
    threadId: string;
}

interface RtcIceServer {
    urls: string | string[];
    username?: string;
    credential?: string;
}

export interface IabLivePhoneOptions {
    /** TURN credentials for the WebRTC upgrade (server.ts fetchTurnIceServers). */
    iceServers?: () => Promise<RtcIceServer[]>;
}

class IabLiveHost {
    private host: WebSocket | null = null;
    private seq = 0;
    private phones = new Map<string, LivePhone>();

    isConnected(): boolean {
        return !!this.host && this.host.readyState === WebSocket.OPEN;
    }

    private toHost(msg: Record<string, unknown>): void {
        const h = this.host;
        if (!h || h.readyState !== WebSocket.OPEN) return;
        try {
            h.send(JSON.stringify(msg));
        } catch {
            // closing
        }
    }

    private toPhone(phone: LivePhone, msg: unknown): void {
        if (phone.ws.readyState !== WebSocket.OPEN) return;
        try {
            phone.ws.send(typeof msg === 'string' ? msg : JSON.stringify(msg));
        } catch {
            // closing
        }
    }

    private open(sid: string, phone: LivePhone): void {
        this.toHost({ type: 'live_open', sid, threadId: phone.threadId, workspaceId: workspaceForThread(phone.threadId) ?? '' });
    }

    /** The native app's host socket (called next to iabNativeHost.attach). */
    attachHost(ws: WebSocket): void {
        this.host = ws;
        ws.on('message', data => {
            // eslint-disable-next-line @typescript-eslint/no-explicit-any -- wire JSON from the native host
            let msg: any;
            try {
                msg = JSON.parse(data.toString());
            } catch {
                return;
            }
            if (!msg || msg.type !== 'live' || typeof msg.sid !== 'string' || !msg.msg || typeof msg.msg !== 'object') return;
            const phone = this.phones.get(msg.sid);
            if (!phone) return;
            if (msg.msg.type === 'frame' && phone.ws.bufferedAmount > MAX_BUFFERED_BYTES) return;
            this.toPhone(phone, msg.msg);
        });
        ws.on('close', () => {
            if (this.host !== ws) return;
            this.host = null;
            for (const phone of this.phones.values()) {
                this.toPhone(phone, { type: 'status', bound: false });
                this.toPhone(phone, { type: 'tabs', tabs: [], activeId: '' });
            }
        });
        // iabNativeHost.attach has sent the welcome; re-open every phone
        // still watching (a host restart, or a newer host replacing one).
        for (const [sid, phone] of this.phones) this.open(sid, phone);
    }

    /** Relay one phone socket to the host. */
    attachPhone(ws: WebSocket, threadId: string, options: IabLivePhoneOptions = {}): void {
        const sid = `l${++this.seq}`;
        const phone: LivePhone = { ws, threadId };
        this.phones.set(sid, phone);
        this.open(sid, phone);
        ws.on('message', raw => {
            // eslint-disable-next-line @typescript-eslint/no-explicit-any -- wire JSON from the native host
            let msg: any;
            try {
                msg = JSON.parse(String(raw));
            } catch {
                return;
            }
            if (!msg || typeof msg !== 'object') return;
            const type = String(msg.type);
            if (type === 'rtc_start') {
                const relayOnly = msg.relayOnly === true;
                const fetched = options.iceServers ? options.iceServers() : Promise.resolve([]);
                fetched
                    .catch(e => {
                        console.warn('[iab-live-host] ICE servers unavailable, STUN only:', e instanceof Error ? e.message : e);
                        return [];
                    })
                    .then(iceServers => {
                        if (!this.phones.has(sid)) return;
                        this.toHost({ type: 'live', sid, msg: { type: 'rtc_start', relayOnly, iceServers } });
                    });
                return;
            }
            this.toHost({ type: 'live', sid, msg });
        });
        ws.on('close', () => {
            this.phones.delete(sid);
            this.toHost({ type: 'live_close', sid });
        });
    }
}

export const iabLiveHost = new IabLiveHost();
