import { defineConfig } from '@rsbuild/core';
import { pluginReact } from '@rsbuild/plugin-react';
const desktopBuild = process.env.CAREERLAB_DESKTOP_BUILD === '1';
export default defineConfig({
  plugins: [pluginReact()],
  html: { title: 'CareerLab · 个性化技术面试' },
  // Compile the asynchronous Federation bootstrap before serving its chunks.
  dev: { lazyCompilation: false },
  server: { host: '127.0.0.1', port: 3001, strictPort: true, proxy: { '/api': { target: 'http://127.0.0.1:3000', changeOrigin: false } } },
  moduleFederation: { options: {
    name: 'shell',
    remotes: desktopBuild
      ? { workspace: 'workspace@/remotes/workspace/remoteEntry.js', interview: 'interview@/remotes/interview/remoteEntry.js' }
      : { workspace: 'workspace@http://localhost:3002/remoteEntry.js', interview: 'interview@http://localhost:3003/remoteEntry.js' },
    shared: { react: { singleton: true, requiredVersion: '^19.2.0' }, 'react-dom': { singleton: true, requiredVersion: '^19.2.0' }, 'react-router-dom': { singleton: true }, '@tanstack/react-query': { singleton: true } },
  } },
  tools: { rspack(config) { config.output = { ...config.output, uniqueName: 'careerlab_shell' }; } },
});
