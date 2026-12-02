const {mergeConfig, getDefaultConfig} = require('@react-native/metro-config');
const path = require('node:path');
const fs = require('node:fs');
const harmonyModules = fs.realpathSync(path.join(__dirname, 'node_modules'));
const reactNativeDirectory = path.dirname(require.resolve('react-native/package.json'));
const pnpmStore = path.resolve(reactNativeDirectory, '../../..');
const aliases = {
  'expo-router': './src/navigation.tsx',
  'expo-secure-store': './src/secure-store.ts',
  'expo-document-picker': './src/document-picker.ts',
  'expo-file-system/legacy': './src/file-system.ts',
  'react-native-safe-area-context': './src/safe-area.ts',
};
const {
  createHarmonyMetroConfig,
} = require('@react-native-oh/react-native-harmony/metro.config');

/**
 * @type {import("metro-config").MetroConfig}
 */
const config = {
  transformer: {
    getTransformOptions: async () => ({
      transform: {
        experimentalImportSupport: false,
        inlineRequires: true,
      },
    }),
  },
};

const harmonyConfig = createHarmonyMetroConfig({
  reactNativeHarmonyPackageName: '@react-native-oh/react-native-harmony',
});
const resolveHarmonyRequest = harmonyConfig.resolver.resolveRequest;

module.exports = mergeConfig(
  getDefaultConfig(__dirname),
  harmonyConfig,
  {
    ...config,
    cacheVersion: `careerlab-harmony-${process.env.EXPO_PUBLIC_API_BASE_URL || 'http://127.0.0.1:3000'}`,
    watchFolders: [
      path.resolve(__dirname, '../..'),
      path.join(harmonyModules, '.pnpm'),
      ...(path.basename(path.dirname(path.dirname(reactNativeDirectory))).startsWith('react-native@') ? [pnpmStore] : []),
    ].filter(folder => fs.existsSync(folder)),
    resolver: {
      ...config.resolver,
      resolveRequest(context, moduleName, platform) {
        if (aliases[moduleName]) {
          return context.resolveRequest(context, path.resolve(__dirname, aliases[moduleName]), platform);
        }
        if (moduleName === '@tanstack/query-core') {
          const queryRoot = path.dirname(fs.realpathSync(require.resolve('@tanstack/react-query/package.json')));
          return context.resolveRequest(context, require.resolve(moduleName, {paths: [queryRoot]}), platform);
        }
        if (moduleName === 'react' || moduleName.startsWith('react/') || moduleName === '@tanstack/react-query') {
          return context.resolveRequest(context, require.resolve(moduleName, {paths: [__dirname]}), platform);
        }
        try {
          return resolveHarmonyRequest(context, moduleName, platform);
        } catch (error) {
          if (moduleName.startsWith('.') || path.isAbsolute(moduleName)) throw error;
          const resolvedPath = require.resolve(moduleName, {
            paths: [__dirname, harmonyModules],
          });
          return context.resolveRequest(context, resolvedPath, platform);
        }
      },
      nodeModulesPaths: [
        path.resolve(__dirname, 'node_modules'),
        path.resolve(__dirname, '../../node_modules'),
        harmonyModules,
      ],
    },
  },
);

