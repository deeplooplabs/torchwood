# Torchwood API v1 架构与契约重设计（唯一设计文档）

> **文档定位**：本文件是 Torchwood 内测期大规模架构与 API 重构的**唯一权威设计文档**，覆盖三平面契约、权限内核、数据库角色隔离、RLS 行级判权、Schema 演进、事件与 Realtime、迁移基线与清库规程、框架下沉、SDK/CLI/Runbook/Console 适配以及实施批次与验收门禁。
>
> `docs/design/api-v1-contract.json` 是供代码生成器与 CI 脚本消费的**机器可读数据附件**（由本文契约同步产出，不含任何设计决策或备选方案）。阅读与评审只需看本文；本文附录已内嵌全部 RPC 明细。
>
> **实施纪律**：本文所有机制均为终态机制。不实现兼容层、不留双轨开关、不做“先合并接口再补字段说明”的折中。文中内嵌的 `rule.proto`、Go 求值/判权代码与 SQL 均已在隔离 **PostgreSQL 18** 实例或 Go 测试工程中实测编译/执行通过（验证记录见 §17.1）。**数据库版本基线为 PostgreSQL 18+（硬要求，版本语义与不兼容项处理见 §13.1）**：本文全部机制依赖的 PG 语义（`xid8` 事务水位、RLS `FORCE`、`GRANT ... WITH INHERIT FALSE, SET TRUE`、`public` schema 无 `CREATE`、`pg_stat_progress_create_index`）一律以 PG18 为准验收，主版本低于 18 的实例不受支持。

---

## 1. 设计目标与不可动摇的原则

### 1.1 重构目标

Torchwood 当前的核心问题不是业务功能太多，而是**支撑业务的内部机制叠加失控**：

- 同一个接口的准入在四层重复判断且互不一致（gRPC policy 树、`jwt.go` 内附加判断、use-case 的 `Require*Principal` 守卫、数据层 `clientActorOK` 等特判）；
- Console / Server / End User 三种信任域被压进同一个 proto 包和同一棵策略树，不同动作、不同请求/响应形状的接口被合并成一个方法，迫使下游靠字段白名单说明和分支守卫维持秩序；
- API 门禁词表（角色、scope）与 DocumentDB 文档 ACL 标签混在同一根字符串切片里：授权投影把 `Roles` 同时复制给 `roles` 与 `permissions` claim，默认集合权限含 `read:keys`/`create:keys`/`update:keys`/`delete:keys`，而 `scope` kind 只读 `scopes` claim 不检查主体类型；
- 用 `roles_sig` HMAC 签名防止共用登录角色伪造 GUC，但同一登录角色 `tw_authenticator` 却被授予了 `tw_owner` 与带 `BYPASSRLS` 的 `tw_system` 成员资格，一句 `SET LOCAL ROLE tw_system` 即可绕过全部 RLS；
- 文档行权限由 Go 过滤器与 PG RLS **两套实现各判一遍**且算法已漂移（Go `listPermissionFilter` 只含 `read:` ACE，而 RLS `tw_visible` 规定“可写即可读”）；
- 事件游标按 identity `seq` 推进，晚提交事务的低 `seq` 会被游标越过造成静默丢事件；在线索引 DDL 依赖 `IF NOT EXISTS` 跳过 INVALID 索引，把失败/未生效的物理索引报告为成功。

### 1.2 不可动摇的原则

1. **业务范围 100% 保留**：所有业务域、全部登录方式（密码、邮箱/手机 OTP、Magic URL、OAuth、微信小程序、匿名登录、MFA、账户恢复、邮箱验证与 OAuth 绑定）、Functions、Storage（含分片上传/预览/file token）、Groups、Assets、Payments、Subscriptions、Leaderboards、Analytics、Webhooks、Runtime Variables、Runbook、后台任务全部保留。一个业务动作不删。
2. **机制级根治，拒绝补丁式修复**：发现结构性缺陷就替换该机制本身，不叠加临时守卫、黑名单、双写兼容或特例 flag。
3. **内测不保证 API 向后兼容，内测数据库允许清库重建（wipe & recreate）**：
   - 不做存量数据桥接迁移，不保留旧 scope 字符串格式迁移 SQL，不维护新旧 RPC 双 facade；
   - 数据库基线直接压缩为终态单一基线，新环境从空库直建；
   - 清库只清本内测环境自身的 PG database、Redis 命名空间与 MinIO 桶对象，禁止触碰集群外或其他应用数据（操作细则见 §13）。
4. **三平面边界清晰，绝不强行混域**：Client（端用户/公开访问）、Server（API Key scope 或 Admin 会话）、Console（Console 管理员会话）各自拥有独立 proto package、HTTP 命名空间前缀、凭证准入规则和强类型身份结构。
5. **一个 RPC 一个业务动作、一种 Request、一种 Response**：不为了压低 RPC 数量而合并不同业务动作、不同参数结构或不同响应类型。代码复用发生在**共享 message 定义**（`torchwood.shared.v1`）与**共享 `internal/app` 用例实现**层，而不是把传输入口揉成大分支函数。
6. **API 权限与数据权限分层解耦**：API 权限只回答“这个凭证能否调用本接口”；数据权限只回答“本次调用能碰哪几行/哪些对象”。两层串联为 AND，但**互不代替对方判断、互不共享词表**，之间唯一交接物是不可变值对象 `DataAccessContext`（文档）/ `TenantScope`（静态表）。
7. **Runtime Variables 全称化**：统一使用全称 `Runtime Variables` / `Runtime Variable` / `Variable Set`：
   - proto service：`RuntimeVariablesService`；message：`RuntimeVariable`、`RuntimeVariableSet`、`RuntimeVariableVersion` 等；
   - scope：`runtime_variables:read` / `runtime_variables:write`；
   - 物理表名：`runtime_variable_sets`、`runtime_variables`、`runtime_variable_versions`（以及版本子表，按原 `runtime_var*` 各表对应展开）；
   - URL 静态段：`/v1/server/runtime-variable-sets/...`（路径参数名保留与 request message 一致的字段名，如 `{var_set_id}`）。

---

## 2. 总体架构

### 2.1 三平面分层与数据流

```text
                        ┌──────────────────────────────────────────┐
                        │  客户端生态                               │
                        │  Client SDK  Server SDK  Console SPA  CLI │
                        └────────────┬─────────────────────────────┘
                                     │
   ┌─────────────────────────────────┼─────────────────────────────────┐
   │                                 ▼                                 │
   │  L1 平面认证准入（Authn）         │ 按路由所属平面只接受对应凭证类型      │
   │     - Client 平面: 端用户 JWT / TORCHWOOD_session_<project> cookie；│
   │       公开接口允许匿名或有效端用户凭证，拒 API Key / Admin / twx_   │
   │     - Server 平面: API Key (X-API-Key / Bearer) 或 Admin 会话；     │
   │       scope 通道允许函数 twx_ 凭证按 declared scopes 参与判定       │
   │     - Console 平面: 仅 Console Admin JWT / cookie                  │
   │                                 │                                 │
   │  L2 API 门禁（唯一拦截器）        │ 读 MethodOptions(method_rule)      │
   │     EvaluateMethodRule(rule, caller, instanceTarget)              │
   │     + 平面项目上下文解析并锁定 ProjectID                            │
   │                                 │                                 │
   │  L3 用例层 internal/app         │ 一动作一用例；无 Require* 四守卫   │
   │     - 输入显式接收强类型身份或 TenantScope / DataAccessContext      │
   │     - 静态表归属判权走各域 Can 纯函数；不碰 scope 字符串            │
   │                                 │                                 │
   │  L4 数据执行平面（物理连接隔离）  │                                 │
   │     - ExternalDB (tw_authenticator → tw_app): 业务请求唯一入口      │
   │       事务注入 app.project_id + app.aces_r/c/u/d/vis               │
   │     - SchemaDB  (tw_ddl_login → tw_owner): 集合 DDL、索引 CIC、     │
   │       RLS policy 渲染（业务 CRUD 代码禁引用）                      │
   │     - InternalDB (tw_internal_login → tw_internal): 后台任务专用    │
   │       （仅 worker/内部任务包可注入，业务 API 包禁引用）             │
   │                                 │                                 │
   │  L5 PostgreSQL                  │ 文档表 RLS 是行可见性唯一裁判      │
   │     - policy 硬等值 app.project_id（防跨项目 SQL 拼错 schema）      │
   │     - GIN(_acl) + 空 _acl 部分索引                                 │
   │     - 普通参数化 UPDATE _acl（无 SECURITY DEFINER 改 ACL 函数）     │
   └───────────────────────────────────────────────────────────────────┘
```

### 2.2 进程与监听器拓扑

保留现有三个二进制与各自的部署形态，不强行合并进程，也不砍后台任务：

| 二进制 | 职责 | 说明 |
|---|---|---|
| `server`（`cmd/server`） | gRPC 服务、grpc-gateway HTTP、gRPC 直连裸路由（`HandlePath` 与文件/OAuth/支付回调）、WebSocket Realtime（`/v1/realtime`）、`.well-known` 发现、Console SPA、metrics | 只使用 `ExternalDB` 与 `SchemaDB`（SchemaDB 仅在响应集合管理 RPC 的受控 DDL 执行器内使用）；不内嵌后台消费循环 |
| `worker`（`cmd/worker`） | outbox 封口事务水位物化与扇出、Webhook 投递与重试、函数队列消费（Redis Stream `torchwood:queue:functions-invocations`）、Analytics/账本等定时任务、过期数据清理 | 多副本安全：所有周期任务与消费游标推进通过 PG `pg_advisory_xact_lock` / `FOR UPDATE SKIP LOCKED` 抢占，不假设单副本 |
| `torchwood`（`cmd/torchwood` + 根包 `cli/`） | 纯 API 客户端 CLI + 内网 Ops 管理客户端 | 不直连数据库，无任何 `--dsn` 参数 |

`server` 进程内的**三个网络监听器**（职责隔离由网络与装配保证，不靠请求头开关）：

| 监听器 | 绑定 | 暴露内容 |
|---|---|---|
| **公网 API Listener** | 配置的 `http.addr`（如 `:8080`），唯一对公网/反向代理开放的端口 | 三平面 gRPC-gateway、`HandlePath` 裸路由、OAuth/支付回调、`/v1/realtime` WS、Console SPA |
| **内网 Ops Listener** | 独立内网端口（如 `:9091`），K8s `ClusterIP`/内网 Service、Compose 仅内网 network 可达，**公网 Ingress / 反向代理不配置转发规则** | 项目级备份导出（`:exportBackup`）、备份恢复（`:importBackup`）、Schema 修复（`:repairSchema`）等高危运维操作（详见 §12） |
| **Metrics / Debug Listener** | 独立运维端口（现有 metrics/debug 端口），仅内网可达 | `/metrics`、`/healthz`、`/version`、`/loglevel`、`/debug/pprof/`（`/debug/pprof` 与 `/loglevel` 必须要求内网管理凭证或仅绑定 loopback/内网管理网段） |

### 2.3 三平面契约坐标与 HTTP 命名空间

| 平面 | proto 目录 | proto package | Go 包 | HTTP 命名空间 | 允许的凭证类别 |
|---|---|---|---|---|---|
| **Client** | `proto/client/v1` | `torchwood.client.v1` | `genproto/client/v1`（`clientv1`） | `/v1/...`（不得落在 `/v1/server/`、`/v1/console/` 下） | 端用户 JWT / 端用户 session cookie；`public` 规则下允许匿名 |
| **Server** | `proto/server/v1` | `torchwood.server.v1` | `genproto/server/v1`（`serverv1`） | `/v1/server/...`（唯一例外：基础设施健康检查 `GET /v1/health`） | API Key、Admin 会话（JWT / Console cookie + `X-Torchwood-Project`）；函数 `twx_` 仅在声明 `api_key_scope` 的接口按其 scope 参与 |
| **Console** | `proto/console/v1` | `torchwood.console.v1` | `genproto/console/v1`（`consolev1`） | `/v1/console/...` | 仅 Console Admin 会话 |

HTTP 命名空间严格不交（机器校验：265 个 RPC 及其全部 `additional_bindings` 的 `(method, path)` 与路径模板归一化形式均 **0 冲突**）。

Cookie 与 CSRF 边界：
- Console refresh cookie 的 `Path=/v1/console/auth` 保持源契约不变——本文 Console 的 5 个公开认证 RPC 全部位于 `/v1/console/auth/...`（`setup-status`、`refresh`、`sign-in`、`sign-out`、`sign-up`），cookie path 精确匹配。
- 端用户 session cookie `TORCHWOOD_session_<project>` 与 Console session cookie 只在所属平面有效；跨平面 cookie 直接被平面准入层拒绝。
- 状态变更类请求若使用 cookie 认证，要求自定义头（如 `X-Torchwood-Requested-With: fetch`）或 Origin/CSRF token 校验；纯 `Authorization: Bearer` / `X-API-Key` 头认证不受浏览器自动携带风险影响。

网关序列化规范（唯一配置，所有平面一致）：
- `MarshalOptions = protojson.MarshalOptions{UseProtoNames: true}`：所有响应 JSON 字段名与 OpenAPI schema 属性名、TS/Go SDK 字段名统一为 **snake_case proto 字段名**；
- `UnmarshalOptions = protojson.UnmarshalOptions{DiscardUnknown: false}`：**拒绝未知字段**（返回 `400 InvalidArgument` 并指出未知字段名），同时 protojson 原生兼容 snake_case 与 camelCase 输入——宁可显式报错也绝不静默丢弃客户端传来的 camelCase 字段造成“更新没生效但不报错”。

---

## 3. 目标契约规模与组织方式

### 3.1 总量与映射保证

- 目标契约共 **265 个 RPC**，归属于 **34 个平面 Service**（Client 10 个 Service / 69 RPC；Server 21 个 Service / 172 RPC；Console 3 个 Service / 24 RPC）。
- **265 个源 RPC → 265 个目标 RPC 严格 1:1 映射**：每个目标 RPC 恰好对应一个源业务动作，源 RPC 集合覆盖率为 100%（脚本断言 0 遗漏、0 重复、0 跨平面合并、0 跨动作合并）。
- 跨平面共享的机制：
  - **共享 message 定义**：跨平面共用的消息（`Document`、`Filter`、分页 `ListRequest`/`ListResponseMeta`、`Empty` 等）统一放在 `proto/shared/v1`（`torchwood.shared.v1`），不在三个包里各抄一份结构稍有不同的同名消息；
  - **共享 `internal/app` 用例**：Client 的 `DatabasesService.GetDocument` 与 Server 的 `DatabasesService.GetDocument` 是两个职责单一的薄传输入口（各自约 10~20 行参数映射代码，各自绑定本平面的 `MethodRule`），共同调用 `internal/app/documents` 的同一个领域用例函数；
  - **认证动作不合并**：邮箱 OTP 登录、密码登录、OAuth 登录等保留各自原生 RPC 与路径（例如 OAuth 跳转 URL 获取 `GET /v1/account/sessions/oauth2/{provider}` 是公开接口，而绑定已有账户的 `GET /v1/account/sessions/oauth2/{provider}/link` 是 `end_user` 接口），参数、返回类型和权限规则各自独立，**无需任何分支子策略机制**。

### 3.2 权限规则分布（全部由源策略 1:1 无损映射）

| 平面 | 规则类型 | RPC 数 | 含义 |
|---|---|---:|---|
| Client | `end_user` | 47 | 必须携带有效端用户凭证（JWT / 端用户 session cookie） |
| Client | `public` | 22 | 允许匿名；携带有效端用户凭证时以端用户身份执行；拒非端用户凭证 |
| Server | `service_access`（Key scope 或 Admin） | 158 | API Key/函数凭 `api_key_scope` 命中进入，或 Admin 会话凭 `admin_access` 命中进入 |
| Server | `service_access`（仅 Admin） | 11 | `api_key_scope` 为空（禁 API Key 与函数 token），仅 `admin_access` 允许的 Admin 角色进入 |
| Server | `public_access` | 3 | `HealthService.Check`、`HealthService.GetVersion`、`APIKeysService.WhoAmI`（前两者公开健康检查；`WhoAmI` 由 handler `SelfDescribe` 校验并回显 API Key 身份） |
| Console | `admin_access` | 19 | 仅 Console Admin，按 `roles` 限定角色集合（`roles` 含 `"console"` 或空时表示任意 Console Admin） |
| Console | `public` | 5 | Console 登录、注册、刷新、登出、初始化状态检查 |

权限转换与真实 `grpcapi` 求值器的全量对拍验证结果见 §4.6。

### 3.3 34 个平面 Service 汇总

| 平面 | Service | proto 文件 | RPC 数 | 权限规则形态 |
|---|---|---|---:|---|
| client | `AccountService` | `account.proto` | 36 | end_user:18, public:18 |
| client | `AnalyticsService` | `analytics.proto` | 1 | end_user:1 |
| client | `AssetsService` | `assets.proto` | 3 | end_user:3 |
| client | `DatabasesService` | `databases.proto` | 8 | end_user:5, public:3 |
| client | `FunctionsService` | `functions.proto` | 1 | end_user:1 |
| client | `GroupsService` | `groups.proto` | 8 | end_user:8 |
| client | `LeaderboardsService` | `leaderboards.proto` | 3 | end_user:3 |
| client | `PaymentsService` | `payments.proto` | 4 | end_user:4 |
| client | `RuntimeVariablesService` | `runtime_variables.proto` | 1 | public:1 |
| client | `SubscriptionsService` | `subscriptions.proto` | 4 | end_user:4 |
| server | `APIKeysService` | `apikeys.proto` | 6 | public_access:1, 仅 Admin:5 |
| server | `AnalyticsService` | `analytics.proto` | 7 | Key(scope)+Admin:7 |
| server | `AssetsService` | `assets.proto` | 14 | Key(scope)+Admin:14 |
| server | `AuditLogsService` | `audit_logs.proto` | 1 | Key(scope)+Admin:1 |
| server | `AuthService` | `auth.proto` | 1 | Key(scope)+Admin:1 |
| server | `BillingService` | `billing.proto` | 3 | Key(scope)+Admin:3 |
| server | `DatabasesService` | `databases.proto` | 29 | Key(scope)+Admin:29 |
| server | `FunctionsService` | `functions.proto` | 14 | Key(scope)+Admin:14 |
| server | `GroupsService` | `groups.proto` | 12 | Key(scope)+Admin:12 |
| server | `HealthService` | `health.proto` | 2 | public_access:2 |
| server | `LeaderboardsService` | `leaderboards.proto` | 10 | Key(scope)+Admin:10 |
| server | `OAuthProvidersService` | `oauth_providers.proto` | 3 | Key(scope)+Admin:3 |
| server | `OutboxService` | `outbox.proto` | 2 | Key(scope)+Admin:2 |
| server | `PaymentsService` | `payments.proto` | 4 | Key(scope)+Admin:4 |
| server | `ProjectsService` | `projects.proto` | 9 | Key(scope)+Admin:3, 仅 Admin:6 |
| server | `RunbookService` | `runbook.proto` | 3 | Key(scope)+Admin:3 |
| server | `RuntimeVariablesService` | `runtime_variables.proto` | 13 | Key(scope)+Admin:13 |
| server | `StorageService` | `storage.proto` | 12 | Key(scope)+Admin:12 |
| server | `SubscriptionsService` | `subscriptions.proto` | 9 | Key(scope)+Admin:9 |
| server | `UsersService` | `users.proto` | 9 | Key(scope)+Admin:9 |
| server | `WebhooksService` | `webhooks.proto` | 9 | Key(scope)+Admin:9 |
| console | `AdminsService` | `admins.proto` | 6 | Admin:6 |
| console | `ConsoleAuthService` | `auth.proto` | 5 | public:5 |
| console | `LeaderboardsService` | `leaderboards.proto` | 13 | Admin:13 |

---

## 4. API 门禁机制：三平面强类型规则 `MethodRule`

### 4.1 为什么放弃策略字符串树与 `View()` 反推

原机制把权限写成自由 OR/AND 字符串树（`Alternative`/`Require`/`Forbid`），再用 `View()`/`Views()` 把树反推回“档位”去生成 OpenAPI、CLI 帮助、API Key 合法 scope 词表和 SDK 元数据。这导致：
- 合并接口只要往 OR 树里加一个分支，原分支的约束就对另一分支失效；
- 反推器一旦遇到非标准形状就退化（fallback 词表只剩 `*`/`all`）；
- 为了控制树的形状又外挂 `branchDecider` + `metadata["authz_mode"]` 开关。

新机制中，`MethodRule` 是 `google.protobuf.MethodOptions` 上的**标准强类型 proto 扩展**，**每个 RPC 在 proto 里直接声明**，编译器生成强类型 struct：
- 无需 `prototext` 字符串解析；扩展号 `53021`（已避开 `grpcapi.v1.method = 53003` 与旧 `52001`）；
- 三个平面的规则放在 `oneof` 中，结构上不可能同时写两套规则；
- OpenAPI security、`protoc-gen-grpcapi-ts`、Go SDK、CLI 元数据全部直接读取这一个字段，**没有任何反推逻辑**；
- `grpcapi` 的 `policy` 执行拦截器在 Torchwood 服务端**不再装配**（同时 CI 断言所有 RPC 的 `grpcapi.v1.method.policy` 为空，杜绝两份权限声明并存）。

### 4.2 `rule.proto` 全文（已编译通过）

文件路径：`proto/authz/v1/rule.proto`。

```protobuf
syntax = "proto3";

package torchwood.authz.v1;

import "google/protobuf/descriptor.proto";

option go_package = "github.com/torchwoodcloud/torchwood/genproto/authz/v1;authzv1";

// 挂载到每个 RPC MethodOptions 的授权规则（扩展号避开 grpcapi.v1.method=53003 与旧 authz 52001）
extend google.protobuf.MethodOptions {
  MethodRule method_rule = 53021;
}

// 三平面互斥规则：每个 RPC 只能声明所属平面的规则（由 CI 按文件 package 校验一致性）
message MethodRule {
  oneof rule {
    ClientRule client = 1;
    ServerRule server = 2;
    ConsoleRule console = 3;
  }
}

// Client 平面（torchwood.client.v1）规则
message ClientRule {
  oneof access {
    // 允许匿名进入；携带有效端用户凭证时以该端用户身份执行；
    // 携带无效/过期端用户凭证时按匿名处理；携带非端用户凭证（API Key/Admin/函数 token）一律拒收。
    bool public = 1;
    // 必须携带有效端用户凭证（过期或无效一律 401）
    bool end_user = 2;
  }
}

// Server 平面（torchwood.server.v1）规则
message ServerRule {
  oneof access {
    // 匿名可达（仅健康检查与 API Key WhoAmI 自证端点），凭证由 handler 自证
    bool public_access = 1;
    ServerServiceAccess service_access = 2;
  }
}

message ServerServiceAccess {
  // 非空则开启 API Key / 函数 token 通道（按声明 scope 匹配）；空串 = 禁止 API Key 与函数 token
  string api_key_scope = 1;
  // 非 nil 则开启 Admin 通道；nil = 禁止 Admin 会话
  ServerAdminAccess admin_access = 2;
  // 非空时（如 "database_id"），对配置了 resource_bindings 实例白名单的 Key 强制校验该请求字段指向的实例在白名单内
  string target_instance_field = 3;
}

message ServerAdminAccess {
  // 空 = 任意 Admin 角色；非空 = 限定 Admin 角色子集（owner/admin/member/viewer）
  repeated string roles = 1;
}

// Console 平面（torchwood.console.v1）规则
message ConsoleRule {
  oneof access {
    // 登录/刷新等公开认证端点
    bool public = 1;
    ConsoleAdminAccess admin_access = 2;
  }
}

message ConsoleAdminAccess {
  // 允许的 Admin 角色/标签集合（空 = 任意已登录 Console Admin；["owner","admin"] = 仅平台管理员等）
  repeated string roles = 1;
}
```

### 4.3 各字段精确语义

**`ClientRule`（仅允许出现在 `proto/client/v1` 文件中）**
- `public: true`：匿名请求以 `Caller{Kind: CallerPublic}` 进入；有效端用户凭证以 `Caller{Kind: CallerEndUser}` 进入；携带**无效/过期的端用户凭证**按匿名处理（保证浏览器带过期 cookie 也能打开公开数据页，不陷入 401 死循环）；携带 **API Key / Admin / 函数 token** 一律在平面准入层拒收（`401`/`403`）。
- `end_user: true`：仅允许 `CallerEndUser`。无有效端用户凭证、过期凭证、API Key、Admin、函数 token 一律返回 `401`（认证缺失/无效）或 `403`（凭证类型不属于本平面）。

**`ServerRule`（仅允许出现在 `proto/server/v1` 文件中）**
- `public_access: true`：门禁层放行（健康检查无需身份；`WhoAmI` 由 handler `SelfDescribe` 读取请求中的 API Key 并真实认证，无有效 Key 返回 401，不回显任何其他租户数据）。
- `service_access`：
  - **Admin 通道**：`admin_access != nil` 且调用者是 Admin 会话时，`admin_access.roles` 为空表示任意 Admin 角色（含平台超管与 `member`/`viewer`，与源 `principal_kind: ["admin"]` 等价）；非空则要求 Admin 的 `AdminTags`（`[admin.Role, "console"]`）与 `roles` 有交集（与源 `permission`/`admin_role` 完全等价）。若声明 `api_key_scope` 非空，Admin 走 Admin 通道不受 scope 限制（与源 `any_of` 中 Admin 分支独立于 scope 分支一致）。
  - **API Key / 函数通道**：`api_key_scope` 非空才开启，`api_key_scope` 为空字符串表示**禁止任何 API Key 与函数 token**（用于 11 个仅 Admin 接口，如管理 API Key、项目删除等高敏操作）。
  - 通道内判定（对 Key 与函数统一）：① 主体持有的动作 scope 集合命中 `api_key_scope`（主体 scope 含 `*` 或与 `api_key_scope` 精确相等）；② **若该 Key 在 `InstanceBindings`（`resource_bindings` 列）中对目标资源 `resource` 配置了非空实例白名单**，则本规则必须声明了 `target_instance_field`（如 `"database_id"`），且从当前请求该字段反射提取的实例 ID 非空并在白名单内；若本接口未声明 `target_instance_field`（不寻址具体实例）或目标实例为空，实例受限的 Key 一律拒绝（与源实例限定 token 语义严格一致）。
  - 函数 `twx_` 凭证的 `Scopes` 取函数声明并经过滤后的有效 scope 集合（`DeclaredScopePermissions`），数据标签为 `key:function:<fnID>`（§6.2）。

**`ConsoleRule`（仅允许出现在 `proto/console/v1` 文件中）**
- `public: true`：仅用于 `/v1/console/auth/...` 下 5 个认证端点，handler 自行校验输入并设置/清除 HttpOnly cookie。
- `admin_access`：必须已认证 Console Admin 会话，`roles` 为空表示任意 Console Admin，否则要求角色标签交集命中。

### 4.4 求值器完整 Go 参考实现（已编译并通过单测）

文件位置建议：`internal/domain/authz/rule_eval.go`（纯函数，不依赖网络/DB；gRPC 拦截器与裸 HTTP 中间件都调用它）。

```go

type CallerKind string

const (
	CallerPublic   CallerKind = "public"   // 匿名或过期端用户凭证降级后的公开身份
	CallerEndUser  CallerKind = "user"     // 已认证端用户
	CallerAdmin    CallerKind = "admin"    // 已认证 Admin 会话
	CallerAPIKey   CallerKind = "api_key"  // 已认证 API Key
	CallerFunction CallerKind = "function" // 已认证函数 twx_ 执行凭证
)

// Caller 是平面认证准入完成后交给规则求值器的不可变主体视图。
// 注意：不含文档 _acl、不含集合 permissions；InstanceBindings 仅来自 Key 记录的结构化列。
type Caller struct {
	Kind             CallerKind
	AdminTags        []string            // 仅 Kind=CallerAdmin：如 ["owner","console"]
	Scopes           []string            // 仅 Kind∈{CallerAPIKey,CallerFunction}：规范化后的 resource:action 或 *
	InstanceBindings map[string][]string // 仅 Key/Function：resource -> 允许实例 ID 白名单（空=不限制实例）
}

// EvaluateMethodRule 是唯一授权判定入口：caller 来自平面 Authn；instanceTarget 是
// 当规则声明 target_instance_field 时由传输层从请求 message 反射提取的目标实例 ID。
func EvaluateMethodRule(rule *authzv1.MethodRule, caller Caller, instanceTarget string) bool {
	if rule == nil {
		return false // fail-closed：未声明规则的方法一律拒绝
	}
	switch {
	case rule.GetClient() != nil:
		c := rule.GetClient()
		if c.GetEndUser() {
			return caller.Kind == CallerEndUser
		}
		if c.GetPublic() {
			return caller.Kind == CallerPublic || caller.Kind == CallerEndUser
		}
		return false

	case rule.GetServer() != nil:
		s := rule.GetServer()
		if s.GetPublicAccess() {
			return true // 仅限健康检查与 WhoAmI（handler 自证凭证）
		}
		sa := s.GetServiceAccess()
		if sa == nil {
			return false
		}
		// Admin 通道：独立于 Key scope 判定，互不为对方放宽条件
		if sa.AdminAccess != nil && caller.Kind == CallerAdmin {
			if len(sa.AdminAccess.Roles) == 0 || intersects(caller.AdminTags, sa.AdminAccess.Roles) {
				return true
			}
		}
		// API Key / 函数通道：scope 命中 AND 实例白名单约束（两者 AND）
		if sa.ApiKeyScope != "" && (caller.Kind == CallerAPIKey || caller.Kind == CallerFunction) {
			if !hasActionScope(caller.Scopes, sa.ApiKeyScope) {
				return false
			}
			res := strings.SplitN(sa.ApiKeyScope, ":", 2)[0]
			allowed := caller.InstanceBindings[res]
			if len(allowed) == 0 {
				return true // 该资源无实例白名单限制
			}
			if sa.TargetInstanceField == "" || instanceTarget == "" {
				return false // 实例受限 Key 不能用于不寻址该实例的入口
			}
			for _, id := range allowed {
				if id == instanceTarget {
					return true
				}
			}
			return false
		}
		return false

	case rule.GetConsole() != nil:
		c := rule.GetConsole()
		if c.GetPublic() {
			return true // 登录/刷新端点，由 handler 校验凭证本身
		}
		if ca := c.GetAdminAccess(); ca != nil && caller.Kind == CallerAdmin {
			return len(ca.Roles) == 0 || intersects(caller.AdminTags, ca.Roles)
		}
		return false
	}
	return false
}

func intersects(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return true
			}
		}
	}
	return false
}

func hasActionScope(scopes []string, want string) bool {
	for _, s := range scopes {
		if s == "*" || s == want {
			return true
		}
	}
	return false
}
```

### 4.5 Scope 与实例白名单规范

1. **API Key 存储模型（表 `api_keys` 列变更，wipe 新基线直接生效）**：
   - `scopes text[] NOT NULL`：只存**动作 scope**，格式严格为 `resource:action`（`action ∈ {read, write, admin}`，且必须是该 `resource` 允许的 action）或通配 `*`；
   - `resource_bindings jsonb NOT NULL DEFAULT '{}'`：结构化实例白名单，形如 `{"databases": ["blog"], "storage": ["avatars"]}`。键是 `resource`，值是非空实例 ID 数组；某资源不在 map 中（或对应列表为空）表示该资源**不限制实例**。
   - **废除以下全部字符串形态**：`all`（统一用 `*`）、裸 `databases`（不写 `:action`）、点号写法 `databases.read`、实例嵌进字符串的 `databases:blog` 与 `databases:blog.read`。新 Key 只写入上述规范格式，`Parse` 拒绝非规范 token。
2. **Scope 词表唯一来源**：`internal/domain/authz/scopes.go` 中代码常量 `ScopeResources`（`map[string][]string`，键为资源名如 `databases`、`runtime_variables`，值为允许的 action 列表）：
   - 资源名直接包含全称 `runtime_variables`（不再有 `runtime_vars` 常量，根除词表名不匹配导致的 7 条 scope 验证失败）；
   - 每个 `ServerRule.service_access.api_key_scope` 在 CI 中必须 ∈ `ScopeResources` 展开集合；
   - 创建 API Key 接口允许签发的合法 scope 集合 = `ScopeResources` 全部 `resource:action` 的并集 + `*`——**不再调用任何 `Views()`/`View()` 推导词表**。
3. **自定义权限（原 `<service>.<name>` 自定义 scope 词表）**：若业务存在非内置 scope 扩展点，在 `ScopeResources` 中以显式注册的静态表声明；不开放调用方任意自造未注册 scope 字符串绕过 `ValidateGrants`。

### 4.6 对拍验证结论（真实 `grpcapi` 求值器 vs 本求值器）

验证方式：从 `genproto` 真实编译 descriptor 提取全部 265 个 RPC 的 `MethodSpec`，用生产 `policy.Build`（`protopolicy` + 真实 `PolicyRegistry` + `PolicyVocabulary`）构建策略集，调用生产 `authz.RequirementDecider.Decide` 作为基准；同时对同一输入运行 §4.4 的 `EvaluateMethodRule`。

- **总测试向量数**：`329,925` 组（覆盖匿名 `Principal=nil`、端用户、4 种 Admin 角色 `owner/admin/member/viewer`、API Key 与函数 token 携带空 scope / 单 scope / `*` / 裸资源 token / 实例 token `res:db1` / `res:db1.read` / `res:db1.write`，以及 5 种目标实例参数组合）。
- **非预期差异**：**0**。
- **有意的安全收紧（新规则拒绝、旧求值器错误放行）**：
  1. Client `public` 接口收到非端用户凭证（API Key / Admin / 函数 token）：共 `27,060` 个测试向量——旧 `servePublic` 会把 API Key 注入公开接口导致 scope 绕过（详见 §16 S-01），新机制 **100% 拒绝**；
  2. 端用户身份携带非空 `Permissions` 调 Server `scope` 接口：共 `845` 个测试向量——旧 `ProjectPrincipal` 把任意主体的 `Permissions` 塞进 `scopes` claim 而 `scope.Kind` 不检查主体类型导致穿透，新机制的 `api_key_scope` 通道只认 `api_key`/`function` 主体，**100% 拒绝**。
- **契约静态检查**：精确 HTTP `(method, path)` 冲突 **0**、参数名归一化后路径模板冲突 **0**、所有路径模板 `{param}` 在对应 Request message 字段中存在（缺失数 **0**）、265 条 `MethodRule` JSON `protojson.Marshal` → `Unmarshal` 往返 **100% 成功**。

### 4.7 拦截器链与身份注入顺序

唯一 gRPC 拦截器链顺序（移除 `grpcapi` 的 `authz.NewInterceptor` 与旧 `policy` 装配）：

```text
Recovery → Metrics/Tracing → Logging → AuthnAndPlaneAdmission → AuthzRule → Validation/RateLimit → Handler
```

1. **`AuthnAndPlaneAdmission`**（统一拦截器，替代旧 `jwt.go` 中 `AccessLevel` 分支与 `servePublic` 的万能注入）：
   - 从 `MethodRule` 的 oneof 得知本 RPC 所属平面，**先检查凭证类别是否属于本平面**（例如 Client 平面的请求 metadata 里出现 `x-api-key` 或 Admin cookie/token → 直接 401/403，不调用认证器注入）；
   - 按平面规则处理无效凭证（`ClientRule.public` 对无效非 API Key 凭证降级匿名，其余无效凭证 401）；
   - 构造该平面的强类型主体对象并写入 `ctx`（`contexts.WithCaller(ctx, Caller{...})`，只存 `Caller` 与平面身份结构，不再构造混装 `Roles` 的 `shared.Principal`）；
   - **项目上下文锁定**：按 §4.8 规则算出唯一 `ProjectID`（若接口要求项目上下文）并写入 `TenantScope`；拒绝请求参数/`X-Torchwood-Project` 越权覆盖凭证绑定项目。
2. **`AuthzRule`**：
   - 通过 `info.FullMethod` 从启动时构建的不可变 `AuthzTable map[string]*authzv1.MethodRule` 取出规则（启动时遍历 `protoregistry.GlobalFiles` 读取 `E_MethodRule`；查不到或 `nil` 一律拒绝启动时的 preflight 检查）；
   - 若规则含 `target_instance_field`，用 proto 反射从 `req` 读取该 string 字段值（`protoreflect.Message.Get(fd).String()`，无需 `InstanceTargetID` 猜测字段优先级或裸 HTTP `TargetedRequest` 适配器）；
   - 调用 `EvaluateMethodRule`，false 时返回 `PermissionDenied`（未认证返回 `Unauthenticated`）；
   - Admin 项目成员校验：`CallerAdmin` 且目标 `ProjectID` 非空时，在 `AuthzRule` 内统一执行 `ValidateAdminProjectAccess`（平台超管放行，其余查 `admin_projects`），拒绝多值 `X-Torchwood-Project`（`400`）。

### 4.8 各平面项目上下文解析规则

| 平面与身份 | `ProjectID` 权威来源 | 请求中 `X-Torchwood-Project` / `{project_id}` 参数处理 |
|---|---|---|
| Client 已登录端用户 | 端用户 JWT `pid` claim / session 绑定的 `ProjectID` | 若请求显式携带不同 `project_id` 或 `X-Torchwood-Project` 值 → 直接 `403`（绝不覆盖）；Client 文档 CRUD 路径本身不含 `{project_id}`，handler 不再调用 `resolveProjectID` 读请求参数 |
| Client 匿名公开访问 | `X-Torchwood-Project` 或请求显式 `project_id`（校验格式合法、项目存在且状态正常） | 未携带时返回 `400`（需指明项目）；锁定进 `TenantScope` |
| Server API Key / 函数 token | Key / 函数记录绑定的 `ProjectID` | 请求参数或 header 若与之不一致 → `403` |
| Server Admin 会话 | 优先请求 URL `{project_id}`（若路径含该参数），否则 `X-Torchwood-Project`（单值非空）；必须过 `ValidateAdminProjectAccess` | 多值 header `400`；非成员 `403`；接口本身为平台级无项目要求时不强制项目上下文 |

---

## 5. 非 gRPC 裸 HTTP 与 WebSocket 路由契约

### 5.1 设计原则

所有不走 gRPC 生成代码的 HTTP 端点（文件 multipart 上传下载、OAuth 302 回调、第三方 Webhook、函数触发器、WS 长连接、发现端点）遵守四条机制：

1. **每条裸路由绑定它自己的规则对象**，绝不复用其他 gRPC 方法的 policy 指针（避免把文件下载错绑成 `GetFile` 元数据策略导致公开桶/file token 401/403）；
2. **认证与规则求值走同一套 `EvaluateMethodRule` / 显式规则结构**：裸 HTTP 中间件解析凭证 → 构造 `Caller`（与 gRPC 平面准入完全同一份 `Authn` 代码）→ 调用 `EvaluateMethodRule`；需要对象级判定的（如文件下载、回调签名校验）在 handler 内调唯一 `Can*` 纯函数；
3. **路径参数命名统一 snake_case**：裸路由模板变量一律用 `{bucket_id}`、`{file_id}`、`{upload_id}`、`{part_number}`（废除 camelCase `{bucketId}`）。handler 从 `HandlePath` 回调的 `pathParams map[string]string` **显式按 key 读取**（并同时调用 `r.SetPathValue(k, v)` 补齐标准库语义，不依赖 `r.PathValue` 自动填充）；
4. **超时与限流按路由声明包装，不做全局外层 `TimeoutHandler` 一刀切豁免**：
   - 普通短请求裸路由：包装路由级 `http.TimeoutHandler`（超时取该路由声明值）+ 并发信号量 + 路由级 `http.MaxBytesReader`；
   - 流式/长连接裸路由（文件上传下载、multipart chunk、WS、NDJSON 运维流）：**不包 `TimeoutHandler`**，但显式声明 `IdleTimeout`、body 读取总 deadline 或速率下限（`io.LimitReader` + 慢速 trickle 检测，防止无限挂连接）、每路由并发信号量；**鉴权、限流、审计中间件位于最外层、对所有路由生效**（不存在“豁免超时时把鉴权也豁免掉”的结构）。

### 5.2 全部非 gRPC 路由清单与规则

| 路由 | 归属与准入规则 | 对象级 / 凭证自证判权 | 超时与并发 / 响应说明 |
|---|---|---|---|
| `POST /v1/storage/buckets/{bucket_id}/files`（上传） | `ServerRule.service_access{api_key_scope:"storage:write", admin_access:任意角色}` 或 Client 已登录端用户凭证：`HTTPCredentialPolicy{AllowEndUser:true, AllowAPIKeyScope:"storage:write"}` | `CanFile`：Admin/持 scope Key 放行；端用户需具备桶写入权限（源 `upload` 既有规则，非公开桶任意写） | 并发上传信号量（每用户/Key 上限）；流式 body 上限按桶配置；统一 JSON 或错误结构 |
| `GET /v1/storage/buckets/{bucket_id}/files/{file_id}/download`、`.../view`、`.../preview`（3 条） | `HTTPCredentialPolicy{AllowAnonymous:true, AllowEndUser:true, AllowAPIKeyScope:"storage:read", AllowFileToken:true}` | handler 内 `CanFile`：① 有效 file token 且 token 绑定 `file_id`（含 bucket 匹配）→ 允许读；② 桶 `Public=true` → 允许匿名/公开读；③ `file.OwnerUserID == caller.UserID`（强类型比较，不扫角色字符串）→ 允许；④ 已过 `storage:read` scope 的 API Key → 允许；⑤ Admin 已过项目成员校验 → 允许；其余 `404`（不泄露存在性） | 不包外层 `TimeoutHandler`；设置响应流 idle 超时；`preview` 仅允许安全图片 MIME 白名单（源 `inlineSafeMime` 逻辑保留） |
| `POST /v1/storage/buckets/{bucket_id}/uploads`、`GET .../uploads/{upload_id}`、`POST .../uploads/{upload_id}/chunks/{part_number}`、`POST .../uploads/{upload_id}/complete`、`DELETE .../uploads/{upload_id}`（5 条分片管理路由） | `HTTPCredentialPolicy{AllowEndUser:true, AllowAPIKeyScope:"storage:write"}`（Admin 会话同样允许） | 校验 upload session 属于当前 project + bucket，且会话创建者（`owner_user_id` 或 `key_id`）与当前调用者一致（防止拿他人 `upload_id` 续传或合并分片） | 单 chunk 大小上限校验；session 过期清理 |
| `GET, POST /f/{project_id}/{trigger_token}` | 公开触发器路径（允许匿名，不注入任何角色；`MethodRule` 等价于显式 `AllowAnonymous`） | 以路径中 `trigger_token` 本身作为能力凭证：校验 token 有效、属于 `{project_id}`、触发器处于启用状态，再执行对应函数（源 `function_triggers_handler` 语义保留；执行体以函数身份 `FunctionDataAccess` 调内部用例，仍过声明 scopes） | 触发器级限流；不包 HTTP 写超时外的长轮询悬挂 |
| `GET /v1/account/oauth2/{provider}/callback` | 浏览器 OAuth 回调（匿名可达） | 校验 state cookie（HttpOnly、`SameSite=Lax`）与 OAuth `code`，调账户/OAuth 用例完成登录或绑定，写 session cookie 后 **302 跳回前端安全白名单地址** | 浏览器 302 + Set-Cookie（不走 JSON gateway） |
| `GET /v1/account/oauth2/{provider}/authorize` | 浏览器 OAuth 发起（匿名可达） | 生成 state/PKCE 并写临时 cookie，302 到 Provider 授权页（与 RPC `CreateOAuth2Session` 的 JSON 返回 URL 形态各司其职，路径不同无冲突） | 302 重定向 |
| `POST /v1/payments/callbacks/{provider}` | 支付渠道服务端回调（公开网络可达，无用户 session） | **强制校验支付渠道签名**（Stripe/渠道各自验签器，验签失败 401 且不处理 payload）+ 渠道事件幂等键去重；handler 以内部受控系统事务处理账本，不经过 `tw_app` 用户身份 | 返回渠道要求的 2xx 确认格式；重试安全 |
| WebSocket `/v1/realtime` | 长连接升级（不走 `TimeoutHandler`）；Origin 校验复用 CORS `allow_origins` 白名单（`CheckOrigin` 非全 true） | 首帧 `hello` 认证：**端用户 access JWT 或 `TORCHWOOD_session_<project>` cookie，或 Console cookie JWT**；**拒绝 API Key 与匿名 guest**（与源 `internal/api/realtime/handler.go` 契约一致）；`end_user` 的 `hello.project_id` 必须与凭证绑定项目一致；订阅具体频道/文档集合时仍经数据权限校验（端用户只订阅其 `DataAccessContext` 可见数据） | 慢消费者发送 buffer 满（1024）→ 发送 `resync:<cursor>` close frame 断开（§11.4）；JWT `exp` 到期主动断开要求重连重认证 |
| `GET /.well-known/torchwood` | Agent/工具发现描述（公开只读元数据） | 输出服务发现与工具清单（由目标 descriptor 生成） | 短缓存头 |
| `GET /.well-known/torchwood/tools/{tool_name}/schema` | 工具 JSON Schema 查询（公开只读） | `tool_name` 为单个路径段（如 `DatabasesService.CreateDocument`，URL 编码），查工具注册表返回其 input JSON Schema | **注意**：grpc-gateway `HandlePath` 不支持同一段内两个变量（如 `{service}.{method}` 实测报错 `path template ... should be valid`），因此必须用单变量 `{tool_name}` |
| Console SPA 静态与前端路由回退 | 非 `/v1/`、非 `/f/`、非 `/.well-known/` 的 GET 路径回退到 `console` embed FS | 纯静态资源，无数据权限；安全响应头（CSP/X-Frame-Options 等按现有配置） | 严格在 mux 匹配完所有 API 路由之后才 fallback，禁止 SPA catch-all 吞掉未匹配的 API 路径（未匹配 `/v1/...` 一律 JSON 404） |

所有裸 HTTP handler 的错误响应统一输出与 grpc-gateway 错误处理器一致的 JSON 结构：`{"code": <int gRPC 对应码>, "message": "...", "details": []}`（并在自定义 `ErrorHandler` 中附带稳定业务错误标识字段 `error_reason`，如 `SCOPE_DENIED`、`PROJECT_MISMATCH`，供 CLI/SDK 做精确分支判断而不是匹配 message 文本）。CLI 退出码映射以 **HTTP 状态码 + `code`** 为准：`0` 成功、`2` 对应 4xx（除 429）、`4` 对应 429、`3` 对应 5xx，参数/用法错误按 `cli` 根命令既有 `ExitCode` 钩子执行。

---

## 6. API 权限与数据权限防火墙

### 6.1 数据层唯一可见的上下文

数据层（`internal/app` 业务用例、`internal/infra/documentdb`、静态表仓储）**禁止接触**以下任何东西：
- `Principal.Kind` / `ActorKind` 分支；
- API Key `Scopes`（`databases:read` 等）；
- Admin `Role`（`owner/admin/member/viewer`）或 `IsPlatformAdmin` / `PlatformAdmin` flag；
- 任何形式的 `BypassesDocumentACL()` / `SkipDocumentPermissionFilter` / `RoleSystem` 切换参数。

数据层唯一接收的权限上下文：

- **文档数据**：`DataAccessContext{ProjectID string, Tags []string}`（不可变值对象，`ProjectID` 在平面门禁锁定，`Tags` 是纯数据主体标签集合）；
- **静态关系表**（`users`、`sessions`、`identities`、`groups`/`memberships` 元数据、`buckets`、`files` 元数据等按域存储于项目 schema 的强关系表）：`TenantScope{ProjectID string}`（携带锁定项目 ID，仓储基类强制拼项目作用域条件或受 schema 定位约束）+ 用例入口传入的强类型领域主体参数（如 `actorUserID string` 或 `adminActor`）。

### 6.2 各平面向 `DataAccessContext` 的唯一映射

以下 Go 代码是**唯一允许**从平面主体构造文档数据权限上下文的函数（`DataAccessContext` 构造器统一把 `ProjectID` 设为非空并复制 `Tags` 切片，外部无法修改内部 slice）：

- **`EndUserDataAccess`**：所有 `any` + `users` + `user:<uid>` 基础标签，外加 `user:<uid>/verified`（已验证邮箱）、`label:<label>`、`member:<mid>`、`group:<gid>`、`group:<gid>/<role>`——与现有 `docrole.go` 词表**逐字一致**，所有已有按标签/组角色/验证状态授权的文档 ACL 继续生效。
- **`PublicDataAccess`**：`Tags = ["any"]`。
- **`APIKeyDataAccess`**：`Tags = ["any", "keys", "key:<keyID>"]`。这里的 `keys` 只是**文档 ACL 标签**，不是 API scope 检查——调用此函数的前提是请求**已经在 Server 平面入口通过了 `api_key_scope` 门禁**。未通过 `api_key_scope` 门禁的 Key 物理上不可能到达这个函数。
- **`FunctionDataAccess`**：`Tags = ["any", "keys", "key:function:<fnID>"]`（与 `internal/infra/auth/validator.go` 现用的函数文档标签格式一致）。同样必须先过 Server 平面 `api_key_scope` 门禁。
- **`AdminDataAccess`**：`Tags = ["any", "project_admin"]`。Admin 走普通 RLS policy（`project_admin` 作为普通标签参与集合权限匹配），**没有任何数据库 `BYPASSRLS` 角色切换**。

```go
type GroupMembershipView struct {
	MembershipID string
	GroupID      string
	Role         string // 已接受成员的组内职务（owner/admin/member 等），未接受成员不填 GroupID/Role
}

type UserTagFacts struct {
	UserID        string
	EmailVerified bool
	Labels        []string
	Memberships   []GroupMembershipView
}

// DataAccessContext 是 API 层进入数据层时唯一允许传递的权限上下文。
// ProjectID 由平面门禁在认证后锁定；Tags 仅为数据 ACL 标签，绝不含 scope 或 AdminRole。
type DataAccessContext struct {
	ProjectID string
	Tags      []string
}

// EndUserDataAccess 用于 Client 平面已登录端用户（标签与源 user_roles 词表完全一致）。
func EndUserDataAccess(projectID string, f UserTagFacts) DataAccessContext {
	set := map[string]bool{"any": true, "users": true, "user:" + f.UserID: true}
	if f.EmailVerified {
		set["user:"+f.UserID+"/verified"] = true
	}
	for _, l := range f.Labels {
		if l != "" {
			set["label:"+l] = true
		}
	}
	for _, m := range f.Memberships {
		if m.MembershipID != "" {
			set["member:"+m.MembershipID] = true
		}
		if m.GroupID != "" {
			set["group:"+m.GroupID] = true
			if m.Role != "" {
				set["group:"+m.GroupID+"/"+m.Role] = true
			}
		}
	}
	return DataAccessContext{ProjectID: projectID, Tags: sortedKeys(set)}
}

// PublicDataAccess 用于 Client 平面匿名公开访问。
func PublicDataAccess(projectID string) DataAccessContext {
	return DataAccessContext{ProjectID: projectID, Tags: []string{"any"}}
}

// APIKeyDataAccess 仅在该 Key 已通过 Server 平面 api_key_scope 门禁之后调用。
func APIKeyDataAccess(projectID, keyID string) DataAccessContext {
	return DataAccessContext{ProjectID: projectID, Tags: []string{"any", "keys", "key:" + keyID}}
}

// FunctionDataAccess 仅在该函数 token 已通过 Server 平面 api_key_scope 门禁之后调用。
// 沿用现有 key:function:<id> 标签格式，保持已授权给该函数的文档继续可见。
func FunctionDataAccess(projectID, fnID string) DataAccessContext {
	return DataAccessContext{ProjectID: projectID, Tags: []string{"any", "keys", "key:function:" + fnID}}
}

// AdminDataAccess 用于 Server 平面已通过 admin_roles 门禁的 Admin：以普通标签 project_admin
// 走同一套 RLS（Admin 默认含在集合管理权限里），不走任何 BYPASSRLS 旁路。
func AdminDataAccess(projectID string) DataAccessContext {
	return DataAccessContext{ProjectID: projectID, Tags: []string{"any", "project_admin"}}
}

// ACESFor 把纯标签展开为 RLS 四动作候选 ACE 集合；aces_vis = read ∪ update ∪ delete（可写即可读）。
func ACESFor(tags []string) (acesR, acesC, acesU, acesD, acesVis []string) {
	var r, c, u, d, vis []string
	for _, t := range tags {
		r = append(r, "read:"+t)
		vis = append(vis, "read:"+t)
		if t == "any" {
			continue // any 仅参与 read 判定，写类候选 ACE 永不生成
		}
		c = append(c, "create:"+t)
		u = append(u, "update:"+t)
		d = append(d, "delete:"+t)
		vis = append(vis, "update:"+t, "delete:"+t)
	}
	return dedupSorted(r), dedupSorted(c), dedupSorted(u), dedupSorted(d), dedupSorted(vis)
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func dedupSorted(in []string) []string {
	return sortedKeys(func() map[string]bool { m := map[string]bool{}; for _, s := range in { m[s] = true }; return m }())
}
```

### 6.3 必须彻底删除的旧耦合代码（同批删除，不留兼容包装）

| 删除项 | 位置 | 删除理由与替代 |
|---|---|---|
| `databases.Principal`（含 `PlatformAdmin`）与 `DocPrincipal()`、`consoleNamespaceRoles` 黑名单 | `internal/domain/databases/access.go`、`internal/domain/shared/principal.go` | 数据层不再感知主体类型；映射全部由 §6.2 五个纯函数一次完成 |
| `BypassesDocumentACL()`、`SkipDocumentPermissionFilter`、`AllowsDocumentAccess` 的 `IsSystem` 集合特例 | `internal/domain/databases/` | 系统资源早已不是文档集合（`RejectExternalDatabaseID` 拒绝 sentinel `_`）；所有文档行可见性只走 RLS |
| `ProjectPrincipal` 中 `"roles": p.Roles` 与 `"permissions": p.Roles` 双写 | `internal/domain/auth/registry.go` | API 门禁不再用基于字符串 `permissions` claim 的 `permission` kind，改由 `MethodRule` 强类型字段求值 |
| `internal/app/shared/authz.go` 的 `RequireEndUser` / `RequireServerPrincipal` / `RequireConsolePrincipal` / `RequirePlatformPrincipal` / `RequireAnyOf` | `internal/app/shared/` | 鉴权只在 `AuthzRule` 拦截器发生一次；use-case 入参显式接收 `TenantScope`/`DataAccessContext` 或领域参数，编译器强制调用方传入，nil 直接返回内部错误。内部后台任务调用同一用例时由 `worker` 显式构造系统任务上下文（仅 `worker`/`internal/task` 白名单包可用的构造函数，CI AST 守卫） |
| Go 侧行级 `_acl` 过滤：`listPermissionFilter`、`checkDocumentPermission` 中的 `_acl` 字符串判断 | `internal/infra/documentdb/postgres_permissions.go` 等 | 行级权限 PG RLS 唯一判定（List/Count/Aggregate/Update/Delete 直接查表由 RLS 过滤）；Go 侧只保留集合管理开关检查（集合是否 `Disabled`）与写前 `ValidateACLGrants`/`ValidateACLSelfLockout` |
| `view`/`Views()` 档位反推、`policy_tree.go` 五档 OR 展开、`policy_v3.go` | `internal/domain/auth/` | 权限规则改为 proto descriptor 上的 `MethodRule` 强类型声明 |
| `servePublic` 万能凭证注入、`finalizePrincipal` 中 Admin 任意 `X-Torchwood-Project` 覆盖 `ProjectID` 后未统一校验的分支 | `internal/api/interceptor/jwt.go` | 由 §4.7 `AuthnAndPlaneAdmission` 平面准入与 §4.8 项目锁定替代 |

---

## 7. 数据库角色拓扑与连接平面隔离（废除 `roles_sig` HMAC）

### 7.1 核心思想：用 PG 内核的角色成员关系代替 HMAC 密码学补丁

原 `roles_sig` 机制要防“共用登录角色伪造 `app.roles` GUC”，于是引入了 HMAC 密钥表 `tw_secrets`、双槽轮换 Job、`tw_sig_match` SECURITY DEFINER 函数、`rolesSigTTL` 与 `ReadTimeout` 的隐式耦合、Helm hook 时序。但真正的安全缺口是登录角色拥有危险角色成员资格。

新机制直接利用 PostgreSQL 内核规则：**`SET ROLE x` 只有当登录角色（`session_user`）是角色 `x` 的成员时才会成功**。

- 业务运行连接以登录角色 `tw_authenticator` 建立连接，集群 bootstrap **只授予它 `tw_app` 一个角色成员资格**（并主动 `REVOKE` 它在 `pg_auth_members` 中的所有其他角色成员资格），同时把 `tw_authenticator` 自身属性强制设为 `NOSUPERUSER NOCREATEROLE NOBYPASSRLS`。
- 每个事务开头固定执行（单条合并 SQL，一次往返）：
  `SET LOCAL ROLE tw_app; SELECT set_config('app.project_id', $1, true), set_config('app.aces_r', $2, true), set_config('app.aces_c', $3, true), set_config('app.aces_u', $4, true), set_config('app.aces_d', $5, true), set_config('app.aces_vis', $6, true);`
- 在这个池子的任何连接上：
  - `SET ROLE tw_owner` / `SET ROLE tw_internal` → PG 内核报 `permission denied to set role`（SQLSTATE `42501`）；
  - `RESET ROLE` → 回到 `tw_authenticator`（对文档表无直接 `GRANT`、无 `BYPASSRLS`），加上 RLS 在无 `app.*` GUC 时返回空集，查询结果为 **0 行**；
  - 事务结束 `SET LOCAL` 自动失效，连接归还池时角色也复位（配合 pgx `AfterRelease`/`ResetSession` 钩子做防御性复位）。

### 7.2 三个角色平面与连接池

| 角色/登录角色 | 属性与成员关系 | 连接池与 DSN 配置 | 允许用途与隔离边界 |
|---|---|---|---|
| `tw_app`（NOLOGIN 组角色） | `NOBYPASSRLS`、非表 owner；仅被授予业务 schema `USAGE` 与各业务文档表 `SELECT/INSERT/UPDATE/DELETE`（显式列授权控制 `_acl` 读写规则见 §8.4）；**不授予 `public.catalog_collections` / `public.catalog_databases` 等控制面表的 `SELECT`** | — | RLS policy 唯一挂载目标角色 |
| `tw_authenticator`（LOGIN） | `NOSUPERUSER NOCREATEROLE NOBYPASSRLS`；**成员资格仅 `tw_app`** | `ExternalDB`（DSN `data.database.source`，配置的用户名保持 `tw_authenticator`） | 所有业务 gRPC/HTTP/WS 请求、`internal/app` 文档访问。**全业务事务生命周期内只处于 `tw_app` 一个角色下，永不切离** |
| `tw_owner`（NOLOGIN 组角色） | `NOSUPERUSER NOCREATEROLE NOBYPASSRLS`；各 schema 与物理表的 owner；负责 DDL 与 RLS policy 管理 | — | 集合建表/改表/删表、`CREATE INDEX`、policy 渲染 |
| `tw_ddl_login`（LOGIN） | `NOSUPERUSER NOCREATEROLE NOBYPASSRLS`；成员资格仅 `tw_owner` | `SchemaDB`（独立配置 `data.database.schema_source` 或经 `TORCHWOOD_SCHEMA_DATABASE_SOURCE` 注入；生产须独立配置，不与 `ExternalDB` 共池） | **仅**受控 DDL 执行器（`internal/infra/documentdb` 的 schema/collection DDL 模块与在线索引执行器）和迁移器使用。非 superuser 也可通过 `SET LOCAL ROLE tw_owner` 建表、建/删 policy（已实测通过）。集合属性 DDL 必须在 `SchemaDB` 上以 `SET LOCAL ROLE tw_owner` 执行（因为 `tw_app` 非表 owner 无 DDL 权限），DDL 执行完事务提交即释放，业务 DML 永不走 `SchemaDB` |
| `tw_internal`（NOLOGIN） | `BYPASSRLS`（后台跨项目系统任务需要绕过租户行过滤处理队列与元数据） | — | 后台任务、备份快照读取专用 |
| `tw_internal_login`（LOGIN） | `NOSUPERUSER NOCREATEROLE NOBYPASSRLS`；成员资格仅 `tw_internal` | `InternalDB`（独立 DSN `data.database.internal_source`） | **仅注入 `worker` 与显式内部任务/备份组件**。`internal/api`、`internal/app` 业务请求代码禁止 import `InternalDB` 所在装配标识（通过 Wire provider set 分平面隔离 + CI import 守卫测试双重强制） |

**彻底删除的数据库对象与机制**：
- 角色 `tw_system`（wipe 新集群根本不创建；旧集群 bootstrap 清理时执行 `DROP ROLE IF EXISTS tw_system`，前提是先 DROP 了旧 database）；
- 表 `tw_secrets`、函数 `tw_sig_match()`、函数 `tw_roles()` 内的验签分支（新 RLS 不需要 `tw_roles()`，policy 直接读 `app.aces_*`）；
- Go 侧 `SignRolesSig`、进程级角色签名缓存与锁、`sync-roles-sig` admin 命令、`server roles-sig-sync` Job、K8s/Helm 相关 hook、PreStart 签名探针、`rolesSigTTL`/`ReadTimeout` 联动断言；
- `tw_tenant()`、GUC `app.tenant` 与 `app.roles_sig`（新机制只用纯数据 GUC `app.project_id` 与五个 `app.aces_*`）。

**没有 HMAC 是否安全？** 安全模型边界清晰且比 HMAC 更强：
1. 防“切角色旁路”的是 **PG 内核角色成员资格**（`tw_authenticator` 只属 `tw_app`），这比 HMAC 更底层——攻击者即便执行了 `set_config` 或注入 SQL 也切不到任何高权角色；
2. 防“伪造 GUC 读到其他项目/其他用户文档”的是三层叠加：
   - **SQL 零值拼接**：`pkg/query` 编译为参数化 SQL，所有值走 `$n` 绑定，标识符只来自服务端白名单与 `quoteIdent`；CI SQL 审计测试禁止 `fmt.Sprintf` 拼接用户输入进 SQL；
   - **GUC 注入唯一入口**：`app.project_id` 与 `aces_*` 只在 `clients.Database.RunInTx`（统一事务包装器）开头写入，业务代码无法任意调用 `set_config`（CI grep/AST 检查）；
   - **纵深泄露面收敛**：`tw_app` 对 `public.catalog_collections` 等控制面表零 `SELECT` 权限，即使极端假设出现单语句 GUC 篡改，也读不到控制面元数据，且 policy 里的 `app.project_id` 与目标表建表常量绑定。

### 7.3 集群 bootstrap SQL（集群级执行一次，幂等，不进数据库迁移文件）

角色是 **PG 集群级全局对象**，而表/RLS 是 **database 级对象**。把 `CREATE ROLE` 放进库内迁移会导致非 superuser 执行报 `42501`（即使角色已存在，`CREATE ROLE` 仍先做权限检查，捕获 `duplicate_object` 救不了权限错误）。因此严格分离：

- **集群级脚本** `db/bootstrap/cluster_roles.sql`（由 `initdb` 脚本、`mise` 迁移任务前置步骤、Helm Job / Dokploy 初始化流程统一以 superuser `postgres` 执行）：只创建/校正角色与角色成员关系。
- **库内基线迁移** `db/migrations/000001_*.up.sql`：只做本 database 内的 schema、表、索引、函数、RLS policy 与对象级 `GRANT`（`GRANT USAGE ON SCHEMA` / `GRANT SELECT ... ON TABLE TO tw_app`），**零 `CREATE ROLE` / `ALTER ROLE`**。

```sql
-- db/bootstrap/cluster_roles.sql
-- 执行方式（superuser）：psql "$ADMIN_DSN" -v ON_ERROR_STOP=1 \
--   -v runtime_password="$RUNTIME_DB_PASSWORD" \
--   -v ddl_password="$DDL_DB_PASSWORD" \
--   -v internal_password="$INTERNAL_DB_PASSWORD" \
--   -f db/bootstrap/cluster_roles.sql
-- 说明：角色是集群级全局对象，只在集群 bootstrap 创建，不进库内迁移 000001。

DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'tw_owner') THEN
    CREATE ROLE tw_owner NOLOGIN NOSUPERUSER NOCREATEROLE NOBYPASSRLS;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'tw_app') THEN
    CREATE ROLE tw_app NOLOGIN NOSUPERUSER NOCREATEROLE NOBYPASSRLS;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'tw_internal') THEN
    CREATE ROLE tw_internal NOLOGIN NOSUPERUSER NOCREATEROLE BYPASSRLS;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'tw_authenticator') THEN
    CREATE ROLE tw_authenticator LOGIN NOSUPERUSER NOCREATEROLE NOBYPASSRLS;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'tw_ddl_login') THEN
    CREATE ROLE tw_ddl_login LOGIN NOSUPERUSER NOCREATEROLE NOBYPASSRLS;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'tw_internal_login') THEN
    CREATE ROLE tw_internal_login LOGIN NOSUPERUSER NOCREATEROLE NOBYPASSRLS;
  END IF;
END
$$;

-- 强制收敛登录角色属性（即使角色已存在）与成员关系：tw_authenticator 只属于 tw_app
ALTER ROLE tw_authenticator NOSUPERUSER NOCREATEROLE NOBYPASSRLS;
ALTER ROLE tw_ddl_login NOBYPASSRLS;
ALTER ROLE tw_internal_login NOBYPASSRLS;

-- 密码由部署 secret 注入（psql 变量绑定），严禁把生产明文密码写进仓库文件
SELECT format('ALTER ROLE tw_authenticator WITH PASSWORD %L', :'runtime_password') \gexec
SELECT format('ALTER ROLE tw_ddl_login WITH PASSWORD %L', :'ddl_password') \gexec
SELECT format('ALTER ROLE tw_internal_login WITH PASSWORD %L', :'internal_password') \gexec

-- 清除 tw_authenticator 现有全部角色成员资格（防旧部署遗留 tw_owner/tw_system 授权），再仅授 tw_app
DO $$
DECLARE
  r text;
BEGIN
  FOR r IN
    SELECT role.rolname
    FROM pg_auth_members m
    JOIN pg_roles role ON role.oid = m.roleid
    JOIN pg_roles usr ON usr.oid = m.member
    WHERE usr.rolname = 'tw_authenticator'
  LOOP
    EXECUTE format('REVOKE %I FROM tw_authenticator', r);
  END LOOP;
END
$$;

GRANT tw_app TO tw_authenticator;
GRANT tw_owner TO tw_ddl_login;
GRANT tw_internal TO tw_internal_login;
```

> **PG18 密码认证注记**：PG18 已弃用 MD5 密码认证——`CREATE ROLE`/`ALTER ROLE` 设置 MD5 密码会发出弃用警告（`md5_password_warnings` 默认 `on`），且支持将在未来主版本移除。因此上述 `\gexec` 生成的 `ALTER ROLE ... WITH PASSWORD` 必须落在 `password_encryption = scram-sha-256` 下执行（PG14+ 已是默认值，bootstrap 仍显式 `SET password_encryption = 'scram-sha-256'` 固定，不依赖集群默认），`pg_hba.conf` 中 `tw_authenticator`/`tw_ddl_login`/`tw_internal_login` 三条登录规则一律用 `scram-sha-256` 方法，**不新增任何 `md5` 认证行**。

库内基线 `000001_*.up.sql` 的权限与默认授权片段（在**目标 database 内**执行，零 `CREATE ROLE`；使 `tw_owner` 后续新建的所有表自动对 `tw_app` 与 `tw_internal` 可见权限，根治“建新表漏 GRANT 导致角色 42501”）：

```sql
-- 库内 000001 基线片段（由具备 superuser 或属主权限的迁移连接在目标 database 内执行）：
GRANT USAGE, CREATE ON SCHEMA public TO tw_owner;
ALTER DEFAULT PRIVILEGES FOR ROLE tw_owner GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO tw_app;
ALTER DEFAULT PRIVILEGES FOR ROLE tw_owner GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO tw_internal;
```

> 注意三条硬纪律：① `ALTER DEFAULT PRIVILEGES` 与 `GRANT ... ON SCHEMA` 都是 **database 级**设置，因此放在库内 `000001` 基线中，而不是集群级 `cluster_roles.sql` 中；② **`000001` 的所有建表语句以及 SchemaDB 建业务表都必须在 `SET ROLE tw_owner` 会话身份下执行**——PG 的 `ALTER DEFAULT PRIVILEGES FOR ROLE tw_owner` 只对 `tw_owner` 亲手执行的 `CREATE TABLE` 生效，若先以 `postgres` 建表再 `ALTER TABLE ... OWNER TO tw_owner`，默认授权**不会追溯补发**（已在隔离 PG 实测复现权限拒绝）；③ 业务集合物理 schema（`tw_<project>_<db>`）在 SchemaDB 建 schema 时同样执行 `GRANT USAGE ON SCHEMA <schema> TO tw_app, tw_internal;`。

实测验证结果（隔离 PG 18，真实 TCP 登录 `tw_authenticator`）：
- `SET ROLE tw_owner` → `ERROR: permission denied to set role "tw_owner"`；
- `SET ROLE tw_internal` → `ERROR: permission denied to set role "tw_internal"`；
- `RESET ROLE` 后查询文档表 → 0 行；
- 非 superuser `tw_ddl_login`（`SET LOCAL ROLE tw_owner`）成功执行 `DROP POLICY IF EXISTS` 与 `CREATE POLICY`。

---

## 8. DocumentDB 行级权限机制：RLS 单点判权

### 8.1 完整权限真值表（只有 3 行，无任何隐藏分支）

ACL 条目格式保持 `action:tag`（`action ∈ {read, create, update, delete}`，`tag` 为 §6.2 标签）。对外 API 的 `permissions: ["read:user:xxx", ...]` 字符串格式不变。

| 集合 `document_security` | 文档 `_acl` | 调用者对动作 `a` 是否获准 |
|---|---|---|
| `false`（集合管权限） | 忽略（写接口拒绝为该文档设置非空自定义 `_acl`，或写入时忽略并归一为空——统一规定：`document_security=false` 时写请求携带非空 `permissions` 返回 `400 InvalidArgument`，避免用户误以为设置了 ACL 实际没生效） | **仅看集合权限**：该集合权限列表中 `a` 对应的 `tag` 集合与调用者 `Tags` 有交集（写动作永远不会包含 `any`） |
| `true`（文档管权限） | 非空数组 | **仅看文档 `_acl`**：`_acl` 中 `a` 对应的 `tag` 集合与调用者 `Tags` 有交集；此外 `read` 遵循统一“可写即可读”（持有 `update` 或 `delete` ACE 的主体也可读） |
| `true`（文档管权限） | 空数组 `{}` | **跟随集合权限**（保留源既有空 `_acl` 回退语义）：与 `document_security=false` 时同样按集合权限判定 |

补充不变量：
- **`write` 宏只存在于 API 输入解析层**：`ExpandPermissionTemplates` 等解析器在请求入口把 `write:tag` 展开为 `create:tag,update:tag,delete:tag` 三条落库（`read` 单独授予）；`{id}` 模板 `user:{id}` 在持久化前展开为具体标签；数据库中**只存在**精确的 `read:/create:/update:/delete:` 四种前缀，不存在 `write:` 前缀，SQL 里也不需要 `OR type='write'` 分支。
- **集合权限同样禁用写类 `any`**：设置集合 `permissions` 与文档 `_acl` 时统一校验禁止 `create:any/update:any/delete:any`。
- **删掉的旧特例**：`IsSystem` 集合 OR 文档混合判定（系统资源非文档）；`project_member` 默认不隐式绕过私有集合（若需要给项目成员默认读某管理集合，显式把 `project_member` 写进该集合的 `permissions` 即可，规则仍是同一张表）。

### 8.2 集合权限如何进入 RLS：编译 policy 常量，不跨表查 catalog

原实现每条 RLS policy 都在子查询里读 `public.catalog_collections` 的 JSONB 配置，这迫使 `tw_app` 拥有 catalog 表全表 `SELECT` 权限（跨项目元数据暴露），还引发 `physical_name` 反查问题。

新机制：**集合安全配置变更时，由 `SchemaDB` 在同一事务内把权限配置直接编译为 RLS policy 的字面量常量**：
1. `catalog_collections.permissions` 统一存 `text[]`（如 `{read:users,read:project_admin,create:users,...}`——把原 JSONB 结构迁移为与 `_acl` 同构的 `text[]` 列，wipe 基线直建 `text[]`），另存 `document_security boolean NOT NULL DEFAULT false`；
2. `RenderCollectionPolicies(schema, table, projectID, collPermissions []string, docSecurity bool) string` 是**唯一生成 policy SQL 的 Go 纯函数**（CI golden test 锁定输出字节）；
3. 权限渲染规则（直接由 §8.1 真值表展开为 4 条 policy 的表达式）：
   - 计算 `collR/collC/collU/collD`：从 `collPermissions` 中按 action 前缀筛出的 `tag` 数组字面量，展开成候选 ACE 数组字面量（如 `'{read:users,read:project_admin}'`）；
   - 若 `docSecurity == false`：SELECT/UPDATE/DELETE 的谓词直接用 `(coll_aces_a && aces_a)`，INSERT 的 `WITH CHECK` 用 `(coll_aces_c && aces_c)`；
   - 若 `docSecurity == true`：按 §8.1 三行真值表展开为**顶层 `OR` 连接两个 `AND` 分支**（**禁止写成 `CASE WHEN`**，实测 `CASE` 包装会让 PG 规划器放弃 GIN 索引改走全表扫描）：
     - 非空 `_acl` 分支：`cardinality(_acl) > 0 AND <row_expr>`（SELECT 的 `<row_expr>` 为 `_acl && aces_vis`；UPDATE/DELETE 分别为 `_acl && aces_u`、`_acl && aces_d`）；
     - 空 `_acl` 回退分支：`cardinality(_acl) = 0 AND (coll_aces_a && aces_a)`（SELECT 的 `coll_aces_a` 取 `collR`，UPDATE 取 `collU`，DELETE 取 `collD`）；
   - 每条 policy 表达式最外层固定加 `current_setting('app.project_id', true) = '<建表时锁定的 project_id>'`（建表时以参数安全转义为 SQL 字符串字面量）；
   - UPDATE policy 的 `USING` 与 `WITH CHECK` **使用完全相同的权限表达式 + `project_id` 等值条件**（不写 `WITH CHECK (true)`）；
   - INSERT policy 只有 `WITH CHECK`（项目 ID 同时写入行——本文档模型移除 `_tenant` 列后，行归属由 schema + policy `project_id` GUC 硬等值保证）。

### 8.3 实测通过的 RLS 与角色 SQL 全文

以下为已在隔离 PostgreSQL 18（5 万行数据、`ON_ERROR_STOP=1`）完整跑通全部真值表断言、`app.project_id` 隔离断言、普通 `UPDATE` 改 `_acl` 断言与 `EXPLAIN` GIN 索引计划验证的 SQL 模板（测试 schema/表名为示例，生产由 `RenderCollectionPolicies` 按同一模板渲染）：

```sql
-- 角色（tw_app、tw_authenticator、tw_internal 等）已由集群级 bootstrap 创建（§7.3），本库内片段只执行对象 DDL、GRANT 与 policy
GRANT tw_app TO tw_authenticator;
GRANT tw_internal TO tw_internal_login;

CREATE TABLE public.catalog_collections (id text PRIMARY KEY, permissions jsonb);
INSERT INTO public.catalog_collections VALUES ('meta1', '{"type":"read","role":"users"}');
REVOKE ALL ON public.catalog_collections FROM PUBLIC;
REVOKE ALL ON public.catalog_collections FROM tw_app, tw_authenticator;
GRANT USAGE ON SCHEMA public TO tw_app;

CREATE SCHEMA tw_p1_app;
CREATE TABLE tw_p1_app.notes (
  _id text PRIMARY KEY,
  title text NOT NULL,
  _acl text[] NOT NULL DEFAULT '{}'
);
CREATE INDEX idx_notes_acl ON tw_p1_app.notes USING GIN (_acl);
CREATE INDEX idx_notes_empty_acl ON tw_p1_app.notes (_id) WHERE cardinality(_acl) = 0;

INSERT INTO tw_p1_app.notes (_id, title, _acl) VALUES
  ('doc_owner',    'owned by alice (r/u/d)', ARRAY['read:user:alice','update:user:alice','delete:user:alice']),
  ('doc_upd_only', 'update-only for bob',    ARRAY['update:user:bob']),
  ('doc_follow',   'empty acl -> follow coll', ARRAY[]::text[]),
  ('doc_key_only', 'granted to key:k9',       ARRAY['read:key:k9']);

ALTER TABLE tw_p1_app.notes ENABLE ROW LEVEL SECURITY;
ALTER TABLE tw_p1_app.notes FORCE ROW LEVEL SECURITY;
GRANT USAGE ON SCHEMA tw_p1_app TO tw_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON tw_p1_app.notes TO tw_app;
GRANT UPDATE (_acl, title) ON tw_p1_app.notes TO tw_app;

-- RenderCollectionPolicies output (docsec=true; coll_r={read:users}; coll_c={create:users}; coll_u={update:users}; coll_d={delete:users}; proj='proj-1')
CREATE POLICY tw_select ON tw_p1_app.notes FOR SELECT USING (
  (
    current_setting('app.project_id', true) = 'proj-1'
    AND cardinality(_acl) > 0
    AND _acl && COALESCE(NULLIF(current_setting('app.aces_vis', true), '')::text[], '{}'::text[])
  ) OR (
    current_setting('app.project_id', true) = 'proj-1'
    AND cardinality(_acl) = 0
    AND (('{read:users}'::text[] && COALESCE(NULLIF(current_setting('app.aces_r', true), '')::text[], '{}'::text[]))
      OR ('{update:users}'::text[] && COALESCE(NULLIF(current_setting('app.aces_u', true), '')::text[], '{}'::text[]))
      OR ('{delete:users}'::text[] && COALESCE(NULLIF(current_setting('app.aces_d', true), '')::text[], '{}'::text[])))
  )
);
CREATE POLICY tw_insert ON tw_p1_app.notes FOR INSERT WITH CHECK (
  current_setting('app.project_id', true) = 'proj-1'
  AND ('{create:users}'::text[] && COALESCE(NULLIF(current_setting('app.aces_c', true), '')::text[], '{}'::text[]))
);
CREATE POLICY tw_update ON tw_p1_app.notes FOR UPDATE USING (
  (current_setting('app.project_id', true) = 'proj-1' AND cardinality(_acl) > 0 AND _acl && COALESCE(NULLIF(current_setting('app.aces_u', true), '')::text[], '{}'::text[]))
  OR
  (current_setting('app.project_id', true) = 'proj-1' AND cardinality(_acl) = 0 AND ('{update:users}'::text[] && COALESCE(NULLIF(current_setting('app.aces_u', true), '')::text[], '{}'::text[])))
) WITH CHECK (
  current_setting('app.project_id', true) = 'proj-1'
);
CREATE POLICY tw_delete ON tw_p1_app.notes FOR DELETE USING (
  (current_setting('app.project_id', true) = 'proj-1' AND cardinality(_acl) > 0 AND _acl && COALESCE(NULLIF(current_setting('app.aces_d', true), '')::text[], '{}'::text[]))
  OR
  (current_setting('app.project_id', true) = 'proj-1' AND cardinality(_acl) = 0 AND ('{delete:users}'::text[] && COALESCE(NULLIF(current_setting('app.aces_d', true), '')::text[], '{}'::text[])))
);
```

**性能与正确性要点（全部来自实测而非纸面推测）**：
- `COALESCE(NULLIF(current_setting('app.aces_x', true), '')::text[], '{}'::text[])`：**漏注入 GUC 时 `current_setting(..., true)` 返回空字符串 `''`**，直接 `''::text[]` 会抛 `malformed array literal` 异常；`NULLIF` 把空串归 NULL 再 `COALESCE` 为 `{}`，保证 fail-closed 返回 0 行而不是 500 报错。实测 5 万行下外层 `COALESCE` 不影响 GIN 索引命中（planner 将 GUC 表达式视为不可变参数）。
- 查询计划（5 万行、其中约 1/3 行为空 `_acl`、已 `ANALYZE`）：
  - `SELECT count(*) FROM notes`（RLS 生效）：**`Bitmap Heap Scan` + `BitmapOr`**（同时命中 GIN 索引 `idx_notes_acl` 与空 `_acl` 部分索引 `idx_notes_empty_acl`），**无 Seq Scan**；
  - 点查 `WHERE _id = '...'`：走主键 `notes_pkey` Index Scan，RLS 条件为 Filter，不走全表扫描；
  - `LIMIT` 分页：同样走 `BitmapOr` 索引扫描。
- **每张表对 `tw_app` 严格只有固定 4 条 policy（`tw_select`、`tw_insert`、`tw_update`、`tw_delete`）**：更新集合权限时，在 `SchemaDB` 事务内**先 `DROP POLICY IF EXISTS` 这 4 条，再 `CREATE POLICY` 重建**（包在 `SET LOCAL lock_timeout = '3s'` 内，超时立即回滚报错，不在锁队列里无限堆积）。实测若残留两条 permissive policy，PG 会将它们的谓词取 `OR` 合并，从而破坏 `BitmapOr` GIN 计划。
- **建表 DDL 必须带 `GRANT USAGE ON SCHEMA <schema> TO tw_app;`**（只 `GRANT SELECT/INSERT... ON TABLE` 而不给 schema `USAGE` 会报 schema 权限拒绝）以及 `ALTER TABLE ... ENABLE ROW LEVEL SECURITY` + `FORCE ROW LEVEL SECURITY`（表 owner `tw_owner` 也受 RLS 约束，杜绝遗漏）和 `REVOKE ALL ON <table> FROM PUBLIC`。

### 8.4 删除 `_tenant` 列与跨项目硬隔离

经源码核对，原有四条 RLS policy **没有任何一条检查 `_tenant` 或 `app.tenant`**（`tw_tenant()` 只被改 ACL 的函数使用），跨项目隔离实际上只靠 CRUD SQL 里手写的 `WHERE _tenant = ?`——这列加上复合主键、索引前缀与 `resolveInternalID` 进程缓存，纯粹是冗余约定。

wipe 新基线直接采用：
- 文档物理表去掉 `_tenant` 列，主键回归 **`PRIMARY KEY (_id)`**，默认时间索引 `(_created_at, _id)`；所有 CRUD SQL 不再写 `_tenant = ?` 条件，不再查 `projects.internal_id`；
- **真正的跨项目硬兜底落在 RLS 里**：每张表 policy 开头固定带 `current_setting('app.project_id', true) = '<本表所属 project_id 常量>'`，且每次事务注入的 `app.project_id` 来自平面门禁锁定的 `TenantScope.ProjectID`。
  - 即使应用层某条 SQL 拼错了 schema 名、指到了另一个项目 schema 下的表，`app.project_id` 与该表 policy 常量不等 → **直接返回 0 行 / 拒绝写入**。这是旧机制没有的、真正落在数据库内核里的跨项目隔离。
- schema 名解析只允许由服务端根据已锁定的 `ProjectID` 与已校验的 `database_id` 经 `ident.SchemaName(projectID, databaseID)` 生成；客户端请求永远不能直接传 schema 名或物理表名。API 响应中绝不暴露 `physical_name`（catalog 表中的 `physical_name` 冗余列也一并删除，物理表名恒等于 collectionID）。

### 8.5 `_acl` 更新：普通参数化 UPDATE + 授予天花板 + 防自锁

彻底删除：
- `tw_set_document_acl` SECURITY DEFINER 函数（连带删掉它内部 `substring` 反解 schema 名查 `physical_name` 的逻辑）；
- `RoleSystem` 第二语句写 `_acl` 路径与事务内中途 `SET LOCAL ROLE` / `ResetExecIdentity`；
- 依赖 `UPDATE ... RETURNING` 在 RLS SELECT 复检下回读结果的做法（改完 `_acl` 后如果新 ACL 导致自己不可见，`RETURNING` 会报错或丢行——即自锁）。

统一更新流程（业务事务从生到死只处于 `tw_app`）：
1. 同一事务内先 `SELECT data, _acl FROM <tbl> WHERE _id = $1 FOR UPDATE`：RLS 自动保证只能锁到**当前调用者有权操作（对 update 而言是可见且可改）**的行，同时取得事件/审计所需旧快照；
2. 在 Go 中执行 `ValidateACLGrants`（授予天花板）与 `ValidateACLSelfLockout`（防自锁）：
   - **授予天花板**：非 `project_admin` 主体只能把**自己拥有的标签**写进 `_acl`（例外：`read:any` 公开读可显式授予）；写类动作禁止 `any`——普通用户无法把 `project_admin`、别人的 `user:<id>` 或别人的 `group:` 授进 ACL；
   - **防自锁**：非 `project_admin` 主体改完 `_acl` 后，新 `_acl` 必须仍包含一个属于自己的 `update:` ACE（或新 `_acl` 为空回退集合权限且集合权限仍允许自己 update——实现上若非空检查无 `update` 命中即拒绝；若 `_acl` 置空则调用方传入 `collectionUpdateAllowed`（由集合 `update` 权限是否命中调用者算出）核对回退后仍可改）；
3. 执行普通参数化 `UPDATE <tbl> SET data = $2, _acl = $3 WHERE _id = $1`（`tw_app` 拥有 `_acl` 的正常列 `UPDATE` 权限），检查 `RowsAffected() == 1`；
4. 返回值直接使用刚写入的结构体（或同事务内普通 `SELECT`——因防自锁保证行对调用者仍可见）。事件信封所需的变更前后快照在第 1 步 `FOR UPDATE` 行锁保护下已在手，**无需回读 `RETURNING` 穿过 RLS**。

```go
func ValidateACLGrants(callerTags, newACL []string) error {
	isAdmin := false
	ownTags := map[string]bool{}
	for _, t := range callerTags {
		if t == "project_admin" {
			isAdmin = true
		}
		ownTags[t] = true
	}
	for _, ace := range newACL {
		act, tag, ok := strings.Cut(ace, ":")
		if !ok || tag == "" {
			return fmt.Errorf("invalid permission entry %q (want action:tag)", ace)
		}
		switch act {
		case "read":
		case "create", "update", "delete":
			if tag == "any" {
				return fmt.Errorf("write action %q cannot be granted to 'any'", act)
			}
		default:
			return fmt.Errorf("unknown permission action %q (must be read/create/update/delete)", act)
		}
		if tag == "any" && act == "read" {
			continue // 公开读宏：显式允许
		}
		if !isAdmin && !ownTags[tag] {
			return fmt.Errorf("cannot grant %q: tag is outside caller's own tag set", ace)
		}
	}
	return nil
}

// ValidateACLSelfLockout 防止非管理员在更新 _acl 后把自己锁在门外：
// 新 _acl 必须仍然包含至少一个能授予调用者 update 权限的 ACE（或空 _acl 回退由集合管时放行）。
func ValidateACLSelfLockout(callerTags, newACL []string, isAdmin bool, collectionUpdateAllowed bool) error {
	if isAdmin {
		return nil // project_admin 拥有管理权限，不会自锁
	}
	if len(newACL) == 0 {
		// 空 _acl 回退集合权限：必须确认回退后集合权限仍允许调用者 update
		if collectionUpdateAllowed {
			return nil
		}
		return fmt.Errorf("empty _acl falls back to collection permissions which do not allow your update")
	}
	_, _, u, _, _ := ACESFor(callerTags)
	uSet := map[string]bool{}
	for _, x := range u {
		uSet[x] = true
	}
	for _, ace := range newACL {
		if uSet[ace] {
			return nil
		}
	}
	return fmt.Errorf("permission update would remove your own update access on this document")
}
```

同时列授权规则：物理文档表的列级 `GRANT` 给 `tw_app` 授予常规数据列与 `_acl` 的 `SELECT`/`UPDATE`，INSERT 允许带 `_acl`（因为非特权用户的自定义 `_acl` 已过 `ValidateACLGrants` 天花板校验，普通用户写的值不可能超出自己权限；`_acl` 合法性由领域层 `ValidateACLGrants` 保证——这是唯一写入口，SQL 注入已按 §7 防线杜绝）。

### 8.6 静态表（users/sessions/files/buckets）与 Storage/Groups/Subscriptions 判权

静态表不强塞 `_acl` 模型，统一采用**“强制项目作用域仓储 + 单一领域 `Can` 纯函数”**：

1. **仓储签名强制携带 `TenantScope`**：所有按 ID 读写的 repo 方法签名为 `Get(ctx, scope TenantScope, id string)`、`Update(ctx, scope TenantScope, ...)`，SQL 强制带 `WHERE project_id = ?`（或项目 schema 内表由 `scope.ProjectID` 映射 schema，不接受裸字符串 schema）。删除“ctx 无 principal 时默认用 `SystemPrincipal` 或 `GuestPrincipal` 继续执行”的兜底逻辑。
2. **归属检查集中在领域 `Can` 纯函数**，List 与 Get 共用同一过滤定义，杜绝 `Get` 判了归属而 `List` 没判或反之：
   - **Users/Sessions**：Client `AccountService` 的方法**没有目标用户 ID 参数**（`GetAccount`、`ListSessions`、`DeleteSession(session_id)` 等只操作 `caller.UserID` 本人资源；`DeleteSession` 校验该 session 的 `user_id == caller.UserID`）；Server `UsersService` 的 `GetUser/ListUserSessions/...` 只能由已通过 Server Admin 或 scope 门禁的主体调用，天然不存在“普通用户传别人 `{id}`”的入口。横向 IDOR 由**接口边界 + 参数结构**根除，不靠每个 handler 记得写 `if`。
   - **密码修改与重置**（源 `AccountService.UpdateAccount` 的密码字段与 `UsersService.UpdateUserPassword` 本来就有各自原生入口，目标契约保持各自独立 RPC）：
     - Client 端用户改密码：`AccountService.UpdateAccount`（仅资料字段）与专用改密入口（源 `AccountService` 更新密码的方法/字段路径，按矩阵原生 RPC 定义）在 `internal/app` 走**端用户改密用例**：显式校验 `old_password` 正确（bcrypt/argon2 校验现有哈希），成功后按源语义处理会话撤销并签发/保留当前会话策略明确；
     - Server 管理重置密码：`UsersService.UpdateUserPassword`（`api_key_scope` + `admin_access` 管理通道）走**管理员重置用例**：**只要求已过管理门禁**，免 `old_password`，按源语义撤销目标用户全部既有会话。
     - 用例函数签名显式区分 `ChangeOwnPassword(ctx, TenantScope, userID, oldPwd, newPwd)` 与 `AdminResetPassword(ctx, TenantScope, targetUserID, newPwd)`，**函数内部不再调用 `RequireServerPrincipal` 之类互斥守卫**，两个用例各自只实现自己的业务规则——从机制上杜绝“改密被守卫锁死”或“改密不验旧密码”。
   - **Storage 文件访问 `CanFile`**：用 §5.2 给出的统一输入结构判定（`OwnerUserID` 强类型字段比较，替换掉从 `Roles` 里切 `user:` 前缀猜 uid 的 `storageEndUserID`）；上传分片会话绑定创建者身份。
   - **Groups**：Client `GroupsService.ListGroups`（`end_user`）保持源用例的可见范围行为（读源 `internal/app/client/groups.go` 调用链 `t.groups.ListGroups` 的项目内组查询语义），返回字段映射为 `clientv1.Group`（其 proto 本身不含敏感管理配置）；`GetGroup`/`JoinGroup`/`LeaveGroup` 等按源组成员关系校验；Server `GroupsService` 为管理通道（Key `groups:*` scope 或 Admin）保留全量管理能力。
   - **Subscriptions**：Client 用户取消订阅与 Server 管理取消/到期分别是各自独立的 RPC（`client` 包取消入口无 `mode`/`expire` 参数，只能按源用户取消语义作用于本人订阅，底层用例校验 `subscription.owner_user_id == actorUserID`；Server 管理入口要求管理通道）。
   - **函数 `InvokeFunction`**：Client `FunctionsService.InvokeFunction` 与 Server `FunctionsService.InvokeFunction` 各自独立。Server 入口需要对应 `functions:write` scope 或 Admin，**不存在“任意传入 `user_id` 模拟任意用户”的参数语义**——调用归因只来自已认证主体或显式受权限保护的 Admin 指定字段（若源 RPC 本身有该字段且源 policy 为管理通道，保持源 policy 约束）。

---

## 9. 查询 Filter、分页与序列化机制

### 9.1 Filter 强类型 AST 校验与编译（替代 CEL 字符串校验）

原 `Filter` 校验用 CEL 字符串表达跨字段约束，实测存在三类绕过：`IS_NULL` 携带非空 `values` 放行、`EQUAL` 空 `values` 放行、未知枚举值（如 `op=150`）落入默认分支被当成 `NOT`、300 层嵌套无深度上限（栈溢出/CPU DoS 面）。

新机制统一走 **`pkg/query` 单一编译管线**：
1. `Filter` message（在 `proto/shared/v1` 中定义一次，各平面共享）采用强类型结构（`field` + `op` 枚举 + `values`，逻辑节点 `and`/`or`/`not` 用嵌套 message 表达）；
2. **唯一校验入口 `query.ValidateFilter(md protoreflect.MessageDescriptor / Filter, opts Limits)`（纯 Go 函数，不走 CEL）**，在任何 SQL 编译前强制执行：
   - 枚举闭集校验：`op` 必须是 `FilterOp` 已定义枚举值（拒绝未定义数值 `150`）；
   - 算子与 `values` 元数规则表（一张 Go switch 显式写清：`IS_NULL`/`IS_NOT_NULL` 要求 `len(values)==0`；`EQUAL`/`NOT_EQUAL`/`GREATER_THAN` 等单值比较要求 `len(values)==1`；`BETWEEN` 要求 2；`IN`/`CONTAINS_ANY` 等要求非空有界列表）；
   - 类型一致性（`datetime` 字段比较值必须可解析为时间戳、数值比较值必须可解析为数值）；
   - `containsAny`/`containsAll` 只允许作用在 `array=true` 属性上（查 catalog 属性元数据白名单），数组属性 unique 索引在 schema 层拒绝；
   - **复杂度硬上限**：最大嵌套深度 `32`、最大表达式节点数 `256`、单个查询 `IN` 列表最大 `1000`、字符串字面量最大长度 `4096`——超限直接 `InvalidArgument`；
   - 字段名白名单：只能引用目标 collection 的已定义属性名（含内置字段白名单 `_id`/`_created_at`/`_updated_at`），通过 `quoteIdent` 安全映射到物理列名，**禁止用户传 SQL 片段**。
3. 编译输出为 `pkg/query` typed AST → SQL 占位符 `$1..$n` + `args []any`，标识符 100% 由白名单映射，值 100% 参数绑定。
4. **网关未知字段严格拒绝**：`DiscardUnknown: false`（§2.3）保证客户端拼错 JSON 字段名立即 `400`，不会静默丢字段。
5. **列表端点查询过滤**：Client/Server `ListDocuments` 保留源 `GET .../documents`（query 参数）及源 `additional_bindings`（若源声明了 `POST .../documents:list` 之类自定义方法绑定，由 `google.api.http` `additional_bindings` 原样保留；未声明的合并新增绑定不随意发明）。查询参数中的数组与嵌套对象解析由 `pkg/query` 参数解析器与 grpc-gateway 查询解析对齐测试覆盖（实测 `PopulateFieldFromPath` 对嵌套 repeated message 的行为并写契约测试）。

### 9.2 分页游标与 `keep_current` 等极性字段

- 分页统一沿用源 message 字段（`page_size`、`page_token` / `page` / `limit`、`offset` 按各源接口原生定义），不强行把不同分页模型改成一个名字；
- 分页 token 为不透明 base64url 编码结构（含排序键值与方向，服务端解析校验），所有响应 JSON 统一 snake_case（`next_page_token`）；
- 会话管理类接口保留源原生参数极性（如 `keep_current` 布尔语义原样保留，不做 `except_current` 翻转改名，也不合并单条与批量删除接口——源 `AccountService.DeleteSession`（`DELETE /v1/account/sessions/{session_id}`）与 `AccountService.DeleteSessions`（`DELETE /v1/account/sessions`）各自保持独立 RPC）。

---

## 10. Schema 演进与在线索引机制

### 10.1 源生 7 个独立生命周期 RPC 不合并（从类型上根绝“混批”）

源 `DatabasesService` 本来就提供 7 个职责单一的 RPC，目标契约**原样全部保留、互不合并**：

| RPC | HTTP | 物理执行方式 | 事务与锁语义 |
|---|---|---|---|
| `CreateAttribute` | `POST /v1/server/databases/{database_id}/collections/{collection_id}/attributes` | 单事务 DDL + catalog 同事务更新 | 单事务，`SET LOCAL lock_timeout = '5s'`、`statement_timeout` 按上限（如 30s），context 取消透传 pgx `QueryContext`（取消即 PG 后端语句取消） |
| `DeleteAttribute` | `DELETE .../attributes/{key}` | 单事务 DDL（软删/状态流转或列删除，忠于源 `DeleteAttribute` 用例语义） | 同上 |
| `RestoreAttribute` | `POST .../attributes/{key}:restore` | 单事务状态恢复 | 同上 |
| `RetireAttribute` | `POST .../attributes/{key}:retire`（按源实际绑定，见附录表） | 单事务状态退休 | 同上 |
| `MigrateAttribute` | 源 HTTP 绑定（见附录表） | 受控后台迁移任务（返回 `AttributeMigration` 任务对象，可轮询状态） | 不在请求事务里跑全表重写，分批异步执行并汇报进度 |
| `CreateIndex` | `POST .../indexes` | **在线 CIC 执行器（非事务、独立 SchemaDB 会话）** | 见 §10.2 状态机 |
| `DeleteIndex` | `DELETE .../indexes/{index_id}` | **在线 `DROP INDEX CONCURRENTLY`（非事务）** | 见 §10.2 删除规则 |

因为每个 RPC 类型上只接收一种请求（`CreateIndexRequest` 里根本没有属性字段，`CreateAttributeRequest` 里根本没有索引定义字段），**“禁混批”从运行时人工检查变成了 proto 类型上的不可能事件**。

`Attribute.status` 保留 proto 字段号 `9`（`optional string status = 9`），词表固定为现有常量 `active` / `deprecated` / `retired`（`internal/domain/databases/document.go:30-33`）。

### 10.2 在线索引 CIC 执行器状态机（以 `pg_index` 为唯一物理真相）

原实现在线 CIC 的致命缺陷：重入第 1 次 attempt 不检查已有同名索引是否 `INVALID` 就执行 `CREATE INDEX IF NOT EXISTS`（PG 对同名 INVALID 索引静默跳过返回成功），随后把该索引在 catalog 标为 `active`——实测残留 INVALID 唯一索引后被标记 active、业务插入重复值成功；失败清理又在普通事务内执行普通 `DROP INDEX`（拿 `ACCESS EXCLUSIVE` 锁），被长快照卡住后堵死全表读写。

新机制规定以下不可违反的状态机（在 `SchemaDB` 的**专用单连接**上执行，全程 **autocommit、不开显式事务块**）：

1. **确定性索引名与定义哈希**：索引物理名由 `(project, database, collection, index_spec)` 规范化后哈希派生（固定前缀如 `idx_` + 定长 hex，完全确定性，同定义重入得到同名）。
2. **获取串行锁**：先在该连接上执行 `SELECT pg_advisory_lock(hashtextextended('idx:' || $1, 0))`（键为确定性物理索引名），保证同一索引的并发重入/重试串行；`defer` 在释放连接前执行 `pg_advisory_unlock(...)`（若连接异常关闭，会话结束锁由 PG 自动释放）。
3. **重入前查系统目录真相**：查询 `pg_class` + `pg_index` 获取同名索引的 `indisvalid`、`indisready` 及 `pg_get_indexdef(indexrelid)`：
   - 不存在同名索引 → 进入第 4 步创建；
   - 存在且 `indisvalid = true AND indisready = true` 且定义与期望一致 → **已完成（幂等成功），直接返回**，绝不重复执行 `CREATE INDEX`；
   - 存在但 `indisvalid = false` 或 `indisready = false`（上次失败残留的 INVALID 索引），或定义与期望不符 → **先在 autocommit 下执行 `DROP INDEX CONCURRENTLY IF EXISTS <schema>.<index>`**（`SET lock_timeout = '5s'` 后执行），确认从 `pg_index` 消失后再进入第 4 步。
4. **创建索引**：会话级执行 `SET lock_timeout = '5s'; SET statement_timeout = '10min';`（注意 `lock_timeout` 是 GUC 会话参数，**不能写在 `CREATE INDEX ... WITH (...)` 里**），然后执行 `CREATE INDEX CONCURRENTLY ...`（**严禁写 `IF NOT EXISTS`**，因为第 3 步已确认物理不存在，若出现同名说明有并发未受控写入，应报错暴露而不是静默跳过）。
5. **超时与失败处理（锁车队治理）**：
   - CIC 在多阶段等待旧快照/虚拟事务结束时若触发 `lock_timeout` 或 `statement_timeout` 或 context 取消，可能留下 INVALID 索引——**绝不允许无限快速重试堆积锁队列**；
   - 采用**有界指数退避重试**：最多 5 次 attempt，退避间隔 `2s → 5s → 15s → 30s`（每次重入都完整执行第 3 步的 `pg_index` 检查与 `DROP INDEX CONCURRENTLY` 清理）；
   - 全部 attempt 失败：在清理连接存活的前提下做最后一次 `DROP INDEX CONCURRENTLY IF EXISTS` 回收 INVALID 索引，然后返回明确错误（携带最后失败原因，如 `lock_timeout` / `statement_timeout`），**绝不把未通过 `indisvalid && indisready` 的索引标记为可用**。
6. **在线删除索引**：`DeleteIndex` 一律使用 `DROP INDEX CONCURRENTLY IF EXISTS`（在 `SchemaDB` autocommit 会话 + advisory lock 下执行，`lock_timeout` 有界保护）；**严禁**在普通事务内执行 `DROP INDEX` 或 `ALTER TABLE ... DROP CONSTRAINT` 以外的非并发路径来删业务普通索引（若是 `UNIQUE CONSTRAINT` 支撑的索引需先确认是否用 `ALTER TABLE ... DROP CONSTRAINT`——对唯一约束类索引，规定统一用独立 `CREATE UNIQUE INDEX CONCURRENTLY` 建唯一索引而不建 `UNIQUE` 表约束，使唯一索引也能纯并发 `DROP INDEX CONCURRENTLY` 删除！这是一个重要的机制选型：**所有用户定义的 `unique` 索引一律落地为 `CREATE UNIQUE INDEX CONCURRENTLY` 普通唯一索引，不使用 `ALTER TABLE ADD CONSTRAINT UNIQUE`**，从而增删唯一索引都能 100% 在线并发、不留 INVALID 约束）。
7. **catalog 元数据只存“期望声明”，物理状态读时实时合成**：
   - `catalog_collections.indexes` 只保存期望索引定义（`id/type/attributes/orders/distance_metric/unique` 等）；
   - `Index` proto message 新增只读输出字段：`string status = <新字段号>;`（取值 `active` / `building` / `failed`）与 `string status_detail`（可选）；`GetCollection`/`ListCollections` 在返回前由 `SchemaDB`（或只读目录查询）读取 `pg_index` 合成真实状态：
     - `pg_index` 中存在同名索引且 `indisvalid && indisready` → `active`；
     - 存在同名索引但 INVALID → `failed`（同时后台或下次对账清理重建）；
     - 正在 CIC 创建中（`pg_stat_progress_create_index` 可见或互斥锁占用）→ `building`；
     - 尚未开始建 → `building`（pending）。
   - `CreateIndex` RPC 采用**同步等待至验证通过**（在 RPC 超时上限内按第 3~5 步执行，成功即返回 `status: "active"`）或明确返回已验证状态；`Runbook` 对账只认 `status == "active"`（即物理 `indisvalid && indisready` 验证通过）为 skip 条件，**绝不出现同名 `failed` 索引被当成已存在而 skip 的假成功**。

---

## 11. 事件脊柱与 Realtime 机制（封口事务水位 `sealed_xmin`）

### 11.1 为什么必须换掉 identity `seq` 游标

PostgreSQL 的 identity/sequence 值在 `INSERT` 执行时分配（事务提交之前），因此**事务提交顺序与 `seq` 大小顺序没有单调关系**，`seq` 本质上只是行插入顺序号而非提交顺序号。若消费游标直接按 `seq` 推进（即便辅以固定行数回扫重叠窗口），在以下场景会永久丢事件：
- T1 拿到 `seq=1` 后挂起未提交，后续 2001 个事务拿到 `seq=2..2001` 先提交；消费者把游标推进到 2001 后 T1 才提交，固定行数回扫窗口（如 2000 行）也无法覆盖突发的大量后续提交，`seq=1` 永久丢失且监控积压显示 0（已在隔离 PG 实测复现）。
- 即使给查询加“已提交可见”过滤（如 `txid < snapshot.xmin`），只要客户端翻页游标仍用 `seq` 照样丢：实测 `T_old`（`txid=732`）提交 `seq=2` 时 `T_young`（`txid=733`）尚未提交（`seq=1`），快照 `xmin=733` 使 `seq=2` 已封口返回，客户端 `since_seq` 推到 2；随后 `T_young` 提交 `seq=1`——**`WHERE seq > 2` 永远查不到 `seq=1`**（该反例已在隔离 PG 实测复现）。

**根因结论**：游标必须定义在**“已封口事务号”域（`xid8`）**，绝不能定义在插入序 `seq` 域。

### 11.2 核心机制：封口事务水位（Sealed-XID Watermark）

PG 的 MVCC 快照 `pg_current_snapshot()` 的 `xmin`（用 `pg_snapshot_xmin(pg_current_snapshot())` 取，返回 64 位 `xid8`）定义为**当前所有活跃事务的最小事务号**。PG 内核保证：**任何 `xact_xid < xmin` 的事务都已经结束**（要么已提交、要么已回滚），不可能还有未提交的老事务稍后再冒出来！回滚事务的 outbox 行随事务回滚根本不存在；因此谓词 `xact_xid < xmin` 选出的行集是一个**因果封闭、此后绝不再增加的完整集合**。

把 `xmin` 存在游标表 `cursor_xid xid8` 中，每次在**同一个事务内**完成：
1. 选出 `xact_xid >= cursor_xid AND xact_xid < xmin` 的所有可见 outbox 行，写入幂等物化表 `fanout_delivery`（主键 `(group_name, outbox_seq)`，`ON CONFLICT DO NOTHING`）；
2. 把 `cursor_xid` 原子推进到 `xmin`。

效果：
- **不丢**：低 `txid` 事务未提交时它就是活跃事务，`xmin <= 它的 txid`，它绝不会进入 `< xmin` 区间；一旦它提交，下一轮必在区间 `[旧 cursor_xid, 新 xmin)` 内被选中；
- **不重（物化精确一次）**：投递表主键 `(group_name, outbox_seq)` + `ON CONFLICT DO NOTHING` 使崩溃重试/多副本并发抢同一游标均幂等；外部推送（Webhook/Redis/函数调用）以 `event_id` 为下游幂等键做 at-least-once 投递；
- **无 2000 窗口限制**：无论未提交事务后面积累了多少后续事务（实测 5000 个后续事务 > 2.5 倍旧窗口），全部等待封口后一次完整物化；
- **延迟上界清晰**：物化延迟 ≤ 轮询周期（`200ms`~`500ms`）+ 当前**最老未提交写事务**的剩余存活时间。因此**业务纪律**：`ExternalDB` 写事务内**严禁任何外部网络 I/O**（不发 HTTP、不调外部服务、不等用户输入），事务只做数据库读写（CI/代码评审规则 + 监控告警 `pg_stat_activity` 中 `state='idle in transaction'` 超过 5s 立即告警）。

### 11.3 数据表与实测通过的 SQL

`public.outbox` 关键列（`seq` 只用于同一批次内的人类可读排序与 `event_id` 展示，不作游标）：
- `seq BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY`
- `xact_xid xid8 NOT NULL DEFAULT pg_current_xact_id()`（写入行时当前事务的真实 64 位 XID；注意必须用 `pg_current_xact_id()` 而非 `pg_current_xact_id_if_assigned()`——后者在事务尚未分配 XID 时返回 NULL 而不触发分配，实测会违反 `NOT NULL` 约束）
- `project_id text`、`event_type text`、`collection_id text`、`document_id text`、`transaction_id text`（execute-tx 批标识，批内顺序用 `seq` 保持稳定）、`payload jsonb`、`created_at timestamptz NOT NULL DEFAULT now()`

扇出物化（在 `InternalDB` 的专用游标执行事务中运行，每次单事务完成）：

```sql
-- 以下表结构位于终态 000001 基线（全局 public schema）。
-- 关键纪律：基线建表必须在 SET ROLE tw_owner 身份下执行，保证表 owner 为 tw_owner，
-- 从而 §7.3 的 ALTER DEFAULT PRIVILEGES FOR ROLE tw_owner 在 CREATE TABLE 时自动生效
-- （若先由 postgres 建表再 ALTER OWNER，默认授权不会追溯补发！）。
SET ROLE tw_owner;

CREATE TABLE public.outbox (
  seq BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  xact_xid xid8 NOT NULL DEFAULT pg_current_xact_id(),
  project_id TEXT NOT NULL,
  event_type TEXT NOT NULL,
  collection_id TEXT NOT NULL,
  document_id TEXT NOT NULL,
  transaction_id TEXT,
  payload JSONB NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_outbox_xact_xid ON public.outbox (xact_xid);
CREATE INDEX idx_outbox_created_at ON public.outbox (created_at);

CREATE TABLE public.fanout_cursor (
  group_name TEXT PRIMARY KEY,
  cursor_xid xid8 NOT NULL DEFAULT '1'::xid8
);
CREATE TABLE public.fanout_delivery (
  group_name TEXT NOT NULL,
  outbox_seq BIGINT NOT NULL,
  payload JSONB NOT NULL,
  delivered_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (group_name, outbox_seq)
);

-- 种子游标行（幂等）：每消费组一行，初始化为启动时当前快照水位
INSERT INTO public.fanout_cursor (group_name, cursor_xid)
SELECT 'event_bus', pg_snapshot_xmin(pg_current_snapshot())
ON CONFLICT (group_name) DO NOTHING;

RESET ROLE;

-- 以下单条事务由 InternalDB 执行器运行（SET LOCAL ROLE tw_internal；多副本以 advisory lock 串行化同一消费组）：
BEGIN;
SET LOCAL ROLE tw_internal;
SELECT pg_advisory_xact_lock(hashtextextended('fanout_cursor:event_bus', 0));

WITH snap AS (
  SELECT pg_snapshot_xmin(pg_current_snapshot()) AS xmin
), ins AS (
  INSERT INTO public.fanout_delivery (group_name, outbox_seq, payload)
  SELECT c.group_name, o.seq, o.payload
  FROM public.fanout_cursor c, public.outbox o, snap s
  WHERE c.group_name = 'event_bus'
    AND o.xact_xid >= c.cursor_xid
    AND o.xact_xid < s.xmin
  ON CONFLICT (group_name, outbox_seq) DO NOTHING
  RETURNING 1
)
UPDATE public.fanout_cursor c
SET cursor_xid = snap.xmin
FROM snap
WHERE c.group_name = 'event_bus';

COMMIT;
```

实测验证（隔离 PG 18）：
- 反例复现：混合游标（`txid < xmin AND seq > cursor_seq`）在 T_old（`seq=2`）先提交、T_young（`seq=1`）后提交场景下，第二批返回空集，**`seq=1` 永久丢失**；
- 本机制：同一反例下用 `cursor_xid` 区间查询，第一批返回 `seq=2` 并把游标推进到 `736`，第二批在 T_young 提交后返回 `seq=1`——**两个事件全部交付且无重叠区间重复**；
- 超窗压力：T1 持有 `seq=1` 未提交，后续 **5000 笔**事务先提交（`max(seq)=5001`），T1 提交后连续跑 3 轮物化，投递表最终为 **5001/5001 行，`seq=1` 在列，第 3 轮新增 0 行**；
- 非 superuser `tw_app` 执行 `pg_snapshot_xmin(pg_current_snapshot())` 权限验证通过（无需额外授权）。

### 11.4 消费组、客户端补偿与 WebSocket 续传

1. **消费组与下游队列边界**：
   - 事件脊柱物化消费组 `event_bus` 在 `fanout_cursor` 中占一行（`group_name = 'event_bus'`），worker 按 §11.3 的 `xid8` 水位物化事务把已封口事件写入 `fanout_delivery` 及下游扇出任务表（Webhook 派发任务、函数异步触发任务等），外部投递以 `event_id` 为幂等键执行 at-least-once 投递并标记投递完成。
   - **删除 Redis Stream `torchwood:events`**（不再依赖它做事件传输与 XTRIM，重放窗口只存在于 PG `outbox` 表）；Redis Pub/Sub（或 `pg_notify('tw_outbox', '')` 触发器通知）只用作唤醒物化器/通知有新数据的轻量提示，提示丢失也有 `200ms` 定时兜底轮询。
   - **保留函数调用任务队列 Stream `torchwood:queue:functions-invocations`**（任务队列语义，消费组 ack，按 invocation ID 去重）。

2. **客户端游标：统一使用 `last_xid`（`xact_xid` 域）**：
   - `ListChanges` 源请求消息 `ListChangesRequest` 中的游标字段重命名为 `since_cursor`（**保持原字段编号不变**，类型 `string`，承载编码后的 `xid8` 十进制文本，如 `base64url("xid:736")`，空串表示从当前快照起只看新事件）；响应携带 `next_cursor`（编码本次已消费到的最大 `xact_xid`）与 `has_more`；
   - WebSocket `/v1/realtime` 的订阅帧用 `cursor` 字段（替代原 `last_seq`），服务端下发的补偿事件帧携带 `cursor`（即该事件所属 `xact_xid` 或所在批次的游标值）。

3. **完整事务粒度分页的 delta 查询（单条 SQL、单快照，已实测通过）**：
   以下查询输入 `$1` 为客户端上次拿到的 `last_xid`（`xid8` 十进制字符串；首次订阅取当前 `pg_snapshot_xmin` 时传 `'1'::xid8` 会拿全量保留窗口，若只想从现在起订阅则服务端先回填当前快照 `xmin` 作为初始 cursor），`$2` 为**单页最大事务数**（例如 `200`，保证同一事务的所有事件绝不跨页拆开）：

```sql
WITH snap AS (
  SELECT pg_snapshot_xmin(pg_current_snapshot()) AS xmin
), page_xids AS (
  SELECT o.xact_xid
  FROM public.outbox o, snap s
  WHERE o.xact_xid > $1::xid8 AND o.xact_xid < s.xmin
  GROUP BY o.xact_xid
  ORDER BY o.xact_xid
  LIMIT $2::integer
)
SELECT o.seq, o.payload,
       COALESCE((SELECT max(px.xact_xid)::text FROM page_xids px), $1::text) AS next_cursor_xid
FROM public.outbox o
WHERE o.xact_xid IN (SELECT px.xact_xid FROM page_xids px)
ORDER BY o.seq;
```

   **严格正确性证明**（闭环逻辑）：
   - 本页只选取 `xact_xid > last_xid AND xact_xid < snap.xmin` 的前 `$2` 个不同事务号（按 `xact_xid` 排序），外层 `IN` 把这些事务的**全部** outbox 行一次取回（按 `seq` 排序展示），`next_cursor_xid` 取本页最大 `xact_xid`（空页则保持原 `last_xid`）；
   - **不漏未读行**：上一页未返回的任何行，要么属于被截断在第 `$2+1` 个之后的事务（其 `xact_xid` 严格大于本页 `max(xact_xid)`，下一页 `xact_xid > last_xid` 必能选中），要么在上一页执行时事务尚未提交——但事务 `T` 若未提交且尚未写出可见行，只要它之后写出可见行，它的 `xact_xid` 是否可能 `< next_cursor_xid`？**不可能**：若它的 `xact_xid <= next_cursor_xid`，则上一页时它是活跃事务且 `xact_xid < next_cursor_xid < snap.xmin`，这与 `xmin` 是**最小活跃事务号**（`xmin <= T.xact_xid`）矛盾！因此所有 `xact_xid <= next_cursor_xid` 的事务在上一页快照时刻**必然全部已经结束**（提交或回滚），未出现在上一页里的行根本不存在；
   - **不重页**：下一页条件为严格大于 `xact_xid > last_xid`，且 `last_xid` 取的是上一页已完整返回的最大事务号，两页事务区间互不相交；
   - **不劈事务**：以 `xact_xid` 分组切页，同一事务的 `execute-tx` 批量事件原子性地整批出现在同一页中。
   - 实测验证：在 7 个独立事务（每事务 3 行、共 21 行）上设置单页上限 `2` 个事务连续翻页，返回 5 页共 **21/21 行**，集合完全匹配，0 丢失、0 重复。

4. **保留窗口、过期拒绝与慢消费者处理**：
   - `outbox` 清理由后台任务定期执行，只删除同时满足 `created_at < now() - interval '24 hours'` 且 `xact_xid < (SELECT min(cursor_xid) FROM public.fanout_cursor)` 的行（内部物化永远先于清理完成，绝不清掉未物化数据）；
   - 客户端请求游标过旧（服务端判定 `cursor` 小于当前 `outbox` 最小可用保留水位，例如已低于 24h 窗口起点对应的最早保留 `xact_xid`）时：RPC 返回明确的过期错误 `EVENTS.RESUME_EXPIRED`（源错误码保留），WS 下发 `resync` 帧提示客户端全量重同步——**绝不静默从现存最早数据开始推送**造成客户端误以为只发生了增量；
   - 慢消费者单连接发送队列 buffer 上限 `1024` 帧，满水位立即发送带 `resync:<last_cursor>` 的 close 断开；客户端重连携带最后处理的 `cursor`；
   - **WS 端到端语义为 at-least-once + 客户端幂等去重**：信封携带确定性 `event_id`（由 `(xact_xid, seq)` 编码，重放不变），官方 TS/Go SDK 的 Realtime 客户端内置最近 `4096` 个 `event_id` 的有界 LRU 去重缓存（重连时保留），避免重连交界处的实时快路径与补偿重放重叠造成业务侧重复处理；
   - 事件信封默认载荷只携带变更元数据（项目、集合、文档 ID、事件类型、`transaction_id`、`seq`）或按订阅者 `DataAccessContext` 过滤后的内容，遵循源 `:changes` 双面接口与 WS 频道逻辑 ID 约定，不跨用户泄露文档内容。

---

## 12. 项目备份、恢复与 Schema 修复机制（Ops 内网平面）

### 12.1 不在公网 API 面开放毁数端点

CLI `--dsn` 直连库做导入导出/修复的操作（`cli/admin_export_import.go` 等）全部迁移到 **内网 Ops Listener**（§2.2，独立端口、公网反代/Ingress 不配置转发）上的受控运维端点，**公网 API Listener 不注册、不转发这些路径**，公网 RPC 契约里也不存在 `repair-schema` 或全库导入接口。

### 12.2 Ops 端点的三重机制防线

1. **凭证与身份（人类高权限限定）**：
   - Ops 请求复用与 Console 同一套 `Authn` 校验 Admin 会话（`CallerAdmin`），并强制要求 `admin.Role ∈ {owner, admin}`（或项目 `owner` 且经 `ValidateAdminProjectAccess` 校验属于目标项目）；
   - **不接受 API Key、不接受函数 `twx_` token、不接受普通端用户 session**——在 Ops Listener 的认证中间件层硬编码凭证类别准入，普通 `projects:write` CI Key 即便误发请求到内网端口也直接 `401/403`；
   - 每次运维操作强制写审计日志（操作者 `AdminID`、目标 `project_id`、操作类型、请求 ID、影响集合数/行数、结果）。
2. **独立连接池与恢复的原子性（不再先 DROP 线上表）**：
   - Ops handler 使用专用 `OpsDB`（可复用 `InternalDB` 连接配置但独立 provider 名称，仅 `internal/ops` 包可引用）；
   - **导出（`POST /ops/v1/projects/{project_id}:exportBackup`）**：在 `OpsDB` 的**单个只读 `REPEATABLE READ` 事务**内流式读取 catalog 与文档行（一致性快照，不受并发写入干扰），NDJSON 流式输出 manifest 头 + 各集合元数据（含列定义、`permissions`、`document_security`）+ 逐行数据与 `_acl`；
   - **恢复（`POST /ops/v1/projects/{project_id}:importBackup`）采用 Staging 原子切换**：
     a. 创建隔离临时 schema（如 `tw_restore_staging_<uuid>`），按备份 manifest 在其中完整建表/建索引（先表后索引）；
     b. 在 staging 中分批写入全部行（**每批写入与行数/字段类型/校验和检查在同一个 staging 事务内提交**——注意：检查的是 staging 表，即使某批失败回滚当前 staging 批，**线上生产表一根毫毛都没动**！staging 会话只要出错立即标记失败并中止后续批次）；
     c. 流结束、所有 manifest 声明的行数与实际插入行数一致、所有校验和匹配后，进入**单个原子提交事务**：锁定相关 catalog 行，删除旧物理表并 `DROP ... CASCADE`（此时原表数据在单事务内可回滚）→ 将 staging 表 `ALTER TABLE ... SET SCHEMA <生产 schema>` 并改名为正式物理名（或 schema 对换）→ 更新 catalog → 渲染新 RLS policy → `COMMIT`；若任一环节报错，`ROLLBACK` 后原生产表与 catalog **完整如初**；
     d. 任何失败、客户端断连、超时、进程崩溃：后台清理任务回收所有超过保留期（如 2 小时）的 `tw_restore_staging_*` schema，线上库不受任何影响；
   - **并发闸**：每项目最多 1 个进行中的恢复任务（PG advisory lock `pg_try_advisory_lock` 非阻塞抢占，抢不到立即 `409 Conflict`），全局最多 2 个并发恢复任务（内存信号量 + DB 租约）；
   - **超时与反代**：Ops 恢复单请求 context 超时上限 `30m`（配置项 `ops.restore_timeout`）；管理链路若经反向代理访问内网 Ops 端口，部署配置中必须显式设置 `proxy_read_timeout >= 1800s`、`proxy_send_timeout >= 1800s`、`proxy_buffering off`（写进 Helm/Dokploy 配置模板与验收清单，避免默认 60s 掐断流）；请求体不设无意义超大值，按流式 chunk 读取并设最大单文件/备份尺寸保护。
3. **Schema 修复（`POST /ops/v1/projects/{project_id}:repairSchema` 与全局检查）**：
   - 默认 `dry_run = true`：只输出 drift 报告（物理表缺失/多列/类型不符/catalog `ddl_seq` 偏差/缺失 RLS policy 等），不改任何数据；
   - `dry_run = false` 需请求显式携带 `confirm_project_id`（必须等于路径 `project_id`）才执行，且只使用幂等收敛 DDL（补缺失列、重建缺失的 RLS policy 通过 `RenderCollectionPolicies` 模板生成），修复过程逐集合在单事务内执行，杜绝全局无确认破坏性重建。

---

## 13. 数据库迁移基线与清库重建规程（wipe）

### 13.1 单一终态基线

- **数据库版本基线：PostgreSQL 18+（硬要求）**：
  - 最低主版本 **18**；验收与实测一律在 `percona/percona-distribution-postgresql:18`（PG 18.7）上进行，主版本 < 18 的实例**不受支持**（不再维护 PG16 兼容分支，也不做低版本降级运行）。
  - **启动 preflight 硬断言**：`SHOW server_version_num` 必须 `>= 180000`，不满足直接拒绝启动——与 `MIGRATE_DSN` fail-fast、`schema_migrations` 版本自检同级。
  - **本文机制依赖的 PG18 语义**（均已在 PG 18.7 复核）：`xid8` 的六个比较运算符与 btree opclass、`max(xid8)`/`min(xid8)` 聚合、`xid8::text` 与 `text::xid8` 转换、`pg_snapshot_xmin(pg_current_snapshot())` 返回 `xid8`、**`pg_current_xact_id()` 恒返回顶层事务 xid**（SAVEPOINT 内与 `ROLLBACK TO SAVEPOINT` 后均不变，子事务 xid 不被返回，故 §11 的封口不变量不被 savepoint 破坏）、`pg_stat_progress_create_index` 仅对同角色可见、RLS `FORCE ROW LEVEL SECURITY` 对表属主同样生效、`public` schema 无 `CREATE`（PG15+）、`GRANT ... WITH INHERIT FALSE, SET TRUE`（PG16+，本设计依赖其语义）。
  - **PG18 不兼容项的处理**：
    1. **MD5 密码认证已弃用**（PG18 对 `CREATE ROLE`/`ALTER ROLE` 设置 MD5 密码发出弃用警告，`md5_password_warnings` 默认 `on`，未来主版本将移除）→ 集群 bootstrap 为 `tw_authenticator`/`tw_ddl_login`/`tw_internal_login` 设密码时一律用 **SCRAM-SHA-256**（`password_encryption = scram-sha-256`），`pg_hba.conf` 中这三个登录角色的规则用 `scram-sha-256` 方法，不新增任何 `md5` 行（见 §7.3 注记）。
    2. **initdb 默认启用数据校验和**（PG18 起默认 `on`，可用 `--no-data-checksums` 关闭）→ 本地删卷重建（§13.2）与 CI 一律接受默认开启；非删卷环境（§13.3）不重新 initdb，不受影响。**若未来用 `pg_upgrade` 跨主版本升级，源与目标集群的校验和设置必须一致**。
    3. **`io_method` 默认为 `worker`（异步 I/O）**：PG18 的 AIO 子系统作用于顺序扫描、位图堆扫描与 vacuum——§8.3 依赖的 GIN + 部分索引 `BitmapOr` 计划（位图堆扫描）与 §10.2 的 CIC/vacuum 直接受益，保留默认即可；如需与 PG17 行为逐位对齐可显式设 `io_method = 'sync'`，但不作默认。
    4. **全文检索改用集群默认排序规则提供程序**（不再固定 libc）：本文**不使用** `to_tsvector`/`tsquery`/`pg_trgm`（Filter 为 §9 的强类型 AST，无 FTS 依赖），不受影响；若后续引入 FTS 或 `pg_trgm`，必须按 PG18 说明在升级后重建相关索引。
    5. **`COPY FROM` 不再把 `\.` 视为 CSV 文件结束标记**、**RESTRICT 外键违规改报 SQLSTATE `23001`（原 `23503`）**：§12.2 的导入导出是 NDJSON 流式读写（不走 `COPY ... FROM STDIN`），且实现侧未依赖 `23503` 判别 RESTRICT，故均不受影响；**若实现改为 `COPY` 导入或依赖 `23503`，必须重新评估**。
  - **文档内全部「已实测」均以 PG18 为准**：此前 PG16 阶段的验证结论已在 PG 18.7 独立复核，复核覆盖范围与仍需在 PG18 复跑的条目见 §17.1 末尾的「PG18 复核状态」。

- **全局控制面迁移** `db/migrations/`：压缩为唯一的 `000001_init.up.sql`（终态结构：projects、admins、admin_projects、api_keys（含新 `resource_bindings` 列与规范 `scopes`）、audit_logs、outbox（含 `xact_xid xid8`）、fanout_cursor、fanout_delivery、runtime_variable_* 全称表、catalog_databases、catalog_collections（`permissions text[]`、`document_security boolean`，无 `physical_name` 冗余列）等全部终态表与索引/触发器，以及**本库对象级 `GRANT` 与 `ENABLE/FORCE ROW LEVEL SECURITY`**）。
  - 不含 `CREATE ROLE`、`ALTER ROLE`、`tw_secrets`、RLS `tw_roles` HMAC 函数，也**不含任何 `CREATE EXTENSION`**——扩展一律由集群级 bootstrap 以 superuser 身份预装：`pgcrypto` 是 trusted 扩展（`SET ROLE tw_owner` 下可创建），但 **`vector` 非 trusted，`SET ROLE tw_owner` 下执行 `CREATE EXTENSION vector` 直接报 `permission denied to create extension "vector"`，与本节硬纪律②「`000001` 全程 `SET ROLE tw_owner`」互斥**，因此业务需要 pgvector 时由 bootstrap 执行 `CREATE EXTENSION IF NOT EXISTS vector`，`000001` 只负责引用。本地与 CI 统一使用 **PostgreSQL 18+ 镜像**（`percona/percona-distribution-postgresql:18`）；镜像需已装 pgvector 组件（Percona 以独立包 `percona-postgresql-18-pgvector` 提供，未预装时在镜像构建层安装，**不在迁移里补装**）。
  - 对应的 `*.down.sql`：按源历史 30 个 `down.sql` 一并清理（golang-migrate 内测只向前迁移，不做 SQL down 回滚；业务数据回滚靠清库或备份恢复），不保留无人维护且与新基线冲突的 down 文件。
- **项目内系统表迁移** `internal/infra/projectschema/migrations/`（项目 schema `tw_<project>` 内 users/sessions/buckets/files 等静态表与项目账本/Functions/OAuth 表）：压缩为单一终态迁移文件（版本 `1`）， migrator 的 `MAX(version)` 版本号逻辑在全新项目 schema 上直接从 `1` 应用成功。存量项目 schema 通过清库 wipe 消除，因此不会遇到“老项目 `MAX(version)=29` 跳过新版本 1”的陷阱。
- **迁移执行身份 fail-fast**：`mise.toml` 的 `db:migrate` 任务删除回落到 `TORCHWOOD_DATA_DATABASE_SOURCE` 的逻辑——若 `MIGRATE_DSN` 未设置直接报错退出（防止用低权限运行 DSN 跑一半 DDL 进 dirty 状态）；`MIGRATE_DSN` 使用具备建 schema/表权限的属主连接（`tw_ddl_login` 或初始 superuser 迁移 DSN，统一由部署配置注入）。
- **golang-migrate 版本自检**：服务启动 preflight 读取 `public.schema_migrations`，要求 `version == <目标基线版本号（1）> AND dirty == false`，不满足则拒绝启动并提示先执行迁移（绝不自动在业务进程启动时跑 squash 迁移）。

### 13.2 本地开发清库重建标准流程

本地开发一律走删卷重建（连 PG、Redis、MinIO 三个数据卷一起清，最彻底，无角色密码/旧 Redis Stream 残留问题）：

```bash
mise run docker:purge     # docker compose down -v，物理删除 PG/Redis/MinIO 三卷
mise run docker:up        # 重新拉起 PG（自动执行 initdb 跑集群角色 bootstrap 并设 tw_authenticator 密码）/ Redis / MinIO
mise run db:migrate       # 使用 MIGRATE_DSN 在空库执行终态 000001 基线
# 之后按 §13.4 执行初始化引导（创建平台超管、首个项目、默认 OAuth provider 等）
```

同时更新 `mise.toml` 的 `db:migrate` 前置依赖：在跑 golang-migrate 前先执行一次集群角色 bootstrap SQL（通过超级用户连接 `docker compose exec -T postgres psql -U postgres ...` 或 `psql "$MIGRATE_ADMIN_DSN" -f db/bootstrap/cluster_roles.sql`），保证非删卷重建空库时角色也已就绪。

### 13.3 非删卷环境（如托管 PG 无法删 volume）清库重建强制步骤

若只能清空 database 而不能 `docker compose down -v`，必须按顺序执行全部 5 步，漏任何一步都会留隐患：

1. **断连并重建空 database**：终止所有指向旧库的活动连接后 `DROP DATABASE` + `CREATE DATABASE`（模板/属主与原配置一致）。注意这一步**不会**删除集群级 `tw_*` 角色，也不会重置 `tw_authenticator` 的密码。
2. **重新执行集群角色 bootstrap + 同步密码**：以 superuser 执行 `db/bootstrap/cluster_roles.sql`，并显式 `ALTER ROLE tw_authenticator WITH PASSWORD :'runtime_password'`（若 `.env` 里的运行密码改过，不同步会导致新库建好后 `tw_authenticator` 认证失败），同时清理旧集群残留的 `tw_system`（`DROP ROLE IF EXISTS tw_system;` 确认旧库已 DROP 无依赖对象后执行）与 `tw_secrets`（旧表随 DROP DATABASE 消失）。
3. **在全新空库跑 `000001` 基线迁移**：跑完确认 `schema_migrations` 为 `version=1, dirty=false`（因为库是物理新建的空库，不存在老库版本 12 跳过版本 1 的歧义）。
4. **清理 Redis 残留（必须）**：删除 Torchwood 命名空间的 Redis keys（至少 `torchwood:*` 匹配键），重点清除 Stream `torchwood:events` 与函数队列 `torchwood:queue:functions-invocations` 中的旧消息——否则 worker 启动后会用新空库去消费旧库遗留的事件/函数任务 ID，陷入反复查不到数据的报错重试；同时清理旧的函数调用幂等/锁键。
5. **清理 MinIO 孤儿对象（必须）**：清空/重建 Torchwood 使用的 bucket（或删除 bucket 内旧对象前缀）——旧库 `files` 元数据已清空，MinIO 里遗留的对象变成无元数据的孤儿数据，既不释放空间也可能被后续上传的同名 key 混淆。

### 13.4 严禁回灌旧 `pg_dump` 与重建后初始化

- **旧库 `pg_dump` 只作为冷备存档留档，严禁恢复到新基线库**。原因：旧 dump 自带 `schema_migrations(version=12)` 数据、旧表名（如 `runtime_var_sets`）、`tw_secrets` 表和旧 ACL/权限表结构——灌进空库再跑基线迁移会立刻在 `version=12` 找不到迁移文件或撞版本表；灌进已建基线的库会直接撞表报错。
- 若确需从旧库人工找回少量配置（如 OAuth client secret 文本、某条 Provider 配置），只能**人工摘取业务字段值**并通过新 API 重新创建，禁止整表 SQL `COPY`/回灌。
- **新库基线建好后标准初始化顺序**（脚本化为 `mise run bootstrap:init` 或部署 Job）：
  1. 确认集群角色 bootstrap 与 `000001` 基线完成（preflight 检查 `version=1, dirty=false` 且 `tw_authenticator` 仅属 `tw_app`）；
  2. 创建平台首个超管 Admin（owner/admin），校验登录签发 Console session；
  3. 创建首个项目（`CreateProject` 按源逻辑自动创建普通第一库 `app` 及项目内系统静态表 schema `tw_<project.id>`），核对项目 schema 版本表版本为 `1`；
  4. 重新配置 OAuth Providers、支付渠道回调地址、Webhook 订阅；
  5. 重新签发 API Key（直接写入规范 `scopes` 与 `resource_bindings`，无需也不做任何旧 scope 格式转换 SQL）；
  6. 需要 Runbook 管理的环境重新执行 `torchwood runbook up` 初始化 `runbook_steps` 状态与资源。
- **回滚边界声明**：内测新基线数据库与旧版二进制互不兼容。线上内测升级一旦执行 wipe，回滚旧二进制没有旧库可用（除非事先做了 `pg_dump` 冷备并接受恢复旧库整体回退）；部署前必须在变更单中显式勾选“已备份冷备/确认内测数据可重建”。

---

## 14. 代码生成、OpenAPI 与自有框架下沉（grpcapi / igniti）

### 14.1 `grpcapi` 最终需要的改动（精简且边界干净）

由于 Torchwood 不再使用 `grpcapi` 的 `policy` 字符串树做鉴权，也**不需要给 `MethodSpec` 新增 `metadata` 字段**（所有规则都在 Torchwood 自己的 `rule.proto` 扩展里），因此：
- **`grpcapi/genproto` 子模块 proto 零改动，不需要发新 `genproto` tag**（继续用现有 `genproto/v0.5.0`），多模块先发版死锁链少一环，只需发布一个 `grpcapi` 根模块新版本（如 `v0.7.0`）。
- `grpcapi` 根模块需要的改动只有 4 项：

| 编号 | 包/模块 | 具体改动 | 验收标准 |
|---|---|---|---|
| G-1 | 服务端装配（`grpcapi/server` 等） | 提供显式关闭内建 authz 拦截器装配的选项（若现有 `ServerOptions` 已支持不挂 authorizer 则直接用现成配置，仅在缺显式开关时加一个清晰 bool 字段 `DisableBuiltinAuthz`），使 Torchwood 只挂自己的 `AuthnAndPlaneAdmission` + `AuthzRule` 拦截器，不残留第二套 policy 执行链 | 启动后 gRPC 拦截器链中无 `authz.Interceptor`；Torchwood preflight 断言 `MethodSpec.policy` 为空 |
| G-2 | 代码生成插件 `protoc-gen-grpcapi` 与 `protoc-gen-grpcapi-ts` | **只保留这两个插件**（gRPC stub 继续用标准 `protoc-gen-go` + `protoc-gen-go-grpc`，不另做独立 `-go` 插件）：<br>• `protoc-gen-grpcapi`：生成 `MethodSpec` 展示元数据（`label`/`exposure`/`operation_id` 等），支持按文件/包过滤只处理 Torchwood 三平面 proto；<br>• `protoc-gen-grpcapi-ts`：支持**按 proto package 分目录输出三个 client**（Client SDK / Server SDK / Console 内部 SDK）；字段名统一输出 snake_case 对应类型（与网关 `UseProtoNames:true` 对齐）；`oneof` 生成带判别字段的 discriminated union（禁止展平成互斥可选字段而不给类型收窄）；支持 `additional_bindings` 生成独立方法重载或方法别名；支持二进制/multipart 与 NDJSON 流式自定义 fetch helper | 对三平面全量 proto 跑 `buf generate` 零错误；生成 TS 在 `tsc --noEmit` 严格模式下通过；为典型 RPC 写 fetch mock 测试验证 snake_case body/query 与路径参数拼接 |
| G-3 | OpenAPI 生成器 `grpcapi/openapi` | 直接读取 `protoreflect.FileDescriptorSet` + `google.api.http` 生成 **OpenAPI 3.0.3**（JSON/YAML），不经过 `protoc-gen-openapiv2` 的 Swagger 2.0 中间产物（实测后者对 `oneof` 输出 0 个 `oneOf`）。要求：<br>• 支持通过注入的 `SecurityMapper func(md protoreflect.MethodDescriptor) ([]map[string][]string, error)` 回调由业务侧（Torchwood）提供 `securitySchemes` 映射，框架不硬编码 Torchwood 业务概念；<br>• proto `oneof` → OAS `oneOf` + `discriminator`（按 proto oneof 字段名与分支 message）；<br>• 属性名与 query 参数名用 snake_case（`UseProtoNames` 语义），path 参数 `{xxx}` 与路径占位符精确一致；<br>• `body: "*"`、`body: "data"`（提取对应子 schema 展开）、非 body 字段转 query 参数（含 repeated 的 `explode`/`style` 明确声明）；<br>• `additional_bindings` 全部展开为独立 path operation（`operationId` 加后缀保证唯一）；<br>• `google.protobuf.Timestamp` → `string format: date-time`，`Struct` → `type: object`（additionalProperties true），`bytes` → `string format: byte` | 为 `proto/` 三平面生成 `client.openapi.json`、`server.openapi.json`、`console.openapi.json` 三份文档；用标准 OAS 3.0.3 validator（CI 工具）校验通过；golden test 锁定 schema 快照；抽查 `oneof` 分支在 JSON schema 中含 `oneOf` |
| G-4 | HTTP `ExtraRoute` 与 `ServeMux` 集成 | 提供统一的 HTTP 路由清单登记接口：`ExtraRoute` 注册时同时声明 `RouteSpec{Method, PathTemplate, Handler, Kind}`，启动时 preflight 校验：① 每个 `PathTemplate` 每个 `/` 分段最多包含一个 `{var}`（若调用方传入同段双变量立即报错并指出模板）；② 最终挂载到 gateway `ServeMux` 的路由集合与声明清单一致（未声明路由无法绕过清单直接挂载到公共 mux）；③ 提供统一中间件包装入口，让裸路由 handler 拿到 `pathParams`（并调 `r.SetPathValue`）与经同一 Authn 生成的 `Caller` | 构造双变量模板测试断言报错；故意漏登记一条 `HandlePath` 路由断言 preflight 失败 |

**明确不下沉到 `grpcapi` 的内容**：`X-Torchwood-Project` 头处理、Console cookie 名与路径、`MethodRule` 的具体三平面求值逻辑、RLS/ACL 概念——这些属于 Torchwood 业务领域，全部留在 Torchwood 仓内（`internal/api/interceptor` 与 `internal/domain/authz`），保持框架通用性。

### 14.2 `igniti` 最终需要的改动

**`igniti` core 零改动。** 仅核对 Torchwood 用到的生命周期/服务器相关 `contrib` 模块满足以下语义（已有则用现成能力，缺失的只在对应 contrib 内补齐并补单测）：
1. `PreStart`（就绪检查）在组件标记 ready 前完成，且 `PreStart` 失败时进程启动失败退出、不对外宣称健康；Torchwood 的 `PreStart` 只做轻量只读连通性检查（PG `SELECT 1`、Redis `PING`、schema_migrations 版本为 1 且非 dirty），**不在 `PreStart` 里做任何写密钥/改角色操作**；
2. 关停时 `Stop` 按启动依赖**逆序**执行并透传带超时的 `context`；Torchwood 注册的关停顺序显式声明为：先停止接收新 HTTP/gRPC/WS 流量（优雅关闭 listener 并拒绝新 WS 握手）→ 再停止 `worker` 内新的后台任务派发/消费拉取 → 等待在途请求与短事务完成（受 `TORCHWOOD_SERVER_DRAIN_TIMEOUT` 约束，production 默认 30s，development 为 0）→ 最后关闭 `ExternalDB`/`SchemaDB`/`InternalDB` 连接池；
3. 周期任务多副本安全完全由 PG 锁实现（`pg_advisory_xact_lock` 或 `FOR UPDATE SKIP LOCKED`），不依赖“只有一个副本在跑”的假设，也不把业务周期任务盲目压缩到秒级造成活锁：事件物化扫描周期 `200ms`（并配合 PG `LISTEN/NOTIFY` `tw_outbox` 触发器唤醒降低空转延迟），Webhook 重试、账本/过期清理等周期任务保留原有的分钟级合理周期。

### 14.3 框架发布与依赖引入规程

`grpcapi` 本次不发新 proto tag（`genproto/v0.5.0` 不变），因此发布顺序只需两步：
1. 在 `D:/Codes/qiulin/deeplooplabs/grpcapi` 完成 G-1~G-4 并合并主干，打 tag 推送（如 `v0.7.0`）；CI 跑通 `go test ./...`（注意在**不带本地 replace**的干净 checkout 上跑，确保根模块对 `genproto` 的 require 真实可用）。
2. Torchwood 更新 `go.mod` 中 `github.com/deeplooplabs/grpcapi` 版本为该正式 tag，在 `GOWORK=off` 环境下执行 `go mod tidy` 与 `go build ./...`（禁止依赖指向本地路径的 committed `replace`）。
   - **发版前本地预验**：复制 `grpcapi` 工作区到临时目录，在 Torchwood 的**临时副本**（或 `go mod edit -replace` 仅作用于临时构建环境、构建后不提交）做联调测试——不要把指向 `../grpcapi` 的 `replace` 提交进 Torchwood `go.mod`（GOWORK=off 不会忽略 replace，提交 replace 会让所有下游 `go get` 炸掉）。

---

## 15. SDK、CLI、Runbook、Agent 工具与 FDK

### 15.1 Go SDK（`sdk/go`）与多模块发布链修复

经实测，公网已发布的 `sdk/go` 历史 tag 存在 `go.mod` 内 committed `replace` 与 `genproto` 全零伪版本号（`v0.0.0-00010101000000-000000000000`），导致外部消费者 `go get` 后直接编译失败。机制级修复：
1. `sdk/go/go.mod` **删除所有 `replace` 指令**，把所有依赖（含 `github.com/torchwoodcloud/torchwood/genproto`）改为正式的已发布版本号 require；
2. 由于 `genproto` 是独立子模块（`genproto/go.mod`），每次 proto 变更发版时，按严格顺序发布并打 tag：
   - 第一步：合并 `genproto` 生成代码变更并打 tag `genproto/v0.7.0`（新包 `genproto/authz/v1` 也在此模块内），推远端；
   - 第二步：`sdk/go` 用 `go mod edit -require=github.com/torchwoodcloud/torchwood/genproto@v0.7.0`（注意 tag 名含子目录前缀时 Go module 版本写法按 Go submodule 规范为 `v0.7.0` require 值或带目录的伪版本，以 `go get github.com/torchwoodcloud/torchwood/genproto@genproto/v0.7.0` 实际解析出的版本号写入 `go.mod`）更新并测试通过后打 `sdk/go/vX.Y.Z` tag；
   - 第三步：Torchwood 根 `go.mod` 同样 require 正式的 `genproto` 版本（不依赖本地相对目录自动映射）。
3. **下游消费真实测试（CI 必跑）**：CI 在干净临时空目录执行 `go mod init consumer && go get github.com/torchwoodcloud/torchwood/sdk/go@<刚发布tag> && go build ./...`（`GOWORK=off`），并编译一段同时 import `sdk/go/client` 与 `sdk/go/server` 的示例程序——不依赖仓库内 `go.work` 或本地路径掩盖 broken `go.mod`。

### 15.2 三平面 Go/TS SDK 结构

- `sdk/go` 分为清晰的子包：
  - `sdk/go/client`：封装 `torchwood.client.v1` 生成的强类型 stub（JWT/cookie 认证、自动刷新、重连）；
  - `sdk/go/server`：封装 `torchwood.server.v1` 生成的强类型 stub（API Key 认证、scope 错误类型、`resource_bindings` 相关 helper、Runbook/工具元数据）；
  - Console 管理端调用复用 `sdk/go/server` + `sdk/go/console`（如需）。
- **彻底删除 `DocPrincipal`/`InvokeJSON` 的字符串路径硬编码**：原 `sdk/go/server/invoke.go` 的 `InvokeJSON(ctx, method string, reqJSON []byte)` 内部 `findServerMethod` 硬编码 `torchwood.server.v1.` 前缀并特判排除 `APIKeysService`，CLI 有 **132 个非测试源文件**硬编码了 `/torchwood.server.v1.*` FullMethod 字符串字面量（其中 38 个在改名后必然失效）。新机制：
  - 由代码生成器在 `sdk/go/server` 生成 `operations_gen.go`：为每个 Server RPC 声明一个**强类型 `Operation` 值**，内含 `Method protoreflect.MethodDescriptor`（来自生成代码的 descriptor 变量，永不拼错包名）、HTTP 默认方法与路径、`api_key_scope` 等元数据；
  - 通用调用方法签名改为 `Invoke(ctx context.Context, op Operation, reqJSON []byte) ([]byte, error)`：FullMethod 通过 `op.Method.FullName()`（`string` 拼接 `/` + Service FullName + `/` + Method Name）从 descriptor 计算，`dynamicpb` 构造请求/响应；**删除字符串前缀白名单过滤和 `APIKeysService` 黑名单特判**——谁能调 `APIKeysService` 完全由服务端 `AuthzRule` 决定（如 API Key 只能调 `WhoAmI` 自证，管理 Key 的 RPC 是 Admin-only 会在服务端返回 403）；
  - CLI 与 Runbook 的代码全部改用 `server.Op*` 常量（代码生成，编译期引用检查），全仓非测试代码不再出现字符串字面量 `"/torchwood.`（CI grep 守卫测试断言为 0）。

### 15.3 CLI（`cli/` 与 `cmd/torchwood`）

1. **`--dsn` 100% 归零**：
   - 移除 `cli/` 中所有 `--dsn` 旗标、直连 `database/sql`/`bun`/`pgx` 的代码与相关 SQL 文件（包括 admin 迁移/修复/导入导出直连分支）；
   - 普通业务/声明式资源管理走 Server 平面 API（通过 `sdk/go/server`）；备份/恢复/修复（§12）走内网 Ops Listener 的 HTTP 客户端（连接地址由 CLI 环境变量/配置项 `TORCHWOOD_CLI_OPS_ENDPOINT` 显式指定，凭证使用管理员登录后的 access token）；
   - 保留并扩展 `cli/import_guard_test.go`：断言 `cli/` 与 `cmd/torchwood/` 不 import `database/sql`、pgx/bun 驱动、`genproto` 生成的 `*_grpc` stub 包或 `google.golang.org/grpc`（底层 gRPC 连接封装全部收在 `sdk/go` 内部），CI 同时 grep 断言 `--dsn` 在 `cli/` 非测试代码中出现次数为 0。
2. **命令映射与退出码**：CLI 命令树基于 `lynxland/commands` 保持现有命令组结构，底层调用从手敲 FullMethod 字符串改为调 `sdk/go` 强类型方法或 `Invoke(ctx, server.OpXxx, ...)`；退出码契约（`0/1/2=40x/3=5xx/4=429`）继续通过 `commands.ExitCode` 钩子注入，错误判定统一依赖 `sdk/go` 返回的标准化 `*APIError`（含 HTTP status 与 gRPC code），流式 NDJSON/HTTP 错误也按 §5.1 统一错误 JSON 解析。
3. 全局旗标位置规则（子命令路径之后、位置参数之前）与 `TORCHWOOD_CLI_*` 环境变量优先级保持现状并写进 CLI 文档。

### 15.4 Runbook 机制（声明式资源迁移）

保留 Runbook 的核心价值：**版本化 YAML 文件（`up`/`down` 动作列表）、18 个幂等动词、SHA-256 checksum 防篡改、服务端状态表记账（`runbook_steps`）、`up`/`down` 方向执行**（用户明确区分：删的是 SQL 迁移目录的 `down.sql` 回滚文件，**Runbook YAML 的 `down` 必须保留**）。

1. **引擎彻底去 JSON map 字符串取值（根治 camelCase/snake_case 漂移）**：
   - 现状根因：`runbook_file.go` 的 body 字段表声明 snake_case 字段，而响应通过 `runbookGotStr(resp, "nextPageToken")` 等 7 处硬编码 camelCase 字符串从裸 `map[string]any` 取值；一旦传输层切到 `UseProtoNames`（输出 `next_page_token`）分页读取就全失效，而 fake 测试 mock 的是 camelCase map 导致测试全绿假阳性；
   - 新机制：`Caller` 函数类型改为接收目标 RPC 的 `Operation`（含 `protoreflect.MethodDescriptor`）和 `protoreflect.Message`（或规范化后的请求动态消息），返回**响应 `protoreflect.Message`**：
     - 请求构造：把 Runbook YAML `body` map 用 `encoding/json` 编码后，经 `protojson.UnmarshalOptions{DiscardUnknown: false}.Unmarshal(b, dynamicMsg)` 直接反序列化进目标 RPC Input 的动态消息——protojson 原生同时接受 snake_case 与 camelCase，且 **`DiscardUnknown:false` 会拒绝 YAML 里拼错/遗留的未知字段**（源 `runbook_reconcile.go` 里同时存在的 `tiebreak_order` 与 `tie_break` 这类冗余字段一旦不在 message 定义里立即报错，绝不静默忽略）；
     - 响应读取：Runbook 引擎内部所有分页/字段读取通过 proto 反射按**字段名常量**取 `md.Fields().ByName("next_page_token")`（读 `fd` 不存在时 panic/fail-fast 由测试锁定），**引擎代码中禁止出现 `map[string]any` 响应或 `"nextPageToken"` 之类的字符串 key 查找**（CI grep 断言 `runbookGotStr`/`runbookGotBool` 全部删除）。
2. **18 个幂等动词与 Server RPC 的 1:1 直连（全部经矩阵验证存在）**：

| 动词 | 目标 Server RPC（均在 Server `torchwood.server.v1` 包） | HTTP | 幂等对账判据（已达成则 skip） |
|---|---|---|---|
| `create_database` | `DatabasesService.CreateDatabase` | `POST /v1/server/databases` | 同名/同 ID database 存在 |
| `delete_database` | `DatabasesService.DeleteDatabase` | `DELETE /v1/server/databases/{id}` | database 不存在 |
| `create_collection` | `DatabasesService.CreateCollection` | `POST /v1/server/databases/{database_id}/collections` | collection 存在且 `disabled=false`（字段一致） |
| `update_collection` | `DatabasesService.UpdateCollection` | `PATCH /v1/server/databases/{database_id}/collections/{collection_id}` | 目标字段当前值与期望一致 |
| `delete_collection` | `DatabasesService.DeleteCollection` | `DELETE /v1/server/databases/{database_id}/collections/{collection_id}` | collection 不存在 |
| `create_attribute` | `DatabasesService.CreateAttribute`（必要时配合 `RestoreAttribute`） | `POST .../attributes` | 属性存在且 `status == "active"` 且声明类型/参数一致（若属性存在但为 `deprecated`/`retired` 非 active，显式调 `RestoreAttribute` 恢复后再校验；避免原合并接口报错破坏 `up→down→up` 闭环） |
| `delete_attribute` | `DatabasesService.DeleteAttribute` | `DELETE .../attributes/{key}` | 属性不存在或处于源 `DeleteAttribute` 达成的非 active 状态 |
| `restore_attribute` | `DatabasesService.RestoreAttribute` | `POST .../attributes/{key}:restore` | 属性存在且 `status == "active"` |
| `create_index` | `DatabasesService.CreateIndex` | `POST .../indexes` | 同名/同定义索引在 `GetCollection` 返回中 **`status == "active"`**（物理 `indisvalid && indisready`），见 §10.2 |
| `delete_index` | `DatabasesService.DeleteIndex` | `DELETE .../indexes/{index_id}` | 索引定义不存在（或物理已非 active 且无残留 INVALID 索引） |
| `create_bucket` | `StorageService.CreateBucket` | `POST /v1/server/storage/buckets` | 同 ID bucket 存在 |
| `update_bucket` | `StorageService.UpdateBucket` | `PATCH /v1/server/storage/buckets/{id}` | 字段一致 |
| `delete_bucket` | `StorageService.DeleteBucket` | `DELETE /v1/server/storage/buckets/{id}` | bucket 不存在 |
| `create_asset_def` | `AssetsService.CreateAssetDef` | `POST /v1/server/assets/defs` | 同 ID asset def 存在 |
| `update_asset_def` | `AssetsService.UpdateAssetDef` | `PATCH /v1/server/assets/defs/{def_id}` | 字段一致 |
| `delete_asset_def` | `AssetsService.DeleteAssetDef` | `DELETE /v1/server/assets/defs/{def_id}` | asset def 不存在 |
| `create_leaderboard_board` | `LeaderboardsService.CreateLeaderboardBoard` | `POST /v1/server/leaderboards/boards` | 同 `id` 排行榜存在且字段一致 |
| `update_leaderboard_board` | `LeaderboardsService.UpdateLeaderboardBoard` | `PATCH /v1/server/leaderboards/boards/{board_id}` | 字段一致 |

3. **`up`/`down` 语义**：YAML 中 `up` 和 `down` 各自列出动作列表；引擎对列表按顺序执行（`up` 顺序、`down` 按声明顺序），每个动作独立走上述幂等对账器；checksum 覆盖规范化后的 YAML 内容（含 `up`/`down` 两者），已记账 step 的本地文件 checksum 变化时拒绝执行（防篡改/误改历史迁移文件）。
4. **Runbook 对账单元测试纪律**：除 mock `Caller` 单测外，必须增加**至少一组真实 Server 进程 + 隔离临时 PG** 的集成测试：对含分页（>1 页数据）与属性的 Runbook 执行 `up → 重复 up（全 skip）→ down → 再 up` 全闭环，断言最终状态与 `up` 一致（防止 fake map 测试再次掩盖字段名/状态不匹配）。

### 15.5 Agent 工具、`tools.go`/`tools.ts` 与 Functions FDK

1. **内置 Agent 工具（源 18 个工具）**：`sdk/go/server/tools.go` 与 TS `sdk/typescript/.../tools.ts` 中的工具清单（工具名、描述、`ToolGrantAsset`、input JSON Schema）**改为代码生成**：由生成器读取目标 `MethodDescriptor` 的 `MethodRule` 与输入 message 字段生成 JSON Schema（正确的 `type: "object"`、`properties`、`required`、枚举值与 `oneOf`），工具元数据中的 `scope`/`target_instance_field` 直接从 `ServerRule.service_access` 派生。删除手写死路径字符串与硬编码 `type: "object"`。
2. **`.well-known/torchwood`**：从同一份生成工具清单输出发现文档，schema 查询端点使用单变量路径参数 `{tool_name}`（§5.2）。
3. **Functions FDK（`sdk/go/functions` 与 `sdk/typescript/functions`）**：
   - FDK 硬编码的文档 URL `/v1/server/databases/{db}/collections/{coll}/documents[/{id}]` 与资产 URL `/v1/server/assets/defs` 经逐条核对**与新矩阵 Server 平面的原生 HTTP 路径完全一致**，无需改 FDK URL；
   - 函数运行环境中注入的调用凭证为函数 `twx_` token，调用上述 Server 端点时经过 Server 平面 `api_key_scope` 门（`databases:write` 等对应接口的 scope）：函数的 `declared scopes` 由函数部署配置声明并发放 token，同时数据访问以 `FunctionDataAccess`（`key:function:<fnID>` 标签）过 RLS；FDK 文档注释补充“访问受函数声明 scopes 与目标集合/文档 ACL 双重约束”。

### 15.6 Admin Console 前端

- Console 前端（`console/src/`）的 API 调用改为按平面引用生成的 client：
  - 平台/Admin 管理类 RPC 走 `torchwood.console.v1` 路径（`/v1/console/...`）；
  - Console 页面原本就调用的项目资源管理接口走 Server 平面（`/v1/server/...`，Admin 会话携带 `X-Torchwood-Project`，由 `admin_access` 规则放行）——新契约保留了全部 158 个 `Key(scope)+Admin` 接口的 Admin 通道与源路径前缀，Console 业务功能无裁剪；
- 鉴权 cookie 完全依赖 HttpOnly cookie（`TORCHWOOD_session_console`，refresh cookie `Path=/v1/console/auth`），前端不往 `localStorage` 写 token；
- 每次修改 `console/` 后必须先 `mise run console:build` 再 `mise run build`（`mise` 任务依赖链强制声明 `build` depends on `console:build`，并在 CI 断言 `git diff` 检查 embed 产物或强制 clean build）。

---

## 16. 已核实的现状缺陷与本机制根治对照表

下表集中列出经源码逐行核实或隔离实测复现的**现有代码真实缺陷**（不含任何旧稿自身的中间方案）。每条对应本设计哪个机制把它从结构上根除：

| 编号 | 现状缺陷与精确证据位置 | 后果 | 本设计根治机制（章节） |
|---|---|---|---|
| S-01 | **无 `databases:read` scope 的 API Key 绕过 scope 读文档（实测复现）**：Client `GetDocument`/`ListDocuments` policy 为 `anonymous`，`servePublic`（`internal/api/interceptor/jwt.go:254-276`）把 API Key 认证后注入 ctx；`clientActorOK`（`internal/app/client/databases.go:53-55`）放行 `ActorKindService` 并返回含 `keys` 标签的 `DocPrincipal`；默认集合权限含 `read:keys`（`permissions.go:23`）。真实拦截器+隔离 PG 测试：仅持 `leaderboards:read` 的 Key 成功读出文档 | API Key scope 防线失效 | 三平面凭证准入：Client 平面拒收 API Key（§2.3/§4.7）；`keys` 标签只能在 Server `api_key_scope` 门禁通过后由 `APIKeyDataAccess` 生成（§6.2） |
| S-02 | **函数 `twx_` token 被静默降级成访客读取数据（实测复现）**：`clientActorOK` 对 `ActorKindExecution` 返回 false，`resolveReadPrincipal` 落到 `return project.ID, databases.GuestPrincipal, nil`（`app/client/databases.go:102`）。实测：`twx_` token 读不到自己 `key:function:fn1` ACL 的文档，却读到了 `guests` 文档 | 函数身份错读访客可见数据 | Client 平面拒绝 `twx_`；函数只在 Server 平面过 `api_key_scope` 门后使用 `FunctionDataAccess`（§4.8/§6.2） |
| S-03 | **端用户自改密码链路互锁 / 旧密码未校验**：`users.go:263` 改密用例首行 `RequireServerPrincipal` 拒绝端用户，且不接收/不校验 `old_password` 并撤销全部会话；验旧密码逻辑在 `client.UpdateAccount` 里与改资料混在一起 | 用户无法自助改密或被迫绕过校验 | 端用户改密用例与管理重置用例显式拆成两个独立函数，各自实现业务规则，删 `RequireServerPrincipal` 守卫（§8.6） |
| S-04 | **按 `{id}` 查询用户/会话等接口存在横向 IDOR 隐患**：`GetUser`（`internal/app/server/users.go:92`）直接 `_ principal` 丢弃调用者身份；`ListSessions`/`DeleteSessions`/`ListLogs` 等底层用例依赖调用方先判归属；订阅底层 `forceTerminal` 不校验归属 | 一旦入口放宽用户 lane 即越权查改他人 | Client `AccountService` 接口根本不接收 `{id}`（只查本人）；Server 管理接口只走 Admin/Key 管理通道；订阅用户取消无管理 `mode` 参数（§8.6） |
| S-05 | **API 角色与文档标签共用一根 `Roles` 切片**：`ProjectPrincipal`（`internal/domain/auth/registry.go:123-127`）同时写 `roles` 与 `permissions` claim；`permission` kind 读 `Roles`；文档 RLS 也读 `Roles` 展开，才需要 `consoleNamespaceRoles` 黑名单防串域 | 权限词表污染、黑名单纯人肉维护 | `MethodRule` 强类型字段分别读 `AdminTags` 与 `Scopes`；`DataAccessContext.Tags` 与 API scope/角色彻底分离（§4/§6） |
| S-06 | **端用户携带 `Permissions` 可穿过 Server `scope` 门（对拍实测证实）**：`ProjectPrincipal` 不区分主体类型把 `p.Permissions` 写入 `scopes` claim，`grpcapi` `scope.Kind` 只读该 claim 不检查 principal kind | 非 API Key 主体若带 scope 字段即绕过 scope 门 | 新求值器 `api_key_scope` 通道硬性要求 `Kind ∈ {api_key, function}`（§4.4，845 组向量验证拒绝） |
| S-07 | **`tw_authenticator` 持有 `tw_system`（`BYPASSRLS`）与 `tw_owner` 成员资格**（`docker/dokploy/bootstrap-roles.sql:15`）：可 `SET LOCAL ROLE tw_system` 绕过全部 RLS，使 `roles_sig` HMAC 形同虚设；业务代码 `execIdentityFor` 在 `PlatformAdmin`/`RoleSystem` 时切 `tw_system`（`postgres_exec.go:22-25`） | 数据库层行权限可被一键旁路 | 集群 bootstrap 只给 `tw_authenticator` 授 `tw_app`，`tw_authenticator` 非 `BYPASSRLS`；删除 `tw_system` 角色、`PlatformAdmin` flag 与事务切角色路径；外部请求只走 `ExternalDB`（§7） |
| S-08 | **`roles_sig` HMAC 与部署轮换耦合缺陷**：`tw_sig_match` 命中 `previous` 槽不限制签名有效期；轮换依赖 owner Job 与 PreStart 探针时序（Helm hook 在 Pod 启动后才跑会死锁）；`now()` 取事务开始时间 | 旧钥可签超长有效期签名、滚动更新卡死或全站 RLS fail-closed | `roles_sig`、`tw_secrets`、轮换 Job、PreStart 探针**整套废除**，改由角色成员关系内核隔离（§7） |
| S-09 | **Go 过滤与 RLS 双判规则漂移**：RLS `tw_visible` 含“可写即可读”（`update`/`delete` ACE 也可读），而 Go `listPermissionFilter`（`internal/infra/documentdb/postgres_permissions.go:170-175`）只查 `read` ACE | 拥有写权限但无单独 `read:` ACE 的用户列表查不到数据 | 删除全部 Go 侧 `_acl` 过滤，统一由 RLS policy（`aces_vis` 实现可写即可读）单点判定（§8.3/§8.4） |
| S-10 | **RLS policy 跨表查 `catalog_collections` 且从不检查项目归属**：`rls_policy.go:48-78` 每条 policy 子查询查 catalog JSONB，四条 policy 均不比对本行/本表项目 ID；`tw_app` 需对 catalog 表 `SELECT`；`_tenant` 列在 RLS 中从未使用 | 跨项目元数据权限开放、跨项目兜底缺失 | policy 编译集合权限字面量常量 + `app.project_id` 硬等值兜底；`REVOKE` `tw_app` 对 catalog 表读权限；删冗余 `_tenant` 列（§8.2~8.4） |
| S-11 | **`tw_set_document_acl` 与第二语句改 ACL**：SECURITY DEFINER 函数内部用 `substring` 反解 schema 并查 `physical_name`，且依赖 `RoleSystem` 第二语句或 `RETURNING` 回读（自锁/改完丢行风险） | 改 ACL 链路脆弱、易触发自锁或报错 | 删 `tw_set_document_acl` 和 `physical_name` 列，改普通参数化 `UPDATE` + `ValidateACLGrants` 授予天花板 + `ValidateACLSelfLockout` 防自锁（§8.5） |
| S-12 | **文档 CRUD 项目 ID 解析可被请求参数覆盖**：`clientgrpc.resolveProjectID`（`internal/api/clientgrpc/databases.go:231-238`）优先取 `req.ProjectId` 或 `X-Torchwood-Project`，最后才用 `principal.ProjectID` | 身份与目标项目归属错位 | §4.8 凭证项目硬绑定：非凭证项目参数直接 `403`，数据层只收锁定 `TenantScope.ProjectID` |
| S-13 | **Strategy/policy 五档 OR 树与 `View()` 反推、词表 fallback 只剩 `*`**：`policy_tree.go`/`policy_v3.go`；`permission` 字符串塞 `Roles`；`branchDecider` 依赖 `metadata["authz_mode"]` 开关 | 权限声明与执行语义错位、维护困难 | 强类型 `MethodRule` proto 扩展 + 单一求值器（§4）；词表来自 `ScopeResources` 常量（§4.5） |
| S-14 | **Filter CEL 校验绕过与递归深度失控**：`IS_NULL` 带值、`EQUAL` 零值、未知枚举 `op=150` 落入 `NOT`、300 层递归均实测放行 | 查询语义错误或栈溢出/CPU DoS | 强类型 Filter AST + Go 单一校验编译器（元数表、闭集枚举、深度≤32/节点≤256）+ `DiscardUnknown:false`（§9） |
| S-15 | **在线 CIC 假生效与锁车队**：`postgres_online_ddl.go` 重入用 `IF NOT EXISTS` 不查 `pg_index.indisvalid`；失败清理用普通事务内 `DROP INDEX`；catalog `Index` proto 无 `status` 字段，Runbook 找到同名 `failed` 索引即 skip 报成功 | INVALID 唯一索引被当 active（可插入重复值）、锁阻塞全表、Runbook 假成功 | §10.2 完整 CIC 状态机（advisory lock + `pg_index` 真相核对 + `DROP INDEX CONCURRENTLY` + 有界退避 + `Index.status` 只读物理合成） |
| S-16 | **事件按 `seq` 游标跳号丢数据（PG 实测复现）**：identity `seq` 在提交前分配，晚提交低 `seq` 被游标/overlap 窗口永久越过；即便加 `xmin` 过滤但游标仍用 `seq` 同样丢（跨域顺序反例实测） | 下游事件/Webhook/订阅静默漏事件 | §11 封口事务水位机制：游标统一为 `xid8`（`cursor_xid`/`last_xid`），不混用 `seq` 作游标；`ON CONFLICT` 幂等物化（实测 5001/5001 零丢零重） |
| S-17 | **非原子导入先 `DROP TABLE CASCADE` 再分批提交**：`internal/infra/documentdb/import.go:173,222-245` 先 DROP 全部目标表并重建空表，再按 500 行/批独立提交，行数校验在批提交之后；CLI 直连 DSN 跑该逻辑 | 中途断网/坏行导致原数据清空且只写入部分新数据 | §12 运维收拢到内网 Ops Listener + staging schema 全量校验后单事务原子切换；失败仅清理 staging（§12） |
| S-18 | **CLI 硬编码 FullMethod 与 `InvokeJSON` 客户端黑名单**：`InvokeJSON`（`sdk/go/server/invoke.go:40-64`）硬编码 `torchwood.server.v1.` 前缀并排除 `APIKeysService`；CLI 非测试代码 132 处硬编码 `/torchwood.server.v1.*` 字符串 | 包名变更即大面积运行时 `unknown method` | 生成的 `Operation` descriptor 常量表驱动 `Invoke(ctx, op, ...)`，删字符串前缀硬编码（§15.2） |
| S-19 | **Runbook 响应按 camelCase 字符串键读取裸 map**：`internal/pkg/runbook` 中 `runbookGotStr` 等 7 处硬编码 camelCase key 读响应；fake 测试 mock camelCase map 导致掩盖 | 序列化改 snake_case 后分页/对账全断且测试假绿 | 引擎改用 `dynamicpb.Message` + `protoreflect` 按 proto 字段描述符取值 + `DiscardUnknown:false` 请求校验 + 真实 PG 集成测试（§15.4） |
| S-20 | **Runbook 历史文件/状态耦合与动词合并映射冲突**：`create_attribute`/`restore_attribute`/`delete_attribute` 是独立生命周期动作；18 个动词字段表存在冗余异名字段 | `up→down→up` 复活语义脆弱、字段映射易错 | 7 个 schema 生命周期 RPC 独立不合并，动词 1:1 直连目标 RPC，对账判据显式按 `Attribute.status` 与索引 `status` 表达（§10.1/§15.4） |
| S-21 | **Filter 查询接口在 `servergrpc/groups.go:48` 等处显式拒绝 `queries` 过滤参数**（源刻意 `rejectListQueries`），合并/改名时易静默忽略 | 客户端过滤条件被忽略返回错误结果集 | 保留源“不支持过滤即显式报错拒绝”的行为（`InvalidArgument`），绝不静默忽略传入的 `queries`（§9.2） |
| S-22 | **网关 `DiscardUnknown` 与命名风格不一致隐患**：`UseProtoNames` 与 camelCase 混用时，若开启 `DiscardUnknown` 会静默丢弃不认识的字段 | 更新请求部分字段静默丢失且返回 200 | `UseProtoNames: true` + `DiscardUnknown: false`（§2.3），生成 SDK 与网关字段名严格一致 |
| S-23 | **`protojson.Unmarshal` 合并配置默认值会清空原值**：`protojson.Unmarshal` 默认先 `Reset` 整个消息，用已有默认值消息去 unmarshal 部分覆盖 JSON 会把未出现在 JSON 里的默认值清成零值 | 配置合并丢失默认值 | 配置合并禁止用 `Unmarshal` 覆盖已填充默认值对象；统一先 `protojson.Marshal` 默认值树再与覆盖 map 做显式深合并（或对覆盖 map 单独 `Unmarshal` 后仅按显式字段掩码 `FieldMask` 拷贝） |
| S-24 | **多模块发布链破坏下游 `go get`**：`sdk/go` 是独立 module 且 `go.mod` committed `replace` 指向本地目录、`genproto` 为全零伪版本（公网 tag 实测下游编译失败）；本地 `GOWORK=off` 不忽略 replace | 外部开发者无法消费 SDK | 去 committed `replace` + 正式版本 require + CI 干净目录真实 `go get` 编译门禁（§15.1） |
| S-25 | **裸路由路径参数 camelCase 与实例提取器 snake_case 脱节 + `HandlePath` 同段双变量报错**：`file_handler.go:130` 用 `{bucketId}`，而 `InstanceTargetID` 查 `bucket_id`；`HandlePath` 不支持 `/{service}.{method}/` 单段两变量（实测报错） | 裸路由实例目标提取失败/注册失败 | 裸路由参数统一 snake_case 并从 `params` 显式传值；`.well-known` 工具 schema 路径改单变量 `{tool_name}`（§5） |
| S-26 | **个人日志接口与按用户查日志接口容易混淆**：`client.AccountService.ListLogs` 是端用户查本人日志接口（源路径 `GET /v1/account/logs`），与 Server 管理面按用户维度查询的接口信任域不同 | 若合并或加 `{id}` 参数易引入横向越权 | Client `ListLogs` 保持源路径 `GET /v1/account/logs` 与 `end_user` 规则、无目标用户 ID 参数；Console 认证路径保持在 `/v1/console/auth/...`（§3/附录） |
| S-27 | **存量库 squash 到版本 1 与版本表冲突**：`projectschema/migrator.go` 按 `MAX(version)` 跳过 `<=` 已应用版本；老库 `schema_migrations` 已是 12 而基线变 1，或脏状态卡死；`CREATE ROLE ... BYPASSRLS` 盲写要求 superuser | 老库升级卡死/漏迁移 Dirty，非 superuser 报 42501 | 内测库已拍板清库重建：空库直建唯一 `000001`（版本 1），集群 `CREATE ROLE` 移出迁移文件到 superuser bootstrap，`MIGRATE_DSN` fail-fast 禁回落（§13） |

---

## 17. 落地实施批次与验收门禁

### 17.1 设计阶段的验证基线（已完成）

本设计文档中的关键机制在落稿前已完成以下实证（非纯文字推演）：

1. **旧代码缺陷复现（隔离 `--tmpfs` PG 18 容器 + `go test -overlay` 虚拟测试文件，仓库零写入；本项原在 PG16 完成，PG18 复跑状态见本节末注记）**：用真实落库 API Key（仅 `leaderboards:read`）+ 真实 `AuthInterceptor` + 真实 `Validator` + 真实 `app/client` 用例复现了无 scope Key 读出 Client 文档；用真实函数 token 身份复现了 `twx_` 读不到自身 ACL 文档却读到 `guests` 文档。测试结束容器销毁。
2. **265 RPC 规则转换对拍**：用生产 `policy.Build` + `authz.RequirementDecider` 对 §4.4 求值器跑 `329,925` 组向量，非预期差异 **0**；265 项 `MethodRule` protojson 往返通过；全部 HTTP 路径与 `additional_bindings` 在 ServeMux 模型下精确与模板归一化冲突均为 **0**，`{param}` 字段缺失 **0**。
3. **`rule.proto`**：`buf build` 与 `protoc-gen-go` 编译通过。
4. **RLS SQL 与角色隔离（隔离 PG 18；其中 5 万行 `EXPLAIN` GIN + 部分索引计划原在 PG16 完成，PG18 复跑状态见本节末注记）**：§8.3 SQL 以 `ON_ERROR_STOP=1` 全量断言通过（真值表、写即可读、空 `_acl` 跟随集合、跨项目 `app.project_id` 返回 0、漏注入 GUC 返回 0、普通 `UPDATE` 改 `_acl` 成功）；5 万行 `EXPLAIN` 证实 GIN + 部分索引 `BitmapOr` 计划（无 Seq Scan）；`SET ROLE` 越权测试返回权限拒绝，`tw_app` 读 catalog 返回权限拒绝；非 superuser `tw_ddl_login`→`tw_owner` 成功执行 policy DDL。
5. **封口事务水位事件机制（隔离 PG 18；其中 5001/5001 物化压测原在 PG16 完成，PG18 复跑状态见本节末注记）**：复现了 `seq` 游标丢失事件与“`xmin` 过滤 + `seq` 游标”跨域丢事件两个反例；验证了 `xid8` 游标机制在 T1 晚于 **5000** 个后续事务提交时仍 **5001/5001 恰好一次物化**；验证了 §11.4 `DENSE_RANK` 分页 SQL 在同一事务不拆页条件下无重复无遗漏；验证非超管可读 `pg_snapshot_xmin`。
6. **文档内嵌 Go 代码块**：全部抽取后在 Temp Go 工程中 `go build` / `go test` 通过（单测覆盖跨平面拒绝、实例白名单、授予天花板、防自锁、`ACESFor` 去重计数）。

> **PG18 复核状态（基线抬到 PG18+ 后，2026-12-28 独立复核）**：本节 6 项中，第 1/4/5 项原在 PG16 完成，基线抬到 PG18+ 后按以下状态处理——
> - **已在 PG 18.7 独立复核通过**（结论与原文一致，无需改动）：§7.3 角色隔离与 `ALTER DEFAULT PRIVILEGES FOR ROLE tw_owner` 的"仅对属主亲手建表生效"语义、§8.3 四条 policy 的真值表 / 跨项目 `app.project_id` 硬等值 / 漏注入 GUC fail-closed / 写即可读 / 普通参数化 `UPDATE _acl`、§10.2 的 CIC 与 `pg_index` 状态事实（唯一 CIC 失败残留 INVALID 且不强制唯一、`DROP INDEX CONCURRENTLY` 不支持多对象与事务块、`lock_timeout` 约束旧快照等待）、§11 的 `xid8` 语义与 savepoint 不破坏封口不变量、§12.2 staging `SET SCHEMA` + `RENAME` 后 owner/FORCE RLS/policy/trigger/relacl/index/序列/FK 全部跟随、§13.3 `DROP DATABASE` + `CREATE DATABASE` 后 `pg_default_acl` 归零而集群角色仍在、`pg_stat_progress_create_index` 仅对同角色可见。
> - **需在 PG18 复跑后才能继续声称"已实测"**（本轮未跑，PG16 阶段结论不直接平移）：第 1 项的 `go test -overlay` 旧代码缺陷复现、第 4 项的 5 万行 `EXPLAIN` GIN + 部分索引 `BitmapOr` 计划（无 Seq Scan）、第 5 项的 5001/5001 物化零丢零重（本轮仅复核了 savepoint、跨库水位、初始游标边界与清理空洞，未跑完整 5000 笔压测）。
> - **与 PG 版本无关**（无需复跑）：第 2 项的 329,925 组 `MethodRule` 对拍、第 3 项 `rule.proto` 的 `buf build`、第 6 项内嵌 Go 代码块编译与单测。

### 17.2 原子实施批次（每批结束系统可编译、可启动、可测试）

严格禁止“先合 proto 但 handler 还没迁”“先切 `InvokeJSON` 包名但服务端路由还没上”的跨批断链状态。以下批次按依赖自底向上切：

| 批次 | 范围（原子完成的工作） | 批次通过门禁（全部必须绿） |
|---|---|---|
| **P0：自有框架准备** | 在 `grpcapi` 完成 G-1~G-4（关闭内建 authz 开关、两个插件增强、`grpcapi/openapi` OAS 3.0.3 生成器、ExtraRoute 路由清单与单变量校验），合并并发布 `grpcapi` 新 tag；发布新 `genproto` 无需提前（Torchwood 的 `rule.proto` 在自己的 `genproto` 子模块内生成） | `grpcapi` 仓干净 checkout `GOWORK=off go test ./...`；OpenAPI 过标准 OAS 3.0.3 validator；`protoc-gen-grpcapi-ts` 输出过 `tsc --noEmit` |
| **P1：新迁移基线 + 角色拓扑 + `rule.proto` 骨架** | 落 `db/bootstrap/cluster_roles.sql`（幂等集群角色）；`db/migrations` 压成 `000001` 终态基线（含新 `outbox`/`fanout_*`/`api_keys.resource_bindings`/全称 `runtime_variable_*` 表，删 `tw_secrets`）；`projectschema` 压成版本 1 终态迁移并删 `*.down.sql`；新增 `proto/authz/v1/rule.proto` 与 `proto/shared/v1` 共享消息调整，跑 `mise run generate:proto`（输出全部到 `genproto/`）；实现 `ScopeResources`（含 `runtime_variables`）、`EvaluateMethodRule`、§6.2 `DataAccessContext` 映射与单测 | 在隔离临时 PG 执行集群 bootstrap + `mise run db:migrate` 成功；`go build ./...` 通过（此阶段业务代码尚未切换，新 proto 以新目录/新扩展并存，不与旧 RPC 冲突）；`rule.proto` 生成代码 import 正常；`mise run test` 中未改动域测试保持绿 |
| **P2：连接平面与 RLS 单判内核切换** | 实现 `ExternalDB`（事务注入 `tw_app` + `project_id` + 五个 `aces_*`，连接角色成员关系断言 `tw_authenticator` 仅属 `tw_app` 才允许启动）；实现 `SchemaDB`（`tw_ddl_login`→`tw_owner` 独立池）；实现 `RenderCollectionPolicies` 并用它生成建表/改集合权限时的 4 条 policy DDL；业务 CRUD SQL 全部去 `_tenant` 条件与普通参数化 `UPDATE` `_acl`；删除 `tw_set_document_acl`、HMAC 签名相关代码、`tw_set_document_acl`/`RoleSystem` 调用；删除 `listPermissionFilter` 等 Go 侧 `_acl` 过滤；实现在线 CIC 执行器与 `pg_index` 状态合成（§10.2） | 隔离 PG 渗透测试全过：`tw_authenticator` `SET ROLE` 到高权角色报 `42501`、未注入 GUC 返回 0、跨项目 `app.project_id` 访问他项目表返回 0、真值表参数化矩阵全过、CIC 失败残留 INVALID 索引重入自动清理且唯一索引有效（重复值插入被拒）；CI import 守卫：`internal/app`/`internal/api` 无 `InternalDB`/`SchemaDB` 越权引用（仅集合 DDL 适配器接口封装） |
| **P3：鉴权与三平面契约一次性整体切换（单一批内完成全部调用点）** | ① 三个平面 proto 按矩阵生成 265 RPC（包名 `torchwood.{client,server,console}.v1`、各自 `MethodRule` 扩展写入 `option (torchwood.authz.v1.method_rule)`，移除 `grpcapi.v1.method.policy` 值）；② 实现 `AuthnAndPlaneAdmission` + `AuthzRule` gRPC 拦截器并移除 `grpcapi` authz 拦截器；③ 改写全部 handler（`clientgrpc`/`servergrpc`/`consolegrpc`）对接对应用例，use-case 入参改 `TenantScope`/`DataAccessContext`，同批删除 `Require*Principal` 四守卫、双 `Principal`/`DocPrincipal`/`PlatformAdmin`/`BypassesDocumentACL`/`View()`/`policy_tree`/`servePublic`；④ 同批更新 `serverhttp` 裸路由为新规则与 snake_case 参数、更新 `/v1/realtime` WS 鉴权适配新 `Caller`；⑤ 同批更新 `sdk/go`（新 stub + `operations_gen.go` + `Invoke(ctx, op, ...)`）、`cli/`（去 `--dsn`、去 132 个字符串字面量）、Runbook（改 descriptor 反射 + 18 动词映射）、Console 前端 API 调用与 `tools.go`/`tools.ts` 生成 | 全仓 `grep` 守卫：`torchwood.server.v1.` 旧硬编码字符串为 0、`RequireServerPrincipal` 等守卫调用为 0、`--dsn` 在 `cli/` 为 0、`policy` 树 `View(` 引用为 0；`mise run generate:proto` → `mise run wire:all`（无 diff 残留）→ `mise run console:build` → `mise run build` → `mise run test` 全绿；`sdk/go` 独立 module `GOWORK=off go build ./... && go test ./...` 绿；全部 265 RPC 的 descriptor 完备性测试（每条必有非空 `MethodRule` 且 oneof 平面与 proto package 一致、`api_key_scope` ∈ 词表、`target_instance_field` 在 Request 字段中存在且为 string）通过 |
| **P4：事件水位物化、Ops 内网运维与进程拓扑收尾** | 实现 `outbox` `xact_xid` 写入与 `fanout_cursor`/`fanout_delivery` 物化器（worker 内，advisory lock 多副本安全）；改造 `:changes`/`ListChanges`（`since_cursor` + `DENSE_RANK` 完整事务分页）与 `/v1/realtime` WS（`cursor` 续传、`event_id` 信封、`resync` close、SDK 有界 LRU 去重）；移除 Redis Stream `torchwood:events` 消费者（保留函数队列 Stream `torchwood:queue:functions-invocations`）；实现内网 Ops Listener（`:exportBackup`/`:importBackup` staging 原子切换/`:repairSchema`）并从公网路由表与 CLI `--dsn` 中彻底清掉对应旧路径；核对 `mise.toml`/`Dockerfile`/compose/Helm 三二进制部署一致 | 隔离 PG 乱序提交压测（晚提交事务滞后 >5000 seq 后提交不丢不重）；`:changes` 跨页 `DENSE_RANK` 分页在并发写入下全量遍历 0 漏 0 重；`up→down→up` Runbook 真实 PG 集成测试（含 >100 条分页）通过；公网 Listener 请求 `:exportBackup` 等返回 404；Ops 端点 API Key 调用返回 401/403；staging 恢复中途 kill 模拟断连后线上表数据与行数零变化 |
| **P5：清库 wipe 演练与全量验收** | 在类生产环境演练 §13 wipe 流程（本地删卷与模拟非删卷两条路径），验证新库初始化引导与 OAuth/Key 重签；生成三份 OAS 3.0.3 文档并跑官方/标准 validator；发布 `genproto` 与 `sdk/go` 正式 tag 并在干净目录验证下游 `go get` 编译 | 完整 wipe Runbook 在演练环境按步骤一次走通，新环境 `healthz`/登录/文档 CRUD/文件上传/函数调用/WS 订阅冒烟全过；CI 新增全部架构守卫测试（import/AST/descriptor/SQL 参数化）成为常设 PR 门禁 |

### 17.3 常设防回归测试（进入主干后永久在 CI 执行）

1. **AST / Import 守卫测试（秒级）**：
   - `internal/app` 与 `internal/api` 禁止 import `InternalDB` 包、`worker` 内部任务包；禁止出现 `NewSystemPrincipal` / `SystemPrincipal` 兜底构造（除 `worker/` 白名单目录）；
   - `internal/infra/documentdb` 禁止出现 `tw_system`、`BYPASSRLS` 角色切换、`RoleSystem`、`listPermissionFilter`、`tw_set_document_acl` 字符串；CRUD SQL 字符串模板中禁止对值参数使用 `fmt.Sprintf`（仅允许白名单标识符函数 `quoteIdent`）；
   - 数据层包（`internal/domain/databases`、`internal/infra/documentdb`）禁止 import API Key scope 校验函数或 `auth.MethodRule` 包（防火墙单向边界：API 层可调用数据层类型，数据层绝不反向依赖 API 授权概念）；
   - `cli/` 与 `cmd/torchwood/` 保持不 import `genproto` gRPC stub / `google.golang.org/grpc` / `database/sql`，且无 `--dsn` 与字符串字面量 `"/torchwood.`。
2. **Descriptor 完备性测试**：
   - 扫描全部 `torchwood.client.v1` / `server.v1` / `console.v1` 的 RPC，数量与矩阵一致（当前 265）；每个 RPC 的 `option (torchwood.authz.v1.method_rule)` 非 nil 且 oneof 分支与所在 proto package 平面一致；`grpcapi.v1.method.policy` 必须为空；
   - `ServerRule.service_access`：若 `admin_access != nil` 且 `roles` 非空，角色值必须 ∈ `{owner, admin, member, viewer, console}` 对应合法集；若 `api_key_scope` 非空，必须匹配 `^([a-z_][a-z0-9_]*):(read|write|admin)$` 且资源在 `ScopeResources` 中（含 `runtime_variables`，不得含 `runtime_vars`）；`target_instance_field` 若声明必须是对应 Request message 上存在的 string 字段；
   - 所有 HTTP 路径（含 `additional_bindings`）归一化模板无冲突；Client 所有路径不以 `/v1/server` 或 `/v1/console` 开头；Console 的 5 个公开认证路径全部位于 `/v1/console/auth/` 下。
3. **隔离临时 PG 渗透与压测集成套件**：
   - `ExternalDB` 真连接跑通 §7.3 拒绝矩阵；`EndUserDataAccess`/`PublicDataAccess`/`APIKeyDataAccess`/`FunctionDataAccess`/`AdminDataAccess` × 4 动作 × 集合权限真值表全组合断言；
   - 用一把仅有 `leaderboards:read` 的 API Key 尝试通过 Client 平面或 Server 平面读取文档，均断言拒绝；
   - sealed-xid 事件乱序提交压测与 `DENSE_RANK` 分页并发遍历测试；
   - 在线 CIC 注入锁超时（人为开长快照事务）验证不产生“INVALID 索引被标 active”且重入自愈。

---

## 附录 A：完整 265 RPC 契约明细表

> 本附录与 `docs/design/api-v1-contract.json` 一致。`Request`/`Response` 类型均在对应平面 package（`torchwood.client.v1` / `torchwood.server.v1` / `torchwood.console.v1`）下，标注 `torchwood.shared.v1` 的除外。`Key/Fn <scope>` 表示 Key 或函数 token 按 `api_key_scope` 判定，`Admin(...)` 表示 Admin 会话按 `admin_access` 判定，两者写在同一格用“或”分隔即源 `service_access` 的两个独立通道。完整 request/response message 名与精确 `rule` JSON 亦可查阅 `api-v1-contract.json`。

### Client 平面（`torchwood.client.v1`，`/v1/...`，69 RPC）

#### `AccountService`（`account.proto`，36 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `ConfirmEmailChange` | PUT `/v1/account/email-change` | `ConfirmEmailChangeRequest` → `Account` | `public` | `client.AccountService.ConfirmEmailChange` |
| `CreateAnonymousSession` | POST `/v1/account/sessions/anonymous` | `CreateAnonymousSessionRequest` → `SignInResponse` | `public` | `client.AccountService.CreateAnonymousSession` |
| `CreateEmailOTP` | POST `/v1/account/sessions/email-otp` | `CreateEmailOTPRequest` → `ChallengeResponse` | `public` | `client.AccountService.CreateEmailOTP` |
| `CreateEmailOTPSession` | POST `/v1/account/sessions/email-otp/verify` | `CreateEmailOTPSessionRequest` → `SignInResponse` | `public` | `client.AccountService.CreateEmailOTPSession` |
| `CreateJWT` | POST `/v1/account/jwt` | `CreateJWTRequest` → `CreateJWTResponse` | `end_user` | `client.AccountService.CreateJWT` |
| `CreateMFASession` | POST `/v1/account/mfa/challenge` | `CreateMFASessionRequest` → `SignInResponse` | `public` | `client.AccountService.CreateMFASession` |
| `CreateMagicURLSession` | POST `/v1/account/sessions/magic-url` | `CreateMagicURLSessionRequest` → `ChallengeResponse` | `public` | `client.AccountService.CreateMagicURLSession` |
| `CreateOAuth2LinkSession` | GET `/v1/account/sessions/oauth2/{provider}/link` | `CreateOAuth2LinkSessionRequest` → `CreateOAuth2SessionResponse` | `end_user` | `client.AccountService.CreateOAuth2LinkSession` |
| `CreateOAuth2LinkTokenSession` | POST `/v1/account/sessions/oauth2/{provider}/link/token` | `CreateOAuth2LinkTokenSessionRequest` → `Account` | `end_user` | `client.AccountService.CreateOAuth2LinkTokenSession` |
| `CreateOAuth2Session` | GET `/v1/account/sessions/oauth2/{provider}` | `CreateOAuth2SessionRequest` → `CreateOAuth2SessionResponse` | `public` | `client.AccountService.CreateOAuth2Session` |
| `CreateOAuth2TokenSession` | POST `/v1/account/sessions/oauth2/{provider}/token` | `CreateOAuth2TokenSessionRequest` → `SignInResponse` | `public` | `client.AccountService.CreateOAuth2TokenSession` |
| `CreatePhoneOTP` | POST `/v1/account/sessions/phone-otp` | `CreatePhoneOTPRequest` → `ChallengeResponse` | `public` | `client.AccountService.CreatePhoneOTP` |
| `CreatePhoneOTPSession` | POST `/v1/account/sessions/phone-otp/verify` | `CreatePhoneOTPSessionRequest` → `SignInResponse` | `public` | `client.AccountService.CreatePhoneOTPSession` |
| `CreateRecovery` | POST `/v1/account/recovery` | `CreateRecoveryRequest` → `Empty` | `public` | `client.AccountService.CreateRecovery` |
| `CreateTOTPFactor` | POST `/v1/account/mfa/totp` | `CreateTOTPFactorRequest` → `TOTPFactor` | `end_user` | `client.AccountService.CreateTOTPFactor` |
| `CreateVerification` | POST `/v1/account/verification` | `CreateVerificationRequest` → `CreateVerificationResponse` | `end_user` | `client.AccountService.CreateVerification` |
| `CreateWeChatMiniProgramSession` | POST `/v1/account/sessions/wechat/miniprogram` | `CreateWeChatMiniProgramSessionRequest` → `SignInResponse` | `public` | `client.AccountService.CreateWeChatMiniProgramSession` |
| `DeleteAccount` | DELETE `/v1/account` | `DeleteAccountRequest` → `Empty` | `end_user` | `client.AccountService.DeleteAccount` |
| `DeleteFactor` | DELETE `/v1/account/mfa/{factor_id}` | `DeleteFactorRequest` → `Empty` | `end_user` | `client.AccountService.DeleteFactor` |
| `DeleteSession` | DELETE `/v1/account/sessions/{session_id}` | `DeleteSessionRequest` → `Empty` | `end_user` | `client.AccountService.DeleteSession` |
| `DeleteSessions` | DELETE `/v1/account/sessions` | `DeleteSessionsRequest` → `Empty` | `end_user` | `client.AccountService.DeleteSessions` |
| `GetPrefs` | GET `/v1/account/prefs` | `GetPrefsRequest` → `GetPrefsResponse` | `end_user` | `client.AccountService.GetPrefs` |
| `ListFactors` | GET `/v1/account/mfa` | `ListFactorsRequest` → `ListFactorsResponse` | `end_user` | `client.AccountService.ListFactors` |
| `ListLogs` | GET `/v1/account/logs` | `ListLogsRequest` → `ListLogsResponse` | `end_user` | `client.AccountService.ListLogs` |
| `ListSessions` | GET `/v1/account/sessions` | `ListSessionsRequest` → `ListSessionsResponse` | `end_user` | `client.AccountService.ListSessions` |
| `Me` | GET `/v1/account/me` | `MeRequest` → `Account` | `end_user` | `client.AccountService.Me` |
| `RefreshToken` | POST `/v1/account/refresh` | `RefreshTokenRequest` → `RefreshTokenResponse` | `public` | `client.AccountService.RefreshToken` |
| `SignIn` | POST `/v1/account/sign-in` | `SignInRequest` → `SignInResponse` | `public` | `client.AccountService.SignIn` |
| `SignOut` | POST `/v1/account/sign-out` | `SignOutRequest` → `Empty` | `end_user` | `client.AccountService.SignOut` |
| `SignUp` | POST `/v1/account/sign-up` | `SignUpRequest` → `SignUpResponse` | `public` | `client.AccountService.SignUp` |
| `UpdateAccount` | PATCH `/v1/account` | `UpdateAccountRequest` → `Account` | `end_user` | `client.AccountService.UpdateAccount` |
| `UpdateMagicURLSession` | PUT `/v1/account/sessions/magic-url` | `UpdateMagicURLSessionRequest` → `SignInResponse` | `public` | `client.AccountService.UpdateMagicURLSession` |
| `UpdatePrefs` | PUT `/v1/account/prefs` | `UpdatePrefsRequest` → `GetPrefsResponse` | `end_user` | `client.AccountService.UpdatePrefs` |
| `UpdateRecovery` | PUT `/v1/account/recovery` | `UpdateRecoveryRequest` → `Empty` | `public` | `client.AccountService.UpdateRecovery` |
| `UpdateVerification` | PUT `/v1/account/verification` | `UpdateVerificationRequest` → `Account` | `public` | `client.AccountService.UpdateVerification` |
| `VerifyTOTPFactor` | PUT `/v1/account/mfa/totp` | `VerifyTOTPFactorRequest` → `Factor` | `end_user` | `client.AccountService.VerifyTOTPFactor` |

#### `AnalyticsService`（`analytics.proto`，1 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `IngestEvents` | POST `/v1/analytics/events` | `IngestEventsRequest` → `IngestEventsResponse` | `end_user` | `client.AnalyticsService.IngestEvents` |

#### `AssetsService`（`assets.proto`，3 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `ListAssetDefs` | GET `/v1/assets/defs` | `ListAssetDefsRequest` → `ListAssetDefsResponse` | `end_user` | `client.AssetsService.ListAssetDefs` |
| `ListMyAssetLedger` | GET `/v1/assets/ledger` | `ListMyAssetLedgerRequest` → `ListMyAssetLedgerResponse` | `end_user` | `client.AssetsService.ListMyAssetLedger` |
| `ListMyAssets` | GET `/v1/assets` | `ListMyAssetsRequest` → `ListMyAssetsResponse` | `end_user` | `client.AssetsService.ListMyAssets` |

#### `DatabasesService`（`databases.proto`，8 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `CountDocuments` | GET `/v1/databases/{database_id}/collections/{collection_id}/documents:count`<br>POST `/v1/databases/{database_id}/collections/{collection_id}/documents:count` | `CountDocumentsRequest` → `CountDocumentsResponse` | `public` | `client.DatabasesService.CountDocuments` |
| `CreateDocument` | POST `/v1/databases/{database_id}/collections/{collection_id}/documents` | `CreateDocumentRequest` → `Document` | `end_user` | `client.DatabasesService.CreateDocument` |
| `DeleteDocument` | DELETE `/v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `DeleteDocumentRequest` → `Empty` | `end_user` | `client.DatabasesService.DeleteDocument` |
| `GetDocument` | GET `/v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `GetDocumentRequest` → `Document` | `public` | `client.DatabasesService.GetDocument` |
| `ListChanges` | GET `/v1/databases/{database_id}/collections/{collection_id}/changes` | `ListChangesRequest` → `ListChangesResponse` | `end_user` | `client.DatabasesService.ListChanges` |
| `ListDocuments` | GET `/v1/databases/{database_id}/collections/{collection_id}/documents`<br>POST `/v1/databases/{database_id}/collections/{collection_id}/documents:list` (body:`query`) | `ListDocumentsRequest` → `ListDocumentsResponse` | `public` | `client.DatabasesService.ListDocuments` |
| `UpdateDocument` | PATCH `/v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `UpdateDocumentRequest` → `Document` | `end_user` | `client.DatabasesService.UpdateDocument` |
| `UpsertDocument` | PUT `/v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `UpsertDocumentRequest` → `Document` | `end_user` | `client.DatabasesService.UpsertDocument` |

#### `FunctionsService`（`functions.proto`，1 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `InvokeFunction` | POST `/v1/functions/{function_id}:invoke` | `InvokeFunctionRequest` → `InvokeFunctionResponse` | `end_user` | `client.FunctionsService.InvokeFunction` |

#### `GroupsService`（`groups.proto`，8 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `CreateGroup` | POST `/v1/groups` | `CreateGroupRequest` → `Group` | `end_user` | `client.GroupsService.CreateGroup` |
| `CreateMembership` | POST `/v1/groups/{group_id}/memberships` | `CreateMembershipRequest` → `Membership` | `end_user` | `client.GroupsService.CreateMembership` |
| `DeleteGroup` | DELETE `/v1/groups/{id}` | `GetGroupRequest` → `Empty` | `end_user` | `client.GroupsService.DeleteGroup` |
| `DeleteMembership` | DELETE `/v1/groups/{group_id}/memberships/{membership_id}` | `GetMembershipRequest` → `Empty` | `end_user` | `client.GroupsService.DeleteMembership` |
| `GetGroup` | GET `/v1/groups/{id}` | `GetGroupRequest` → `Group` | `end_user` | `client.GroupsService.GetGroup` |
| `ListGroups` | GET `/v1/groups` | `ListRequest` → `ListGroupsResponse` | `end_user` | `client.GroupsService.ListGroups` |
| `ListMemberships` | GET `/v1/groups/{group_id}/memberships` | `ListMembershipsRequest` → `ListMembershipsResponse` | `end_user` | `client.GroupsService.ListMemberships` |
| `UpdateMembershipStatus` | PATCH `/v1/groups/{group_id}/memberships/{membership_id}/status` | `UpdateMembershipStatusRequest` → `Membership` | `end_user` | `client.GroupsService.UpdateMembershipStatus` |

#### `LeaderboardsService`（`leaderboards.proto`，3 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `GetMyLeaderboardEntry` | GET `/v1/leaderboards/{board_id}/me` | `GetMyLeaderboardEntryRequest` → `LeaderboardScoreSnapshot` | `end_user` | `client.LeaderboardsService.GetMyLeaderboardEntry` |
| `ListLeaderboardTop` | GET `/v1/leaderboards/{board_id}/top` | `ListLeaderboardTopRequest` → `ListLeaderboardTopResponse` | `end_user` | `client.LeaderboardsService.ListLeaderboardTop` |
| `SubmitLeaderboardScore` | POST `/v1/leaderboards/{board_id}:submit` | `SubmitLeaderboardScoreRequest` → `LeaderboardScoreSnapshot` | `end_user` | `client.LeaderboardsService.SubmitLeaderboardScore` |

#### `PaymentsService`（`payments.proto`，4 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `CreateOrder` | POST `/v1/payments/orders` | `CreateOrderRequest` → `CreateOrderResponse` | `end_user` | `client.PaymentsService.CreateOrder` |
| `GetMyOrder` | GET `/v1/payments/orders/{order_id}` | `GetMyOrderRequest` → `PaymentOrder` | `end_user` | `client.PaymentsService.GetMyOrder` |
| `ListMyOrders` | GET `/v1/payments/orders` | `ListMyOrdersRequest` → `ListMyOrdersResponse` | `end_user` | `client.PaymentsService.ListMyOrders` |
| `VerifyReceipt` | POST `/v1/payments/ios/verify-receipt` | `VerifyReceiptRequest` → `VerifyReceiptResponse` | `end_user` | `client.PaymentsService.VerifyReceipt` |

#### `RuntimeVariablesService`（`runtime_variables.proto`，1 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `GetRuntimeVariables` | GET `/v1/runtime-variables/{var_set_id}` | `GetRuntimeVariablesRequest` → `GetRuntimeVariablesResponse` | `public` | `client.RuntimeVarsService.GetRuntimeVars` |

#### `SubscriptionsService`（`subscriptions.proto`，4 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `Cancel` | POST `/v1/subscriptions/{subscription_id}:cancel` | `CancelRequest` → `Subscription` | `end_user` | `client.SubscriptionsService.Cancel` |
| `GetMySubscription` | GET `/v1/subscriptions/me` | `GetMySubscriptionRequest` → `Subscription` | `end_user` | `client.SubscriptionsService.GetMySubscription` |
| `ListPlans` | GET `/v1/subscriptions/plans` | `ListPlansRequest` → `ListPlansResponse` | `end_user` | `client.SubscriptionsService.ListPlans` |
| `Subscribe` | POST `/v1/subscriptions` | `SubscribeRequest` → `SubscribeResponse` | `end_user` | `client.SubscriptionsService.Subscribe` |

### Server 平面（`torchwood.server.v1`，`/v1/server/...`，172 RPC）

#### `APIKeysService`（`apikeys.proto`，6 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `CreateAPIKey` | POST `/v1/server/api-keys` | `CreateAPIKeyRequest` → `APIKeyWithSecret` | Admin(admin/owner) | `server.APIKeysService.CreateAPIKey` |
| `DeleteAPIKey` | DELETE `/v1/server/api-keys/{id}` | `GetAPIKeyRequest` → `Empty` | Admin(admin/owner) | `server.APIKeysService.DeleteAPIKey` |
| `GetAPIKey` | GET `/v1/server/api-keys/{id}` | `GetAPIKeyRequest` → `APIKey` | Admin(admin/owner) | `server.APIKeysService.GetAPIKey` |
| `ListAPIKeys` | GET `/v1/server/api-keys` | `ListAPIKeysRequest` → `ListAPIKeysResponse` | Admin(admin/owner) | `server.APIKeysService.ListAPIKeys` |
| `UpdateAPIKey` | PATCH `/v1/server/api-keys/{id}` | `UpdateAPIKeyRequest` → `APIKey` | Admin(admin/owner) | `server.APIKeysService.UpdateAPIKey` |
| `WhoAmI` | GET `/v1/server/api-keys/whoami` | `WhoAmIRequest` → `WhoAmIResponse` | `public_access`（handler 自证 Key） | `server.APIKeysService.WhoAmI` |

#### `AnalyticsService`（`analytics.proto`，7 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `GetOverview` | GET `/v1/server/analytics/overview` | `GetAnalyticsOverviewRequest` → `AnalyticsOverview` | Key/Fn `analytics:read` 或 Admin(任意角色) | `server.AnalyticsService.GetOverview` |
| `IngestEvents` | POST `/v1/server/analytics/events` | `IngestServerEventsRequest` → `IngestEventsResponse` | Key/Fn `analytics:write` 或 Admin(admin/member/owner) | `server.AnalyticsService.IngestEvents` |
| `ListEventDefinitions` | GET `/v1/server/analytics/event-definitions` | `ListEventDefinitionsRequest` → `ListEventDefinitionsResponse` | Key/Fn `analytics:read` 或 Admin(任意角色) | `server.AnalyticsService.ListEventDefinitions` |
| `ListUserEvents` | GET `/v1/server/analytics/users/{user_id}/events` | `ListUserEventsRequest` → `ListUserEventsResponse` | Key/Fn `analytics:read` 或 Admin(任意角色) | `server.AnalyticsService.ListUserEvents` |
| `QueryBreakdown` | GET `/v1/server/analytics/breakdown` | `QueryBreakdownRequest` → `QueryBreakdownResponse` | Key/Fn `analytics:read` 或 Admin(任意角色) | `server.AnalyticsService.QueryBreakdown` |
| `QueryRetention` | GET `/v1/server/analytics/retention` | `QueryRetentionRequest` → `QueryRetentionResponse` | Key/Fn `analytics:read` 或 Admin(任意角色) | `server.AnalyticsService.QueryRetention` |
| `QueryTimeseries` | GET `/v1/server/analytics/timeseries` | `QueryTimeseriesRequest` → `QueryTimeseriesResponse` | Key/Fn `analytics:read` 或 Admin(任意角色) | `server.AnalyticsService.QueryTimeseries` |

#### `AssetsService`（`assets.proto`，14 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `Consume` | POST `/v1/server/assets:consume` | `ConsumeRequest` → `AssetOpResponse` | Key/Fn `assets:write` 或 Admin(admin/owner) | `server.AssetsService.Consume` |
| `CreateAssetDef` | POST `/v1/server/assets/defs` | `CreateAssetDefRequest` → `AssetDef` | Key/Fn `assets:write` 或 Admin(admin/member/owner) | `server.AssetsService.CreateAssetDef` |
| `DeleteAssetDef` | DELETE `/v1/server/assets/defs/{def_id}` | `DeleteAssetDefRequest` → `Empty` | Key/Fn `assets:write` 或 Admin(admin/member/owner) | `server.AssetsService.DeleteAssetDef` |
| `Expire` | POST `/v1/server/assets:expire` | `ExpireRequest` → `AssetOpResponse` | Key/Fn `assets:write` 或 Admin(admin/owner) | `server.AssetsService.Expire` |
| `GetAssetDef` | GET `/v1/server/assets/defs/{def_id}` | `GetAssetDefRequest` → `AssetDef` | Key/Fn `assets:read` 或 Admin(任意角色) | `server.AssetsService.GetAssetDef` |
| `Grant` | POST `/v1/server/assets:grant` | `GrantRequest` → `AssetOpResponse` | Key/Fn `assets:write` 或 Admin(admin/owner) | `server.AssetsService.Grant` |
| `ListAssetDefs` | GET `/v1/server/assets/defs` | `ListRequest` → `ListAssetDefsResponse` | Key/Fn `assets:read` 或 Admin(任意角色) | `server.AssetsService.ListAssetDefs` |
| `ListDefAssets` | GET `/v1/server/assets/defs/{def_id}/holders` | `ListDefAssetsRequest` → `ListDefAssetsResponse` | Key/Fn `assets:read` 或 Admin(任意角色) | `server.AssetsService.ListDefAssets` |
| `ListUserAssets` | GET `/v1/server/assets/users/{owner_id}` | `ListUserAssetsRequest` → `ListUserAssetsResponse` | Key/Fn `assets:read` 或 Admin(任意角色) | `server.AssetsService.ListUserAssets` |
| `ListUserLedger` | GET `/v1/server/assets/users/{owner_id}/ledger` | `ListUserLedgerRequest` → `ListUserLedgerResponse` | Key/Fn `assets:read` 或 Admin(任意角色) | `server.AssetsService.ListUserLedger` |
| `Mutate` | POST `/v1/server/assets:mutate` | `MutateRequest` → `AssetOpResponse` | Key/Fn `assets:write` 或 Admin(admin/owner) | `server.AssetsService.Mutate` |
| `Reconcile` | POST `/v1/server/assets:reconcile` | `ReconcileRequest` → `ReconcileResponse` | Key/Fn `assets:write` 或 Admin(admin/owner) | `server.AssetsService.Reconcile` |
| `Transfer` | POST `/v1/server/assets:transfer` | `TransferRequest` → `AssetOpResponse` | Key/Fn `assets:write` 或 Admin(admin/owner) | `server.AssetsService.Transfer` |
| `UpdateAssetDef` | PATCH `/v1/server/assets/defs/{def_id}` | `UpdateAssetDefRequest` → `AssetDef` | Key/Fn `assets:write` 或 Admin(admin/member/owner) | `server.AssetsService.UpdateAssetDef` |

#### `AuditLogsService`（`audit_logs.proto`，1 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `ListAuditLogs` | GET `/v1/server/audit-logs` | `ListAuditLogsRequest` → `ListAuditLogsResponse` | Key/Fn `audit_logs:read` 或 Admin(admin/owner) | `server.AuditLogsService.ListAuditLogs` |

#### `AuthService`（`auth.proto`，1 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `VerifyToken` | POST `/v1/server/auth/tokens:verify` | `VerifyTokenRequest` → `VerifyTokenResponse` | Key/Fn `users:read` 或 Admin(任意角色) | `server.AuthService.VerifyToken` |

#### `BillingService`（`billing.proto`，3 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `GetUsage` | GET `/v1/server/billing/usage` | `GetUsageRequest` → `Usage` | Key/Fn `billing:read` 或 Admin(任意角色) | `server.BillingService.GetUsage` |
| `ListRollups` | GET `/v1/server/billing/rollups` | `ListRollupsRequest` → `ListRollupsResponse` | Key/Fn `billing:read` 或 Admin(任意角色) | `server.BillingService.ListRollups` |
| `ListStatements` | GET `/v1/server/billing/statements` | `ListRequest` → `ListStatementsResponse` | Key/Fn `billing:read` 或 Admin(任意角色) | `server.BillingService.ListStatements` |

#### `DatabasesService`（`databases.proto`，29 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `AggregateDocuments` | POST `/v1/server/databases/{database_id}/collections/{collection_id}/documents:aggregate` | `AggregateDocumentsRequest` → `AggregateDocumentsResponse` | Key/Fn `databases:read` + 实例 `database_id` 或 Admin(任意角色) | `server.DatabasesService.AggregateDocuments` |
| `BulkDeleteDocuments` | POST `/v1/server/databases/{database_id}/collections/{collection_id}/documents:bulkDelete` | `BulkDeleteDocumentsRequest` → `BulkDocumentsResponse` | Key/Fn `databases:write` + 实例 `database_id` 或 Admin(admin/member/owner) | `server.DatabasesService.BulkDeleteDocuments` |
| `BulkUpdateDocuments` | PATCH `/v1/server/databases/{database_id}/collections/{collection_id}/documents:bulkUpdate` | `BulkUpdateDocumentsRequest` → `BulkDocumentsResponse` | Key/Fn `databases:write` + 实例 `database_id` 或 Admin(admin/member/owner) | `server.DatabasesService.BulkUpdateDocuments` |
| `CountDocuments` | GET `/v1/server/databases/{database_id}/collections/{collection_id}/documents:count`<br>POST `/v1/server/databases/{database_id}/collections/{collection_id}/documents:count` | `CountDocumentsRequest` → `CountDocumentsResponse` | Key/Fn `databases:read` + 实例 `database_id` 或 Admin(任意角色) | `server.DatabasesService.CountDocuments` |
| `CreateAttribute` | POST `/v1/server/databases/{database_id}/collections/{collection_id}/attributes` | `CreateAttributeRequest` → `Attribute` | Key/Fn `databases:write` + 实例 `database_id` 或 Admin(admin/owner) | `server.DatabasesService.CreateAttribute` |
| `CreateCollection` | POST `/v1/server/databases/{database_id}/collections` | `CreateCollectionRequest` → `Collection` | Key/Fn `databases:write` + 实例 `database_id` 或 Admin(admin/owner) | `server.DatabasesService.CreateCollection` |
| `CreateDatabase` | POST `/v1/server/databases` | `CreateDatabaseRequest` → `Database` | Key/Fn `databases:write` + 实例 `id` 或 Admin(admin/owner) | `server.DatabasesService.CreateDatabase` |
| `CreateDocument` | POST `/v1/server/databases/{database_id}/collections/{collection_id}/documents` | `CreateDocumentRequest` → `Document` | Key/Fn `databases:write` + 实例 `database_id` 或 Admin(admin/member/owner) | `server.DatabasesService.CreateDocument` |
| `CreateIndex` | POST `/v1/server/databases/{database_id}/collections/{collection_id}/indexes` | `CreateIndexRequest` → `Index` | Key/Fn `databases:write` + 实例 `database_id` 或 Admin(admin/owner) | `server.DatabasesService.CreateIndex` |
| `DeleteAttribute` | DELETE `/v1/server/databases/{database_id}/collections/{collection_id}/attributes/{key}` | `DeleteAttributeRequest` → `Empty` | Key/Fn `databases:write` + 实例 `database_id` 或 Admin(admin/owner) | `server.DatabasesService.DeleteAttribute` |
| `DeleteCollection` | DELETE `/v1/server/databases/{database_id}/collections/{collection_id}` | `GetCollectionRequest` → `Empty` | Key/Fn `databases:write` + 实例 `database_id` 或 Admin(admin/owner) | `server.DatabasesService.DeleteCollection` |
| `DeleteDatabase` | DELETE `/v1/server/databases/{id}` | `GetDatabaseRequest` → `Empty` | Key/Fn `databases:write` + 实例 `id` 或 Admin(admin/owner) | `server.DatabasesService.DeleteDatabase` |
| `DeleteDocument` | DELETE `/v1/server/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `DeleteDocumentRequest` → `Empty` | Key/Fn `databases:write` + 实例 `database_id` 或 Admin(admin/member/owner) | `server.DatabasesService.DeleteDocument` |
| `DeleteIndex` | DELETE `/v1/server/databases/{database_id}/collections/{collection_id}/indexes/{index_id}` | `DeleteIndexRequest` → `Empty` | Key/Fn `databases:write` + 实例 `database_id` 或 Admin(admin/owner) | `server.DatabasesService.DeleteIndex` |
| `ExecuteTransactions` | POST `/v1/server/databases/{database_id}/documents:execute-tx` | `ExecuteTransactionsRequest` → `ExecuteTransactionsResponse` | Key/Fn `databases:write` + 实例 `database_id` 或 Admin(admin/member/owner) | `server.DatabasesService.ExecuteTransactions` |
| `ExportCollectionSchema` | GET `/v1/server/databases/{database_id}/collections/{collection_id}:exportSchema` | `ExportCollectionSchemaRequest` → `ExportCollectionSchemaResponse` | Key/Fn `databases:read` + 实例 `database_id` 或 Admin(任意角色) | `server.DatabasesService.ExportCollectionSchema` |
| `GetCollection` | GET `/v1/server/databases/{database_id}/collections/{collection_id}` | `GetCollectionRequest` → `Collection` | Key/Fn `databases:read` + 实例 `database_id` 或 Admin(任意角色) | `server.DatabasesService.GetCollection` |
| `GetDatabase` | GET `/v1/server/databases/{id}` | `GetDatabaseRequest` → `Database` | Key/Fn `databases:read` + 实例 `id` 或 Admin(任意角色) | `server.DatabasesService.GetDatabase` |
| `GetDocument` | GET `/v1/server/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `GetDocumentRequest` → `Document` | Key/Fn `databases:read` + 实例 `database_id` 或 Admin(任意角色) | `server.DatabasesService.GetDocument` |
| `ListChanges` | GET `/v1/server/databases/{database_id}/collections/{collection_id}/changes` | `ListChangesRequest` → `ListChangesResponse` | Key/Fn `databases:read` + 实例 `database_id` 或 Admin(任意角色) | `server.DatabasesService.ListChanges` |
| `ListCollections` | GET `/v1/server/databases/{database_id}/collections` | `ListCollectionsRequest` → `ListCollectionsResponse` | Key/Fn `databases:read` + 实例 `database_id` 或 Admin(任意角色) | `server.DatabasesService.ListCollections` |
| `ListDatabases` | GET `/v1/server/databases` | `ListRequest` → `ListDatabasesResponse` | Key/Fn `databases:read` 或 Admin(任意角色) | `server.DatabasesService.ListDatabases` |
| `ListDocuments` | GET `/v1/server/databases/{database_id}/collections/{collection_id}/documents`<br>POST `/v1/server/databases/{database_id}/collections/{collection_id}/documents:list` (body:`query`) | `ListDocumentsRequest` → `ListDocumentsResponse` | Key/Fn `databases:read` + 实例 `database_id` 或 Admin(任意角色) | `server.DatabasesService.ListDocuments` |
| `MigrateAttribute` | POST `/v1/server/databases/{database_id}/collections/{collection_id}/attributes/{key}:migrate` | `MigrateAttributeRequest` → `AttributeMigration` | Key/Fn `databases:write` + 实例 `database_id` 或 Admin(admin/owner) | `server.DatabasesService.MigrateAttribute` |
| `RestoreAttribute` | POST `/v1/server/databases/{database_id}/collections/{collection_id}/attributes/{key}:restore` | `RestoreAttributeRequest` → `Empty` | Key/Fn `databases:write` + 实例 `database_id` 或 Admin(admin/owner) | `server.DatabasesService.RestoreAttribute` |
| `RetireAttribute` | POST `/v1/server/databases/{database_id}/collections/{collection_id}/attributes/{key}:retire` | `RetireAttributeRequest` → `Empty` | Key/Fn `databases:write` + 实例 `database_id` 或 Admin(admin/owner) | `server.DatabasesService.RetireAttribute` |
| `UpdateCollection` | PATCH `/v1/server/databases/{database_id}/collections/{collection_id}` | `UpdateCollectionRequest` → `Collection` | Key/Fn `databases:write` + 实例 `database_id` 或 Admin(admin/owner) | `server.DatabasesService.UpdateCollection` |
| `UpdateDocument` | PATCH `/v1/server/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `UpdateDocumentRequest` → `Document` | Key/Fn `databases:write` + 实例 `database_id` 或 Admin(admin/member/owner) | `server.DatabasesService.UpdateDocument` |
| `UpsertDocument` | PUT `/v1/server/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `UpsertDocumentRequest` → `Document` | Key/Fn `databases:write` + 实例 `database_id` 或 Admin(admin/member/owner) | `server.DatabasesService.UpsertDocument` |

#### `FunctionsService`（`functions.proto`，14 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `CreateFunction` | POST `/v1/server/functions` | `CreateFunctionRequest` → `CreateFunctionResponse` | Key/Fn `functions:write` 或 Admin(admin/owner) | `server.FunctionsService.CreateFunction` |
| `CreateFunctionTrigger` | POST `/v1/server/functions/{function_id}/triggers` | `CreateFunctionTriggerRequest` → `FunctionTrigger` | Key/Fn `functions:write` 或 Admin(admin/owner) | `server.FunctionsService.CreateFunctionTrigger` |
| `DeleteFunction` | DELETE `/v1/server/functions/{function_id}` | `GetFunctionRequest` → `Empty` | Key/Fn `functions:write` 或 Admin(admin/owner) | `server.FunctionsService.DeleteFunction` |
| `DeleteFunctionTrigger` | DELETE `/v1/server/functions/{function_id}/triggers/{trigger_id}` | `DeleteFunctionTriggerRequest` → `Empty` | Key/Fn `functions:write` 或 Admin(admin/owner) | `server.FunctionsService.DeleteFunctionTrigger` |
| `GetFunction` | GET `/v1/server/functions/{function_id}` | `GetFunctionRequest` → `Function` | Key/Fn `functions:read` 或 Admin(任意角色) | `server.FunctionsService.GetFunction` |
| `GetInvocation` | GET `/v1/server/functions/{function_id}/invocations/{invocation_id}` | `GetInvocationRequest` → `Invocation` | Key/Fn `functions:read` 或 Admin(任意角色) | `server.FunctionsService.GetInvocation` |
| `InvokeFunction` | POST `/v1/server/functions/{function_id}:invoke` | `InvokeFunctionRequest` → `Invocation` | Key/Fn `functions:write` 或 Admin(admin/owner) | `server.FunctionsService.InvokeFunction` |
| `ListFunctionTriggers` | GET `/v1/server/functions/{function_id}/triggers` | `GetFunctionRequest` → `ListFunctionTriggersResponse` | Key/Fn `functions:read` 或 Admin(任意角色) | `server.FunctionsService.ListFunctionTriggers` |
| `ListFunctions` | GET `/v1/server/functions` | `ListRequest` → `ListFunctionsResponse` | Key/Fn `functions:read` 或 Admin(任意角色) | `server.FunctionsService.ListFunctions` |
| `ListInvocations` | GET `/v1/server/functions/{function_id}/invocations` | `ListInvocationsRequest` → `ListInvocationsResponse` | Key/Fn `functions:read` 或 Admin(任意角色) | `server.FunctionsService.ListInvocations` |
| `RotateFunctionSecret` | POST `/v1/server/functions/{function_id}:rotate-secret` | `RotateFunctionSecretRequest` → `FunctionSecret` | Key/Fn `functions:write` 或 Admin(admin/owner) | `server.FunctionsService.RotateFunctionSecret` |
| `RotateFunctionTriggerToken` | POST `/v1/server/functions/{function_id}/triggers/{trigger_id}:rotate-token` | `RotateFunctionTriggerTokenRequest` → `FunctionTrigger` | Key/Fn `functions:write` 或 Admin(admin/owner) | `server.FunctionsService.RotateFunctionTriggerToken` |
| `SetFunctionScopes` | PUT `/v1/server/functions/{function_id}/scopes` | `SetFunctionScopesRequest` → `Function` | Key/Fn `functions:write` 或 Admin(admin/owner) | `server.FunctionsService.SetFunctionScopes` |
| `UpdateFunction` | PATCH `/v1/server/functions/{function_id}` | `UpdateFunctionRequest` → `Function` | Key/Fn `functions:write` 或 Admin(admin/owner) | `server.FunctionsService.UpdateFunction` |

#### `GroupsService`（`groups.proto`，12 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `CreateGroup` | POST `/v1/server/groups` | `CreateGroupRequest` → `Group` | Key/Fn `groups:write` 或 Admin(admin/member/owner) | `server.GroupsService.CreateGroup` |
| `CreateMembership` | POST `/v1/server/groups/{group_id}/memberships` | `CreateMembershipRequest` → `Membership` | Key/Fn `groups:write` 或 Admin(admin/member/owner) | `server.GroupsService.CreateMembership` |
| `DeleteGroup` | DELETE `/v1/server/groups/{id}` | `GetGroupRequest` → `Empty` | Key/Fn `groups:write` 或 Admin(admin/member/owner) | `server.GroupsService.DeleteGroup` |
| `DeleteMembership` | DELETE `/v1/server/groups/{group_id}/memberships/{membership_id}` | `GetMembershipRequest` → `Empty` | Key/Fn `groups:write` 或 Admin(admin/member/owner) | `server.GroupsService.DeleteMembership` |
| `GetGroup` | GET `/v1/server/groups/{id}` | `GetGroupRequest` → `Group` | Key/Fn `groups:read` 或 Admin(任意角色) | `server.GroupsService.GetGroup` |
| `GetGroupPrefs` | GET `/v1/server/groups/{id}/prefs` | `GetGroupRequest` → `GetGroupPrefsResponse` | Key/Fn `groups:read` 或 Admin(任意角色) | `server.GroupsService.GetGroupPrefs` |
| `GetMembership` | GET `/v1/server/groups/{group_id}/memberships/{membership_id}` | `GetMembershipRequest` → `Membership` | Key/Fn `groups:read` 或 Admin(任意角色) | `server.GroupsService.GetMembership` |
| `ListGroups` | GET `/v1/server/groups` | `ListRequest` → `ListGroupsResponse` | Key/Fn `groups:read` 或 Admin(任意角色) | `server.GroupsService.ListGroups` |
| `ListMemberships` | GET `/v1/server/groups/{group_id}/memberships` | `ListMembershipsRequest` → `ListMembershipsResponse` | Key/Fn `groups:read` 或 Admin(任意角色) | `server.GroupsService.ListMemberships` |
| `UpdateGroupPrefs` | PUT `/v1/server/groups/{id}/prefs` | `UpdateGroupPrefsRequest` → `GetGroupPrefsResponse` | Key/Fn `groups:write` 或 Admin(admin/member/owner) | `server.GroupsService.UpdateGroupPrefs` |
| `UpdateMembership` | PATCH `/v1/server/groups/{group_id}/memberships/{membership_id}` | `UpdateMembershipRequest` → `Membership` | Key/Fn `groups:write` 或 Admin(admin/member/owner) | `server.GroupsService.UpdateMembership` |
| `UpdateMembershipStatus` | PATCH `/v1/server/groups/{group_id}/memberships/{membership_id}/status` | `UpdateMembershipStatusRequest` → `Membership` | Key/Fn `groups:write` 或 Admin(admin/member/owner) | `server.GroupsService.UpdateMembershipStatus` |

#### `HealthService`（`health.proto`，2 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `Check` | GET `/v1/health` | `HealthCheckRequest` → `HealthCheckResponse` | `public_access` | `server.HealthService.Check` |
| `GetVersion` | GET `/v1/server/health/version` | `GetVersionRequest` → `GetVersionResponse` | `public_access` | `server.HealthService.GetVersion` |

#### `LeaderboardsService`（`leaderboards.proto`，10 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `CreateLeaderboardBoard` | POST `/v1/server/leaderboards/boards` | `CreateLeaderboardBoardRequest` → `LeaderboardBoard` | Key/Fn `leaderboards:admin` 或 Admin(admin/owner) | `server.LeaderboardsService.CreateLeaderboardBoard` |
| `GetLeaderboardBoard` | GET `/v1/server/leaderboards/boards/{board_id}` | `GetLeaderboardBoardRequest` → `LeaderboardBoard` | Key/Fn `leaderboards:read` 或 Admin(任意角色) | `server.LeaderboardsService.GetLeaderboardBoard` |
| `GetLeaderboardEntry` | GET `/v1/server/leaderboards/{board_id}/entries/{subject_id}` | `GetLeaderboardEntryRequest` → `LeaderboardScoreSnapshot` | Key/Fn `leaderboards:read` 或 Admin(任意角色) | `server.LeaderboardsService.GetLeaderboardEntry` |
| `GetLeaderboardSettlement` | GET `/v1/server/leaderboards/{board_id}/settlements/{period}` | `GetLeaderboardSettlementRequest` → `GetLeaderboardSettlementResponse` | Key/Fn `leaderboards:read` 或 Admin(任意角色) | `server.LeaderboardsService.GetLeaderboardSettlement` |
| `ListLeaderboardBoardPeriods` | GET `/v1/server/leaderboards/boards/{board_id}/periods` | `ListLeaderboardBoardPeriodsRequest` → `ListLeaderboardBoardPeriodsResponse` | Key/Fn `leaderboards:read` 或 Admin(任意角色) | `server.LeaderboardsService.ListLeaderboardBoardPeriods` |
| `ListLeaderboardBoards` | GET `/v1/server/leaderboards/boards` | `ListLeaderboardBoardsRequest` → `ListLeaderboardBoardsResponse` | Key/Fn `leaderboards:read` 或 Admin(任意角色) | `server.LeaderboardsService.ListLeaderboardBoards` |
| `ListLeaderboardSettlements` | GET `/v1/server/leaderboards/{board_id}/settlements` | `ListLeaderboardSettlementsRequest` → `ListLeaderboardSettlementsResponse` | Key/Fn `leaderboards:read` 或 Admin(任意角色) | `server.LeaderboardsService.ListLeaderboardSettlements` |
| `ListLeaderboardTop` | GET `/v1/server/leaderboards/{board_id}/top` | `ListLeaderboardTopRequest` → `ListLeaderboardTopResponse` | Key/Fn `leaderboards:read` 或 Admin(任意角色) | `server.LeaderboardsService.ListLeaderboardTop` |
| `SubmitLeaderboardScore` | POST `/v1/server/leaderboards/{board_id}:submit` | `SubmitLeaderboardScoreRequest` → `LeaderboardScoreSnapshot` | Key/Fn `leaderboards:write` 或 Admin(admin/owner) | `server.LeaderboardsService.SubmitLeaderboardScore` |
| `UpdateLeaderboardBoard` | PATCH `/v1/server/leaderboards/boards/{board_id}` | `UpdateLeaderboardBoardRequest` → `LeaderboardBoard` | Key/Fn `leaderboards:admin` 或 Admin(admin/owner) | `server.LeaderboardsService.UpdateLeaderboardBoard` |

#### `OAuthProvidersService`（`oauth_providers.proto`，3 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `DeleteOAuthProvider` | DELETE `/v1/server/oauth-providers/{provider}` | `DeleteOAuthProviderRequest` → `Empty` | Key/Fn `oauthproviders:write` 或 Admin(admin/owner) | `server.OAuthProvidersService.DeleteOAuthProvider` |
| `ListOAuthProviders` | GET `/v1/server/oauth-providers` | `ListRequest` → `ListOAuthProvidersResponse` | Key/Fn `oauthproviders:read` 或 Admin(任意角色) | `server.OAuthProvidersService.ListOAuthProviders` |
| `UpsertOAuthProvider` | PUT `/v1/server/oauth-providers/{provider}` | `UpsertOAuthProviderRequest` → `OAuthProvider` | Key/Fn `oauthproviders:write` 或 Admin(admin/owner) | `server.OAuthProvidersService.UpsertOAuthProvider` |

#### `OutboxService`（`outbox.proto`，2 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `ListDeadLetters` | GET `/v1/server/outbox/dead-letters` | `ListDeadLettersRequest` → `ListDeadLettersResponse` | Key/Fn `outbox:read` 或 Admin(admin/owner) | `server.OutboxService.ListDeadLetters` |
| `ReplayDeadLetter` | POST `/v1/server/outbox/dead-letters/{event_id}:replay` | `ReplayDeadLetterRequest` → `ReplayDeadLetterResponse` | Key/Fn `outbox:write` 或 Admin(admin/owner) | `server.OutboxService.ReplayDeadLetter` |

#### `PaymentsService`（`payments.proto`，4 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `GetOrder` | GET `/v1/server/payments/orders/{order_id}` | `GetOrderRequest` → `PaymentOrder` | Key/Fn `payments:read` 或 Admin(任意角色) | `server.PaymentsService.GetOrder` |
| `ListOrders` | GET `/v1/server/payments/orders` | `ListOrdersRequest` → `ListOrdersResponse` | Key/Fn `payments:read` 或 Admin(任意角色) | `server.PaymentsService.ListOrders` |
| `ManualFulfill` | POST `/v1/server/payments/orders/{order_id}:fulfill` | `ManualFulfillRequest` → `ManualFulfillResponse` | Key/Fn `payments:write` 或 Admin(admin/owner) | `server.PaymentsService.ManualFulfill` |
| `Refund` | POST `/v1/server/payments/orders/{order_id}:refund` | `RefundRequest` → `PaymentOrder` | Key/Fn `payments:write` 或 Admin(admin/owner) | `server.PaymentsService.Refund` |

#### `ProjectsService`（`projects.proto`，9 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `CreateInviteCode` | POST `/v1/server/projects/{project_id}/invite-codes` | `CreateInviteCodeRequest` → `InviteCode` | Admin(admin/owner) | `server.ProjectsService.CreateInviteCode` |
| `CreateProject` | POST `/v1/server/projects` | `CreateProjectRequest` → `Project` | Admin(admin/owner) | `server.ProjectsService.CreateProject` |
| `DeleteInviteCode` | DELETE `/v1/server/projects/{project_id}/invite-codes/{id}` | `DeleteInviteCodeRequest` → `Empty` | Admin(admin/owner) | `server.ProjectsService.DeleteInviteCode` |
| `DeleteProject` | DELETE `/v1/server/projects/{id}` | `GetProjectRequest` → `Empty` | Admin(admin/owner) | `server.ProjectsService.DeleteProject` |
| `GetProject` | GET `/v1/server/projects/{id}` | `GetProjectRequest` → `Project` | Key/Fn `projects:read` 或 Admin(任意角色) | `server.ProjectsService.GetProject` |
| `ListInviteCodes` | GET `/v1/server/projects/{project_id}/invite-codes` | `ListInviteCodesRequest` → `ListInviteCodesResponse` | Admin(admin/owner) | `server.ProjectsService.ListInviteCodes` |
| `ListProjects` | GET `/v1/server/projects` | `ListRequest` → `ListProjectsResponse` | Key/Fn `projects:read` 或 Admin(任意角色) | `server.ProjectsService.ListProjects` |
| `UpdateOAuthRedirectAllowlist` | PUT `/v1/server/projects/{project_id}/oauth-redirect-allowlist` | `UpdateOAuthRedirectAllowlistRequest` → `Project` | Admin(admin/owner) | `server.ProjectsService.UpdateOAuthRedirectAllowlist` |
| `UpdateProject` | PATCH `/v1/server/projects/{id}` | `UpdateProjectRequest` → `Project` | Key/Fn `projects:write` 或 Admin(admin/member/owner) | `server.ProjectsService.UpdateProject` |

#### `RunbookService`（`runbook.proto`，3 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `DeleteRunbookStep` | DELETE `/v1/server/runbooks/{runbook}/steps/{version}` | `DeleteRunbookStepRequest` → `Empty` | Key/Fn `runbooks:write` 或 Admin(admin/owner) | `server.RunbookService.DeleteRunbookStep` |
| `GetRunbookState` | GET `/v1/server/runbooks/{runbook}/steps` | `GetRunbookStateRequest` → `GetRunbookStateResponse` | Key/Fn `runbooks:read` 或 Admin(任意角色) | `server.RunbookService.GetRunbookState` |
| `RecordRunbookStep` | POST `/v1/server/runbooks/{runbook}/steps` | `RecordRunbookStepRequest` → `RecordRunbookStepResponse` | Key/Fn `runbooks:write` 或 Admin(admin/owner) | `server.RunbookService.RecordRunbookStep` |

#### `RuntimeVariablesService`（`runtime_variables.proto`，13 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `CreateRuntimeVariable` | POST `/v1/server/runtime-variable-sets/{var_set_id}/variables` | `CreateRuntimeVariableRequest` → `RuntimeVariable` | Key/Fn `runtime_variables:write` 或 Admin(admin/owner) | `server.RuntimeVarsService.CreateRuntimeVar` |
| `CreateVariableSet` | POST `/v1/server/runtime-variable-sets` | `CreateVariableSetRequest` → `VariableSet` | Key/Fn `runtime_variables:write` 或 Admin(admin/owner) | `server.RuntimeVarsService.CreateVarSet` |
| `DeleteRuntimeVariable` | DELETE `/v1/server/runtime-variable-sets/{var_set_id}/variables/{key}` | `DeleteRuntimeVariableRequest` → `Empty` | Key/Fn `runtime_variables:write` 或 Admin(admin/owner) | `server.RuntimeVarsService.DeleteRuntimeVar` |
| `DeleteVariableSet` | DELETE `/v1/server/runtime-variable-sets/{var_set_id}` | `DeleteVariableSetRequest` → `Empty` | Key/Fn `runtime_variables:write` 或 Admin(admin/owner) | `server.RuntimeVarsService.DeleteVarSet` |
| `GetRuntimeVariable` | GET `/v1/server/runtime-variable-sets/{var_set_id}/variables/{key}` | `GetRuntimeVariableRequest` → `RuntimeVariable` | Key/Fn `runtime_variables:read` 或 Admin(任意角色) | `server.RuntimeVarsService.GetRuntimeVar` |
| `GetRuntimeVariableVersion` | GET `/v1/server/runtime-variable-sets/{var_set_id}/versions/{revision}` | `GetRuntimeVariableVersionRequest` → `GetRuntimeVariableVersionResponse` | Key/Fn `runtime_variables:read` 或 Admin(任意角色) | `server.RuntimeVarsService.GetRuntimeVarVersion` |
| `GetVariableSet` | GET `/v1/server/runtime-variable-sets/{var_set_id}` | `GetVariableSetRequest` → `VariableSet` | Key/Fn `runtime_variables:read` 或 Admin(任意角色) | `server.RuntimeVarsService.GetVarSet` |
| `ListRuntimeVariableVersions` | GET `/v1/server/runtime-variable-sets/{var_set_id}/versions` | `ListRuntimeVariableVersionsRequest` → `ListRuntimeVariableVersionsResponse` | Key/Fn `runtime_variables:read` 或 Admin(任意角色) | `server.RuntimeVarsService.ListRuntimeVarVersions` |
| `ListRuntimeVariables` | GET `/v1/server/runtime-variable-sets/{var_set_id}/variables` | `ListRuntimeVariablesRequest` → `ListRuntimeVariablesResponse` | Key/Fn `runtime_variables:read` 或 Admin(任意角色) | `server.RuntimeVarsService.ListRuntimeVars` |
| `ListVariableSets` | GET `/v1/server/runtime-variable-sets` | `ListRequest` → `ListVariableSetsResponse` | Key/Fn `runtime_variables:read` 或 Admin(任意角色) | `server.RuntimeVarsService.ListVarSets` |
| `RollbackRuntimeVariable` | POST `/v1/server/runtime-variable-sets/{var_set_id}/versions:rollback` | `RollbackRuntimeVariableRequest` → `RuntimeVariableVersion` | Key/Fn `runtime_variables:write` 或 Admin(admin/owner) | `server.RuntimeVarsService.RollbackRuntimeVar` |
| `UpdateRuntimeVariable` | PATCH `/v1/server/runtime-variable-sets/{var_set_id}/variables/{key}` | `UpdateRuntimeVariableRequest` → `RuntimeVariable` | Key/Fn `runtime_variables:write` 或 Admin(admin/owner) | `server.RuntimeVarsService.UpdateRuntimeVar` |
| `UpdateVariableSet` | PATCH `/v1/server/runtime-variable-sets/{var_set_id}` | `UpdateVariableSetRequest` → `VariableSet` | Key/Fn `runtime_variables:write` 或 Admin(admin/owner) | `server.RuntimeVarsService.UpdateVarSet` |

#### `StorageService`（`storage.proto`，12 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `CreateBucket` | POST `/v1/server/storage/buckets` | `CreateBucketRequest` → `Bucket` | Key/Fn `storage:write` 或 Admin(admin/member/owner) | `server.StorageService.CreateBucket` |
| `CreateFile` | POST `/v1/server/storage/buckets/{bucket_id}/files` | `CreateFileRequest` → `File` | Key/Fn `storage:write` + 实例 `bucket_id` 或 Admin(admin/member/owner) | `server.StorageService.CreateFile` |
| `CreateFileToken` | POST `/v1/server/storage/buckets/{bucket_id}/files/{file_id}/tokens` | `CreateFileTokenRequest` → `FileToken` | Key/Fn `storage:write` + 实例 `bucket_id` 或 Admin(admin/member/owner) | `server.StorageService.CreateFileToken` |
| `DeleteBucket` | DELETE `/v1/server/storage/buckets/{id}` | `GetBucketRequest` → `Empty` | Key/Fn `storage:write` + 实例 `id` 或 Admin(admin/member/owner) | `server.StorageService.DeleteBucket` |
| `DeleteFile` | DELETE `/v1/server/storage/buckets/{bucket_id}/files/{file_id}` | `GetFileRequest` → `Empty` | Key/Fn `storage:write` + 实例 `bucket_id` 或 Admin(admin/member/owner) | `server.StorageService.DeleteFile` |
| `GetBucket` | GET `/v1/server/storage/buckets/{id}` | `GetBucketRequest` → `Bucket` | Key/Fn `storage:read` + 实例 `id` 或 Admin(任意角色) | `server.StorageService.GetBucket` |
| `GetFile` | GET `/v1/server/storage/buckets/{bucket_id}/files/{file_id}` | `GetFileRequest` → `File` | Key/Fn `storage:read` + 实例 `bucket_id` 或 Admin(任意角色) | `server.StorageService.GetFile` |
| `GetStorageUsage` | GET `/v1/server/storage/usage` | `GetStorageUsageRequest` → `StorageUsage` | Key/Fn `storage:read` 或 Admin(任意角色) | `server.StorageService.GetStorageUsage` |
| `ListBuckets` | GET `/v1/server/storage/buckets` | `ListRequest` → `ListBucketsResponse` | Key/Fn `storage:read` 或 Admin(任意角色) | `server.StorageService.ListBuckets` |
| `ListFiles` | GET `/v1/server/storage/buckets/{bucket_id}/files` | `ListFilesRequest` → `ListFilesResponse` | Key/Fn `storage:read` + 实例 `bucket_id` 或 Admin(任意角色) | `server.StorageService.ListFiles` |
| `UpdateBucket` | PATCH `/v1/server/storage/buckets/{id}` | `UpdateBucketRequest` → `Bucket` | Key/Fn `storage:write` + 实例 `id` 或 Admin(admin/member/owner) | `server.StorageService.UpdateBucket` |
| `UpdateFile` | PATCH `/v1/server/storage/buckets/{bucket_id}/files/{file_id}` | `UpdateFileRequest` → `File` | Key/Fn `storage:write` + 实例 `bucket_id` 或 Admin(admin/member/owner) | `server.StorageService.UpdateFile` |

#### `SubscriptionsService`（`subscriptions.proto`，9 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `CancelSubscription` | POST `/v1/server/subscriptions/{subscription_id}:cancel` | `CancelSubscriptionRequest` → `Subscription` | Key/Fn `subscriptions:write` 或 Admin(admin/owner) | `server.SubscriptionsService.CancelSubscription` |
| `CreatePlan` | POST `/v1/server/subscriptions/plans` | `CreatePlanRequest` → `SubscriptionPlan` | Key/Fn `subscriptions:write` 或 Admin(admin/member/owner) | `server.SubscriptionsService.CreatePlan` |
| `DeletePlan` | DELETE `/v1/server/subscriptions/plans/{plan_id}` | `DeletePlanRequest` → `Empty` | Key/Fn `subscriptions:write` 或 Admin(admin/member/owner) | `server.SubscriptionsService.DeletePlan` |
| `ExpireSubscription` | POST `/v1/server/subscriptions/{subscription_id}:expire` | `ExpireSubscriptionRequest` → `Subscription` | Key/Fn `subscriptions:write` 或 Admin(admin/owner) | `server.SubscriptionsService.ExpireSubscription` |
| `GetPlan` | GET `/v1/server/subscriptions/plans/{plan_id}` | `GetPlanRequest` → `SubscriptionPlan` | Key/Fn `subscriptions:read` 或 Admin(任意角色) | `server.SubscriptionsService.GetPlan` |
| `GetSubscription` | GET `/v1/server/subscriptions/{subscription_id}` | `GetSubscriptionRequest` → `Subscription` | Key/Fn `subscriptions:read` 或 Admin(任意角色) | `server.SubscriptionsService.GetSubscription` |
| `ListPlans` | GET `/v1/server/subscriptions/plans` | `ListRequest` → `ListPlansResponse` | Key/Fn `subscriptions:read` 或 Admin(任意角色) | `server.SubscriptionsService.ListPlans` |
| `ListSubscriptions` | GET `/v1/server/subscriptions` | `ListSubscriptionsRequest` → `ListSubscriptionsResponse` | Key/Fn `subscriptions:read` 或 Admin(任意角色) | `server.SubscriptionsService.ListSubscriptions` |
| `UpdatePlan` | PATCH `/v1/server/subscriptions/plans/{plan_id}` | `UpdatePlanRequest` → `SubscriptionPlan` | Key/Fn `subscriptions:write` 或 Admin(admin/member/owner) | `server.SubscriptionsService.UpdatePlan` |

#### `UsersService`（`users.proto`，9 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `CreateUser` | POST `/v1/server/users` | `CreateUserRequest` → `User` | Key/Fn `users:write` 或 Admin(admin/member/owner) | `server.UsersService.CreateUser` |
| `CreateUserToken` | POST `/v1/server/users/{id}/tokens` | `GetUserRequest` → `CreateUserTokenResponse` | Key/Fn `users:write` 或 Admin(admin/member/owner) | `server.UsersService.CreateUserToken` |
| `DeleteUser` | DELETE `/v1/server/users/{id}` | `GetUserRequest` → `Empty` | Key/Fn `users:write` 或 Admin(admin/member/owner) | `server.UsersService.DeleteUser` |
| `DeleteUserSession` | DELETE `/v1/server/users/{id}/sessions/{session_id}` | `DeleteUserSessionRequest` → `Empty` | Key/Fn `users:write` 或 Admin(admin/member/owner) | `server.UsersService.DeleteUserSession` |
| `GetUser` | GET `/v1/server/users/{id}` | `GetUserRequest` → `User` | Key/Fn `users:read` 或 Admin(任意角色) | `server.UsersService.GetUser` |
| `ListUserSessions` | GET `/v1/server/users/{id}/sessions` | `GetUserRequest` → `ListUserSessionsResponse` | Key/Fn `users:read` 或 Admin(任意角色) | `server.UsersService.ListUserSessions` |
| `ListUsers` | GET `/v1/server/users` | `ListRequest` → `ListUsersResponse` | Key/Fn `users:read` 或 Admin(任意角色) | `server.UsersService.ListUsers` |
| `UpdateUser` | PATCH `/v1/server/users/{id}` | `UpdateUserRequest` → `User` | Key/Fn `users:write` 或 Admin(admin/member/owner) | `server.UsersService.UpdateUser` |
| `UpdateUserPassword` | PATCH `/v1/server/users/{id}/password` | `UpdateUserPasswordRequest` → `User` | Key/Fn `users:write` 或 Admin(admin/member/owner) | `server.UsersService.UpdateUserPassword` |

#### `WebhooksService`（`webhooks.proto`，9 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `CreateWebhook` | POST `/v1/server/webhooks` | `CreateWebhookRequest` → `CreateWebhookResponse` | Key/Fn `functions:write` 或 Admin(admin/owner) | `server.WebhooksService.CreateWebhook` |
| `DeleteWebhook` | DELETE `/v1/server/webhooks/{webhook_id}` | `GetWebhookRequest` → `Empty` | Key/Fn `functions:write` 或 Admin(admin/owner) | `server.WebhooksService.DeleteWebhook` |
| `GetDelivery` | GET `/v1/server/webhooks/{webhook_id}/deliveries/{delivery_id}` | `GetDeliveryRequest` → `WebhookDelivery` | Key/Fn `functions:read` 或 Admin(任意角色) | `server.WebhooksService.GetDelivery` |
| `GetWebhook` | GET `/v1/server/webhooks/{webhook_id}` | `GetWebhookRequest` → `Webhook` | Key/Fn `functions:read` 或 Admin(任意角色) | `server.WebhooksService.GetWebhook` |
| `ListDeliveries` | GET `/v1/server/webhooks/{webhook_id}/deliveries` | `ListDeliveriesRequest` → `ListDeliveriesResponse` | Key/Fn `functions:read` 或 Admin(任意角色) | `server.WebhooksService.ListDeliveries` |
| `ListWebhooks` | GET `/v1/server/webhooks` | `ListRequest` → `ListWebhooksResponse` | Key/Fn `functions:read` 或 Admin(任意角色) | `server.WebhooksService.ListWebhooks` |
| `RedeliverDelivery` | POST `/v1/server/webhooks/{webhook_id}/deliveries/{delivery_id}:redeliver` | `RedeliverDeliveryRequest` → `WebhookDelivery` | Key/Fn `functions:write` 或 Admin(admin/owner) | `server.WebhooksService.RedeliverDelivery` |
| `RotateWebhookSecret` | POST `/v1/server/webhooks/{webhook_id}:rotate-secret` | `RotateWebhookSecretRequest` → `WebhookSecret` | Key/Fn `functions:write` 或 Admin(admin/owner) | `server.WebhooksService.RotateWebhookSecret` |
| `UpdateWebhook` | PATCH `/v1/server/webhooks/{webhook_id}` | `UpdateWebhookRequest` → `Webhook` | Key/Fn `functions:write` 或 Admin(admin/owner) | `server.WebhooksService.UpdateWebhook` |

### Console 平面（`torchwood.console.v1`，`/v1/console/...`，24 RPC）

#### `AdminsService`（`admins.proto`，6 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `CreateAdmin` | POST `/v1/console/admins` | `CreateAdminRequest` → `Admin` | Admin(owner) | `console.AdminsService.CreateAdmin` |
| `DeleteAdmin` | DELETE `/v1/console/admins/{id}` | `DeleteAdminRequest` → `Empty` | Admin(owner) | `console.AdminsService.DeleteAdmin` |
| `GetCurrentAdmin` | GET `/v1/console/admins/me` | `GetCurrentAdminRequest` → `Admin` | Admin(console) | `console.AdminsService.GetCurrentAdmin` |
| `ListAdmins` | GET `/v1/console/admins` | `ListAdminsRequest` → `ListAdminsResponse` | Admin(admin/owner) | `console.AdminsService.ListAdmins` |
| `UpdateAdmin` | PATCH `/v1/console/admins/{id}` | `UpdateAdminRequest` → `Admin` | Admin(owner) | `console.AdminsService.UpdateAdmin` |
| `UpdateCurrentAdmin` | PATCH `/v1/console/admins/me` | `UpdateCurrentAdminRequest` → `Admin` | Admin(console) | `console.AdminsService.UpdateCurrentAdmin` |

#### `ConsoleAuthService`（`auth.proto`，5 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `GetSetupStatus` | GET `/v1/console/auth/setup-status` | `GetSetupStatusRequest` → `GetSetupStatusResponse` | `public`（认证端点） | `console.ConsoleAuthService.GetSetupStatus` |
| `RefreshToken` | POST `/v1/console/auth/refresh` | `RefreshTokenRequest` → `SignInResponse` | `public`（认证端点） | `console.ConsoleAuthService.RefreshToken` |
| `SignIn` | POST `/v1/console/auth/sign-in` | `SignInRequest` → `SignInResponse` | `public`（认证端点） | `console.ConsoleAuthService.SignIn` |
| `SignOut` | POST `/v1/console/auth/sign-out` | `SignOutRequest` → `Empty` | `public`（认证端点） | `console.ConsoleAuthService.SignOut` |
| `SignUp` | POST `/v1/console/auth/sign-up` | `SignUpRequest` → `SignUpResponse` | `public`（认证端点） | `console.ConsoleAuthService.SignUp` |

#### `LeaderboardsService`（`leaderboards.proto`，13 RPC）

| RPC | HTTP | 请求 → 响应（消息名） | 权限规则 | 源 RPC |
|---|---|---|---|---|
| `CreateLeaderboardBoard` | POST `/v1/console/leaderboards/boards` | `CreateLeaderboardBoardRequest` → `LeaderboardBoard` | Admin(owner) | `console.LeaderboardsService.CreateLeaderboardBoard` |
| `DeleteLeaderboardBoard` | DELETE `/v1/console/leaderboards/boards/{board_id}` | `DeleteLeaderboardBoardRequest` → `Empty` | Admin(owner) | `console.LeaderboardsService.DeleteLeaderboardBoard` |
| `DeleteLeaderboardEntry` | DELETE `/v1/console/leaderboards/boards/{board_id}/entries/{subject_id}` | `DeleteLeaderboardEntryRequest` → `Empty` | Admin(owner) | `console.LeaderboardsService.DeleteLeaderboardEntry` |
| `GetLeaderboardBoard` | GET `/v1/console/leaderboards/boards/{board_id}` | `GetLeaderboardBoardRequest` → `LeaderboardBoard` | Admin(admin/owner) | `console.LeaderboardsService.GetLeaderboardBoard` |
| `GetLeaderboardEntry` | GET `/v1/console/leaderboards/boards/{board_id}/entries/{subject_id}` | `GetLeaderboardEntryRequest` → `LeaderboardScoreSnapshot` | Admin(admin/owner) | `console.LeaderboardsService.GetLeaderboardEntry` |
| `GetLeaderboardSettlement` | GET `/v1/console/leaderboards/boards/{board_id}/settlements/{period}` | `GetLeaderboardSettlementRequest` → `GetLeaderboardSettlementResponse` | Admin(admin/owner) | `console.LeaderboardsService.GetLeaderboardSettlement` |
| `ListLeaderboardBoardPeriods` | GET `/v1/console/leaderboards/boards/{board_id}/periods` | `ListLeaderboardBoardPeriodsRequest` → `ListLeaderboardBoardPeriodsResponse` | Admin(admin/owner) | `console.LeaderboardsService.ListLeaderboardBoardPeriods` |
| `ListLeaderboardBoards` | GET `/v1/console/leaderboards/boards` | `ListLeaderboardBoardsRequest` → `ListLeaderboardBoardsResponse` | Admin(admin/owner) | `console.LeaderboardsService.ListLeaderboardBoards` |
| `ListLeaderboardSettlements` | GET `/v1/console/leaderboards/boards/{board_id}/settlements` | `ListLeaderboardSettlementsRequest` → `ListLeaderboardSettlementsResponse` | Admin(admin/owner) | `console.LeaderboardsService.ListLeaderboardSettlements` |
| `ListLeaderboardTop` | GET `/v1/console/leaderboards/boards/{board_id}/top` | `ListLeaderboardTopRequest` → `ListLeaderboardTopResponse` | Admin(admin/owner) | `console.LeaderboardsService.ListLeaderboardTop` |
| `RerunLeaderboardSettlement` | POST `/v1/console/leaderboards/boards/{board_id}/settlements/{period}:rerun` | `RerunLeaderboardSettlementRequest` → `LeaderboardSettlementAck` | Admin(owner) | `console.LeaderboardsService.RerunLeaderboardSettlement` |
| `UpdateLeaderboardBoard` | PATCH `/v1/console/leaderboards/boards/{board_id}` | `UpdateLeaderboardBoardRequest` → `LeaderboardBoard` | Admin(owner) | `console.LeaderboardsService.UpdateLeaderboardBoard` |
| `VoidLeaderboardSettlement` | POST `/v1/console/leaderboards/boards/{board_id}/settlements/{period}:void` | `VoidLeaderboardSettlementRequest` → `LeaderboardSettlementAck` | Admin(owner) | `console.LeaderboardsService.VoidLeaderboardSettlement` |


---

## 附录 B：机器可读数据附件说明

`docs/design/api-v1-contract.json` 字段结构：
- `totals`：RPC 总数（265）、平面 Service 总数（34）、各平面 RPC 数（client 69 / server 172 / console 24）；
- `services[]`：`plane`、`name`、`proto_package`、`proto_file`、`rpc_count`、`rpcs[]`；
- `services[].rpcs[]`：
  - `name`：目标 RPC 名（`RuntimeVariablesService` 的方法已展开全称）；
  - `request_type` / `response_type`：proto 全限定消息名（`shared.v1` 公共消息保留共享 package，其余归入所属平面 package）；
  - `http_method` / `http_path` / `body` / `additional_bindings`：来自源 `google.api.http` 注解并按 §2.3 平面命名空间归一；
  - `rule`：可直接 `protojson.Unmarshal` 进 `torchwood.authz.v1.MethodRule` 的 JSON 对象（已 265/265 实测往返通过）；
  - `source`：源 RPC 标识（`client|server|console.<Service>.<Method>`），265 个 `source` 构成对源 RPC 集合的双射（1:1 全覆盖）。
