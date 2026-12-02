# 桌面端连接修复（2026-11-15）

根因：Renderer 运行于随机回环端口，但请求直连 BFF 3000，来源不在 BFF 白名单，浏览器显示 Failed to fetch。Web 3001 的健康检查不覆盖此桌面路径。

修复：Renderer 使用相对 `/api/v1` 地址，由 Electron 本地 HTTP 服务流式转发至配置的 BFF。转发前检查 Host、Origin、Sec-Fetch-Site，拒绝外来来源和内部接口，不转发内部服务凭据。保留 Cookie、Set-Cookie、二进制正文与 SSE，不放开 BFF 的回环任意端口来源。

验证：桌面真实本地端口 `/api/v1/auth/options` 返回 200。新增测试覆盖请求正文、Cookie、多 Set-Cookie、异源拒绝、内部路径拒绝、两段 SSE 和后端离线 502；全仓 Node 测试 43/43，桌面/BFF typecheck 通过。桌面程序已在原目录更新和重新启动；真实窗口交互检查受用户正在操作窗口影响，未声称已完成登录验收。

便携 ZIP SHA-256：`13d369eefca72601516d6c47ba3db30c68725bdbc92ae3d87266cdf5f0f09981`。
