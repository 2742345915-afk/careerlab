import { defineConfig } from '@rsbuild/core';
import { pluginReact } from '@rsbuild/plugin-react';
const desktopBuild = process.env.CAREERLAB_DESKTOP_BUILD === '1';
export default defineConfig({
  output: { assetPrefix: desktopBuild ? '/remotes/interview/' : 'auto' }, plugins: [pluginReact()], html: { title: 'CareerLab · AI 模拟面试' },
  server: { host: '127.0.0.1', port: 3003, strictPort: true, headers: { 'Access-Control-Allow-Origin': 'http://localhost:3001' }, proxy: { '/api': { target: 'http://127.0.0.1:3000', changeOrigin: false } } },
  dev: { assetPrefix: 'http://localhost:3003/', lazyCompilation: false },
  moduleFederation: { options: {
    name: 'interview', filename: 'remoteEntry.js', exposes: { './App': './src/App.tsx' },
    shared: { react: { singleton: true, requiredVersion: '^19.2.0' }, 'react-dom': { singleton: true, requiredVersion: '^19.2.0' }, 'react-router-dom': { singleton: true }, '@tanstack/react-query': { singleton: true } },
  } },
  tools: { rspack(config) { config.output = { ...config.output, uniqueName: 'careerlab_interview' }; } },
});
