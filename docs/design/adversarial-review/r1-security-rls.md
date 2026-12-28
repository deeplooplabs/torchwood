> **存档说明**：本文件为「R1 安全、权限与 RLS 红队（子代理 adv-security）」提交的原始报告全文，未删改其正文，作为审计证据留档。
> 主代理交叉复核后确认的结论、归并去重结果，以及对本报告中个别措辞/过期日志的修正，**一律以主裁决报告 `../api-v1-adversarial-review.md` 为准**。

---

# Torchwood API v1 重设计终稿——对抗性安全与权限审查报告

- **审查对象**：`docs/design/api-v1-cross-review.md`（下称“终稿”）与 `docs/design/api-v1-target-contract.json`（183 RPC 机器契约）。
- **代码基线**：`torchwood` 分支 `design/api-v1-consolidation`（未 checkout/切分支、未修改任何仓库文件）；`grpcapi` 本地源码（`v0.6.0`，另核对 `policy.proto`、`authz`、`interceptor`、`server`、`guard`）；`tw_proto_dump.json`（265 RPC 反射导出，抽查字段/策略与当前 `genproto` 一致）。
- **工作纪律与产物位置**：全部脚本与临时 Go module 位于 `C:/Users/1234/AppData/Local/Temp/adv_security_work/`（其中 `twmod` 用 NTFS Junction 只读引用仓库 `internal`/`pkg`/`genproto`，Go 测试仅在 Temp 副本改写 `go.mod`/`go.sum`）。审查前后 `git status --short` 均仅为预先存在的 `?? .workbuddy/`，仓库 `go.mod`/`go.sum`/源码零改动。
- **Docker SQL 实测**：独立容器 `tw-adv-sec-pg`、`--tmpfs`、端口 `55441`（镜像本地 `postgres:16-alpine`），执行真实 `db/migrations/000004_rbac_rls_roles_sig.up.sql`；测试结束后已执行 `docker rm -f tw-adv-sec-pg` 并确认容器数为 0，未触碰 `docker/local` 或本机 5432。
- **证据分级**：`【实测复现】`（附实际运行命令/输出）、`【源码实证】`（行号均经 Read 核对）、`【逻辑推演】`（明确写出推演链，不冒充运行结果）。

---

## 一、总体结论与机器审计摘要

**总体裁决：安全上不可按现状批准实施（Reject / Request major changes）。** 终稿在“183 条 policy 的 DNF 语法/源并集搬运”上大体忠于源（下面给出实测数据），但在**合并接口的自助 lane 目标对象归属（user/viewer lane 的 `{id}`/`{subscription_id}` 横向越权）**、**裸 HTTP 路由统一 policy 指针方案**、**自助改密收口入口的 policy/use-case 错位**、**`roles_sig` previous 槽撤销语义**、以及**多处把“客户端/校验脚本/mock 验证”当成“生产装配可执行契约”**上存在真实可利用越权与上线阻断陷阱。

### 1. 机器逐条解析 policy 的结果（自写 Python 解析器，非只看文本）

脚本：`C:/Users/1234/AppData/Local/Temp/adv_security_work/policy_audit.py`。解析 `method_spec_text` 为结构化 `policy`，与 `tw_proto_dump.json` 源 `policy_json` 按 `any_of` 组间 OR、组内 AND 做规范化 DNF 对比（正确处理 `match:1`=`MATCH_ANY`、`permission` 默认 `MATCH_ALL` 而源显式 `1`=`MATCH_ANY`、目标显式 `MATCH_ANY`）：

- 183 个目标 RPC 的 `sources` 拼起来精确覆盖 **265 个源 RPC，0 重复、0 遗漏**（脚本输出：`Source mapped: 265 unique: 265`）。
- **173/183 的 policy DNF 与源精确 OR 并集完全相等**；**所有 `any_of` 组内都只有 1 个 `require`**（`multi-require any_of groups: 0`，即不存在多条件 AND 组）。所有 `require` 只用 5 种内置 kind：`principal_kind`(102)、`scope`(133)、`admin_role`(73)、`permission`(30)、`resource`(27)。
- 10 条不相等全部是**有意差异**而非偶然 AND/OR 写反：8 个 RuntimeVariables 中 7 个非匿名 RPC 是 `runtime_vars:read/write` 改名为 `runtime_variables:read/write`（另 1 个匿名 `GetRuntimeVariables` 相同）；`StartChallenge` 外层改 `anonymous`（靠本地 `branchDecider`）；`GetDocument`/`ListDocuments` 取 `anonymous`（源 client 面本就 `anonymous`）。
- 全 183 条：`anonymous` 纯策略 16 条；`inherit_default` 出现 **0** 次（`service_default` 机制见后“未攻破面”，源 265 与目标 183 均不依赖它兜底）；`kind: "project"` 出现 **0** 次；`metadata` 字段出现 **0** 次；`exposure` 出现 **0** 次（183/183 未设置）；`label` 出现 **0** 次（183/183 未设置）。
- 终稿的“183 项全部通过 `prototext.Unmarshal` + `policy.ValidateWith`”验证脚本 `C:/Users/1234/AppData/Local/Temp/verify_final183.go:100,111-112` 用的是**临时手写 registry（`ID` 恒返回 `"x"`）和硬编码含 `runtime_variables` 的 mock 词表**，不是 Torchwood 生产 `domainauth.PolicyRegistry()`/`PolicyVocabulary()`，也未跑 `policy.Build`。用真实 Torchwood 词表复核**有 7 条 ValidateWith 失败**，且 183 条直接粘贴都会因缺 `exposure` 在 `policy.Build` 报错（见 M-01）。

---

## 二、发现明细（按严重度排序）

### 【Blocker】

---

#### B-01 多个自助源被加上 `{id}` 路径参数后并入 `principal_kind(user)` / `permission(console)` 宽策略，`laneSpec` 却无“目标归属绑定”，底层 use-case 不做本人校验——横向 IDOR 链被真实拦截器放行

- **严重度**：Blocker
- **证据级别**：`【实测复现】`（真实 `AuthInterceptor` + 库 `authz.Interceptor` 链准入）+ `【源码实证】`
- **终稿原主张**：
  - §4.1.4（321–326 行）与 Q-01（1235 行）：`laneSpec` = “允许更新的字段路径白名单 + 字段到源应用层 Command 的映射函数 + 响应投影函数”，宣称可“杜绝裸 `GuardBranch` 兜底”。
  - §4.2：`GetUser` #16（360 行）`GET /v1/users/{id}`，`principal_kind(user) OR ...`；`ListSessions` #21（365 行）`/users/{id}/sessions` 同策略；`DeleteSessions` #22（366 行）`/users/{id}/sessions:delete` 请求 `{session_ids[]|all, except_current}`，`principal_kind(user) OR ...`；`ListUserLogs` #24（368 行）`/users/{id}/logs`（“**id（新声明目标字段**，支持 'me')”），`principal_kind(user)`；`Admins.GetAdmin` #32（386 行）`GET /v1/console/admins/{id}`（“新声明目标字段”，源 `GetCurrentAdminRequest` 为空消息），`permission(console)`；`Subscriptions.GetSubscription` #157（581 行）`principal_kind(user) OR ...`，“本人可查自己，管理可查任意”。
  - 对比终稿只对 `GetEntry` 在 Q-18（1259 行）明确写了“普通端用户只能查自己”，对上述 `{id}` 新寻址接口**均未规定 `principal_kind(user)` lane 强制 `id=caller` 或 `id==self else 403`**。§7 阶段 4（1222 行）要求“mass assignment 非白名单字段拒绝矩阵”，字段白名单拦的是 `labels/status` 等可改字段，**拦不住路径里的目标对象 ID**。

- **反证**：
  1. 这些源 client RPC 原本没有目标 ID，身份完全从 ctx Principal 派生：
     - `client.Account.ListSessions` 无字段，app 用 `p.UserID`（`internal/app/client/account.go`）；`client.Account.ListLogs` 用 `p.UserID` 调 `ListByActor`（`internal/app/client/logs.go:17-32`）；`AdminsService.GetCurrentAdmin` 忽略请求传 `callerID(ctx)`（`internal/api/consolegrpc/admins.go` 的 `GetCurrentAdmin`）。
     - `client.Subscriptions.GetMySubscription` 的源请求字段只有 `plan_code`（不是 `subscription_id`），只能按本人当前订阅查；**app 层不存在“按 subscription_id 查本人订阅”的方法**，只有按 id 查任意订阅的 `GetSubscription(ctx, subscriptionID)`（`internal/app/subscriptions/lifecycle.go:95-114`）：它只调 `projectScope(ctx)`，而 `projectScope` 只检查 `Principal.ProjectID != ""`（`internal/app/subscriptions/subscriptions.go:184-190`），**不检查 `sub.UserID == caller`**。
  2. 目标 `server` 侧可直接被复用的现成 use-case **没有端用户拒绝也没有本人归属校验**：
     - `Users.GetUser`：`internal/app/server/users.go:92-104` 签名里 principal 参数写成 `_ databases.Principal`（直接丢弃），函数体无 `RequireServerPrincipal`，直接 `usersRepo.GetByID(ctx, projectID, userID)` 返回 `userAsDocument`（含 `email/labels/prefs/status/email_verified`，见 `internal/domain/users/user.go:167-187`）；`resolveProject`（`users.go:60-69`）只查项目存在，不校验调用者。`projectID` 对端用户即其本人项目（`internal/api/servergrpc/users.go:28-34`），所以是**同项目任意用户资料 IDOR**。
     - `Users.ListUserSessions`：`internal/app/server/users.go:298-318` **同样没有 `RequireServerPrincipal`**、不校验 `userID` 是否等于调用者，返回会话 ID、`user_agent`、`ip`、`country`、`expire_at`（`users.go:450-466` 的 `sessionAsDocument`）。
  3. 实测：在 Temp module（`adv_security_work/twmod/cmd/advtest2/main.go`）用 JSON 中的真实 policy text + Torchwood `PolicyRegistry` + 真实 `interceptor.AuthInterceptor` 与 `grpcapi/authz.NewInterceptor` 跑链，传入受害者 `id` 的普通用户（`ActorKindEndUser, Roles=[users user:u1]`）或 `viewer` 控制台会话（`Roles=[viewer console]`）：
     运行命令（cwd 为 Temp `twmod`）：`GOWORK=off GOFLAGS=-mod=mod go run ./cmd/advtest2`
     关键输出：
     ```text
     CHAIN ADMIT UsersService.GetUser ... callerID=u1/v1, req.id=victim: reachedHandler=true err=<nil>
     CHAIN ADMIT UsersService.ListSessions ... req.id=victim: reachedHandler=true err=<nil>
     CHAIN ADMIT UsersService.DeleteSessions ... req.id=victim: reachedHandler=true err=<nil>
     CHAIN ADMIT UsersService.ListUserLogs ... req.id=victim: reachedHandler=true err=<nil>
     CHAIN ADMIT AdminsService.GetAdmin for principal(actorKind=admin, roles=[viewer console]...): reachedHandler=true err=<nil>
     ```
  4. `AdminsService.GetAdmin` 还出现权限倒挂：`ListAdmins` 要求 `permission(owner, admin)`，而 `GetAdmin` 只要 `permission(console)`（`viewer/member` 都有 `console` 标签，`registry.go:123-127` 把 `p.Roles` 全量映射到 `claims["permissions"]`，`permission` 在 JSON 里为 `MATCH_ANY`）即可通过策略层；`console.Admins.Get(ctx, id)`（`internal/app/console/admins.go:83-90`）内部**没有任何角色校验**。
  5. `Leaderboards.GetEntry` 虽在 Q-18 写了只能本人，但底层 `Leaderboards.GetEntry`（`internal/app/leaderboards/read.go:24-32`）也只查 `projectScope`（端用户有 ProjectID 即过），`GetMyEntry` 才绑本人（`read.go:37-43`）；`SubmitScore` 同理只有 `SubmitSelf`（`submit.go:32-47` 强制覆盖 `cmd.SubjectID`）安全。说明该风险高度依赖“handler 选对源 client use-case”，而终稿 `laneSpec` 结构定义没有包含这一绑定。

- **具体攻击场景**：
  项目内普通注册用户 Alice 登录后，发 `GET /v1/users/<victimUserID>`、`GET /v1/users/<victimUserID>/sessions`、`GET /v1/users/<victimUserID>/logs`，或发 `GET /v1/subscriptions/<victimSubID>`（或 `GET /v1/leaderboards/boards/<b>/entries/<otherUser>` 若 handler 未手写 Q-18 过滤）。策略层放行；handler 若复用上述带 `id` 参数的现成 use-case 即可读到受害者的邮箱/labels/prefs、会话 IP/UA/SessionID（SessionID 可辅助后续攻击与存在性探测）、安全审计日志（含历史登录 IP/UA）、订阅账单状态。对 `DeleteSessions` 新造的 `{session_ids|all}` 请求，若 `laneSpec` 把路径 `id` 直接映射到用户/会话删除命令，可对任意受害者强制下线（账号 DoS）。最低权限 `viewer` 控制台账号可用 `GetAdmin` 按已知 admin ID 读取 owner/admin 详情。

- **最小修复建议**：
  1. 修改 §4.1.4/Q-01，把 `laneSpec` 从“字段白名单+Command 映射”升级为**强制的四元组**：`laneSelector(Principal) + 目标主体绑定规则（user lane 的 targetUserID 强制取 principal.UserID；请求 id 非空且 != "me" 且 != caller 时直接 403，禁止静默忽略也禁止透传）+ 字段白名单 + use-case 选择`。
  2. 明确规定 `GetUser`、`ListSessions`、`DeleteSessions`、`ListUserLogs` 的 `principal_kind(user)` lane 只能走本人 use-case 或在 use-case 内断言 `targetUserID == principal.UserID`（非本人 404）；`GetSubscription` 新增 `GetMySubscriptionByID(ctx, id)`（内部校验 `sub.UserID == userID`）；`GetAdmin` 对非 `owner/admin` 强制 `id == callerID`（或直接把 `GetAdmin` policy 改回 self-only，另设 owner/admin 读他人接口）。
  3. 为上述 7 个接口加“用户 A 传用户 B 的路径 ID / 查询 ID 必须 403/404”的真实 HTTP/gRPC 集成测试，而不只测字段白名单。

---

#### B-02 15 条裸 HTTP 路由统一绑“同名 gRPC policy 指针” + 直接包 `authz.HTTPMiddleware`：policy 主体面不匹配、库 `principal` 上下文未桥接、`InstanceTargetID` 不认 HTTP 请求——要么全站文件上下传/公开下载被拒，要么被迫 `anonymous` 放开丢掉 Q-16 防护

- **严重度**：Blocker
- **证据级别**：`【实测复现】`（库 `HTTPMiddleware` 与 `InstanceTargetID` 实测）+ `【源码实证】`
- **终稿原主张**：
  - §3.5（266 行）、§4.3.5（685 行）、Q-21（1249 行）：15 条裸 HTTP 路由声明为 `KindHTTP` Operation，**Policy 指针指向对应 gRPC 方法同一个 `*policy.Policy`**（“例如 Storage 文件下载裸路由直接引用统一 `StorageService.GetFile` 的 policy 指针，从根本上保证同名同权”），注册处直接包 `authz.HTTPMiddleware(decider, op, opts)`，废止 `ScopeRuleOf` 与 handler 内镜像。
  - §4.3.2（656 行）/Q-16：无效凭证一律 401 拒绝降级匿名。

- **反证**：
  1. **Storage 裸路由的真实允许主体比 server gRPC policy 宽得多，且方向相反**：
     - 目标 `StorageService.GetFile` #83（472 行）policy = `principal_kind(admin) OR scope(storage:read) OR resource(storage:read)`；`CreateFile` #81（470 行）= `admin_role(member,admin,owner) OR scope(storage:write) OR resource(storage:write)`。**两者都没有 `principal_kind(user)`，GetFile 也没有 `anonymous`**。
     - 而裸 HTTP `FileHandler.authorize` 明确允许 `ActorKindEndUser`（`internal/api/serverhttp/file_handler.go:840-859` 第 850–851 行端用户直接放行）。下载/预览还允许**无凭证的短期 file token 下载**（`file_handler.go:556-560`）和**公开 bucket 匿名下载**（`file_handler.go:563-574`），注册路由见 `file_handler.go:129-139`。
     - 所以按终稿把 `GetFile` policy 指针绑给 download/view/preview 裸路由：`principal_kind(user)` 的端用户下载自己的文件、匿名公开 bucket 下载、持 file token 下载**全部在外层 `HTTPMiddleware` 被 403 拦截，handler 根本执行不到**。上传绑 `CreateFile` policy 同样把所有端用户 multipart/分片上传挡死。
  2. **`authz.HTTPMiddleware` 不做认证，只读库 `principal.From(ctx)`**（`D:/Codes/qiulin/deeplooplabs/grpcapi/authz/http.go:38-61` 第 48 行 `Principal: principalFrom(r.Context())`）。Torchwood 裸 HTTP handler 是在 handler **内部**调 `h.authorize(r, ...)` 解析凭证，外层 ctx 里既没有库 `principal`，甚至还没有 Torchwood `contexts` Principal。实测（`twmod/cmd/advtest/main.go` 第 [4] 项）：
     ```text
     [4] authz.HTTPMiddleware with Torchwood contexts.WithPrincipal only: HTTP status=401 handlerCalled=false
         control with library principal.With: HTTP status=200 handlerCalled=true
     ```
  3. **`resource(...)` 分支在裸 HTTP 上恒不命中**：Torchwood 注册的 `resource` kind 提取器是自定义的 `domainauth.InstanceTargetID`（`internal/domain/auth/registry.go:34-38`），其类型 switch 只认 `TargetedRequest` 和 `protoreflect.ProtoMessage`（`registry.go:80-101`），对 `*http.Request` 返回哨兵 `"\x00no-instance-target"`。终稿提到的 F-06 改的是库里的 `policy/scope.FieldID`，**不会自动替换 Torchwood 的 `InstanceTargetID`**。实测：
     ```text
     [3] InstanceTargetID(*http.Request for db1)="\x00no-instance-target" (len=19) err=<nil>; resource(databases:read) Evaluate on HTTP req=false err=<nil>
     ```
  4. **不能简单把文件下载 policy 改成 `anonymous` 了事**：`resolveReadContext`（`file_handler.go:544-578`）在 `h.authorize` 失败（包括**无效 API key**、admin `ValidateAdminProjectAccess` 403）时不区分错误原因，继续尝试 file token / 公开 bucket 匿名读。若外层 `HTTPMiddleware` policy 为 `anonymous` 又只做 authz 不做认证，Q-16 的“无效 API Key 401”在裸 HTTP 下载面失效。
  5. **F-03 反向完整性守卫与实际网关形态错位**：终稿目标 3 条新 `:export/:import/:repair-schema` 也用 `mux.HandlePath`（§6.3.2），且 §6.2.2 把 well-known 扩成 4 层（现有 1 条 `/.well-known/torchwood` 之外再加 3 条路径，见 §6.2.2 1078–1081 行），裸 HTTP 总数变为 **18~21 条**；但 F-03/§4.3.5/§5.6.3/Q-21 全部仍写死“**15 条裸 HTTP 路由**”自报白名单。

- **具体攻击场景**：
  按终稿直接实施后：用户端 App 上传/下载文件全部 403/401（大面积业务中断）。实施团队为让文件下载“能跑通”，最容易做的临时补丁是把 download/upload 裸路由 policy 改成 `anonymous:true` 并继续依赖 `resolveReadContext` 内部 `h.authorize`——结果是上传若也在 `FileHandler.authorize` 继续查 `ScopeRuleOf`（而 `ScopeRuleOf` 已被 §4.3.1 删除/废止，或 `StorageServiceGetFile` 常量在新 IR 下派生为 nil），`AllowsAPIKey(nil, ...)` 的行为直接决定 API Key 上传是否失去 scope 门；下载路径则恢复“带坏 API Key 也能按匿名公开桶读取”的降级行为，违反 Q-16。新加的 3 条运维流路由不在硬编码 15 条反向守卫内，漏配策略不会被启动断言发现。

- **最小修复建议**：
  1. **裸 HTTP 路由严禁直接引用 server gRPC `GetFile/CreateFile` policy 指针**。为 15+3(+well-known 子路由) 条裸 HTTP 路由逐条声明独立 `KindHTTP` policy（上传应含 `principal_kind(user)` 与 key scope；下载需由专用 self/acl/file-token 规则或在 handler 前完成认证后以 obligations/claim 门控），并且**不得删除 handler 内的文件属主/桶 public/file token 校验**（`HTTPMiddleware` 无法表达 file token 与公开桶匿名读的替代关系，除非先实现自定义 `RequirementKind`）。
  2. 在 `HandlePath` 外层显式接入**统一 HTTP Authn 中间件**（复用 `validator.Authenticate`，产出双 principal `contexts.WithPrincipal` + `principal.With` 及 admin `ValidateAdminProjectAccess`，并落实无效凭证 401 不降级），然后才是 `authz.HTTPMiddleware` → 业务 handler。同步修改 `InstanceTargetID` 支持 `*http.Request`（用 `pathParams` 桥接 `r.SetPathValue` 后按路由声明提取 `bucketId/bucket_id/database_id`），或裸路由统一用固定 scope kind 而非 `resource`。
  3. 把“15 条”改成由路由注册表自动计数的集合（覆盖全部现有与新裸路由），不用硬编码数量。

---

### 【High】

---

#### H-01 `roles_sig` 的 `previous` 槽在数据库里永不过期，且 `tw_sig_match` 不限制 `exp` 上限：旧密钥泄漏后可无限自签任意租户/任意角色的长期凭证，终稿“到期自然失效”说法错误

- **严重度**：High
- **证据级别**：`【实测复现】`（真实 000004 SQL 在独立 PG 16 上执行通过）
- **终稿原主张**：
  - §5.1（794 行）：`tw_secrets` 保持现有 `(purpose, key_hex, is_current)` 双行结构与部分唯一索引不动。
  - §5.2.4（821 行）：保留双槽 `previous`，“`previous` 槽位让旧 Pod 在剩余生命周期内继续通过验签，**且不延长 `exp`（000004 先判 `exp >= now`），到期自然失效**”。
- **反证**：
  1. SQL `tw_sig_match()`（`db/migrations/000004_rbac_rls_roles_sig.up.sql:96-106`）的判定只有 `sig.exp >= extract(epoch from now())` 且 HMAC 命中 `current` 或 `previous` **任意一行**（`EXISTS (... k.purpose = 'tw-roles-guc-v1' ...)`，**`WHERE` 子句根本没有 `is_current` 或 `updated_at`/`valid_until` 限制**）。`tw_secrets` 表只有 `updated_at`（表结构 73–79 行），**没有“previous 失效时间”列**。
  2. `SyncRolesSigKey`（`internal/infra/clients/tx.go:245-258`）只在**下一次换钥**时淘汰 third 把钥匙；一次轮换后 `previous` 永久留在表里。`exp` 由**签名者自己计算**（`SignRolesSig` 里 `now+TTL`，`tx.go:214-219`），持有 `previous` 私钥的人可以现场签发 `exp = now + 10年`（甚至不断重签 `now+180s`），SQL 端完全不检查 `exp <= now + 180 + skew`。
  3. 实测：在独立临时 PG 中执行原始 `000004_rbac_rls_roles_sig.up.sql`（另建最小 stub 表和一张带 RLS 的测试表），`tw_secrets` 放入 current=`repeat('a',64)` 与 previous=`repeat('b',64)`。在事务内 `SET LOCAL ROLE tw_app`，用 previous 钥 `b` 对消息 `99999|victim|exp`（其中 `exp = now + 31536000`，**1 年后**）做 HMAC，设置 GUC 后查询：
     ```text
     SELECT public.tw_roles(), public.tw_tenant() -> forged_roles={victim}, forged_tenant=99999
     rls_rows_visible_with_forged_roles -> count = 1（成功读到 ACL 仅允许 victim 的行，证明 RLS 被绕过）
     public.tw_set_document_acl('tw_p1_db1','notes',99999,'victim_cross_tenant',ARRAY['update:attacker']) -> cross_tenant_acl_rows_modified = 1（跨租户 ACL 被改写）
     ```
     测试容器随后已 `docker rm -f` 清理。
  4. **边界诚实说明**：`roles_sig` 本身只防 `app.roles` GUC 篡改，终稿 §5.2.1 与 Q-23（1262 行）也承认若攻击者已拿到 `tw_authenticator` DSN 并执行任意 SQL，可直接 `SET ROLE tw_system`（BYPASSRLS，`bootstrap-roles.sql:9` 授了 membership）绕过全部 RLS，此时不需要 HMAC 密钥。因此本条的**实际增量威胁场景**是：(a) 攻击者拿到一次泄漏的旧签名密钥 + 一个受限 SQL 执行点（例如只能 `SET ROLE tw_app` 的沙箱/函数上下文，或 `tw_app` 角色连接）；(b) 运维以为“轮换 jwt.secret 后旧 roles 签名密钥最多 180s 自然失效”（Q-25 1264 行也只说“`previous` 双槽保证不断流”），从而在发生 **HMAC 派生钥泄漏应急响应**时，仅改 `jwt.secret` 跑一次 Job **并不能撤销旧钥**——旧钥仍留在 `previous` 位永久有效。

- **具体攻击场景**：`jwt.secret` 或其派生 `roles` 签名钥曾在 CI 日志/旧镜像/泄露配置外泄。安全团队按终稿 §5.2 轮换 `jwt.secret` 并跑 `roles-sig-sync` 后，认为旧钥已失效；攻击者持旧钥（现处 `previous` 槽）在之后数月内随时自签 `tenant=<任意项目 internal_id>、roles=<user:owner 或 keys>、exp=now+30d` 的 `roles_sig`，只要能进入任意 `tw_app` SQL 会话即可通过 `tw_roles()` 验签并绕过 RLS。旧钥真正的清除要等**第三次**换钥（再轮换一次把 `previous` 挤掉），设计没有任何文档或运维步骤说明这一点。

- **最小修复建议**（改 §5.2、§5.1 基线 SQL 与 `tw_sig_match`）：
  1. 在 `tw_sig_match` 增加 `exp` 上限检查：`sig.exp::bigint <= extract(epoch from now())::bigint + 300`（上限略大于正常 `RolesSigTTL=180s` + 时钟偏差，杜绝自签 1 年签名）。
  2. 给 `tw_secrets` 增加 `not_after TIMESTAMPTZ`（或在 `previous` 行写入固定轮换截止时刻），`tw_sig_match` 匹配某行时要求 `now() < k.not_after`；轮换时把 `previous.not_after` 设为 `now() + max(15m, 滚动窗口预算)`，到期后 DB 层自动拒绝，并提供 `roles-sig-revoke-previous`（应急立即清空 `is_current=false` 行）子命令写入 §5.2 运维手册，明确“换钥应急必须跑两次轮换或直接清 previous 才能立即撤销旧钥”。

---

#### H-02 自助改密被唯一收口到 `UpdateUserPassword`，但其 policy 没有 `principal_kind(user)`，底层 use-case 又不接收/不校验 `old_password`——一旦补 policy 放行用户 lane，直接变成任意用户密码重置提权

- **严重度**：High
- **证据级别**：`【源码实证】` + `【逻辑推演】`（明确写出两种实施路径后果）
- **终稿原主张**：
  - §4.4.1（703 行）："`UsersService.UpdateUserPassword`（`PUT /v1/users/{id}/password`）为唯一自助/管理改密入口（`id="me"` 或本人 ID 时必须填 `old_password`；管理面按 policy 免旧密码……）；`UpdateUser` 不接收 `password`/`old_password`"。
  - Q-17（1258 行）：`UpdateUser` 移除自助 `password/old_password`，改密唯一走 `UpdateUserPassword`。
  - 然而终稿 §4.2 表 #20（364 行）与 JSON `UsersService.UpdateUserPassword` 的 `method_spec_text` 只有 `admin_role(member,admin,owner) OR scope(users:write)`，**没有 `principal_kind(user)`**；`request_notes` 写 `{old_password?（本人改必填...）, new_password}`。

- **反证**：
  - 源 `UpdateAccount` 的自助改密字段是 `password`/`old_password`（`proto/client/v1/account.proto:4` 有 `old_password`，源 `UpdateAccountRequest` 字段在机器审计中为 `['name','email','password','old_password','url','avatar']`）；源 `UpdateUserPassword` 只有 `password` 字段（`internal/api/servergrpc/users.go` 的 `UpdateUserPassword` 调 `req.GetPassword()`，机器 dump 确认其请求为 server `UpdateUserPasswordRequest`）。
  - 底层 server use-case `internal/app/server/users.go:263-295`：第 264 行 `RequireServerPrincipal(ctx)`（**拒绝 `ActorKindEndUser`**，见 `RequireServerPrincipal` 只允许 admin/service/execution）；签名 `(ctx, projectID, userID, newPassword string)` 只收一个新密码字符串，**函数体从 270–289 行直接 `ValidatePasswordStrength` → `password.Hash(newPassword)` → `usersRepo.Update(...password_hash...)` → `DeleteSessionsByUser`，完全没有读取或比对旧密码哈希的参数与逻辑**。
  - 而 §4.1.4 的 `laneSpec` 也没有要求“本人 lane 校验 `old_password` 匹配 `userID=caller`”的方法映射（只泛泛列了 `Users.UpdateUser`）。

- **具体攻击场景**：
  - 路径 A（按 JSON 原样实施）：用户 JWT 调 `PUT /v1/users/me/password`，authz 403（`principal_kind(user)` 不在策略里）——所有普通用户永久失去自助改密能力，前端旧密码改密流程断裂。
  - 路径 B（开发者发现改密 401/403 后，自然“修正”为给 policy 加 `principal_kind(user)`，但只把 handler 的 `new_password` 接到现有 `s.users.UpdateUserPassword` 上、或在 handler 里只判断 `old_password != ""` 非空）：`RequireServerPrincipal` 若被绕开/替换为新 use-case 里“只校验非空”，攻击者（任意登录用户）发 `PUT /v1/users/<victimID>/password`，body `{"old_password":"x","new_password":"<attackerChosen>"}`，即可重置任意受害者密码并清空其所有会话，**完全账号接管**。由于 Q-17 同时把 `UpdateUser` 的 `password/old_password` 删了，回退路径也被封死，倒逼开发者改这条入口。

- **最小修复建议**（改 §4.2 #20 policy、§4.4.1 与 Q-17）：
  1. `UpdateUserPassword` policy 必须显式改为 `principal_kind(user) OR admin_role(member,admin,owner) OR scope(users:write)`（若允许用户自助）。
  2. 在设计中规定独立的自助用例 `ChangeOwnPassword(ctx, oldPassword, newPassword)`：内部用 `endUser(ctx)` 取 `userID`（**绝不接收路径 `{id}` 作为目标用户**；用户 lane 若 `id` 非空且非 `"me"`/本人直接 403），先用 `password.Verify` 比对本人 `PasswordHash` 失败返 `Unauthenticated/InvalidArgument`（不泄露哈希存在性），再哈希新密码并撤销其他会话；只有 admin/API Key 管理 lane 才免 `old_password` 并走 `RequireServerPrincipal` use-case。契约字段统一明确 `new_password`（映射旧 `password`）。

---

#### H-03 `ProjectIDAllowlist` 替代方案在 183 条 policy 中 0 次落地 `project` kind；把构建期 `Rules` 当运行时请求归属断言；`TenantContext` 的 `X-Torchwood-Project` 覆盖规则未限定非管理员主体

- **严重度**：High
- **证据级别**：`【源码实证】` + `【逻辑推演】`（机器计数为实测 Python 输出）
- **终稿原主张**：
  - §1 表第 5 行（89 行）与 §4.3.1（648 行）：`ProjectIDAllowlist` 按旧包名清单跳过或执行项目归属断言，“新包名不在清单 → `project_id` 校验静默跳过，跨项目越权”；替代方案 = 统一 `TenantContext`（“根据 `X-Torchwood-Project` 或路径/凭证项目写入”）+ 自定义 `project` `RequirementKind`（“在 policy `any_of`/`require` 里显式声明 `kind: "project"` **或写进通用 `Rules`** 对每个方法断言：若请求含 `project_id`/路径参数，必须与 Principal 绑定项目或 `TenantContext` 一致”）。Q-15（1246 行）把 `ProjectIDAllowlist` 改为 `project` RequirementKind/`TenantContext`。
  - §4.3.2（655 行）：携带有效凭证时 `finalizePrincipal` 会“解析并覆盖 `X-Torchwood-Project`（写入 `TenantContext`）”。

- **反证**：
  1. **0/183 条目标 policy 包含 `kind: "project"`**（前面机器统计 `kinds` 只有 5 种库内置 kind）。而 `grpcapi/authz.RequirementDecider` 只遍历并求值策略树里的 `p.Require` 与 `p.AnyOf`（`grpcapi/authz/decider.go:110-138`）——**policy 里没有 `project` 条件的 RPC，运行时 `project` RequirementKind 一次也不会被调用**。`PolicyRegistry()` 当前也根本没有注册 `project` kind（`internal/domain/auth/registry.go:42-55`）。
  2. **`policy.Options.Rules` 是构建期一次性校验，不可能断言运行期请求字段与 `TenantContext` 一致**：`grpcapi/policy/build.go:209-220` 在 `policy.Build` 内对静态 `op` 调 `rule.CheckOperation(op)`/`CheckSet(set)`，拿不到运行期请求体或 Principal。把项目归属保护寄托在“或写进通用 Rules”上会导致**运行时完全无归属检查而启动检查还绿了**（若 Rule 只检查文档字符串/静态字段存在）。
  3. **`ProjectIDAllowlist` 的真实语义与终稿描述不符**（纠偏，但也暴露了真正风险点）：源码 `internal/domain/auth/policy.go:301-305` 中它是**启动期 `AssertPolicy` 的“请求体不得带 `project_id` 字段”白名单**，并且只在 `isServerFace(p.Service)`（`/torchwood.server.v1.` 前缀，`policy.go:455`）时检查——**它不是运行期跨项目拦截器**。改包名后它确实静默跳过（且改为 `torchwood.api.v1` 后 `AssertPolicy` 整个 `isServerFace` 分支不再命中），终稿用 `TenantContext` 替代方向对，但真正的运行期项目归属目前散落在各 handler 里：`X-Torchwood-Project` 覆盖在现有 `finalizePrincipal` 里**只对 `ActorKindAdmin` 生效**（`internal/api/interceptor/jwt.go:285-299`），`ValidateAdminProjectAccess` 也只对 `ActorKindAdmin` 校验（`internal/infra/auth/validator.go`）。终稿把“覆盖 `X-Torchwood-Project` 写 `TenantContext`”写成所有携带有效凭证请求的通用收尾动作，却没有明文规定**非 admin 主体的 `TenantContext.ProjectID` 必须与凭证 `ProjectID` 相等**。
  4. 一旦非 admin 的 `TenantContext.ProjectID` 被请求头/路径改成另一个项目，后端文档层会主动为这个目标项目签合法 HMAC：`execIdentity` 用 `p.resolveInternalID(ctx, projectID)` 解析目标项目 `internal_id` 后签名（`internal/infra/documentdb/postgres_exec.go:37-45`）。同时 `RoleUsers = "users"` 是全局字符串而非 `project:<id>`（`user_roles.go` 每个项目端用户基础角色都含 `"users"`，默认集合权限给 `users` 授予 `create/update/delete`，`internal/domain/databases/permissions.go:18-27`），且集合 RLS 的 catalog 查找按 `project_id` 查对应项目权限，所以 **RLS 本身救不了“上下文项目被合法签名成别人项目”的应用层寻址错误**。

- **具体攻击场景**：统一 handler 改为从 `TenantContext.ProjectID`（由 `X-Torchwood-Project` 头或 URL `project_id` 写入）取项目上下文。某个持有项目 A 用户 JWT 或项目 A API Key 的攻击者，请求项目 A 的端点但携带 `X-Torchwood-Project: <projectB>`（或路径里把 `project_id` 写成 B），若 `TenantContext` 构造器信任该头且 `project` kind 又因 0 条 policy 声明而未运行，应用层即去解析并访问项目 B 的 schema；服务端用自家密钥给攻击者角色的 `keys`/`users` 签出**项目 B 的合法 `app.tenant` 和 `roles_sig`**。凡目标集合默认权限包含 `keys`/`users`/`any` 的行，即可跨项目读写；不走 RLS 的静态表 repo（如 users/groups/invite_codes）若也改用 `TenantContext.ProjectID` 则直接跨项目读取。

- **最小修复建议**（改 §4.3.1、§4.3.2、Q-15，删去 `Rules` 运行期断言说法）：
  1. 删除“或写进通用 `Rules` 做运行时请求断言”的表述（`Rules` 只做构建期静态 policy 形状检查，例如断言非匿名项目内方法必须含某个归属 kind 或强制 lane 声明）。
  2. `TenantContext` 构造规则写死为白名单分支：API Key/Execution → 恒等于凭证 `ProjectID`；EndUser → 恒等于凭证/Session 的 `ProjectID`（若显式给 `X-Torchwood-Project` 且不等于凭证项目直接 403，**绝不覆盖**）；仅 `ActorKindAdmin` 允许用 `X-Torchwood-Project` 覆盖，且覆盖后必须过 `ValidateAdminProjectAccess`；匿名端点的项目参数只能来自白名单声明的公开读用例并做公开可见性过滤。多值 header 对**所有主体**一律 400（现 `jwt.go:286-290` 多值检查也在 admin if 内，非 admin 多值 header 未拒，应一并外提）。
  3. 若保留 `project` kind，必须真正加进 `PolicyRegistry()` 并在需要项目绑定的 `method_spec_text` 中显式声明（或改为 handler 入口不可跳过的通用 `TenantContext` 中间件断言，并用测试逐方法验证路径/body `project_id` 与 `TenantContext` 一致）。

---

#### H-04 三个 `HandlePath` 运维流式端点脱离 gRPC 拦截器链：`projects:write` scope + `RoleSystem`(BYPASSRLS) 导出/导入全库；import 无并发闸且豁免 `TimeoutHandler`、服务端 `ReadTimeout=0`

- **严重度**：High
- **证据级别**：`【源码实证】` + `【逻辑推演】`
- **终稿原主张**：
  - §6.3.1（1137 行）：`export`/`import`/`schema repair` 改走 3 个裸 HTTP 流式端点，“复用服务端已有的运行连接池与 **`InjectExecIdentity`/`RoleSystem` 内部执行身份**”。
  - §6.3.2（1147–1149 行）表格：`POST /v1/projects/{id}:export` 的 `KindHTTP` policy = `admin_role(admin,owner) OR scope(projects:write)`，“不用非法的 `projects:export` scope……app 首行校验凭证 `project_id` 匹配 `{id}`（API Key 只能导自己项目）。豁免外层 `TimeoutHandler`”；`:import` 上限 20GB、内部 deadline 60m、豁免 `TimeoutHandler`，导入逐批 500 行事务执行 DDL/DROP；`:repair-schema` 同 import 策略、15m。
  - 仅 export 行写了“实例级信号量并发 ≤2（超出 429+`Retry-After`）”；import 与 repair 行**没有实例级并发上限**。§6.3.2 代码片段（1151–1158 行）直接 `handler.ServeHTTP(w,r)` 进 `ServeMux`。
  - §6.3.2（1141–1143 行）实测承认 `HandlePath` 由 `mux` 直接回调（且 `r.PathValue("id")` 为空）。

- **反证**：
  1. **不经过任何 gRPC 拦截器**：`mux.HandlePath` 回调直接在当前 HTTP 进程执行（现有 `FileHandler`/`OAuth` 等同理，终稿自己说函数 trigger 裸路由“不经 gRPC 拦截器链”——§4.2 上方代码注释 `grpc_gateway.go:154-156`）。因此终稿 §4.3.3 精心设计的 `ClientInfo→Authn→Authz→RateLimit→Validate→Audit→Usage` 链对这 3 个高危数据进出口端点**完全不生效**。表格只给了一个 `KindHTTP` policy 字符串，没有像 B-02 那样明确写认证中间件怎么挂；若只包 `authz.HTTPMiddleware` 则如前所述 Principal 为 nil（或若没有注入桥接全靠 handler 手写首行校验），若只写“app 首行校验”则漏掉 **RateLimit、通用 API 限流与审计**。
  2. **scope 与执行身份严重不对称**：`projects:write` 本意是项目管理写 scope，目标里任何持有 `projects:write` 的 API Key 都能过 `:export` 的 policy 分支。而导出复用的是 **`RoleSystem`（BYPASSRLS，绕过一切文档 `_acl`）**。对比文档面 RLS 矩阵（§5.3.1 833 行）刚强调“API Key 任何 scope 永不 bypass RLS”，§6.3.1 立刻给 API Key 可触达的导出/导入开了 **`RoleSystem` BYPASSRLS 旁路**。这是典型的横向规则绕过：同一把 Key 调 `ListDocuments` 被 RLS 挡住私有文档，改调 `POST /v1/projects/{ownProject}:export` 就能把所有私有文档连同 `_acl` 一次性打包带走（同项目内的非文档数据/其他管理面秘密是否一并导出取决于 manifest 范围，行级 `_acl` 保护明确失效）。导入更可用 `RoleSystem` 覆盖任意集合行与 `_acl`、执行 DDL/DROP。
  3. **资源耗尽条件齐全**：`grpc_gateway.go:211-212` 明确 `ReadTimeout / WriteTimeout 保持 0`；豁免外层 60s `TimeoutHandler` 后没有任何外层硬截止；import 内部 deadline 长达 **60m**、`MaxBytesReader` 允许 **20GB** body、**无并发信号量**。`MaxBytesReader` 只限总字节不限速率，慢速 trickle body 的客户端可以长时间占住连接与 goroutine（每批 DDL 还会拿项目 schema/表锁）；攻击者只需少量高权限凭证或凭证泄漏后的并发请求即可耗尽 HTTP 连接/worker 并发与 DB 事务槽。`repair-schema` 同样无并发信号量（DDL 修复锁冲突）。
  4. 另注意 `:export` 路径用 `POST /v1/projects/{id}:export` 同时与 `GET /v1/projects/{id}` 不同方法，虽参数段不会被 `POST` 详情路由抢（`GetProject` 是 GET），但正则 `adminStreamPathRe` 只按 `r.URL.Path` 豁免 `TimeoutHandler` 后转交 `ServeMux`，这是正确的，问题在于豁免对象本身没有任何外层认证/限流中间件兜底。

- **具体攻击场景**：
  - 持有受限用途 API Key（只配了 `projects:write` 用于改项目描述/注册策略）的服务端应用被攻破或开发者误配 Key：调用 `POST /v1/projects/<keyProject>:export`（确认字段对 export 未要求），通过 `RoleSystem` 导出该项目所有私有集合文档，绕过文档行级 ACL；调用 `:import` 更可在确认参数齐备（manifest 和 confirm 都是自己构造的）下 DROP/重写项目数据面。
  - 若内网/运维把该端点暴露给 Console Cookie 会话（控制台 owner/admin 跨站受 `SameSite=Lax` 保护，但 XSS 或恶意浏览器扩展可直接发请求）：并发发起数十个 60 分钟慢速 import 流，耗尽实例内存/连接/DB DDL 锁，导致正常业务全部超时。

- **最小修复建议**（改 §6.3.1–§6.3.2 表格）：
  1. 明确三个端点必须在 `HandlePath` 外层显式套**完整 HTTP 中间件链**：`ClientInfo → HTTP Authn（含库 principal 桥接）→ authz.HTTPMiddleware → HTTP RateLimit（按 principal/IP 限流）→ Audit（写操作必审）`；不是只给 `KindHTTP` policy。
  2. 权限从 `scope(projects:write)` 收紧为**平台级人类管理凭证专属**（如 Console `permission(owner)` 或 `admin_role(admin,owner)` + `project` 归属校验，且禁止 API Key 调用全量导出/导入/修复），或者若坚持开放 API Key，必须新增专用最小 scope（并把 `export`/`admin` op 合法化进 `scope.parse` 词表），同时导出内部数据访问**不得用 `RoleSystem` BYPASSRLS**（改用与身份相符的受限读身份或显式记录为“绕过 RLS 的全量备份”并限制只能 owner 人类调用）。`:export` 也增加强确认参数。
  3. 三个端点都加实例级 + 项目级并发信号量（如每实例 import/repair ≤1，超出立即 429 + `Retry-After`），强制 `Content-Type` 校验，设请求体读取 idle timeout（`http.NewResponseController` 或按帧 deadline），并在反代与 server 层配置连接上限与慢速客户端断开。

---

### 【Medium】

---

#### M-01 “183 项全部通过 ValidateWith、可直接粘贴进 `option (grpcapi.v1.method)`”在真实 Torchwood registry/vocab 与 `policy.Build` 下不成立

- **严重度**：Medium（直接阻断阶段 3 按 JSON 自动生成 proto 的验收门禁，属于设计“已验证”声明证伪）
- **证据级别**：`【实测复现】`（Go 程序在 Temp module 用真实 Torchwood registry/vocab 运行）+ `【源码实证】`
- **终稿原主张**：§4.2 阅读图例（334 行）“每一行对应的完整、可直接粘贴进 `option (grpcapi.v1.method)` 的 `method_spec_text`……183 项全部经真实 `prototext.Unmarshal` + `policy.ValidateWith` 验证通过”；附录 A（1278 行）同；§7 阶段 3（1221 行）“policy 直接从 JSON 读入填充，杜绝手写走样；`label`/`exposure` 按 §4.3 补齐”。
- **反证**：
  1. 运行 `twmod/cmd/advtest/main.go`（`GOWORK=off GOFLAGS=-mod=mod go run ./cmd/advtest`），用真实的 `domainauth.PolicyRegistry()` 与 `domainauth.PolicyVocabulary()` 调 `policy.ValidateWith` 并检查 `MethodSpec` 字段：
     ```text
     ValidateWith REAL TW vocab FAIL RuntimeVariablesService.ListRuntimeVariableSets:
       scope resource "runtime_variables" is not in vocabulary domain "scope"
     ...（同类共 7 条非匿名 RuntimeVariables RPC）
     [1] total=183 exposureUnspecified=183 labelEmpty=183 ValidateWith(TW PolicyRegistry+PolicyVocabulary) FAIL=7
     ```
  2. 原因：`internal/domain/auth/policy.go:59,63-68` 的 `ScopeRuntimeVars` 仍是 `"runtime_vars"`，`AllScopeResources` 与 `ScopeVocabularyResources()` 没有 `"runtime_variables"`；而 `scope.Kind.Validate`（`grpcapi/policy/scope/scope.go:70-71`）校验 `vocab.Contains("scope", resource)`。终稿 §4.3.4 只写了存量 DB Key scopes SQL 迁移和 `ScopeVocabulary` canonical 语法，**没有写把 `ScopeRuntimeVars` 常量与 `AllScopeResources` 改为 `runtime_variables`**。
  3. 183 条 `method_spec_text` 都只有 `policy {...}`，无 `exposure` 无 `label`。实测把这些 MethodSpec 原样交给 `policy.Build`（无 service/file 默认 exposure）：
     ```text
     [2] policy.Build ... err != nil -> true
         sample err: policy build failed, 6 violation(s):
         - method /torchwood.server.v1.APIKeysService/CreateAPIKey: missing exposure (no method/service/file exposure)
     ```
     对应源码 `grpcapi/policy/build.go:300-306`。且 §4.3 **根本不存在 exposure/label 取值表**，阶段 3 说“按 §4.3 补齐”无处可查；`exposure` 不是纯装饰（`ExposurePublic/Internal` 影响 `policy.Build` 对流式方法的 HTTP 暴露断言及 surface/openapi 面）。
  4. 若按 §4.3.1“整文件退役 `View()`/`Views()`”，生产 `ProvideScopeVocabulary`（`cmd/server/internal/runtime/provides.go:82-83`）仍调用 `domainauth.VocabularyFromPolicies(set)`，后者当前第一行就是 `Views(set)`（`policy.go:98-102`），失败时返回**只含 `*`/`all` 的空词表**——`APIKeys.CreateInternal`（`internal/app/server/apikeys.go:100`）用它校验 `vocab.Valid(s)`，会导致除 `*`/`all` 外所有 API Key scope 创建全部 400。同时当前 `VocabularyFromPolicies` 构造的 `v.valid` 是 `{res, res+"."+op}`（`policy.go:119-120` 点号形式），与终稿 canonical 冒号 `resource:op` 不一致。Q-15 虽提到 `ScopeVocabulary` 改读 IR，但未列出 `provides.go` 与 `Valid()` 同步改造，极易漏改。

- **具体攻击/故障场景**：按阶段 3 脚本从 JSON 自动生成 proto 后，`buf build` 过了但服务启动 `policy.Build` 全量报 `missing exposure`；补齐 exposure 后又因 `runtime_variables` 不在 `ScopeVocabularyResources` 报词表错误。开发者若只改 `ScopeVocabularyResources` 而没删 `Views` 依赖，启动 `Views` panic/`AssertSemantic` 失败；若粗暴让 `VocabularyFromPolicies` 在 `Views` 报错时返回 fallback 词表（现状代码），所有非 `*` Key 创建接口瘫痪（业务侧表现为“后台建不了 API Key”）。

- **最小修复建议**：把 JSON 的每个条目升级为完整 MethodSpec（补齐 `exposure`、`label`，`StartChallenge` 补 `metadata: {"authz_mode":"branch"}`），或在 §7 明确由生成脚本按固定映射表生成 `exposure/label` 并给出映射表；同步把 `ScopeRuntimeVars`/`AllScopeResources` 加 `runtime_variables`；在 CI 用 `domainauth.PolicyRegistry()` + `domainauth.PolicyVocabulary()` 跑 `policy.Build`（含 `exposure`）而不是只 `ValidateWith`；明确 `VocabularyFromPolicies` 改为直接遍历 `set.Operations()` 的 `Operation.Policy` 收集规范化 `resource:op` scope（同时保留 canonical 匹配与点号向后兼容转换）。

---

#### M-02 `StartChallenge` 的 `branchDecider` 触发开关 `metadata` 不在 JSON 里，缺 purpose/未知分支行为未定，默认路径外层 `anonymous` 直接放行到 handler

- **严重度**：Medium（当前两个受保护分支的 app use-case 内仍有 `requireUser` 兜底，未造成直接匿名提权；但策略与 OpenAPI 契约层失效、单一事实源名不副实）
- **证据级别**：`【实测复现】`（外层 anonymous policy 默认链放行）+ `【源码实证】`
- **终稿原主张**：
  - §4.1.3（318 行）：外层 `method` policy = `anonymous: true`；“`branchDecider` **仅在方法外层标记 `metadata: {"authz_mode": "branch"}` 时启用**”；按请求 `purpose` `oneof` 分支名查 `branchPolicies` 替换 `Operation.Policy`。
  - §4.3.1/Q-15、附录 A：183 项 JSON 为唯一权威、脚本直填，禁手写走样。F-01（176 行）说写入 `metadata: {"authz_mode": "branch"}` 标记 `StartChallenge`。
- **反证**：
  1. JSON `AuthService.StartChallenge.method_spec_text` 实测只有 `policy { anonymous: true }`，**`metadata` 字段在全 183 条中出现 0 次**（M-01 的 prototext 解析亦证实 `label/exposure` 0，`metadata` 同理 0）。按附录 A“脚本从 JSON 直填 option，禁手写”的流程生成的 proto **不会有 `metadata`**；F-01 只负责透传 descriptor option 中存在的 metadata，不会凭空生成业务键。`policy/build.go:332-348` 在 v0.6.0 中 `Operation.Metadata` 也只来自 `preset`（非 `MethodSpec.metadata`）。
  2. 因 `metadata` 缺失而 `branchDecider` 未启用时，拦截器执行链按外层 `anonymous` 判定放行，且 `AuthInterceptor` 因 `i.policies.IsAnonymous` 为 true 走 `servePublic`（`internal/api/interceptor/jwt.go:204-205,254-276`）。实测用 `branchDecider` 缺失/未激活的同链配置跑匿名请求：
     `CHAIN StartChallenge anonymous request, method_spec_text metadata nil -> default RequirementDecider on outer policy: reachedHandler=true err=<nil>`。
  3. 终稿未规定 `purpose` 为 nil（oneof 未设置/JSON `{}`）或分支名不在 `branchPolicies` map 时的 fail-closed 行为。若实现者写“查不到分支子策略就回落外层 `Operation.Policy`（anonymous）”，任何畸形/缺分支请求都会跳过子策略授权到达 handler。另外子策略声明写“`principal_kind(user)` **或按源精确 policy**”（316 行），给实现留了两套不一致的授权标准；而 Q-02（1236 行）又固定子策略为 `principal_kind(user)`。
  4. OpenAPI 的 `x-authz-branches` 与 `SecurityMapper`（319 行）也依赖识别 branch 模式；metadata 缺失会让 OpenAPI 把 `StartChallenge` 整体标成匿名公开，外部 Agent 按匿名文档调用 `email_verify` 失败。
  5. **防住的部分（如实记录）**：当前 `CreateVerification`（`internal/app/client/verification.go:37`）和 `CreateOAuth2LinkSession`（`internal/app/client/oauth2.go:82`）都在首行调 `a.requireUser(ctx)`，且 `CreateVerification` 在 `verification.go:41-46` 强制 `projectID == p.ProjectID`，所以即便 `branchDecider` 被绕过，匿名请求仍会被 use-case `requireUser` 拒绝。这是“应用层兜底救场”，不代表终稿的分支授权设计成立（一旦后续新接分支或改用例未保留 `requireUser` 即直接失守）。

- **具体攻击场景**：阶段 3 按 JSON 脚本生成 proto → `metadata` 为空 → 服务装配的 branchDecider 包装器判定 `req.Operation.Metadata["authz_mode"] != "branch"` 直接委托外层 `anonymous` → 权限矩阵测试与 OpenAPI 生成只看外层 `policy`，把 `email_verify`、`oauth_link_authorize` 标成匿名公开端点。此外，因为外层 policy 是 `anonymous`，若下游审计/限流分类逻辑按 `Operation.Policy.Anonymous` 判定“非匿名写”来记审计（见 M-10），`StartChallenge` 中要求登录的敏感发起分支在成功响应上会被当成“匿名成功操作”漏记审计，与源 `CreateVerification`（非 anonymous 策略、会被记审计）的审计覆盖不一致。

- **最小修复建议**（改 §4.1.3、JSON `method_spec_text`、Q-02 与 §4.3.3）：
  1. 在 `StartChallenge` 的 JSON `method_spec_text` 和 proto option 中显式写 `metadata { key:"authz_mode" value:"branch" }`（prototext map 语法）并在 preflight 反向断言“凡是 `StartChallenge`/`authz_mode=branch` 期望集合中的方法，其 `op.Metadata` 必须存在且分支 map 非空”，缺失则启动失败（**fail-closed，而非退回外层 policy**）。
  2. 明确规定 `purpose` 未设置、oneof 非预期类型、查不到子策略一律 `Deny(InvalidArgument/PermissionDenied)`，绝不回退外层 anonymous；子策略只用源精确策略（不并列二选一）。
  3. 审计准入对 `metadata.authz_mode=="branch"` 的方法按**分支子策略是否匿名**判断写操作，确保 `email_verify`、`oauth_link_authorize` 等敏感分支无论成功失败都落审计并脱敏。

---

#### M-03 §4.3.3 固定拦截器链序与 `grpcapi/interceptor` 硬编码 `Order` 常量和 `Last=Validate` 约束直接冲突；gRPC 的 API Key 失败限速器确认未接线

- **严重度**：Medium
- **证据级别**：`【源码实证】`
- **终稿原主张**：§4.3.3（662 行）：固定链序 `ClientInfo → Authn → Authz → RateLimit → Validate → Audit → Usage → Handler`；§4.3.2（658 行）：“确认注入 `WithAPIKeyFailThrottle`（A 发现 `grpc.go:85` 装配处可能未把 API Key 失败限流器接上——实施时先查）”。
- **反证**：
  1. `grpcapi/interceptor/chain.go:25-33` 定义并依赖常量顺序：`OrderRateLimit=40, OrderAudit=50, OrderUsage=60, OrderAuthz=70, OrderValidate=80`（升序=执行顺序）。`AssembleWith`（`chain.go:72,89-92`）**不排序，直接校验 `st.Order < prev` 返回错误** `"order ... goes backwards"`。同时 `DefaultChainOptions()`（`chain.go:53-58`）写死 `First: StageClientInfo, Last: StageValidate`。终稿要求的顺序 `Authz(70) → RateLimit(40)` 与 `Validate(80) → Audit(50)/Usage(60)` 在默认常量与默认 `ChainOptions` 下**双重不合法**。
  2. 终稿 20 项 F 提案（§3.1 F-01~F-20 表）**没有任何一项修改 `grpcapi/interceptor/chain.go` 的 Order 常量或 `DefaultChainOptions`**（F-03 只改 `policy`/`server`/`guard` ExtraRoute 相关）。实施者若用 `AssembleWith(DefaultChainOptions(), ...)` 按终稿顺序拼装，编译后的服务在装配期直接返回 error 无法启动。虽然 `Stage.Order` 字段可手填自定义整数并自造 `ChainOptions` 绕过，但终稿未指出这一点，且 `cmd/server/internal/runtime/grpc.go` 装配处注释仍强调受 `server.New` 校验链约束（`grpc.go` 链与 `grpcapi/server.New` 的 `validateAuthChain` 约定）。
  3. §4.3.2 怀疑的 `WithAPIKeyFailThrottle` 未接线**经核实属实**：`cmd/server/internal/runtime/grpc.go:85-91` 构造 `authInterceptor` 后只调了 `.WithLogger` 和 `.WithDenyAuditSink`，直到 127 行组装 chain 都没有 `.WithAPIKeyFailThrottle(...)`；而 `jwt.go:107-114` 明确 `apiKeyFailLimiter == nil` 时直接 `return nil` 不限速。非匿名 gRPC 端点上伪造 `X-API-Key` 爆破在 Authn 阶段就失败返回（`jwt.go:215-233`），走不到 `RateLimit`（在 Authn 之后），因此连通用 IP 限流都碰不到，只剩未接线的 `apiKeyFailLimiter`（其内部本身也是 Redis 故障 fail-open，`jwt.go:109,123-125`）。终稿仅写“实施时先查”，未把它列为必修安全门禁。

- **具体攻击场景**：按阶段 1 装配新链时 `AssembleWith` 直接报错（故障暴露早，但阻碍实施，开发者可能为省事改成保留 Authz 在 RateLimit/Audit 之后的旧链序或去掉 `DefaultChainOptions` 顺序断言，导致 §4.3.3 声称解决的“401/403 未授权调用被 Audit/Usage 计数”继续存在——`usage.go:47-50` 对 handler 返回的任何结果包括 err 都会 `observe` 计量）。安全方面，在 API Key 限速未接入期间，分布式 IP 对 7 天/高熵 Key 爆破虽概率极低，但无效 Key 洪泛可直接打满 `api_keys` DB 哈希查询连接池（`validator.go:144-148` 每次失败都查库），无 Redis 前置拦截。

- **最小修复建议**：在 F 表新增（或写入阶段 1 本仓改造）`grpcapi/interceptor` 链常量调整项，把 `OrderAuthz` 提前到 `OrderRateLimit` 前、把 `OrderValidate` 移到 `Audit/Usage` 前（例如 ClientInfo=20, Authn=30, Authz=40, RateLimit=50, Validate=60, Audit=70, Usage=80），同步更新 `DefaultChainOptions` 的 `Last`（如果 Validate 提前则 `Last` 应改为 `Usage` 并明确 `Validate` 不再是 last，或者保持 `DefaultChainOptions` 不使用、显式给 `ChainOptions{First:ClientInfo, Last:Usage}`）；写死单元测试断言实际执行顺序等于 §4.3.3。另在阶段 0 立即给 `grpc.go` 接上 `WithAPIKeyFailThrottle` 并加装配回归测试，而不是留到“先查”。

---

#### M-04 `guard.AssertRouteTable` 是吃 `testing.TB` 的测试专用断言（内部 `t.Fatalf`），被终稿放进服务端生产 `preflight`；裸路由集合漂移（15 vs 18~21）与 `RouteInfo` 来源也脱节

- **严重度**：Medium
- **证据级别**：`【源码实证】`
- **终稿原主张**：§5.6.3 第 5 步（987 行）把 `guard.AssertRouteTable`（“gRPC 方法与 15 条裸 HTTP 路由策略全覆盖”）作为进程启动 preflight 的同步阻塞门控；§4.3.5（685 行）说“启动 `preflight` 用 `policy.Set` 与 `guard.AssertRouteTable`（F-03）断言每条裸路由都有策略条目”；F-03（187 行）计划给该函数加 `KindHTTP` 反向完整性选项。
- **反证**：
  - `D:/Codes/qiulin/deeplooplabs/grpcapi/guard/route.go:32-35` 的签名是 `func AssertRouteTable(t testing.TB, routes []surface.RouteInfo, o RouteTableOptions)`，第 33 行**无条件调用 `t.Helper()`**，后续失败全部走 `t.Fatal`/`t.Fatalf`（41、110 行）。`testing.TB` 含未导出方法，业务代码无法在测试外实现自己的 `TB`；传 `nil` 在第 33 行直接 panic；即使传 `&testing.T{}` 零值，`t.Helper()`/`t.Fatalf` 对未初始化 T 的行为是 panic 或 `runtime.Goexit()`（杀调用 goroutine 而非返回 error 让 `preflight` 干净中止）。
  - 该函数检查的 `routes` 是 `[]surface.RouteInfo`，要求 `r.Source` 只能是 `"proto"` 或 `"extra"`（`route.go:81-105`），并通过 `o.Policies.Get(r.ID)` 查策略。Torchwood 当前自定义网关 `cmd/server/internal/runtime/grpc_gateway.go` 用的是 **grpc-gateway 原生 `runtime.ServeMux`**（`grpc_gateway.go:81`），自己维护 `register` 列表（97–145 行）并调 `mux.HandlePath` 挂裸 handler（129–160 行），**不是 `grpcapi/server.Server`**，没有现成的 `server.Routes()` 产出 `surface.RouteInfo`。此外 `guard/route.go:74` 用 `r.ID` 作为 `Policies.Get` 的 key，而 F-03 提案（187 行）写的是“`KindHTTP` `Operation` 必须有对应路由”——需自定义映射保证 `Operation.ID`（如 `"POST /v1/..."`）与 `RouteInfo.ID` 严格一致，否则所有裸路由报 policy not found。
  - “15 条”硬编码漂移如 B-02 第 5 点所述：现有 15 = 文件 9 + OAuth 2 + 支付回调 1 + 函数 trigger 2 + well-known 1（`file_handler.go:130-139`、Grep 确认各 `Register` 的 `HandlePath` 数量）；§6.2.2 把 well-known 扩为索引/openapi/tools/单工具 schema 4 层（增加 3 条路径模板），§6.3.2 再加 3 条运维流路由，实际裸路由达 **18~21 条**，仍按“15 条”写死断言会直接把新增的运维流路由排除在反向覆盖保护之外。

- **具体攻击/故障场景**：按 §5.6.3 在 `preflight` 中调 `guard.AssertRouteTable(nil, ...)` → 启动即 panic（预检根本没起到“带明确错误文案拒绝启动”的作用）；若封装成捕获 panic 或造测试 T → 预检语义诡异。若用一份旧的 15 条 `RouteInfo` 列表应付启动守卫，那么新增的 `:export`/`:import` 和 well-known 子路由未声明 `KindHTTP` 策略也能正常启动，攻击面恰好落在最危险的导入导出端点上。

- **最小修复建议**：在 F-03 或本仓自实现中**新增返回 `error` 的纯函数校验器**（如 `guard.ValidateRouteTable(routes, opts) error`），测试版 `AssertRouteTable(t, ...)` 仅作为它的薄包装；生产 `preflight` 只调返回 error 的版本。裸路由清单在唯一注册函数处同步收集为 `[]RouteSpec` 并据此生成 `KindHTTP` Operation，守卫断言该集合与 `policy.Set` 中全部 `KindHTTP` Operation **双向一一相等**（集合长度与 ID 均自动派生，禁止写死 15）。

---

#### M-05 `deprecated` 属性写白名单只加在 `buildInsertParts`/`buildUpdateParts`，漏掉 `buildIncrementParts` 与 `buildArrayParts`——旁路主体/短路分支仍可通过 `increment` 和 `array_updates` 改写已软删列

- **严重度**：Medium
- **证据级别**：`【源码实证】`
- **终稿原主张**：§5.4.3 第 1 点（884 行）：写路径白名单“`buildInsertParts`/`buildUpdateParts` 不再只校验 key 的标识符语法，而是严格校验 `key ∈ activeAttrs` 集合……`PlatformAdmin`/`System` 短路分支同样校验 `activeAttrs`（管理面要改已软删列的值，必须先 `restore_attribute` 恢复）”。并承诺对 `ErrAttributeDeprecated` 映射为 `FailedPrecondition/InvalidArgument` 而非 500。
- **反证**：
  1. `buildUpdateParts` 的循环是 `for k, v := range doc.Data`（`internal/infra/documentdb/postgres_document_crud.go:927-932`），**只处理 `Data` map**，签名只有 `(doc, updatedBy, vectorCols)`，不接收 `activeAttrs`。
  2. 同一 `updateDocument` 事务里，`increment` 和 `array_updates` 分别由独立 builder 生成 SET 子句（`postgres_document_crud.go:558-566` 先 `buildUpdateParts(doc...)` 再 `buildIncrementParts(update.Increment)`，572 行后取 `buildArrayParts`）。`buildIncrementParts`（`internal/infra/documentdb/postgres_permissions.go:218-229`）只调 `validateDataKey(k)`（标识符语法）不检查属性状态；`buildArrayParts`（`postgres_permissions.go:232-249` 起）只校验列存在与 `attr.Array`（及类型），没有 `activeAttrs` 判定。
  3. 现有 `lifecycleViolation` 本来在应用层同时检查 `data/increment/array_updates` 三个键集（`postgres_document_crud.go:504-518`；`schema_evolution.go:100-110` 对 `AttrStatusDeprecated` 返回 `ErrAttributeDeprecated`），但它在 `!principal.BypassesDocumentACL()` 分支里——**Bypass 主体（`PlatformAdmin`/`System`）在 506–519 行直接跳过**。如果按终稿设想“把校验统一收进 `buildInsertParts`/`buildUpdateParts` 治本”（并删掉重复的 `lifecycleViolation` 或以为白名单已覆盖所有写通道），非 data 的两个 builder 就没有任何 `activeAttrs` 检查。即使保留 `lifecycleViolation` 给非 bypass 用，终稿点名的“`PlatformAdmin`/`System` 短路分支同样校验 `activeAttrs`”在 `increment`/`array_updates` 上依然落空（除非 bypass 继续单独查 `lifecycleViolation` 且错误码已映射）。
  4. 另外 `schema_evolution.go:107` 返回的是 `fmt.Errorf("%w: %q", ErrAttributeDeprecated, k)`，而终稿要求映射成 `FailedPrecondition/InvalidArgument` 不落成 500/Unknown——终稿§5.4.3 提到了映射目标，但未给 `p.mapError` 需要注册 `ErrAttributeDeprecated` 的具体落点；若只在 `buildInsertParts` 返回裸 `ErrAttributeDeprecated` 而未改 `mapError`，仍会落成 Unknown/500（终稿自己把“落成 500”列为要修病灶，实现细节未闭环）。

- **具体攻击/故障场景**：集合内某个数组列 `tags` 或数值列 `score` 被管理员标记为 `deprecated`（应用已承诺写屏蔽、值冻结，等待观察期后 `retire`）。持有平台管理会话（`PlatformAdmin=true`，走 Bypass 分支）或内部 `SystemPrincipal` 路径的调用方（或上层代码未过滤字段直传结构化请求）发 `UpdateDocument` 带 `array_updates: {"tags": ...}` 或 `increment: {"score": 1}`（data 为空），`buildUpdateParts` 无键可拦，递增/数组追加 SQL 成功写入已废弃列；如果之后执行 `restore_attribute` 恢复该列，本应冻结的旧数据已被悄悄篡改，破坏软删回滚完整性。

- **最小修复建议**：在 §5.4.3.1 明确 activeAttrs 校验**唯一入口放在 `updateDocument`/`upsert`/`bulk`/`execute-tx` 拼装最终 SET 子句之前**（覆盖 `doc.Data` 的 keys + `update.Increment` 的 keys + `update.ArrayUpdates` 的 keys），或者给三个 builder 都传入同一个 `activeKeySet` 并统一在事务内（含 bypass）调用；禁止用“删掉 `lifecycleViolation` 换 builder 局部校验”的方式。同时指明在 `p.mapError` 中把 `errors.Is(err, ErrAttributeDeprecated)` 显式映射为 `codes.FailedPrecondition`（附 `ErrorInfo` 域码），加 increment/array_updates 专门回归用例。

---

#### M-06 `deprecated` 属性历史数据剥离只覆盖网关/`ListChanges`/WS，漏掉 webhook CloudEvent 已物化 payload、函数队列 `queue_payload` 与死信重驱——外部接收方仍收到已软删字段

- **严重度**：Medium（敏感属性隐私/数据最小化承诺被旁路）
- **证据级别**：`【源码实证】`
- **终稿原主张**：§5.4.3 第 2 点（885 行）：“保留现有 Get/List/KNN 的 `deprecated` key 剥离……补齐 Bulk 写后事件载荷与历史 outbox/`ListChanges`/WS 实时重放事件载荷的 `stripDeprecated`（……出网关/WS 前按当前 collection 的 `active` keys 再过滤一次……）”。
- **反证**：
  1. 物化扇出方案里，webhook 接收到的内容**不是每次发送时去 outbox/DB 现读现投影**，而是 fanout 事务内就写入 `webhook_deliveries` 行并持久化完整 JSON payload：现有代码 `internal/app/webhooks/deliveries.go:113-149` 的 `CreateDeliveries` 收 `Data` 字符串，第 142 行 `ev := buildCloudEvent(id, cmd.Envelope, cmd.Data)`，144 行 `json.Marshal` 后存进 `Delivery.Payload`（注释第 4 行：“payload = CloudEvents 1.0 structured mode 信封整体”）。之后发送循环只是按 `Payload` 原样 POST，`RedeliverDelivery`（`deliveries.go:82-99`）更是把已落库的 `Payload` 重置为 pending 直接重发。网关/`ListChanges` 出口的 `stripDeprecated` **永远碰不到 `webhook_deliveries.payload`**。
  2. 函数事件触发同样把完整 `queueMessage`（含 `Source`/`Data`/`TriggerEnvelope`）在物化时序列化进 `function_invocations.queue_payload`（§5.5.4 934–935 行：“把完整 `queueMessage`……逐字节一致）序列化存入 `queue_payload`”）。外部函数运行时收到的是队列 payload 原文，也不经过 API 网关 `stripDeprecated`。
  3. 终稿 §5.5.6（955 行）死信重驱 `ReplayDeadLetter` 明确规定：“事务内 `FOR UPDATE` 锁死信行 → **反序列化原 `Envelope`** → 同一事务中调 `MaterializeSingleEvent` 对两组各补物化一次”。死信表里的 `Envelope` 是软删前入库的原始快照；重驱时也未要求先按当前 `activeAttrs` 过滤 `Envelope.Data`，会直接物化成含软删字段的新 webhook 投递与函数调用。
  4. 即便在 outbox 物化时按当前 `activeAttrs` 过滤，仍要注意**属性是后来才 `deprecated` 的**：如果只在 `ListChanges`/WS 读取时过滤，已提前物化但尚未发出的 `pending` webhook 行和已入队未消费的函数消息仍在外发旧字段；若只在出口网关过滤，外部渠道根本不在网关内。必须两处都覆盖（物化入口 + 外发前按当前 catalog 过滤，或在投递发送函数里按 `project/collection` 过滤 payload data 一次）。

- **具体攻击/泄露场景**：开发者将存放敏感字段（如 `internal_cost` 或某 PII 列）的属性 `price_internal` 标记为 `deprecated`，认为字段立即对所有外部读取面屏蔽（终稿把它宣传为“软删闭环”）。此前 24h outbox 留存窗内积压的事件、被重试多次还在退避队列中的 `pending` webhook 投递、运维调用 `ReplayDeadLetter` 重放的死信、以及函数队列中尚未消费的旧消息，仍会把 `price_internal` 值发送到外部 webhook URL 和函数运行时日志中，造成第三方泄露。

- **最小修复建议**：在 §5.4.3 增加第 4 条出口清单：① `CreateDeliveries`/物化写 `webhook_deliveries` 前对 `Data` 按当前 `activeAttrs` 过滤；② 函数物化构造 `queue_payload` 前对 `Data`/`TriggerEnvelope` 过滤；③ `MaterializeSingleEvent`（含 `ReplayDeadLetter` 调用路径）统一走同一 `StripDeprecatedPayload(projectID, databaseID, collectionID, data)`；④ Webhook 实际发送前（读取 payload 准备 POST 处）与函数队列消费执行前再做一次轻量兜底过滤（或在发送前清理存量 pending 行的历史 payload，至少文档声明存量投递需清队列）。为这三条外部出口补“软删前后均不外泄旧字段”测试。

---

#### M-07 删除 `catalog_collections.physical_name` 列只点名改 `rls_policy.go`，漏掉 `tw_set_document_acl` 函数体及多处 SQL/model；同时 `tw_set_document_acl` 的 update 修复谓词与错误映射定义不精确

- **严重度**：Medium
- **证据级别**：`【源码实证】` + `【实测复现】`（update 谓词分歧 SQL 实测）
- **终稿原主张**：
  - §5.1 第 3 点（793 行）：去 `catalog_collections.physical_name` 冗余列，“`rls_policy.go` 中 `cc.physical_name = ...` 全部改为按 `(project_id, database_id, collection_id)` 定位 catalog 行”。
  - §5.3.1（838–840 行）：`tw_set_document_acl` 函数改为内部断言 `update` 权限，“不满足时返回 `n=0`，Go 侧把 `n==0` 精确映射为 `codes.PermissionDenied`（不能笼统落成 `NotFound` 或 `Internal`）”。
- **反证**：
  1. `physical_name` 引用不止 `rls_policy.go`：
     - SQL 函数体内 `db/migrations/000004_rbac_rls_roles_sig.up.sql:263`：`AND cc.physical_name = p_table`（第 259–263 行 `SELECT cc.document_security, cc.permissions ...`）。终稿 §5.1 基线合并与 §5.3.1 修函数时均未点名把 `cc.physical_name = p_table` 改为 `cc.collection_id = p_table`（注意：collectionID 已是物理表名，`postgres_collection_ddl.go:123` 注释确认 `physical_name` 是 `collectionID` 的冗余投影）。若基线删列而漏改函数体，所有非 bypass 的 ACL 替换在函数执行到该查询时抛 `42703 undefined_column`。
     - 其他非测试代码硬引用：`internal/infra/documentdb/grants_reconcile.go:80-81`（`SELECT ... physical_name ... ORDER BY ... physical_name`）、`schema_reconcile.go:132-134`（同）、`postgres_catalog.go:173`（`Column("physical_name")`）、`internal/infra/bun/model/document.go:32`（`PhysicalName string bun:"physical_name,notnull"`）、`export.go:66`（manifest 字段）。终稿删列清单遗漏了这些编译/SQL 点（若只改 catalog 查询而漏改 `schema_reconcile.go`/`grants_reconcile.go` 的原生 SQL，则相关启动/运维调用报 `42703`）。
  2. `tw_set_document_acl` 的“update 权限谓词”写法有两种结果：`rls_policy.go:69-72` 的真实 RLS UPDATE USING 是 **`CASE WHEN docsec THEN public.tw_can(_acl, roles, 'update', coll_update) ELSE coll_update END`**，不是裸 `tw_can`。实测在 PG 中：
     `SELECT tw_can(ARRAY['read:bob'], ARRAY['bob'], 'update', true)` 返回 **`f`**，而对应 `rls_policy` 的 `docsec=false` CASE 分支返回 **`t`**（因为 `tw_can` 的集合回退只在 `cardinality(acl)=0` 时成立，000004:170）。若实现者直接把函数里的 `tw_visible` 换成 `tw_can(v_acl, roles, 'update', ...)` 而不带 `CASE docsec`，在 `document_security=false` 集合里凡是带有非空 `_acl`（例如 owner ACE）的文档，用户明明有 RLS 更新数据列的权限（`UPDATE` 语句已成功 `RowsAffected=1`），随后 `tw_set_document_acl` 却返回 0 → **合法 update 在 ACL 替换步报错**（虽然回滚，但导致带非空 ACL 的行在 `docsec=false` 集合下无法正常更新 ACL/资料）。
  3. Go 侧现有 `setDocumentACL`（`internal/infra/documentdb/postgres_exec.go:77-86`）对 `n != 1` 返回 `fmt.Errorf("set document acl: expected 1 row, got %d", n)`（裸 error），`RoleSystem` 直写分支（68–74 行）同样返回裸 `fmt.Errorf`；上游 `upsert`（`postgres_document_crud.go:358-361`）又包一层 `fmt.Errorf("replace upserted acl: %w", err)`。终稿写“`n==0` 映射 `codes.PermissionDenied`”，但没规定区分“行不存在（应 NotFound/保持 404 防枚举）”与“无 update 权限（PermissionDenied）”，也没规定去掉这两层 `fmt.Errorf` 裸错误包装改用 gRPC status。

- **具体攻击/故障场景**：
  - 基线删列后若漏改 `tw_set_document_acl` 中的 `cc.physical_name`：所有普通用户改自己文档 ACL / upsert 更新权限失败；开发者若从报错日志临时热修 SQL 函数，容易出错且缺乏审计测试。
  - 权限语义陷阱：原 BUG-03 是“可读即可改 ACL”。改为 update 校验后，若返回 `PermissionDenied` 给不可见行（而非统一 `n=0` 映射），调用者能通过 403 vs 404 差异**枚举某文档 ID 是否存在但不可见**（原来 `tw_set_document_acl` 注释 230–231 行特意规定“不可见/行不存在均 RETURN 0”以防枚举，而 `rls_policy.go` SELECT 0 行也防枚举）。终稿要求把 `n==0` 映射为 `PermissionDenied`，反而打破了原本“不可见与不存在统一”的防枚举约定。

- **最小修复建议**（改 §5.1 第 3 点与 §5.3.1）：
  1. 在删 `physical_name` 的改动清单中明确列出并测试 `tw_set_document_acl` 基线函数体（改 `cc.collection_id = p_table`）、`grants_reconcile.go`（或按 §5.4.1 删除该启动扫描后同步清理）、`schema_reconcile.go`、`postgres_catalog.go`、`bun/model/document.go` 与 `export.go`（manifest 字段保留但由 `collection_id` 填充，导入忽略），加全仓 SQL 编译与集成测试。
  2. `tw_set_document_acl` 内权限判定写死与 `tw_update` policy 完全一致的表达式：`CASE WHEN v_docsec THEN public.tw_can(v_acl, v_roles, 'update', v_coll_update) ELSE v_coll_update END`（把 `v_roles` 只取一次 `tw_roles()`），并写 SQL 级等价测试与 RLS `tw_update` 对拍。
  3. 错误语义：函数内部不可见与不存在继续统一返回 `0`；**保留防枚举**——对外统一返回 `PermissionDenied`（或 `NotFound`，二选一并全文一致），不要混用 403/404 区分可探测状态；Go `setDocumentACL` 直接返回 `status.Error(codes.PermissionDenied, ...)` 并删除中间 `fmt.Errorf` 包装（或 `mapError` 透传 `GRPCStatus`），同时对越权直调 SQL 的测试断言“只读用户返回 0 且行 `_acl` 不变”（BUG-03 测试要验证结果，而非只验证 SQL 没报错——实测 T1 中未修复前返回 `rows_updated_by_readonly_user=1`）。

---

#### M-08 Scope 存量迁移 SQL 的“其余点号写操作同理映射为冒号”会把实例级 scope `databases:<id>.read` 破坏成三段冒号；`resource` 实例作用域提取字段顺序与合并路径参数存在错配

- **严重度**：Medium
- **证据级别**：`【源码实证】` + `【逻辑推演】`
- **终稿原主张**：§4.3.4（671–676 行）：“实例级 scope 的既有格式 `<res>:<id>[.<op>]` 按专用实例解析器识别……迁移 SQL 把旧 scope token 逐个映射为 canonical `resource:op` 新 token（……其余点号写操作同理映射为冒号，已规范的保持不变）”。`ParseScopeToken` 要先按实例 scope 严格模式匹配，不能把简单 `resource:op` 两段式误拆成实例 ID。
- **反证**：
  1. 库 `scope` 解析器（`grpcapi/policy/scope/scope.go:203-210`）`splitToken` 优先 `cutLast(token, ":")`。对合法实例 scope `databases:blog123.read`：按冒号切 → res=`databases`、seg=`blog123.read`；若迁移 SQL 用 `replace(token, '.read', ':read')` 或按“把 `.` 替换为 `:`”的简单 SQL 更新处理 `.read` 后缀，就会变成 `databases:blog123:read`。此后 `splitToken` 用最后一个冒号切出 res=`databases:blog123`、op=`read`，与实例门要求的资源名 `databases` 不符（`resource.go:174-176` `if res != resource { continue }`）→ **该 API Key 的实例级授权全部失效**。
  2. 库 `scope.Kind` 本身接受**点号操作 scope**（`scope.go:174-176,207-209` 明确“为兼容 v2/torchwood 的 resource.op 形态，当点号后缀是已知 op 时也接受 `notes.write`”，`Set.satisfies` 匹配 `databases.read` 已能通过 `databases:read`）。也就是说普通 `{res}.{op}` 在库执行层根本**不需要为了授权通过而迁移成冒号**，迁移 SQL 的不必要改写反而引入实例 token 损坏风险；真正需要修的是 Torchwood 自己的 `ScopeVocabulary.Valid`（`policy.go:119-120` 只把点号加进 `valid`）与 `HasScope`（`internal/domain/shared/principal.go:144-153` 裸 `s == scope` 字符串比较）。终稿 BUG-08 说 `ParseScopeToken` 把 `databases:read` 误解析成实例 ID——这与库 `scope.splitToken` 解析 `databases:read` 是**同一种分隔符形态**直接冲突：一旦允许 `<res>:<id>`（如实例 id 恰好叫 `read`，`resource.go:25` 注释已提示避免把 `read/write/admin` 用作实例 ID）与 `<res>:<op>` 共用冒号，语法层无法单靠字符串无损区分二者，必须有显式规则（例如禁止 `read/write/admin` 作实例 ID 的约束同步写进 `ValidateScopeTargetID`）。当前代码 `ValidateScopeTargetID` 是否拒绝名为 `read` 的实例 ID 未被终稿证明（`registry.go` 注释只声明了格式约定）。
  3. `InstanceTargetID`（`internal/domain/auth/registry.go:74-98`）按固定字段顺序 `database_id → bucket_id → id` 取**第一个非空字段**，不识别 `project_id` 或 `{id}` 路径名到 `bucket_id` 的映射。终稿一些带 `resource(storage:read)` 组的方法路径参数是 `{id}`（如 `GetBucket` `/v1/storage/buckets/{id}`，#78，468 行）或 `{collection_id}`（Databases 方法 `database_id` 都在，多数一致；`GetBucket` 若请求字段只有 `id` 则 `InstanceTargetID` 读 `id` 恰好能取到，但 `UploadViaHTTP` 裸路由用 `TargetedRequest` 才能传 bucketID）。一旦 handler 请求消息同时含 `id`（如 collection/bucket 通用 `{id}`）和 `database_id`，`InstanceTargetID` 优先取 `database_id`——对 `GetCollection`（有 `resource(databases:read)`）实例门检查的是 `database_id` 而非 `collection_id`，这是源设计语义（database 实例 scope），尚可自洽；但合并后若某 RPC 的 `id` 含义从源 server 的 databaseID 变成了别的实体，实例门就会检查错对象。机器核对 183 条 policy 中 `resource(databases:...)`/`resource(storage:...)` 分布与请求字段对齐：终稿附录 A 自己警告“请求字段须对照 `tw_proto_dump.json` 逐一落字段号，不能凭摘要省略字段”，而 `InstanceTargetID` 对字段名的硬编码优先级正是此类“字段名漂移即改变鉴权输入”的敏感点。

- **具体攻击/故障场景**：运维执行 §4.3.4 的迁移 SQL，把持有实例限定 Key（scopes=`["databases:blog.read"]`）批量改写为 `"databases:blog:read"`。迁移后 `scope` 操作门可能因 `splitToken` 得到奇怪 op 而误配，`resource` 实例门则 100% 拒绝该 Key 访问 `blog` 数据库（线上集成大面积 403）。若迁移 SQL 反而只按“无第二个冒号”判断两段式，`leaderboards:admin` 这类规范 scope 没问题，但带实例 ID 的点号 suffix 与自定义 scope（`<service>.<name>` 点号自定义 scope，`policy.go:130-131,151` 允许点号 `<service>.<name>`）极易被“其余点号同理映射为冒号”误伤——例如自定义 scope `billing-custom.read`（或 service 名含 `.` 的自定义 scope）被转成冒号后落入内建域或格式非法，使依赖该自定义 scope 的外部校验失效。

- **最小修复建议**：在 §4.3.4 写明迁移 SQL 的精确分类正则并放进 CI SQL 测试：① `^\*`/`^all$`/无分隔符 bare resource 原样保留（或显式保留 bare resource 语义）；② 只匹配 `^([a-z_]+)\.(read|write|admin)$` 且**资源名在已知内建资源词表中、不含第二个冒号**的字符串才转 `resource:op`；③ 显式排除实例模式 `^databases:[^:.]+\.(read|write|admin)$` 与 `^storage:...`（实例 scope 保留 `<res>:<id>.<op>` 格式不动，解析器本来就支持）；④ `<service>.<name>` 自定义 scope 绝不转换。给 `databases:blog.read`、自定义点号 scope、`databases:read` 三种样本各写迁移前后授权等价断言（迁移前后同一主体对同一方法的 `scope`/`resource` 求值结果一致）。

---

#### M-09 Helm `post-upgrade` hook 与 `PreStart` `tw_sig_match` 只读自检在换钥时存在启动竞态；滚动期 `jwt.secret` 单钥导致新旧 Pod 互拒 JWT（Q-25 默认接受但未写 LB 影响）

- **严重度**：Medium（部署期故障/滚动中断；不是静默越权）
- **证据级别**：`【逻辑推演】`（基于 §5.2 探针伪代码与 §5.2 编排文字，未跑 K8s 集群）
- **终稿原主张**：§5.2.2（807 行）：Helm/K8s 场景放 release migration Job（“`post-install,post-upgrade` hook 或 init Job”）；§5.2.3（809–820 行）与 §5.6.3（985 行）：每个 server 进程 `PreStart`/preflight 第一步跑 `tw_sig_match()` 自检，“DB 不接受我当前派生 key 签出的 sig → 立即中止启动”；§5.2.4（821 行）与 Q-25（1264 行）推荐 A 不做 JWT 双钥，换 `jwt.secret` 后旧 JWT 立即失效但 API Key 不断流。
- **反证**：
  - `post-upgrade` hook 的执行时机在 Helm 渲染资源已提交给 K8s 升级之后；默认 Deployment 滚动更新与新 Job 执行存在重叠窗口（尤其 Helm 未加 `--wait` 时 `post-upgrade` 只等 hook 自身完成，与 Deployment 新 ReplicaSet 的 Pod 启动并发推进）。`roles-sig-sync` 若尚未写入新 `current`（此时 DB `current` 仍是旧钥、`previous` 是更早一把或空），携带**新 `jwt.secret`** 的新 Pod 在 `PreStart` 用本地新派生钥自签后查 `tw_sig_match` → **false** → 新 Pod 直接退出（CrashLoopBackOff）；若外部 Job 依赖 Deployment Ready 才执行（某些自定义 init/helm hook 编排），形成死锁。终稿只设计了 `docker-compose` 的 `depends_on: roles-sig (service_completed_successfully)` 强保证（806 行），在 K8s/Helm 栏却没有等价强制 `pre-upgrade`（而非 `post-upgrade`）或外部 Init Job 先于 Deployment Pod 启动完成的接线约束。
  - 滚动换 `jwt.secret` 时，新旧 Pod 进程内各自持不同 `jwt.secret`（配置来自环境变量/Secret 挂载）：旧 Pod 签的 access JWT 新 Pod `Keyfunc` 拒，新 Pod 签的 JWT 旧 Pod 也拒（Q-25 文字只写“旧 JWT 立即失效”，**漏写了新 Pod 签发的 JWT 在剩余旧 Pod 上也会 401**，这比“一次性全量掉线重登”更糟——无状态 round-robin LB 下客户端即使重新登录拿到新 token，下一次请求打到旧 Pod 依然 401，持续整个滚动窗口！）。同理 refresh token 也是 JWT 派生钥（`account.go` `jwtparser.DeriveKey(secret, ...)`），refresh 请求被随机路由到新旧 Pod 时行为不确定（可能成功签发新 secret token，随后请求又打到旧 Pod 401，反复触发前端 refresh 循环，甚至触发 refresh rotation 重放检测误杀会话）。`roles_sig` 的 `previous` 救不了用户 JWT 本身。

- **具体攻击/故障场景**：生产环境按 Q-25 选 A 更换 `jwt.secret` 并执行 Helm upgrade：滚动 10 分钟内，用户重新登录拿到新 Secret 签发的 token，随机负载均衡到旧版本 Pod 即 401；刷新 token 请求一半打到新 Pod 成功轮换、一半打到旧 Pod 返回 401，部分前端实现收到 401 触发全局登出或轮换链作废，造成用户会话大面积不可恢复登出。若用 `post-upgrade` 且 Deployment 启动先于 Job 完成，新 Pod 因 `tw_sig_match` false 反复 CrashLoop，进一步拉长新旧并存窗口。

- **最小修复建议**：改 §5.2.2：K8s/Helm **只允许 `pre-upgrade` hook（`helm.sh/hook: pre-upgrade`, `hook-weight` 先于所有业务资源，或外部 CI 显式 `server roles-sig-sync` 步骤在 `helm upgrade` 之前同步完成）**，删除 `post-upgrade` 作为可选路径（保留 `post-install` 首装）；写明 `MIGRATE_DSN` Job 必须配置 `ttlSecondsAfterFinished` 与失败重试策略且 Job Pod 的 Secret 引用与 Deployment **同一不可变 Secret 版本（`checksum/config` 或显式 `secret- generation`）**，防 K8s Secret 原地更新时新旧 Pod 读到不同环境值的竞态。Q-25 若坚持选 A，必须把推荐顺序改为“先扩副本/灰度排空旧 Pod，再切新配置”或明确接受“滚动窗口内新旧 token 互拒，需开启强制全站 401 重登页而非静默 refresh”，并建议在 §5.2 重新评估低成本 `jwt.previous_secret`（Q-25 选 B）作为默认推荐。

---

#### M-10 §4.3.3 审计准入改成“只记非匿名成功写 + 失败”，会丢掉当前一直在审计的登录成功、注册成功、密码重置与邮箱变更确认成功事件（且与 Q-20 表述互相矛盾）

- **严重度**：Medium
- **证据级别**：`【源码实证】` + `【逻辑推演】`
- **终稿原主张**：§4.3.3（665 行）：审计准入白名单替换 `auditRowEligible` 的 `default: true`，“默认**不记录成功的读操作**，**记录全部非匿名写操作与全部失败操作**（含 401/403/429 拒绝）；运维级敏感读（如导出项目数据 `:export`）通过显式 `metadata: {"audit": "always"}` 或本仓 `AuditSpec` 白名单开启审计。”而 Q-20 摘要（1248 行）写的却是“默认不记成功读、**记写与失败**”（没有“非匿名”限定词）。`method_spec_text` 中也 0 条包含 `metadata` 审计标记。
- **反证**：
  1. 现有 `auditRowEligible`（`internal/api/interceptor/audit.go:85-89`）对 `/torchwood.client.v1.AccountService/` 下所有非读前缀动词返回 true；`auditReadMethodPrefixes`（`audit_payload.go:38-40`）只有 `List/Get/Health/Count/Search/Stats/Describe/Ping/Watch/Check/Query`。
  2. 源 policy 为 `anonymous` 且动词不在读前缀里的安全事件包括：`SignIn`（新 `CreateSession`）、`SignUp`、`CreateEmailOTPSession`/`CreatePhoneOTPSession`/`CreateOAuth2TokenSession`/`UpdateMagicURLSession`/`CreateMFASession`（新 `CreateSession` 各登录分支）、`UpdateRecovery`（新 `CompleteChallenge.password_reset`，密码重置成功！）、`ConfirmEmailChange`（新 `CompleteChallenge.email_change_confirm`）、`UpdateVerification`（邮箱验证成功）、`RefreshToken`（被 silent 豁免）——它们在当前代码下**都会进入审计拦截器并落 `audit_logs` 行**（登录成功/改密成功是账号接管取证的核心证据，也是 `ListLogs` 给用户展示安全日志的数据来源，`internal/app/client/logs.go:32` 直接读 `auditRepo.ListByActor`）。
  3. 改到统一 `torchwood.api.v1.AuthService` 后，这些 RPC 的 `Operation.Policy.Anonymous` 全是 `true`（16 条纯 anonymous 已机器统计，JSON 里也无 `metadata`）。按 §4.3.3 字面规则“只记非匿名成功写”，**成功的登录、注册、密码重置、邮箱换绑确认一律不再落 `audit_logs`**；只有失败（Authn/Authz 拒绝）会由 `OnDecision`/`writeDenyAudit` 记录。后果是：**攻击者一旦拿到正确密码或泄露的 OTP/reset secret 登录/改密成功，审计表和受害用户在 `ListUserLogs` 里看到的账号安全日志里只有一堆失败尝试或干脆空白，没有任何成功登录 IP/UA 记录**。这与 Q-20 摘要“记写与失败”不一致，说明主文措辞是真实设计漏洞而非笔误。
- **具体攻击/场景**：攻击者暴力尝试 20 次失败（产生 20 条拒绝审计）后第 21 次拿到有效密码登录成功（`CreateSession` policy `anonymous`），随后执行 `CompleteChallenge.password_reset` 改密成功（`anonymous`）——按 §4.3.3 规则这两次**成功**事件均因 `policy.Anonymous=true` 而不满足“非匿名成功写”，在 `audit_logs` 里查不到任何成功记录；安全团队复盘时只能看到失败行，无法判断攻击是否得手或从哪个 IP 得手。`ListUserLogs` 用户端安全日志也随之缺失本人关键安全变更记录。
- **最小修复建议**：改 §4.3.3（665 行）与 Q-20 对齐：把准入规则明确写成“默认不记成功读；**记录全部成功写（包括匿名策略下的认证/注册/凭证变更写）与全部失败**”；或用 `metadata: {"audit": "always"}` 在 `AuthService` 的 `SignIn/CreateSession/SignUp/CompleteChallenge/RefreshToken/CreateFactor/VerifyFactor` 及 `Account` 安全方法上显式白名单开启成功审计（并给出完整方法清单，不是只给运维读接口示例）。同时 `auditSilent*` 豁免列表严禁豁免登录成功与改密/凭证变更成功事件，并在 M-04 的启动键自检中验证它们未被 silent。

---

### 【Low】

---

#### L-01 若干合并表备注与源字段/policy 不一致的小坑（字段名与网关绑定、公开套餐备注、Q-24 文案自相矛盾）

- **严重度**：Low
- **证据级别**：`【源码实证】`（字段名经 Python 对照 `tw_proto_dump.json` 实测）
- **终稿原主张与反证**：
  1. `GroupsService.UpdateGroup` #104（§4.2 503 行）HTTP 路径 `PATCH /v1/groups/{id}`，但请求要点写 `{group_id, optional name, optional prefs}`。grpc-gateway 路径参数 `{id}` 默认绑定到请求 proto 的 `id` 字段；若 proto 按备注建 `group_id` 字段，`{id}` 路径变量映射不到 `group_id`（`buf`/`grpc-gateway` 生成或运行时绑定报错/字段为空）。同域 `CreateGroup` #101 备注 `{name/preferences?}` 与源 client/server `CreateGroup` 字段也需核对（`path_param_audit` 显示 `GetGroup` 用 `id` 一致，唯独 `UpdateGroup` 混了 `{id}` 与 `group_id`）。
  2. `SubscriptionsService.ListPlans` #152（576 行）备注写“套餐列表（**公开/登录可读**，跨面共用）”，但 JSON/表中 policy 是 `principal_kind(user) OR principal_kind(admin) OR scope(subscriptions:read)`（**不含 anonymous**，源 `client.Subscriptions.ListPlans` 实测就是 `principal_kind(user)`）。开发者若看备注“公开可读”把 proto 改成 `anonymous` 就会放松；按 JSON 改则备注误导。
  3. Q-24（1263 行）同一行内标题写“**A（推荐收紧代授，保留自身角色授予）或 B 保留源兼容**”，正文推荐方案却写“**B 默认保留源 `server` 行为**但强制 `keys` 调用授权接口必须命中写 scope”——到底默认 A 还是 B 自相矛盾。且正文 A 方案写“API Key 只能给文档授予自身持有的角色（`key:<id>`/`keys` 或 scopes 对应角色标签）子集”，而 `keys` 是**项目内所有 API Key 共享的角色**（`validator.go` API key 主体 Roles 均为 `keys` + `key:<id>`，`allowPrivilegedGrant` 只看 `HasRole("keys")` 就放行任意授予，`internal/app/server/databases.go:55-57`）。因此即便选 A，允许授 `keys` 也等于允许 Key A 把私有文档开放给同项目所有 Key（含 Key B）。另外 Q-24 写“B 强制 `keys` 调用授权接口必须命中写 scope”，但合并后 `UpdateDocument` 的 policy 里 `principal_kind(user)`、`admin_role`、`scope(databases:write)` 是 **OR** 关系——`scope` 已在 policy 组里检查，handler 再按请求 `permissions` 字段是否在 laneSpec 放行时才真正触发 ACL 写入；而 `UpdateDocument` 备注（453 行）只写了 `data / increment / array_updates`，**漏写了 `permissions` 字段是否在合并请求中保留/映射**（upsert 70 行也漏写 `permissions`，只写 `data / array_updates + 冲突分支`）。若 proto 生成时漏掉 `permissions` 字段则管理面无法改 ACL，若保留则又回到上述授予校验分支选择问题。
- **具体攻击/故障场景**：生成脚本按备注建 proto 字段导致 gateway 400/`group_id` 为空；或默认 B 文本盖过 A 标题，API Key 继续拥有跨角色任意 ACL 授予能力。
- **最小修复建议**：统一 #104 路径参数名为 `{group_id}` 或请求字段为 `id`；修正 `ListPlans` 备注为“登录用户或管理凭证可读（非匿名）”；Q-24 拍板时明确默认项为 A 或 B 单选，若选 A 把可授共享角色限定为 `key:<id>` 而非整个 `keys`；在 #69/#70 请求备注显式写明 `permissions` 字段是否包含及对应 `allowPrivilegedGrant` lane 规则。

---

## 三、已尝试但未攻破的面（防后续重复担心，附源码依据）

1. **183 条 policy 的 `Alternative` OR/AND 组合与 `inherit_default` 陷阱（基本防住）**：
   - 机器解析确认 173/183 与源 policy DNF 精确相等，其余 10 条均为终稿明示差异（7 个 RuntimeVariables scope 改名 + StartChallenge 分支 Decider + Get/ListDocuments 匿名公开读），没有发现“把源多组 OR 错拼成同组 AND”或“漏掉某源 OR 分支”导致的意外收紧/放宽（收紧主要是可用性，放宽均已定位）。
   - 0 条含 `inherit_default`。`grpcapi/policy/build.go:270-280` 显示：方法显式写了 `ms.Policy` 且 `InheritDefault=false` 时走 `policy = *methodExpanded` 完全覆盖 default；`andPolicy` 把 `base.AnyOf` 与 `extra.AnyOf` 简单拼接（`build.go:393-404`）的确会在 `inherit_default=true` 且 service/file 默认 `anonymous` 时造成 `Anonymous` 仍为真/组 OR 放宽，但本契约禁用了它。方法显式 policy 存在时 service/file `default_policy` 完全不生效（`build.go:273-275`），无需 `service_default` 兜底；无方法 policy 且无默认会 `missing policy` 构建失败（`build.go:277-280`），不会空策略放行（运行时 `decider.go:74-75` 对空策略也 fail-closed 返 Internal）。

2. **`APIKeysService.WhoAmI` 改 `anonymous` + `SelfDescribe`（防住，未见匿名信息泄露或 panic）**：
   - `internal/app/server/apikeys.go:166-180` 的 `SelfDescribe` 第一关同时检查 `contexts.Principal(ctx)` 存在、`p.CredentialType == CredentialTypeAPIKey`、`p.ActorKind == ActorKindService`、`p.APIKeyID != ""`、`p.ProjectID != ""`，任一不满足直接 `codes.Unauthenticated`；随后用 `p.ProjectID + p.APIKeyID` 查库，不回显请求参数（`WhoAmIRequest` 本来也是空消息），不存在匿名传入他人 key id 自省的路径。匿名请求经 `servePublic` 时 `contexts.Principal` 未写入，`SelfDescribe` 干净返回 401 不 panic。无效 `X-API-Key` 在 `servePublic`（`jwt.go:261-271`）里已强制 401 并进失败计数。

3. **`permission` claim 命名空间碰撞（端用户 labels/组角色无法伪造 `owner/admin/console`）**：
   - 一度怀疑 `ProjectPrincipal`（`registry.go:123-127`）把 `p.Roles` 同时塞进 `claims["roles"]` 和 `claims["permissions"]` 会让带 label `owner` 或组角色 `admin` 的端用户通过 `permission(owner)`。实测代码追查到 `internal/app/client/user_roles.go:44-47` 对 label 调的是 `databases.RoleLabel(label)`（带 `label:` 前缀，`internal/domain/databases/docrole.go:78-79`），组角色用 `RoleGroupRole` 生成 `group:<gid>/<role>`（`user_roles.go:70-73`），基础角色只有 `users`、`user:<id>` 等——均不等于裸 `owner`/`admin`/`console`，因此端用户无法经 labels/组角色撞中 `permission`。`admin_role` 的 claim `admin_roles` 又只对 `ActorKindAdmin` 写入（`registry.go:128-130`），端用户也无法过 `admin_role`。
   - **附带观察（非本版漏洞但脆弱）**：`ProjectPrincipal` 给所有主体把 `p.Roles` 赋给 `permissions` 依赖“非 console 主体永不带裸 console RBAC 角色”这一命名约定。终稿 §4.3.1 把身份判断从“接口面”改为“只看 Principal 凭证类型/声明”，`permission` 门本身并不检查 `ActorKind==Admin`；若未来有代码给非 admin 主体直接赋裸 `owner`/`admin` 角色（或新自定义主体 Kind），`permission(owner)` 策略层会放行（App 层多数仍有 `RequireConsolePrincipal/RequirePlatformPrincipal` 兜底，但 `console.Admins.Get/List` 无）。建议后续把 `permission` 自定义为“仅 `ActorKindAdmin` 才检查 permissions claim”，与本设计解耦。

4. **`roles_sig` `SECURITY DEFINER` 的 `search_path` 劫持与 `tw_secrets` 表权限（防住）**：
   - 实测 T3 输出确认 `tw_sig_match`、`tw_roles`、`tw_tenant`、`tw_set_document_acl` 四个 SECURITY DEFINER 函数全部固定 `proconfig={search_path=pg_catalog}`（`000004:94,122,138,238`），函数内对 `public.hmac`/`public.tw_...` 也显式带 schema，不可被临时 schema 内同名函数劫持。
   - 实测 T3 `information_schema.role_table_grants` 显示 `tw_secrets` 除表 owner（迁移超级用户）外**没有任何角色 GRANT**（000004:80 `REVOKE ALL ... FROM PUBLIC`、298 行 `REVOKE ALL ... FROM tw_authenticator`）；`tw_authenticator` 直连 `SELECT tw_secrets` 会被拒（除非切 `SET ROLE tw_system`/`tw_owner`，而 `tw_system`/`tw_owner` 本身也无 `tw_secrets` 表级 SELECT GRANT——是 `SECURITY DEFINER` 以函数 owner `postgres`/迁移 owner 身份读，防住了“运行角色读表自签”）。

5. **`tw_roles()` 在 SECURITY DEFINER `tw_set_document_acl` 内的 `role` GUC 判定（实测有效，未踩空）**：
   - 曾担心 `SECURITY DEFINER` 切 `current_user` 到 `tw_system` 后 `current_setting('role')` 变化导致 `tw_roles()`（`000004:125` 要求 `role='tw_app'`）返回空数组。实测 T1 中 `tw_app` 调用者（`SET LOCAL ROLE tw_app`）在函数内拿到 `verified_roles={bob}, verified_tenant=42` 并成功执行 ACL UPDATE，证明 PG `role` GUC 保持 `tw_app`，验签链在函数内按预期工作。

6. **API Key 走 `tw_app` + `keys` 角色，不会因合并 RLS 矩阵意外 `BYPASSRLS`（防住）**：
   - `execIdentityFor`（`postgres_exec.go:20-26`）仅对 `principal.BypassesDocumentACL()` 选 `RoleSystem`，后者为 `IsSystem() || PlatformAdmin`（`access.go:53-55`）；API Key 主体 `ActorKindService` 的 `DocPrincipal`（`principal.go:202-206`）`PlatformAdmin` 取 `p.IsPlatformAdmin`（API Key 认证构造未设为 true）且 Roles 为 `keys`/`key:<id>`（`validator.go` API key 段），因此 API Key 在文档 RLS 上确实走 `tw_app` 强制 RLS。`tw_roles()` 仅当 `role='tw_app'` 时验签返回角色，切到 `tw_system` 时 `tw_roles()` 返回空数组（000004:125）也不会意外注入 `keys` 权限。
   - **例外已在上文列出**：API Key 调 `:export`/`:import` 裸运维流端点时，终稿明确用 `RoleSystem` 内部身份（见 H-04），这是绕过 RLS 的真实口子；以及 API Key 的 `allowPrivilegedGrant` 代授（L-01）。

7. **网关 `Authorization` 头与 `x-grpcapi-client-ip` 防伪（防住，避免误报）**：
   - 一度见 `grpc_gateway.go:36-37` 注释“入站 authorization 恒拒绝”怀疑 Bearer HTTP 全断。读 `grpcapi/gateway/headers.go:12-15,41-50,95-103` 确认：`Deny` 是为了避免 grpc-gateway 内置 `Authorization` 透传与 matcher 双写造成“多凭证 401”，grpc-gateway `annotateContext` 内置路径仍会把 `Authorization` 透传一次，所以 HTTP Bearer JWT 实际可用。`x-grpcapi-client-ip` 与 `grpc-metadata-authorization` 也在 `Deny` 中，客户端无法伪造内部可信 IP 头或绕过前缀伪造 `authorization` metadata。
   - CORS（`cors.go`）在 `allow_credentials=true` 时显式剔除 `*` origin 且仅对匹配 origin 输出 `Access-Control-Allow-Credentials` 并设 `Vary: Origin`；console 与用户 session cookie 均为 `SameSite=Lax`（`consolegrpc/cookies.go`、`clientgrpc/account.go`），跨站简单 POST 不带 cookie，CSRF 面未见新破口。

8. **183 条 HTTP 路由的 `:custom-verb` 参数段吞噬（对 gRPC-gateway 方法匹配核验后未发现跨路由串线）**：
   - 用 Python 按“方法相同 + 段数相同 + 静态段字面匹配（变量段任意非空）”对全部 183 条路由做 200 次随机注册顺序探测，结果为 **0 组跨路由歧义**（含 15 条 `{param}:verb` 的 POST 自定义动作，它们与同段数普通路由或方法不同或 verb 字面不同）。终稿把 `ExportCollectionSchema` 改成 6 段独立子路径 `/schema/export`（§4.1.2）也消除了原先 GET `GetCollection` 吞参风险。
   - `GET /v1/projects/abc:export` 虽会命中 `GET /v1/projects/{id}` 并把 `id` 解析为 `abc:export`（终稿 §6.3.2 已如实记录），但 `GetProject` 会拿 `"abc:export"` 去查项目主键并因 `principal.ProjectID != id`（非平台 admin）或查无此行返回 NotFound，不构成越权。

9. **`InvokeJSON` 去掉 `APIKeysService` 黑名单与硬编码包前缀（本身不构成服务端越权）**：
   - `InvokeJSON` 在 `sdk/go/server` 客户端侧通过 `conn.Invoke` 走 9060 gRPC（终稿 §6.1.1 已证实），服务端仍跑 gRPC `Authn`+`Authz` 拦截器。`CreateAPIKey` 等 RPC 的 policy 是 `permission(owner, admin)`，API Key 主体 `permissions` claim 只有 `keys`/`key:<id>`，服务端拒绝。客户端 SDK 删掉黑名单只是让调用者能拿到服务端真实 403，不会绕过服务端策略（`protoregistry.GlobalFiles` 查 descriptor 只是本地找方法，找不到即报错不触发服务端调用）。

10. **文档预查/upsert 更新支的 RLS 拦截顺序（现有代码未见 `ON CONFLICT` 复活他人行越权；有一处侧信道已在源码注释中）**：
    - `postgres_document_crud.go:210-216` 预查目标行在 `tw_app` RLS 下执行，调用者看不到的行预查 `targetID=""` 走插入支；插入撞唯一键返回 `DuplicateKey`（不进入更新支改 ACL）；若可见则 UPDATE 语句本身受 RLS `tw_update USING` 裁决，`n != 1` 在 350–352 行返回 NotFound 并回滚事务，随后的 `setDocumentACL`（358 行）根本不会执行。所以用户通过 API 传软删属性列或冲突值触发 upsert 更新支，不能直接借 `tw_system` definer 更新自己改不了的行（除了 BUG-03 那条**直接 SQL 调用函数**的旁路——已在阶段 0/§5.3.1 计划修复，本次用 PG 实测确认了 BUG-03 当前代码确实返回 1 改成功）。需要注意的残留面是：若未来有人为修性能把更新支的 `setDocumentACL` 挪到主 UPDATE 之前或省略主 UPDATE 的 RLS（例如改用 `RoleSystem` 统一执行），BUG-03 就会从“仅直调 SQL 可触发”变成“API 远程可触发”。终稿把 ACL 更新保持为主 UPDATE 之后且在同事务内很重要，建议在 §5.3.1 明文加一条顺序硬约束：**先执行受 RLS 裁决的数据 UPDATE 并断言 `RowsAffected==1`，再调 `tw_set_document_acl`，顺序不可颠倒**。

11. **`GetRuntimeVariables` 匿名读私有集合（防住）**：
    - 目标 policy `anonymous` 与源 client `GetRuntimeVars` 一致。App use-case `internal/app/client/runtimevars.go:47-68` 强制 `project_id` 非空（48–49 行），调 `principalAllowedForProject` 并通过窄端口 `RuntimeVarPublicRead.GetVisibleVars` 过滤可见性（15 行注释与接口保证接口上不存在未过滤读），不可见与不存在统一返 `NotFound`（66–67 行）防枚举。唯一要注意它是匿名公开读端点，若 Q-16 把“带过期 Bearer 即 401”应用到它，匿名轮询客户端在 token 过期时表现会变 401 而非读公开集——这是产品语义选择，非越权。

---

## 四、复现脚本与命令索引（全部位于 Temp，未触碰仓库）

- 机器 policy 结构化解析与 DNF 差分：`C:/Users/1234/AppData/Local/Temp/adv_security_work/policy_audit.py`（运行 `python .../policy_audit.py`）。输出文件：`policy_diff2.txt`。
- 路径参数与源 Request 字段比对：`C:/Users/1234/AppData/Local/Temp/adv_security_work/path_param_audit.py`。
- Go 验证 1（真实 `PolicyRegistry`/`PolicyVocabulary` 跑 `ValidateWith` 与 `policy.Build`、`InstanceTargetID(*http.Request)`、`authz.HTTPMiddleware` principal 来源）：
  - 源码：`C:/Users/1234/AppData/Local/Temp/adv_security_work/twmod/cmd/advtest/main.go`
  - 命令：在 `.../adv_security_work/twmod` 目录下执行 `GOWORK=off GOFLAGS=-mod=mod go run ./cmd/advtest`。
- Go 验证 2（真实 `AuthInterceptor`+库 `authz.Interceptor` 链准入测试，验证 5 个 IDOR policy 与 StartChallenge 外层匿名准入）：
  - 源码：`.../adv_security_work/twmod/cmd/advtest2/main.go`
  - 命令：`GOWORK=off GOFLAGS=-mod=mod go run ./cmd/advtest2`。
- PG SQL 实测脚本：`adv_security_work/pg_setup.sql`、`pg_attack.sql`、`pg_grants.sql`，输出记录 `adv_security_work/pg_attack_out.txt`。
  - 容器启动：`docker run -d --name tw-adv-sec-pg --tmpfs /var/lib/postgresql/data -p 55441:5432 -e POSTGRES_PASSWORD=advpass postgres:16-alpine`（Windows Git Bash 需 `MSYS_NO_PATHCONV=1`）。
  - 迁移：`docker exec -i tw-adv-sec-pg psql -U postgres -q -v ON_ERROR_STOP=1 -f - < db/migrations/000004_rbac_rls_roles_sig.up.sql`。
  - 清理：`docker rm -f tw-adv-sec-pg`（已执行，`docker ps -a --filter name=tw-adv-sec-pg` 为空）。
