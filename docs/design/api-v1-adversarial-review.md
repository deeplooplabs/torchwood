# API v1 契约重设计终稿 —— 五路红队对抗性审查与主代理交叉裁决报告

- **审查日期**：2026-12-28
- **审查基线**：分支 `design/api-v1-consolidation`，提交 `0050b3cf`（未推送远端）
- **被审对象**：`docs/design/api-v1-cross-review.md`（下称“终稿”，行号均指该文件）与 `docs/design/api-v1-target-contract.json`（下称“契约 JSON”）；`docs/design/api-v1-consolidation.md`（原稿）仅作对照参考，不作裁决依据。
- **审查方式**：5 个独立红队子代理并行证伪（安全/RLS、契约编译/路由/OpenAPI、数据库迁移/CIC/事件链、框架下沉/发布/生命周期、SDK/CLI/Runbook/业务完整性），随后由**主代理亲自回查源码、核对实测日志并重跑关键测试**做交叉裁决。
- **子代理原始报告存档**（全文未删改，附存档说明头；若与本文有出入，以本文裁决为准）：
  - `docs/design/adversarial-review/r1-security-rls.md`（17 条发现 + 11 项未攻破面）
  - `docs/design/adversarial-review/r2-contract-routing-openapi.md`（17 条发现 + 9 项未攻破面）
  - `docs/design/adversarial-review/r3-data-migration-events.md`（21 条发现 + 10 项未攻破面）
  - `docs/design/adversarial-review/r4-framework-lifecycle.md`（F-01~F-20 逐项裁决 + 发布/生命周期问题 + 9 项未攻破面）
  - `docs/design/adversarial-review/r5-clients-business-scope.md`（33 条发现 + 51 组合并疑点表 + 8 拆回检验 + 10 项未攻破面）

### 用户拍板进度（持续更新）

| 拍板项 | 结论 | 拍板日期 | 落点 |
|---|---|---|---|
| §9 第 1 项：存量内测数据库口径 | **选 B：允许清库重建（wipe & recreate）**，不做保数据桥接迁移；新库从空库直接建 `000001` 终态基线，旧数据仅作可选冷备存档、不恢复到新库 | 2026-12-28 | 见 B-06「拍板后定稿口径」与 §9 第 1 项 |
| §9 第 2~6 项 | 待拍板 | — | 见 §9 |

> 注：为保持原终稿 `api-v1-cross-review.md` 行号引用稳定，全部拍板结果先记录在本报告；待 6 项口径全部确认后一次性回改 `api-v1-cross-review.md` 与 `api-v1-target-contract.json`。

---

## 0. 一页结论（请先读这里）

### 0.1 总裁决

**不建议按当前终稿批准进入代码实施（Request Major Changes）；也不建议现在直接对 §8 的 Q-01~Q-27 逐项拍板。**

原因不是“183 个 RPC / 24 个 Service”这个骨架不行——骨架本身经受住了编译、路由和源策略并集的攻击（见 §1）。真正的问题是：**从骨架到可执行实现之间的机器契约、用例映射、迁移/事件算法和运维通道存在多处已被实测复现的断链、越权与丢数缺陷**。如果现在直接按 §8 拍板并按 §7 实施，会：
1. 把已经被 8 项拆回否决的高危字段（匿名 `oauth_link`、`user_id` 模拟他人）通过契约 JSON 重新写回 proto；
2. 直接砍掉普通用户的**自助改密**（Q-17 推荐 A 按现状锁死），并在 `Users` 系列放开 `principal_kind(user)` 后打开**跨用户 IDOR**；
3. 上线即启动失败（`policy.Build` 190 项违例）或文件上下传大面积 401/403（裸路由错绑 gRPC policy）；
4. 存量内测库原地升级基线必卡死/漏迁移（**清库重建方向已于 2026-12-28 拍板确认**，B-06 剩余的集群角色引导、`MIGRATE_DSN` 权限与清库 SOP 约束仍须按报告修复）；
5. 事件物化游标在特定事务时序下**永久静默漏事件**，在线唯一索引可**假生效写入重复数据**；
6. 后续 Go SDK 发布到公网依旧无法被外部 `go get` 编译通过（当前 `sdk/go` 已发布 tag 实测已坏）。

### 0.2 为什么不能现在直接拍 Q-01~Q-27

§8 的若干 Q 项“推荐选项”本身就携带本次被证伪的假设。最典型的是：

| Q 项 | 终稿推荐 | 对抗审查结论 | 正确处置 |
|---|---|---|---|
| **Q-17** | `UpdateUserPassword` 唯一改密入口，`UpdateUser` 剥离密码 | **按现状锁死自助改密**（policy 无 `user`、use-case 拒端用户且不验 `old_password`） | 修正 B-01 后（补 `user` lane + `old_password` 校验 + 会话撤销口径）再拍，方向本身合理 |
| **Q-21** | 裸路由 `KindHTTP` 且 Storage 下载直接引用 `GetFile` policy 指针 | **公开桶/file token/端用户下载全 403/401**；`HTTPMiddleware` 不做 Authn | “纳入 `KindHTTP` 统一登记”方向对，但**必须删除共享 policy 指针示例**并前置 HTTP Authn 桥接后再拍 |
| **Q-20** | 链序 `Authz→RateLimit→Validate→Audit→Usage` + 审计显式白名单 | 链序与 `grpcapi` `Order` 常量冲突；§4.3.3“只记非匿名成功写”会丢掉登录/改密成功审计（与 Q-20 摘要“记写与失败”矛盾） | 链序可拍但需同步改库 Order 常量；审计准入改为“记全部成功写（含匿名认证写）+ 全部失败” |
| **Q-04** | `StartChallenge` 新增 `email_change`（B） | 契约 JSON 未落该分支（仍是 7 分支），且 `branchDecider` 的 `metadata` 开关在 JSON/proto/IR 中不存在 | Q-04 本身合理，但必须在契约 JSON 落 8 分支、`branch_policies` 结构化并修 `branchDecider` fail-closed 后生效 |
| **Q-15** | 废 `View()` + `TenantContext`/`project` kind/“`Rules` 断言” | `project` kind 在 183 条 policy 中 **0 次**出现；`Rules` 是构建期静态检查，不能做运行时归属断言 | 删去 `Rules` 运行时断言表述，写死非 admin 禁止 `X-Torchwood-Project` 覆盖后再拍 |
| **Q-16** | 无效凭证 401 不降级；多 cookie 在 `/v1/auth/*` 401 | 若执行过严，携带过期 HttpOnly cookie 的用户会在 SignIn/Refresh/SignOut 上 401 死循环 | Q-16 原文已有“或按明确凭证类型规则处理”余地，落地时必须**显式豁免认证自证端点的旧 cookie**（B-02 关联裸下载） |

其余 Q 项中，Q-02、Q-05、Q-07（需补 CIC/`delete_index` 细节）、Q-08、Q-09、Q-10（选 A 裸 302 正确，但要清理 JSON 里冲突的 OAuth 分支）、Q-11（依赖 F-10 修好 `pathVars` 等）、Q-12、Q-13、Q-14（183 矩阵本身可确认，见 §1）、Q-18、Q-22 方向经攻击未被推翻或仅需常规补强。逐项分析见 **§7**。

---

## 1. 攻击未遂、确认成立的设计资产（应当保留，不要推倒重来）

五路红队都在报告末尾如实记录了“尝试攻破但失败”的项。以下结论经实证成立，是这轮重设计真正有价值的底座：

1. **265 → 183 的来源映射在集合上精确闭合**：从当前仓库 `buf build` 反射镜像独立提取 `torchwood.{client,server,console}.v1` 恰为 **265** 个 RPC；契约 JSON 183 项的 `sources` 引用共 265 条，**0 遗漏、0 重复、0 虚构**（51 个多源目标吸收 133 个源引用，132 个单源目标各 1 个）。8 项拆回在信任根和业务语义原则上全部成立（拆回 #7 `DeleteAccount` 源请求本就是空消息 `{}`，`DELETE /v1/account` 无 body 不丢确认密码参数）。
2. **外层 `policy` 树的 DNF 代数与源精确 OR 并集一致**：用真实 `protopolicy` 转 IR 并按 `MatchDefault` 归一化、组内去重与超集吸收做语义 DNF 比对（日志 `dnfcmp.log`）：**`exact=176`、`rvRenameOnly=7`（仅 `runtime_vars` → `runtime_variables` 改名）、`realDiffs=0`**。`StartChallenge` 外层 `anonymous` 在布尔代数上也等于 5 个匿名源 ∪ 2 个 `user` 源的并集（它的风险不在外层 policy 本身，而在 B-04 的分支守卫标记缺失）。0 条使用 `inherit_default` 或非法 `Alternative.anonymous`。
   - *说明*：`policycheck.log` 中出现的 `mismatches=25` 是未做 `require`/`any_of` 单组等价与 `match: MATCH_ANY` 默认值归一化的原始 JSON 文本差异，语义归一化后差异为 0（主代理已核对两份日志）。
3. **`method_spec_text` 的 `prototext` 语法 100% 合法**：严格模式（`DiscardUnknown: false`）下 **183/183** `prototext.Unmarshal` 成功（失败的是生产 `ValidateWith` 词表与 `policy.Build` 的 `exposure`，见 B-05）。
4. **F-01 的 `MethodSpec.metadata = 9` 字段号空闲**：`grpcapi/proto/grpcapi/v1/policy.proto:35-50` 已用字段 1..8（`stream_auth = 8`），无 `reserved` 段，field 9 无冲突；扩展号 `53003` 无冲突。`branchDecider` 替换 `req.Operation.Policy` 后调内层 `Decide` 的机制本身可行（`authz/decider.go:66-69` 直接按传入 `Operation.Policy` 求值）。
5. **183 骨架可编译、主路由实测零冲突**：
   - 在 Temp 生成 24 个 Service / 25 个 `.proto`（补齐 path 标量字段与 `exposure` 后），`buf build`、`buf lint` 与 `protoc-gen-go`、`protoc-gen-go-grpc@v1.6.0`、`protoc-gen-grpc-gateway@v2.27.4`、`protoc-gen-openapiv2@v2.27.3`、本地 `protoc-gen-grpcapi` 全部生成成功，生成物 `go build ./...` **rc=0**（注意 `protoc-gen-grpcapi` 在 `buf.gen.yaml` 需配 `opt: paths=source_relative`）。
   - 用真实 `grpc-gateway/v2 v2.29.0` `ServeMux` 注册 **183 条目标路由 + 15 条现有裸路由 + 3 条新运维路由（共 201 条）**，跑 **50 次随机注册顺序**，`httptest` 探针 **0 错配**。`GET /v1/api-keys:whoami`（2 段）不会被 `GET /v1/api-keys/{id}`（3 段）吞噬；`CreateFile` 改走 `POST /v1/storage/files` 也成功避开了 multipart `POST .../buckets/{id}/files`。
6. **网关走真实 TCP loopback 回环，proto HTTP 请求完整执行 gRPC 拦截器链**：`cmd/server/internal/runtime/grpc_gateway.go:92,98-146` 使用 `gateway.Dial` + `Register*HandlerClient`（不是 `Register*HandlerServer` 直调）。因此 proto 网关路由不存在“本地直调绕过 Authn/Authz”的问题，**也不要**给 proto 网关 HTTP 外层再包一层 `authz.HTTPMiddleware`（否则一次请求决策两次、审计与用量翻倍）。`gateway/headers.go` 的 `Deny: authorization` 是为避免 grpc-gateway 内置透传与 matcher 双写，HTTP Bearer JWT 实际可用；`UseProtoNames:true` 输出与 protojson 入站兼容 camelCase 的核验均属实。
7. **`APIKeys.WhoAmI` 改 `anonymous` + handler `SelfDescribe` 是安全的**：`internal/app/server/apikeys.go:166-180` 强校验 Principal 存在、`CredentialTypeAPIKey`、`ActorKindService`、`APIKeyID`/`ProjectID` 非空，匿名请求干净返回 401 不 panic；无效 API Key 在 `servePublic` 已 401。
8. **底层 RLS / `roles_sig` 安全底座多防住了攻击**：
   - 实测 `000004` 中 `tw_sig_match`/`tw_roles`/`tw_tenant`/`tw_set_document_acl` 全部固定 `search_path = pg_catalog`（不可被临时 schema 函数劫持）；`tw_secrets` 除 owner 外对任何角色零表级 GRANT，`tw_authenticator` 不可直读自签。
   - 运行期非测试 Go 代码没有直接 SELECT `tw_secrets` 的路径（签名用进程内派生钥 `tx.go:137,204-207`），砍掉运行 DSN 对 `tw_secrets` 的权限不会让运行崩溃；运行侧“本地签新 sig + `tw_sig_match` 自检”的探针思路在 SQL 上可行。
   - 常规 `RunInTx` 内的 `SET LOCAL ROLE` + `set_config(..., true)` 实测事务结束无残留；连接底座确认为 `database/sql` + `bun` + `pgdriver`（simple protocol），无 PgBouncer 事务池干扰。
   - API Key 在文档 CRUD 上确实走 `tw_app` + `keys`/`key:<id>`（`postgres_exec.go:20-26` 只对 `IsSystem() || PlatformAdmin` 选 `RoleSystem`），不会因合并 RLS 矩阵意外 `BYPASSRLS`（例外是 B-09 的运维导入导出裸端点）。
   - `permission` 自定义 kind 未被端用户 `label:` / `group:` 角色撞名绕过（label 有 `label:` 前缀、组角色有 `group:` 前缀）；`upsert` 更新支先有 RLS 裁决的 `UPDATE` 再调 `setDocumentACL` 顺序正确（不能颠倒）。
9. **端点 Cookie 与构建顺序的几个担心被排除**：Console access cookie `Path=/`、refresh cookie `Path=/v1/console/auth` 与目标 `/v1/console/auth/*` 路径精确匹配；`/v1/console/profile` 走网关 mux 不会被 Console SPA fallback 吞；`mise.toml:146` 的 `build` 任务本身已 `depends = ["console:build"]`；Runbook checksum 只对归一化 YAML 字节哈希（不含 RPC 方法名），状态表在 `public.runbook_steps` 控制面而非 `tw_app` RLS 表；“删 30 个 down.sql”（12+18）与“约 80 处测试数字参数”（实测 84 处）数字准确。
10. **TS SDK 线格式现状比想象好**：脚本扫描 `sdk/typescript/src` 非测试代码，当前确实全发 snake_case（0 个 camelCase body 属性、0 个 camelCase query 键）；`DiscardUnknown:true` 下拼错字段会静默丢，但普通 camelCase 字段名输入 protojson 本就兼容。`protoc-gen-openapiv2` 的 `.swagger.json` 对 `oneof` 实测确实 **0 个 `oneOf`**，而 `grpcapi/openapi` 包**确实存在**（576 行）且已输出 `"3.0.3"` 骨架——F-10 是在现有包上增强而非从零写，方向对（缺陷见 H-08）。
11. **进程与框架底座核验成立**：`igniti` core 的关停预算上界 `max(W, F) + S + C`、Closer LIFO 共享 `closeCtx`、无参 `igniti.WithSignals()` 关闭内建信号处理均经源码核实；F-19（`contrib/builtin/ordered` 死锁）诊断 100% 真实且修复无需动 core；F-17 中 `Conn.Raw` 返回 `driver.ErrBadConn` 强制丢弃物理连接以释放 PG session advisory lock 的机制实测成立；F-16 依赖的 `schedule.WithExclusive/WithTaskTimeout/WithLock` 在已发布 `v0.1.0` 中已存在。
12. **CLI `--dsn` 清单与去 DSN 边界清晰**：全仓非测试 `--dsn` 恰好 **4 处**（`admin export`、`admin import`、`admin schema repair`、`admin sync-roles-sig`）。把 `sync-roles-sig` 挪成 `server roles-sig-sync` 子命令并强制独立 `MIGRATE_DSN` 是**正向安全改进**；`cli/import_guard_test.go` 收紧后仍允许 CLI 经 `sdk/go` 内 `net/http` 调运维流端点，与守卫不冲突。

---

## 2. 实施阻断项（Blocker，11 项）

> 判定标准：按当前终稿直接实施会导致**安全越权、核心业务永久丢失、服务启动失败、存量数据丢失/毁损、静默漏事件或整批主干编译/分发断裂**。
> 另有一项提案级代数阻断 **F-02**（跨 `Forbid` 的 `Union` 会越权放行）单列在 §6 并在表中交叉引用。

### B-01 自助改密被 Q-17 三重锁死：用户改不了；若只放开 policy 则可能变成任意账号密码重置

- **证据级别**：【源码实证，主代理逐行复核一致】+【政策 JSON 复核】
- **独立命中**：R1（H-02）、R2（B-01）、R5（BL-01）三路独立发现。
- **终稿主张**：§4.4.1（`:703`）与 Q-17（`:1258`）规定 `UpdateUserPassword` 为唯一改密入口，本人必填 `old_password`、撤销会话；`UpdateUser` 剥离 `password`/`old_password`。
- **反证**：
  1. 契约 JSON `UpdateUserPassword` 的 `method_spec_text`/`policy_compact` 只有 `admin_role(member, admin, owner) OR scope(users:write)`，**无 `principal_kind(user)`**；`sources` 只有 `server.UsersService.UpdateUserPassword`。普通用户在外层 Authz 直接 403。
  2. 底层 server 用例 `internal/app/server/users.go:263-265` 首行 `appshared.RequireServerPrincipal(ctx)` 拒 `ActorKindEndUser`（`internal/app/shared/authz.go:64-75`）；签名 `(ctx, projectID, userID, newPassword string)` 无 `old_password`，`:280-288` 直接哈希新密码并 `DeleteSessionsByUser` **撤销全部会话（含当前会话）**，返回 `*databases.Document` 而非 JSON notes 写的 `Empty`。
  3. 真正校验 `old_password` 的代码在 `internal/app/client/account.go` 的 `UpdateAccount`（约 `:229,785-788`），而源 `client.UpdateAccount` 只被列在 `UpdateUser.sources` 里——Q-17 从 `UpdateUser` 剥掉密码字段后，这段验旧密码逻辑在新契约中**没有任何目标 RPC 承接**。
  4. 源 `UpdateUserPassword` HTTP 是 `PATCH` 且 `returns (User)`（`proto/server/v1/users.proto:137-151`），目标改成 `PUT` 且 notes 写 `→ Empty`，`change_note` 却称“单源路径/字段平移”。
- **后果**：路径 A 按 JSON 实施 → 全体普通用户永久失去自助改密；路径 B 开发者为过 403 给 policy 补 `user` lane 并复用 `users.go` 用例（或只判 `old_password != ""`）→ **任意登录用户提交他人 `{id}` 即可重置受害者密码并踢掉全部会话**。
- **最小修复**：
  - `UpdateUserPassword` policy 增加 `principal_kind(user)`，`sources` 补充 `client.AccountService.UpdateAccount` 的密码分支来源说明。
  - 在 `laneSpec` 明确拆两条独立用例：user lane 要求 `id ∈ {"me", principal.UserID}`（否则 403/404）→ 调提取自 `account.go` 的 `ChangeOwnPassword`（`password.Verify(old_password, hash)`，失败拒绝）；管理 lane 才走 `RequireServerPrincipal` 的 `UpdateUserPassword`。
  - 明确会话撤销语义（“撤销其他会话保留当前”还是“全撤需重登”，二选一写进 notes 与 `laneSpec`）；返回类型统一并在 §4.2、§4.4.1、JSON 三处同步。

### B-02 放开 `principal_kind(user)` 后多处新 `{id}` 接口无“目标主体归属绑定”——真实拦截器链放行横向 IDOR；`CancelSubscription` 开放用户立即取消他人订阅隐患

- **证据级别**：【实测复现：真实 `AuthInterceptor` + `grpcapi/authz.Interceptor` 链准入通过】+【源码实证，主代理复核】
- **独立命中**：R1（B-01）、R5（H-07、H-08）。
- **反证**：
  - 源“查本人”类 client RPC 原本无目标 ID（从 Principal 取），合并后给路径加了 `{id}`/`{subscription_id}` 并保留 `principal_kind(user)`，但 `laneSpec` 只有“字段白名单 + Command 映射 + 响应投影”（Q-01），**字段白名单管不到路径里的目标对象 ID**。除 `Payments.GetOrder` 外，`GetUser`/`UpdateUser`/`ListSessions`/`DeleteSessions`/`ListUserLogs`/`GetSubscription` 均未在契约中写死 user lane `id` 必须等于本人。
  - 底层现成 server 用例不做本人校验：
    - `Users.GetUser`（`internal/app/server/users.go:92-104`）：第 4 参写成 `_ databases.Principal` **直接丢弃 principal**，无 `RequireServerPrincipal`，直接 `GetByID` 返回含 `email/labels/prefs/status` 的 `userAsDocument`。
    - `Users.ListUserSessions`（`:298-318`）：同样无 `RequireServerPrincipal`、无本人校验，返回 session ID、`user_agent`、`ip` 等。
    - `Subscriptions.GetSubscription`（`internal/app/subscriptions/lifecycle.go:95-114`）：只查 `projectScope`（只验 `ProjectID != ""`），**不校验 `sub.UserID == caller`**。
    - `Admins.GetAdmin`：源 `GetCurrentAdmin` 只查本人（空请求），目标改为 `GET /v1/console/admins/{id}` 且 policy 仅 `permission(console)`（`viewer`/`member` 都有 `console` 标签）——`ListAdmins` 要 `permission(owner, admin)`，单查反而比列表宽松，且 `console.Admins.Get`（`internal/app/console/admins.go:83-90`）内无角色校验，造成权限倒挂。
  - R1 用真实拦截器链实测：普通端用户携带受害者 ID 调 `UsersService.GetUser`/`ListSessions`/`DeleteSessions`/`ListUserLogs`，以及 `viewer` 调 `GetAdmin`，全部 `reachedHandler=true, err=<nil>`。
  - **`CancelSubscription`**：policy `principal_kind(user) OR admin_role(admin, owner) OR scope(subscriptions:write)`，`request_notes` 给 `mode: CANCEL_AT_PERIOD_END | CANCEL_IMMEDIATELY | EXPIRE_NOW`。源 `CancelAtPeriodEnd`（`lifecycle.go:48,63`）校验 `sub.UserID == userID`，但 `ForceCancel`/`ForceExpire` 共用的 `forceTerminal`（`:155` 起）只调 `requireServerWrite`、**不校验 `sub.UserID`**。若实现者让 user lane 支持三种 mode 而放宽守卫，即可立即终止他人订阅；同时源 `reason` 字段在 notes 中丢失。
- **最小修复**：
  - 把 Q-01 `laneSpec` 升级为强制四元组：`laneSelector(Principal)` + **目标主体绑定规则**（user lane 的目标 userID 强制取 `principal.UserID`；显式传了非 `"me"` 且非本人的 `id` 直接 403，禁止静默忽略或透传）+ 字段白名单 + **明确 use-case 选择**（指定调本人版用例还是管理版用例）。
  - `GetAdmin`：非 `owner/admin` 强制 `id=="me" || id==callerID`（或 policy 收紧为 `permission(owner, admin)`，本人仍走 `UpdateCurrentAdmin`/专用 `me` 读接口）。
  - `CancelSubscription` 在 `laneSpec` 写死：**user lane 仅允许 `CANCEL_AT_PERIOD_END`** 并走校验本人的 `CancelAtPeriodEnd`；`CANCEL_IMMEDIATELY`/`EXPIRE_NOW` 仅管理 lane 可调；请求保留 `optional string reason`。补齐 `DeleteSessions` 的 `all`/`session_ids` 互斥与空请求防误全删校验。

### B-03 15+ 条裸 HTTP 路由错绑 gRPC policy 指针且外层 `HTTPMiddleware` 无 Authn 桥接——文件上下传/公开读大面积 401/403，且 `HandlePath` 下路径参数提取失效

- **证据级别**：【实测复现：`authz.HTTPMiddleware`、`InstanceTargetID`、`HandlePath` `r.PathValue` 均实测】+【源码实证】
- **独立命中**：R1（B-02、M-03 关联）、R5（BL-03）、R4（F-03、§3.1）。
- **反证**：
  1. §4.3.5（`:685`）与 Q-21（`:1249`）举例：Storage 文件下载裸路由直接引用 `StorageService.GetFile` 的 `*policy.Policy` 指针并包 `authz.HTTPMiddleware`。
  2. 契约 JSON 中 `GetFile` policy = `principal_kind(admin) OR scope(storage:read) OR resource(storage:read)`，`CreateFile` 也没有 `principal_kind(user)`；而真实裸 handler `internal/api/serverhttp/file_handler.go:840-859` 明确允许 **EndUser 端用户**、**`?token=` file token 匿名下载**（`:556-560`）和**公开 bucket 匿名下载**（`:563-574`）。绑 `GetFile`/`CreateFile` policy 会把这三类合法下载与端用户上传在进 handler **之前**全部挡死。
  3. `authz.HTTPMiddleware`（`grpcapi/authz/http.go:38-61`）**不做认证**，只从 ctx 读库 `principal.From(ctx)`（由 `authn.HTTPMiddleware` 写入）。Torchwood 现有裸 handler 在 handler 内部用自己的 `httpAuth` 认证并产出 Torchwood `shared.Principal`。实测：ctx 只有 Torchwood `contexts.WithPrincipal` 时过 `authz.HTTPMiddleware` 返回 **HTTP 401、`handlerCalled=false`**。
  4. `HandlePath` 与资源提取器双重失效（实测）：`mux.HandlePath` 把参数放在回调第三个 `map[string]string` 参数里，`r.PathValue(...)` 实测全为 `""`；而 `authz.HTTPMiddleware` 只拿得到 `*http.Request`。现有 9 条 Storage 裸路由模板参数还是 camelCase（`{bucketId}`、`{fileId}`，`file_handler.go:130-139`），`FieldID`/`InstanceTargetID` 按 snake_case 查会落空或回退到 query。Torchwood 的 `InstanceTargetID`（`internal/domain/auth/registry.go:80-101`）对 `*http.Request` 实测恒返回哨兵 `"\x00no-instance-target"`——改库 `policy/scope.FieldID`（F-06）不会自动修它。
  5. **裸路由计数漂移与守卫不可运行**：F-03 改的 `server.ExtraRoute` 在 Torchwood 根本没被使用（`grpc.go:154` `DisableHTTP: true`；`server.go:181` 规定 `DisableHTTP` 与 `ExtraRoutes` 互斥，现有 15 条全走 `mux.HandlePath`）。§6.2.2 把 well-known 扩成 4 层（+3 路径）、§6.3.2 加 3 条运维流后，裸路由达 **18~21 条**，但终稿与 preflight 守卫全写死“15 条”，JSON 里也只有整数 `bare_http_route_count_checked: 15` 而无路由清单。此外 `mux.HandlePath` 不支持一段双变量（主代理实测 `/.well-known/torchwood/tools/{service}.{method}/schema` 注册直接报错 `unexpected token "." after segments ...`，见 H-20）。
  6. 若开发者为让下载“能跑通”把外层 policy 粗暴改成 `anonymous:true`，又会在 Storage `resolveReadContext`（`file_handler.go:544-578` 对 `h.authorize` 失败不区分原因继续尝试公开读）与 Q-16 的“无效 API Key 401”之间产生冲突——**裸路由需要精确的认证前置 + 分层授权，不能靠改 `anonymous` 糊弄**。
- **最小修复**：
  - 裸 HTTP 路由**一律使用独立的 `KindHTTP` policy**，禁止引用 server gRPC `GetFile`/`CreateFile` policy 指针；按源裸 handler 的真实允许集合逐条定义（下载/预览外层允许公开/token 候选请求进入，由 `resolveReadContext` 内部完成 file-token/public/RLS 三重裁决，handler 内属主校验严禁删；上传 policy 显式含 `principal_kind(user)` 与源 scope）。
  - 在 `HandlePath` 回调**内部第一层**先写桥接中间件：① 把 `HandlePath` 第三参 `pathParams` 键名从 camelCase 归一为 snake_case 并逐个 `r.SetPathValue(k, v)`；② 跑完整 **HTTP Authn**（复用 `validator.Authenticate`，产出 Torchwood `contexts.Principal` + 库 `principal.With` 双写入，落实 API Key/无效凭证规则）→ ③ `authz.HTTPMiddleware` → ④ handler。同步修 `InstanceTargetID` 支持 `*http.Request` 读 `r.PathValue`。
  - JSON 增加机器可读 `bare_http_routes` 数组（含全部现有 + 新增 well-known 子路由 + 3 条运维流，动态计数，删除“写死 15”）；所有 `HandlePath` 注册处禁止 `_ =` 忽略 error（`file_handler.go` 现状就是 `_ =`），注册失败直接 fatal。

### B-04 `StartChallenge` 的 `branchDecider` 启用标记 `metadata` 在 JSON、当前 proto 与 IR 中都不存在；按“JSON 唯一权威禁手写”落地后分支守卫静默失效

- **证据级别**：【源码实证 + 实测外层 anonymous 放行】
- **独立命中**：R1（M-02）、R2（B-02）、R5（BL-02 关联）。
- **反证**：
  1. §4.1.3（`:318`）规定 `branchDecider` **仅在 `metadata: {"authz_mode": "branch"}` 存在时启用**。但契约 JSON 中 `StartChallenge.method_spec_text` 实测全文为 `policy {\n  anonymous: true\n}`，**全 183 项 `metadata` 出现 0 次**（`label`/`exposure` 同为 0 次）。
  2. 当前 grpcapi v0.6.0 的 `MethodSpec` proto（`policy.proto:35-50`）**还没有 `metadata` 字段**——这也是 R2 用 `DiscardUnknown:false` 能 183/183 反序列化通过的副作用证明（若文本里写了 `metadata`，当前 `genproto v0.5.0` 会直接报 unknown field）。`policy/provider.go:21-28` 的 `policy.MethodSpec` struct 也无 `Metadata`，`policy/build.go:332-348` 构造 `Operation.Metadata` 只来自 `preset`（`spec.go:195` 里 `Operation.Metadata` 字段其实已存在）。
  3. 附录 A（`:1272,1278`）与 §7 阶段 3（`:1221`）要求脚本从 JSON 直填 option 且与 JSON `prototext` 等价、禁止手写改动。照此生成的 proto **必然没有 `metadata`** → `branchDecider` 判定未开启 → 回退外层 `anonymous`。
  4. 实测外层默认 Decider 对匿名请求 `reachedHandler=true`；`AuthInterceptor` 走 `servePublic`。当前未直接发生数据泄露，**唯一原因是** `CreateVerification`（`verification.go:37`）和 `CreateOAuth2LinkSession`（`oauth2.go:82`）首行保留了 `requireUser` 应用层兜底。但 OpenAPI `security` 会把 `StartChallenge` 整体标成匿名公开，且一旦后续分支/用例调整丢失 `requireUser` 即直接匿名越权。
  5. 终稿未规定 `purpose` 未设置或不在 `branchPolicies` map 时如何拒绝；若实现为“查不到回落外层 policy”，任何畸形请求直接以匿名身份放行。
  6. Q-04 推荐 B（`:1255`）要求增加第 8 个需登录分支 `email_change`（主代理已核对原文确为推荐 B），但 JSON `StartChallenge.request_notes` 与顶层 `notes` 仍是 7 分支、无 `email_change`。
- **最小修复**：
  - 不要用“`metadata` 存在与否”当分支守卫的唯一开关：对本仓唯一方法 `AuthService.StartChallenge` 在装配处**显式按方法全名常量绑定 `branchDecider`**（不依赖 F-01 也能先做），或同时加启动期反向断言（期望 branch 方法若 `Metadata["authz_mode"] != "branch"` 或分支 map 为空 → **进程启动失败**，fail-closed）。
  - `purpose` 缺失/未知一律 `Deny(InvalidArgument/PermissionDenied)`，绝不回退外层 `anonymous`；子策略只用源精确策略。
  - JSON 增加结构化 `branch_policies`（分支名 → 完整 MethodSpec text）字段；F-01 规格补全 `policy.MethodSpec.Metadata` 与 `policy/build.go` 并入 `Operation.Metadata` 的逻辑（且不能覆盖框架已有的 `"preset"`、`"method"`、`"path"` 保留键，冲突报错）。
  - 若 Q-04 选 B，同步把 `email_change` 写进 JSON `branch_policies`/`sources` 说明/`request_notes`，并处理 OAuth 发起归口（见 H-11）。

### B-05 “183 项全部通过 ValidateWith、可直接粘贴”系用假词表测得且漏跑 `policy.Build`：真实仓库下 176/183 通过、`policy.Build` 报 190 违例，CI `buf lint/build` 抓不到

- **证据级别**：【实测复现，主代理阅读完整运行日志核实】
- **独立命中**：R1（M-01）、R2（B-03）。
- **反证**（真实调用 `domainauth.PolicyRegistry()` 与 `domainauth.PolicyVocabulary()`，非自造验证器；日志 `adv_contract_work/logs/policycheck.log` 主代理已逐行查看）：
  - `prototext.Unmarshal` 严格通过：183/183。
  - `ValidateWith` 用**仓库真实 Registry + Vocabulary**：**pass=176, fail=7**——7 个 RuntimeVariables 非匿名 RPC 全部报 `scope resource "runtime_variables" is not in vocabulary domain "scope"`。根因：`internal/domain/auth/policy.go:59` 常量 `ScopeRuntimeVars` 值仍是 `"runtime_vars"`（主代理 Read 核实），`AllScopeResources`（`:63-68`）与 `ScopeVocabularyResources()` 均无 `"runtime_variables"`。此前报 183/183 的脚本 `verify_repo_contract.go:107-108` 手写了包含 `"runtime_variables"` 的硬编码 `outRes` 词表。
  - `policy.Build`（比 `ValidateWith` 多查 `exposure` 等）：原样 JSON `method_spec_text`（0 条含 `exposure`）构造真实 `FileDescriptor` 后报 **190 项违例**（183 个 `missing exposure` + 7 个 scope 词表）；手工补 `exposure` 后仍剩 7 个违例（`policy/build.go:300-306`）。
  - CI 门禁 `buf lint`、`buf build` 对同批草稿 proto **均 exit=0**（实测），**不会触发 `policy.Build` 或 scope 词表校验**——CI 全绿但服务启动 `buildMethodPolicies()`（`provides.go:43`）直接报错退出。
  - `exposure`/`label` 取值规则未闭环：`grpcapi/surface/surface.go:134-153` 规定 `EXPOSURE_PUBLIC` 必须有 HTTP binding、`EXPOSURE_INTERNAL` 有 HTTP binding 报错；183 个都有 HTTP 规则的方法具体该填哪个值、与 Q-11 `label`=Service 短名的关系，终稿没有完整映射表。
  - **连带 API Key 创建瘫痪风险**：`VocabularyFromPolicies`（`policy.go:98-103`，主代理已 Read）第一行调用将被退役的 `Views(set)`，失败时 fallback 返回**只含 `*` 和 `all` 的空词表**；它构造的 `valid` 又是点号 `res.op` 形态（`:119-120`）。而 `APIKeys.CreateInternal`（`internal/app/server/apikeys.go:100`）用它做 `vocab.Valid(s)` 校验——若按 §4.3.1 删 `Views` 却没同步重写 `VocabularyFromPolicies` 和 `cmd/server/internal/runtime/provides.go:82-83`，要么启动断言失败，要么 fallback 导致**除 `*`/`all` 外所有 API Key scope 创建报 400**。
- **最小修复**：
  - 契约 JSON 每项直接给出完整可粘贴的 `method_spec_text`（含 `policy`、`exposure`、作为 OpenAPI tag 的 `label`、必要的 `metadata`），并在顶层给出 file/service 默认 exposure 的确定值；删除“按需补”措辞。
  - 把 `ScopeRuntimeVars` 常量改为 `"runtime_variables"`（及 `AllScopeResources`/`ScopeVocabularyResources`、存量 API Key scope 迁移 SQL）列入同一原子改动；`VocabularyFromPolicies` 改为直接遍历 `policy.Set.Operations()` 收集规范化 `resource:op`（并明确点号 `res.op` 与冒号 `res:op` 的 `Valid` 等价规则），不再调 `Views()`。
  - CI 门禁强制新增：基于真实编译的 `FileDescriptorSet` 跑 **`policy.Build`（真实 `PolicyRegistry`/`PolicyVocabulary`）+ `surface.Build` 全部 0 error** 的 Go 测试（`buf lint/build` 保留但不能替代它）。

### B-06 迁移基线 squash 为 `000001_baseline` 使所有存量内测库“升级报错、静默漏迁移或 Dirty”，唯一过门禁路径是清库但代价未拍板

- **证据级别**：【实测复现：golang-migrate v4.18.3 驱动真实 PG 16 三条路径全败】+【源码实证，主代理复核】
- **独立命中**：R3（B-01、H-02 关联）、R5（BL-04）。
- **反证**：
  - 存量迁移编号（主代理 `ls` 核实）：全局 `db/migrations` 有 `000001`~`000012`（12 up + 12 down）；项目 `internal/infra/projectschema/migrations` 有 29 个 up、18 个 down（最高 version **29**，其 SQL 含 `{{schema}}` 模板占位符由 `migrator.go:158` 替换，不是全局 golang-migrate 机制）。终稿 §5.1 要把全局压成 `db/migrations/000001_baseline.up.sql`、项目压成 `000001_baseline.up.sql`，删除全部 30 个 `down.sql`，且 §5.6.3 第 4 步要求 preflight 检查 `schema_migrations` 版本等于终态基线版本。
  - 实测三条非清库路径全败：
    1. **老库全局 `version=12, dirty=false`**：换成只剩 `000001_baseline` 的目录后 `migrate.Up()` 报 `no migration found for version 12: read down for version 12 ... file does not exist`（缺 v12 down 与版本 12 记录同时触发），版本永远停在 12，preflight 永远拒绝启动并提示跑 `db:migrate`（死循环指引）。
    2. **老库恰好 `version=1`**：`Up()` 返回 `ErrNoChange`（`no change`），新的基线变更（如 RV 表名、`internal_id` 改动、去 `physical_name`）**完全不执行**，而 §5.6.3 `version==1` 自检反而**通过**，服务带残缺旧 schema 上线。
    3. **手工 force 到 0/1 重放**：非幂等 `CREATE TABLE` 撞已存在对象报错，golang-migrate 写入 `version=1, dirty=true`，后续报 `Dirty database version 1`。
  - **项目内 schema 账本**：`internal/infra/projectschema/migrator.go:142-154`（主代理 Read 核实）查 `MAX(version)` 为 `applied` 并跳过 `f.version <= applied`。存量项目 `applied` 普遍在 12~29，`version=1` 的新基线 **100% 被跳过**。
  - **清库的真实代价**（终稿未列出）：`docker:purge` 清空 PG 会连同 `projects`（及 `internal_id` 序列锚点）、`admins`、项目内 `users`/`identities`（登录用户）、OAuth `client_secret` 与 redirect allowlist、API Keys、邀请码、支付订单/订阅/资产扣费账本、Runtime Variables 与 50 版历史、以及 `public.runbook_steps`（`000009` 建表，FK `ON DELETE CASCADE` 挂 `projects`）一起清空。现有文档导出明确**不导出控制面行与静态平面**（`import.go:58-60`“目标项目必须已存在”），且新 server 在老库上被 preflight 拦死、旧 `torchwood --dsn` 导出又被 §6.3 删了——**清库前连“用文档导出救数据”的顺手通道都不存在**。
  - **MIGRATE_DSN 回落与角色引导坑**：`mise.toml:56` 的 `db:migrate` DSN 为 `${MIGRATE_DSN:-${TORCHWOOD_DATA_DATABASE_SOURCE:-...}}`——未显式设 `MIGRATE_DSN` 时会拿**低权限运行 DSN** 去跑基线 DDL/建角色。实测非 superuser（即便只有 `CREATEROLE`）创建 `tw_system BYPASSRLS` 报 `42501 permission denied to create role`，在 `DO` 块里也能在进入 `duplicate_object` 捕获前失败；非 superuser 对 superuser 已建好的 `tw_owner` 执行 `GRANT tw_owner TO ...` 同样报 `42501`（无 `ADMIN OPTION`）。因此终稿 §5.1 写的执行身份“superuser/owner”不成立，必须是**集群 superuser（或专门引导角色）**，且同一 PG 实例建多个 Torchwood database 共享 cluster 级 `tw_*` 角色时，授权必须靠集群 bootstrap/`db-grants` 而非库内 `GRANT ... TO CURRENT_USER` 碰巧授对。
- **最小修复**（历史候选方案，**存量口径已于 2026-12-28 拍板为下文的「wipe 终版落地口径」**，桥接迁移候选仅留档不再采用）：
  - **推荐保数据方案**：全新库仍可用合并后的终态基线；但对已运行过旧迁移的环境提供**单调递增的桥接迁移**：全局新增 `000013_baseline_converge.up.sql`（不在老库回退到 1），项目新增 `000030_baseline_converge.up.sql`（走现有 `projectschema` 的 `{{schema}}` 与 `MAX(version)` 机制自然执行到 30），幂等执行 `ALTER`/改名/序列对齐/数据回填/删旧列旧表。preflight 检查目标版本改为对应分支的单调目标版本（新库与桥接后老库收敛到同一终态结构，校验实际 schema 形状或桥接版本，而非死卡“版本号=1”）。
  - **若明确选择清库（wipe）**：必须在 §5.1 与 §8 用醒目文字写明“内测升级 = 销毁重建 PG 全库”，并在升级 Runbook 中给出**旧二进制停机前全量 pg_dump（全局库 + 所有 `tw_<project>` schema）→ 备份校验 → 重建 → 恢复/人工重建项目与 Key** 的剧本；`mise db:migrate` 删除 `TORCHWOOD_DATA_DATABASE_SOURCE` 回落，缺 `MIGRATE_DSN` 直接 fail-fast。
  - 集群 `tw_*` 角色预创建与 `GRANT` 授权从数据库内迁移剥离到集群级 bootstrap（`docker/dokploy/bootstrap-roles.sql` 与 Helm/compose 统一调用顺序：`migrate → db-grants → roles-sig-sync`），删去执行身份“/owner”。

- **【已拍板 · 2026-12-28】wipe 终版落地口径（取代上述“二选一”分支，以下全部为强制要求）**：
  1. **基线形状**：全局压成 `db/migrations/000001_baseline.up.sql`、项目压成 `internal/infra/projectschema/migrations/000001_baseline.up.sql`，删除 30 个 `down.sql`。preflight 只读快查 `schema_migrations.version = 1 AND dirty = false`——在**全新空库**上 `version=1` 就是真基线，原反证路径 2（老库假 `version=1` 导致 `no change`）因物理清库而彻底消失；项目侧 `migrator.go` 的 `MAX(version)` 逻辑无需改（新建 schema `applied=0` 自然执行 v1 并记 `version=1`），`CreateProject` 新项目同步建 schema 跑 v1 不变。
  2. **唯一合法升级动作 = 销毁并重建整个 PG database**：Torchwood 的全局控制面表、`tw_<project>` 项目 schema、`tw_<project>_<db>` 业务文档 schema **都在同一个 PG database 内**，一次重建 database 即全部清空。**严禁**在保留旧 schema / 旧 `schema_migrations` 的老库上重放 `000001` 或手工 `force 1`。
  3. **旧 `pg_dump` 只作冷备存档，严禁恢复进新基线库**：旧 dump 内含 `public.schema_migrations` 的 `version=12` 记录与 `runtime_var_sets` 等旧表名——若先灌 dump 再迁移会精确复现 B-06 反证路径 1（卡在 version 12 报 `no migration found`）；若灌进已建基线的库则直接撞已存在表。新环境建空库后顺序为：跑 `000001` 基线 → 集群 bootstrap/`db-grants` → `roles-sig-sync`（配合 H-01 改为 pre-upgrade/手动 Job）→ 通过 Console / 初始化配置 / CLI **重新创建 `admins`、首个 `projects`、OAuth Providers、API Keys**；`runbook` 在新库从干净状态重新 `up`（`runbook_steps` 账本重新记账）。清库前可用旧二进制做一次 `pg_dump` 冷备存档仅用于人工查历史数，**不承诺结构恢复兼容**。
  4. **连带清理 Redis 与对象存储（只清 PG 会留雷）**：
     - **本地开发标准路径**：`mise run docker:purge`（实为 `docker compose down -v`，会同时删除 `postgres_data`、`redis_data`、`minio_data` 三卷）→ `mise run docker:up`（空卷触发 `initdb` 重建 `tw_authenticator` 并应用当前 `TORCHWOOD_AUTH_PASSWORD`）→ 按上面顺序跑迁移/授权/同步。
     - **非本地或托管 PG（不能只靠删 volume）**：① 由集群 superuser 执行 `DROP DATABASE <db> WITH (FORCE)` + `CREATE DATABASE <db>`（在 `postgres` 维护库执行）；② **重新核对 `tw_authenticator` 登录密码与集群角色成员关系**——`DROP/CREATE DATABASE` **不会**删除或重置已存在的集群级 `tw_authenticator`（它仍是 initdb 首次写入的旧密码）和 `tw_owner/tw_app/tw_system` 成员关系，若 `.env` 改过密码必须 `ALTER ROLE tw_authenticator WITH PASSWORD ...` 并重跑 bootstrap 授权脚本；③ 清理 Redis 中 `torchwood:*` 键，尤其是 Stream `torchwood:events` 与函数队列 `torchwood:queue:functions-invocations`（**否则清库前遗留的 function invocation 消息会在空库上消费报错、反复重投**）及旧缓存的 `roles_sig`/project 缓存；④ 清空旧 MinIO bucket 对象（否则 DB 里 `buckets/files` 元数据已清空，S3 里残留永久孤儿对象）。
     - 安全护栏：任何清库脚本/文档必须醒目警告不得对共享 PG 实例上其他业务库执行 `DROP DATABASE` / `DROP ROLE`，也不得在非本地环境执行 `mise run docker:purge`。
  5. **集群角色与 `MIGRATE_DSN` 约束不因 wipe 豁免**：基线 SQL 内不再裸写 `CREATE ROLE tw_system ... BYPASSRLS` 或 `GRANT tw_* TO CURRENT_USER`（`000004` 现在的写法是盲 `CREATE` + 仅捕获 `duplicate_object`，角色已存在时非 superuser 仍报 `42501`）。统一收口到集群级 bootstrap 创建三角色、`tw_authenticator` 与 membership（`migrate` 基线只做本库对象 DDL 和对象级 `GRANT ... TO tw_owner/tw_app/tw_system`）；`mise.toml` `db:migrate` **删除 `TORCHWOOD_DATA_DATABASE_SOURCE` 回落**，未显式设置 `MIGRATE_DSN` 直接 fail-fast，且 `MIGRATE_DSN` 执行身份必须是集群 superuser（或由 superuser 预先完成角色 bootstrap 后的库 owner）。
  6. **wipe 带来的明确简化收益（同步删去终稿包袱）**：由于旧 API Key 随清库全部消失、新环境直接签发 canonical `resource:op` scope 的新 Key，以下内容**直接删除**：§4.3.4（`api-v1-cross-review.md:675-676`）的存量 `api_keys.scopes` 迁移 SQL 与 dry-run 脚本；§1 表第 20 行（`:104`）“提供存量 Key scopes 幂等迁移 SQL”表述；§7 阶段 3（`:1219`）“存量 Key 迁移 SQL”工作项；Q-15（`:1246`）与 Q-18（`:1263`）中“存量 Key `:`/`.` 混用 scope 迁移 SQL”步骤。**但注意**：`ParseScopeToken` 把 `databases:read` 误拆成“实例 ID”及 `HasScope` 裸串比较的代码 bug 修复（BUG-08）**仍然必做**——因为新 canonical scope 本身就是 `:` 分隔，删的只是数据迁移 SQL，不是解析器修复。

### B-07 事件链：`W=2000` overlap 回扫与 `ListChanges` 单 RR 事务都治不了 `seq` 提交乱序——实测两笔事务即永久丢事件且死信无记录

- **证据级别**：【实测复现：在真实 `000002` identity outbox 上跑实现 §5.5.2 算法的 PL/pgSQL `fan_round()`】
- **独立命中**：R3（B-02、H-08；M-03 关联）。
- **终稿主张**：§5.5.2（`:916-920`）回扫 `WHERE seq > GREATEST(c-2000,0) AND seq <= c` + 前沿最多 4 页×500 行推进游标到本轮最大前沿 seq；称 overlap 可解决晚提交空洞、`ListChanges` 改单 RR 事务修复 BUG-20，并认为把 outbox INSERT 挪到 COMMIT 前可“压到毫秒级”。
- **实测与数学反证**：
  - `document_events_outbox.seq` 是 `GENERATED ALWAYS AS IDENTITY`（`db/migrations/000002_events_outbox.up.sql:21`），**INSERT 时分配而非 COMMIT 时分配**，事务可见性由 COMMIT 决定。
  - **超窗实测**：T1 `BEGIN` 插入拿到 `seq=1` 未提交；T2 用一条 `generate_series(1,2000)` 批量插入拿到 `seq=2..2001` 并先 COMMIT（**不需要 2000 个并发事务，一笔批量语句就能分配 2000 个 seq**）。fanout 跑第 1 轮把游标推到 `c=2001`；回扫下界为 `seq > c-2000` 即 `seq > 1`（严格大于！）。随后 T1 `COMMIT`（`seq=1` 变为可见），连跑 5 轮 fanout，实测结果 `(seq1_delivered, total_delivered, min_seq, max_seq, cursor) = (0, 2000, 2, 2001, 2001)`——**`seq=1` 永远落在回扫下界之外、前沿条件之外，永久不被物化，且不写死信表、监控 `outboxPending` 显示 0 积压**。
  - “COMMIT 前统一 INSERT”只缩短“取号→提交”间隔，不能改变两个并发事务 T1/T2 各自先 INSERT 再 COMMIT 时 T2 先提交的顺序。
  - **`ListChanges` 单 RR 实测同样漏**（H-08）：已提交 `seq=1..10`；Tlate 开事务拿 `seq=11` 未提交；另一连接提交 `seq=12`。第 1 次 `ListChanges(since=10)` 在单只读 RR 事务内返回 `[12]`、`has_more=false`，SDK（`sdk/go/server/databases.go:447-453`）游标推进到 `12`。Tlate 提交后第 2 次请求带 `since=12`：通过 `MIN(seq)` 检查，返回 `[]`——**`seq=11` 永远不再出现**（SDK 消费端本地副本长期停留在旧版本且无报错）。
- **最小修复**：
  - 承认 `seq` 游标无法靠固定 `W` 数学保证不重不漏，给出**在途写事务地平线**或**按 `event_id` 对账补偿**：游标只允许推进到不超过所有仍在途写事务最小 outbox seq 的安全水位（例如借助 `pg_current_snapshot()`/`pg_stat_activity.backend_xmin` 追踪持有未提交 outbox 行的最老事务 `xmin` 或在 outbox 同事务登记轻量 open-tx 最小 seq）；或实现**定期按缺失 `event_id` 反查 outbox 集合补物化的对账器**（幂等键兜底），而不是只做 `seq` 区间回扫。
  - `ListChanges` 续传协议改为**服务端重叠下界 + 客户端 `event_id` 去重**（如 SDK 续传固定回退 K 条 seq 或用 `overlap_seq`），过期判断改用持久化的 `last_pruned_seq`（见 H-04）。验收门禁必须包含“T1 先拿 seq 挂起、T2 单批提交 >W 条、T1 后提交”的测试用例，替换只测小乱序的用例。

### B-08 在线索引 CIC 通道存在“假生效”与锁队列停服链：INVALID 唯一索引被 `IF NOT EXISTS` 跳过标 `active` 后写入重复数据；`delete_index` 走普通事务内 `DROP INDEX`；Runbook 把 failed 索引误判 skip

- **证据级别**：【实测复现：隔离 PG 16 复现 INVALID 唯一索引写入重复值、同名并发 CIC 阻塞/死锁、普通 DROP 锁链】+【源码实证，主代理复核】
- **独立命中**：R3（B-03、H-09、H-10、H-11），并关联 §6.4 Runbook `create_index`。
- **反证**：
  1. **首轮不清残留 + `IF NOT EXISTS` 假成功**（主代理 Read 核实 `internal/infra/documentdb/postgres_online_ddl.go:213-224`）：循环内 `if lastErr != nil` 才执行清理 `dropStmt`——**进入函数第 1 次 attempt 时 `lastErr` 为 nil，不清理此前已存在的 INVALID 同名索引**。`indexBeginBuilding`（`:269-278`）又允许 `building/failed` 重入，注释却声称“重入前清理已覆盖”。
  2. **PG 实测后果**：对含重复值的表跑 `CREATE UNIQUE INDEX CONCURRENTLY` 失败后留下 `indisvalid=false`（锁超时失败时甚至 `indisready=true`）索引；删掉重复行后执行 `CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS ...` 返回 **`err=<nil>`（成功）但 `indisvalid` 仍为 `false`**；随后 `INSERT` 重复值 **`err=<nil>` 成功**！若事务 B 把 catalog 标成 `active`，数据库和 API 都宣称唯一索引生效，实际完全不保证唯一性。实测同名不同列并发 CIC 还会互相等锁超时或报 `deadlock detected`。
  3. **普通 `DROP INDEX` 锁车队堵死全表读写**：外层失败清理 `dropIndexStatement` 生成的是普通 **`DROP INDEX IF EXISTS`（无 `CONCURRENTLY`）** 并在事务内执行（`postgres_collection_ddl.go:484-495`）；清理失败只记日志继续把 catalog 置 `failed`（给下一次 `IF NOT EXISTS` 留假成功入口）。`delete_index` 在 §5.4.1 第 3 点**根本没有定义规则**（只写了 `create_index`），若复用现有 `DeleteIndex`（`postgres_permissions.go:864-905`）则是把普通 `DROP INDEX` 和 `UPDATE catalog_collections` 放进同一个 `RunInTx` 事务——`ACCESS EXCLUSIVE` 锁。实测锁链：RR 导出快照（§6.3 允许 RR 快照持续 30m）→ CIC `lock_timeout=2s` 等快照超时留 INVALID → 普通 `DROP INDEX`（无外层 `lock_timeout`）等 RR 快照 → 业务 `INSERT`/`SELECT` 排在 `DROP INDEX` 后面全部堵死。
  4. **超时/取消状态悬挂**：CIC 失败后源码用**同一个已取消/超时的 `ctx`** 去跑 `indexSetStatus(failed)` 和清理 DROP，失败仅 `slog.Error` 忽略，catalog 留 `building`；CIC 只设 `lock_timeout` 未设 `statement_timeout`，而大表建索引会撞 pgdriver 默认 `ReadTimeout=60s`（`clients/database.go:99`）。
  5. **`Index` proto 不加 `status` 与 `GetCollection` 原样返回打架（Runbook 假成功）**：`indexSetStatus`（`postgres_online_ddl.go:310-317`）把 `failed`/`building` 项原地留在 `catalog_collections.indexes` JSONB 里；`mapCollectionRow` 与 API 映射（`internal/api/servergrpc/databases.go:977-988`）把**所有** `c.Indexes` 不过滤 `active` 全量 append 到 proto，而 `Index` proto 又没有 `status` 字段可供下游判断。Runbook `ensureIndex`（`internal/pkg/runbook/runbook_reconcile.go:1216-1231`）在 `GetCollection.indexes` 里找到同 `id` 且字段比较相等就返回 `"skipped"` 成功——**物理索引根本没建出来，Runbook 却报成功跳过**。终稿 §6.4 写“`compareRunbookIndex` 不比较 `building`，因此对 Runbook 零影响”恰好说反了因果。
  6. **契约自相矛盾**：JSON `ApplySchemaChanges.request_notes` 仍写“单事务原子顺序执行，失败全回滚”，与索引批逐项目独立 CIC 提交、失败部分生效直接冲突；`ApplySchemaChanges` 返回类型在 §4.2/JSON 写 `Collection`、§4.4.3 proto 代码块写 `ApplySchemaChangesResponse`；proto 片段（`:717-735`）没有禁混批 message CEL，`SchemaChange` oneof 也没加 `required`（`{}` 空元素可通过校验）。
- **最小修复**：
  - 状态机管理的 CIC **去掉 `IF NOT EXISTS`**；进入 CIC 前（含第 1 次 attempt）先检查 `pg_index`，对同名但 `!indisvalid` 或定义不符的索引，在**独立连接（钉住 `*sql.Conn`）上以 `DROP INDEX CONCURRENTLY`（事务外、显式短 `lock_timeout`、有界退避）**清理。
  - CIC 成功后、事务 B 标 `active` 前强制查询 `pg_index` 断言 **`indisvalid AND indisready`** 且 `pg_get_indexdef` 与期望定义一致，不符绝不标 `active`。
  - 所有失败清理/对账/重试路径的普通 `DROP INDEX` 一律改为 `DROP INDEX CONCURRENTLY`；为 `delete_index` 明确独立规则（事务外 `DROP INDEX CONCURRENTLY IF EXISTS` → 成功后短事务更新 catalog；任何路径禁止普通 `DROP INDEX`）。
  - CIC 的收尾落账与清理使用独立的 `context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)`；CIC 连接显式设匹配的 `statement_timeout` 并解决 60s socket `ReadTimeout` 对大表 CIC 的误杀。
  - 公开 `GetCollection`/`Collection` 映射只输出 `active`（建议把 `building/failed` 操作记录拆到内部 `catalog_index_operations` 表，物理生效后再写入 `catalog_collections.indexes`）；同步修正 JSON/文档/返回值类型三处口径，并在 `ApplySchemaChangesRequest` 与 `SchemaChange` 上加 protovalidate CEL（禁混批 + `oneof` `required=true` + 预演循环拒空分支）。

### B-09 裸 HTTP `:import`/`:export`/`:repair-schema` 三重高危叠加：`projects:write` API Key 借 `RoleSystem` 绕过文档 ACL；导入先 `DROP TABLE CASCADE` 再分批提交（中途失败原数据全毁）；无并发闸的慢请求 DoS

- **证据级别**：【源码实证，主代理核对行号逻辑】+【逻辑推演】（叠加 `import.go` 现有行为与终稿 HTTP 包装规则）
- **独立命中**：R3（B-04）、R1（H-04）、R5（H-15）。
- **反证**：
  1. **权限与 RLS 自相矛盾**：§5.3.1（`:833`）刚承诺“API Key 任何 scope 永不 bypass RLS”，§6.3.1（`:1137`）立刻规定 `:export`/`:import` 复用运行连接池和 **`RoleSystem`（`BYPASSRLS`）内部身份**执行；而 `:export` policy（`:1147`）允许 `scope(projects:write)`。一把只能改项目配置的 CI API Key（`projects:write`）调普通文档接口被 `_acl` 挡住，改调 `POST /v1/projects/{ownProject}:export` 就能把项目内所有私有文档连同 `_acl` 打包带走，调 `:import` 更能 `RoleSystem` 覆盖全库并执行 DDL/DROP。三个 `HandlePath` 端点都在 gRPC 拦截链之外，§4.3.3 的限流/审计/用量链对它们**完全不生效**，表格却只写了 policy 字符串（未写如何挂 HTTP Authn 与 RateLimit；若只包 `authz.HTTPMiddleware` 则复现 B-03 的 nil Principal）。
  2. **先毁后导、非原子不可回滚**：现有执行体 `internal/infra/documentdb/import.go` 阶段一（`:147-208`）对 manifest 每个集合先 `DROP TABLE IF EXISTS ... CASCADE`（`:173`）+ 删 catalog + 重建空表，**全部 DROP 完才进入阶段二**按 500 行/批逐事务插入（`:222-245`），行数不匹配检查（`:241-245`）还在该批已提交之后！改成 HTTP NDJSON 流后，坏行、类型错误、客户端断网、代理 60s 空闲超时、60m 内部 deadline 任何一个触发，只回滚“当前这一批”——**此前所有集合的 DROP 和已提交批次全部不可回滚**，项目变成半空壳；重试又从头 DROP 一遍。
  3. **资源耗尽条件齐全**：`:import` 上限 **20GB** body、内部 deadline **60m**、豁免 `TimeoutHandler`，且 §6.3.2 表格**只给 `:export` 写了并发信号量 ≤2，没给 `:import`/`:repair-schema` 写并发上限**；`grpc_gateway.go:211-212` `ReadTimeout=0`；`MaxBytesReader` 限总量不限速率，慢速 trickle 流可长期占住 goroutine、DB 连接并反复持有项目 DDL 锁。nginx/ingress/Caddy 外层代理的 `proxy_read_timeout`/请求体缓冲配置也未列入同步改造清单。
  4. **`:repair-schema` 业务范围收窄**：源 `cli/admin_schema.go:32-40` 调 `ReconcileSchemaDrift`，遍历**全局 catalog 全部项目的所有业务集合**做跨租户漂移修复；目标缩成 `/v1/projects/{id}:repair-schema` 单项目路径且允许 API Key“只能修自己项目”，原“平台运维一键修复全平台漂移”能力没有承载入口。
- **最小修复**：
  - **权限收紧**：`:import`、`:repair-schema` 与全量备份级 `:export` 仅允许**人类高权限凭证**（Console `owner`/`admin` 且通过项目成员校验，或平台超管）调用，**禁止普通 `projects:write` API Key 触达**；若确需开放 API Key 备份，另设专用最小 scope（需先扩展 `scope` 词表 `isOp` 允许的操作集合）且导出数据访问使用调用者自身的 `tw_app` RLS 身份而非 `RoleSystem`。`:export` 也加强确认参数与 `metadata: {"audit": "always"}` 强制审计。
  - **完整 HTTP 中间件链**：三个 `HandlePath` 外层统一套 `ClientInfo → HTTP Authn（双 principal 桥接）→ authz.HTTPMiddleware → HTTP RateLimit → Audit`；三个端点全部配置**实例级 + 项目级并发信号量**（如每实例 import/repair ≤1，超出 429 + `Retry-After`），设请求体读取 idle timeout 与前置反代超时/buffering 配置说明。
  - **导入改原子切换（staging 模式）**：NDJSON 全量先落隔离 staging schema/新物理表 → 完整校验所有集合的 SHA-256、`row_count`、Schema 兼容性与约束 → 最后在一个受控短事务维护窗口内原子 `RENAME`/swap 替换旧表；任何中途断连或校验失败直接丢弃 staging，线上原表分毫不动。若短期做不到 staging，必须在契约和 CLI 输出显著标注“导入非原子、中断将损毁目标数据”并默认要求目标为全新空项目。
  - `:repair-schema` 若需保留全局运维能力，另提供平台级 `POST /v1/admin:repair-schema`（仅平台超管 `permission(owner)`）或明确文档声明改为逐项目循环并说明原因。

### B-10 契约 JSON 的 `request_notes` 未同步 8 项拆回与 Q 拍板，且字段模型缺失——阶段 3“按 JSON 生成且只校验 policy”会把已否决的高危分支写回 proto

- **证据级别**：【源码实证：直接从 JSON 抽取比对，主代理逐项复核】
- **独立命中**：R2（H-01）、R5（BL-02）；主代理已用 Python 直接读取 JSON 验证下列每一条原文。
- **反证**（以下是契约 JSON 当前文件里的原样字段，不是转述；终稿附录 A 指定它是“唯一权威的机器清单”，§7 阶段 3 要求按它生成 proto 并手写补消息字段，而门禁**只校验 `method_spec_text` 与 JSON `prototext` 等价，不校验请求/响应字段**）：

  | 目标 RPC | JSON `request_notes` 原文摘要（主代理已复核） | 与正文 / `change_note` / `sources` 的直接冲突 |
  |---|---|---|
  | `AuthService.CompleteChallenge` | `oneof payload（4 分支）: ... / oauth_link{provider,code,state} → CompleteChallengeResponse{user?}` | 拆回 #2 与 Q-02（`:1236`）明确 `oauth_link` 已拆到 `LinkOAuthIdentity`、此处只剩 **3 个纯匿名 secret 分支**；该项 `sources` 也只有 3 个（不含 `oauth_link` 源）。按 notes 实现等于**把匿名 OAuth 账号绑定漏洞写回去** |
  | `FunctionsService.InvokeFunction` | `调用载荷/方法/headers（管理调用可带 user_id 模拟用户） → 执行结果` | §4.1.1 #4（`:292`）加粗明令“**严禁** `user_id` 模拟他人字段”；`sources` 只有 client 源且 policy 为 `principal_kind(user)`——普通用户 lane 出现 `user_id` 备注即提权诱饵；同时漏了源真实字段 `idempotency_key` |
  | `UsersService.UpdateUser` | notes 仍列 `optional ... email` | Q-17 选 A（`:1258`）明写 `UpdateUser` 移除直改 `email`（改走 `StartChallenge(email_change)`） |
  | `GroupsService.UpdateMembership` | `{optional roles, optional status}（吸收 UpdateMembershipStatus 与 UpdateMembership）` | 拆回 #5（§4.1.1 #5）明确 `UpdateMembership` **只收 `roles`**，`change_note` 也写 `(roles only)` |
  | `ProjectsService.UpdateProject` | `optional redirect_allowlist（吸收 UpdateOAuthRedirectAllowlist）` | 拆回 #6 明确该字段已拆走、保留侧恢复源 4 字段（`id,name,description,registration_policy`），`change_note` 也写 `(original 4 fields)` |
  | `WebhooksService.ListDeliveries` | `可选 delivery_id 单查（吸收 GetDelivery）` | Q-13 选 B 与拆回 #8 明确独立 `GetDelivery`、`ListDeliveries` 去掉 `delivery_id`；`change_note` 也写 `no delivery_id` |
  | `AuthService.VerifyToken` | `{token?}：不传则自省当前凭证（替代 WhoAmI） → PrincipalInfo` | `WhoAmI` 已拆到 `APIKeysService`，该项 `sources` 只有 server `VerifyToken`，`change_note` 写 `token required -> VerifyTokenResponse` |
  | `GroupsService.ListGroups` | `普通用户自动只看所在组` | 这是 Q-19 的备选 **B** 口径；Q-19 推荐 **A**（`:1260`）是保留源全项目组可见（源 `internal/app/server/groups.go:136-150` 确实不按成员过滤）以支持组发现 |
  | `GroupsService.UpdateGroup` | `{group_id, optional name, optional prefs}`；`change_note` 标 `【能力补齐】…开放 optional name` | Q-03 选 B 明令“不引入超出源 265 的新能力、去掉【能力补齐】误标”；`sources` 只有 `server.Groups.UpdateGroupPrefs`（源无改组名 `name` 入口）；且路径是 `PATCH /v1/groups/{id}`（`{id}` 与 notes 的 `group_id` 不一致，`buf`/`gateway` 下 `{id}` 绑不到 `group_id` 字段） |
  | `UsersService.DeleteUser` | `删除用户（注销/管理删除）` | “注销”（软删）已拆给 `DeleteAccount`，`DeleteUser` 仅硬删 |
  | 正文 §4.2 Markdown 表 | 第 **346** 行（`CompleteChallenge`）单元格在 `（除 password_reset 外返回` 处戛然而止；第 **540** 行（`PublishRuntimeVariableSet`）在 `（含新 revision/e` 处截断 | 主代理已核实这两行确为残句（Markdown 表与 JSON 不是同一脚本同源产出） |

  此外还有结构性缺失：JSON 每项只有 `service, name, http_method, http_path, method_spec_text, policy_compact, request_notes, sources, change_note` **9 个字段**——**没有 `request_type`、`response_type`、`body`、`additional_bindings`、`request_fields`、`response_fields`、`branch_policies`、`metadata`**；`sources` 用非全名短前缀 `"server.X.Y"`（直接喂给 `protoregistry` 会全部判缺失，需外部硬编码映射到 `torchwood.server.v1.`）；顶层只有 `bare_http_route_count_checked: 15` 整数而没有裸路由清单。
- **最小修复**：
  - **废弃自由文本 `request_notes` 作为 proto/实现生成依据**。以 `tw_proto_dump.json`（或重新 `buf build` 反射导出，字段名/类型/字段号/`optional`/oneof 精确到机器可读）+ 8 项拆回结果 + Q 拍板为真源，为 JSON 每项生成结构化的 `request_fields`/`response_type`/`body`/`additional_bindings`/`method_spec` 完整文本/`branch_policies`（仅 `StartChallenge`）与 `source_field_map`（每个源字段 → 目标字段路径或显式拍板省略原因）。
  - `method_spec_text` 升级为完整 MethodSpec 文本（含 `exposure`、`label`、`policy`、必要的 `metadata`），`sources` 改存完整 gRPC FullMethod（`/torchwood.server.v1.Service/Method`）或提供 `source_full_methods` 字段。
  - JSON 增加完整 `bare_http_routes` 数组（method/path/policy/text/超时豁免标记）。
  - Markdown §4.2 全表由同一脚本从 JSON 生成（根治第 346、540 行截断）；CI 加**禁词/禁用字段机器断言**（拆回保留侧禁止出现已拆出字段：`CompleteChallenge` 无 `oauth_link`、`InvokeFunction` 无 `user_id`、`UpdateMembership` 无 `status`、`UpdateProject` 无 `redirect_allowlist`、`VerifyToken` `token` 必填等）与“每个源必填字段必有目标承接或显式拍板豁免”断言。

### B-11 §7 实施批次时间线倒挂且跨独立 module 编译断裂；阶段门禁全是静态文本断言，主干合入即“假死”

- **证据级别**：【源码实证 + 依赖关系推演】
- **独立命中**：R5（BL-05、H-14、L-03）、R4（§3.6）。
- **反证**：
  1. **阶段 3 切 `InvokeJSON` 包前缀早于阶段 4 handler 上线**：§7 阶段 3（`:1221`）就把 `InvokeJSON` 默认包前缀切到 `torchwood.api.v1`，但新包 handler 与 gRPC 注册在阶段 4（`:1222`）才上线。`InvokeJSON` 走 9060 gRPC `conn.Invoke`，切完后 CLI 普通命令（133 处调用）与 Runbook 立刻去调 `/torchwood.api.v1.*`——服务端还没注册这些 service，全部返回 `codes.Unimplemented`。阶段 3 的门禁只有 `buf lint/build`、`prototext` 等价、`Pattern.Match` 和 OpenAPI 断言，**不测真实 server 启动后 RPC 可调用**。
  2. **阶段 3 原地改 `shared.v1.Filter` 炸跨批旧代码**：阶段 3 把 `shared.v1.Filter` 从 23 臂 oneof 原地改成 `FilterOp` 结构，但引用它的旧 `client/server` proto、`servergrpc` 适配层要到阶段 5 才删；`sdk/go` 是**独立 Go module**（`sdk/go/go.mod` 独立声明），根目录 `go build ./...` 和 `go test ./...` **根本不会进入 `sdk/go` 或 `genproto` 子 module**，而阶段 3 门禁既没有根 `go build ./...`，也没有 `mise run test:sdk-go`——极容易编译已断而门禁全绿。
  3. **阶段 2 上 PG `FanoutService` 依赖 `--role=worker`，但删 `cmd/worker`、compose 切 `server --role` 排在阶段 5**：阶段 2~4 期间 compose/Dockerfile 仍跑 `/usr/local/bin/worker`（`Dockerfile:38-46`、`docker/dokploy/docker-compose.yml:247-264`）。若 Fanout 只在 `--role=worker` 启动而 compose 不切，新事件物化根本不跑；若旧 `cmd/worker` 也跑 Fanout 同时旧 Redis Stream 消费未停，则新旧两条消费链**双跑**。切换顺序与旧 Stream 停消费时机未定义。
  4. **阶段 5 删 `cmd/worker` 必炸 `mise` 与 dev compose 且门禁抓不到**（主代理 Grep 核实 `mise.toml`）：`mise.toml:155` `build` 任务显式执行 `go build ... ./cmd/worker`，`:65-67` `wire:worker`（`dir = "cmd/worker"`，被 `:74` `wire:all` 依赖）、`:140-142` `dev:worker`（`go run ./cmd/worker`）；`docker/dev/docker-compose.yml` 还有 profile 为 `worker` 的服务 `entrypoint: ["/usr/local/bin/worker"]`。阶段 5 门禁只跑 `mise run test`（不跑 `mise run build`）+ 默认 `docker compose up`（不拉起 `worker` profile）+ grep proto 包名——**三项全绿但日常 `mise run build` 与 `wire:all` 直接失败**。
  5. **同一批内 Wire/Console/SDK 原子性**：`genproto` 是嵌套 module（`genproto/go.mod`），`sdk/go` 又依赖它并 committed 了 `replace => ../../genproto`（见 H-19），跨批改 proto 而不同时构建子 module 会让破坏延迟到 CI/发版才爆。
- **最小修复**：
  - **`InvokeJSON` 默认包前缀切换与新 handler 上线必须在同一原子提交/同一阶段内完成**（切换前先保证新 service 已注册可调用）。过渡期若需灰度，`InvokeJSON` 可按目标方法在 registry 中实际存在的描述符解析，不硬编码单一前缀。
  - **不原地改 `shared.v1.Filter`**：新 `Filter` 模型放到新包新消息（如 `api.v1.FilterExpr`）或把旧适配层、`sdk/go` 的适配同步提前到同一批。删除旧 proto 之前，每批门禁必须包含：根 `go build ./...` + `cd genproto && GOWORK=off go test ./...` + `mise run test:sdk-go` + `mise run build`。
  - **事件链切换与进程角色切换对齐**：明确“先部署支持 `--role` 的统一二进制但保留旧消费 → 停旧 Redis Stream consumer → 启动 PG Fanout（幂等键 `event_id` 兜底）→ 确认无积压与重复后删 `cmd/worker`”的具体步骤；把 `cmd/worker` 中 `provides.go` 的后台 Unit/任务装配先迁入可复用的 `workerapp` 包，同批清理 `mise.toml`（`build`/`wire:worker`/`dev:worker`/`wire:all`）、`Dockerfile`、`docker/dev/docker-compose.yml`、`docker/dokploy/docker-compose.yml` 与 Helm。阶段 5 门禁补 `mise run build` 和 `docker compose --profile worker config`（及启动 smoke）。

---

## 3. 高危问题归并清单（High，20 项）

> 以下 20 项由五份报告中的 High/Medium 交叉去重合并而成；标注【主代核实】的条目由我本人直接 Read/Grep/重跑确认了关键证据，其余引用子代理已给出的实测日志与精确 `file:line`。

### H-01 `roles_sig` 密钥轮换与撤销的四重缺陷：previous 永不过期且 `exp` 无上限（实测自签 1 年签名绕过 RLS 改 ACL）；Helm `--wait` 下 `post-upgrade` 死锁；三次换钥踢掉旧 Pod；`now()` 非墙钟

- **证据级别**：【隔离 PG 16 实测复现 + Helm 官方源码核验 + 主代理复核 SQL】
- **来源**：R1 H-01、M-09；R3 H-01、M-01、M-06。
- **细节与后果**：
  1. **previous 槽无时间失效 + `exp` 无上界（安全撤销失效）**：主代理 Read `db/migrations/000004_rbac_rls_roles_sig.up.sql:96-106` 确认：`tw_sig_match` 只判 `(sig.exp)::bigint >= extract(epoch from now())` 且 HMAC 命中 `current` **或** `previous` 任意行（`WHERE` 里**没有 `is_current` 过滤**，也没有 `not_after` 列），且**不检查 `exp` 上限**（`exp` 由签名者自己写）。R1 在 PG 实测：用 `previous` 旧钥签 `exp = now + 1年` 的 `roles_sig`，`tw_roles()`/`tw_tenant()` 成功返回伪造值，**绕过 RLS 读到受害者行并用 `tw_set_document_acl` 跨租户改写 ACL 成功**。这意味着安全团队轮换 `jwt.secret` 跑一次 Job 后，以为旧签名钥已失效，实际上**旧钥会永久留在 `previous` 位有效，直到第 3 次换钥才被淘汰**。
  2. **`now()` 是事务时间戳不是墙钟**：`tw_sig_match` 用 `now()` 比较 `exp`，PG 中 `now() == transaction_timestamp()` 在同事务内恒定。R3 实测注入 `exp = clock_timestamp()+2s` 后 `pg_sleep(4)` 再查，`tw_roles()` **仍返回角色**（而不是注释 `tx.go:166-172` 和终稿 §5.2 声称的“事务跑到 180s 后语句陆续 fail-closed”）。方向相反的误导同样危险：既高估了 TTL 自动踢断长事务的效果，也在撤销预期上误导运维。
  3. **Helm `--wait` + `post-upgrade` 循环死锁**（R3 核对 Helm v3.16 `pkg/action/upgrade.go` 源码顺序）：`--wait` 时 Helm 先 `KubeClient.Wait` 等 Deployment Ready，**然后**才跑 `post-upgrade` hook；而新 Deployment 已带新 `jwt.secret`，其 Pod 在 PreStart 跑 `tw_sig_match` 自检因新钥尚未落 `tw_secrets` 必返回 false → Pod 退出/不就绪 → Deployment 永不 Ready → Helm 超时提前 return，**永远不执行写新钥的 `post-upgrade` hook**。终稿 §5.2（`:807`）把 `post-install,post-upgrade` 并列允许，且未挂 `pre-rollback`/`post-rollback`。
  4. **双槽在 A→B→C 连续换钥踢掉旧 Pod**：实测严格按 `SyncRolesSigKey`（`internal/infra/clients/tx.go:245-258`）跑 A→B→C 后 `key0` 掉出双槽，`tw_sig_match=false`；仍在运行的 A 版本旧 Pod **不会重跑 PreStart**，而是持续接流量并对 RLS 请求 fail-closed 返回空结果。另外 Q-25 选 A 把 `roles_sig` 派生主密钥绑死在 `jwt.secret` 上——**每次普通 JWT 换钥都要动 RLS 信任根**。
  5. **关于 Q-25 的公正校准**：主代理核对 `:1264` 原文，Q-25 **已明写**“滚动期新旧 Pod 签发的 JWT 互拒”（并非 R1 M-09 所说的“漏写”）。但 Q-25 未展开互拒叠加的运维放大效应：round-robin LB 下用户重新登录拿到新 Pod 签发的 JWT，下一请求打到旧 Pod 仍 401；refresh token 也派生自 `jwt.secret`，跨新旧 Pod 刷新会反复轮换/401，可能触发前端 refresh 死循环或 refresh rotation 重放检测误杀会话。`roles_sig` 双槽救不了用户 JWT。
  6. **运维断言过弱与 Job 并发**：`:801-802` 用字符串不等判断 `MIGRATE_DSN != data.database.source`——同一 authenticator DSN 仅差 `?sslmode=disable` 或主机别名就会绕过检查；并发执行两个同步 Job 没有 `pg_advisory_xact_lock`，可能撞 `23505` 或后提交覆盖先提交。
- **最小修复**：
  - `roles_sig` 主密钥与 `jwt.secret` **解耦**（独立配置 `security.roles_sig.secret` / K8s Secret 引用，签名载荷或密钥槽位带显式 `kid`）。
  - `tw_secrets` 增加 `not_after TIMESTAMPTZ`：写入 `current` 时 `not_after = now() + 滚动窗口预算`（如 24h），替换为 `previous` 时设 `not_after = now() + max(15m, 滚动预算)`；`tw_sig_match` 匹配某行时要求 `now() < k.not_after` 且 `sig.exp` 落在 `[now - 60, now + 300]` 窗口内（防自签 1 年签名）。提供显式应急撤销入口（`server roles-sig-sync --revoke-previous` 或跑两次轮换写入运维手册）。
  - 明确 TTL 语义二选一：若只要“进入事务时准入”，保留 `now()` 并删掉所有“长事务中途到期自动失效”的错误注释；若要墙钟强制断权，改 `clock_timestamp()` 并配套事务最大时长与过期错误码设计。
  - Helm/K8s 密钥同步**只允许 `pre-install, pre-upgrade` hook（或外部 CI 在 `helm upgrade` 之前显式同步执行 Job 并 `kubectl wait --for=condition=complete`）**，并补 `pre-rollback` hook 与 `before-hook-creation`；与 Deployment 引用同一不可变 Secret 版本（`checksum` annotation）；删除 `post-upgrade` 可选路径。
  - Job 启动校验连接后的 `current_user`/`rolsuper` 而非字符串比较；`SyncRolesSigKey` 事务首句加固定 key 的 `pg_advisory_xact_lock` 串行化。

### H-02 `ProjectIDAllowlist` 替代方案在运行时 0 落地：`project` kind 在 183 条 policy 中出现 0 次，把构建期 `Rules` 当运行期断言；`TenantContext` 未禁非 admin 的 `X-Torchwood-Project` 覆盖

- **证据级别**：【源码实证，主代理核对】+【机器计数实测】
- **来源**：R1（H-03）、R2（M-02）。
- **反证**：
  - 契约 JSON 183 条 policy 的 `kind` 只有 5 种内置类型（`principal_kind`/`scope`/`admin_role`/`permission`/`resource`），**`kind:"project"` 为 0 条**，`PolicyRegistry()`（`internal/domain/auth/registry.go:42-55`）当前也未注册 `project` kind。`RequirementDecider`（`authz/decider.go:110-138`）只遍历 policy 树里的条件——**policy 里没写 `project`，注册了也不会被调用**。
  - `policy.Options.Rules`（`grpcapi/policy/build.go:209-220`）在 `policy.Build` 内对静态 `op` 做 `CheckOperation`/`CheckSet`，**拿不到运行期请求体和 Principal**。终稿 §4.3.1“写进通用 `Rules` 对每个方法断言请求 `project_id` 与 Principal 一致”在机制上做不到。
  - `ProjectIDAllowlist` 真身（`internal/domain/auth/policy.go:301-305`）其实是 `AssertPolicy` 启动期“server 面请求体不得带 `project_id`”白名单（`isServerFace` 硬编码 `/torchwood.server.v1.`，`:455`），不是运行期拦截器——终稿把它的病因描述错了，但“改包名后旧断言失效”的担忧成立。
  - 现有 `X-Torchwood-Project` 覆盖（`internal/api/interceptor/jwt.go:285-299`）只对 `ActorKindAdmin` 生效；§4.3.2（`:655`）把 `TenantContext` 的 `X-Torchwood-Project` 覆盖写成了“携带有效凭证请求”的通用收尾，未限定非 admin 禁止覆盖。若统一 handler 改从 `TenantContext.ProjectID` 取项目，攻击者持项目 A 凭证带头 `X-Torchwood-Project: <B>` 时，后端 `execIdentity`（`postgres_exec.go:37-45`）会**用服务端自家密钥给项目 B 签出合法的 `app.tenant` 和 `roles_sig`**——`roles_sig` 防得了外部伪造 GUC，防不了应用层自己拿真密钥给错误项目签名！默认集合权限含 `users`/`keys` 的行即可跨项目读写；不走 RLS 的静态表 repo 直接跨项目读。
  - 参数名陷阱：§4.3.1 规则写检查 `project_id` 路径参数，但 `GetProject`/`UpdateProject`/`DeleteProject` 路径是 `/v1/projects/{id}`（参数名 **`id`**，其中 `id` 才是项目 ID；而在 `GetUser` 里 `{id}` 又是用户 ID）——按参数名 `project_id` 字面匹配会漏掉项目 CRUD。
- **最小修复**：删去“写进通用 `Rules` 做运行期归属断言”的说法（`Rules` 只用于构建期强制检查非匿名方法是否声明了所需 kind/规则形状）；把 `TenantContext` 构造写成不可绕过的中间件硬规则：API Key/Execution → 恒等于凭证 `ProjectID`；EndUser → 恒等于凭证 `ProjectID`（显式 `X-Torchwood-Project` 不等于凭证项目直接 403，多值 header 对所有主体 400）；仅 `ActorKindAdmin` 允许覆盖且覆盖后必须过 `ValidateAdminProjectAccess`；每个 RPC 的项目字段路径用显式映射表声明（不靠字段名猜测），并为每条路径加跨项目 403 测试。

### H-03 去 `catalog_collections.physical_name` 列漏改 SQL 函数体与多处 SQL/model——实测 `tw_set_document_acl` 运行期报 `42703`；ACL 函数权限谓词与 RLS 不等价及防枚举细节

- **证据级别**：【隔离 PG 实测 `42703` + 源码实证】
- **来源**：R3（H-04）、R1（M-07）。
- **反证**：
  - `db/migrations/000004_rbac_rls_roles_sig.up.sql:263` 的 `tw_set_document_acl` PL/pgSQL 函数体内硬编码 `AND cc.physical_name = p_table`（主代理 Grep 核实），终稿 §5.1（`:793`）只点名改 Go 的 `rls_policy.go`。实测 DROP 该列后调用函数直接报 `column cc.physical_name does not exist`（`CREATE FUNCTION` 时不校验列存在，上线第一次改权限才炸，并使整个事务进入 `25P02` aborted 状态）。
  - 其他未点名引用（主代理 Grep 核实前 4 处，另含 `grants_reconcile.go:80-81`、`postgres_catalog.go:173`、`import.go:236`、`export.go:66`）：`internal/infra/documentdb/schema_reconcile.go:132-134`（§5.4.1 明确保留的恢复扫描！）、`internal/infra/bun/model/document.go:32`（`bun:"physical_name,notnull"`——bun 不带列白名单的 `NewSelect/NewInsert` 都会带上该列）。
  - 函数权限谓词必须精确复刻 RLS `tw_update`：RLS UPDATE USING 是 `CASE WHEN docsec THEN tw_can(_acl, roles, 'update', coll_update) ELSE coll_update END`（`rls_policy.go:69-72`）。若简化成裸 `tw_can(v_acl, ...)`，`document_security=false` 的集合里凡 `_acl` 非空的行，主 UPDATE 已成功但 ACL 替换步会因 `tw_can` 仅在 `cardinality(acl)=0` 回退而返回 `n=0`（实测验证），导致合法更新回滚报错。
  - 错误码口径：函数内对“行不存在/跨租户/不可读/无 update 权”统一返回 `0` 是原有的防枚举设计；Go 侧若把 `n==0` 映射为 `PermissionDenied` 是可以的，但必须**统一为同一个错误码**（不能混用 404/403 暴露行存在性），并去掉 `postgres_exec.go:77-86` 与 `postgres_document_crud.go:358-361` 之间的裸 `fmt.Errorf` 包装（改用 `status.Error` 或 `mapError` 透传 `GRPCStatus`）。
- **最小修复**：把上述全部 SQL/PL/pgSQL/bun model/manifest 引用一次性列入删列清单（函数内改按 `project_id, database_id, collection_id` 或 `collection_id = p_table` 定位 catalog 行）；`tw_set_document_acl` 权限表达式写死与 RLS `tw_update` 相同的 `CASE WHEN docsec`；统一 `status.Error(codes.PermissionDenied, ...)` 并加“只读用户直调函数返回 0 且 `_acl` 不变”的 SQL 测试。

### H-04 事件物化辅助链三处断环：`event_fanout_cursors` 无 `GRANT`（实测三角色全 `42501`）；Outbox 清理职责随 `OutboxWorker` 消失或按时间越界删未读行；`RESUME_EXPIRED` 漏判清空/内部空洞

- **证据级别**：【隔离 PG 实测 + 源码实证】
- **来源**：R3（H-05、H-07）。
- **反证**：
  - §5.5.2（`:902-911`）给出的 `event_fanout_cursors` DDL 只有 `CREATE TABLE` + `INSERT`，**没有任何 `GRANT`**。在跑过真实 `000004` 的库中实测 `SET ROLE tw_owner` / `tw_system` / `tw_authenticator` 查询均报 `42501 permission denied for table event_fanout_cursors`。Dokploy 的 `bootstrap-roles.sql` 有一段对 public 全表扫的兜底 `GRANT` 可能“碰巧”授给 `tw_authenticator`（既依赖执行顺序，又让运行登录角色直接拿到改游标的 DML 权限），而本地 `mise db:migrate` 不跑该脚本 → Fanout 每轮 500ms 报 `42501` 永久卡死。若 Fanout 切 `tw_system` 跑，跨项目写 `webhook_deliveries`/`function_invocations` 时项目静态表同样未给 `tw_system` 表级 GRANT。
  - 现有 24h outbox 清理挂在 `OutboxWorker.cleanupOnce`（`internal/infra/events/outbox_worker.go:228-269`）的 ticker 里；退役 `OutboxWorker` 后 §5.5.2 的 `FanoutService` 只有 2 个 fanout goroutine，**没有指定谁清理 outbox**。若不清理表无限增长；若直接沿用删 `published_at` 后的旧 SQL 会每轮 `42703` 静默只打日志。
  - 改按 `ingested_at < now() - interval '24h'` 清理也危险：① `ingested_at DEFAULT clock_timestamp()` 是 **INSERT 时刻**不是 COMMIT 时刻——长事务 T0 插入、23.5h 后才 COMMIT 的行，可见后仅 30 分钟就被清理，远短于承诺的 1h 重放窗；② 时间窗清理**不看消费游标底线**（实测游标卡在 `c=5` 时删掉 `seq=6..15`，fanout 恢复后直接跨洞推进，10 行物化数为 0 且无死信无报错）；③ 清理落后积压后 `outboxPending` 只看 `webhooks` 游标且因删除归零，监控直接掩盖事故。
  - `checkChangesCursor`（`postgres_changes.go:136-153`）只看当前表该 topic 的 `MIN(seq)`：若某 topic 旧行被删光（`oldest IS NULL`）直接返回 nil 不报错——客户端携带早已过期 `since_seq` 重连收到**空集成功响应**而非 `EVENTS.RESUME_EXPIRED`；中间删洞（`since_seq >= MIN(seq)` 但中间段已被删）同样漏报。
- **最小修复**：明确 Fanout 唯一 DB 执行身份（专用 `NOLOGIN` 角色如 `tw_fanout` 或显式授权角色）并在基线迁移内写死 `event_fanout_cursors` 与目标投递/调用表的 GRANT；新建独立 `OutboxJanitor` Unit（worker 角色、`pglock` 单实例）；清理条件必须同时满足 `ingested_at < cutoff` **且** `seq <= min(所有 event_fanout_cursors.last_seq) - 安全余量`（游标严重落后时停止清理并 P0 告警）；为每个 `(project_id, topic)` 持久化 **`last_pruned_seq`**（清理同事务推进），`RESUME_EXPIRED` 判定改为 `since_seq < last_pruned_seq`；`outboxPending` 改为各组 lag 分别上报取最大值；`ingested_at` 语义明确或改可见时间近似处理并加安全余量。

### H-05 函数物化把“单个函数被禁用/无 TargetURL”的业务校验错误升级为整批事务回滚——一个禁用函数永久卡死 `functions-triggers` 全组且被回扫反复重放

- **证据级别**：【源码实证 + 逻辑推演（代码路径明确无歧义）】
- **来源**：R3（H-06）。
- **反证**：
  - §5.5.2（`:915,921`）规定物化失败整事务回滚、游标不动，只有 `UnmarshalEnvelope` 失败才算毒消息写死信跳过；§5.5.4 的 `MaterializeEventInvocations(ctx, items) (enqueued [][]byte, err error)` 共用 `validateAsyncInvocation`。
  - 现有 `invokeInternal`（`internal/app/functions/invocations.go:138-171`）对函数已删除、`!fn.Enabled`（`:145-147`）、`TargetURL == ""` 都**返回非 nil error**；而现有 Redis Stream 消费（`worker/event_triggers.go:401-423`）是**逐订阅调用、单个失败 continue 下一个**。
  - `EventTriggerIndex`（`internal/domain/functions/eventmatch.go:169-178`）构建快照只看触发器自身的 `t.Enabled`，**不看目标函数 `Function.Enabled`/`TargetURL`**——所以“禁用函数 F 但保留启用的事件触发器 T”这一常见配置在 15s 快照刷新后**依然命中**。
  - 于是命中该函数的事件在 fanout 事务里让 `validateAsyncInvocation` 返回错误 → **整组事务回滚、游标不动** → 同批其他健康函数事件全部回滚不物化 → 下一轮（以及 `W=2000` 回扫窗口内每一轮）继续命中同一毒事件再次回滚，形成**永久重试风暴 + 全组函数触发停摆**。另外 `ON CONFLICT` 若不带与部分唯一索引完全匹配的谓词 `WHERE client_idempotency_key <> ''`（`000016:29-31`）会报 `42P10` 同样卡死全组。
- **最小修复**：`MaterializeEventInvocations` 改为**逐项返回处理结果**（已插入 / 幂等冲突跳过 / 确定性拒绝），单个 item 的 `fn==nil`/禁用/无 target 在物化时写一条固定原因、`status='failed'`、固定幂等键的审计行（或 `event_fanout_skips` 表）后视为该项已消费，随游标一起提交前进；**只有基础设施错误/死锁/连接错误/未分类 SQL 错误才回滚整批**；写死 `ON CONFLICT ... WHERE client_idempotency_key <> ''` 谓词并加“禁用函数 + 健康函数混合批次不卡游标”测试。

### H-06 终稿给 BUG-10 推荐的两个修法（`SET LOCAL` / `RESET ALL`）经实测双双错误：清不掉 `SET ROLE`、事务外 `SET LOCAL` 立即失效

- **证据级别**：【真实 bun `pgdriver` + `database/sql` 连接池实测】
- **来源**：R3（H-03、M-05 BUG-10 复核）；主代理已核对 `postgres_online_ddl.go:200-211` 原代码。
- **实测结果**：
  - BUG-10 本身属实：CIC 会话 `SET ROLE tw_owner; SET lock_timeout='2s'` 后 defer 只跑 `RESET ROLE`（`:208`），归还连接池再借出，`role` 复位了但 **`lock_timeout` 仍是 `2s`**（`SET ROLE` 与 GUC 是两套状态）。
  - 终稿 §2 BUG-10 修复栏推荐“一律用事务内 `SET LOCAL` 或显式 `RESET ALL`”：**实测事务外执行 `SET LOCAL ROLE tw_app` 后 `role` 立即无效**（PG `SET LOCAL` 只活到当前事务结束）——CIC 必须在事务外执行，若用 `SET LOCAL` 包 `lock_timeout` 再单独发 `CREATE INDEX CONCURRENTLY`，超时保护完全失效（等于 `lock_timeout=0` 无限等锁）。
  - **实测 `SET ROLE tw_app; RESET ALL;` 后 `current_setting('role')` 仍是 `tw_app`**——`RESET ALL` **不清除 `SET ROLE`**！若 CIC 连接靠 `RESET ALL` 兜底归还池，下一个普通业务请求借到这条连接时**自带 `tw_owner` 角色**（绕开 `FORCE RLS` 表上的非 owner 判定）。
- **最小修复**：CIC 只用钉住的 `*sql.Conn`，严格按独立往返执行：① `SET ROLE tw_owner; SET lock_timeout = '2s'; SET statement_timeout = '...'` → ② CIC 单语句 → ③（用 `WithoutCancel` 短 ctx）**`RESET ROLE; RESET lock_timeout; RESET statement_timeout;`**（显式逐参数 RESET，`RESET ROLE` 必须单独有）；任一步失败或 `ctx` 异常时用 `conn.Raw(func(any) error { return driver.ErrBadConn })` **强制销毁物理连接**（同时忽略随后的 `sql.ErrConnDone`）。最稳妥方案是给 DDL/CIC 建一个专用的 `tw_owner` 登录小池（不经运行 `tw_authenticator` 变色龙切角色），用完归还前强制 discard。同时更正 §5.3.1（`:827`）“可用 `RESET ALL` 兜底”的说法。

### H-07 `grpcapi/openapi.Build` 实测产出 15 个缺必填路径参数的非法 OAS 3.0.3 operation；`Schema` 无 `Required`；query 文档与真实网关解析脱节；F-10 规格/预算未覆盖

- **证据级别**：【实测复现：对 183 RPC 草稿跑真实 `surface.Build` + `openapi.Build` 与 `.pb.gw.go` `httptest`】
- **来源**：R2（H-02）、R4（F-10）。
- **反证**（主代理已核对 `openapicheck.log` 完整输出）：
  - `grpcapi/openapi` 包确实存在且 `Build` 输出 `OpenAPI: 3.0.3`、`operations=183`，但 **`pathVars`（`openapi.go:453-461`）只认整段 `{x}`**，对 `{period}:void`、`{webhook_id}:rotate-secret` 这类“参数+verb 同段”的路径段完全漏识别 → **15 个 POST 自定义动词 operation 缺少必填的 path parameter 定义**（违反 OAS 3.0.3 Path Templating 强制规则，`logs/openapicheck.log` 列出全部 15 条，如 `{function_id}:execute`、`{order_id}:refund`、`{period}:rerun` 等）。
  - `openapi.Schema` struct（`openapi.go:113-124`）**连 `Required []string` 字段都没有**，F-10 规格与预算也未列它。
  - **`queryParams` 文档误导实测**（`openapi.go:508-518` 对 message/map 写 `type:"string"` 且描述“点分隔”）：对真实生成 handler 发 `httptest`：
    - `?prefs.foo=bar`（`Struct`）→ HTTP 200 但 **`prefs` 解析为 `{}`**（静默丢光过滤条件！）；
    - `?labels.admin=true`（map）→ **HTTP 400** `is not a message`；map 唯一成功格式是重复参数 `?labels=k&labels=v`（`query.go:186-201` 强制 `len(values)==2`）；
    - `?filter={"attribute":"email"}`（JSON 字符串）→ **HTTP 400** `unsupported message type`；递归 `filter.children.attribute=x` → **HTTP 400**（见 H-09）。
  - `body` 规则在 JSON 缺失：`openapi.go:231-246` 对非 GET/DELETE 且 `body==""` 既不生成 `requestBody` 也不生成 query 参数（若实施者漏写 POST `body` 就会产出无入参 operation）；`body:"*"` 的 schema 未剔除 path 字段；`Int64AsString` 还需同时覆盖 `uint64`（`uint64` 同样超 JS 53 位精度）。
  - protojson `oneof` 线格式是 `{"password": {...}}`（靠**键名存在**判别，对象里**没有**值为分支名的字符串字段）——OAS 3.0 `Discriminator.propertyName` 不适用于它；硬加 `Discriminator` 会让代码生成器写出按字符串字段 switch 的错误反序列化。正确做法是 `oneOf` 各分支 `required: [<branch_key>]`（不加伪 `discriminator`），并用 `IsSynthetic()` 排除 proto3 `optional` 合成 oneof。
  - `SecurityMapper` 签名若收 `openapi.Operation`（只有拍平后的 `XRequirements`）拿不到原始 `policy.Policy` 的 `Forbid`/`Anonymous`/完整 DNF；应改为收 `surface.Operation` 或显式携带 `policy.Policy` 的结构并支持返回 `error`。15 条 `HandlePath` 裸路由不在 `google.api.http` descriptor 里，需由 Torchwood 显式构造 `Source:"extra"` 的 `RouteInfo` 传入 `Build` 的 `routes` 参数，否则“唯一权威 openapi.json”漏掉文件上下传/OAuth/支付/webhook 端点。
  - `Security` 实测现状：`anonymous=16 bearerAuth-only=167`（`openapicheck.log`）——未传 `SecurityMapper` 前生成的 `security` 根本没有 API Key header scheme 变体。
- **最小修复**：把 `pathVars` 改 `regexp.MustCompile(\{([^}]+)\})` 全文扫描（去 `:verb` 后取参数名并处理路径模板占位）、`Schema` 增 `Required []string`、按网关 `PopulateQueryParameters` **实测真实行为**生成 query schema（或直接声明复杂查询必须走 POST body，GET 仅开放标量/repeated 标量 query）；protojson oneof 用 `oneOf + required` 不用 `Discriminator`；`SecurityMapper` 改收含完整 `policy.Policy` 的上下文；`UseProtoNames:true` 时 path/query/body 属性名统一 `fd.Name()`，`Int64AsString` 覆盖 `uint64`；CI 增加**严格 OAS 3.0.3 validator（如 kin-openapi / Redocly）+ 黄金 HTTP 请求对拍测试**（不能只看“有 `oneOf`”）；F-10 行数预算上调。

### H-08 复杂查询与带过滤 count 的 HTTP 入口断裂：`additional_bindings` 在 JSON 模型中不存在，`ListDocuments` 丢掉 POST `:list body:"query"`，递归 `Filter` 在 GET query 实测 400，F-13 护栏又拒绝非 `body:"*"` 映射

- **证据级别**：【源码实证 + 真实网关 `PopulateQueryParameters` 实测】
- **来源**：R2（H-03）、R5（H-02）。
- **反证**：
  - 源 proto 共 **5 个** `additional_bindings`：client/server `ListDocuments` 的主 `GET` + **`POST .../documents:list` `body:"query"`**；client/server `CountDocuments` 的主 `GET :count` + **`POST .../documents:count` `body:"*"`**；server `HealthService.Check` 额外 `GET /v1/server/health`。
  - `ListDocuments` 在契约中 4 合 1（client/server List + Count）后只剩 `GET .../documents` + `count_only=true`（JSON 无 `body`/`additional_bindings` 字段无法表达这些绑定）。源 `CountDocuments` 注释明确写了“GET 面仅支持无过滤计数”——即**带过滤的 count 本来就依赖 POST body 通道**。
  - §6.2.3 新 `Filter` 含递归 `repeated Filter children`。实测网关 query 解析（`grpcapi`/gateway `query.go:144` 禁止跨 repeated 字段下钻）：
    - 单层叶子 `filter.attribute=x&filter.op=FILTER_OP_EQUAL` 能解析；
    - **一旦用到 `children`（AND/OR/NOT 逻辑组合）发 `?filter.children...` 直接 HTTP 400 `invalid path: "children" is not a message`**；把整个 `filter` 作为 JSON 字符串塞 query 值也报 400 `unsupported message type`。
  - 而 F-13（`:206`）护栏规定“遇到 `body:"*"` 之外的复杂映射**显式报错拒绝生成**”——若给 `ListDocuments` 配 `POST .../documents:search` 加 `body:"query"` 或非 `*` body，F-13 直接拒绝生成 TS 代码；若统一改成 `POST body:"*"` 又会触发 F-13 的另一套限制争议（R4 指出大量 `body:""` 的 POST 也会误伤）。三条规则互相卡死，导致**组合条件查询（如 `(status='paid' AND amount>100) OR priority='urgent'`）与带过滤计数在 REST/OpenAPI/生成 TS 客户端上无法实现**——直接违反“业务范围 100% 保留”。
- **最小修复**：契约 JSON 支持 `body` 与 `additional_bindings`；`ListDocuments` 显式保留（或新增）一条带 body 的 POST 查询绑定（如 `POST .../documents:search` `body:"*"`，或主 POST + GET 简单分页 `additional_bindings`）与带过滤 count 的 POST body 通道（`POST .../documents:count` 或同一 RPC 的 body 分支）；F-13 护栏细化为白名单：`body:"*"`、`body:""`（顶层标量/repeated 标量/enum 走对齐网关的 `encodeQuery`）支持生成，仅对复杂嵌套子消息 `body` 报错并输出跳过清单；文档查询与 `count` 响应字段名（源 `CountDocumentsResponse` 字段名核对）给明确 codemod。

### H-09 多源合并丢失源关键查询参数/语义或字段名写错（用户会在换设备查不到订阅、改配置清空描述、刷分丢幂等键）

- **证据级别**：【源码实证：源 proto 反射字段与 app 用例核对】
- **来源**：R2（H-04）、R5（H-09、H-10、H-16、M-02、M-03、M-01），并整合 51 组疑点表中的高风险项。
- **逐项清单（均为已核对的源 vs 目标差异；须通过 B-10 的 `source_field_map` 一次性根治）**：

  | 目标 RPC | 丢失/错位/冲突点 | 证据与后果 |
  |---|---|---|
  | `Subscriptions.GetSubscription` | 源 `GetMySubscription` 入参只有 `plan_code`（无 `subscription_id`），返回订阅 + `Plan`（`lifecycle.go:13`）；目标只收路径 `{subscription_id}`，`plan_code` 消失；而 `ListSubscriptions` policy 实测为 `principal_kind(admin) OR scope(subscriptions:read)`（**不含 user**） | **普通用户换设备/清缓存后不知道自己的 `subscription_id`，又不能 List，永远无法查询“我当前订的是哪个套餐”**（`lifecycle.go` 已核实 `GetMySubscription` 支持空 `plan_code` 查当前非终态订阅） |
  | `RuntimeVariables.GetRuntimeVariableSet` | 4 源合一丢 `key` 单变量读取（`GetRuntimeVar` 源有 `key` 字段）、丢 `page_size`/`page_token` 分页、丢历史版本审计元数据 `action`/`summary`/`actor`/`created_at`（源 `GetRuntimeVarVersionResponse.version` 含这些字段） | 读单个配置键要拉全量快照；版本历史审计页丢操作人与变更说明 |
  | `RuntimeVariables.UpsertRuntimeVariableSet` | 源 `UpdateVarSet` 的 `visibility`/`description` 是 `optional` 靠 presence 区分不改/清空；目标 notes 写成非 `optional` | PUT 只改 `visibility` 会把已有 `description` 用零值 `""` 覆盖 |
  | `Functions.UpdateFunction` | 源 `SetFunctionScopes` 字段名是 **`declared_scopes`**（PUT 全量替换，注释为函数运行身份权限），目标写成 `optional scopes` 混入 PATCH | 字段名错；PATCH 中 slice 判空/presence 不清会把函数执行权限 `declared_scopes` 误清空；另 `RotateFunctionToken` 合并 `RotateFunctionSecret` 与 `RotateFunctionTriggerToken` 两种不同凭证，响应与分支参数未明确区分 |
  | `Leaderboards.SubmitScore` | 源字段为 `value`、`tiebreak_value`、`period`、`request_id`（无 `score`），目标写 `score` 且漏 `period`/`tiebreak_value`/`request_id`；§6.1.3 codemod 也没列 `value→score` | 幂等防重键 `request_id` 丢失会导致重复提交/重试刷分；`period` 丢失无法指定周期 |
  | `Leaderboards.VoidSettlement`/`RerunSettlement` | notes 写 `→ Settlement`，源返回空消息 `LeaderboardSettlementAck {}` | 响应类型失实 |
  | `Assets.ListAssets` / `ListAssetLedger` | `ListDefAssets` 的 `def_id` 被改成 `def_code` 且无映射；漏 `sort_order` 与 `ListUserLedger` 的 `ascending`（影响 keyset 分页 token 方向绑定） | 只持 `def_id` 的调用方无法查询；排序方向丢失/游标错序 |
  | `Assets.UpdateHolding` / `AdjustAsset` | `UpdateHolding` 把源关键 `idempotency_key` 标成可选，`expire=true` 与改 level/metadata 组合互斥未定义；`AdjustAsset` 需显式 `direction`（CREDIT/DEBIT）但未进结构化请求契约 | 重试重复变更持仓；CLI/工具调 `AdjustAsset` 不传 `direction` 无法区分发放/扣减 |
  | `Documents.BulkWriteDocuments` | notes 臆造源没有的 **`filter` 批量条件**、`array_updates` 和“失败明细”（源 `BulkUpdate`/`BulkDelete` 只按 `document_ids`，返回仅 `affected`，无失败明细），反漏源真实 `permissions` 与 `request_id` 幂等键 | 若按 notes 实现 `filter` 批量删改属于**扩大源权限边界**（隐式全表批量写）；漏 `request_id` 重试会重复执行 |
  | `Documents.CreateDocument` | notes 写“可选 `owner` 上下文”，codemod 示例写 `CreateDocument` 的 `id` → `document_id` | 源 `CreateDocumentRequest` 字段**本来就叫 `document_id`**（codemod 示例张冠李戴会改错正确代码）；`owner` 伪造属主必须在 `laneSpec` 限定仅管理 lane 可用 |
  | `Documents.UpdateDocument` / `UpsertDocument` | OCC 字段源名 `version`（目标改 `expected_version` 未入更名表）；`UpdateDocument`/`Upsert` notes 漏写 `permissions`（ACL）字段是否存在及 Q-24 lane 规则 | 客户端改 ACL 无入口或裸透传触发越权授予 |
  | `Webhooks.CreateWebhook` | notes 写返回 `→ Webhook（含一次性 secret）`，但 `Webhook` proto 无 `secret` 字段（只有 `secret_fingerprint`），一次性明文 `secret` 在独立包装 `CreateWebhookResponse{webhook, secret}` 中 | 返回裸 `Webhook` 会**丢掉创建后只展示一次的 webhook secret**；往公共 `Webhook` 加 `secret` 又会污染 Get/List 泄露面。必须明确返回 `{webhook, secret}` 包装 |
  | `Auth.CreateSession` | 8 源压 7 命名分支：`otp` 分支对应 email OTP（`email` 字段）与 phone OTP（`phone` 字段）两种请求，notes 未定义消歧字段（`channel` 还是 `oneof target`）；`project_id`、源 `password` 分支账号标识/`url`、`oauth` token/provider 字段未列；源响应字段 `account` → 目标 `user` 未入 codemod | 分支消歧靠字段猜会导致 email/phone 登录串线或失败 |
  | `Auth.CompleteChallenge` / `RefreshToken` / `StartChallenge` | 源三个 Complete 分支 1 号字段全是 **`string project_id = 1`**；源 `RefreshTokenRequest` 也有 `project_id`（移动端无 cookie 靠 body `refresh_token` 刷新）；`StartChallenge` notes 漏 `project_id` 与 OAuth `success`/`failure` 回跳参数 | 匿名端点丢 `project_id` 且未指定 header 替代规则时后端无法定位项目 schema；OAuth 回跳白名单参数丢失 |
  | `Groups.GetGroup` / `CreateGroup` / `UpdateGroup` | notes 承诺 `Group` 含 `prefs/preferences`，但 3 个 `Group` proto 全都没有 `prefs` 字段（`GetGroupPrefs` 返回独立 `{Struct prefs}`）；`UpdateGroup` 路径 `{id}` vs 字段 `group_id`、源 `prefs` 整体覆盖改 `optional` 后 merge/replace 未定义；Q-19 A 又要求端用户剔除管理 `prefs` | 字段在 proto 不存在 → `GetGroupPrefs` 并入后读取能力丢失或与 Q-19 冲突 |
  | `Analytics.IngestEvents` / `QueryAnalytics` | `IngestEvents` 合并 client `AnalyticsEvent` 与 server `ServerAnalyticsEvent`（后者多可信代报字段 `optional user_id`）未在 `laneSpec` 隔离 `user_id`；`QueryAnalytics` 漏源 `names[]`（最多 10 指标）、`granularity`、`prop_key`、`top_n`（notes 写不存在的 `event`/`filters`），response 没给 `oneof result` 的具体分支字段名 | user lane 传 `user_id=他人` 可污染他人留存/归因指标（若不传又丢服务端代报能力）；Console 图表查询参数缺失、响应无法强类型编解码 |
  | `Leaderboards.GetEntry` / `ListOrders` | `GetEntry` 路径 `{subject_id}`，虽 Q-18 写了本人约束但未写 `"me"` 在 `{subject_id}` 的解析规则；`ListOrders` user lane 需防 query `user_id` 覆盖 | 需在 `laneSpec` 与 B-02 主体绑定规则一并写死 |

- **最小修复**：除按 B-10 建结构化字段映射外，针对上表逐项拍板修正（订阅补 `plan_code`/`GET /v1/subscriptions:current` 或给 `ListSubscriptions` 开 user 本人 lane；RV 补 `key` 与版本 `meta` 字段或拆回轻量单读；`UpdateFunction` 保留 `declared_scopes` 并定义 presence 语义；保留源字段名 `value`/`request_id`/`period`/`def_id`/`declared_scopes` 除非显式列入全局更名表；`IngestEvents` 的 `user_id` 在 `laneSpec` 强制 user lane 取本人或拒绝非本人）。

### H-10 OAuth 发起通道在 JSON `StartChallenge` 与 Q-10 裸 302 路由之间自相矛盾：跨站 fetch 种 `SameSite=Lax` nonce cookie 必被浏览器拒写，回调必失败

- **证据级别**：【源码实证 + 浏览器 Cookie SameSite 规则推演】
- **来源**：R2（H-05）。
- **反证**：
  - JSON `CreateSession.change_note` 写“OAuth 跳转发起移至 `StartChallenge`”，`StartChallenge` 有 `oauth_authorize`/`oauth_link_authorize` 分支并返回 JSON `redirect_url`；而 Q-10 推荐 A（`:1241`）又写“OAuth 授权发起重定向与回调保持专用裸 HTTP 路由（浏览器 302）”。同一流程两个发起入口，未说明谁主谁次。
  - 现有代码注释已经解释过为什么不能前端 fetch 发起（`internal/api/serverhttp/oauth_handler.go:74-80`、`:160` 注释）：发起已改为 top-level 导航裸路由 `/v1/account/oauth2/{provider}/authorize`，就是为了避开**跨站 fetch 响应无法写入 `SameSite=Lax` cookie** 的问题。nonce cookie（`setOAuth2NonceCookie` `account.go:701-714` 与 `oauth_handler.go:209-216`）明确是 `SameSite=Lax`。SPA 跨源 `fetch POST /v1/auth/challenges {oauth_authorize}` 返回的 `Set-Cookie` 带 Lax **会被浏览器拒绝存储**，随后跳转 provider 再回调 `/callback`（`oauth_handler.go:102` 强制读 nonce cookie 校验）→ cookie 不存在 → **OAuth 登录必失败**。
  - 现有裸 `authorize` handler（`oauth_handler.go:166-206`）只调 `CreateOAuth2Session`（login 流），**不支持 link 流**（`CreateOAuth2LinkSession`），而 `LinkOAuthIdentity` 的路径又是 `/v1/auth/oauth2/{provider}/link/token`。且这些裸路径挂在旧 `/v1/account/...` 前缀下，JSON 的 15 条裸路由清单又没列出具体路径与策略（见 B-03）。
- **最小修复**：以 Q-10 为准统一通道：**OAuth 发起（login 与 link 两者）与回调都走专用裸 HTTP 顶层导航 302 端点**（login 发起路径明确下来并写入 `bare_http_routes`；补齐 link 发起裸 302 端点 `GET /v1/auth/oauth2/{provider}/link/authorize` 或明确路径）；从 `StartChallenge.purpose` 中**移除** `oauth_authorize`/`oauth_link_authorize`（这样 `StartChallenge` 反而减少一个匿名分支与一个需登录分支，剩余 `branchDecider` 分支更少更清晰，注意同步更新 B-04 的 `branch_policies` 与计数说明）。SDK/文档明确浏览器 OAuth 只用顶层 `window.location.href` 跳裸 URL，禁止 XHR/fetch 发起。

### H-11 `InvokeJSON` 输出切 `UseProtoNames:true` 会静默打碎 Runbook 引擎 7 处 camelCase 键读取与分页，而现有 fake 单测硬编码 camelCase 全绿掩盖故障

- **证据级别**：【Go 实测序列化 + 源码 Grep（主代理已独立 Grep 复核全部键名）】
- **来源**：R5（H-01）。
- **反证**：
  - 当前 `sdk/go/server/invoke.go:14-65` 的 `invokeMarshaler` 未设 `UseProtoNames`（默认 false）→ `InvokeJSON` 输出 **camelCase**。终稿 §6.1.1（`:1024`）改为 `UseProtoNames:true` 输出 snake_case。
  - Runbook 生产代码全部按 **camelCase** 读响应 map（主代理 Grep 命中确认）：
    - `internal/pkg/runbook/runbook_reconcile.go`：`"documentSecurity"`、`"defaultValue"`、`"distanceMetric"`（属性默认值/安全开关/距离度量对账）；
    - `internal/pkg/runbook/runbook_reconcile_econ.go`：`"nextPageToken"`（`listAllPages` 分页游标）、`"maxQuantity"`、`"expiresIn"`、`"uniquePerOwner"`（资产定义比较）。
  - 切 snake_case 后 `runbookGotStr`/`runbookGotBool` 对不存在的键静默返回 `""`/`false`：
    - `listAllPages` 读完第 1 页（页大小常量 100）读不到 `nextPageToken` 就提前终止 → **超过 100 个 bucket / asset def 的项目**，同名冲突漏判、`delete_bucket`/`delete_asset_def` 漏删第 2 页以后的资源却**报告 Runbook 成功**；
    - `defaultValue` 等读到零值 → 配置明明一致却误报 **drift 冲突**，Runbook 卡死。
  - **测试盲区**：`pkg/runbook` 的 fake caller 在测试里硬编码返回 `"nextPageToken"` 等 camelCase map，改 `InvokeJSON` 不改 fake 时终稿阶段 4 要求的“Runbook 18 动词测试”**照样全绿**。
- **最小修复**：把 Runbook 引擎所有 `runbookGot*` 响应键一次性改为 snake_case proto 字段名（同时检查 `pkg/runbook` 内所有非 `runbookGot` 的直接 map 索引如 `meta["..."]`）；**fake caller 改为用真实 `protojson.MarshalOptions{UseProtoNames:true}` 序列化真实 proto 响应再转 map**，禁止手写响应 map；阶段 4 门禁增加“接真 `InvokeJSON` marshaler 跑 >100 条分页 bucket 的 up/down/dry-run 闭环”集成测试。

### H-12 Runbook `create_attribute` 遇 `deprecated` 改为报错，与现有 D11 自动复活语义相反——标准 `up → down → up` 闭环 100% 断裂

- **证据级别**：【源码实证】
- **来源**：R5（H-03）。
- **反证**：现有引擎 `ensureAttribute`（`internal/pkg/runbook/runbook_reconcile.go:1079,1114`）对 `case "deprecated":` 实现的是**自动复活**：配置与线上 `deprecated` 属性相等时调 `restore_attribute` 返回 `"restored"`，不等才按 drift 报错。终稿 §6.4（`:1186`）却改为“遇到 `deprecated` 报冲突错误，提示先 restore 或 retire”——但终稿 §5.4 把属性状态收敛为只有 `active`/`deprecated`（删除 `retired`），`delete_attribute` 软删后列永久残留，18 个 Runbook 动词里**又没有 `retire_attribute`**（只有平台管理员能手工物理删列）。
- **后果**：同一合法 YAML 执行 `up`（建列 A）→ `down`（软删 A 为 `deprecated`）→ 再 `up`：现状成功复活，终稿规则必报错；提示用户“先 retire”对纯 YAML Runbook 用户是无法执行的手工步骤，直接违背 §7 阶段 4“up/down/重入测试通过”门禁。
- **最小修复**：保留源引擎 D11 语义——`create_attribute` 遇同名 `deprecated` 且配置相等时自动在 `ApplySchemaChanges` 中调用 `restore_attribute` 复活（返回 `restored`），仅配置不等时报 drift 冲突；明确 Runbook 不暴露物理 `retire`。

### H-13 CLI 132 个硬编码旧 FullMethod 常量（其中 38 个目标方法改名）与请求 body 迁移未排进 §7；测试只测 builder 纯函数抓不到分发失效

- **证据级别**：【脚本统计（主代理独立复算确认数字）+ 源码实证】
- **来源**：R5（H-04、L-01、L-02、M-05）。
- **反证**：
  - 主代理用 Python 只扫描 `cli/*.go` 非测试文件，提取字面量 FullMethod 去重后恰为 **132 个**，全部硬编码 `/torchwood.server.v1.` 前缀；`call(g, env, ...)` 共 133 处经 `cli/output.go` 走 `InvokeJSON`。
  - 其中 **38 个目标 RPC 方法名本身改了**（如 `Grant`/`Consume` → `AdjustAsset`（需注入 `direction`）、`CreateAttribute`/`DeleteAttribute`/`CreateIndex`/`DeleteIndex` 等 → `ApplySchemaChanges`（需包进 `changes:[{create_attribute:...}]` oneof）、`CountDocuments` → `ListDocuments`+`count_only`、server `InvokeFunction` → **`ExecuteFunction`**（若 CLI 误映射到 `InvokeFunction` 会撞上 client user lane 被拒）、`UpdateGroupPrefs` → `UpdateGroup` 等），其余 94 个也要改包名。但 §7 阶段 4 的 CLI 工作只写了“`admin` 三流式端点 + 删 DB 代码 + `import_guard` 收紧”，**完全没排这 132 个方法的迁移**。
  - 请求 body 里不少是 camelCase map（如 `cli/helpers.go` 的 `pageSize`/`pageToken`），普通字段 protojson 能兼容 camelCase，但 **`oneof` 若多包一层字段名 key（如 `{"kind":{"string_value":"hello"}}`）会被网关 `DiscardUnknown:true` 静默吞掉整个分支**（R5 用真实含 oneof 的 `RuntimeVarValue` 实测：`err=<nil>` 而 `oneof_set=false`）。
  - `torchwood rpc <full-method> --data` 逃生舱直接透传用户输入的旧 FullMethod；CLI 帮助 hint（`cli/output.go:101`）仍写 `users.read` 点号 scope；`cli/rpc.go` 示例也是旧全名。
  - **测试只测 `buildXxxReq` 纯函数**（断言返回的 `map[string]any`），不跑 fake gRPC server 分发——后端 proto 改了而 CLI 常量漏改时 CLI 单测全绿。
  - `cli/output.go:46` 的 `invokeClient` 写死 `context.WithTimeout(context.Background(), ...)` 丢弃父 ctx——终稿 §6.3.3 承诺的“signal ctx 贯穿、Ctrl+C 取消在途请求”对 133 处普通命令不生效。
  - 退出码契约不自洽（`:1171` 承诺 4xx→2）：`cli/root.go:211-220` `RPCExitCode` 把 `cause` 交给 `sdk/go/server/errors.go` 的 `HTTPErrorClass`，后者**只看 `status.Code(err)`（gRPC status）**——若流式 HTTP helper 遇到 HTTP 400/403 只返回 `fmt.Errorf` 普通 error，`status.Code` 得 `Unknown`，退出码会变成 **3**（服务端错误，触发运维盲目重试）而非承诺的 **2**。错误体双轨（网关 `{"error":{"code","message"}}` 嵌套 vs CSRF/裸 `http.Error` 纯文本）也未统一解析，而统一 CSRF 错误体 F-09 在阶段 1 只标“按需”。
- **最小修复**：在 §7 阶段 4 显式增加工作包“CLI 132 个 FullMethod 常量与 body transform 全量迁移”——由契约 JSON `sources` 自动生成 `old FullMethod → new FullMethod + body 转换` 映射表（38 个改名 + oneof 包装注入 + `direction`/`count_only` 注入清单逐条列出），`torchwood rpc` 文档与 hint 同步更新；为 132 个命令补 **bufconn/fake gRPC server 真实 `call` 分发测试**（断言服务端收到的新方法名与反序列化强类型请求关键字段非空）；`invokeClient` 改为 `context.WithTimeout(parentCtx, ...)`；流式 HTTP helper 把 HTTP status 显式映射为标准 gRPC `codes.Code`（或让 `HTTPErrorClass` 同时识别 HTTP status），兼容解析嵌套 `{"error":...}` 与纯文本 fallback，并把 F-09（CSRF ErrorWriter 统一 JSON）从“按需”提为阶段 1 必交付。

### H-14 函数内回访平台的官方 FDK 硬编码 `/v1/server/databases/...` URL，`execution` 主体在 RLS 矩阵与 policy 中缺位——阶段 5 删旧路由后已部署函数集体 404

- **证据级别**：【源码 Grep 实证，主代理已复核】
- **来源**：R5（H-11）。
- **反证**：
  - 主代理 Grep 确认：`sdk/go/functions/client.go:146,159` 与 `sdk/typescript/functions/src/client.ts:159` 硬编码拼 `` `/v1/server/databases/${...}/collections/${...}/documents` ``（纯 REST URL 字符串），携带 `Bearer <executionToken>` 调平台。
  - 终稿全文 **0 次提及** `sdk/go/functions` 与 `sdk/typescript/functions` 这两个 FDK 包。阶段 5 门禁只 grep 旧 proto 包名（`torchwood.server.v1` 等），**URL 字符串里没有 proto 包名 → grep 100% 抓不到**。
  - 即便改了仓内 FDK 源码并发新版，**已经编译部署在用户云函数里的旧 FDK 二进制**在删路由后同样 404。
  - 权限层也未闭环：`principal_kind` 枚举里函数执行令牌是 **`execution`**（`registry.go:25` `ActorKindExecution`），不是 `api_key` 也不是 `user`。§5.3.1 RLS 矩阵只列匿名/端用户/API Key/Console admin 四类；文档写操作目标 policy 只有 `principal_kind(user) OR admin_role(...) OR scope(databases:write) OR resource(...)`——**没有 `principal_kind(execution)` 分支**；若 `GetDocument`/`ListDocuments` 改 `anonymous` 后靠外层匿名放行，`execution` token 进来后 PG 角色、`app.roles` 设什么值、能否按函数 `declared_scopes` 写文档完全未定义（按 `tw_app` 无角色则 RLS fail-closed 全拒写）。
- **最小修复**：① 在 `laneSpec` 与 §5.3.1 RLS 矩阵显式增加 **`execution`** 行：凭证类型、`principal_kind=execution`、PG 角色（`tw_app`）、`app.roles` 内容（如映射 `declared_scopes` 对应的受控执行角色/ACL 主体）、文档 policy 明确是否需要加 `principal_kind(execution)` 分支。② 把 `sdk/go/functions` 与 `sdk/typescript/functions` 的 URL 迁移列入阶段 4 并同步发布新版 FDK；阶段 5 grep 门禁增加 `/v1/server/`、`/v1/account/` 等旧 URL 前缀扫描。③ 对已部署函数给出明确策略（二选一写进设计）：阶段 5 为 `/v1/server/databases/...` 保留一个薄 alias 过渡路由（仅做路径转发到 `torchwood.api.v1` 并复用原鉴权）一个版本周期，或由平台函数运行时强制触发函数镜像重建注入新 FDK。

### H-15 后台周期任务一刀切 `WithTaskTimeout ≤25s` 腰斩原 4m/5m/10m/50s 任务造成活锁；`schedule` 默认并发与停机立即取消在途 ctx 同终稿描述冲突；CAS 领取类任务误加全局锁降吞吐

- **证据级别**：【源码常量核实（主代理已 Grep 全部 timeout 常量）+ `schedule`/`igniti` 源码】
- **来源**：R5（H-12）、R4（§3.3、§3.4）、R4（F-17、F-18）。
- **反证**：
  - 主代理 Grep `worker/*.go` 核实：**14 个周期任务的原超时预算 >25s**：`analytics_maintenance`/`analytics_rollup`/`cleaner` 为 **10m**，`leaderboards_prune`/`leaderboards_settle`/`pruneTimeout`/`webhookPruneTimeout` 为 **5m**，`usageRollupTimeout` 为 **4m**，`asset_expirer`/`payment_closer`/`subscription_biller`/`cronDispatch`/`webhookScan` 为 **50s**，`orphanRecoverTimeout` 为 30s；真正 ≤25s 的只有 `eventBackfill`（10s）、`streamTrim`（10s）等个别任务。
  - 原 `Periodic`（`worker/periodic.go:90`）用 `context.WithTimeout(context.WithoutCancel(ctx), p.budget)`，问题在“完全脱离关停取消 + 预算过大”（BUG-12），不在“任务需要分钟级时间”。终稿（`:213`、`:989`）把全部 16 个任务一刀切压到 ≤25s，又没给出把单个大事务改成“限量分批 + 游标断点推进 + 部分提交幂等”的逐任务改造——一旦 25s 内做不完，事务回滚、下轮 `pglock` 释放后**从头再跑同一批再超时回滚**，形成永久活锁（`usage_rollup` 漏计费、`subscription_biller` 漏扣费、排行榜不结算、分区/垃圾无限膨胀）。
  - **`contrib/schedule` 真实行为与终稿假设有三处不符**：
    1. `schedule` 的 loop 每轮在 `schedule.go:342-346` **另起 goroutine 并发跑 `execute`**（不像旧 `Periodic` 单进程串行）——只有显式传 `WithExclusive()` 才防进程内重叠。终稿虽在表格提了 `WithExclusive()`，但迁移清单必须把它设为**16 个任务全部强制默认开启**（统一 helper 包装）。
    2. `schedule` 进入停机 `beginStop`（`:247,271-283`）会**立即 cancel 在途任务的 `execCtx`**；同时 `igniti` 在 Stop 阶段起点（`run.go:164`）就先 `cancelWork` 取消 `workCtx`。因此终稿 §5.6.4（`:1013`）“`StopIntake` 后已在跑的 `execCtx` 任务不受影响继续收尾，在 `Shutdown` 里 `execGroup.Wait()` 等它慢慢跑完”的前提**不成立**（除非显式 `context.WithoutCancel(workCtx)` 派生并自建超时，而 `schedule` 内部任务根本不 detach）。必须按两类任务分别写清语义：`schedule` 任务接受“停机即取消 `execCtx`、SQL 传 `execCtx` 快速回滚”；自管 worker（如 `FanoutService`）若需收尾则必须显式 detach `execCtx` 并在自己的 `Shutdown` 里等待。
    3. 跨实例互斥不能一刀切全加 `pglock`：现有不少领取类任务已靠数据库原子 CAS（`ClaimDue`/`UPDATE ... RETURNING`）支持多副本并行分片领取，加全局 `WithLock` 会把多副本并行退化成千卡一个实例串行。且 `pglock` 是 PG session 锁**无服务端 TTL**，`Renew` 必须在同一钉住的 `*sql.Conn` 上执行 `SELECT 1` 探活并在失败时 `driver.ErrBadConn` 丢连接；持锁期间独占连接池 1 条连接，16 个任务重叠持锁需计入 DB 池上限预算。F-17 `contrib/pglock` 发版必须先于 Torchwood 周期任务切换 PR。
  - 附带漏盘：`cmd/server/provides.go:231-241` 的 `NewScaleMetricsHook` 内部还有一处 `go func()` hourly ticker 用 `context.Background()` 查 DB 且无任何停止机制——不在 16 个 `Periodic` 也不在 `Unit` 里，关停最后阶段 DB 池关闭后还在刷错日志。
- **最小修复**：废弃“≤25s 一刀切”，改为**逐任务表格显式指定 `WithTaskTimeout` 与原预算对照**（未做分批断点改造前默认保留原预算；需要缩短的任务必须先给出“每轮最多处理 N 行/批、可在预算内完成并幂等推进”的改造与压测证明）；统一 helper 默认强制 `WithExclusive()`；把 16 个任务分成“CAS/幂等可并行（不加全局锁）”与“非幂等全局单例（加 `pglock`）”两类清单；修正 §5.6.4 `execCtx` detach/取消描述；把 `NewScaleMetricsHook` 等散落 goroutine 一并 grep 收编进 `schedule` 或 `Unit`；F-18 `Tracker` 改为按任务注册各自 `maxAge`（`RegisterTask(h, taskName, maxAge)`，默认 `3×interval + timeout`），严禁把后台任务健康检查挂进前台 API Pod 的 readiness（只挂独立 `workerHealth` 或 liveness/运维端点）。

### H-16 `sdk/go/server/tools.go` 与 TS `tools.ts` 的 18 个内置 Agent 工具硬编码旧 RPC，合并后缺 `direction` 且 `InputSchema` 会静默退化为空对象——终稿完全未排迁移

- **证据级别**：【源码实证，主代理抽查核实】
- **来源**：R5（H-13）。
- **反证**：`sdk/go/server/tools.go`（`:28` `ToolGrantAsset`、`:49-118` 一批 `serverv1.*_FullMethodName`）与 `sdk/typescript/src/server/tools.ts` 定义导出公开的 `Tools`/`LookupTool`/`InvokeTool` API（18 个 Agent 工具），终稿 §7 阶段 4/5 均未提及：
  - `InvokeTool`（`tools.go:223-228`）把 Agent 的 JSON **纯透传**给 `InvokeJSON`，不注入 `direction`——`Grant`/`Consume` 合并成 `AdjustAsset` 后，`grant_asset`/`consume_asset` 两个工具不传 `direction` 服务端无法区分方向。
  - `buildInputSchema`（`:153-156`）在 `findServerMethod` 找不到旧 FullMethod 时**静默返回 `{"type":"object"}`**（无 `properties` 无 `required`）——换包后若映射没更新，18 个工具的入参 Schema 全部退化成空对象，LLM 完全不知道怎么传参。`:171` 用 `fd.JSONName()` 生成 camelCase 属性名（与 snake_case 输出不一致）。
- **最小修复**：把这两个文件显式列入阶段 4 迁移清单：更新 18 个工具到目标 RPC 映射；`grant_asset`/`consume_asset` 在 `InvokeTool` 前强制注入固定 `direction`（禁止外部覆盖）；`buildInputSchema` 找不到目标方法改为**显式报错/panic**（禁止静默返回空 object）并改用 `fd.TextName()`（snake_case），字段描述与新契约 `field_renames` 对齐。

### H-17 TS `HttpTransport` 复用主张基于不存在的功能；`oneof` 非交叉扁平类型会被 `DiscardUnknown` 静默吞掉；Console 切统一 SDK 缺 tsconfig/package.json 配置

- **证据级别**：【源码实证 + 真实网关 marshaler 实测】
- **来源**：R5（H-17、H-05）、R4（F-13）。
- **反证**：
  1. 终稿 §6.1.3 说复用 `sdk/typescript/src/http.ts` 的“重试、`401` token 自动 refresh、错误归一化与拦截器”——读 `http.ts` 全文：**只有超时 `AbortController` 与 `parseErrorResponse`，0 处 retry、0 处自动 refresh、0 处响应拦截器**！Console 现有的 401 single-flight 自动 refresh 全部在 axios 封装 `console/src/api/client.ts:40-52,91-135`（靠 `__skipAuthRetry`/`__authRetried` 防死循环与重复弹 toast）。用裸 `HttpTransport` 替换 axios 而不移植这套逻辑 → Console 用户 access token 一过期全部请求直接 401 弹回登录页（refresh cookie 明明还有效）。
  2. `http.ts:200-204`（及 `:254`）只在 `auth === "apiKey"` 时发送 `X-Torchwood-Project`——Console cookie 模式（`auth:"user"`）不带项目头；`fetch`（`:213-217`）未设 `credentials`（跨域默认 `same-origin` 不带 cookie）。
  3. F-13 `types_gen.ts` 的 `oneof` 只给了 `{ password: ... } | { otp: ... }` 联合字面，未规定与 message 普通字段（如 `project_id`）组合时的类型：必须是**交叉扁平类型** `type CreateSessionRequest = CommonFields & ({ password: ... } | { otp: ... })`。若生成器生成属性式 `{ grant?: {...} | ... }`，客户端发 `{ grant: { password: ... } }` 时因网关 `DiscardUnknown:true` **实测 `err=nil` 且 oneof 全空被静默丢弃**，服务端收到空分支报参数错或走默认分支。同理 F-11 `OperationInputSchema` 输出 `{path, query, body}` 三段式嵌套 Schema，而 F-13 生成的方法入参是扁平 `req`、真实 HTTP body 也是平铺 JSON（没有 `"body"` 外层 key）——三方格式自相矛盾，LLM 按三段式 Schema 调工具会把参数包错层级被 `DiscardUnknown` 吞掉。
  4. Console 切 `@torchwood/sdk` 若只加 Vite alias（`sdk/typescript/package.json` 的 `types`/`exports` 指向 `./dist`）：Console 的 `package.json` 当前无 `@torchwood/sdk` 依赖、`console/tsconfig.app.json` 的 `compilerOptions.paths` 只有 `@/*`——`tsc -b` **不读 Vite alias**，会直接报 `Cannot find module '@torchwood/sdk'` 或去链接 `sdk/typescript/dist` 旧类型（源码改了但类型检查查旧 `dist`）。
  5. F-13 净减 4,500~6,000 行预估未扣除：现有 `sdk/typescript/src` 手写约 8,530 行需适配新 `Transport` 接口（`AuthMode`/超时/项目头适配成本）+ `console/src/api/*.ts` 约 3,417 行手写接口层迁移 + F-13 护栏拒绝的非 `body:"*"` 方法（R4 统计源 `body:"*"` 虽为主，但 GET 72 条与 POST 63 条中仍有不少 `body` 形态需要精确 query 编码）+ 15 条裸 HTTP（不可能由 `google.api.http` 生成，必须保留手写 helper）。因此“TS SDK 由 proto 100% 单源生成”口径失实。
- **最小修复**：删去 `http.ts` 已有 refresh/retry/拦截器的错误描述，明确把 `console/src/api/client.ts` 的 401 single-flight refresh 迁入 TS `HttpTransport`（支持 `getAccessToken`/`onRefreshToken` 回调、`getProjectId` 动态项目头对所有非匿名模式可配、`credentials` 可配）；TS `oneof` 强制生成交叉扁平类型 `CommonFields & (BranchA | BranchB)` 并提供 `"password" in r` 类型守卫 helper；`OperationInputSchema` 统一输出**扁平对象 Schema**（与服务端扁平 `req` 一致，由 `Transport` 拆 path/query/body）或同步给三段式解包 adapter（推荐前者）；Console 同步改 `package.json`（`"@torchwood/sdk": "file:../sdk/typescript"`）与 `tsconfig.app.json` `paths` 指向 `../sdk/typescript/src/index.ts` 源码；把行数收益预期改为按实际可生成方法统计，文案改为“RPC 生成 + 裸 HTTP/流式端点手写薄 transport，CI 路由清单断言无遗漏”。

### H-18 发布与 Module 铁律漏洞：`-dropreplace` 在推 tag 前必失败；BSR `buf push` 无 CI 门禁；`sdk/go` 公网包实测已坏（`go get` 编译失败）；`genproto`/`sdk/go` 子 module 游离于根测试之外

- **证据级别**：【公网 Go proxy 干净 `GOMODCACHE` 实测拉取 + 模拟 module 实测 `-dropreplace` + 源码核实】
- **来源**：R4（§2.1~§2.4、F-12），主代理已读 `sdk/go/go.mod` 确认 replace 与全零伪版本。
- **反证**：
  1. **`sdk/go` 公网包当前已发布版本实测 100% 拉不下来编译**：`sdk/go/go.mod`（主代理 Read 核实）committed 了 `replace github.com/torchwoodcloud/torchwood/genproto => ../../genproto` 和 `require .../genproto v0.0.0-00010101000000-000000000000`（commit hash 全零伪版本）。Go module 规则：**依赖模块里的 `replace` 对下游消费者完全被忽略**。R4 在全新 `GOMODCACHE` 执行 `go build github.com/torchwoodcloud/torchwood/sdk/go@v0.4.0` 实测报：`github.com/torchwoodcloud/torchwood/genproto@v0.0.0-00010101000000-000000000000: invalid version: unknown revision 000000000000`。公网 `sdk/go` 的 `v0.1.0`~`v0.4.0` 全部带此问题。终稿 §6.1 让外部用户直接用 `sdk/go`、F-12 又要往 `sdk/go` 里生成代码，若不在本批先修发布链，外部 Go 用户依然一个都装不上。
  2. **`-dropreplace` 时间先后矛盾**：`grpcapi/go.mod:31` committed 了 `replace .../genproto => ./genproto`；`-dropreplace` 只是删掉 `replace` 然后按 `require` 版本去 GOPROXY 拉远端——**在新 tag 还没 `git push` 到远端之前跑 `-dropreplace` 必然 404 / `unknown revision`（实测复现）**，本地刚打的 git tag 对 Go proxy 不可见。另外本机 `GOPROXY=https://goproxy.cn,direct`、`GOSUMDB=sum.golang.org`，`deeplooplabs` 不在 `GOPRIVATE` 中——新推 tag 还可能遇到 goproxy.cn 缓存同步延迟与 `sum.golang.org` 首次记录延迟。正确顺序见下“最小修复”。
  3. **BSR `buf push` 完全不在 CI**：读 `grpcapi/.github/workflows/release.yml` 与 `ci.yml`：没有任何 `buf push`，也没有 `buf breaking`。Torchwood `buf.yaml` 的 `deps` 依赖 BSR `buf.build/deeplooplabs/grpcapi` 并由 `buf.lock` 钉 revision——只打 Git tag `genproto/v0.6.0` 而不 `buf push` BSR，Torchwood `buf generate` 拉到的仍是旧 proto，`metadata`（field 9）**编译期直接报 `unknown field "metadata"`**。手工 `buf push` 不打 BSR label/tag 的话 `buf dep update` 追 branch head 又会漂移。同时 `grpcapi` `protopolicy` 默认 `checkUnknownTree` 拒绝未知字段字节——若 Torchwood proto 带 field 9 而运行的 `grpcapi` 库还是旧版（未支持 `GetMetadata`），旧二进制解析 option 会**直接报错启动失败**（顺序必须 proto→genproto tag→根 `grpcapi` 代码与新 tag→Torchwood 同步升 `go.mod` + `buf.lock`）。
  4. **`release.yml` 零 diff 断言的隐含约束与 CI 盲区**：`release.yml:26-43` 会断言根 tag 的 `genproto/` 目录与 `genproto/<want>` tag 零 diff，且测试带着本地 `replace` 跑——这意味着从 Commit B（抬根 `require`）合入到打根 tag 之间**主干不能再合入任何改 `genproto/` 的 PR**（否则被迫再发 genproto 补丁 tag），此“冻结窗口”终稿未写；`ci.yml` PR 检查也不校验 `genproto` 与已发 tag 的漂移。
  5. **嵌套子 module 游离于测试之外**：`torchwood` 根 `go list ./...` 实测包含 `genproto` 的包数为 **0**（`genproto/go.mod` 与 `sdk/go/go.mod` 都是嵌套 module），`mise.toml` 只有根 `go test` 与 `test:sdk-go`（`:159-162`），**没有 `test:genproto`**。F-12 默认生成的 `New*Registration` 无条件 `import "github.com/deeplooplabs/grpcapi/server"`——而 `genproto/go.mod` **不依赖 `grpcapi` 根模块**！一旦把带该 import 的文件输出进 `genproto/` 或 `sdk/go/`，嵌套 module 缺依赖编译失败，根 `go test ./...` 却完全无感。`protoc-gen-grpcapi` 当前 `main.go:32` 还未设 `ParamFunc`，新增插件参数不注册 flag 会被 `protogen` 直接拒跑；`apiOfPackage`（`provides.go:47,58-59`）按旧 `torchwood.client./server./console.` 前缀分流 API 面，切到统一 `torchwood.api.v1` 后所有方法会落入 `"default"` 面（需在 proto 文件显式声明 `(grpcapi.v1.api)` 或改 `APIResolver` 映射）。
  6. **igniti `scripts/test.sh` 跳过范围比预想大**：`:67-72` 只要 contrib 的 `go.mod` require 了**任何** `github.com/deeplooplabs/igniti...`（哪怕早已发布在公网的 `contrib/cluster v0.1.0`），就 `continue` 跳过 `GOWORK=off` 验证，且只 build 不 test——因此 F-17 `pglock`、F-16 `schedule` 在 igniti CI 里永远不会被 `GOWORK=off` 独立测试。新 module tag 前缀必须带目录（`contrib/pglock/v0.1.0`、`contrib/pgnotify/v0.1.0`）。
- **最小修复**：
  - 把框架发版门禁拆成两道各叫各的名字：① **推 tag 前本地预验**：复制 `genproto/` 到临时目录，用临时 `replace` 指向该副本（`GOWORK=off -mod=mod`）验证脱离根 module 能独立编译测试；② **push `genproto/v0.6.0` tag 后公网真实验证**：用**全新空 `GOMODCACHE`** + `GOWORK=off` 在干净 module 里 `go get github.com/deeplooplabs/grpcapi/genproto@v0.6.0` 并 `go build`（对 `goproxy.cn`/`proxy.golang.org` 同步做最多 3 分钟的有限退避重试）→ 通过后才合 Commit B 抬根 `require` 并打 `grpcapi v0.7.0` tag（同时写明“Commit B 到根 tag 推送期间 `genproto/` 目录冻结”，并在 `release.yml` CI 里加一次去掉 `replace` 后的真实构建测试）。
  - BSR 发布列为显式机器步骤：在 `grpcapi` CI 加 `buf breaking` 与 `buf push proto --tag genproto-v0.6.0`（BSR label 与 Git tag 同名可追溯）；Torchwood 在**同一个升级 PR**里同时更新 `go.mod`（新 `genproto` + 新 `grpcapi`）与 `buf.lock`（`buf dep update` 后钉 commit digest），CI 加 `buf build` 断言 field 9 已生效。
  - **立即把 Torchwood 自身的多 module 发布铁律写入 §3.3 与阶段 0**：先发 Torchwood `genproto/vX.Y.Z` tag → 用公网干净缓存验证 → 把 `sdk/go/go.mod` 中 `torchwood/genproto` 的 `require` 从全零伪版本抬为**真实 tag 版本**并**删除 committed 的 `replace`（本地联调改用不入库的临时 `go.work` 或 `go work` 文件，绝不 commit 进子 module `go.mod`）** → 打 `sdk/go/vA.B.C` tag → CI 用全新 `GOMODCACHE` 公网 `go get` 冒烟验证。根仓 `mise.toml` 增加 `test:genproto`（`cd genproto && GOWORK=off go test ./...`）并纳入每批总门禁。
  - F-12 增加 `registration=false`（或 `mode=aggregate,clients` 纯 pb 模式）避免往子 module 生成 `import grpcapi/server` 的文件；插件补 `ParamFunc`（`flag.FlagSet`）；`scope_json_file` 序列化为排序 `[]string`（`ValueSet` 是 `map[string]struct{}`，直接 marshal 会输出 `{}` 对象而非数组）；Torchwood `buf.gen.yaml` 接入时写全 `opt: paths=source_relative` 与固定版本二进制/remote 插件（避免本地 `go run` 的 `"dev"` 版本戳导致 CI `git diff` 漂移）；新包 API 面改由文件级 option 或显式 service→API 面映射表决定。

### H-19 配置加载桥接与启停生命周期硬伤：`protojson.Unmarshal` 先清空默认值；`contrib/config.Load` 不能直接吃 map 或 pb struct；readiness 时点与 preflight 测试断言函数误用

- **证据级别**：【源码实证 + Go 标准行为确认】
- **来源**：R4（§3.2、§3.5、§3.6、F-08、F-19 注），R1（M-04）。
- **反证**：
  1. **`protojson.Unmarshal` 不是合并而是先 Reset**：`google.golang.org/protobuf/encoding/protojson/decode.go:70` 的 `Unmarshal` 函数体第一件事是 **`proto.Reset(m)`**。终稿 §5.6.2（`:977`）写“用 `protojson.Unmarshal` 合并进带默认值的 pb 实例”——如果先填入默认值 pb 再对 YAML 部分配置 JSON 调一次 `Unmarshal`，**默认值全部被清空归零**（默认 `true` 的布尔变 `false`、默认超时变 0）。另外即便传 `DiscardUnknown:false` 也挡不住 camelCase 键（protojson 原生同时接受 `fd.Name()` 与 `json_name`），要保证只认 snake_case 必须在 map 层校验所有 key 属于 `fd.Name()`。
  2. **`contrib/config.Load` 吃 map/pb struct 都会炸**（`igniti/contrib/config/config.go:63-90,210-213`）：`Load[map[string]any]` 会在 `applyEnv` 对非 struct 调 `t.NumField()` **直接 panic**；`Load[config.Config]`（pb struct 无 `yaml`/`env` tag）会被 `yaml.KnownFields(true)` 因 snake_case 字段名直接报错且 env 覆盖全失效；`WithoutEnv()`（`:45-49`）是同时关掉 `env` tag 和 `${VAR}` 展开，做不到终稿想要的“关 env tag 保留 `${ENV}`”。且 `WatchUnit` 热更 Store 后，几百处持有旧 `*config.AppConfig` 指针的 `cfg.Get...()` 读的还是旧指针——“getter 零改动就能热更”不成立。
  3. **readiness 时点硬伤**：igniti `run.go:86-88` 在启动任何 Unit goroutine **之前**就调 `health.setRunning()`；`Unit` 接口只有阻塞的 `Run(ctx)` 没有“启动完成”回调，`igniti.Run` 并发启动所有 Unit——**根本不存在终稿 §5.6.3（`:988`）说的“最后一步 Unit 启动完成后转 ready”这个状态点**。只要注册的 health checks（如只 ping DB）通过，readiness 在 HTTP/gRPC `Serve` 尚未接管时就可能返回 200。
  4. **端口提前绑定与 preflight 调测试断言函数**：
     - `cmd/server/main.go:63-76` 先 `wireApp`（4 个 server 构造函数里已各自 `net.Listen`：`grpcapi_service.go:60`、`grpc_gateway.go:217`、`metrics.go:31`、`debug.go:69`）再 `RunPreStart`——`preflight` 失败退出前端口已被 bind 过。把 `net.Listen` 挪到 preflight 通过之后集中创建是对的方向（无需改 igniti core），但必须确保 Unit 构造器接收已创建的 listener 而不再自 listen。
     - §5.6.3 第 5 步把 `guard.AssertRouteTable` 放进生产 preflight——主代理核对 `grpcapi/guard/route.go:32-41`，其签名是 `AssertRouteTable(t testing.TB, routes []surface.RouteInfo, o RouteTableOptions)`，首行 `t.Helper()`、失败 `t.Fatalf`，**返回 void 且 `testing.TB` 含未导出方法 `private()`**——传 `nil` panic，普通 struct 无法合法实现 `testing.TB`，且它要的是 `surface.RouteInfo`（`Source` 限 `"proto"`/`"extra"`），Torchwood 自管 gateway `ServeMux` 并没有现成 `server.Routes()` 产出它。此外框架内建 `/healthz`/`/readyz` 也是 `KindHTTP` 匿名路由，双向覆盖断言不排除内建路由会误报。
     - Preflight 第 4 步让 N 个 API 副本同时对版本落后项目抢 per-project advisory lock 跑 DDL：只是串行化而非消除，需**锁内二次检查版本（double-check）**；长期建议项目基线收敛也挪到单例迁移 Job，业务 Pod preflight 纯只读探针。
  5. **复合关停预算表自相重复与 `F-08` 流式竞态**：§5.6.4 预算表（`:1002`）把“关 gateway `ClientConn`”写在 Close 阶段 `C` 列，正文第 3 点（`:1013`）又把它放在 `apiUnit.Shutdown` 第 ③ 步（S 阶段）——同一动作写两遍（统一放 `apiUnit.Shutdown` ③，C 阶段只关 DB/Redis 池与 logger flush，并删除 `main.go` wire `defer cleanup()` 对 DB/Redis 的重复关闭责任）。`contrib/builtin/ordered` 修复 F-19 描述里写的“不改 `NewWithBudgets`”函数名在源码中不存在（只有 `New`）；F-08 的 PerMessage `Obligations` 注入 stream `Context()` 会因 `authzStream` 被整流共享且未覆写 `Context()` 产生 TOCTOU 竞态（本批只做 Unary+HTTP+StreamOpen 连接级）。
- **最小修复**：配置改为在 `map[string]any` 层深合并后**一次性** `protojson.Unmarshal`：defaults JSON → YAML（`yaml.v3` 转 map、键统一 snake_case、slice 整体替换语义写清）→ 自写 `${VAR}` 展开器 → env overrides（`protoreflect` 严格类型解析）→ 合并 map 校验 key 集合 → 一次 `protojson.Unmarshal(..., DiscardUnknown:false)`；本批**配置静态加载**（文件变更仅记录提示重启或仅对显式每次读 Store 的少数项热更），删除“getter 零改动热更”承诺。readiness 增加应用层 `ready atomic.Bool` check（listener 全部 `net.Listen` 完成且各 server `Serve` 入口置 `serving` 后才置 true），文档删除“最后一步 Unit 启动后”措辞。在 `grpcapi` 新增返回 `error` 的纯函数 `guard.CheckRouteTable(routes, opts) error`（`AssertRouteTable` 仅做测试薄包装）供生产 preflight 调用，并为内建健康路由设 `Source:"builtin"` 豁免，裸路由集合从 Torchwood 统一注册函数动态收集（禁止写死 15）。

### H-20 `/.well-known` Agent 自发现链路三处断点：第 4 层路由模板非法（实测注册报错）、`scope_prefix` 过滤把 DNF OR 权限压错且隐藏可用工具、`preflight` 路由硬编码 15 误伤新路由

- **证据级别**：【主代理亲自运行 `HandlePath` 实测报错】+【源码实证】
- **来源**：R5（H-06）、R2（H-06）、R4（F-11）、R1（B-02/M-04）。
- **反证**：
  - §6.2.2（`:1081`）第 4 层工具 Schema 路由写 `GET /.well-known/torchwood/tools/{service}.{method}/schema`。**主代理用本仓 `grpc-gateway/v2` `runtime.NewServeMux().HandlePath` 亲手实测**，原样返回错误：
    `parsing path pattern: unexpected token "." after segments ".well-known/torchwood/tools/{service}"`；改为单变量 `{tool_name}` 则 `err=<nil>`。若实现者沿用 `file_handler.go` 现状 `_ = mux.HandlePath(...)` 忽略返回值，该路由**静默缺失，Agent 拉单工具 Schema 恒 404**。
  - §6.2.2（`:1080`）承诺第 2 层 `?tags=...&scope_prefix=databases:` “只返回调用方 API Key scope 有权访问的接口（无权限接口默认隐藏）”，但 `scope_prefix` 只是字符串前缀（区分不了 `databases:read` 与 `databases:write`——只持 read 的 Key 传 `databases:` 前缀会把 `databases:write` 操作也匹配出来）；`Summarize`（F-11）输出单数 `scope_required` 又反过来把 DNF `scope:A OR scope:B` 压成单值误导 Agent（只有 B 的调用方以为自己不能用）。`FilterDocument`（F-11 定义为深拷贝+`$ref` 剪枝）本身也没有逐 operation 鉴权求值上下文。
  - 新 well-known 子路由 +3 条、运维流 +3 条后裸路由数达 18~21，而 B-03 已证守卫写死 15（不重复展开，见 B-03）。
- **最小修复**：第 4 层改单变量 `GET /.well-known/torchwood/tools/{tool_name}/schema`（`tool_name` 为 `service.method` 或编码串，handler 内切分并对已发布工具白名单校验），所有 `HandlePath` 返回值必须检查并 fatal。第 2 层裁剪默认只按 `tags`/`method`/`path` 过滤；权限信息改为非约束性完整标注（如 `scopes_any_of: [][]string` 保留 OR 组，删除单数 `scope_required`），若做“隐藏无权工具”必须是显式 opt-in 且由服务端闭包基于已认证 Principal + `Decider` 求值，文档明确“隐藏仅是提示裁剪，真正授权边界在服务端 `authz`”。F-11 的优先级从 P2 提升为与本批 OpenAPI/工具发现绑定的 P1（或在 F-11 交付前 §6.2.2 四层发现延后上线），且把“oneof 拆工具变体/限深内联”放 Torchwood 侧 well-known adapter，不塞进通用 `grpcapi/openapi`。

---

## 4. 中风险与工程规范问题精选汇总（Medium 级，去重后 20 项）

> 这些不单独阻断立项决策，但若不在终稿修订时一并改准，会在实施期变成真实 Bug 或返工。每条附精确位置与最小修法（均来自五路报告，关键位置已抽查）。

| # | 问题与位置 | 后果 | 最小修复 |
|---|---|---|---|
| M-01 | **`deprecated` 写白名单只加 `buildInsertParts`/`buildUpdateParts`，漏 `increment` 与 `array_updates` 通道**（`postgres_document_crud.go:558-566,927-932` 只遍历 `doc.Data`；`postgres_permissions.go:218-249` 的 `buildIncrementParts`/`buildArrayParts` 只校验标识符/列类型不查 `activeAttrs`；Bypass 主体在 `postgres_document_crud.go:506-519` 直接跳过 `lifecycleViolation`） | 若按 §5.4.3 删掉重复的 `lifecycleViolation` 并以为 `buildUpdateParts` 白名单治本，`PlatformAdmin`/`System` 或后续旁路可用 `increment`/`array_updates` 改写已软删列；`ErrAttributeDeprecated` 若未注册进 `p.mapError` 会落成 Unknown/500 | 统一在拼装最终 SET 子句之前对 `Data` keys ∪ `Increment` keys ∪ `ArrayUpdates` keys 一次性校验 `activeKeySet`（含 bypass 分支），不删事务内统一校验兜底；`p.mapError` 显式映射 `ErrAttributeDeprecated → codes.FailedPrecondition`（附 ErrorInfo）并补 increment/array 测试 |
| M-02 | **`deprecated` 读剥离漏 webhook 已物化 payload、函数队列 payload 与死信重驱**（`internal/app/webhooks/deliveries.go:113-149` 把完整 CloudEvent 序列化存进 `Delivery.Payload`，发送与 `RedeliverDelivery` 原样外发；函数 `queue_payload` §5.5.4 同样持久化完整快照；`ReplayDeadLetter` `:955` 反序列化原 Envelope 直接重物化） | 属性被标 `deprecated` 后，pending 重试中的 webhook、队列中未消费的函数消息、死信重放仍把已软删敏感字段发给外部第三方 URL/函数日志 | 三处出口统一走 `StripDeprecatedPayload(...)`：物化写投递/调用前过滤 + webhook 实际 POST 前与函数出队执行前按当前 `activeAttrs` 兜底过滤（或声明软删时清理存量 pending 队列）；补软删前后外发均不含旧字段测试 |
| M-03 | **审计准入“只记非匿名成功写”丢掉登录/注册/密码重置/换邮箱成功审计**（§4.3.3 `:665` vs Q-20 `:1248` 摘要“记写与失败”措辞不一；现有 `auditRowEligible` `internal/api/interceptor/audit.go:85-89` 与 `audit_payload.go:38-40` 对 `SignIn`/`SignUp`/`UpdateRecovery`/`ConfirmEmailChange` 均记审计；目标这 16 个 RPC `policy.Anonymous=true`） | 攻击者爆破 20 次（有失败审计）后第 21 次登录/改密成功（匿名 policy）反而不落 `audit_logs`，安全复盘与用户端 `ListLogs`（`client/logs.go:32` 读 `auditRepo`）看不到成功登录 IP/UA；`StartChallenge` 外层匿名也会连带其需登录分支漏记 | §4.3.3 改为“默认不记成功读，**记录全部成功写（含 anonymous policy 下的认证/凭证写）与全部失败**”；列出 `AuthService` 必须 `audit: always`（或写标签判定成功写即记）的显式清单并加启动死键断言禁止 silent 豁免登录/改密成功；与 Q-20 文本统一 |
| M-04 | **§4.3.3 拦截器链序与库 Order 常量、`DefaultChainOptions` 双重冲突；API Key 失败限速器确认未接线**（主代理已 Read `grpcapi/interceptor/chain.go:25-33,53-58,89-92`：`RateLimit=40, Audit=50, Usage=60, Authz=70, Validate=80`，`DefaultChainOptions.Last=Validate`，`AssembleWith` 遇 `Order < prev` 直接返回 error；`cmd/server/internal/runtime/grpc.go:127-142` 现链也用这个 Order；`grpc.go:85-91` 确实未调 `.WithAPIKeyFailThrottle(...)`） | 按 §4.3.3 `Authz→RateLimit→Validate→Audit→Usage` 原序传库 Order 调 `AssembleWith(DefaultChainOptions(), ...)` 装配期直接报 `order ... goes backwards` / `last stage must be validate` 无法启动；终稿 F 表没有任何一项改 `chain.go`；无效 API Key 洪泛直接打到 DB 查询（`apiKeyFailLimiter==nil` 时 `jwt.go:107-114` 不限速） | 在 F 表或阶段 0/1 本仓改造项明确调整 `grpcapi/interceptor/chain.go` 的 Order 常量（`ClientInfo=20, Authn=30, Authz=40, RateLimit=50, Validate=60, Audit=70, Usage=80`）并同步 `DefaultChainOptions`（或显式传自定义 `ChainOptions{First:ClientInfo, Last:Usage}` 与自定义 `Order`），写单测断言执行顺序；**阶段 0 立即**给 `grpc.go` 接上 `WithAPIKeyFailThrottle` 并加装配测试（不必等本批） |
| M-05 | **Q-16 过严执行下过期 HttpOnly cookie 会锁死重新登录与登出**（Q-16 `:1247`“无效凭证统一拒降级（401）……多 cookie 在写操作/Auth 端点直接 401”；session cookie 为 HttpOnly 前端 JS 删不掉） | 用户 cookie 过期后打开登录页调 `POST /v1/auth/sessions`（SignIn），浏览器自动带旧过期 cookie → 外层 Authn 401 → 永远到不了签发新 cookie 覆盖旧 cookie 的 handler；多项目残留多 cookie 时调 SignOut/RefreshToken 也 401，用户无法登出只能手动清浏览器站点数据 | Q-16 原文已有“或按明确凭证类型规则处理”，将其具体化：对 `CreateSession`/`SignUp`/`RefreshToken`/`StartChallenge`/`CompleteChallenge`/`SignOut`/OAuth callback 等认证自证入口，显式忽略过期/无效旧会话凭证按匿名处理（新 session 覆盖同名 cookie），`SignOut` 按目标项目精确删 cookie 而非 401；裸公开下载保留 handler 内降级；补“过期 cookie 重新登录成功/多 cookie 登出成功”测试 |
| M-06 | **Scope 存量迁移 SQL“其余点号同理转冒号”会破坏实例级 scope 与自定义点号 scope**（§4.3.4 `:671-676`；库 `scope/scope.go:203-210` `splitToken` 按最后一个 `:` 切分） | `databases:blog123.read` 若被 `replace('.read', ':read')` 改成 `databases:blog123:read`，`splitToken` 切出 res=`databases:blog123` 导致实例门全部 403；自定义 `<service>.<name>` 点号 scope（`policy.go:130-131,151` 允许）也可能被误转成冒号落入错误域。另库 scope 层本就兼容 `notes.write` 点号 op，真正需修的是 Torchwood 自己的 `ScopeVocabulary.Valid`（`policy.go:119-120`）与 `HasScope`（`internal/domain/shared/principal.go:144-153` 裸字符串相等） | 迁移 SQL 只匹配 `^([a-z_]+)\.(read\|write\|admin)$` 且资源名属于已知内建资源词表的普通两段式转换；显式排除实例模式 `<res>:<id>.<op>` 与自定义 `<service>.<name>`；`ParseScopeToken` 严格区分实例格式与 `resource:op` 并为实例 ID 禁名 `read/write/admin` 写校验；CI 加三类样本迁移前后授权等价测试。修正 BUG-08 文件位置：`ParseScopeToken` 在 `internal/domain/auth/scope_target.go:68`（不是 `pkg/query`） |
| M-07 | **“整文件退役 `policy_tree.go`”误删仍在用的符号且删不到 `AssertSemantic` 真身**（§4.3.1 `:646`；实测 `AssertSemantic` 在 `internal/domain/auth/policy.go:328`；`policy_tree.go:67,72` 的 `InstanceExtractorFields` 与 `TargetedRequest` 被保留的 `registry.go:85,89` 引用；`cmd/server/internal/runtime/provides.go:53` 生产代码仍调用 `domainauth.AssertSemantic(set)`） | 只删 `policy_tree.go` 导致 `registry.go` 编译不过，而 `AssertSemantic`（内部含 `View` 与硬编码 `/torchwood.client.v1` 白名单）仍在 `provides.go:53` 对新包 `torchwood.api.v1` 报错 | 精确列改动清单：`policy_tree.go` 只删 `View`/`ClassifyTier`/`TreeSpec` 等目标，把 `InstanceExtractorFields`、`TargetedRequest` 迁入 `registry.go`（或新小文件）；删 `policy.go:328` 的 `AssertSemantic` 及旧白名单与 `provides.go:53` 调用 |
| M-08 | **§5.4 Schema 演进的锁等待雪崩与大表重写预算冲突**（R3 M-02、H-09 补充） | `lock_timeout=5s` 不改变 PG 锁队列顺序（实测 A 持普通 SELECT、B 的 `ALTER TABLE` 等排他锁排队时，后来的普通 SELECT 也被排在 B 后面堵 5s）；客户端每 5s 自动重试会造成周期性锁车队雪崩。`allow_rewrite=true` 允许超 500 万行全表 `ALTER TYPE` 重写，但 `statement_timeout` 仍硬卡 45s 与 pgdriver 60s `ReadTimeout`——大表重写必超时反复重做 IO，而 CLI `--dsn` 又删了 DBA 手工执行通道 | `lock_timeout` 对在线业务 DDL 改短（1~2s）+ 服务端最多 1~2 次带随机抖动退避，错误明确告知“未执行已回滚”，客户端禁止紧周期自动重试；`allow_rewrite=true` 绑定维护窗口专用路径（独立长/不限 `statement_timeout` 预算或异步任务句柄），或提供受审计的 DBA 维护手册 SQL 通道 |
| M-09 | **§2 “20 条已证实生产缺陷”抽样复核有 3 处论据失真/夸大**（R3 M-05 抽 8 条：5 成立、1 半误诊、1 机制错、1 已修复历史问题） | 论据失真会把修复资源投到错误靶点。具体：① **BUG-20 后半“bun `SET DEFAULT` 烧 `internal_id`”是已修复历史事故而非当前 Bug**——现有 `bun/model/project.go:14-19` 有 `skipupdate`、`bunrepo/project_repo.go:102-111` 用列白名单，且有 `project_repo_internal_id_test.go` 回归测试钉死 SQL；为此加“静默吞值”触发器（`:775-791` `tw_immutable_column`）反而会把运维修正 `internal_id` 的 SQL 静默吞掉假装成功，且该通用函数硬编码 `NEW.internal_id` 若按注释挂到无此列的表每次 UPDATE 报错。② **BUG-07 范围夸大**：`SweepIdleGroups` 只扫固定 Stream `torchwood:events`（`stream.go:23,81`）不会误删函数队列 Stream 上的组，且遇 NOGROUP 时实际调 `ensureGroup(ctx, "0")` 从头重放（`webhook_events.go:160-163`）而非文中所写 `$`。③ **BUG-04 漏列同函数另两处吞错**：`invocations.go:448,455` 函数已删/无 TargetURL 分支也 `_ = f.repo.UpdateInvocation(ctx, rec)` 吞错后 `return nil` 导致上游 ACK 丢任务 | 修订 §2 措辞：BUG-20 拆为“`ListChanges` 跨快照成立（修 B-07）”与“`internal_id` 历史事故已修，仅保留纵深防御”——防御触发器若保留须改名 `tw_projects_internal_id_immutable()` 只挂 `public.projects` 并在触发时 `RAISE WARNING` 而非纯静默（或报错），序列 `OWNED BY`；BUG-07 改为准确描述（加 `rtinst-` 组名白名单可保留）；BUG-04 修复清单补上 `invocations.go:448,455` 两处写库失败必须向上返回 error 不 ACK |
| M-10 | **Runbook 映射小错与 `ApplySchemaChanges` 响应口径不一**（§6.4 `:1183-1190`；`runbook_reconcile.go:93,104,111`；`runbook_verb_specs` 源 YAML 键核实；`M-08` `Query` 描述） | ① §6.4 写 `update_collection` “YAML `id` 映射 `collection_id`”，但源 `runbookVerbSpecs` 的必填 YAML 键本来就叫 `collection_id`（`id` 是常见拼错被代码专门提示纠正的键）——照此改会弄坏现存 YAML；② `create_collection` 写“`CreateCollection` + 内嵌 `attributes[]/indexes[]`”易被误读为给 `CreateCollectionRequest` 加内嵌字段，而源 message 本无内嵌字段、现有引擎是先剥离再单独发属性/索引 RPC（若 handler 也建又由引擎建会撞 `AlreadyExists`）；③ `ApplySchemaChanges` 返回类型 §4.2/JSON 写 `Collection`、§4.4.3 proto 块写 `ApplySchemaChangesResponse`；④ §6.2.3 称清理 `Query` 的 `Filter`/`Filters` 双字段，实际源 `shared.v1.Query` 只有 `filter`（`queries` 早已 `reserved`）；⑤ `delete_index` 的 `body["index_id"]` 需核对源 YAML 键（源索引主键在 `GetCollection` 里是 `id`） | §6.4 更正：YAML 键保留 `collection_id`；明确 `CreateCollectionRequest` **不加**内嵌字段，引擎维持“先建 collection → 属性纯批 `ApplySchemaChanges` → 索引纯批 `ApplySchemaChanges`”顺序；全文统一返回 `ApplySchemaChangesResponse`（或确定返回 `Collection` 后同步三处）；更正 `Query` 字段描述；核对 `delete_index` 源 YAML 键并写精确映射表达式 |
| M-11 | **Runbook 17 个 `create_index` 步骤依赖与失败重入语义未与 CIC 失败模式闭环**（见 H-10/B-08；另 `schema_reconcile.go:369-372` 对所有 `failed` 每轮自动重试重建、`building` 超时用整行 `catalog_collections.updated_at` 判断） | `reconcile` 对因重复数据永久失败的 `failed` 唯一索引每轮自动重跑昂贵 CIC（与“同步 RPC 返回 failed 终态”承诺打架）；任何无关属性软删/加列都会刷新整行 `updated_at`，导致真正卡死的 `building` 项永不超时（或反向误清理长 CIC） | 随 B-08 把 `building/failed` 拆到独立 `catalog_index_operations` 表（每项独立 `started_at`）；`reconcile` 默认只报告 `failed` 不自动重建（仅显式 `repair` 请求才重试），清理超时 `building` 前查 `pg_stat_activity` 确认对应 CIC 会话是否仍在跑 |
| M-12 | **死信重驱 `ReplayDeadLetter` 后事件轴 `Seq` 为 0**（R3 M-04：`document_events_outbox_dead` 无 `seq` 列，outbox 写入先序列化 JSON payload 再由 DB 生成 identity `seq`，序列化后不回填，现有 `OutboxWorker` 是搬运时才回填 `ev.Seq`） | 死信保存的 `payload` 里 `seq` 通常是 0；按终稿 `ReplayDeadLetter` 直接反序列化原 Envelope 补物化 → 重驱的 webhook `twseq`/`EventAxis.Seq` 变成 0，且原 outbox 行若已被 24h 清理原 seq 永久找不回；重驱也不产生新 outbox 记录，WS/`:changes` 感知不到这次补偿 | 重放事务内先按 `event_id` 从 outbox 查原 `seq` 回填 `env.Seq`；查不到时在审计字段显式标 `seq_unavailable`（不要静默填 0），并在死信落库时把行 `seq` 一并写入扩展元数据列或扩展 JSON 字段；明确是否触发补偿审计事件 |
| M-13 | **`MIGRATE_DSN` 与运行 DSN 只做字符串比较 + `roles-sig-sync` 无锁 + `preflight` 裸路由清单 15 写死** | 前两点已并入 H-01 修复；此处强调 `MIGRATE_DSN` 空值与 `docker/dokploy` 已有 `db-grants` 的执行顺序必须写进所有 compose/mise/Helm 统一入口，避免 Helm 之外环境漏跑授权 | 与 H-01/H-06 合并验收：所有环境统一走 `bootstrap roles → migrate → db-grants → roles-sig-sync` 四步，脚本里强制检查非空与连接角色权限 |
| M-14 | **`FilterOp` CEL 实测可被非法形状绕过且无递归深度护栏，23 源算子映射表缺失**（§6.2.3 `:1089-1124`；**主代理已亲自重跑 `celtest/main.go` 确认输出** `Temp/celtest_rerun_main.log`） | 主代理重跑实测确认：`enum = {not_in: [0]}` 未加 `defined_only: true`（proto3 开放枚举允许未定义整数），且 CEL `this.op >= 1 && this.op < 100` 的 else 分支把一切 `>=100` 非 100/101/102 整数当 `NOT` → **`op=150` 带 1 个 child 验证通过（`err=<nil>`）**；`IS_NULL`（实测 `Op=12`）带非空 `values` **`err=<nil>`**；`EQUAL`（`Op=1`）零 `values` **`err=<nil>`**；300 层嵌套 `NOT` **`err=<nil>`**（§6.2.1 说限深 4 但没有对应服务端校验落点）。且示意 `FilterOp` 缺源 23 臂中 `not_between/not_contains/not_starts_with/not_ends_with/not_search` 5 个负向算子的编号对照（与“23 个一个不少映射进枚举”字面承诺不一） | 枚举规则加 `defined_only: true`（并 `in` 白名单或 CEL 明确列举合法叶子值集合）；CEL 补各算子 `values.size()` 精确约束（`IS_NULL` 必须 0 个、`EQUAL` 等比较必须 1 个、`between` 必须 2 个、`in` ≥1 个等）与 `children` 计数；服务端拦截器增加最大树深度（如 ≤16）与最大节点数校验并写进 §6.2.3；在文档和 JSON 给出唯一一份 **23 源 oneof case → `FilterOp` 编号 + `repeated google.protobuf.Value` 类型 coercion 规则**（数字/字符串 `"1"` 转换规则必须定死）对照表 |
| M-15 | **SDK `codemod` 与字段更名清单不完整 / 部分示例有误**（§6.1.3；`SubmitScore` `value`、OCC `version`、`DeleteSessions` 极性改名 `keep_current` → `except_current`、`SignIn` 响应 `account` → `CreateSession.user`） | `keep_current`（保留当前会话）改名为 `except_current`（排除当前会话）虽语义接近但取反方向相反，若 codemod 只按字符串替换键名而不翻转布尔值（`!keep_current`）会导致“想保留当前会话结果踢掉当前会话”；`CreateDocument` `id→document_id` 示例本身就是错的（源字段已是 `document_id`） | 输出机器可读的全局 `field_renames` 表（区分纯改名与需要值转换的 `keep_current → except_current = !keep_current` 极性转换），剔除 `CreateDocument id→document_id` 错误示例；codemod 对不能安全自动转换的极性/结构变更显式列出人工检查清单 |
| M-16 | **`allowPrivilegedGrant`（Q-24）文案内部矛盾且 `keys` 是共享角色不是单 Key 私有角色**（R1 L-01；`internal/app/server/databases.go:55-57` `allowPrivilegedGrant` 只看 `HasRole("keys")`；`validator.go` API Key 的 Roles 为 `keys` + `key:<id>`） | Q-24（`:1263`）推荐列标题写“A（推荐收紧…）或 B”，正文却把“B 默认保留源行为”写在前面，到底默认 A 还是 B 不清；即便选 A 允许授“自身角色（`key:<id>`/`keys`）”，`keys` 也是**同项目所有 API Key 共享的角色**——Key A 把私有文档授给 `keys` 就等于开放给同项目所有 Key B | Q-24 明确单选推荐项（推荐 A 收紧）；若允许 API Key 自授角色，可授集合限定为 `key:<id>`（单 Key 自身标识）与 scopes 对应的非共享角色标签，**不要把共享 `keys` 当作安全自授边界**；跨角色代授仅 `owner/admin` 人类管理凭证。同步明确 `UpdateDocument`/`Upsert` 的 `permissions` 字段与 handler 二次校验链 |
| M-17 | **`sources` 短前缀与 `Path` 参数命名风格在同一资源族内分裂**（`GetProject` `/v1/projects/{id}` vs `CreateInviteCode` `{project_id}`；`GetBucket` `{id}` vs 文件 `{bucket_id}`；`GetCollection`/`UpdateGroup` `{id}` vs 备注 `group_id`） | 同实体参数名在 CRUD 与动作接口间忽而 `id` 忽而 `resource_id`，让 `InstanceTargetID`（固定优先级 `database_id → bucket_id → id`，`registry.go:74-98` 取第一个非空字段）与 `FieldID`/`PathID` 在请求同时含 `database_id` 与集合 `id` 时提取错目标实例 | 在契约生成前定一条统一规则（例如子资源路径统一用语义名 `{project_id}`/`{bucket_id}`/`{group_id}` 并同步建同名字段，顶层资源详情统一 `{id}`），并在 `laneSpec`/`source_field_map` 显式声明每个 RPC 的实例参数绑定字段，不靠字段名优先级猜测 |
| M-18 | **错误用错 HTTP method 访问 `:verb` 自定义动词会被普通 GET 路由吞掉返回 200/业务结果（实测）**（R2 L-01 实测：`GET /v1/projects/abc:export` → 命中 `GetProject` 且 `id="abc:export"`；`GET .../settlements/p1:void` → 命中 `GetSettlement` 且 `period="p1:void"` 返回 HTTP 200；`POST` 未匹配时 grpc-gateway path-length POST→GET fallback 返回 501） | 对 `period`、`provider`、`version` 这类自由字符串参数，调用方用错 HTTP method 不会得到 405 Method Not Allowed，而是把 `:void` 当参数一部分送进查询逻辑；`GET :export` 虽因项目 ID 查不到返回 NotFound 不构成越权，但 API 行为迷惑 | 在网关外层或 `ServeMux` 包装器对已知自定义 verb 后缀在非匹配 HTTP method 上显式返回 **405 Method Not Allowed**（或 CI 明确测试接受并写进 API 指南）；为 CLI/SDK 的每个 RPC 方法写死生成 HTTP method 常量，禁止手拼 |
| M-19 | **CLI/SDK 运维端点与后台 admin 的 `pglock`/Proxy 细节**（R5 M-06：`:import`/`:export` 公网链路多了一层 nginx/ingress/Caddy，反代默认 `proxy_read_timeout` 60s 与 body buffering 会截断 GB 级 NDJSON 流；Dokploy 线上若有平台侧存储的 compose 副本，仓内 compose 改了也不一定生效） | 仓内改完代码与仓内 yml，线上 Dokploy/nginx 仍按默认 60s 掐断导入导出流，且导入已进入非原子 DROP 后阶段 → 数据残缺 | §6.3.2 与部署清单显式列出反代（Dokploy Traefik/Nginx、K8s Ingress annotations）对 `:export`/`:import` 关闭请求体缓冲、放宽 read/send timeout 的配置片段，并把部署配置核对列为阶段 4 验收步骤；配合 B-09 staging 原子切换消除断流毁数 |
| M-20 | **生产文档/代码中遗留的 `pgdriver.NewListener` 事实与 F-20 `contrib/pgnotify` 选型细节**（R4 F-20；`pgdriver@v1.3.0/listener.go:57,225` 已导出 `NewListener` 和 `ReceiveTimeout`，提案称“未导出”失实；当前生产代码并未使用 LISTEN/NOTIFY，仅测试文件 `outbox_seq_test.go:84` 用了） | 按 F-20 字面找 `Conn.ReceiveTimeout` 找不到（它在 `*pgdriver.Listener` 上）；且若直接包 `pgdriver.NewListener(db)`，其内部 `checkConn` 会先自动重连并重 LISTEN 完毕才向 `ReceiveTimeout` 返回错误——外层的“断线触发 `Resync`”回调时机倒置在重连之后，且重连期间未重跑快照游标 Resync 存在丢唤醒窗口；`Close()` 第二次调用返回非 nil `errListenerClosed`；连接器 `WithReadTimeout(60s)`（`clients/database.go:99`）可能影响长阻塞 LISTEN；F-20 预估净减 150~220 行主要是替代**未来新增代码**而非现有代码（收益口径虚高） | F-20 二选一并写清（推荐 **方案 B**：用 `pgdriver.NewConnector(...)` 自建专用物理连接执行 `LISTEN` → 初始游标快照 Resync → 循环 `ReceiveTimeout(ctx, 30s)` 定期醒来查 `ctx.Done()`，才能真正保证“先 LISTEN 再快照 Resync 零丢窗口”）；`Close()` 用 `sync.Once` 并忽略重复关闭错误；若选方案 A（包 `pgdriver.Listener`）则 `Resync` 定义为启动/溢出/空闲心跳触发的周期性补偿拉取；修正“pgdriver 未导出”措辞并把净减行数收益改为按实际替换代码计 |

---

## 5. 框架下沉提案 F-01~F-20 逐项裁决（对照 `grpcapi` v0.6.0 与 `igniti` 真实源码）

主代理采纳 R4 对 20 项提案的基础裁决框架（6 项维持可行 / 12 项需修改后可行 / 1 项当前 IR 下不可行 / 1 项重复造轮子移出），并并入 R1/R2/R3 交叉发现补充到各行的“必须修正点”中。

| 编号 | 提案 | 裁决 | 关键源码证据 | 必须修正点（照现文写会出事的地方） |
|---|---|---|---|---|
| **F-01** | `MethodSpec.metadata` 与 Manifest 透传（P0） | **修改后可行** | `policy.proto:35-50`（field 9 空闲）；`policy/spec.go:195`（`Operation.Metadata` **已存在**）；`policy/provider.go:21-28`（`policy.MethodSpec` 无 `Metadata`）；`build.go:332-348`（只从 `preset` 写 Metadata）；`server/registration.go:157-165`（ExtraRoute 已占 `method`/`path` 键）；`release.yml`（无 `buf push`） | ① 不要写“给 `Operation` 增加 Metadata”（字段已存在，照写编译错）；真正要加的是 `policy.MethodSpec.Metadata` 并在 `build.go` 把 `ms.Metadata` **并入**已有 map（保留键 `preset`/`method`/`path` 冲突显式报错或加 `x-` 前缀约定）；`protopolicy` 透传。② `protopolicy.go:104` 默认拒绝未知字段字节——顺序必须是 `genproto/v0.6.0` tag → `grpcapi v0.7.0` 代码支持 → Torchwood 同 PR 升 `go.mod` + BSR `buf.lock`。③ **不能单靠 metadata 是否存在当 `branchDecider` 开关**（见 B-04，显式绑定或 fail-closed 启动断言）。 |
| **F-02** | `policy` DNF `Intersect`/`Union`/`Normalize`（P1） | **当前策略 IR 下技术不可行（提案级 Blocker）** | `policy/spec.go:74-81`：`Forbid []Requirement` 是**顶层全局否决**、`Anonymous` 是全局布尔；`authz/decider.go:91-108` 在进入 `AnyOf` 循环**之前**先 `matchAny(p.Forbid)`；`Requirement` 无取反字段；`build.go:393-405` `andPolicy` 对 `AnyOf` 实际做的是 `append`（OR 并集） | ① **代数越权实证（推演可构造反例）**：`P1 = {AnyOf:[[A]], Forbid:[F1]}` 表示 `(A ∧ ¬F1)`，`P2 = {AnyOf:[[B]], Forbid:[F2]}` 表示 `(B ∧ ¬F2)`。真实并集 `(A∧¬F1) ∨ (B∧¬F2)` 无法用一个全局 `Forbid` 表达：合并成 `{AnyOf:[[A],[B]], Forbid:[F1,F2]}` 得到的是 `(A∨B)∧¬F1∧¬F2`（误拒合法分支）；若忽略或并集 Forbid 则错误放行 `(A∧F2)` 用户 → **授权放大/越权**。`Intersect` 同理无法合并不同 `Forbid`；`Anonymous:true` 与非匿名策略的混合也无法用一个 `Anonymous` 布尔表达。② 签名 `Union(...) Policy` 无 `error` 返回值，却要求“超 256 组报错”——只能 panic（运行期可被恶意输入打挂）或静默截断（直接丢权限分支）。③ 一边批评 `andPolicy` 注释误导一边冻结其“AnyOf 拼接=OR 放宽”行为，与同名 `Intersect`（严格 AND 笛卡尔积）在同一包语义相反。<br>**修正**：本批**移出或只做严格受限子集**：`Union` 仅允许 `Forbid` 与 `Anonymous` 完全相同的策略合并（此时 `(A∧¬F)∨(B∧¬F)=(A∨B)∧¬F` 成立），否则返回 error；签名一律改 `(Policy, error)`，超限显式返回 error；`andPolicy` 更正注释为“`Require`/`Forbid` 取交集、`AnyOf` 取并集”并单独核查 `inherit_default` 安全性（Torchwood 已禁用 `inherit_default`）。 |
| **F-03** | `ExtraRoute` 规则闭环 + `Metadata`/`Middleware` + 反向守卫（P0） | **修改后可行（对 Torchwood 直接收益需重定位）** | Torchwood `grpc.go:154` `DisableHTTP: true`；`grpcapi/server/server.go:181`（`DisableHTTP` 与 `ExtraRoutes` 互斥）、`:289`（`cfg.Policy != nil` 时 `server.New` **跳过 `buildPolicy`/`Rules`**）、`:518-528`（框架对 `ExtraRoute` **已自动包 `authn.HTTPMiddleware` 和 `authz.HTTPMiddleware`**）；Torchwood 15 条裸路由全走 gateway `mux.HandlePath` | ① F-03 改的 `server.ExtraRoute` 对 Torchwood 当前 `HandlePath` 裸路由**一条都不生效**——Torchwood 侧守卫必须在自己包装 `mux.HandlePath` 注册时同步收集 `RouteInfo` 并调 `guard` 纯函数，不要为了用 F-03 把网关迁进 `ExtraRoute`。② 若用户同时传 `cfg.Policy` 和 `PolicyOptions.Rules`，`server.New` 不跑 Rules——明确 Rules 由 `policy.Build` 负责时框架不重复跑，避免双跑。③ `ExtraRoute.Middleware` 必须写明在框架已自动包的 `authn`/`authz` **之外还是之内**——`authz/http.go:37` 明确警告不要套两层 `authz`（双重 `OnDecision` 审计、限流/计量翻倍）。④ 反向守卫拆出返回 `error` 的 `CheckRouteTable` 纯函数并豁免内建 `/healthz`/`/readyz`（见 H-19），裸路由集合动态计数。 |
| **F-04** | `authn` `ContextEnricher` 与结构化失败事件 | **维持原提案可行** | `authn/interceptor.go:92,114,150,190`（现 `Enricher` 在 `principal.With` **之前**原地改 `*Principal` 改不了 ctx） | 放在 `principal.With` 之后、handler 之前覆盖 Unary/Stream/HTTP；`ContextEnricher` 返回 error 一律 fail-closed（已认证但富化失败不应匿名降级），`FailureEvent` 加 `Stage: "context_enrich"` 区分认证失败与富化失败。 |
| **F-05** | `authz` 公开单谓词 `Match` 与合成策略 `Check` | **维持原提案可行** | `authz/decider.go:38,66,111,167`（`matchRequirement` 与 `Decide` 已存在） | 写死签名 `Match(ctx, req authz.Request, r policy.Requirement) (bool, error)` 直接复用 `matchRequirement`（避免表内“nil Principal 短路 false”与 `Decide` 对匿名策略 nil Principal 可放行的语义分叉）；`Check` 克隆 `req` 替换 `Policy` 后调 `Decide` 并保留 `Principal`/`Request`/`Metadata`。 |
| **F-06** | `scope` HTTP `FieldID`/`CombineID`/`Token` | **修改后可行** | `policy/scope/resource.go:239`（现 `FieldID` 找不到参数返回 `error` 非空）、`:263-271`（`PathID` 读 `r.PathValue`）、`:144`（`Token` 受 `isOp` 只认 `read/write/admin` 限制） | ① 现 `FieldID` 缺失时返回非 nil error，与 `CombineID`“遇错短路、空串才下一个”**直接冲突**——改为“缺失返回 `"", nil`、解析非法才返回 error”（或 `CombineID` 对 `ErrNotFound` 哨兵继续、其他 error 短路，全部候选为空时统一返回 not-found）。② `HandlePath` 下 `r.PathValue` 为空——由 Torchwood 在 `HandlePath` wrapper 里用 `pathParams` 先调 `r.SetPathValue` 桥接（推荐）或给 `FieldID` 注入 `PathParam` 函数钩子；裸路由模板参数键名统一 snake_case（见 B-03）。③ Torchwood `InstanceTargetID` 是自定义提取器，需同步改它支持 HTTP（F-06 不会自动修好它）。④ `Token` 注明只支持 `read/write/admin` 或解除 `isOp` 白名单限制。 |
| **F-07** | `ClientInfoInterceptor.HTTP()` | **维持原提案可行** | `interceptor/trusted_proxy.go:68-78,120`（`ResolveClientIP` 现成） | 用 `contextx.WithClientInfo` 写入 `r.WithContext`；重写 `X-Forwarded-For` 时**同步覆写或删除 `X-Real-IP`**（防下游读 `X-Real-IP` 拿到伪造值）。 |
| **F-08** | `authz` `Obligations` 写入下游 ctx | **修改后可行（缩小范围）** | `authz/interceptor.go:202,208`（`authzStream` 只覆写 `RecvMsg` 未覆写 `Context()`，整流共享一个实例） | 本批只做 Unary + HTTP + StreamOpen 连接级 obligations；**PerMessage obligations 不要写回共享 `Context()`**（TOCTOU 竞态），留在 Torchwood 现有 fieldguard 内显式调 `Decide` 拿 `Decision`；确保不与 `ExtraRoute` 自动包的 `authz.HTTPMiddleware` 叠两层。 |
| **F-09** | `csrf.Config.ErrorWriter` | **移出 Torchwood 本批关键路径（可独立小 PR 提前做）** | `csrf/csrf.go:19-40,98,103,108`；Torchwood `grpc.go:161` `AllowNoCSRF: true` 且未 import `csrf` | 框架改动本身约 30 行纯增量、无兼容问题；但 Torchwood 当前没接 CSRF，所以“净减 40~80 行”对 Torchwood 本批是虚收益。注意：**若 H-13 的 CLI 统一错误体方案依赖它输出 JSON，则必须在 Torchwood 网关/中间件错误链中保证非 2xx 响应体统一格式（不一定非要通过 `csrf` 包实现）**，把 H-13 要求的错误体归一作为阶段 1 本仓必做项。 |
| **F-10** | `openapi` 保真与 `SecurityMapper`（P1，§6.2 强依赖） | **修改后可行（规格需大补）** | `openapi/openapi.go:113-124`（`Schema` 无 `Required`/`OneOf`）、`:453-461`（`pathVars` 漏 `{x}:verb`）、`:508-518`（query 文档失实）；实测 15 个 operation 缺 path 参数 | 按 H-07 全部修正点执行：补 `pathVars` 含 verb 扫描、`Schema.Required`、`oneOf+required`（去掉不适用于 protojson 的 `Discriminator`）、`SecurityMapper` 收含完整 `policy.Policy` 的上下文（支持返回 error）、`UseProtoNames:true` 全链路 `fd.Name()`、`Int64AsString` 含 `uint64`、query schema 按真实网关解析对齐（或复杂查询走 POST）、显式传入 15+ 条裸路由 `Source:"extra"` `RouteInfo`；预算上调并加严格 OAS 3.0.3 validator 门禁。**F-10 修好前不能下线 `.swagger.json`。** |
| **F-11** | `openapi` `FilterDocument`/`Summarize`/`OperationInputSchema`（P2） | **修改后可行（拆分通用层与 LLM 适配层，优先级需与排期一致）** | `openapi.go`；`policy/spec.go:79`（DNF `AnyOf`） | ① `Summarize` 去掉单数 `scope_required` 改 `scopes_any_of`；第 2 层默认只按 tags/method/path 过滤，权限提示仅作非约束性标注（见 H-20）。② `OperationInputSchema` 改输出与 F-13 入参一致的**扁平 Schema**（见 H-17）。③ `FilterDocument`（纯 `$ref` 剪枝）放通用库；oneof 工具变体拆分与递归 `Filter` 限深内联放 Torchwood well-known adapter。④ 标 P2 却被 §6.2.1/§6.2.2 强依赖——要么提为 P1 同步交付，要么 §6.2 本批不上线。 |
| **F-12** | `protoc-gen-grpcapi` 聚合/`scope`/`Clients` | **修改后可行** | `cmd/protoc-gen-grpcapi/main.go:25,32,66,76-115`（无条件生成 `New*Registration` 并 import `grpcapi/server`；未设 `ParamFunc`）；`torchwood/genproto/go.mod`（不 require 根模块）；`provides.go:58-59`（`apiOfPackage` 按旧前缀） | ① 增加 `registration=false` / 纯聚合模式，避免往 `genproto`/`sdk/go` 生成依赖 `grpcapi/server` 的代码；`clients_file` 只 import pb stub 与 `google.golang.org/grpc`。② 补 `ParamFunc: flags.Set`。③ 输出到不同目录时在 `buf.gen.yaml` 用独立 plugin 条目 + `paths=source_relative` 防止同文件重复生成或落嵌套目录（R2 实测漏配 `paths` 生成了 `gen/github.com/...` 嵌套目录导致 24 个 undefined 编译错）。④ `mise.toml` 加 `test:genproto` 并挂门禁。⑤ `apiOfPackage` 改为文件级 `(grpcapi.v1.api)` option 或显式 service 映射（防统一包全落 `"default"`）。⑥ scope 从 descriptor option `E_Method` 静态读取（不是 Go AST），`preset` 展开后的 scope 由 Torchwood `policy.Build` 导出比对；`scope_json_file` 序列化为排序 `[]string`；注意本地 `go run` 版本戳 `"dev"` 影响生成物 `git diff` 稳定性。 |
| **F-13** | `protoc-gen-grpcapi-ts` | **修改后可行** | JSON HTTP 分布：GET 72 / POST 63 / DELETE 24 / PATCH 17 / PUT 7，26 种 `:verb`；源有 `body:"query"` 与 5 个 `additional_bindings` | ① 护栏改白名单：`body:"*"` 与受限 `body:""`（顶层标量/repeated 标量/enum）支持生成（配 10 个黄金 query 编码测试向量对拍真实网关），仅复杂子消息 `body` 报错并打印跳过数；`body:"query"`（`ListDocuments`）与 B-10/H-08 确定的复杂查询 POST 方案对齐，别一刀切砍掉业务入口。② 入参 `req` 明确为扁平 `types_gen.ts` 消息类型，生成代码内部剥离 path 字段拼 URL（只对 `{}` 值 `encodeURIComponent`，冒号动词留在模板常量里），剩余字段进 query（`body:"*"` 时进 body）。③ `oneof` 用交叉扁平类型 `CommonFields & (...)` 排除 `optional` 合成 oneof。④ 修正 4,500~6,000 行净减口径（扣除 Console 3,417 行接入适配、`http.ts` `AuthMode`/refresh 适配与裸 HTTP 手写 helper，见 H-17）。 |
| **F-14** | `testkit/authzmatrix`（P2） | **维持原提案可行** | `guard/route.go:32`、`guard/matrix.go:33` | 纯函数测试辅助（接收 `*testing.T` 或最小自定义非 `testing.TB` 接口，避开 `private()` 限制），不阻塞 P0/P1；`BranchCase` 工厂最小三元组 `(req authz.Request, wantAllow bool, label string)` 即可。 |
| **F-15** | `ratelimit` 多桶 `Buckets`/`RequestKey`（P2） | **移出本批（重复造轮子、零收益）** | `ratelimit/ratelimit.go:4-6`（自述内存参考实现，多副本不准）；终稿 §3.5（`:275`）自写“生产用 Redis 限流不换 ratelimit”，预估净减 0~50 行 | 从本批 20 项收敛清单中剔除（20 项 → **19 项或再剔除 F-02/F-09 后更少**），避免给一个生产不用的内存实现加复杂路由与并发测试面。 |
| **F-16** | `schedule` `WithObserver`/`WithInitialDelay` | **维持原提案可行（附实现护栏）** | `contrib/schedule/schedule.go:60,63,67,74`（`WithExclusive` 等已是 `v0.1.0` 现成 `TaskOption`）；`:342-346`（每轮新起 goroutine）、`:358-362`（recover 位置） | ① `Observer` 回调必须在 `execute` 的 recover 保护内或自身 `defer recover()` 调用——`:343` 外层 goroutine 无 recover，observer panic 会直接打崩整个进程！② Outcome 枚举对齐源码 `:366-396` 实际分支（ctx 取消、锁错误、锁占用跳过、overlap 跳过、panic、普通 error、成功）。③ `WithInitialDelay` 与 `WithImmediate` 互斥在 `Add` 报错合理。④ Torchwood 16 个任务默认全部强制带 `WithExclusive()`（见 H-15）。 |
| **F-17** | `contrib/pglock`（P1） | **修改后可行（明确 session 锁无 TTL）** | `contrib/cluster/cluster.go:28-41,239-257`（`Elector` 期望 TTL+`Renew` 租约语义）；`Conn.Raw` 返回 `driver.ErrBadConn` 丢物理连接实测有效 | ① 明确文档写“**基于 session 存活而非服务端时间 TTL 的互斥**”（PG advisory lock 不会因停止 Renew 自动释放）；`Renew(ctx)` 必须在同一钉住的 `*sql.Conn` 上 `SELECT 1` 探活，失败立即 `Raw` 返回 `driver.ErrBadConn` 弃连接并触发重新竞选（忽略随后的 `sql.ErrConnDone`）。② `TryLock` 用非阻塞 `pg_try_advisory_lock` + 外层退避，`Acquire` 非阻塞语义与 `cluster.Elector` 约定对齐。③ README 与接入处写明持锁占用池连接预算；仅非幂等单例任务使用（CAS 领取类任务不要加全局锁，见 H-15）；`contrib/pglock/v0.1.0` 发版必须早于 Torchwood 周期任务迁移 PR，并用干净 `GOMODCACHE` 跑 `GOWORK=off go test` 验证（见 H-18）。 |
| **F-18** | `builtin/health` `Tracker`（P1） | **修改后可行** | `contrib/builtin/health/health.go:58`（`Health.Add` 现成）；`clock` 与 `health` 同属 `contrib/builtin` module（共用 tag `contrib/builtin/v0.2.2`） | 单个 `maxAge` 注册整个 Tracker 无法同时监控 10s 心跳任务与 10m 清理任务——改为**按任务注册** `RegisterTask(h, taskName, maxAge)`（默认 `3×interval + taskTimeout`），首 Beat 宽限起点取 `max(创建时刻, 计划首跑时刻)`；只挂独立 `workerHealth` 或运维/liveness 端点，**禁止挂进前台 API Pod 的 readiness**。 |
| **F-19** | `builtin/ordered` 死锁修复 | **维持原提案可行** | `contrib/builtin/ordered/ordered.go:45,91-95,132-138`（子 unit 失败不 cancel 兄弟 + `collect` 裸 `<-ch` 不等 ctx → 外层永远收不到退出 result 永不 cancelWork 的真实死锁） | 用内部 `runCtx, cancel` 派生、子 unit 提前失败先 `cancel()`、`collect` 用 `select { case err := <-ch: ...; case <-ctx.Done(): }` 修复正确；删掉不存在的 `NewWithBudgets` 字样；确认 `results` channel 缓冲 `>= len(units)` 防提前返回后子 goroutine 写阻塞泄漏。可与 F-18 共用 `contrib/builtin` 一个 tag 发版。 |
| **F-20** | `contrib/pgnotify`（P1） | **修改后可行（修正失实前提与重连顺序）** | `pgdriver@v1.3.0/listener.go:57,110-146,225,253,298`（已导出 `NewListener`/`ReceiveTimeout`/`Channel`；内部自动重连重 LISTEN；`Close` 非幂等）；Torchwood 生产现未使用 LISTEN/NOTIFY | 按 M-20 修正：明确选方案 B（自建 `pgdriver.NewConnector` 专用连接保证“先 LISTEN → 快照 Resync → ReceiveTimeout(30s)”顺序）或方案 A（包 `pgdriver.Listener` 并把 Resync 定义为周期补偿拉取）；`Close()` 幂等吞 `errListenerClosed`；测 `WithReadTimeout(60s)` 对阻塞读取的影响；修正净减行数口径（当前生产未用 LISTEN/NOTIFY，净减主要来自新 Fanout/Realtime 唤醒代码）。 |

**下沉后框架侧实际建议本批做的收敛清单**：把 F-15 移出、F-02 移出（或改成只支持同 `Forbid`/`Anonymous` 的安全 `Union` 并返回 error）、F-09 不阻塞关键路径；F-01 与 F-03/F-10/F-12/F-13 按上表修正规格后再发版。**igniti core 零改动**的结论经攻击依然成立（改动都可在 `contrib/builtin`、`contrib/schedule`、新 contrib 独立 module 内完成）。

---

## 6. 对 §8 拍板清单（Q-01 ~ Q-27）的逐项影响

> 用户原计划是详细评审并拍板 Q 项。下表告诉用户：**哪些现在可以直接拍，哪些要等修完对应 Blocker/High 或修改推荐口径后再拍**。注意终稿编号在组 A/B 间跳号（组 A 15 项、组 B 12 项，共 27 项），下表按编号排序全部列出。

| Q 编号 | 议题 | 本次裁决 | 说明 / 需要先修的点 |
|---|---|---|---|
| **Q-01** | 合并接口 `laneSpec` 防越权 | **方向采纳，但必须扩充定义后再拍** | 现三元组（字段白名单 + Command 映射 + 响应投影）不足以防路径 IDOR（B-02）。升级为四元组：**laneSelector + 目标主体归属绑定（user lane 强制 `id==本人`，非本人显式 ID 403）+ 字段白名单 + 明确源用例映射**；覆盖 `GetUser`/`ListSessions`/`DeleteSessions`/`ListUserLogs`/`GetAdmin`/`CancelSubscription`/`IngestEvents`/`CreateDocument` 等 |
| **Q-02** | `StartChallenge` 外层 anonymous + 本地 `branchDecider` | **方向可行，修 B-04 后拍** | 机制本身可行（`Decide` 按传入 `req.Operation.Policy` 求值）；但必须：显式方法绑定或 fail-closed 启动断言（不能只靠 `metadata` 隐式开关）、未识别 `purpose` 一律拒绝不回落 anonymous、在 JSON 落结构化 `branch_policies`、审计按分支子策略是否匿名判断 |
| **Q-03** | 2 处【能力补齐】误标 | **可按推荐 B 拍，但需清洗 JSON** | B（不引入超源 265 新能力、更正误标）与源码核实一致；但 JSON `DeleteBoard` `change_note` 仍带 `【能力补齐】`，且 `UpdateGroup` 还残留源不存在的 `name` 更新能力——拍 B 时必须同步删掉 `UpdateGroup.name` 与误标字符串（见 B-10） |
| **Q-04** | 换邮箱发起入口归口（推荐 B：收进 `StartChallenge`） | **B 本身合理，但依赖 Q-17/B-01 与 B-10 同步落地** | 选 B 后 `StartChallenge` 需登录分支变为 3 个（若采纳 H-10 把 OAuth 两个分支从 `StartChallenge` 移回裸 302 端点，`StartChallenge` 反而只剩 `email_verify` + `email_change` 等少数非匿名分支，外层匿名 + 分支守卫更好审）。必须同步把第 8 分支 `email_change` 写进 JSON `branch_policies`/`request_notes`，并确认 `UpdateUser` 移除 `url` 后换邮箱全流程（发起带 `new_email`/`url` → `CompleteChallenge(email_change_confirm)`）字段完整 |
| **Q-05** | `prefs`/`labels` Patch 规则 | **可按推荐拍（注意与 `GetGroup`/`User` 字段核对）** | `prefs` RFC 7386 递归 merge + `replace_prefs` 显式全量、`labels` 移出通用自助 map（自助 403、管理整体覆写）安全边界清晰。需同步在 JSON 里把 `UpdateUser`/`UpdatePrefs` 合并后的 `prefs` 与 `replace_prefs` 字段写准，并解决 `Group` proto 是否新增 `prefs` 字段的不一致（H-09） |
| **Q-06** | 保留 `AssetDef` 名称 | **可按推荐 A 直接拍** | 用户全称规范只针对 `Runtime Variables`；`AssetDef` 保留不扩大战果合理，未发现反例 |
| **Q-07** | `ApplySchemaChanges` 属性/索引分治禁混批 | **大方向可按 A+ 拍，但 CIC 与 `delete_index` 规则必须按 B-08 重写后实施** | “属性纯批单事务、索引纯批在线并发、禁混批”的方向正确（避免 CIC 在事务内报 `25001` 或事务内普通索引锁表）。但拍板描述里需同步改掉：① `Index` 不加 `status` 就必须保证公开 `GetCollection` 只输出 `active`（否则 Runbook skip）；② `delete_index` 用 `DROP INDEX CONCURRENTLY`；③ CIC 去 `IF NOT EXISTS` + `indisvalid` 核验；④ `Index` 批非全或无，文案和 `request_notes` 删掉“失败全回滚”；⑤ 补 proto CEL 禁混批与 `oneof required` |
| **Q-08** | Runtime Variables 版本 `action` 新增 `PUBLISH` | **可按推荐 A 直接拍** | DB 列无 CHECK 的 TEXT，代码保留旧 action 解析兼容，无破坏性冲突。若选 `PublishRuntimeVariableSet` 一次 bump 一个 revision，需在 H-09 的版本历史语义里写明 |
| **Q-09** | `PublishRuntimeVariableSet` `replace_all` 模式 | **可按推荐受限 A 拍** | `replace_all=false` 默认增量 + `replace_all=true` 强制 `base_revision` CAS + 空集 `confirm_clear=true` 护栏合理。需确认请求 proto 里把 `upsert[]`/`delete_keys[]`/`replace_all`/`base_revision`/`confirm_clear` 结构化写入 JSON（当前 JSON notes 未列全） |
| **Q-10** | OAuth 发起/回调保留裸 HTTP 302 路由 | **强烈推荐按 A 拍，并按 H-10 清理 JSON 冲突项** | 浏览器 302 与 `SameSite=Lax` nonce cookie 实测机制支持 Q-10 选 A；JSON 的 `StartChallenge` `oauth_authorize`/`oauth_link_authorize` 分支与 Q-10 冲突且跨站 fetch 会丢 cookie——拍 A 时应明确：**发起与回调都走裸 302**（含 link 发起补裸 302 路由），从 `StartChallenge` 删除这两个 purpose，并把裸路由清单写进 JSON |
| **Q-11** | OpenAPI `label` 用 Service 短名作 tag | **可按推荐 A 拍（以 F-10 修复为前置门禁）** | 用 Service 短名替代 `PUBLIC/END_USER/SERVER` 四标签作分组 tag 合理；注意把 `label` 写进 JSON 每项 `method_spec_text`（B-05），`security` 靠修好的 F-10 `SecurityMapper` 保证与真实 DNF policy 一致 |
| **Q-12** | SDK 不做旧名双 facade，给 helpers + codemod | **可按推荐 B 拍（需补全 codemod 与先修 `sdk/go` 发布）** | 内测阶段选 B 合理；但 codemod 必须补全更名与极性转换表（M-15，去掉错误的 `CreateDocument id→document_id` 示例），且对外发布 `sdk/go` 前必须先修 H-18 的全零伪版本 + committed `replace` 问题，否则 `go get` 装不上 |
| **Q-13** | 保留独立 `Webhooks.GetDelivery` | **可按推荐 B 直接拍** | 拆回 #8 与独立 `GetDelivery` 合理（`ListDeliveries` 只返回列表）；需同步清掉 JSON `ListDeliveries.request_notes` 残留的 `delivery_id` 单查（B-10） |
| **Q-14** | 废止 175 硬指标，确认 24 Service / 183 RPC | **可确认“不设 175 指标、以拆回后信任根矩阵为准”；183 数字建议待 B-10/H-09 字段映射定稿后再最终锁定** | 265 源 → 183 的映射计数和拆回理由经攻击成立；但 H-09 有若干合并（如 `GetRuntimeVariableSet` 4 合 1、`GetSubscription` 合并、`GetAdmin` 硬塞 `{id}`）本身在合并时就造成了能力丢失。若对这几组选择“拆回/保留独立轻量读接口”（如保留按 `plan_code` 查当前订阅或 RV 单键读），目标 RPC 数可能从 183 微调为 184~186——**建议 Q-14 的原则（不设 175 死指标、业务完整优先）先拍，具体 RPC 数允许随字段映射修正微调并重新生成 JSON** |
| **Q-15** | 废 `View()` 五档与硬编码包前缀 | **方向可按 A 拍，删去 `Rules` 运行期断言表述并补 `VocabularyFromPolicies` 重写** | 废 `View()`/`Views()` 方向正确（外层 policy DNF 已足够）；但必须按 H-02 删掉“写进 `Rules` 做运行期归属断言”的错误说法、写死 `TenantContext` 非 admin 禁覆盖规则；按 B-05 重写 `VocabularyFromPolicies` 不再调 `Views()`（防 API Key 创建全 400）；精确处理 `policy_tree.go` 文件退役清单（M-07）；Scope 迁移 SQL 按 M-06 精确正则避免破坏实例 scope |
| **Q-16** | 非 nil Principal 一律走 `finalizePrincipal`；无效凭证不降级；多 cookie 消歧 | **方向可按 A 拍，但必须把 M-05 的认证自证例外写进推荐要点** | 统一 `finalizePrincipal`（含 admin `ValidateAdminProjectAccess`）与补 `WithAPIKeyFailThrottle` 都是正确修复；只需把“无效凭证 401 / `/v1/auth/*` 多 cookie 401”加上明确例外（SignIn/Refresh/SignOut/认证 challenge 忽略过期旧 cookie 防止锁死），且裸 Storage 下载按 B-03 走自己的分层规则 |
| **Q-17** | `UpdateUserPassword` 唯一改密入口，`UpdateUser` 剥离密码/直改 email | **暂缓拍板：先修 B-01，修正后再拍 A** | “唯一改密入口”的收敛目标本身是好的，但当前推荐要点描述（“本人必填 `old_password` 并注明撤销会话”）与 JSON policy、源 `UpdateUserPassword` 字段/use-case 完全脱节。必须先把 `UpdateUserPassword` 改成真正支持 `user` lane（验 `old_password`、绑定本人）+ 管理 lane（免旧密码、明确是否撤全部会话）后，再确认 Q-17 选 A |
| **Q-18** | 排行榜可见性忠于源（不借合并放宽） | **可按推荐 A 直接拍** | `ListTop` 保持源策略、`GetEntry` 普通用户只能查自己（`me`/本人 `subject_id`）查他人需源管理策略，符合“业务不偷偷放宽也不偷偷收紧”。需把 `"me"` 解析与本人校验写进 `GetEntry` 的 `laneSpec`（H-09/B-02） |
| **Q-19** | 用户组可见性与成员邮箱暴露 | **需用户拍 A 还是 B，但一旦选定必须清洗 JSON** | 这是真正需要产品决策的隐私/发现性权衡（源行为是登录用户可看全项目组列表与成员，但含管理 `prefs`/email）。选 A 则保留源可见性并在 user lane 响应投影剔除 `prefs`/`email`；选 B 则收紧为群成员/本人可读——两者都可行，但 JSON `ListGroups.request_notes` 当前按 B 写而 Q-19 推荐列写 A/B 并列，**拍完后以拍板选项重写 JSON 消除矛盾**，并在 changelog 标明若选 B 对原“组发现”调用方的行为变化 |
| **Q-20** | 拦截器链序前移 Authz + 审计白名单 | **Authz 前移方向可拍；链序参数与审计口径须修正后确认** | `Authz` 前移到 `Audit`/`Usage` 之前避免未授权请求计量/双写审计是对的；但：① 链序需与 `grpcapi` `chain.go` Order 常量同步改（M-04），`Validate` 位置与 `DefaultChainOptions.Last` 对齐；② 审计准入按 §4.3.3 写的“非匿名成功写”会丢登录/改密成功审计（M-03）——拍板要点统一改为“**默认不记成功读；记全部成功写（含匿名认证写）与全部失败；敏感读显式标 `audit: always`**” |
| **Q-21** | 裸 HTTP 路由纳入 `KindHTTP` 走统一 `Decider` | **方向可按 A 拍，但删除“共享 gRPC policy 指针”和“直接裸包 `authz.HTTPMiddleware`”表述** | 统一进 `policy.Set` 做 `KindHTTP` 覆盖审计是对的；但必须改成本地注册包装器同步登记（非迁 `server.ExtraRoute`）、前置 HTTP Authn + `SetPathValue` 桥接、每条裸路由声明**独立的 `KindHTTP` policy**（Storage 下载保留 file token/公开桶判定，见 B-03）、路由集合动态计数不用硬编码 15，并配三类下载凭证端到端测试 |
| **Q-22** | Outbox 管理 RPC 是否开放 HTTP 网关 | **可由用户按运维习惯拍 A 或 B（两者均无阻断缺陷）** | `OutboxService` 两 RPC policy 限定 `admin_role(admin,owner) OR scope(outbox:...)` 精确。开放 HTTP（A）方便浏览器排障；保持 gRPC-only（B）攻击面更小（死信重放属高危操作，考虑到当前 HTTP 网关面与审计面，若选 A 建议叠加审计 `audit: always`）。不强行指定默认 |
| **Q-23** | `tw_authenticator` 持 `tw_system` 成员资格（内测接受风险 vs 拆双池） | **内测可按 A 拍，但前提是把运维裸端点 `:import`/`:export` 的 `RoleSystem` 越权口子堵掉（B-09）** | A 的论据（不拆双连接池省 600~1000 行与保持同事务 `SystemPrincipal` 读回一致性）成立，残余风险（`tw_authenticator` 口令泄漏可 `SET ROLE tw_system`）也已如实写明。但 B-03/B-09 暴露的问题是：在 A 模型下把 `:import`/`:export` 暴露成普通 `projects:write` API Key 可调并内部用 `RoleSystem`——选 A 必须同时执行 B-09 收紧（运维流仅限人类 owner/admin、导入 staging 原子化） |
| **Q-24** | API Key `allowPrivilegedGrant` 是否收紧 | **建议拍 A（收紧代授），但先把 `keys` 共享角色从“自身可授”里剔除并理清文案** | 见 M-16：`keys` 是全项目 Key 共享角色，授予 `keys` 不等于授予自己；推荐要点明确单选 A（API Key 只能授 `key:<id>` 等自身非共享角色，跨角色代授仅人类 `owner/admin`）。若用户看重第三方集成兼容想选 B，也必须明确它允许 Key 任意授 ACE 的安全后果 |
| **Q-25** | 换 `jwt.secret` 时是否做 JWT 双钥验签 | **建议重新权衡推荐项：优先把 `roles_sig` 密钥解耦（H-01）后再决定；若频繁换 JWT 密钥，B（`jwt.previous_secret` 双钥）性价比其实更高** | 终稿选 A 接受滚动互拒（原文已写互拒），内测短窗口可接受的前提是**避开滚动叠加刷新风暴且 `roles_sig` 不再绑在 `jwt.secret` 上**。如果按 H-01 把 `roles_sig` 改成独立密钥后，换 `jwt.secret` 只影响用户 JWT——此时内测仍可接受 A（但部署时需强制全站重新登录而非静默 refresh 循环）；若希望运维换密钥无感则选 B（实现量就是 `jwtparser` 验签加一把 previous key，远小于 `roles_sig` 的 HMAC 轮换复杂度）。无论选哪个，Helm hook 都必须改 `pre-upgrade`（H-01） |
| **Q-26** | `ALTER TYPE` 大表重写软阈值 + 确认护栏 | **可按 A 的方向拍，但 `allow_rewrite=true` 的执行预算需与 45s 超时解耦（M-08）** | 500 万行软阈值 + 未确认返 `FailedPrecondition` 合理；问题在于真确认 `allow_rewrite=true` 后，在 `statement_timeout=45s` 和 60s `ReadTimeout` 下大表依然必超时失败。拍 A 时需补充“确认后走维护窗口专用预算/异步执行通道”一句话 |
| **Q-27** | 双 SDK `event_id` 去重 + TS `last_seq` 本批同步做 | **本批同步做（A）可以拍，但删掉“完全闭环、不丢不重”的过度承诺** | 补 TS `last_seq`/`resync` 与客户端 `event_id` LRU 方向正确（TS `realtime.ts` 确实不发 `last_seq`）。但主代理 Read `internal/infra/realtime/hub.go:256-261` 确认：Hub 去重 map 满（32,768）时**放弃登记新 ID 但仍 `return true` 视为首次**（源码注释自己写明“极端洪峰下重放可能二次扇出，由客户端按 id 去重兜底……v2 设计 at-least-once 语义本就要求客户端去重”）；约 109 ev/s 持续 5 分钟就会触发；客户端 1 万 LRU 在重放交错 >1 万事件时同样会淘汰。所以正确口径是：**WS 实时推送明确为 at-least-once，客户端以幂等 reducer/文档版本兜底，去重 LRU 只是削峰优化不是不丢不重保证**；并明确 TS `realtime.ts` 补丁具体落在阶段 2 还是阶段 4（不要服务端先放大重放窗、SDK 后补去重） |

---

## 7. 主代理交叉复核与勘误记录（保证本报告可审计、不放大误报）

为了不让“对抗审查”变成单方面堆料，以下是我对子代理提交内容做的独立复核与修正记录。凡未列在此处的子代理关键证据，凡涉及 Blocker/High 的均已由我抽查源码或阅读原始运行日志核实：

1. **CEL 测试日志过期，但子代理结论经主代理重跑证明完全正确**：R2 的 `celtest.log` 是较早一版测试二进制留下的输出（其中 `IS_NULL` 标签与 `main.go` 代码对不上，且少了 `EQUAL` 用例），R2 正文写的是改完 `main.go` 后的结果但未重跑落盘。我亲自在 `Temp/adv_contract_work/gowork` 重跑 `go run ./celtest`（输出存 `Temp/celtest_rerun_main.log`），结果与 R2 正文**完全一致**：`IS_NULL`（`Op=12`）带非空 values `err=<nil>`、`EQUAL`（`Op=1`）零 values `err=<nil>`、`op=150` 被当 `NOT` 分支 `err=<nil>`、300 层嵌套 `NOT` `err=<nil>`。该发现保留在 M-14 且升级标注为【主代理重跑实测】。
2. **`policycheck.log` 的 `mismatches=25` 与 R1 的“173/183 exact”不是真实冲突**：主代理核对两份脚本与 `dnfcmp.log`——`25` 是 `require{...}` 与 `any_of{require{...}}` 单组表示、`match` 默认值（`permission` 默认 `MATCH_ALL` vs 源显式 `MATCH_ANY`）未归一化的文本差异；做语义 DNF 归一化后的权威结果是 `exact=176, rvRenameOnly=7, realDiffs=0`（其中 R1 的“173”是把 `StartChallenge` 和 `Get/ListDocuments` 匿名也另作归类计数）。本文统一采用 `exact=176 + rvRenameOnly=7` 语义 DNF 口径。
3. **Q-25 并未“漏写新旧 JWT 互拒”**：R1 M-09 批评 Q-25 只写旧 JWT 失效漏写新 token 在旧 Pod 401；我 Read `:1264` 原文，Q-25 括号里明确写了“滚动期新旧 Pod 签发的 JWT 互拒”。已在本报告 H-01 第 5 点与 Q-25 行中更正，只保留真正新增的风险（refresh 轮换放大、密钥绑死与 `post-upgrade` 死锁）。
4. **Q-16 原文有“或按明确凭证类型规则处理”的余地**：R5 M-04 把 Q-16 描述为必然锁死过期 cookie 用户；核对 `:1247` 原文，括号里已留有“或按明确凭证类型规则处理”的口子。已修正为“方向可拍，但需把例外规则写实”（M-05），不定罪为设计故意锁死。
5. **CLI FullMethod 常量统计复核**：R5 报告“132 个非测试常量、133 处 `call`”——我第一次用 shell `grep -rho` 管道过滤 `_test` 时因 `-h` 去掉了文件名导致没过滤掉测试文件，改用 Python 仅遍历非测试文件重新统计，确认非测试字面量 FullMethod 恰为 **132 个**，R5 数字准确。`mise.toml` 对 `./cmd/worker` 的 `build`/`wire:worker`/`dev:worker` 引用、`sdk/go/functions` 与 TS `client.ts` 的 `/v1/server/databases/` URL、Runbook 的 camelCase 读取键、FDK `tools.go` 的 FullMethod 绑定，均已由我 Grep 原文确认。
6. **Docker 与文件安全确认**：两名涉及 SQL 实测的子代理（R1、R3）均使用独立命名、独立高端口、`--tmpfs` 的临时 PG 16 容器（`tw-adv-sec-pg`、`tw-adv-pg-data`），测完已 `docker rm -f`；我在汇总前运行 `docker ps` 核对，**无任何残留测试 PG 容器，用户其他既有容器（duckstation、riverstream 等）全部原封未动，未触碰 5432 或项目 `.env` 数据库**。三个 Git 仓库（`torchwood`、`grpcapi`、`igniti`）均未被子代理修改 tracked 文件（子代理 Temp 验证通过 NTFS junction 只读挂载仓库 `internal`/`pkg` 并在 Temp 副本改 `go.mod`）。本次主代理在仓库内新增的**只有**本审查报告与 `docs/design/adversarial-review/` 下的 5 份原始报告存档，未改动 `api-v1-cross-review.md`、`api-v1-target-contract.json` 或任何代码。

---

## 8. 建议的修复顺序与复审门禁（先修设计，再进代码）

### 8.1 四步修复路线（全部在写业务代码前完成）

**Step 1（纯契约与文档重构，0 业务代码改动）**
1. 重写 `api-v1-target-contract.json` 生成器（单一脚本同时产出 JSON 和 Markdown §4.2 表）：
   - 每项补齐机器可读字段：`request_type`、`response_type`（明确 message 全名，解决 `Collection` vs `ApplySchemaChangesResponse`、`Webhook` vs `CreateWebhookResponse` 矛盾）、`body`、`additional_bindings`、`http_method`、`http_path`、完整的 `method_spec` 结构（含 `policy`/`exposure`/`label`/`metadata`）及其 `prototext` 文本、结构化 `request_fields`（字段名/类型/字段号/`optional`/oneof 归属）、`response_fields`（或引用真实源 message 字段子集）、`source_field_map`（每个源字段 → 目标字段路径或显式豁免原因）。
   - 顶层新增 `branch_policies`（`StartChallenge` 用，落 Q-02/Q-04 最终拍板的分支集合）、`bare_http_routes` 完整数组（动态长度，含现有 15 条 + 新 well-known 子路由 + 3 条运维流，逐条声明独立 policy、认证桥接方式与超时/限流规则）、`field_renames` 与 `bool_polarity_renames`（`keep_current → except_current` 取反转换）全局更名表。
   - `sources` 改存完整 proto 全名或补 `source_full_methods`（`/torchwood.server.v1.Service/Method`）；删除全部自由文本 `request_notes` 中的字段定义职责（如需保留人类备注，改名 `doc_comment` 并 CI 禁词扫描拆回禁用字段名）。
2. 处理合并语义缺陷（H-09）：按用户业务习惯修正订阅查询（保留 `plan_code` 或给 `ListSubscriptions` 开 user 本人 lane / 提供 `:current` 查询）、RV 单键读与版本元数据、`declared_scopes`/`value`/`def_id` 等源字段名保留或入全局更名表；把 `GetAdmin` 的权限倒挂修正；确认是否因补拆这 2~3 个合并项而微调 183 总数（Q-14 原则：不设 175 死指标，业务完整优先）。
3. 修订 §4.3/§5/§6/§7/§8 文本：把本报告 §7、§6 列出的 Q 项修正与 F 项修正写回正文，使正文、JSON、Q 拍板三者一致。

**Step 2（硬设计决策修正与重新拍板）**
重点改六块硬算法/边界：
1. **`laneSpec` 四元组**（主体归属绑定 + 字段白名单 + use-case 选择）+ `UpdateUserPassword` 双 lane 用例（B-01/B-02）。
2. **裸 HTTP 与运维流**：独立 `KindHTTP` policy + `HandlePath` `pathParams` → `SetPathValue` + HTTP Authn 双 principal 桥接（B-03）；`:import` staging 原子切换 + `:export/:import/:repair` 禁止普通 `projects:write` API Key 并加并发闸（B-09）；OAuth 全部走裸 302（H-10）。
3. **迁移与集群角色（存量口径已拍板 wipe）**：全局与项目迁移均收敛为 `000001` 纯终态基线，删除全局/项目桥接迁移方案（不写 `000013`/`000030`）及存量 API Key scope 迁移 SQL；按 B-06「wipe 终版落地口径」写清库 SOP（PG 重建 + 旧 pg_dump 仅冷备禁回灌 + Redis Stream/MinIO 孤儿清理 + `tw_authenticator` 密码核对）、集群角色引导剥离至 bootstrap、`MIGRATE_DSN` fail-fast 且禁回落运行 DSN（B-06）。
4. **CIC 与在线 DDL**：去 `IF NOT EXISTS` + 首轮清 INVALID（`DROP INDEX CONCURRENTLY`）+ `pg_index` `indisvalid/indisready/indexdef` 三重核验后标 `active`；`delete_index` 在线 DCIC；`building/failed` 拆独立内部表或公开只投影 `active`（B-08）；CIC 会话显式逐参数 RESET + 失败 `driver.ErrBadConn` 销毁连接（H-06）。
5. **事件链**：正视 `seq` 非提交序——用在途事务地平线或 `event_id` 对账补偿替代纯 `W=2000` 区间回扫承诺；`ListChanges` 重叠续传 + 客户端 `event_id` 幂等；`event_fanout_cursors` 显式 GRANT + `OutboxJanitor` + 游标底线清理 + `last_pruned_seq`（B-07、H-04）；函数物化逐订阅容错不连坐整批（H-05）；明确 WS at-least-once（Q-27 去过度承诺）。
6. **`roles_sig` 加固**：密钥与 `jwt.secret` 解耦、`tw_secrets.not_after`、`exp` 窗口上下限、`pre-upgrade`/`pre-rollback` hook 禁 `post-upgrade`、Job `pg_advisory_xact_lock`（H-01）。

**Step 3（框架下沉规格定稿与多 module 发布链修复）**
- 按 §5 裁决收敛 F 提案：剔除 F-15、F-02（或改为受限安全子集返回 error），F-01/F-03/F-06/F-08/F-10/F-11/F-12/F-13/F-17/F-18/F-20 按修正规格写接口契约（含测试要求），F-09 不阻塞关键路径，F-11 与 §6.2 排期对齐。
- 修复 `grpcapi` 发版链（补 `buf breaking`、CI `buf push` 带同名 tag、根 tag 前 `genproto/` 冻结窗口、CI 去 `replace` 编译测试、两道分名预验/公网验证步骤）。
- **在动 Torchwood API 之前先修 Torchwood 自身 `genproto` / `sdk/go` 的公网发布问题**（去 committed `replace`、抬真实 `genproto` tag 版本、先发 `genproto/vX` 再发 `sdk/go/vY`、CI 全新 `GOMODCACHE` 公网 `go get` 冒烟），并补 `mise` `test:genproto`。

**Step 4（重排 §7 原子批次与真编译/真分发门禁）**
- 把“生成新 proto + 新 handler 注册 + `InvokeJSON`/CLI/Runbook 切新包”收敛到**同一可运行批次**，禁止“客户端先切包、服务端下批才实现”的跨批断档。
- 新 `Filter` 消息不原地改 `shared.v1.Filter`（用新消息名，或同批迁移完旧适配层和 `sdk/go`）。
- 事件链 PG Fanout 切换与 `cmd/worker` 退役解耦顺序（先双二进制兼容 `--role` 部署 → 切消费 → 停旧 Redis Stream 组 → 再删 `cmd/worker` 并同批清 `mise.toml`/`Dockerfile`/`docker/dev`/dokploy/Helm）。
- 把漏排的消费者一次性写进工作包：CLI 132 个 FullMethod/body 迁移与 fake gRPC 分发测试（H-13）、Runbook snake_case 键与 fake 同源序列化 + `create_attribute` 自动复活（H-11/H-12）、FDK（`sdk/go/functions`、TS `functions`）URL 与 `execution` RLS 矩阵（H-14）、18 个内置 Agent 工具 `tools.go`/`tools.ts`（H-16）、TS `HttpTransport` 401 refresh/项目头/oneof 交叉扁平与 Console `tsconfig`/`package.json`（H-17）、周期任务逐任务预算与 `WithExclusive`（H-15）、`NewScaleMetricsHook` 野 goroutine 收编（H-15）、配置 map 层深合并静态加载（H-19）。

**每批强制验收门禁（替换纯字符串 grep 门禁）**：
1. 编译门禁：根 `go build ./...` + `mise run build`（含 `console:build`）+ `cd genproto && GOWORK=off go test ./...` + `mise run test:sdk-go` + TS SDK `tsc` + Console `tsc -b`（走源码 `paths`）。
2. 策略与 OpenAPI 门禁：基于真实编译出的 `FileDescriptorSet`，用**生产 `domainauth.PolicyRegistry()` + `domainauth.PolicyVocabulary()`** 跑 `policy.Build` + `surface.Build` **0 error**；拆回禁用字段反向断言全过；输出 `openapi.json` 通过严格 **OAS 3.0.3 validator** 且 0 个缺失 path 参数、0 个悬空 `$ref`。
3. 路由与裸路由门禁：`HandlePath` 注册 error 非 nil 即测试 fail；全部 `KindHTTP` Operation 与注册裸路由**动态集合双向一一相等**（含新 well-known 与运维流）；随机注册顺序 `httptest` 探针 + 错误 method 访问 `:verb` 行为断言。
4. 存量与故障注入集成门禁（在隔离临时 PG/Redis 容器跑，不碰 dev 数据）：
   - 迁移（已拍板 wipe）：**全新空库**执行全局 `000001` 与新建项目 v1 基线一次通过、preflight `version=1 && dirty=false` 通过；对遗留 v12/v29 老库执行 wipe SOP（PG 重建 + `tw_authenticator` 凭据/角色 bootstrap 校验 + Redis `torchwood:queue:*` 与 `torchwood:events` 清空 + MinIO 清理）后重建基线并重启服务通过 preflight；反向断言：把含 `version=12` 的 `schema_migrations` 或旧 RV 表灌回时 SOP/测试明确禁止该恢复路径。
   - CIC：制造 INVALID 唯一索引 → 重入不得假 `active`；长 RR 快照 + CIC 锁超时 + 清理 DROP 不阻塞业务 `INSERT` 超过阈值；`delete_index` 走并发删除。
   - 事件：T1 低 seq 后提交 + T2 大批先提交场景下事件最终不丢（按对账/地平线机制断言）；禁用函数不卡死健康函数物化；清理不越过游标且过期 `since_seq` 正确返回 `RESUME_EXPIRED`。
   - 权限：普通用户 A 传用户 B 的 `{id}` 访问 `GetUser`/`ListSessions`/`DeleteSessions`/`ListUserLogs`/`GetSubscription`/`UpdateUserPassword` 全被拒（403/404）；三类下载凭证（公开桶匿名、file token、EndUser 私有）端到端 HTTP 200 且过期坏 API Key 行为符合 Q-16 规则。
   - CLI/Runbook：CLI 全量命令跑 fake gRPC 分发测试；Runbook 接真 `InvokeJSON` marshaler 跑 >100 条分页与 `up→down→up` 闭环通过。

---

## 9. 修完前需要用户拍板的 6 个业务/运维口径问题（与原 Q 项不重复的核心岔路）

在作者（或下一轮我）按 §8 修订终稿前，以下 6 个方向选择只有您能定（其余技术项均可按本报告推荐直接修）：

1. **存量内测数据库怎么办？（B-06）——【已拍板 · 2026-12-28：选 B（清库重建）】**
   - 用户已明确：**内测库可以清库重建**，不做全局 `000013` / 项目 `000030` 保数据桥接迁移，接受旧内测 `projects`、用户、OAuth 配置、API Key、订单/账本、`runbook_steps` 全部重建。
   - 定稿执行口径（详见 B-06「wipe 终版落地口径」6 条）：空库直建 `000001` 基线；旧 `pg_dump` 仅作冷备存档、**严禁回灌新库**；非删卷清库时须同步处理集群级 `tw_authenticator` 密码/bootstrap、Redis Stream 残留消息与 MinIO 孤儿对象；集群角色与 `MIGRATE_DSN` 权限约束仍强制；存量 API Key scope 迁移 SQL 删除（但 `ParseScopeToken`/`HasScope` 冒号解析 bug 修复保留）。
2. **`roles_sig` 签名主密钥是否从 `jwt.secret` 解耦？（H-01）**
   - **推荐解耦**：新增独立 `security.roles_sig.secret`（不配时仅内测本地开发可显式回落派生并打告警），避免每次换 JWT 密钥都要滚动 RLS 信任根，同时配合 `pre-upgrade` hook 与 `not_after` 过期时间解决 previous 永久有效问题。
3. **换 `jwt.secret` 时的 JWT 双钥过渡（对应原 Q-25）**
   - 内测如果几个月才换一次密钥且能接受一次全员重登：选 A（接受换钥窗口重登，但文档指导用“先排空旧 Pod 再切 Secret”或统一强制重登避免 refresh 死循环）。
   - 如果内测对接方正频繁联调 OAuth/登录、换密钥重登很痛：建议选 B 做 `jwt.previous_secret`（只加验签回退一把旧钥，实现很轻）。
4. **`:import` / `:export` / `:repair-schema` 的凭证边界（B-09）**
   - **推荐**：只允许人类高权限凭证（Console `owner`/`admin` 或平台超管）调用，禁止普通 `projects:write` API Key 触发导出/导入/修复；若 CI 备份确实必须用 API Key，则单设最小专用 scope 且导出严格走该 Key 的 RLS 身份（不能给 `RoleSystem` 全量旁路）。
5. **普通用户 `ListGroups` 可见性（原 Q-19）**
   - A（忠于源）：登录用户可看项目全部组（利于组发现/申请加入），但返回中剔除管理 `prefs` 与成员不必要 `email`；
   - B（收紧隐私）：普通用户只看自己所在组，管理员看全部。选哪个都可以，但需统一写进 JSON（当前 JSON 写 B、Q 表推荐 A）。
6. **`APIKeys.WhoAmI` 之外的 `GetAdmin` 与部分合并过深的 RPC 是否允许微调 183 数量？（Q-14、H-09、B-02）**
   - 为保业务与权限清晰，我建议允许 RPC 总数在 **183 基础上微调 ±3~5**（例如：订阅查询明确给普通用户提供 `GET /v1/subscriptions:current` 或开放本人 `ListSubscriptions`；RV 单键读若嫌拉全量快照浪费可拆回轻量单读或明确 `?key=` 子集查询；`GetAdmin` 收紧或恢复 `/me` 语义）。如果您坚持 183 一个数都不能动，也可以全部在 183 内部通过明确参数/lane 修好——只是契约注释和字段映射必须写死，不能再留模糊地带。
