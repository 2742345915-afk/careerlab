import { createHash } from 'node:crypto';
import { createReadStream, existsSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { basename, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { spawn, spawnSync } from 'node:child_process';
import { pipeline } from 'node:stream/promises';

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
function runSql(bin, cnf, sql) {
  const result = spawnSync(bin, [`--defaults-extra-file=${cnf}`, '--binary-mode'], { input: sql, encoding: 'utf8', stdio: ['pipe', 'ignore', 'pipe'] });
  if (result.error) throw new Error(`mysql could not start: ${result.error.code || 'unknown error'}`);
  if (result.status !== 0) {
    const detail = String(result.stderr || '').trim().replace(/\s+/g, ' ').slice(0, 512);
    throw new Error(`mysql target database creation failed with exit code ${result.status}${detail ? `: ${detail}` : ''}`);
  }
}
function parseArgs(args) {
  const manifestIndex = args.indexOf('--manifest');
  if (manifestIndex < 0 || !args[manifestIndex + 1]) throw new Error('Usage: restore-careerlab.mjs --manifest <file> [--target-database <name>] [--apply]');
  const targetIndex = args.indexOf('--target-database');
  if (targetIndex >= 0 && !args[targetIndex + 1]) throw new Error('--target-database requires a database name');
  return { manifestPath: resolve(args[manifestIndex + 1]), targetDatabase: targetIndex >= 0 ? args[targetIndex + 1] : undefined, apply: args.includes('--apply') };
}
function assertIsolatedTarget(database) {
  if (!/^[A-Za-z0-9_]+$/.test(database) || !/(?:_restore|_test)$/i.test(database)) {
    throw new Error('Restore target must be a new isolated database whose name ends with _restore or _test');
  }
}

async function main() {
  const { manifestPath, targetDatabase, apply } = parseArgs(process.argv.slice(2));
  const manifest = JSON.parse(readFileSync(manifestPath, 'utf8'));
  if (!manifest.mysqlDump?.file || !manifest.mysqlDump?.sha256) throw new Error('Manifest is missing mysqlDump file or sha256');
  if (basename(manifest.mysqlDump.file) !== manifest.mysqlDump.file) throw new Error('Manifest dump filename must not contain a path');
  const sqlPath = resolve(join(manifestPath, '..', manifest.mysqlDump.file));
  if (!existsSync(sqlPath)) throw new Error('Backup SQL file is missing');
  if (!Number.isSafeInteger(manifest.mysqlDump.bytes) || manifest.mysqlDump.bytes < 0) throw new Error('Manifest mysqlDump bytes is invalid');
  const actualBytes = statSync(sqlPath).size;
  if (actualBytes !== manifest.mysqlDump.bytes) throw new Error('Backup byte count does not match its manifest');
  if (await sha256(sqlPath) !== manifest.mysqlDump.sha256) throw new Error('Backup SHA256 does not match its manifest');
  const projectRoot = fileURLToPath(new URL('..', import.meta.url));
  const values = { ...envFile(join(projectRoot, '.env')), ...process.env };
  if (apply && !values.MYSQL_RESTORE_DSN) throw new Error('MYSQL_RESTORE_DSN is required for --apply; use a dedicated account allowed to create a new isolated database');
  const dsn = values.MYSQL_RESTORE_DSN || values.MYSQL_DSN;
  if (!dsn) throw new Error('MYSQL_DSN is required; target restore database must be explicit');
  const db = dsnParts(dsn);
  const database = targetDatabase || db.database;
  assertIsolatedTarget(database);
  if (database.toLowerCase() === String(manifest.database || '').toLowerCase()) throw new Error('Restore target must differ from the source database');
  const tempDir = mkdtempSync(join(tmpdir(), 'careerlab-restore-'));
  const cnf = join(tempDir, 'mysql.cnf');
  writeFileSync(cnf, `[client]\nuser=${db.user}\npassword=${db.password}\nhost=${db.host}\nport=${db.port}\n`, { encoding: 'utf8', mode: 0o600 });
  try {
    const target = `${db.host}:${db.port}/${database}`;
    if (!apply) return { status: 'dry_run', manifest: manifestPath, sql: sqlPath, target, sha256: manifest.mysqlDump.sha256, applyRequired: true, targetValidated: true };
    const mysql = values.MYSQL_BIN || 'mysql';
    runSql(mysql, cnf, `CREATE DATABASE \`${database}\` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;\n`);
    const child = spawn(mysql, [`--defaults-extra-file=${cnf}`, '--binary-mode', database], { stdio: ['pipe', 'ignore', 'ignore'] });
    const closed = new Promise((resolveClosed, rejectClosed) => {
      child.once('error', rejectClosed);
      child.once('close', (code, signal) => resolveClosed({ code, signal }));
    });
    try {
      await pipeline(createReadStream(sqlPath), child.stdin);
    } catch (error) {
      child.kill();
      await closed.catch(() => {});
      throw new Error(`could not stream backup into mysql: ${error instanceof Error ? error.code || error.name : 'unknown error'}`);
    }
    const status = await closed;
    if (status.code !== 0) throw new Error(`mysql restore failed with exit code ${status.code ?? 'unknown'}${status.signal ? ` (${status.signal})` : ''}; isolated target may be partial`);
    return { status: 'passed', manifest: manifestPath, target, sha256: manifest.mysqlDump.sha256 };
  } finally { rmSync(tempDir, { recursive: true, force: true }); }
}

try {
  console.log(JSON.stringify(await main()));
} catch (error) {
  console.error(error instanceof Error ? error.message : String(error));
  process.exitCode = 1;
}
