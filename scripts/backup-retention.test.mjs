import test from 'node:test';
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { existsSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { spawnSync } from 'node:child_process';

const script = fileURLToPath(new URL('./prune-backups.mjs', import.meta.url));

function addBackup(dir, name, createdAt, content = `dump-${name}`) {
  const dump = `careerlab-mysql-${name}.sql`;
  const manifest = `careerlab-mysql-${name}.json`;
  writeFileSync(join(dir, dump), content);
  writeFileSync(join(dir, manifest), JSON.stringify({
    format: 1,
    createdAt,
    mysqlDump: { file: dump, bytes: Buffer.byteLength(content), sha256: createHash('sha256').update(content).digest('hex') },
  }));
  return { dump: join(dir, dump), manifest: join(dir, manifest) };
}

function run(t, args) {
  const dir = mkdtempSync(join(tmpdir(), 'careerlab-retention-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  return { dir, invoke: (...options) => spawnSync(process.execPath, [script, '--backup-dir', dir, ...options], { encoding: 'utf8' }) };
}

test('backup retention previews expired pairs and preserves all files by default', (t) => {
  const env = run(t, []);
  const old = addBackup(env.dir, 'old', '2020-01-01T00:00:00.000Z');
  const fresh = addBackup(env.dir, 'fresh', new Date().toISOString());
  const result = env.invoke();
  assert.equal(result.status, 0, result.stderr);
  const output = JSON.parse(result.stdout);
  assert.equal(output.mode, 'dry_run');
  assert.equal(output.candidates.length, 1);
  assert.equal(existsSync(old.dump), true);
  assert.equal(existsSync(old.manifest), true);
  assert.equal(existsSync(fresh.dump), true);
});

test('backup retention apply removes only verified expired backup pairs', (t) => {
  const env = run(t, []);
  const old = addBackup(env.dir, 'old', '2020-01-01T00:00:00.000Z');
  const fresh = addBackup(env.dir, 'fresh', new Date().toISOString());
  const result = env.invoke('--apply');
  assert.equal(result.status, 0, result.stderr);
  const output = JSON.parse(result.stdout);
  assert.equal(output.removed.length, 1);
  assert.equal(existsSync(old.dump), false);
  assert.equal(existsSync(old.manifest), false);
  assert.equal(existsSync(fresh.dump), true);
  assert.equal(existsSync(fresh.manifest), true);
});

test('backup retention preserves corrupt or unverifiable dumps', (t) => {
  const env = run(t, []);
  const old = addBackup(env.dir, 'old', '2020-01-01T00:00:00.000Z');
  writeFileSync(old.dump, 'modified');
  const result = env.invoke('--apply');
  assert.equal(result.status, 0, result.stderr);
  const output = JSON.parse(result.stdout);
  assert.equal(output.removed.length, 0);
  assert.equal(output.skipped.length, 1);
  assert.match(output.skipped[0].reason, /SHA-256/);
  assert.equal(existsSync(old.dump), true);
  assert.equal(existsSync(old.manifest), true);
});

test('backup retention removes a dump only once when old manifests reference it repeatedly', (t) => {
  const env = run(t, []);
  const old = addBackup(env.dir, 'old', '2020-01-01T00:00:00.000Z');
  const duplicateManifest = join(env.dir, 'careerlab-mysql-old-duplicate.json');
  writeFileSync(duplicateManifest, JSON.stringify({
    format: 1,
    createdAt: '2020-01-02T00:00:00.000Z',
    mysqlDump: { file: 'careerlab-mysql-old.sql', bytes: Buffer.byteLength('dump-old'), sha256: createHash('sha256').update('dump-old').digest('hex') },
  }));
  const result = env.invoke('--apply');
  assert.equal(result.status, 0, result.stderr);
  const output = JSON.parse(result.stdout);
  assert.equal(output.removed.length, 2);
  assert.equal(output.removed.filter(item => item.dump === 'careerlab-mysql-old.sql').length, 2);
  assert.equal(existsSync(old.dump), false);
  assert.equal(existsSync(old.manifest), false);
  assert.equal(existsSync(duplicateManifest), false);
});

test('backup retention preserves a dump referenced by an unverifiable manifest', (t) => {
  const env = run(t, []);
  const old = addBackup(env.dir, 'old', '2020-01-01T00:00:00.000Z');
  const unverifiable = join(env.dir, 'careerlab-mysql-old-unknown.json');
  writeFileSync(unverifiable, JSON.stringify({
    format: 1,
    createdAt: '2020-01-02T00:00:00.000Z',
    mysqlDump: { file: 'careerlab-mysql-old.sql', bytes: 999, sha256: '0'.repeat(64) },
  }));
  const result = env.invoke('--apply');
  assert.equal(result.status, 0, result.stderr);
  const output = JSON.parse(result.stdout);
  assert.equal(output.removed.length, 0);
  assert.equal(output.skipped.some(item => item.reason.includes('unverifiable manifest')), true);
  assert.equal(existsSync(old.dump), true);
  assert.equal(existsSync(old.manifest), true);
  assert.equal(existsSync(unverifiable), true);
});

test('backup retention rejects invalid retention values', (t) => {
  const env = run(t, []);
  const result = env.invoke('--retention-days', '0');
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /retention-days/);
});
