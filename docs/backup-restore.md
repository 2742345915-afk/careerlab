# MySQL 备份与隔离恢复

`pnpm test` 会运行恢复工具的参数、manifest、散列及 dry-run 测试。执行 MySQL 备份：

```powershell
node scripts/backup-careerlab.mjs
```

默认输出目录为 `.data/backups/`，也可传 `--output-dir <path>`。备份生成 SQL 文件和 JSON manifest。`mysqldump` 直接流式写入文件，manifest 记录文件大小和 SHA-256；Redis 配额、缓存和租约属于可重建状态，不纳入业务备份。

SQL dump 含有用户资料和其他业务数据，当前工具不做静态加密。`.gitignore` 仅避免它进入常规 Git 跟踪，不提供文件系统访问控制或加密；备份应放在受限位置，并在复制到其他介质前单独加密。不要把真实 dump 放进源码包、聊天记录或公开仓库。

先做只读 dry-run：

```powershell
node scripts/restore-careerlab.mjs --manifest .data/backups/<manifest>.json --target-database careerlab_restore_test
```

dry-run 验证同目录 dump 文件、manifest 字节数和 SHA-256，并拒绝源库名或无 `_restore`/`_test` 后缀的目标。只有需要实际恢复时，才在私密 `.env` 中临时配置专用 `MYSQL_RESTORE_DSN`；该账号须能在指定 MySQL 实例创建数据库。再对从未存在过的随机隔离目标执行：

```powershell
node scripts/restore-careerlab.mjs --manifest .data/backups/<manifest>.json --target-database careerlab_restore_<random>_test --apply
```

恢复不会覆盖已有数据库，也不会读取 dump 中的原库名。失败时新目标可能只有部分表；不要重复使用该库名。生产恢复仍需 DBA 先验证权限与隔离、在独立实例演练，并在开放用户访问前重放撤权/删除墓碑。已在独立的本机隔离 MySQL 实例完成一次 dry-run/apply 演练，源库和恢复库的47张表、行数及3条合成探针记录一致；该项证据记录在 `docs/live-backup-restore-acceptance.json`，不代表生产权限、灾难恢复或保留期治理已经验收。

本工具没有定时任务、备份加密、离机复制、MySQL 主密钥托管或删除墓碑回放实现。保留期清理工具已实现，但周期调度和失败监控仍需在受控主机配置，不能作为公开试点的完整备份治理证明。

## 备份保留期

`scripts/prune-backups.mjs` 默认按30天保留期检查 `.data/backups/`，第一次只输出可清理清单，不会删除文件：

```powershell
node scripts/prune-backups.mjs
```

确认清单后，才显式加 `--apply` 执行删除；可用 `--retention-days 30` 调整期限或 `--backup-dir <path>` 指定目录。工具只处理可解析的本项目 manifest 与其同目录 SQL，逐个校验普通文件、大小和 SHA-256；损坏、不完整或无法验证的备份会保留并报告。自动周期调度应在受控主机上单独配置，并监控失败状态。此工具不加密备份，也不能在恢复旧备份后重放其创建时间之后发生的删除/撤权墓碑；该恢复治理仍未完成。
