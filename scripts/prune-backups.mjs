import { createHash } from 'node:crypto';
import { createReadStream, existsSync, lstatSync, readdirSync, readFileSync, rmSync } from 'node:fs';
import { basename, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

async function sha256(path) {
  const hash = createHash('sha256');
  for await (const chunk of createReadStream(path)) hash.update(chunk);
  return hash.digest('hex');
}

function parseArgs(args) {
  let backupDir;
  let retentionDays = 30;
  let apply = false;
  for (let index = 0; index < args.length; index++) {
    const arg = args[index];
    if (arg === '--backup-dir') {
      if (!args[index + 1]) throw new Error('--backup-dir requires a path');
      backupDir = resolve(args[++index]);
    } else if (arg === '--retention-days') {
      const value = Number(args[++index]);
      if (!Number.isSafeInteger(value) || value < 1 || value > 3650) throw new Error('--retention-days must be an integer from 1 to 3650');
      retentionDays = value;
    } else if (arg === '--apply') apply = true;
    else throw new Error(`Unknown argument: ${arg}`);
  }
  const projectRoot = fileURLToPath(new URL('..', import.meta.url));
  return { backupDir: backupDir || join(projectRoot, '.data', 'backups'), retentionDays, apply };
}

function readManifest(path, dir) {
  const manifestStat = lstatSync(path);
  if (!manifestStat.isFile()) throw new Error('manifest is not a regular file');
  const manifest = JSON.parse(readFileSync(path, 'utf8'));
  const file = manifest.mysqlDump?.file;
  if (manifest.format !== 1 || typeof file !== 'string' || basename(file) !== file || !/^careerlab-mysql-.+\.sql$/.test(file)) {
    throw new Error('manifest format or dump filename is invalid');
  }
  if (!Number.isSafeInteger(manifest.mysqlDump.bytes) || manifest.mysqlDump.bytes < 0 || !/^[a-f0-9]{64}$/.test(manifest.mysqlDump.sha256 || '')) {
    throw new Error('manifest byte count or SHA-256 is invalid');
  }
  const createdAt = Date.parse(manifest.createdAt);
  if (!Number.isFinite(createdAt)) throw new Error('manifest createdAt is invalid');
  const dumpPath = resolve(dir, file);
  if (resolve(dumpPath, '..') !== resolve(dir)) throw new Error('dump resolves outside the backup directory');
  const dumpStat = lstatSync(dumpPath);
  if (!dumpStat.isFile() || dumpStat.size !== manifest.mysqlDump.bytes) throw new Error('dump is missing, not a regular file, or has a mismatched size');
  return { path, name: basename(path), dumpPath, dumpName: file, createdAt, bytes: dumpStat.size, digest: manifest.mysqlDump.sha256 };
}

function possibleDumpReferences(path, name) {
  const references = new Set([name.replace(/\.json$/, '.sql')]);
  try {
    const manifest = JSON.parse(readFileSync(path, 'utf8'));
    const file = manifest.mysqlDump?.file;
    if (typeof file === 'string' && basename(file) === file && /^careerlab-mysql-.+\.sql$/.test(file)) references.add(file);
  } catch {}
  return references;
}

async function run({ backupDir, retentionDays, apply }, now = Date.now()) {
  if (!existsSync(backupDir)) return { status: 'passed', mode: apply ? 'apply' : 'dry_run', backupDir, retentionDays, candidates: [], removed: [], skipped: [] };
  const directoryStat = lstatSync(backupDir);
  if (!directoryStat.isDirectory()) throw new Error('backup directory must be a real directory');
  const names = readdirSync(backupDir).filter(name => /^careerlab-mysql-.+\.json$/.test(name));
  const manifests = [];
  const skipped = [];
  const unverifiableReferences = new Set();
  for (const name of names) {
    const path = join(backupDir, name);
    try { manifests.push(readManifest(path, backupDir)); }
    catch (error) {
      for (const dump of possibleDumpReferences(path, name)) unverifiableReferences.add(dump);
      skipped.push({ manifest: name, reason: error instanceof Error ? error.message : 'invalid manifest' });
    }
  }

  const cutoff = now - retentionDays * 24 * 60 * 60 * 1000;
  const expired = manifests.filter(item => item.createdAt < cutoff);
  const retainedDumps = new Set(manifests.filter(item => item.createdAt >= cutoff).map(item => item.dumpName));
  const candidates = [];
  const candidateDumps = new Set();
  for (const item of expired) {
    if (unverifiableReferences.has(item.dumpName)) {
      skipped.push({ manifest: item.name, reason: 'dump is also referenced by an unverifiable manifest' });
      continue;
    }
    if (retainedDumps.has(item.dumpName)) {
      skipped.push({ manifest: item.name, reason: 'dump is referenced by a retained manifest' });
      continue;
    }
    if (await sha256(item.dumpPath) !== item.digest) {
      skipped.push({ manifest: item.name, reason: 'dump SHA-256 does not match manifest' });
      continue;
    }
    const candidate = { manifest: item.name, dump: item.dumpName, bytes: item.bytes, createdAt: new Date(item.createdAt).toISOString() };
    candidates.push(candidate);
    candidateDumps.add(item.dumpName);
  }

  const removed = [];
  if (apply) {
    for (const candidate of candidates) {
      rmSync(join(backupDir, candidate.manifest));
      removed.push(candidate);
    }
    for (const dump of candidateDumps) {
      rmSync(join(backupDir, dump));
    }
  }
  return { status: 'passed', mode: apply ? 'apply' : 'dry_run', backupDir: resolve(backupDir), retentionDays, candidates, removed, skipped };
}

try {
  const args = parseArgs(process.argv.slice(2));
  console.log(JSON.stringify(await run(args)));
} catch (error) {
  console.error(error instanceof Error ? error.message : String(error));
  process.exitCode = 1;
}

export { run };
