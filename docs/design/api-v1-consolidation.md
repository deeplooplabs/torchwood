# Torchwood API v1 契约统一与重设计（评审稿）

> - **状态**：评审稿（Draft for Review），未实施任何业务代码改动
> - **成文日期**：2026-12-28
> - **评审分支**：`design/api-v1-consolidation`
> - **现状基线**：`main`（commit `96c5bcf0`，igniti + `grpcapi v0.6.0` 切换已合入）
> - **评审方式**：建议先读 §0（已拍板约束与重点评审点）、§4（权限与字段守卫规则，安全相关核心）、§6（关键领域模型字段映射）与 §9（13 项待拍板问题清单），再按需查阅 §5（175 个目标 RPC 逐条明细）和附录 B（265 个源 RPC 逐条去向索引）。§9 每项可直接回复编号批注（如“Q-03 同意 / Q-04 改为 B”）。

---

## 0. 已拍板硬约束与评审导引

### 0.1 已拍板约束（本文档不可违背的前提）

| 编号 | 约束 | 本文档落实方式 |
|---|---|---|
| C1 | **内测阶段，不需要向后兼容** | 新契约直接定稿于独立包 `torchwood.api.v1`；不保留旧 RPC 双跑、不做 deprecated 过渡字段、不维护旧 SDK 兼容矩阵；内测对接方统一升级一次 SDK。 |
| C2 | **现有业务范围全部保留** | 不砍任何业务域、登录方式、后台任务、Schema 演进能力或管理动作。Runbook（18 动词 YAML）、Runtime Variables、经济四件套（支付/订阅/资产/计费）、排行榜与结算、Analytics、全套认证方式全部保留。 |
| C3 | **API/RPC 在满足业务需求前提下允许简化或重新设计** | 按业务领域合并同构接口、用强类型 `oneof` 替代动作碎片、用声明式批量替代逐字段调用。 |
| C4 | **Runtime Variables 一律用全称** | 禁用 `Runtime Vars` / `RuntimeVar` / `VarSet` 等缩写；消息、枚举、字段、表名、scope、路由、SDK 属性同步全称化（见 §3.3、§6.3）。 |
| C5 | **HTTP 路径统一；175 矩阵照表执行** | 业务 RPC 统一一套资源路径（去除 `/v1/server` 前缀和 `/v1/console` 业务重复前缀），不区分 client/server URL 命名空间；目标矩阵严格为 **24 个 Service / 175 个 RPC**。 |

### 0.2 核心结果速览

| 业务域 | 源 RPC 数 | 目标 RPC 数 | 变化 | 目标 Service（RPC 数） | 主要合并手段 |
|---|---:|---:|---:|---|---|
| 认证与用户 | 47 | 22 | -25（-53%） | `AuthService`(12) + `UsersService`(10) | CreateSession 合并 12 种登录会话；Challenge 合并发码/确认；user_id 主体参数化 |
| Console 平台自身 | 11 | 10 | -1（-9%） | `ConsoleAuthService`(5) + `AdminsService`(5) | Cookie 会话保留原路径；Admins 的 Current 接口并入 id="me" |
| 项目与访问控制 | 18 | 17 | -1（-6%） | `ProjectsService`(8) + `APIKeysService`(5) + `OAuthProvidersService`(3) + `AuditLogsService`(1) | allowlist 并入 UpdateProject；WhoAmI 并入 VerifyToken；其余仅去 /server 前缀 |
| 数据库与文档 | 37 | 21 | -16（-43%） | `DatabasesService`(11) + `DocumentsService`(10) | Schema 演进 7 RPC 合为 ApplySchemaChanges；client/server 文档面合一 |
| 存储 | 12 | 12 | 0（平移去前缀） | `StorageService`(12) | 仅去前缀；CreateFile 改 /v1/storage/files 避让裸 HTTP 上传路由 |
| 函数 | 15 | 12 | -3（-20%） | `FunctionsService`(12) | Invoke 跨面合一；scopes 并入 Update；两个密钥轮换合一 |
| 用户组 | 20 | 10 | -10（-50%） | `GroupsService`(10) | client/server 合并；prefs 并入 Group；UpdateMembership 吸收状态变更 |
| 排行榜 | 26 | 14 | -12（-46%） | `LeaderboardsService`(14) | 三面合一；My 查询参数化；路径统一挂 /boards 下避免路由冲突 |
| 运行时变量 | 14 | 8 | -6（-43%） | `RuntimeVariablesService`(8) | 全称 Runtime Variables；Publish 版本发布模型；读历史并入 Get |
| 资产 | 17 | 11 | -6（-35%） | `AssetsService`(11) | 三类持仓查询合一；Grant/Consume 合 Adjust；Mutate/Expire 合 UpdateHolding |
| 支付/订阅/用量计费 | 24 | 18 | -6（-25%） | `PaymentsService`(6) + `SubscriptionsService`(9) + `BillingService`(3) | My 查询参数化；三种取消/过期合 CancelSubscription(mode) |
| 分析 | 8 | 5 | -3（-38%） | `AnalyticsService`(5) | Ingest 跨面合一；Overview/Timeseries/Breakdown 合 QueryAnalytics |
| Webhooks | 9 | 8 | -1（-11%） | `WebhooksService`(8) | GetDelivery 并入 ListDeliveries(delivery_id)，其余去前缀 |
| Runbook / Outbox / Health | 7 | 7 | 0（平移去前缀） | `RunbookService`(3) + `OutboxService`(2) + `HealthService`(2) | Runbook 状态面 RPC 不变；内部适配 ApplySchemaChanges |
| **合计** | **265** | **175** | **-90（-34.0%）** | **24 个 Service** | — |

- **Service 数**：`34` → **`24`**（client 10 + console 3 + server 21 收敛为单一 `torchwood.api.v1` 包下的 24 个领域 Service）。
- **RPC 数**：`265` → **`175`**（净减 **90** 个，**-34.0%**；平均每个 Service **7.3** 个方法）。
- **URL 变化与映射关系两个维度**：按 URL 看，**106 个**目标 RPC 的 URL 仅是去掉源 `/server` 前缀（86 个单源同名平移、20 个单源改名或多源合一但 URL 未变），**69 个**发生 URL 结构调整（清单见附录 D）。按源映射关系看，**86 个**为单源同名 1→1 平移，其余 **89 个**为多源合并或单源改名/改路径。
- **完备性保证（脚本机器校验通过）**：
  - 全部 **265 个源 RPC** 每一个都被映射且**仅被映射一次**（0 遗漏、0 重复映射，逐条去向见附录 B）；
  - 175 个目标 RPC 的 HTTP 路由 + 15 条保留裸 HTTP 路由经模板归一化与路由 Trie 检查，**零路径冲突、零静态段/参数段同层混用**（grpc-gateway `ServeMux` 不会因 pattern 冲突在启动时 panic）；
  - 175 个目标路径中的所有 `{param}` 参数均已验证在目标 Request 字段中存在（含显式声明的新字段，见附录 C）。

### 0.3 建议重点评审的取舍点（附章节直达）

| 评审优先级 | 内容 | 位置 | 对应拍板项 |
|---|---|---|---|
| ★★★ | 统一契约后如何防止“普通用户调用合并接口越权操作他人/改管理字段”（字段级守卫矩阵） | §4.1、§4.2 | Q-01 |
| ★★★ | OAuth 发起跳转 / 登录换 token / 已登录绑定 三条链路的归口（经核对源 I/O 后分开归口，不硬塞一个返回类型） | §6.1 | 已定稿；关联 Q-02 |
| ★★★ | `ApplySchemaChanges` 单事务原子批量语义，与内部“catalog 软删标志位 + 同步 ALTER”改造绑定 | §6.2 | Q-07 |
| ★★☆ | `prefs`/`labels` 统一 Patch 语义（废除“空对象=不改”和 client/server merge/replace 双标） | §4.3 | Q-05 |
| ★★☆ | Runtime Variables 的 `PublishRuntimeVariableSet` 版本发布语义（含 50 版淘汰、`epoch` etag 保留情况） | §6.3 | Q-08、Q-09 |
| ★★☆ | URL 变更清单（69 个路径变化接口）与【能力补齐】项 | 附录 D、§5、§9 Q-03 | Q-03 |
| ★☆☆ | 裸 HTTP OAuth 回调路径是否保留 `/v1/account/oauth2/...` 以免改外部平台配置 | §4.6 | Q-10 |

---

## 1. 现状体检与病灶实证

以下结论均来自对当前仓库源码、`proto/`、`buf.yaml`、`grpcapi@v0.6.0` 源码与 `internal/api/serverhttp` 的直接核对，非推测。

### 1.1 三面契约规模

| 包目录 | proto package | Service 数 | RPC 数 | 说明 |
|---|---|---:|---:|---|
| `proto/client/v1` | `torchwood.client.v1` | 10 | 69 | 终端用户面（Account 36 RPC 为最大单服务） |
| `proto/console/v1` | `torchwood.console.v1` | 3 | 24 | `Admins`(6)、`ConsoleAuth`(5)、`Leaderboards`(13) |
| `proto/server/v1` | `torchwood.server.v1` | 21 | 172 | 管理 / Server API 面 |
| `proto/shared/v1` | `torchwood.shared.v1` | 0 | 0 | 共享消息（`ListRequest`/`ListResponseMeta`/`Document`/`Query` 等） |
| **合计** | — | **34** | **265** | 生成物位于 `genproto/{client,server,console,shared}` |

### 1.2 病灶一：按调用者身份复制契约，导致大面积同构重复

- **跨服务完全同名方法**：全仓 265 个 RPC 中，**34 个方法名在 2~3 个 Service 下完全同名**（多出的重复 RPC 达 **35 个**；`ListLeaderboardTop` 在 client、console、server 三处同名）。完整清单见附录 A。
- **源 URL 去前缀后天然重合**：核对源 `google.api.http` 声明发现，client 文档路径为 `/v1/databases/{database_id}/collections/{collection_id}/documents`，server 仅为同路径加 `/server` 段；函数调用 `/v1/functions/{function_id}:invoke`、排行榜提交 `/v1/leaderboards/{board_id}:submit` 等同理。**说明底层本来就是同一业务资源，只是被 URL 命名空间人为复制成了两套 handler、两套 proto 消息映射和两套权限注解**。
- **仅差一个“目标主体”参数就复制成两个接口**：`GetMyOrder` vs `GetOrder`、`ListMyOrders` vs `ListOrders`、`GetMySubscription` vs `GetSubscription`、`ListMyAssets` vs `ListUserAssets` vs `ListDefAssets`、`GetMyLeaderboardEntry` vs `GetLeaderboardEntry`、`Me` vs `GetUser` 等。
- **控制台业务面单列**：Console 前端已有 `API Key + X-Torchwood-Project` 与 admin session 双凭证机制，业务请求却仍维护 `console.LeaderboardsService`（13 RPC）单独一份。

### 1.3 病灶二：同名更新字段语义分裂与伪 optional

`proto/server/v1/users.proto` 的 `UpdateUserRequest` 注释原文（当前代码事实）：

> `labels/prefs 为 Struct：空对象 = 不修改（清空需置空对象键值，v2 再 optional 化）。prefs 管理面为权威整体覆写（客户端 /v1/account/prefs 才是 merge 语义）。`

问题：
1. **同一字段跨端语义相反**：`prefs` 在 Server 面是整体覆写，在 Client 面是 merge。
2. **用“空对象”当哨兵值**：proto3 中 `google.protobuf.Struct` 是 message 类型，生成的 Go 字段为 `*structpb.Struct`，**天然支持 nil（未设置）presence**，不需要靠“空对象 `{}` = 不修改”来编码未设置，也不该留下“清空靠置空对象键值”这种难以理解的约定。

### 1.4 病灶三：鉴权注解实际形态与 AGENTS.md 描述脱节

经核对 `buf.yaml`、各 proto 文件及依赖库 `github.com/deeplooplabs/grpcapi@v0.6.0/proto/grpcapi/v1/policy.proto`：

- 当前实际使用的选项是 **`option (grpcapi.v1.method)`**（扩展号 53003，`MethodSpec`），导入 `grpcapi/v1/policy.proto`；**AGENTS.md 中写的 `method_auth`/`service_auth` 与 `proto/shared/v1/authz.proto` 已不存在**（`proto/shared/v1/` 当前只有 `common/document/entities/error/leaderboard/query` 六个文件）。
- `MethodSpec.policy` 支持 `anonymous`、`authenticated`、`roles`、`scopes`、`require`、`any_of`、`forbid`、`preset`。
- 当前仓库策略树实际使用的 `kind` 词表共 **5 种**（统计自全部 265 个 proto 方法块）：`principal_kind`（117 处）、`scope`（158 处）、`admin_role`（88 处）、`permission`（30 处）、`resource`（37 处）。`any_of` 组间为 **OR**，组内各 `require` 为 **AND**。
- **`label` 只是 OpenAPI 文档分组标签，不参与运行期鉴权**：现状取值为 `SERVER`(158)、`END_USER`(47)、`PERMISSION`(30)、`PUBLIC`(30)，由 `grpcapi/guard` 注入 OpenAPI tag。`exposure` 当前全部为 `EXPOSURE_PUBLIC`。
- `buf.yaml` 已豁免 `PACKAGE_DIRECTORY_MATCH`、`RPC_REQUEST_RESPONSE_UNIQUE` 等规则（存在 `DeleteUser(GetUserRequest)` 这类复用 Request 的写法），`breaking` 规则为 `FILE`（CI 中带 `--exclude-imports` 执行 `buf breaking`）。

**本文档所有契约示例与表格均按上述真实的 `grpcapi.v1.method` 体系书写**；实施批次中会同步修正 AGENTS.md 的过时表述。

### 1.5 病灶四：CLI 运维旁路与缩写渗透

- **CLI 直连数据库旁路**：`cli/admin.go` 注释写明“`export/import`、`schema`、`sync-roles-sig` 直连数据库（不经 `InvokeJSON`/API 面）……POC 运维工具属性允许直连”，理由原文为“走 Server RPC 需要新增 proto + 授权面，不划算”。导致同一个 CLI 一半走 API Key + RPC、一半用 `--dsn`（环境变量 `TORCHWOOD_DATA_DATABASE_SOURCE`）建立 `bun`/`pgdriver` 直连连接池，且 admin 子命令不挂全局旗标、不做 api-key 校验，并依赖 `import_guard` 特例放行。
- **Runtime Vars 缩写渗透面**（按全称规范需一次改净的位置，已在附录与 §6.3 列全）：proto 2 个文件、Go 内部包 21 个文件、`cmd/server` 5 个文件、前端 `console/src` 8 个文件、`sdk/go` 7 个文件、`sdk/typescript` 6 个文件、4 张 `public` 控制面表及 `var_set_id` 列、`runtime_vars:read/write` scope。Runbook 现有 18 个动词和 `config.proto` 均不涉及该命名。

---

## 2. 目标与非目标

### 2.1 目标

1. **一套领域契约承载全部业务**：每个业务资源只定义一套 Service、一套 Request/Response message、一套 gRPC handler 与 app 用例入口；调用者差异由凭证 Principal、`grpcapi.v1.method` 策略和目标主体参数共同表达。
2. **业务功能 0 删减、权限语义不缩水**：265 个源 RPC 覆盖的每一个业务场景在新契约中都有明确入口，且权限不小于原授权范围、绝不因合并放大普通用户权限。
3. **对 Agent 与开发者同时友好**：坚持强类型 `oneof` 判别联合与明确资源路径，保证 `buf.validate` 和 OpenAPI schema 可机器生成工具调用 schema；**拒绝** `Execute(resource, action, json)` 式无类型黑盒接口。`/.well-known/torchwood` 自发现继续保留。
4. **减少同步点**：175 个规整 RPC 为后续“SDK 由 proto 生成 + 薄运行时”打好基础，消灭手写 265 个方法转发。

### 2.2 非目标（明确不改的部分）

- **不改 RLS 安全内核与文档权限模型**：三角色（`tw_owner`/`tw_app`/`tw_system`）、`_acl`、`tw_visible`/`tw_can`/`tw_coll_allows`、`tw_set_document_acl` 及 `roles_sig` 防伪造机制本身保留（其密钥轮换仪式与部署作业简化属于正交的基建改造，不依赖本契约）。
- **不改文档查询与写入内核语义**：字符串 `queries` 支持范围、`shared.v1.Query` typed AST、`vectorSearch`、数组八算子、OCC `_version`、`ExecuteTransactions` 的 ATOMIC/PARTIAL 语义全部保留。
- **不改 Runbook 对外文件格式**：Runbook YAML 语法与 **18 个幂等动词 key 保持原样**，用户已有的 runbook 文件不需要修改；变化的只是服务端底层批量执行适配（见 §6.2.4）。
- **不改第三方回调与浏览器跳转裸 HTTP 路径**（见 §4.6.2 清单）。
- **不取消 Redis 在短期凭证中的职责**：OTP、一次性 token、MFA challenge、OAuth state、限流计数继续存 Redis（TTL 自动过期、原子消费是正确设计），契约重构只收敛其上层接口与领域编排，不把验证码搬去 PostgreSQL 建表。

---

## 3. 包、目录、生成与命名规范

### 3.1 新契约目录与包

- **proto 目录**：`proto/api/v1/*.proto`（24 个业务/管理 Service 各一个文件，与 §5 中 `proto_file` 一一对应）。
- **proto package**：`torchwood.api.v1`。
- **go_package**：`github.com/torchwoodcloud/torchwood/genproto/api/v1;apiv1`。
- **import 路径**：以 `proto/` 为 buf module root，新文件内写 `import "api/v1/xxx.proto";` 与 `import "shared/v1/common.proto";`（与现有 `shared/v1/...` 引用方式一致）。
- **生成代码**：沿用现有 `buf.gen.yaml`（`paths=source_relative`），自动生成到 `genproto/api/v1/`（`.pb.go`、`_grpc.pb.go`、`.pb.gw.go`、`.swagger.json`），不手工编辑。
- **`torchwood.shared.v1` 继续保留**：`ListRequest`、`ListResponseMeta`、`Empty`、`Document`、`ArrayUpdate`、`Query`、`ErrorResponse`、`TokenBundle`、`Session` 等继续复用，不做无意义搬家。两面各自重复定义的用户/Session 消息向共享视图收拢（见 §6.1 与附录 C）。
- **旧目录退役**：`proto/client/v1`、`proto/server/v1`、`proto/console/v1` 及对应 `genproto/{client,server,console}` 在最终切换批次整体删除（不保留 `reserved` 墓碑文件）。退役节奏与 `buf breaking` 门禁处理见 §7。

### 3.2 OpenAPI 分组标签 `label`

新契约统一在 `MethodSpec` 或 `ServiceSpec` 中设置文档分组 `label`。**推荐直接用 Service 短名作为 Swagger tag**（如 `"Auth"`、`"Users"`、`"Documents"`、`"RuntimeVariables"`、`"Assets"`），Swagger UI 按 24 个服务干净分组；`exposure` 保持 `EXPOSURE_PUBLIC`（仅限运维内部使用的端点按需设 `EXPOSURE_INTERNAL` 或经网关策略限制，见 §6.6）。此项仅为文档展示，可随时调整（拍板项 Q-11）。

### 3.3 命名规范

1. **强制全称（用户拍板）**：`Runtime Variables` 域所有标识符禁用 `Var` / `VarSet` / `Vars` 缩写，完整对照见 §6.3.4。
2. **其余领域命名**：本次重设计中，跨面合并的资源消息统一采用最通用的领域名（如用户消息统一为 `User`）。`AssetDef`（`Def` 为 `Definition` 缩写）在本次是否一并全称化为 `AssetDefinition` 留作拍板项 **Q-06**（默认本次不动 `AssetDef`，避免非必要扩散；仅 Runtime Variables 按指令强制全称）。
3. **字段命名**：主键与路径参数名严格一致（`google.api.http` 路径参数 `{x}` 绑定 Request 字段 `x`）。User/Group/Admin 资源主键字段沿用源字段名 `id`；跨面参数化用户目标时，`id` 支持字面量 `"me"` 表示当前主体。

---

## 4. 横切契约与安全守卫规则（评审核心）

统一契约最大的风险是：**把原本“只有管理面能调”的能力合并进“普通用户也能调”的接口后，如果只做策略 OR 而不做字段/分支级守卫，就会放大普通用户的权限**。本节定义防止越权的统一硬规则，实施时由统一 helper + 测试矩阵强制保证。

### 4.1 Principal 分类与目标主体解析

系统内存在三类调用凭证（与现有 `contexts.Principal(ctx)` 体系一致）：

| Principal 类别 | 典型凭证 | 默认身份绑定 | 允许指定“他人” `id`/`user_id`/`owner_id`/`subject_id` 的条件 |
|---|---|---|---|
| **终端用户会话** | Client 登录返回的 Bearer JWT / 用户 session | `user_id = 当前登录用户` | **禁止**（除非源契约本身允许，如群成员按 `user_id` 发邀请，见各表） |
| **项目 API Key** | `X-API-Key`（含 `scopes` 与 `principal_kind`） | 绑定到项目 `project_id`；无默认 `user_id` | 持有对应资源管理 `scope` 或具备相应 `principal_kind` 时允许；`user_id` 缺省时按接口语义处理 |
| **Console 管理员会话** | `TORCHWOOD_session_console` HttpOnly cookie + `X-Torchwood-Project` | 项目由 header 或凭证解析 | 通过对应 `admin_role`（如 `admin`/`owner`）或源策略允许的 Console 角色时允许 |

**统一目标主体解析函数**（供 `UsersService`、`PaymentsService`、`AssetsService` 等所有接收目标用户参数的用例复用）：

```go
// ResolveTargetUserID 解析目标用户并执行越权守卫。
// rawID 来自请求字段（或路径参数）；allowAdminScope 为该资源管理读取/写入 scope。
func ResolveTargetUserID(ctx context.Context, rawID string, adminScope string) (string, error) {
    p, ok := contexts.Principal(ctx)
    if !ok {
        return "", status.Error(codes.Unauthenticated, "unauthenticated")
    }
    isSelfToken := rawID == "" || rawID == "me"
    if isSelfToken {
        if p.UserID != "" {
            return p.UserID, nil // 终端用户或带用户上下文的凭证
        }
        if adminScope == "" { // 该接口不允许纯管理凭证调用（如必须指定 subject 的自助接口）
            return "", status.Error(codes.InvalidArgument, "user id is required for non-user principal")
        }
        return "", status.Error(codes.InvalidArgument, "target user id is required when caller has no bound user")
    }
    // 显式指定了具体用户 ID：与本人相同则直接放行（仍需走该用户自身状态校验）
    if p.UserID != "" && p.UserID == rawID {
        return rawID, nil
    }
    // 指定他人：必须具备管理角色或对应管理 scope（复用 grpcapi 策略判定同源函数）
    if policyAllowerAllows(ctx, scopeRequirement(adminScope)) || isConsoleAdminRole(ctx) {
        return rawID, nil
    }
    return "", status.Error(codes.PermissionDenied, "not allowed to act on another user")
}
```

> 注：`policyAllowerAllows` 在实施时直接复用 `grpcapi` 已构建的 `PolicySet`/求值器（或抽取其 `scope`/`admin_role` 求值入口），**不另写一套权限判断逻辑**，保证 proto 注解声明与实际守卫同源。

### 4.2 合并 RPC 的鉴权并集与字段/分支级守卫

**总规则**：

1. **接口级 `policy` 取所有源 RPC 有效策略的逻辑并集（OR）**：用 `grpcapi.v1.method` 的 `any_of` 表达——每个源 RPC 的 `any_of` 组作为一个备选分支（或用 `inherit_default` 与 service 默认策略正确组合）。这样原 client 能调的源合并后依然能调，原 server 能调的合并后依然能调。
2. **合并后接口上的“超集字段”必须做字段级权限守卫**（关键防提权规则）：

| 目标 RPC | 超集字段 / 分支 | 普通终端用户调用时的强制规则 | 管理凭证（admin_role / scope）调用时的规则 |
|---|---|---|---|
| `UsersService.UpdateUser` | `status`、`email_verified` 及其他仅 server `UpdateUser` 暴露的管理字段 | **禁止设置**（非 nil 即返回 `PermissionDenied`）；仅允许改源 `UpdateAccount` 允许的自助字段（如 `name`/`avatar`/`prefs` 等） | 按源 server 权限允许修改全部声明字段 |
| `UsersService.UpdateUser` | `password` / `old_password`（如保留在统一请求中） | 改密码必须走 `UpdateUserPassword`（带 `old_password`）或 `CompleteChallenge(password_reset)`；`UpdateUser` 不直接接受明文改密（若保留字段则要求旧密码校验） | 走 `UpdateUserPassword` |
| `UsersService.GetUser` / `ListUsers` / `DeleteUser` | 目标 `id` 非本人 | `GetUser`/`DeleteUser` 仅限本人（或源明确公开字段）；`ListUsers` 不对普通终端用户开放全量列表 | 按策略允许 |
| `UsersService.ListSessions` / `DeleteSessions` | `id`（用户 ID）、`session_ids`、`all` | `ResolveTargetUserID` 强制只能本人；只能删本人会话 | 可管理目标用户的会话 |
| `AssetsService.ListAssets` / `ListAssetLedger` | `owner_id` 过滤参数 | **服务端强制覆写/校验 `owner_id = Principal.UserID`**（传他人 owner_id 直接 `PermissionDenied`） | 可按 `owner_id` 或 `def_code` 组合过滤 |
| `PaymentsService.GetOrder` / `ListOrders` | `order_id` / `user_id` 过滤 | 强制只能查本人订单（源 `GetMyOrder`/`ListMyOrders` 语义） | 可查任意订单（源 `GetOrder`/`ListOrders` 语义） |
| `SubscriptionsService.GetSubscription` / `ListSubscriptions` | 订阅归属 | 强制只能读本人订阅 | 管理面读全部 |
| `LeaderboardsService.GetEntry` | `subject_id` | `subject_id` 为 `"me"` 或本人 ID 时按本人语义；查他人条目是否允许取决于源 `ListTop`/`GetLeaderboardEntry` 的公开策略（若源 client 无查他人明细权限，则拒绝） | 按管理策略查任意 `subject_id` |
| `LeaderboardsService.SubmitScore` | `subject_id`（代他人提交） | 忽略或拒绝非本人 `subject_id`（源 client 只能给自己提交） | 源 server 具备 `subject` 代提能力，允许指定 |
| `DocumentsService` 全部 10 个 RPC | 数据库连接角色注入（RLS vs bypass） | 见 §4.2.1 文档访问模式矩阵 | 见 §4.2.1 |

#### 4.2.1 文档访问模式矩阵（`DocumentsService` 权限注入）

合并 client/server 两套文档 RPC 后，由后端根据 Principal 与策略判定进入哪种数据库事务身份，**不再依赖 URL 前缀判断**：

| 调用凭证与授权结果 | PostgreSQL 执行身份 | 权限语义（与源对应关系） |
|---|---|---|
| 终端用户会话（Client 源语义） | `SET LOCAL ROLE tw_app` + `app.roles`（含 `roles_sig`） | 受 RLS `tw_visible` 与集合 `permissions` 约束，同原 client 文档面 |
| 受限 API Key（带用户/角色上下文，无 bypass 权限） | `SET LOCAL ROLE tw_app` + 对应角色集合的 `app.roles` + `roles_sig` | 按文档 ACL 与集合权限判定，同原受限 key 行为 |
| Console admin 会话或具备文档管理 bypass scope 的 Server API Key | `tw_system`（BYPASSRLS） | 跨权限管理读写，同原 server 文档面 / `tw_system` 语义 |
| 显式传 `permissions`（写文档 `_acl`） | 一律经 `_acl` 合法通道写入 | `_acl` 修改仍受唯一通道约束，禁止绕过既有 `_acl` 写入规则 |

#### 4.2.2 `oneof` 分支级守卫汇总（Auth 与订阅域）

`CreateSession`、`StartChallenge`、`CompleteChallenge`、`CancelSubscription` 在 proto 上的 `policy` 允许匿名或宽凭证到达，具体分支的主体要求由 app 入口的统一守卫表执行：

| RPC | 分支 | 是否允许匿名调用 | 凭证/前置条件 |
|---|---|---|---|
| `CreateSession` | `password` / `otp` / `oauth` / `magic_link` / `wechat` / `anonymous` | 是 | 按分支校验密码/OTP/授权 code/user_id+secret 等 |
| `CreateSession` | `mfa` | 是（凭挑战令牌） | 必须携带登录第一步签发的有效 `challenge_token`（存 Redis，带 TTL） |
| `StartChallenge` | `email_otp` / `phone_otp` / `magic_link` / `password_recovery` / `oauth_authorize` | 是（沿用源策略） | 发送频率限制（`login_throttle`/`OTPChallengeStore` 限流）与回调 URL 白名单校验 |
| `StartChallenge` | `email_verify` | 按源 `CreateVerification` 策略（当前源策略为准） | 已登录态或源要求的授权上下文 |
| `StartChallenge` | `oauth_link_authorize` | 否（已登录用户） | 当前 Principal 必须是终端用户会话（绑定目标是当前登录用户） |
| `CompleteChallenge` | `email_verify` / `password_reset` / `email_change_confirm` | 是（凭 secret 自证） | `user_id` + `secret` 匹配且未过期、未消费 |
| `CompleteChallenge` | `oauth_link` | 否（已登录用户） | Principal 已登录；绑定的身份归属当前 Principal.UserID |
| `CancelSubscription` | `CANCEL_AT_PERIOD_END` | 否 | 本人订阅（对应源 `CancelAtPeriodEnd`）或管理写权限 |
| `CancelSubscription` | `CANCEL_IMMEDIATELY` / `EXPIRE_NOW` | 否 | 必须 `subscriptions:write` scope 或 `admin/owner`（对应源 `ForceCancel`/`ForceExpire` 的 `requireServerWrite`） |

> 说明：`CreateSession` 各分支在 proto 上声明 `anonymous: true` 的宽入口 policy，是否会绕过现有 `ValidateInterceptor` 之后的策略拦截器？**不会**——策略拦截器看到 `anonymous` 放行进入 handler，handler 第一行即调用 `GuardBranch(ctx, grantBranch)` 执行上表断言；同时对该策略写法补充 authz 矩阵测试（`cmd/server/internal/runtime/grpc_swagger_test.go` 与 `internal/api/interceptor` 测试同步覆盖所有分支的正反用例）。**评审关注**：若不希望 `CreateSession` 在 proto 上显示 `anonymous: true`（避免 Swagger 安全声明显示为无需认证），替代方案见拍板项 **Q-02**（为匿名分支显式声明 `any_of: [{anonymous: true}, {authenticated: true}]` 并在 Swagger security 中用扩展说明，或为 `oauth_link` 单拆 RPC——默认推荐本文的宽入口 + 分支守卫表并补齐 Swagger 描述说明）。

### 4.3 统一 Patch 更新语义（废除 `prefs` 双标与空对象哨兵）

全契约所有 `Update*` / `Patch` 方法遵守同一套规则：

1. **标量与枚举**：一律 `proto3 optional`（Go 指针）。`nil` = 不修改；非 nil = 设置（含空串，前提是字段校验允许空串）。
2. **message 字段（含 `google.protobuf.Struct`、`Timestamp`）**：利用 proto3 message **天然 nil presence**——`nil` = 不修改。废弃“空对象 `{}` = 不修改”的哨兵规则。
3. **`prefs` / `labels` 等键值映射字段的统一语义**（彻底消除 client merge vs server replace 双标）：
   - `prefs == nil`（未传）：不修改；
   - `prefs != nil` 且 `replace_prefs` 未设置或为 `false`（默认）：**顶层键 merge**——合并进现有 JSONB，值为 JSON `null` 的键执行删除；传空对象 `{}` 自然等于“合并空集 = 无变化”，语义安全自洽；
   - 需要整体替换（清空未列出的旧键）时：显式传 `replace_prefs = true`（或 `labels` 同理 `replace_labels`），此时以传入对象完整替换。
   - 原 client `UpdatePrefs` 的 merge 习惯、原 server `UpdateUser` 的 replace 习惯在新 SDK facade 中各自显式带上对应参数，调用方语义不丢、服务端规则只剩一套。
4. **重复字段与数组**：`repeated` 字段在 `Update` 中非 nil/len>0 整体替换（proto3 repeated 无 presence，空数组与未设置在 Go 中均为 len=0；需要“显式清空为空数组”的资源使用 `FieldMask` 或专用字段——本次涉及 `permissions`/`scopes`/`redirect_allowlist` 等更新时，沿用源各资源已有的更新约定并在具体消息注释写清，不新造第三种规则）。

### 4.4 列表、过滤与计数约定（尊重现有 W-K 裁决）

核对 `proto/shared/v1/common.proto` 事实：`ListRequest.filter` / `order_by`（字段号 3、4）已 `reserved` 退役，`queries` DSL 在静态面仅 `ListUsers` 支持白名单解析、其他静态面携带即 `InvalidArgument`。因此新契约**不复活 AIP-160 `filter/order_by`**，统一规则如下：

1. **分页参数**：列表接口沿用 `shared.v1.ListRequest`（`page_size`/`page_token`/`sort_order`）或在资源专用 `List*Request` 中平铺这三个字段（字段名与语义保持一致）。
2. **过滤条件用显式强类型 optional 字段**：本次合并新增的过滤条件（如 `ListAssets` 的 `owner_id`/`def_code`、`ListAssetLedger` 的 `owner_id`/`def_code`、`ListOrders` 的 `user_id`）一律定义为 **Request message 上的显式 optional 字段**，写清 `buf.validate` 约束，映射为参数化 SQL `WHERE`（不经字符串 DSL，不存在注入面，且 OpenAPI schema 自解释）。源原本支持 `queries` 的 `ListUsers` 等接口，其 `queries` 支持范围原样保留并写进注释。
3. **游标与排序**：`sort_order`（ASC/DESC）沿用现有 keyset 游标与方向绑定规则（换向须从第一页重新拉，异向游标报 `InvalidArgument`）。
4. **`CountDocuments` 的承接方式**：`ListDocumentsRequest` 新增 `bool count_only`（默认 `false`）。`count_only = true` 时只执行受 RLS/权限约束的 `SELECT count(*)`，响应中 `meta.total_count` 返回精确值、`documents` 为空、`next_page_token` 为空。普通 `ListDocuments` 默认不额外执行 count 查询（保持 keyset 分页性能与 `total_count ≤0 表 unknown` 的既有约定；确需同时拿总数可传 `with_total=true`——见拍板项 Q-05 关联说明，默认实现 `count_only` 即可覆盖原 `CountDocuments` 全部用例）。

### 4.5 幂等、审计、校验与错误契约

- **请求校验**：形状约束（长度、正则、required、枚举值域）继续用 `buf.validate` 写在 proto 字段上，由 `ValidateInterceptor` 统一求值；跨字段与业务守卫（如 §4.2 矩阵）写在 app 层统一 helper。
- **幂等**：写操作继续支持 `idempotency_key` 字段（或网关映射的 `Idempotency-Key` header）。合并后字段更名的接口（如 `AdjustAsset` 继承 `Grant.idempotency_key`）保留 `idempotency_key` 字段名不变。`CreateSession` 不强制幂等键（登录行为幂等性由会话与 refresh 轮换自身保证）。
- **审计**：审计日志的 `resource` / `resource_type` 字符串同步更新为新资源名（例如 `runtime_var_set`/`var_set` → `runtime_variable_set`，具体旧字符串全局检索替换），审计 payload 脱敏规则（`audit_payload.go`）继续生效。合并后审计事件记录**具体操作分支**（如在 detail 中记 `grant=password` 或 `mode=EXPIRE_NOW`），保证审计可追溯性不因 RPC 合并而丢失。
- **错误码**：沿用 gRPC `codes`（`InvalidArgument`/`Unauthenticated`/`PermissionDenied`/`NotFound`/`AlreadyExists`/`FailedPrecondition`/`Aborted` 等）与 `ErrorResponse` OpenAPI 默认错误模型，不做新旧错误码映射表。

### 4.6 HTTP 路径规范与网关路由安全

#### 4.6.1 路径总规则

- 业务 RPC 统一挂在 **`/v1/`** 根下，**禁止出现 `/v1/server` 或 `/v1/client` 前缀**。绝大多数源 server 路径直接去掉 `/server` 即为新路径。
- Console 业务请求（如 Leaderboards 配置）统一调 `/v1/leaderboards/...` 资源路径，不再使用 `/v1/console/leaderboards/...`。
- **保留 `/v1/console/auth` 前缀的唯一例外**：`ConsoleAuthService` 的 5 条路径保持原样。原因：AGENTS.md 与代码中 refresh cookie 的安全属性限定为 `Path=/v1/console/auth`（限定 cookie 只发往刷新端点，缩小泄露面），保留该路径前缀可原封不动保留这一安全设计。
- 自定义动作用 `google.api.http` 的 `:verb` 后缀（小写 kebab-case，如 `:cancel`、`:rotate-token`、`:verify`），请求体统一 `body: "*"`。非路径字段对 `GET`/`DELETE` 自动作为 query 参数传递。

#### 4.6.2 原样保留的 15 条裸 HTTP 路由（不经 proto `google.api.http` 生成，继续由 `serverhttp` 注册）

| 方法与路径 | 用途 | 本次处理 |
|---|---|---|
| `POST /v1/storage/buckets/{bucketId}/files` | multipart 文件上传（支持权限 DSL） | **路径原样保留** |
| `GET /v1/storage/buckets/{bucketId}/files/{fileId}/download` | 文件下载 | 原样保留 |
| `GET /v1/storage/buckets/{bucketId}/files/{fileId}/view` | 文件内联查看 | 原样保留 |
| `GET /v1/storage/buckets/{bucketId}/files/{fileId}/preview` | 图片预览/缩略 | 原样保留 |
| `POST /v1/storage/buckets/{bucketId}/uploads` | 创建分片上传会话 | 原样保留 |
| `GET /v1/storage/buckets/{bucketId}/uploads/{uploadId}` | 查询分片上传进度 | 原样保留 |
| `POST /v1/storage/buckets/{bucketId}/uploads/{uploadId}/chunks/{partNumber}` | 上传分片 | 原样保留 |
| `POST /v1/storage/buckets/{bucketId}/uploads/{uploadId}/complete` | 合并完成分片上传 | 原样保留 |
| `DELETE /v1/storage/buckets/{bucketId}/uploads/{uploadId}` | 中止分片上传 | 原样保留 |
| `GET` / `POST /f/{project_id}/{trigger_token}` | Functions HTTP 触发器入口（外部回调） | 原样保留（2 条 method） |
| `GET /v1/account/oauth2/{provider}/authorize` | OAuth 浏览器 302 跳转发起 | **原样保留路径**（避免改外部 OAuth 平台配置，拍板项 Q-10） |
| `GET /v1/account/oauth2/{provider}/callback` | OAuth 浏览器回调 | **原样保留路径**（拍板项 Q-10） |
| `POST /v1/payments/callbacks/{provider}` | 支付渠道异步回调（Stripe/微信/支付宝验签） | 原样保留 |
| `GET /.well-known/torchwood` | 实例/项目自发现与能力清单 | 原样保留，内容适配新契约 service/scope 列表 |

> 注：上表路径参数名 `{bucketId}` 等为现有 `serverhttp` 手写路由写法，本次不改这些路由注册代码，因此上表保留原拼写；它们与 §5 新 proto 生成路由已用脚本做统一 Trie 校验，无冲突。OAuth 的 `authorize`/`callback` 与 proto 生成的 `/v1/auth/...` 路径不同，也不冲突。

#### 4.6.3 本次设计已提前拦截并规避的 3 处网关路由冲突（实录）

如果简单地“把所有源路径去掉 `/v1/server` 并合并”，以下 **3 处会导致 `grpc-gateway` `ServeMux` 启动时因 pattern 冲突 panic 或路由串台**。本文路径表已通过脚本全部规避：

1. **排行榜静态段与参数段同层混用**：源 server 配置路径为 `/v1/server/leaderboards`（若建 `/boards` 静态子段则为 `boards`），源 client 提交路径为 `/v1/leaderboards/{board_id}:submit`。合并到 `/v1/leaderboards` 下后，`boards`（literal）与 `{board_id}`（param）处于同一层级。
   - **规避方案**：所有排行榜路径（含 Board 配置与分数/榜单查询）统一收在 `/v1/leaderboards/boards/...` 之下（如 `/boards/{board_id}:submit`、`/boards/{board_id}/top`），父路径下只有一个静态子段 `boards`，彻底无混用。
2. **订阅实例参数段与套餐 `plans` 静态段冲突**：源 server `GetSubscription` 路径为 `/v1/server/subscriptions/{subscription_id}`，源 client/server `ListPlans` 路径为 `/v1/subscriptions/plans`。去掉 `/server` 后两者同在 `/v1/subscriptions/` 下，参数段 `{subscription_id}` 与静态段 `plans` 相邻冲突。
   - **规避方案**：套餐 Plan 作为独立资源挂到 `/v1/subscription-plans`（CRUD 5 条），订阅实例保留 `/v1/subscriptions` 与 `/v1/subscriptions/{subscription_id}`。各自前缀下无静态/参数混用，REST 层级反而更清晰。
3. **`Storage.CreateFile` 与裸 HTTP multipart 上传路径完全相同**：源 `CreateFile`（proto `bytes data` JSON 内联上传）去掉 `/server` 后是 `POST /v1/storage/buckets/{bucket_id}/files`，与裸 HTTP multipart 上传 `POST /v1/storage/buckets/{bucketId}/files` 仅参数名不同（路由 pattern 等价，后注册覆盖先注册导致其中一种上传方式静默失效！）。
   - **规避方案**：proto 的 `CreateFile`（`bytes data` 便捷内联上传）改到扁平路径 **`POST /v1/storage/files`**（`bucket_id` 放 body）；裸 HTTP multipart 上传路径不动。两种上传能力都保留且互不覆盖。

---

## 5. 24 个 Service 目标契约全表（175 RPC）

**阅读说明**：
- 每张表对应一个新 proto 文件（位于 `proto/api/v1/`），`package torchwood.api.v1`。
- “权限策略”列中的 `admin_role(a,b)`、`scope(s)`、`principal_kind(k)` 对应 `grpcapi.v1.policy` 中 `require.kind` 与 `values`；合并接口实施时按 §4.2 的“源策略 OR 并集 + 字段/分支守卫”展开为正式 `policy` 声明，表中为便于评审阅读的策略摘要。
- “合并来源”列使用简写 `<源面>.<去Service后缀服务名>.<源方法>`（如 `client.Account.SignUp` = `proto/client/v1/account.proto` 中 `torchwood.client.v1.AccountService.SignUp`）。完整包名和逐源反向索引见附录 B。

### 5.1 `AuthService`（12 RPC）

- **职责**：认证会话、挑战、MFA 与令牌校验（统一登录与凭证验证入口）
- **目标 proto 文件**：`proto/api/v1/auth.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.AuthService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 1 | `SignUp` | `POST /v1/auth/sign-up` | User + TokenBundle（吸收注册策略/邀请码） | anonymous（受注册策略开关约束） | client.Account.SignUp | 单源路径/命名调整 |
| 2 | `CreateSession` | `POST /v1/auth/sessions` | oneof grant（7 分支）: password / otp / oauth / magic_link / wechat / anonymous / mfa → CreateSessionResponse{user, tokens, mfa_required, challenge_token, factors}（完整保留 MFA 二步中间态） | policy 允许匿名到达，按分支校验凭证；mfa_required=true 时返回 challenge_token 不签发 tokens（沿用源 SignInResponse 语义） | client.Account.SignIn<br>client.Account.CreateEmailOTPSession<br>client.Account.CreatePhoneOTPSession<br>client.Account.CreateOAuth2TokenSession<br>client.Account.UpdateMagicURLSession<br>client.Account.CreateWeChatMiniProgramSession<br>client.Account.CreateAnonymousSession<br>client.Account.CreateMFASession | 8 个源 RPC 合一为 CreateSession 登录消费入口（OAuth 跳转发起移至 StartChallenge） |
| 3 | `RefreshToken` | `POST /v1/auth/token:refresh` | {refresh_token} → TokenBundle | 凭 refresh_token 自证（anonymous policy） | client.Account.RefreshToken | 单源路径/命名调整 |
| 4 | `SignOut` | `POST /v1/auth/sign-out` | 注销当前会话（可带 session_id） → Empty | 已登录会话 | client.Account.SignOut | 单源路径/命名调整 |
| 5 | `VerifyToken` | `POST /v1/auth/tokens:verify` | {token?}：传 token 校验外部令牌；不传则自省当前凭证（替代 WhoAmI） → PrincipalInfo | 源 VerifyToken 策略 OR 源 WhoAmI 策略 | server.Auth.VerifyToken<br>server.APIKeys.WhoAmI | 多源合并（2→1） |
| 6 | `StartChallenge` | `POST /v1/auth/challenges` | oneof purpose（7 分支）: email_otp / phone_otp / magic_link / email_verify / password_recovery / oauth_authorize / oauth_link_authorize → StartChallengeResponse{challenge_id?, expire_at?, redirect_url?, user_id?} | anonymous policy + 分支守卫：email_verify 与 oauth_link_authorize 要求已登录；password_recovery 对存在与否统一返回防账号枚举 | client.Account.CreateEmailOTP<br>client.Account.CreatePhoneOTP<br>client.Account.CreateMagicURLSession<br>client.Account.CreateVerification<br>client.Account.CreateRecovery<br>client.Account.CreateOAuth2Session<br>client.Account.CreateOAuth2LinkSession | 7 个发起类源 RPC 合一（含两个返回 redirect_url 的 OAuth 发起）；短期凭证继续存 Redis（TTL） |
| 7 | `CompleteChallenge` | `POST /v1/auth/challenges:complete` | oneof payload（4 分支）: email_verify{user_id,secret} / password_reset{user_id,secret,password} / email_change_confirm{user_id,secret} / oauth_link{provider,code,state} → CompleteChallengeResponse{user?}（除 password_reset 外返回 user，与源 I/O 一致） | 前 3 分支凭 secret 自证（anonymous 可达）；oauth_link 分支强制要求已登录 Principal | client.Account.UpdateVerification<br>client.Account.UpdateRecovery<br>client.Account.ConfirmEmailChange<br>client.Account.CreateOAuth2LinkTokenSession | 路径不带参数，凭证全在 body oneof 中；4 个确认/消费源 RPC 合一 |
| 8 | `CreateJWT` | `POST /v1/auth/jwt` | 用当前会话签发短期一次性 JWT → {jwt, expires_at?} | 已登录终端用户会话 | client.Account.CreateJWT | 单源路径/命名调整 |
| 9 | `ListFactors` | `GET /v1/auth/factors` | 当前用户 MFA 因子列表 → {factors[]} | 已登录终端用户会话 | client.Account.ListFactors | 单源路径/命名调整 |
| 10 | `CreateFactor` | `POST /v1/auth/factors` | {type: TOTP} → 待激活因子与 otpauth URI | 已登录终端用户会话 | client.Account.CreateTOTPFactor | 更名自 CreateTOTPFactor，请求泛化 type 字段（当前仍只支持 TOTP） |
| 11 | `VerifyFactor` | `POST /v1/auth/factors/{factor_id}:verify` | {factor_id, code} → 激活后的 Factor | 已登录终端用户会话 | client.Account.VerifyTOTPFactor | 单源路径/命名调整 |
| 12 | `DeleteFactor` | `DELETE /v1/auth/factors/{factor_id}` | {factor_id} → Empty | 已登录终端用户会话 | client.Account.DeleteFactor | 单源路径/命名调整 |

### 5.2 `UsersService`（10 RPC）

- **职责**：用户资料、偏好、会话与账号日志（主键 id 支持 "me" 表示当前主体）
- **目标 proto 文件**：`proto/api/v1/users.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.UsersService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 13 | `CreateUser` | `POST /v1/users` | 管理员建用户（email/password/name/labels/prefs） → User | admin_role(admin,owner) OR scope(users:write) | server.Users.CreateUser | 仅路径去前缀/平移 |
| 14 | `ListUsers` | `GET /v1/users` | ListRequest + 可选强类型过滤（status/email 等） → ListUsersResponse | admin_role(admin,owner) OR scope(users:read) | server.Users.ListUsers | 仅路径去前缀/平移 |
| 15 | `GetUser` | `GET /v1/users/{id}` | id（支持 "me"，字段沿用源 id）→ User（含 prefs/labels） | 本人 OR admin_role(admin,owner) OR scope(users:read) | server.Users.GetUser<br>client.Account.Me<br>client.Account.GetPrefs | GetPrefs 由 User.prefs 字段承接 |
| 16 | `UpdateUser` | `PATCH /v1/users/{id}` | id（支持 "me"，字段沿用源 id）+ optional name/status/email/avatar/labels/prefs（统一 Patch 语义） → User | 本人（仅允许自助字段）OR admin_role(admin,owner) OR scope(users:write) | server.Users.UpdateUser<br>client.Account.UpdateAccount<br>client.Account.UpdatePrefs | 多源合并（3→1） |
| 17 | `DeleteUser` | `DELETE /v1/users/{id}` | 删除用户（注销/管理删除） → Empty | 本人（受账号注销策略约束）OR admin_role(admin,owner) OR scope(users:write) | server.Users.DeleteUser<br>client.Account.DeleteAccount | 多源合并（2→1） |
| 18 | `UpdateUserPassword` | `PUT /v1/users/{id}/password` | {old_password?（本人改必填，管理员改免填）, new_password} → Empty | 本人（校验旧密码）OR admin_role(admin,owner) OR scope(users:write) | server.Users.UpdateUserPassword | 单源路径/命名调整 |
| 19 | `ListSessions` | `GET /v1/users/{id}/sessions` | id（支持 "me"，字段沿用源 id）分页 → ListSessionsResponse | 本人 OR admin_role(admin,owner) OR scope(users:read) | server.Users.ListUserSessions<br>client.Account.ListSessions | 多源合并（2→1） |
| 20 | `DeleteSessions` | `POST /v1/users/{id}/sessions:delete` | {session_ids[] \| all: bool, except_current?: bool} → {deleted_count} | 本人 OR admin_role(admin,owner) OR scope(users:write) | client.Account.DeleteSession<br>client.Account.DeleteSessions<br>server.Users.DeleteUserSession | 三个删除会话入口合一；用 POST :delete 避免 DELETE 携带复杂 body 的网关兼容问题 |
| 21 | `CreateUserToken` | `POST /v1/users/{id}/tokens` | 模拟登录/签发指定用户 token → TokenBundle | admin_role(admin,owner) OR scope(users:write) | server.Users.CreateUserToken | 仅路径去前缀/平移 |
| 22 | `ListUserLogs` | `GET /v1/users/{id}/logs` | id（新声明目标字段，支持 "me"）+ 分页 → ListLogsResponse | 本人 OR admin_role(admin,owner) OR scope(users:read) | client.Account.ListLogs | 单源路径/命名调整 |

### 5.3 `ConsoleAuthService`（5 RPC）

- **职责**：平台控制台管理员自身的 Cookie 会话（内部复用统一 SessionIssuer）
- **目标 proto 文件**：`proto/api/v1/console_auth.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.ConsoleAuthService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 23 | `SignIn` | `POST /v1/console/auth/sign-in` | 管理员邮箱密码登录，写 HttpOnly cookie + refresh cookie（限 /v1/console/auth 路径） | anonymous | console.ConsoleAuth.SignIn | 路径原样保留以维持 refresh cookie Path 安全边界 |
| 24 | `RefreshToken` | `POST /v1/console/auth/refresh` | 用限路径 refresh cookie 轮换会话 | anonymous | console.ConsoleAuth.RefreshToken | 路径原样保留以维持 refresh cookie Path 安全边界 |
| 25 | `SignOut` | `POST /v1/console/auth/sign-out` | 注销当前 Console 会话并清 cookie | anonymous | console.ConsoleAuth.SignOut | 路径原样保留以维持 refresh cookie Path 安全边界 |
| 26 | `GetSetupStatus` | `GET /v1/console/auth/setup-status` | 查询平台是否已完成初始管理员设置 | anonymous | console.ConsoleAuth.GetSetupStatus | 路径原样保留以维持 refresh cookie Path 安全边界 |
| 27 | `SignUp` | `POST /v1/console/auth/sign-up` | 初始管理员设置注册（仅 setup 未完成时开放） | anonymous | console.ConsoleAuth.SignUp | 路径原样保留以维持 refresh cookie Path 安全边界 |

### 5.4 `AdminsService`（5 RPC）

- **职责**：平台级管理员账号管理（与项目用户体系隔离）
- **目标 proto 文件**：`proto/api/v1/admins.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.AdminsService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 28 | `ListAdmins` | `GET /v1/console/admins` | 管理员列表 | service_default | console.Admins.ListAdmins | 仅路径去前缀/平移 |
| 29 | `CreateAdmin` | `POST /v1/console/admins` | 创建管理员 → Admin | service_default | console.Admins.CreateAdmin | 仅路径去前缀/平移 |
| 30 | `GetAdmin` | `GET /v1/console/admins/{id}` | id（新声明目标字段，支持 "me"，源 GetCurrentAdminRequest 为空消息） → Admin | 本人或平台管理员 | console.Admins.GetCurrentAdmin | 不再单独注册 /admins/me 静态路由，由参数模板承接 |
| 31 | `UpdateAdmin` | `PATCH /v1/console/admins/{id}` | id 支持 "me"（吸收 UpdateCurrentAdmin） + optional 字段 → Admin | 本人改自己资料/密码；提权改角色需 owner/admin 规则（沿用源 app 守卫） | console.Admins.UpdateAdmin<br>console.Admins.UpdateCurrentAdmin | 多源合并（2→1） |
| 32 | `DeleteAdmin` | `DELETE /v1/console/admins/{id}` | 删除管理员 → Empty | service_default | console.Admins.DeleteAdmin | 仅路径去前缀/平移 |

### 5.5 `ProjectsService`（8 RPC）

- **职责**：项目管理与项目邀请码
- **目标 proto 文件**：`proto/api/v1/projects.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.ProjectsService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 33 | `CreateProject` | `POST /v1/projects` | CreateProjectRequest | service_default | server.Projects.CreateProject | 仅路径去前缀/平移 |
| 34 | `ListProjects` | `GET /v1/projects` | ListRequest | service_default | server.Projects.ListProjects | 仅路径去前缀/平移 |
| 35 | `GetProject` | `GET /v1/projects/{id}` | GetProjectRequest | service_default | server.Projects.GetProject | 仅路径去前缀/平移 |
| 36 | `UpdateProject` | `PATCH /v1/projects/{id}` | Project 字段更新 + optional redirect_allowlist（吸收 UpdateOAuthRedirectAllowlist） | admin_role(admin,owner) OR scope(projects:write) | server.Projects.UpdateProject<br>server.Projects.UpdateOAuthRedirectAllowlist | 多源合并（2→1） |
| 37 | `DeleteProject` | `DELETE /v1/projects/{id}` | GetProjectRequest | service_default | server.Projects.DeleteProject | 仅路径去前缀/平移 |
| 38 | `CreateInviteCode` | `POST /v1/projects/{project_id}/invite-codes` | 创建项目邀请码 | service_default | server.Projects.CreateInviteCode | 仅路径去前缀/平移 |
| 39 | `ListInviteCodes` | `GET /v1/projects/{project_id}/invite-codes` | 分页列邀请码 | service_default | server.Projects.ListInviteCodes | 仅路径去前缀/平移 |
| 40 | `DeleteInviteCode` | `DELETE /v1/projects/{project_id}/invite-codes/{id}` | 删除邀请码 | service_default | server.Projects.DeleteInviteCode | 仅路径去前缀/平移 |

### 5.6 `APIKeysService`（5 RPC）

- **职责**：项目 API Key 管理（WhoAmI 已并入 AuthService.VerifyToken）
- **目标 proto 文件**：`proto/api/v1/api_keys.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.APIKeysService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 41 | `CreateAPIKey` | `POST /v1/api-keys` | CreateAPIKeyRequest → APIKeyWithSecret | service_default | server.APIKeys.CreateAPIKey | 仅路径去前缀/平移 |
| 42 | `ListAPIKeys` | `GET /v1/api-keys` | ListAPIKeysRequest → ListAPIKeysResponse | service_default | server.APIKeys.ListAPIKeys | 仅路径去前缀/平移 |
| 43 | `GetAPIKey` | `GET /v1/api-keys/{id}` | GetAPIKeyRequest → APIKey | service_default | server.APIKeys.GetAPIKey | 仅路径去前缀/平移 |
| 44 | `UpdateAPIKey` | `PATCH /v1/api-keys/{id}` | UpdateAPIKeyRequest → APIKey | service_default | server.APIKeys.UpdateAPIKey | 仅路径去前缀/平移 |
| 45 | `DeleteAPIKey` | `DELETE /v1/api-keys/{id}` | GetAPIKeyRequest → Empty | service_default | server.APIKeys.DeleteAPIKey | 仅路径去前缀/平移 |

### 5.7 `OAuthProvidersService`（3 RPC）

- **职责**：项目 OAuth 提供方配置
- **目标 proto 文件**：`proto/api/v1/oauth_providers.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.OAuthProvidersService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 46 | `ListOAuthProviders` | `GET /v1/oauth-providers` | ListRequest → ListOAuthProvidersResponse | service_default | server.OAuthProviders.ListOAuthProviders | 仅路径去前缀/平移 |
| 47 | `UpsertOAuthProvider` | `PUT /v1/oauth-providers/{provider}` | UpsertOAuthProviderRequest → OAuthProvider | service_default | server.OAuthProviders.UpsertOAuthProvider | 仅路径去前缀/平移 |
| 48 | `DeleteOAuthProvider` | `DELETE /v1/oauth-providers/{provider}` | DeleteOAuthProviderRequest → Empty | service_default | server.OAuthProviders.DeleteOAuthProvider | 仅路径去前缀/平移 |

### 5.8 `AuditLogsService`（1 RPC）

- **职责**：审计日志查询
- **目标 proto 文件**：`proto/api/v1/audit_logs.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.AuditLogsService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 49 | `ListAuditLogs` | `GET /v1/audit-logs` | ListAuditLogsRequest → ListAuditLogsResponse | service_default | server.AuditLogs.ListAuditLogs | 仅路径去前缀/平移 |

### 5.9 `DatabasesService`（11 RPC）

- **职责**：数据库、集合与集合 Schema 批量变更元数据面
- **目标 proto 文件**：`proto/api/v1/databases.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.DatabasesService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 50 | `CreateDatabase` | `POST /v1/databases` | CreateDatabaseRequest → Database | service_default | server.Databases.CreateDatabase | 仅路径去前缀/平移 |
| 51 | `ListDatabases` | `GET /v1/databases` | ListRequest → ListDatabasesResponse | service_default | server.Databases.ListDatabases | 仅路径去前缀/平移 |
| 52 | `GetDatabase` | `GET /v1/databases/{id}` | GetDatabaseRequest → Database | service_default | server.Databases.GetDatabase | 仅路径去前缀/平移 |
| 53 | `DeleteDatabase` | `DELETE /v1/databases/{id}` | GetDatabaseRequest → Empty | service_default | server.Databases.DeleteDatabase | 仅路径去前缀/平移 |
| 54 | `CreateCollection` | `POST /v1/databases/{database_id}/collections` | CreateCollectionRequest → Collection（新增可选内联 attributes[] / indexes[]，一次建表） | service_default | server.Databases.CreateCollection | 内联字段规格与 ApplySchemaChanges 复用同一 CreateAttributeSpec/CreateIndexSpec |
| 55 | `ListCollections` | `GET /v1/databases/{database_id}/collections` | ListCollectionsRequest → ListCollectionsResponse | service_default | server.Databases.ListCollections | 仅路径去前缀/平移 |
| 56 | `GetCollection` | `GET /v1/databases/{database_id}/collections/{collection_id}` | GetCollectionRequest → Collection | service_default | server.Databases.GetCollection | 仅路径去前缀/平移 |
| 57 | `UpdateCollection` | `PATCH /v1/databases/{database_id}/collections/{collection_id}` | UpdateCollectionRequest → Collection | service_default | server.Databases.UpdateCollection | 仅路径去前缀/平移 |
| 58 | `DeleteCollection` | `DELETE /v1/databases/{database_id}/collections/{collection_id}` | GetCollectionRequest → Empty | service_default | server.Databases.DeleteCollection | 仅路径去前缀/平移 |
| 59 | `ApplySchemaChanges` | `PUT /v1/databases/{database_id}/collections/{collection_id}/schema` | {database_id, collection_id, repeated SchemaChange changes[]} → 应用后完整 Collection（单事务原子顺序执行，失败全回滚） | admin_role(admin,owner) OR scope(databases:write) | server.Databases.CreateAttribute<br>server.Databases.DeleteAttribute<br>server.Databases.RestoreAttribute<br>server.Databases.RetireAttribute<br>server.Databases.MigrateAttribute<br>server.Databases.CreateIndex<br>server.Databases.DeleteIndex | 7 个属性/索引演进 RPC 合一；SchemaChange.oneof 含 7 个强类型分支 |
| 60 | `ExportCollectionSchema` | `GET /v1/databases/{database_id}/collections/{collection_id}:exportSchema` | ExportCollectionSchemaRequest → ExportCollectionSchemaResponse | service_default | server.Databases.ExportCollectionSchema | 仅路径去前缀/平移 |

### 5.10 `DocumentsService`（10 RPC）

- **职责**：业务文档数据面（合并 client 与 server 两套重复文档契约）
- **目标 proto 文件**：`proto/api/v1/documents.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.DocumentsService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 61 | `CreateDocument` | `POST /v1/databases/{database_id}/collections/{collection_id}/documents` | 文档 data/permissions/id? + 可选 owner 上下文 → Document（_version OCC） | 策略取源 client 与 server 策略并集；服务端按 Principal 档位注入 RLS(tw_app) 或管理 bypass | client.Databases.CreateDocument<br>server.Databases.CreateDocument | 跨面 2 源合一 |
| 62 | `GetDocument` | `GET /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | document_id（proto 字段沿用源命名，HTTP 参数名映射见注） → Document | 同上（统一文档权限注入） | client.Databases.GetDocument<br>server.Databases.GetDocument | 路径与字段名沿用源 document_id |
| 63 | `ListDocuments` | `GET /v1/databases/{database_id}/collections/{collection_id}/documents` | shared.v1.Query / typed filter、分页 + count_only / with_total → ListDocumentsResponse（count_only=true 时只跑 count 并填 total_count） | 同上 | client.Databases.ListDocuments<br>server.Databases.ListDocuments<br>client.Databases.CountDocuments<br>server.Databases.CountDocuments | CountDocuments 由显式 count_only=true 承接（默认不额外跑 count） |
| 64 | `UpdateDocument` | `PATCH /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | data / increment / array_updates 八算子 + OCC expected_version → Document | 同上 | client.Databases.UpdateDocument<br>server.Databases.UpdateDocument | 跨面 2 源合一 |
| 65 | `UpsertDocument` | `PUT /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | data / array_updates + 冲突分支 → Document | 同上 | client.Databases.UpsertDocument<br>server.Databases.UpsertDocument | 路径与动词沿用源 PUT |
| 66 | `DeleteDocument` | `DELETE /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | document_id + 可选 OCC expected_version → Empty | 同上 | client.Databases.DeleteDocument<br>server.Databases.DeleteDocument | 跨面 2 源合一 |
| 67 | `ListChanges` | `GET /v1/databases/{database_id}/collections/{collection_id}/changes` | since_seq / limit 游标 → 增量变更事件 + next_seq（outbox seq 语义） | 同上 | client.Databases.ListChanges<br>server.Databases.ListChanges | 路径保留源 :changes 后缀形式（实施按源 path 对齐） |
| 68 | `AggregateDocuments` | `POST /v1/databases/{database_id}/collections/{collection_id}/documents:aggregate` | 聚合管道/分组计数请求 → AggregateResponse | admin_role(admin,owner) OR scope(databases:read)（或按源策略并集） | server.Databases.AggregateDocuments | 仅路径去前缀/平移 |
| 69 | `BulkWriteDocuments` | `POST /v1/databases/{database_id}/collections/{collection_id}/documents:bulkWrite` | oneof operation: update(filter/ids, data/array_updates) \| delete(filter/ids) + 选项 → 批量结果（成功数/失败明细） | admin_role(admin,owner) OR scope(databases:write) | server.Databases.BulkUpdateDocuments<br>server.Databases.BulkDeleteDocuments | 多源合并（2→1） |
| 70 | `ExecuteTransactions` | `POST /v1/databases/{database_id}/documents:execute-tx` | ExecuteTransactionsRequest（ATOMIC / PARTIAL + array_updates + OCC，跨集合操作） → ExecuteTransactionsResponse | service_default | server.Databases.ExecuteTransactions | 仅路径去前缀/平移 |

### 5.11 `StorageService`（12 RPC）

- **职责**：Bucket 与文件元数据管理（二进制/分片传输继续走保留的裸 HTTP 端点）
- **目标 proto 文件**：`proto/api/v1/storage.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.StorageService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 71 | `CreateBucket` | `POST /v1/storage/buckets` | CreateBucketRequest → Bucket | service_default | server.Storage.CreateBucket | 仅路径去前缀/平移 |
| 72 | `ListBuckets` | `GET /v1/storage/buckets` | ListRequest → ListBucketsResponse | service_default | server.Storage.ListBuckets | 仅路径去前缀/平移 |
| 73 | `GetBucket` | `GET /v1/storage/buckets/{id}` | GetBucketRequest → Bucket | service_default | server.Storage.GetBucket | 仅路径去前缀/平移 |
| 74 | `DeleteBucket` | `DELETE /v1/storage/buckets/{id}` | GetBucketRequest → Empty | service_default | server.Storage.DeleteBucket | 仅路径去前缀/平移 |
| 75 | `UpdateBucket` | `PATCH /v1/storage/buckets/{id}` | UpdateBucketRequest → Bucket | service_default | server.Storage.UpdateBucket | 仅路径去前缀/平移 |
| 76 | `CreateFile` | `POST /v1/storage/files` | CreateFileRequest → File | service_default | server.Storage.CreateFile | 改扁平路径避免与裸 HTTP multipart 上传 POST .../buckets/{id}/files 撞路由（bytes data 内联上传能力保留） |
| 77 | `ListFiles` | `GET /v1/storage/buckets/{bucket_id}/files` | ListFilesRequest → ListFilesResponse | service_default | server.Storage.ListFiles | 仅路径去前缀/平移 |
| 78 | `GetFile` | `GET /v1/storage/buckets/{bucket_id}/files/{file_id}` | GetFileRequest → File | service_default | server.Storage.GetFile | 仅路径去前缀/平移 |
| 79 | `DeleteFile` | `DELETE /v1/storage/buckets/{bucket_id}/files/{file_id}` | GetFileRequest → Empty | service_default | server.Storage.DeleteFile | 仅路径去前缀/平移 |
| 80 | `UpdateFile` | `PATCH /v1/storage/buckets/{bucket_id}/files/{file_id}` | UpdateFileRequest → File | service_default | server.Storage.UpdateFile | 仅路径去前缀/平移 |
| 81 | `CreateFileToken` | `POST /v1/storage/buckets/{bucket_id}/files/{file_id}/tokens` | CreateFileTokenRequest → FileToken | service_default | server.Storage.CreateFileToken | 仅路径去前缀/平移 |
| 82 | `GetStorageUsage` | `GET /v1/storage/usage` | GetStorageUsageRequest → StorageUsage | service_default | server.Storage.GetStorageUsage | 仅路径去前缀/平移 |

### 5.12 `FunctionsService`（12 RPC）

- **职责**：函数定义、调用、触发器与调用记录
- **目标 proto 文件**：`proto/api/v1/functions.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.FunctionsService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 83 | `InvokeFunction` | `POST /v1/functions/{function_id}:invoke` | function_id + 调用载荷/方法/headers（管理调用可带 user_id 模拟用户） → 执行结果 | 源 client 与 server InvokeFunction 策略并集；按调用凭证注入身份 | client.Functions.InvokeFunction<br>server.Functions.InvokeFunction | 跨面同名合一 |
| 84 | `CreateFunction` | `POST /v1/functions` | CreateFunction 标准载荷 → 对应响应 | service_default | server.Functions.CreateFunction | 仅路径去前缀/平移 |
| 85 | `ListFunctions` | `GET /v1/functions` | ListFunctions 标准载荷 → 对应响应 | service_default | server.Functions.ListFunctions | 仅路径去前缀/平移 |
| 86 | `GetFunction` | `GET /v1/functions/{function_id}` | GetFunction 标准载荷 → 对应响应 | service_default | server.Functions.GetFunction | 仅路径去前缀/平移 |
| 87 | `UpdateFunction` | `PATCH /v1/functions/{function_id}` | optional 更新字段 + optional scopes（吸收 SetFunctionScopes） → Function | admin_role(admin,owner) OR scope(functions:write) | server.Functions.UpdateFunction<br>server.Functions.SetFunctionScopes | 多源合并（2→1） |
| 88 | `DeleteFunction` | `DELETE /v1/functions/{function_id}` | 删除函数及其触发器 → Empty | service_default | server.Functions.DeleteFunction | 仅路径去前缀/平移 |
| 89 | `RotateFunctionToken` | `POST /v1/functions/{function_id}:rotate-token` | {function_id, trigger_id?}：trigger_id 为空轮换函数调用 secret，非空轮换指定 trigger token → 新凭证（仅本次可见） | admin_role(admin,owner) OR scope(functions:write) | server.Functions.RotateFunctionSecret<br>server.Functions.RotateFunctionTriggerToken | 两个轮换入口合一 |
| 90 | `CreateFunctionTrigger` | `POST /v1/functions/{function_id}/triggers` | CreateFunctionTrigger 标准载荷 → 对应响应 | service_default | server.Functions.CreateFunctionTrigger | 仅路径去前缀/平移 |
| 91 | `ListFunctionTriggers` | `GET /v1/functions/{function_id}/triggers` | ListFunctionTriggers 标准载荷 → 对应响应 | service_default | server.Functions.ListFunctionTriggers | 仅路径去前缀/平移 |
| 92 | `DeleteFunctionTrigger` | `DELETE /v1/functions/{function_id}/triggers/{trigger_id}` | DeleteFunctionTrigger 标准载荷 → 对应响应 | service_default | server.Functions.DeleteFunctionTrigger | 仅路径去前缀/平移 |
| 93 | `ListInvocations` | `GET /v1/functions/{function_id}/invocations` | ListInvocations 标准载荷 → 对应响应 | service_default | server.Functions.ListInvocations | 仅路径去前缀/平移 |
| 94 | `GetInvocation` | `GET /v1/functions/{function_id}/invocations/{invocation_id}` | GetInvocation 标准载荷 → 对应响应 | service_default | server.Functions.GetInvocation | 仅路径去前缀/平移 |

### 5.13 `GroupsService`（10 RPC）

- **职责**：用户组与成员关系（合并跨面重复 CRUD）
- **目标 proto 文件**：`proto/api/v1/groups.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.GroupsService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 95 | `CreateGroup` | `POST /v1/groups` | name/preferences? 等 → Group | 策略取源 client 与 server CreateGroup 并集 | client.Groups.CreateGroup<br>server.Groups.CreateGroup | 多源合并（2→1） |
| 96 | `ListGroups` | `GET /v1/groups` | 分页（普通用户自动只看所在组，管理面看全项目） → ListGroupsResponse | 登录用户 OR 管理 scope（按源策略并集） | client.Groups.ListGroups<br>server.Groups.ListGroups | 多源合并（2→1） |
| 97 | `GetGroup` | `GET /v1/groups/{id}` | {id} → Group（含 preferences/prefs） | 组成员 OR 管理 scope | client.Groups.GetGroup<br>server.Groups.GetGroup<br>server.Groups.GetGroupPrefs | GetGroupPrefs 由 Group 内 prefs 字段承接 |
| 98 | `UpdateGroup` | `PATCH /v1/groups/{id}` | {group_id, optional name, optional prefs} → Group | 组 owner/admin 角色 OR 管理 scope | server.Groups.UpdateGroupPrefs | 【能力补齐】吸收 UpdateGroupPrefs，并开放 optional name 更新（源 proto 未提供改组名入口） |
| 99 | `DeleteGroup` | `DELETE /v1/groups/{id}` | 删除组 → Empty | 组 owner OR 管理 scope | client.Groups.DeleteGroup<br>server.Groups.DeleteGroup | 多源合并（2→1） |
| 100 | `CreateMembership` | `POST /v1/groups/{group_id}/memberships` | {group_id, user_id/email 等（客户端邀请语义保留）, roles[]} → Membership | 按源 client 邀请与 server 管理策略并集，app 内按主体分流 | client.Groups.CreateMembership<br>server.Groups.CreateMembership | 多源合并（2→1） |
| 101 | `ListMemberships` | `GET /v1/groups/{group_id}/memberships` | 分页 → ListMembershipsResponse | 组成员 OR 管理 scope | client.Groups.ListMemberships<br>server.Groups.ListMemberships | 多源合并（2→1） |
| 102 | `GetMembership` | `GET /v1/groups/{group_id}/memberships/{membership_id}` | 查单条成员关系 → Membership | 本人成员关系可读 OR 组成员/管理权限 | server.Groups.GetMembership | 仅路径去前缀/平移 |
| 103 | `UpdateMembership` | `PATCH /v1/groups/{group_id}/memberships/{membership_id}` | {optional roles, optional status}（吸收 UpdateMembershipStatus 与 UpdateMembership） → Membership | 组 owner/admin OR 受邀人本人接受/拒绝（app 内守卫） | server.Groups.UpdateMembership<br>server.Groups.UpdateMembershipStatus<br>client.Groups.UpdateMembershipStatus | 多源合并（3→1） |
| 104 | `DeleteMembership` | `DELETE /v1/groups/{group_id}/memberships/{membership_id}` | 移除成员/退出组 → Empty | 本人退出 OR 组管理员 OR 管理 scope | client.Groups.DeleteMembership<br>server.Groups.DeleteMembership | 多源合并（2→1） |

### 5.14 `LeaderboardsService`（14 RPC）

- **职责**：排行榜统一面（合并 client/console/server 三面同名与配置接口）
- **目标 proto 文件**：`proto/api/v1/leaderboards.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.LeaderboardsService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 105 | `CreateBoard` | `POST /v1/leaderboards/boards` | Board 配置（周期/排序/分数聚合方式等） → Board | admin_role(admin,owner) OR scope(leaderboards:write) | console.Leaderboards.CreateLeaderboardBoard<br>server.Leaderboards.CreateLeaderboardBoard | 多源合并（2→1） |
| 106 | `ListBoards` | `GET /v1/leaderboards/boards` | 分页 → ListBoardsResponse | admin_role(admin,owner) OR scope(leaderboards:read) | console.Leaderboards.ListLeaderboardBoards<br>server.Leaderboards.ListLeaderboardBoards | 多源合并（2→1） |
| 107 | `GetBoard` | `GET /v1/leaderboards/boards/{board_id}` | board_id → Board | admin_role(admin,owner) OR scope(leaderboards:read) | console.Leaderboards.GetLeaderboardBoard<br>server.Leaderboards.GetLeaderboardBoard | 多源合并（2→1） |
| 108 | `UpdateBoard` | `PATCH /v1/leaderboards/boards/{board_id}` | optional 配置字段 → Board | admin_role(admin,owner) OR scope(leaderboards:write) | console.Leaderboards.UpdateLeaderboardBoard<br>server.Leaderboards.UpdateLeaderboardBoard | 多源合并（2→1） |
| 109 | `DeleteBoard` | `DELETE /v1/leaderboards/boards/{board_id}` | 删除榜单配置 → Empty | admin_role(admin,owner) OR scope(leaderboards:write) | console.Leaderboards.DeleteLeaderboardBoard | 【能力补齐】源 server 未暴露 DeleteBoard，复用已有删除用例并按管理 scope 开放 |
| 110 | `SubmitScore` | `POST /v1/leaderboards/boards/{board_id}:submit` | {board_id, score, subject_id?（缺省/"me"=本人，管理凭证才可指定他人）} → 提交结果 | 源 client 与 server SubmitLeaderboardScore 策略并集 | client.Leaderboards.SubmitLeaderboardScore<br>server.Leaderboards.SubmitLeaderboardScore | 路径并入 /boards/ 前缀 |
| 111 | `ListTop` | `GET /v1/leaderboards/boards/{board_id}/top` | {board_id, period?, 分页} → 榜单条目列表 | 按源 ListTop 策略并集（含公开/登录读） | client.Leaderboards.ListLeaderboardTop<br>console.Leaderboards.ListLeaderboardTop<br>server.Leaderboards.ListLeaderboardTop | 三面同名合一，路径并入 /boards/ 前缀 |
| 112 | `GetEntry` | `GET /v1/leaderboards/boards/{board_id}/entries/{subject_id}` | {board_id, subject_id（支持 "me"=本人）, period?} → Entry | 本人查自己；查他人按源 GetLeaderboardEntry 策略 | client.Leaderboards.GetMyLeaderboardEntry<br>console.Leaderboards.GetLeaderboardEntry<br>server.Leaderboards.GetLeaderboardEntry | GetMy 与 GetEntry 合一；字段沿用源 subject_id |
| 113 | `ListPeriods` | `GET /v1/leaderboards/boards/{board_id}/periods` | 榜单周期列表 → ListPeriodsResponse | admin_role(admin,owner) OR scope(leaderboards:read) | console.Leaderboards.ListLeaderboardBoardPeriods<br>server.Leaderboards.ListLeaderboardBoardPeriods | 多源合并（2→1） |
| 114 | `DeleteEntry` | `DELETE /v1/leaderboards/boards/{board_id}/entries/{subject_id}` | {board_id, subject_id, period（query）} → Empty（封榜即拒） | service_default | console.Leaderboards.DeleteLeaderboardEntry | 单源路径/命名调整 |
| 115 | `GetSettlement` | `GET /v1/leaderboards/boards/{board_id}/settlements/{period}` | {board_id, period} → Settlement | admin_role(admin,owner) OR scope(leaderboards:read) | console.Leaderboards.GetLeaderboardSettlement<br>server.Leaderboards.GetLeaderboardSettlement | 多源合并（2→1） |
| 116 | `ListSettlements` | `GET /v1/leaderboards/boards/{board_id}/settlements` | {board_id, 分页} → ListSettlementsResponse | admin_role(admin,owner) OR scope(leaderboards:read) | console.Leaderboards.ListLeaderboardSettlements<br>server.Leaderboards.ListLeaderboardSettlements | 多源合并（2→1） |
| 117 | `VoidSettlement` | `POST /v1/leaderboards/boards/{board_id}/settlements/{period}:void` | {board_id, period} → Settlement | service_default | console.Leaderboards.VoidLeaderboardSettlement | 单源路径/命名调整 |
| 118 | `RerunSettlement` | `POST /v1/leaderboards/boards/{board_id}/settlements/{period}:rerun` | {board_id, period} → Settlement | service_default | console.Leaderboards.RerunLeaderboardSettlement | 单源路径/命名调整 |

### 5.15 `RuntimeVariablesService`（8 RPC）

- **职责**：运行时变量配置中心（全量全称命名，按版本发布建模）
- **目标 proto 文件**：`proto/api/v1/runtime_variables.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.RuntimeVariablesService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 119 | `GetRuntimeVariables` | `GET /v1/runtime-variables` | {runtime_variable_set_id, etag?, project_id?} → 快照 {variables[], revision, etag, unchanged?} | anonymous（集合 visibility=PUBLIC 时匿名可读，PRIVATE 拒绝匿名——沿用源集合级过滤） | client.RuntimeVars.GetRuntimeVars | 路径去 runtime-vars 缩写；保留匿名读取与 etag 短路 |
| 120 | `ListRuntimeVariableSets` | `GET /v1/runtime-variable-sets` | 分页 → {sets: RuntimeVariableSet[], meta} | admin_role(admin,owner) OR scope(runtime_variables:read)（或 Console 会话） | server.RuntimeVars.ListVarSets | 单源路径/命名调整 |
| 121 | `GetRuntimeVariableSet` | `GET /v1/runtime-variable-sets/{runtime_variable_set_id}` | {runtime_variable_set_id, optional revision（指定历史版本）} → RuntimeVariableSet（内联 variables 快照） | admin_role(admin,owner) OR scope(runtime_variables:read)（或 Console 会话） | server.RuntimeVars.GetVarSet<br>server.RuntimeVars.ListRuntimeVars<br>server.RuntimeVars.GetRuntimeVar<br>server.RuntimeVars.GetRuntimeVarVersion | 吸收 4 个读入口；revision 参数统一替代旧 version/revision 分散参数 |
| 122 | `UpsertRuntimeVariableSet` | `PUT /v1/runtime-variable-sets/{runtime_variable_set_id}` | {runtime_variable_set_id, visibility, description}（存在改元数据、不存在创建） → RuntimeVariableSet | admin_role(admin,owner) OR scope(runtime_variables:write)（或 Console admin/owner） | server.RuntimeVars.CreateVarSet<br>server.RuntimeVars.UpdateVarSet | PUT 幂等 upsert；元数据变更不 bump 变量 revision（沿用 D10 语义） |
| 123 | `DeleteRuntimeVariableSet` | `DELETE /v1/runtime-variable-sets/{runtime_variable_set_id}` | 删除集合及全部版本（FK CASCADE） → Empty | admin_role(admin,owner) OR scope(runtime_variables:write)（或 Console admin/owner） | server.RuntimeVars.DeleteVarSet | 单源路径/命名调整 |
| 124 | `PublishRuntimeVariableSet` | `POST /v1/runtime-variable-sets/{runtime_variable_set_id}:publish` | {runtime_variable_set_id, repeated upsert[]（每项 key, value, optional description）, delete_keys[], optional replace_all（默认 false=增量）, optional base_revision（乐观并发 CAS）, optional summary} → 新 RuntimeVariableSet（含新 revision/etag） | admin_role(admin,owner) OR scope(runtime_variables:write)（或 Console admin/owner） | server.RuntimeVars.CreateRuntimeVar<br>server.RuntimeVars.UpdateRuntimeVar<br>server.RuntimeVars.DeleteRuntimeVar | 3 个单 key 写 RPC 合一：原子提交一组变量变更并落一个新版本，一次审计 |
| 125 | `ListRuntimeVariableSetVersions` | `GET /v1/runtime-variable-sets/{runtime_variable_set_id}/versions` | 版本历史分页 → {versions: RuntimeVariableSetVersion[], meta} | admin_role(admin,owner) OR scope(runtime_variables:read)（或 Console 会话） | server.RuntimeVars.ListRuntimeVarVersions | 版本消息更名 RuntimeVariableSetVersion（保留 revision/action/summary/actor/created_at） |
| 126 | `RollbackRuntimeVariableSet` | `POST /v1/runtime-variable-sets/{runtime_variable_set_id}:rollback` | {target_revision} → 回滚生成的新版本集合 | admin_role(admin,owner) OR scope(runtime_variables:write)（或 Console admin/owner） | server.RuntimeVars.RollbackRuntimeVar | 回滚本质生成 action=ROLLBACK 的新版本，不删历史 |

### 5.16 `AssetsService`（11 RPC）

- **职责**：资产定义、持仓/流水查询与账本变动操作
- **目标 proto 文件**：`proto/api/v1/assets.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.AssetsService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 127 | `CreateAssetDef` | `POST /v1/assets/defs` | CreateAssetDefRequest → AssetDef | service_default | server.Assets.CreateAssetDef | 仅路径去前缀/平移 |
| 128 | `ListAssetDefs` | `GET /v1/assets/defs` | 资产定义列表（跨面共用，终端可读） → ListAssetDefsResponse | 源 client 与 server ListAssetDefs 策略并集 | client.Assets.ListAssetDefs<br>server.Assets.ListAssetDefs | 多源合并（2→1） |
| 129 | `GetAssetDef` | `GET /v1/assets/defs/{def_id}` | GetAssetDefRequest → AssetDef | service_default | server.Assets.GetAssetDef | 仅路径去前缀/平移 |
| 130 | `UpdateAssetDef` | `PATCH /v1/assets/defs/{def_id}` | UpdateAssetDefRequest → AssetDef | service_default | server.Assets.UpdateAssetDef | 仅路径去前缀/平移 |
| 131 | `DeleteAssetDef` | `DELETE /v1/assets/defs/{def_id}` | DeleteAssetDefRequest → Empty | service_default | server.Assets.DeleteAssetDef | 仅路径去前缀/平移 |
| 132 | `ListAssets` | `GET /v1/assets` | ListAssetsRequest {owner_id?, def_code?, 分页} → 持仓列表（终端用户强制 owner_id=本人；管理面可按用户或按定义查分布） | 本人（强制 owner_id=Principal）OR assets:read 管理凭证 | client.Assets.ListMyAssets<br>server.Assets.ListUserAssets<br>server.Assets.ListDefAssets | 3 个持仓查询入口合一 |
| 133 | `ListAssetLedger` | `GET /v1/assets/ledger` | ListAssetLedgerRequest {owner_id?, def_code?, 分页} → 流水分页 | 本人 OR assets:read 管理凭证 | client.Assets.ListMyAssetLedger<br>server.Assets.ListUserLedger | 2 个流水查询合一 |
| 134 | `AdjustAsset` | `POST /v1/assets:adjust` | {owner_id, def_code, direction: CREDIT \| DEBIT, quantity, idempotency_key, ref_type?, ref_id?, expires_at?, level?, metadata?} → AssetOpResponse | admin_role(admin,owner) OR scope(assets:write) | server.Assets.Grant<br>server.Assets.Consume | Grant(CREDIT) 与 Consume(DEBIT) 合一，共享同一幂等与账本事务 |
| 135 | `TransferAsset` | `POST /v1/assets:transfer` | {from_owner_id, to_owner_id, def_code, quantity, idempotency_key, ref_type?, ref_id?} → AssetOpResponse | admin_role(admin,owner) OR scope(assets:write)（若源含用户自转策略则并集） | server.Assets.Transfer | 单源路径/命名调整 |
| 136 | `UpdateHolding` | `PATCH /v1/assets/holdings/{holding_id}` | {holding_id, optional level, optional expires_at, optional metadata, optional expire（true=立即过期）, idempotency_key?, ref_type?, ref_id?} → AssetOpResponse | admin_role(admin,owner) OR scope(assets:write) | server.Assets.Mutate<br>server.Assets.Expire | 持仓属性修改与过期合一 |
| 137 | `ReconcileAssets` | `POST /v1/assets:reconcile` | {} → {zero_drift, holdings, entries, drift_count, drifts[]} | admin_role(admin,owner) OR scope(assets:write)（沿用源策略） | server.Assets.Reconcile | 单源路径/命名调整 |

### 5.17 `PaymentsService`（6 RPC）

- **职责**：支付订单与票据核验
- **目标 proto 文件**：`proto/api/v1/payments.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.PaymentsService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 138 | `CreateOrder` | `POST /v1/payments/orders` | CreateOrderRequest（商品/渠道/金额/回跳 URL） → 订单与支付参数 | service_default | client.Payments.CreateOrder | 仅路径去前缀/平移 |
| 139 | `GetOrder` | `GET /v1/payments/orders/{order_id}` | {order_id} → Order（本人仅查自己） | 本人 OR 管理 orders 读取权限（源策略并集） | client.Payments.GetMyOrder<br>server.Payments.GetOrder | 多源合并（2→1） |
| 140 | `ListOrders` | `GET /v1/payments/orders` | ListOrdersRequest {user_id?/owner_id?, 分页} → 订单列表 | 本人（强制本人过滤）OR 管理读取权限 | client.Payments.ListMyOrders<br>server.Payments.ListOrders | 多源合并（2→1） |
| 141 | `VerifyReceipt` | `POST /v1/payments/ios/verify-receipt` | VerifyReceiptRequest（IAP 票据/订单号） → 校验与发货结果 | service_default | client.Payments.VerifyReceipt | 仅路径去前缀/平移 |
| 142 | `RefundOrder` | `POST /v1/payments/orders/{order_id}:refund` | RefundRequest → Order/退款结果 | service_default | server.Payments.Refund | 单源路径/命名调整 |
| 143 | `ManualFulfill` | `POST /v1/payments/orders/{order_id}:fulfill` | ManualFulfillRequest → Order | service_default | server.Payments.ManualFulfill | 仅路径去前缀/平移 |

### 5.18 `SubscriptionsService`（9 RPC）

- **职责**：套餐定义与用户订阅生命周期（套餐独立前缀 /v1/subscription-plans 避免与订阅 ID 参数段冲突）
- **目标 proto 文件**：`proto/api/v1/subscriptions.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.SubscriptionsService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 144 | `CreatePlan` | `POST /v1/subscription-plans` | CreatePlanRequest → Plan | service_default | server.Subscriptions.CreatePlan | 单源路径/命名调整 |
| 145 | `ListPlans` | `GET /v1/subscription-plans` | 套餐列表（公开/登录可读，跨面共用） → ListPlansResponse | 源 client 与 server ListPlans 策略并集 | client.Subscriptions.ListPlans<br>server.Subscriptions.ListPlans | 多源合并（2→1） |
| 146 | `GetPlan` | `GET /v1/subscription-plans/{plan_id}` | GetPlanRequest → Plan（源路径参数 {plan_id} 不变） | 源 GetPlan 策略 | server.Subscriptions.GetPlan | 单源路径/命名调整 |
| 147 | `UpdatePlan` | `PATCH /v1/subscription-plans/{plan_id}` | UpdatePlanRequest → Plan | service_default | server.Subscriptions.UpdatePlan | 单源路径/命名调整 |
| 148 | `DeletePlan` | `DELETE /v1/subscription-plans/{plan_id}` | DeletePlanRequest → Empty | service_default | server.Subscriptions.DeletePlan | 单源路径/命名调整 |
| 149 | `Subscribe` | `POST /v1/subscriptions` | SubscribeRequest（plan_id/渠道/回跳 URL） → Subscription + Checkout 参数 | service_default | client.Subscriptions.Subscribe | 仅路径去前缀/平移 |
| 150 | `GetSubscription` | `GET /v1/subscriptions/{subscription_id}` | {subscription_id} → Subscription（本人可查自己，管理可查任意） | 本人 OR 管理读取权限 | client.Subscriptions.GetMySubscription<br>server.Subscriptions.GetSubscription | 多源合并（2→1） |
| 151 | `ListSubscriptions` | `GET /v1/subscriptions` | ListSubscriptionsRequest（管理面过滤） → 订阅分页 | service_default | server.Subscriptions.ListSubscriptions | 仅路径去前缀/平移 |
| 152 | `CancelSubscription` | `POST /v1/subscriptions/{subscription_id}:cancel` | {subscription_id, mode: CANCEL_AT_PERIOD_END \| CANCEL_IMMEDIATELY \| EXPIRE_NOW} → Subscription | CANCEL_AT_PERIOD_END 允许本人；CANCEL_IMMEDIATELY / EXPIRE_NOW 要求 subscriptions:write 或 admin/owner | client.Subscriptions.Cancel<br>server.Subscriptions.CancelSubscription<br>server.Subscriptions.ExpireSubscription | 按 mode 分支调用现有 CancelAtPeriodEnd / ForceCancel / ForceExpire |

### 5.19 `BillingService`（3 RPC）

- **职责**：平台用量计费查询（原契约已精简，仅统一路径前缀）
- **目标 proto 文件**：`proto/api/v1/billing.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.BillingService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 153 | `GetUsage` | `GET /v1/billing/usage` | GetUsageRequest → Usage | service_default | server.Billing.GetUsage | 仅路径去前缀/平移 |
| 154 | `ListRollups` | `GET /v1/billing/rollups` | ListRollupsRequest → ListRollupsResponse | service_default | server.Billing.ListRollups | 仅路径去前缀/平移 |
| 155 | `ListStatements` | `GET /v1/billing/statements` | ListRequest → ListStatementsResponse | service_default | server.Billing.ListStatements | 仅路径去前缀/平移 |

### 5.20 `AnalyticsService`（5 RPC）

- **职责**：事件埋点上报与分析查询
- **目标 proto 文件**：`proto/api/v1/analytics.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.AnalyticsService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 156 | `IngestEvents` | `POST /v1/analytics/events` | IngestEventsRequest（批量事件列表） → 接收确认（保留两条源路径能力，统一路径） | 源 client 与 server IngestEvents 策略并集（终端匿名/登录上报 + 服务端批量上报） | client.Analytics.IngestEvents<br>server.Analytics.IngestEvents | 跨面同名合一 |
| 157 | `QueryAnalytics` | `POST /v1/analytics:query` | {time_range, event?, filters?, oneof query: overview \| timeseries \| breakdown} → 对应聚合结果 | service_default | server.Analytics.GetOverview<br>server.Analytics.QueryTimeseries<br>server.Analytics.QueryBreakdown | 三类聚合指标查询合一（oneof 强类型区分返回结构） |
| 158 | `ListEventDefinitions` | `GET /v1/analytics/event-definitions` | ListEventDefinitionsRequest → ListEventDefinitionsResponse | service_default | server.Analytics.ListEventDefinitions | 仅路径去前缀/平移 |
| 159 | `QueryRetention` | `POST /v1/analytics/retention:query` | QueryRetentionRequest → QueryRetentionResponse | service_default | server.Analytics.QueryRetention | 单源路径/命名调整 |
| 160 | `ListUserEvents` | `GET /v1/analytics/user-events` | ListUserEventsRequest → ListUserEventsResponse | service_default | server.Analytics.ListUserEvents | 单源路径/命名调整 |

### 5.21 `WebhooksService`（8 RPC）

- **职责**：Webhook 配置、密钥轮换与投递记录/重投
- **目标 proto 文件**：`proto/api/v1/webhooks.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.WebhooksService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 161 | `CreateWebhook` | `POST /v1/webhooks` | CreateWebhookRequest → Webhook（含一次性 secret） | service_default | server.Webhooks.CreateWebhook | 仅路径去前缀/平移 |
| 162 | `GetWebhook` | `GET /v1/webhooks/{webhook_id}` | GetWebhookRequest → Webhook | service_default | server.Webhooks.GetWebhook | 仅路径去前缀/平移 |
| 163 | `ListWebhooks` | `GET /v1/webhooks` | ListWebhooksRequest → ListWebhooksResponse | service_default | server.Webhooks.ListWebhooks | 仅路径去前缀/平移 |
| 164 | `UpdateWebhook` | `PATCH /v1/webhooks/{webhook_id}` | UpdateWebhookRequest → Webhook | service_default | server.Webhooks.UpdateWebhook | 仅路径去前缀/平移 |
| 165 | `DeleteWebhook` | `DELETE /v1/webhooks/{webhook_id}` | DeleteWebhookRequest → Empty | service_default | server.Webhooks.DeleteWebhook | 仅路径去前缀/平移 |
| 166 | `RotateWebhookSecret` | `POST /v1/webhooks/{webhook_id}:rotateSecret` | RotateWebhookSecretRequest → 新 secret | service_default | server.Webhooks.RotateWebhookSecret | 单源路径/命名调整 |
| 167 | `ListDeliveries` | `GET /v1/webhooks/{webhook_id}/deliveries` | ListDeliveriesRequest + 可选 delivery_id 单查（吸收 GetDelivery） → ListDeliveriesResponse 或单条详情 | service_default | server.Webhooks.ListDeliveries<br>server.Webhooks.GetDelivery | GetDelivery 由可选 delivery_id 参数承接（或在响应 union 中说明） |
| 168 | `RedeliverDelivery` | `POST /v1/webhooks/{webhook_id}/deliveries/{delivery_id}:redeliver` | RedeliverDeliveryRequest → Delivery | service_default | server.Webhooks.RedeliverDelivery | 仅路径去前缀/平移 |

### 5.22 `RunbookService`（3 RPC）

- **职责**：Runbook 版本化迁移状态面（YAML 与 18 动词不变）
- **目标 proto 文件**：`proto/api/v1/runbook.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.RunbookService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 169 | `GetRunbookState` | `GET /v1/runbooks/{runbook}/steps` | GetRunbookStateRequest → GetRunbookStateResponse | service_default | server.Runbook.GetRunbookState | 仅路径去前缀/平移 |
| 170 | `RecordRunbookStep` | `POST /v1/runbooks/{runbook}/steps` | RecordRunbookStepRequest → RecordRunbookStepResponse | service_default | server.Runbook.RecordRunbookStep | 仅路径去前缀/平移 |
| 171 | `DeleteRunbookStep` | `DELETE /v1/runbooks/{runbook}/steps/{version}` | DeleteRunbookStepRequest → Empty | service_default | server.Runbook.DeleteRunbookStep | 仅路径去前缀/平移 |

### 5.23 `OutboxService`（2 RPC）

- **职责**：Outbox 死信查询与重投
- **目标 proto 文件**：`proto/api/v1/outbox.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.OutboxService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 172 | `ListDeadLetters` | `GET /v1/outbox/dead-letters` | ListDeadLettersRequest → ListDeadLettersResponse | service_default | server.Outbox.ListDeadLetters | 仅路径去前缀/平移 |
| 173 | `ReplayDeadLetter` | `POST /v1/outbox/dead-letters/{event_id}:replay` | ReplayDeadLetterRequest → ReplayDeadLetterResponse | service_default | server.Outbox.ReplayDeadLetter | 仅路径去前缀/平移 |

### 5.24 `HealthService`（2 RPC）

- **职责**：健康检查与版本信息
- **目标 proto 文件**：`proto/api/v1/health.proto`（package `torchwood.api.v1`，service 全名 `torchwood.api.v1.HealthService`）

| # | 目标 RPC | HTTP 方法与统一路径 | 请求与语义要点 | 权限策略（policy 规则摘要） | 合并来源（去 Service 后缀简写） | 备注 |
|---|---|---|---|---|---|---|
| 174 | `Check` | `GET /v1/health` | HealthCheckRequest → HealthCheckResponse | anonymous | server.Health.Check | 仅路径去前缀/平移 |
| 175 | `GetVersion` | `GET /v1/health/version` | GetVersionRequest → GetVersionResponse | anonymous | server.Health.GetVersion | 仅路径去前缀/平移 |

---

## 6. 关键领域模型与实现联动设计

本章把合并接口背后的消息模型、存储与用例合并方式写清楚，确保评审能看到“业务能力确实没丢、实现确实变薄”。

### 6.1 认证、会话与挑战（Auth 域：36 Account + 1 VerifyToken + 1 WhoAmI → 12 Auth RPC，另 10 个 Users RPC）

#### 6.1.1 核对源 I/O 后的关键事实（避免按方法名误合并）

对 `proto/client/v1/account.proto` 逐字段核对后，发现三类容易误合的结构差异：

1. **登录响应统一带 MFA 中间态**：`SignIn`、`CreateEmailOTPSession`、`CreatePhoneOTPSession`、`CreateOAuth2TokenSession`、`UpdateMagicURLSession` 返回的都是 **`SignInResponse`**：
   `account(Account), tokens(TokenBundle), mfa_required(bool), challenge_token(string), factors(Factor)`。
   即：密码/OTP 验证通过后若账号开启 MFA，接口**不签发 tokens**，而是返回 `mfa_required=true` 和 `challenge_token`；随后调用 `CreateMFASession`（入参 `challenge_token, factor_id, code`）换取正式会话。
2. **两个 `CreateOAuth2*Session` 名字误导**：`CreateOAuth2Session` 和 `CreateOAuth2LinkSession` 的入参只有 `provider/success/failure`，**返回的是 `{redirect_url}`（授权跳转地址），并不签发 token**；真正拿 `code/state` 换登录 token 的是 `CreateOAuth2TokenSession`（返回 `SignInResponse`）。
3. **绑定第三方身份不签发登录 token**：`CreateOAuth2LinkTokenSession`（入参 `provider, code, state`）返回的是 **`Account`**（绑定后的用户信息），不是 `SignInResponse`。此外发验证码/链接类的响应也不统一：`CreateVerification` 返回 `{user_id, expire_at}`，`CreateRecovery` 返回 `Empty`（防账号枚举）。

因此本设计按真实 I/O 归为三类：**`CreateSession`（签发会话/MFA 中间态，7 分支）**、**`StartChallenge`（发码/发链接/OAuth 跳转 URL 发起，7 分支）**、**`CompleteChallenge`（消费 secret/code 完成非登录确认或绑定，4 分支）**。每个分支返回的信息量与原接口严格一致，不多给也不少给。

#### 6.1.2 `CreateSession`（7 个 `oneof grant` 分支，吸收 8 个源 RPC）

返回消息 **`CreateSessionResponse`**（结构沿用源 `SignInResponse`，字段 `account` 统一更名为 `user`，见附录 C）：

| 字段 | 类型 | 说明 |
|---|---|---|
| `user` | `User` | 用户视图（见 §6.1.6 共享 `User` 消息） |
| `tokens` | `shared.v1.TokenBundle` | `access_token`/`refresh_token`/`expires_at`（MFA 未通过时不填） |
| `mfa_required` | `bool` | 是否需要第二步 MFA（为 true 时 `tokens` 不填） |
| `challenge_token` | `string` | MFA 第二步凭据（Redis 存储，带 TTL） |
| `factors` | `repeated Factor` | 可选验证因子提示（沿用源结构） |

| 分支（`oneof grant`） | 目标子消息关键字段 | 吸收的源 RPC | 语义对应 |
|---|---|---|---|
| `password` | `email`, `password` | `SignIn` | 邮箱密码登录（含密码策略校验与限流） |
| `otp` | `channel`(`EMAIL`/`PHONE`), `email`, `phone`, `challenge_id`, `otp` | `CreateEmailOTPSession`、`CreatePhoneOTPSession` | 按 channel 校验邮箱或手机 OTP（`buf.validate` 做 channel 与 email/phone 非空的 CEL 跨字段约束） |
| `oauth` | `provider`, `code`, `state`, `success`, `failure` | `CreateOAuth2TokenSession` | 消费 OAuth code/state 换登录会话 |
| `magic_link` | `user_id`, `secret` | `UpdateMagicURLSession` | 魔法链接确认消费（`user_id`+`secret`） |
| `wechat` | `code` | `CreateWeChatMiniProgramSession` | 微信小程序 `code` 换 session |
| `anonymous` | （空消息） | `CreateAnonymousSession` | 创建匿名用户会话 |
| `mfa` | `challenge_token`, `factor_id`, `code` | `CreateMFASession` | MFA 第二步验证（TOTP），通过后发正式 tokens |

**会话签发收口**：这 7 个分支在 app 层只做“凭证验证 → 产出 `userID` 或 MFA 挑战”，随后统一调用同一个 `SessionIssuer.Issue(ctx, userID, provider, meta)` 完成：写 session 表、签发 access/refresh JWT、refresh 轮换记录、登录审计与设备元数据。不再由 8 个 handler/app 方法各自重复签发逻辑。

#### 6.1.3 `StartChallenge`（7 个 `oneof purpose` 分支，吸收 7 个发起类源 RPC）

返回消息 **`StartChallengeResponse`**（所有字段均可空，按分支填充，保证与源响应信息量一致）：

| 分支（`oneof purpose`） | 目标子消息关键字段 | 吸收的源 RPC | 响应填充字段（对照源返回） | 守卫与备注 |
|---|---|---|---|---|
| `email_otp` | `email` | `CreateEmailOTP` | `challenge_id`, `expire_at`（源 `ChallengeResponse`） | 沿用源 anonymous 与发送限流 |
| `phone_otp` | `phone` | `CreatePhoneOTP` | `challenge_id`, `expire_at` | 同上（短信通道 Twilio/dev log 保留） |
| `magic_link` | `email`, `url` | `CreateMagicURLSession` | `challenge_id`, `expire_at` | `url` 校验项目回调白名单（同源自校验逻辑保留） |
| `email_verify` | `url` | `CreateVerification` | `user_id`, `expire_at` | 按源策略（源需登录态确定 user） |
| `password_recovery` | `email`, `url` | `CreateRecovery` | `expire_at`（或全空结构体语义） | **防账号枚举**：无论邮箱是否存在均返回相同 HTTP 200 与响应形状（源返回 `Empty`） |
| `oauth_authorize` | `provider`, `success`, `failure` | `CreateOAuth2Session` | `redirect_url` | 生成 OAuth 登录跳转地址（state 存 Redis） |
| `oauth_link_authorize` | `provider`, `success`, `failure` | `CreateOAuth2LinkSession` | `redirect_url` | **要求已登录**；生成第三方账号绑定授权 URL |

换邮箱的发起：源契约中发起端在 `UpdateAccount`（含 `email` 与 `url` 字段，改 email 触发确认邮件），确认端为 `ConfirmEmailChange`。本设计默认保持“发起走 `UpdateUser(email, url)`，确认走 `CompleteChallenge.email_change_confirm`”；是否把发起也收进 `StartChallenge`（增加 `email_change` purpose 分支，RPC 总数仍不变）见拍板项 **Q-04**（默认选 A）。

#### 6.1.4 `CompleteChallenge`（4 个 `oneof payload` 分支，吸收 4 个确认源 RPC）

HTTP 为 **`POST /v1/auth/challenges:complete`**（不带路径参数，因为各源凭证标识分别是 `user_id+secret` 或 `code+state`，硬放 `{challenge_id}` 在路径反而扭曲契约）。返回 `CompleteChallengeResponse { optional User user = 1; }`：

| 分支（`oneof payload`） | 子消息字段（沿用源字段名） | 吸收的源 RPC | 返回 `user`？ | 权限守卫 |
|---|---|---|---|---|
| `email_verify` | `user_id`, `secret` | `UpdateVerification` | 是（源返回 Account） | 凭 secret 自证 |
| `password_reset` | `user_id`, `secret`, `password` | `UpdateRecovery` | 否（源返回 Empty） | 凭 secret 自证；重置后按源逻辑撤销既有会话 |
| `email_change_confirm` | `user_id`, `secret` | `ConfirmEmailChange` | 是（源返回 Account） | 凭 secret 自证 |
| `oauth_link` | `provider`, `code`, `state` | `CreateOAuth2LinkTokenSession` | 是（源返回 Account） | **强制已登录 Principal**，绑定到当前用户 |

#### 6.1.5 挑战与短期凭证的存储收敛（保留 Redis，不建 PG 表）

现状（`internal/domain/auth` 与 `internal/infra/auth`）：
- OTP 挑战接口 `OTPChallengeStore` 按渠道写死 4 个方法：`CreateEmailChallenge`/`VerifyEmailChallenge`/`CreatePhoneChallenge`/`VerifyPhoneChallenge`，实现在 `otp_store_redis.go`（带密钥哈希存 Redis，含发送频率限制 `CheckSendRateLimit`）。
- 一次性票据 `OneTimeTokenStore` 已是通用接口（`Register` SETNX / `Consume` GETDEL，用于一次性 JWT 等）；MFA 挑战在 `mfa_challenge_redis.go`，OAuth state 在 `oauth_state_redis.go`。

**重构做法（能力不变，接口减半）**：
- 将 `OTPChallengeStore` 重构为与渠道无关的通用接口：
  - `Create(ctx, purpose, projectID, target, code string, opts ChallengeOptions) (challengeID string, expireAt time.Time, err error)`
  - `Verify(ctx, purpose, projectID, challengeID, target, code string, consume bool) error`
  - `CheckSendRateLimit(ctx, purpose, projectID, target, ip string) error`
  Redis 实现合并为一份 `challenge_store_redis.go`（key 前缀含 `purpose`，统一 HMAC 哈希存储、尝试次数上限、原子校验删除 Lua 脚本）；email 与 phone 的 TTL、长度、限流参数收敛为一张 `ChallengePolicy` 配置表。
- Magic Link / Email Verify / Recovery 的 `secret` token 继续走一次性凭证存储（可统一封装在 `OneTimeTokenStore` 之上，按用途前缀隔离），保持 GETDEL 原子消费防重放。
- `SessionIssuer` 统一供 `AuthService` 和 `ConsoleAuthService` 内部调用；Console 特有行为仅保留“把 TokenBundle 写入 HttpOnly Cookie（refresh cookie Path=`/v1/console/auth`）”，token 本身生命周期完全共用一套。

#### 6.1.6 共享用户与 Session 视图

- 新包内用户消息统一为 **`User`**（字段并集：`id`, `email`, `name`, `status`, `email_verified`, `created_at`, `updated_at`, `avatar`, `prefs`, `labels`；响应中只暴露当前凭证有权查看的字段，普通用户读他人公开信息时的字段裁剪规则沿用源逻辑）。
- Session 视图统一复用 `shared.v1.Session`（现有注释提到 client 多一个 `current` 字段）：建议把 `bool current = 8;` 上移到 `shared.v1.Session`（内测无兼容负担，直接加字段），UserService/AuthService 共用同一 `Session` 消息，不再保留 client 私有扩展版。

### 6.2 数据库 Schema 批量变更与文档面（37 源 → 21 目标 RPC）

#### 6.2.1 `ApplySchemaChanges`（1 RPC 吸收 7 个 Schema 演进 RPC）

吸收的源：`CreateAttribute`、`DeleteAttribute`、`RestoreAttribute`、`RetireAttribute`、`MigrateAttribute`、`CreateIndex`、`DeleteIndex`。

```proto
message ApplySchemaChangesRequest {
  string database_id = 1 [(buf.validate.field).string.min_len = 1];
  string collection_id = 2 [(buf.validate.field).string.min_len = 1];
  repeated SchemaChange changes = 3 [(buf.validate.field).repeated.min_items = 1];
}

message SchemaChange {
  oneof op {
    CreateAttributeSpec create_attribute = 1;
    DeleteAttributeSpec delete_attribute = 2;     // {key}：软删（catalog 标 deprecated）
    RestoreAttributeSpec restore_attribute = 3;   // {key}：恢复 active
    RetireAttributeSpec retire_attribute = 4;     // {key}：物理 DROP COLUMN 并清理 catalog
    MigrateAttributeSpec migrate_attribute = 5;   // {key, 目标类型/required/default 等}
    CreateIndexSpec create_index = 6;
    DeleteIndexSpec delete_index = 7;             // {key}
  }
}
```

- **`CreateAttributeSpec` / `CreateIndexSpec` 与 `CreateCollection` 内联字段共用**：`CreateCollectionRequest` 新增 `repeated CreateAttributeSpec attributes` 与 `repeated CreateIndexSpec indexes`，使建集合可以一次带全字段和索引；`MigrateAttributeSpec` 复用现有 `MigrateAttributeRequest` 除定位字段外的载荷字段。
- **执行与事务语义（内测契约）**：**单事务内按 `changes` 数组顺序原子执行，任一失败全部回滚**，全部成功后一次性更新 catalog 缓存与列授权、返回最终 `Collection` 视图。
  - 这要求与内部 schema 演进简化**同步实施**（不再保留异步 copy-migration 账本）：软删/恢复/改类型/退役的内部实现改为 catalog 状态位 + 单条同步 DDL（详见下节），因此整个批次都能放进同一个 PG 事务里完成（若个别操作涉及 `CREATE INDEX CONCURRENTLY` 不可入事务，内测契约直接用普通 `CREATE INDEX` 事务内执行）。
  - 一次调用最多 `changes` 条数上限设 `max_items`（建议 100）防止超大 DDL 事务超时。

#### 6.2.2 与内部 Schema 演进简化的绑定关系（避免两次返工）

本契约合并的 7 个 RPC 对应的内部实现（`internal/infra/documentdb/schema_evolution.go` 921 行、`schema_reconcile.go` 605 行、`postgres_online_ddl.go` 338 行）同步做如下替换：

- **软删与恢复（`DeleteAttribute` / `RestoreAttribute`）**：不再做物理列改名（`<key>__d<seq>`）或双列切换，仅在 `catalog_collections.attrs` JSONB 中把该属性 `status` 置为 `deprecated`（默认省略表示 active，保留 `schema_version` 递增）。读投影屏蔽、查询白名单拒绝、写拒收 `data`/`increment`/`array_updates` 的既有规则保留；`RestoreAttribute` 仅把状态位翻回 active（零 DDL、零数据搬运）。
- **改类型/收紧（`MigrateAttribute`）**：同步执行 `ALTER TABLE ... ALTER COLUMN ... TYPE ... USING ...`（及 `SET/DROP NOT NULL`），同步更新 catalog 属性定义并递增 `schema_version`，同事务提交。删除 `catalog_migrations` 表与游标限速回填代码，读写路径中 `status == migrating` 的双列分支随之消失。
- **物理退役（`RetireAttribute`）**：仅允许对 `deprecated` 状态属性执行 `DROP COLUMN` 并移除 catalog 条目（防止误删活跃列的安全语义保留）。
- **索引（`CreateIndex` / `DeleteIndex`）**：内测直接事务内普通 DDL，去掉 `building`/`failed` 状态机与启动 `ReconcileSchemaDrift` 全表扫描钩子（保留按需手动 drift 检查能力，见 §6.6）。

#### 6.2.3 `DocumentsService` 与 client/server 文档实现合并

- 源 client `DatabasesService` 的 8 个文档方法与源 server 的 12 个文档方法合并为 `DocumentsService` 的 10 个 RPC。
- **后端影响**：当前 `internal/api/clientgrpc` 与 `internal/api/servergrpc` 中重复的文档 handler、`transactionOpFromProto`/`array_updates` 映射、`internal/app/documents`（845 行）与 `internal/app/server/databases.go` 中的文档用例入口合并为**一套 handler + 一套 app service**。区分点只剩事务执行时的 DB 角色注入（§4.2.1 表）。
- 原有 `ExecuteTransactions` 的 `TransactionOp.array_updates` 仅 update op 消费、OCC 语义、ATOMIC/PARTIAL 语义全部不变。

#### 6.2.4 对 Runbook 引擎的正向简化（Runbook 业务范围 100% 保留）

Runbook 当前 18 个动词中包含 `create_database`/`create_collection`/`create_attribute`/`update_collection`/`create_index` 等 Schema 动词（`internal/pkg/runbook/runbook_reconcile.go` 1330 行逐动词对账）。

- **对用户承诺**：Runbook YAML 文件格式、版本号、checksum 防篡改、`up`/`down` 文件约定与 **18 个动词 key 一个不改**。
- **内部简化**：当引擎要执行多个属性/索引动词（或对一个集合做期望态对账）时，可对同一目标集合聚合成一次 `ApplySchemaChanges` 调用（按动词顺序生成 `changes[]`），减少 N 次往返和 N 次全表 catalog 重读；集合/库元数据仍调对应单资源 RPC。`RunbookService` 的 3 个状态 RPC（`GetRunbookState`/`RecordRunbookStep`/`DeleteRunbookStep`）保持不变，只是路径去掉 `/server`。

### 6.3 Runtime Variables 全称模型与版本发布（14 源 → 8 RPC）

#### 6.3.1 必须完整保留的业务不变量（核对自 `db/migrations/000011_runtime_vars.up.sql` 头注释与 proto）

1. **存储位置与生命周期**：放在 `public` 控制面（非项目数据面、不走文档 RLS），主键以 `project_id` 开头并 `REFERENCES public.projects(id) ON DELETE CASCADE`。
2. **可见性**：`visibility`（`'public'`/`'private'`）——客户端拉快照时 `public` 集合匿名可读，`private` 集合拒绝匿名；服务端按集合级过滤（不写进 SQL RLS，沿用源应用层过滤）。
3. **`epoch` 与 etag 防碰撞**：集合创建时生成随机 8 字节 hex `epoch` 列（`epoch` 不单独外露，用于组成 etag）；对外 `etag` 形如 **`"{epoch}:{revision}"`**。同名集合删除重建后 `revision` 归零，但 `epoch` 不同，旧 etag 必失效（不会误判 unchanged）。客户端传相同 etag 时返回 `unchanged=true` 且不返回变量列表。
4. **版本链与并发串行化**：`heads.revision` 集合级严格单调递增；写事务先 `SELECT ... FOR UPDATE` 锁 `heads` 行串行化同集合并发写；回滚行不存在视同 revision 0。
5. **全量快照而非 diff**：版本表 `vars` JSONB 存全量快照 `{key: {t, v, d, c}}`（type、value、description、created_at 四元组），回滚 = 整替快照值（description 与 created_at 取快照值不丢失）。`action`（`'create'|'update'|'delete'|'rollback'`）与 `summary`、`actor`（格式 `admin:<id>`/`apikey:<id>`/`function:<id>`）继续记录。
6. **50 版保留窗口淘汰**：每个集合版本链保留最近 **50** 个版本，由写路径在写事务内淘汰超窗旧版本（迁移层不加约束）——**保留该窗口策略**，`Publish` 与 `Rollback` 走同一个淘汰 helper。
7. **元数据更新不 bump revision（D10）**：只改集合 `visibility`/`description` 不递增 `revision`、不入版本链（仅进审计）；集合元数据变更通过 `etag` 或直接随元数据返回（保持源 D10 语义：`GetRuntimeVariables` 快照 etag 只在变量值 revision 变化时变化）。删除集合 FK CASCADE 销毁全部变量与历史版本（不可逆提示保留在 SDK 注释）。

#### 6.3.2 变量类型与字段定义（全称化）

- 变量类型锚点列 `value_type` 支持 5 种：**`'string'`、`'integer'`、`'float'`、`'boolean'`、`'json'`**（类型创建时锁定 D3——在 `Publish` 更新已存在 key 时若 `value_type` 与已锁类型不一致则拒绝 `FailedPrecondition`，保留源“类型创建时锁定”规则）。
- `RuntimeVariableValue`（替代 `RuntimeVarValue`）：保留源 oneof/value 结构（标量/JSON 值表示）。
- `RuntimeVariable`（替代 `RuntimeVar`）：`runtime_variable_set_id`（原 `var_set_id`）、`key`（正则 `^[a-z_][a-z0-9_]*$`，长度 1~64 不变）、`value`（`RuntimeVariableValue`）、`description`（≤256）、`created_at`、`updated_at`。
- `RuntimeVariableSet`（替代 `VarSet`）：`runtime_variable_set_id`（原 `var_set_id`，正则 `^[a-z_][a-z0-9_]*$` ≤40，创建后不可改）、`visibility`（`RuntimeVariableSetVisibility`）、`description`、`etag`、`revision`（int64）、`variable_count`（原 `var_count`）、`total_bytes`、`variables`（新增 `repeated RuntimeVariable`，`GetRuntimeVariableSet` 时内联返回当前或指定历史版本的变量列表）、`created_at`、`updated_at`。

#### 6.3.3 `PublishRuntimeVariableSet`（替代 5 个单 key CRUD 中的 3 个写入口）

- **请求字段**：
  - `runtime_variable_set_id`（路径/请求绑定）
  - `repeated RuntimeVariableMutation upsert`（每项含 `key`、`value`（`RuntimeVariableValue`）、`optional string description`——顺带补齐原 `UpdateRuntimeVar` 无法改 description 的缺口，标【能力补齐】）
  - `repeated string delete_keys`（要删除的变量 key）
  - `optional int64 base_revision`（可选乐观并发校验：若设置且不等于当前 `heads.revision`，返回 `Aborted`/`FailedPrecondition` 防并发覆盖；不设置则靠 `FOR UPDATE` 串行化直接提交，兼容源行为）
  - `optional bool replace_all`（默认 false=增量 patch；为 true 时全量替换集合变量：未出现在 `upsert` 中的现有 key 全部删除——拍板项 Q-09）
  - `optional string summary`（版本摘要，未传时自动生成形如 `"publish: +2 ~3 -1"`）
- **执行流程（单事务）**：锁 `heads` 行（`FOR UPDATE`）→ 校验 `base_revision` 与类型锁定 → 计算新全量状态 → 若与上一版本无实际差异则幂等返回当前版本（不空转 bump revision，与源幂等语义一致）→ `heads.revision + 1`、写一条全量快照 `versions` 行 → 执行 **50 版窗口淘汰** → 更新 `sets` 的 `description`（若请求同时修改元数据——元数据仍不 bump revision）→ 提交后返回新 `RuntimeVariableSet`。
- **版本 `action` 字段**：批量发布可能同时包含增、改、删，建议新增 action 枚举值 **`RUNTIME_VARIABLE_SET_VERSION_ACTION_PUBLISH`（DB 存 `'publish'`）**；`Rollback` 继续记 `'rollback'`。历史版本的 `'create'/'update'/'delete'` 枚举值在 proto 中保留以便解析历史版本列表（拍板项 Q-08）。

#### 6.3.4 Runtime Variables 全称更名对照总表（所有调用点一次改净）

| 类别 | 旧值 | 新值 |
|---|---|---|
| 领域展示名 | `Runtime Vars` | `Runtime Variables` |
| Service | `RuntimeVarsService`（client/server 两个） | `RuntimeVariablesService`（合并为一个） |
| proto 文件 | `runtime_vars.proto`（client/server 两个） | `proto/api/v1/runtime_variables.proto` |
| 集合消息 / 变量消息 / 版本消息 | `VarSet` / `RuntimeVar` / `RuntimeVarVersion` | `RuntimeVariableSet` / `RuntimeVariable` / `RuntimeVariableSetVersion` |
| 值类型消息 | `RuntimeVarValue` | `RuntimeVariableValue` |
| 可见性枚举与前缀 | `VarSetVisibility`（`VAR_SET_VISIBILITY_*`） | `RuntimeVariableSetVisibility`（`RUNTIME_VARIABLE_SET_VISIBILITY_*`） |
| 版本动作枚举与前缀 | `RuntimeVarVersionAction`（`RUNTIME_VAR_VERSION_ACTION_*`） | `RuntimeVariableSetVersionAction`（`RUNTIME_VARIABLE_SET_VERSION_ACTION_*`，含新增 `PUBLISH`） |
| 集合主键字段（消息、路径参数、SQL 列） | `var_set_id` | `runtime_variable_set_id` |
| 集合内变量计数字段（消息，DB 无此列） | `var_count`（`VarSet` 上） | `variable_count` |
| 快照/历史请求中的版本字段 | `GetRuntimeVarVersionRequest.revision`、`RollbackRuntimeVarRequest.target_revision` | `GetRuntimeVariableSetRequest` 统一用 `revision`；回滚保留 `target_revision` |
| 4 张 PG 表名 | `runtime_var_sets`、`runtime_vars`、`runtime_var_heads`、`runtime_var_versions` | `runtime_variable_sets`、`runtime_variables`、`runtime_variable_heads`、`runtime_variable_versions` |
| 4 张表的 FK 列名 | `var_set_id`（4 张表主键/FK 列） | `runtime_variable_set_id`（4 张表同步改列名，PK/FK 约束同步更新） |
| 版本快照 JSONB 内 key | `vars` JSONB 内部 `{t,v,d,c}` 结构键 | **内部结构键 `{t,v,d,c}` 可保留不变**（紧凑存储格式非公开契约，减少序列化改动；在代码注释说明 t/v/d/c 含义） |
| scope | `runtime_vars:read`、`runtime_vars:write` | `runtime_variables:read`、`runtime_variables:write` |
| Console 前端路由与目录 | `console/src/routes/runtime-vars/`、URL `/runtime-vars` | `console/src/routes/runtime-variables/`、URL `/runtime-variables` |
| SDK 属性 / 文件名 / Go 文件名 | TS `runtimeVars.ts`、访问器 `runtimeVars`；Go `runtimevars.go` | TS `runtimeVariables.ts`、访问器 `runtimeVariables`；Go `runtimevariables.go` |
| 审计 resource 类型与文档 | 审计中 var set 类型串、`docs/design/runtime-vars.md` 引用 | 统一改为 `runtime_variable_set` 全称串；文档保留业务设计内容、标题改全称 |

### 6.4 资产与订阅合并的字段矩阵（按源字段实测设计）

#### 6.4.1 `AdjustAsset`（吸收 `Grant` 与 `Consume`）

源字段实测：`GrantRequest` 有 `owner_id, def_code, quantity, idempotency_key, expires_at, level, metadata, ref_type, ref_id`；`ConsumeRequest` 有 `owner_id, def_code, quantity, idempotency_key, ref_type, ref_id`（无 `expires_at/level/metadata`）。

统一 `AdjustAssetRequest` 字段及分支约束：

| 字段 | `direction = CREDIT`（原 Grant） | `direction = DEBIT`（原 Consume） | 校验规则（写在 proto CEL 或 app 前置守卫） |
|---|---|---|---|
| `direction` | `ADJUST_DIRECTION_CREDIT` | `ADJUST_DIRECTION_DEBIT` | 必填（UNSPECIFIED 拒绝） |
| `owner_id` / `def_code` / `quantity` | 必填（quantity > 0） | 必填（quantity > 0，仍为正数数量，方向由 `direction` 表达） | 沿用源数值范围约束 |
| `idempotency_key` / `ref_type` / `ref_id` | 沿用源规则 | 沿用源规则 | 幂等与溯源账本字段原样写入 ledger |
| `expires_at` / `level` / `metadata` | 允许设置（入账批次属性） | **禁止设置**（非 nil 返回 `InvalidArgument`） | 防止扣减时误传入账属性被静默忽略 |

底层继续调用原有入账/扣减事务函数（同一账本写入、库存校验与幂等表），不合并改变经济账本计算规则。

`TransferAsset`（原 `Transfer`）字段不变；`UpdateHolding` 吸收 `Mutate`（`holding_id, level, expires_at, metadata, idempotency_key, ref_type, ref_id`）与 `Expire`（`holding_id, idempotency_key`）：统一字段为 `holding_id`、`optional int32 level`、`optional google.protobuf.Timestamp expires_at`、`optional google.protobuf.Struct metadata`、`optional bool expire`（为 true 时执行过期终态流转）、`idempotency_key`/`ref_type`/`ref_id`；守卫规则：`expire=true` 与修改 `level/expires_at/metadata` 同时传入时返回 `InvalidArgument`（互斥操作清晰分离）。`ReconcileAssets` 保留手动触发对账（源 `ReconcileRequest` 为空消息 `{}`，响应字段 `zero_drift`/`holdings`/`entries`/`drift_count`/`drifts[]` 原样保留）。

#### 6.4.2 `CancelSubscription` 三种 `mode` 与现有实现的精确对应

已核对 `internal/app/subscriptions/lifecycle.go` 源码：

| 目标 `mode` 枚举 | 对应源 RPC | 底层调用现有函数 | 状态/行为效果 | 权限要求 |
|---|---|---|---|---|
| `CANCEL_AT_PERIOD_END` | client `Cancel` | `CancelAtPeriodEnd` | 期末生效取消（保留到期前权益） | 本人订阅，或管理写权限 |
| `CANCEL_IMMEDIATELY` | server `CancelSubscription` | `ForceCancel` → `StatusCanceled` / `EventCanceled` | 立即取消 | `requireServerWrite`（`subscriptions:write` 或 admin/owner） |
| `EXPIRE_NOW` | server `ExpireSubscription` | `ForceExpire` → `StatusExpired` / `EventExpired` | 立即过期 | `requireServerWrite` |

### 6.5 SDK 双 facade 生成规则（业务对接方升级体验）

契约合并后，内测对接方最担心的是“以前写 `client.account.signIn(...)`、`server.payments.getOrder(...)`，现在全变了”。解决方案：**协议只生成一套底层 client，在其上用生成器产出 `client` / `server` 两套薄 facade**。

- **生成器输入**：`torchwood.api.v1` 的 proto descriptors（`buf` 生成或读取 FileDescriptorSet）。
- **手写部分（只写一次，长期稳定）**：Go/TS 各自的连接配置、HTTP/gRPC transport、API Key/Bearer/Cookie 凭证注入、401 自动 refresh 拦截器、超时与重试、错误码归一化、`query` 构造器、`realtime` WebSocket 客户端、`InvokeJSON` 与 `tools`。
- **自动生成部分（不进手写维护）**：
  1. 底层 service client（175 个方法，与 proto 100% 同步）。
  2. `client` facade 便捷方法（保留原 SDK 常用方法名，把参数打包进新统一 Request）：
     - `client.account.signIn({email, password})` → 调 `AuthService.CreateSession({password: {email, password}})`
     - `client.account.createEmailOTPSession({email, challengeId, otp})` → `CreateSession({otp: {channel: EMAIL, ...}})`
     - `client.account.createOAuth2Session({provider, success, failure})` → `StartChallenge({oauthAuthorize: {...}})`（返回 `redirectUrl`）
     - `client.payments.listMyOrders(...)` → `PaymentsService.ListOrders(...)`（服务端强制本人）
     - `client.leaderboards.getMyLeaderboardEntry(...)` → `LeaderboardsService.GetEntry({subjectId: "me", ...})`
     - `client.databases.*`（8 个文档方法）→ 直接调 `DocumentsService` 对应方法（签名不变）
  3. `server` facade（保留 Server 调用习惯，如 `server.leaderboards.getLeaderboardEntry` → `GetEntry` 等；注意 facade 只是方法命名包装，底层 RPC 数不变）。
  4. **facade 不做长期兼容承诺**：内测期生成器内置的这张 facade 映射表也随契约评审定稿，下一内测版本允许直接清理多余包装，目标最终收敛为“每个 Service 一个干净的 client 类”。评审时请确认拍板项 **Q-12**（facade 保留范围）。

### 6.6 CLI `admin` 去 DB 直连旁路（运维能力收口）

保留 `torchwood admin` 的全部现有能力（死信查看/重投、项目导出、项目导入、Schema 修复/对账检查），但把其中直连数据库的 3 项收口到服务端 HTTP 端点（复用 `internal/api/serverhttp` 的流式响应与 `Principal` 鉴权中间件，不走 JSON base64）：

| 新 HTTP 端点（`serverhttp` 注册） | 承载的 CLI 子命令 | 内部调用 | 鉴权要求 |
|---|---|---|---|
| `POST /v1/projects/{project_id}:export`（NDJSON 流式下载） | `torchwood admin export`（带 `--project` 或路径参数） | `documentdb.ExportProject`（流式 NDJSON + manifest + snapshot_seq） | Console admin 或 `projects:export`（或 `projects:write`）scope |
| `POST /v1/projects/{project_id}:import`（NDJSON 流式上传） | `torchwood admin import` | `documentdb.ImportProject`（批次写入与保真规则沿用源实现） | 同上管理鉴权（限制内网/管理凭证，非公开自助） |
| `POST /v1/projects/{project_id}/schema:repair` | `torchwood admin schema repair`（支持 `--dry-run`） | Schema drift 检查/修复逻辑 | 同上管理鉴权 |

- 死信相关 `admin outbox` 已走 Server RPC（`ListDeadLetters`/`ReplayDeadLetter`），继续保留。
- `sync-roles-sig` 子命令的去留取决于正交的 `roles_sig` 单钥启动幂等改造（若 roles_sig 改为启动自动幂等落库，则该 CLI 命令退役；在未做该基建改造前，此子命令暂保留在 CLI 中）。
- 实施完成后，删除 `cli/admin_export_import.go` 中的 `openAdminProjectDB` 及 `database/sql`、`bun`、`pgdriver` 直连代码，CLI 对 `internal/infra/*` 的依赖闭包清零（`import_guard` 扩展为禁止 `cli/` import 任何 `internal/infra` 与 `database/sql`）。

---

## 7. 内测切换策略与 CI / 网关共存约束

1. **禁止新旧相同 HTTP 路径在同一进程同时注册**：`grpc-gateway` 的 `ServeMux` 对相同 `method + pattern` 会报冲突或后注册覆盖先注册（结果不确定）。因此**同一个资源迁移到新契约时，必须在同一个 PR 内同时完成“注册新 handler 路由 + 移除旧 handler 的 HTTP gateway 注册”**。未迁移的旧服务保持原 `/v1/server/...` 或 `/v1/...` 路径运行，迁移一批切一批；批次间若新路径与未迁移旧路径不重叠（已用脚本验证新全集内部无冲突，过渡期只需核对“当批新路由 vs 剩余旧路由”不重叠，可用同一脚本在 CI 加门禁断言）。
2. **gRPC Server 全名隔离**：新包 service 全名为 `torchwood.api.v1.XxxService`，与旧 `torchwood.server.v1.XxxService` 全名不同，在过渡期可以共存于同一 `grpc.Server` 而不会报 gRPC 重名；但 `grpc.health.v1` 与 reflection 会同时暴露两套服务名，切换期间属预期现象，最终批删旧后只剩新名。
3. **`buf breaking`（FILE 级）门禁处理**：
   - 新建 `proto/api/v1/*.proto` 属于纯新增文件，`buf breaking --against <base>` 不会报错；但若旧 `proto/client` / `proto/server` 里被复用类型改字段号或删除会报错——**新契约的类型一律在新包重新定义或复用未改动的 `shared/v1` 类型，绝不修改旧包文件的字段编号**。
   - 最后一批**删除旧 `proto/client`、`proto/server` 及 `proto/console` 业务文件**时，`buf breaking`（`use: FILE`）会报“deleted file”。内测已明确放弃向后兼容，处理方式二选一（推荐①）：
     - ① 在删除旧文件的同一个 PR 中，同步修改 `.github/workflows/ci.yml` 移除或跳过 `buf breaking` 步骤（或改为只对 `shared`/`api` 目录做存在性基线检查），并在 AGENTS.md 中更新为“内测阶段不启用 proto breaking 门禁，转 1.0 前再恢复”；
     - ② 使用 `buf breaking --against ... --ignore ...` 排除已删除目录（需 `buf` 版本支持 ignore flag，不如①干净直接）。
4. **OpenAPI 聚合与 `grpcapi` Surface 守卫**：切换期间 `guard.AssertDocuments` / Swagger 聚合测试（如 `cmd/server/internal/runtime/grpc_swagger_test.go`）需按新 `label` 策略更新期望集合；`method_auth`/`label` 一致性断言逻辑本身沿用。

---

## 8. 分批实施计划与验收标准

> 每批一个独立分支（均从最新 `main` 或前序已合并分支切出），**批内所有调用点一次改彻底**，不留半截别名。本契约先行于 handler/SDK 大重构，避免按旧契约重构一遍再删一遍。

### 批次 1：`feat(api-v1)` 契约骨架与横切底座（不删旧接口）
- 落地 `proto/api/v1/` 全部 24 个 proto 文件（按 §5 表逐字段编写完整 message + `buf.validate` + `grpcapi.v1.method` + `google.api.http`），跑通 `mise run generate:proto` 与 `buf lint`。
- 在 `internal/api/interceptor` 落地 §4.1/§4.2 的 `ResolveTargetUserID`、`GuardBranch`、字段级守卫与统一文档角色注入 helper，并配单元测试。
- 用 CI 脚本跑通“新 175 路由 + 当批旧路由 + 15 条裸路由”Trie 冲突检查（防过渡期路由碰撞）。
- 同步修正 AGENTS.md 中 `method_auth`/`authz.proto` 过时描述。

### 批次 2：低耦合跨面合并域先行（Documents、Groups、Leaderboards、Functions Invoke、Analytics、Storage 路径平移）
- 迁移 `DocumentsService`(10)、`GroupsService`(10)、`LeaderboardsService`(14)、`FunctionsService`(12)（或先切其中 Invoke/ scopes 等部分，也可整服务一次切）、`AnalyticsService`(5)、`StorageService`(12)。
- 后端合并重复 handler/app 入口（文档面 `clientgrpc`/`servergrpc` 文档部分合一），权限矩阵正反测试全绿。
- Console 前端对应页面（`routes/databases`（文档页）、`routes/groups`、`routes/leaderboards`、`routes/functions`、`routes/analytics`、`routes/storage`）与 `console/src/api` 切到新 HTTP 路径。
- 验收：`go test ./...`（含 `-short` 与真库集成测试）、`mise run console:build` 通过。

### 批次 3：Auth / Users / Console 平台自身
- 迁移 `AuthService`(12)、`UsersService`(10)、`AdminsService`(5)；`ConsoleAuthService` 保持 5 条路径不变仅确认复用 `SessionIssuer`。
- 完成 `SessionIssuer` 收口、`OTPChallengeStore` 通用化重构（保留 Redis）、`prefs` 统一 Patch 语义、`authz-matrix` 更新。
- 保留 `/v1/account/oauth2/{provider}/authorize|callback` 裸路由并确认回调内部对接新签发逻辑。
- 验收：认证全场景测试（密码/OTP/MFA/OAuth 登录与绑定/Magic/Recovery/换邮箱/会话管理）全绿，尤其覆盖“普通用户不能改 `status`/`email_verified`、不能查他人订单/资产/会话”的负向越权测试。

### 批次 4：声明式批量与版本化模型（Schema + Runbook、Runtime Variables、经济域、Webhooks 等）
- 落地 `ApplySchemaChanges` 与内部 catalog 软删状态位 + 同步 ALTER 改造（删除 copy-swap 与 `catalog_migrations` 账本、CIC `building` 状态机与启动 drift 扫描）；Runbook 引擎适配批量提交且 YAML 测试全绿。
- 落地 `RuntimeVariablesService`(8)：同步完成 4 张表及 `var_set_id` 列的基线全称更名、`runtime_variables:*` scope 更名、50 版窗口与 `epoch` etag 测试迁移保留。顺带将全局/projectschema 迁移基线 squash 为只 up 的终态 SQL（若另立基建批次则此处按当时基线执行新表名 DDL）。
- 落地 `ProjectsService`(8)、`APIKeysService`(5)、`OAuthProvidersService`(3)、`AuditLogsService`(1)、`AssetsService`(11)、`PaymentsService`(6)、`SubscriptionsService`(9)、`BillingService`(3)、`WebhooksService`(8)、`RunbookService`(3)、`OutboxService`(2)、`HealthService`(2)。
- 落地 §6.6 的 `serverhttp` 导出/导入/schema repair 管理端点，CLI 切 HTTP 去直连 DB。
- 验收：全量集成测试（含资产账本重放对账、支付四渠道回调验签、订阅三模式取消、Runtime Variables etag/50 版淘汰/类型锁定、导出导入往返 + snapshot_seq 续传）全绿。

### 批次 5：SDK 生成与双 facade、删除旧契约、文档收尾
- Go/TS SDK 切到 `genproto/api/v1` 底层 client + 生成的 service 方法层，生成 `client`/`server` facade；`client` SDK 补齐标准 `storage` 模块（封装保留的 9 条上传下载/分片 HTTP 端点，解决目前 TS `src/client` 无 storage 文件的问题）。
- 删除 `proto/client/v1`、`proto/server/v1`、旧 `proto/console/v1` 中已迁移业务文件（若 `Admins`/`ConsoleAuth` 已迁完则整个 `proto/console` 删除）与对应 `genproto/{client,server,console}`、旧 `clientgrpc`/`servergrpc`/`consolegrpc` 重复 handler、旧 app 重复入口与旧 mock 测试。
- 按 §7 第 3 条处理 `buf breaking` CI；更新 `docs/developer/` 下 API/authz/SDK 文档与 `AGENTS.md`（瘦身为当前事实）。

---

## 9. 待评审拍板问题汇总表

> 以下为本文档中按“推荐方案”落地书写的可选项。你确认其余部分时，可以直接按编号批注修改；未批注项将按“推荐”列执行。

| 编号 | 议题 | 选项 A（本文默认 / 推荐） | 选项 B | 对矩阵/代码的影响 |
|---|---|---|---|---|
| Q-01 | 合并接口防越权守卫方式（§4.2） | `policy` 取源策略 OR 并集 + 统一 `ResolveTargetUserID`/字段白名单/分支守卫表，配套越权负向测试矩阵 | 更严格：对含管理字段的接口强制拆开管理专用子消息但同 RPC | A 保持 175 矩阵最紧凑；推荐 A |
| Q-02 | `CreateSession` 等含匿名分支 RPC 的 OpenAPI security 表达（§4.2.2） | proto `policy` 用 `anonymous`（或 `any_of` 匿名+认证），在 Swagger 描述中补充“按 grant 分支要求不同”，分支守卫写进 app 入口 | 把必须登录的 `oauth_link` 等极少数分支拆出独立小 RPC（如 `LinkOAuthIdentity`） | 选 B 会偏离 175 矩阵（+1~2 RPC）；推荐 A |
| Q-03 | 2 处标注【能力补齐】的小能力（§5） | 保留：`DeleteBoard` 开放给管理 scope（源仅 console 有）、`UpdateGroup` 顺带支持改 `name`、`Publish` 允许改 description | 严格只合并旧已有字段/权限，不补齐这三处 | 选 B 不影响 175 RPC 数（仅字段/策略收紧）；推荐 A（成本几乎为零且补齐既有产品能力） |
| Q-04 | 换邮箱发起入口归口（§6.1.3） | 发起仍走 `UpdateUser(email, url)`，确认走 `CompleteChallenge(email_change_confirm)`（与源链路一致） | 把发起也收进 `StartChallenge` 增加第 8 个 purpose `email_change`（`UpdateUser` 改 email 时内部引导走该分支） | 两个选项 **RPC 总数都不变（175）**；A 与源链路完全对应、改动最直给；B 邮件发起入口更集中。推荐 A |
| Q-05 | `prefs` / `labels` 统一 Patch 规则（§4.3） | `nil` 不改；非 nil 默认顶层键 merge（null 删键），`replace_prefs=true` 显式整体替换 | 统一一律整体 replace（与旧 server 一致，client 端由 SDK 先读后合并模拟 merge） | A 不需要客户端先读后写、无并发覆盖风险，推荐 A |
| Q-06 | `AssetDef` 的 `Def` 缩写是否全称化 | 本次保留 `AssetDef`（仅强制 Runtime Variables 全称），其余领域已去 `Var`/`My` 冗余 | 顺手把 `AssetDef` 全部改为 `AssetDefinition`（含字段、表列不动或同步改） | B 需额外改资产域约 8~10 个消息名与 SDK 类型名，RPC 数不变 |
| Q-07 | 属性批量变更 `ApplySchemaChanges` 事务语义（§6.2） | 单事务按顺序原子执行，任一失败整体回滚（配套内部改同步 ALTER） | 允许 `mode: PARTIAL` 部分成功 | 推荐 A（Schema 半迁移状态最难维护，内测同步 DDL 足够快） |
| Q-08 | Runtime Variables 批量发布的版本 `action` 枚举（§6.3.3） | 新增 `PUBLISH`（`'publish'`），保留旧 create/update/delete 枚举值用于解析历史版本 | 复用 `UPDATE`（不新增枚举值） | A 在版本历史页能区分单点旧记录与新批量发布，更清晰；RPC 数不变 |
| Q-09 | `PublishRuntimeVariableSet` 是否支持全量替换模式（§6.3.3） | 支持 `replace_all: true`（默认 false 走增量 patch） | 只支持增量 `upsert`+`delete_keys`（全量替换由调用方自己 diff 出 delete_keys） | A 对“整份配置覆盖发布”场景更直接；B 请求模型略简单。推荐 A |
| Q-10 | OAuth 浏览器跳转/回调裸 HTTP 路径（§4.6.2） | 保留 `/v1/account/oauth2/{provider}/authorize` 与 `/callback` 原路径 | 改为 `/v1/auth/oauth2/...` 统一前缀（需同步去 Google/GitHub/微信后台改 Redirect URI） | 推荐 A，内测少改外部第三方后台配置，且该 URL 不是 RPC 契约的一部分 |
| Q-11 | OpenAPI 分组标签 `label` 取值（§3.2） | 直接用 24 个 Service 短名作为 Swagger tag（如 `Auth`、`Documents`、`RuntimeVariables`） | 保留现有 `SERVER`/`END_USER`/`PUBLIC`/`PERMISSION` 四类标签 | 推荐 A（文档分组与 service 一一对应最直观，不影响鉴权） |
| Q-12 | SDK 上保留旧方法名 facade 的范围（§6.5） | 首批自动生成一版保留常用旧方法名的薄 facade，内测过渡一个版本后再精简为纯新资源方法树 | 不做旧方法名 facade，直接按新 175 RPC 资源树暴露（SDK 最薄，对接方改 SDK 调用代码） | 推荐 A：内测对接方升级成本最低，facade 由生成器产出维护成本极低 |
| Q-13 | `WebhooksService.GetDelivery` 是否保留独立 RPC（附录 C.2） | 不保留独立 RPC：并入 `ListDeliveries(delivery_id)`（列表仅 0 或 1 条；指定 `delivery_id` 无匹配时返回 `NotFound`，与源语义一致），SDK 提供 `getDelivery()` 薄包装 | 保留独立 `GetDelivery` RPC（返回单对象 message），`WebhooksService` 变为 9 个 RPC | 选 A 保持总矩阵 **175**；选 B 总矩阵变为 **176**，其余不变。默认 A |

---

## 附录 A：跨服务同名 RPC 归并表（34 组 / 35 个重复 RPC）

下表由脚本统计全部 265 个源 RPC 自动生成，列出所有在 ≥2 个 Service 中方法名完全相同的项及其在新契约中的去向：

| 同名方法 | 出现次数 | 出现位置（源面.服务） | 归并去向（目标 RPC） |
|---|---:|---|---|
| `ListLeaderboardTop` | 3 | `client.Leaderboards`<br>`console.Leaderboards`<br>`server.Leaderboards` | `LeaderboardsService.ListTop` |
| `RefreshToken` | 2 | `client.Account`<br>`console.ConsoleAuth` | `AuthService.RefreshToken`<br>`ConsoleAuthService.RefreshToken` |
| `SignIn` | 2 | `client.Account`<br>`console.ConsoleAuth` | `AuthService.CreateSession`<br>`ConsoleAuthService.SignIn` |
| `SignOut` | 2 | `client.Account`<br>`console.ConsoleAuth` | `AuthService.SignOut`<br>`ConsoleAuthService.SignOut` |
| `SignUp` | 2 | `client.Account`<br>`console.ConsoleAuth` | `AuthService.SignUp`<br>`ConsoleAuthService.SignUp` |
| `IngestEvents` | 2 | `client.Analytics`<br>`server.Analytics` | `AnalyticsService.IngestEvents` |
| `ListAssetDefs` | 2 | `client.Assets`<br>`server.Assets` | `AssetsService.ListAssetDefs` |
| `CountDocuments` | 2 | `client.Databases`<br>`server.Databases` | `DocumentsService.ListDocuments` |
| `CreateDocument` | 2 | `client.Databases`<br>`server.Databases` | `DocumentsService.CreateDocument` |
| `DeleteDocument` | 2 | `client.Databases`<br>`server.Databases` | `DocumentsService.DeleteDocument` |
| `GetDocument` | 2 | `client.Databases`<br>`server.Databases` | `DocumentsService.GetDocument` |
| `ListChanges` | 2 | `client.Databases`<br>`server.Databases` | `DocumentsService.ListChanges` |
| `ListDocuments` | 2 | `client.Databases`<br>`server.Databases` | `DocumentsService.ListDocuments` |
| `UpdateDocument` | 2 | `client.Databases`<br>`server.Databases` | `DocumentsService.UpdateDocument` |
| `UpsertDocument` | 2 | `client.Databases`<br>`server.Databases` | `DocumentsService.UpsertDocument` |
| `InvokeFunction` | 2 | `client.Functions`<br>`server.Functions` | `FunctionsService.InvokeFunction` |
| `CreateGroup` | 2 | `client.Groups`<br>`server.Groups` | `GroupsService.CreateGroup` |
| `CreateMembership` | 2 | `client.Groups`<br>`server.Groups` | `GroupsService.CreateMembership` |
| `DeleteGroup` | 2 | `client.Groups`<br>`server.Groups` | `GroupsService.DeleteGroup` |
| `DeleteMembership` | 2 | `client.Groups`<br>`server.Groups` | `GroupsService.DeleteMembership` |
| `GetGroup` | 2 | `client.Groups`<br>`server.Groups` | `GroupsService.GetGroup` |
| `ListGroups` | 2 | `client.Groups`<br>`server.Groups` | `GroupsService.ListGroups` |
| `ListMemberships` | 2 | `client.Groups`<br>`server.Groups` | `GroupsService.ListMemberships` |
| `UpdateMembershipStatus` | 2 | `client.Groups`<br>`server.Groups` | `GroupsService.UpdateMembership` |
| `SubmitLeaderboardScore` | 2 | `client.Leaderboards`<br>`server.Leaderboards` | `LeaderboardsService.SubmitScore` |
| `ListPlans` | 2 | `client.Subscriptions`<br>`server.Subscriptions` | `SubscriptionsService.ListPlans` |
| `CreateLeaderboardBoard` | 2 | `console.Leaderboards`<br>`server.Leaderboards` | `LeaderboardsService.CreateBoard` |
| `GetLeaderboardBoard` | 2 | `console.Leaderboards`<br>`server.Leaderboards` | `LeaderboardsService.GetBoard` |
| `GetLeaderboardEntry` | 2 | `console.Leaderboards`<br>`server.Leaderboards` | `LeaderboardsService.GetEntry` |
| `GetLeaderboardSettlement` | 2 | `console.Leaderboards`<br>`server.Leaderboards` | `LeaderboardsService.GetSettlement` |
| `ListLeaderboardBoardPeriods` | 2 | `console.Leaderboards`<br>`server.Leaderboards` | `LeaderboardsService.ListPeriods` |
| `ListLeaderboardBoards` | 2 | `console.Leaderboards`<br>`server.Leaderboards` | `LeaderboardsService.ListBoards` |
| `ListLeaderboardSettlements` | 2 | `console.Leaderboards`<br>`server.Leaderboards` | `LeaderboardsService.ListSettlements` |
| `UpdateLeaderboardBoard` | 2 | `console.Leaderboards`<br>`server.Leaderboards` | `LeaderboardsService.UpdateBoard` |

## 附录 B：265 个源 RPC → 目标 RPC 完整反向映射总索引

> - **完备性校验**：共 265 行数据行，与源 265 个 RPC 一一对应（脚本断言源集合相等、无重复、无遗漏）。
> - “源鉴权摘要”直接摘自当前源 proto 的 `any_of`/`anonymous` 声明（`kind:值1/值2 OR kind:值`），`policy_default` 表示策略定义在 service 级默认或文件级 `default_policy`（实施时由 `grpcapi` 策略收集器展开后做 OR 合并，行为与当前完全一致）。
> - “映射方式”中，`平移去前缀` = 单源 1→1、RPC 名与 method 不变、仅路径去掉 `/v1/server`（共 86 个）；`多源合一（N→1）` = 该目标 RPC 由 N 个源 RPC 合并而来；`契约重构/改名` = 单源但接口名或路径/字段结构有调整（原因见 §5 对应行备注）。

| # | 源包.服务.方法 | 源 HTTP | 源鉴权摘要（源 proto policy） | 目标 RPC（新服务） | 目标 HTTP | 映射方式 |
|---:|---|---|---|---|---|---|
| 1 | `torchwood.client.v1.AccountService.ConfirmEmailChange` | `PUT /v1/account/email-change` | `anonymous` | `AuthService.CompleteChallenge` | `POST /v1/auth/challenges:complete` | 多源合一（4→1） |
| 2 | `torchwood.client.v1.AccountService.CreateAnonymousSession` | `POST /v1/account/sessions/anonymous` | `anonymous` | `AuthService.CreateSession` | `POST /v1/auth/sessions` | 多源合一（8→1） |
| 3 | `torchwood.client.v1.AccountService.CreateEmailOTP` | `POST /v1/account/sessions/email-otp` | `anonymous` | `AuthService.StartChallenge` | `POST /v1/auth/challenges` | 多源合一（7→1） |
| 4 | `torchwood.client.v1.AccountService.CreateEmailOTPSession` | `POST /v1/account/sessions/email-otp/verify` | `anonymous` | `AuthService.CreateSession` | `POST /v1/auth/sessions` | 多源合一（8→1） |
| 5 | `torchwood.client.v1.AccountService.CreateJWT` | `POST /v1/account/jwt` | `service_default` | `AuthService.CreateJWT` | `POST /v1/auth/jwt` | 契约重构/改名 |
| 6 | `torchwood.client.v1.AccountService.CreateMFASession` | `POST /v1/account/mfa/challenge` | `anonymous` | `AuthService.CreateSession` | `POST /v1/auth/sessions` | 多源合一（8→1） |
| 7 | `torchwood.client.v1.AccountService.CreateMagicURLSession` | `POST /v1/account/sessions/magic-url` | `anonymous` | `AuthService.StartChallenge` | `POST /v1/auth/challenges` | 多源合一（7→1） |
| 8 | `torchwood.client.v1.AccountService.CreateOAuth2LinkSession` | `GET /v1/account/sessions/oauth2/{provider}/link` | `service_default` | `AuthService.StartChallenge` | `POST /v1/auth/challenges` | 多源合一（7→1） |
| 9 | `torchwood.client.v1.AccountService.CreateOAuth2LinkTokenSession` | `POST /v1/account/sessions/oauth2/{provider}/link/token` | `service_default` | `AuthService.CompleteChallenge` | `POST /v1/auth/challenges:complete` | 多源合一（4→1） |
| 10 | `torchwood.client.v1.AccountService.CreateOAuth2Session` | `GET /v1/account/sessions/oauth2/{provider}` | `anonymous` | `AuthService.StartChallenge` | `POST /v1/auth/challenges` | 多源合一（7→1） |
| 11 | `torchwood.client.v1.AccountService.CreateOAuth2TokenSession` | `POST /v1/account/sessions/oauth2/{provider}/token` | `anonymous` | `AuthService.CreateSession` | `POST /v1/auth/sessions` | 多源合一（8→1） |
| 12 | `torchwood.client.v1.AccountService.CreatePhoneOTP` | `POST /v1/account/sessions/phone-otp` | `anonymous` | `AuthService.StartChallenge` | `POST /v1/auth/challenges` | 多源合一（7→1） |
| 13 | `torchwood.client.v1.AccountService.CreatePhoneOTPSession` | `POST /v1/account/sessions/phone-otp/verify` | `anonymous` | `AuthService.CreateSession` | `POST /v1/auth/sessions` | 多源合一（8→1） |
| 14 | `torchwood.client.v1.AccountService.CreateRecovery` | `POST /v1/account/recovery` | `anonymous` | `AuthService.StartChallenge` | `POST /v1/auth/challenges` | 多源合一（7→1） |
| 15 | `torchwood.client.v1.AccountService.CreateTOTPFactor` | `POST /v1/account/mfa/totp` | `service_default` | `AuthService.CreateFactor` | `POST /v1/auth/factors` | 契约重构/改名 |
| 16 | `torchwood.client.v1.AccountService.CreateVerification` | `POST /v1/account/verification` | `service_default` | `AuthService.StartChallenge` | `POST /v1/auth/challenges` | 多源合一（7→1） |
| 17 | `torchwood.client.v1.AccountService.CreateWeChatMiniProgramSession` | `POST /v1/account/sessions/wechat/miniprogram` | `anonymous` | `AuthService.CreateSession` | `POST /v1/auth/sessions` | 多源合一（8→1） |
| 18 | `torchwood.client.v1.AccountService.DeleteAccount` | `DELETE /v1/account` | `service_default` | `UsersService.DeleteUser` | `DELETE /v1/users/{id}` | 多源合一（2→1） |
| 19 | `torchwood.client.v1.AccountService.DeleteFactor` | `DELETE /v1/account/mfa/{factor_id}` | `service_default` | `AuthService.DeleteFactor` | `DELETE /v1/auth/factors/{factor_id}` | 契约重构/改名 |
| 20 | `torchwood.client.v1.AccountService.DeleteSession` | `DELETE /v1/account/sessions/{session_id}` | `service_default` | `UsersService.DeleteSessions` | `POST /v1/users/{id}/sessions:delete` | 多源合一（3→1） |
| 21 | `torchwood.client.v1.AccountService.DeleteSessions` | `DELETE /v1/account/sessions` | `service_default` | `UsersService.DeleteSessions` | `POST /v1/users/{id}/sessions:delete` | 多源合一（3→1） |
| 22 | `torchwood.client.v1.AccountService.GetPrefs` | `GET /v1/account/prefs` | `service_default` | `UsersService.GetUser` | `GET /v1/users/{id}` | 多源合一（3→1） |
| 23 | `torchwood.client.v1.AccountService.ListFactors` | `GET /v1/account/mfa` | `service_default` | `AuthService.ListFactors` | `GET /v1/auth/factors` | 契约重构/改名 |
| 24 | `torchwood.client.v1.AccountService.ListLogs` | `GET /v1/account/logs` | `service_default` | `UsersService.ListUserLogs` | `GET /v1/users/{id}/logs` | 契约重构/改名 |
| 25 | `torchwood.client.v1.AccountService.ListSessions` | `GET /v1/account/sessions` | `service_default` | `UsersService.ListSessions` | `GET /v1/users/{id}/sessions` | 多源合一（2→1） |
| 26 | `torchwood.client.v1.AccountService.Me` | `GET /v1/account/me` | `service_default` | `UsersService.GetUser` | `GET /v1/users/{id}` | 多源合一（3→1） |
| 27 | `torchwood.client.v1.AccountService.RefreshToken` | `POST /v1/account/refresh` | `anonymous` | `AuthService.RefreshToken` | `POST /v1/auth/token:refresh` | 契约重构/改名 |
| 28 | `torchwood.client.v1.AccountService.SignIn` | `POST /v1/account/sign-in` | `anonymous` | `AuthService.CreateSession` | `POST /v1/auth/sessions` | 多源合一（8→1） |
| 29 | `torchwood.client.v1.AccountService.SignOut` | `POST /v1/account/sign-out` | `service_default` | `AuthService.SignOut` | `POST /v1/auth/sign-out` | 契约重构/改名 |
| 30 | `torchwood.client.v1.AccountService.SignUp` | `POST /v1/account/sign-up` | `anonymous` | `AuthService.SignUp` | `POST /v1/auth/sign-up` | 契约重构/改名 |
| 31 | `torchwood.client.v1.AccountService.UpdateAccount` | `PATCH /v1/account` | `service_default` | `UsersService.UpdateUser` | `PATCH /v1/users/{id}` | 多源合一（3→1） |
| 32 | `torchwood.client.v1.AccountService.UpdateMagicURLSession` | `PUT /v1/account/sessions/magic-url` | `anonymous` | `AuthService.CreateSession` | `POST /v1/auth/sessions` | 多源合一（8→1） |
| 33 | `torchwood.client.v1.AccountService.UpdatePrefs` | `PUT /v1/account/prefs` | `service_default` | `UsersService.UpdateUser` | `PATCH /v1/users/{id}` | 多源合一（3→1） |
| 34 | `torchwood.client.v1.AccountService.UpdateRecovery` | `PUT /v1/account/recovery` | `anonymous` | `AuthService.CompleteChallenge` | `POST /v1/auth/challenges:complete` | 多源合一（4→1） |
| 35 | `torchwood.client.v1.AccountService.UpdateVerification` | `PUT /v1/account/verification` | `anonymous` | `AuthService.CompleteChallenge` | `POST /v1/auth/challenges:complete` | 多源合一（4→1） |
| 36 | `torchwood.client.v1.AccountService.VerifyTOTPFactor` | `PUT /v1/account/mfa/totp` | `service_default` | `AuthService.VerifyFactor` | `POST /v1/auth/factors/{factor_id}:verify` | 契约重构/改名 |
| 37 | `torchwood.client.v1.AnalyticsService.IngestEvents` | `POST /v1/analytics/events` | `service_default` | `AnalyticsService.IngestEvents` | `POST /v1/analytics/events` | 多源合一（2→1） |
| 38 | `torchwood.client.v1.AssetsService.ListAssetDefs` | `GET /v1/assets/defs` | `service_default` | `AssetsService.ListAssetDefs` | `GET /v1/assets/defs` | 多源合一（2→1） |
| 39 | `torchwood.client.v1.AssetsService.ListMyAssetLedger` | `GET /v1/assets/ledger` | `service_default` | `AssetsService.ListAssetLedger` | `GET /v1/assets/ledger` | 多源合一（2→1） |
| 40 | `torchwood.client.v1.AssetsService.ListMyAssets` | `GET /v1/assets` | `service_default` | `AssetsService.ListAssets` | `GET /v1/assets` | 多源合一（3→1） |
| 41 | `torchwood.client.v1.DatabasesService.CountDocuments` | `GET /v1/databases/{database_id}/collections/{collection_id}/documents:count` | `anonymous` | `DocumentsService.ListDocuments` | `GET /v1/databases/{database_id}/collections/{collection_id}/documents` | 多源合一（4→1） |
| 42 | `torchwood.client.v1.DatabasesService.CreateDocument` | `POST /v1/databases/{database_id}/collections/{collection_id}/documents` | `service_default` | `DocumentsService.CreateDocument` | `POST /v1/databases/{database_id}/collections/{collection_id}/documents` | 多源合一（2→1） |
| 43 | `torchwood.client.v1.DatabasesService.DeleteDocument` | `DELETE /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `service_default` | `DocumentsService.DeleteDocument` | `DELETE /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | 多源合一（2→1） |
| 44 | `torchwood.client.v1.DatabasesService.GetDocument` | `GET /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `anonymous` | `DocumentsService.GetDocument` | `GET /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | 多源合一（2→1） |
| 45 | `torchwood.client.v1.DatabasesService.ListChanges` | `GET /v1/databases/{database_id}/collections/{collection_id}/changes` | `service_default` | `DocumentsService.ListChanges` | `GET /v1/databases/{database_id}/collections/{collection_id}/changes` | 多源合一（2→1） |
| 46 | `torchwood.client.v1.DatabasesService.ListDocuments` | `GET /v1/databases/{database_id}/collections/{collection_id}/documents` | `anonymous` | `DocumentsService.ListDocuments` | `GET /v1/databases/{database_id}/collections/{collection_id}/documents` | 多源合一（4→1） |
| 47 | `torchwood.client.v1.DatabasesService.UpdateDocument` | `PATCH /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `service_default` | `DocumentsService.UpdateDocument` | `PATCH /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | 多源合一（2→1） |
| 48 | `torchwood.client.v1.DatabasesService.UpsertDocument` | `PUT /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `service_default` | `DocumentsService.UpsertDocument` | `PUT /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | 多源合一（2→1） |
| 49 | `torchwood.client.v1.FunctionsService.InvokeFunction` | `POST /v1/functions/{function_id}:invoke` | `service_default` | `FunctionsService.InvokeFunction` | `POST /v1/functions/{function_id}:invoke` | 多源合一（2→1） |
| 50 | `torchwood.client.v1.GroupsService.CreateGroup` | `POST /v1/groups` | `service_default` | `GroupsService.CreateGroup` | `POST /v1/groups` | 多源合一（2→1） |
| 51 | `torchwood.client.v1.GroupsService.CreateMembership` | `POST /v1/groups/{group_id}/memberships` | `service_default` | `GroupsService.CreateMembership` | `POST /v1/groups/{group_id}/memberships` | 多源合一（2→1） |
| 52 | `torchwood.client.v1.GroupsService.DeleteGroup` | `DELETE /v1/groups/{id}` | `service_default` | `GroupsService.DeleteGroup` | `DELETE /v1/groups/{id}` | 多源合一（2→1） |
| 53 | `torchwood.client.v1.GroupsService.DeleteMembership` | `DELETE /v1/groups/{group_id}/memberships/{membership_id}` | `service_default` | `GroupsService.DeleteMembership` | `DELETE /v1/groups/{group_id}/memberships/{membership_id}` | 多源合一（2→1） |
| 54 | `torchwood.client.v1.GroupsService.GetGroup` | `GET /v1/groups/{id}` | `service_default` | `GroupsService.GetGroup` | `GET /v1/groups/{id}` | 多源合一（3→1） |
| 55 | `torchwood.client.v1.GroupsService.ListGroups` | `GET /v1/groups` | `service_default` | `GroupsService.ListGroups` | `GET /v1/groups` | 多源合一（2→1） |
| 56 | `torchwood.client.v1.GroupsService.ListMemberships` | `GET /v1/groups/{group_id}/memberships` | `service_default` | `GroupsService.ListMemberships` | `GET /v1/groups/{group_id}/memberships` | 多源合一（2→1） |
| 57 | `torchwood.client.v1.GroupsService.UpdateMembershipStatus` | `PATCH /v1/groups/{group_id}/memberships/{membership_id}/status` | `service_default` | `GroupsService.UpdateMembership` | `PATCH /v1/groups/{group_id}/memberships/{membership_id}` | 多源合一（3→1） |
| 58 | `torchwood.client.v1.LeaderboardsService.GetMyLeaderboardEntry` | `GET /v1/leaderboards/{board_id}/me` | `service_default` | `LeaderboardsService.GetEntry` | `GET /v1/leaderboards/boards/{board_id}/entries/{subject_id}` | 多源合一（3→1） |
| 59 | `torchwood.client.v1.LeaderboardsService.ListLeaderboardTop` | `GET /v1/leaderboards/{board_id}/top` | `service_default` | `LeaderboardsService.ListTop` | `GET /v1/leaderboards/boards/{board_id}/top` | 多源合一（3→1） |
| 60 | `torchwood.client.v1.LeaderboardsService.SubmitLeaderboardScore` | `POST /v1/leaderboards/{board_id}:submit` | `service_default` | `LeaderboardsService.SubmitScore` | `POST /v1/leaderboards/boards/{board_id}:submit` | 多源合一（2→1） |
| 61 | `torchwood.client.v1.PaymentsService.CreateOrder` | `POST /v1/payments/orders` | `service_default` | `PaymentsService.CreateOrder` | `POST /v1/payments/orders` | 平移去前缀 |
| 62 | `torchwood.client.v1.PaymentsService.GetMyOrder` | `GET /v1/payments/orders/{order_id}` | `service_default` | `PaymentsService.GetOrder` | `GET /v1/payments/orders/{order_id}` | 多源合一（2→1） |
| 63 | `torchwood.client.v1.PaymentsService.ListMyOrders` | `GET /v1/payments/orders` | `service_default` | `PaymentsService.ListOrders` | `GET /v1/payments/orders` | 多源合一（2→1） |
| 64 | `torchwood.client.v1.PaymentsService.VerifyReceipt` | `POST /v1/payments/ios/verify-receipt` | `service_default` | `PaymentsService.VerifyReceipt` | `POST /v1/payments/ios/verify-receipt` | 平移去前缀 |
| 65 | `torchwood.client.v1.RuntimeVarsService.GetRuntimeVars` | `GET /v1/runtime-vars/{var_set_id}` | `anonymous` | `RuntimeVariablesService.GetRuntimeVariables` | `GET /v1/runtime-variables` | 契约重构/改名 |
| 66 | `torchwood.client.v1.SubscriptionsService.Cancel` | `POST /v1/subscriptions/{subscription_id}:cancel` | `service_default` | `SubscriptionsService.CancelSubscription` | `POST /v1/subscriptions/{subscription_id}:cancel` | 多源合一（3→1） |
| 67 | `torchwood.client.v1.SubscriptionsService.GetMySubscription` | `GET /v1/subscriptions/me` | `service_default` | `SubscriptionsService.GetSubscription` | `GET /v1/subscriptions/{subscription_id}` | 多源合一（2→1） |
| 68 | `torchwood.client.v1.SubscriptionsService.ListPlans` | `GET /v1/subscriptions/plans` | `service_default` | `SubscriptionsService.ListPlans` | `GET /v1/subscription-plans` | 多源合一（2→1） |
| 69 | `torchwood.client.v1.SubscriptionsService.Subscribe` | `POST /v1/subscriptions` | `service_default` | `SubscriptionsService.Subscribe` | `POST /v1/subscriptions` | 平移去前缀 |
| 70 | `torchwood.console.v1.AdminsService.CreateAdmin` | `POST /v1/console/admins` | `service_default` | `AdminsService.CreateAdmin` | `POST /v1/console/admins` | 平移去前缀 |
| 71 | `torchwood.console.v1.AdminsService.DeleteAdmin` | `DELETE /v1/console/admins/{id}` | `service_default` | `AdminsService.DeleteAdmin` | `DELETE /v1/console/admins/{id}` | 平移去前缀 |
| 72 | `torchwood.console.v1.AdminsService.GetCurrentAdmin` | `GET /v1/console/admins/me` | `service_default` | `AdminsService.GetAdmin` | `GET /v1/console/admins/{id}` | 契约重构/改名 |
| 73 | `torchwood.console.v1.AdminsService.ListAdmins` | `GET /v1/console/admins` | `service_default` | `AdminsService.ListAdmins` | `GET /v1/console/admins` | 平移去前缀 |
| 74 | `torchwood.console.v1.AdminsService.UpdateAdmin` | `PATCH /v1/console/admins/{id}` | `service_default` | `AdminsService.UpdateAdmin` | `PATCH /v1/console/admins/{id}` | 多源合一（2→1） |
| 75 | `torchwood.console.v1.AdminsService.UpdateCurrentAdmin` | `PATCH /v1/console/admins/me` | `service_default` | `AdminsService.UpdateAdmin` | `PATCH /v1/console/admins/{id}` | 多源合一（2→1） |
| 76 | `torchwood.console.v1.ConsoleAuthService.GetSetupStatus` | `GET /v1/console/auth/setup-status` | `anonymous` | `ConsoleAuthService.GetSetupStatus` | `GET /v1/console/auth/setup-status` | 平移去前缀 |
| 77 | `torchwood.console.v1.ConsoleAuthService.RefreshToken` | `POST /v1/console/auth/refresh` | `anonymous` | `ConsoleAuthService.RefreshToken` | `POST /v1/console/auth/refresh` | 平移去前缀 |
| 78 | `torchwood.console.v1.ConsoleAuthService.SignIn` | `POST /v1/console/auth/sign-in` | `anonymous` | `ConsoleAuthService.SignIn` | `POST /v1/console/auth/sign-in` | 平移去前缀 |
| 79 | `torchwood.console.v1.ConsoleAuthService.SignOut` | `POST /v1/console/auth/sign-out` | `anonymous` | `ConsoleAuthService.SignOut` | `POST /v1/console/auth/sign-out` | 平移去前缀 |
| 80 | `torchwood.console.v1.ConsoleAuthService.SignUp` | `POST /v1/console/auth/sign-up` | `anonymous` | `ConsoleAuthService.SignUp` | `POST /v1/console/auth/sign-up` | 平移去前缀 |
| 81 | `torchwood.console.v1.LeaderboardsService.CreateLeaderboardBoard` | `POST /v1/console/leaderboards/boards` | `service_default` | `LeaderboardsService.CreateBoard` | `POST /v1/leaderboards/boards` | 多源合一（2→1） |
| 82 | `torchwood.console.v1.LeaderboardsService.DeleteLeaderboardBoard` | `DELETE /v1/console/leaderboards/boards/{board_id}` | `service_default` | `LeaderboardsService.DeleteBoard` | `DELETE /v1/leaderboards/boards/{board_id}` | 契约重构/改名 |
| 83 | `torchwood.console.v1.LeaderboardsService.DeleteLeaderboardEntry` | `DELETE /v1/console/leaderboards/boards/{board_id}/entries/{subject_id}` | `service_default` | `LeaderboardsService.DeleteEntry` | `DELETE /v1/leaderboards/boards/{board_id}/entries/{subject_id}` | 契约重构/改名 |
| 84 | `torchwood.console.v1.LeaderboardsService.GetLeaderboardBoard` | `GET /v1/console/leaderboards/boards/{board_id}` | `service_default` | `LeaderboardsService.GetBoard` | `GET /v1/leaderboards/boards/{board_id}` | 多源合一（2→1） |
| 85 | `torchwood.console.v1.LeaderboardsService.GetLeaderboardEntry` | `GET /v1/console/leaderboards/boards/{board_id}/entries/{subject_id}` | `service_default` | `LeaderboardsService.GetEntry` | `GET /v1/leaderboards/boards/{board_id}/entries/{subject_id}` | 多源合一（3→1） |
| 86 | `torchwood.console.v1.LeaderboardsService.GetLeaderboardSettlement` | `GET /v1/console/leaderboards/boards/{board_id}/settlements/{period}` | `service_default` | `LeaderboardsService.GetSettlement` | `GET /v1/leaderboards/boards/{board_id}/settlements/{period}` | 多源合一（2→1） |
| 87 | `torchwood.console.v1.LeaderboardsService.ListLeaderboardBoardPeriods` | `GET /v1/console/leaderboards/boards/{board_id}/periods` | `service_default` | `LeaderboardsService.ListPeriods` | `GET /v1/leaderboards/boards/{board_id}/periods` | 多源合一（2→1） |
| 88 | `torchwood.console.v1.LeaderboardsService.ListLeaderboardBoards` | `GET /v1/console/leaderboards/boards` | `service_default` | `LeaderboardsService.ListBoards` | `GET /v1/leaderboards/boards` | 多源合一（2→1） |
| 89 | `torchwood.console.v1.LeaderboardsService.ListLeaderboardSettlements` | `GET /v1/console/leaderboards/boards/{board_id}/settlements` | `service_default` | `LeaderboardsService.ListSettlements` | `GET /v1/leaderboards/boards/{board_id}/settlements` | 多源合一（2→1） |
| 90 | `torchwood.console.v1.LeaderboardsService.ListLeaderboardTop` | `GET /v1/console/leaderboards/boards/{board_id}/top` | `service_default` | `LeaderboardsService.ListTop` | `GET /v1/leaderboards/boards/{board_id}/top` | 多源合一（3→1） |
| 91 | `torchwood.console.v1.LeaderboardsService.RerunLeaderboardSettlement` | `POST /v1/console/leaderboards/boards/{board_id}/settlements/{period}:rerun` | `service_default` | `LeaderboardsService.RerunSettlement` | `POST /v1/leaderboards/boards/{board_id}/settlements/{period}:rerun` | 契约重构/改名 |
| 92 | `torchwood.console.v1.LeaderboardsService.UpdateLeaderboardBoard` | `PATCH /v1/console/leaderboards/boards/{board_id}` | `service_default` | `LeaderboardsService.UpdateBoard` | `PATCH /v1/leaderboards/boards/{board_id}` | 多源合一（2→1） |
| 93 | `torchwood.console.v1.LeaderboardsService.VoidLeaderboardSettlement` | `POST /v1/console/leaderboards/boards/{board_id}/settlements/{period}:void` | `service_default` | `LeaderboardsService.VoidSettlement` | `POST /v1/leaderboards/boards/{board_id}/settlements/{period}:void` | 契约重构/改名 |
| 94 | `torchwood.server.v1.APIKeysService.CreateAPIKey` | `POST /v1/server/api-keys` | `service_default` | `APIKeysService.CreateAPIKey` | `POST /v1/api-keys` | 平移去前缀 |
| 95 | `torchwood.server.v1.APIKeysService.DeleteAPIKey` | `DELETE /v1/server/api-keys/{id}` | `service_default` | `APIKeysService.DeleteAPIKey` | `DELETE /v1/api-keys/{id}` | 平移去前缀 |
| 96 | `torchwood.server.v1.APIKeysService.GetAPIKey` | `GET /v1/server/api-keys/{id}` | `service_default` | `APIKeysService.GetAPIKey` | `GET /v1/api-keys/{id}` | 平移去前缀 |
| 97 | `torchwood.server.v1.APIKeysService.ListAPIKeys` | `GET /v1/server/api-keys` | `service_default` | `APIKeysService.ListAPIKeys` | `GET /v1/api-keys` | 平移去前缀 |
| 98 | `torchwood.server.v1.APIKeysService.UpdateAPIKey` | `PATCH /v1/server/api-keys/{id}` | `service_default` | `APIKeysService.UpdateAPIKey` | `PATCH /v1/api-keys/{id}` | 平移去前缀 |
| 99 | `torchwood.server.v1.APIKeysService.WhoAmI` | `GET /v1/server/api-keys/whoami` | `anonymous` | `AuthService.VerifyToken` | `POST /v1/auth/tokens:verify` | 多源合一（2→1） |
| 100 | `torchwood.server.v1.AnalyticsService.GetOverview` | `GET /v1/server/analytics/overview` | `service_default` | `AnalyticsService.QueryAnalytics` | `POST /v1/analytics:query` | 多源合一（3→1） |
| 101 | `torchwood.server.v1.AnalyticsService.IngestEvents` | `POST /v1/server/analytics/events` | `service_default` | `AnalyticsService.IngestEvents` | `POST /v1/analytics/events` | 多源合一（2→1） |
| 102 | `torchwood.server.v1.AnalyticsService.ListEventDefinitions` | `GET /v1/server/analytics/event-definitions` | `service_default` | `AnalyticsService.ListEventDefinitions` | `GET /v1/analytics/event-definitions` | 平移去前缀 |
| 103 | `torchwood.server.v1.AnalyticsService.ListUserEvents` | `GET /v1/server/analytics/users/{user_id}/events` | `service_default` | `AnalyticsService.ListUserEvents` | `GET /v1/analytics/user-events` | 契约重构/改名 |
| 104 | `torchwood.server.v1.AnalyticsService.QueryBreakdown` | `GET /v1/server/analytics/breakdown` | `service_default` | `AnalyticsService.QueryAnalytics` | `POST /v1/analytics:query` | 多源合一（3→1） |
| 105 | `torchwood.server.v1.AnalyticsService.QueryRetention` | `GET /v1/server/analytics/retention` | `service_default` | `AnalyticsService.QueryRetention` | `POST /v1/analytics/retention:query` | 契约重构/改名 |
| 106 | `torchwood.server.v1.AnalyticsService.QueryTimeseries` | `GET /v1/server/analytics/timeseries` | `service_default` | `AnalyticsService.QueryAnalytics` | `POST /v1/analytics:query` | 多源合一（3→1） |
| 107 | `torchwood.server.v1.AssetsService.Consume` | `POST /v1/server/assets:consume` | `service_default` | `AssetsService.AdjustAsset` | `POST /v1/assets:adjust` | 多源合一（2→1） |
| 108 | `torchwood.server.v1.AssetsService.CreateAssetDef` | `POST /v1/server/assets/defs` | `service_default` | `AssetsService.CreateAssetDef` | `POST /v1/assets/defs` | 平移去前缀 |
| 109 | `torchwood.server.v1.AssetsService.DeleteAssetDef` | `DELETE /v1/server/assets/defs/{def_id}` | `service_default` | `AssetsService.DeleteAssetDef` | `DELETE /v1/assets/defs/{def_id}` | 平移去前缀 |
| 110 | `torchwood.server.v1.AssetsService.Expire` | `POST /v1/server/assets:expire` | `service_default` | `AssetsService.UpdateHolding` | `PATCH /v1/assets/holdings/{holding_id}` | 多源合一（2→1） |
| 111 | `torchwood.server.v1.AssetsService.GetAssetDef` | `GET /v1/server/assets/defs/{def_id}` | `service_default` | `AssetsService.GetAssetDef` | `GET /v1/assets/defs/{def_id}` | 平移去前缀 |
| 112 | `torchwood.server.v1.AssetsService.Grant` | `POST /v1/server/assets:grant` | `service_default` | `AssetsService.AdjustAsset` | `POST /v1/assets:adjust` | 多源合一（2→1） |
| 113 | `torchwood.server.v1.AssetsService.ListAssetDefs` | `GET /v1/server/assets/defs` | `service_default` | `AssetsService.ListAssetDefs` | `GET /v1/assets/defs` | 多源合一（2→1） |
| 114 | `torchwood.server.v1.AssetsService.ListDefAssets` | `GET /v1/server/assets/defs/{def_id}/holders` | `service_default` | `AssetsService.ListAssets` | `GET /v1/assets` | 多源合一（3→1） |
| 115 | `torchwood.server.v1.AssetsService.ListUserAssets` | `GET /v1/server/assets/users/{owner_id}` | `service_default` | `AssetsService.ListAssets` | `GET /v1/assets` | 多源合一（3→1） |
| 116 | `torchwood.server.v1.AssetsService.ListUserLedger` | `GET /v1/server/assets/users/{owner_id}/ledger` | `service_default` | `AssetsService.ListAssetLedger` | `GET /v1/assets/ledger` | 多源合一（2→1） |
| 117 | `torchwood.server.v1.AssetsService.Mutate` | `POST /v1/server/assets:mutate` | `service_default` | `AssetsService.UpdateHolding` | `PATCH /v1/assets/holdings/{holding_id}` | 多源合一（2→1） |
| 118 | `torchwood.server.v1.AssetsService.Reconcile` | `POST /v1/server/assets:reconcile` | `service_default` | `AssetsService.ReconcileAssets` | `POST /v1/assets:reconcile` | 契约重构/改名 |
| 119 | `torchwood.server.v1.AssetsService.Transfer` | `POST /v1/server/assets:transfer` | `service_default` | `AssetsService.TransferAsset` | `POST /v1/assets:transfer` | 契约重构/改名 |
| 120 | `torchwood.server.v1.AssetsService.UpdateAssetDef` | `PATCH /v1/server/assets/defs/{def_id}` | `service_default` | `AssetsService.UpdateAssetDef` | `PATCH /v1/assets/defs/{def_id}` | 平移去前缀 |
| 121 | `torchwood.server.v1.AuditLogsService.ListAuditLogs` | `GET /v1/server/audit-logs` | `service_default` | `AuditLogsService.ListAuditLogs` | `GET /v1/audit-logs` | 平移去前缀 |
| 122 | `torchwood.server.v1.AuthService.VerifyToken` | `POST /v1/server/auth/tokens:verify` | `service_default` | `AuthService.VerifyToken` | `POST /v1/auth/tokens:verify` | 多源合一（2→1） |
| 123 | `torchwood.server.v1.BillingService.GetUsage` | `GET /v1/server/billing/usage` | `service_default` | `BillingService.GetUsage` | `GET /v1/billing/usage` | 平移去前缀 |
| 124 | `torchwood.server.v1.BillingService.ListRollups` | `GET /v1/server/billing/rollups` | `service_default` | `BillingService.ListRollups` | `GET /v1/billing/rollups` | 平移去前缀 |
| 125 | `torchwood.server.v1.BillingService.ListStatements` | `GET /v1/server/billing/statements` | `service_default` | `BillingService.ListStatements` | `GET /v1/billing/statements` | 平移去前缀 |
| 126 | `torchwood.server.v1.DatabasesService.AggregateDocuments` | `POST /v1/server/databases/{database_id}/collections/{collection_id}/documents:aggregate` | `service_default` | `DocumentsService.AggregateDocuments` | `POST /v1/databases/{database_id}/collections/{collection_id}/documents:aggregate` | 平移去前缀 |
| 127 | `torchwood.server.v1.DatabasesService.BulkDeleteDocuments` | `POST /v1/server/databases/{database_id}/collections/{collection_id}/documents:bulkDelete` | `service_default` | `DocumentsService.BulkWriteDocuments` | `POST /v1/databases/{database_id}/collections/{collection_id}/documents:bulkWrite` | 多源合一（2→1） |
| 128 | `torchwood.server.v1.DatabasesService.BulkUpdateDocuments` | `PATCH /v1/server/databases/{database_id}/collections/{collection_id}/documents:bulkUpdate` | `service_default` | `DocumentsService.BulkWriteDocuments` | `POST /v1/databases/{database_id}/collections/{collection_id}/documents:bulkWrite` | 多源合一（2→1） |
| 129 | `torchwood.server.v1.DatabasesService.CountDocuments` | `GET /v1/server/databases/{database_id}/collections/{collection_id}/documents:count` | `service_default` | `DocumentsService.ListDocuments` | `GET /v1/databases/{database_id}/collections/{collection_id}/documents` | 多源合一（4→1） |
| 130 | `torchwood.server.v1.DatabasesService.CreateAttribute` | `POST /v1/server/databases/{database_id}/collections/{collection_id}/attributes` | `service_default` | `DatabasesService.ApplySchemaChanges` | `PUT /v1/databases/{database_id}/collections/{collection_id}/schema` | 多源合一（7→1） |
| 131 | `torchwood.server.v1.DatabasesService.CreateCollection` | `POST /v1/server/databases/{database_id}/collections` | `service_default` | `DatabasesService.CreateCollection` | `POST /v1/databases/{database_id}/collections` | 平移去前缀 |
| 132 | `torchwood.server.v1.DatabasesService.CreateDatabase` | `POST /v1/server/databases` | `service_default` | `DatabasesService.CreateDatabase` | `POST /v1/databases` | 平移去前缀 |
| 133 | `torchwood.server.v1.DatabasesService.CreateDocument` | `POST /v1/server/databases/{database_id}/collections/{collection_id}/documents` | `service_default` | `DocumentsService.CreateDocument` | `POST /v1/databases/{database_id}/collections/{collection_id}/documents` | 多源合一（2→1） |
| 134 | `torchwood.server.v1.DatabasesService.CreateIndex` | `POST /v1/server/databases/{database_id}/collections/{collection_id}/indexes` | `service_default` | `DatabasesService.ApplySchemaChanges` | `PUT /v1/databases/{database_id}/collections/{collection_id}/schema` | 多源合一（7→1） |
| 135 | `torchwood.server.v1.DatabasesService.DeleteAttribute` | `DELETE /v1/server/databases/{database_id}/collections/{collection_id}/attributes/{key}` | `service_default` | `DatabasesService.ApplySchemaChanges` | `PUT /v1/databases/{database_id}/collections/{collection_id}/schema` | 多源合一（7→1） |
| 136 | `torchwood.server.v1.DatabasesService.DeleteCollection` | `DELETE /v1/server/databases/{database_id}/collections/{collection_id}` | `service_default` | `DatabasesService.DeleteCollection` | `DELETE /v1/databases/{database_id}/collections/{collection_id}` | 平移去前缀 |
| 137 | `torchwood.server.v1.DatabasesService.DeleteDatabase` | `DELETE /v1/server/databases/{id}` | `service_default` | `DatabasesService.DeleteDatabase` | `DELETE /v1/databases/{id}` | 平移去前缀 |
| 138 | `torchwood.server.v1.DatabasesService.DeleteDocument` | `DELETE /v1/server/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `service_default` | `DocumentsService.DeleteDocument` | `DELETE /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | 多源合一（2→1） |
| 139 | `torchwood.server.v1.DatabasesService.DeleteIndex` | `DELETE /v1/server/databases/{database_id}/collections/{collection_id}/indexes/{index_id}` | `service_default` | `DatabasesService.ApplySchemaChanges` | `PUT /v1/databases/{database_id}/collections/{collection_id}/schema` | 多源合一（7→1） |
| 140 | `torchwood.server.v1.DatabasesService.ExecuteTransactions` | `POST /v1/server/databases/{database_id}/documents:execute-tx` | `service_default` | `DocumentsService.ExecuteTransactions` | `POST /v1/databases/{database_id}/documents:execute-tx` | 平移去前缀 |
| 141 | `torchwood.server.v1.DatabasesService.ExportCollectionSchema` | `GET /v1/server/databases/{database_id}/collections/{collection_id}:exportSchema` | `service_default` | `DatabasesService.ExportCollectionSchema` | `GET /v1/databases/{database_id}/collections/{collection_id}:exportSchema` | 平移去前缀 |
| 142 | `torchwood.server.v1.DatabasesService.GetCollection` | `GET /v1/server/databases/{database_id}/collections/{collection_id}` | `service_default` | `DatabasesService.GetCollection` | `GET /v1/databases/{database_id}/collections/{collection_id}` | 平移去前缀 |
| 143 | `torchwood.server.v1.DatabasesService.GetDatabase` | `GET /v1/server/databases/{id}` | `service_default` | `DatabasesService.GetDatabase` | `GET /v1/databases/{id}` | 平移去前缀 |
| 144 | `torchwood.server.v1.DatabasesService.GetDocument` | `GET /v1/server/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `service_default` | `DocumentsService.GetDocument` | `GET /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | 多源合一（2→1） |
| 145 | `torchwood.server.v1.DatabasesService.ListChanges` | `GET /v1/server/databases/{database_id}/collections/{collection_id}/changes` | `service_default` | `DocumentsService.ListChanges` | `GET /v1/databases/{database_id}/collections/{collection_id}/changes` | 多源合一（2→1） |
| 146 | `torchwood.server.v1.DatabasesService.ListCollections` | `GET /v1/server/databases/{database_id}/collections` | `service_default` | `DatabasesService.ListCollections` | `GET /v1/databases/{database_id}/collections` | 平移去前缀 |
| 147 | `torchwood.server.v1.DatabasesService.ListDatabases` | `GET /v1/server/databases` | `service_default` | `DatabasesService.ListDatabases` | `GET /v1/databases` | 平移去前缀 |
| 148 | `torchwood.server.v1.DatabasesService.ListDocuments` | `GET /v1/server/databases/{database_id}/collections/{collection_id}/documents` | `service_default` | `DocumentsService.ListDocuments` | `GET /v1/databases/{database_id}/collections/{collection_id}/documents` | 多源合一（4→1） |
| 149 | `torchwood.server.v1.DatabasesService.MigrateAttribute` | `POST /v1/server/databases/{database_id}/collections/{collection_id}/attributes/{key}:migrate` | `service_default` | `DatabasesService.ApplySchemaChanges` | `PUT /v1/databases/{database_id}/collections/{collection_id}/schema` | 多源合一（7→1） |
| 150 | `torchwood.server.v1.DatabasesService.RestoreAttribute` | `POST /v1/server/databases/{database_id}/collections/{collection_id}/attributes/{key}:restore` | `service_default` | `DatabasesService.ApplySchemaChanges` | `PUT /v1/databases/{database_id}/collections/{collection_id}/schema` | 多源合一（7→1） |
| 151 | `torchwood.server.v1.DatabasesService.RetireAttribute` | `POST /v1/server/databases/{database_id}/collections/{collection_id}/attributes/{key}:retire` | `service_default` | `DatabasesService.ApplySchemaChanges` | `PUT /v1/databases/{database_id}/collections/{collection_id}/schema` | 多源合一（7→1） |
| 152 | `torchwood.server.v1.DatabasesService.UpdateCollection` | `PATCH /v1/server/databases/{database_id}/collections/{collection_id}` | `service_default` | `DatabasesService.UpdateCollection` | `PATCH /v1/databases/{database_id}/collections/{collection_id}` | 平移去前缀 |
| 153 | `torchwood.server.v1.DatabasesService.UpdateDocument` | `PATCH /v1/server/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `service_default` | `DocumentsService.UpdateDocument` | `PATCH /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | 多源合一（2→1） |
| 154 | `torchwood.server.v1.DatabasesService.UpsertDocument` | `PUT /v1/server/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `service_default` | `DocumentsService.UpsertDocument` | `PUT /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | 多源合一（2→1） |
| 155 | `torchwood.server.v1.FunctionsService.CreateFunction` | `POST /v1/server/functions` | `service_default` | `FunctionsService.CreateFunction` | `POST /v1/functions` | 平移去前缀 |
| 156 | `torchwood.server.v1.FunctionsService.CreateFunctionTrigger` | `POST /v1/server/functions/{function_id}/triggers` | `service_default` | `FunctionsService.CreateFunctionTrigger` | `POST /v1/functions/{function_id}/triggers` | 平移去前缀 |
| 157 | `torchwood.server.v1.FunctionsService.DeleteFunction` | `DELETE /v1/server/functions/{function_id}` | `service_default` | `FunctionsService.DeleteFunction` | `DELETE /v1/functions/{function_id}` | 平移去前缀 |
| 158 | `torchwood.server.v1.FunctionsService.DeleteFunctionTrigger` | `DELETE /v1/server/functions/{function_id}/triggers/{trigger_id}` | `service_default` | `FunctionsService.DeleteFunctionTrigger` | `DELETE /v1/functions/{function_id}/triggers/{trigger_id}` | 平移去前缀 |
| 159 | `torchwood.server.v1.FunctionsService.GetFunction` | `GET /v1/server/functions/{function_id}` | `service_default` | `FunctionsService.GetFunction` | `GET /v1/functions/{function_id}` | 平移去前缀 |
| 160 | `torchwood.server.v1.FunctionsService.GetInvocation` | `GET /v1/server/functions/{function_id}/invocations/{invocation_id}` | `service_default` | `FunctionsService.GetInvocation` | `GET /v1/functions/{function_id}/invocations/{invocation_id}` | 平移去前缀 |
| 161 | `torchwood.server.v1.FunctionsService.InvokeFunction` | `POST /v1/server/functions/{function_id}:invoke` | `service_default` | `FunctionsService.InvokeFunction` | `POST /v1/functions/{function_id}:invoke` | 多源合一（2→1） |
| 162 | `torchwood.server.v1.FunctionsService.ListFunctionTriggers` | `GET /v1/server/functions/{function_id}/triggers` | `service_default` | `FunctionsService.ListFunctionTriggers` | `GET /v1/functions/{function_id}/triggers` | 平移去前缀 |
| 163 | `torchwood.server.v1.FunctionsService.ListFunctions` | `GET /v1/server/functions` | `service_default` | `FunctionsService.ListFunctions` | `GET /v1/functions` | 平移去前缀 |
| 164 | `torchwood.server.v1.FunctionsService.ListInvocations` | `GET /v1/server/functions/{function_id}/invocations` | `service_default` | `FunctionsService.ListInvocations` | `GET /v1/functions/{function_id}/invocations` | 平移去前缀 |
| 165 | `torchwood.server.v1.FunctionsService.RotateFunctionSecret` | `POST /v1/server/functions/{function_id}:rotate-secret` | `service_default` | `FunctionsService.RotateFunctionToken` | `POST /v1/functions/{function_id}:rotate-token` | 多源合一（2→1） |
| 166 | `torchwood.server.v1.FunctionsService.RotateFunctionTriggerToken` | `POST /v1/server/functions/{function_id}/triggers/{trigger_id}:rotate-token` | `service_default` | `FunctionsService.RotateFunctionToken` | `POST /v1/functions/{function_id}:rotate-token` | 多源合一（2→1） |
| 167 | `torchwood.server.v1.FunctionsService.SetFunctionScopes` | `PUT /v1/server/functions/{function_id}/scopes` | `service_default` | `FunctionsService.UpdateFunction` | `PATCH /v1/functions/{function_id}` | 多源合一（2→1） |
| 168 | `torchwood.server.v1.FunctionsService.UpdateFunction` | `PATCH /v1/server/functions/{function_id}` | `service_default` | `FunctionsService.UpdateFunction` | `PATCH /v1/functions/{function_id}` | 多源合一（2→1） |
| 169 | `torchwood.server.v1.GroupsService.CreateGroup` | `POST /v1/server/groups` | `service_default` | `GroupsService.CreateGroup` | `POST /v1/groups` | 多源合一（2→1） |
| 170 | `torchwood.server.v1.GroupsService.CreateMembership` | `POST /v1/server/groups/{group_id}/memberships` | `service_default` | `GroupsService.CreateMembership` | `POST /v1/groups/{group_id}/memberships` | 多源合一（2→1） |
| 171 | `torchwood.server.v1.GroupsService.DeleteGroup` | `DELETE /v1/server/groups/{id}` | `service_default` | `GroupsService.DeleteGroup` | `DELETE /v1/groups/{id}` | 多源合一（2→1） |
| 172 | `torchwood.server.v1.GroupsService.DeleteMembership` | `DELETE /v1/server/groups/{group_id}/memberships/{membership_id}` | `service_default` | `GroupsService.DeleteMembership` | `DELETE /v1/groups/{group_id}/memberships/{membership_id}` | 多源合一（2→1） |
| 173 | `torchwood.server.v1.GroupsService.GetGroup` | `GET /v1/server/groups/{id}` | `service_default` | `GroupsService.GetGroup` | `GET /v1/groups/{id}` | 多源合一（3→1） |
| 174 | `torchwood.server.v1.GroupsService.GetGroupPrefs` | `GET /v1/server/groups/{id}/prefs` | `service_default` | `GroupsService.GetGroup` | `GET /v1/groups/{id}` | 多源合一（3→1） |
| 175 | `torchwood.server.v1.GroupsService.GetMembership` | `GET /v1/server/groups/{group_id}/memberships/{membership_id}` | `service_default` | `GroupsService.GetMembership` | `GET /v1/groups/{group_id}/memberships/{membership_id}` | 平移去前缀 |
| 176 | `torchwood.server.v1.GroupsService.ListGroups` | `GET /v1/server/groups` | `service_default` | `GroupsService.ListGroups` | `GET /v1/groups` | 多源合一（2→1） |
| 177 | `torchwood.server.v1.GroupsService.ListMemberships` | `GET /v1/server/groups/{group_id}/memberships` | `service_default` | `GroupsService.ListMemberships` | `GET /v1/groups/{group_id}/memberships` | 多源合一（2→1） |
| 178 | `torchwood.server.v1.GroupsService.UpdateGroupPrefs` | `PUT /v1/server/groups/{id}/prefs` | `service_default` | `GroupsService.UpdateGroup` | `PATCH /v1/groups/{id}` | 契约重构/改名 |
| 179 | `torchwood.server.v1.GroupsService.UpdateMembership` | `PATCH /v1/server/groups/{group_id}/memberships/{membership_id}` | `service_default` | `GroupsService.UpdateMembership` | `PATCH /v1/groups/{group_id}/memberships/{membership_id}` | 多源合一（3→1） |
| 180 | `torchwood.server.v1.GroupsService.UpdateMembershipStatus` | `PATCH /v1/server/groups/{group_id}/memberships/{membership_id}/status` | `service_default` | `GroupsService.UpdateMembership` | `PATCH /v1/groups/{group_id}/memberships/{membership_id}` | 多源合一（3→1） |
| 181 | `torchwood.server.v1.HealthService.Check` | `GET /v1/health` | `anonymous` | `HealthService.Check` | `GET /v1/health` | 平移去前缀 |
| 182 | `torchwood.server.v1.HealthService.GetVersion` | `GET /v1/server/health/version` | `anonymous` | `HealthService.GetVersion` | `GET /v1/health/version` | 平移去前缀 |
| 183 | `torchwood.server.v1.LeaderboardsService.CreateLeaderboardBoard` | `POST /v1/server/leaderboards/boards` | `service_default` | `LeaderboardsService.CreateBoard` | `POST /v1/leaderboards/boards` | 多源合一（2→1） |
| 184 | `torchwood.server.v1.LeaderboardsService.GetLeaderboardBoard` | `GET /v1/server/leaderboards/boards/{board_id}` | `service_default` | `LeaderboardsService.GetBoard` | `GET /v1/leaderboards/boards/{board_id}` | 多源合一（2→1） |
| 185 | `torchwood.server.v1.LeaderboardsService.GetLeaderboardEntry` | `GET /v1/server/leaderboards/{board_id}/entries/{subject_id}` | `service_default` | `LeaderboardsService.GetEntry` | `GET /v1/leaderboards/boards/{board_id}/entries/{subject_id}` | 多源合一（3→1） |
| 186 | `torchwood.server.v1.LeaderboardsService.GetLeaderboardSettlement` | `GET /v1/server/leaderboards/{board_id}/settlements/{period}` | `service_default` | `LeaderboardsService.GetSettlement` | `GET /v1/leaderboards/boards/{board_id}/settlements/{period}` | 多源合一（2→1） |
| 187 | `torchwood.server.v1.LeaderboardsService.ListLeaderboardBoardPeriods` | `GET /v1/server/leaderboards/boards/{board_id}/periods` | `service_default` | `LeaderboardsService.ListPeriods` | `GET /v1/leaderboards/boards/{board_id}/periods` | 多源合一（2→1） |
| 188 | `torchwood.server.v1.LeaderboardsService.ListLeaderboardBoards` | `GET /v1/server/leaderboards/boards` | `service_default` | `LeaderboardsService.ListBoards` | `GET /v1/leaderboards/boards` | 多源合一（2→1） |
| 189 | `torchwood.server.v1.LeaderboardsService.ListLeaderboardSettlements` | `GET /v1/server/leaderboards/{board_id}/settlements` | `service_default` | `LeaderboardsService.ListSettlements` | `GET /v1/leaderboards/boards/{board_id}/settlements` | 多源合一（2→1） |
| 190 | `torchwood.server.v1.LeaderboardsService.ListLeaderboardTop` | `GET /v1/server/leaderboards/{board_id}/top` | `service_default` | `LeaderboardsService.ListTop` | `GET /v1/leaderboards/boards/{board_id}/top` | 多源合一（3→1） |
| 191 | `torchwood.server.v1.LeaderboardsService.SubmitLeaderboardScore` | `POST /v1/server/leaderboards/{board_id}:submit` | `service_default` | `LeaderboardsService.SubmitScore` | `POST /v1/leaderboards/boards/{board_id}:submit` | 多源合一（2→1） |
| 192 | `torchwood.server.v1.LeaderboardsService.UpdateLeaderboardBoard` | `PATCH /v1/server/leaderboards/boards/{board_id}` | `service_default` | `LeaderboardsService.UpdateBoard` | `PATCH /v1/leaderboards/boards/{board_id}` | 多源合一（2→1） |
| 193 | `torchwood.server.v1.OAuthProvidersService.DeleteOAuthProvider` | `DELETE /v1/server/oauth-providers/{provider}` | `service_default` | `OAuthProvidersService.DeleteOAuthProvider` | `DELETE /v1/oauth-providers/{provider}` | 平移去前缀 |
| 194 | `torchwood.server.v1.OAuthProvidersService.ListOAuthProviders` | `GET /v1/server/oauth-providers` | `service_default` | `OAuthProvidersService.ListOAuthProviders` | `GET /v1/oauth-providers` | 平移去前缀 |
| 195 | `torchwood.server.v1.OAuthProvidersService.UpsertOAuthProvider` | `PUT /v1/server/oauth-providers/{provider}` | `service_default` | `OAuthProvidersService.UpsertOAuthProvider` | `PUT /v1/oauth-providers/{provider}` | 平移去前缀 |
| 196 | `torchwood.server.v1.OutboxService.ListDeadLetters` | `GET /v1/server/outbox/dead-letters` | `service_default` | `OutboxService.ListDeadLetters` | `GET /v1/outbox/dead-letters` | 平移去前缀 |
| 197 | `torchwood.server.v1.OutboxService.ReplayDeadLetter` | `POST /v1/server/outbox/dead-letters/{event_id}:replay` | `service_default` | `OutboxService.ReplayDeadLetter` | `POST /v1/outbox/dead-letters/{event_id}:replay` | 平移去前缀 |
| 198 | `torchwood.server.v1.PaymentsService.GetOrder` | `GET /v1/server/payments/orders/{order_id}` | `service_default` | `PaymentsService.GetOrder` | `GET /v1/payments/orders/{order_id}` | 多源合一（2→1） |
| 199 | `torchwood.server.v1.PaymentsService.ListOrders` | `GET /v1/server/payments/orders` | `service_default` | `PaymentsService.ListOrders` | `GET /v1/payments/orders` | 多源合一（2→1） |
| 200 | `torchwood.server.v1.PaymentsService.ManualFulfill` | `POST /v1/server/payments/orders/{order_id}:fulfill` | `service_default` | `PaymentsService.ManualFulfill` | `POST /v1/payments/orders/{order_id}:fulfill` | 平移去前缀 |
| 201 | `torchwood.server.v1.PaymentsService.Refund` | `POST /v1/server/payments/orders/{order_id}:refund` | `service_default` | `PaymentsService.RefundOrder` | `POST /v1/payments/orders/{order_id}:refund` | 契约重构/改名 |
| 202 | `torchwood.server.v1.ProjectsService.CreateInviteCode` | `POST /v1/server/projects/{project_id}/invite-codes` | `service_default` | `ProjectsService.CreateInviteCode` | `POST /v1/projects/{project_id}/invite-codes` | 平移去前缀 |
| 203 | `torchwood.server.v1.ProjectsService.CreateProject` | `POST /v1/server/projects` | `service_default` | `ProjectsService.CreateProject` | `POST /v1/projects` | 平移去前缀 |
| 204 | `torchwood.server.v1.ProjectsService.DeleteInviteCode` | `DELETE /v1/server/projects/{project_id}/invite-codes/{id}` | `service_default` | `ProjectsService.DeleteInviteCode` | `DELETE /v1/projects/{project_id}/invite-codes/{id}` | 平移去前缀 |
| 205 | `torchwood.server.v1.ProjectsService.DeleteProject` | `DELETE /v1/server/projects/{id}` | `service_default` | `ProjectsService.DeleteProject` | `DELETE /v1/projects/{id}` | 平移去前缀 |
| 206 | `torchwood.server.v1.ProjectsService.GetProject` | `GET /v1/server/projects/{id}` | `service_default` | `ProjectsService.GetProject` | `GET /v1/projects/{id}` | 平移去前缀 |
| 207 | `torchwood.server.v1.ProjectsService.ListInviteCodes` | `GET /v1/server/projects/{project_id}/invite-codes` | `service_default` | `ProjectsService.ListInviteCodes` | `GET /v1/projects/{project_id}/invite-codes` | 平移去前缀 |
| 208 | `torchwood.server.v1.ProjectsService.ListProjects` | `GET /v1/server/projects` | `service_default` | `ProjectsService.ListProjects` | `GET /v1/projects` | 平移去前缀 |
| 209 | `torchwood.server.v1.ProjectsService.UpdateOAuthRedirectAllowlist` | `PUT /v1/server/projects/{project_id}/oauth-redirect-allowlist` | `service_default` | `ProjectsService.UpdateProject` | `PATCH /v1/projects/{id}` | 多源合一（2→1） |
| 210 | `torchwood.server.v1.ProjectsService.UpdateProject` | `PATCH /v1/server/projects/{id}` | `service_default` | `ProjectsService.UpdateProject` | `PATCH /v1/projects/{id}` | 多源合一（2→1） |
| 211 | `torchwood.server.v1.RunbookService.DeleteRunbookStep` | `DELETE /v1/server/runbooks/{runbook}/steps/{version}` | `service_default` | `RunbookService.DeleteRunbookStep` | `DELETE /v1/runbooks/{runbook}/steps/{version}` | 平移去前缀 |
| 212 | `torchwood.server.v1.RunbookService.GetRunbookState` | `GET /v1/server/runbooks/{runbook}/steps` | `service_default` | `RunbookService.GetRunbookState` | `GET /v1/runbooks/{runbook}/steps` | 平移去前缀 |
| 213 | `torchwood.server.v1.RunbookService.RecordRunbookStep` | `POST /v1/server/runbooks/{runbook}/steps` | `service_default` | `RunbookService.RecordRunbookStep` | `POST /v1/runbooks/{runbook}/steps` | 平移去前缀 |
| 214 | `torchwood.server.v1.RuntimeVarsService.CreateRuntimeVar` | `POST /v1/server/runtime-var-sets/{var_set_id}/vars` | `service_default` | `RuntimeVariablesService.PublishRuntimeVariableSet` | `POST /v1/runtime-variable-sets/{runtime_variable_set_id}:publish` | 多源合一（3→1） |
| 215 | `torchwood.server.v1.RuntimeVarsService.CreateVarSet` | `POST /v1/server/runtime-var-sets` | `service_default` | `RuntimeVariablesService.UpsertRuntimeVariableSet` | `PUT /v1/runtime-variable-sets/{runtime_variable_set_id}` | 多源合一（2→1） |
| 216 | `torchwood.server.v1.RuntimeVarsService.DeleteRuntimeVar` | `DELETE /v1/server/runtime-var-sets/{var_set_id}/vars/{key}` | `service_default` | `RuntimeVariablesService.PublishRuntimeVariableSet` | `POST /v1/runtime-variable-sets/{runtime_variable_set_id}:publish` | 多源合一（3→1） |
| 217 | `torchwood.server.v1.RuntimeVarsService.DeleteVarSet` | `DELETE /v1/server/runtime-var-sets/{var_set_id}` | `service_default` | `RuntimeVariablesService.DeleteRuntimeVariableSet` | `DELETE /v1/runtime-variable-sets/{runtime_variable_set_id}` | 契约重构/改名 |
| 218 | `torchwood.server.v1.RuntimeVarsService.GetRuntimeVar` | `GET /v1/server/runtime-var-sets/{var_set_id}/vars/{key}` | `service_default` | `RuntimeVariablesService.GetRuntimeVariableSet` | `GET /v1/runtime-variable-sets/{runtime_variable_set_id}` | 多源合一（4→1） |
| 219 | `torchwood.server.v1.RuntimeVarsService.GetRuntimeVarVersion` | `GET /v1/server/runtime-var-sets/{var_set_id}/versions/{revision}` | `service_default` | `RuntimeVariablesService.GetRuntimeVariableSet` | `GET /v1/runtime-variable-sets/{runtime_variable_set_id}` | 多源合一（4→1） |
| 220 | `torchwood.server.v1.RuntimeVarsService.GetVarSet` | `GET /v1/server/runtime-var-sets/{var_set_id}` | `service_default` | `RuntimeVariablesService.GetRuntimeVariableSet` | `GET /v1/runtime-variable-sets/{runtime_variable_set_id}` | 多源合一（4→1） |
| 221 | `torchwood.server.v1.RuntimeVarsService.ListRuntimeVarVersions` | `GET /v1/server/runtime-var-sets/{var_set_id}/versions` | `service_default` | `RuntimeVariablesService.ListRuntimeVariableSetVersions` | `GET /v1/runtime-variable-sets/{runtime_variable_set_id}/versions` | 契约重构/改名 |
| 222 | `torchwood.server.v1.RuntimeVarsService.ListRuntimeVars` | `GET /v1/server/runtime-var-sets/{var_set_id}/vars` | `service_default` | `RuntimeVariablesService.GetRuntimeVariableSet` | `GET /v1/runtime-variable-sets/{runtime_variable_set_id}` | 多源合一（4→1） |
| 223 | `torchwood.server.v1.RuntimeVarsService.ListVarSets` | `GET /v1/server/runtime-var-sets` | `service_default` | `RuntimeVariablesService.ListRuntimeVariableSets` | `GET /v1/runtime-variable-sets` | 契约重构/改名 |
| 224 | `torchwood.server.v1.RuntimeVarsService.RollbackRuntimeVar` | `POST /v1/server/runtime-var-sets/{var_set_id}/versions:rollback` | `service_default` | `RuntimeVariablesService.RollbackRuntimeVariableSet` | `POST /v1/runtime-variable-sets/{runtime_variable_set_id}:rollback` | 契约重构/改名 |
| 225 | `torchwood.server.v1.RuntimeVarsService.UpdateRuntimeVar` | `PATCH /v1/server/runtime-var-sets/{var_set_id}/vars/{key}` | `service_default` | `RuntimeVariablesService.PublishRuntimeVariableSet` | `POST /v1/runtime-variable-sets/{runtime_variable_set_id}:publish` | 多源合一（3→1） |
| 226 | `torchwood.server.v1.RuntimeVarsService.UpdateVarSet` | `PATCH /v1/server/runtime-var-sets/{var_set_id}` | `service_default` | `RuntimeVariablesService.UpsertRuntimeVariableSet` | `PUT /v1/runtime-variable-sets/{runtime_variable_set_id}` | 多源合一（2→1） |
| 227 | `torchwood.server.v1.StorageService.CreateBucket` | `POST /v1/server/storage/buckets` | `service_default` | `StorageService.CreateBucket` | `POST /v1/storage/buckets` | 平移去前缀 |
| 228 | `torchwood.server.v1.StorageService.CreateFile` | `POST /v1/server/storage/buckets/{bucket_id}/files` | `service_default` | `StorageService.CreateFile` | `POST /v1/storage/files` | 契约重构/改名 |
| 229 | `torchwood.server.v1.StorageService.CreateFileToken` | `POST /v1/server/storage/buckets/{bucket_id}/files/{file_id}/tokens` | `service_default` | `StorageService.CreateFileToken` | `POST /v1/storage/buckets/{bucket_id}/files/{file_id}/tokens` | 平移去前缀 |
| 230 | `torchwood.server.v1.StorageService.DeleteBucket` | `DELETE /v1/server/storage/buckets/{id}` | `service_default` | `StorageService.DeleteBucket` | `DELETE /v1/storage/buckets/{id}` | 平移去前缀 |
| 231 | `torchwood.server.v1.StorageService.DeleteFile` | `DELETE /v1/server/storage/buckets/{bucket_id}/files/{file_id}` | `service_default` | `StorageService.DeleteFile` | `DELETE /v1/storage/buckets/{bucket_id}/files/{file_id}` | 平移去前缀 |
| 232 | `torchwood.server.v1.StorageService.GetBucket` | `GET /v1/server/storage/buckets/{id}` | `service_default` | `StorageService.GetBucket` | `GET /v1/storage/buckets/{id}` | 平移去前缀 |
| 233 | `torchwood.server.v1.StorageService.GetFile` | `GET /v1/server/storage/buckets/{bucket_id}/files/{file_id}` | `service_default` | `StorageService.GetFile` | `GET /v1/storage/buckets/{bucket_id}/files/{file_id}` | 平移去前缀 |
| 234 | `torchwood.server.v1.StorageService.GetStorageUsage` | `GET /v1/server/storage/usage` | `service_default` | `StorageService.GetStorageUsage` | `GET /v1/storage/usage` | 平移去前缀 |
| 235 | `torchwood.server.v1.StorageService.ListBuckets` | `GET /v1/server/storage/buckets` | `service_default` | `StorageService.ListBuckets` | `GET /v1/storage/buckets` | 平移去前缀 |
| 236 | `torchwood.server.v1.StorageService.ListFiles` | `GET /v1/server/storage/buckets/{bucket_id}/files` | `service_default` | `StorageService.ListFiles` | `GET /v1/storage/buckets/{bucket_id}/files` | 平移去前缀 |
| 237 | `torchwood.server.v1.StorageService.UpdateBucket` | `PATCH /v1/server/storage/buckets/{id}` | `service_default` | `StorageService.UpdateBucket` | `PATCH /v1/storage/buckets/{id}` | 平移去前缀 |
| 238 | `torchwood.server.v1.StorageService.UpdateFile` | `PATCH /v1/server/storage/buckets/{bucket_id}/files/{file_id}` | `service_default` | `StorageService.UpdateFile` | `PATCH /v1/storage/buckets/{bucket_id}/files/{file_id}` | 平移去前缀 |
| 239 | `torchwood.server.v1.SubscriptionsService.CancelSubscription` | `POST /v1/server/subscriptions/{subscription_id}:cancel` | `service_default` | `SubscriptionsService.CancelSubscription` | `POST /v1/subscriptions/{subscription_id}:cancel` | 多源合一（3→1） |
| 240 | `torchwood.server.v1.SubscriptionsService.CreatePlan` | `POST /v1/server/subscriptions/plans` | `service_default` | `SubscriptionsService.CreatePlan` | `POST /v1/subscription-plans` | 契约重构/改名 |
| 241 | `torchwood.server.v1.SubscriptionsService.DeletePlan` | `DELETE /v1/server/subscriptions/plans/{plan_id}` | `service_default` | `SubscriptionsService.DeletePlan` | `DELETE /v1/subscription-plans/{plan_id}` | 契约重构/改名 |
| 242 | `torchwood.server.v1.SubscriptionsService.ExpireSubscription` | `POST /v1/server/subscriptions/{subscription_id}:expire` | `service_default` | `SubscriptionsService.CancelSubscription` | `POST /v1/subscriptions/{subscription_id}:cancel` | 多源合一（3→1） |
| 243 | `torchwood.server.v1.SubscriptionsService.GetPlan` | `GET /v1/server/subscriptions/plans/{plan_id}` | `service_default` | `SubscriptionsService.GetPlan` | `GET /v1/subscription-plans/{plan_id}` | 契约重构/改名 |
| 244 | `torchwood.server.v1.SubscriptionsService.GetSubscription` | `GET /v1/server/subscriptions/{subscription_id}` | `service_default` | `SubscriptionsService.GetSubscription` | `GET /v1/subscriptions/{subscription_id}` | 多源合一（2→1） |
| 245 | `torchwood.server.v1.SubscriptionsService.ListPlans` | `GET /v1/server/subscriptions/plans` | `service_default` | `SubscriptionsService.ListPlans` | `GET /v1/subscription-plans` | 多源合一（2→1） |
| 246 | `torchwood.server.v1.SubscriptionsService.ListSubscriptions` | `GET /v1/server/subscriptions` | `service_default` | `SubscriptionsService.ListSubscriptions` | `GET /v1/subscriptions` | 平移去前缀 |
| 247 | `torchwood.server.v1.SubscriptionsService.UpdatePlan` | `PATCH /v1/server/subscriptions/plans/{plan_id}` | `service_default` | `SubscriptionsService.UpdatePlan` | `PATCH /v1/subscription-plans/{plan_id}` | 契约重构/改名 |
| 248 | `torchwood.server.v1.UsersService.CreateUser` | `POST /v1/server/users` | `service_default` | `UsersService.CreateUser` | `POST /v1/users` | 平移去前缀 |
| 249 | `torchwood.server.v1.UsersService.CreateUserToken` | `POST /v1/server/users/{id}/tokens` | `service_default` | `UsersService.CreateUserToken` | `POST /v1/users/{id}/tokens` | 平移去前缀 |
| 250 | `torchwood.server.v1.UsersService.DeleteUser` | `DELETE /v1/server/users/{id}` | `service_default` | `UsersService.DeleteUser` | `DELETE /v1/users/{id}` | 多源合一（2→1） |
| 251 | `torchwood.server.v1.UsersService.DeleteUserSession` | `DELETE /v1/server/users/{id}/sessions/{session_id}` | `service_default` | `UsersService.DeleteSessions` | `POST /v1/users/{id}/sessions:delete` | 多源合一（3→1） |
| 252 | `torchwood.server.v1.UsersService.GetUser` | `GET /v1/server/users/{id}` | `service_default` | `UsersService.GetUser` | `GET /v1/users/{id}` | 多源合一（3→1） |
| 253 | `torchwood.server.v1.UsersService.ListUserSessions` | `GET /v1/server/users/{id}/sessions` | `service_default` | `UsersService.ListSessions` | `GET /v1/users/{id}/sessions` | 多源合一（2→1） |
| 254 | `torchwood.server.v1.UsersService.ListUsers` | `GET /v1/server/users` | `service_default` | `UsersService.ListUsers` | `GET /v1/users` | 平移去前缀 |
| 255 | `torchwood.server.v1.UsersService.UpdateUser` | `PATCH /v1/server/users/{id}` | `service_default` | `UsersService.UpdateUser` | `PATCH /v1/users/{id}` | 多源合一（3→1） |
| 256 | `torchwood.server.v1.UsersService.UpdateUserPassword` | `PATCH /v1/server/users/{id}/password` | `service_default` | `UsersService.UpdateUserPassword` | `PUT /v1/users/{id}/password` | 契约重构/改名 |
| 257 | `torchwood.server.v1.WebhooksService.CreateWebhook` | `POST /v1/server/webhooks` | `service_default` | `WebhooksService.CreateWebhook` | `POST /v1/webhooks` | 平移去前缀 |
| 258 | `torchwood.server.v1.WebhooksService.DeleteWebhook` | `DELETE /v1/server/webhooks/{webhook_id}` | `service_default` | `WebhooksService.DeleteWebhook` | `DELETE /v1/webhooks/{webhook_id}` | 平移去前缀 |
| 259 | `torchwood.server.v1.WebhooksService.GetDelivery` | `GET /v1/server/webhooks/{webhook_id}/deliveries/{delivery_id}` | `service_default` | `WebhooksService.ListDeliveries` | `GET /v1/webhooks/{webhook_id}/deliveries` | 多源合一（2→1） |
| 260 | `torchwood.server.v1.WebhooksService.GetWebhook` | `GET /v1/server/webhooks/{webhook_id}` | `service_default` | `WebhooksService.GetWebhook` | `GET /v1/webhooks/{webhook_id}` | 平移去前缀 |
| 261 | `torchwood.server.v1.WebhooksService.ListDeliveries` | `GET /v1/server/webhooks/{webhook_id}/deliveries` | `service_default` | `WebhooksService.ListDeliveries` | `GET /v1/webhooks/{webhook_id}/deliveries` | 多源合一（2→1） |
| 262 | `torchwood.server.v1.WebhooksService.ListWebhooks` | `GET /v1/server/webhooks` | `service_default` | `WebhooksService.ListWebhooks` | `GET /v1/webhooks` | 平移去前缀 |
| 263 | `torchwood.server.v1.WebhooksService.RedeliverDelivery` | `POST /v1/server/webhooks/{webhook_id}/deliveries/{delivery_id}:redeliver` | `service_default` | `WebhooksService.RedeliverDelivery` | `POST /v1/webhooks/{webhook_id}/deliveries/{delivery_id}:redeliver` | 平移去前缀 |
| 264 | `torchwood.server.v1.WebhooksService.RotateWebhookSecret` | `POST /v1/server/webhooks/{webhook_id}:rotate-secret` | `service_default` | `WebhooksService.RotateWebhookSecret` | `POST /v1/webhooks/{webhook_id}:rotateSecret` | 契约重构/改名 |
| 265 | `torchwood.server.v1.WebhooksService.UpdateWebhook` | `PATCH /v1/server/webhooks/{webhook_id}` | `service_default` | `WebhooksService.UpdateWebhook` | `PATCH /v1/webhooks/{webhook_id}` | 平移去前缀 |

## 附录 C：显式字段更名、路径参数绑定与新增目标字段清单

`google.api.http` 要求路径 `{param}` 必须与目标 Request 字段名完全一致。本文所有 175 条路径的参数绑定已通过脚本对照源 Request 字段与下表显式声明的目标字段校验（0 个未绑定参数）。

### C.1 目标 Request 显式声明的字段（源对应请求中不存在该字段名）

| 目标 RPC | 目标 Request 字段声明 | 来源与原因 |
|---|---|---|
| `AuthService.StartChallenge` 各分支子消息 | `email` / `phone` / `provider` / `success` / `failure` / `url` 等 | 原字段位于各源 Request，现平移至对应 `oneof` 分支子消息中，字段名不变 |
| `AuthService.CompleteChallenge` | `payload` 内 `user_id`/`secret`/`password`/`provider`/`code`/`state` | 原字段平移至各 `oneof` 分支子消息中（路径不带参数，字段全在 body） |
| `UsersService.ListUserLogs` | `string id = ...` | 源 `ListLogsRequest` 无 ID 字段（仅本人分页参数）；为统一路径 `/v1/users/{id}/logs` 显式新增 `id`（支持 `"me"` 或本人/目标 UUID） |
| `AdminsService.GetAdmin` | `string id = ...` | 源 `GetCurrentAdminRequest` 为空消息 `{}`；为统一路径 `/v1/console/admins/{id}` 显式新增 `id`（支持 `"me"`） |
| `RuntimeVariablesService` 全部相关 Request | `string runtime_variable_set_id = ...` | 原字段为 `var_set_id`，按全称规范统一更名（路径参数同步为 `{runtime_variable_set_id}`） |

### C.2 响应与消息字段更名对照

| 对象 | 源字段 / 消息名 | 目标字段 / 消息名 | 备注 |
|---|---|---|---|
| 用户消息类型 | client `Account`（server 已有 `User` 视图） | 统一 `User` | `CreateSessionResponse` 内字段名 `user`（源 `SignInResponse.account`） |
| `ListUserLogs` / `Me` / `GetPrefs` | 独立 `Account` 响应 / 独立 prefs 响应 | `GetUser` 返回 `User`（含 `prefs`） | SDK facade 层可将 `User.prefs` 包装为旧 `GetPrefs` 返回值形状 |
| `ListAssets` 返回 | 源 `ListMyAssets`/`ListUserAssets`/`ListDefAssets` 响应 | 统一 `ListAssetsResponse`（复用同一 `AssetHolding` 列表 + `meta`） | 保证三种过滤视图同一结构 |
| `CountDocuments` | `CountDocumentsResponse{count/total}` | `ListDocuments(count_only=true)` 的 `meta.total_count` | SDK `countDocuments` facade 可包装返回数值，保持调用体验 |
| `ListDeliveries` 单查 | `GetDelivery` 响应 | `ListDeliveries` 带 `delivery_id` 时返回 `ListDeliveriesResponse`（`deliveries` 数组仅 1 条） | 避免一个 RPC 两种响应类型；调用方取 `[0]`，由 SDK facade 包装为单对象返回 |

> **关于 `ListDeliveries` 与 `GetDelivery` 合并返回形状的说明**：为保持 proto 单方法单响应类型的强类型清晰性，上表默认 `ListDeliveries` 统一返回列表响应（用 `delivery_id` 过滤时列表长度为 0 或 1），由 SDK 提供 `getDelivery()` 薄包装取第一条（空则抛 NotFound 语义——若源 `GetDelivery` 不存在时返回 NotFound 而非空列表，则 handler 在 `delivery_id` 指定且 0 条时返回 `NotFound`，保持与源完全一致的错误语义）。如果你更希望保留独立 `GetDelivery` RPC（返回 `GetDeliveryResponse`），也可以将 `WebhooksService` 恢复为 9 个 RPC（总矩阵变为 176，其余不变）——此选项已列为 §9 拍板项 **Q-13**（默认按 A 执行：175 RPC 不变，`delivery_id` 无匹配返回 `NotFound`）。

## 附录 D：URL 发生变化的 69 个目标 RPC 对照表

175 个目标 RPC 中，其余 **106 个**的 URL 仅去掉源 `/server` 前缀（URL 结构不变），不在下表重复列出。下表列出全部 **69 个** URL 发生结构调整的目标 RPC 及其原始源 URL 对照，供集中评审 URL 变更：

| 目标 RPC | 新 HTTP（统一路径） | 源 HTTP（原始声明） | 变更原因 |
|---|---|---|---|
| `AuthService.SignUp` | `POST /v1/auth/sign-up` | `POST /v1/account/sign-up` | 路径更名/结构调整 |
| `AuthService.CreateSession` | `POST /v1/auth/sessions` | `POST /v1/account/sign-in`<br>`POST /v1/account/sessions/email-otp/verify`<br>`POST /v1/account/sessions/phone-otp/verify`<br>`POST /v1/account/sessions/oauth2/{provider}/token`<br>`PUT /v1/account/sessions/magic-url`<br>`POST /v1/account/sessions/wechat/miniprogram`<br>`POST /v1/account/sessions/anonymous`<br>`POST /v1/account/mfa/challenge` | 8 个源 RPC 合一为 CreateSession 登录消费入口（OAuth 跳转发起移至 StartChallenge） |
| `AuthService.RefreshToken` | `POST /v1/auth/token:refresh` | `POST /v1/account/refresh` | 路径更名/结构调整 |
| `AuthService.SignOut` | `POST /v1/auth/sign-out` | `POST /v1/account/sign-out` | 路径更名/结构调整 |
| `AuthService.VerifyToken` | `POST /v1/auth/tokens:verify` | `POST /v1/server/auth/tokens:verify`<br>`GET /v1/server/api-keys/whoami` | 多源合并，统一 URL 前缀/嵌套结构 |
| `AuthService.StartChallenge` | `POST /v1/auth/challenges` | `POST /v1/account/sessions/email-otp`<br>`POST /v1/account/sessions/phone-otp`<br>`POST /v1/account/sessions/magic-url`<br>`POST /v1/account/verification`<br>`POST /v1/account/recovery`<br>`GET /v1/account/sessions/oauth2/{provider}`<br>`GET /v1/account/sessions/oauth2/{provider}/link` | 7 个发起类源 RPC 合一（含两个返回 redirect_url 的 OAuth 发起）；短期凭证继续存 Redis（TTL） |
| `AuthService.CompleteChallenge` | `POST /v1/auth/challenges:complete` | `PUT /v1/account/verification`<br>`PUT /v1/account/recovery`<br>`PUT /v1/account/email-change`<br>`POST /v1/account/sessions/oauth2/{provider}/link/token` | 路径不带参数，凭证全在 body oneof 中；4 个确认/消费源 RPC 合一 |
| `AuthService.CreateJWT` | `POST /v1/auth/jwt` | `POST /v1/account/jwt` | 路径更名/结构调整 |
| `AuthService.ListFactors` | `GET /v1/auth/factors` | `GET /v1/account/mfa` | 路径更名/结构调整 |
| `AuthService.CreateFactor` | `POST /v1/auth/factors` | `POST /v1/account/mfa/totp` | 更名自 CreateTOTPFactor，请求泛化 type 字段（当前仍只支持 TOTP） |
| `AuthService.VerifyFactor` | `POST /v1/auth/factors/{factor_id}:verify` | `PUT /v1/account/mfa/totp` | 路径更名/结构调整 |
| `AuthService.DeleteFactor` | `DELETE /v1/auth/factors/{factor_id}` | `DELETE /v1/account/mfa/{factor_id}` | 路径更名/结构调整 |
| `UsersService.GetUser` | `GET /v1/users/{id}` | `GET /v1/server/users/{id}`<br>`GET /v1/account/me`<br>`GET /v1/account/prefs` | GetPrefs 由 User.prefs 字段承接 |
| `UsersService.UpdateUser` | `PATCH /v1/users/{id}` | `PATCH /v1/server/users/{id}`<br>`PATCH /v1/account`<br>`PUT /v1/account/prefs` | 多源合并，统一 URL 前缀/嵌套结构 |
| `UsersService.DeleteUser` | `DELETE /v1/users/{id}` | `DELETE /v1/server/users/{id}`<br>`DELETE /v1/account` | 多源合并，统一 URL 前缀/嵌套结构 |
| `UsersService.UpdateUserPassword` | `PUT /v1/users/{id}/password` | `PATCH /v1/server/users/{id}/password` | 路径更名/结构调整 |
| `UsersService.ListSessions` | `GET /v1/users/{id}/sessions` | `GET /v1/server/users/{id}/sessions`<br>`GET /v1/account/sessions` | 多源合并，统一 URL 前缀/嵌套结构 |
| `UsersService.DeleteSessions` | `POST /v1/users/{id}/sessions:delete` | `DELETE /v1/account/sessions/{session_id}`<br>`DELETE /v1/account/sessions`<br>`DELETE /v1/server/users/{id}/sessions/{session_id}` | 三个删除会话入口合一；用 POST :delete 避免 DELETE 携带复杂 body 的网关兼容问题 |
| `UsersService.ListUserLogs` | `GET /v1/users/{id}/logs` | `GET /v1/account/logs` | 路径更名/结构调整 |
| `AdminsService.GetAdmin` | `GET /v1/console/admins/{id}` | `GET /v1/console/admins/me` | 不再单独注册 /admins/me 静态路由，由参数模板承接 |
| `AdminsService.UpdateAdmin` | `PATCH /v1/console/admins/{id}` | `PATCH /v1/console/admins/{id}`<br>`PATCH /v1/console/admins/me` | 多源合并，统一 URL 前缀/嵌套结构 |
| `ProjectsService.UpdateProject` | `PATCH /v1/projects/{id}` | `PATCH /v1/server/projects/{id}`<br>`PUT /v1/server/projects/{project_id}/oauth-redirect-allowlist` | 多源合并，统一 URL 前缀/嵌套结构 |
| `DatabasesService.ApplySchemaChanges` | `PUT /v1/databases/{database_id}/collections/{collection_id}/schema` | `POST /v1/server/databases/{database_id}/collections/{collection_id}/attributes`<br>`DELETE /v1/server/databases/{database_id}/collections/{collection_id}/attributes/{key}`<br>`POST /v1/server/databases/{database_id}/collections/{collection_id}/attributes/{key}:restore`<br>`POST /v1/server/databases/{database_id}/collections/{collection_id}/attributes/{key}:retire`<br>`POST /v1/server/databases/{database_id}/collections/{collection_id}/attributes/{key}:migrate`<br>`POST /v1/server/databases/{database_id}/collections/{collection_id}/indexes`<br>`DELETE /v1/server/databases/{database_id}/collections/{collection_id}/indexes/{index_id}` | 7 个属性/索引演进 RPC 合一；SchemaChange.oneof 含 7 个强类型分支 |
| `DocumentsService.ListDocuments` | `GET /v1/databases/{database_id}/collections/{collection_id}/documents` | `GET /v1/databases/{database_id}/collections/{collection_id}/documents`<br>`GET /v1/server/databases/{database_id}/collections/{collection_id}/documents`<br>`GET /v1/databases/{database_id}/collections/{collection_id}/documents:count`<br>`GET /v1/server/databases/{database_id}/collections/{collection_id}/documents:count` | CountDocuments 由显式 count_only=true 承接（默认不额外跑 count） |
| `DocumentsService.BulkWriteDocuments` | `POST /v1/databases/{database_id}/collections/{collection_id}/documents:bulkWrite` | `PATCH /v1/server/databases/{database_id}/collections/{collection_id}/documents:bulkUpdate`<br>`POST /v1/server/databases/{database_id}/collections/{collection_id}/documents:bulkDelete` | 多源合并，统一 URL 前缀/嵌套结构 |
| `StorageService.CreateFile` | `POST /v1/storage/files` | `POST /v1/server/storage/buckets/{bucket_id}/files` | 改扁平路径避免与裸 HTTP multipart 上传 POST .../buckets/{id}/files 撞路由（bytes data 内联上传能力保留） |
| `FunctionsService.UpdateFunction` | `PATCH /v1/functions/{function_id}` | `PATCH /v1/server/functions/{function_id}`<br>`PUT /v1/server/functions/{function_id}/scopes` | 多源合并，统一 URL 前缀/嵌套结构 |
| `FunctionsService.RotateFunctionToken` | `POST /v1/functions/{function_id}:rotate-token` | `POST /v1/server/functions/{function_id}:rotate-secret`<br>`POST /v1/server/functions/{function_id}/triggers/{trigger_id}:rotate-token` | 两个轮换入口合一 |
| `GroupsService.GetGroup` | `GET /v1/groups/{id}` | `GET /v1/groups/{id}`<br>`GET /v1/server/groups/{id}`<br>`GET /v1/server/groups/{id}/prefs` | GetGroupPrefs 由 Group 内 prefs 字段承接 |
| `GroupsService.UpdateGroup` | `PATCH /v1/groups/{id}` | `PUT /v1/server/groups/{id}/prefs` | 【能力补齐】吸收 UpdateGroupPrefs，并开放 optional name 更新（源 proto 未提供改组名入口） |
| `GroupsService.UpdateMembership` | `PATCH /v1/groups/{group_id}/memberships/{membership_id}` | `PATCH /v1/server/groups/{group_id}/memberships/{membership_id}`<br>`PATCH /v1/server/groups/{group_id}/memberships/{membership_id}/status`<br>`PATCH /v1/groups/{group_id}/memberships/{membership_id}/status` | 多源合并，统一 URL 前缀/嵌套结构 |
| `LeaderboardsService.CreateBoard` | `POST /v1/leaderboards/boards` | `POST /v1/console/leaderboards/boards`<br>`POST /v1/server/leaderboards/boards` | 多源合并，统一 URL 前缀/嵌套结构 |
| `LeaderboardsService.ListBoards` | `GET /v1/leaderboards/boards` | `GET /v1/console/leaderboards/boards`<br>`GET /v1/server/leaderboards/boards` | 多源合并，统一 URL 前缀/嵌套结构 |
| `LeaderboardsService.GetBoard` | `GET /v1/leaderboards/boards/{board_id}` | `GET /v1/console/leaderboards/boards/{board_id}`<br>`GET /v1/server/leaderboards/boards/{board_id}` | 多源合并，统一 URL 前缀/嵌套结构 |
| `LeaderboardsService.UpdateBoard` | `PATCH /v1/leaderboards/boards/{board_id}` | `PATCH /v1/console/leaderboards/boards/{board_id}`<br>`PATCH /v1/server/leaderboards/boards/{board_id}` | 多源合并，统一 URL 前缀/嵌套结构 |
| `LeaderboardsService.DeleteBoard` | `DELETE /v1/leaderboards/boards/{board_id}` | `DELETE /v1/console/leaderboards/boards/{board_id}` | 【能力补齐】源 server 未暴露 DeleteBoard，复用已有删除用例并按管理 scope 开放 |
| `LeaderboardsService.SubmitScore` | `POST /v1/leaderboards/boards/{board_id}:submit` | `POST /v1/leaderboards/{board_id}:submit`<br>`POST /v1/server/leaderboards/{board_id}:submit` | 路径并入 /boards/ 前缀 |
| `LeaderboardsService.ListTop` | `GET /v1/leaderboards/boards/{board_id}/top` | `GET /v1/leaderboards/{board_id}/top`<br>`GET /v1/console/leaderboards/boards/{board_id}/top`<br>`GET /v1/server/leaderboards/{board_id}/top` | 三面同名合一，路径并入 /boards/ 前缀 |
| `LeaderboardsService.GetEntry` | `GET /v1/leaderboards/boards/{board_id}/entries/{subject_id}` | `GET /v1/leaderboards/{board_id}/me`<br>`GET /v1/console/leaderboards/boards/{board_id}/entries/{subject_id}`<br>`GET /v1/server/leaderboards/{board_id}/entries/{subject_id}` | GetMy 与 GetEntry 合一；字段沿用源 subject_id |
| `LeaderboardsService.ListPeriods` | `GET /v1/leaderboards/boards/{board_id}/periods` | `GET /v1/console/leaderboards/boards/{board_id}/periods`<br>`GET /v1/server/leaderboards/boards/{board_id}/periods` | 多源合并，统一 URL 前缀/嵌套结构 |
| `LeaderboardsService.DeleteEntry` | `DELETE /v1/leaderboards/boards/{board_id}/entries/{subject_id}` | `DELETE /v1/console/leaderboards/boards/{board_id}/entries/{subject_id}` | 路径更名/结构调整 |
| `LeaderboardsService.GetSettlement` | `GET /v1/leaderboards/boards/{board_id}/settlements/{period}` | `GET /v1/console/leaderboards/boards/{board_id}/settlements/{period}`<br>`GET /v1/server/leaderboards/{board_id}/settlements/{period}` | 多源合并，统一 URL 前缀/嵌套结构 |
| `LeaderboardsService.ListSettlements` | `GET /v1/leaderboards/boards/{board_id}/settlements` | `GET /v1/console/leaderboards/boards/{board_id}/settlements`<br>`GET /v1/server/leaderboards/{board_id}/settlements` | 多源合并，统一 URL 前缀/嵌套结构 |
| `LeaderboardsService.VoidSettlement` | `POST /v1/leaderboards/boards/{board_id}/settlements/{period}:void` | `POST /v1/console/leaderboards/boards/{board_id}/settlements/{period}:void` | 路径更名/结构调整 |
| `LeaderboardsService.RerunSettlement` | `POST /v1/leaderboards/boards/{board_id}/settlements/{period}:rerun` | `POST /v1/console/leaderboards/boards/{board_id}/settlements/{period}:rerun` | 路径更名/结构调整 |
| `RuntimeVariablesService.GetRuntimeVariables` | `GET /v1/runtime-variables` | `GET /v1/runtime-vars/{var_set_id}` | 路径去 runtime-vars 缩写；保留匿名读取与 etag 短路 |
| `RuntimeVariablesService.ListRuntimeVariableSets` | `GET /v1/runtime-variable-sets` | `GET /v1/server/runtime-var-sets` | 路径更名/结构调整 |
| `RuntimeVariablesService.GetRuntimeVariableSet` | `GET /v1/runtime-variable-sets/{runtime_variable_set_id}` | `GET /v1/server/runtime-var-sets/{var_set_id}`<br>`GET /v1/server/runtime-var-sets/{var_set_id}/vars`<br>`GET /v1/server/runtime-var-sets/{var_set_id}/vars/{key}`<br>`GET /v1/server/runtime-var-sets/{var_set_id}/versions/{revision}` | 吸收 4 个读入口；revision 参数统一替代旧 version/revision 分散参数 |
| `RuntimeVariablesService.UpsertRuntimeVariableSet` | `PUT /v1/runtime-variable-sets/{runtime_variable_set_id}` | `POST /v1/server/runtime-var-sets`<br>`PATCH /v1/server/runtime-var-sets/{var_set_id}` | PUT 幂等 upsert；元数据变更不 bump 变量 revision（沿用 D10 语义） |
| `RuntimeVariablesService.DeleteRuntimeVariableSet` | `DELETE /v1/runtime-variable-sets/{runtime_variable_set_id}` | `DELETE /v1/server/runtime-var-sets/{var_set_id}` | 路径更名/结构调整 |
| `RuntimeVariablesService.PublishRuntimeVariableSet` | `POST /v1/runtime-variable-sets/{runtime_variable_set_id}:publish` | `POST /v1/server/runtime-var-sets/{var_set_id}/vars`<br>`PATCH /v1/server/runtime-var-sets/{var_set_id}/vars/{key}`<br>`DELETE /v1/server/runtime-var-sets/{var_set_id}/vars/{key}` | 3 个单 key 写 RPC 合一：原子提交一组变量变更并落一个新版本，一次审计 |
| `RuntimeVariablesService.ListRuntimeVariableSetVersions` | `GET /v1/runtime-variable-sets/{runtime_variable_set_id}/versions` | `GET /v1/server/runtime-var-sets/{var_set_id}/versions` | 版本消息更名 RuntimeVariableSetVersion（保留 revision/action/summary/actor/created_at） |
| `RuntimeVariablesService.RollbackRuntimeVariableSet` | `POST /v1/runtime-variable-sets/{runtime_variable_set_id}:rollback` | `POST /v1/server/runtime-var-sets/{var_set_id}/versions:rollback` | 回滚本质生成 action=ROLLBACK 的新版本，不删历史 |
| `AssetsService.ListAssets` | `GET /v1/assets` | `GET /v1/assets`<br>`GET /v1/server/assets/users/{owner_id}`<br>`GET /v1/server/assets/defs/{def_id}/holders` | 3 个持仓查询入口合一 |
| `AssetsService.ListAssetLedger` | `GET /v1/assets/ledger` | `GET /v1/assets/ledger`<br>`GET /v1/server/assets/users/{owner_id}/ledger` | 2 个流水查询合一 |
| `AssetsService.AdjustAsset` | `POST /v1/assets:adjust` | `POST /v1/server/assets:grant`<br>`POST /v1/server/assets:consume` | Grant(CREDIT) 与 Consume(DEBIT) 合一，共享同一幂等与账本事务 |
| `AssetsService.UpdateHolding` | `PATCH /v1/assets/holdings/{holding_id}` | `POST /v1/server/assets:mutate`<br>`POST /v1/server/assets:expire` | 持仓属性修改与过期合一 |
| `SubscriptionsService.CreatePlan` | `POST /v1/subscription-plans` | `POST /v1/server/subscriptions/plans` | 路径更名/结构调整 |
| `SubscriptionsService.ListPlans` | `GET /v1/subscription-plans` | `GET /v1/subscriptions/plans`<br>`GET /v1/server/subscriptions/plans` | 多源合并，统一 URL 前缀/嵌套结构 |
| `SubscriptionsService.GetPlan` | `GET /v1/subscription-plans/{plan_id}` | `GET /v1/server/subscriptions/plans/{plan_id}` | 路径更名/结构调整 |
| `SubscriptionsService.UpdatePlan` | `PATCH /v1/subscription-plans/{plan_id}` | `PATCH /v1/server/subscriptions/plans/{plan_id}` | 路径更名/结构调整 |
| `SubscriptionsService.DeletePlan` | `DELETE /v1/subscription-plans/{plan_id}` | `DELETE /v1/server/subscriptions/plans/{plan_id}` | 路径更名/结构调整 |
| `SubscriptionsService.GetSubscription` | `GET /v1/subscriptions/{subscription_id}` | `GET /v1/subscriptions/me`<br>`GET /v1/server/subscriptions/{subscription_id}` | 多源合并，统一 URL 前缀/嵌套结构 |
| `SubscriptionsService.CancelSubscription` | `POST /v1/subscriptions/{subscription_id}:cancel` | `POST /v1/subscriptions/{subscription_id}:cancel`<br>`POST /v1/server/subscriptions/{subscription_id}:cancel`<br>`POST /v1/server/subscriptions/{subscription_id}:expire` | 按 mode 分支调用现有 CancelAtPeriodEnd / ForceCancel / ForceExpire |
| `AnalyticsService.QueryAnalytics` | `POST /v1/analytics:query` | `GET /v1/server/analytics/overview`<br>`GET /v1/server/analytics/timeseries`<br>`GET /v1/server/analytics/breakdown` | 三类聚合指标查询合一（oneof 强类型区分返回结构） |
| `AnalyticsService.QueryRetention` | `POST /v1/analytics/retention:query` | `GET /v1/server/analytics/retention` | 路径更名/结构调整 |
| `AnalyticsService.ListUserEvents` | `GET /v1/analytics/user-events` | `GET /v1/server/analytics/users/{user_id}/events` | 路径更名/结构调整 |
| `WebhooksService.RotateWebhookSecret` | `POST /v1/webhooks/{webhook_id}:rotateSecret` | `POST /v1/server/webhooks/{webhook_id}:rotate-secret` | 路径更名/结构调整 |
| `WebhooksService.ListDeliveries` | `GET /v1/webhooks/{webhook_id}/deliveries` | `GET /v1/server/webhooks/{webhook_id}/deliveries`<br>`GET /v1/server/webhooks/{webhook_id}/deliveries/{delivery_id}` | GetDelivery 由可选 delivery_id 参数承接（或在响应 union 中说明） |
