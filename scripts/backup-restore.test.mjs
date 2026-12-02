import test from 'node:test';
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const restoreScript = fileURLToPath(new URL('./restore-careerlab.mjs', import.meta.url));

function fixture(t, { target = 'careerlab_test_fixture', database = 'careerlab_fixture', sql = 'CREATE TABLE acceptance_probe (id INT PRIMARY KEY);\n' } = {}) {
  const dir = mkdtempSync(join(tmpdir(), 'careerlab-restore-test-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const sqlFile = 'backup.sql';
  writeFileSync(join(dir, sqlFile), sql);
  const manifest = {
    format: 1,
    database,
    mysqlDump: {
      file: sqlFile,
      bytes: Buffer.byteLength(sql),
      sha256: createHash('sha256').update(sql).digest('hex'),
    },
  };
  const manifestPath = join(dir, 'backup.json');
  writeFileSync(manifestPath, JSON.stringify(manifest));
  return { dir, manifestPath, manifest, target };
}

function runRestore(options, env = {}) {
  return spawnSync(process.execPath, [restoreScript, ...options], {
    encoding: 'utf8',
    env: {
      ...process.env,
      MYSQL_DSN: 'fixture:fixture@tcp(127.0.0.1:3306)/careerlab_test_fixture',
      MYSQL_RESTORE_DSN: '',
      ...env,
    },
  });
}

test('restore dry-run verifies the fixture and accepts an isolated target', (t) => {
  const data = fixture(t, { target: 'careerlab_fixture_test' });
  const result = runRestore(['--manifest', data.manifestPath, '--target-database', data.target]);
  assert.equal(result.status, 0, result.stderr);
  const output = JSON.parse(result.stdout);
  assert.equal(output.status, 'dry_run');
  assert.equal(output.target, `127.0.0.1:3306/${data.target}`);
  assert.equal(output.targetValidated, true);
});

test('restore rejects a business database target before connecting', (t) => {
  const data = fixture(t, { target: 'careerlab' });
  const result = runRestore(['--manifest', data.manifestPath, '--target-database', data.target]);
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /must be a new isolated database/);
});

test('restore rejects a modified SQL dump using both manifest checks', (t) => {
  const data = fixture(t);
  writeFileSync(join(data.dir, 'backup.sql'), 'CREATE TABLE changed (id INT);\n');
  const result = runRestore(['--manifest', data.manifestPath]);
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /byte count does not match/);
});

test('restore rejects manifest paths outside the backup directory', (t) => {
  const data = fixture(t);
  data.manifest.mysqlDump.file = '../outside.sql';
  writeFileSync(data.manifestPath, JSON.stringify(data.manifest));
  const result = runRestore(['--manifest', data.manifestPath]);
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /must not contain a path/);
});

test('restore apply requires dedicated credentials before any database access', (t) => {
  const data = fixture(t);
  const result = runRestore(['--manifest', data.manifestPath, '--apply']);
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /MYSQL_RESTORE_DSN is required/);
});
