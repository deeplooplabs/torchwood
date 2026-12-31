# Torchwood 产品形态：可嵌入内核库（Kit）与可选子系统

> 状态：**设计稿 v1（2026-12-29，待评审，未实现）**
> 决策依据：2026-12-29 讨论结论 ——「动态数据集与文档 ACL 降级为可选子系统」「产品形态调整为库」。
> 与既有文档的关系：本文管**产品形态与模块边界**；`docs/design/api-v1-design.md` 仍管 API 契约、权限内核、事件、迁移等机制细节。两者冲突时，以本文 §4 的边界规则为准；受影响条文见 §7。

---

## 1. 决策摘要

1. **默认产品形态 = 可嵌入 Go 库（Kit）**：不是独立服务，不是多租户平台，不要求部署第二个进程。
2. **动态数据集（DocumentDB）及其文档级 ACL 降级为可选子系统**：不进 Kit 默认装配、不进通用模板。
3. **业务动作一个不删**：现有 BaaS（三平面、265 RPC、Console、支付/资产/排行/分析等）保留，定位为 **Kit 的宿主装配（Host）**，功能全量。`api-v1-design.md` 的契约重构继续适用于 Host。
4. **库的消费场景**：自有产品 —— 单团队、schema 开发期已知、用普通 SQL migration。它需要的是账号会话、组织成员、文件存储、事件脊柱、API 门禁、租户隔离、版本化迁移，不是动态建集合。

**为什么这么切**：动态数据集与文档 ACL 是非测试口径下复杂度税最高的部分（documentdb 非测试 9,464 行中约一半是动态 schema 管理 + 文档 ACL；设计文档 1,964 行中约 420 行在伺候这块），而它的核心价值（运行时自定义字段、动态分享）对严格自有产品几乎用不上。权限词表（`RoleKeys`/`RoleUsers`/`Principal`）还外溢到了共享内核与 storage（见 §4 规则 3），必须先切断。

---

## 2. 目标形态

### 2.1 两种装配

| 维度 | **Kit（默认产品形态）** | **Host（现 Torchwood BaaS）** |
|---|---|---|
| 交付物 | Go 模块，进程内嵌 | 独立二进制 + Console SPA |
| 网络进程 | 无，复用业务自己的 server | 有（三 listener） |
| 契约面 | 预置标准服务的**核心子集**，可挑选注册 | 全量 265 RPC |
| 多租户 `project` | 无（单产品；见 §8 Q1） | 有（projects / catalog） |
| 动态数据集 | 不装配 | 可选装配 |
| Console | 无 | 有 |
| 权限模型 | 三层：method_rule + 租户隔离 + 业务归属 | 在 Kit 之上叠加动态集合的文档 ACL |
| 数据库 | 业务自己的库，Kit 表 + 业务表同库（或 Kit 独立 schema） | 见 api-v1 设计 |

### 2.2 库的接口面（两层，均导出）

- **Go 用例层**：`identity` / `groups` / `storage` / `events` / `apikey` / `gate` 等包，导出用例函数与领域类型（`Principal`、`TenantScope`、`Can`、幂等键类型），供业务代码直接调用。
- **预置 proto 服务层**：从同一份契约中取**核心子集**（account / groups / storage 的 client+server 部分 / events / API keys / health），由调用方整体或按服务选择性注册进自己的 grpcapi server（见 §8 Q2）。

### 2.3 消费骨架（示意，非最终 API）

```go
app := kit.New(kit.Config{
    DB:        dsn,            // 业务库；Kit 表可由 Kit 自带前缀/独立 schema 隔离
    JWTSecret: secret,
    Storage:   kit.S3Config{...},
})
app.Migrate(ctx)               // 幂等执行 Kit 基线（sys_users/sys_sessions/.../outbox/api_keys）

s := grpcapi.NewServer(...)
app.RegisterServices(s)        // 预置标准服务（按开关选择）
myDomain.Register(s)           // 业务自己的 proto 服务，复用 Kit 的 method_rule 门禁
```

关键点：**业务不引入第二个服务进程**，也不被强制套上 265 RPC 契约、Console、project 目录。

---

## 3. 模块归属（三档）

### 3.1 内核 Kit（core，默认装配）

| 能力 | 现状来源（非测试） | 说明 |
|---|---|---|
| 身份与账号 | `domain/auth` 1,765、`infra/auth` 3,029、`app/client` 4,116（Account 36 RPC） | 密码 / 邮箱手机 OTP / Magic URL / OAuth / 微信 / 匿名 / MFA / 恢复 / 邮箱验证 / 会话轮换 |
| 组织与成员 | `domain/groups` 170、`app/server` 相关部分、`infra/bun` | groups / memberships / invitations / roles |
| 文件存储 | `domain/storage` 285、`app/storage` 1,213、`infra/storage`、`serverhttp` | bucket / file / 分片上传 / 预览 / file token |
| 事件脊柱 | `domain/events` 651、`infra/events` 769、outbox 表与游标 | 写路径同事务 outbox + `xid8` 事务域游标（api-v1 §11） |
| API 门禁 | `rule.proto` + `MethodRule` 求值器（设计中，尚未落地）、api_keys | API Key + scope + 声明式 method_rule |
| 数据访问基座 | `TenantScope`、`Can` 纯函数、租户隔离 RLS 单条 policy | 不携带文档 ACL 词表 |
| 平台件 | `internal/pkg/runbook` 6,406、`pkg/query` 1,668、`pkg/crud` 988、`pkg/{idgen,secretbox,jwtparser,password,uow,ident,semaphore}`、`internal/pkg/bootkit` | 零/低依赖，可独立发版 |
| 基础表迁移 | `sys_users` / `sys_sessions` / `sys_identities` / `sys_groups` / `sys_memberships` / `sys_buckets` / `sys_files`（`projectschema/000008`）+ outbox / api_keys / idempotency | Kit 自带、幂等 |

### 3.2 可选子系统（opt-in，不进默认装配与通用模板）

| 子系统 | 现状规模 | 说明 |
|---|---|---|
| **动态数据集 DocumentDB** | `infra/documentdb` 非测试 9,464 行（其中动态 schema 管理约 3,600、文档 ACL 约 1,140）；37 RPC；Console `databases` 3,450 行 | catalog、动态 DDL、CIC 在线索引、`_acl` 标签矩阵**全部封在这一层内部** |
| 经济域 | payments / subscriptions / assets / billing / leaderboards | 按需装配 |
| Functions | 15 RPC、`app/functions` 2,351、`infra/functions` 584 | |
| Webhooks | 9 RPC | |
| Analytics | 7 RPC、`app/analytics` 1,325 | |
| Runtime Variables | 14 RPC | |
| Console SPA | `console/src` 约 36k 行（非测试） | Host 专属 |

### 3.3 Host（现 Torchwood BaaS）

= Kit + 全量可选子系统 + Console + 全量 265 RPC 契约。`api-v1-design.md` 的三平面契约、契约 1:1 映射、清库重建等继续在 Host 生效。Host 是 Kit 的**第一个消费者**，不是另一套代码。

---

## 4. 依赖方向硬规则（必须落地为 import guard 测试）

1. **Kit 不 import 任何可选子系统**；可选子系统可以 import Kit。
2. **共享身份 / 幂等类型必须住在 Kit**：`Principal`、`TenantScope`、`IdempotencyStore`、幂等键错误、错误码等一律不得定义在 `domain/databases`。
3. **切断 `domain/shared` 对 `domain/databases` 的反向依赖**（现状：`principal.go:175` `DocPrincipal() databases.Principal`、`ports.go:88` `DocPrincipal databases.Principal`、`principal_test.go:38` 引用 `databases.SystemPrincipal`/`GuestPrincipal`；`domain/databases` 非测试仅 1,257 行，却被 55 个非测试文件引用，其中 `app/storage` 使用 `RoleKeys`/`RoleUsers`/`RolePrefixUser`）。搬出后由 `domain/databases`（若装入 Host）依赖 Kit 的共享类型，方向反转。
4. **文档 ACL 词表隔离**：`read:user:<id>`、`users`、`keys`、`any`、`user:<id>/verified` 这类标签只允许出现在 DocumentDB 子系统内部；Kit 的 API 门禁（scope）与公共类型里不得出现（api-v1 §1.1 已把"词表混用"列为病根，此规则是硬性收口）。
5. **outbox 不依附 documentdb**：outbox 写入/游标/消费是事件内核的通用能力；当前 `document_events_outbox` 表名与 `documentdb` 包耦合，需按 api-v1 §11.3 的 `public.outbox` + `fanout_cursor` + `fanout_delivery` 形态抽到事件内核，动态集合只是其写入方之一。
6. **Kit 不要求 `project_id` 作为通用前提**（见 §8 Q1）：若 Q1 拍板去掉 project，则 Kit 的租户隔离改为以调用方提供的租户键（或单租户无需此层）为准，`X-Torchwood-Project` 头只存在于 Host 的 Console/Server 契约里。

---

## 5. 权限模型（Kit 形态终态）

三层正交，分别回答不同问题、互不共享词表：

| 层 | 回答的问题 | 机制 | 词表 |
|---|---|---|---|
| API 门禁 | 这个凭证能不能调这个接口 | `MethodRule` 声明式求值（api-v1 §4） | scope（`resource:action`） |
| 租户隔离 | 这次调用能不能碰这个租户的数据 | RLS 硬等值单条 policy（`tenant = current_setting(...)`）或单租户时无此层 | 无（纯等值） |
| 业务归属 | 能不能碰这一行/这个对象 | 应用层 `Can` 纯函数（owner_id / org 成员 / 角色） | 领域自己的角色名 |

**文档级 ACL（`_acl` 数组 + 集合权限矩阵编译为 policy 常量）不属于 Kit**：它只存在于 DocumentDB 可选子系统内部，且只作用于动态集合的物理表。普通业务表一律用"业务归属"层，不用 ACL 标签。

---

## 6. 表与迁移归属

- **Kit 自带迁移**：Kit 创建自己的表（`sys_users`/`sys_sessions`/`sys_identities`/`sys_groups`/`sys_memberships`/`sys_buckets`/`sys_files` + outbox / api_keys / idempotency 等），随库版本发布，`Migrate(ctx)` 幂等执行。
- **业务表**：项目自己的 SQL migration（普通 DDL，无动态 catalog、无动态 DDL、无 CIC 索引状态机）。
- **PostgreSQL 角色与建库 bootstrap**：沿用 api-v1 §7 的 `tw_owner` / `tw_app` / `tw_internal`（库内迁移零 `CREATE ROLE`，建表在 `SET ROLE tw_owner` 下）。库形态需提供一键 bootstrap 入口（SQL 文件 + `kit bootstrap` 或 `Migrate` 的显式引导步骤）；本地/测试的简化路径与三角色验收路径的边界见 §8 Q4。
- **动态集合的 catalog/物理表**：完全归 DocumentDB 子系统，Kit 迁移基线不含它们。

---

## 7. 对 `api-v1-design.md` 的影响（修订点清单）

| 位置 | 影响 |
|---|---|
| §1.2 原则 1（业务范围 100% 保留） | **不变量语义不变**（业务动作全留）；补一条新原则：**"库为默认形态；动态数据集与文档 ACL 为可选子系统，ACL 词表只存在于子系统内部"** |
| §1.2 原则 6（`DataAccessContext` / `TenantScope` 交接物） | 保持两层交接物不变，但 **`DataAccessContext` 仅服务于 DocumentDB 子系统**；Kit 业务表一律用 `TenantScope` + `Can` |
| §6.2（各平面向 `DataAccessContext` 的唯一映射） | `Tags` 投影收窄为"仅动态集合读取方使用"；Kit 不产出 Tags |
| §8（DocumentDB 行级权限：三行真值表、`tw_visible` 四 policy、`_acl` 编译） | 标为 **DocumentDB 子系统内机制**；Kit 的租户隔离不引用此真值表 |
| §8.6（静态表与 Storage/Groups 判权走 `TenantScope`） | 与本文方向一致，升格为**全 Kit 通用规则** |
| §3（34 service / 265 RPC；契约面） | 契约全量属 Host；Kit 发布的是**核心子集**（Client + Server 两平面中的 identity/groups/storage/events/api-keys/health 部分；Console 平面属 Host）。子集清单待 §8 Q2 拍板后落到 `api-v1-contract.json` 的 `surface` 字段 |
| §7（角色拓扑）、§11（事件脊柱） | 直接成为 Kit 的机制，前提是 outbox 按 §11.3 通用化（见 §4 规则 5） |

---

## 8. 待拍板

| 编号 | 问题 | 推荐 |
|---|---|---|
| Q1 | Kit 是否保留 `project` 多租户概念（`X-Torchwood-Project` 头、`project_id` GUC、projects 表）？ | **不保留**：Kit 单产品/单库；团队组织用 Groups 表达。`project` 只留 Host |
| Q2 | 库是否随包发布预置 proto/gRPC 标准服务（核心子集），还是只导出 Go 用例层？ | **两者都发**：Go 用例层 + 可选择性注册的核心子集服务（Client + Server 两平面子集；Console 平面归 Host） |
| Q3 | 物理模块边界选哪种：① 同仓 `kit/` 包目录（`.../torchwood/kit/...`）；② 同仓嵌套 Go 模块；③ 独立仓库 | **已拍板（2026-12-29 00:08）：独立仓库，现名 `github.com/deeplooplabs/appbricks`**（原名 appkit，2026-12-29 08:25 更名为 appbricks；原推荐 ① 被否决）；torchwood 暂不修改，appbricks 稳定后由 torchwood 逐包切换为依赖 appbricks |
| Q4 | Kit 部署是否强制三角色（`tw_owner`/`tw_app`/`tw_internal`）+ 三段 DSN？ | **默认强制**（安全模型不可退）；提供 `kit bootstrap` 一键建角色/授权，避免手工执行 SQL 吓退常规项目 |

---

## 9. 实施顺序（草案，待批准后另立批次）

1. **阶段 0（先于任何搬动，纯方向修复）**：词表搬家 —— `Principal` 从 `domain/databases` 移入共享内核，切断 `domain/shared` 反向依赖；outbox 写入口从 documentdb 抽象为事件内核端口。**这两步与"库化"是否推进无关，都该做。**
2. **阶段 1（边界固化）**：建 `kit/` 目录与 import guard 测试（§4 六条规则进 CI）；先让 `core` 包集合编译通过。
3. **阶段 2（core 归位）**：按 §3.1 把 identity / groups / storage / events / gate / 平台件迁入 `kit`，迁移基线拆为"Kit 迁移 + 业务迁移"。
4. **阶段 3（子系统隔离）**：DocumentDB 及经济域 / Functions / Webhooks / Analytics 归可选子系统；`_acl` 词表封进子系统；Kit 默认装配不含它们。
5. **阶段 4（Host 改装配 + 示范）**：torchwood Host 改为 `kit.New(...)` + 装配可选子系统；新增 `examples/minimal` 展示一个只有 auth + storage + 事件 + 业务表的常规项目。

每阶段的验收门禁：编译通过 + import guard 绿 + 既有测试绿；阶段 0 完成后即可先按 api-v1 推进契约重构，两者不阻塞。
