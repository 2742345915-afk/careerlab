import assert from 'node:assert/strict';
import test from 'node:test';
import { createRequire } from 'node:module';
import { proxyDesktopAPI } from './api-proxy.ts';
const { createServer } = createRequire(import.meta.url)('node:http') as typeof import('node:http');

test('desktop proxy preserves cookies and body, blocks foreign origins, streams deltas and reports outages', async () => {
    const received: Array<{ cookie?: string; origin?: string; body: string }> = [];
    const upstream = createServer(async (req, res) => {
        if (req.url?.endsWith('/stream')) {
            res.writeHead(200, { 'content-type': 'text/event-stream' });
            res.write('data: first\n\n');
            setTimeout(() => res.end('data: done\n\n'), 150);
            return;
        }
        let body = ''; for await (const chunk of req) body += chunk;
        received.push({ cookie: req.headers.cookie, origin: req.headers.origin, body });
        res.writeHead(200, { 'set-cookie': ['session=fixture; HttpOnly; Path=/; SameSite=Lax', 'second=fixture; Path=/'], 'content-type': 'application/json' });
        res.end('{"connected":true}');
    });
    await new Promise<void>(done => upstream.listen(0, '127.0.0.1', done));
    const address = upstream.address(); assert.ok(address && typeof address !== 'string');
    const proxy = createServer((req, res) => proxyDesktopAPI(req, res, `http://127.0.0.1:${address.port}`, base));
    let base = '';
    await new Promise<void>(done => proxy.listen(0, '127.0.0.1', done));
    const proxyAddress = proxy.address(); assert.ok(proxyAddress && typeof proxyAddress !== 'string');
    base = `http://127.0.0.1:${proxyAddress.port}`;
    try {
        const reply = await fetch(`${base}/api/v1/auth/login`, { method: 'POST', headers: { origin: base, cookie: 'session=fixture', 'content-type': 'application/json' }, body: '{"fixture":true}' });
        assert.equal(reply.status, 200);
        assert.equal(reply.headers.getSetCookie().length, 2);
        assert.deepEqual(await reply.json(), { connected: true });
        assert.deepEqual(received, [{ cookie: 'session=fixture', origin: undefined, body: '{"fixture":true}' }]);
        const denied = await fetch(`${base}/api/v1/auth/login`, { method: 'POST', headers: { origin: 'http://localhost:9999' } });
        assert.equal(denied.status, 403); assert.equal(received.length, 1);
        assert.equal((await fetch(`${base}/api/v1/internal/me`)).status, 404);
        const stream = await fetch(`${base}/api/v1/stream`);
        const reader = stream.body!.getReader();
        assert.equal(new TextDecoder().decode((await reader.read()).value), 'data: first\n\n');
        assert.equal(new TextDecoder().decode((await reader.read()).value), 'data: done\n\n');
        await reader.read();
        await new Promise<void>(done => upstream.close(() => done()));
        const outage = await fetch(`${base}/api/v1/me`);
        assert.equal(outage.status, 502);
        assert.equal((await outage.json() as any).error.code, 'DESKTOP_API_UNAVAILABLE');
    } finally {
        upstream.closeAllConnections(); upstream.close();
        proxy.closeAllConnections(); await new Promise<void>(done => proxy.close(() => done()));
    }
});
