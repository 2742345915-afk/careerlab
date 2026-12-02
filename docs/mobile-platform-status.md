# Mobile Platform Status

## Shared implementation

The mobile client is an Expo SDK 58 / React Native 0.88 application. Its route tree, API client, SSE client, secure draft storage, authentication, materials, jobs, interviews, history, collaboration, notifications, and memory views are shared between Android and iOS.

## Android

The standalone x86_64 release APK was verified on the API 36 emulator. Login, all five tabs and logout were exercised. The APK installed on the emulator matches the artifact on D: by SHA-256. On November 19, enabling host GPU rendering brought two observed cold launches under one second (657 ms and 428 ms from Android Activity Manager). This is an emulator measurement. Go API and BFF health checks passed. Live model generation and the development client remain outside this release smoke test.


## iOS

The Expo config includes the bundle identifier `com.careerlab.mobile`, tablet support, and build number. `apps/mobile/eas.json` provides development, preview, and production profiles. iOS native compilation and simulator/device acceptance require macOS/Xcode or an EAS build with Apple signing credentials. Windows can validate the shared TypeScript, Expo config, Metro bundle, and API behavior, but cannot produce an iOS simulator binary locally.

From macOS, run:

```sh
pnpm --filter mobile exec expo prebuild --platform ios --no-install
pnpm --filter mobile exec expo run:ios
```

For a cloud development build:

```sh
cd apps/mobile
npx eas build --platform ios --profile development
```

## OpenHarmony

`apps/CareerLabHarmony` now provides a separate HarmonyOS native host using official RNOH 0.86.1, RN 0.86.3 and React 19.2.3 (the official 0.86 series is currently Beta). It reuses `apps/mobile/App.tsx` business screens and shared API/SSE clients, with Harmony-specific routing and platform adapters. TypeScript, lint, mocked navigation/authentication tests, JS debug bundling, Hermes V1 bytecode generation, autolinking and codegen have passed.

Device file selection currently falls back to pasted text or materials uploaded on Web. Drafts are held in memory until logout or process exit.

DevEco Studio 26.0.1 Beta1 tools and API 26 SDK are available at the requested D: location. Hvigor compiled ArkTS and ARM64 C++ and generated an unsigned HAP. The official phone image is downloaded and staged on D:. The emulator found the image but stopped during startup with Hyper-V disabled. Developer CLI authentication failed, preventing automatic debug signing. Device launch and UI acceptance remain pending.

See the Harmony README and the machine-readable acceptance record for the build and simulator paths.


## Web validation

`react-native-web` and `react-dom` are installed at the Expo-compatible versions. Metro successfully bundles the web entry. Expo SDK 58 on Windows currently fails while copying assets because it treats an absolute pnpm virtual-store path as a relative asset directory; this is an exporter path bug after bundling, not a JavaScript compilation failure. Android/iOS remain the supported mobile targets.
