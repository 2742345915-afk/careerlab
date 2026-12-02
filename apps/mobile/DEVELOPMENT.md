# CareerLab Mobile Development

## Default setup

The mobile client uses Expo SDK 58 and shares the API and SSE protocol packages with the web clients. It intentionally keeps service choices out of the mobile flow: the BFF, model provider, retrieval profile, and interview defaults are selected by the server.

For the Android emulator, the default API endpoint is `http://10.0.2.2:3000`. Set `EXPO_PUBLIC_API_BASE_URL` to the computer's LAN address when using a physical phone. The BFF must listen on that address (`BFF_HOST=0.0.0.0`) and Windows Firewall must allow the development port.

## Windows paths

The intended local paths are:

- Android SDK: `D:\Android\Sdk`
- Android command-line tools: `D:\Android\Sdk\cmdline-tools\latest`
- Android emulator: `D:\Android\Sdk\emulator`
- JDK 17: `D:\Android\jdk-17\jdk-17.0.21.0.2+1`

Use `pnpm --filter mobile start` for Expo Go or a development build. `pnpm --filter mobile exec tsc --noEmit` is the typecheck command.

The Android JavaScript bundle exports successfully to `apps/mobile/dist`, and the API 36 x86_64 emulator boots with `adb` on Windows. On Windows, native CMake inputs can exceed path limits when pnpm stores packages deeply. The bundled `plugins/windows-native-paths.cjs` and `plugins/windows-autolink.cjs` are applied by Expo prebuild and create short junction aliases under `C:\cn` on this C: workspace (override with `CAREERLAB_NATIVE_CACHE`). The cache defaults to the workspace drive so React Native Codegen and native project paths stay on the same volume. Keep the Android SDK and JDK on D: when possible. A debug build was compiled and installed on the emulator; the acceptance account can log in, log out, and log in again without restarting the app.

The Windows plugin also selects SDK CMake **3.31.6** for Android projects and sets `CMAKE_OBJECT_PATH_MAX=180` before Expo evaluates the subprojects. CMake 3.22.1 repeatedly regenerated the Expo Modules Core Ninja manifest on `armeabi-v7a`; changing only the React Native dependency paths did not resolve it. Regenerate with `pnpm --filter mobile exec expo prebuild --platform android --no-install`, then build from `apps/mobile/android` with `./gradlew.bat :app:assembleDebug`. For faster emulator-only iterations, append `-PreactNativeArchitectures=x86_64`.

### Local acceptance, 2026-11-17

- Build workspace: `D:\cl-mobile-new\project`, pnpm virtual store `D:\v`.
- Full debug build passed for `armeabi-v7a`, `arm64-v8a`, `x86`, and `x86_64` in 8m 56s.
- APK: `D:\CareerLab\artifacts\careerlab-android-debug.apk`.
- Build log: `D:\CareerLab\artifacts\android-build.log`.
- Screenshot: `D:\CareerLab\artifacts\android-home.png`.
- Final APK installed successfully on `emulator-5554`; cold restart reached the authenticated home page. AndroidRuntime/ReactNativeJS error logs were empty for that restart.
- `pnpm --filter mobile lint` and `pnpm --filter mobile typecheck` passed.
- Metro runs at port 8082. The APK is a development build and requires Metro; it is not a standalone release artifact.

### Android performance pass, 2026-11-17

- Removed a duplicate top safe-area wrapper around the tab navigator; the previous wrapper added an extra 24dp offset on the 320x640 emulator.
- Disabled route transition animations and enabled lazy tab mounting to reduce first-switch work.
- Increased the React Query stale window to 30 seconds and disabled focus-triggered refetching, which avoids repeated dashboard requests when returning from the keyboard or dev client.
- Verified cold start, authenticated home rendering, and sequential switches across all five tabs on `emulator-5554`; no `AndroidRuntime` or `ReactNativeJS` errors were emitted.
- Optimized emulator APK: `D:\CareerLab\artifacts\careerlab-android-optimized-x86_64.apk`.
- This validates the existing D: build workspace. Earlier diagnostics modified local package caches; a pristine dependency reinstall has not yet been independently validated.
- Real AI generation is not accepted yet because the running backend reports no configured model. iOS and OpenHarmony device acceptance remains outstanding.

## Platform acceptance boundary

### Windows workspace verification, 2026-11-18

- Moved route files to `src/app` and fixed their relative imports. TypeScript and ESLint passed after regenerating typed routes with Metro.
- Added a Windows Metro alias for `expo-router/_ctx` to a local `router-context.js`. This keeps `require.context` on the routes' drive when pnpm dependencies resolve to D: and the project is on C:. Without it, Metro returned an empty route context and displayed Expo's welcome page despite the route files existing.
- Ran Android Prebuild to apply the existing Windows CMake/autolinking plugins. The previous generated Android directory lacked those settings.
- The canonical C: workspace path still exceeds Ninja's directory limits. `C:\c` is a junction to this workspace. Build directly with Gradle from `C:\c\apps\mobile\android`: `./gradlew.bat :app:assembleDebug -x lint -x test --configure-on-demand --build-cache -PreactNativeDevServerPort=8081 -PreactNativeArchitectures=x86_64`.
- That x86_64 build passed, and its 89,305,367-byte APK installed successfully on `CareerLab_API36` / `emulator-5554`. Metro loaded 1,359 modules and the CareerLab login screen rendered. This run did not test authenticated business flows or AI generation.
- Start Metro with `pnpm --filter mobile start --port 8081`; reverse `tcp:8081` through ADB and open `exp+careerlab-mobile://expo-development-client/?url=http%3A%2F%2F127.0.0.1%3A8081` in the development build. The app's default Android API is `http://10.0.2.2:3000`; `pnpm dev` restored the local MySQL/Redis/RabbitMQ/API/BFF/Web services.
- Local ESLint dependencies had been copied incompletely. The directory was preserved at `D:\CareerLab\eslint-local-backup-20261118` and replaced with a junction to the existing complete pnpm ESLint 9.39.5 installation. No lint rule was disabled.

Android can be built and run on Windows once the SDK platform, build tools, and an x86_64 system image are installed. iOS Simulator and native iOS builds require macOS/Xcode; the shared Expo code can still be checked on Windows and exercised on an iPhone with Expo Go or an EAS development build. OpenHarmony requires the React Native OpenHarmony fork and DevEco SDK; Android/RN 0.88 output is not treated as a Huawei-device acceptance result.

The product requirement keeps long-form coding on desktop. Mobile covers materials, jobs, interview planning and text practice, history, collaboration, and privacy settings as those server routes are exposed.

### Local acceptance, 2026-11-19

- Reinstalled workspace dependencies with the pnpm virtual store at `D:\v`. Mobile TypeScript and Expo lint passed; Harmony TypeScript, lint, and the Jest authentication/navigation test passed.
- Built Android x86_64 debug and release APKs from the Windows workspace. Release build used a one-time Maven Central mirror because the default Maven endpoint timed out; its signed APK starts offline and renders the CareerLab login screen on `emulator-5554` with no React Native or Android runtime errors.
- APKs and the release screenshot are under `D:\CareerLab\artifacts`: `careerlab-android-current-x86_64.apk`, `careerlab-android-release-x86_64.apk`, and `android-release-login.png`.
- The debug development client did not load its Metro manifest from port 8081 (connection ended unexpectedly); the release APK was used to verify native launch and JS rendering. API login and authenticated flows were not exercised in this run.
- Harmony `native:check` still reports `nativeToolchainReady=false`. DevEco Studio 26.0.1 Beta1 remains staged on D: but not installed because its installer is waiting for Windows UAC elevation; Harmony native build and emulator acceptance remain outstanding.
