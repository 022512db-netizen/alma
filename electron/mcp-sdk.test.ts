import { describe, expect, it } from 'vitest';
import { InMemoryTransport } from '@modelcontextprotocol/sdk/inMemory.js';
import { loadMcpSdk } from './mcp-sdk';

// A server on another MCP revision answers initialize with its own version.
async function connectTo(serverVersion: string) {
    const { Client } = await loadMcpSdk();
    const [clientSide, serverSide] = InMemoryTransport.createLinkedPair();
    serverSide.onmessage = (msg: any) => {
        if (msg.method === 'initialize') {
            void serverSide.send({
                jsonrpc: '2.0',
                id: msg.id,
                result: {
                    protocolVersion: serverVersion,
                    capabilities: { tools: {} },
                    serverInfo: { name: 'rackpad', version: '1' },
                },
            });
        }
    };
    await serverSide.start();
    const client = new Client({ name: 'alma', version: '1.0.0' });
    await client.connect(clientSide);
    return client;
}

describe('MCP protocol versions', () => {
    it('connects to a server on a revision the SDK does not list', async () => {
        const client = await connectTo('2026-06-30');
        expect(client.getServerVersion()?.name).toBe('rackpad');
        await client.close();
    });

    it('still connects to a listed revision', async () => {
        const client = await connectTo('2025-06-18');
        expect(client.getServerCapabilities()?.tools).toBeDefined();
        await client.close();
    });

    it('still refuses a version that is not a dated revision', async () => {
        await expect(connectTo('v2')).rejects.toThrow("Server's protocol version is not supported: v2");
    });
});
