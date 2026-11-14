# CareerLab UI 调研与第一轮重构

审查日期：2026-11-14。参考网站通过浏览器实际查看；审美判断属于本项目的设计取舍，不是客观排名。

## 市面上的参考与组件方案

| 参考 | 值得借鉴的部分 | 本项目的使用建议 |
| --- | --- | --- |
| [Linear](https://linear.app) | 安静的导航、明确的选中状态、紧凑的信息层级 | 借鉴工作空间的秩序感，不照搬营销站的视觉效果 |
| [Notion](https://www.notion.com/product) | 内容优先、自然留白、可读的文字布局 | 简历、复盘等内容页适合这种阅读节奏 |
| [shadcn/ui Dashboard](https://ui.shadcn.com/examples/dashboard) | 中性底色、细边框、统一基础控件 | 可借鉴后台布局；整套引入需要评估 Tailwind 与现有 CSS Modules 的整合成本 |
| [Mantine](https://mantine.dev) | 完整的 React 组件与 Hooks | 后续若出现大量复杂表单、日期选择等需求，可评估；本轮无需替换全部基础控件 |
| [Radix Themes](https://www.radix-ui.com/themes) | 清晰的设计变量与交互基础 | 复杂弹层、菜单可进一步评估 Radix Primitives；它不能代替业务布局设计 |

选择的方向：暖灰与白色为主体，深墨色文字，少量森林绿及灰橄榄色；细边框、小圆角和轻阴影。通过比例、排版和真实业务内容建立识别度，避免大量发光渐变、装饰卡片和虚构统计。本轮未安装以上组件库，也未复制其商业资产。

参考截图：[Linear](reference-linear.png)、[Notion](reference-notion.png)、[shadcn/ui](reference-shadcn.png)。

## 原界面问题与落地修改

| 审查发现 | 已落地的修改 |
| --- | --- |
| 绿色覆盖面积偏大，页面层级容易混在一起 | 统一暖灰画布、中性侧栏、白色内容面板，强调色集中在关键动作 |
| 文字偏小、重复的英文眉题和宣传文案占位 | 调整标题、按钮、正文层级；公共页头仅在显式提供时展示眉题 |
| 工作台空状态缺少清晰入口 | 重排真实统计、进行中的练习、复习待办与三步准备路径，给空状态补充操作 |
| 登录页缺少品牌与阅读节奏 | 改为编辑式双栏布局，收敛文案，加入明确的练习手记示意 |
| 面试设置的窄列挤压信息 | 调整表单与阶段说明比例，小屏改为纵向排布 |
| 手机导航缺少完整交互处理 | 增加抽屉遮罩、背景滚动锁、焦点进入与恢复、Escape 关闭，以及背景 inert |
| 各模块控件视觉不统一 | 统一按钮、输入框、面板、标签、空状态，调整 Console 与 Interview 的基础配色 |

工作台统计来自实际接口。新账号显示 0；尚未加载时显示占位，不以演示数据伪装业务结果。

## 前端架构

保留 React 19、TypeScript、Rsbuild Module Federation、TanStack Query 与 CSS Modules：

```text
packages/ui-web/tokens.css       共享颜色、圆角与基础变量
packages/ui-web                  公共 Button / Panel / Field / Empty / PageHeader
apps/web-shell                  登录、导航、账号、模块挂载
apps/web-workspace              工作台、资料、岗位、复盘等业务页面
apps/web-interview              面试配置与面试交互
apps/web-console                管理端
```

共享设计基础放在 ui-web，业务布局留在各应用的 CSS Modules 中。继续使用既有 Monorepo 与微前端边界，不为视觉更新引入第二套基础组件体系。

主要文件：`packages/ui-web/src/tokens.css`、`ui.module.css`、`index.tsx`；`apps/web-shell/src/App.tsx`、`shell.module.css`；`apps/web-workspace/src/pages/Dashboard.tsx`、`workspace.module.css`；`apps/web-interview/src/pages/Setup.tsx`、`interview.module.css`；`apps/web-console/src/console.module.css`。

## 验证结果与范围

- `pnpm typecheck`：8 个任务通过。
- `pnpm build`：8 个任务通过。
- Go：`go test ./internal/bootstrap ./internal/app` 通过。
- 实际浏览器检查登录、工作台、简历、岗位、面试配置、历史复盘等入口及新账号空状态。
- 桌面 1280px 与手机 390px 布局检查；手机工作台、面试配置无横向溢出。
- 手机导航验证遮罩关闭、焦点进入及恢复、背景 inert、滚动锁。Escape 关闭已实现，未单独进行键盘回归验证。
- 增加 reduced-motion 适配和表单焦点样式。未进行完整的 WCAG 审计。

验证登录时发现 Go 路由转发中的状态码问题：Gin 的 NoRoute 默认状态为 404，导致成功登录写回用户数据后仍返回 404。已在委托 net/http 处理前初始化为 200；实际请求验证登录及常用接口返回 200，未知路径仍返回 404。

本轮以真实新账号和空状态验证为主，未覆盖完整面试、真实外部模型/判题调用、复杂有数据状态和管理端权限流程。不能将构建通过视为所有业务流程已经端到端验收。

## 实际页面截图

- [登录页](login-desktop.png)
- [桌面工作台](dashboard-desktop.png)
- [手机工作台](dashboard-mobile.png)
- [简历页](resumes-desktop.png)
- [桌面面试配置](interview-desktop.png)
- [手机面试配置](interview-mobile.png)

本地预览：<http://localhost:3001/>。在仓库根目录运行 `npm run dev` 启动开发服务。
