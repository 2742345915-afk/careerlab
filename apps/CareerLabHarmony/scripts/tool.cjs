// Resolve executable paths through Node rather than pnpm's relative .cmd shims:
// Windows executes those shims relative to a junction's logical path.
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const targets = {
  typecheck: ['typescript', 'bin/tsc'],
  lint: ['eslint', 'bin/eslint.js'],
  test: ['jest', 'bin/jest.js'],
  start: ['@react-native-community/cli', 'build/bin.js'],
};
const target = targets[process.argv[2]];
if (!target) {throw new Error('Unknown Harmony development tool');}
const executable = path.join(path.dirname(require.resolve(`${target[0]}/package.json`)), target[1]);
const extraArgs = process.argv[2] === 'lint'
  ? ['--resolve-plugins-relative-to', path.dirname(require.resolve('@react-native/eslint-config'))]
  : [];
const result = spawnSync(process.execPath, [executable, ...extraArgs, ...process.argv.slice(3)], {
  cwd: path.resolve(__dirname, '..'), stdio: 'inherit',
});
if (result.error) {throw result.error;}
process.exit(result.status ?? 1);
