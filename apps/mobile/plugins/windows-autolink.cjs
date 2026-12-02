// Keep native CMake inputs short on Windows without modifying installed packages.
const fs = require('node:fs');
const path = require('node:path');
const { createHash } = require('node:crypto');
const { spawnSync } = require('node:child_process');
const project = path.resolve(__dirname, '..');
const expo = require.resolve('expo/package.json', { paths: [project] });
const autolinking = require.resolve('expo-modules-autolinking/package.json', { paths: [expo] });
const result = spawnSync(process.execPath, [
  path.join(path.dirname(autolinking), 'bin/expo-modules-autolinking.js'),
  ...process.argv.slice(2),
], { cwd: project, encoding: 'utf8', maxBuffer: 16 * 1024 * 1024 });
if (result.status !== 0) {
  process.stderr.write(result.stderr || result.error?.message || 'Expo autolinking failed');
  process.exit(result.status || 1);
}
const config = JSON.parse(result.stdout);
if (process.platform === 'win32') {
  const cache = process.env.CAREERLAB_NATIVE_CACHE || path.join(path.parse(project).root, 'cn');
  fs.mkdirSync(cache, { recursive: true });
  for (const dependency of Object.values(config.dependencies || {})) {
    if (!dependency.root || !dependency.platforms?.android) continue;
    const root = dependency.root;
    const key = createHash('sha256').update(root).digest('hex').slice(0, 6);
    const alias = path.join(cache, key);
    if (!fs.existsSync(alias)) fs.symlinkSync(root, alias, 'junction');
    if (fs.realpathSync(alias).toLowerCase() !== fs.realpathSync(root).toLowerCase()) {
      throw new Error(`Native path cache collision: ${alias}`);
    }
    function rewrite(value) {
      if (typeof value === 'string') {
        return value.split(root).join(alias)
          .split(root.replaceAll('\\', '/')).join(alias.replaceAll('\\', '/'));
      }
      if (Array.isArray(value)) return value.map(rewrite);
      if (value && typeof value === 'object') return Object.fromEntries(
        Object.entries(value).map(([key, item]) => [key, rewrite(item)]),
      );
      return value;
    }
    Object.assign(dependency, rewrite(dependency));
  }
}
process.stdout.write(JSON.stringify(config));
