import { createHash } from 'node:crypto';
import { isAbsolute, resolve, join } from 'node:path';
import { promises as fs } from 'node:fs';

export interface DesktopRuntimeConfig {
    apiBaseURL: string;
    rendererRoot: string;
    version: string;
}

export interface RendererManifest {
    schemaVersion: 1;
    appVersion: string;
    files: Array<{ path: string; sha256: string; bytes: number }>;
}

const allowedAPIProtocols = new Set(['http:', 'https:']);

export function readRuntimeConfig(env: NodeJS.ProcessEnv = process.env, appPath = process.cwd()): DesktopRuntimeConfig {
    const apiBaseURL = (env.CAREERLAB_API_BASE_URL || 'http://127.0.0.1:3000').replace(/\/$/, '');
    const parsed = new URL(apiBaseURL);
    if (!allowedAPIProtocols.has(parsed.protocol) || parsed.username || parsed.password || parsed.hash) throw new Error('INVALID_DESKTOP_API_BASE_URL');
    const rendererRoot = env.CAREERLAB_RENDERER_ROOT ? resolve(env.CAREERLAB_RENDERER_ROOT) : resolve(appPath, 'renderer');
    if (!isAbsolute(rendererRoot)) throw new Error('INVALID_DESKTOP_RENDERER_ROOT');
    return { apiBaseURL, rendererRoot, version: env.CAREERLAB_DESKTOP_VERSION || '0.2.0' };
}

export async function verifyRendererManifest(rendererRoot: string, expectedVersion: string): Promise<void> {
    const raw = await fs.readFile(join(rendererRoot, 'remote-manifest.json'), 'utf8');
    const manifest = JSON.parse(raw) as RendererManifest;
    if (manifest.schemaVersion !== 1 || manifest.appVersion !== expectedVersion || !Array.isArray(manifest.files)) {
        throw new Error('DESKTOP_RENDERER_MANIFEST_VERSION_MISMATCH');
    }
    for (const entry of manifest.files) {
        if (!entry.path || entry.path.includes('..') || entry.path.includes('\\') || !/^[a-f0-9]{64}$/.test(entry.sha256)) {
            throw new Error('DESKTOP_RENDERER_MANIFEST_INVALID');
        }
        const bytes = await fs.readFile(join(rendererRoot, entry.path));
        if (bytes.byteLength !== entry.bytes || createHash('sha256').update(bytes).digest('hex') !== entry.sha256) {
            throw new Error(`DESKTOP_RENDERER_INTEGRITY_FAILED:${entry.path}`);
        }
    }
}
