> **存档说明**：本文件为「R5 SDK / CLI / Runbook / 业务完整性红队（子代理 adv-clients）」提交的原始报告全文，未删改其正文，作为审计证据留档。
> 主代理交叉复核后确认的结论、归并去重结果，以及对本报告中个别措辞/过期日志的修正，**一律以主裁决报告 `../api-v1-adversarial-review.md` 为准**。

---

# Torchwood API v1 终稿对抗性红队审查报告（客户端生态与“业务范围 100% 保留”）

- 审查对象：
  - `docs/design/api-v1-cross-review.md`（以下简称“终稿 md”，共 1290 行）
  - `docs/design/api-v1-target-contract.json`（以下简称“契约 JSON”，183 RPC / 24 Service）
- 审查标尺：
  1. 内测阶段允许不向后兼容、允许重设计 API/RPC；因此“改路径、改包名、字段改名”本身不定罪。
  2. **现有业务范围必须 100% 保留**：凡以“收敛/简化/平移”为名砍掉登录方式、合并变窄权限、让原合法操作做不了、截断查询/过滤/分页能力、破坏 Runbook 与后台任务闭环的，一律重点打击。
- 纪律遵守：仓库全程只读（未修改任何仓库文件）；所有审计脚本、Go 复现程序均位于 `C:/Users/1234/AppData/Local/Temp/adv_clients_work/`；Python 脚本无无界 `while` 循环。数字均经脚本实测统计，Go 线格式/路由行为用本仓真实依赖实测复现。

---

## 0. 总体结论

**业务范围没有做到 100% 保留。**

虽然 265 个源 RPC 在契约 JSON 的 `sources` 集合上做到了 **0 遗漏、0 重复、0 未知**（51 个多源合并目标吸收 133 个源引用，132 个单源目标各 1 个），外层 policy 也基本是源 policy DNF 的合法 OR 并集，但“RPC 名字还在 / sources 列上了”不等于“业务还能做”。本报告实证出多处直接砍业务或锁死合法调用的断点，最致命的几处是：

1. 自助改密唯一入口 `UpdateUserPassword` 外层 policy 不含 `principal_kind(user)`，源请求无 `old_password`、源 usecase 首行 `RequireServerPrincipal` 且撤销全部会话——Q-17 宣称的“本人带 `old_password` 自助改密”在外层 authz 与 usecase 双重被拦。
2. 契约 JSON 的 `request_notes` 没有同步终稿 §4.1.1 的 8 项拆回与 Q-03/Q-04/Q-17/Q-19 拍板：匿名 `CompleteChallenge` 仍写 `oauth_link` 分支、`InvokeFunction` 仍写 `user_id` 模拟他人、`UpdateUser` 仍列 `email`、`ListGroups` 写成“只看所在组”（Q-19 推荐 A 是保留全项目可见）。而 §7 阶段 3 明令按 JSON 生成 proto 并只校验 policy 文本等价，不校验请求字段。
3. `InvokeJSON` 输出强制切 snake_case 会静默打碎 Runbook 引擎 7 处 camelCase 响应键读取与分页（现有 fake 单测硬编码 camelCase，门禁全绿但生产失败）。
4. 15 条裸 HTTP 路由强绑“与对应 gRPC 相同的 policy 指针”，示例中的 Storage 下载绑到 `StorageService.GetFile`（不含 `principal_kind(user)` 与 anonymous），一旦外层 `authz.HTTPMiddleware` 先生效，匿名公开 bucket 下载、file token 下载、端用户下载全部 403。
5. 全局/项目迁移基线统一重编号为 `000001_baseline` 并删除 30 个 `down.sql`：存量库全局版本停在 12、项目版本最高 29，golang-migrate 不会倒退重跑，项目 migrator 按 `MAX(version)` 跳过 1；启动自检要求版本等于基线版本形成死锁。阶段 2 只测全新库 `docker:purge && db:migrate`。
6. CLI 去 `--dsn` 只覆盖了 4 个直连 DB 命令，其余 **132 个非测试 RPC 方法常量（133 处 `call(g, env, ...)`）** 全部要换包路径、其中 **38 个目标方法名改名** 且大量请求 body 结构改变，却完全没排进 §7 批次 4 的 CLI 工作项；CLI 测试只测 `buildXxxReq` 纯函数，测不到真实 RPC 分发。

**严重度统计**：Blocker 5 条，High 17 条，Medium 8 条，Low 3 条（另有合并疑点总表逐项列出 51 个多源合并组的风险等级）。

---

## 1. 机器可核对审计结果（真实脚本统计）

### 1.1 RPC 集合与 policy 并集审计

脚本：`adv_clients_work/audit_proto.py`、`single_audit.py`（解析 41 个 proto 文件，处理字符串内 `https://` 防误删注释，按源 DNF 组间 OR / 组内 AND 比对）。

- 源 proto RPC 总数（`torchwood.client.v1` + `torchwood.server.v1` + `torchwood.console.v1`）：**265**。
- 契约 JSON 目标 RPC：**183**；`sources` 引用总数：**265**（51 个多源目标 133 条引用 + 132 个单源目标 132 条引用）。
- 将 JSON 短前缀 `client.X.Y` 展开为 `torchwood.client.v1.X.Y` 后对照：**遗漏 0、未知 0、重复 0**。
- 契约 JSON 字段结构实测：每项只有 `service, name, http_method, http_path, method_spec_text, policy_compact, request_notes, sources, change_note`。统计全部 183 项：
  - 含 `metadata` 的 `method_spec_text`：**0 项**；
  - 含 `exposure` 的 `method_spec_text`：**0 项**；
  - 结构化 `body` / `additional_bindings` / `request_type` / `response_type` / `label` 字段：**0 项（字段不存在）**。
- 外层 policy DNF 对比：除 `StartChallenge`（外层 `anonymous`，子策略靠 `branchDecider`）及 RuntimeVariables 4 个单源读 scope 由 `runtime_vars:*` 改名 `runtime_variables:*`（有 §4.3.4 存量 API Key scope SQL 迁移配套）外，多源合并目标外层 policy 均为各源 DNF 的 OR 超集，**未发现直接把某个源原有的合法 role/scope 分支从外层 policy 中删掉的合并项**。
- HTTP 注解统计：源 proto 中仅 **2 个**非 `"*"` 非空 `body`（均为 `body: "query"`：`ListDocuments` 与 `CountDocuments` 的 POST 绑定），共 **5 个** `additional_bindings`，写方法省略 `body` 的仅 3 个。契约 JSON 完全没有表达 `body` 与 `additional_bindings`，导致 §1 合并后只保留单一 GET/POST 模板时静默丢失绑定（见 H-02）。

### 1.2 路由吞噬实测（未在 183 主表攻破，但攻破 §6.2.2 新路由）

- 用本仓真实 `google.golang.org/grpc-gateway/v2/runtime.NewServeMux()` 测 183 条目标 HTTP 路由 + 15 条现有裸路由 + 3 条新运维 `HandlePath` 路由（`:export`/`:import`/`:repair-schema`）共 **201 条路由 × 50 次随机注册顺序**，实体 probe **0 错配、0 `:verb` 后缀被路径参数吞掉**。
  - `GET /v1/api-keys:whoami`（2 段）与 `GET /v1/api-keys/{id}`（3 段）不互抢。
  - `POST /v1/projects/{id}:export` 等 `HandlePath` 自定义 verb 正常分发，且回调 `pathParams["id"]` 正确传值。
- **例外（H-06）**：§6.2.2 新增的第 4 层工具 Schema 路由 `/.well-known/torchwood/tools/{service}.{method}/schema` 在同一 URL 段写两个变量，真实 `HandlePath` 注册直接返回解析错误（见 `adv_clients_work/handle_err.go` 输出）。

---

## 2. Blocker（阻断级缺陷）

### BL-01 自助改密唯一入口 `UsersService.UpdateUserPassword` 被 policy、请求类型、usecase 三重锁死，自助改密业务 100% 丢失
- **严重度**：Blocker
- **证据级别**：【源码实证】
- **终稿主张**：
  - Q-17 选 A（终稿 md:1258）：“`UpdateUserPassword` 唯一改密入口，`UpdateUser` 剥离自助密码/直改邮箱……本人必填 `old_password` 并注明撤销会话、管理端免填”；§4.4.1（终稿 md:691-703）定义 `UpdateUserPassword` 为自助/管理统一改密入口。
  - §4.1.1（终稿 md:294 附近）与 §4.4.1 声称撤销“其他会话”以保留当前会话。
- **反证**：
  1. 源自助改密唯一入口是 `client.AccountService.UpdateAccount` 的 `password`/`old_password`（`proto/client/v1/account.proto` `UpdateAccountRequest`）。目标 `UpdateUser` 按 Q-17 移除密码字段后，自助改密被全部压到 `UpdateUserPassword`。
  2. 契约 JSON `UsersService.UpdateUserPassword` 的 `sources` **只有** `["server.UsersService.UpdateUserPassword"]`（不含任何 client 改密源）；`policy_compact` 为 **`admin_role(member, admin, owner) OR scope(users:write)`**，**没有 `principal_kind(user)`**。普通用户 JWT 在外层 Authz 即被 403，根本进不了 handler。
  3. 源 proto `proto/server/v1/users.proto:137-151`：HTTP 是 `patch`（目标改成 `put`，`change_note` 却写“单源路径/字段平移”）；`returns (User)`（不是 notes 写的 `Empty`）；`UpdateUserPasswordRequest`（:252-255）只有 `{ string id = 1; string password = 2; }`，**没有 `old_password`**。
  4. 源 usecase `internal/app/server/users.go:263-287`：首行 `if err := appshared.RequireServerPrincipal(ctx); err != nil`（:264）直接拒绝端用户；末尾调用 `DeleteSessionsByUser(ctx, projectID, userID)`（:287）撤销**该用户全部会话（含当前会话）**，不是“撤销其他会话”。而目标 JSON `request_notes` 写 `{old_password?（本人改必填，管理员改免填）, new_password} → Empty`。
- **受影响场景**：任何普通终端用户在 App/前端修改自己的登录密码：外层 403；若只放开外层 policy 而不改 usecase，仍被 `RequireServerPrincipal` 拒绝；若连 usecase 也放宽，又会把当前登录会话一起踢掉且没有 `old_password` 校验字段可验旧密码。
- **最小修复建议**：将 `UpdateUserPassword` 纳入 `laneSpec` 显式支持 user lane（policy 增加 `principal_kind(user)` 分支），请求消息显式定义 `old_password`（本人 lane 必填并校验、`string password` 或统一 `new_password`），handler 在 user lane 走源 client 自助改密逻辑（验证旧密码 + 保留当前 session、撤销其他 session，或明确声明全撤销由客户端重新登录），返回类型统一 `Empty` 并同步 §4.2、§4.4.1 与 JSON。

### BL-02 契约 JSON `request_notes` 未同步 8 项拆回与 Q 拍板，按 §7 阶段 3 照 JSON 生成会把已否决的匿名 OAuth 绑定、`user_id` 冒充他人写回请求；且阶段 3 门禁不校验请求字段
- **严重度**：Blocker
- **证据级别**：【源码实证】
- **终稿主张**：
  - §7 阶段 3（终稿 md:1221）：“按本文件 §4.2 和 `api-v1-target-contract.json` **脚本生成** `proto/api/v1/*.proto`……手写补齐 Request/Response 消息字段”；阶段 3 门禁只断言“生成的 policy 与 JSON 的 `method_spec_text` 逐项 `prototext` 等价”，**没有任何 request/response 字段与源或拆回结论等价的校验**。
  - §4.1.1 8 项拆回（:289-296）、Q-02（:1236）、Q-03（:1237）、Q-04 选 B（:1255）、Q-17 选 A（:1258）、Q-19 推荐 A（:1260）。
- **反证**（契约 JSON 原文与终稿明文直接打架）：
  1. **`CompleteChallenge` 重新引入匿名 OAuth 绑定（拆回 #2 被 JSON 撤销）**：§4.1.1 #2（:290）与 Q-02（:1236）明确 `oauth_link` 拆给 `LinkOAuthIdentity`（`principal_kind(user)`），`CompleteChallenge` 是纯 `anonymous` 前 3 个 `secret` 自证分支。但 JSON `CompleteChallenge` 的 `request_notes` 仍写 **“oneof payload（4 分支）: email_verify / password_reset / email_change_confirm / `oauth_link{provider,code,state}`”**，且 `oauth_link` 根本不在 `CompleteChallenge.sources`（3 个源）里。若 handler 按匿名分支实现 OAuth code 换绑定，等于未登录即可把第三方身份绑到指定 `user_id`/state，重新打开拆回 #2 专门堵掉的账号接管面。
  2. **`InvokeFunction` 仍带 `user_id` 模拟用户（拆回 #4 被 JSON 撤销）**：§4.1.1 #4（:292）加粗明令 **“严禁原稿臆造的 `user_id` 模拟他人字段”**，JSON `InvokeFunction.request_notes` 却仍写 `调用载荷/方法/headers（管理调用可带 user_id 模拟用户）`，且 `policy` 是 `principal_kind(user)`（普通用户 lane）。一旦实现者按 notes 实现 `user_id` 模拟，普通用户可冒充他人执行函数；同时 notes 还漏了源请求真实的防重字段 `idempotency_key`（`proto/client/v1/functions.proto` `InvokeFunctionRequest` 仅 `function_id, data, idempotency_key`，根本没有 `方法/headers`）。
  3. **`UpdateMembership` 未按拆回 #5 收敛为只收 `roles`**：§4.1.1 #5（:293）明确 `UpdateMembership` 只收 `roles`、`UpdateMembershipStatus` 请求不存在 `roles`；但 JSON `UpdateMembership.request_notes` 写 `{optional roles, optional status}（吸收 UpdateMembershipStatus 与 UpdateMembership）`，与并存的新 RPC `UpdateMembershipStatus` 职责重叠冲突。
  4. **Q-17 剥离 `email` 与 JSON 冲突**：Q-17 选 A（:1258）明写 `UpdateUser` 移除直改 `email`，JSON `UpdateUser.request_notes` 仍列 `optional ... email`。
  5. **Q-04 选 B 的 `email_change` 第 8 分支在 JSON 缺失**：Q-04 选 B（:1255）与 §4.4.1（:699）规定 `StartChallenge` 增加第 8 个需登录分支 `email_change`（子策略 `principal_kind(user)`），JSON `StartChallenge.request_notes` 仍写 7 分支且无 `email_change` 的 `branchPolicies` 来源字段（且全部 183 项 JSON 无 `metadata` 字段，`authz_mode: "branch"` 若按 JSON 脚本填充会丢）。
  6. **Q-19 推荐 A 与 `ListGroups` notes 冲突**：Q-19（:1260）推荐 A“保留源登录用户可 ListGroups/GetGroup/ListMemberships 行为”，源 `ListGroups` 实现返回项目全部组（`internal/app/server/groups.go:136-150` 直接 `groupsRepo.List(ctx, projectID)` 不按成员过滤）。JSON `ListGroups.request_notes` 却写“普通用户自动只看所在组”（这是 Q-19 的备选 B 口径）。若按 notes 实现，普通用户将无法通过 `ListGroups` 浏览/发现未加入的公开组去申请加入——**组发现业务被悄悄砍窄**。
  7. **Q-03 禁新能力与 `UpdateGroup` 冲突**：Q-03 选 B（:1237）明令“不引入超出源 265 的新能力；更正备注”，JSON `UpdateGroup` `change_note` 仍写 `【能力补齐】…开放 optional name 更新（源 proto 未提供改组名入口）` 且保留 `name` 字段。
  8. **8 项拆回本身的其余 6 项核验**：拆回理由与代码一致性总体成立（见 §7 表），但 `VerifyToken` 的 JSON 内部也自相矛盾：`request_notes` 仍写 `{token?}…不传则自省当前凭证（替代 WhoAmI） → PrincipalInfo`，同项 `change_note` 却写 `token required -> VerifyTokenResponse`（源 `VerifyToken` 请求 token 必填、返回 `VerifyTokenResponse`；`WhoAmI` 已拆到 `APIKeysService`）。
- **受影响场景**：实施者按 §7 阶段 3 用脚本+LLM 依据 JSON 生成 183 个消息体时，会把文档正文明确否决的高危分支与字段重新写进 proto；由于阶段 3 门禁只比对 policy prototext，所有上述错误消息字段可一路绿灯合入主干并在阶段 4 固化到 handler。
- **最小修复建议**：以 `tw_proto_dump.json` + 8 项拆回 + Q 拍板为唯一真源，脚本重生成并清洗 `request_notes`/`change_note`（消除一切自由文本与结构化字段不一致）；给 JSON 增加结构化 `request_fields`/`response_type`/`body`/`additional_bindings`/`metadata`/`label`/`exposure` 字段；阶段 3 门禁增加 request/response 字段集合与 `laneSpec` 白名单、拆回禁用字段（如 `CompleteChallenge` 不得含 `oauth_link`、`InvokeFunction` 不得含 `user_id`、`UpdateMembership` 不得含 `status`）的机器断言。

### BL-03 15 条裸 HTTP 路由强绑“同名 gRPC policy 指针”，示例中的 Storage 下载绑定会掐死匿名公开下载、file token 下载与端用户下载
- **严重度**：Blocker
- **证据级别**：【源码实证】
- **终稿主张**：§4.3.5（终稿 md:685）与 Q-21（:1249）：“为每条裸路由显式声明 `KindHTTP` `policy.Operation`（…`Policy` 指针指向与对应 gRPC 方法**同一个 `*policy.Policy`**——**例如 Storage 文件下载裸路由直接引用统一 `StorageService.GetFile` 的 policy 指针**）……用 `authz.HTTPMiddleware(decider, op, opts)` 包装”。
- **反证**：
  1. 契约 JSON `StorageService.GetFile` 的 policy 是 `principal_kind(admin) OR scope(storage:read) OR resource(storage:read)`，路径 `GET /v1/storage/buckets/{bucket_id}/files/{file_id}`；`StorageService.CreateFile` policy 为 `admin_role(member, admin, owner) OR scope(storage:write) OR resource(storage:write)`，两者都**不含 `principal_kind(user)` 也不含 `anonymous`**。
  2. 源 Storage gRPC `GetFile`（`proto/server/v1/storage.proto:196`）只是元数据接口；真正的二进制下载/预览在 `internal/api/serverhttp/file_handler.go:131-133`（`/download`、`/view`、`/preview` 三条裸路由都进 `h.download`），其 `resolveReadContext`（`file_handler.go:544`）明确支持三类合法读取：
     - 已认证主体（`httpAuth.authorize` 在 `internal/api/serverhttp/auth.go:48` 对 EndUser 凭证直接放行，然后交给 RLS/ACL）；
     - 无登录态但带 `?token=` 或 `X-File-Token` 的 **匿名 file token 下载**；
     - 无登录态但带 `?project=` 且 bucket `public=true` 的 **匿名公开下载**。
  3. 若按终稿在外层统一包 `authz.HTTPMiddleware` 并挂 `GetFile` 的 policy，匿名无 token 请求（公开 bucket 读）和带 file token 但无 user/admin 主体的请求会在进入 `h.download`/`resolveReadContext` **之前**被 `authz.HTTPMiddleware` 直接 401/403；普通端用户（`principal_kind(user)`）同样不在 `GetFile` policy 白名单内，下载私有文件也会 403。同理，multipart/chunk 上传若强绑 `CreateFile` policy，也会把原 server 面 `principal_kind(user)` 或 bucket ACL 允许的上传者挡在门外（需按具体源路由权限逐一核对，不能用元数据 RPC policy 代替文件流策略）。
- **受影响场景**：App 内嵌图片预览、公开站点静态资源/附件下载、通过分享 token 下载文件、终端用户上传/下载自己的文件，在 Q-21 上线后全部 401/403；而支付回调已单独注明 `anonymous` + 渠道验签，恰好反证作者意识到了 policy 差异，却把 Storage 下载错误地归到了 `GetFile`。
- **最小修复建议**：裸路由的 `KindHTTP` policy 必须按**源裸 handler 的真实允许集合**定义（例如下载/预览路由外层 `anonymous` 或 `OptionalPublic` 放行到 handler，由 `resolveReadContext` 内部完成 file-token / public bucket / RLS-ACL 三重判定；上传路由 policy 显式包含源允许的主体类型与 scope），并在 Q-21 中删掉“直接引用 `StorageService.GetFile` policy 指针”的错误示例；为三类下载凭证各加一条端到端 HTTP 回归测试（含无凭证公开读、file token 读、EndUser 私有读）。

### BL-04 基线 squash 用 `000001_baseline` 且不重编号，存量库永久跳过基线并与启动版本自检死锁；30 个 down 删除后无升级/回滚路径说明
- **严重度**：Blocker
- **证据级别**：【源码实证】
- **终稿主张**：§5.1（终稿 md:771-772）：全局基线 `db/migrations/000001_baseline.up.sql`、项目基线 `000001_baseline.up.sql`；删除全部 30 个 `down.sql`；§5.6.3 启动自检要求迁移版本等于终态基线版本；阶段 2 门禁（:1220）只要求 `全新库 docker:purge && mise run db:migrate` 从零建库成功。
- **反证**：
  1. 实测当前迁移文件：全局 `db/migrations` 有 **12 个 up / 12 个 down**（最高 version **12**）；项目迁移模板目录有 **29 个 up / 18 个 down**（000001~000029，最高 version **29**，000012~000029 有 down）。所以“删 30 个 down”数字本身准确，但 squash 后新基线版本号是 **1**。
  2. **全局库**：golang-migrate `up` 只会应用版本号 `> 当前版本` 的迁移，存量库已在 version 12，绝不会回头执行 `000001_baseline`。结果：旧库上的表/列改名（如 `runtime_var_sets` → `runtime_variable_sets`）、去 `catalog_collections.physical_name`、去 `catalog_migrations`、scope 数据迁移全部不落库；而 §5.6.3 启动自检若要求版本等于基线 version=1，server 启动直接报错要求跑 `db:migrate`，而 `db:migrate` 无法把 12 变成 1。
  3. **项目库**：`internal/infra/projectschema/migrator.go:140-167` 从 `<schema>.schema_migrations` 查 `SELECT MAX(version)` 得 `applied`（:142），随后跳过所有 `f.version <= applied`（:152-154）。存量项目 schema 的 `applied` 普遍在 12~29 之间，`version=1` 的新基线**100% 被跳过**，改名列与新约束永远不执行。
  4. 终稿又在 §4.3.4 提到“终态基线之后的部署迁移”做 scope 修正——若基线之后还有增量迁移，基线本身就不该是终态版本；文档既未给出“存量库 → 新基线”的 `schema_migrations` 版本重写/数据回填 runbook，也未明文宣布“内测必须备份后销毁重建全部数据库（含 `public.runbook_steps`）”。
- **受影响场景**：任何非全新部署（现有内测环境、开发者本地已有数据的库、带测试项目的升级）在阶段 2 合并后启动失败或运行在缺列/旧表名的半迁移 schema 上；若运维被迫删库重建，`public.runbook_steps`（`db/migrations/000009_runbook_steps.up.sql`，FK `ON DELETE CASCADE` 关联 `projects`）及所有项目数据一并清空。
- **最小修复建议**：二选一并写进终稿：① **明确内测不兼容清库升级**——在 §5.1 与 §7 阶段 2 用醒目文字声明必须备份并执行 `docker:purge` 全量重建（列出会清空 `runbook_steps` 的后果，门禁增加存量库版本非 1 时给出明确报错文案而非死循环指引）；② 若要求保留存量数据，则提供一次性“存量库基线对齐脚本”（执行幂等 DDL 变更后把全局 `schema_migrations` 版本显式更新为基线版本、把各项目 `<schema>.schema_migrations` 重写为基线版本），并用“从 v12 全局 / v29 项目真实数据快照升级”的集成测试做阶段 2 门禁。

### BL-05 §7 阶段 3 让 `InvokeJSON` 提前切新包但新 handler 阶段 4 才上线；`Filter` oneof 重构跨批切断旧代码编译，阶段 3 门禁无 `go build ./...` 与 `test:sdk-go`
- **严重度**：Blocker
- **证据级别**：【源码实证】
- **终稿主张**：§7（终稿 md:1221）阶段 3 同一批内完成：生成 `torchwood.api.v1` proto、`FilterOp` 重构（把 `shared.v1.Filter` 23 臂 oneof 改掉）、`InvokeJSON` 默认包前缀切到 `torchwood.api.v1`、`protoc-gen-openapiv2` 下线切新 OAS；而 handler 切换在阶段 4（:1222），删除旧 proto 在阶段 5（:1223）。阶段 3 门禁（:1221）只有 `buf lint/build`、policy `prototext` 等价、路由 `Pattern.Match` 与 OpenAPI 断言。
- **反证**：
  1. **`InvokeJSON` 时间线倒挂**：`InvokeJSON` 走 9060 gRPC `conn.Invoke`（终稿 :1025、:680-681 自证），把默认前缀切到 `torchwood.api.v1` 后，CLI 普通命令（全部经 `InvokeJSON`）和 Runbook 会立刻请求 `/torchwood.api.v1.*`；但服务端新包 handler 与注册在阶段 4 才合并上线，阶段 3 启动 server 后 CLI 调任何已切方法都会收到 `codes.Unimplemented`。
  2. **`shared.v1.Filter` 原地重构波及旧 proto 与独立 module**：源 `shared.v1.Query` 引用 `Filter`（`proto/shared/v1/query.proto`），旧 `client/server` proto 与 `servergrpc` 适配层在阶段 5 才删，却在阶段 3 就要承受 `Filter` 从 23 臂 oneof 改为 `FilterOp` + `repeated google.protobuf.Value` 的不兼容结构变更。`sdk/go` 是**独立 Go module**（`sdk/go/go.mod` 独立声明并 `replace genproto => ../../genproto`），`sdk/go/query` 与 `sdk/go/server` 手写代码大量构造/读取 `Filter` oneof 字段；根目录 `go build ./...` **根本不会遍历独立 `sdk/go` module**，仓库有专门的 `mise run test:sdk-go` 任务。阶段 3 门禁既没有根 `go build ./...`，也没有 `GOWORK=off` / `go test` 编译 `sdk/go`，极容易主干合入即编译断裂而门禁全绿。
- **受影响场景**：按 §7 分批开 PR 合并的团队，在阶段 3 PR 合并后出现 `server`/`sdk/go`/CLI 编译失败，或 server 能启动但 CLI/Runbook 所有 RPC 报 `Unimplemented` 的“假死主干”。
- **最小修复建议**：① `Filter` 新模型放到新包或新消息名（如 `api.v1.FilterExpr`），不要原地改被旧 proto 引用的 `shared.v1.Filter`；若必须改 `shared.v1.Filter`，把旧 `servergrpc`/client handler 适配与 `sdk/go` 迁移同步提前到同一批。② `InvokeJSON` 的默认包切换放到阶段 4“handler 已注册新包”的同一原子提交里（或按方法解析 registry 中实际存在的 target descriptor 并在过渡期同时注册新旧 alias service）。③ 阶段 3 门禁强制加入根 `go build ./...`、`cd sdk/go && GOWORK=off go build ./... && go test ./...`（或 `mise run test:sdk-go`）与 server 启动后 CLI 冒烟调用。

---

## 3. High（高危业务/权限/兼容缺陷）

### H-01 `InvokeJSON` 输出强制改 snake_case 打碎 Runbook 7 处 camelCase 响应键读取与分页；fake 单测硬编码 camelCase 掩盖生产故障
- **严重度**：High
- **证据级别**：【实测复现】+【源码实证】
- **终稿主张**：§6.1.1 第 1 条（终稿 md:1024）：“`InvokeJSON` 显式设置与网关一致的 marshaler 选项输出 snake_case，消除 CLI/Runbook 一处 camelCase、一处 snake_case 的分裂”；§7 阶段 4 门禁（:1222）仅要求“Runbook 18 动词 up/down/dry-run/重入测试通过”。
- **反证**：
  1. 当前 `sdk/go/server/invoke.go:14-65` 的 `invokeMarshaler` 只设置了 `Multiline:true, Indent:"  "`，`UseProtoNames` 默认 false，故现网 `InvokeJSON` 输出 **camelCase**；而 `pkg/runbook` 引擎生产代码正是按 camelCase 解析响应：
     - `internal/pkg/runbook/runbook_reconcile.go:622`：`runbookGotBool(got, "documentSecurity")`（集合安全开关对账）；
     - `runbook_reconcile.go:647`：`runbookGotStr(got, "defaultValue")`（属性默认值对账）；
     - `runbook_reconcile.go:673`：`runbookGotStr(got, "distanceMetric")`（向量索引距离度量对账）；
     - `internal/pkg/runbook/runbook_reconcile_econ.go:70`：`runbookGotStr(meta, "nextPageToken")`（**所有 `listAllPages` 分页的下一页游标**）；
     - `runbook_reconcile_econ.go:131,132,143`：`"maxQuantity"`、`"expiresIn"`、`"uniquePerOwner"`（资产定义比较）。
  2. Go 实测（`adv_clients_work/invoke_case_check.go`）：同一消息用当前默认选项输出 `{"nextPageToken":"tok2", ...}`，改用 `UseProtoNames:true` 后键名变为 `next_page_token` 等 snake_case。`runbookGotStr` 对不存在的键返回空串/false：
     - `listAllPages` 读完第 1 页（页大小常量 `runbookListPageSize = 100`）就因读不到 `nextPageToken` 提前终止 → **超过 100 个 bucket / asset def 的项目**，`create_bucket` 同名冲突漏判、`delete_bucket`/`delete_asset_def` 在后续页的目标被误判“不存在 skip”造成 **Runbook 报告成功但资源未删**；
     - `defaultValue`、`documentSecurity`、`distanceMetric`、`maxQuantity` 等读到零值 → 明明线上与声明一致却报 **drift 冲突失败**，重入机制失效。
  3. **测试盲区**：`pkg/runbook` 的 fake caller 在测试代码里硬编码返回 `"nextPageToken"`、`"defaultValue"` 等 camelCase map。只改 `InvokeJSON` 而不改 fake 时，终稿阶段 4 门禁要求的“Runbook 18 动词测试”**仍然全绿**，生产接真 `InvokeJSON` 才炸。
- **受影响场景**：使用 Runbook 管理超过 100 个 bucket/资产定义的环境（分页截断、漏删假成功）；所有含 `default_value`、`document_security`、`distance_metric`、`max_quantity` 等字段的 Runbook up/dry-run 对账（误报 drift 卡死发布）。
- **最小修复建议**：把 Runbook 引擎所有 `runbookGot*` 响应键一次性改为 proto field name（snake_case），同步改 fake caller 键名使其与真实 `InvokeJSON` 输出同源（fake 直接调用 `protojson.MarshalOptions{UseProtoNames:true}` 序列化真实响应消息而非手写 map）；阶段 4 门禁增加一条“用真实 `InvokeJSON` marshaler 跑 `>100` 条分页 bucket 的 up/down 闭环”集成测试。

### H-02 `ListDocuments` 砍掉 POST `:list` 与 `:count` 绑定，GET query 无法表达嵌套 Filter，带过滤计数与复杂查询在 REST/OpenAPI 丢失
- **严重度**：High
- **证据级别**：【源码实证】
- **终稿主张**：§4.2 `ListDocuments`（契约 JSON 同）：只保留 `GET /v1/databases/{database_id}/collections/{collection_id}/documents`，`count_only=true` 承接 `CountDocuments`；§6.2 / F-13（终稿 md:205）规定生成器遇到非 `body:"*"` 的复杂映射**报错拒绝生成**，以此支撑“收敛到单 HTTP 注解”。
- **反证**：
  1. 源 proto `proto/client/v1/databases.proto` 的 `ListDocuments` 有 `additional_bindings` `post .../documents:list body:"query"`，`CountDocuments`（:276-284）有 `additional_bindings` `post .../documents:count body:"*"`。`CountDocumentsRequest` 注释（:276 起）明确写明 **“过滤走 query（GET 面仅支持无过滤计数）”**——这证明带过滤 count 在现有系统里本来就**必须走 POST**。
  2. 契约 JSON 每个 RPC 只有单一 `http_method`/`http_path`，无 `additional_bindings` 与 `body` 字段，4 个源 RPC（client/server `ListDocuments` + `CountDocuments`）合并后只剩 GET。`CountDocuments` 原本支持 `query` 参数表达过滤条件（源 `CountDocumentsRequest` 含 `query` 字段），改走 GET 后 query string 无法承载嵌套 `Filter`（`Filter` 含 `repeated Filter children` 的 AND/OR 树）。
  3. grpc-gateway v2.29 的 query parser（`runtime/query.go:143-146` 附近）对嵌套 message 明确报 `Only singular message fields are allowed`（不能递归展开 repeated message）。因此复杂过滤 List 与带过滤 Count 的 HTTP/OpenAPI 调用面被直接砍掉。F-13 用“拒绝生成非 `body:*` 映射”把引擎限制转嫁成业务裁剪，直接违背标尺 2。
  4. 此外目标 `ListDocuments` 的 `policy_compact` 改成了 `anonymous`（源 server `ListDocuments`/`CountDocuments` 是 `admin/scope/resource`），`GetDocument` 同样改为 `anonymous`。合并后 server 面原 API Key（scope `databases:read`）走同一入口，§5.3.1 需保证 API Key 的 `tw_app`+`keys` 角色 RLS 行为与原 server 读完全等价，否则还会出现 server API Key 查询结果集变化（见合并疑点表）。
- **受影响场景**：Web 前端直接通过 REST/OpenAPI（不走 Go gRPC SDK）做带 AND/OR 嵌套过滤的文档查询、带过滤条件的实时计数统计；OpenAPI 生成的 Agent 工具无法表达复杂过滤 count。
- **最小修复建议**：保留 `ListDocuments` 的 `post .../documents:list body:"query"`（或定义请求消息含 `shared.v1.Query` 的 `POST .../documents:query` 并允许 `additional_bindings`）与 `post .../documents:count body:"*"`（或在 `ListDocuments` 上显式加 POST body `"*"` 绑定），同步扩展契约 JSON 支持 `additional_bindings`/`body`，183 条路由计数门禁改成“≥183 且每条源绑定可映射”，F-13 对 `body:"query"` 做显式参数映射而非一刀切拒生成。

### H-03 Runbook `create_attribute` 遇 `deprecated` 改为报错，且 18 动词无 `retire_attribute`，标准 `up→down→up` 闭环必断
- **严重度**：High
- **证据级别**：【源码实证】
- **终稿主张**：§6.4（终稿 md:1186）动词 6：`create_attribute` 遇到 `deprecated` **“按源冲突报错提示先 restore 或 retire（与 §5.4 禁复用同名残留列一致）”**；而动词 7 `delete_attribute`（:1187）只软删（置 `deprecated`）。
- **反证**：
  1. 现有 Runbook 引擎 `ensureAttribute`（`internal/pkg/runbook/runbook_reconcile.go:1079`）在 `case "deprecated":`（:1114）明确实现**自动复活语义**：注释 `// 复活语义：配置相等才复活（D11），不等仍按 D6 fail 带 diff。`——若配置与线上 `deprecated` 属性相等则调 `restore_attribute` RPC 返回 `"restored"`，只有配置不等才报 drift fail。
  2. 终稿删除了 `retired` 状态（§5.4，属性只有 `active`/`deprecated`），`delete_attribute` 软删后属性永久以 `deprecated` 留在 catalog；而 18 个 Runbook 动词（:1181-1198）中**没有 `retire_attribute`**，普通用户 Runbook 流程根本无法物理清理该属性（只有平台管理员手工调 gRPC/CLI 才能 retire）。提示用户“先 restore 或 retire”对只有 YAML Runbook 的用户而言，restore 后仍然 `active` 同名冲突，退化成手工改 YAML 加 `restore_attribute` 再删掉的两步走。
  3. 结果：同一个合法 Runbook 执行 `up`（创建属性 A）→ `down`（软删 A 为 `deprecated`）→ 再 `up`，现有引擎自动 `restored` 成功，终稿规则 100% 报冲突失败。这也破坏 §7 阶段 4 门禁明文要求的“Runbook 18 动词 up/down/重入测试通过”（若测试断言 up→down→up 成功）。
- **受影响场景**：所有用 Runbook 做日常 schema 演进、回滚后重新上线属性列的团队（CI/CD 回滚后再次部署必失败）。
- **最小修复建议**：恢复源引擎 D11 语义——`create_attribute` 遇到同名 `deprecated` 且配置相等时自动调 `ApplySchemaChanges` 的 `restore_attribute` 复活（返回 `restored`），仅当配置不等时才报 drift fail 并提示人工处理；不要引导去 `retire`（Runbook 不暴露物理删列）。

### H-04 CLI 132 个 RPC 方法常量与请求体迁移未排入实施计划；CLI 测试只测 builder 纯函数，门禁测不出大面积 RPC 失效
- **严重度**：High
- **证据级别**：【源码实证】+ 脚本统计
- **终稿主张**：§7 阶段 4（终稿 md:1222）CLI 工作只列了“CLI `admin` 三流式端点上线并删 CLI 全部 DB 代码（`import_guard` 收紧 + `pkg/runbook` 迁移）”，验收门禁只写 `import_guard` 零 SQL 包零 `internal/`；§4.3.5 保留 `InvokeJSON` 并切到新包。
- **反证**（脚本实测非测试 `cli/*.go`）：
  - 非测试代码定义 **132 个不同的 `method*` 常量**，值为 **132 条互不相同的 gRPC FullMethod 字符串**（格式 `/torchwood.server.v1.<Service>/<Method>`，例如 `cli` 中 `methodDBCreateAttribute = "/torchwood.server.v1.DatabasesService/CreateAttribute"`），**100% 硬编码旧包前缀 `torchwood.server.v1`**。
  - 非测试代码有 **133 处 `call(g, env, ...)` 调用点**（外加 `invoke` 包装），最终都走到 `cli/output.go:16-70` 的 `InvokeJSON`（`cli/rpc.go` 通用逃生舱 `torchwood rpc <full-method> --data` 也直接透传用户输入的旧全名）。
  - 对照契约 JSON `sources` 映射：**132 个常量全部要改路径**（包前缀换为 `torchwood.api.v1`，分隔符也要随 `InvokeJSON` 解析器约定确认）；其中 **38 个常量的目标 RPC 方法名本身被改**（如 `Grant`/`Consume` → `AdjustAsset`、`CreateAttribute`/`DeleteAttribute`/`CreateIndex`/`DeleteIndex` → `ApplySchemaChanges`、`CountDocuments` → `ListDocuments`、`BulkUpdate/Delete` → `BulkWriteDocuments`、`GetOverview/QueryTimeseries/QueryBreakdown` → `QueryAnalytics`、`server.InvokeFunction` → `ExecuteFunction`（注意 CLI 原是管理面 server 调用，目标 `InvokeFunction` 是 `principal_kind(user)` 的 client 用例，若映射错到 `InvokeFunction` 会直接越权拒绝或改行为，正确目标是 `ExecuteFunction`）、`ExpireSubscription` → `CancelSubscription`、`UpdateGroupPrefs` → `UpdateGroup` 等），其余 94 个方法名虽不变也要改包名。
  - **大量请求 body 结构同时改变**：`Grant` 并入 `AdjustAsset` 需注入 `direction`；4 个属性/索引 RPC 要包进 `changes: [{create_attribute: {...}}]` oneof；`CountDocuments` 要改成 `ListDocuments` + `count_only=true`；`UpdateGroupPrefs` 改 `UpdateGroup` 等。而 CLI 请求构造目前还有 camelCase 键（如 `cli/helpers.go:91-99` 的 `pageSize`/`pageToken`），`InvokeJSON` 输入端 `protojson.Unmarshal` 虽兼容 camelCase 入参，但 `oneof` 分支若写错包装键名会被 `DiscardUnknown` 静默丢弃（见 H-05）。
  - **测试盲区**：抽查 `cli/assets_test.go:11-80` 等 CLI 单测，绝大多数只调用 `buildXxxReq(...)` 断言生成的 `map[string]any` 字段，不启动 fake gRPC server 跑完整 `call`/`InvokeJSON` 链路，因此改了后端 proto 而漏改 CLI 常量时单测依旧全绿。
- **受影响场景**：阶段 4/5 之后，运维用 `torchwood` CLI 管理数据库属性/索引、批量文档、资产发放/消费、订阅取消/过期、函数调用、Analytics 查询等日常运维命令大面积报 `Unimplemented` 或 `InvalidArgument`。
- **最小修复建议**：§7 阶段 4 明确新增工作包“CLI 132 个 `method*` 常量与请求 body 全量迁移 + `cli/rpc.go` 示例更新”，禁止手工散落改字符串——由契约 JSON `sources` 自动生成 `old FullMethod → new Service/Method + body transform` 映射表供 CLI 编译期引用；为 132 个命令补基于 bufconn/fake gRPC server 的真实 `call` 分发测试（断言服务端收到的 `method` 与反序列化后的强类型请求字段非空），阶段 4 门禁执行 `mise run test:sdk-go` 与 CLI 集成测试。

### H-05 F-13 `oneof` 类型建模未明确扁平线格式，若按字段名包裹发送，`DiscardUnknown:true` 会静默吞掉整个请求分支（实测）
- **严重度**：High
- **证据级别**：【实测复现】
- **终稿主张**：F-13 / §6.1.3（终稿 md:205、:1046）：`types_gen.ts` 生成 `oneof` 为 `{ password: PasswordGrant } | { otp: OtpGrant } | ...` 单键判别联合类型，排除 proto3 optional 合成 oneof；§6.1.1 规定全链路 `UseProtoNames: true`。
- **反证**：
  - Protojson 规范中，`oneof` 的 JSON 表示是**扁平展开**（分支字段名直接位于父对象顶层），**不存在**以 oneof 名（如 `grant`/`purpose`/`payload`/`operation`）为 key 的嵌套对象。
  - 终稿只给了联合类型字面 `{ password: ... } | { otp: ... }`，没有说明当 `oneof grant` 与 `project_id` 等普通字段同处一个 Request 时，TS 方法入参类型应该是**交叉扁平类型 `{ project_id: string } & ({ password: ... } | { otp: ... })`**，还是字段式 `{ grant?: { password: ... } | ... }`；也未规定客户端发请求前/解析响应时如何把 TS 判别联合与扁平 JSON 互转。
  - 用本仓真实 `gateway.NewMarshaler()`（`UseProtoNames:true` 且 `DiscardUnknown:true`）实测（`adv_clients_work/discard_unknown_check.go`，使用真实含 oneof `kind` 的 `RuntimeVarValue`）：
    - 输入扁平 `{"string_value":"hello"}` → `err=<nil>, oneof_set=true`；
    - 输入嵌套包裹 `{"kind":{"string_value":"hello"}}` → **`err=<nil>, oneof_set=false`**（`kind` 不是 proto 字段名，被 `DiscardUnknown` 静默丢弃，没有任何报错！）；
    - 混入未知字段 `unknown_extra` → 同样 `err=<nil>` 静默丢弃。
- **受影响场景**：`CreateSession`（8 源合 7+1 分支）、`StartChallenge`（7+1 分支）、`CompleteChallenge`、`BulkWriteDocuments`、`ApplySchemaChanges`（`changes[]` 内 `SchemaChange.oneof`）、`QueryAnalytics` 等**所有依赖 oneof 分支的核心接口**。TS 用户按自然直觉传 `{ grant: { password: ... } }` 编译通过（若类型声明写成属性式），服务端却收到 oneof 全空的消息，报参数错误或走默认分支；响应解析时若 TS 代码读 `resp.grant` 也拿到 `undefined`。`DiscardUnknown:true` 还让字段拼写错误永远不报错，极难排查。
- **最小修复建议**：在 §6.1.3 明确规定 TS `oneof` 类型一律生成**交叉扁平联合** `BaseFields & (BranchA | BranchB)`，禁止生成包裹属性 `grant?:`；为 TS `HttpTransport` 增加响应类型守卫/断言或提供生成式 discriminant helper（如 `isPasswordGrant(r)` 判断 `"password" in r`）；对含 oneof 的关键 RPC 加契约测试，断言发送 JSON 顶层出现分支字段名、服务端解析后 `oneof` 非空。

### H-06 §6.2.2 第 4 层工具 Schema 路由 `/.well-known/torchwood/tools/{service}.{method}/schema` 非法，`HandlePath` 注册直接报错
- **严重度**：High
- **证据级别**：【实测复现】
- **终稿主张**：§6.2.2（终稿 md:1081）：“第 4 层：单工具完整 Schema（`GET /.well-known/torchwood/tools/{service}.{method}/schema`）”；同节还计划把它做成 Agent 渐进披露的工具发现链路终点。
- **反证**：运行 `adv_clients_work/handle_err.go` 调用本仓 grpc-gateway `runtime.NewServeMux().HandlePath("GET", "/.well-known/torchwood/tools/{service}.{method}/schema", ...)` 实测返回错误：
  `parsing path pattern: unexpected token "." after segments ".well-known/torchwood/tools/{service}": /.well-known/torchwood/tools/{service}.{method}/schema`
  grpc-gateway 路径模板不允许在 `{service}` 闭合后同段再接 `.` 与 `{method}`（且若改用标准 gRPC HttpRule，含点的路径变量也有保留字符问题）。
- **受影响场景**：§6.2.2 规划的 Agent“先看目录 → 再拉单工具完整 Input Schema”主链路第 4 步注册失败（若忽略 `_ = mux.HandlePath(...)` 返回值——`file_handler.go:130-139` 现状就是 `_ = mux.HandlePath(...)` 忽略错误！——路由静默缺失，Agent 请求恒 404）。
- **最小修复建议**：改为单路径变量，如 `GET /.well-known/torchwood/tools/{tool_name}/schema`（`tool_name` 取 `service.method` 或 `service_method` 编码后在 handler 内切分并校验白名单），并在所有 `mux.HandlePath` 注册处禁止 `_ =` 丢弃 error（必须 `if err != nil { panic(err) }` 或启动 preflight fatal）。

### H-07 `CancelSubscription` 开放 user lane 且提供立即取消/立即过期 mode，底层 `forceTerminal` 不校验 `sub.UserID`；`reason` 字段丢失
- **严重度**：High
- **证据级别**：【源码实证】
- **终稿主张**：契约 JSON `SubscriptionsService.CancelSubscription`：路径 `POST /v1/subscriptions/{subscription_id}:cancel`，policy `principal_kind(user) OR admin_role(admin, owner) OR scope(subscriptions:write)`，`request_notes` 给 `mode: CANCEL_AT_PERIOD_END | CANCEL_IMMEDIATELY | EXPIRE_NOW`，`change_note`：“按 mode 分支调用现有 CancelAtPeriodEnd / ForceCancel / ForceExpire”。§4.1.4 laneSpec 列表未列 `CancelSubscription`。
- **反证**：
  - `internal/app/subscriptions/lifecycle.go`：
    - `CancelAtPeriodEnd`（:48）在 :63 显式校验 `if sub == nil || sub.UserID != userID`（本人只能到期取消自己的订阅）；
    - `ForceCancel` / `ForceExpire` 共用的 `forceTerminal`（:155）只调 `requireServerWrite`（管理面守卫，校验在 server 层或内部），**函数内部完全不校验 `sub.UserID == userID`**（对比 :63）。
  - 目标把三种 mode 放进同一个接受 `principal_kind(user)` 的入口，又未在 notes/laneSpec 中强制“`principal_kind(user)` lane 只允许 `CANCEL_AT_PERIOD_END`，其余 mode 拒绝”。若实现者为了让 user lane 支持三种 mode 而放宽/绕过 `requireServerWrite`，任意已登录用户传入他人 `subscription_id` + `CANCEL_IMMEDIATELY`/`EXPIRE_NOW` 即可立即终止他人订阅。
  - 源 `CancelSubscriptionRequest` 与 `ExpireSubscriptionRequest` 都有 `reason` 字段，目标 notes 中 `reason` 消失（流失原因/客服操作审计信息丢失）。
- **受影响场景**：正常场景下若 handler 直接按 mode switch 且把 user lane 路由进 `ForceCancel`，出现同项目跨用户取消订阅（资金/权益事故）；稳妥实现若对非 `CANCEL_AT_PERIOD_END` 一律 `requireServerWrite` 拒绝，则 notes 宣称的 mode 能力对普通用户又是虚假承诺。此外客服取消原因 `reason` 在合并后无法记录。
- **最小修复建议**：在 §4.1.4 `laneSpec` 为 `CancelSubscription` 加显式分支规则：`principal_kind(user)` lane 仅允许 `CANCEL_AT_PERIOD_END` 且强制本人校验（`ForceCancel`/`ForceExpire` 函数签名增加 actor 校验或在入口前置校验 `sub.UserID`），`CANCEL_IMMEDIATELY`/`EXPIRE_NOW` 仅 `admin_role(admin,owner)`/`scope(subscriptions:write)` 可用；请求消息保留 `optional string reason` 并透传给 `CancelAtPeriodEnd`/`ForceCancel`/`ForceExpire`。

### H-08 `Users` 多个合并接口对 `principal_kind(user)` 开放任意 `{id}` 路径，却未在契约/laneSpec 强制本人约束（IDOR 与 `prefs`/`labels` 泄露风险）
- **严重度**：High
- **证据级别**：【源码实证】
- **终稿主张**：契约 JSON 与终稿 §4.2 中：
  - `GetUser`：`GET /v1/users/{id}`，policy `principal_kind(user) OR principal_kind(admin) OR scope(users:read)`，notes `id（支持 "me"…）→ User（含 prefs/labels）`；
  - `UpdateUser`：`PATCH /v1/users/{id}`，policy 含 `principal_kind(user)`；
  - `ListSessions`：`GET /v1/users/{id}/sessions`，policy 含 `principal_kind(user)`；
  - `DeleteSessions`：`POST /v1/users/{id}/sessions:delete`，policy 含 `principal_kind(user)`；
  - `ListUserLogs`：`GET /v1/users/{id}/logs`，policy 仅 **`principal_kind(user)`**（源 `client.AccountService.ListLogs` 是查本人日志，合并后变成带任意 `{id}` 路径的新接口，却仍是单源 `change_note: 单源路径/字段平移`）。
- **反证**：
  - 源 server usecase `internal/app/server/users.go:92` `GetUser(ctx, projectID, userID string, _ databases.Principal)` **忽略了 principal 参数、内部不校验本人也不调 `RequireServerPrincipal`**，直接按 `userID` 查库；`ListUserSessions`（:298）同样只做查询。它们的安全性完全依赖源 server proto 外层策略（源 `UsersService.GetUser` 要求 admin/scope，不对普通 user 开放）。
  - 目标给这些接口加上了 `principal_kind(user)` 分支，notes 虽写“支持 `me`”，却**没有像 `PaymentsService.GetOrder`（明确写“本人可查自己”）或 `AssetsService.ListAssets`（明确写“终端用户强制 `owner_id=本人`”）那样写出“`id` 为本人或 `me`”的强制约束**，§4.1.4 `laneSpec` 与 `project` 规则只管字段白名单和项目归属，管不到路径参数 `id == principal.user_id` 这一层。
  - 目标 `User` 类型合并自 server `User`（`proto/server/v1/users.proto:271`，含 `labels` 字段 8 与 `prefs` 字段 9）与 client `Account`（`proto/client/v1/account.proto` `Account` 无 `prefs`/`labels` 字段）。若 user lane 读取任意 `{id}` 返回完整 `User`，可越权读取他人 `labels`/`prefs`/`status`；`UpdateUser` 若 user lane 未强制 `id==本人` 还可改他人资料；`DeleteSessions` 可踢掉他人全部会话。
- **受影响场景**：恶意终端用户遍历同项目其他用户的 UUID 调 `GET /v1/users/{other_id}`、`POST /v1/users/{other_id}/sessions:delete`、`GET /v1/users/{other_id}/logs` 窃取资料或批量登出他人（阶段 4 mass assignment 测试只测字段白名单，测不出路径 IDOR）。
- **最小修复建议**：在契约与 §4.1.4 `laneSpec` 为 `GetUser`、`UpdateUser`、`ListSessions`、`DeleteSessions`、`ListUserLogs` 显式声明 user lane 的 `subject` 约束（`id == "me"` 或 `id == principal.user_id`，否则 `PermissionDenied`），并在 handler 统一入口硬编码校验（不依赖各实现自觉）；user lane 的 `User` 输出用 `laneSpec` 明确剔除管理字段（如 `labels` 若属管理标签需确认源 client `Account` 是否暴露）。

### H-09 `GetSubscription` 合并丢失按 `plan_code` 查询本人当前订阅的能力，普通用户无替代查询入口
- **严重度**：High
- **证据级别**：【源码实证】
- **终稿主张**：契约 JSON `SubscriptionsService.GetSubscription`：`GET /v1/subscriptions/{subscription_id}`，policy `principal_kind(user) OR principal_kind(admin) OR scope(subscriptions:read)`，`request_notes: {subscription_id} → Subscription`，由 `GetMySubscription` + `GetSubscription` 2 合 1。
- **反证**：
  - 源 `client.GetMySubscription` 的请求是 `GetMySubscriptionRequest { string plan_code = 1; }`（**无 `subscription_id`**，`plan_code` 可空），用例 `internal/app/subscriptions/lifecycle.go:13` `GetMySubscription(ctx, planCode)` 按当前登录 userID + `plan_code`（空则查当前非终态订阅）定位订阅（:13-45）。
  - 目标把寻址键改成路径必填的 `subscription_id`（opaque ID），notes 中 `plan_code` 参数彻底消失。普通用户可选的 `SubscriptionsService.ListSubscriptions` 策略为管理面（`principal_kind(admin) OR scope(subscriptions:read)`，不对 `principal_kind(user)` 开放）——需核对 JSON 中 `ListSubscriptions` policy（脚本实测其 policy 为 `principal_kind(admin) OR scope(subscriptions:read)`，不含 user）。
  - 因此普通用户若还没缓存 `subscription_id`（例如换设备登录、清本地缓存后打开套餐页），既不知道自己的 `subscription_id`，也无权调 List，**无法再查询“我当前有没有订阅、订的是哪个套餐”**。
- **受影响场景**：SaaS/App 订阅页、续费页、到期提醒弹窗在用户换设备或清缓存后无法拉取当前订阅状态，误显示“未订阅”引导重复购买。
- **最小修复建议**：将 `GetSubscription` 路径恢复支持本人当前订阅查询，或额外在 `ListSubscriptions` 增加 `principal_kind(user)` lane 并强制 `user_id=本人`（推荐：`GET /v1/subscriptions` 允许 user 查自己列表并支持 `?plan_code=`），同时在 `GetSubscription` notes/消息中保留 `plan_code` 查询参数路径（如 `GET /v1/subscriptions:current?plan_code=`）供 client lane 使用。

### H-10 Auth 多个核心接口 notes 漏掉 `project_id` 等源必填/定位字段；`CreateSession` 8 源压 7 分支未定义 email/phone OTP 区分，`CompleteChallenge` 谎称与源返回一致
- **严重度**：High
- **证据级别**：【源码实证】
- **终稿主张**：契约 JSON `AuthService` 各项 notes；§7 阶段 3 要求按 notes/源字段补 Request。
- **反证**（逐一对照 `proto/client/v1/account.proto`）：
  1. **`CompleteChallenge` notes 丢 `project_id` 且响应声明失实**：notes 写 `email_verify{user_id,secret} / password_reset{user_id,secret,password} / email_change_confirm{user_id,secret}`。但源三个请求 `UpdateVerificationRequest`（:477 上方）、`ConfirmEmailChangeRequest`（:195 上方）、`UpdateRecoveryRequest`（:509 上方）的 **1 号字段全是 `string project_id = 1;`**！项目内用户 ID 与密码/邮箱 secret 都落在 per-project schema，anonymous 请求不带 `project_id` 后端无法定位用户所在项目（`X-Torchwood-Project` 头虽可补，但客户端原请求字段就是 `project_id`，notes 必须显式声明保留规则）。notes 还声称“除 password_reset 外返回 user，**与源 I/O 一致**”——但源 `UpdateVerification`（:477）返回 `Account`、`ConfirmEmailChange`（:195）返回 `Account`、`UpdateRecovery`（:509）**返回 `shared.v1.Empty`（`password_reset` 不返回 user）**，前两句里“除 password_reset 外返回 user”恰好把 `password_reset` 排除了，字面虽对，但合并返回 `CompleteChallengeResponse{user?}` 改变了源 `UpdateVerification`/`ConfirmEmailChange` 直接返回裸 `Account` 的响应结构，SDK 迁移需写明。
  2. **`RefreshToken` notes 丢 `project_id`**：notes 写 `{refresh_token} → TokenBundle`，而源 `RefreshTokenRequest`（:120 上方）字段为 `string project_id = 1; string refresh_token = 2;`，返回类型是 `RefreshTokenResponse`（不是 `TokenBundle` 原名）。匿名刷新时若无 cookie、靠 body 传 `refresh_token` 的移动端/原生客户端，一旦请求消息按 notes 只建 `refresh_token` 或项目解析未保留 `project_id` 字段就会定位不到项目（需明确 `project_id` 必填或可从 refresh token claims 安全反解）。
  3. **`StartChallenge` notes 丢 `project_id` 与 `success`/`failure` 回跳参数**：`CreateOAuth2SessionRequest` 含 `provider, project_id, success, failure`（回跳白名单 URL 是源 `CreateOAuth2Session` 的核心输入），`CreateEmailOTPRequest` 等也都含 `project_id`；目标 notes 只列 `oneof purpose` 7 个名字和响应字段，完全没写 `project_id`、`success`/`failure`/`redirect_url` 入参承载字段。
  4. **`CreateSession` 8 源压 7 命名分支存在消歧缺口**：`sources` 有 8 个（`SignIn`、`CreateEmailOTPSession`、`CreatePhoneOTPSession`、`CreateOAuth2TokenSession`、`UpdateMagicURLSession`、`CreateWeChatMiniProgramSession`、`CreateAnonymousSession`、`CreateMFASession`），notes 写 `oneof grant（7 分支）: password / otp / oauth / magic_link / wechat / anonymous / mfa`。`otp` 一支对应源 `CreateEmailOTPSessionRequest{project_id, email, challenge_id, otp}` 与 `CreatePhoneOTPSessionRequest{project_id, phone, challenge_id, otp}` 两种不同字段（`email` vs `phone`），notes 未说明 `otp` 分支如何区分 email 还是 phone（靠字段 presence 还是显式 channel 枚举）；`oauth` 分支对应 `CreateOAuth2TokenSessionRequest` 的 token/provider 字段未列；`password` 分支对应源 `SignInRequest` 的账号标识字段（email/phone/account）与 `url` 等未列。
  5. 响应类型改名漂移：`SignUp` 源返回 `SignUpResponse`/`SignInResponse` 字段名是 `account`（非 `user`），`CreateSession` notes 改为 `CreateSessionResponse{user, tokens, mfa_required, challenge_token, factors}`，并把 `repeated Factor` 写成 `factors`（`FactorInfo`），但 §6.1.2/§6.4 的 codemod 示例没有给出 `account`→`user` 的迁移项。
- **受影响场景**：移动端/SPA 用裸 HTTP 或新生成的 TS SDK 调 `RefreshToken`、`CreateSession(otp)`、`StartChallenge(oauth_authorize)` 时，因请求字段缺失或歧义导致登录失败、OAuth 回跳参数丢失、项目路由失败。
- **最小修复建议**：所有 Auth 请求消息在结构化 JSON 中完整列出源 `project_id` 等字段的保留位置（body 还是 header）；`CreateSession` 明确 `otp` 分支结构（含 `channel: EMAIL|PHONE` 或 `oneof target { email, phone }`）并逐源列出请求字段对照表；在 codemod 示例补 `SignInResponse.account` → `CreateSessionResponse.user` 等响应字段更名清单。

### H-11 函数执行身份 `principal_kind=execution` 在 RLS/lane 规则中缺位；Go/TS 函数内 FDK 硬编码旧 `/v1/server/databases/...` URL，阶段 5 删除旧路由后已部署函数集体 404
- **严重度**：High
- **证据级别**：【源码实证】
- **终稿主张**：§5.3.1 RLS 矩阵（终稿 md:831-834）只列匿名、终端用户、API Key、Console admin 四类角色；§7 阶段 5 门禁（:1223）grep 无 `torchwood.client.v1`/`torchwood.server.v1`/`torchwood.console.v1` 残留字符串。
- **反证**：
  1. 函数执行令牌对应的 `principal_kind` 在 `internal/domain/auth/registry.go:25` 是 **`execution`**（`ActorKindExecution`），既不是 `"api_key"` 也不是 `"user"`。目标 `DocumentsService` 的 `GetDocument`/`ListDocuments` policy 为 `anonymous`，写操作 policy 只有 `principal_kind(user) OR admin_role(...) OR scope(databases:write) OR resource(databases:write)`——**没有 `principal_kind(execution)` 分支，也没有 `scope` 说明 execution token 携带哪些 scope**。源 server 文档写策略允许 `resource(...)` 或 API Key scope；execution token 在合并后的统一入口能否写文档、走哪套 PG 角色（`tw_app` + `app.roles` 设置为什么值，§5.3.1 矩阵无行）完全未定义。
  2. **函数内回访平台的官方 FDK SDK 硬编码旧 REST URL**：
     - `sdk/go/functions/client.go:146`：`fmt.Sprintf("/v1/server/databases/%s/collections/%s/documents", ...)`，:159 读单文档同样硬编码 `/v1/server/databases/...`；
     - `sdk/typescript/functions/src/client.ts:158-159`：`documentsPath` 返回 `` `/v1/server/databases/.../documents` ``；
     - 两者都用 `Authorization: Bearer <executionToken>` 调用。终稿全文 **0 次提及** `sdk/go/functions` 与 `sdk/typescript/functions` 这两个包，而它们的代码里是 URL 字符串 `/v1/server/...`，**不含 proto 包名 `torchwood.server.v1`**——阶段 5 的 grep 门禁 100% 抓不到。且已编译部署在用户云函数里的旧版 FDK 二进制更不可能靠改仓内源码修好（需保留兼容路由或发布强制函数重建/双跑期）。
- **受影响场景**：云函数内通过官方 FDK 读写数据库（平台核心能力之一）在阶段 5 删除 `/v1/server/databases/*` 旧路由后，存量运行中的函数全部 404；即便重编译新 FDK 改路径，execution token 在新统一 policy 与 RLS 矩阵下能否通过鉴权也未定义。
- **最小修复建议**：① 在 §4.1.4 `laneSpec` 与 §5.3.1 RLS 矩阵显式增加 `execution` 行（凭证类型、`principal_kind` 值、PG 角色与 `app.roles` 设置、允许的资源/scope 范围）。② 把 `sdk/go/functions` 与 `sdk/typescript/functions` 的 URL 迁移写进阶段 4 工作项并同步发版 FDK，阶段 5 grep 门禁增加 `/v1/server/`、`/v1/account/` 等旧 HTTP 前缀字符串扫描；③ 若允许用户函数不立即重部署，阶段 5 保留 `/v1/server/databases/...` 薄兼容 alias 路由至少一个版本周期或提供函数运行时镜像自动注入新 FDK 方案。

### H-12 后台周期任务单轮预算从源 4~10 分钟统一砍到 `WithTaskTimeout ≤25s`，未改业务分批续跑算法，大积压下周期任务饿死
- **严重度**：High
- **证据级别**：【源码实证】
- **终稿主张**：§3.2（终稿 md:213）与 §5.6（:989）：“16 个周期任务全部改用 `contrib/schedule`：`WithTaskTimeout`（单轮硬超时预算 ≤25s，杜绝 10 分钟 `WithoutCancel`）”。标尺 2 明确要求所有后台任务业务保留。
- **反证**：源各周期任务的预算普遍是分钟级，代码实测：
  - `worker/analytics_rollup.go`、`worker/analytics_maintenance.go`（分区维护）、`worker/cleaner.go`（chunk cleaner）等单轮超时预算为 **10m**；
  - `worker/usage_rollup.go` 预算 **4m**；`worker/leaderboards_settler.go` / prune / webhook prune 预算 **5m**；
  - 源 `worker/periodic.go` 使用 `context.WithoutCancel` 跑单轮（BUG-12，终稿 md:126 已自证 10 分钟长任务存在）。
  - 终稿只换了调度框架（`schedule` + `WithExclusive` 单进程防重入 + `pglock` 跨进程锁）和把超时统一压到 25s，**没有逐任务证明其单轮查询/批量推进可在 25s 内完成，也没有给出断点游标/分批提交改造清单**。
  - 对“按一批大小处理、处理完才推进游标/水位或在一个大事务里提交”的任务，一旦单轮工作量超过 25s 就会被 context cancel 中断并回滚，下一轮 `pglock` 释放后再次从头开始处理同一批，陷入**永远超时、永远重试同一批**的饿死循环。
- **受影响场景**：用户量/事件量增长后的计费用量汇总（`usage_rollup`，直接影响账单与配额）、订阅周期扣费/到期、Analytics  rollup 与分区创建/清理、排行榜周期结算、过期资产/清理任务。表现为指标看板停止更新、订阅漏扣费或不到期、磁盘分区/垃圾数据无限膨胀。
- **最小修复建议**：把 25s 改为按任务类别分档的超时预算（交互型任务 25s，批处理/rollup/分区类保留原业务预算或设置独立上限并配 graceful shutdown drain），并要求在 §5.6 为每个从分钟级降到秒级的任务附“单轮工作量上限（行数/批数）+ 游标断点推进 + 部分提交幂等”论证与压测门禁（构造超过 25s 工作量的积压测试，断言任务能跨轮推进而不是卡死）。

### H-13 `sdk/go/server/tools.go` 与 `sdk/typescript/src/server/tools.ts` 内置 18 个 Agent 工具硬编码旧 RPC 与 `Grant` 参数，终稿完全未排迁移
- **严重度**：High
- **证据级别**：【源码实证】
- **终稿主张**：§6.2.2 设计了基于新 OpenAPI 的 Agent 工具面，§7 阶段 4/5 未提及 `sdk/go/server/tools.go` 与 `sdk/typescript/src/server/tools.ts`。
- **反证**：
  - 这两个文件定义并导出了公开的 **`Tools` / `LookupTool` / `InvokeTool`** API，锁死 **18 个默认 Agent 工具**（如 `sdk/go/server/tools.go:28` `ToolGrantAsset = "grant_asset"`，:118 绑定 `AssetsService/Grant` 的 FullMethod，`ToolInvokeFunction` 绑源 server `InvokeFunction`，`ToolListUserAssets` 绑 `ListUserAssets` 等）。
  - `InvokeTool`（`sdk/go/server/tools.go:223-228`）把 Agent 传来的 JSON **纯透传**给 `InvokeJSON`，没有任何注入 `direction: CREDIT` 的逻辑。合并成 `AssetsService.AdjustAsset` 后，`grant_asset` 工具透传的 JSON 不含 `direction`，服务端无法区分发放还是扣减（`Consume` 工具也同样要补 `direction: DEBIT`）。
  - `buildInputSchema`（`tools.go:153-156`）在 `findServerMethod` 找不到旧 FullMethod 时**静默返回 `{"type":"object"}`**（无 `properties`、无 `required`），且 :171 用 `fd.JSONName()` 生成 camelCase 属性名（与网关 snake_case 输出/输入习惯冲突，虽然输入 protojson 兼容 camelCase，但工具描述文档与线格式不一致）。换包名后若未同步改 `findServerMethod` 或 FullMethod 列表，18 个工具的 Input Schema 会全部静默退化成空 `{"type":"object"}`，Agent 完全不知道该怎么传参。
  - 同时 `sdk/go/server/tools.ts` / `tools.ts` 中的字符串常量不含 proto import，单纯 grep 包名也不一定能抓全工具名到 RPC 的映射表变更。
- **受影响场景**：使用 Go/TS Server SDK 内置 `Tools` 把平台能力暴露给 LLM Agent 的开发者：升级 SDK 后 18 个工具全部调旧方法失败、Schema 退化成空对象，或 `grant_asset` 全部因缺 `direction` 报 `InvalidArgument`。
- **最小修复建议**：把 `sdk/go/server/tools.go` 与 `sdk/typescript/src/server/tools.ts` 显式加入 §7 阶段 4 迁移清单：更新 18 个工具到目标 RPC 的映射、`grant_asset`/`consume_asset` 包装器在 `InvokeTool` 前自动注入固定 `direction`（并禁止外部覆盖）、`buildInputSchema` 找不到方法时改为 panic/显式报错（禁止静默返回空 object）并改用 `fd.TextName()`（snake_case）。

### H-14 删除 `cmd/worker` 后漏改 `mise.toml` 与 `docker/dev/docker-compose.yml` 的 worker 入口，阶段 5 门禁抓不到
- **严重度**：High
- **证据级别**：【源码实证】
- **终稿主张**：§7 阶段 5（终稿 md:1223）：删 `cmd/worker` 与 Dockerfile `/usr/local/bin/worker`，`docker-compose` 与 Helm 切 `server --role=api/worker`；门禁只跑 `docker compose up` 默认冒烟、`mise run test` 与 proto 包名 grep。
- **反证**：
  - `mise.toml`（仓库根任务配置）：
    - `mise.toml:155` `[tasks.build]` 显式执行 `go build -ldflags "$LDFLAGS" -o ./bin/ ./cmd/worker`（删掉 `./cmd/worker` 后 **`mise run build` 必失败**）；
    - `mise.toml:66-67` `wire:worker` 任务 `dir = "cmd/worker"`，若目录被删 `wire:all`（若引用它）也会失败；
    - `mise.toml:141-142` `dev:worker` 运行 `go run ./cmd/worker`。
  - `docker/dev/docker-compose.yml:113-120`：存在 profile 为 `worker` 的服务，:120 `entrypoint: ["/usr/local/bin/worker"]`；Dockerfile 删掉该二进制后，只要运维/开发者显式启用 `--profile worker`（这是仓库自带的 dev 启动方式）容器立即 crashloop（`executable file not found`）。
  - 阶段 5 门禁的 `mise run test` **不依赖 `mise run build`**，`docker compose up` 默认不拉起 profile 为 `worker` 的服务，grep 只查 proto 包名——因此三项门禁全绿也掩盖了这两处必炸点。终稿只点名改 dokploy compose 和 Dockerfile，漏了 `docker/dev` 和 `mise.toml`。
- **受影响场景**：开发者日常执行 `mise run build` 构建产物直接报错退出；用 `docker compose --profile worker up` 起本地 worker 时容器起不来，后台任务全停。
- **最小修复建议**：在阶段 5 工作项中显式列出清理/改写 `mise.toml` 的 `build`、`wire:worker`、`dev:worker`（改为 `go run ./cmd/server -- --role=worker` 或保留别名子命令），以及 `docker/dev/docker-compose.yml` 的 `worker` profile `entrypoint` 改为 `["/usr/local/bin/server"]` + command `--role=worker`；阶段 5 门禁增加 `mise run build` 和 `docker compose --profile worker config`（及启动 smoke）。

### H-15 CLI 去 `--dsn` 后 `:repair-schema` 由全局全项目漂移修复缩成单项目，且全局 `DROP TABLE` 导入与 owner DDL 移入常驻 server 扩大爆炸半径
- **严重度**：High
- **证据级别**：【源码实证】
- **终稿主张**：§6.3（终稿 md:1139-1156）删 CLI `--dsn`，提供 3 个 `HandlePath` 端点 `POST /v1/projects/{id}:export`、`:import`、`:repair-schema`，policy `admin_role(admin, owner) OR scope(projects:write)`，且“API Key 只能修/导自己项目”；声称业务范围不变。
- **反证**：
  1. **`repair-schema` 范围收窄**：源码 `cli/admin_schema.go:32` 注册 `--dsn`（无 `--project` 参数），:40 直接调 `documentdb.ReconcileSchemaDrift(context.Background(), db, ...)`。而 `internal/infra/documentdb/schema_reconcile.go:7` 注释与 :96-103 函数说明明确写 **“对全局 catalog 全部业务集合执行三类漂移扫描与修复”**——它遍历的是**全局 catalog 中所有项目的全部业务集合**做跨租户存储层对账与 owner DDL 修复。目标端点路径是 `/v1/projects/{id}:repair-schema` 且宣称“API Key 只能修自己项目”，原来的**跨项目全局漂移扫描修复**能力在 API 契约中没有承载（要么只能单项目循环调，要么语义被悄悄改成单项目）。
  2. **导入的破坏性 DDL 面移到常驻公网/Server API 进程**：源 `internal/infra/documentdb/import.go` 的幂等策略（:14 注释）是对 manifest 中每个集合先 **`DROP TABLE IF EXISTS ... CASCADE` + 删 catalog 行再重建**（:173），并在导入前执行 `projectschema.Apply`（:87）与多段 `withOwnerTx` DDL（:113, :167）。原来执行者必须持有 DB owner DSN 直连数据库；终稿把它挂进常驻 `server` 进程，用运行连接池 `tw_authenticator` 执行。而运行角色 `tw_authenticator` 被 `GRANT tw_owner, tw_app, tw_system`（具备 `SET ROLE tw_owner` 做任意项目 DDL 和 `SET ROLE tw_system` BYPASSRLS 的能力）。一旦 `:import` 或 `:repair-schema` 的鉴权配置（如 `scope(projects:write)` 的 API Key 范围、`admin_role` 与项目归属绑定）出现疏漏，原本需要 DB 超级权限/物理网络访问的 `DROP TABLE` 能力就变成了一个 HTTP 请求可触发的远程破坏面。
  3. 另外终稿用 `tw_authenticator` 连接池跑 owner DDL 时必须显式 `SET LOCAL ROLE tw_owner` 并在事务结束 `RESET ROLE`/释放归还池（与终稿自己认领的 BUG-10 `lock_timeout`/角色泄漏池污染同类风险），终稿未写死这一连接归还隔离要求。
- **受影响场景**：平台运维原本一条 `admin schema repair --dsn ...` 修复全平台所有项目的物理 schema 漂移，改造后失去全局一键修复入口（或被迫写脚本遍历所有项目逐个请求，遇到无权限/部分失败难以判断全局一致性）；持有普通 `projects:write` API Key 的租户若能触达 `:import` 将触发整集合 DROP CASCADE 重建，API 误用或被入侵时破坏力远大于普通业务写接口。
- **最小修复建议**：① 明确 `:repair-schema` 是否保留“平台级全局扫描”（如 `POST /v1/admin:repair-schema` 仅 `permission(owner)` 平台超管或独立运维凭证可调，保留全局模式）；② `:import` 这种先 DROP CASCADE 再重建的高危操作不应允许普通项目 `projects:write` API Key 触发（要求 `permission(owner,admin)` 且强校验目标项目归属，或独立 `project:import` scope 并默认拒绝 API Key）；③ 所有 owner DDL 必须在独立连接或显式 `SET LOCAL ROLE` + 事务内 `lock_timeout` 设置下执行，归还池前由驱动/中间件强制 `RESET ROLE, RESET ALL`（或 `DISCARD ALL` 连接池策略），并加回归测试验证连续复用连接时角色与超时设置无泄漏。

### H-16 Runtime Variables 4 读合 1 丢 `key` 单键读取、分页与历史版本元数据；PUT 合并 optional 字段易误清空
- **严重度**：High
- **证据级别**：【源码实证】
- **终稿主张**：契约 JSON `GetRuntimeVariableSet` 吸收 `GetVarSet`、`ListRuntimeVars`、`GetRuntimeVar`、`GetRuntimeVarVersion` 四源，notes `{runtime_variable_set_id, optional revision} → RuntimeVariableSet（内联 variables 快照）`；`UpsertRuntimeVariableSet` PUT notes `{runtime_variable_set_id, visibility, description}`；6 个 RuntimeVariables RPC 路径参数全部改成 `{runtime_variable_set_id}`。
- **反证**：
  - 源 4 个读接口能力差异大：
    1. `GetVarSet`：只取 `VarSet` 元数据（`var_set_id` 字段名，非 `runtime_variable_set_id`），轻量无变量值；
    2. `ListRuntimeVars`：有 `page_size`/`page_token` 分页（`proto/server/v1/runtime_vars.proto:425`）；
    3. `GetRuntimeVar`：有 `key` 参数（:438），只返回单个 `RuntimeVar {key,value,description}`；
    4. `GetRuntimeVarVersion`：返回 `GetRuntimeVarVersionResponse`（:596），其 `version` 是 `RuntimeVarVersion`（:573-580，含 **`revision, action, summary, actor, created_at`**）加 `entries`。
  - 目标只给 `{runtime_variable_set_id, optional revision}` 和“内联 `variables` 快照”：
    - **无 `key` 参数**：调用方只想读一个运行时变量，必须拉取整个 Set 全部键值快照自行过滤（流量与延迟膨胀，50 版/大键值场景明显）；
    - **无分页参数**：`ListRuntimeVars` 的分页能力消失；
    - **版本审计元数据无承载**：`action`（操作类型）、`summary`（变更摘要）、`actor`（操作者）在 `RuntimeVariableSet`（含 `variables` 快照的结构）中没有对应字段，历史版本审计能力被悄悄砍掉。
  - `UpsertRuntimeVariableSet` PUT：源 `UpdateVarSetRequest`（`runtime_vars.proto:359`）的 `visibility`、`description` 都是 **`optional`**，靠 presence 区分“不修改”与“清空 `description`”；目标 notes 把两者写成非 optional（没有 `?`），若生成非 `optional` proto 字段，PUT 只改 `visibility` 时会用零值 `description=""` 覆盖已有描述，或 `visibility=UNSPECIFIED` 触发校验错误。`PublishRuntimeVariableSet` 3 源合一（`CreateRuntimeVar`/`UpdateRuntimeVar`/`DeleteRuntimeVar`）也需明确批量增删改 oneof 的 body 结构，notes 未在结构化字段中给出。
- **受影响场景**：函数/应用按 key 读取单个运行时配置的开销剧增；后台“变量版本历史”页丢失操作人与变更摘要；仅修改可见性的管理操作把变量集描述清空。
- **最小修复建议**：① `GetRuntimeVariableSet` 增加 `optional string key`（或拆回保留轻量单键读接口）与分页参数（或在 `RuntimeVariableSet` 快照响应里增加 `meta`/`page` 字段），并在响应中显式包含 `RuntimeVarVersion` 元数据（`revision/action/summary/actor/created_at`）；② `UpsertRuntimeVariableSet` 请求中 `visibility` 与 `description` 声明为 `optional` 并写清 presence 语义（或文档明确 PUT 全量替换语义并要求客户端先 GET 回填）；③ 全量 codemod 覆盖 `var_set_id` → `runtime_variable_set_id` 的 HTTP query/body/path 映射。

### H-17 TS `HttpTransport` 复用主张基于不存在的功能；Cookie 模式不发 `X-Torchwood-Project`、跨源 `fetch` 无 `credentials`；Console 接入缺 tsconfig `paths` 与 package.json 配置
- **严重度**：High
- **证据级别**：【源码实证】
- **终稿主张**：§6.1.3 与 §6.1.2（终稿 md:1031-1047）：TS 侧复用 `sdk/typescript/src/http.ts` 的“重试、`401` token 自动 refresh、错误归一化与拦截器”；Console 切到统一 TS SDK（仅加 Vite alias 指向 `../sdk/typescript/src`）。
- **反证**（实测通读 `sdk/typescript/src/http.ts`）：
  1. **不存在 `401` refresh / 重试 / 拦截器**：`http.ts` 只有超时 `AbortController` 与错误解析（`parseErrorResponse`），全文 0 处实现自动 refresh token、0 处 retry 逻辑、0 处响应拦截器。Console 现有的 **401 single-flight 自动 refresh 全在 axios 封装 `console/src/api/client.ts:40-52,91-135`**（用 `__skipAuthRetry`/`__authRetried`/`__skipToast` 自定义 config 字段防止刷新死循环与重复弹 toast）。若按终稿用裸 `HttpTransport` 替换 axios 而不把 `client.ts` 这套 401 single-flight refresh 逻辑移植过去，Console 用户 access token 到期后所有请求直接 401 弹回登录页（尽管 refresh cookie 还有效）。
  2. **`X-Torchwood-Project` 只在 `auth === "apiKey"` 时发送**：`http.ts:200-204`（:203 设置头；:254 另一处同理），`auth: "user"` / `"none"`（Console cookie 会话模式）不带项目头。Console 用户切换项目时若不带 `X-Torchwood-Project`，后端 `TenantContext`/`X-Torchwood-Project` 项目解析可能落回默认项目或报错，跨项目视图串数据。
  3. **`fetch` 未设 `credentials`**：`http.ts:213-217` 的 `fetch` 调用没传 `credentials`（浏览器默认 `same-origin`）。Console 同源部署没问题，但外部 Web 应用跨域使用 TS SDK 走 cookie/session 模式，或调用 `StartChallenge(oauth_authorize)` 期待 `Set-Cookie` 种 OAuth nonce cookie 时，跨源响应的 cookie 不会被浏览器存储，后续 OAuth callback state/nonce 校验失败（源 `clientgrpc` 的 `setOAuth2NonceCookie` 在 `internal/api/clientgrpc/account.go:701` 依赖种 cookie 防 login CSRF）。Q-10 保留的裸 302 `/v1/account/oauth2/{provider}/authorize` 导航方式不受此影响，但 SDK 必须明确文档引导浏览器 OAuth 用顶层跳转裸 URL 而非 XHR/fetch JSON。
  4. **Console 模块解析配置缺口**：实测 `console/package.json` 当前没有 `@torchwood/sdk` 依赖；`console/tsconfig.app.json` 的 `compilerOptions.paths` 只有 `"@/*": ["src/*"]`；`sdk/typescript/package.json` 的 `types`/`exports` 指向 `./dist/index.d.ts`、`./dist/index.js`。终稿若只改 `vite.config.ts` 的 alias，跑 `tsc -b`（Console build 脚本含 `tsc -b` 类型检查）**完全不读 Vite alias**：要么直接报 `Cannot find module '@torchwood/sdk'`，要么按 `package.json` 链接去读 `sdk/typescript/dist` 下旧的类型声明，导致源码改了但类型检查还在检查旧 `dist`。
- **受影响场景**：Console 改造后类型检查/构建失败，或类型检查通过但实际运行引用了旧 SDK；上线后用户 token 过期无法自动续期、切换项目后请求仍落在旧项目。
- **最小修复建议**：§6.1.3 删除“`http.ts` 已有 401 refresh/重试/拦截器”的错误陈述，明确把 `console/src/api/client.ts` 的 401 single-flight refresh 与可配置项目头逻辑迁入 TS `HttpTransport`（支持 `getAccessToken`/`onRefreshToken` 回调、`getProjectId` 动态项目头与 `credentials` 配置项）；Console 侧同步修改 `console/package.json`（`"@torchwood/sdk": "file:../sdk/typescript"` 或 workspace 协议）与 `console/tsconfig.app.json` 的 `paths`（指向 `../sdk/typescript/src/index.ts` 源码，避免依赖预先 build 的 `dist`）。

---

## 4. Medium（中等严重度缺陷）

### M-01 `AnalyticsService.IngestEvents` 合并不同元素类型的请求且 policy 含 `principal_kind(user)`，`user_id` 可信代报字段缺 lane 隔离规则
- **严重度**：Medium
- **证据级别**：【源码实证】
- **终稿主张**：契约 JSON `AnalyticsService.IngestEvents`：policy `principal_kind(user) OR admin_role(member, admin, owner) OR scope(analytics:write)`，notes `IngestEventsRequest（批量事件列表） → 接收确认（保留两条源路径能力，统一路径）`。
- **反证**：源 `client.AnalyticsService.IngestEvents` 的事件元素 `AnalyticsEvent` 与源 `server.AnalyticsService.IngestEvents` 的元素 `ServerAnalyticsEvent` **不是同一类型**：`ServerAnalyticsEvent` 比客户端事件多一个 `optional string user_id`（可信服务端代报某用户事件，归属到 `user_days`/`first_seen` 等指标）。目标未给出统一元素类型是否包含 `user_id`，且 §4.1.4 `laneSpec` 列表**没有列 `IngestEvents`**。
- **受影响场景**：若合并消息含 `user_id` 且 handler 不对 user lane 强制覆盖/清空该字段，普通登录用户可批量上报 `user_id=受害者` 的事件污染他人归因、活跃与留存指标；若合并消息删掉 `user_id`，服务端 SDK/后端服务按用户代报事件的能力丢失（业务范围缩水）。
- **最小修复建议**：在 `laneSpec` 显式列出 `IngestEvents`：统一事件元素保留 `user_id` 字段但仅对 admin/scope lane 生效，`principal_kind(user)` lane 强制用 principal 自身 `user_id` 覆盖或拒绝携带非本人 `user_id`；为此加越权注入测试。

### M-02 `AnalyticsService.QueryAnalytics` 合并 3 种请求/响应，notes 漏关键参数且无输出 oneof 字段名
- **严重度**：Medium
- **证据级别**：【源码实证】
- **终稿主张**：契约 JSON `QueryAnalytics`：`POST /v1/analytics:query`，notes `{time_range, event?, filters?, oneof query: overview | timeseries | breakdown} → 对应聚合结果`（`change_note` 声称“oneof 强类型区分返回结构”）。
- **反证**：源三个请求 `QueryTimeseriesRequest`（有 **`names[]`** 数组支持最多 10 个指标同时聚合、**`granularity`** 粒度）、`QueryBreakdownRequest`（有 **`name`**、**`prop_key`**、**`top_n`**）字段各异；目标 notes 写 `event?`（单数）和 `filters?`（源请求根本没有名为 `filters` 的字段），把 `names[]`、`granularity`、`prop_key`、`top_n` 全漏掉。三个源响应分别是 `AnalyticsOverview`、`QueryTimeseriesResponse`、`QueryBreakdownResponse` 三种结构，目标只写“对应聚合结果”而没有给出 response `oneof result` 的具体分支字段名。protobuf 响应若没有 `oneof` 或确定的包装字段，只靠注释“对应聚合结果”无法实现强类型编解码，TS 生成器也无法生成判别类型。
- **受影响场景**：Console 数据分析页（使用 `QueryBreakdown`/`QueryTimeseries`）或 OpenAPI/SDK 用户无法按多事件名、粒度或属性 topN 查询；响应字段结构不定导致前端解析出错。
- **最小修复建议**：按源 proto 完整列出 `QueryAnalyticsRequest` 的 `oneof query` 三个分支消息类型（原样内嵌源 `GetOverview`/`QueryTimeseries`/`QueryBreakdown` 字段或独立 Branch message 全量保留字段），并在 `QueryAnalyticsResponse` 明确定义 `oneof result { AnalyticsOverview overview = ...; QueryTimeseriesResponse timeseries = ...; QueryBreakdownResponse breakdown = ...; }`（同步写明 TS 扁平解析规则）。

### M-03 多处合并 notes 与源 proto 字段/响应结构不符，或漏关键参数（清单实证）
- **严重度**：Medium
- **证据级别**：【源码实证】
- **终稿主张**：契约 JSON 各项 `request_notes` 与 §4.2 表（均标注为“单源路径/字段平移”或合并映射说明）。
- **反证**（逐项附源证据）：
  1. **`DocumentsService.BulkWriteDocuments`**：notes 写 `update(filter/ids, data/array_updates) | delete(filter/ids) → 批量结果（成功数/失败明细）`。源 `BulkUpdateDocumentsRequest`（`proto/server/v1/databases.proto:1004-1012`）只有 `document_ids`（**无 `filter`**，**无 `array_updates`**，只有 `data`/`permissions`/`request_id`）；`BulkDeleteDocumentsRequest`（:1014-1020）只有 `document_ids`/`request_id`；返回 `BulkDocumentsResponse` 只有 **`int64 affected`**（:1021），**没有失败明细**。若按 notes 实现 `filter` 批量更新/删除，属于超出源权限与业务边界的“隐式全表批量写”扩张（危险）；若不实现，notes 与 TS/Go 生成类型不符。
  2. **`DocumentsService.UpdateDocument` / `DeleteDocument`**：notes 把 OCC 字段写成 `expected_version`，源 `UpdateDocumentRequest`（`proto/client/v1/databases.proto:207`）与 `DeleteDocumentRequest` 的 OCC 字段名是 **`version`**（字段 7）。更名本身内测允许，但 codemod 与 `CreateDocument` notes 提到的 `_version` 命名体系不统一，必须列入更名表。
  3. **`WebhooksService.CreateWebhook`**：notes 写 `→ Webhook（含一次性 secret）`，但 `proto/server/v1/webhooks.proto:302-317` 的 `Webhook` message **没有 `secret` 字段**（只有 `secret_fingerprint` 字段 6），一次性明文 secret 原本放在独立包装消息 `CreateWebhookResponse { webhook, secret }`（:320）中返回。若照 notes 直接返回裸 `Webhook` 会丢一次性密钥；若图省事往通用 `Webhook` 加 `secret` 字段，则所有 `GetWebhook`/`ListWebhooks` 返回结构都被污染（一旦序列化逻辑失误增加 secret 泄露面）。应明确返回类型为含 `{webhook, secret}` 的 Response 包装。
  4. **`LeaderboardsService.VoidSettlement` / `RerunSettlement`**：notes 写 `→ Settlement`，源返回类型却是空消息 **`LeaderboardSettlementAck {}`**（`proto/console/v1/leaderboards.proto:327`），源根本没有 `Settlement` 返回结构。同时 `policy` 为 `permission(owner)`（需与源核对是否一致：源 console policy 若也是 `permission(owner)` 则 policy 无误，仅返回类型错误）。
  5. **`LeaderboardsService.SubmitScore`**：notes 把源字段 `value` 改名 `score`，并省略源请求的 `tiebreak_value`、`period`、`request_id`（幂等键），也未给出 `subject_id?` 之外的其余字段迁移对照。
  6. **`AssetsService.ListAssets` / `ListAssetLedger`**：`ListAssets` notes `{owner_id?, def_code?, 分页}` 漏掉源 `ListDefAssetsRequest`（`proto/server/v1/assets.proto:483-491`）的 **`sort_order`**（时间排序方向，缺省 DESC），并把 `ListDefAssets` 的 `def_id` 寻址键改成 `def_code`（旧调用方只持 `def_id` 时无映射）；`ListAssetLedger` 漏掉源 `ListUserLedgerRequest`（:466-475）的 **`ascending`**（注意 `ascending` 影响 keyset 分页游标 token 的方向绑定，跨方向复用 token 会报错或错序）。
  7. **`AssetsService.UpdateHolding`**：源 `Mutate` 的 `idempotency_key` 是关键防重参数，目标 notes 标成 `idempotency_key?` 可选，且 `PATCH` 同时承载改属性（level/metadata/expires_at）与立即过期（`expire=true`），多字段组合互斥规则未定义。
  8. **`SubscriptionsService.Subscribe`**：notes 写 `→ Subscription + Checkout 参数`，源 `SubscribeResponse` 明确是 `{subscription, idempotent_replay, payment_url, order_id}`；若生成器只按文字生成 `Subscription` 字段或平铺未命名结构，会丢 `payment_url`/`order_id`/`idempotent_replay` 导致支付跳转失败。
  9. **`GroupsService.GetGroup` / `CreateGroup` 的 `prefs`**：`GetGroup` notes 写 `→ Group（含 preferences/prefs）`、`CreateGroup` notes 写 `name/preferences?`，但三个 `Group` proto（`proto/server/v1/groups.proto:286-293`、`proto/client/v1/groups.proto:170-176`、`proto/shared/v1/entities.proto:35-42`）**全都没有 `prefs`/`preferences` 字段**（领域模型 `g.Prefs` 存在，但 proto 出口从未暴露；`GetGroupPrefs` 原本返回独立 `GetGroupPrefsResponse{Struct prefs}`）。合并 `GetGroup` 后若要兑现 `Group` 内含 `prefs`，必须给 `Group` message 新增字段（并处理 Q-19 对端用户剔除管理 `prefs` 的要求），否则 notes 承诺的返回字段在 proto 中不存在。`UpdateGroup` 同理：路径参数是 `{id}` 而 notes 写字段 `{group_id}`，prefs 从源必填整体覆盖变成 `optional` 后 merge/replace 语义未说明。
- **受影响场景**：按 notes 生成 proto 或实现 handler 时出现字段缺失（一次性 webhook secret、分页排序方向、OCC 版本号、支付回跳 URL）、类型对不上、或误把批量操作开放给 `filter` 条件删改。
- **最小修复建议**：废弃自由文本 notes 作为消息结构来源；用脚本从 `tw_proto_dump.json` 提取每个源请求/响应的**精确字段名、类型、字段号、optional/oneof 属性**生成目标消息骨架，仅对终稿明确批准的字段更名表做机械重命名，所有字段变更写入 codemod 映射表。

### M-04 Q-16 `OptionalPublic`“无效/过期凭证一律 401”与 `/v1/auth/*` 多 cookie 401 可能锁死带过期 HttpOnly cookie 的重新登录与登出
- **严重度**：Medium
- **证据级别**：【逻辑推演】（基于源码现状与终稿明确规则）
- **终稿主张**：§4.3.2（终稿 md:653-657）与 Q-16（:1247）：带无效/过期凭证访问 anonymous 接口一律 401（源 `servePublic` 在 `internal/api/interceptor/jwt.go:254-276` 是显式允许过期/无效 Bearer/cookie 降级匿名，注释说明“不破坏公开页过期会话浏览”）；多 session cookie 在写操作与所有 `/v1/auth/*` 端点直接 401。
- **反证**：浏览器端 session cookie（如 `TORCHWOOD_session_<project>`、Console cookie）是 **HttpOnly**（`internal/api/serverhttp/oauth_handler.go` 种 `Path=/` 的 session cookie），前端 JS 无法主动删除。
  - 场景 A：用户 cookie 过期后打开登录页，前端调 `AuthService.SignIn`（`POST /v1/auth/sessions`，policy `anonymous`）想重新登录拿新 cookie——请求自动携带旧过期 cookie 和/或新旧多项目 cookie，按 Q-16 规则被 Authn 401 拦截，**永远到不了 SignIn handler 签发新 cookie 覆盖旧 cookie**（死循环，用户只能手动清浏览器全部站点数据）。
  - 场景 B：同一浏览器有多个项目的 session cookie 时调 `SignOut`（`POST /v1/auth/sign-out`）或 `RefreshToken`（`POST /v1/auth/token:refresh`，路径在 `/v1/auth/*` 下），按“所有 `/v1/auth/*` 多 cookie 直接 401”规则拒绝——用户**无法通过 API 登出或刷新**来清理状态。
  - 场景 C：公开 bucket 裸下载若外层统一套 anonymous 拒绝降级，带过期 cookie 的匿名访客下载公开资源也会 401 而非匿名下载（与源 `resolveReadContext` 降级语义冲突）。
- **受影响场景**：Web 端用户长时间未操作后回来登录、多项目切换后登出、公开资源链接在浏览器残留过期 cookie 时下载失败。
- **最小修复建议**：对认证自证入口（`SignIn`/`CreateSession`/`SignUp`/`RefreshToken`/`StartChallenge`/`CompleteChallenge`/`OAuth callback`/`SignOut`）制定显式例外规则：携带的过期/无效会话凭证直接忽略并当作匿名处理（新 session 下发时覆盖同名 cookie），`SignOut` 对多 cookie 按目标项目精确删除而非拒绝；公开 Storage 下载保留 handler 内降级逻辑。补“过期 cookie 重新登录成功”“多 cookie 登出成功”端到端浏览器测试。

### M-05 裸 HTTP 运维流的退出码映射与 `RPCExitCode` 实现不自洽；`invokeClient` 丢弃父 context 使 Ctrl+C 无法取消 RPC
- **严重度**：Medium
- **证据级别**：【源码实证】
- **终稿主张**：§6.3.3（终稿 md:1171）：“退出码契约严格不变：`0` 成功 / `1` 一般错误 / `2` 对应 40x（通过 `commands.ExitCode` 的 `RPCExitCode` 钩子对 HTTP 非 2xx 响应同样映射：400/401/403/404/409/422 等 4xx → `2`，5xx → `3`，429 → `4`）”；同节声称 signal ctx 贯穿所有 `verb.Run` 使 Ctrl+C 能取消在途请求。
- **反证**：
  1. `cli/root.go:211-220` 的 `RPCExitCode` 只识别 `*rpcError`，并把 `re.cause` 交给 `server.HTTPErrorClass`；而 `sdk/go/server/errors.go:36-48` 的 `HTTPErrorClass(err)` **只看 `status.Code(err)`（gRPC status code）**，对普通 Go `fmt.Errorf`/`errors.New`（非 gRPC status）一律返回 `Unknown` 对应退出码 **3**。如果新 SDK 的流式 HTTP helper 收到 HTTP 400/401/403/404/422 时只是 `fmt.Errorf("status %d: %s")` 而不显式把 HTTP status 映射成对应 gRPC `codes.Code`（`InvalidArgument`/`Unauthenticated`/`PermissionDenied`/`NotFound` 等）封装进 error，`RPCExitCode` 会把所有 4xx 全部退成 **3** 而非承诺的 **2**。
  2. **错误体格式双轨**：网关错误经 `cmd/server/internal/runtime/errors.go` 的 `HTTPErrorHandler` 输出嵌套结构 `{"error":{"code":"...","message":"..."}}`（非 grpc-gateway 默认 `{"code":3}`），而 CSRF/裸 `http.Error`（若 F-09 未强制交付）输出纯文本。F-09（统一 CSRF ErrorWriter 为 JSON 错误体）在 §7 阶段 1（终稿 md:1219）只被列为 **“按需把本批用到的 F-04…F-09 一并放进 v0.7.0”**，并未锁定必交付。若 CLI 用固定 JSON parser 解析所有非 2xx body，遇到纯文本 403 会解析失败并丢失原始错误原因。
  3. **signal ctx 断链**：`cli/output.go:46` `invokeClient` 内部写死 `ctx, cancel := context.WithTimeout(context.Background(), g.timeoutDur)`，丢弃了上层 `verb.Run` 传进来的父 context！即使外层用 `signal.NotifyContext` 捕获 Ctrl+C 并 cancel 父 ctx，133 处普通命令走的 `invoke`/`invokeClient` 根本收不到取消信号，只能等满 `--timeout`（或直到 TCP 断开），与 §6.3.3 的“signal ctx 贯穿取消”承诺不符。
  4. 另注意：`mux.HandlePath` 注册的是 HTTP handler，不会自动经过 gRPC server 的 interceptor 链；§4.3.5/§6.3.2 只提了包 `authz.HTTPMiddleware`，还必须明确在其之前包 **HTTP Authn 中间件**（解析 cookie/Bearer/`X-Api-Key` 并注入 Principal 到 ctx）与 rate-limit，否则 `authz` 拿到的 Principal 为空。同时 `HandlePath` 回调里不能直接用 `r.PathValue`（终稿 :1143 已正确指出要用第三参 `pathParams`，此点核验无误）。
- **受影响场景**：运维在脚本里依赖退出码 `2`（客户端错误不重试）/`3`（服务端故障可重试）做自动决策，结果权限不足（401/403）或参数错误（400）全部拿到退出码 `3` 触发盲目重试；大导出/导入时按 Ctrl+C 前端命令不退出，后台流还在跑；若外层 Authn 漏接导致所有请求 401。
- **最小修复建议**：在 SDK 流式 HTTP helper 中把 HTTP status 显式映射为标准 gRPC status error（或用支持 HTTP status 分类的错误类型并让 `HTTPErrorClass` 同时识别 HTTP status code），同时兼容解析 `{"error":{...}}` 嵌套体与纯文本 fallback（把 F-09 从“按需”提为阶段 1 必交付）；修改 `cli/output.go:46` 为 `context.WithTimeout(parentCtx, ...)` 把 `verb.Run` 的 ctx 传进 `invokeClient`；在 `HandlePath` 注册包装器中明确 `HTTP Authn → HTTP RateLimit → HTTP Authz → handler` 顺序并写测试断言未认证请求返回 401。

### M-06 流式 `:import` 部分批次已提交不可回滚，大文件断连无断点续传；长 DDL 与 `projectschema.Apply` 挤在常驻 server HTTP 请求生命周期内
- **严重度**：Medium
- **证据级别**：【源码实证】
- **终稿主张**：§6.3.2（终稿 md:1145-1156）：`POST /v1/projects/{id}:import` 走 NDJSON 流，复用运行连接池与既有 `ImportProjectStream` 逻辑，仅去掉 CLI 直连 DB，业务不变。
- **反证**：
  - 源 `internal/infra/documentdb/import.go` 的导入模型是按集合先 DROP CASCADE 再分批写入（批大小约 500 行/事务），每批独立事务提交；客户端断连时只能回滚**当前未提交批**，前面已提交批次和已 DROP 重建的集合无法回滚。
  - 原 CLI 直连 DB 断流是本地进程到 DB 的局域网长连接；改成 CLI → HTTP（公网/反向代理）→ server 内部流 后，多了一层代理空闲超时/网关 body 缓冲（虽然终稿注明路由不加 60s 缓冲超时、写了 `adminStreamPathRe` 放行，但**前置 nginx/ingress/Caddy 的 `proxy_read_timeout` / body buffering 配置并未在 §7 或部署清单中给出同步修改要求**）。
  - `ImportProject` 导入前还会先跑 `projectschema.Apply(ctx, db, projectID)`（`import.go:87`）和 owner DDL 事务（:113, :167）。若外层 HTTP 中间件或连接池对 session 设置了短 `statement_timeout`/`lock_timeout`（BUG-10 正是连接池参数污染问题），长迁移会直接超时失败并留下半导入状态；且 NDJSON 协议没有分块 offset 确认/续传游标，失败后客户端只能从头重传（而重传又会再次 DROP 已部分成功的集合）。
- **受影响场景**：GB 级项目备份通过公网 HTTP 导入时，因代理 60s 超时或网络抖动中途断开，已 DROP 的集合只恢复了一半，业务表数据残缺；运维重新执行导入又从头清空重灌。
- **最小修复建议**：在 §6.3.2 明确部署代理层（dokploy/nginx/ingress）对 `:import`/`:export` 路由关闭请求体缓冲与放宽读超时；服务端导入在写任何数据前先完整接收并校验 manifest（或采用“上传临时表/暂存区 → 校验完整后原子切换/短事务合并”架构），若短期做不到原子切换，必须在 API 文档与 CLI 输出显著标注“导入非原子、中断需整包重跑”，并支持服务端内部独立超时预算（脱离 HTTP client cancel 的短宽限期或异步 Job 模式）。

### M-07 Runbook §6.4 映射细节与源 `runbookVerbSpecs`/proto 字段不一致
- **严重度**：Medium
- **证据级别**：【源码实证】
- **终稿主张**：§6.4 动词表（终稿 md:1183-1190）：
  - 动词 3 `create_collection` 写 `DatabasesService.CreateCollection + 内嵌 attributes[]/indexes[] 通过 ApplySchemaChanges 逐个子项构造 changes`；
  - 动词 4 `update_collection` 写“YAML `id` 映射 `collection_id`”；
  - 动词 10 `delete_index` 写 `changes: [{delete_index: {index_id: body["index_id"]}}]`（目标字段名定稿为 `index_id`）。
- **反证**：
  - 源 `runbookVerbSpecs`（`internal/pkg/runbook/runbook_reconcile.go:93,104,111,125,133,141,153`）中 collection 类动词的**必填 YAML 键本来就叫 `collection_id`**（`{name: "collection_id", kind: runbookFieldString, required: true}`）；源 `update_collection`  YAML 里并不是用 `id` 键（代码 :309 注释还专门解释为什么报错提示要帮用户区分把 `id` 拼成 `collection_id` 的情况）。终稿写“YAML `id` 映射 `collection_id`”会让作者把 YAML 键改成 `id`，破坏现有 YAML 文件的兼容（checksum 不变但 body 解析报错）或迷惑实现者。
  - 源 `CreateCollectionRequest`（`proto/server/v1/databases.proto` message 定义）字段只有 `database_id, id, name, permissions, document_security`，**本来就不含内嵌 `attributes`/`indexes` 字段**！现有引擎在发送 `CreateCollection` 前就是先剥离 `attributes`/`indexes` 再单独发属性/索引 RPC（`runbook_reconcile.go:21-22` 注释与 :261,273 注释自证）。终稿表述“`CreateCollection` + 内嵌 `attributes[]`/`indexes[]` 通过 `ApplySchemaChanges`”容易被误读成给 `CreateCollectionRequest` 新增内嵌字段并在 handler 内建属性——若 handler 内建了属性，随后 Runbook 引擎再调 `ApplySchemaChanges` 建同名属性就会撞 `AlreadyExists` 或走重入比较分支。另外 `delete_index` 的 YAML body 源键名（`runbookVerbSpecs["delete_index"]`）需与 `body["index_id"]` 对齐核实（源 `GetCollection` 中索引主键字段名是 `id`）。
- **受影响场景**：实施者按字面给 `UpdateCollection` 找 YAML `id` 导致所有现存 `update_collection` YAML（实际键为 `collection_id`）失效；或给 `CreateCollection` 增加内嵌字段后造成属性/索引双重创建。
- **最小修复建议**：把动词 4 更正为“YAML `collection_id` 直传目标 `collection_id`（兼容或更正文案）”；明确 `CreateCollectionRequest` **不加**内嵌 `attributes`/`indexes` 字段，引擎维持现有“先剥离内嵌声明 → 调 `CreateCollection` → 属性纯批 `ApplySchemaChanges` → 索引纯批 `ApplySchemaChanges`”顺序，并在动词 10 明确从源 YAML 键（核实是 `id` 还是 `index_id`）映射到 `DeleteIndexSpec` 字段的精确表达式。

### M-08 文档内部模型/命名前后不一，增加 codemod 与生成器实现错误率
- **严重度**：Medium
- **证据级别**：【源码实证】
- **终稿主张**：§4.2 全表、§4.4 模型、§6.1 codemod 示例、§6.2 Filter 说明。
- **反证**：
  1. `ApplySchemaChanges` 返回类型：§4.2 表（终稿 md:443 附近）与契约 JSON `request_notes` 写返回 `Collection`（“应用后完整 Collection”），但 §4.4.3 proto 代码块（:755-759）写的是 `rpc ApplySchemaChanges(...) returns (ApplySchemaChangesResponse)`（含多个子项结果字段）。Runbook §6.4 与 Go/TS 调用方按哪一个生成类型不一致。
  2. `FilterOp` 与 `Query` 描述失实：§6.2.3 只示意性列了部分 `FilterOp` 枚举值（编到约 15 号，注释说以源 23 个算子全量对照表为准），**文档和 JSON 均未附 23→枚举号的完整对照表**；`Comparison.values` 由 `repeated string` 改为 `repeated google.protobuf.Value` 后，数字/布尔与字符串的 coercion 规则未定义（`Value` 默认解析字符串 `"1"` 会成 string，传 number `1` 成 number，SQL 比较类型不一致）。§6.2.3 还声称要清理 `Query` 的 `Filter`/`Filters` 双字段，但源 `shared.v1.Query` 只有一个 `filter` 字段（`queries` 字段早已 `reserved`，不存在 `Filters` 双字段）。经核实“唯一消费字符串 `queries` 的是 `ListUsers`”这一点属实（`rejectListQueries` 已拒绝 storage/groups 的 `queries`）。
  3. `CreateDocument` codemod 示例写“`CreateDocument` 参数 `id` → `document_id`”，但源 `CreateDocumentRequest`（`proto/client/v1/databases.proto:193`）的 3 号字段**本来就叫 `document_id`**（client 与 server 源均是 `document_id`），示例张冠李戴。
  4. `ListChanges`：JSON `http_path` 为 `/v1/databases/.../changes`，而现有 CLI stderr（`cli/admin_export_import.go:87`）提示语写的 `incremental resume: :changes?since_seq=` 本就不是真实 REST 路径（源 gRPC verb 是 `:changes` 还是 path `changes` 需按源 proto 注解为准，notes 里同时写“路径保留源 `:changes` 后缀形式”自相矛盾）。
- **受影响场景**：按 codemod 机械替换的开发者把正确的 `document_id` 改错、或按 `Collection` 写 `.collection` 访问而 handler 返回 `ApplySchemaChangesResponse`；Filter 算子枚举号与 coercion 歧义导致查询条件静默翻译错（如把 `NOT_EQUAL` 映射成别的枚举号）。
- **最小修复建议**：在终稿附录或 JSON 附结构化 `field_renames` 与完整 23 算子 `old oneof case → FilterOp enum number + value type coercion` 表；统一 `ApplySchemaChangesResponse`（同步更新 §4.2 表、JSON notes 与 §6.4）；更正 codemod 示例与 `Query` 字段描述。

---

## 5. Low（低严重度 / 工程规范问题）

### L-01 契约 JSON `sources` 使用非全名短前缀，机器直接对照 protoregistry 会误判全部缺失
- **严重度**：Low
- **证据级别**：【实测复现】
- **终稿主张**：JSON `sources` 作为契约溯源字段供工具/审计消费。
- **反证**：JSON 中写的是 `"client.AccountService.SignUp"`、`"server.UsersService.GetUser"`，而 proto 包全名是 `torchwood.client.v1.AccountService.SignUp`（`protoregistry.GlobalFiles` 与 gRPC FullMethod `/torchwood.server.v1.Service/Method` 的命名体系）。审计首轮脚本未做前缀映射前 265 条全部报“未映射”，需硬编码 `client.` → `torchwood.client.v1.` 等三条规则才能正确对集。
- **受影响场景**：外部团队或 CI 写校验脚本按 proto 全名消费 `sources` 时全部误报；同时 `client.AccountService.CreateEmailOTP` 与 `server...` 同名短服务在更大范围下易混淆。
- **最小修复建议**：在 JSON 中改用完整 proto 全名（如 `torchwood.server.v1.UsersService/GetUser`），或额外增加 `source_full_methods` 数组字段，保持 `sources` 向后兼容。

### L-02 CLI 帮助提示残留点号 scope 与旧路径文案
- **严重度**：Low
- **证据级别**：【源码实证】
- **终稿主张**：§4.3.4 scope 统一为 `resource:op` 冒号格式。
- **反证**：`cli/output.go:101` `formatRPCError` 的 hint 仍硬编码 `"check the API key's scopes (e.g. users.read / users.write, or * / all)"`；`cli/rpc.go` 与 `cli/admin_export_import.go:87` 的示例/提示仍写旧全名或 `:changes` 伪路径。
- **受影响场景**：运维按错误提示去 Console 给 API Key 配 `users.read`（而非 `users:read`），配完依旧 403。
- **最小修复建议**：阶段 4 CLI 迁移时全局 grep 替换 `users.read`/`users.write` 等点号提示为冒号格式，并更新 `cli/rpc.go` 示例 FullMethod。

### L-03 独立 `sdk/go` module 与 Console embed 构建门禁未在每批统一锁定
- **严重度**：Low
- **证据级别**：【源码实证】
- **终稿主张**：§7 各批验收门禁分散写在表格里。
- **反证**：好的一面是 `mise.toml:146` 的 `build` 任务本身已经 `depends = ["console:build"]`，所以走 `mise run build` 不会打出嵌了旧 Console 的 server 二进制（未攻破“漏配 console:build 依赖”的怀疑）。但阶段 4 门禁文本只写 `go test ./...` 和前端 build，未统一要求 `mise run build` 与 `mise run test:sdk-go`（根 `go build ./...` 与 `go test ./...` 均不会进入独立 module `sdk/go`）。另外 `sdk/go/go.mod` 自带 `replace` 与全零 pseudo-version 的本地联调配置，对外发布 tag 时仍需 `dropreplace` 流程（终稿 §3.3 只对框架仓明确提了 `dropreplace` + `GOWORK=off`）。
- **受影响场景**：独立 Go SDK 编译断在批次 3/4 未被发现；发版 SDK tag 后外部用户 `go get` 拉不到本地 `replace` 路径。
- **最小修复建议**：在 §7 每一批门禁末尾统一追加“根 `go build ./...` + `mise run test:sdk-go` + `mise run build`”，并把 `sdk/go` 发版 `dropreplace` 检查写进发布 Runbook。

---

## 6. 业务完整性合并疑点总表（全部 51 个多源合并组 + 关键单源改名项）

下表覆盖契约 JSON **全部 51 个多源合并目标**（133 个源引用），标明每一组合并的业务完整性风险与报告条目索引。外层 policy 为源 DNF 并集仅代表“外层门没关小”，不代表字段/handler 语义未丢。

| # | 目标 RPC | 源数 | HTTP | 源方法（末段） | 业务完整性结论与风险索引 |
|---:|---|---:|---|---|---|
| 1 | `AuthService.CreateSession` | 8 | `POST /v1/auth/sessions` | `SignIn, CreateEmailOTPSession, CreatePhoneOTPSession, CreateOAuth2TokenSession, UpdateMagicURLSession, CreateWeChatMiniProgramSession, CreateAnonymousSession, CreateMFASession` | **有风险（H-10、BL-02 关联）**：8 源压 7 命名分支，`otp` 分支 email/phone 字段消歧未定义；`project_id` 与源 `account`/`url` 等字段未在 notes 列全；响应 `account`→`user` 更名未进 codemod。8 种登录方式（密码、邮箱 OTP、手机 OTP、OAuth token、Magic URL、微信小程序、匿名、MFA 二步）在源列表中全部保留，需保证分支字段一一承载。 |
| 2 | `AuthService.StartChallenge` | 7 | `POST /v1/auth/challenges` | `CreateEmailOTP, CreatePhoneOTP, CreateMagicURLSession, CreateVerification, CreateRecovery, CreateOAuth2Session, CreateOAuth2LinkSession` | **有风险（BL-02、H-10、M-04）**：notes 漏 `project_id` 与 OAuth `success`/`failure`；Q-04 选 B 的第 8 分支 `email_change` 在 JSON 缺失且 `branchDecider` 依赖的 `metadata.authz_mode=branch` 不在 JSON 中；`email_verify` 源 `CreateVerification` 与 `oauth_link_authorize` 源 `CreateOAuth2LinkSession` 实为需登录分支，靠 branchDecider 守，JSON 无 metadata 时极易漏配。 |
| 3 | `AuthService.CompleteChallenge` | 3 | `POST /v1/auth/challenges:complete` | `UpdateVerification, UpdateRecovery, ConfirmEmailChange` | **严重风险（BL-02、H-10）**：JSON notes 多出匿名 `oauth_link` 分支（违背拆回 #2）；漏 `project_id`；响应改为 `{user?}` 包装改变源直接返回 `Account`/`Empty` 的形状。 |
| 4 | `UsersService.GetUser` | 3 | `GET /v1/users/{id}` | `GetUser, Me, GetPrefs` | **严重风险（H-08）**：user lane 访问任意 `{id}` 未强制本人；源 `GetPrefs` 只返回 prefs，目标返回完整 `User` 且含 `labels`；需保证 `me` 解析。 |
| 5 | `UsersService.UpdateUser` | 3 | `PATCH /v1/users/{id}` | `UpdateUser, UpdateAccount, UpdatePrefs` | **严重风险（BL-01、BL-02、H-08）**：Q-17 剥离 `password` 后自助改密断链（BL-01）；`password`/`old_password`/`url` 移除需确认 `UpdateAccount` 换邮箱 `url` 已完整由 `StartChallenge(email_change)` 承接（否则换邮箱断）；`email` 与 Q-17 冲突；user lane 任意 `{id}` 风险；`prefs` merge vs replace 语义需按源 `UpdatePrefs` 确认（源是整体覆盖还是 deep merge 必须在 `UpdateUser` 保持同样语义，否则部分更新清空用户偏好其他键）。 |
| 6 | `UsersService.ListSessions` | 2 | `GET /v1/users/{id}/sessions` | `ListUserSessions, ListSessions` | **有风险（H-08）**：user lane 任意 `{id}` 越权看别人活跃会话列表风险。 |
| 7 | `UsersService.DeleteSessions` | 3 | `POST /v1/users/{id}/sessions:delete` | `DeleteSession, DeleteSessions, DeleteUserSession` | **有风险（H-08）**：user lane 任意 `{id}` 越权踢别人会话风险；`session_ids[] | all | except_current` 组合互斥校验需明确（源三个请求分别是单删、全删/带排除，合并后需校验 `all=false` 时 `session_ids` 非空，避免空请求误全删）。 |
| 8 | `DatabasesService.ApplySchemaChanges` | 7 | `PUT .../schema` | `CreateAttribute, DeleteAttribute, RestoreAttribute, RetireAttribute, MigrateAttribute, CreateIndex, DeleteIndex` | **有风险（M-07、M-08）**：7 个操作收进 `changes[]` 但 §6.4 又规定属性与索引**禁混批**——契约需明确“服务端遇混合批是拒绝（InvalidArgument）还是自动拆事务”（若自动拆事务就违背“单事务原子顺序执行，失败全回滚”承诺！）。**这是新发现的契约内部矛盾**：JSON notes 写“单事务原子顺序执行，失败全回滚”，§6.4 写“属性子项与索引子项分开批调用！遵守禁混批规则”。若 7 个源操作里含索引 CIC（在线并发建索引不能在事务内回滚），“单事务原子执行、失败全回滚”对含索引的批次根本无法兑现，必须在文档明确哪些 Spec 可混批、哪些仅同事务。返回类型 `Collection` vs `ApplySchemaChangesResponse` 不一致。 |
| 9 | `DocumentsService.CreateDocument` | 2 | `POST .../documents` | client/server `CreateDocument` | **低风险但需核对 lane**：源 client 支持 `owner_id` 强制本人上下文？JSON notes 写“可选 `owner` 上下文”——若 user lane 可传 `owner` 上下文伪造文档属主，属越权；需 laneSpec 限定 `owner` 字段仅管理 lane 可用。codemod `id`→`document_id` 示例错误（M-08）。 |
| 10 | `DocumentsService.GetDocument` | 2 | `GET .../documents/{document_id}` | client/server `GetDocument` | **需核对 lane（H-02）**：policy 改为 `anonymous` 后原 server API Key 与 execution token 读取路径的 RLS 角色是否等价需验证；user lane 走 RLS 无虞。 |
| 11 | `DocumentsService.ListDocuments` | 4 | `GET .../documents` | client/server `ListDocuments, CountDocuments` | **严重风险（H-02）**：砍 POST `:list`/`body:"query"` 与 `:count` 绑定，复杂嵌套 Filter 和带过滤 count 在 HTTP/OpenAPI 丢失；`count_only` 响应能否同时满足源 `CountDocumentsResponse` 字段名需明确（原调用方读 `count` 还是 `total_count`？JSON 写 `total_count`，需核对源 `CountDocumentsResponse` 字段名并给 codemod）。 |
| 12 | `DocumentsService.UpdateDocument` | 2 | `PATCH .../documents/{document_id}` | client/server `UpdateDocument` | **低风险**：`increment`/`array_updates` 源确有（字段 6/9），`version`→`expected_version` 更名需入 codemod（M-03）；确认 user lane `data` 不允许覆盖 `_acl`/系统字段（源由服务端保护，保留即可）。 |
| 13 | `DocumentsService.UpsertDocument` | 2 | `PUT .../documents/{document_id}` | client/server `UpsertDocument` | **低风险**：notes 写“data / array_updates + 冲突分支”需核对源 `UpsertDocumentRequest` 是否也有 `increment`/`permissions`/`version` 等字段未列全；按源字段完整平移即可。 |
| 14 | `DocumentsService.DeleteDocument` | 2 | `DELETE .../documents/{document_id}` | client/server `DeleteDocument` | **低风险**：OCC 字段名 `version`→`expected_version` 入 codemod（M-03）。 |
| 15 | `DocumentsService.ListChanges` | 2 | `GET .../changes` | client/server `ListChanges` | **低风险（M-08）**：notes 对 `:changes` 后缀的描述自相矛盾，需以源 proto HttpRule 真实 path 为准统一。 |
| 16 | `DocumentsService.BulkWriteDocuments` | 2 | `POST .../documents:bulk-write` | server `BulkUpdateDocuments, BulkDeleteDocuments` | **有风险（M-03）**：notes 臆造源没有的 `filter` 批量条件与 `array_updates`、以及源没有的“失败明细”（源只按 `document_ids` 批处理并返回 `affected` 和 `request_id` 幂等）；notes 漏 `permissions` 与 `request_id` 幂等键（若漏 `request_id` 重试会重复执行批量写）。 |
| 17 | `FunctionsService.UpdateFunction` | 2 | `PATCH /v1/functions/{function_id}` | server `UpdateFunction, SetFunctionScopes` | **需核对字段**：源 `SetFunctionScopes` 是独立设置 scopes 的 RPC（鉴权或权限较高），目标 `UpdateFunction` policy 需为源两者 policy 的并集且 `scopes` 字段在管理 lane 可改、普通字段互不影响；外层 policy 已是并集，需在 `laneSpec` 明确 `scopes` 的白名单角色。 |
| 18 | `FunctionsService.RotateFunctionToken` | 2 | `POST .../functions/{function_id}:rotate-token` | `RotateFunctionSecret, RotateFunctionTriggerToken` | **需核对返回类型与分支**：源两个 RPC 旋转的是不同凭证（函数调用 secret vs HTTP trigger token），返回值字段不同；目标合并为 1 个 RPC 需用显式 `kind` 参数区分并保证响应同时能承载两种凭证（或各自子结构），JSON notes 未列清楚，易丢其中一种轮换能力。 |
| 19 | `GroupsService.CreateGroup` | 2 | `POST /v1/groups` | client/server `CreateGroup` | **低风险（M-03）**：notes 写 `preferences?` 但 `Group` proto 无 prefs 字段，需明确是否新增字段；源 client 自动把创建者设为 owner 的逻辑在 user lane 必须保留（不能被 `permissions` 参数绕过）。 |
| 20 | `GroupsService.ListGroups` | 2 | `GET /v1/groups` | client/server `ListGroups` | **有风险（BL-02）**：JSON notes“普通用户只看所在组”与 Q-19 推荐 A（保留源全项目列表可见）冲突；按 notes 实现会砍组发现能力。 |
| 21 | `GroupsService.GetGroup` | 3 | `GET /v1/groups/{id}` | client/server `GetGroup, GetGroupPrefs` | **有风险（M-03）**：notes 承诺 `Group` 含 `prefs`，但 `Group` proto 无此字段；若不新增字段则 `GetGroupPrefs` 的读取能力在返回类型上丢失（调用方以前调 `GetGroupPrefs` 拿 `{prefs}`，现在调 `GetGroup` 拿到不含 prefs 的 Group）。同时注意 Q-19 A 要求端用户响应剔除管理 `prefs`——这里又出现矛盾：**Q-19 A 要求端用户响应剔除管理 `prefs`，而 `GetGroup` notes 却把 `GetGroupPrefs` 并进 `GetGroup` 并说返回 `Group（含 preferences/prefs）`**！普通用户原本调源 client 有没有 `GetGroupPrefs`？源列表显示 `GetGroupPrefs` 只有 `server.GroupsService.GetGroupPrefs` 一个源，policy 是管理面，那 user lane 拿到 `GetGroup` 不应含管理 prefs——正好说明合并后 user lane 本就不该靠它读 prefs，notes 必须写清 lane 差异。 |
| 22 | `GroupsService.DeleteGroup` | 2 | `DELETE /v1/groups/{id}` | client/server `DeleteGroup` | **低风险（已核验）**：policy 含 `principal_kind(user)`，源 client app `DeleteGroup`（`internal/app/client/groups.go:58-70`）内部有 `RoleOwner` 成员校验，handler 切新包时必须保留这层 owner 校验而非只看外层 policy。 |
| 23 | `GroupsService.CreateMembership` | 2 | `POST /v1/groups/{group_id}/memberships` | client/server `CreateMembership` | **需核对字段**：源 server 按 `user_id` 或 `email` 邀请，client 邀请有角色限制（源 app 检查调用者在组内的角色，如非任意角色可授予 owner/admin）；合并 handler 在 user lane 必须保留源角色授予上限校验，防止用户通过 `roles` 给自己或他人提权为组 owner。 |
| 24 | `GroupsService.ListMemberships` | 2 | `GET /v1/groups/{group_id}/memberships` | client/server `ListMemberships` | **需核对隐私字段（Q-19 A）**：Q-19 推荐 A 要求端用户响应剔除成员不必要 `email` 字段，而源 client `ListMemberships` 若本就返回成员 email 给组成员，剔除会改变源返回字段（Q-19 明示剔除属拍板内变更，需在 SDK changelog 标注，并在 laneSpec 写明，避免误删管理 lane email）。 |
| 25 | `GroupsService.UpdateMembershipStatus` | 2 | `PATCH .../memberships/{membership_id}/status` | client/server `UpdateMembershipStatus` | **已核验基本可靠（拆回 #5 保留侧）**：policy 为源 3 组 DNF 并集（含 `principal_kind(user)`），拆回理由成立；注意 §4.1.1 #5 提到补源 server status switch 缺失的 `default → InvalidArgument`，属正向加固；需按 lane 路由到 client 接受/拒绝用例防越权。 |
| 26 | `GroupsService.DeleteMembership` | 2 | `DELETE .../memberships/{membership_id}` | client/server `DeleteMembership` | **需核对**：源 client 退出组/移除成员权限（本人退组 vs 移除他人需管理角色）在 user lane 必须保留源 app 层校验。 |
| 27 | `LeaderboardsService.CreateBoard` | 2 | `POST /v1/leaderboards/boards` | client/server `CreateLeaderboardBoard` | **需核对源 client 存在性与 policy**：client 源 policy 与管理 policy 已取并集（若源 client 本来就允许 user 建榜则保留）；注意 §6.4 动词 17 提醒 `CreateBoard` scope 是 `leaderboards:admin` 或 `permission(owner)`，Runbook 凭证文档需照此写明。 |
| 28 | `LeaderboardsService.ListBoards` | 2 | `GET /v1/leaderboards/boards` | client/server `ListLeaderboardBoards` | **低风险**：查询参数 `page_size`/`page_token`/`status` 过滤需完整保留（源列表查询过滤条件勿只留分页）。 |
| 29 | `LeaderboardsService.GetBoard` | 2 | `GET /v1/leaderboards/boards/{board_id}` | client/server `GetLeaderboardBoard` | **低风险**：路径/字段平移。 |
| 30 | `LeaderboardsService.UpdateBoard` | 2 | `PATCH .../boards/{board_id}` | client/server `UpdateLeaderboardBoard` | **低风险**：保留 `clear_tiebreak`/`clear_value_bounds` presence 字段（§6.4 已注意）。 |
| 31 | `LeaderboardsService.SubmitScore` | 2 | `POST .../boards/{board_id}:submit` | client/server `SubmitLeaderboardScore` | **有风险（M-03）**：源字段 `value` 被 notes 改名 `score`，`tiebreak_value`/`period`/`request_id` 未在 notes 列出（尤其 `request_id` 防重复刷分幂等键若丢失会破坏防重）；`subject_id` 指定他人仅限管理凭证的限制需写进 laneSpec。 |
| 32 | `LeaderboardsService.ListTop` | 3 | `GET .../boards/{board_id}/top` | client/server/console `ListLeaderboardTop` | **低风险**：三方读取合并，policy 为并集，确认分页 `limit`/`offset` 或 `page_token` 参数一致保留。 |
| 33 | `LeaderboardsService.GetEntry` | 3 | `GET .../entries/{subject_id}` | `GetMyLeaderboardEntry, GetLeaderboardEntry`（×2） | **需核对本人映射**：源 `GetMyLeaderboardEntry` 无 `subject_id`（查本人），合并后路径强制 `{subject_id}`，user lane 传 `"me"` 映射本人或本人 `subject_id` 的规则需明确写进 notes/laneSpec（当前 JSON notes 未特别说明 `"me"` 在 `{subject_id}` 的解析，建议补）。 |
| 34 | `LeaderboardsService.ListPeriods` | 2 | `GET .../boards/{board_id}/periods` | client/server `ListLeaderboardBoardPeriods` | **低风险**。 |
| 35 | `LeaderboardsService.GetSettlement` | 2 | `GET .../settlements/{period}` | client/server `GetLeaderboardSettlement` | **低风险**。 |
| 36 | `LeaderboardsService.ListSettlements` | 2 | `GET .../settlements` | client/server `ListLeaderboardSettlements` | **低风险**。 |
| 37 | `RuntimeVariablesService.GetRuntimeVariableSet` | 4 | `GET /v1/runtime-variable-sets/{runtime_variable_set_id}` | `GetVarSet, ListRuntimeVars, GetRuntimeVar, GetRuntimeVarVersion` | **严重风险（H-16）**：丢 `key` 单键读、丢分页、丢版本 `action/summary/actor` 元数据；路径参数 `var_set_id`→`runtime_variable_set_id` 全量更名。 |
| 38 | `RuntimeVariablesService.UpsertRuntimeVariableSet` | 2 | `PUT .../{runtime_variable_set_id}` | `CreateVarSet, UpdateVarSet` | **有风险（H-16）**：源 `UpdateVarSet` optional `visibility`/`description` 在 notes 变非 optional，有误清空风险；源 `CreateVarSet` 的 `var_set_id`（客户端指定 Set ID）在 PUT upsert 下改由路径提供，需明确 body 不带冲突 ID 时以路径为准。 |
| 39 | `RuntimeVariablesService.PublishRuntimeVariableSet` | 3 | `POST .../{id}:publish` | `CreateRuntimeVar, UpdateRuntimeVar, DeleteRuntimeVar` | **需核对请求结构**：把单变量增/改/删合成一次 Publish（版本 revision bump 一次还是三次？），源三次调用各产生一个 revision，合并一次 Publish 若只 bump 一次 revision 属合理重构但需在 §5/文档明确 revision 计数语义变化（终稿提到 Runtime Variables 50 版淘汰测试需同步核对按 revision 还是按 publish 次数淘汰）。 |
| 40 | `AssetsService.ListAssetDefs` | 2 | `GET /v1/assets/defs` | client/server `ListAssetDefs` | **低风险**：保留 `status`（active/archived 过滤）参数，Runbook `create_asset_def` 的 revive 逻辑依赖按 `code` 过滤（§6.4 已写）。 |
| 41 | `AssetsService.ListAssets` | 3 | `GET /v1/assets` | `ListMyAssets, ListUserAssets, ListDefAssets` | **有风险（M-03）**：漏 `sort_order`，`def_id` 改 `def_code` 缺兼容映射；user lane 强制 `owner_id=本人`（notes 已写，需 laneSpec 落地）。 |
| 42 | `AssetsService.ListAssetLedger` | 2 | `GET /v1/assets/ledger` | `ListMyAssetLedger, ListUserLedger` | **有风险（M-03）**：漏 `ascending` 方向参数与 keyset token 方向绑定说明；`def_id`/`def_code` 参数名统一需写明。 |
| 43 | `AssetsService.AdjustAsset` | 2 | `POST /v1/assets:adjust` | server `Grant, Consume` | **高风险关联（H-04、H-13）**：外层合并本身 policy 为并集，但请求需显式 `direction`（`CREDIT`/`DEBIT`），CLI（`methodAssetsGrant`/`methodAssetsConsume`）与 SDK 18 工具 `grant_asset` 若不补 `direction` 全部失效；另需确认源 `Grant`/`Consume` 各自的专属参数（如 `ref_type`/`ref_id`/`idempotency_key`/`expires_at`/`metadata`）全量保留在合并请求中。 |
| 44 | `AssetsService.UpdateHolding` | 2 | `PATCH .../holdings/{holding_id}` | `Mutate, Expire` | **有风险（M-03）**：`idempotency_key?` 标可选、`expire=true` 与其他字段组合规则不明；注意路径用 `{holding_id}` 而源 `Mutate`/`Expire` 请求的持仓定位字段名是否为 `holding_id` 需对齐（源若是 `asset_id`/`holding_id` 需在 notes 写准）。 |
| 45 | `PaymentsService.GetOrder` | 2 | `GET /v1/payments/orders/{order_id}` | `GetMyOrder, GetOrder` | **低风险（正面样例）**：notes 明确“本人可查自己，管理可查任意”，建议把此写法推广到 `Users` 各接口（H-08）。 |
| 46 | `PaymentsService.ListOrders` | 2 | `GET /v1/payments/orders` | `ListMyOrders, ListOrders` | **需核对过滤参数**：源 `ListOrders` 可能支持按 `user_id`/`status` 过滤，user lane 需强制只查本人订单且不得通过 query 参数覆盖 `user_id` 为别人（写入 laneSpec）。 |
| 47 | `SubscriptionsService.ListPlans` | 2 | `GET /v1/subscription-plans` | client/server `ListPlans` | **低风险**。 |
| 48 | `SubscriptionsService.GetSubscription` | 2 | `GET /v1/subscriptions/{subscription_id}` | `GetMySubscription, GetSubscription` | **严重风险（H-09）**：丢 `plan_code` 查本人当前订阅入口，普通用户无 List 权限导致换设备后查不到订阅。 |
| 49 | `SubscriptionsService.CancelSubscription` | 3 | `POST .../{id}:cancel` | `Cancel, CancelSubscription, ExpireSubscription` | **严重风险（H-07）**：user lane + `CANCEL_IMMEDIATELY`/`EXPIRE_NOW` 跨用户取消隐患；`reason` 字段丢失。 |
| 50 | `AnalyticsService.IngestEvents` | 2 | `POST /v1/analytics/events` | client/server `IngestEvents` | **有风险（M-01）**：`user_id` 可信代报字段 lane 隔离未定义。 |
| 51 | `AnalyticsService.QueryAnalytics` | 3 | `POST /v1/analytics:query` | `GetOverview, QueryTimeseries, QueryBreakdown` | **有风险（M-02）**：漏 `names[]`/`granularity`/`prop_key`/`top_n`，无输出 oneof 字段名。 |

**附：关键单源合并/改名但存在业务语义风险的非多源项**（不计入 51 组，但同样影响业务范围）：
- `UsersService.UpdateUserPassword`（BL-01）、`UsersService.ListUserLogs`（H-08，从本人路径变 `{id}`）、`UsersService.UpdateGroup`（实际属 Groups，见 BL-02/M-03）。
- `StorageService.GetFile` / `CreateFile`（BL-03，裸路由错误引用其 policy）。
- `AuthService.VerifyToken`（BL-02 第 8 点，notes 内部矛盾）、`FunctionsService.InvokeFunction`（BL-02 第 2 点，notes 含 `user_id`）。
- `WebhooksService.CreateWebhook`（M-03，返回类型丢一次性 secret 风险）、`LeaderboardsService.VoidSettlement`/`RerunSettlement`（M-03，响应类型失实）。
- `RuntimeVariablesService` 4 个单源项 scope 由 `runtime_vars:*` 改 `runtime_variables:*`：有 §4.3.4 存量 API Key scope SQL 迁移配套，**前提是迁移 SQL 对所有环境真实执行且幂等**（含 scope 索引/JSONB 内嵌数组的更新）；若某环境漏跑该 SQL，旧 API Key 的 Runtime Variables 读写立即 403。建议在 §7 阶段 1/3 门禁把“存量 Key scope 迁移 SQL 在含真实数据卷上执行两遍幂等通过”列为强制自动化测试（终稿阶段 1 已列“API Key scope 迁移 SQL 幂等测试”，此项核验通过，列为关注项而非缺陷）。

---

## 7. 8 个“拆回” RPC 逐项检验表

| # | 拆回项 | 终稿主张（§4.1.1，:289-296） | 代码一致性检验结论 |
|---:|---|---|---|
| 1 | `Admins.UpdateAdmin` → 拆 `UpdateCurrentAdmin` | 改他人 role/password（owner）与本人改 timezone/password（`permission(console)`）信任根不同；`UpdateCurrentAdminRequest{timezone,current_password,new_password}`；不走 `/admins/me` 防被 `/admins/{id}` 吞 | **理由成立、拆回合理**。改他人角色/密码与本人改密确属不同信任根；不走 `/admins/me` 保守合理（虽然实测 `{id}` 为单段不会吞 2 段静态段，但规避注册顺序问题无害）。需核对目标 `UpdateCurrentAdmin` 在 JSON 的 `http_path` 与源一致且 policy 确为 `permission(console)`（已核对拆回表来源）。 |
| 2 | `Auth.CompleteChallenge` → 拆 `LinkOAuthIdentity` | 前 3 个 `secret` 自证分支匿名；`oauth_link` 必须 `principal_kind(user)` + state/nonce cookie 归属，返回 `Account` | **拆回理由 100% 正确且必要，但 JSON 未执行（BL-02）**。源 `CreateOAuth2LinkTokenSession`（`account.proto:443`）policy 确实是 `principal_kind(user)` 且返回 `Account`；然而 JSON `CompleteChallenge.request_notes` 仍保留匿名 `oauth_link` 分支，拆回成果在机器契约里丢失。 |
| 3 | `Auth.VerifyToken` → 拆 `APIKeysService.WhoAmI` | 合并成 anonymous 会让无 `users:read` 的 API Key 借 `RequireServerPrincipal` 失效越权内省任意 token；`WhoAmI` 回 `APIKeysService`（`anonymous` 外层 + handler `SelfDescribe` 校验 `CredentialTypeAPIKey`） | **理由成立、拆回合理**。源 `apikeys.proto` `WhoAmI` 确为 `anonymous` policy 并返回 `WhoAmIResponse`；目标 JSON `WhoAmI` 为 `GET /v1/api-keys:whoami` 且 policy `anonymous`、源映射正确，实测路由不被 `GET /v1/api-keys/{id}` 吞。残留问题：JSON `VerifyToken.request_notes` 未同步（仍写“不传则自省替代 WhoAmI → PrincipalInfo”），且 `WhoAmI` 的 `anonymous` 策略在 Q-16 下依赖“Authn 对携带 API Key 的请求先生成 Principal 再进 handler”——需确保 `anonymous` 路由的 gRPC Authn 拦截器不会因 `policy anonymous` 跳过解析 `x-api-key` 凭证（源 `servePublic` 对 API Key 本就校验解析，保留此行为即可）。 |
| 4 | `Functions.InvokeFunction` → 拆 `ExecuteFunction` | 用户 `ClientInvoke`（user，`{function_id,data,async}`→`Invocation`）与管理 server `Invoke`（`admin_role(admin,owner)` OR `scope(functions:write)`）拆开，严禁 `user_id` 模拟他人 | **拆回理由成立，但 JSON 双侧都有残留问题（BL-02）**。源 client `InvokeFunctionRequest` 只有 `{function_id, data, idempotency_key}`，返回 `InvokeFunctionResponse{execution_id,status,response}`，而 §4.1.1 #4 又把用户侧返回写成 `Invocation`、字段写 `{function_id,data,async}`——`async` 和 `Invocation` 更像源 server `Invoke` 的参数/返回类型，与“走源 `ClientInvoke` 返回源 client 响应”自相矛盾！需核对源 server `InvokeFunctionRequest` 是否真有 `async` 字段：无论哪边，JSON `FunctionsService.InvokeFunction` 的 `request_notes` 仍写 `方法/headers/user_id 模拟用户` 且漏 `idempotency_key`，拆回未落到 JSON。 |
| 5 | `Groups.UpdateMembership` → 拆 `UpdateMembershipStatus` | `roles` 仅管理改（防自提权），`status` 允许成员本人改（3 组 DNF 并集）；`UpdateMembershipStatus` 不含 `roles` | **理由成立、JSON 部分冲突**。JSON `UpdateMembershipStatus` policy 正确含 `principal_kind(user)`，但 JSON `UpdateMembership.request_notes` 仍写 `{optional roles, optional status}（吸收 UpdateMembershipStatus 与 UpdateMembership）`，未按“只收 `roles`”同步（BL-02）。 |
| 6 | `Projects.UpdateProject` → 拆 `UpdateOAuthRedirectAllowlist` | OAuth 回调白名单若与 `UpdateProject`（含 `member` 角色 + `projects:write` scope）合并会让普通 member 篡改回调劫持 code；保留侧恢复源 `urls`（非 `redirect_allowlist`）与 `permission(owner,admin)` | **理由成立、拆回合理**。OAuth 回调域名白名单直接决定 code 投递目标，与普通项目资料改名确实不应同级；`urls` 字段名对齐源字段而非原稿臆造字段。建议核 JSON 中该项 `request_notes` 是否同样残留旧字段名（已发现 JSON 多处 notes 滞后，实施时需一并 grep `redirect_allowlist` 确认清零）。 |
| 7 | `Users.DeleteUser` → 拆 `DeleteAccount` | `DeleteUser` 硬删 + analytics tombstone（管理面）；`DeleteAccount` 软删 + PII 清洗 + 清因子（`principal_kind(user)`，从 Principal 取本人，无 ID 参数） | **理由成立、JSON 已同步**。目标 JSON `DeleteAccount` 为 `DELETE /v1/account`、policy `principal_kind(user)`、notes `DeleteAccountRequest → Empty`；源 `DeleteAccountRequest` 确实是空消息 `{}`，因此 `DELETE` 无 body **不丢确认密码参数**（源删除确认本就不走请求字段）。软删/硬删数据生命周期不同，拆回正确。 |
| 8 | `Webhooks.ListDeliveries` → 拆 `GetDelivery` | 列表接口不塞 `delivery_id` 混返 404/单条数组；独立 `GetDelivery` 返回 `WebhookDelivery`、双键归属不符返回真 `NotFound` | **理由成立、设计合理**。避免列表 RPC 类型/语义双态。 |

**拆回专项总评**：8 项拆回在架构原则上都站得住（不是借拆回砍业务，反而是在恢复被错误合并砍掉的合法操作），但终稿把 `175→183` 当成已闭环成果时，**契约 JSON 的 `request_notes`/`change_note` 至少 5 处没跟上拆回结果**，再叠加 §7 阶段 3“按 JSON 生成并只校验 policy”的流程，等于拆回成果无法被机器契约保证。另外拆回 #4 正文把用户侧 `InvokeFunction` 的返回写成 `Invocation`、参数加 `async`，与源 `ClientInvoke` 返回 `InvokeFunctionResponse`、参数 `idempotency_key` 不符，需要作者确认到底返回哪个结构并全文统一。

---

## 8. CLI 去 `--dsn` 与非 gRPC 自定义 HTTP 路由专项核对

### 8.1 全部 `--dsn` 命令清单（实测只有 4 个，无遗漏）

对 `cli/` 全目录 grep `StringVar(&dsn, "dsn"` 结果恰好 **4 处**（非测试文件），不存在其他隐藏的 `--dsn`（如 `db migrate`/`doctor`）命令：

| 命令 | 文件:行号 | 当前直连 SQL/DDL 操作 | 终稿替代通道与鉴权 | 红队评估 |
|---|---|---|---|---|
| `admin export` | `cli/admin_export_import.go:67` | `sql.OpenDB(pgdriver.NewConnector(...))` 直连 Postgres，导出 catalog 与项目数据流 | 新裸路由 `POST /v1/projects/{id}:export`（`HandlePath` NDJSON 流），policy `admin_role(admin, owner) OR scope(projects:write)` | 存在；NDJSON 替代直连在架构上成立，`import_guard` 允许 CLI import `sdk/go` 间接使用 HTTP 客户端（无需放开 `genproto/grpc`）。注意 M-05 退出码/错误体映射与 M-06 代理超时配置。 |
| `admin import` | `cli/admin_export_import.go:98` | 直连 DB 执行 `projectschema.Apply`、`withOwnerTx` DDL 与 `DROP TABLE ... CASCADE` 重建导入（`internal/infra/documentdb/import.go:87,113,167,173`） | 新裸路由 `POST /v1/projects/{id}:import`，policy 同上 | 存在，但把 `DROP TABLE CASCADE` 级破坏 DDL 移入常驻 server 且授权给 `scope(projects:write)` 的 API Key 风险显著放大（H-15）；且 `:import` 非原子不可续传（M-06）。 |
| `admin schema repair` | `cli/admin_schema.go:32`（调用 :40） | 直连 DB 调 `documentdb.ReconcileSchemaDrift` 遍历**全局 catalog 全部业务集合**做漂移修复（`schema_reconcile.go:7,96-103`） | 新裸路由 `POST /v1/projects/{id}:repair-schema`，policy 同上 | **全局→单项目范围收窄**（H-15）；且是 JSON 单对象返回而非流（终稿 :1149 写 `200 application/json`），全项目修复耗时较长时需防代理超时。 |
| `admin sync-roles-sig` | `cli/admin_roles_sig.go:43` | 直连 DB 同步 `roles_sig` 角色签名（需 owner 权限 DDL/写 catalog） | 挪到 `server roles-sig-sync` 二进制子命令，使用独立 **`MIGRATE_DSN`**（强制不等于运行 DSN），compose 改 owner Job | **方向正确且安全升级**：不把 owner DSN 塞进运行 API 配置或暴露成 HTTP 端点。配套需核对删除 CLI 旧命令时同步更新 `cli/admin_roles_sig_test.go` 与文档引用（阶段 2 已含此工作，核验无遗漏）。 |

补充：`cli/import_guard_test.go` 现状只禁非测试 CLI 源文件直接 import `genproto`/`grpc`/`protobuf`（现状 `admin_export_import.go` 直接 import `internal/infra/clients` 和 `documentdb`），终稿计划把守卫收紧为禁 `internal/infra`/`database/sql`/`pgdriver`。这完全允许在 `sdk/go/server` 中用 `net/http` 实现三个流式 helper 供 CLI 调用，**不会与去 `--dsn` 目标冲突**。

### 8.2 非 gRPC 自定义 HTTP handler 与外层直连路由去留核对表

经源码扫描，现有非标准 gRPC HttpRule 的自定义路由共 **15 条 `HandlePath` + 外层 switch 直连 3 条 + SPA 静态资源**：

| 类别 | 现有路由（精确来源） | 数量 | 终稿去留 | 核对结论 |
|---|---|---:|---|---|
| Storage 文件上传/下载/预览 | `POST /v1/storage/buckets/{bucketId}/files`、`GET .../download`、`GET .../view`、`GET .../preview`（`file_handler.go:130-133`） | 4 | 保留在 15 条裸路由内（`bare_http_route_count_checked=15`），§4.3.5 统一挂 `KindHTTP` policy | **去留保留，但 policy 强绑 `GetFile` 会掐死匿名/token/user 下载（BL-03）**；另外目标 `CreateFile` gRPC 路径改成了 `POST /v1/storage/files`（JSON notes 明言“避免与裸 HTTP multipart 上传 `POST .../buckets/{id}/files` 撞路由”），这一避让设计合理，实测 201 条路由无吞噬。 |
| Storage 分片上传 | `POST .../uploads`、`GET .../uploads/{uploadId}`、`POST .../chunks/{partNumber}`、`POST .../complete`、`DELETE .../uploads/{uploadId}`（`file_handler.go:135-139`） | 5 | 保留在 15 条内 | 保留；注意 Q-21 要求“chunk 不重复计 API 调用”（终稿 :1249 已写明保持现有计量口径），切换 `authz.HTTPMiddleware` 时 Usage 计量插件不能对 chunk 重复扣配额。 |
| OAuth 浏览器 302 跳转 | `GET /v1/account/oauth2/{provider}/callback`、`GET .../authorize`（`oauth_handler.go:74,79`） | 2 | Q-10 明确保留这 2 条裸 302 路由 | **未攻破、处理正确**。`authorize` 依赖 query `project_id/success/failure`、种 `TORCHWOOD_oauth_nonce_<project>` cookie（`Path=/`, HttpOnly, SameSite=Lax）后 302 跳 provider；`callback` 种 `TORCHWOOD_session_<project>`（`Path=/`）后 302 跳 `result.RedirectURL`。浏览器顶层导航 302 与 cookie `Path=/` 不依赖 grpc-gateway JSON 序列化，不能塞进 183 gRPC 路由。 |
| 支付渠道回调 | `POST /v1/payments/callbacks/{provider}`（`payments_handler.go:42`） | 1 | 保留在 15 条内，标 `anonymous` + handler 首行渠道验签 + preflight 断言验签器类型 | 保留合理；外部支付渠道回调不可能携带平台用户 JWT/API Key，验签在 handler 内。需在策略测试中同时验证网关/外层中间件不会因 Q-16 的 cookie 检查误拦带异常 cookie 的回调请求。 |
| 函数外部 HTTP trigger | `GET` 与 `POST` `/f/{project_id}/{trigger_token}`（`function_triggers_handler.go:73-74`） | 2 | 保留在 15 条内 | 计数上正好是 `9+2+1+2+1=15`（GET/POST 分开算两条），数字精确吻合。trigger token 校验在 handler 内，外层 policy 需标 `anonymous`（不能绑普通 RPC policy，否则带 trigger token 的外部调用被 401）。 |
| Well-known 根文档 | `GET /.well-known/torchwood`（`wellknown.go:188`） | 1 | 保留在 15 条内 | 保留；但注意 15 条计数只含这一个旧 well-known，§6.2.2 新增的多层工具发现路由若在阶段 3 才加，**`bare_http_route_count_checked=15` 硬编码断言和 `preflight AssertRouteTable` 会把新增 `HandlePath` 当成“第 16 条未登记裸路由”或直接因计数不符失败**，需同步把裸路由清单从硬编码 15 改为动态集合（其中第 4 层路由模板还写错了，见 H-06）。 |
| Realtime WebSocket | `/v1/realtime`（`cmd/server/internal/runtime/grpc_gateway.go:191` 外层 switch 直连，不进 `mux`） | 1（非 mux） | 保留 WS 入口，双 SDK 按 Q-27 补 `last_seq`/`resync`/`event_id` 去重 | 去留明确，不经 gRPC-gateway 路由吞噬影响。实测确认 Go SDK `sdk/go/client/realtime.go` 已支持 `last_seq`/`resync:`；TS SDK `sdk/typescript/src/client/realtime.ts` 确实不发 `last_seq`、不按 `event_id` 去重（BUG-19 认领属实，Q-27 有补全计划）。**剩余缺口**：§7 阶段 4 才把 Q-27 的双 SDK 更新部分放在阶段 2（:1220 写“按 Q-27 拍板同步更新双 SDK `last_seq`/去重”）与阶段 4 SDK 改造之间，需明确由哪一批交付 TS `realtime.ts` 补丁，避免阶段 2 改了服务端重放而 TS 端仍无去重导致重复事件投递。 |
| 健康检查 | `/healthz/liveness`、`/healthz/readiness`（`grpc_gateway.go:185,187` 外层直连） | 2（非 mux） | 终稿 listener/preflight（BUG-11）延后绑定保留健康检查语义 | 不属于 15 条业务裸路由，合理不计入 183 RPC。注意 §5.6 worker 合并为 `server --role` 后，worker 角色实例的 liveness/readiness 端口暴露与 K8s probe 配置需在 Helm/compose 同步核对。 |
| Console SPA 与静态资源 | `/` 及 Console 构建产物（embed） | 1 组 | 保留 `mise run build` 的 `console:build` 依赖（`mise.toml:146` 已有） | 去留无问题；TS/Vite/tsconfig 适配缺口见 H-17。 |
| Console 认证 Cookie 路径 | `POST /v1/console/auth/login`、`/refresh`、`/logout`（`internal/api/consolegrpc/cookies.go`、`auth.go`） | 走标准 gRPC HttpRule（非裸 `HandlePath`） | 目标 `ConsoleAuthService` 保持 `/v1/console/auth/*` 前缀 | **未攻破**：源 refresh cookie `TORCHWOOD_console_refresh` 的 `Path=/v1/console/auth` 与目标路径完全匹配，浏览器会自动携带 refresh cookie，无 Path 失配问题。仅需在新 handler 重写时保留 `sessionResponse` 里 `fromGateway(ctx)` 时清空响应体 access/refresh token 的逻辑（防止把 HttpOnly 保护的 token 暴露到 JS 可读的 JSON body），并保留 cookie 登录/refresh 的 CSRF 防护与 `Secure`/`SameSite` 属性。 |

---

## 9. Runbook 18 动词 up/down 与 checksum 专项核对

### 9.1 checksum 与状态表（用户重点怀疑点，经核实均未攻破）

- **checksum 不因 RPC 改名/映射改变而失效**：`internal/pkg/runbook/runbook_file.go` 的 checksum = `sha256(去 UTF-8 BOM + CRLF→LF 归一化后的 YAML 文件原始字节)`。引擎调用 RPC 时的 `method` 字符串参数**不参与哈希计算**，因此引擎内部把 `CreateAttribute` 换成 `ApplySchemaChanges` 不会导致历史已记录 checksum 误判为“YAML 被篡改”。
- **状态表位置与权限正确**：Runbook 状态存于全局控制面表 `public.runbook_steps`（迁移 `db/migrations/000009_runbook_steps.up.sql`，含 `project_id` FK 与 `UNIQUE(project_id, runbook, version)`），通过 `RunbookService` 的 3 个 gRPC RPC（引擎硬编码方法名在 `internal/pkg/runbook/runbook_engine.go:73-75`，终稿已明确改为新包全名）读写，服务端走自有 repo + `RunbookService` 自身 policy（admin / `scope(runbooks:*)`），**不是项目库里的 `tw_app` + RLS 业务表**，不存在“项目库 `tw_app` 无权写状态表”的问题。真正风险是 BL-04 清库重建会连带清空它。
- **up/down 目标 RPC 存在性**：18 个动词 up/down 所需的目标 RPC 全部在 183 契约中存在（`CreateDatabase`/`DeleteDatabase`、`CreateCollection`/`UpdateCollection`/`DeleteCollection`、`ApplySchemaChanges`（含 create/delete/restore attr、create/delete index）、`CreateBucket`/`UpdateBucket`/`DeleteBucket`、`CreateAssetDef`/`UpdateAssetDef`/`DeleteAssetDef`、`CreateBoard`/`UpdateBoard`），没有缺失 down 删除接口（leaderboard board 源设计本就无 down 删除）。真正破坏 up/down 闭环的是 **H-03**（`create_attribute` 遇 `deprecated` 不复活改报错），以及 **H-01**（snake_case 导致 `listAllPages` 和属性比较失灵）与 **M-07**（YAML `collection_id` 被误写成 `id`）。
- **Runbook 所需 scope 提醒核验**：§6.4 动词 17 备注指出 `CreateBoard` 需要 `leaderboards:admin` 或 `permission(owner)`、普通 `leaderboards:write` 过不了，已核对契约 JSON `LeaderboardsService.CreateBoard` 的 policy 与源一致；Runbook 执行文档必须汇总列出 18 个动词各自所需的最小 scope 集合（跨 Databases/Storage/Assets/Leaderboards 四个域，普通只给 `databases:write` 的 Key 跑完整 Runbook 会卡在 bucket/asset/board 步骤）。

---

## 10. 已尝试但未攻破的面（客观排除的怀疑项）

为保证审查客观性，以下攻击面经源码核查、脚本统计或 Go 程序实测后**确认终稿无误或怀疑不成立**，不列入缺陷：

1. **“183 契约漏掉了某些源 RPC”——未攻破**：脚本解析全部 41 个 proto，源 RPC 恰为 265 个，JSON 183 项的 `sources` 展开短前缀后恰好覆盖 265 条引用，0 遗漏、0 重复、0 未知。15 条裸 HTTP 路由不在 183 内属终稿有意设计（`bare_http_route_count_checked:15` 与实际 9 Storage + 2 OAuth + 1 payment + 2 function trigger + 1 well-known 精确吻合）；OAuth 302 两条路由在 Q-10 明确保留；`DELETE /v1/account` 源请求本就是空消息 `DeleteAccountRequest{}`，无 body 不丢确认密码参数。
2. **“多源合并把源外层 policy 的合法角色/scope 分支删窄了”——主表未攻破**：46 个 policy 与单一源不同的目标中，多源合并项的外层 DNF 均为各源合法分支的 OR 并集（除 `StartChallenge` 外层 `anonymous` 由 branchDecider 守子策略，以及 RuntimeVariables 单源 scope 词表改名且有迁移 SQL 配套）。业务缩水主要发生在**请求字段/HTTP body 绑定/路径参数/handler 内部权限/lane 规则缺失**（如 BL-01、H-02、H-07、H-09），而不是外层 policy 直接少写 OR 分支。
3. **“183 条主路由 + 3 个新运维 `HandlePath` 路由会被路径参数吞噬 `:verb` 或互相抢路由”——实测未攻破**：真实 grpc-gateway `ServeMux.HandlePath` 跑 201 条路由 × 50 次随机注册顺序，0 错配；`GET /v1/api-keys:whoami` 与 `GET /v1/api-keys/{id}` 段数不同不互抢。唯一实测注册报错的是 §6.2.2 额外新增的同段双参数 `{service}.{method}` 路由（已列 H-06）。
4. **“Runbook checksum 会因 RPC 映射改名而全部失效 / `runbook_steps` 在 `tw_app` RLS 下无权限写”——未攻破**：checksum 只对归一化 YAML 字节哈希，不含 RPC 方法名；状态表在 `public.runbook_steps` 控制面、经 server repo 与 `RunbookService` 访问。真正的 Runbook 风险是 camelCase 响应读取（H-01）、deprecated 复活反转（H-03）和清库（BL-04）。
5. **“CLI 去 `--dsn` 后 `import_guard` 会禁止一切调用 / 还有隐藏的第 5 个 `--dsn` 命令”——未攻破**：`--dsn` 实测只有 4 处，无第 5 个；`import_guard` 只禁 CLI 直接 import `genproto`/`grpc`/`protobuf`（收紧后禁 `internal/infra` 和 SQL 驱动），完全允许 CLI 通过 `sdk/go` 里的 `net/http` 客户端调新运维端点，无需破坏守卫。把 `roles-sig-sync` 挪为 `server` 二进制子命令并强制独立 `MIGRATE_DSN` 是安全正向改进。
6. **“TS SDK 当前发送 camelCase body/query 会被 `UseProtoNames` 拒收”——未攻破**：脚本扫描 TS SDK `src/` 非测试代码，**0 个 camelCase body 属性、0 个 camelCase query 键**，TS 当前确实全发 snake_case；且 protojson 输入端本来就同时接受 camelCase 与 snake_case（`UseProtoNames` 只影响输出）。真正的 `DiscardUnknown:true` 风险是非字段名包裹层（如把 oneof 字段名 `grant`/`kind` 当 JSON key 包一层）或拼错字段被静默丢弃（已实测复现并列 H-05），不是普通 camelCase 字段名。
7. **“`InvokeJSON` 被终稿废除导致 Runbook 和 `rpc` 逃生舱无逃生通道”——未攻破**：§4.3.5 与 §6.1.2 明确保留并重构 `InvokeJSON` 供 Runbook 动态调用与 `torchwood rpc` 使用，删除 `APIKeysService` 客户端黑名单与 `166` 方法数硬编码测试合理（服务端 `APIKeysService` CRUD 仍有 `permission(owner,admin)` 外层保护，`ProjectPrincipal` 的 Roles 为 `keys` 族不会命中 `permission` owner/admin，`WhoAmI` 本就允许 API Key 自省）。问题只在于切 snake_case 后 Runbook 没同步改读取键（H-01）与切包时间线倒挂（BL-05）。
8. **“Console refresh cookie `Path` 在新路径下失效”——未攻破**：源 refresh cookie `Path=/v1/console/auth`（`internal/api/consolegrpc/cookies.go`），目标 `ConsoleAuthService` 保持 `/v1/console/auth/*` 路径前缀，Path 精确匹配，不存在 cookie 发不出去或跨路径泄露问题。
9. **“`mise run build` 漏了 `console:build` 依赖会打出旧 embed 二进制”——未攻破**：`mise.toml:146` 现有 `[tasks.build]` 已经有 `depends = ["console:build"]`，走 `mise run build` 会先构建前端。真正的问题是阶段 5 漏改 `mise.toml` 里 `./cmd/worker` 的编译目标导致 `build` 本身失败（已列 H-14）。
10. **“30 个 down.sql 数字和约 80 处测试改造数字是拍脑袋”——未攻破**：实测全局 12 down + 项目 18 down = 精确 **30** 个 down；`CreateTestProjectThrough(..., 非0数字)` 实测含文档共 **84** 处（分布于 18 个文件），终稿写“约 80 处”属实。数字准确不代表存量库升级方案可行（升级风险见 BL-04）。

---

## 11. 修复优先级建议（给主代理的落地顺序）

在批准进入 §7 实施前，建议先要求终稿作者完成一轮“**契约 JSON 与代码真源对齐**”修订（纯文档/JSON 修订，不动仓库业务代码）：

1. **先修 5 个 Blocker**：重写 JSON `UpdateUserPassword` 的 lane/policy/字段/响应与 usecase 方案（BL-01）；以拆回与 Q 拍板为准全量清洗 JSON `request_notes`/`change_note` 并把 `method_spec` 的 `metadata`/`label`/`exposure` 与结构化 `body`/`additional_bindings`/`request_type`/`response_type` 纳入机器校验（BL-02）；修正裸 Storage 下载的 policy 策略（BL-03）；明确存量库基线升级或强制清库口径并改基线版本策略（BL-04）；调整阶段 3/4 边界使 `InvokeJSON` 切包与 handler 上线同批、`Filter` 不原地炸旧代码（BL-05）。
2. **把“漏排期的消费者”一次性列进 §7 工作包与门禁**：CLI 132 个方法常量与 body（H-04）、Runbook 7 处 camelCase 读取与 fake 同源化（H-01）与 `deprecated` 复活（H-03）、`sdk/go/functions` 与 `sdk/typescript/functions` FDK URL 及 execution 主体 RLS（H-11）、18 个内置 Agent 工具 `tools.go`/`tools.ts`（H-13）、`mise.toml`/`docker/dev` worker 引用（H-14）、TS `HttpTransport` 401 refresh/项目头/tsconfig 配置（H-17）。
3. **把阶段门禁从“字符串/静态断言”升级为“真编译、真分发、真存量升级”**：每批跑根 `go build ./...` + `mise run test:sdk-go` + `mise run build`；CLI 用 fake gRPC server 测真实 RPC 分发；阶段 3 proto 门禁增加 request 字段等价与禁用字段断言；Runbook 增加接真 `InvokeJSON` marshaler 的 >100 条分页与 up→down→up 测试；所有 `mux.HandlePath` 禁止 `_ =` 忽略 error。
