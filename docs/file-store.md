# 私人原文件存储与接口

依据原文p.12–13“原文与解析文本保留关联”、p.27 FileStore和p.38删除边界。此次使用MySQL的`MEDIUMBLOB`保存原始字节；不写本机JSON、公开文件目录或永久下载URL。用户修正的文本仍保存在独立`resume_versions`，文件元数据保存绑定时的`resumeTextHash`，文件内容不自动作为模型输入。原文件的SHA256由Go计算，不能据此声称简历或经历真实。

新增迁移`000009_document_files`，模块为`server/internal/modules/documentfile`，进程内边界为`documentfile.Store`。Gin在现有业务进程组装该模块，没有独立第二个业务服务。运行前由配置的迁移账号执行迁移；应用账号只需既有DML权限。10MiB上传需要MySQL允许至少相应的`max_allowed_packet`，当前不提供分块、断点上传、OCR或对象存储适配器。

| 方法与路径（根`/api/v1`） | 请求与结果 |
|---|---|
| `POST /resumes/{id}/file` | JSON `{requestId,filename,base64,sha256?}`，`Content-Type: application/json`。`id`是已经保存的本人资料版本。新附件201，精确同请求重放200，响应`{file: Metadata,replayed: boolean}`。 |
| `GET /resumes/{id}/file` | 本人元数据。没有原文件、源已删除或非本人均404。 |
| `GET /resumes/{id}/file/content` | 本人原字节，`application/octet-stream`及`Content-Disposition: attachment`。始终`no-store`、`nosniff`和CSP sandbox，不在页面中作为HTML预览。 |
| `DELETE /resumes/{id}/file` | 删除本版本原文件，保留独立的用户修正文本。返回`{status:"DELETED",accessRevoked:true,onlineFileCleared:true}`；已删除附件可重复确认，无附件404。 |

全部接口从已验证Cookie解析owner，并受现有Origin/跨站检查。后台普通capability、BFF内部服务token和前端传入的userId都不能代替资料本人；请求中的未知字段拒绝。读取每次重新检查账号有效、源版本归属和未删除状态，不依赖持久URL或缓存授权。

上传单文件1字节至10MiB，JSON请求最多14MiB；仅UTF-8 TXT/MD和PDF头可识别的原文件。拒绝路径、控制字符、未知扩展、无效base64、可选SHA256不匹配和类型伪装。PDF头检查仅是存储入口的类型检查，解析仍使用独立的有界提取进程；存储成功不表示解析成功、安全认证或OCR成功。每个应用实例最多两个文件上传同时解码、四个原文件同时下载；下载前重新核对字节数与SHA256。每账号现存原文件合计最多100MiB。超限413，忙碌429，版本/幂等冲突409，未登录401，依赖不可用503；错误使用现有`{error:{code,message}}`结构。

元数据示例（仅结构，不是真实用户文件）：

```json
{
  "id": "file_example",
  "resumeVersionId": "resume_example",
  "filename": "本人资料.txt",
  "mediaType": "text/plain",
  "sha256": "原始字节的64位十六进制SHA256",
  "resumeTextHash": "绑定时资料文本的64位十六进制SHA256",
  "bytes": 128,
  "status": "STORED",
  "createdAt": "2030-01-01T00:00:00Z"
}
```

上传示例：

```json
{
  "requestId": "original-upload-request-0001",
  "filename": "本人资料.txt",
  "base64": "bXkgb3JpZ2luYWwgdGV4dA=="
}
```

同一资料版本最多一个不可变原文件。同requestId、规范文件名、原字节摘要和文本版本摘要一致才可重放；换文件、换请求或复用仍保留的请求到另一版本都409。修改原文件需建立新资料版本。删除后清除请求元数据并保留无正文墓碑，不能向该版本重新补写原文件。

UI保存文本版本与上传原文件是两个明确的操作。若文件上传失败，文本版本已经保存；应明确显示附件失败并重试同版本/同requestId，不能重新建立一份文本版本或把失败显示成附件已保存。文件可以和修正文不同，不能因此伪造文件原文或静默覆盖修正结果。

删除源资料时，`writeSourceInvalidations`在同一MySQL事务清除BLOB、文件名、媒体类型、原文件hash、文本hash及请求元数据；删除账号同事务清除本人全部原文件及存储锁行。撤销模型处理授权只阻止模型处理，不删除用户仍保留的原文件。新上传/读取先取得和源/账号删除一致的共享屏障；已经提交的删除阻止迟到写入及后续读取。删除不承诺追回已经获准下载到用户设备的副本，也不宣称备份保留期或恢复回放已验收。

测试入口：`go test ./internal/modules/documentfile`与`go test ./internal/app -run TestMySQLActualSourceAndAccountDeletionEraseOriginalFiles`。实际MySQL测试必须提供独立`*_test`或`*_acceptance`环境；缺配置skip不能记成通过。覆盖范围和本次实际执行结果由最终`docs/verification.md`记录，不以存在测试源码代替通过证据。
