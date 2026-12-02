# CareerLab 二期桌面端迁移方案

## 结论

二期桌面端采用 Electron + 现有 React Renderer。桌面端不复制 Workspace、Interview 或 Console 的页面代码，也不在桌面端运行 Go、MySQL、Redis、BFF 或 Judge。Electron 是客户端容器，业务事实仍由现有 API/BFF/Go 服务提供。

迁移目标是让同一套页面和业务协议同时支持 Web 与桌面：Web 保持现有 Host/Remote 发布方式，桌面使用同一套 React 页面和共享包，但将 Remote 从开发期 URL 切换为随桌面版本打包的本地资源。服务端地址通过受控运行时配置提供，桌面不内置数据库凭据或平台模型密钥。

## 复用边界

| 现有资产 | 桌面处理 | 原因 |
|---|---|---|
| `apps/web-shell` | 复用登录、导航、路由、错误边界和会话状态 | 保持 Web/桌面功能同版本 |
| `apps/web-workspace` | 复用全部工作台、资料、岗位、历史、报告、共练页面 | 二期要求覆盖完整求职端，不做演示壳 |
| `apps/web-interview` | 复用配置、对话、代码、复杂度和阶段流转 | 面试业务状态仍由服务端确认 |
| `packages/api-client` | 增加可注入 `baseURL`，默认仍为同源 | 桌面 API 地址不再依赖浏览器相对路径 |
| `packages/stream-client` | 原样复用 SSE/ReadableStream/取消/超时逻辑 | 避免重新实现中文跨分片和终态协议 |
| `packages/interview-core` | 原样复用纯状态与规则 | Electron 不获得业务状态特权 |
| `packages/ui-web` | 原样复用视觉组件和 Token | 避免桌面出现第二套设计系统 |
| BFF/Go/OpenAPI | 继续作为唯一业务服务 | 桌面不能绕过授权、版本和删除屏障 |
| `apps/web-console` | 默认不打进普通用户桌面包 | 管理端保持独立入口和权限边界 |

## 桌面层职责

Electron Main 只负责：

1. 创建窗口、管理生命周期和单实例锁。
2. 通过最小 IPC 暴露文件选择、保存导出、系统通知、打开外部链接和应用更新。
3. 提供桌面运行时配置和诊断信息，不返回 Cookie、API Key 或数据库凭据。
4. 执行 CSP、导航白名单、窗口外链限制、更新签名校验和崩溃日志脱敏。

Preload 必须启用 `contextIsolation`、`sandbox`，关闭 `nodeIntegration`，只暴露白名单方法。Renderer 不得直接访问 `fs`、`child_process`、`shell`、环境变量或 Node 模块；所有文件内容仍由用户明确选择后通过受控 IPC 返回，不能静默读取本机目录。

## API 与认证迁移

第一阶段桌面使用远程 API/BFF，不在本机启动业务服务。Renderer 通过运行时 `apiBaseURL` 调用 HTTPS API，Cookie 继续由浏览器会话管理。服务端增加正式桌面 Origin 配置，开发环境只允许回环地址，生产环境只允许签名桌面版本使用的固定 Origin/协议。

`packages/api-client` 的请求函数改为：

- Web：默认 `window.location.origin + /api/v1`，保持现有行为。
- Desktop：读取只读的 `window.__CAREERLAB_RUNTIME__.apiBaseURL`，禁止由页面输入框修改。
- 测试：显式传入 baseURL，不读取全局环境。

API Key 仍只在用户设置页提交到 Go 服务端，桌面本地不保存明文 Key。桌面离线草稿只保存编辑中的非敏感文本，并明确标记为本机未同步；服务端确认后的数据才显示为已保存。离线队列不自动重放删除、授权、提交判题或模型调用操作。

## Remote 打包策略

开发环境继续使用 Module Federation URL，便于独立调试。桌面生产构建使用桌面专用入口：

- `web-shell` 仍是 Host。
- `web-workspace` 和 `web-interview` 产出带版本清单的本地 Remote 资源。
- 桌面 Host 从本地清单加载 Remote，清单与主包使用同一发布版本。
- 清单缺失或哈希不匹配时拒绝加载并显示可恢复错误，不回退到公网未知版本。

这样既保留现有 Remote 的代码边界，也避免桌面离线打开时依赖 `localhost:3002/3003`。远程 API 仍需要网络；完全离线只保证草稿查看和编辑，不宣称完整面试可用。

## 目录和脚本建议

新增：

```text
apps/desktop/
  src/main.ts       # BrowserWindow、单实例、更新、IPC
  src/preload.ts    # 最小 contextBridge
  src/runtime.ts    # 运行时配置校验
  electron.vite.ts  # main/preload/renderer 构建
packages/desktop-bridge/
  src/index.ts      # Renderer 侧类型化桌面能力检测和调用
```

桌面包复用现有 workspace 依赖，不复制 `api-client`、`ui-web` 或页面源码。桌面构建命令应分为 `desktop:typecheck`、`desktop:build`、`desktop:package` 和 `desktop:smoke`，并让根级 `pnpm build` 包含桌面类型检查和 Renderer 构建。

## 分阶段实施

### D1：容器和运行时配置

- 初始化 Electron Main/Preload。
- 实现单实例、窗口生命周期、导航白名单、CSP 和安全默认值。
- 为 API Client 增加可注入 baseURL 与桌面运行时配置类型。
- 用本地静态服务器加载 Renderer，避免 `file://` 的 Cookie/CORS 不确定行为。

### D2：页面复用与本地 Remote

- 将 Web Host 的 Remote 地址抽象为 manifest provider。
- 增加桌面 manifest 生成和哈希校验。
- 让 Workspace/Interview 在桌面包中加载同版本本地 Remote。
- 复用现有登录、BYOK、资料、岗位、面试、编程、报告和共练路径。

### D3：桌面能力

- 文件选择与导出走 IPC，返回文件名和内容，不暴露任意路径读写。
- 桌面通知只由服务端确认事件触发。
- 外部链接使用白名单浏览器打开。
- 增加更新下载、签名校验、失败回滚和版本诊断。

### D4：验收与发布

- 主进程安全静态检查、Renderer CSP 检查、IPC 参数边界测试。
- Windows 安装包安装/卸载/升级/回滚 smoke test。
- 复用 Web API/BFF HTTP 验收，补桌面登录、退出、文件选择、通知和更新路径。
- 断网、API 不可用、Remote manifest 损坏、更新中断、单实例和外链导航均有可复核记录。

## 明确不做的迁移

- 不把 MySQL、Redis、RabbitMQ 或 Judge 打包进桌面应用。
- 不把用户 API Key、服务端 Token、数据库密码或 `.env` 放进安装包。
- 不把 Web 页面复制成 Electron 专用页面。
- 不用 Electron IPC 绕过 Go API 的授权、版本、同意、删除或模型凭据校验。
- 不把“可打开窗口”当作二期完成；必须覆盖同版本 Web 的用户功能。

## 二期验收定义

桌面端只有在以下条件都满足后才标记完成：

- Web 和桌面共用同一套页面、API 类型、流协议和业务状态规则。
- 桌面无 Node 直连、无任意文件读取、无明文凭据落盘。
- 登录、资料、岗位、面试、编程、报告、共练、隐私删除和 BYOK 与 Web 行为一致。
- Remote 资源使用版本清单和哈希校验，可独立回滚。
- Windows 安装、升级、回滚、断网和服务不可用状态都有真实记录。

第一版桌面先交付 Windows；macOS/Linux 只在 Electron 主进程和打包链路稳定后扩展，避免同时引入三套发布故障面。
