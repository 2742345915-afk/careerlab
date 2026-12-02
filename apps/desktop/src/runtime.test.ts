import assert from 'node:assert/strict';
import test from 'node:test';
import { createHash } from 'node:crypto';
import { promises as fs } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { readRuntimeConfig, verifyRendererManifest } from './runtime.ts';

test('desktop runtime defaults to loopback API and renderer root', () => {
    const value = readRuntimeConfig({}, 'C:/CareerLab');
    assert.equal(value.apiBaseURL, 'http://127.0.0.1:3000');
    assert.equal(value.rendererRoot, 'C:\\CareerLab\\renderer');
});

test('desktop runtime rejects credentials and unsupported API URLs', () => {
    assert.throws(() => readRuntimeConfig({ CAREERLAB_API_BASE_URL: 'file:///tmp/api' }, 'C:/CareerLab'), /INVALID_DESKTOP_API_BASE_URL/);
    assert.throws(() => readRuntimeConfig({ CAREERLAB_API_BASE_URL: 'https://user:password@example.test' }, 'C:/CareerLab'), /INVALID_DESKTOP_API_BASE_URL/);
});

test('desktop renderer manifest verifies bytes and rejects tampering', async () => {
    const root = await fs.mkdtemp(join(tmpdir(), 'careerlab-renderer-'));
    try {
        const file = Buffer.from('verified renderer');
        await fs.writeFile(join(root, 'remoteEntry.js'), file);
        await fs.writeFile(join(root, 'remote-manifest.json'), JSON.stringify({
            schemaVersion: 1,
            appVersion: '0.2.0',
            files: [{ path: 'remoteEntry.js', sha256: createHash('sha256').update(file).digest('hex'), bytes: file.byteLength }],
        }));
        await verifyRendererManifest(root, '0.2.0');
        await fs.writeFile(join(root, 'remoteEntry.js'), 'tampered');
        await assert.rejects(() => verifyRendererManifest(root, '0.2.0'), /DESKTOP_RENDERER_INTEGRITY_FAILED/);
    } finally {
        await fs.rm(root, { recursive: true, force: true });
    }
});
