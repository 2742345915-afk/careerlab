# 独立判题节点部署草案

本机检查未发现 Docker 命令或已安装 WSL 发行版，`HypervisorPresent=False`。此目录与 `server/cmd/judge-gateway` 已实现、可编译和进行协议测试，**没有启动 Judge0、没有运行候选代码、没有完成隔离验收**。不得把协议测试描述为真正代码执行通过；业务 `JUDGE_URL` 应继续留空，直到下列实际部署验收完成。

业务 Go 仍只有 `cmd/api` 入口。`cmd/judge-gateway` 是专用执行基础设施的固定协议转换器，不启动 CareerLab 业务模块、不连接业务 MySQL、不调用宿主 `go run`/`node`。它以服务端 Bearer token 接受 `/v1/executions`，核对固定原创题、运行时、驱动、代码哈希、样例/正式测试版本和每项资源上限。只支持原创 `original-missing-integer/problem-v1`，不声称 Hot 100 已接入。

网关只把单次输入及候选代码发送给 Judge0；期望答案、完整测试集和比较器保留在可信网关。候选代码通过 Judge0 的隔离设施执行。网络被请求和部署配置双重禁止；CPU、墙钟、内存、进程、文件和输出均受限。当前 `max_file_size` 取输出上限 4 KiB，比文件总上限更严格；**所选 Go 编译设施必须实际验证编译阶段与运行阶段限制是否可分离**，否则可能被严格文件限制阻断，不能为了演示通过就放松限制。编译/执行资源策略变更需要新协议版本与重新验收。

每个测试的 stdout 仅在网关做 JSON 整数比较。正式浏览器/Agent 接口永远只获得状态、通过数量、耗时/内存和结果哈希，不含隐藏输入、答案、stdout、stderr、编译原文。网关不请求 stderr/compile_output，日志不记录代码与响应正文。网关 Redis 使用 AOF `appendfsync always` 保存受理 token 与幂等映射；同一 attempt 不同载荷冲突。一个有界 worker 逐项提交，保存外部 token 后才轮询；进程若在提交响应写回前退出，将不确定任务标为 SYSTEM_ERROR，交由业务生成新 attempt，避免自动重复执行。终态清空网关记录中的代码/驱动/测试；Redis AOF/备份保留、重写与销毁仍由执行环境运维策略负责。

部署流程：

1. 使用没有业务数据、业务密钥与宿主共享目录的独立 Linux VM/节点。只给业务服务开放经过 TLS 反向代理的网关端点；Judge0、Redis 与执行元数据数据库不向业务网络/公网发布。
2. 审查 Judge0/isolate 及其运行时版本、安全公告与宿主配置。填写三个 `.env.example` 的本机副本；所有镜像都应固定 digest。Judge0 依赖的 PostgreSQL 只用于第三方执行元数据；CareerLab 应用数据库依旧是 MySQL。此模板未证明所选版本组合兼容。
3. 用 `docker compose --env-file images.env --profile isolated-node-reviewed config` 审查最终配置。Compose 没有默认可启动镜像；worker 的 `privileged` 是 Judge0/isolate 初始化要求，因此 VM 才是必须验证的边界，不能把容器名当作隔离证明。候选 sandbox 不得获得业务目录、DB/model token 或 Docker 管理接口。
4. 在该节点审查后启动 Compose。读取实际 `/languages` 的 ID/完整名字，填入 gateway.env；业务和网关配置同一冻结 runtime label。网关启动会核对实际语言名字，不能伪造版本。
5. 分别实际提交 Go/JS 正确解、错解、语法错误、异常、死循环、内存/进程/文件/输出膨胀、读宿主文件、访问内网/公网、打印输入等用例。检查资源回收、网络拒绝、隐藏输出隔离、容器/VM边界和日志。再验证中断、重启、重复提交、晚到结果与业务报告所选 attempt 固定。
6. 隔离与业务真实闭环都通过后，才配置业务 `JUDGE_URL`、`JUDGE_TOKEN`、`JUDGE_GO_RUNTIME` 与 `JUDGE_JS_RUNTIME`。此仓库不能代替该部署的安全审核记录。

可在当前机器执行 `node scripts/judge-isolation-preflight.mjs`。它会逐项检查 Compose 静态安全约束、样例密钥占位符，并运行 `go test ./internal/judgegateway -count=1` 与 `go vet ./internal/judgegateway`，将证据写入 `docs/judge-isolation-preflight.json`。如果 Docker daemon 不可用，结果会是 `blocked_external`，而不是通过。此脚本不启动 Compose，也不执行候选代码。

其中 httptest 明确为 Judge0 HTTP 协议替身，只验证固定驱动、资源字段、比较和隐藏输出边界。实际执行验收仍须在前述独立 Linux VM/节点运行：正确解、错解、编译/运行错误、死循环、内存/进程/文件/输出上限、宿主文件读取和网络访问攻击，并检查重启、重复受理、回执和日志。通过后应把逐场景结果、镜像摘要、内核/隔离配置、运行时 ID/名称及审查人记录归档，再配置业务 `JUDGE_URL`。

网关启动配置会拒绝远程明文 HTTP Judge0 地址、URL 内嵌凭据、查询参数和片段；只有 loopback 测试端点或隔离 Compose 内的 `judge0-server` 可使用 HTTP。部署文件也为特权 worker 限制总内存、CPU 和 PID 数量；这些容器级上限不能替代在隔离 VM 上的逃逸与拒网实测。
