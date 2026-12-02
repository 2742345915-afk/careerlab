import { createRequire } from 'node:module';
import type { IncomingMessage, ServerResponse } from 'node:http';

// Electron 39 on this Windows host crashes on static ESM imports of node:http.
const require = createRequire(import.meta.url);
const http = require('node:http') as typeof import('node:http');
const https = require('node:https') as typeof import('node:https');

export function proxyDesktopAPI(req: IncomingMessage, res: ServerResponse, upstreamBase: string, localOrigin: string): void {
    const origin = req.headers.origin;
    const fetchSite = req.headers['sec-fetch-site'];
    if (req.headers.host !== new URL(localOrigin).host || (origin && origin !== localOrigin) ||
        (fetchSite && fetchSite !== 'same-origin' && fetchSite !== 'none')) {
        res.writeHead(403); res.end(); return;
    }
    const path = new URL(req.url || '/', localOrigin);
    if (!path.pathname.startsWith('/api/v1/') || path.pathname.startsWith('/api/v1/internal')) {
        res.writeHead(404); res.end(); return;
    }
    const target = new URL(upstreamBase);
    target.pathname = `${target.pathname.replace(/\/$/, '')}${path.pathname}`;
    target.search = path.search;
    const headers: Record<string, string> = {};
    // Browser Origin is validated above. The local proxy forwards as a native client;
    // do not forward arbitrary renderer headers or internal service credentials.
    for (const name of ['accept', 'content-type', 'content-length', 'cookie', 'traceparent', 'x-requested-with']) {
        const value = req.headers[name];
        if (typeof value === 'string') headers[name] = value;
    }
    const upstream = (target.protocol === 'https:' ? https : http).request(target, { method: req.method, headers }, reply => {
        const replyHeaders = { ...reply.headers };
        delete replyHeaders['access-control-allow-origin'];
        delete replyHeaders['access-control-allow-credentials'];
        delete replyHeaders.connection;
        res.writeHead(reply.statusCode || 502, replyHeaders);
        reply.on('error', () => res.destroy());
        reply.pipe(res); // Preserve SSE deltas, Set-Cookie arrays and binary bodies.
    });
    upstream.setTimeout(135_000, () => upstream.destroy(new Error('UPSTREAM_TIMEOUT')));
    upstream.on('error', () => {
        if (res.destroyed) return;
        if (res.headersSent) { res.destroy(); return; }
        res.writeHead(502, { 'content-type': 'application/json', 'cache-control': 'no-store' });
        res.end(JSON.stringify({ error: { code: 'DESKTOP_API_UNAVAILABLE', message: '无法连接业务服务，请确认服务已启动。' } }));
    });
    req.on('aborted', () => upstream.destroy());
    res.on('close', () => upstream.destroy());
    req.pipe(upstream);
}
