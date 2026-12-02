const fs = require('node:fs');
const path = require('node:path');
const {spawnSync} = require('node:child_process');

const appRoot = path.resolve(__dirname, '..');
const release = process.argv.includes('--release');
const output = path.join(appRoot, 'harmony/entry/src/main/resources/rawfile', release ? 'hermes_bundle.hbc' : 'bundle.harmony.js');
const args = [require.resolve('@react-native-community/cli/build/bin.js'),
  'bundle-harmony', '--dev', String(!release), '--bundle-output', output,
  '--assets-dest', './harmony/entry/src/main/resources/rawfile/assets'];
if (release) {
  const compilerPackage = require.resolve('hermes-compiler/package.json', {
    paths: [path.dirname(require.resolve('react-native/package.json'))],
  });
  args.push('--js-engine', 'hermes', '--hermesc-dir', path.join(path.dirname(compilerPackage), 'hermesc'));
}
const started = Date.now();
const result = spawnSync(process.execPath, args, {
  cwd: appRoot, encoding: 'utf8', maxBuffer: 16 * 1024 * 1024,
  env: {...process.env, HERMES_V1_ENABLED: 'true'},
});
const logDir = path.join(appRoot, '.artifacts');
fs.mkdirSync(logDir, {recursive: true});
const logPath = path.join(logDir, release ? 'bundle-release.log' : 'bundle-debug.log');
fs.writeFileSync(logPath, (result.stdout || '') + (result.stderr || ''));
if (result.error) {throw result.error;}
if (result.status !== 0) {
  console.error(`Bundling failed. See ${logPath}`);
  console.error(((result.stdout || '') + (result.stderr || '')).slice(-3000));
  process.exit(result.status || 1);
}
// The upstream CLI sometimes logs a bundling error and exits with status 0.
if (!fs.existsSync(output) || fs.statSync(output).mtimeMs < started || !fs.statSync(output).size) {
  throw new Error(`No fresh bundle produced: ${output}`);
}
if (release && fs.readFileSync(output).subarray(0, 8).toString('hex') !== 'c61fbc03c103191f') {
  throw new Error('Release output is not a Hermes bytecode file');
}
console.log(`Verified ${release ? 'Hermes' : 'JavaScript'} bundle: ${output}`);
console.log(`Compiler log: ${logPath}`);
