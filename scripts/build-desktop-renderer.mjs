import { cp, mkdir, rm, readdir, readFile, writeFile } from 'node:fs/promises';
import { createHash } from 'node:crypto';
import { spawnSync } from 'node:child_process';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const source = resolve(root, 'apps/web-shell/dist');
const target = resolve(root, 'apps/desktop/renderer');
const env = { ...process.env, CAREERLAB_DESKTOP_BUILD: '1' };
const pnpm = process.platform === 'win32' ? 'pnpm.cmd' : 'pnpm';
function run(args) {
  const result = spawnSync(pnpm, args, { cwd: root, env, stdio: 'inherit', shell: process.platform === 'win32' });
  if (result.error) throw result.error;
  return result.status ?? 1;
}
for (const filter of ['@careerlab/web-workspace', '@careerlab/web-interview']) {
  if (run(['--filter', filter, 'build']) !== 0) throw new Error(`${filter} desktop build failed`);
}
if (run(['--filter', '@careerlab/web-shell', 'build']) !== 0) throw new Error('web-shell desktop build failed');
await rm(target, { recursive: true, force: true });
await mkdir(target, { recursive: true });
await cp(source, target, { recursive: true });
for (const [name, dist] of [['workspace', 'apps/web-workspace/dist'], ['interview', 'apps/web-interview/dist']]) {
  await cp(resolve(root, dist), resolve(target, 'remotes', name), { recursive: true });
}
const files = [];
async function collect(dir, prefix = '') {
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const relative = prefix ? `${prefix}/${entry.name}` : entry.name;
    if (entry.isDirectory()) await collect(resolve(dir, entry.name), relative);
    else if (relative !== 'remote-manifest.json') {
      const bytes = await readFile(resolve(dir, entry.name));
      files.push({ path: relative, sha256: createHash('sha256').update(bytes).digest('hex'), bytes: bytes.byteLength });
    }
  }
}
await collect(target);
await writeFile(resolve(target, 'remote-manifest.json'), JSON.stringify({ schemaVersion: 1, appVersion: '0.2.0', generatedAt: new Date().toISOString(), files }, null, 2) + '\n');
console.log(`desktop renderer copied: ${target}`);
console.log(`desktop renderer manifest entries: ${files.length}`);
