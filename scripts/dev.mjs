import { spawn, spawnSync } from 'node:child_process';
import { existsSync, readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, resolve } from 'node:path';
import { randomBytes } from 'node:crypto';

const root = resolve(import.meta.dirname, '..');
if (existsSync(resolve(root, '.env'))) process.loadEnvFile(resolve(root, '.env'));
if (!process.env.SERVICE_TOKEN) process.env.SERVICE_TOKEN = randomBytes(32).toString('hex');
if (process.platform === 'win32' && process.env.START_LOCAL_DATA_SERVICES === 'true') {
  const dataStartup = spawnSync('powershell.exe', ['-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', resolve(root, 'scripts/start-data-services.ps1')], { cwd: root, stdio: 'inherit', windowsHide: true, shell: false });
  if (dataStartup.status !== 0) throw new Error('MySQL/Redis startup failed; no application services were started.');
}
const goExecutable = process.env.GO_EXECUTABLE || 'go';
if (process.platform === 'win32' && process.env.START_LOCAL_RABBITMQ === 'true') {
  const brokerStartup = spawnSync('powershell.exe', ['-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', resolve(root, 'scripts/start-rabbitmq.ps1')], { cwd: root, stdio: 'inherit', windowsHide: true, shell: false });
  if (brokerStartup.status !== 0) throw new Error('RabbitMQ startup failed; inspect .data/rabbitmq logs.');
}
const goCheck = spawnSync(goExecutable, ['version'], { encoding: 'utf8', windowsHide: true });
if (goCheck.error || goCheck.status !== 0) {
  console.error('Go is unavailable. Install Go 1.22+ or set GO_EXECUTABLE in .env to its absolute executable path.');
  process.exit(1);
}

// Resolve each application's own tools; npm and pnpm can both launch this script.
const webApps = ['web-shell', 'web-workspace', 'web-interview', 'web-console'];
const tasks = [
  ['go-api', goExecutable, ['run', './cmd/api'], resolve(root, 'server')],
  ['bff', process.execPath, ['--experimental-strip-types', '--watch', 'src/server.ts'], resolve(root, 'apps/bff')],
];
try {
  for (const name of webApps) {
    const cwd = resolve(root, 'apps', name);
    const require = createRequire(resolve(cwd, 'package.json'));
    const manifestPath = require.resolve('@rsbuild/core/package.json');
    const manifest = JSON.parse(readFileSync(manifestPath, 'utf8'));
    tasks.push([name, process.execPath, [resolve(dirname(manifestPath), manifest.bin.rsbuild), 'dev'], cwd]);
  }
  const require = createRequire(resolve(root, 'apps/bff/package.json'));
  require.resolve('fastify');
} catch (error) {
  console.error('Project dependencies are unavailable. Run pnpm install --frozen-lockfile first.');
  console.error(error.message);
  process.exit(1);
}

const children = [];
let stopping = false;
async function waitForService(url, name) {
  const deadline = Date.now() + 45000;
  while (!stopping && Date.now() < deadline) {
    try { if ((await fetch(url, { signal: AbortSignal.timeout(800) })).ok) return; } catch {}
    await new Promise(resolve => setTimeout(resolve, 150));
  }
  throw new Error(`${name} did not become ready; inspect its startup log.`);
}
function stop() {
  if (stopping) return;
  stopping = true;
  for (const child of children) {
    if (!child.pid) continue;
    if (process.platform === 'win32') {
      spawnSync('taskkill', ['/pid', String(child.pid), '/t', '/f'], { stdio: 'ignore', windowsHide: true });
    } else {
      try { process.kill(-child.pid, 'SIGTERM'); } catch (error) {
        if (error.code !== 'ESRCH') console.error(error.message);
      }
    }
  }
}
process.on('SIGINT', stop);
process.on('SIGTERM', stop);
process.on('exit', stop);

for (const [name, command, args, cwd] of tasks) {
  if (stopping) break;
  const child = spawn(command, args, {
    cwd, stdio: 'inherit', shell: false, windowsHide: true,
    detached: process.platform !== 'win32', env: process.env,
  });
  children.push(child);
  child.on('error', error => {
    console.error(`[${name}] ${error.message}`);
    process.exitCode = 1;
    stop();
  });
  child.on('spawn', () => console.log(`[${name}] started`));
  child.on('exit', (code, signal) => {
    if (stopping) return;
    console.error(`[${name}] exited unexpectedly (${code ?? signal}); stopping all services.`);
    process.exitCode = code || 1;
    stop();
  });
  try {
    if (name === 'go-api') await waitForService(`${process.env.GO_API_URL || 'http://127.0.0.1:8080'}/api/v1/health`, name);
    if (name === 'bff') await waitForService(`http://127.0.0.1:${process.env.BFF_PORT || 3000}/health`, name);
  } catch (error) {
    console.error(error.message);
    process.exitCode = 1;
    stop();
    break;
  }
}
console.log('\nUser app: http://localhost:3001\nConsole:  http://localhost:3004\nPress Ctrl+C to stop all services.\n');
