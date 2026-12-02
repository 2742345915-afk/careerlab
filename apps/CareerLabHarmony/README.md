# CareerLab HarmonyOS

独立的 RNOH 原生宿主，直接复用 `../mobile/App.tsx` 的业务页面及 API/SSE 客户端。Android、iOS 继续使用 `apps/mobile`；这里不包含 Android APK 转鸿蒙的兼容层。

## 已实现与验证范围

- RN 0.86.3、React 19.2.3、官方 `@react-native-oh/react-native-harmony` / CLI 0.86.1 配套；官方当前文档将 0.86 列为 Beta 系列。
- 复用登录、注册、首页、资料、岗位、面试设置与作答、历史复盘、共练、记忆、通知和账户页面。Metro 将 Expo 平台依赖替换为本目录适配器，不修改 Android/iOS 页面。
- JS 调试包、Hermes V1 发布字节码、TypeScript、ESLint、原生自动链接及代码生成已验证。
- Jest 使用模拟页面与 API 验证登录、路由编码、面试返回、复盘跳转、退出失败保留草稿及退出成功清除草稿；这不是鸿蒙设备验收。
- **已完成 ArkTS 和 ARM64 C++ 编译并生成未签名 HAP。模拟器启动、签名和设备验收仍未完成。**

当前两项降级：设备文件选择/读取尚未实现，资料可粘贴正文或使用 Web 已上传内容；草稿只存在内存，退出或重启后清除，不具备持久化恢复能力。没有将私密草稿写入明文文件。ArkUI 宿主负责系统安全区域；仍需设备验证键盘、安全区、滚动、Cookie 与 SSE 行为。

## 本机工具状态（2026-11-20）

DevEco Studio 26.0.1 Beta1 官方安装包已下载。从已验证签名的安装包提取的工具位于 `D:\Huawei\DevEco-Studio\devecostudio-windows-26.0.1.290`。CLI 1.3.12 已使用此目录完成 SDK 检测、依赖安装和 ARM64 原生构建。未签名 HAP 位于 `D:\CareerLab\artifacts\harmony\careerlab-debug-unsigned.hap`。

官方手机镜像 HarmonyOS 7.0.0（API 26）已下载。镜像和模拟器实例位于 `D:\Huawei\Harmony-Simulator`。模拟器日志显示系统未启用 Hyper-V，HDC 无设备连接。自动调试签名需要 CLI 登录，浏览器登录流程未完成。


## 构建

从仓库根目录安装工作区依赖后运行：

```powershell
pnpm --filter mobile-harmony typecheck
pnpm --filter mobile-harmony lint
pnpm --filter mobile-harmony test --runInBand --watch=false
pnpm --filter mobile-harmony dev
pnpm --filter mobile-harmony bundle:harmony:release
pnpm --filter mobile-harmony native:check
```

`dev` 生成离线调试包，不启动模拟器；`start` 才启动 Metro。打包日志位于 `.artifacts/bundle-debug.log` 和 `.artifacts/bundle-release.log`。构建器检查产物时间和 Hermes 文件头，防止上游 CLI 返回 0 却没有产物。发布包通过 RN 配套的 `hermes-compiler` 生成，与 HAR 中默认启用的 Hermes V1 对应。Hvigor 的自动 JS 打包被关闭；原生编译前需运行以上打包命令。

Windows 上请把 Harmony 工作区和 pnpm 虚拟存储放在同一盘。Metro 0.84 在项目与依赖分属不同盘时可能生成无效路径。本机主工作区在 C 盘，pnpm 虚拟存储在 D 盘。本次在 D 盘独立目录 `D:\CareerLab\harmony-build-261119` 复用了已安装的依赖并验证了两种 bundle。产物保存于 `D:\CareerLab\artifacts\harmony`。

默认 API 为 `http://127.0.0.1:3000`。连接设备后使用 HDC 反向端口映射；如需远端服务，可在打包前设置 `EXPO_PUBLIC_API_BASE_URL`，Babel 会将其写入包中，Metro 缓存按地址隔离，无需终端用户选择。

正确版本 IDE/SDK 和签名就绪后：

```powershell
pnpm --filter mobile-harmony native:build
pnpm --filter mobile-harmony native:run
```

脚本默认定位已确认的 D 盘 IDE 和 CLI，建立 `tcp:3000` 的 HDC 反向映射，再调用官方 CLI。构建分支已在合格工具链上验证。运行分支仍需 HDC 设备和调试签名。签名资料只应写入本机忽略的 `harmony/build-profile.json5`，不要提交证书、账号凭据或私钥。

模拟器后续使用官方 CLI 的 `emulator image list --all --device-type phone`、`emulator image download`、`emulator create`、`emulator start`；镜像可用性和许可应以登录后的官方返回为准。本次已下载镜像并创建实例，来宾系统尚未启动。

原生模板来源：https://gitcode.com/CPF-RN/ohos_react_native ，参考提交 `74aad4a97d4d834a0dfa669863b79d8df90aa290`。生成器附带的多余 Android/iOS 工程及嵌套 Git 元数据已移至 `D:\CareerLab\generated-harmony-scaffold-backup-20261118` 备份，避免与实际移动端混淆。
