# 本机 Go 与 VS Code 环境

配置日期：2026-11-14。以下绝对路径适用于当前 Windows 用户 lin；换电脑时需调整 `.vscode/settings.json` 和 `.vscode/tasks.json`。

- Go SDK：`C:/Users/lin/AppData/Local/Programs/Go`，版本 1.27.4。
- 用户 PATH 已加入 SDK 的 `bin` 与 `C:/Users/lin/go/bin`。
- GOPROXY：`https://goproxy.cn,direct`；保留 Go 默认校验和验证。
- VS Code 扩展：`golang.go`，已安装。
- 语言服务：gopls 0.24.0；调试器：Delve 1.27.2。
- 项目设置指定工具绝对路径，启用 Go 保存格式化、导入整理和补全提示。
- `.env` 的 `GO_EXECUTABLE` 已指向固定 SDK 目录。

用 VS Code 打开 CareerLab 根目录后，执行命令面板 `Developer: Reload Window`，关闭旧终端并新建终端。运行 `go version`、`gopls version`、`dlv version` 可检查工具。已有 VS Code 进程可能保留旧 PATH，项目终端设置也显式补充了工具路径。

日常启动整个项目使用 `npm run dev`。调试 Go 时先停止整项目服务，避免占用 8080 端口，然后在运行与调试中选择 `Go: Debug CareerLab API` 并按 F5。此调试配置只启动 Go API，不启动前端与 BFF。

`Ctrl+Shift+B` 构建 Go API；终端菜单中的运行任务可选择 `Go: test all`。Go 命令需在 `server` 目录执行，因为这里才是 `go.mod` 所在位置。

本次通过 Go 全部包测试，并检查 SDK、语言服务和调试器版本及 VS Code 配置 JSON。编辑器中的 F5 交互需在重新加载 VS Code 后使用。
