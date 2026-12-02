# OpenAPI 类型门禁

`contracts/public-api.openapi.yaml` 是 HTTP 路由和 DTO 字段的结构来源。运行 `pnpm contract:generate` 会用仓库锁定的 `openapi-typescript` 版本生成 `packages/api-client/src/generated/public-api.d.ts`；生成文件提交到源码包，并从 `@careerlab/api-client` 纯类型导出 `paths`、`operations`、`components` 和 `webhooks`。

`pnpm contract:check` 先用 `openapi-typescript --check` 检查生成文件没有落后于契约，再运行 `server/cmd/openapi-gate`。后者检查本地 `$ref`、operationId 唯一性、每个 operation 的 `x-source-file`、路径参数声明和当前路由/传输标记。门禁不执行 HTTP 请求，也不证明处理器的跨字段业务规则、权限、幂等、模型质量或生成客户端行为；OpenAPI 中标为 `PartialObject` 或 `x-schema-status: dto-fields` 的响应仍需运行时测试。
