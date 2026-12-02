import { createHash } from 'node:crypto';
import { closeSync, createReadStream, existsSync, mkdirSync, mkdtempSync, openSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { basename, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { spawnSync } from 'node:child_process';

function envFile(path) {
  if (!existsSync(path)) return {};
  const out = {};
  for (const line of readFileSync(path, 'utf8').split(/\r?\n/)) {
    const match = line.match(/^\s*([A-Z][A-Z0-9_]*)\s*=\s*(.*?)\s*$/);
    if (match && !match[1].startsWith('#')) out[match[1]] = match[2].replace(/^['"]|['"]$/g, '');
  }
  return out;
}

function dsnParts(dsn) {
  const match = dsn.match(/^([^:]+):(.*)@tcp\(([^)]+)\)\/([^?]+)(?:\?.*)?$/);
  if (!match) throw new Error('MYSQL_DSN must use user:password@tcp(host:port)/database format');
  const [host, rawPort = '3306'] = match[3].split(':');
  return { user: match[1], password: match[2], host, port: rawPort, database: match[4] };
}

async function sha256(path) {
  const hash = createHash('sha256');
  for await (const chunk of createReadStream(path)) hash.update(chunk);
  return hash.digest('hex');
}

const args = process.argv.slice(2);
const outputIndex = args.indexOf('--output-dir');
if (outputIndex >= 0 && !args[outputIndex + 1]) throw new Error('--output-dir requires a path');
const projectRoot = fileURLToPath(new URL('..', import.meta.url));
const outputDir = resolve(outputIndex >= 0 ? args[outputIndex + 1] : join(projectRoot, '.data', 'backups'));
const values = { ...envFile(join(projectRoot, '.env')), ...process.env };
const dsn = values.MYSQL_DSN;
if (!dsn) throw new Error('MYSQL_DSN is required; load .env or export it before backup');
const db = dsnParts(dsn);
mkdirSync(outputDir, { recursive: true });
const stamp = new Date().toISOString().replace(/[:.]/g, '-');
const sqlPath = join(outputDir, `careerlab-mysql-${stamp}.sql`);
const manifestPath = join(outputDir, `careerlab-mysql-${stamp}.json`);
const tempDir = mkdtempSync(join(tmpdir(), 'careerlab-backup-'));
const tempCnf = join(tempDir, 'mysql.cnf');
const sqlFd = openSync(sqlPath, 'wx');
let completed = false;
try {
  writeFileSync(tempCnf, `[client]\nuser=${db.user}\npassword=${db.password}\nhost=${db.host}\nport=${db.port}\n`, { encoding: 'utf8', mode: 0o600 });
  const result = spawnSync(values.MYSQLDUMP_BIN || 'mysqldump', [
    `--defaults-extra-file=${tempCnf}`, '--single-transaction', '--triggers', '--skip-routines', '--skip-events',
    '--no-tablespaces', '--hex-blob', '--set-gtid-purged=OFF', db.database,
  ], { stdio: ['ignore', sqlFd, 'pipe'], encoding: 'utf8', maxBuffer: 16 * 1024 * 1024 });
  if (result.error) throw new Error(`mysqldump could not start: ${result.error.code || 'unknown error'}`);
  if (result.status !== 0) {
    const detail = String(result.stderr || '').trim().replace(/\s+/g, ' ').slice(0, 512);
    throw new Error(`mysqldump failed with exit code ${result.status}${detail ? `: ${detail}` : ''}`);
  }
  closeSync(sqlFd);
  const manifest = {
    format: 1,
    createdAt: new Date().toISOString(),
    database: db.database,
    host: db.host,
    port: Number(db.port),
    mysqlScope: { tables: true, views: true, triggers: true, routines: false, events: false },
    mysqlDump: { file: basename(sqlPath), bytes: statSync(sqlPath).size, sha256: await sha256(sqlPath) },
    redis: { backedUp: false, reason: 'Redis contains rebuildable cache, quota and lease state; durable business data is in MySQL.' },
    restore: 'Validate with scripts/restore-careerlab.mjs --manifest <manifest>; apply only to a newly created isolated _restore or _test database.',
  };
  writeFileSync(manifestPath, JSON.stringify(manifest, null, 2) + '\n', { encoding: 'utf8', flag: 'wx' });
  completed = true;
  console.log(JSON.stringify({ status: 'passed', manifest: manifestPath, sql: sqlPath, bytes: manifest.mysqlDump.bytes, sha256: manifest.mysqlDump.sha256 }));
} finally {
  try { closeSync(sqlFd); } catch {}
  rmSync(tempDir, { recursive: true, force: true });
  if (!completed) {
    rmSync(sqlPath, { force: true });
    rmSync(manifestPath, { force: true });
  }
}
