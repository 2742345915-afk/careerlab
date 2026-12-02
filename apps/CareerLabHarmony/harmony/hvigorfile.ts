import { appTasks } from '@ohos/hvigor-ohos-plugin';
import { createRNOHProjectPlugin } from '@rnoh/hvigor-plugin';

export default {
  system: appTasks,
  // Bundle with scripts/bundle.cjs before the native build. It resolves the
  // matching Hermes V1 compiler through pnpm rather than the removed RN path.
  plugins: [createRNOHProjectPlugin({ bundler: { enabled: false } })],
};
