import { app, BrowserWindow, dialog, ipcMain, shell, Notification } from 'electron';
import { existsSync, promises as fs, appendFileSync } from 'node:fs';
import { basename, join, relative, resolve } from 'node:path';
import { createRequire } from 'node:module';
import { readRuntimeConfig, verifyRendererManifest, type DesktopRuntimeConfig } from './runtime.js';
import { proxyDesktopAPI } from './api-proxy.js';

const { createServer } = createRequire(import.meta.url)('node:http') as typeof import('node:http');

const MAX_FILE_BYTES = 10 * 1024 * 1024;
let runtime: DesktopRuntimeConfig;
let windowRef: BrowserWindow | undefined;
let staticServer: ReturnType<typeof createServer> | undefined;
const debugLog = (message: string) => { try { appendFileSync(join(process.env.TEMP || '.', 'careerlab-desktop-startup.log'), `${new Date().toISOString()} ${message}\n`); } catch {} };

process.on('uncaughtException', error => { debugLog(`uncaught ${error.stack || error}`); console.error('desktop_uncaught_exception', error); });
process.on('unhandledRejection', reason => { debugLog(`rejection ${reason}`); console.error('desktop_unhandled_rejection', reason); });

function assertText(value: unknown, max: number): asserts value is string {
    if (typeof value !== 'string' || value.length === 0 || value.length > max) throw new Error('INVALID_DESKTOP_INPUT');
}

async function serveRenderer(root: string): Promise<number> {
    staticServer = createServer(async (request, response) => {
        const address = staticServer!.address();
        const origin = `http://127.0.0.1:${address && typeof address !== 'string' ? address.port : 0}`;
        const requestPath = new URL(request.url || '/', 'http://127.0.0.1').pathname;
        if (requestPath.startsWith('/api/')) {
            proxyDesktopAPI(request, response, runtime.apiBaseURL, origin);
            return;
        }
        const requested = requestPath === '/' ? 'index.html' : requestPath.slice(1);
        let target = resolve(root, decodeURIComponent(requested));
        const insideRoot = relative(root, target);
        if (insideRoot.startsWith('..') || insideRoot.includes('..\\') || insideRoot.includes('../')) { response.writeHead(403); response.end(); return; }
        if (!existsSync(target)) {
            if (!requestPath.includes('.')) target = join(root, 'index.html');
            else { response.writeHead(404); response.end(); return; }
        }
        let file = await fs.readFile(target);
        if (target.endsWith('index.html')) {
            const runtimeScript = `<script>window.__CAREERLAB_RUNTIME__=${JSON.stringify({ apiBaseURL: '', platform: 'desktop', version: runtime.version }).replace(/</g, '\\u003c')};</script>`;
            file = Buffer.from(file.toString('utf8').replace('</head>', `${runtimeScript}</head>`));
        }
        const mime = target.endsWith('.html') ? 'text/html; charset=utf-8' : target.endsWith('.js') ? 'text/javascript; charset=utf-8' : target.endsWith('.css') ? 'text/css; charset=utf-8' : target.endsWith('.json') ? 'application/json' : 'application/octet-stream';
        response.writeHead(200, { 'cache-control': 'no-store', 'content-type': mime });
        response.end(file);
    });
    await new Promise<void>((resolve, reject) => { staticServer!.once('error', reject).listen(0, '127.0.0.1', resolve); });
    const address = staticServer.address();
    if (!address || typeof address === 'string') throw new Error('DESKTOP_RENDERER_SERVER_FAILED');
    return address.port;
}

function createWindow(url: string) {
    windowRef = new BrowserWindow({ width: 1440, height: 960, minWidth: 960, minHeight: 640, show: false, webPreferences: { preload: join(app.getAppPath(), 'dist/preload.cjs'), contextIsolation: true, sandbox: true, nodeIntegration: false, spellcheck: true } });
    windowRef.webContents.setWindowOpenHandler(({ url: target }) => { void openExternal(target); return { action: 'deny' }; });
    windowRef.webContents.on('render-process-gone', (_event, details) => console.error('desktop_renderer_gone', details));
    windowRef.webContents.on('will-navigate', (event, target) => { if (!target.startsWith(url)) event.preventDefault(); });
    windowRef.once('ready-to-show', () => windowRef?.show());
    windowRef.on('closed', () => { windowRef = undefined; });
    void windowRef.loadURL(url);
}

async function openExternal(url: string) {
    const parsed = new URL(url);
    if (!['https:', 'http:'].includes(parsed.protocol) || parsed.username || parsed.password) throw new Error('EXTERNAL_URL_NOT_ALLOWED');
    await shell.openExternal(parsed.toString());
}

ipcMain.handle('desktop:get-runtime', () => ({ platform: 'desktop', apiBaseURL: runtime.apiBaseURL, version: runtime.version }));
ipcMain.handle('desktop:pick-file', async (_event, options?: { extensions?: string[] }) => {
    const result = await dialog.showOpenDialog({ properties: ['openFile'], filters: [{ name: 'CareerLab supported files', extensions: options?.extensions?.slice(0, 8) || ['txt', 'md', 'pdf'] }] });
    if (result.canceled || !result.filePaths[0]) return null;
    const path = result.filePaths[0];
    const stat = await fs.stat(path);
    if (stat.size > MAX_FILE_BYTES) throw new Error('FILE_TOO_LARGE');
    return { name: basename(path), mime: 'application/octet-stream', bytes: await fs.readFile(path) };
});
ipcMain.handle('desktop:save-file', async (_event, file: { name: string; bytes: Uint8Array }) => {
    assertText(file?.name, 180);
    if (!(file?.bytes instanceof Uint8Array) || file.bytes.byteLength > MAX_FILE_BYTES) throw new Error('INVALID_DESKTOP_FILE');
    const result = await dialog.showSaveDialog({ defaultPath: basename(file.name) });
    if (result.canceled || !result.filePath) return { saved: false };
    await fs.writeFile(result.filePath, file.bytes);
    return { saved: true, path: result.filePath };
});
ipcMain.handle('desktop:notify', (_event, input: { title: string; body: string }) => { assertText(input?.title, 120); assertText(input?.body, 1000); new Notification({ title: input.title, body: input.body }).show(); });
ipcMain.handle('desktop:open-external', (_event, url: string) => openExternal(url));

app.on('window-all-closed', () => { if (process.platform !== 'darwin') app.quit(); });
app.on('before-quit', () => { staticServer?.close(); });
app.whenReady().then(async () => {
    debugLog('ready');
    if (!app.requestSingleInstanceLock()) { app.quit(); return; }
    debugLog('lock');
    runtime = readRuntimeConfig(process.env, app.getAppPath());
    debugLog(`runtime ${JSON.stringify(runtime)}`);
    await verifyRendererManifest(runtime.rendererRoot, runtime.version);
    debugLog('manifest');
    const port = await serveRenderer(runtime.rendererRoot);
    debugLog(`server ${port}`);
    createWindow(`http://127.0.0.1:${port}/`);
    debugLog('window');
}).catch(error => { console.error('desktop_start_failed', error); app.quit(); });
