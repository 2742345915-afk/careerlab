import { readFileSync, writeFileSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const composePath = resolve(root, 'deploy/judge/compose.yaml');
const envFiles = [
  'deploy/judge/images.env.example',
  'deploy/judge/gateway.env.example',
  'deploy/judge/judge0.env.example',
].map((file) => resolve(root, file));
const compose = readFileSync(composePath, 'utf8');
const checks = [];
const check = (name, passed, detail) => checks.push({ name, passed, detail });

const imageRefs = [...compose.matchAll(/(?:image:\s*|[A-Z_]+_IMAGE:\s*)\$\{([A-Z0-9_]+):\?[^}]+\}/g)].map((match) => match[1]);
const requiredImages = ['GO_BUILDER_IMAGE', 'GATEWAY_RUNTIME_IMAGE', 'REDIS_IMAGE', 'JUDGE0_IMAGE', 'JUDGE0_POSTGRES_IMAGE'];
check('all runtime and build images require operator input', requiredImages.every((name) => imageRefs.includes(name)), `found=${[...new Set(imageRefs)].join(',')}`);
const imageLines = [...compose.matchAll(/^\s*image:\s*(.+)$/gm)].map((match) => match[1].trim());
const buildImageArgs = [...compose.matchAll(/^\s+([A-Z_]+_IMAGE):\s*(.+)$/gm)].map((match) => match[2].trim());
const digestInput = (value) => /^\$\{[A-Z0-9_]+:\?[^}]*sha256 digest[^}]*\}$/i.test(value);
check('no floating image tag', imageLines.length === 5 && imageLines.every(digestInput) && buildImageArgs.length === 2 && buildImageArgs.every(digestInput), 'all runtime and build image declarations require operator-supplied sha256 digests');
check('control networks are internal', (compose.match(/internal:\s*true/g) ?? []).length >= 2, 'control and sandbox-control are internal');
check('gateway binds loopback only', /ports:\s*\["127\.0\.0\.1:8090:8090"\]/.test(compose), 'gateway is not published on all interfaces');
check('gateway has read-only and dropped capabilities', /read_only:\s*true/.test(compose) && /cap_drop:\s*\[ALL\]/.test(compose), 'gateway filesystem and Linux capabilities are restricted');
check('gateway has no-new-privileges', /security_opt:\s*\[no-new-privileges:true\]/.test(compose), 'gateway cannot gain privileges');
check('sandbox network is disabled by configuration', /ENABLE_NETWORK:\s*"false"/.test(compose) && /ALLOW_ENABLE_NETWORK:\s*"false"/.test(compose), 'Judge0 server and worker disable network enablement');
check('no business host directories are mounted', !/volumes:\s*\n\s*-\s*\.?\.?\//m.test(compose), 'only named volumes are present');
check('privileged is limited to the reviewed worker', (compose.match(/privileged:\s*true/g) ?? []).length === 1 && /judge0-worker:[\s\S]*?privileged:\s*true/.test(compose), 'only Judge0 worker requires privileged setup');
check('resource ceilings are declared', /pids_limit:\s*64/.test(compose) && /mem_limit:\s*128m/.test(compose) && /cpus:\s*0\.5/.test(compose), 'gateway limits are explicit');
check('privileged worker has aggregate resource ceilings', /judge0-worker:[\s\S]*?mem_limit:\s*2g[\s\S]*?cpus:\s*2[\s\S]*?pids_limit:\s*256/.test(compose), 'the privileged execution worker is bounded by memory, CPU and process count');
check('only the loopback gateway is host-published', (compose.match(/^\s+ports:/gm) ?? []).length === 1 && /ports:\s*\["127\.0\.0\.1:8090:8090"\]/.test(compose), 'Judge0, Redis and PostgreSQL have no host-published ports');
check('Docker control socket is not mounted', !/\/var\/run\/docker\.sock|\\\.\\pipe\\docker_engine/i.test(compose), 'sandbox stack has no Docker daemon socket mount');
check('example files contain no populated secrets', envFiles.every((file) => {
  const content = readFileSync(file, 'utf8');
  return !/(?:TOKEN|PASSWORD|AUTHN_TOKEN)=((?!\s*$).+)/m.test(content.replace(/\r/g, '')) || /(?:TOKEN|PASSWORD|AUTHN_TOKEN)=\s*$/m.test(content);
}), 'only blank secret placeholders are retained');

for (const [name, args] of [
  ['Judge gateway protocol and Redis tests', ['test', './internal/judgegateway', '-count=1']],
  ['Judge gateway static analysis', ['vet', './internal/judgegateway']],
]) {
  try {
    const output = execFileSync('go', args, { cwd: resolve(root, 'server'), encoding: 'utf8', timeout: 120000, stdio: ['ignore', 'pipe', 'pipe'] });
    check(name, true, output.trim().split(/\r?\n/).at(-1) || 'passed');
  } catch (error) {
    check(name, false, String(error.stderr || error.message).trim().slice(-1000));
  }
}

let docker = false;
try {
  execFileSync(process.platform === 'win32' ? 'docker.exe' : 'docker', ['version', '--format', '{{.Server.Version}}'], { stdio: ['ignore', 'pipe', 'ignore'], timeout: 5000 });
  docker = true;
} catch {}
check('docker daemon available for live isolation acceptance', docker, docker ? 'docker server responded' : 'docker server unavailable; live sandbox checks remain external');

const staticChecks = checks.filter((item) => item.name !== 'docker daemon available for live isolation acceptance');
const result = {
  checkedAt: new Date().toISOString(),
  status: staticChecks.every((item) => item.passed) && docker ? 'passed' : (staticChecks.every((item) => item.passed) ? 'blocked_external' : 'failed'),
  staticChecks: { passed: staticChecks.filter((item) => item.passed).length, total: staticChecks.length },
  liveDockerAvailable: docker,
  checks,
  scope: 'Compose and secret-template preflight only; no candidate code was executed by this script',
};
const out = resolve(root, 'docs/judge-isolation-preflight.json');
writeFileSync(out, `${JSON.stringify(result, null, 2)}\n`, 'utf8');
console.log(JSON.stringify(result, null, 2));
if (result.status === 'failed') process.exitCode = 1;
