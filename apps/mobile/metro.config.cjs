const path = require('node:path');
const { getDefaultConfig } = require('expo/metro-config');

const config = getDefaultConfig(__dirname);
// Keep require.context beside the routes when pnpm dependencies live on another drive.
config.resolver.resolveRequest = (context, moduleName, platform) => {
  if (process.platform === 'win32' && moduleName === 'expo-router/_ctx') {
    return { type: 'sourceFile', filePath: path.join(__dirname, 'router-context.js') };
  }
  return context.resolveRequest(context, moduleName, platform);
};

module.exports = config;
