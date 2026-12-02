import { defineConfig } from '@rsbuild/core';
import { pluginReact } from '@rsbuild/plugin-react';
const desktopBuild = process.env.CAREERLAB_DESKTOP_BUILD === '1';
export default defineConfig({
  output: { assetPrefix: desktopBuild ? '/remotes/workspace/' : 'auto' }, plugins: [pluginReact()], html: { title: 'CareerLab · 工作空间' },
  server: { host: '127.0.0.1', port: 3002, strictPort: true, headers: { 'Access-Control-Allow-Origin': 'http://localhost:3001' }, proxy: { '/api': { target: 'http://127.0.0.1:3000', changeOrigin: false } } },
  dev: { assetPrefix: 'http://localhost:3002/', lazyCompilation: false },
  // Use Rsbuild's Federation integration so remote chunks and HMR stay coherent.
  moduleFederation: { options: {
    name: 'workspace', filename: 'remoteEntry.js', exposes: { './App': './src/App.tsx' },
    shared: { react: { singleton: true, requiredVersion: '^19.2.0' }, 'react-dom': { singleton: true, requiredVersion: '^19.2.0' }, 'react-router-dom': { singleton: true }, '@tanstack/react-query': { singleton: true } },
  } },
  tools: { rspack(config) { config.output = { ...config.output, uniqueName: 'careerlab_workspace' }; } },
});
