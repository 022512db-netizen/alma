// The undici dispatchers for a configured proxy, kept apart from network.ts
// (which reads Settings from the database) so a worker thread can build the
// same hop: worker_threads have their own fetch and global dispatcher, so
// network.ts's installGlobalProxyDispatcher never reaches them.
import { Agent, ProxyAgent, buildConnector, type Dispatcher } from 'undici';
import { SocksClient } from 'socks';
import type { ProxySettings } from './network';
import { buildProxyUrl } from './nodeProxyAgent';

function createHttpProxyDispatcher(proxy: ProxySettings, ca: string[] | undefined): Dispatcher {
    return new ProxyAgent({
        uri: buildProxyUrl(proxy),
        // Corporate CA must be trusted BOTH for the CONNECT to the proxy
        // itself (https proxies) and for the tunneled origin TLS.
        ...(ca ? { proxyTls: { ca }, requestTls: { ca } } : {}),
    });
}

function createSocksProxyDispatcher(proxy: ProxySettings, ca: string[] | undefined): Dispatcher {
    const tlsConnector = buildConnector({ allowH2: false, ...(ca ? { ca } : {}) });
    return new Agent({
        connect: (opts, callback) => {
            const host = opts.hostname ?? opts.host;
            const port = typeof opts.port === 'number' ? opts.port : Number(opts.port) || (opts.protocol === 'https:' ? 443 : 80);

            SocksClient.createConnection({
                proxy: {
                    host: proxy.host,
                    port: proxy.port,
                    type: 5,
                    userId: proxy.username,
                    password: proxy.password,
                },
                command: 'connect',
                destination: { host, port },
            })
                .then(({ socket }) => {
                    socket.setKeepAlive(true, 60_000);

                    const cleanupOnError = (error: unknown) => {
                        socket.destroy();
                        callback(error as Error, null);
                    };

                    if (opts.protocol === 'https:') {
                        const servername = opts.servername ?? host;
                        const tlsOptions = {
                            ...opts,
                            servername,
                            host,
                            hostname: host,
                            httpSocket: socket,
                        } as Parameters<typeof tlsConnector>[0];
                        tlsOptions.port = String(port);

                        tlsConnector(tlsOptions, (err, tlsSocket) => {
                            if (err) {
                                cleanupOnError(err);
                                return;
                            }
                            tlsSocket.setKeepAlive(true, 60_000);
                            callback(null, tlsSocket);
                        });
                    } else {
                        callback(null, socket);
                    }
                })
                .catch(error => {
                    callback(error as Error, null);
                });
        },
    });
}

export function createProxyDispatcher(proxy: ProxySettings, ca: string[] | undefined): Dispatcher {
    return proxy.type === 'socks5' ? createSocksProxyDispatcher(proxy, ca) : createHttpProxyDispatcher(proxy, ca);
}
