// A stand-in alma-server for the takeover e2e: answers /api/health on
// ALMA_PORT (127.0.0.1 only) and says which runtime runs it, so the e2e can
// see the relaunched app start its backend under alma-server(.exe).
import http from 'node:http';
import fs from 'node:fs';
const port = Number(process.env.ALMA_PORT) || 23001;
const info = { status: 'ok', fake: 'z1-e2e', pid: process.pid, execPath: process.execPath, dataDir: process.env.ALMA_DATA_DIR || '' };
if (process.env.Z1_SERVER_LOG) fs.appendFileSync(process.env.Z1_SERVER_LOG, JSON.stringify({ ...info, port, at: new Date().toISOString() }) + '\n');
http.createServer((req, res) => {
    res.writeHead(req.url.startsWith('/api/health') ? 200 : 404, { 'content-type': 'application/json' });
    res.end(JSON.stringify(info));
}).listen(port, '127.0.0.1');
