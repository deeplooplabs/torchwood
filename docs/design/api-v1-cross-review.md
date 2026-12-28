# API v1 契约重设计交叉验证终稿与框架能力下沉提案（评审主文档）

> - **状态**：评审稿（交叉验证终版）｜ **日期**：2026-12-28
> - **分支**：`design/api-v1-consolidation`（本文不改任何业务运行代码，亦不改动你正在审阅的原稿 `api-v1-consolidation.md` 正文）
> - **配套机器可读契约**：[`api-v1-target-contract.json`](./api-v1-target-contract.json)（24 Service / 183 RPC 全量机器可读契约，含每一项经过编译级校验的 `policy` text-format）
> - **关联原稿**：`docs/design/api-v1-consolidation.md`（初版 175 评审稿）

---

## 0. 一页速览与阅读导引

### 0.1 一句话结论

独立交叉验证证实：**“业务全保留 + 不向后兼容 + HTTP 统一 + Runtime Variables 全称化”的目标完全成立**，但原稿的 `175` 硬凑指标和手写 policy 摘要不可直接实施。经多视角独立设计与交叉对抗终审后，收敛为：

- **契约终版**：**24 个 Service / 183 个 RPC**（`175 + 8 = 183`，8 项因信任根或业务语义硬冲突拆回独立；较源 **265 RPC 净减 82 个 / -31.0%**，且 **265 个源 RPC 每一个映射且仅映射一次**）。
- **框架下沉提案**：从 5 份独立报告提出的 **35 个原提案**去重、驳回违背非目标项后，收敛为 **20 项（F-01 ~ F-20）**：**grpcapi 15 项（P0 仅 2 项）**、**igniti contrib 5 项（igniti core 零改动、零新依赖）**；其余 15 个原提案归宿为本仓自实现或明确驳回。
- **运行时终态**：保留 **2 个二进制**（守护进程 `server` 支持 `--role=api|worker|all` 与运维子命令 `roles-sig-sync`；纯管理 CLI `torchwood`），退役独立 `worker` 二进制；事件总线去 `torchwood:events` Redis Stream，改为 **PG 事务内物化扇出 + WS RealtimeTailer**（保留函数执行队列 Stream）。
- **机器验证闭环**：183 项 policy 全部通过真实 Go `prototext.Unmarshal` + `grpcapi/policy.ValidateWith`（含 scope 词表与匿名互斥检查）；183 条 RPC 路由 + 15 条裸 HTTP 路由（共 198 条）通过 Python Trie 与 Go 真实 `httprule`/`runtime.Pattern` 双验证（50 组随机注册顺序探测 **0 冲突、0 参数吞噬**）。

| 目标 Service（24） | 目标 RPC 数 | 原草案 175 中数 | 变化原因 |
|---|---:|---:|---|
| `AuthService` | 13 | 12 | 拆出 `LinkOAuthIdentity`（+1）；`VerifyToken` 的 `WhoAmI` 移归 APIKeys |
| `UsersService` | 11 | 10 | 拆出自助 `DeleteAccount`（+1） |
| `ConsoleAuthService` | 5 | 5 | 不变（policy 与路径按终稿修正） |
| `AdminsService` | 6 | 5 | 拆出 `UpdateCurrentAdmin`（+1） |
| `ProjectsService` | 9 | 8 | 拆出 `UpdateOAuthRedirectAllowlist`（+1） |
| `APIKeysService` | 6 | 5 | 接收从 `AuthService.VerifyToken` 拆回归属的 `WhoAmI`（+1） |
| `OAuthProvidersService` | 3 | 3 | 不变（policy 与路径按终稿修正） |
| `AuditLogsService` | 1 | 1 | 不变（policy 与路径按终稿修正） |
| `DatabasesService` | 11 | 11 | 不变（policy 与路径按终稿修正） |
| `DocumentsService` | 10 | 10 | 不变（policy 与路径按终稿修正） |
| `StorageService` | 12 | 12 | 不变（policy 与路径按终稿修正） |
| `FunctionsService` | 13 | 12 | 拆出 `ExecuteFunction`（管理面调用，+1） |
| `GroupsService` | 11 | 10 | 拆出 `UpdateMembershipStatus`（+1） |
| `LeaderboardsService` | 14 | 14 | 不变（policy 与路径按终稿修正） |
| `RuntimeVariablesService` | 8 | 8 | 不变（policy 与路径按终稿修正） |
| `AssetsService` | 11 | 11 | 不变（policy 与路径按终稿修正） |
| `PaymentsService` | 6 | 6 | 不变（policy 与路径按终稿修正） |
| `SubscriptionsService` | 9 | 9 | 不变（policy 与路径按终稿修正） |
| `BillingService` | 3 | 3 | 不变（policy 与路径按终稿修正） |
| `AnalyticsService` | 5 | 5 | 不变（policy 与路径按终稿修正） |
| `WebhooksService` | 9 | 8 | 恢复独立 `GetDelivery`（+1） |
| `RunbookService` | 3 | 3 | 不变（policy 与路径按终稿修正） |
| `OutboxService` | 2 | 2 | 不变（policy 与路径按终稿修正） |
| `HealthService` | 2 | 2 | 不变（policy 与路径按终稿修正） |
| **合计** | **183** | **175** | **净增 +8（+4.6%），仍较源 265 净减 82（-31.0%）** |

### 0.2 本文与原稿 `api-v1-consolidation.md` 的关系

| 原稿部分 | 处置 | 原因 |
|---|---|---|
| §0 拍板约束中的“业务全保留 / 不向后兼容 / Runtime Variables 全称 / HTTP 统一” | **继续有效** | 你的硬拍板不变；仅“24 service / 175 RPC”中的 **175 调整为 183**（对应拍板项 **Q-14**） |
| §1 现状实证中关于 `method_auth`/`authz.proto` 的错误描述，以及附录 B 的“源鉴权摘要” | **原稿此处作废，以本文为准** | 当前真实注解为 `(grpcapi.v1.method)`；原稿 87 行 `service_default` 是虚构摘要，另有 43 行 scope 失真（**至少 130/175 行失真**）。265 个源 RPC 的真实 policy 已用 Go 反射从 `genproto` 导出核对 |
| §2~§3 包路径（`proto/api/v1`、`torchwood.api.v1`）与 `shared` 边界 | **继续有效** | 包名 `torchwood.api.v1` 保留，但必须同步完成 §4.3 的“去硬编码包前缀”改造 |
| §4 横切守卫（尤其 §4.2.1 API Key bypass `tw_system`、`any_of:[{anonymous:...}]`） | **作废，替换为本文 §4.1、§4.3、§5.2、§5.3** | `Alternative` 无 `anonymous` 字段；源码事实是 API Key **永不 bypass RLS**；策略 OR 并集必须在 `View()` 反推层退役后才成立 |
| §5 175 个目标 RPC 全表（含 policy 列与部分路径） | **作废，替换为本文 §4.2 的 183 全表与 JSON 附件** | 含 8 项拆回、3 条路径修正、`DeleteBoard` 源备注与 `permission(owner)` 恢复等 |
| §6 关键模型（认证、Schema、Runtime Variables、SDK facade、CLI） | **按本文 §4.4、§5.4、§6 修订后执行** | `ApplySchemaChanges` 7 分支与 CIC 属性/索引分批、`Attribute.status` 保持 string、Q-12 改选 B 不生成旧 facade、CLI 裸 HTTP 流细节等 |
| §7 裸 HTTP 回调/上传边界、Runbook YAML up/down 不删原则 | **继续有效并强化** | Runbook 的 YAML `up`/`down` 是业务功能绝不删（删的只是 SQL 的 30 个 `down.sql`） |
| §8 切换约束、§9 Q-01~Q-13 | **按本文 §7、§8（Q-01 ~ Q-27）执行** | 已合并全部独立视角投票与新增拍板项 |
| 附录 B 的“源 265 清单”、附录 C 参数对照（源字段部分） | **源清单有效；去向映射以 `api-v1-target-contract.json` 的 `sources` 为准** | JSON 附件已精确拆分 8 项母体的源归属，并机器断言 265 源零遗漏、零重复 |

### 0.3 本次是怎么做交叉验证的（可审计性说明）

1. **第一轮：5 个彼此隔离的独立设计子代理并行**（互不通气、只读代码、各自独立设计并反对主稿）：
   - grpcapi 边界与鉴权框架视角（报告 943 行，提案 G-01~G-11）；
   - igniti 生命周期与后台运行时视角（报告 934 行，提案 I-01~I-05）；
   - 多租户安全与权限对抗审计视角（报告 1080 行，用 Go 反射导出 265 RPC/456 消息真实 `MethodSpec` 与字段到 `tw_proto_dump.json`，提案 S-01~S-07）；
   - 数据面、迁移与事件链视角（报告 937 行，提案 D-01~D-04）；
   - SDK 代码生成与工具链视角（报告 1209 行，提案 T-01~T-08）。
2. **第二轮：3 个交叉验证子代理并行终审**（要求回到源码仲裁报告间矛盾、禁止和稀泥）：
   - 框架维护者联合会（grpcapi + igniti 纯粹性）：去重 35 个正式提案编号为 20 项 F 提案，核清 11 个本仓/驳回归宿，脚本验证 **35 = 24（F 映射）+ 11（本仓/驳回）零遗漏**（原任务书口头说的“42”系主代理心算笔误，A 以脚本实测纠正为 35，未编造编号凑数）。
   - 安全 + PG/RLS + SRE 联合终审：证明了 `roles_sig` 运行侧写密钥的漏洞成立、挖出 `tw_set_document_acl` 与函数丢执行等 7 个新 bug、用 Python + Go 真实 `Pattern.Match` 验证路由并抓到原稿 `:exportSchema` 吞噬 bug。
   - 契约 + 鉴权 + 工具链闭环终审：用真实反射数据重建全部 policy 并用 `prototext.Unmarshal` + `ValidateWith` 编译验证，实锤 JSON 线格式、`sdk/go` transport、Swagger `oneOf` 等 4 项硬事实。
3. **第三轮（主代理汇总）**：对三份交叉裁决书之间残留的 4 处小分歧（`WhoAmI` 归属与 policy、2 处路径、`UpdateMembershipStatus` 3 组并集文字笔误、`DeleteIndexSpec.index_id` 字段名、属性/索引分批与 Runbook 状态）按 B 终稿优先级完成拼装，并**重新运行全部断言与 Go 策略编译验证**通过后才写入本文件与 JSON 附件。

---

## 1. 被交叉验证推翻或修正的关键主张对照表

这一节是本次多视角独立设计的核心价值——很多在前一轮讨论中看似理所当然的方向，一经源码和编译器核验并不成立。

| # | 原主张 / 原稿写法 | 交叉验证源码与实证 | 最终裁决 |
|---|---|---|---|
| 1 | 死守 **175** 个 RPC（用户拍板“照表执行”的基线） | 57 个多源合并 RPC 中 **45 个源 policy 不同、6 个混 anonymous 源**。安全逐条审计：通过 2、需修改 47、建议拆回 8 | 拆回 8 项信任根/语义硬冲突项，定稿 **183 RPC**（Q-14） |
| 2 | 原稿 §5 权限列：`service_default` / 手写 scope 摘要 | 源 **265/265** 方法全部显式声明 policy（`default_policy`/`inherit_default` 全为 0）；87 行 `service_default` 虚构 + 43 行 scope 失真 | 全部 183 项改用源精确 DNF 并集，禁 `inherit_default`，经 `prototext` + `ValidateWith` 实测通过 |
| 3 | `any_of: [{anonymous: true}]`；`policyAllowerAllows`；`Alternative.anonymous` 提案 | `policy.proto` `Alternative` 只有 `authenticated/roles/permissions/scopes/require`，**无 `anonymous`**；`Policy.anonymous` 与 `require/any_of` **互斥**；`policyAllowerAllows` 不存在 | 183 项中 16 项纯 `anonymous`；仅 `StartChallenge` 用本仓 ~70 行 `branchauthz.Decider` 守登录分支；不进框架改 proto |
| 4 | “把源策略直接 `OR` 并集合并” | 本仓 `internal/domain/auth/policy_tree.go:142-196` 的 `View()` 五档反推按 `any_of` **槽位位置**硬解码，OR 合并树会触发 `AssertSemantic` **启动失败** | **Q-15**：先废 `View()`/`TreeSpec`，直接消费 `policy.Set` IR，前置完成后再切新契约 |
| 5 | 包名改为 `torchwood.api.v1` 只涉及 proto 改动 | `isClientFace`/`isServerFace`/`ProjectIDAllowlist`/`auditRowEligible`/`auditSummaryNamespaces`/`InvokeJSON`/`serverhttp` 硬编码 `/torchwood.server.v1.`、`/torchwood.client.v1.`。改包后：`ProjectIDAllowlist` **静默跳过越权**、审计落入 `default:true` **审计洪泛**、`InvokeJSON` 175 个方法全 `unknown method` | 全部改为 IR 驱动 + `TenantContext` + `project` RequirementKind + 显式审计白名单；`InvokeJSON` 去包名拼接 |
| 6 | 带 bypass scope 的 Server API Key 走 `tw_system`（BYPASSRLS）注入文档会话 | 源码事实：**API Key 永不 bypass RLS**（走 `tw_app` + `app.roles` 含 `keys` 并签 `roles_sig`）；只有 Console owner/admin `PlatformAdmin` 才 bypass | 删除原稿 §4.2.1 该行，按 §5.3 权威矩阵执行 |
| 7 | 软删属性“只需在 catalog 翻 `deprecated` 标志，读写已自然屏蔽” | 主路径 Get/List/KNN 确有剥离，但有 **5 个真实泄露/绕过缺口**（Bulk 事件载荷、历史 outbox/`ListChanges`/WS 重放、Aggregate field/groupBy、PlatformAdmin/System 短路写/查询白名单、写 key 只验语法且 `ErrAttributeDeprecated` 落成 500） | catalog 软删成立（不动 GRANT、不重建 RLS），补 **~120 行**堵 5 个旁路，见 §5.4.3 |
| 8 | `roles_sig` 改单钥由 server 启动写 `tw_secrets`（含 `SECURITY DEFINER` 函数授 `EXECUTE` 给运行角色） | **漏洞成立**：HMAC 是对称密钥，**能写新密钥 = 能自签任意 `app.roles`/`app.tenant`**。给运行角色 `EXECUTE` 等于废除 000004 的 REVOKE 防线；且运行角色直接写表会报 `42501`。单槽覆盖还会让未重启旧 Pod 立即 `fail-closed` | 否决运行侧写钥；定稿 owner `MIGRATE_DSN` 部署 Job `server roles-sig-sync` + PreStart `tw_sig_match()` **只读自检** + **保留双槽 `previous`**（§5.2） |
| 9 | `andPolicy` / `inherit_default` 拼接 `any_of` 是实现 bug | A 查 git commit `dcb5d7b`、`CHANGELOG.md:144-146`、`policy.proto:34-47`：**“`any_of` 组间恒为 OR”是明文契约**，不是笔误；但用 `inherit_default` 去“叠加收紧”确实是放权陷阱 | 不改 `andPolicy` 现有语义；修正误导性 `AND` 文案、**禁 `inherit_default` + `anonymous` 混用**（框架侧）；目标契约**一律禁 `inherit_default`**；另加显式 `Intersect`（F-02） |
| 10 | 去 Redis Stream 改“outbox + NOTIFY + 统一 offset 表消费” | PG `seq` 是 INSERT 时分配的 identity（**非提交序**，`seq=6` 可先提交），按 `seq > last_seq` 扫表会漏晚提交低 seq；任务型消费者共享游标会让慢 Webhook 卡死全组、多实例重复执行外部副作用 | 采 **PG 物化扇出与执行分离**（2 组×1 行游标，`FOR UPDATE SKIP LOCKED` 纯 DB 事务内物化成任务行，`ON CONFLICT` 幂等）+ 每实例 `RealtimeTailer`（overlap 窗）+ **保留函数执行队列 Stream**（§5.5） |
| 11 | `CreateIndex` 退回事务内普通 `CREATE INDEX`，删光 `building` 状态 | `postgres_online_ddl.go` 与 `postgres_collection_ddl.go:449-478`：事务内普通建索引对大表持 `SHARE` 锁**分钟级阻塞全部写入**；CIC 又不能放进事务块 | 保留在线 CIC 通道作为内部实现：domain `Index.Status`(`building`/`failed`) 保留供崩溃恢复；`Index` proto **不新增** status；`ApplySchemaChanges` 索引纯批 CIC 同步等终态、**禁与属性混批**（§5.4） |
| 12 | `Attribute.status` 改 proto enum；`Index` proto 加 `status` | 源 proto `Attribute.status` 是 **`optional string` 字段号 9**（不是 enum）；源 `Index` 只有字段 1..5 **本来就没有 `status`** | `Attribute.status` 保持 `optional string`（字段 9 不动，值域 `active`/`deprecated`）；`Index` proto 不加 status；删 domain `AttrStatusMigrating`/`AttrStatusRetired`（§5.4） |
| 13 | `projects.internal_id` 从 `GENERATED ... IDENTITY` 改为 `DEFAULT nextval(...)` 即不再烧号 | bun 显式写 `SET col=DEFAULT` 时 nextval **照样推进并改写值** | 改普通 `BIGINT DEFAULT nextval(...)` 之外，必须加 **BEFORE UPDATE 列不可变触发器**（静默保持旧值，见 §5.1） |
| 14 | `*grpcapi/server.Server` 可直接交给 `igniti.Run` 当 Unit 跑 | 其内部 `Run` 时才自行 `Listen`，且内部 `Shutdown` 自带预算计时，与 igniti 的 W/F/S/C 预算双轨竞争；内置 health 也不感知 igniti `Drain` | 本仓写薄复合 `apiUnit` 包 `GRPCServer()`/`HTTPHandler()`，preflight 后绑 listener，`Shutdown` 内严格串行（HTTP Shutdown → gRPC GracefulStop → 关 gateway `ClientConn`）（§5.6） |
| 15 | `grpcapi` 里的 `ratelimit`/`audit`/`usage`/`authn/session` 等现成包可以直接替换 Torchwood | 核实源码：这些是内存/slog **参考实现**；`session`/`apikey` 模型不符 Torchwood 项目状态语义 | 明确列入“**不应换**”清单，只换真正等价的能力（`guard.RenderMatrix`、`protoc-gen-grpcapi` 等，见 §3.5） |
| 16 | 生成 1:1 保留旧签名（`signIn`/`grant`）的 client/server 双 facade | `sdk/go` 底层走 **gRPC 9060**（`conn.Invoke`），`apiv1` stub 本身已是方法层；旧 `signIn` 带 project 注入和 token 落盘副作用，`grant` 需常量 `direction` 注入，硬写成 option/模板就是隐藏语义 | **Q-12 一致选 B**：Go 复用 stub + 少量手写 helpers，TS 由 F-13 生成新树，配一次性 codemod；砍掉独立 `-go` 插件（原 T-05） |
| 17 | OpenAPI 继续走 Swagger 2.0 后处理修补 `oneOf` | 实测 `genproto/` 的 `.swagger.json` 对 `oneof` 生成 **0 个 `oneOf`**（全平铺 properties）；`grpcapi/openapi` v0.6.0 又有 camelCase/security 单一等 8 处缺口 | 走路线 2：落地 F-10 修复后切 `grpcapi/openapi` 输出 **OAS 3.0.3** 单管线，配合 F-11 裁剪与三段式工具 Schema（§6.2） |
| 18 | `shared.v1.Filter` 保留 23 臂 `oneof` 或砍字符串 DSL 时把 parser 都放根 `pkg/query` | `sdk/go` 是**独立 go module**（这就是 parser 在根 `pkg/query` 与 `sdk/go/query` 被复制两份 612/650 行的根因）；字符串 DSL 服务端只剩 `ListUsers` 白名单一处真实消费 | `Filter` 改扁平 `FilterOp` 枚举 + `attribute/values/children` 无 `oneof`（工具 Schema 限深 4 内联）；DSL 退出服务端；parser 唯一源放 `sdk/go/query`、根 `pkg/query` 薄包装（§6.2） |
| 19 | grpc-gateway 路由冲突“启动 panic”即可发现；`:exportSchema` 挂在参数段后安全 | grpc-gateway v2.29 `ServeMux` 内部是 **slice 头插、线性首匹配**，冲突**不 panic**、后注册者赢；`surface` 只做原始字符串查重查不出吞噬。实测 `GET .../collections/{collection_id}:exportSchema` 被 `GetCollection` 以 **29/50 概率抢走** | 改 6 段纯子资源路径 `/schema/export`；自定义 verb 统一 kebab-case；把 `:export` 这类冲突检测纳入真实 `Pattern.Match` 测试（§4.1.2） |
| 20 | scope 写点号 `users.read` 还是冒号 `users:read` 只是风格问题 | `ScopeVocabulary` 校验与 `ParseScopeToken` 把 `databases:read` 误解析成“实例 ID”、以及 `HasScope` 裸串比较存在真实 bug 与分裂 | canonical 统一冒号 `resource:op`（实例 token `<res>:<id>[.<op>]` 另按语法区分），修解析器并提供**存量 Key scopes 幂等迁移 SQL**（§4.3.4） |
| 21 | 删 down 与“统一 Worker”混同概念 | Runbook YAML 的 `up/down` 是版本化资源编排的**业务功能**；SQL `down.sql` 是 schema 迁移回滚脚本。worker 无条件内嵌进每个 API 实例会导致多实例重复跑结算/扣费 | 只删 30 个 SQL `down.sql`；Runbook 18 动词与 up/down 全保留。单二进制 `--role`，生产 compose/Helm **显式指定 `api`/`worker`**（§5.6、§6.4） |

---

## 2. 已证实的现有代码生产缺陷清单（可独立于 API 重设计立即排期）

以下问题全部由子代理对照真实源码/SQL 逐行确认，**与是否做 183 重设计无关**。建议把 **P0 安全与数据正确性项**立即单独拉分支修复，不要等大重构。

| 编号 | 级别 | 位置（文件 / SQL） | 缺陷与后果 | 修复方案 |
|---|---|---|---|---|
| BUG-01 | **P0** | `internal/api/serverhttp/file_handler.go:910`（私有 `httpError`） | 把 `Internal` 错误的 `err.Error()` 原文返回给客户端，泄露内部错误/SQL 细节 | 改用统一 `gateway.ErrorEncoderFunc`/`WriteError`（与 gRPC 错误编码一致），内部错误对外只返固定 message + request_id |
| BUG-02 | **P0** | `internal/api/interceptor/jwt.go`（`servePublic` 分支） | 匿名可达 RPC 上，若请求携带了 admin session/JWT，`servePublic` 跳过 `finalizePrincipal`/`ValidateAdminProjectAccess`，导致 `X-Torchwood-Project` 覆盖与项目成员校验被跳过 | 凡认证出非 nil Principal 一律走 `finalizePrincipal`；统一多 cookie 冲突与无效凭证拒降级规则（对应 Q-16） |
| BUG-03 | **P0** | `db/migrations/000004_*_rbac_rls_roles_sig.up.sql:272-281`（`tw_set_document_acl`） | 函数只查 `tw_visible`（**可读**）不查 `update` 权限，就以 definer `tw_system` 改 `_acl`；且 `EXECUTE` 授给了 `tw_app`——`tw_app` 下可直接 `SELECT tw_set_document_acl(...)` 修改“自己可读但不可写”文档的 ACL | 改函数内判定为 **update 权限谓词**（更新受影响行数 `n=0` 映射为 `PermissionDenied`），补直接 SQL 调用越权测试 |
| BUG-04 | **P0** | `internal/app/functions/invocations.go:317-325,469-474` + `worker/worker.go:339-368` | 函数执行失败时 `failInvocation` 用**已取消/超时的 `runCtx`** 写库；写库失败后 `ProcessInvocation` 吞错返回 `nil`，队列 consumer 直接 `XACK`——DB 记录停 `running`，消息永久丢失不再执行 | `failInvocation` 使用带独立短超时（5s）的 `context.WithoutCancel` 收尾 ctx；写终态失败时**返回 error 不 ACK**（走 release/requeue），`failInvocation` 错误向上抛 |
| BUG-05 | **P0** | 函数事件触发链路（`InvokeTrigger` → `InvokeTriggerCommand`） | 事件触发函数**无平台级幂等**：`IdempotencyKey` 从未设置，落库 `client_idempotency_key=''`，部分唯一索引不生效（注释声称靠 `event_id` 吸收不实），重投会重复执行函数 | `InvokeTrigger` 透传确定性 `IdempotencyKey`（`event:<triggerID>:<eventID>`），并在冲突时回读既有 invocation（不重复执行）；PG 物化方案同步落此键 |
| BUG-06 | **P0** | Webhooks/函数触发器 Stream 消费水位（`webhook_events.go`、`event_triggers.go`） | `CreateDeliveries` 或 `enqueue` 失败时仍 ACK 并推进 `maxSeq` 全局水位（跨多消费者乱序推进），失败补投又只在启动跑一次——**静默丢投递** | 无论最终选哪种总线，立即改为按成功结果选择性推进/确认；物化方案则直接由同事务写行+游标推进根除 |
| BUG-07 | **P0** | Stream `SweepIdleGroups` 与消费组重建逻辑 | `SweepIdleGroups` 无消费组白名单，会误删同 Redis 上其他业务的消费组；销毁后 `$` 重建 + `(W,F]` 补投确定性漏掉 Stream 留存区间 | 加显式受管前缀/白名单（如只动 `rtinst-` 前缀实例临时组，绝不动 `webhooks`/`functions-triggers` 共享业务组） |
| BUG-08 | **P0** | `pkg/query` / `policy/scope` 的 `ParseScopeToken` 与 `HasScope` | `ParseScopeToken` 把 `databases:read`（权限 scope）误解析为“资源实例 ID `databases`、动作 `read`”，造成 scope 校验与词表判断错乱 | 统一 `resource:op` canonical 语法（Q-15 项下修复，区分实例 ID 形态与 scope 形态的解析规则） |
| BUG-09 | **P0** | 原设计稿路由写法反推现有同类 `custom verb` 挂在参数尾段风险（`grpc_gateway.go` / `mux.go` 机制） | grpc-gateway v2.29 只在**请求方法匹配**时剥 `:verb`，且 `ServeMux` 头插线性匹配不报错。普通 `GET /v1/x/{id}` 会把 `GET /v1/x/abc:verb` 的 `id` 读成 `"abc:verb"`；同段 `.../{id}:verb` 更会被 `{id}` 吞并（实测 29/50 串路由） | 新自定义动作优先用 `:kebab-case` 独立段或子资源路径（确保段数不同），**上线前把 183 条路由跑真实 `Pattern.Match` 随机注册顺序探测测试**（纳入 `gateway_route_order_test.go`） |
| BUG-10 | **P1** | `internal/infra/documentdb/postgres_online_ddl.go:208` 附近 | 独立连接跑 CIC 时设置了 `lock_timeout='2s'` 等会话参数，结束只 `RESET ROLE` **未重置 `lock_timeout`**——连接归还池后污染下一个借到该连接的请求 | 会话级参数一律用事务内 `SET LOCAL` 或显式 `RESET ALL`（含 `RESET ROLE`），或连接归还钩子强制清理；先补回归测试 |
| BUG-11 | **P1** | `cmd/server/main.go:57,72`（`PreStart`）与 Wire 装配期 `net.Listen` | `PreStart` 在 `igniti.Run` 外用 `context.Background()` 同步执行（收不到 SIGTERM 取消）；listener 早在 Wire 构造期绑定，PreStart 跑迁移/建索引期间端口已半开 backlog，N 副本同时抢 per-project 锁 | 改在 `run()` 内用同一个 `signal.NotifyContext` 先跑 `preflight(ctx)`，通过后 `net.Listen` 再 `igniti.Run(..., igniti.WithSignals())`（§5.6） |
| BUG-12 | **P1** | `worker/periodic.go`（`Periodic` `WithoutCancel`）与 `internal/infra/billing`/`billing.go:44-61` | `Periodic` 单轮允许 `WithoutCancel` 跑最长 10m 且 `Shutdown` 恒返 nil，DB 池关闭后任务仍在裸跑；扣费循环存在吞 ctx 取消后空转逻辑 | 换用 `contrib/schedule` + `WithTaskTimeout`（≤25s）+ `WithExclusive`/`pglock`，去掉整轮 `WithoutCancel`；修 `billing.go` 取消判断（§5.6） |
| BUG-13 | **P1** | 队列消费循环 ctx 取消路径与 `XTRIM` | ctx 取消时不 Ack 也不 requeue 直接退出（留 PEL 等 15 分钟 idle 才回收）；队列 Stream `XTRIM` 配置不当可裁掉仍在 PEL 中的未确认消息 | 双 ctx（intake 停拉 / exec 收尾）+ 单条释放回队列带短超时 + 保证 `XTRIM` 最小保留不裁 PEL（内测队列长度可控下保守裁剪） |
| BUG-14 | **P1** | `cmd/server/internal/runtime/grpcapi_service.go:171-199`（gRPC health）与 WS hijack | gRPC health 靠 10s ticker 才感知 `igniti` Draining（最长滞后 10s 继续收新流）；WebSocket 被 hijack 后不受 HTTP `Shutdown` 管控，30s 窗口完全不关 WS | 新增 `MarkDraining()` 挂入 `WithDrain` 第一毫秒置 `NOT_SERVING`；`Hub.Drain` 给 WS 发 close code `1008` + reason `resync:<lastSeq>`（Go SDK `isResyncClose` 识别该前缀零退避重连）（§5.6） |
| BUG-15 | **P1** | `cmd/server/internal/runtime/grpc_gateway.go`（gateway `ClientConn` 与 HTTP/gRPC 分开 Shutdown） | gateway 的 `*grpc.ClientConn` 从不 Close；若 HTTP 与 gRPC 作为独立 Unit 并发 Shutdown，HTTP 在途请求会因底层连接被关报 `Unavailable` | 合并为复合 `apiUnit` 串行 Shutdown，最后关 `ClientConn`；保留 `127.0.0.1` TCP loopback（**禁用 `bufconn`**，防 `peer.RemoteAddr` 变成管道地址污染 IP 限流） |
| BUG-16 | **P1** | `docker/dokploy/docker-compose.yml`（未配 `stop_grace_period`） | Docker 默认 10s 后 SIGKILL，直接把应用配置的 30s 排水/关停预算全部作废 | compose 显式 `stop_signal: SIGTERM` + `stop_grace_period: 75s`（K8s `terminationGracePeriodSeconds: 75`），进程内 65s 看门狗兜底 |
| BUG-17 | **P1** | `cmd/worker` / `worker/`（运维端点缺失） | worker 无 `/healthz`、`/metrics`、`/loglevel` 端点，已注册的 outbox/rollup/webhook 等 Prometheus 指标无出口，任务卡死无感知 | worker 角色挂载独立内部运维 HTTP Unit（暴露 metrics、liveness/readiness、loglevel），接 `health.Tracker`（F-18）任务新鲜度检查；与 `apiHealth` 隔离防止后台任务 staleness 把前台 API readiness 拖成 503 |
| BUG-18 | **P1** | `sdk/go` 的 `UploadViaHTTP`（`sdk/go/server/storage.go:108,153`） | 把上传文件**整个读进内存**，且上传成功后**伪造一个空 `File` 返回**给调用方 | 改流式 `io.Reader` multipart 上传并真正解析 HTTP 响应 JSON 返回真实 `File`（§6.1.4） |
| BUG-19 | **P1** | `sdk/typescript/src/client/realtime.ts:209-212` 与 `sdk/go/client/realtime.go:359-377`；`internal/infra/realtime/hub.go:18` | TS SDK 订阅帧**从不发送 `last_seq`**（断线重连丢历史）；Go/TS SDK 都不按 `event_id` 去重；服务端 `hub.go` `dedupMax=4096` 在 5 分钟窗口下每秒 >13.6 个事件就被挤穿 | 按 Q-27 本批补齐双 SDK `event_id` LRU 去重与 TS `last_seq`/`resync:` 支持；`dedupMax` 提至 `32768` |
| BUG-20 | **P2** | 文档增量查询 `ListChanges` 与 `internal_id` 烧号 | `ListChanges` 多页跨快照读取，`seq` 非提交序在晚提交事务下会漏低 seq；`internal_id` identity 被 bun `SET DEFAULT` 烧号改写导致 `_tenant`/roles_sig 错配 | `ListChanges` 改单只读 `REPEATABLE READ` 事务 + execute-tx/Bulk 提交前批量 flush outbox；`internal_id` 去 identity 并加 DB 不可变触发器（§5.1、§5.5） |

---

## 3. 框架能力下沉提案终版（`grpcapi` / `igniti`）

### 3.1 收敛原则与 20 项提案总表

`grpcapi` 与 `igniti` 虽为自有项目，但均有明确的通用化边界（`grpcapi/GENERALIZATION.md` 的 Tier 0/1/2 与非目标；`igniti` 的 Unit 模型与 `DESIGN.md` 对依赖图 Plan/第二入口的否决）。交叉验证 A 按三条铁律筛提案：
1. **core 不加依赖、不做业务**：igniti core（`run.go`/`unit.go`）零改动、零新第三方依赖；所有生命周期增强只落在已有或新增 `contrib` 子模块。
2. **不把 Torchwood 领域模型塞进框架**：scope 模板、认证器实现、RLS、catalog、Runbook 等一律留在 Torchwood 通过 SPI/参数注入；`ToolSpec` 等 LLM 专有概念不进 `policy.proto`（只留通用 `metadata`）。
3. **生成器只消样板不藏语义**（`GENERALIZATION.md` #10）：代码生成只做机械 1:1 映射和静态收集，复杂 `HttpRule` body/path 转换显式报错拒绝，不生成带副作用的魔法方法。

完整 20 项收敛总表如下（由 A 报告脚本导出原文，字段未做任何手抄改动）：

| 编号 | 提案名称 | 合并自哪些原编号 | 仓库与 module 路径 | 优先级（P0/P1/P2） | 建议版本/tag 目标 | 核心 API/proto 变更一句话 | 预估 Torchwood 净减行 | 是否触碰非目标 |
|---|---|---|---|---|---|---|---:|---|
| F-01 | `MethodSpec.metadata` 通用横切元数据与 Manifest 透传 | G-11 | `deeplooplabs/grpcapi` 根模块 + `deeplooplabs/grpcapi/genproto` 子模块（`policy`、`policy/protopolicy`） | P0 | `genproto/v0.6.0`（先）+ `grpcapi v0.7.0`（后）+ BSR `buf push` | `MethodSpec` 新增 `map<string,string> metadata = 9`（`ToolSpec` 不建），透传 `Operation.Metadata` 并在 `ManifestOperation` 增 `metadata` | 150～250 | 否（库不解释业务键） |
| F-02 | `policy` 显式 DNF 代数 `Intersect`/`Union`/`Normalize` 与继承契约文案纠偏 | G-02（代数主体；其 ExtraRoute Rules 子项在 F-03 落地） | `deeplooplabs/grpcapi`（`policy`） | P1 | `grpcapi v0.7.0` | 新增 `Intersect/Union/Normalize(Policy)`（笛卡尔 DNF、256 组上限、Forbid 约束、去重与子集吸收）；禁 `inherit_default`+方法 `anonymous`；`inherit_default` 的 `any_of` OR 拼接保持钉死不变 | 60～120 | 否（纯树代数，非字符串 DSL） |
| F-03 | ExtraRoute 合并后 `Rules` 重校验 + `Metadata`/`Middleware` + KindHTTP 反向覆盖守卫 | G-06（不含 `Bindings`/JSON 混排子项） | `deeplooplabs/grpcapi`（`policy`、`server`、`guard`） | P0 | `grpcapi v0.7.0` | 导出 `policy.ValidateRules`；`server.New` 在并入用户 ExtraRoutes 后、框架健康路由前跑 `cfg.PolicyOptions.Rules`；`ExtraRoute` 加 `Metadata`/`Middleware`；`guard.AssertRouteTable` 加 `KindHTTP` 反向完整性选项 | 60～120 | 否（ExtraRoute 仍限逃生口） |
| F-04 | `authn` `ContextEnricher` 与结构化认证失败事件 | G-01 | `deeplooplabs/grpcapi`（`authn`） | P1 | `grpcapi v0.7.0` | `Options` 增 `ContextEnrichers []ContextEnricher`（返回新 ctx，在 `principal.With` 后跑）与 `FailureEvent`/`OnAuthFailure`，旧 `Enricher`/`OnFailure` 保留 | 180～260（含迁移 authn 共 ~400） | 否（不实现具体认证器） |
| F-05 | `authz` 公开单谓词 `Match` 与合成策略 `Check` | G-04 | `deeplooplabs/grpcapi`（`authz`） | P1 | `grpcapi v0.7.0` | `RequirementDecider` 新增方法 `Match`（nil Principal 短路 false）与 `Check`（替换 `Operation.Policy` 调 `Decide`） | 80～150 | 否 |
| F-06 | `policy/scope` HTTP `FieldID` PathValue、`CombineID` 与 `Token` | G-05 | `deeplooplabs/grpcapi`（`policy/scope`） | P1 | `grpcapi v0.7.0` | `FieldID` 对 `*http.Request` 先 path 后 query；`CombineID` 遇错短路、空串才尝试下一个；新增 `Token` 构造 `:` token | 40～70 | 否 |
| F-07 | `ClientInfoInterceptor.HTTP()` 裸 HTTP 客户端来源解析 | G-07 | `deeplooplabs/grpcapi`（`interceptor`） | P1 | `grpcapi v0.7.0` | `ClientInfoInterceptor` 增 `HTTP()` 中间件写 `contextx.ClientInfo` 并将 XFF 头重写为可信解析结果 | 50～90 | 否（不含 Recovery/RequestID） |
| F-08 | `authz` `Decision.Obligations` 写入下游 ctx（不含 `fieldguard`） | S-02（仅 Obligations 部分） | `deeplooplabs/grpcapi`（`authz`） | P1 | `grpcapi v0.7.0` | 新增 `ObligationsFrom(ctx)`，Unary/Stream（含 PerMessage `Context()`）/HTTP Allow 后把 `d.Obligations` 派生进下游 ctx | 30～80 | 否 |
| F-09 | `csrf.Config.ErrorWriter` 统一 CSRF 拒绝错误体 | G-10 | `deeplooplabs/grpcapi`（`csrf`、`server`） | P1 | `grpcapi v0.7.0` | `csrf.Config` 增 `ErrorWriter`（nil 保持原 `http.Error`），`server.New` 默认注入统一 `gateway` 错误编码 writer | 40～80 | 否 |
| F-10 | `openapi` Schema/线格式保真与可插拔 Security | G-08 + T-02 | `deeplooplabs/grpcapi`（`openapi`） | P1 | `grpcapi v0.7.0` | 新增 `BuildOptions`/`BuildWithOptions`（旧 `Build` 保留委托）：`SecurityScheme` 补 `Name/In`、`SecurityMapper`、`UseProtoNames`、`Int64AsString`、排除合成 oneof 的真 `oneOf`/`Discriminator`、`XRequirements.GroupIndex` | 150～300 | 否（默认仍 `bearerAuth`，Mapper 注入凭证映射） |
| F-11 | `openapi` 文档裁剪、工具摘要与单工具 Input Schema | T-03 | `deeplooplabs/grpcapi`（`openapi`） | P2 | `grpcapi v0.7.0` | 新增 `FilterDocument`（深拷贝 + `$ref` 可达闭包剪枝与悬空引用校验）、`Summarize` 与 `OperationInputSchema`（冲突显式报错或 `GroupByLocation`） | 150～250 | 否（纯只读投影） |
| F-12 | `protoc-gen-grpcapi` 聚合注册/`Impls`/描述符表与静态 scope 常量（及可选聚合 Clients） | T-01 + G-09 + T-06（仅 scope 常量部分；`ToolSpec`/插件内跑 `policy.Build` 驳回） | `deeplooplabs/grpcapi`（`cmd/protoc-gen-grpcapi` 及 `internal/codegen`） | P1 | `grpcapi v0.7.0`（随根模块 tag 构建插件） | 增可选插件参数 `aggregate`/`module`/`scope_file`/`scope_package`/`scope_key_template`/`scope_json_file`/`clients_file`，默认零参数行为完全不变，静态 AST 收集 scope | 200～320 | 否（纯样板消除，无隐藏语义） |
| F-13 | `protoc-gen-grpcapi-ts`（TS wire 类型 + HTTP 方法层 + TS scope 常量） | T-04（插件参数化，不建 `sdk.proto` option） | `deeplooplabs/grpcapi`（`cmd/protoc-gen-grpcapi-ts`、`internal/codegen`） | P1 | `grpcapi v0.7.0`（同仓独立二进制命令） | 生成 `types_gen.ts`（snake_case/int64 string/单键 oneof/排除合成 oneof）与 `services_gen.ts`（只调用户 `Transport`），复杂 HttpRule 映射显式报错拒绝 | 4,500～6,000（TS 侧） | 否（token 副作用不进生成代码） |
| F-14 | `testkit/authzmatrix` 精简执行式矩阵与纯策略变异器 | S-03 | `deeplooplabs/grpcapi`（`testkit/authzmatrix`） | P2 | `grpcapi v0.7.0` | 提供 `Suite`/`Run`（基于调用方 `NewRequest`/`BranchCase` 工厂直调 `Decider`）与纯函数 `Mutator`/`AssertMutantsKilled`，不含盲填随机字段与完整网络链 | 150～300（测试） | 否（测试辅助） |
| F-15 | `ratelimit` 追加式多桶 `Buckets` 与请求感知 Key（不改旧 `Key`） | S-05 | `deeplooplabs/grpcapi`（`ratelimit`） | P2 | `grpcapi v0.7.0` | `Options` 增 `RequestKey`/`Buckets`，`Bucket` 用 `Match` 选桶、单锁原子预检再计数、Key error 返回 `Internal`；`Limit<=0` 仅当无 Buckets 时报错 | 0～50（Torchwood 生产用 Redis 限流，收益在参考实现完整） | 否（保持内存参考定位） |
| F-16 | `schedule` `WithObserver`/`Observation` 与 `WithInitialDelay` | I-02 | `github.com/deeplooplabs/igniti/contrib/schedule` | P1 | `contrib/schedule/v0.2.0` | `Option` 增 `WithObserver(ObserverFunc)`（含 7 种 Outcome、observer panic 隔离）；`TaskOption` 增 `WithInitialDelay(d)`（与 `WithImmediate` 互斥在 `Add` 报错） | 100～140 | 否（不 import prometheus） |
| F-17 | `contrib/pglock`（PG 会话级 advisory lock 同时实现 `Locker` 与 `Elector`） | I-03 + D-02 | `github.com/deeplooplabs/igniti/contrib/pglock`（新独立 module，`go.mod` 仅跨 contrib require 已发布 `contrib/cluster v0.1.0`） | P1 | `contrib/pglock/v0.1.0` | `NewLocker` 提供 `TryLock`（结构满足 `schedule.Locker`），`NewElector` 提供 `Acquire(...) (cluster.Lease,error)`（钉住 `*sql.Conn`、FNV 双 int32 key、unlock 失败走 `Raw`+`driver.ErrBadConn` 丢连接） | 200～300 | 否（只依赖 stdlib `database/sql` + 已发布 cluster 契约） |
| F-18 | `builtin/health` `Tracker` 后台任务新鲜度追踪 | I-04 | `github.com/deeplooplabs/igniti/contrib/builtin`（子包 `contrib/builtin/health`） | P1 | `contrib/builtin/v0.2.2`（与 F-19 共用 tag） | 新增 `NewTracker(opts ...TrackerOption)`（支持 `WithClock` 用同模块 `builtin/clock`）、`Beat`/`LastBeat`/`Register(h *igniti.Health, maxAge)`（首 Beat 前按创建时刻宽限） | 60～80 | 否（零 goroutine、纯时间戳） |
| F-19 | `builtin/ordered` `Group` ctx 取消与提前失败死锁修复 | I-05 | `github.com/deeplooplabs/igniti/contrib/builtin`（子包 `contrib/builtin/ordered`） | P2 | `contrib/builtin/v0.2.2`（与 F-18 共用 tag） | 内部改 `runCtx` + `cancel`：`collect` 响应 `ctx.Done()`，子 unit 提前失败先 cancel 再收集，不改 `New`/`NewWithBudgets` 公开签名 | 0（防死锁） | 否（纯 bug 修复） |
| F-20 | `contrib/pgnotify`（PG LISTEN/NOTIFY 重连补偿与溢出重同步） | D-01 | `github.com/deeplooplabs/igniti/contrib/pgnotify`（新独立 module，`go.mod` 依赖外部已发布 `bun v1.3.0`/`pgdriver v1.3.0`，不依赖任何本地未发布 contrib） | P1 | `contrib/pgnotify/v0.1.0` | `New(db *bun.DB, cfg Config)`（非 `sql.Conn`）、`Run(ctx)`/`C()`/`Close()`（幂等）、`Resync(ctx, reason) error` 同步重试，内部包低层 `ReceiveTimeout` 而非 `Conn.Raw` | 150～220 | 否（独立 PG 集成模块，不进 core/builtin） |

### 3.2 关键提案接口与契约要点（实施直接照此写）

#### F-01 `MethodSpec.metadata`（P0，grpcapi + genproto）
- `policy.proto` `MethodSpec` 新增 `map<string, string> metadata = 9;`（当前最大字段号为 8 `stream_auth`）。驳回 `ToolSpec`（field 9 撞车已解决）。
- 透传链路：`protopolicy` 构建时拷贝 `Metadata` → `policy.Operation` 增加 `Metadata map[string]string` → `ManifestOperation` 增加 `metadata`（`json:"metadata,omitempty"`）→ `surface.Operation` 透传，供 OpenAPI `SecurityMapper`/自发现读取（例如 Torchwood 写入 `metadata: {"authz_mode": "branch"}` 标记 `StartChallenge`）。
- 框架本身**不解释** metadata 键的业务含义，因此零耦合业务。

#### F-02 `policy` 显式 DNF 代数（P1）
- `policy` 包新增纯函数：`Union(policies ...Policy) Policy`、`Intersect(a, b Policy) Policy`、`Normalize(p Policy, opts ...NormalizeOption) Policy`。
- `Normalize` 负责：笛卡尔展开为 DNF `any_of`、组内去重与排序、吸收被更宽 `Alternative` 包含的子集组、应用 `Forbid` 约束、超出 **256 组**上限时报错拒绝（防策略树指数爆炸）。
- 修正 `policy.proto` 中容易让人误以为跨层 AND 的注释文案（明确写“组间恒 OR”），并在 `policy.Build` 中拒绝 `inherit_default: true` 与方法 `policy.anonymous: true` 同时设置。既有 `andPolicy` 的 OR 拼接行为保持不变（已发布契约）。

#### F-03 ExtraRoute 规则闭环（P0）
- 导出 `policy.ValidateRules(...)`；`server.New` 在 `WithOperations` 并入用户 `ExtraRoute` 之后、装配框架健康路由之前执行 `cfg.PolicyOptions.Rules` 校验（当前 `Build` 里的 `Rules` 扫不到晚并入的 ExtraRoute）。
- `ExtraRoute` 增加 `Metadata map[string]string` 与 `Middleware []func(http.Handler) http.Handler` 字段（供本仓裸 HTTP 路由携带统一鉴权/限流/超时策略）。
- `guard.AssertRouteTable` 增加 `KindHTTP` 反向完整性选项：凡标记为 HTTP 暴露的策略 `Operation` 必须有对应路由，且 Torchwood 自报的 15 条裸 HTTP 路由必须在 `policy.Set` 中有对应 `KindHTTP` Operation（防策略漂移）。

#### F-10 `openapi` 保真与 `SecurityMapper`（P1，是 §6.2 OpenAPI 单管线的前提）
`grpcapi/openapi` v0.6.0 现状经 C 逐行核实有 8 处缺口，F-10 一次性补齐：
1. `SecurityScheme` 补 `Name`、`In`（支持 `apiKey` 在 header `X-API-Key` 或 cookie）；
2. `BuildOptions` + `BuildWithOptions`（旧 `Build` 委托新函数，默认行为不变）：
   - `UseProtoNames`（Torchwood 传 `true`，与网关 `UseProtoNames: true` 输出 snake_case 严格对齐）；
   - `Int64AsString`（int64 输出 `type: string` 防 JS 精度丢失）；
   - **排除 synthetic proto3 `optional`** 的真实 `oneOf` + `Discriminator`（`XRequirements` 记录每组约束，映射带 `GroupIndex`）；
3. `SecurityMapper` SPI（`func(op Operation) []map[string][]string` 或等价签名）：把 `Policy` 的 DNF `any_of` 组展开为 OpenAPI 标准 **OR-of-Security-Requirements**（每个内层对象代表一个 AND 组合，如 `bearerAuth + projectApiKey` 或单独 `cookieAuth`），`anonymous:true` 的分支额外展开一个 `{}` 空安全项，确保 `any_of` 的 OR 不被拍平丢组。
- OpenAPI 版本固定 **OAS 3.0.3**（兼容现有 OpenAPI 工具链与 TS 类型消费，避免直接跳 3.1 带来的 JSON Schema 方言差异）。

#### F-12 / F-13 代码生成器最终形态（收敛为 2 个插件）
- **`protoc-gen-grpcapi`（增强现有插件，不新建 `-catalog`、不建 `-go` SDK 插件）**：保持零参数默认行为完全不变，新增可选参数：
  - `aggregate` / `module`：生成聚合 `Impls` struct 与各 gRPC/gateway 注册的统一入口，消除 `grpc.go`/`grpc_gateway.go`/SDK 根对象 4 份手写服务清单和 `Services().Get(0)` 漏服务隐患；
  - 描述符文件列表常量生成（供 `protopolicy` 加载）；
  - `scope_file` / `scope_package` / `scope_key_template` / `scope_json_file`：静态 AST 解析 `policy` option 中的 `scope` values（**不在插件进程内跑 `policy.Build`**，避免插件依赖运行时鉴权栈），生成 Go scope 常量与 JSON 词表，彻底删除 `sdk/go` `scopes.go` 手写常量和正则源码测试；
  - 可选 `clients_file`：生成一个仅持有 `apiv1` gRPC clients 的聚合 `Clients` struct（Go SDK 直接嵌入它，无需逐方法 wrapper）。
- **`protoc-gen-grpcapi-ts`（新建，A/C 一致确认）**：生成 `types_gen.ts`（`snake_case` wire 字段、`int64`→`string`、单键 `oneof` 判别联合、排除 proto3 optional 合成 oneof）与 `services_gen.ts`（每个 service 一个 class，方法体只调注入的 `Transport` 接口）。
  - **护栏**：遇到非标准 `HttpRule`（`body: "*"` 之外的复杂映射、多参数段自定义模板冲突等）**显式报错拒绝生成**，绝不猜转换规则；
  - 不包含 token 写入、跳转、storage 等副作用（留在手写薄 helper）；
  - 路径参数一律 `encodeURIComponent`；
  - 与 `protoc-gen-grpcapi` 共用 `internal/codegen` 里纯函数级的 `HttpRule` 解析与命名辅助。

#### F-16 / F-17 / F-18 / F-20（igniti contrib 四块拼图）的关键实现细节
- **周期调度唯一骨架是 `contrib/schedule`**：明确**驳回** D-04（不把 Torchwood `Periodic` 搬进 `builtin`）。
  - Torchwood 16 个周期任务全部改用 `contrib/schedule`：`WithTaskTimeout`（单轮硬超时预算 ≤25s，杜绝 10 分钟 `WithoutCancel`）、`WithExclusive()` 仅防**单进程内**重入（注意它是 `TaskOption` 不是 `Option`）；
  - 跨实例互斥用 **`WithLock(schedule.Locker)`**（细粒度 per-job 锁，满足 `schedule.Locker` 接口）由 `contrib/pglock` 的 `NewLocker` 提供；
  - F-16 给 `schedule` 加 `WithObserver(ObserverFunc)`（7 种 Outcome 覆盖成功/失败/panic/overlap 跳过/锁占用跳过等，observer 自身 panic 被隔离不影响调度）与 `WithInitialDelay`（`TaskOption`，与 `WithImmediate` 互斥）——没有它，当前 `schedule.execute` 内部吞掉的 panic 和跳过原因无法变成 Prometheus 指标。
- **PG advisory lock 唯一实现包 `contrib/pglock`（F-17，合并 I-03 + D-02）**：独立新 module，`go.mod` 仅跨 contrib require 已发布的 `contrib/cluster v0.1.0`（零未发布内部依赖）。`NewLocker` 返回满足 `schedule.Locker` 的对象；`NewElector` 返回满足 `cluster.Elector` 的对象（配 `cluster.Singleton` 用于全局唯一任期循环）。
  - **致命细节**：锁必须钉在独占的 `*sql.Conn` 上（session 级 `pg_advisory_lock`，不能裸用连接池 `db.Exec` 否则锁随机落在一根连接上、解锁又落在另一根上）；`Unlock` 若失败，必须通过 `conn.Raw(func(dc any) error { return driver.ErrBadConn })` 让 `database/sql` **直接丢弃底层物理连接**，绝不走普通 `conn.Close()` 把仍持锁的连接归还连接池。
- **后台任务心跳 `health.Tracker`（F-18，进 `contrib/builtin/health`，发 `builtin/v0.2.2`）**：纯时间戳、零 goroutine（可注入同模块 `clock.Fake` 测试）。各周期任务和 fanout 循环执行后 `Beat(taskName)`，`Tracker.Register(health, maxAge)` 注册新鲜度检查；首 Beat 前以创建时刻为基准宽限。**只挂到 worker 诊断/readiness 健康项，不挂进程 liveness**（防任务卡死引发 K8s 反复重启风暴）；且与前台 `apiHealth` 隔离（防后台 rollup 延迟把前台 API 拖成 503）。
- **`contrib/pgnotify`（F-20，独立新 module）**：封装 PG `LISTEN/NOTIFY` 的断线重连、漏通知补偿和慢消费溢出重同步。
  - **实现硬约束**：不能收 `*sql.Conn` 后用 `Conn.Raw` 读 NOTIFY（`pgdriver` 未导出异步通知读取方法，直接读流会报协议错误），而是收 `*bun.DB` 在内部专用独占连接上调 `pgdriver` 低层 `ReceiveTimeout`；
  - 必须先 `LISTEN` 再回调 `Resync(ctx, reason) error`（`reason` 区分首连/断线重连/溢出，回调内部带超时重试，返回 error 触发退避重连）；事件通过 `C()` channel 输出，`Run(ctx)`/`Close()` 幂等；同时保留上层低频 ticker 兜底防极端丢通知。
  - 若 `F-20` 尚未就绪，Torchwood 本仓 `RealtimeTailer` 可先用 `pgdriver` 直连连接封装同等 LISTEN+重连逻辑，接口保持不变。

### 3.3 版本发布顺序铁律（防“本地 workspace 能编、发出去拉不到”）

1. **grpcapi 与 genproto 模块关系**：`grpcapi/genproto` 是**独立 Go module**，被 `grpcapi` 根模块 `require`（方向：`grpcapi` → `genproto`）。
2. **F-01 改了 `policy.proto` 的发布顺序（严格按序）**：
   - **Commit A（在 `grpcapi` 仓）**：修改 `proto/grpcapi/v1/policy.proto` + 重新生成 `genproto/` 下代码并更新 `genproto/CHANGELOG` → 推 tag **`genproto/v0.6.0`** + 执行 **`buf push`** 更新 BSR。
   - **Commit B**：`grpcapi` 根 `go.mod` 把 `genproto` require 抬到 **`v0.6.0`**，连同 `policy`/`protopolicy`/`server`/`guard`/`openapi` 等根模块改动一起合并 → 推 tag **`grpcapi v0.7.0`**（F-03/F-04~F-15 同属根模块代码均随 `v0.7.0` 发布；`cmd/protoc-gen-grpcapi*` 也从 `v0.7.0` tag 源码构建）。
   - **验证方式**：`GOWORK=off` **并不会忽略 `go.mod` 里的 `replace`**！必须在临时副本中先执行 `go mod edit -dropreplace=...` 清除所有本地 `replace` 后，再跑 `GOWORK=off go build ./... && go test ./...`，模拟公网 proxy 真实解析。
3. **igniti contrib tag 批次（全部做到零未发布内部依赖）**：
   - `contrib/builtin`：发 **`contrib/builtin/v0.2.2`**（含 F-18 `health.Tracker` 与 F-19 `ordered` 修复；只依赖同模块已发布的 `builtin/clock`，`clock` 随 `builtin` 同 tag）。
   - `contrib/schedule`：发 **`contrib/schedule/v0.2.0`**（F-16，把 `builtin` require 对齐到已发布的 `v0.2.1` 或 `v0.2.2`，引入 `robfig/cron/v3 v3.0.1` 纯 Go 依赖）。
   - `contrib/pglock`（新 module）：发 **`contrib/pglock/v0.1.0`**（F-17，仅 require 已发布 `contrib/cluster v0.1.0`，无未发布依赖）。
   - `contrib/pgnotify`（新 module）：发 **`contrib/pgnotify/v0.1.0`**（F-20，仅 require 外部已发布的 `bun v1.3.0`/`pgdriver v1.3.0`，不依赖本地未发布 contrib）。
   - **不改代码的包一律不升版**：igniti core 保持 `v0.2.0`、`contrib/grpc` 保持 `v0.1.0`、`contrib/cluster` 保持 `v0.1.0`、`contrib/config` 保持 `v0.2.0`。
   - **补跑被脚本跳过的检查**：A 核实 `igniti/scripts/test.sh:78` 对“含内部 require 的模块”会跳过 `GOWORK=off` 测试——新 tag 发布前必须对每个新 module 手工在临时 dropreplace 副本里补跑 `GOWORK=off go build ./... && go test ./...`，公网 `proxy.golang.org` 可解析后再在 Torchwood 升 require。
   - 本地联调期只用临时 `go.work` 或 `go mod edit -replace`，合并主干前清理所有 `replace`。

### 3.4 未进框架的 15 个原提案归宿（11 个驳回/自做编号 + 4 个被合并掉的子项说明）

下表列出未以独立提案形式进入 F 表的 11 个原编号（其余 **24 个**原编号已全部映射到 F-01~F-20 的“合并自”列，合计 **35 个原编号 100% 闭环**）：

| 原提案编号 | 归宿 | 原因与落点 |
|---|---|---|
| G-03 | **本仓自实现** | `RequirementKind` 自定义本仓 owner 归属 Kind（~70 行） |
| I-01 | **本仓自实现** | `WatchUnit` 已收任意 decode 闭包；本仓写 `protoreflect`→`map`→严格 `protojson` 桥 |
| S-01 | **部分本仓 + proto 驳回** | 不加 `Alternative.anonymous`/`branch_policy`；本仓 `branchauthz.Decider`（~70 行）实现 `StartChallenge` |
| S-04 | **驳回** | 库 `authn.Interceptor` 已有等价 `InvalidCredentialByKind` 逻辑；本仓走 R-6 迁移或 3 行修 `servePublic` |
| S-06 | **驳回** | 框架明言“不重造路由匹配”；本仓裸 HTTP 路由在注册处直接包 `authz.HTTPMiddleware`（固定 `op`） |
| S-07 | **驳回（本仓自做）** | 框架 `DESIGN.md` 否决 Phase/第二入口；本仓 `run()` 内 `preflight(ctx)` 普通函数 + 后绑 `net.Listen` |
| D-03 | **本仓自实现** | 迁移模板属项目主权；本仓 `projectschema.Apply` 瘦身为 ~90 行单事务基线执行器 |
| D-04 | **驳回** | 不与 `contrib/schedule` 造第二套周期骨架；删 `Periodic` 改用 `contrib/schedule`（F-16/F-17） |
| T-05 | **驳回** | `apiv1` gRPC stub 本身已是强类型方法层（`sdk/go` 底层走 9060 gRPC），无需再生成包装层 |
| T-07 | **驳回** | 直接复用现有 `guard.RenderMatrix` + `policy.Format` |
| T-08 | **本仓自实现** | 框架内无 `TimeoutHandler`；本仓在网关外层按精确正则豁免缓冲型 `TimeoutHandler` |

> 补充说明：G-02 的 ExtraRoute 子项并入 F-03，G-08 与 T-02 合并为 F-10，I-03 与 D-02 合并为 F-17，T-01/G-09/T-06 合并为 F-12（其中 T-06 的 `ToolSpec` 与“插件内跑 `policy.Build`”子项驳回），S-02 只采纳 Obligations 进 ctx 部分（`fieldguard` 字段白名单留本仓声明式实现，见 §4.1.4），S-05 改为不改旧 `Key` 签名的追加式 `Buckets`（F-15，P2）。

### 3.5 直接复用框架现有能力（不需要等框架发新版就能做）

| 框架现成能力 | Torchwood 当前重复实现 | 替换动作与净收益 |
|---|---|---|
| `guard.RenderMatrix`（`guard/matrix.go:33`） | `cmd/server/internal/runtime/authz_matrix_doc.go` 手写矩阵拼接和硬编码已删除的 `authz.proto`/`method_auth` 头注释 | 改调 `guard.RenderMatrix` + `policy.Format`，头注释由参数传入，净减 ~80~110 行并根除过时文档头 |
| `protoc-gen-grpcapi`（现有 129 行，生成 `server.Registration`） | `grpc.go`（`apiRegistrations`/`authzFileDescriptors`）与 `grpc_gateway.go`（`registerClient`）两份手写服务注册清单 | 先在 `buf.gen.yaml` 接入本地 `go run .../cmd/protoc-gen-grpcapi` 生成注册（不等 v0.7.0 也能先消重）；后续升级 F-12 的 `aggregate` 进一步合并 SDK `Clients` 聚合 |
| `authz.HTTPMiddleware` + `authz.NewRequirementDecider` | `serverhttp/auth.go` 的 `httpAuth` 镜像（只查 API key scope、不跑完整策略树、按旧 RPC 名硬编码查 scope） | 将 15 条裸 HTTP 路由声明为固定 `KindHTTP` `Operation` 合入同一 `policy.Set`，注册处直接包 `authz.HTTPMiddleware`（配合 F-03 `KindHTTP` 守卫保证无遗漏） |
| `gateway.ErrorEncoderFunc` / `WriteError` | `runtime/errors.go` 用已弃用垫片（带 `nolint`）+ `file_handler.go:910` 私有 `httpError` | 统一接 `gateway` 错误编码器，删掉私有 `httpError`（同时修 BUG-01 的 500 泄露） |
| `authn` 包（`authn.Interceptor`、`InvalidCredentialByKind`、`IsAnonymous`） | `internal/api/interceptor/jwt.go`/`jwt_stream.go` 自写 70% 认证外壳和 `servePublic` 特例 | 自定义 `DualExtractor`（包装现有凭证解析）+ 自定义 `Validator`/`Authenticator` 适配 Torchwood 用户/项目状态检查，迁到库 `authn`；F-04 落地后再接 `ContextEnricher` 完成全部替换（合计净减约 400 行） |
| `policy.Rule`/`RuleFunc` 放进 `policy.Options.Rules`（构建期规则校验）与 `policy.Set` 的 `Operation.Policy` IR | `internal/domain/auth` 的 `View()` 五档反推、`TreeSpec.Expand`/`NewSet`（生产零调用纯测试旁路）、`ClassifyTier` | 直接消费 `Operation.Policy` IR；构建期策略合法性检查写 `Rules`；运行时属主归属用自定义 `RequirementKind`（约 70 行，本仓 G-03），删 `View()` 后净减 **~350~480 行** |
| `policy.Set` + `surface` 路由/方法元数据 | `internal/api/serverhttp/wellknown.go` 手写 29 条 `/v1/server/...` URL（只覆盖 databases 一个域） | 从 `policy.Set` + `surface` 自动生成全部 24 Service 的 scope 目录与端点索引，删手写硬编码表 |
| **`igniti/contrib/grpc@v0.1.0`**（公网 proxy 已可解析） | `GRPCAPIService` 自写 grpc.Server 包装与后台轮询 | 参考 A/C 的 `apiUnit` 复合封装，内部传输层用 `ignitigrpc` 的 Unit 或薄包 `GRPCServer()`；drain 时用 `MarkDraining` 立即置 `NOT_SERVING` |
| **`igniti/contrib/builtin@v0.2.1`**（当前 go.mod 已锁此版！无需升级即可用） | 自写 `RunnerService` 包装、自写 health handler、测试手工 sleep 计时 | 直接用 `builtin` 的 `clock.Fake` 写时间相关单测（免 sleep）、`health.LivenessHandler`/`ReadinessHandler` 挂载标准健康端点；`RunnerService` 可直接用 `igniti.UnitFunc` 替代 |
| `igniti` 根包 `UnitFunc` / `Closer` / `WithDrain` | `bootkit/runner.go`、手写 goroutine 管理 | 用 `igniti.UnitFunc` 包装一次性/后台函数 Unit，`WithDrain` 统一挂 drain 回调，`closer.go` 的 LIFO 清理接管 DB/Redis/`ClientConn` 关闭 |

**明确不换的库包**：`grpcapi` 的 `ratelimit`/`audit`/`usage`（内存/slog 参考实现，Torchwood 用 Redis 限流与 DB 审计）、`authn/session`/`apikey`/`jwt`/`ticket`（数据模型与 Torchwood 会话/项目状态语义不符，仅借其接口适配）、`bridge.WS`/`bridge.Upload`（信封协议与 Torchwood WS/分片上传协议不符）。`igniti` 的 `registry-redis` 最新 tag 为 `v0.2.0`（会把 `go-redis` 从 v9.17.3 顶到 v9.22.0，且**不是选主器**），本项目选主用 `pglock`，**不引入** `registry-redis`。

---

## 4. API 契约终版（`torchwood.api.v1`：24 Service / 183 RPC）

### 4.1 从原稿 175 到终版 183 的全部变化

#### 4.1.1 8 项拆回明细（每项净增 +1，共 +8）

以下 8 项均因**信任根不同（凭证类型/权限层级本质互斥）或业务语义根本不同**而拆回。保留侧与新拆出侧的 `policy` 均与源 proto 逐字一致（或等于 2 源 DNF 并集）：

| # | 原合并目标 | 保留 RPC（HTTP + 精确策略） | 拆出新 RPC（归属 Service / HTTP + 精确策略） | 拆回硬理由与字段契约 |
|---|---|---|---|---|
| 1 | `Admins.UpdateAdmin` | `AdminsService.UpdateAdmin` `PATCH /v1/console/admins/{id}`；`permission(owner)` | `AdminsService.UpdateCurrentAdmin` `PUT /v1/console/profile`；`permission(console)` | 改他人 `role/password`（owner 专属）与本人改 `timezone`/`current_password`/`new_password` 是不同信任根。请求 `UpdateCurrentAdminRequest`（源字段 `timezone,current_password,new_password`）→ `Admin`。**不选 `/admins/me`**：会被 `PATCH /admins/{id}` 参数段在特定注册顺序下吞掉 |
| 2 | `Auth.CompleteChallenge` | `AuthService.CompleteChallenge` `POST /v1/auth/challenges:complete`；`anonymous` | `AuthService.LinkOAuthIdentity` `POST /v1/auth/oauth2/{provider}/link/token`；`principal_kind(user)` | 前 3 个分支是 `secret` 自证（真匿名），`oauth_link` 是已登录用户给自己的账号绑定第三方身份（必须 `principal_kind(user)` + OAuth state/nonce cookie 归属）。新侧返回 `Account`（源 `CreateOAuth2LinkTokenSession` 返回 `Account`） |
| 3 | `Auth.VerifyToken` | `AuthService.VerifyToken` `POST /v1/auth/tokens:verify`；`admin` OR `scope(users:read)` | `APIKeysService.WhoAmI` `GET /v1/api-keys:whoami`；`anonymous`（源 `APIKeysService.WhoAmI` 逐字一致） | 若合并成 anonymous，`RequireServerPrincipal` 检查失效后无 `users:read` scope 的 API Key 可越权内省任意 token。`WhoAmI` 放回源所属 `APIKeysService`（保持源消息 `WhoAmIRequest`/`WhoAmIResponse` 与 SDK 映射习惯），外层 `anonymous` 由 handler 内既有 `SelfDescribe` 强制校验 `CredentialTypeAPIKey`（非 API Key 返 401）。`:whoami` 带 verb 不落在 `{id}` 段上，实测不会被 `GET /v1/api-keys/{id}` 吞噬 |
| 4 | `Functions.InvokeFunction` | `FunctionsService.InvokeFunction` `POST /v1/functions/{function_id}:invoke`；`principal_kind(user)`（走源 `ClientInvoke`：配额/`client_callable`/32KB 限制，返回源 client 响应） | `FunctionsService.ExecuteFunction` `POST /v1/functions/{function_id}:execute`；`admin_role(admin,owner)` OR `scope(functions:write)`（走源 server `Invoke` 用例） | 用户端函数调用与管理端服务间调用是两条独立用例，返回结构也不同。新侧请求 `{function_id, data, async}` → **`Invocation`**。**严禁**原稿臆造的 `user_id` 模拟他人字段 |
| 5 | `Groups.UpdateMembership` | `GroupsService.UpdateMembership` `PATCH /v1/groups/{group_id}/memberships/{membership_id}`；`admin_role(member,admin,owner)` OR `scope(groups:write)`（**只收 `roles`**） | `GroupsService.UpdateMembershipStatus` `PATCH /v1/groups/{group_id}/memberships/{membership_id}/status`；`principal_kind(user)` OR `admin_role(member,admin,owner)` OR `scope(groups:write)`（**3 组** DNF 并集） | 改成员 `roles` 只允许管理面（防用户自提权），改 `status`（邀请接受/拒绝）允许成员本人。`UpdateMembershipStatus` 收到 roles 字段不存在于请求；其 handler 按 `principal_kind(user)` lane 路由到 client 接受/拒绝用例，其余走 server 用例（并补源 server status switch 缺失的 `default → InvalidArgument`，防静默 200） |
| 6 | `Projects.UpdateProject` | `ProjectsService.UpdateProject` `PATCH /v1/projects/{id}`；`admin_role(member,admin,owner)` OR `scope(projects:write)`（含 `member`） | `ProjectsService.UpdateOAuthRedirectAllowlist` `PUT /v1/projects/{project_id}/oauth-redirect-allowlist`；`permission(owner,admin)` | OAuth 回调白名单决定 OAuth code 跳去哪，若合并进 `UpdateProject`（含 `member` 角色 + `projects:write` scope）等于让项目 `member` 或持普通 scope 者篡改 OAuth 回调劫持 code。新侧字段名是源真实字段 **`urls`**（不是 `redirect_allowlist`；空数组 = 清空），app 继续 `RequirePlatformPrincipal`；保留侧恢复源 4 字段 `id,name,description,registration_policy` |
| 7 | `Users.DeleteUser` | `UsersService.DeleteUser` `DELETE /v1/users/{id}`；`admin_role(member,admin,owner)` OR `scope(users:write)`（硬删） | `UsersService.DeleteAccount` `DELETE /v1/account`；`principal_kind(user)`（软删） | 源 `DeleteAccount` 是软删 + PII 清洗 + 清因子（保留孤儿数据），源 `DeleteUser` 是物理硬删 + analytics tombstone——完全不同的数据生命周期。`DeleteAccount` 从 Principal 取本人，无 ID 参数 |
| 8 | `Webhooks.ListDeliveries`（并入 `GetDelivery`） | `WebhooksService.ListDeliveries` `GET /v1/webhooks/{webhook_id}/deliveries`；`principal_kind(admin)` OR `scope(functions:read)`（仅分页列表，去掉 `delivery_id` 参数） | `WebhooksService.GetDelivery` `GET /v1/webhooks/{webhook_id}/deliveries/{delivery_id}`；同 policy | 否决“列表接口传 `delivery_id` 无匹配返回 404 / 或返回单条数组混合”：REST 列表空结果应 `200 []`，把 404 塞进 SDK helper 会导致裸 HTTP 与 SDK 行为分裂。独立 `GetDelivery` 原生返回 `WebhookDelivery`、双键（`webhook_id`+`delivery_id`+project）归属不匹配返回真 `NotFound` |

#### 4.1.2 不占 RPC 数的 3 条路径修正

| 目标 RPC | 原稿路径 | 终版路径 | 原因 |
|---|---|---|---|
| `DatabasesService.ExportCollectionSchema` | `GET /v1/databases/{database_id}/collections/{collection_id}:exportSchema` | **`GET /v1/databases/{database_id}/collections/{collection_id}/schema/export`** | **实测原路径有 29/50 概率被 `GetCollection` 抢走请求**：`:verb` 与 `{collection_id}` 在同一末段时，普通路由不剥 `:verb` 会把 `"beta:exportSchema"` 吞作参数值。只要保持同段 `:verb`（如改 `:export-schema`）仍会被吞；必须变成 **6 段路径**与 `GetCollection` 的 **5 段**长度不同，才彻底免疫 |
| `DocumentsService.BulkWriteDocuments` | `.../documents:bulkWrite` | `.../documents:bulk-write` | 自定义 verb 统一小写 kebab-case（新契约硬规范），段数与 `{document_id}` 详情路由不同无冲突 |
| `WebhooksService.RotateWebhookSecret` | `...:rotateSecret` | `...:rotate-secret` | 同上 kebab-case 规范 |

> **路由注册硬规则（写入 AGENTS.md 与测试）**：① 自定义 verb 只允许小写字母/数字/连字符；② 含自定义 verb 的 gRPC-gateway 路由**只注册在 `ServeMux` 上**，不要重复挂进把 `:` 解析为参数通配符的外部 chi 路由树；③ CI 的 `gateway_route_order_test.go` 必须调用真实 `httprule`/`runtime.Pattern` 在随机打乱注册顺序（≥50 次）下对所有路由生成实体 probe URL 断言 `ambiguous == 0`（`grpcapi/surface` 的字符串查重不够，需要向框架 F-03 的 `guard` 反馈这类探测能力或在本仓测试实现）。

#### 4.1.3 拆回后的分支策略终态（唯一剩余 `StartChallenge`）

8 项拆回后，原 5 个“混匿名与非匿名源”的目标收敛为：
- `VerifyToken`、`CompleteChallenge`：**不再需要任何分支 Decider**（前者纯非匿名 `any_of`，后者纯 `anonymous:true` 且 3 个分支全部凭 secret 自证）；
- `GetDocument`、`ListDocuments`：`anonymous` 是**文档公开读的真实语义**（未登录请求以 `GuestPrincipal` 进 RLS 判定），**不需要分支 Decider**——但必须完成 §4.3.2 的 `servePublic` 修复（携带有效凭证时不得以 Guest 跑 RLS，必须建完整 Principal 并绑定 `TenantContext`）；
- **`StartChallenge`：唯一使用本地 `branchDecider` 的方法**。设计定稿如下：
  - 外层 `method` policy = `anonymous: true`（让匿名分支能到达）。
  - 本仓 `internal/domain/auth/branchauthz` 定义唯一事实源 `branchPolicies map[string]*policy.Policy`：
    - 需登录分支（子策略 `require kind="principal_kind" values="user"` 或按源精确 policy）：`email_verify`（源 `CreateVerification`）、`oauth_link_authorize`（源 `CreateOAuth2LinkSession`），以及 **Q-04 选 B 时新增的 `email_change`**；
    - 匿名分支（子策略 `anonymous:true`）：`email_otp`、`phone_otp`、`magic_link`、`password_recovery`、`oauth_authorize`（含 `magic_link` 在已登录态下的行为与源 `CreateMagicURLSession` 对齐）。
  - 实现：约 **70 行** `Decider` 包装现有 `authz.RequirementDecider`——按请求 `purpose` `oneof` 分支名查 `branchPolicies` 得到子策略副本替换 `EvalContext.Operation.Policy` 后调底层 `Decide`（A 已核实 `RequirementDecider.Decide` 读 `req.Operation.Policy` 求值，源码可行）。`branchDecider` 仅在方法外层标记 `metadata: {"authz_mode": "branch"}` 时启用。
  - **防策略隐藏护栏（强制）**：① `policy.Build` 前遍历 `branchPolicies` 每个子策略调 `policy.ValidateWith`，并逐个断言其包含的 `kind` 在 `set.Registry()` 中 `Evaluate != nil`（补 `NewRequirementDecider` 只扫外层 policy 而漏检分支子策略 kind 的盲区）；② 启动测试断言“外层允许集 ⊇ 每个非匿名分支允许集”（`anonymous` 外层满足包含关系）；③ 输出 **7/8 分支 × 各主体类型的完整真值矩阵 golden 测试**；④ OpenAPI 输出由 F-10 `SecurityMapper` 读取 `branchPolicies` 展开 `x-authz-branches` 扩展与安全变体，`policy.Manifest` 记录外层 policy 并在 metadata 中附分支模式标记。绝不把子策略藏在私有 map 里导致 `guard`/OpenAPI 失明。

#### 4.1.4 字段级写白名单（合并接口防 Mass Assignment 的统一实现）

A 把 S-02 的 `fieldguard` 通用反射框架部分降级为本仓自实现（避免框架过早抽象），C/B 明确了落法：
- 每个需要区分“本人自助 lane”与“管理 lane”的合并 RPC（主要是 `Users.UpdateUser`、`Groups.UpdateMembership` 系列、`Groups` 响应投影、`Admins.UpdateAdmin` 等）在其 `laneSpec` 中静态声明：**允许更新的字段路径白名单 + 字段到源应用层 Command 的映射函数 + 响应投影函数**。
- 拦截/handler 入口在反序列化后**显式拒绝请求中出现白名单外的已设置字段**（不是静默忽略！返回 `InvalidArgument` 指明哪个字段不允许当前主体修改，例如普通用户传 `labels`、`status`、`email_verified` 直接 400/403）。
- 本仓用一个共享的反射小工具（~100 行，按字段名/`protobuf` descriptor 检查 `optional`/message presence 与 map/list 非空）实现白名单拒绝检查；未来若多项目复用，再凭本仓实证提炼给 grpcapi `guard/fieldguard`（届时另提提案，不占 v0.7.0）。

### 4.2 183 个目标 RPC 全量终表

**阅读图例（compact policy 与 `method_spec` 一一对应）**：
- `anonymous` = `policy { anonymous: true }`；`name`（无 values 的 kind 名，如 `authenticated`）= `require { kind: "<name>" }`；
- `kind(v1, v2)` = `require { kind: "kind" values: "v1" values: "v2" match: MATCH_ANY }`（默认集合匹配为 `MATCH_ANY`；若标 `[ALL]` 则 `match: MATCH_ALL`）；
- `A & B` = 同一 AND 组内的两个条件；`X OR Y` = 不同的 `any_of` 备选组（**组间 OR，组内 AND**）；带括号 `(...)` 表示多条件组成的一个 AND 组。
- **每一行对应的完整、可直接粘贴进 `option (grpcapi.v1.method)` 的 `method_spec_text` 均存放于 [`api-v1-target-contract.json`](./api-v1-target-contract.json)**，183 项全部经真实 `prototext.Unmarshal` + `policy.ValidateWith` 验证通过，禁止手写改动。`RuntimeVariablesService` 所有 scope 均已全称化为 `runtime_variables:read` / `runtime_variables:write`。

#### 1. `AuthService`（13 RPC）— `proto/api/v1/auth.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 1 | `SignUp` | `POST /v1/auth/sign-up` | `anonymous` | User + TokenBundle（吸收注册策略/邀请码） | client.Account.SignUp | 单源路径/字段平移 |
| 2 | `CreateSession` | `POST /v1/auth/sessions` | `anonymous` | oneof grant（7 分支）: password / otp / oauth / magic_link / wechat / anonymous / mfa → CreateSessionResponse{user, tokens, mfa_required, challenge_token, factors}（完整保留 MFA 二步中间态） | client.Account.SignIn<br>client.Account.CreateEmailOTPSession<br>client.Account.CreatePhoneOTPSession<br>client.Account.CreateOAuth2TokenSession<br>client.Account.UpdateMagicURLSession<br>client.Account.CreateWeChatMiniProgramSession<br>client.Account.CreateAnonymousSession<br>client.Account.CreateMFASession | 8 个源 RPC 合一为 CreateSession 登录消费入口（OAuth 跳转发起移至 StartChallenge） |
| 3 | `RefreshToken` | `POST /v1/auth/token:refresh` | `anonymous` | {refresh_token} → TokenBundle | client.Account.RefreshToken | 单源路径/字段平移 |
| 4 | `SignOut` | `POST /v1/auth/sign-out` | `principal_kind(user)` | 注销当前会话（可带 session_id） → Empty | client.Account.SignOut | 单源路径/字段平移 |
| 5 | `VerifyToken` | `POST /v1/auth/tokens:verify` | `principal_kind(admin) OR scope(users:read)` | {token?}：传 token 校验外部令牌；不传则自省当前凭证（替代 WhoAmI） → PrincipalInfo | server.Auth.VerifyToken | 保留侧（拆回后）— server.Auth.VerifyToken (token required -> VerifyTokenResponse) |
| 6 | `StartChallenge` | `POST /v1/auth/challenges` | `anonymous` | oneof purpose（7 分支）: email_otp / phone_otp / magic_link / email_verify / password_recovery / oauth_authorize / oauth_link_authorize → StartChallengeResponse{challenge_id?, expire_at?, redirect_url?, user_id?} | client.Account.CreateEmailOTP<br>client.Account.CreatePhoneOTP<br>client.Account.CreateMagicURLSession<br>client.Account.CreateVerification<br>client.Account.CreateRecovery<br>client.Account.CreateOAuth2Session<br>client.Account.CreateOAuth2LinkSession | 7 个发起类源 RPC 合一（含两个返回 redirect_url 的 OAuth 发起）；短期凭证继续存 Redis（TTL） |
| 7 | `CompleteChallenge` | `POST /v1/auth/challenges:complete` | `anonymous` | oneof payload（4 分支）: email_verify{user_id,secret} / password_reset{user_id,secret,password} / email_change_confirm{user_id,secret} / oauth_link{provider,code,state} → CompleteChallengeResponse{user?}（除 password_reset 外返回 | client.Account.UpdateVerification<br>client.Account.UpdateRecovery<br>client.Account.ConfirmEmailChange | 保留侧（拆回后）— client.Account.UpdateVerification; client.Account.UpdateRecovery; client.Account.ConfirmEmailChange |
| 8 | `LinkOAuthIdentity` | `POST /v1/auth/oauth2/{provider}/link/token` | `principal_kind(user)` | CreateOAuth2LinkTokenSessionRequest → Account | client.Account.CreateOAuth2LinkTokenSession | 从原合并目标 `AuthService.CompleteChallenge` 拆回独立（见 §4.1） |
| 9 | `CreateJWT` | `POST /v1/auth/jwt` | `principal_kind(user)` | 用当前会话签发短期一次性 JWT → {jwt, expires_at?} | client.Account.CreateJWT | 单源路径/字段平移 |
| 10 | `ListFactors` | `GET /v1/auth/factors` | `principal_kind(user)` | 当前用户 MFA 因子列表 → {factors[]} | client.Account.ListFactors | 单源路径/字段平移 |
| 11 | `CreateFactor` | `POST /v1/auth/factors` | `principal_kind(user)` | {type: TOTP} → 待激活因子与 otpauth URI | client.Account.CreateTOTPFactor | 更名自 CreateTOTPFactor，请求泛化 type 字段（当前仍只支持 TOTP） |
| 12 | `VerifyFactor` | `POST /v1/auth/factors/{factor_id}:verify` | `principal_kind(user)` | {factor_id, code} → 激活后的 Factor | client.Account.VerifyTOTPFactor | 单源路径/字段平移 |
| 13 | `DeleteFactor` | `DELETE /v1/auth/factors/{factor_id}` | `principal_kind(user)` | {factor_id} → Empty | client.Account.DeleteFactor | 单源路径/字段平移 |

#### 2. `UsersService`（11 RPC）— `proto/api/v1/users.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 14 | `CreateUser` | `POST /v1/users` | `admin_role(member, admin, owner) OR scope(users:write)` | 管理员建用户（email/password/name/labels/prefs） → User | server.Users.CreateUser | 单源路径/字段平移 |
| 15 | `ListUsers` | `GET /v1/users` | `principal_kind(admin) OR scope(users:read)` | ListRequest + 可选强类型过滤（status/email 等） → ListUsersResponse | server.Users.ListUsers | 单源路径/字段平移 |
| 16 | `GetUser` | `GET /v1/users/{id}` | `principal_kind(user) OR principal_kind(admin) OR scope(users:read)` | id（支持 "me"，字段沿用源 id）→ User（含 prefs/labels） | server.Users.GetUser<br>client.Account.Me<br>client.Account.GetPrefs | GetPrefs 由 User.prefs 字段承接 |
| 17 | `UpdateUser` | `PATCH /v1/users/{id}` | `principal_kind(user) OR admin_role(member, admin, owner) OR scope(users:write)` | id（支持 "me"，字段沿用源 id）+ optional name/status/email/avatar/labels/prefs（统一 Patch 语义） → User | server.Users.UpdateUser<br>client.Account.UpdateAccount<br>client.Account.UpdatePrefs | 多源合并（3→1） |
| 18 | `DeleteUser` | `DELETE /v1/users/{id}` | `admin_role(member, admin, owner) OR scope(users:write)` | 删除用户（注销/管理删除） → Empty | server.Users.DeleteUser | 保留侧（拆回后）— server.Users.DeleteUser (hard delete + analytics tombstone) |
| 19 | `DeleteAccount` | `DELETE /v1/account` | `principal_kind(user)` | DeleteAccountRequest → Empty | client.Account.DeleteAccount | 从原合并目标 `UsersService.DeleteUser` 拆回独立（见 §4.1） |
| 20 | `UpdateUserPassword` | `PUT /v1/users/{id}/password` | `admin_role(member, admin, owner) OR scope(users:write)` | {old_password?（本人改必填，管理员改免填）, new_password} → Empty | server.Users.UpdateUserPassword | 单源路径/字段平移 |
| 21 | `ListSessions` | `GET /v1/users/{id}/sessions` | `principal_kind(user) OR principal_kind(admin) OR scope(users:read)` | id（支持 "me"，字段沿用源 id）分页 → ListSessionsResponse | server.Users.ListUserSessions<br>client.Account.ListSessions | 多源合并（2→1） |
| 22 | `DeleteSessions` | `POST /v1/users/{id}/sessions:delete` | `principal_kind(user) OR admin_role(member, admin, owner) OR scope(users:write)` | {session_ids[] \| all: bool, except_current?: bool} → {deleted_count} | client.Account.DeleteSession<br>client.Account.DeleteSessions<br>server.Users.DeleteUserSession | 三个删除会话入口合一；用 POST :delete 避免 DELETE 携带复杂 body 的网关兼容问题 |
| 23 | `CreateUserToken` | `POST /v1/users/{id}/tokens` | `admin_role(member, admin, owner) OR scope(users:write)` | 模拟登录/签发指定用户 token → TokenBundle | server.Users.CreateUserToken | 单源路径/字段平移 |
| 24 | `ListUserLogs` | `GET /v1/users/{id}/logs` | `principal_kind(user)` | id（新声明目标字段，支持 "me"）+ 分页 → ListLogsResponse | client.Account.ListLogs | 单源路径/字段平移 |

#### 3. `ConsoleAuthService`（5 RPC）— `proto/api/v1/console_auth.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 25 | `SignIn` | `POST /v1/console/auth/sign-in` | `anonymous` | 管理员邮箱密码登录，写 HttpOnly cookie + refresh cookie（限 /v1/console/auth 路径） | console.ConsoleAuth.SignIn | 路径原样保留以维持 refresh cookie Path 安全边界 |
| 26 | `RefreshToken` | `POST /v1/console/auth/refresh` | `anonymous` | 用限路径 refresh cookie 轮换会话 | console.ConsoleAuth.RefreshToken | 路径原样保留以维持 refresh cookie Path 安全边界 |
| 27 | `SignOut` | `POST /v1/console/auth/sign-out` | `anonymous` | 注销当前 Console 会话并清 cookie | console.ConsoleAuth.SignOut | 路径原样保留以维持 refresh cookie Path 安全边界 |
| 28 | `GetSetupStatus` | `GET /v1/console/auth/setup-status` | `anonymous` | 查询平台是否已完成初始管理员设置 | console.ConsoleAuth.GetSetupStatus | 路径原样保留以维持 refresh cookie Path 安全边界 |
| 29 | `SignUp` | `POST /v1/console/auth/sign-up` | `anonymous` | 初始管理员设置注册（仅 setup 未完成时开放） | console.ConsoleAuth.SignUp | 路径原样保留以维持 refresh cookie Path 安全边界 |

#### 4. `AdminsService`（6 RPC）— `proto/api/v1/admins.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 30 | `ListAdmins` | `GET /v1/console/admins` | `permission(owner, admin)` | 管理员列表 | console.Admins.ListAdmins | 单源路径/字段平移 |
| 31 | `CreateAdmin` | `POST /v1/console/admins` | `permission(owner)` | 创建管理员 → Admin | console.Admins.CreateAdmin | 单源路径/字段平移 |
| 32 | `GetAdmin` | `GET /v1/console/admins/{id}` | `permission(console)` | id（新声明目标字段，支持 "me"，源 GetCurrentAdminRequest 为空消息） → Admin | console.Admins.GetCurrentAdmin | 不再单独注册 /admins/me 静态路由，由参数模板承接 |
| 33 | `UpdateAdmin` | `PATCH /v1/console/admins/{id}` | `permission(owner)` | id 支持 "me"（吸收 UpdateCurrentAdmin） + optional 字段 → Admin | console.Admins.UpdateAdmin | 保留侧（拆回后）— console.Admins.UpdateAdmin (role/password; id != me or app rejects self-role escalation) |
| 34 | `UpdateCurrentAdmin` | `PUT /v1/console/profile` | `permission(console)` | UpdateCurrentAdminRequest → Admin | console.Admins.UpdateCurrentAdmin | 从原合并目标 `AdminsService.UpdateAdmin` 拆回独立（见 §4.1） |
| 35 | `DeleteAdmin` | `DELETE /v1/console/admins/{id}` | `permission(owner)` | 删除管理员 → Empty | console.Admins.DeleteAdmin | 单源路径/字段平移 |

#### 5. `ProjectsService`（9 RPC）— `proto/api/v1/projects.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 36 | `CreateProject` | `POST /v1/projects` | `permission(owner, admin)` | CreateProjectRequest | server.Projects.CreateProject | 单源路径/字段平移 |
| 37 | `ListProjects` | `GET /v1/projects` | `principal_kind(admin) OR scope(projects:read)` | ListRequest | server.Projects.ListProjects | 单源路径/字段平移 |
| 38 | `GetProject` | `GET /v1/projects/{id}` | `principal_kind(admin) OR scope(projects:read)` | GetProjectRequest | server.Projects.GetProject | 单源路径/字段平移 |
| 39 | `UpdateProject` | `PATCH /v1/projects/{id}` | `admin_role(member, admin, owner) OR scope(projects:write)` | Project 字段更新 + optional redirect_allowlist（吸收 UpdateOAuthRedirectAllowlist） | server.Projects.UpdateProject | 保留侧（拆回后）— server.Projects.UpdateProject (original 4 fields) |
| 40 | `UpdateOAuthRedirectAllowlist` | `PUT /v1/projects/{project_id}/oauth-redirect-allowlist` | `permission(owner, admin)` | UpdateOAuthRedirectAllowlistRequest → Project | server.Projects.UpdateOAuthRedirectAllowlist | 从原合并目标 `ProjectsService.UpdateProject` 拆回独立（见 §4.1） |
| 41 | `DeleteProject` | `DELETE /v1/projects/{id}` | `permission(owner, admin)` | GetProjectRequest | server.Projects.DeleteProject | 单源路径/字段平移 |
| 42 | `CreateInviteCode` | `POST /v1/projects/{project_id}/invite-codes` | `permission(owner, admin)` | 创建项目邀请码 | server.Projects.CreateInviteCode | 单源路径/字段平移 |
| 43 | `ListInviteCodes` | `GET /v1/projects/{project_id}/invite-codes` | `permission(owner, admin)` | 分页列邀请码 | server.Projects.ListInviteCodes | 单源路径/字段平移 |
| 44 | `DeleteInviteCode` | `DELETE /v1/projects/{project_id}/invite-codes/{id}` | `permission(owner, admin)` | 删除邀请码 | server.Projects.DeleteInviteCode | 单源路径/字段平移 |

#### 6. `APIKeysService`（6 RPC）— `proto/api/v1/api_keys.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 45 | `CreateAPIKey` | `POST /v1/api-keys` | `permission(owner, admin)` | CreateAPIKeyRequest → APIKeyWithSecret | server.APIKeys.CreateAPIKey | 单源路径/字段平移 |
| 46 | `ListAPIKeys` | `GET /v1/api-keys` | `permission(owner, admin)` | ListAPIKeysRequest → ListAPIKeysResponse | server.APIKeys.ListAPIKeys | 单源路径/字段平移 |
| 47 | `GetAPIKey` | `GET /v1/api-keys/{id}` | `permission(owner, admin)` | GetAPIKeyRequest → APIKey | server.APIKeys.GetAPIKey | 单源路径/字段平移 |
| 48 | `UpdateAPIKey` | `PATCH /v1/api-keys/{id}` | `permission(owner, admin)` | UpdateAPIKeyRequest → APIKey | server.APIKeys.UpdateAPIKey | 单源路径/字段平移 |
| 49 | `DeleteAPIKey` | `DELETE /v1/api-keys/{id}` | `permission(owner, admin)` | GetAPIKeyRequest → Empty | server.APIKeys.DeleteAPIKey | 单源路径/字段平移 |
| 50 | `WhoAmI` | `GET /v1/api-keys:whoami` | `anonymous` | WhoAmIRequest → WhoAmIResponse | server.APIKeys.WhoAmI | 从原合并目标 `AuthService.VerifyToken` 拆回独立（见 §4.1） |

#### 7. `OAuthProvidersService`（3 RPC）— `proto/api/v1/oauth_providers.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 51 | `ListOAuthProviders` | `GET /v1/oauth-providers` | `principal_kind(admin) OR scope(oauthproviders:read)` | ListRequest → ListOAuthProvidersResponse | server.OAuthProviders.ListOAuthProviders | 单源路径/字段平移 |
| 52 | `UpsertOAuthProvider` | `PUT /v1/oauth-providers/{provider}` | `admin_role(admin, owner) OR scope(oauthproviders:write)` | UpsertOAuthProviderRequest → OAuthProvider | server.OAuthProviders.UpsertOAuthProvider | 单源路径/字段平移 |
| 53 | `DeleteOAuthProvider` | `DELETE /v1/oauth-providers/{provider}` | `admin_role(admin, owner) OR scope(oauthproviders:write)` | DeleteOAuthProviderRequest → Empty | server.OAuthProviders.DeleteOAuthProvider | 单源路径/字段平移 |

#### 8. `AuditLogsService`（1 RPC）— `proto/api/v1/audit_logs.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 54 | `ListAuditLogs` | `GET /v1/audit-logs` | `admin_role(admin, owner) OR scope(audit_logs:read)` | ListAuditLogsRequest → ListAuditLogsResponse | server.AuditLogs.ListAuditLogs | 单源路径/字段平移 |

#### 9. `DatabasesService`（11 RPC）— `proto/api/v1/databases.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 55 | `CreateDatabase` | `POST /v1/databases` | `admin_role(admin, owner) OR scope(databases:write) OR resource(databases:write)` | CreateDatabaseRequest → Database | server.Databases.CreateDatabase | 单源路径/字段平移 |
| 56 | `ListDatabases` | `GET /v1/databases` | `principal_kind(admin) OR scope(databases:read)` | ListRequest → ListDatabasesResponse | server.Databases.ListDatabases | 单源路径/字段平移 |
| 57 | `GetDatabase` | `GET /v1/databases/{id}` | `principal_kind(admin) OR scope(databases:read) OR resource(databases:read)` | GetDatabaseRequest → Database | server.Databases.GetDatabase | 单源路径/字段平移 |
| 58 | `DeleteDatabase` | `DELETE /v1/databases/{id}` | `admin_role(admin, owner) OR scope(databases:write) OR resource(databases:write)` | GetDatabaseRequest → Empty | server.Databases.DeleteDatabase | 单源路径/字段平移 |
| 59 | `CreateCollection` | `POST /v1/databases/{database_id}/collections` | `admin_role(admin, owner) OR scope(databases:write) OR resource(databases:write)` | CreateCollectionRequest → Collection（新增可选内联 attributes[] / indexes[]，一次建表） | server.Databases.CreateCollection | 内联字段规格与 ApplySchemaChanges 复用同一 CreateAttributeSpec/CreateIndexSpec |
| 60 | `ListCollections` | `GET /v1/databases/{database_id}/collections` | `principal_kind(admin) OR scope(databases:read) OR resource(databases:read)` | ListCollectionsRequest → ListCollectionsResponse | server.Databases.ListCollections | 单源路径/字段平移 |
| 61 | `GetCollection` | `GET /v1/databases/{database_id}/collections/{collection_id}` | `principal_kind(admin) OR scope(databases:read) OR resource(databases:read)` | GetCollectionRequest → Collection | server.Databases.GetCollection | 单源路径/字段平移 |
| 62 | `UpdateCollection` | `PATCH /v1/databases/{database_id}/collections/{collection_id}` | `admin_role(admin, owner) OR scope(databases:write) OR resource(databases:write)` | UpdateCollectionRequest → Collection | server.Databases.UpdateCollection | 单源路径/字段平移 |
| 63 | `DeleteCollection` | `DELETE /v1/databases/{database_id}/collections/{collection_id}` | `admin_role(admin, owner) OR scope(databases:write) OR resource(databases:write)` | GetCollectionRequest → Empty | server.Databases.DeleteCollection | 单源路径/字段平移 |
| 64 | `ApplySchemaChanges` | `PUT /v1/databases/{database_id}/collections/{collection_id}/schema` | `admin_role(admin, owner) OR scope(databases:write) OR resource(databases:write)` | {database_id, collection_id, repeated SchemaChange changes[]} → 应用后完整 Collection（单事务原子顺序执行，失败全回滚） | server.Databases.CreateAttribute<br>server.Databases.DeleteAttribute<br>server.Databases.RestoreAttribute<br>server.Databases.RetireAttribute<br>server.Databases.MigrateAttribute<br>server.Databases.CreateIndex<br>server.Databases.DeleteIndex | 7 个属性/索引演进 RPC 合一；SchemaChange.oneof 含 7 个强类型分支 |
| 65 | `ExportCollectionSchema` | `GET /v1/databases/{database_id}/collections/{collection_id}/schema/export` | `principal_kind(admin) OR scope(databases:read) OR resource(databases:read)` | ExportCollectionSchemaRequest → ExportCollectionSchemaResponse | server.Databases.ExportCollectionSchema | 【路径修正】`:exportSchema` 被 `GetCollection` 参数吞噬（29/50 概率串路由），改 6 段子资源路径 |

#### 10. `DocumentsService`（10 RPC）— `proto/api/v1/documents.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 66 | `CreateDocument` | `POST /v1/databases/{database_id}/collections/{collection_id}/documents` | `principal_kind(user) OR admin_role(member, admin, owner) OR scope(databases:write) OR resource(databases:write)` | 文档 data/permissions/id? + 可选 owner 上下文 → Document（_version OCC） | client.Databases.CreateDocument<br>server.Databases.CreateDocument | 跨面 2 源合一 |
| 67 | `GetDocument` | `GET /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `anonymous` | document_id（proto 字段沿用源命名，HTTP 参数名映射见注） → Document | client.Databases.GetDocument<br>server.Databases.GetDocument | 路径与字段名沿用源 document_id |
| 68 | `ListDocuments` | `GET /v1/databases/{database_id}/collections/{collection_id}/documents` | `anonymous` | shared.v1.Query / typed filter、分页 + count_only / with_total → ListDocumentsResponse（count_only=true 时只跑 count 并填 total_count） | client.Databases.ListDocuments<br>server.Databases.ListDocuments<br>client.Databases.CountDocuments<br>server.Databases.CountDocuments | CountDocuments 由显式 count_only=true 承接（默认不额外跑 count） |
| 69 | `UpdateDocument` | `PATCH /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `principal_kind(user) OR admin_role(member, admin, owner) OR scope(databases:write) OR resource(databases:write)` | data / increment / array_updates 八算子 + OCC expected_version → Document | client.Databases.UpdateDocument<br>server.Databases.UpdateDocument | 跨面 2 源合一 |
| 70 | `UpsertDocument` | `PUT /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `principal_kind(user) OR admin_role(member, admin, owner) OR scope(databases:write) OR resource(databases:write)` | data / array_updates + 冲突分支 → Document | client.Databases.UpsertDocument<br>server.Databases.UpsertDocument | 路径与动词沿用源 PUT |
| 71 | `DeleteDocument` | `DELETE /v1/databases/{database_id}/collections/{collection_id}/documents/{document_id}` | `principal_kind(user) OR admin_role(member, admin, owner) OR scope(databases:write) OR resource(databases:write)` | document_id + 可选 OCC expected_version → Empty | client.Databases.DeleteDocument<br>server.Databases.DeleteDocument | 跨面 2 源合一 |
| 72 | `ListChanges` | `GET /v1/databases/{database_id}/collections/{collection_id}/changes` | `principal_kind(user) OR principal_kind(admin) OR scope(databases:read) OR resource(databases:read)` | since_seq / limit 游标 → 增量变更事件 + next_seq（outbox seq 语义） | client.Databases.ListChanges<br>server.Databases.ListChanges | 路径保留源 :changes 后缀形式（实施按源 path 对齐） |
| 73 | `AggregateDocuments` | `POST /v1/databases/{database_id}/collections/{collection_id}/documents:aggregate` | `principal_kind(admin) OR scope(databases:read) OR resource(databases:read)` | 聚合管道/分组计数请求 → AggregateResponse | server.Databases.AggregateDocuments | 单源路径/字段平移 |
| 74 | `BulkWriteDocuments` | `POST /v1/databases/{database_id}/collections/{collection_id}/documents:bulk-write` | `admin_role(member, admin, owner) OR scope(databases:write) OR resource(databases:write)` | oneof operation: update(filter/ids, data/array_updates) \| delete(filter/ids) + 选项 → 批量结果（成功数/失败明细） | server.Databases.BulkUpdateDocuments<br>server.Databases.BulkDeleteDocuments | 【路径修正】自定义 verb 统一 kebab-case（小写连字符） |
| 75 | `ExecuteTransactions` | `POST /v1/databases/{database_id}/documents:execute-tx` | `admin_role(member, admin, owner) OR scope(databases:write) OR resource(databases:write)` | ExecuteTransactionsRequest（ATOMIC / PARTIAL + array_updates + OCC，跨集合操作） → ExecuteTransactionsResponse | server.Databases.ExecuteTransactions | 单源路径/字段平移 |

#### 11. `StorageService`（12 RPC）— `proto/api/v1/storage.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 76 | `CreateBucket` | `POST /v1/storage/buckets` | `admin_role(member, admin, owner) OR scope(storage:write)` | CreateBucketRequest → Bucket | server.Storage.CreateBucket | 单源路径/字段平移 |
| 77 | `ListBuckets` | `GET /v1/storage/buckets` | `principal_kind(admin) OR scope(storage:read)` | ListRequest → ListBucketsResponse | server.Storage.ListBuckets | 单源路径/字段平移 |
| 78 | `GetBucket` | `GET /v1/storage/buckets/{id}` | `principal_kind(admin) OR scope(storage:read) OR resource(storage:read)` | GetBucketRequest → Bucket | server.Storage.GetBucket | 单源路径/字段平移 |
| 79 | `DeleteBucket` | `DELETE /v1/storage/buckets/{id}` | `admin_role(member, admin, owner) OR scope(storage:write) OR resource(storage:write)` | GetBucketRequest → Empty | server.Storage.DeleteBucket | 单源路径/字段平移 |
| 80 | `UpdateBucket` | `PATCH /v1/storage/buckets/{id}` | `admin_role(member, admin, owner) OR scope(storage:write) OR resource(storage:write)` | UpdateBucketRequest → Bucket | server.Storage.UpdateBucket | 单源路径/字段平移 |
| 81 | `CreateFile` | `POST /v1/storage/files` | `admin_role(member, admin, owner) OR scope(storage:write) OR resource(storage:write)` | CreateFileRequest → File | server.Storage.CreateFile | 改扁平路径避免与裸 HTTP multipart 上传 POST .../buckets/{id}/files 撞路由（bytes data 内联上传能力保留） |
| 82 | `ListFiles` | `GET /v1/storage/buckets/{bucket_id}/files` | `principal_kind(admin) OR scope(storage:read) OR resource(storage:read)` | ListFilesRequest → ListFilesResponse | server.Storage.ListFiles | 单源路径/字段平移 |
| 83 | `GetFile` | `GET /v1/storage/buckets/{bucket_id}/files/{file_id}` | `principal_kind(admin) OR scope(storage:read) OR resource(storage:read)` | GetFileRequest → File | server.Storage.GetFile | 单源路径/字段平移 |
| 84 | `DeleteFile` | `DELETE /v1/storage/buckets/{bucket_id}/files/{file_id}` | `admin_role(member, admin, owner) OR scope(storage:write) OR resource(storage:write)` | GetFileRequest → Empty | server.Storage.DeleteFile | 单源路径/字段平移 |
| 85 | `UpdateFile` | `PATCH /v1/storage/buckets/{bucket_id}/files/{file_id}` | `admin_role(member, admin, owner) OR scope(storage:write) OR resource(storage:write)` | UpdateFileRequest → File | server.Storage.UpdateFile | 单源路径/字段平移 |
| 86 | `CreateFileToken` | `POST /v1/storage/buckets/{bucket_id}/files/{file_id}/tokens` | `admin_role(member, admin, owner) OR scope(storage:write) OR resource(storage:write)` | CreateFileTokenRequest → FileToken | server.Storage.CreateFileToken | 单源路径/字段平移 |
| 87 | `GetStorageUsage` | `GET /v1/storage/usage` | `principal_kind(admin) OR scope(storage:read)` | GetStorageUsageRequest → StorageUsage | server.Storage.GetStorageUsage | 单源路径/字段平移 |

#### 12. `FunctionsService`（13 RPC）— `proto/api/v1/functions.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 88 | `InvokeFunction` | `POST /v1/functions/{function_id}:invoke` | `principal_kind(user)` | function_id + 调用载荷/方法/headers（管理调用可带 user_id 模拟用户） → 执行结果 | client.Functions.InvokeFunction | 保留侧（拆回后）— client.Functions.InvokeFunction (ClientInvoke) |
| 89 | `ExecuteFunction` | `POST /v1/functions/{function_id}:execute` | `admin_role(admin, owner) OR scope(functions:write)` | ExecuteFunctionRequest → Invocation | server.Functions.InvokeFunction | 从原合并目标 `FunctionsService.InvokeFunction` 拆回独立（见 §4.1） |
| 90 | `CreateFunction` | `POST /v1/functions` | `admin_role(admin, owner) OR scope(functions:write)` | CreateFunction 标准载荷 → 对应响应 | server.Functions.CreateFunction | 单源路径/字段平移 |
| 91 | `ListFunctions` | `GET /v1/functions` | `principal_kind(admin) OR scope(functions:read)` | ListFunctions 标准载荷 → 对应响应 | server.Functions.ListFunctions | 单源路径/字段平移 |
| 92 | `GetFunction` | `GET /v1/functions/{function_id}` | `principal_kind(admin) OR scope(functions:read)` | GetFunction 标准载荷 → 对应响应 | server.Functions.GetFunction | 单源路径/字段平移 |
| 93 | `UpdateFunction` | `PATCH /v1/functions/{function_id}` | `admin_role(admin, owner) OR scope(functions:write)` | optional 更新字段 + optional scopes（吸收 SetFunctionScopes） → Function | server.Functions.UpdateFunction<br>server.Functions.SetFunctionScopes | 多源合并（2→1） |
| 94 | `DeleteFunction` | `DELETE /v1/functions/{function_id}` | `admin_role(admin, owner) OR scope(functions:write)` | 删除函数及其触发器 → Empty | server.Functions.DeleteFunction | 单源路径/字段平移 |
| 95 | `RotateFunctionToken` | `POST /v1/functions/{function_id}:rotate-token` | `admin_role(admin, owner) OR scope(functions:write)` | {function_id, trigger_id?}：trigger_id 为空轮换函数调用 secret，非空轮换指定 trigger token → 新凭证（仅本次可见） | server.Functions.RotateFunctionSecret<br>server.Functions.RotateFunctionTriggerToken | 两个轮换入口合一 |
| 96 | `CreateFunctionTrigger` | `POST /v1/functions/{function_id}/triggers` | `admin_role(admin, owner) OR scope(functions:write)` | CreateFunctionTrigger 标准载荷 → 对应响应 | server.Functions.CreateFunctionTrigger | 单源路径/字段平移 |
| 97 | `ListFunctionTriggers` | `GET /v1/functions/{function_id}/triggers` | `principal_kind(admin) OR scope(functions:read)` | ListFunctionTriggers 标准载荷 → 对应响应 | server.Functions.ListFunctionTriggers | 单源路径/字段平移 |
| 98 | `DeleteFunctionTrigger` | `DELETE /v1/functions/{function_id}/triggers/{trigger_id}` | `admin_role(admin, owner) OR scope(functions:write)` | DeleteFunctionTrigger 标准载荷 → 对应响应 | server.Functions.DeleteFunctionTrigger | 单源路径/字段平移 |
| 99 | `ListInvocations` | `GET /v1/functions/{function_id}/invocations` | `principal_kind(admin) OR scope(functions:read)` | ListInvocations 标准载荷 → 对应响应 | server.Functions.ListInvocations | 单源路径/字段平移 |
| 100 | `GetInvocation` | `GET /v1/functions/{function_id}/invocations/{invocation_id}` | `principal_kind(admin) OR scope(functions:read)` | GetInvocation 标准载荷 → 对应响应 | server.Functions.GetInvocation | 单源路径/字段平移 |

#### 13. `GroupsService`（11 RPC）— `proto/api/v1/groups.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 101 | `CreateGroup` | `POST /v1/groups` | `principal_kind(user) OR admin_role(member, admin, owner) OR scope(groups:write)` | name/preferences? 等 → Group | client.Groups.CreateGroup<br>server.Groups.CreateGroup | 多源合并（2→1） |
| 102 | `ListGroups` | `GET /v1/groups` | `principal_kind(user) OR principal_kind(admin) OR scope(groups:read)` | 分页（普通用户自动只看所在组，管理面看全项目） → ListGroupsResponse | client.Groups.ListGroups<br>server.Groups.ListGroups | 多源合并（2→1） |
| 103 | `GetGroup` | `GET /v1/groups/{id}` | `principal_kind(user) OR principal_kind(admin) OR scope(groups:read)` | {id} → Group（含 preferences/prefs） | client.Groups.GetGroup<br>server.Groups.GetGroup<br>server.Groups.GetGroupPrefs | GetGroupPrefs 由 Group 内 prefs 字段承接 |
| 104 | `UpdateGroup` | `PATCH /v1/groups/{id}` | `admin_role(member, admin, owner) OR scope(groups:write)` | {group_id, optional name, optional prefs} → Group | server.Groups.UpdateGroupPrefs | 【能力补齐】吸收 UpdateGroupPrefs，并开放 optional name 更新（源 proto 未提供改组名入口） |
| 105 | `DeleteGroup` | `DELETE /v1/groups/{id}` | `principal_kind(user) OR admin_role(member, admin, owner) OR scope(groups:write)` | 删除组 → Empty | client.Groups.DeleteGroup<br>server.Groups.DeleteGroup | 多源合并（2→1） |
| 106 | `CreateMembership` | `POST /v1/groups/{group_id}/memberships` | `principal_kind(user) OR admin_role(member, admin, owner) OR scope(groups:write)` | {group_id, user_id/email 等（客户端邀请语义保留）, roles[]} → Membership | client.Groups.CreateMembership<br>server.Groups.CreateMembership | 多源合并（2→1） |
| 107 | `ListMemberships` | `GET /v1/groups/{group_id}/memberships` | `principal_kind(user) OR principal_kind(admin) OR scope(groups:read)` | 分页 → ListMembershipsResponse | client.Groups.ListMemberships<br>server.Groups.ListMemberships | 多源合并（2→1） |
| 108 | `GetMembership` | `GET /v1/groups/{group_id}/memberships/{membership_id}` | `principal_kind(admin) OR scope(groups:read)` | 查单条成员关系 → Membership | server.Groups.GetMembership | 单源路径/字段平移 |
| 109 | `UpdateMembership` | `PATCH /v1/groups/{group_id}/memberships/{membership_id}` | `admin_role(member, admin, owner) OR scope(groups:write)` | {optional roles, optional status}（吸收 UpdateMembershipStatus 与 UpdateMembership） → Membership | server.Groups.UpdateMembership | 保留侧（拆回后）— server.Groups.UpdateMembership (roles only) |
| 110 | `UpdateMembershipStatus` | `PATCH /v1/groups/{group_id}/memberships/{membership_id}/status` | `principal_kind(user) OR admin_role(member, admin, owner) OR scope(groups:write)` | UpdateMembershipStatusRequest → Membership | server.Groups.UpdateMembershipStatus<br>client.Groups.UpdateMembershipStatus | 从原合并目标 `GroupsService.UpdateMembership` 拆回独立（见 §4.1） |
| 111 | `DeleteMembership` | `DELETE /v1/groups/{group_id}/memberships/{membership_id}` | `principal_kind(user) OR admin_role(member, admin, owner) OR scope(groups:write)` | 移除成员/退出组 → Empty | client.Groups.DeleteMembership<br>server.Groups.DeleteMembership | 多源合并（2→1） |

#### 14. `LeaderboardsService`（14 RPC）— `proto/api/v1/leaderboards.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 112 | `CreateBoard` | `POST /v1/leaderboards/boards` | `permission(owner) OR admin_role(admin, owner) OR scope(leaderboards:admin)` | Board 配置（周期/排序/分数聚合方式等） → Board | console.Leaderboards.CreateLeaderboardBoard<br>server.Leaderboards.CreateLeaderboardBoard | 多源合并（2→1） |
| 113 | `ListBoards` | `GET /v1/leaderboards/boards` | `permission(owner, admin) OR principal_kind(admin) OR scope(leaderboards:read)` | 分页 → ListBoardsResponse | console.Leaderboards.ListLeaderboardBoards<br>server.Leaderboards.ListLeaderboardBoards | 多源合并（2→1） |
| 114 | `GetBoard` | `GET /v1/leaderboards/boards/{board_id}` | `permission(owner, admin) OR principal_kind(admin) OR scope(leaderboards:read)` | board_id → Board | console.Leaderboards.GetLeaderboardBoard<br>server.Leaderboards.GetLeaderboardBoard | 多源合并（2→1） |
| 115 | `UpdateBoard` | `PATCH /v1/leaderboards/boards/{board_id}` | `permission(owner) OR admin_role(admin, owner) OR scope(leaderboards:admin)` | optional 配置字段 → Board | console.Leaderboards.UpdateLeaderboardBoard<br>server.Leaderboards.UpdateLeaderboardBoard | 多源合并（2→1） |
| 116 | `DeleteBoard` | `DELETE /v1/leaderboards/boards/{board_id}` | `permission(owner)` | 删除榜单配置 → Empty | console.Leaderboards.DeleteLeaderboardBoard | 【能力补齐】源 server 未暴露 DeleteBoard，复用已有删除用例并按管理 scope 开放 |
| 117 | `SubmitScore` | `POST /v1/leaderboards/boards/{board_id}:submit` | `principal_kind(user) OR admin_role(admin, owner) OR scope(leaderboards:write)` | {board_id, score, subject_id?（缺省/"me"=本人，管理凭证才可指定他人）} → 提交结果 | client.Leaderboards.SubmitLeaderboardScore<br>server.Leaderboards.SubmitLeaderboardScore | 路径并入 /boards/ 前缀 |
| 118 | `ListTop` | `GET /v1/leaderboards/boards/{board_id}/top` | `principal_kind(user) OR permission(owner, admin) OR principal_kind(admin) OR scope(leaderboards:read)` | {board_id, period?, 分页} → 榜单条目列表 | client.Leaderboards.ListLeaderboardTop<br>console.Leaderboards.ListLeaderboardTop<br>server.Leaderboards.ListLeaderboardTop | 三面同名合一，路径并入 /boards/ 前缀 |
| 119 | `GetEntry` | `GET /v1/leaderboards/boards/{board_id}/entries/{subject_id}` | `principal_kind(user) OR permission(owner, admin) OR principal_kind(admin) OR scope(leaderboards:read)` | {board_id, subject_id（支持 "me"=本人）, period?} → Entry | client.Leaderboards.GetMyLeaderboardEntry<br>console.Leaderboards.GetLeaderboardEntry<br>server.Leaderboards.GetLeaderboardEntry | GetMy 与 GetEntry 合一；字段沿用源 subject_id |
| 120 | `ListPeriods` | `GET /v1/leaderboards/boards/{board_id}/periods` | `permission(owner, admin) OR principal_kind(admin) OR scope(leaderboards:read)` | 榜单周期列表 → ListPeriodsResponse | console.Leaderboards.ListLeaderboardBoardPeriods<br>server.Leaderboards.ListLeaderboardBoardPeriods | 多源合并（2→1） |
| 121 | `DeleteEntry` | `DELETE /v1/leaderboards/boards/{board_id}/entries/{subject_id}` | `permission(owner)` | {board_id, subject_id, period（query）} → Empty（封榜即拒） | console.Leaderboards.DeleteLeaderboardEntry | 单源路径/字段平移 |
| 122 | `GetSettlement` | `GET /v1/leaderboards/boards/{board_id}/settlements/{period}` | `permission(owner, admin) OR principal_kind(admin) OR scope(leaderboards:read)` | {board_id, period} → Settlement | console.Leaderboards.GetLeaderboardSettlement<br>server.Leaderboards.GetLeaderboardSettlement | 多源合并（2→1） |
| 123 | `ListSettlements` | `GET /v1/leaderboards/boards/{board_id}/settlements` | `permission(owner, admin) OR principal_kind(admin) OR scope(leaderboards:read)` | {board_id, 分页} → ListSettlementsResponse | console.Leaderboards.ListLeaderboardSettlements<br>server.Leaderboards.ListLeaderboardSettlements | 多源合并（2→1） |
| 124 | `VoidSettlement` | `POST /v1/leaderboards/boards/{board_id}/settlements/{period}:void` | `permission(owner)` | {board_id, period} → Settlement | console.Leaderboards.VoidLeaderboardSettlement | 单源路径/字段平移 |
| 125 | `RerunSettlement` | `POST /v1/leaderboards/boards/{board_id}/settlements/{period}:rerun` | `permission(owner)` | {board_id, period} → Settlement | console.Leaderboards.RerunLeaderboardSettlement | 单源路径/字段平移 |

#### 15. `RuntimeVariablesService`（8 RPC）— `proto/api/v1/runtime_variables.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 126 | `GetRuntimeVariables` | `GET /v1/runtime-variables` | `anonymous` | {runtime_variable_set_id, etag?, project_id?} → 快照 {variables[], revision, etag, unchanged?} | client.RuntimeVars.GetRuntimeVars | 路径去 runtime-vars 缩写；保留匿名读取与 etag 短路 |
| 127 | `ListRuntimeVariableSets` | `GET /v1/runtime-variable-sets` | `principal_kind(admin) OR scope(runtime_variables:read)` | 分页 → {sets: RuntimeVariableSet[], meta} | server.RuntimeVars.ListVarSets | 单源路径/字段平移 |
| 128 | `GetRuntimeVariableSet` | `GET /v1/runtime-variable-sets/{runtime_variable_set_id}` | `principal_kind(admin) OR scope(runtime_variables:read)` | {runtime_variable_set_id, optional revision（指定历史版本）} → RuntimeVariableSet（内联 variables 快照） | server.RuntimeVars.GetVarSet<br>server.RuntimeVars.ListRuntimeVars<br>server.RuntimeVars.GetRuntimeVar<br>server.RuntimeVars.GetRuntimeVarVersion | 吸收 4 个读入口；revision 参数统一替代旧 version/revision 分散参数 |
| 129 | `UpsertRuntimeVariableSet` | `PUT /v1/runtime-variable-sets/{runtime_variable_set_id}` | `admin_role(admin, owner) OR scope(runtime_variables:write)` | {runtime_variable_set_id, visibility, description}（存在改元数据、不存在创建） → RuntimeVariableSet | server.RuntimeVars.CreateVarSet<br>server.RuntimeVars.UpdateVarSet | PUT 幂等 upsert；元数据变更不 bump 变量 revision（沿用 D10 语义） |
| 130 | `DeleteRuntimeVariableSet` | `DELETE /v1/runtime-variable-sets/{runtime_variable_set_id}` | `admin_role(admin, owner) OR scope(runtime_variables:write)` | 删除集合及全部版本（FK CASCADE） → Empty | server.RuntimeVars.DeleteVarSet | 单源路径/字段平移 |
| 131 | `PublishRuntimeVariableSet` | `POST /v1/runtime-variable-sets/{runtime_variable_set_id}:publish` | `admin_role(admin, owner) OR scope(runtime_variables:write)` | {runtime_variable_set_id, repeated upsert[]（每项 key, value, optional description）, delete_keys[], optional replace_all（默认 false=增量）, optional base_revision（乐观并发 CAS）, optional summary} → 新 RuntimeVariableSet（含新 revision/e | server.RuntimeVars.CreateRuntimeVar<br>server.RuntimeVars.UpdateRuntimeVar<br>server.RuntimeVars.DeleteRuntimeVar | 3 个单 key 写 RPC 合一：原子提交一组变量变更并落一个新版本，一次审计 |
| 132 | `ListRuntimeVariableSetVersions` | `GET /v1/runtime-variable-sets/{runtime_variable_set_id}/versions` | `principal_kind(admin) OR scope(runtime_variables:read)` | 版本历史分页 → {versions: RuntimeVariableSetVersion[], meta} | server.RuntimeVars.ListRuntimeVarVersions | 版本消息更名 RuntimeVariableSetVersion（保留 revision/action/summary/actor/created_at） |
| 133 | `RollbackRuntimeVariableSet` | `POST /v1/runtime-variable-sets/{runtime_variable_set_id}:rollback` | `admin_role(admin, owner) OR scope(runtime_variables:write)` | {target_revision} → 回滚生成的新版本集合 | server.RuntimeVars.RollbackRuntimeVar | 回滚本质生成 action=ROLLBACK 的新版本，不删历史 |

#### 16. `AssetsService`（11 RPC）— `proto/api/v1/assets.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 134 | `CreateAssetDef` | `POST /v1/assets/defs` | `admin_role(member, admin, owner) OR scope(assets:write)` | CreateAssetDefRequest → AssetDef | server.Assets.CreateAssetDef | 单源路径/字段平移 |
| 135 | `ListAssetDefs` | `GET /v1/assets/defs` | `principal_kind(user) OR principal_kind(admin) OR scope(assets:read)` | 资产定义列表（跨面共用，终端可读） → ListAssetDefsResponse | client.Assets.ListAssetDefs<br>server.Assets.ListAssetDefs | 多源合并（2→1） |
| 136 | `GetAssetDef` | `GET /v1/assets/defs/{def_id}` | `principal_kind(admin) OR scope(assets:read)` | GetAssetDefRequest → AssetDef | server.Assets.GetAssetDef | 单源路径/字段平移 |
| 137 | `UpdateAssetDef` | `PATCH /v1/assets/defs/{def_id}` | `admin_role(member, admin, owner) OR scope(assets:write)` | UpdateAssetDefRequest → AssetDef | server.Assets.UpdateAssetDef | 单源路径/字段平移 |
| 138 | `DeleteAssetDef` | `DELETE /v1/assets/defs/{def_id}` | `admin_role(member, admin, owner) OR scope(assets:write)` | DeleteAssetDefRequest → Empty | server.Assets.DeleteAssetDef | 单源路径/字段平移 |
| 139 | `ListAssets` | `GET /v1/assets` | `principal_kind(user) OR principal_kind(admin) OR scope(assets:read)` | ListAssetsRequest {owner_id?, def_code?, 分页} → 持仓列表（终端用户强制 owner_id=本人；管理面可按用户或按定义查分布） | client.Assets.ListMyAssets<br>server.Assets.ListUserAssets<br>server.Assets.ListDefAssets | 3 个持仓查询入口合一 |
| 140 | `ListAssetLedger` | `GET /v1/assets/ledger` | `principal_kind(user) OR principal_kind(admin) OR scope(assets:read)` | ListAssetLedgerRequest {owner_id?, def_code?, 分页} → 流水分页 | client.Assets.ListMyAssetLedger<br>server.Assets.ListUserLedger | 2 个流水查询合一 |
| 141 | `AdjustAsset` | `POST /v1/assets:adjust` | `admin_role(admin, owner) OR scope(assets:write)` | {owner_id, def_code, direction: CREDIT \| DEBIT, quantity, idempotency_key, ref_type?, ref_id?, expires_at?, level?, metadata?} → AssetOpResponse | server.Assets.Grant<br>server.Assets.Consume | Grant(CREDIT) 与 Consume(DEBIT) 合一，共享同一幂等与账本事务 |
| 142 | `TransferAsset` | `POST /v1/assets:transfer` | `admin_role(admin, owner) OR scope(assets:write)` | {from_owner_id, to_owner_id, def_code, quantity, idempotency_key, ref_type?, ref_id?} → AssetOpResponse | server.Assets.Transfer | 单源路径/字段平移 |
| 143 | `UpdateHolding` | `PATCH /v1/assets/holdings/{holding_id}` | `admin_role(admin, owner) OR scope(assets:write)` | {holding_id, optional level, optional expires_at, optional metadata, optional expire（true=立即过期）, idempotency_key?, ref_type?, ref_id?} → AssetOpResponse | server.Assets.Mutate<br>server.Assets.Expire | 持仓属性修改与过期合一 |
| 144 | `ReconcileAssets` | `POST /v1/assets:reconcile` | `admin_role(admin, owner) OR scope(assets:write)` | {} → {zero_drift, holdings, entries, drift_count, drifts[]} | server.Assets.Reconcile | 单源路径/字段平移 |

#### 17. `PaymentsService`（6 RPC）— `proto/api/v1/payments.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 145 | `CreateOrder` | `POST /v1/payments/orders` | `principal_kind(user)` | CreateOrderRequest（商品/渠道/金额/回跳 URL） → 订单与支付参数 | client.Payments.CreateOrder | 单源路径/字段平移 |
| 146 | `GetOrder` | `GET /v1/payments/orders/{order_id}` | `principal_kind(user) OR principal_kind(admin) OR scope(payments:read)` | {order_id} → Order（本人仅查自己） | client.Payments.GetMyOrder<br>server.Payments.GetOrder | 多源合并（2→1） |
| 147 | `ListOrders` | `GET /v1/payments/orders` | `principal_kind(user) OR principal_kind(admin) OR scope(payments:read)` | ListOrdersRequest {user_id?/owner_id?, 分页} → 订单列表 | client.Payments.ListMyOrders<br>server.Payments.ListOrders | 多源合并（2→1） |
| 148 | `VerifyReceipt` | `POST /v1/payments/ios/verify-receipt` | `principal_kind(user)` | VerifyReceiptRequest（IAP 票据/订单号） → 校验与发货结果 | client.Payments.VerifyReceipt | 单源路径/字段平移 |
| 149 | `RefundOrder` | `POST /v1/payments/orders/{order_id}:refund` | `admin_role(admin, owner) OR scope(payments:write)` | RefundRequest → Order/退款结果 | server.Payments.Refund | 单源路径/字段平移 |
| 150 | `ManualFulfill` | `POST /v1/payments/orders/{order_id}:fulfill` | `admin_role(admin, owner) OR scope(payments:write)` | ManualFulfillRequest → Order | server.Payments.ManualFulfill | 单源路径/字段平移 |

#### 18. `SubscriptionsService`（9 RPC）— `proto/api/v1/subscriptions.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 151 | `CreatePlan` | `POST /v1/subscription-plans` | `admin_role(member, admin, owner) OR scope(subscriptions:write)` | CreatePlanRequest → Plan | server.Subscriptions.CreatePlan | 单源路径/字段平移 |
| 152 | `ListPlans` | `GET /v1/subscription-plans` | `principal_kind(user) OR principal_kind(admin) OR scope(subscriptions:read)` | 套餐列表（公开/登录可读，跨面共用） → ListPlansResponse | client.Subscriptions.ListPlans<br>server.Subscriptions.ListPlans | 多源合并（2→1） |
| 153 | `GetPlan` | `GET /v1/subscription-plans/{plan_id}` | `principal_kind(admin) OR scope(subscriptions:read)` | GetPlanRequest → Plan（源路径参数 {plan_id} 不变） | server.Subscriptions.GetPlan | 单源路径/字段平移 |
| 154 | `UpdatePlan` | `PATCH /v1/subscription-plans/{plan_id}` | `admin_role(member, admin, owner) OR scope(subscriptions:write)` | UpdatePlanRequest → Plan | server.Subscriptions.UpdatePlan | 单源路径/字段平移 |
| 155 | `DeletePlan` | `DELETE /v1/subscription-plans/{plan_id}` | `admin_role(member, admin, owner) OR scope(subscriptions:write)` | DeletePlanRequest → Empty | server.Subscriptions.DeletePlan | 单源路径/字段平移 |
| 156 | `Subscribe` | `POST /v1/subscriptions` | `principal_kind(user)` | SubscribeRequest（plan_id/渠道/回跳 URL） → Subscription + Checkout 参数 | client.Subscriptions.Subscribe | 单源路径/字段平移 |
| 157 | `GetSubscription` | `GET /v1/subscriptions/{subscription_id}` | `principal_kind(user) OR principal_kind(admin) OR scope(subscriptions:read)` | {subscription_id} → Subscription（本人可查自己，管理可查任意） | client.Subscriptions.GetMySubscription<br>server.Subscriptions.GetSubscription | 多源合并（2→1） |
| 158 | `ListSubscriptions` | `GET /v1/subscriptions` | `principal_kind(admin) OR scope(subscriptions:read)` | ListSubscriptionsRequest（管理面过滤） → 订阅分页 | server.Subscriptions.ListSubscriptions | 单源路径/字段平移 |
| 159 | `CancelSubscription` | `POST /v1/subscriptions/{subscription_id}:cancel` | `principal_kind(user) OR admin_role(admin, owner) OR scope(subscriptions:write)` | {subscription_id, mode: CANCEL_AT_PERIOD_END \| CANCEL_IMMEDIATELY \| EXPIRE_NOW} → Subscription | client.Subscriptions.Cancel<br>server.Subscriptions.CancelSubscription<br>server.Subscriptions.ExpireSubscription | 按 mode 分支调用现有 CancelAtPeriodEnd / ForceCancel / ForceExpire |

#### 19. `BillingService`（3 RPC）— `proto/api/v1/billing.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 160 | `GetUsage` | `GET /v1/billing/usage` | `principal_kind(admin) OR scope(billing:read)` | GetUsageRequest → Usage | server.Billing.GetUsage | 单源路径/字段平移 |
| 161 | `ListRollups` | `GET /v1/billing/rollups` | `principal_kind(admin) OR scope(billing:read)` | ListRollupsRequest → ListRollupsResponse | server.Billing.ListRollups | 单源路径/字段平移 |
| 162 | `ListStatements` | `GET /v1/billing/statements` | `principal_kind(admin) OR scope(billing:read)` | ListRequest → ListStatementsResponse | server.Billing.ListStatements | 单源路径/字段平移 |

#### 20. `AnalyticsService`（5 RPC）— `proto/api/v1/analytics.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 163 | `IngestEvents` | `POST /v1/analytics/events` | `principal_kind(user) OR admin_role(member, admin, owner) OR scope(analytics:write)` | IngestEventsRequest（批量事件列表） → 接收确认（保留两条源路径能力，统一路径） | client.Analytics.IngestEvents<br>server.Analytics.IngestEvents | 跨面同名合一 |
| 164 | `QueryAnalytics` | `POST /v1/analytics:query` | `principal_kind(admin) OR scope(analytics:read)` | {time_range, event?, filters?, oneof query: overview \| timeseries \| breakdown} → 对应聚合结果 | server.Analytics.GetOverview<br>server.Analytics.QueryTimeseries<br>server.Analytics.QueryBreakdown | 三类聚合指标查询合一（oneof 强类型区分返回结构） |
| 165 | `ListEventDefinitions` | `GET /v1/analytics/event-definitions` | `principal_kind(admin) OR scope(analytics:read)` | ListEventDefinitionsRequest → ListEventDefinitionsResponse | server.Analytics.ListEventDefinitions | 单源路径/字段平移 |
| 166 | `QueryRetention` | `POST /v1/analytics/retention:query` | `principal_kind(admin) OR scope(analytics:read)` | QueryRetentionRequest → QueryRetentionResponse | server.Analytics.QueryRetention | 单源路径/字段平移 |
| 167 | `ListUserEvents` | `GET /v1/analytics/user-events` | `principal_kind(admin) OR scope(analytics:read)` | ListUserEventsRequest → ListUserEventsResponse | server.Analytics.ListUserEvents | 单源路径/字段平移 |

#### 21. `WebhooksService`（9 RPC）— `proto/api/v1/webhooks.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 168 | `CreateWebhook` | `POST /v1/webhooks` | `admin_role(admin, owner) OR scope(functions:write)` | CreateWebhookRequest → Webhook（含一次性 secret） | server.Webhooks.CreateWebhook | 单源路径/字段平移 |
| 169 | `GetWebhook` | `GET /v1/webhooks/{webhook_id}` | `principal_kind(admin) OR scope(functions:read)` | GetWebhookRequest → Webhook | server.Webhooks.GetWebhook | 单源路径/字段平移 |
| 170 | `ListWebhooks` | `GET /v1/webhooks` | `principal_kind(admin) OR scope(functions:read)` | ListWebhooksRequest → ListWebhooksResponse | server.Webhooks.ListWebhooks | 单源路径/字段平移 |
| 171 | `UpdateWebhook` | `PATCH /v1/webhooks/{webhook_id}` | `admin_role(admin, owner) OR scope(functions:write)` | UpdateWebhookRequest → Webhook | server.Webhooks.UpdateWebhook | 单源路径/字段平移 |
| 172 | `DeleteWebhook` | `DELETE /v1/webhooks/{webhook_id}` | `admin_role(admin, owner) OR scope(functions:write)` | DeleteWebhookRequest → Empty | server.Webhooks.DeleteWebhook | 单源路径/字段平移 |
| 173 | `RotateWebhookSecret` | `POST /v1/webhooks/{webhook_id}:rotate-secret` | `admin_role(admin, owner) OR scope(functions:write)` | RotateWebhookSecretRequest → 新 secret | server.Webhooks.RotateWebhookSecret | 【路径修正】自定义 verb 统一 kebab-case（小写连字符） |
| 174 | `ListDeliveries` | `GET /v1/webhooks/{webhook_id}/deliveries` | `principal_kind(admin) OR scope(functions:read)` | ListDeliveriesRequest + 可选 delivery_id 单查（吸收 GetDelivery） → ListDeliveriesResponse 或单条详情 | server.Webhooks.ListDeliveries | 保留侧（拆回后）— server.Webhooks.ListDeliveries (ListDeliveriesResponse only; no delivery_id) |
| 175 | `GetDelivery` | `GET /v1/webhooks/{webhook_id}/deliveries/{delivery_id}` | `principal_kind(admin) OR scope(functions:read)` | GetDeliveryRequest → WebhookDelivery | server.Webhooks.GetDelivery | 从原合并目标 `WebhooksService.ListDeliveries` 拆回独立（见 §4.1） |
| 176 | `RedeliverDelivery` | `POST /v1/webhooks/{webhook_id}/deliveries/{delivery_id}:redeliver` | `admin_role(admin, owner) OR scope(functions:write)` | RedeliverDeliveryRequest → Delivery | server.Webhooks.RedeliverDelivery | 单源路径/字段平移 |

#### 22. `RunbookService`（3 RPC）— `proto/api/v1/runbook.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 177 | `GetRunbookState` | `GET /v1/runbooks/{runbook}/steps` | `principal_kind(admin) OR scope(runbooks:read)` | GetRunbookStateRequest → GetRunbookStateResponse | server.Runbook.GetRunbookState | 单源路径/字段平移 |
| 178 | `RecordRunbookStep` | `POST /v1/runbooks/{runbook}/steps` | `admin_role(admin, owner) OR scope(runbooks:write)` | RecordRunbookStepRequest → RecordRunbookStepResponse | server.Runbook.RecordRunbookStep | 单源路径/字段平移 |
| 179 | `DeleteRunbookStep` | `DELETE /v1/runbooks/{runbook}/steps/{version}` | `admin_role(admin, owner) OR scope(runbooks:write)` | DeleteRunbookStepRequest → Empty | server.Runbook.DeleteRunbookStep | 单源路径/字段平移 |

#### 23. `OutboxService`（2 RPC）— `proto/api/v1/outbox.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 180 | `ListDeadLetters` | `GET /v1/outbox/dead-letters` | `admin_role(admin, owner) OR scope(outbox:read)` | ListDeadLettersRequest → ListDeadLettersResponse | server.Outbox.ListDeadLetters | 单源路径/字段平移 |
| 181 | `ReplayDeadLetter` | `POST /v1/outbox/dead-letters/{event_id}:replay` | `admin_role(admin, owner) OR scope(outbox:write)` | ReplayDeadLetterRequest → ReplayDeadLetterResponse | server.Outbox.ReplayDeadLetter | 单源路径/字段平移 |

#### 24. `HealthService`（2 RPC）— `proto/api/v1/health.proto`

| # | 目标 RPC | HTTP 方法与统一路径 | 权限策略 `policy`（紧凑精确表达式） | 请求与语义要点 | 承接源 RPC（简写） | 终稿备注 |
|---:|---|---|---|---|---|---|
| 182 | `Check` | `GET /v1/health` | `anonymous` | HealthCheckRequest → HealthCheckResponse | server.Health.Check | 单源路径/字段平移 |
| 183 | `GetVersion` | `GET /v1/health/version` | `anonymous` | GetVersionRequest → GetVersionResponse | server.Health.GetVersion | 单源路径/字段平移 |


### 4.3 横切鉴权、包前缀解耦、Scope 与审计终版架构

#### 4.3.1 废除 `View()` 与硬编码包前缀（批次前置工作，必须先于新契约上线）

| 旧机制（含位置） | 病灶 | 终版替代实现（文件落点） |
|---|---|---|
| `internal/domain/auth/policy_tree.go` `View()`/`ClassifyTier`/`AssertSemantic` 与 `TreeSpec.Expand`/`NewSet` | 按 `any_of` 槽位位置反推五档访问类型；OR 合并后 `AssertSemantic` 启动 panic；`TreeSpec.Expand` 生产零调用 | **整文件退役**。收集与校验直接基于 `policy.Build` 产出的不可变 `policy.Set` 的 `Operation` 列表：scope 词表从 `Operation.Policy` 的 `scope` Requirement 递归提取，允许角色从 `admin_role` Requirement 提取；手写策略分类测试改调 `policy.Format` 与 `guard.RenderMatrix` |
| `isClientFace(ctx)` / `isServerFace(ctx)`（按 `/torchwood.client.v1.`、`/torchwood.server.v1.` 前缀判断身份面） | 改包名后全部分支走错；合并接口本来就同时服务用户与管理端 | **删除“按接口面分身份”概念**。统一看 `Principal` 自身凭证类型与声明：EndUser JWT/session → user；API Key → key；Console session → admin。handler/use-case 内只允许通过 `Principal` 类型断言判断凭证种类，绝不读 URL 或 method 前缀 |
| `ProjectIDAllowlist`（按旧 server 包名清单跳过或执行项目归属断言） | 新包名不在清单 → `project_id` 校验静默跳过，跨项目越权 | 引入统一的 `TenantContext`（由认证后的拦截器根据 `X-Torchwood-Project` 或路径/凭证项目写入，并做合法性校验）+ 注册自定义 `project` `RequirementKind`（表达式在 policy `any_of`/`require` 里显式声明 `kind: "project"` 或写进通用 `Rules` 对每个方法断言：若请求含 `project_id`/`project_id` 路径参数，必须与 Principal 绑定项目或 `TenantContext` 一致）。用 F-06 `FieldID` 的 `PathValue`/query/body 字段路径解析目标 ID，**不按包名 if-else** |
| `ScopeRuleOf`（`ScopeRuleOf` 对非 `AccessServer` 返回 nil） | 合并后“本人 OR scope”策略下，非 server 标签请求直接漏掉 scope 检查 | 删除 `ScopeRuleOf` 与 `AccessLevel` 五档枚举在运行时的使用。权限判断 100% 由 `grpcapi` `authz.RequirementDecider` 对 `Operation.Policy` 求值完成，应用层不再重复查 scope 串 |

#### 4.3.2 `OptionalPublic` 认证与 `servePublic` 修复（Q-16）

1. 匿名可达（`anonymous: true`）的方法统一走 `OptionalPublic` 语义：
   - **未携带任何凭证** → 注入 nil Principal（或显式 Guest Principal，按文档 RLS 要求由 `GuestPrincipal` 处理），正常进入方法；
   - **携带有效凭证**（合法用户 JWT、有效 API Key、合法 Console session cookie）→ 必须完整走 `finalizePrincipal`：写入 Principal、解析并覆盖 `X-Torchwood-Project`（写入 `TenantContext`）、执行 `ValidateAdminProjectAccess` 等项目成员资格校验；
   - **携带了凭证但凭证无效/过期/被吊销** → **统一拒绝（返回 401）拒绝降级为匿名**（防止攻击者故意带坏 token 绕过已登录态审计，也避免前端旧 token 静默变成访客丢数据）。多凭证同时出现（如既有 Bearer JWT 又有 API Key）按显式优先级取主凭证并在声明不支持混用的端点直接 400/401。
2. 多 session cookie 消歧：写操作与所有 `/v1/auth/*` 端点上同时出现多个会话 cookie 直接返回 401；只读端点按请求目标 `project_id`/`TenantContext` 匹配对应项目的 cookie 名精确消歧，找不到唯一匹配则按未登录处理。
3. 在认证拦截器链上确认注入 `WithAPIKeyFailThrottle`（A 发现 `grpc.go:85` 装配处可能未把 API Key 失败限流器接上——实施时先查 `grpc.go` 实际 builder 链并补注入测试）。

#### 4.3.3 拦截器链序与审计/计量（Q-20）

- **固定链序**：`ClientInfo（含 TrustedProxies 真实 IP）→ Authn → Authz → RateLimit → Validate → Audit（操作审计拦截器） → Usage（计量） → Handler`。
  - 为什么 Authz 必须在 Audit/Usage 业务记录之前：未通过鉴权的调用绝不允许计入成功用量，也不能产生两条审计（当前 `audit.go` 与 `AuthzOnDecision` 可能双写）。规则改为：**Authz 拒绝事件只由统一的授权决策回调 `OnDecision` 写一条拒绝审计**；`Audit` 拦截器只记录进入业务后的调用结果。
  - `Usage` 计量口径：只在业务成功后计量（或按源 API 调用次数的明确定义计量），且 `KindHTTP` 裸路由接入计量时**保持现有计费契约不变**：Storage 分片上传的 chunk 请求不计为多次独立 API 计费调用（在读源码确认现有 `MetricAPICalls`/usage 口径后，对 chunk 上传/文件预览等标记 `SkipUsage` 或沿用原单次计量点，绝不因统一拦截器顺手改变账单）。
- **审计准入白名单（替换 `auditRowEligible` 的 `default: true`）**：默认**不记录成功的读操作**，**记录全部非匿名写操作与全部失败操作**（含 401/403/429 拒绝）；运维级敏感读（如导出项目数据 `:export`）通过显式 `metadata: {"audit": "always"}` 或本仓 `AuditSpec` 白名单开启审计。审计摘要命名空间不再按 `/torchwood.server.v1.` 硬编码前缀判断（改从 `Operation` 描述符稳定读取 service 短名）。
- **启动审计键自检与脱敏**：`auditSilent*` 配置列表在启动 `preflight` 时校验每个键都真实存在于 183 个 RPC 的方法集中（防拼写错误变成永远不匹配的死键）；审计请求体脱敏词表补齐 `password`、`old_password`、`new_password`、`otp`、`code`、`secret`、`token`、`client_secret`、`authorization`（字段名小写归一后子串或精确匹配）。
- `csrf.Config.ErrorWriter`（F-09）与 F-07 `ClientInfoInterceptor.HTTP()` 统一裸 HTTP 与 gRPC 的错误格式和客户端 IP 解析。

#### 4.3.4 Scope 语法统一 `resource:op` 与存量 Key 迁移

- **canonical 语法**：权限 scope 统一为 **`resource:op`**（冒号，如 `databases:read`、`runtime_variables:write`、`leaderboards:admin`）；实例级 scope 的既有格式 `<res>:<id>[.<op>]` 按专用实例解析器识别。
- **修复 `ParseScopeToken` 与 `HasScope`（BUG-08）**：
  - `ParseScopeToken` 先按实例 scope 严格模式（是否含资源 ID 段结构）匹配，不能把简单的 `resource:op` 两段式误拆成“实例 ID”；统一 `ScopeVocabulary` 接受 `:` 分隔并正确校验 `resource` 词表与 `op` 词表；
  - `HasScope` 不能只做字符串相等比较而忽略 scope 匹配语义，统一调用 `scope` 包的匹配函数。
- **Runtime Variables scope 改名与存量 Key 迁移**：源 scope 是 `runtime_vars:read`/`runtime_vars:write`（proto 中写的就是冒号或点号按实测），新契约统一 **`runtime_variables:read`** / **`runtime_variables:write`**。已签发 API Key 落库 `api_keys.scopes`（JSONB 或 TEXT[]，以实际列类型为准）中可能存在旧点号形式或 `runtime_vars:*`：
  - 由于内测可改库，在终态基线之后的部署迁移（或全局 `db/migrations` 数据修正步骤）执行**幂等 SQL 更新**：读取每个 Key 的 scopes 数组，把旧 scope token 逐个映射为 canonical `resource:op` 新 token（`runtime_vars:read`/`runtime_vars.read` → `runtime_variables:read`，其余点号写操作同理映射为冒号，已规范的保持不变），`SELECT` 去重后再写回；提供 dry-run 查询打印变更条数，迁移后 API Key **secret 本身不变，用户不需要重建 Key**（只需部署版本与新词表同步生效，因此 SQL 必须与启用新 scope 校验的代码**同批发布**）。

#### 4.3.5 `InvokeJSON` 重构与裸 HTTP 鉴权单轨

- **`sdk/go/server` 的 `InvokeJSON` 重构**（C 实证它在 `sdk/go/server/invoke.go:40` 附近硬编码 `torchwood.server.v1.` 前缀、`APIKeysService` 黑名单与 `expectedServerMethodCount=166`）：
  - 包名前缀从 client 初始化时的可配置值取（默认 `torchwood.api.v1`），方法查找走 `protoregistry.GlobalFiles` 按 `Service` 全名 + `Method` 名解析 descriptor（找不到再给一次短名模糊匹配报错提示完整名）；
  - 删除 `APIKeysService` 方法黑名单（权限由服务端 `policy` 与 API Key scope 控制，客户端反射库不做越权守门员；`WhoAmI` 这类特殊端点本就允许 API Key 自省）；
  - 删除 `expectedServerMethodCount` 硬编码快照测试，改为基于 `protoregistry` 动态校验调用的方法确实存在且为 unary（Runbook 需要流式时另开流式接口）；
  - `InvokeJSON` 输出 JSON 选项显式统一（与服务端网关一致使用 proto field name 或统一 camelCase——见 §6.2 线格式说明，CLI 打印结果和 Runbook 请求体必须同源）。`torchwood runbook` 内部调用从 `torchwood.server.v1.RunbookService` 改为新包全名。
- **15 条裸 HTTP 路由单轨鉴权（Q-21 + F-03）**：在 `serverhttp` 路由注册处，为每条裸路由显式声明 `KindHTTP` `policy.Operation`（含其精确 `Method`、路径模板、`Policy` 指针指向与对应 gRPC 方法**同一个 `*policy.Policy`**——例如 Storage 文件下载裸路由直接引用统一 `StorageService.GetFile` 的 policy 指针，从根本上保证“同名同权、改一处全生效”），用 `authz.HTTPMiddleware(decider, op, opts)` 包装。支付回调等外部验签路由声明明确的验签要求（其 policy 标注 `anonymous` 但在 handler 首行做渠道签名校验，并在策略测试里断言其鉴权器类型为渠道验签）。启动 `preflight` 用 `policy.Set` 与 `guard.AssertRouteTable`（F-03）断言每条裸路由都有策略条目、无遗漏。

### 4.4 关键模型与契约字段定稿

#### 4.4.1 认证核心 RPC 字段定稿（`AuthService`）

- **`CreateSession`（`POST /v1/auth/sessions`）**：
  - 外层 `policy: anonymous`（源 8 个合并源均允许匿名到达）；外层 Request **必须包含公共 `project_id`**（供各 grant 分支做项目定位，子分支内不再重复声明 `project_id` 以免冲突）。
  - `oneof grant` **7 个分支**（注意：`oauth` 只放登录换 token，不放 link）：`password`、`otp`、`oauth`、`magic_link`、`wechat`、`anonymous`、`mfa`。
    - `oauth` 分支只合并源 `CreateOAuth2TokenSession`（入参 `{provider, code, state}` 或 token 字段按源 `CreateOAuth2TokenSessionRequest` 原字段保留，由 proto 子消息原样内嵌或字段同名平铺，实施时直接引用子 message 复用字段减少平铺错误——推荐每个分支内嵌具体 Grant message 且字段名保持源字段名，例如 `OAuthGrant { string provider=1; string code=2; string state=3; string access_token=4; ... }` 精确按源 `CreateOAuth2TokenSessionRequest` 字段子集，**无 `link` 布尔标志**）。
    - OAuth 发起跳转（`CreateOAuth2Session`/`CreateOAuth2LinkSession`，源返回 `redirect_url`）不在 `CreateSession` 里，放在 `StartChallenge` 的 `oauth_authorize` / `oauth_link_authorize` 分支。
  - 返回 `CreateSessionResponse { User user; TokenBundle tokens; bool mfa_required; string challenge_token; repeated FactorInfo factors; }`——**完整保留源 `SignInResponse` 的 MFA 二步中间态**：当因子校验未完成需要 MFA 时，`mfa_required=true`、返回 `challenge_token` 与可用 `factors`、**不签发 `tokens`**（调用方拿 `challenge_token` 走 `mfa` grant 完成二步登录）。非 MFA 成功登录时写 session cookie（gRPC metadata `set-cookie`）并返回 tokens。
- **`StartChallenge`（`POST /v1/auth/challenges`）**：
  - 外层 `policy: anonymous` + 本地 `branchauthz.Decider`（§4.1.3）。外层公共 `project_id`（除源本身项目上下文明确的端点外统一带上）。
  - `oneof purpose` **7 个分支**（若 **Q-04 选 B**，增加第 8 个 `email_change` 分支，**RPC 总数不变**）：`email_otp`、`phone_otp`、`magic_link`、`email_verify`、`password_recovery`、`oauth_authorize`、`oauth_link_authorize`（`email_change`）。
  - 各分支字段严格对齐源 Request（如 `email_otp` 含源 `CreateEmailOTP` 的 `email`/`locale` 等字段），响应 `StartChallengeResponse { string challenge_id; google.protobuf.Timestamp expire_at; string redirect_url; string user_id; }`（按分支语义只填相关字段；`oauth_*` 填 `redirect_url`，`magic_link` 源行为若无过期时间不可编造零时间戳导致侧信道）。
  - **防账号枚举强约束**：`password_recovery`（以及源本就防枚举的分支）无论账号是否存在，**对外响应字段强制全空（或统一固定结构）**，不填 `user_id`、不填可推断存在性的精确倒计时差异，统一响应耗时与总限流；修复源 magic link 分支若存在的“空时间戳”枚举侧信道。
- **`CompleteChallenge`（`POST /v1/auth/challenges:complete`）**：拆出 `LinkOAuthIdentity` 后只剩 3 个纯 `anonymous` secret 自证分支：`email_verify { user_id, secret }`、`password_reset { user_id, secret, password }`、`email_change_confirm { user_id, secret }`（`project_id` 在外层公共字段或分支内，按源字段保留）。`password_reset` 成功返回空/无 user 信息（与源 `UpdateRecovery` 对齐，不泄露 user 对象），其余按源返回。
- **改密**：`UsersService.UpdateUserPassword`（`PUT /v1/users/{id}/password`）为唯一自助/管理改密入口（`id="me"` 或本人 ID 时必须填 `old_password`；管理面按 policy 免旧密码；改密成功撤销其他会话的语义保留源规则）。`UpdateUser` 不接收 `password`/`old_password`。

#### 4.4.2 `UsersService` 资料字段三态与 `prefs` 规则

- `UpdateUser` 请求字段显式拆为：
  - 本人/管理都可改的资料：`optional string name`、`optional string phone`（如源允许）等；
  - `optional google.protobuf.Struct prefs`（`nil` = 不动；非 `nil` 时默认 **RFC 7386 递归 merge**：key 值为 JSON `null` 删除该键，嵌套对象递归合并）+ `bool replace_prefs`（`true` 时整体替换为传入 map）。全系统只此一种规则，废除“管理面覆写 / 用户面 merge / 空对象不修改”三处黑话。
  - 管理专属字段（仅管理 lane 允许出现在白名单内）：`labels`（map<string,bool> 或源类型，整体覆写，映射 `RoleLabel` ACL 角色）、`status`、`email_verified` 等；普通用户 lane 的 `laneSpec` 白名单不含这些字段，出现即拒绝。
  - 自助改邮箱：`Q-04` 选 B 时不走 `UpdateUser`；若 Q-04 选 A，则仅在 `email` 改变且属于本人 lane 时强制要求 `url`（确认链接跳转地址）并走源 `UpdateAccount` 换邮箱发起流程，管理面改他人 email 是否需验证按源 `UpdateUser` 语义执行。

#### 4.4.3 `DatabasesService.ApplySchemaChanges` 契约定稿（B 定稿版，直接照此写 proto）

```proto
// 位于 proto/api/v1/databases.proto；合并源 server 的 7 个 DDL RPC，恰好 7 个 oneof 分支（无 UpdateAttribute，它是 UpdateCollection 的职责）。
message ApplySchemaChangesRequest {
  string database_id = 1;     // 路径参数（若全局统一 project_id 寻址规则要求带 project_id，按全局规范同号顺延；下方为语义编号示意，写 proto 时统一排号）
  string collection_id = 2;
  repeated SchemaChange changes = 3 [
    (buf.validate.field).repeated.min_items = 1,
    (buf.validate.field).repeated.max_items = 32
  ];
}

message SchemaChange {
  oneof change {
    CreateAttributeSpec create_attribute = 1;
    DeleteAttributeSpec delete_attribute = 2;      // { string key = 1; } 软删 -> deprecated（幂等）
    RestoreAttributeSpec restore_attribute = 3;    // { string key = 1; } deprecated -> active
    RetireAttributeSpec retire_attribute = 4;      // { string key = 1; } 前置必须已 deprecated，物理 DROP 并移出 attrs
    MigrateAttributeSpec migrate_attribute = 5;
    CreateIndexSpec create_index = 6;              // 字段沿用源 CreateIndexRequest：id(源字段名就是 id),type,attributes,orders,distance_metric
    DeleteIndexSpec delete_index = 7;              // { string index_id = 1; }（源 DeleteIndexRequest 字段实测就叫 index_id）
  }
}

message MigrateAttributeSpec {
  string key = 1;
  string type = 2;                        // 必填目标类型白名单：string,email,url,integer,float,boolean,datetime,json,vector（禁 default->TEXT 兜底）
  int32 size = 3;                         // VARCHAR size 0..64000（0 表示 TEXT）
  bool required = 4;
  bool array = 5;
  optional int32 dims = 6;                // vector 维度 2..2000
  optional string default_value = 7;      // 未设置=保持原默认；设置（含空串 ""）=设为新默认
  optional bool clear_default = 8;        // true=DROP DEFAULT；与 default_value 互斥
  bool allow_rewrite = 9;                 // 大表非元数据重写显式确认（配合 Q-26 阈值）
  option (buf.validate.message).cel = {
    id: "migrate_attr.default_exclusive",
    message: "default_value and clear_default are mutually exclusive",
    expression: "!(has(this.default_value) && this.clear_default == true)"
  };
}

message ApplySchemaChangesResponse {
  Collection collection = 1;
  uint64 schema_version = 2;
  uint32 applied_changes = 3;
}
```

> 说明：`ApplySchemaChanges` 的精确 `policy`（含 `resource(databases:write)` 第 3 组）已在 §4.2 表格和 JSON 附件中生成并编译验证通过（原稿摘要漏掉了 `resource` 组）。`AttributeMigration` 异步账本 message 与 `model.DocumentMigration` 随同步 DDL 一并删除清理。源 `DeleteIndex` 字段名确认是 `index_id`（Runbook 映射处已同步写为 `index_id`）。

---

## 5. 存储、RLS、Schema 演进与事件/运行时终版设计

### 5.1 终态迁移基线与物理表结构清理

1. **只 up、两份终态基线**：
   - 全局基线：`db/migrations/000001_baseline.up.sql`（合并现有 12 个全局 up 的终态，删掉历史中间态字段与已退役表），由部署期 **golang-migrate 以 superuser/owner 执行**（`vector` 扩展非 trusted，运行 DSN 无权 `CREATE EXTENSION`）。
   - 项目库基线：`internal/infra/projectschema/`（迁移模板目录内）`000001_baseline.up.sql`，保留 `{{schema}}` 模板替换与单事务 + `pg_advisory_xact_lock` 执行模型。直接 `//go:embed` 单个 `baselineSQL` 字符串，`projectschema/migrator.go` 瘦身为 **~90 行**（删多文件遍历、`ApplyUpTo`、dirty 补写；保留锁与失败回滚）。终态基线直接建最终表——不创建 Functions v1→v4 中“建了后来又 DROP”的 `function_deployments`/`function_variables`/`function_executions` 与 9 个死列，修正 Analytics 硬编码 `2026_09/10` 分区问题（基线内写动态的初始分区创建函数或按建库当前月份起建）。
2. **删除 30 个 `down.sql`**（12 全局 + 18 项目）与 `migrations_cycle_test.go` 等 down 对称测试；全局 grep 修改约 **80 处** `CreateTestProjectThrough(..., 8)` 硬编码迁移版本号的测试调用，统一改为“执行当前终态基线”辅助函数（如 `testutil.EnsureLatestProjectSchema(...)`，不再传数字版本号，未来再加迁移也不用改 80 处测试）。
3. **基线内顺手完成的表结构修正（内测直接建终态，不留兼容视图）**：
   - `projects.internal_id` 改为普通 `BIGINT NOT NULL DEFAULT nextval('projects_internal_id_seq')`（序列单独建，不设 `OWNED BY` identity 隐式行为），并加**列不可变触发器**：
     ```sql
     CREATE OR REPLACE FUNCTION public.tw_immutable_column() RETURNS trigger AS $$
     BEGIN
       -- 若 UPDATE 试图把 internal_id 改为不同值（例如 bun SET col=DEFAULT 烧号），静默保持旧值
       IF NEW.internal_id IS DISTINCT FROM OLD.internal_id THEN
         NEW.internal_id := OLD.internal_id;
       END IF;
       RETURN NEW;
     END;
     $$ LANGUAGE plpgsql;
     -- 在各含 internal_id 的项目引用表/或 projects 本表按需挂载 BEFORE UPDATE 触发器（按烧号根因核实挂点：projects.internal_id 是主键本身，触发器挂在 projects 上防止 UPDATE projects SET internal_id=DEFAULT）
     CREATE TRIGGER trg_projects_internal_id_immutable
       BEFORE UPDATE ON public.projects
       FOR EACH ROW EXECUTE FUNCTION public.tw_immutable_column();
     ```
     （选“静默保持旧值”而非抛错：避免 bun 通用 `Update` 语句生成 `internal_id = DEFAULT` 时整个更新直接报错；用触发器注释和测试明确记录该意图。）
   - **`Runtime Variables` 4 张表与列全称化**（落进全局终态基线）：表名改为 `runtime_variable_sets`、`runtime_variables`、`runtime_variable_heads`、`runtime_variable_versions`；列名含 `var_set_id` 的改为 **`runtime_variable_set_id`**、`var_count` 改 **`variable_count`**（其他列名如 `revision`/`epoch` 已清晰不动），bun model 的 `TableName()` 与字段 tag 同步改；枚举/audit resource 类型字符串同步改。
   - **去 `catalog_collections.physical_name` 冗余列**：物理表名恒等于 `collectionID`（小写 `^[a-z_][a-z0-9_]*$` 天然是合法标识符）。catalog 关联键用真实存在的 **`collection_id`** 列（注意：不是 `id`，B 已纠正源码字段名）——`rls_policy.go` 中 `cc.physical_name = ...` 全部改为按 `(project_id, database_id, collection_id)` 定位 catalog 行（`catalog_collections` 本来就有该唯一键）；删除物理名缓存、导入导出兼容分支和 base32 旧注释。导出 manifest 里不再写 `physical_name`（导入端忽略旧字段的逻辑一并删）。
   - **去 `catalog_migrations` 表**（随属性异步 copy 迁移一并删除）；`tw_secrets` **保持现有 `(purpose, key_hex, is_current)` 双行表结构与部分唯一索引不动**（已测双槽代码复用，不为了省几行去改成单行双列）。

### 5.2 `roles_sig` 终版方案（保留 000004 防伪造底线 + 消除部署陷阱）

1. **为什么保留 HMAC 而不裸用 GUC**：PostgreSQL 自定义 GUC（`app.roles`）没有 ACL，任何能执行 `SET LOCAL` 的角色都能自己改值，因此 `roles_sig`（HMAC 签名 + TTL 180s）确实有必要存在。同时诚实记录边界：`roles_sig` 防的是 GUC 篡改，**防不住完整 SQL 注入下 `tw_authenticator` 通过 `RESET ROLE`/`SET ROLE` 提权到 `tw_system` 成员角色**（见 Q-23）。
2. **唯一同步通道：部署期 owner Job `server roles-sig-sync`**（绝不用运行 DSN，绝不回退运行 DSN）：
   - `cmd/server/main.go` 在解析 daemon flag/Viper **之前**判断 `args[0] == "roles-sig-sync"`，分派到独立函数；
   - 加载配置拿 `jwt.secret`（复用强度校验）→ 读取显式管理 DSN：环境变量 **`MIGRATE_DSN`**（兼容 `TORCHWOOD_MIGRATE_DATABASE_SOURCE`），**强制非空且启动断言它不等于 `data.database.source`**——为空时立即报错退出，**绝不回退到 `TORCHWOOD_DATA_DATABASE_SOURCE`**；
   - 新增窄构造函数 `clients.NewDatabaseFromSource(source, poolCfg, logger)`（只建 PG 连接池，**不 Ping Redis**，迁移/密钥 Job 不应依赖 Redis 在线）→ 30s 超时 ctx 调 `SyncRolesSigKey`（4 条 SQL 包进显式 `db.RunInTx`，注释 `60s` 更正为 `RolesSigTTL(180s)`）→ `db.Close()` → 退出码 0/非 0；
   - CLI `torchwood` 删除 `sync-roles-sig` 子命令与 `cli/admin_roles_sig.go` 直连代码。
   - **编排接线**：
     * `mise.toml` `db:migrate` 任务在 `golang-migrate up` 成功后追加执行 `server roles-sig-sync`（传入 `MIGRATE_DSN`）；
     * `docker/dokploy/docker-compose.yml` 已有的一次性 `roles-sig` 服务改为 `entrypoint: ["/usr/local/bin/server"]`、`command: ["roles-sig-sync"]`，环境变量传 `MIGRATE_DSN: postgres://<owner...>` 与 `TORCHWOOD_SECURITY_JWT_SECRET`（不再借用 `TORCHWOOD_DATA_DATABASE_SOURCE` 变量名塞 owner DSN），保留 `depends_on: db-grants` 和 server/worker `depends_on: roles-sig (condition: service_completed_successfully)` 链条；
     * Helm/K8s 场景放 release migration Job（`post-install,post-upgrade` hook 或 init Job）。
3. **PreStart 只读自检（消除“忘跑 Job 导致文档静默不可见”陷阱，但绝不写密钥）**：
   - 位置：`bootkit.NewPreStarts` 第一项（先于全项目 schema 扫描），使用受 signal 取消的根 `ctx`，只发一次只读事务 RTT。
   - 原理：不查“进程内 key 是否等于 DB current”（滚动换钥窗口里旧实例 key 在 `previous` 也是健康的！），而是**验证“DB 是否接受我当前派生 key 签出的 sig”**（复用 `000004:220` 已授给 `tw_authenticator`/`tw_system` 的 `tw_sig_match()`，无需给运行角色 `tw_secrets` 任何表 SELECT 权限）：
     ```sql
     BEGIN;
     SET LOCAL ROLE tw_system;
     SELECT set_config('app.tenant', '1', true),
            set_config('app.roles', 'roles-sig-selftest', true),
            set_config('app.roles_sig', '<Go 进程用本地派生 key 调 SignRolesSig 的结果>', true);
     SELECT public.tw_sig_match();  -- 必须为 true
     COMMIT; -- 或 ROLLBACK；SET LOCAL 与 set_config(..., true) 随事务结束零残留
     ```
   - 返回 `false` 或函数不存在时立即中止启动，错误文案明确写出处置方法：`roles_sig verification key mismatch or not seeded; run global migrations and deploy job 'server roles-sig-sync' with MIGRATE_DSN before starting`。
4. **为什么保留双槽 `previous`**：换 `jwt.secret` 时用户 JWT 本身会失效（单 secret `Keyfunc`，无 `jwt.previous_secret`），但 **API Key 鉴权不依赖 `jwt.secret`**！K8s/compose 滚动重启期间，还没重启的旧 Pod 仍用旧派生钥给 API Key 请求签 `roles_sig`；加上 `exp` 在事务注入时固定为 `now+180s` 的在途签名尾巴，`previous` 槽位让旧 Pod 在剩余生命周期内继续通过验签，且不延长 `exp`（000004 先判 `exp >= now`），到期自然失效。换 `jwt.secret` 的全量重登窗口是否接受见 **Q-25**。

### 5.3 `DocumentsService` 统一 RLS 权限矩阵与 RLS 内核修正

#### 5.3.1 权威连接角色与 GUC 注入矩阵（替换原稿 §4.2.1）

统一 `DocumentsService` 后，所有文档 CRUD/聚合/事务进入同一个事务辅助函数 `withDocumentTx(ctx, principal, ...)`，按下表决定 `SET LOCAL ROLE` 与 GUC（`SET LOCAL ROLE` 在 `db.RunInTx` 事务内执行，提交/回滚自动失效，归还连接池前断言无 `app.*` GUC 泄漏——可用 `RESET ALL` 兜底但优先靠 `SET LOCAL`/`set_config(..., true)` 事务局部性保证）：

| 调用主体（由认证 Principal 判定，不看 RPC 名字） | `SET LOCAL ROLE` | `app.roles` GUC | `roles_sig` HMAC | RLS 行为与行可见范围 |
|---|---|---|---|---|
| **匿名调用者**（仅 `GetDocument`/`ListDocuments` 公开读等允许匿名到达的接口） | `tw_app` | `guest`（或空角色集，以 `GuestPrincipal` 现有角色约定为准） | 正常签（含空/访客角色） | **强制 RLS**（公开读权限由 collection `read` 权限与 `_acl` 的 `guest` 标签决定） |
| **终端用户 JWT / 用户 session** | `tw_app` | 用户角色集合（如 `users` + `user:<id>` 及团队角色等源角色展开） | **必须签**（验 `app.roles_sig`） | **强制 RLS**：`tw_visible` / `tw_coll_allows` 按 `_acl` 与 catalog permissions 判定；叠加 `_tenant = public.tw_tenant()` |
| **API Key（任何 scope！）** | `tw_app` | 含 `keys`（及 Key 专属角色 `key:<id>` 等按源展开） | **必须签** | **永不 bypass RLS**（`PlatformAdmin=false`）。可见范围受 Key 关联 project 的 schema/表绑定与 `_tenant` + RLS 双重约束；Key 的 `scopes` 只决定**能不能调这个 API 方法与做管理操作**，不改变文档行 RLS 角色为 owner！ |
| **Console owner/admin session 或平台 admin JWT（具平台管理权限）** | 按现有管理通道 `tw_system`（业务写）/ owner（DDL） | 管理角色集（仅用于审计/函数判断） | 视通道而定（`tw_system` BYPASSRLS 不需 `tw_app` 的 sig） | 仅平台管理员管理面 bypass RLS（`PlatformAdmin=true`）；**仍强制按请求的 `project_id` 绑定到对应项目 schema 物理表与 `_tenant` 上下文**，不允许跨项目混查 |

- **纵深防御补 `_tenant`（BUG-高危边界，见 §2 与 B §0.2）**：现有 4 条 RLS policy 只看 `tw_visible`/`tw_coll_allows` 没核对行的 `_tenant` 是否等于当前 GUC 绑定租户 `tw_tenant()`。在每个项目的 schema 都 `GRANT USAGE ... TO tw_app` 的前提下，若出现跨 schema SQL 注入，A 项目合法 roles 签名可能在 B 项目表上通过 ACL 检查。终裁在复合 RLS InitPlan ctx 中加入 **`_tenant = public.tw_tenant()`** 等值条件（对所有非 BYPASSRLS 角色强制成立，把跨租户行匹配焊死在 DB 层）。
- **关于 `tw_authenticator` 连接池**：内测不拆双连接池（拆池需 +600~1000 行并破坏同事务内 `SystemPrincipal` 尾随读回一致性 D5），靠上述 RLS 纵深与最小表权限收敛，残余 DSN 泄漏提权边界在 **Q-23** 显式拍板、GA 前专项拆。
- **`tw_set_document_acl` 与 `25P02` 纪律（BUG-03 根治）**：
  - 函数改为内部先断言调用者对目标文档具备 **`update`** 权限（而不只是 `tw_visible` 可读），不满足时返回 `n=0`，Go 侧把 `n==0` 精确映射为 `codes.PermissionDenied`（不能笼统落成 `NotFound` 或 `Internal`）；
  - PG 事务一旦报错进入 aborted 状态（SQLSTATE `25P02`），**当前事务内绝不能再发任何 SQL（包括恢复身份或重试）**——必须直接回滚该事务并向上返回原错误；连接归还池只依赖连接池自身的 rollback/reset 机制，并加测试断言连续多次失败后从池里取出的连接 `current_role` 与 `app.roles`/`app.roles_sig`/`app.tenant` 全部为零残留。

#### 5.3.2 RLS InitPlan 与 policy SQL 优化

- 现状：`rlsPolicySQL` 的 `tw_select` 含 **9 个 SubLink**，`tw_update`/`tw_delete` 各 4 个，且外层 `fastPath` 条件与 `tw_visible` 经布尔代数分析存在冗余（可用真值表穷举证明）。
- 优化：定义 PG 复合类型 `tw_rls_ctx`（包含当前 roles 数组、tenant、目标行 `_acl` 判定所需上下文或一次性算出的权限结果），在 policy 表达式里用**单个标量子查询**构造一次 `ctx`（一次调用 `tw_roles()` 拿到签名验证后的角色，一次读 catalog 行权限配置），再把行级判断放进一个薄 SQL/plpgsql 函数 `tw_doc_visible(ctx, row_acl)`。使 **SELECT/INSERT/UPDATE/DELETE 每条 policy 严格只有 1 个 InitPlan**（`EXPLAIN (COSTS OFF)` 断言 SubPlan/InitPlan 数量 = 1）。
- 等价性验证：迁移测试里对旧 policy 表达式与新表达式在穷举的（角色组合 × 权限位 × `_acl` 组合 × `_tenant` 匹配/不匹配）真值表上用 `IS DISTINCT FROM` 对拍，要求 100% 结果一致（并跑现有全部 RLS 隔离集成测试与 `ExplainInitPlanGate`）。

### 5.4 Schema 演进内部终版（同步属性 + 在线索引 CIC + 软删闭环）

#### 5.4.1 `ApplySchemaChanges` 执行器规则（严格落地 B §6.3）

1. **前置批类型校验**：`changes` 必须 1~32 项；若同时含属性类分支（前 5 种）与索引类分支（后 2 种）→ 直接返回 `InvalidArgument`（域码 `CATALOG.DDL_MIXED_BATCH_UNSUPPORTED`），提示拆成两次调用（因为 CIC 必须在事务外执行，混批无法给出干净 ACID 语义）。
2. **纯属性批（1~32 项）单事务全或无**：
   - handler 总 deadline `50s`；用 **`withOwnerTx`（`tw_owner` 表所有者角色跑 DDL）** 开事务，进事务后**第一条 SQL** 固定为：
     ```sql
     SET LOCAL lock_timeout = '5s';
     SET LOCAL statement_timeout = '45s';
     SET LOCAL idle_in_transaction_session_timeout = '20s';
     ```
     （严格满足 `45s` statement_timeout < `50s` handler deadline < `60s` pgdriver ReadTimeout，保证超时由 PG 服务端干净触发回滚，而不是 Go 驱动盲断连接。）
   - 集合级互斥：`SELECT pg_advisory_xact_lock($1::int4, $2::int4)`（key 为 `schema + '.' + collection_id` 的 FNV-1a 确定性哈希，用 xact 事务锁而非会话锁，提交/异常断连 PG 内核自动释放零泄漏）+ `SELECT ... FROM catalog_collections ... FOR UPDATE`。
   - **内存预演状态转移**：在 Go 内存里对当前 `attrs`/`indexes` 切片依次应用 1..N 个变更的合法性检查和状态变化——全部预演通过后才逐条执行对应物理 DDL，最后一次性 `UPDATE catalog_collections` 写回 `attrs`/`indexes` 和递增 `ddl_seq` 并提交。预演阶段任何一步失败直接返回错误回滚事务（**一条 DDL 都没执行**），因此**永远不需要 `migrating` 状态、`catalog_migrations` 游标表、崩溃 `resumeTask` 恢复器**。
   - 7 个分支的具体规则（含与 `Runbook` 语义的严格对齐）：
     * `create_attribute`：`safeNameRe` 校验 key；不得与现存 `active` 或 `deprecated` 属性重名（若同名已 `deprecated` 则拒绝并提示先 `restore` 或 `retire`，防复用残留列）；校验类型/`size`/`array`/`vector dims`；`required=true` 且未给默认值时拒绝加列（沿用源规则）。`ADD COLUMN` 后增量执行 `GRANT INSERT (<col>), UPDATE (<col>) ON <tbl> TO tw_app`（SELECT 已由表级授权覆盖）。写入 `attrs` 时 `status="active"`。
     * `delete_attribute`（软删）：**幂等**（不存在或已是 `deprecated` 直接成功返回无变化）；置 `status="deprecated"`，不动物理表。
     * `restore_attribute`：条目不存在 → `NotFound`（提示改用 `create_attribute`）；已 `active` → 幂等成功；`deprecated` → 恢复 `active`。
     * `retire_attribute`：前置硬门禁 = 条目存在且 `status=="deprecated"`（否则返回 `FailedPrecondition`，提示先 `delete_attribute` 软删观察）。物理删列：① 先从 `indexes` 筛出引用该列的 catalog 索引项，逐个显式 `DROP INDEX IF EXISTS <schema>.<idx>` 并把剩余索引写回 catalog；② 执行 **`ALTER TABLE <tbl> DROP COLUMN IF EXISTS <col>`（去掉源代码里的 `CASCADE`）**——若列被未登记视图/约束依赖，PG 报 `2BP01` 映射为 `FailedPrecondition` 并整事务回滚，绝不静默删掉用户自建依赖对象；③ 从 `attrs` 数组中**移除该条目**（不写 `retired` 占位符）。
     * `migrate_attribute`：条目不存在 `NotFound`；`deprecated` 状态拒绝（`InvalidArgument`，提示先 `restore`）；单事务同步 `ALTER TABLE ... ALTER COLUMN TYPE <pgtype> USING <expr>`（或仅改 `SET/DROP DEFAULT`、`SET/DROP NOT NULL`）。`USING` 表达式**绝不接受用户传入 SQL 字符串**——只允许内部按 `(srcPGType, dstPGType)` **白名单映射表**生成受控转换表达式（如同族数值扩宽直接隐式/显式 cast 列名标识符、文本转数值用受控 `NULLIF` 清洗 + cast 等），不在白名单内的类型对直接返回 `InvalidArgument` 说明支持矩阵。`optional→required` 在加锁后先 `SELECT 1 FROM <tbl> WHERE <col> IS NULL LIMIT 1` 预检，存在 NULL 且无默认回填值时直接返回 `FailedPrecondition`（不用等 45s 超时才报错）。
3. **纯索引批（1~32 项）走在线 CIC，同步等待终态返回**：
   - 每个 `create_index` 沿用源码已有的两阶段 CIC（事务 A 写 catalog 索引 `status=building` + CAS `ddl_seq` → 事务外独占 `*sql.Conn` 执行 `CREATE INDEX CONCURRENTLY IF NOT EXISTS` → 事务 B 置 `active`；失败清理 INVALID 索引并置 `failed`）。但在公开 RPC 层面**同步循环/等待直到该索引进入 `active` 或 `failed` 终态后才返回**（接口层同步、失败明确报错，调用方/Runbook 不用理解 `building` 中间态）。
   - domain `Index.Status` 与 `IndexStatusBuilding`/`IndexStatusFailed` **保留**用于崩溃中断恢复：`schema_reconcile.go` 的索引恢复扫描保留其“清理超时而 INVALID 的残留 CIC 索引、把卡死 `building` 行恢复可重试/标记失败”的能力，但**删掉自动 `DROP TABLE` 幽灵物理表之类的危险自动破坏逻辑**（漂移排障改为只读报告，必要时由显式运维端点执行白名单修复）。
   - `create_index`/`delete_index` 不在 proto `Index` 暴露 `status`；同步返回给调用方的 `Collection` 里 `indexes` 均为已完成生效的索引（若批内某项 `failed`，整次调用返回错误及当前最新 `Collection` 状态或错误详情，记录明确可重试语义）。
4. **列级 GRANT 与 RLS 纪律**：`create_attribute` 只增量 `GRANT INSERT/UPDATE` 新列；`delete`/`restore`/`migrate` 不动 GRANT（不单独 REVOKE，防被 `refreshColumnGrants` 模板重授冲掉；写保护由 §5.4.3 白名单承担）；`retire` 物理 DROP 后 PG 自动回收 ACL；**7 个操作一律不重建 RLS policy**（policy 表达式不引用业务列，无漂移）。同时修 BUG-10（`lock_timeout` 会话参数泄漏）和删掉启动时无条件全表 `refreshColumnGrants` 重授（改为 DDL 变更点增量执行，必要时运维显式触发对账）。

#### 5.4.2 缓存一致性护栏（commit 后才失效 + 跨实例广播 + `42703` 自愈）

- 本地 `vectorColumns`（向量列缓存）加 **30s TTL**（防任何广播丢失造成无限期脏缓存）；
- catalog 表（`catalog_collections`）挂 AFTER UPDATE 触发器发 **`pg_notify('tw_cache_inval', ...)`**（PG NOTIFY 随事务 commit 才投递，天然保证“commit 后才失效”，回滚不误广播），各 API 实例用 F-20 `pgnotify`（或本仓 LISTEN 循环）收到后清除对应 `(project, database, collection)` 的 catalog/列缓存；断线重连成功回调里执行**全量本地缓存清空兜底**；
- 本地缓存失效在 `ApplySchemaChanges` commit 成功后立即执行（本实例零窗口），跨实例窗口由 NOTIFY（毫秒级）+ 30s TTL + **`42703`（undefined_column）自愈重试 1 次**兜底：若业务查询因旧缓存引用了刚被 `retire` 删掉的列触发 PG `42703`，捕获该特定 SQLSTATE（且仅当错误列名命中当前缓存的列集合时）→ 强制刷新该集合 catalog 缓存并在**全新事务**中重试一次（不在 aborted 事务里重试！）。

#### 5.4.3 `deprecated` 属性三层严格屏蔽（补 5 处缺口，~120 行）

保留 catalog 软删（不动物理列、不动 GRANT），在以下位置统一走**同一个“活跃属性集合（`status=="active"`）”过滤器**：
1. **写路径白名单（治本）**：`buildInsertParts`/`buildUpdateParts` 不再只校验 key 的标识符语法，而是**严格校验 `key ∈ activeAttrs` 集合**（`_acl` 等系统通道除外）。遇到 `deprecated` 属性 key 返回领域错误 `ErrAttributeDeprecated` 并映射为 gRPC **`FailedPrecondition` 或 `InvalidArgument`**（绝不落成 `Internal` 500/Unknown）；`PlatformAdmin`/`System` 短路分支同样校验 `activeAttrs`（管理面要改已软删列的值，必须先 `restore_attribute` 恢复）。
2. **读投影与事件载荷剥离**：保留现有 Get/List/KNN 的 `deprecated` key 剥离（虽然物理 SQL 用 `to_jsonb(d.*)` 取了整行，但出口 Go map 序列化前统一 `stripDeprecated(data, activeKeys)`，列不被 REVOKE SELECT 就不会破坏 `to_jsonb`）；**补齐 Bulk 写后事件载荷**与**历史 outbox / `ListChanges` / WS 实时重放事件载荷**的 `stripDeprecated`（历史事件 payload 里可能含后来才被软删的 key，出网关/WS 前按当前 collection 的 `active` keys 再过滤一次，或在物化/重放出口统一脱敏）。
3. **查询与聚合白名单**：`Filter` 字段引用校验与 **`AggregateDocuments` 的 `agg.Field` / `groupBy` 字段校验**统一拒绝 `deprecated` 属性（含 Bypass/管理主体，除非显式运维诊断接口）；由于 Filter 输入已按 Q 设计改为 typed filter AST，字段白名单检查只需写在一处 AST 遍历器里。

### 5.5 事件链终版：PG 物化扇出 + WS RealtimeTailer（去 `torchwood:events` 总线 Stream）

#### 5.5.1 为什么终裁去总线 Stream（而不是保留 Stream 修 bug R1）

A（igniti 视角）建议保留 `torchwood:events` Stream 修 bug（方案 R1），B 在交叉验证中核查现有 Stream 代码后否决了 R1，核心理由是**状态源太多、互相矛盾**：
- 现在的实现同时维护 **PG outbox 表 + Redis Stream 条目 + Stream PEL（待确认列表）+ 自管 Redis Lua `maxSeq` 水位键 + outbox 水位补投扫描**五套进度状态；而实际运行中 `maxSeq` 是跨多消费者乱序取最大值的（慢的消息还没处理，`maxSeq` 已经越过它），PEL 回收又是另一套时间逻辑，两边互相打架。
- `XTRIM MAXLEN ~100k` 会裁掉还没 ACK 的 PEL 条目；`SweepIdleGroups` 会误删组后 `$` 重建漏掉留存区间；多实例交叉回写 `published_at` 又与 24h 清理条件耦合。
- 要把 R1 修到“数学上不丢不重且支持多实例故障接管”，得重写选择性延迟重投 ACK、可证明连续水位、XTRIM 与 PEL 联动保护、组隔离与补投对齐，保留的 1,920 行骨架还要**净增 450~650 行**补丁代码，最后运维仍要交叉核对 PG outbox、Redis `XPENDING`/`XINFO`、Stream 首 seq 和 2 个 Lua 水位键共 6 处。
- **PG 物化方案（内测裁剪版）**把“谁该收到这件事”收敛为**一个 PG 事务内**完成“锁游标行 → 读 outbox → 匹配 → 插入业务投递表（唯一约束幂等）→ 更新游标” → 提交。提交后就算进程立刻崩溃，业务投递表里已经有持久化任务行，由已有的业务投递循环继续跑；外部 HTTP/函数执行慢也只影响对应任务行，**绝不阻塞游标推进**。终裁估算净减生产代码 **约 -1,000 行**（-850 ~ -1,100 区间），只新增 **1 张小表（初始 2 行）**，排障只需看 PG 的 4 张表。

**保留不动的 Redis 职责**：OTP/MFA/OAuth state/nonce、refresh token 轮换、限流计数，以及**函数执行队列 Stream `torchwood:queue:functions-invocations`**（那是任务队列，不是多订阅者事件总线）。

#### 5.5.2 游标表与扇出循环（`role=worker|all` 运行）

```sql
CREATE TABLE public.event_fanout_cursors (
    group_name TEXT PRIMARY KEY,                 -- 仅两行：'webhooks' 与 'functions-triggers'
    last_seq   BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
INSERT INTO public.event_fanout_cursors (group_name, last_seq)
SELECT g, COALESCE((SELECT MAX(seq) FROM public.document_events_outbox), 0)
FROM (VALUES ('webhooks'), ('functions-triggers')) AS v(g);
```

- 砍掉 data 原提案的“16 分片”复杂度：内测每组 1 行游标足够。`FanoutService`（作为 igniti Unit 注册，只在 `role=worker|all` 启动）内含 2 个独立 goroutine 循环（`webhooks` 组、`functions-triggers` 组各自独立，互不阻塞）。
- 唤醒源：复用 outbox 现有 AFTER INSERT `pg_notify('tw_outbox', ...)`（fanout 循环 LISTEN `tw_outbox` + **500ms** 兜底 ticker）。每轮：
  1. 开事务，`SELECT last_seq FROM public.event_fanout_cursors WHERE group_name=$1 FOR UPDATE SKIP LOCKED`（多 worker 副本抢同一组时，抢不到行锁的副本直接跳过本轮 sleep；任一时刻每组至多一个实例在物化）；
  2. **同一事务内**读两个区间（解决 `seq` 非提交序的晚提交空洞）：
     - 回扫区间：`WHERE seq > GREATEST(c - 2000, 0) AND seq <= c ORDER BY seq ASC LIMIT 8000`（数学上区间最多 2000 行，`LIMIT 8000` 永不截断）；
     - 前沿区间：`WHERE seq > c ORDER BY seq ASC LIMIT 500`（满批 500 时单轮最多连拉 4 页共 2000 行，游标只推进到本轮实际处理的最大前沿 seq，**绝不跳页**）；
  3. 在内存中匹配订阅/触发器规则后，调用**感知当前事务 `ctx` 的仓储插入**写入 `webhook_deliveries` / `function_invocations`（全部 `ON CONFLICT` 幂等吸收回扫区间的重复行）；
  4. 更新 `event_fanout_cursors.last_seq = max(c, 本轮实际处理的最后前沿 seq)` 并提交（提交即释放行锁）。
- **错误处理纪律**：物化 SQL 失败/连接瞬态错误 → **整个事务回滚，游标不动**（彻底消灭 BUG-06 的“失败仍推进水位”）；仅对**确定性毒消息**（如 payload `UnmarshalEnvelope` 失败且重试无意义）在同事务内把该事件 UPSERT 写入 `document_events_outbox_dead` 死信表后跳过并正常推进游标（毒行不卡死全组）。回扫重叠带来的重复物化全部靠目标表唯一约束去重。

#### 5.5.3 Webhooks 物化与首投提速

- 复用现有 `SubscriptionIndex`（15s 快照刷新保留在 worker 角色，残缺快照不替换好快照）；fanout 事务内直接调用接收事务 ctx 的批量仓储插入 `webhook_deliveries`，靠既有唯一索引 **`webhook_deliveries_idem (webhook_id, event_id)`** 做 `ON CONFLICT DO NOTHING`。
- **首投延迟优化**：源码当前 `webhookScanInterval = 1m`（`worker/worker.go:67`）导致无周期 tick 时新建 delivery 最长等 1 分钟才被发送！而若简单把 interval 改成 2s 又会触发 `Periodic` 的 `budget(50s) < interval` panic。终裁解法：把 Webhook 发送循环从固定慢周期拆为 **`webhookWakeLoop`（事件驱动：监听 `webhookWake` channel（容量 1 非阻塞信号）+ 30s 兜底 ticker）**——fanout 事务 commit 成功后非阻塞写一下 `webhookWake` 让发送循环毫秒级被唤醒，单轮执行 budget 设为 10s（小于 30s 兜底间隔），原 `webhook-prune` 清理仍保留为独立低频周期任务。这样首投延迟从最长 60s 降到亚秒级，同时满足周期骨架预算约束。

#### 5.5.4 Functions 事件物化、平台幂等与队列不丢（BUG-04/05 根治）

1. 表与数据列：`function_invocations` 增加 `queue_payload TEXT NOT NULL DEFAULT ''`（存序列化好的完整队列消息 JSON）。注意：源码历史索引名可能是 `function_executions_client_idem_key`，但它实际建在当前的 **`function_invocations`** 表上，实施时以数据库 `information_schema` 实际索引定义为准确认其包含 `(project_id, function_id, invoking_user_id, client_idempotency_key) WHERE client_idempotency_key <> ''`。
2. `internal/app/functions` 新增导出方法 `MaterializeEventInvocations(ctx, items []EventInvokeItem) (enqueued [][]byte, err error)`：
   - 抽取现有 `invokeInternal` 的非网络校验为私有 `validateAsyncInvocation`（`fn.Enabled`、`TargetURL` 非空、32KB `DataLimitBytes`、JSON object 校验）供两条路径共用，防校验规则漂移；
   - 每个命中触发器生成确定性 **`IdempotencyKey = "event:" + triggerID + ":" + ev.EventID`**（同时补到 `InvokeTriggerCommand`/`InvokeCommand` 使非物化旧路径也具备幂等）、确定性主键 **`uuid.NewSHA1(namespace, []byte(projectID+"|"+triggerID+"|"+eventID))`**、显式写入 `TimeoutSeconds = fn.TimeoutSeconds` 快照列、`InvokingUserID=""`；
   - 把完整 `queueMessage`（`Source`/`Data`/`EventAxis`/`TriggerEnvelope` 等字段与原 async 入队结构逐字节一致）序列化存入 `queue_payload`；
   - **事务内只写 PG，绝不发 Redis**！批量 `INSERT ... ON CONFLICT (...) DO NOTHING RETURNING id, queue_payload`，只对真正新插入的行把 payload 收集进 `enqueued` 返回值。
3. commit 后投递与崩溃恢复：
   - `MaterializeEventInvocations` 所在事务提交成功后，fanout runner 遍历 `enqueued` 调 `queue.Enqueue(ctx, QueueFunctionsInvocations, payload)`；
   - **若 commit 后进程崩溃或 Redis Enqueue 失败**：由新增**重入队清扫器**（每 10s 一轮，PG advisory lock 防多 worker 并发重扫，单批 `LIMIT 200`）捞 `status='queued' AND queue_payload <> '' AND updated_at < now() - interval '15 seconds'` 的行重新 `Enqueue`，成功后把 `updated_at` 推到当前时间（作为 15s 重投退避节流标记，避免对已投递但未被消费的行每 10s 无限重复 Enqueue）；消费端收到重复消息由既有的 **`queued → running` 原子 CAS 闸门**吸收（只有一个消费者能抢成 `running`）；
   - 修正孤儿恢复 `RecoverOrphanInvocationsInProject`：`status='running'` 超时的照旧标 `failed`；`status='queued'` 且 `queue_payload <> ''` 超时的**不标 `failed`**，留给重入队清扫器重投；仅对历史遗留 `queue_payload=''` 的旧 `queued` 行保留原超时标失败兼容。
4. 执行端双 ctx 与失败回写（F5/F6/BUG-04）：把队列消费拆为 `intakeCtx`（drain 时立即取消，停止 `Dequeue` 拉新消息）与 `execCtx`（执行中任务用，Shutdown 预算内收尾）；`failInvocation` 改用 `context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)` 写库，且写库失败必须作为 `error` 向上返回，**禁止吞错后 `ackDone()`**；若执行被取消未完成，`release`（状态 `running→queued`）同样带 5s `WithoutCancel` 短超时写库成功后**不 ACK**（等下次领取/重投机制接管，不再干等 15 分钟 PEL）。同步修 `billing.go:44-61` 吞取消空转逻辑。

#### 5.5.5 实时 WS 扇出（`RealtimeTailer`）与 `:changes`/重放一致性

- **每个 `role=api|all` 实例跑 1 个 `RealtimeTailer`**：专用连接 `LISTEN tw_outbox`（NOTIFY 只作唤醒信号）+ **1s** 兜底 ticker（比现 5s 快，且去掉 OutboxWorker 搬运 XADD 环节后典型 WS 推送延迟从 15~50ms 降至 5~20ms）。实例内存游标 `cursor` 启动时取 `COALESCE(MAX(seq),0)`（实例启动前的历史补偿交给客户端 `last_seq` 重放，保持源语义）；收到唤醒后按同样 overlap 逻辑查 outbox → 过实例内 `seenEventIDs` **20,000 容量 LRU** 去重 → `UnmarshalEnvelope` 回填 `ev.Seq` → `Hub.Dispatch(ev)`。
- **不做多实例各自回写 `published_at`**（砍掉 Stream 后 `published_at` 字段失去搬运语义）：outbox 清理改为按新增 `ingested_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()` 时间窗清理（如 `WHERE ingested_at < now() - interval '24 hours'`，保留窗 24h > 重放承诺窗 1h；建 `ingested_at` 索引）。`outboxPending` 监控指标改看 `seq > (SELECT last_seq FROM event_fanout_cursors WHERE group_name='webhooks')` 的未物化积压数。`published_at`/`dispatched_at`/`attempts` 等纯 Stream 搬运列在基线里保守保留不写入或清理（推荐基线直接清理掉 `published_at` 回写逻辑，列可保留兼容 SQL 或删除，选删除并在基线清理最干净）。
- **Hub 与 `ListChanges` 修正**：
  - `internal/infra/realtime/hub.go` `dedupMax` 从 `4096` 提高到 **`32768`**（4096 在 5 分钟 `dedupWindow` 下每秒 13.6 ev/s 就会被挤穿）；
  - `ListChanges` 改为在**单个只读 `REPEATABLE READ` 事务**内执行游标校验 + 全部 `scanChanges` 分页读取，消除跨多页的快照偏移；
  - **缩短 `seq` 悬挂窗口**：`seq` 在 INSERT 时分配，长事务握着低 `seq` 迟迟不 commit 是“低 seq 晚到”的根因。优先在 **`execute-tx` 与 `Bulk` 大事务**（最主要的批量来源）内把 outbox 事件收集到事务 ctx 的 slice，在业务 fn 成功返回后、真正 `COMMIT` 前统一批量 INSERT（约 40~60 行改造），把 `nextval` 到 `COMMIT` 的时间差压到毫秒级；
  - **诚实边界**：在不引入 PG 全局提交序分配器的前提下，无状态 `GET :changes?since_seq=` 对“任意长时间不提交的悬挂事务”无法做到数学 100% 不漏低 seq——API 文档与 SDK 文档必须明确写出这一点。补偿策略：① 实时推送由 tailer overlap 窗（W=2000）+ 客户端 `event_id` 去重保证；② WS 断线重连 `last_seq` 重放：**在双 SDK 尚未上线 `event_id` 去重前，重放查询下界保持精确 `SinceSeq=last_seq`（不要直接放大到 `last_seq-1000`）**；待 Q-27 的双 SDK 去重上线后，再把 WS 重连重放下界放宽为 `max(0, last_seq - 1000)` 并用 `EndReplay(seen)` 与客户端去重彻底焊死重连窗口的迟到事件；③ 建议对一致性极敏感的增量消费者使用带 overlap 拉取的 SDK 订阅器或定期全量对账。

#### 5.5.6 `OutboxService` 两个死信 RPC 原样保留（不改 proto）

- `document_events_outbox_dead` **保持 `event_id` 单主键与原列不动**（不采纳给死信表加 `consumer_group` 改复合主键的建议，避免与 `DeadLetter` proto 字段 1..8 和 `ReplayDeadLetterRequest.event_id` 冲突）。死信唯一来源变为 fanout 物化时的**确定性毒消息**。
- `outboxRepo.ReplayDeadLetter` 重写：事务内 `FOR UPDATE` 锁死信行 → 反序列化原 `Envelope` → 在**同一事务**中调用 `FanoutService.MaterializeSingleEvent(txCtx, env)` 对 `webhooks` 和 `functions-triggers` **两组各幂等补物化一次**（已经投递/执行过的组被 `(webhook_id,event_id)` 和 `client_idempotency_key` 唯一约束自动 `ON CONFLICT DO NOTHING` 吸收；只有之前失败没物化成功的组会真正补建任务）→ 删除该 `event_id` 死信行 → 提交后把新产生的 `queue_payload` 发 Redis 队列。这样用户点“重放这条死信”的语义就是“把这条事件该补的投递补齐”，简单直观且无副作用，两个 RPC 的鉴权与 proto 完全不变。

### 5.6 进程拓扑、启停时序与周期任务终版

#### 5.6.1 二进制、角色与包结构

- **保留 2 个二进制**：
  1. `/usr/local/bin/server`（`cmd/server`）：守护进程 + 运维子命令（支持 `--role=api|worker|all` 和 `server roles-sig-sync` 等）；
  2. `/usr/local/bin/torchwood`（`cmd/torchwood`）：纯管理/Runbook/导入导出 CLI。
- **退役 `cmd/worker` 目录和 `/usr/local/bin/worker` 二进制**：`Dockerfile` 删掉第三次 `go build` 和 `/out/worker` COPY（只构建 `server` 与 `torchwood`）；`docker/dokploy/docker-compose.yml` 的 worker 服务改为 `entrypoint: ["/usr/local/bin/server"]`、`command: ["--role=worker"]`，且 server 服务显式 `command: ["--role=api"]`（避免生产 Dokploy 的 server 容器因默认值偷跑后台扣费循环）。
- **`--role` 规则**：支持 `--role=api|worker|all`（环境变量 `TORCHWOOD_ROLE` 同效，flag > env > 配置），flag 默认 **`all`**（本地 `go run ./cmd/server` 零配置全功能可跑），生产编排显式指定。
- **代码落点**：worker 装配下沉到新包 **`internal/workerapp`**（暴露 `RegisterAll(container *appContainer) ...` 或纯构造聚合函数返回 Unit 列表、drain hook 和 health tracker），`cmd/server` 按 role 调用 `workerapp`；原 `worker/import_guard_test.go` 与 `TestWorkerDepsGraph` 改为对 **`internal/workerapp`** 跑 `go list -deps` 边界检查，保证 worker 代码不反向依赖 server gRPC transport 层。
- **去 Wire 与本仓装配**：保留 igniti 管理生命周期，`wireApp` 原本只返回一个 `*serverAssembly` 结构体——改为手写 `buildAssembly(cfg, role)` 顺序调用构造函数（构造函数签名基本不变，删除 19 个 `provides.go` 的 `wire.NewSet` 转发和 `wire_gen.go`/`mise run wire:all`）。构造阶段**只做对象实例化，不 `net.Listen`、不跑迁移、不 `OnStart` 重活**。

#### 5.6.2 配置加载终版（保留 `config.proto` 与所有 getter，桥接 `contrib/config`）

- 几百处 `cfg.GetPayments().GetStripe()` 调用零改动，配置结构仍是 pb（`config.proto` 保留）。
- 废弃 `viper`/`mapstructure`（含 `WeaklyTypedInput` 吞非法 int、时长 string 下游静默 fallback、漏 `SetConfigName` 只认 `config.yaml` 等问题）与进程内 `godotenv.Load()`（`.env` 只由 mise 和 docker compose 两处加载，统一规则：`mise` 已加载 `.env` 时二进制不再二次加载，消除“谁覆盖谁”特例）。
- **桥接方式（I-01 本仓实现，不改 `contrib/config`）**：
  - 复用 `contrib/config` 的 `Load`（负责默认值、YAML 文件合并、`${ENV}` 占位符展开）或 `FileSource` + `WatchUnit`（`watch.go:138` 已接收任意 `decode` 闭包，静态与动态 watch 共用一个 `decodeAppConfig` 闭包）；
  - 本仓写两个纯函数（约 150~180 行）：
    1. `envOverrides`：用 `protoreflect` 遍历 `config.proto` 消息字段，按 `fd.Name()`（snake_case proto 字段名，如 `allow_origins`）拼出 `TORCHWOOD_<PATH>` 环境变量名，严格解析对应类型（`bool` 只收 `strconv.ParseBool`、`int` 拒绝非法字符串、duration 字段支持字符串 duration 解析，非法值**报错返回**绝不静默吞掉），把环境变量覆盖写成字段路径 map；
    2. `decodeAppConfig(rawYAML []byte, envOverrides map) (*config.Config, error)`：先将 YAML 转 map 并应用 `${VAR}` 占位符与 env 覆盖，再用 `protojson.Unmarshal`（`DiscardUnknown: false` **严格拒绝未知键**，提前清理 `configs/config.yaml.template` 和文档里残留的 `telemetry`/已退役 `functions.*` 旧键并更新契约文档）合并进带默认值的 pb 实例。键名统一用 `fd.Name()`（保证 YAML 的 `allow_origins` 合法，不踩 pb 无 yaml tag 的坑）。

#### 5.6.3 严格启动时序链（根治半开端口与后台凭证时序）

在 `run()` 内用**同一个** `sigCtx, stopSignals := signal.NotifyContext(context.Background(), SIGINT, SIGTERM)`（不再另起 `context.Background()`）按以下顺序同步执行 `preflight(sigCtx)`，**全部通过后才 `net.Listen` 并 `igniti.Run`**：

1. 初始化日志（zap handler + flush closer 记录为第一个注册的 LIFO closer，最后执行 flush）、加载配置（严格校验）；
2. 建立 DB / Redis 客户端（此时未 listen 任何对外端口，仅可暴露独立内部 liveness 或靠进程存活判断）；
3. `roles_sig` **只读探针自检**（§5.2，失败立即给出“先跑迁移和 `server roles-sig-sync`”明确报错并退出）；
4. 全局迁移版本只读快查（`schema_migrations` 版本是否等于终态基线版本，落后则报错提示先跑 `db:migrate`——**不在多副本业务启动 `PreStart` 里跑 N 副本争抢的全量全局 `EnsureAll` 重迁移**）；项目 schema 版本做只读快查，仅对版本落后的项目执行带 per-project xact advisory lock 的基线确保（内测新项目由 `CreateProject` 同步建好，存量版本一致时启动快查毫秒级通过）；
5. `policy.Build` + 自定义 `Rules` 构建期检查 + `branchPolicies` 子策略 `ValidateWith` 与 `kind` 注册预检 + `guard.AssertRouteTable`（gRPC 方法与 15 条裸 HTTP 路由策略全覆盖）+ 审计静默键无死键检查 + `scopes` 词表检查；
6. preflight 通过后调用 `net.Listen` 创建 gRPC 与 HTTP listener（监听未开始 Accept 或由 igniti Unit 立即接管），注册全部 Unit 与 LIFO `Closer`，执行 `igniti.Run(ctx, ..., igniti.WithSignals())` 启动运行（drain/health 默认就绪态由 readiness 就绪探针在最后一步 Unit 启动完成后转 ready）。
7. 周期任务与后台循环全部注册到 `contrib/schedule`（单轮 `WithTaskTimeout` ≤25s、`WithObserver` 上报 Prometheus 指标、`pglock` 提供跨实例 per-job 互斥、`health.Tracker` 心跳）或 `FanoutService` 自有 Unit（worker role 内），任务失败率/panic 次数暴露指标；worker 角色起独立内部 ops HTTP Unit 暴露 `/metrics`、`/healthz/liveness`、`/healthz/readiness`、`/loglevel`（与前台 `apiHealth` 隔离，使用独立 `workerHealth`）。

#### 5.6.4 优雅关停时序与预算（以 B §5.4 正文预算表为最终统一口径）

> 说明：B 报告 §0.1 摘要单元格曾写 `33s/45s`（其早期草稿残留），**B 正文 §5.4 完整预算表**核算为下表数值，本文统一采用下表精确口径。

**igniti 真实关停预算公式**（`igniti/run.go:40-45`）：优雅路径总上界 = **`max(W, F) + S + C`**（W=`DrainTimeout` 窗口等待；F=`DrainFuncTimeout` 窗口内 drain fn 执行；S=`ShutdownTimeout` 所有 Unit 并发 Shutdown；C=`CloseTimeout` LIFO Closer 共享预算）。且 igniti 内部 `stopCtx`/`closeCtx` 派生自 `WithoutCancel(sigCtx)`，**第二次 Ctrl+C 不会缩短这些预算**——因此进程内必须自设硬退出看门狗。

| 参数 | `api` / `all` | `worker`（纯 worker） | 说明 |
|---|---|---|---|
| `DrainTimeout` W | `10s` | `0s` | API 给 LB/反代感知 readiness 503 留传播窗；纯 worker 无 LB 入站窗口 0 |
| `DrainFuncTimeout` F | `5s` | `5s` | drain fn 只置状态标志、发 WS close frame、取消 `intakeCtx`（必须毫秒级返回，绝不在里面等连接全关完） |
| `ShutdownTimeout` S | `30s` | `30s` | HTTP `Shutdown` + gRPC `GracefulStop` + 后台在途任务收尾 |
| `CloseTimeout` C | `15s` | `15s` | 关 gateway `ClientConn`、停 ops/metrics server、关 DB 池、关 Redis 池、logger flush |
| **优雅关停最坏上界** | `max(10,5)+30+15` = **`55s`** | `0+5+30+15` = **`50s`** | |
| **编排器配置** | `stop_grace_period: 75s`（K8s `terminationGracePeriodSeconds: 75`），`stop_signal: SIGTERM` | 同左 `75s` | 必须显式写进 compose，否则 Docker 默认 10s SIGKILL |
| **进程内硬退出看门狗** | 首次触发关停后 **`65s`** 强制 `os.Exit(2)`（并打最后堆栈/现场日志） | 同左 `65s` | 兜底第三方库 `Closer` 无视 ctx 死循环；比编排器 75s 早 10s |

**关停各时刻动作链（`api`/`all` 收到第 1 个 SIGTERM 的 T=0）**：
1. **T+0ms**：`sigCtx` 取消 → igniti 置 `Draining` → `/healthz/readiness` 立即 **503**（`/healthz/liveness` 保持 200，现有测试已证实此语义）。
2. **T+0~50ms（drain fns 并发跑，5s 上限）**：
   - `MarkDraining()` 立即把 gRPC health 全部服务置为 **`NOT_SERVING`**（不再等 10s ticker）；
   - **WS 主动重同步断开**：`Hub.Drain` 对每个活跃连接 CAS 走 `CloseForResync()` → 由 `writeLoop` 发送 **WebSocket close code `1008` + reason `resync:<lastSeq>`**（Go SDK `isResyncClose` 只认 `resync:` 前缀并立即零退避携带 `last_seq` 重连；若用普通 1000/1001 会触发客户端 500ms~10s 指数退避造成重连风暴。TS SDK 同步在 Q-27 中加 `resync:` reason 零退避分支）→ 最多等 3s 让对端确认关闭，未关完直接 close 底层 socket（总耗控制在 5s drain fn 预算内）；
   - **Worker 停拉新任务**：`StopIntake()` 取消 `intakeCtx`（停 `Dequeue` 拉新、停新周期轮次派发），已在跑的 `execCtx` 任务不受影响继续收尾。
3. **T+10s（W 满进入 Stop，S=30s）**：复合 `apiUnit.Shutdown(stopCtx)` **严格串行**：① `httpSrv.Shutdown(stopCtx)` 停 HTTP 接新并等在途 HTTP（含经 gateway 发出的 gRPC 子调用）→ ② gRPC `GracefulStop`（带 `stopCtx.Done()` 兜底 `Stop()`）→ ③ 关闭 gateway 专用 `*grpc.ClientConn`。合并为一个 `apiUnit` 是为了避免 igniti 并发 `Shutdown` 时 gRPC 先停把 gateway 在途请求掐断。**禁用 `bufconn`**（保留 `127.0.0.1` 真实 loopback TCP 让 `peer.FromContext` 拿到真实地址）。Worker 在途任务在 `execGroup.Wait()` 上等待，单任务对剩余 `execCtx` 施加 `min(剩余预算-5s, 25s)` 二次上限，超时则事务回滚 + 5s 短超时 `release` + 不 ACK 退出。
4. **T+40s 前进入 Close（C=15s）**：按 LIFO 执行 `Closer`（DB/Redis 池关闭统一放 `Closer` 且在各 Unit 关闭完成后执行，防双关；最后 flush 日志）。正常服务在 **T+12~20s** 内退出；极端卡死由 **65s 看门狗 `os.Exit(2)`** 和 **75s 编排器 SIGKILL** 双兜底。

---

## 6. SDK、OpenAPI、CLI 与 Runbook 终版设计

### 6.1 SDK 终版（Q-12 选 B）

#### 6.1.1 线格式与传输底座（C 实锤的 4 个硬事实）

1. 网关 `grpc_gateway.go` 的 JSON Marshaler 确实配置了 **`UseProtoNames: true`**（输出 **snake_case**），**TS SDK 现在发送和读取的 JSON 也是 snake_case**（camelCase 只出现在 `InvokeJSON` 的 protojson 默认输出和纯入站 `Query` 双字段兼容处）。因此新契约全线格式统一保持 **snake_case**（网关与 TS 生成器一致），`InvokeJSON` 显式设置与网关一致的 marshaler 选项输出 snake_case，消除 CLI/Runbook 一处 camelCase、一处 snake_case 的分裂。
2. `sdk/go` 底层 transport 走 **gRPC 9060 端口**（`conn.Invoke` 即标准 `grpc.ClientConn.Invoke`）。因此 Go SDK 不需要再发明一套 HTTP 调用生成器——直接复用 buf 生成的 `genproto/api/v1` 里的 `NewXxxServiceClient(conn)` 强类型 gRPC stub！
3. `sdk/go` 是**独立 Go module**（不能 import 主仓 `internal` 或非 `pkg` 的内部包，这就是 `pkg/query` 的 parser 被复制到 `sdk/go/query` 的原因）。收敛方向只能是 **根仓 → `sdk/go`** 单向依赖，或两者共同依赖独立小 module（选前者最省）。
4. `protoc-gen-openapiv2` 输出的 `.swagger.json` 对 `oneof` **生成 0 个 `oneOf`**（全部平铺字段无互斥），Agent 拿到这样的 Schema 会混传 `oneof` 分支——这是必须换 OpenAPI 管线的铁证。

#### 6.1.2 Go SDK 结构（薄聚合 + 原生 stub + 显式 helpers）

- `sdk/go/client` 与 `sdk/go/server` 的区分仅保留在**鉴权凭证来源和默认参数封装**上（用户端自动带 session/token 与 refresh、服务端带 API Key），不再维护两套手写的 175 方法 service struct。
- 连接聚合：直接用 F-12 可选生成的 `Clients` struct（或手写一个约 50 行的 `Clients` struct 持有 `apiv1.AuthServiceClient`、`apiv1.DatabasesServiceClient` 等 24 个 stub 实例，由 `sdk/go` 根 `Client` 嵌入/暴露，保留 `c.Databases.CreateDocument(...)` 树形调用体验）。方法入参直接就是生成的 `apiv1.CreateDocumentRequest` 强类型消息，带 `buf.validate` 元数据，Go 用户享受 IDE 完整补全。
- 保留真正有价值的手写薄层（约 2k 行以内）：连接与重试、API Key/JWT/refresh token 注入拦截器、错误码与 `Retry-After` 归一化、`InvokeJSON`（供动态工具/CLI 调用）、查询构造器 `query`、WebSocket `realtime` 订阅器、流式文件上传下载。
- **显式手写 convenience helpers（替代旧 facade）**：放在 SDK 独立文件 `sdk/go/.../helpers.go`（普通手写 Go 代码，不进生成器、不进模板），只写约 10~20 个真实有高频便利价值的函数，例如：
  ```go
  // SignInWithPassword 显式走统一 CreateSession 的 password 分支，并处理 Token 存储/回写。
  func (c *Client) SignInWithPassword(ctx context.Context, email, password string) (*apiv1.CreateSessionResponse, error)
  // GrantAsset 显式封装 AdjustAsset 的 CREDIT 方向常量与结果拆包。
  func (c *AssetsClient) GrantAsset(ctx context.Context, ownerID, defCode string, qty int64, idemKey string) (*apiv1.AdjustAssetResponse, error)
  ```
  它们的好处是：**代码就摆在那里可读可测**，没有隐藏映射模板，不干扰底层 1:1 强类型 `CreateSession`/`AdjustAsset` 方法。

#### 6.1.3 TS SDK 结构与 Console 接线

- 用 **F-13 `protoc-gen-grpcapi-ts`** 从 `proto/api/v1/*.proto` 生成：
  - `types_gen.ts`：全部消息类型（`snake_case` 属性名与网关一致、`int64` → `string`、`oneof` → `{ password: PasswordGrant } | { otp: OtpGrant } | ...` 单键判别联合类型、排除 proto3 synthetic `optional`）——替代手写 760 行 `types.ts` 与各文件内手写类型；
  - `services_gen.ts`：按资源树暴露 service class（如 `databases.listDocuments(req)`、`auth.createSession(req)`），方法体只拼 URL（路径参数全部 `encodeURIComponent`）并调用用户传入的 `Transport` 接口——直接复用现有 `http.ts` 的 fetch 封装、重试、`401` token 自动 refresh、错误归一化与拦截器。底层 `Transport` 接口约 20 行（`request<T>(opts: {method, path, query?, body?, signal?, headers?}): Promise<T>`）。
  - **预估删减手写 TS**：当前 TS Server 97.2% 方法体为机械调用，F-13 落地后 TS SDK 净减约 **4,500~6,000 行**手写代码。
- 保留手写 TS 部分：HTTP `Transport` 实现（token refresh 单飞锁）、WebSocket `realtime.ts`（补 Q-27 的 `last_seq` 追踪与去重）、浏览器 `FormData`/流式上传下载助手。
- **迁移工具（Q-12 配套）**：除上述少量 helper 外，提供一次性 `scripts/migrate-sdk-v1.mjs`（基于 `ts-morph` 与 `go/ast` 的两个小脚本）给内测对接方做机械改名（如 `CreateDocument` 参数 `id`→`document_id`、Board 方法名归位、`runtimeVars`→`runtimeVariables` 等），一次执行完即迁移完毕，不在运行库里长期背兼容层。
- **Console 前端接 SDK**：Console 直接 import 本地 TS SDK（包名 `@torchwood/sdk`）复用生成的类型与 service client，不再手写 fetch 接口层。接线方式：**Vite alias 把 `@torchwood/sdk` 指向 `../sdk/typescript/src`**（开发态改代码即时生效，绝不踩 `dist` 陈旧坑）；生产构建 `mise run console:build` 前通过 `mise.toml` 的任务 `depends` 确保 TS SDK 已执行 `tsc`/生成步骤完成（`file:` 依赖引用时注意先把生成代码产出到 src 而非依赖未提交的 dist）。

#### 6.1.4 `UploadViaHTTP` Bug 修复（BUG-18）

`sdk/go/server/storage.go` 的 `UploadViaHTTP` 改为：用 `io.Pipe` + `multipart.NewWriter`（或 `io.Reader` 已知长度直接流式 body）边读边写 HTTP request body，不把文件读进内存；`mimeType` 参数真正写入 multipart `Content-Type` 头（当前被忽略）；响应返回后解析 body JSON 为真实的 `*apiv1.File`（或对应 File message）返回给调用者，删掉伪造空对象返回的代码，补大文件（如 64MB 内存限制断言）与响应字段一致性单测。

### 6.2 OpenAPI 唯一管线、自发现与 `Filter` 终版

#### 6.2.1 OpenAPI 唯一管线：增强 `grpcapi/openapi` 输出 OAS 3.0.3（路线 2）

落地依赖 F-10（保真）+ F-11（裁剪剪枝，P1/P2 按实施批次提前）：
1. **构建期生成单一权威 `openapi.json`**：写一个薄生成步骤（`protoc-gen-grpcapi` 扩展输出或独立小工具调用 `grpcapi/openapi.BuildWithOptions`），读取全部 `proto/api/v1/*.proto` descriptor + `protopolicy` 构建的 `policy.Set`，传入 `BuildOptions{ UseProtoNames: true, Int64AsString: true }` 和 Torchwood 的 `SecurityMapper`（把 `scope`/`principal_kind`/`admin_role`/`permission`/`anonymous` 映射成 `apiKey` header `X-API-Key`、`bearerAuth` JWT、Cookie session 等标准 OpenAPI securitySchemes 组合，匿名分支输出 `{}`），输出标准 OAS 3.0.3 JSON 文件提交或 CI 构建产出。
2. **真实 `oneOf` 与工具 Schema**：`oneof`（如 `CreateSessionRequest.grant`、`SchemaChange.change`）生成真正的 `oneOf` + 必要 `required` 判别字段约束；`anonymous`/策略元数据写入扩展字段供审计。针对 **LLM function-calling 对深层 `oneOf`/`$ref`/递归 schema 兼容性差**的现实，Agent 工具调用**不直接把原始完整嵌套 Request Schema 喂给 LLM**，而是用 F-11 的 `OperationInputSchema` 生成** `{path, query, body}` 三段式输入 Schema**（path 段只放路径绑定字段如 `database_id`，query 段只放非 body 简单标量/数组查询参数，body 段放请求 body 字段——避免同名参数在 query 与 body 冲突，遇到复杂自定义 HttpRule 显式拒绝或按 `GroupByLocation` 展开）：
   - 对 `oneof` 请求：为 Agent 生成**按分支拆开的扁平变体输入 Schema**（每个工具变体只含一个分支的字段，彻底消除 LLM 同时传两个分支的可能），或 `discriminator` 单键结构；
   - 对递归 `Filter`：在工具 Schema 侧把深度**限深 4 以内联展开**（消除递归 `$ref`），超出深度由服务端返回明确 `InvalidArgument`。
3. **路由与标签**：`label` 用 Service 短名（如 `Databases`、`Auth`）作为 OpenAPI tag 分组；CI 新增一致性测试断言每个 OpenAPI operation 的 `security` 与其实际 `policy`（含 `StartChallenge` 分支策略）一致，且每个路由都能在 `policy.Set` 中找到对应条目（`guard.AssertRouteTable`）。
4. **现有测试迁移（5 步顺序）**：
   - ① 先落 F-10 在 `grpcapi/openapi`（保证单测覆盖 8 项缺口修复）并发版；
   - ② Torchwood 接入 `BuildWithOptions` 在 CI 生成 `openapi.json`，先保留现有 Swagger 2.0 产物双跑比对字段覆盖（仅 CI 比对，不长期维护两套）；
   - ③ 把 `grpc_swagger_test.go`（316 行）改写为 OAS 3 `openapi.json` 的 schema/security/标签断言（过渡期可先用 `guard` 通用断言辅助），`contract.test.ts`/`tools.test.ts` 等 TS 测试切到读取同一 `openapi.json`（或直接从 `types_gen.ts` 同源派生）；
   - ④ 移除 `buf.gen.yaml` 里的 `protoc-gen-openapiv2` 插件与 `genproto/` 中旧的 `.swagger.json` 产物，删除 Swagger 2.0 专用后处理与 `x-torchwood-access` 手写补丁；
   - ⑤ 对齐网关 `openapiv2` 与 gateway 版本曾不一致（v2.27.3 vs v2.27.4）的问题自然消解（下线该插件）。

#### 6.2.2 `/.well-known/torchwood` 与 Agent 工具渐进披露（防上下文爆炸）

当前全部 Swagger 体积约 **700 KB**，175/183 个工具一次性塞给 LLM 会撑爆上下文。`/.well-known/torchwood` 改造为四层渐进披露：

1. **第 1 层：极简索引卡**（`GET /.well-known/torchwood`，目标 <15 KB）：列出版本、认证方式说明（API Key header、Bearer、Cookie）、**scope 目录**（由 `policy.Set` 和 scope 词表自动生成，含 `runtime_variables:read/write` 等全部规范 scope 与中文/英文一句话说明）、24 个 Service 的名称与职责一句话、以及下一层链接。
2. **第 2 层：按需裁剪的 OpenAPI**（`GET /.well-known/torchwood/openapi.json?tags=Databases,Documents&scope_prefix=databases:`）：服务端用 F-11 `FilterDocument`（带 `Keep` 谓词按 tag/method/scope 过滤 operation）做**深拷贝裁剪 + `$ref` 可达闭包剪枝**（保证不残留悬空 `$ref` 引用）——只返回调用方 API Key scope **有权访问的接口**（`anonymous` 公开接口对所有凭证开放；无权限接口默认隐藏，避免 Agent 调了才 403 浪费轮次）。
3. **第 3 层：工具摘要索引**（`GET /.well-known/torchwood/tools?tag=...`）：F-11 `Summarize` 输出紧凑的 `[{name, summary, method, path, scope_required, input_schema_url}]` 列表（每项一行，约 100~200 字节），供支持 tool-search 的 Agent 先检索候选工具名。
4. **第 4 层：单工具完整 Schema**（`GET /.well-known/torchwood/tools/{service}.{method}/schema`）：返回单个方法的 `{path, query, body}` 三段式或分支变体 Input Schema（自包含、无外部悬空 `$ref`、内联限深）。另提供一份经过人工精选的 **~30 个核心高频工具默认 overlay**（文档 CRUD、Auth 登录、文件上传、函数调用、榜查询），方便不支持多轮工具搜索的简单 LLM 客户端开箱即用。

`ScopeRuleOf` 非 server 返回 nil 导致的 well-known scope 过滤失效问题，随 §4.3.1 直接消费 `policy.Set` IR 一并解决。

#### 6.2.3 `shared.v1.Filter` 扁平 `FilterOp` 模型与字符串 DSL 收敛

- **`Filter` 改为无 `oneof` 的扁平结构**（对 LLM JSON Schema 生成最稳，不会遇到 23 臂互斥问题）：
  ```proto
  // proto/shared/v1/filter.proto（或按包归属放 proto/api/v1 引用 shared，保持 shared 通用）
  enum FilterOp {
    FILTER_OP_UNSPECIFIED = 0;
    FILTER_OP_EQUAL = 1;
    FILTER_OP_NOT_EQUAL = 2;
    FILTER_OP_LESS_THAN = 3;
    FILTER_OP_LESS_THAN_EQUAL = 4;
    FILTER_OP_GREATER_THAN = 5;
    FILTER_OP_GREATER_THAN_EQUAL = 6;
    FILTER_OP_CONTAINS = 7;          // 数组包含/子串按属性类型校验
    FILTER_OP_CONTAINS_ANY = 8;      // 数组 &&（仅 array 属性）
    FILTER_OP_CONTAINS_ALL = 9;      // 数组 @>（仅 array 属性）
    FILTER_OP_IN = 10;
    FILTER_OP_NOT_IN = 11;
    FILTER_OP_IS_NULL = 12;
    FILTER_OP_IS_NOT_NULL = 13;
    FILTER_OP_BETWEEN = 14;
    FILTER_OP_SEARCH = 15;           // 若源 23 算子有对应项，其余源算子逐一映射，不丢源查询算子能力
    FILTER_OP_AND = 100;             // 逻辑组合节点：只用 children，attribute/values 为空
    FILTER_OP_OR = 101;
    FILTER_OP_NOT = 102;             // children 长度必须恰好为 1
  }
  message Filter {
    FilterOp op = 1 [(buf.validate.field).enum = {not_in: [0]}]; // 禁止 UNSPECIFIED(0)
    string attribute = 2;             // 字段名（叶子节点必填，由服务端校验 ∈ collection active 属性集合）
    repeated google.protobuf.Value values = 3; // 或按现有类型值模型（保持源值类型兼容），NOT/IS_NULL 时不允许传
    repeated Filter children = 4 [(buf.validate.field).repeated.max_items = 50];
    option (buf.validate.message).cel = {
      id: "filter.shape_by_op",
      message: "leaf ops (1..99) require attribute and forbid children; logical ops (100..102) forbid attribute/values (AND/OR need >=1 child, NOT needs exactly 1 child)",
      expression: "(this.op >= 1 && this.op < 100) ? (this.attribute != '' && this.children.size() == 0) : (this.attribute == '' && this.values.size() == 0 && ((this.op == 100 || this.op == 101) ? this.children.size() >= 1 : this.children.size() == 1))"
    };
  }
  ```
  > 注：上面 CEL 按“叶子算子编号 1~99、逻辑算子 `AND=100`/`OR=101`/`NOT=102`”编号区间约定编写；实施时按源 `Filter` 23 个实际算子全量编满叶子枚举（全部保持 `< 100`），上述 CEL 逻辑无需改动（`IS_NULL/IS_NOT_NULL` 额外要求 `size(values)==0` 可作为一条补充 CEL 规则加上）。写 proto 后用 `buf build` 与 protovalidate 测试编译验证通过才允许合入。同时 `Query` message 收敛掉 `Filter`/`Filters` 双字段（只留一个 `Filter filter`，顶层多条件用 `AND` 组合）。
  - 迁移现有查询编译器 `postgres_query_compile.go`：输入从“23 臂 oneof 逐个 switch”改为“按 `FilterOp` switch + 递归编译 `children`”，下游 SQL 生成逻辑（算子对应操作符、GIN 数组索引、权限字段校验）完全复用，只换最前面一薄层 AST 分派；所有源 `Filter` 已有查询算子一个不少地映射进 `FilterOp` 枚举（上面枚举仅作格式示意，实施时以源 `Filter` 23 个实际算子全量对照表为准编满编号，保证业务查询算子零丢失）。
- **字符串查询 DSL 退出服务端，两份 parser 收敛成一份**：
  - 服务端文档面 proto 已 `reserved "queries"`，唯一真正消费字符串 `queries` 的地方是 `ListUsers` 的受限白名单（3 算子 7 列）——把 `ListUsers` 也切到 typed `Filter`（白名单校验逻辑同样保留，只是输入变 typed AST）。
  - **删除服务端字符串 DSL parser**（`internal/`/`serverhttp` 里的字符串解析调用与 `Query.Filter`/`Filters` 双轨），`pkg/query` 只保留查询 builder/AST 便利构造函数（供 SDK/内部代码构造 typed `Filter`）。
  - **两份重复 parser（根 `pkg/query` 612 行 vs `sdk/go/query` 650 行）收敛**：`sdk/go` 是独立 module，因此**保留 `sdk/go/query` 作为唯一字符串解析器与 query builder 源**（CLI `--filter` 本地解析糖直接调 `sdk/go/query`，字符串糖只在 CLI/SDK 本地把字符串编译成 typed `Filter` 后发给服务端）；根 `pkg/query` 改为对 `sdk/go/query` 的薄类型别名/转发包装（根 module `require` 本地 `sdk/go`——检查根 `go.mod` 是否已 `require` 和 `replace` 本地 `sdk/go`：若已依赖则直接复用；若无依赖，权衡为根不反向 require 也可把纯 AST 放独立最小子目录，优先验证根 `go.mod` 现状，目标是**源码里不再有两份 parser 实现**，只有一份 AST 与解析逻辑）。
  - 顺手删掉 `servergrpc/storage.go:163` 拼 `BuildEqual` 字符串但下游根本不读的死代码。

### 6.3 CLI 终版（去 `--dsn`、纯 API 客户端、退出码契约不变）

#### 6.3.1 直连 DB 清零（`torchwood` 与 `server` 职责各归其位）

工具链 C 全量 grep 核实了 `cli/admin*.go` 的直连 DB 点（实施前按此清单逐一销号）：`openAdminProjectDB` 相关的项目 schema 导出（`export`）、导入（`import`）、schema 修复（`schema repair`）以及 `sync-roles-sig`（`cli/admin_roles_sig.go`）。
- `sync-roles-sig`：从 CLI **删除**（迁 `server roles-sig-sync`，§5.2）；
- `export` / `import` / `schema repair`：改走下面三个 **裸 HTTP 流式端点**，复用服务端**已有的运行连接池与 `InjectExecIdentity`/`RoleSystem` 内部执行身份**（不需要客户端持有 DB DSN）。CLI 代码中所有 `bun`/`pgdriver`/`database/sql`/`lib/pq` import 与 `openAdminProjectDB` 全部删除。

#### 6.3.2 三个运维流式端点（注册在 grpc-gateway `mux.HandlePath`，不进标准库 `http.ServeMux`）

C 用真实 Go 程序链接仓库 `grpc-gateway/v2 v2.29.0` 实测确认：
- `runtime.ServeMux.HandlePath("POST", "/v1/projects/{id}:export", ...)` 注册成功，`POST /v1/projects/abc:export` 返回 200 且回调第三参 `pathParams = map[string]string{"id": "abc"}`；`GET /v1/projects/abc:export` 会命中 `GET /v1/projects/{id}` 并把 `id` 解析为 `"abc:export"`（正常 CRUD 对带冒号非法 ID 返回 NotFound/InvalidArgument，无越权）；
- **两个必须遵守的坑**：① `HandlePath` 不填 Go 1.22 的 `r.PathValue("id")`（值是 `""`），handler 必须从**回调第三参 `pathParams["id"]`** 取值（或在公共包装器里调 `r.SetPathValue(k, v)` 桥接）；② Go 标准库 `http.ServeMux` 的 `"{id}:export"` 会直接 **panic**（`bad wildcard segment`）——所以**必须用 `mux.HandlePath`**（或沿用现有 `file_handler.go:129` 的裸路由 mux 注册方式），绝不能挂外层标准库 `ServeMux`。

| 端点（`mux.HandlePath`） | 请求体 | 成功响应与流式行为 | 鉴权与并发/超时护栏 |
|---|---|---|---|
| `POST /v1/projects/{id}:export` | `application/json`（可选 `{}`） | `200`，`Content-Type: application/x-ndjson; charset=utf-8`，chunked，`Cache-Control: no-store`、`X-Accel-Buffering: no`。帧序列：`export_start` → 每集合 `collection_begin` → 若干 `row` → `collection_end`（含 `row_count`/`sha256`）→ 末尾 `export_commit`（完整 manifest，含 `snapshot_seq`） | `KindHTTP` policy：`admin_role(admin,owner)` OR `scope(projects:write)`（**不用非法的 `projects:export` scope**——`ParseScopeToken` 只认合法词表）；app 首行校验凭证 `project_id` 匹配 `{id}`（API Key 只能导自己项目）。豁免外层 `TimeoutHandler`；内部 deadline 30m；实例级信号量并发 ≤2（超出 429+`Retry-After`）；DB `REPEATABLE READ` 快照 + keyset 分页 500 行/页流式写出（写满 32KiB 或集合末 `Flush()`，写失败立即中止回滚快照事务，空闲写超时 5m 防长事务卡 vacuum） |
| `POST /v1/projects/{id}:import` | `application/x-ndjson; charset=utf-8`：第一帧 manifest，后续集合帧；`MaxBytesReader` 大上限（如 20GB） | **`200 application/json` 单份 `ImportReport`**（**绝不在边收上传 body 边流式写进度响应**：Go `net/http` 在未读完 body 且剩余 >256KiB 时提前写响应可能直接断连 broken pipe；进度由 CLI 本地统计已读字节打 stderr） | 同 export 管理策略 + 强确认参数 `confirm_project_id`；解析第一帧 manifest 后、执行任何 DDL/DROP 之前立即断言 `manifest.format_version == 1 && manifest.project_id == pathID && req.confirm_project_id == pathID`。`io.Reader` 流式解码每批 500 行一个事务（传 `ctx`，客户端断连立即中断当前批回滚）；内部 deadline 60m；豁免 `TimeoutHandler` |
| `POST /v1/projects/{id}:repair-schema` | `application/json`：`{"dry_run": true/false}` | `200 application/json`（结构化 `SchemaReconcileReport` JSON 单对象，超过 1 万条 item 截断并附 `truncated` 标记） | 同 import 管理策略；豁免外层全局 60s `TimeoutHandler`（或单独包 15m 超时），内部 deadline 15m。**与 §5.4 一致**：`repair` 只执行白名单安全修复，不恢复自动 `DROP TABLE` 幽灵表破坏逻辑（默认/手动删除表需显式独立确认参数） |

- **外层 `http.TimeoutHandler` 精确豁免**（`grpc_gateway.go:196` 附近的 `http.TimeoutHandler` 会缓冲整个响应体、不支持 `Flusher` 并在 60s 截流）：
  ```go
  var adminStreamPathRe = regexp.MustCompile(`^/v1/projects/[^/]+:(export|import|repair-schema)$`)
  // 在网关外层 handler 分发 switch 中，先于默认 http.TimeoutHandler 分支匹配：
  case adminStreamPathRe.MatchString(r.URL.Path):
      handler.ServeHTTP(w, r) // 直接进入 ServeMux，由 HandlePath 按 method+verb 分发；不加 60s 缓冲超时
  ```
  （**禁止用 `strings.HasPrefix(r.URL.Path, "/v1/projects/")`** 粗放豁免，否则普通项目 CRUD 也失去超时保护。）反代层同步配 `X-Accel-Buffering: no` 与 `proxy_read_timeout` ≥ 任务 deadline。

#### 6.3.3 CLI 自身改造与守卫

- CLI 客户端流式读写函数放在 **`sdk/go/server/admin_transfer.go`**（SDK `server` 包内，CLI 继续只 import SDK，不 import `grpc`/`protobuf`/`genproto`/`internal`）：
  - `ExportProjectStream(ctx, endpoint, projectID string, outDir string, ...) (*ExportSummary, error)`：从 `<out>.partial-<pid>/` 临时目录流式落盘为 `data/collection-NNNNNN.ndjson`（与旧本地导出目录格式逐字节兼容）并累计 sha256，收完 `export_commit` 校验全部行数/hash 后原子 rename 为正式目录（中途失败删 `.partial` 或保留续查，不留下貌似完整的目录）；校验失败立即报错。
  - `ImportProjectStream(...)`：读本地目录文件顺序编码为 NDJSON 帧流式 POST（上传进度打 stderr），解析最后的 `ImportReport` JSON 返回；非 2xx 读取错误体并按 CLI 契约映射退出码。
- `import_guard_test.go` 收紧（在现有禁 `genproto`/`grpc`/`protobuf` 之上增加）：
  - 禁 import `database/sql`、`github.com/uptrace/bun`、`github.com/lib/pq`、pgdriver 等一切 SQL 驱动/ORM 包；
  - **禁 import `torchwood/internal/`**（虽然 Go 编译器对同 module 的 `cli/` 允许引用 `internal/`，但我们的架构纪律是 CLI 只能依赖 `sdk/`、`cli/` 和顶层公共库，通过 `import_guard_test.go` 静态字符串检查强制）；
  - 因此把 `internal/pkg/runbook` 整体移动到顶层 **`pkg/runbook`**（C 核实它本身不 import `torchwood/internal/` 领域私有代码、RPC 通道本来就通过注入的 `Caller` 函数解耦——实施移动时先跑一次 import 检查确认，若有零星 `internal` 依赖先抽成 `pkg/` 共享类型再搬），CLI 的 `runbook` 命令改为 import `pkg/runbook`。
- CLI 健壮性与兼容：
  - 根命令用 `signal.NotifyContext` 派生 `ctx` 传入所有 `verb.Run(ctx)`（修复当前 `verb.Run` 丢弃父 ctx、Ctrl+C 直接杀进程导致导出半截文件的问题）；
  - 退出码契约严格不变：`0` 成功 / `1` 一般错误 / `2` 对应 40x（通过 `commands.ExitCode` 的 `RPCExitCode` 钩子对 HTTP 非 2xx 响应同样映射：400/401/403/404/409/422 等 4xx → `2`，5xx → `3`，429 → `4`）；
  - 新增 `--http-endpoint` 全局旗标（环境变量 `TORCHWOOD_CLI_HTTP_ENDPOINT`，默认 `http://127.0.0.1:9080`），仅在 `admin` 流式端点与需要 HTTP 的场景使用（其余 API 调用继续走现有 gRPC/SDK 通道；若用户只隧道了 9060 gRPC 端口，文档提示同时转发 9080 HTTP 端口或走端口转发到本机网关）。现有全局旗标位置约定（子命令路径之后、位置参数之前）与 `TORCHWOOD_CLI_*` 环境变量优先级保持不变。

### 6.4 Runbook 终版（业务 100% 保留，内部适配新契约并精简）

1. **绝不改动的资产**：**18 个幂等动词 key 一个不改**；Runbook YAML 文件 **`version` / `up` / `down` 结构全部保留**（Runbook 的 `up/down` 是声明式资源迁移步骤，空 `down` 表示业务不可逆，跟删除 SQL `down.sql` 完全是两回事）；checksum 防篡改、`runbook_steps` 状态表、dry-run 与部分失败重入语义全部保留。
2. **18 动词 → 新契约映射终表**（已对齐 B 的 `ApplySchemaChanges` 状态机与 `index_id` 字段名）：

| # | Runbook 动词（key 不变） | 新契约写操作目标 | 寻址 / find 方式 | 对账策略要点 |
|---:|---|---|---|---|
| 1 | `create_database` | `DatabasesService.CreateDatabase` | `GetDatabase` `{id}` | `create`（`AlreadyExists` TOCTOU 重读比较一次；存在按白名单比较） |
| 2 | `delete_database` | `DatabasesService.DeleteDatabase` | `GetDatabase` `{id}` | `delete`（`NotFound` 视为 skip） |
| 3 | `create_collection` | `DatabasesService.CreateCollection` + 内嵌 `attributes[]`/`indexes[]` 通过 `ApplySchemaChanges` **逐个子项**构造 `changes`（属性子项与索引子项分开批调用！遵守禁混批规则） | `GetCollection` `{database_id, collection_id: body.id}` | 保留现有 `custom` 复合策略：「声明 = 全集」（未声明属性/索引拒绝或报告）、半应用重入逐子项补齐并收集子 `Events`、dry-run 返回 `planned` |
| 4 | `update_collection` | `DatabasesService.UpdateCollection`（YAML `id` 映射 `collection_id`） | `GetCollection` | `update` 直写不做 diff（保留 proto optional presence，如 `permissions` 清空语义） |
| 5 | `delete_collection` | `DatabasesService.DeleteCollection` | `GetCollection` | `delete` |
| 6 | `create_attribute` | `ApplySchemaChanges`：`changes: [{create_attribute: ...}]`（单元素纯属性批） | `GetCollection` 在 `attributes[]` 找 `key` | `attribute` 共享 helper：`active` 且字段相等 → skip；不存在 → 调 create；`deprecated` → 按源冲突报错提示先 restore 或 retire（与 §5.4 禁复用同名残留列一致）；字段比较忽略 `status` 中 `""` vs `"active"` 差异 |
| 7 | `delete_attribute` | `ApplySchemaChanges`：`changes: [{delete_attribute: {key}}]` | `GetCollection` 找 `key` | `delete`：`existsOk` = 条目不存在**或** `status=="deprecated"`（软删幂等 skip）；`active` → 调 delete |
| 8 | `restore_attribute` | `ApplySchemaChanges`：`changes: [{restore_attribute: {key}}]` | `GetCollection` 找 `key` | `active` → skip；`deprecated` → 调 restore；**条目不存在（含已 `retire` 物理删除）→ fail**，错误文案提示改用 `create_attribute`（因为终版 `retire` 直接移除 attrs 条目，不存在 `"retired"` 占位状态！） |
| 9 | `create_index` | `ApplySchemaChanges`：**纯索引批** `changes: [{create_index: ...}]`（单元素索引批，内部在线 CIC 同步阻塞至生效） | `GetCollection` 在 `indexes[]` 找 `id` | `create`（TOCTOU `AlreadyExists` 重读一次）+ 白名单字段比较（`id/type/attributes/orders/distance_metric`）。`compareRunbookIndex` 本来就不比较 `building`，因此内部 CIC 中间态对 Runbook **零影响** |
| 10 | `delete_index` | `ApplySchemaChanges`：`changes: [{delete_index: {index_id: body["index_id"]}}]`（目标字段名定稿为 **`index_id`**） | `GetCollection` 在 `indexes[]` 找 `id`/`index_id` | `delete`（字段映射在 `verbSpec.call` 一处声明） |
| 11 | `create_bucket` | `StorageService.CreateBucket` | `ListBuckets` 全分页本地按 `name` 过滤（源即如此） | `create` + 多命中同名 bucket 歧义 fail |
| 12 | `update_bucket` | `StorageService.UpdateBucket`（`call` 注入反查的 `id`） | `ListBuckets` → `bucketIDByName` | `update` 直写；0 命中归一 `NotFound` |
| 13 | `delete_bucket` | `StorageService.DeleteBucket`（注入 `id`） | `ListBuckets` | `delete`（不存在 skip） |
| 14 | `create_asset_def` | `AssetsService.CreateAssetDef` | `ListAssetDefs` 按 `code` 过滤 | `revive`（D10 归档复活语义完整保留：比较忽略 `status`，相等且 `archived` 则 `UpdateAssetDef(status="active")` 复活；不等报 drift） |
| 15 | `update_asset_def` | `AssetsService.UpdateAssetDef`（`call` 剥离 `code`、注入 `def_id`） | `ListAssetDefs` 按 `code` 找 `def_id` | `update` 直写不比较 |
| 16 | `delete_asset_def` | `AssetsService.DeleteAssetDef`（注入 `def_id`） | `ListAssetDefs` 按 `code` | `delete`（不存在或 `status=="archived"` 视为 skip） |
| 17 | `create_leaderboard_board` | `LeaderboardsService.CreateBoard` | `GetBoard` `{board_id: body.id}` | `passthrough` 服务端幂等 provisioning（源服务端本就处理相等 2xx / 不等 AlreadyExists 带 diff），引擎不先读后建。**所需 scope 提醒：Board 写权限是 `leaderboards:admin`（或 `permission(owner)` 按源矩阵），普通 `leaderboards:write` 过不了 `CreateBoard` 的 scope 门**——Runbook 执行凭证文档必须写明此点 |
| 18 | `update_leaderboard_board` | `LeaderboardsService.UpdateBoard` | `GetBoard` `{board_id}` | `update` 直写（保留 `clear_tiebreak`/`clear_value_bounds` presence） |

3. **`migrating`/`building` 与状态机清理代码改动**：
   - 删 `ensureAttribute` 中 `case "migrating":`（提示稍后重跑的返回分支）；若防御升级窗口内存量脏数据可在顶部加只读检查，但新逻辑不再产生；
   - `restoreAttribute` 删除“`migrating` 时中止迁移并恢复 active”的分支（现在只有 `deprecated` 才 restore）；
   - 属性比较状态归一：`StatusOrDefault` 把 `""` 与 `"active"` 等价处理；`retired` 判定统一改为 `!found`（catalog 条目不存在）。
4. **对账引擎代码压缩（1,330 + 468 = 1,798 行 → 约 850~930 行）**：
   - 用一个声明式 `verbSpec` 注册表替代 `runbook_reconcile.go` 里 18 个巨型 `switch case`（每个动词声明 `Kind`、`Find(ctx, body)`、`Call(ctx, body, target)`、`CompareMode`（`compare` / `update` / `passthrough` / `revive` / `delete` / `attribute`）与白名单字段映射函数）；
   - 用 proto 字段描述符生成通用字段白名单提取/比较表（替代手写字段逐个 `GetXxx` 对账的冗长代码）；
   - 把 `runbook_econ.go` 里 468 行按动词重复写的对账比较收敛到 `verbSpec.Compare` 纯函数（保留 `revive` 等特例策略钩子）；
   - 位置移至 **`pkg/runbook`** 以配合 CLI 零 `internal/` 守卫（§6.3.3）。

---

## 7. 实施路线图与批次验收门禁（避免二次返工）

核心顺序原则：**先把底座与安全漏洞修好，再发框架 P0 版本，然后定 proto、按域一次性切干净并退役旧面**。不要在旧 265 RPC 上做大重构再删掉（返工），也不要在新包名上直接跑旧 `View()` 和硬编码包前缀检查（必炸）。

| 阶段 | 建议分支名 | 范围（每个分支内所有调用点一次改彻底） | 验收门禁（必须全绿才合入） |
|---|---|---|---|
| **阶段 0：立即修已证实生产 P0 缺陷与运维底线**（不依赖新契约，立刻可做） | `fix/prod-critical-gaps`（可拆 2 个 PR：安全类 / 任务与部署类） | 修 §2 表中 **BUG-01~BUG-09**（500 错误泄露、`servePublic` 跳过校验、`tw_set_document_acl` 只查可读、函数终态写失败丢执行 + 取消 ctx、函数幂等键、水位失败推进、消费组白名单、`ParseScopeToken`）；顺带修 BUG-10（`lock_timeout` 泄漏）、BUG-18（`UploadViaHTTP`）；compose 加 `stop_grace_period: 75s`（BUG-16） | 每个 BUG 至少一个复现回归测试（修复前红、修复后绿）；`tw_set_document_acl` 直接 SQL 越权测试；RLS 隔离测试全绿 |
| **阶段 1：框架 P0/P1 发版 + 本仓鉴权/配置底座解耦**（为新包名扫清地雷） | 框架仓：`feat/policy-metadata-and-extrarules` 等；本仓：`refactor/authz-ir-and-preflight` | **框架侧**：先发 `genproto/v0.6.0`（F-01 `metadata` + BSR push）→ 再发 `grpcapi v0.7.0`（F-01 透传、F-02 DNF、F-03 ExtraRoute Rules/Metadata/Middleware + KindHTTP 守卫；按需把本批用到的 F-04/F-05/F-06/F-07/F-08/F-09 一并放进 `v0.7.0`，少发一次版）。igniti 侧并行发 `builtin/v0.2.2`、`schedule/v0.2.0`、`pglock/v0.1.0`、`pgnotify/v0.1.0`（全部临时副本 dropreplace + `GOWORK=off` 验证通过）。**本仓侧**：删 `View()`/五档反推与硬编码包前缀（Q-15），改读 `policy.Set` IR；落 `TenantContext` + `project` 断言 + `InvokeJSON` 去包名前缀与 `166` 快照；`OptionalPublic` 与多 cookie 修复（Q-16）；拦截器链序与审计白名单（Q-20）；scope canonical `resource:op` 与存量 Key 迁移 SQL；配置去 viper/godotenv 走 pb 桥接；15 条裸 HTTP 路由纳入 `policy.Set`（Q-21）；preflight 同步门控 + listener 延后绑定（BUG-11） | `go build ./...`、import guard、`guard.AssertRouteTable`、DNF `Rules` 单测、权限矩阵真值测试（不再用 `service_default`）、API Key scope 迁移 SQL 幂等测试、preflight 失败不 bind 端口测试 |
| **阶段 2：数据终态基线、`roles_sig` Job 与事件链物化改造** | `refactor/baseline-rolesig-and-pgfanout`（可拆基线/roles_sig 与事件链 2 个分支） | ① 全局与项目 2 份终态基线 SQL、删 30 个 `down.sql` 与 down 测试、80 处测试调用改统一 helper；`internal_id` 去 identity + 不可变触发器、去 `physical_name`（RLS 改 `collection_id` 关联）、Runtime Variables 4 表及列全称化；去 `catalog_migrations` 与 `AttrStatusMigrating/Retired`；② `server roles-sig-sync` 子命令 + PreStart 只读 `tw_sig_match` 自检 + compose `roles-sig` 服务改 owner `MIGRATE_DSN` Job，删 CLI `sync-roles-sig`；③ 事件链 PG 物化（`event_fanout_cursors`、`MaterializeEventInvocations` + `queue_payload`、重入队清扫、Webhook wake loop、WS `RealtimeTailer`、`dedupMax=32768`、`ListChanges` RR 事务、死信按组幂等重驱）；按 **Q-27** 拍板同步更新双 SDK `last_seq`/去重；RLS `_tenant` 纵深与复合 `tw_rls_ctx` 单 InitPlan（对拍验证） | 全新库 `docker:purge && db:migrate` 从零一键建库成功并自动完成 `roles_sig` 同步；新建项目 schema 单事务基线测试；零 `down.sql` 全仓 grep 断言；断线重连 NOTIFY 补偿测试；晚提交乱序 overlap 测试；函数事件触发幂等测试（同事件两次触发只执行一次）；RLS `IS DISTINCT FROM` 真值表对拍 100% 相等 |
| **阶段 3：新 proto 契约（24 Service / 183 RPC）与生成器落地** | `feat/proto-apiv1-183` | 按本文件 §4.2 和 `api-v1-target-contract.json` **脚本生成** `proto/api/v1/*.proto` 的 service/rpc 声明与 `option (grpcapi.v1.method)`（policy 直接从 JSON 读入填充，杜绝手写走样；`label`/`exposure` 按 §4.3 补齐），手写补齐 Request/Response 消息字段（字段级映射严格对齐 `tw_proto_dump.json` 源字段并处理更名对照）+ `FilterOp` 重构与 `buf.validate` CEL；接入 F-12 增强 `protoc-gen-grpcapi` 与 F-13 `protoc-gen-grpcapi-ts`（此时若 F-13 未发版，用 `go run` 本地插件步骤生成 TS）；`InvokeJSON` 切新包；`protoc-gen-openapiv2` 下线切换 F-10/F-11 OAS 3.0.3 管线与 `/.well-known` 渐进披露 | `buf lint` + `buf build` 通过；脚本校验 proto 中生成的 policy 与 `api-v1-target-contract.json` 的 `method_spec_text` **逐项 `prototext` 等价**；183 条路由 + 15 条裸 HTTP 用真实 `Pattern.Match` 50 次随机顺序探测 `ambiguous=0`；OpenAPI `oneOf`/`security` 断言通过 |
| **阶段 4：按域切 handler/app 实现、SDK/Console/CLI/Runbook 切换** | 按域拆 4~5 个并行子分支后汇总（`refactor/migrate-auth-users`、`...-docs-storage-func`、`...-economy-assets-leaderboards` 等） | 把 `client`/`server`/`console` 三面重复 handler 合并到 `torchwood.api.v1` 对应 app 用例（`laneSpec` 字段白名单 + `project_id` 归属 + RLS 矩阵 §5.3 内建）；`ApplySchemaChanges` 内部同步属性 + CIC 索引实现（替换 `schema_evolution.go` 异步部分，完成软删 5 处缺口 ~120 行）；`RuntimeVariables.PublishRuntimeVariableSet` 与全称改名；SDK（Go `Clients` + helpers / TS F-13 生成 + 手写 `Transport`/`realtime`）、Console 切统一契约（`leaderboards` 等不再走 `proto/console`）、CLI `admin` 三流式端点上线并删 CLI 全部 DB 代码（`import_guard` 收紧 + `pkg/runbook` 迁移）、Runbook 切 18 动词新映射与 ~900 行注册表 | 每域原有业务规则集成测试全部保留并通过（支付验签、订阅扣费、资产过期、榜结算、RLS 权限、数组 8 算子、Runtime Variables epoch/50 版淘汰/D3/D10 等）；mass assignment 越权测试矩阵（每个合并 RPC 的非白名单字段测试 100% 拒绝）；`import_guard` 零 SQL 包零 `internal/` 通过；Runbook 18 动词 up/down/dry-run/重入测试通过 |
| **阶段 5：旧包与旧运行时退役 + 文档大扫除** | `chore/retire-legacy-api-and-worker` | 删除 `proto/client/v1`、`proto/server/v1`（保留被复用或并入的 `shared`）、`proto/console` 中已合并的重复业务文件（仅留仍需要的或全部并入后清空 `proto/console`）与对应旧 handler/路由注册；删 `cmd/worker` 与 Dockerfile `/usr/local/bin/worker`；删 Redis 总线 Stream 代码与旧 `subscriber.go`；删除独立 Wire 残留（本仓去 Wire 可提前在阶段 1/2 做）；`docker-compose` 与 Helm 切 `server --role=api/worker`；**AGENTS.md 重写压缩到 ≤4KB**（删历史阶段编号/事故日期/已退役 `_perms`/`c_<base32>`/`method_auth` 等黑话，写入新包名、`resource:op` scope、自定义 verb kebab-case 与路由测试、禁 `inherit_default` 规则）；归档 `docs/review`/`prompts` 等过程文件、压缩过时 POC 门禁文档 | 全仓 grep 无 `torchwood.client.v1`/`torchwood.server.v1`/`torchwood.console.v1` 残留引用（历史归档文档除外）；`docker compose up` 完整业务冒烟通过；`mise run test` 与前端构建通过；`AGENTS.md` ≤4KB |

---

## 8. 拍板清单（Q-01 ~ Q-27）

为方便你批复，我把 27 个拍板项拆成两组：**组 A 是交叉验证已用源码/编译器证明纯技术对错的终局项（15 项）**，一般只需确认或指出异议；**组 B 是真正涉及产品口径、业务兼容或运维风险接受的选择（12 项）**，值得你重点过一遍。两项组合计有默认值，若回复“**组 A 全部同意，组 B 按推荐，除了 Q-xx 选 B**”即可直接定稿。

### 8.1 组 A：技术终局确认项（默认全部按推荐执行）

| 编号 | 议题 | 交叉验证终稿推荐 | 推荐方案要点 | 备选方案与未选理由 |
|---|---|---|---|---|
| **Q-01** | 合并接口防越权守卫方式（原 §4.2） | **修正方案 A+（laneSpec 声明式分流）** | 为每个合并 RPC 声明静态 `laneSpec`（字段白名单 + 源用例 Command 映射 + 响应投影），杜绝裸 `GuardBranch` 兜底；字段级写白名单在写库前强制过滤 | 纯 policy OR 后 handler 内自由分支（安全审计已证危险） |
| **Q-02** | `CreateSession` / `StartChallenge` 混合分支鉴权与 OpenAPI security 表达（原 §4.2.2） | **纯 anonymous 外层 + 唯一本地 `branchDecider`（拆回后）** | `CreateSession` 源全匿名故外层 `anonymous:true`（补公共 `project_id` 与分支级限流）；`StartChallenge` 外层 `anonymous:true`，仅 `email_verify`/`oauth_link_authorize`（及 Q-04 选 B 时的 `email_change`）在 `branchPolicies` 声明为 `principal_kind(user)` 子策略；`CompleteChallenge` 拆出 `oauth_link` 后纯 `anonymous`；OpenAPI 用 F-10 `SecurityMapper` 输出分支变体并写 `x-authz-branches` | 给 proto `Alternative` 加 `anonymous` 字段（A/B 已证四重冲突，驳回） |
| **Q-03** | 2 处【能力补齐】标注的处理（原 §5） | **B：不引入超出源 265 的新能力；更正备注** | 经反射核实：`DeleteBoard` 本就对应源 `console.DeleteLeaderboardBoard`（policy 为 `permission(owner)`），非新能力，保留并去掉【能力补齐】误标、恢复源 `permission(owner)`；`Publish` 的 `description` 源已支持。不额外新增源 265 之外的 RPC 能力 | 打包做额外能力补齐（模糊边界） |
| **Q-06** | `AssetDef` 的 `Def` 缩写是否全称化（原 §6.4） | **A：保留 `AssetDef`** | 保持现有领域专有名词 `AssetDef`/`AssetHolding`（用户全称规范仅针对 `Runtime Variables`，不扩大战果） | 改为 `AssetDefinition` |
| **Q-07** | `ApplySchemaChanges` 事务与在线 DDL 语义（原 §6.2） | **A+ SRE 修正：属性纯批单事务、索引纯批 CIC、禁混批** | 纯属性批（1~32 项）在 `withOwnerTx` 单事务全或无（`lock_timeout=5s`、`statement_timeout=45s`、handler deadline 50s < pgdriver 60s、集合级 `pg_advisory_xact_lock`、内存预演全部状态转移）；纯索引批走在线 CIC 同步等待终态；混批直接报 `InvalidArgument`（`CATALOG.DDL_MIXED_BATCH_UNSUPPORTED`） | 7 个分支全塞一个 DB 事务（CIC 报 25001 错）或全退回事务内普通建索引（大表 SHARE 锁分钟级写停服） |
| **Q-08** | Runtime Variables 批量发布的版本 `action` 枚举（原 §6.3.3） | **A：新增 `PUBLISH` 枚举值** | 版本记录 `action` 新增 `PUBLISH`（DB 列为无 CHECK 的 TEXT，代码保留对旧 action 字符串的解析兼容；基线表不加固化 CHECK） | 复用 `UPDATE` 语义 |
| **Q-10** | OAuth 浏览器跳转/回调裸 HTTP 路径（原 §4.6.2） | **A：保留 OAuth 专用裸路径与浏览器重定向语义** | OAuth 授权发起重定向与 provider 回调保持专用裸 HTTP 路由（浏览器 302 跳转无法走 JSON gRPC 响应），并纳入 `KindHTTP` 策略登记 | 强制改成 gRPC JSON RPC |
| **Q-11** | OpenAPI 分组标签 `label` 取值（原 §3.2） | **A 条件版：使用 Service 短名（如 `Databases`、`Assets`）作稳定分组 tag** | `label` 仅作 OpenAPI 分组 tag，同时由 F-10 `SecurityMapper` 保证每个 operation 的 OpenAPI `security` 与真实 `policy`（含分支策略）一致，废弃单一文件顶层 `security` 声明 | 沿用 `PUBLIC/END_USER/PERMISSION/SERVER` 四标签（合并后无法表达混合策略） |
| **Q-12** | SDK 上保留旧方法名 facade 的范围（原 §6.5） | **B：不生成 1:1 旧签名双 facade，改提供显式 helpers + 一次性 codemod（三方独立视角一致投 B）** | Go 直接复用 `apiv1` 生成的 gRPC stub（`sdk/go` 底层即走 9060 gRPC）+ 可选 `Clients` 聚合 struct；TS 由 F-13 `protoc-gen-grpcapi-ts` 生成新资源树方法层。SDK 另附少量显式手写 helper（如 `signInWithPassword` 处理 token 注入）与一次性 codemod 脚本 | 生成带字段映射 DSL 的旧签名双 facade（把隐藏语义搬进生成模板） |
| **Q-13** | `WebhooksService.GetDelivery` 是否保留独立 RPC（原附录 C.2） | **B：保留独立 `GetDelivery` RPC（终审推翻 tooling 的 Q-13 A）** | 恢复 `GET /v1/webhooks/{webhook_id}/deliveries/{delivery_id}` 返回单 `WebhookDelivery`（真 `NotFound`、双键归属校验）；`ListDeliveries` 只返回分页列表。否决 tooling 的“SDK helper 把空数组转 404”折中（导致裸 HTTP 与 SDK 行为分裂） | A：并入 `ListDeliveries`（列表过滤语义与 404 冲突） |
| **Q-14** | 废止 175 硬指标，定稿 **24 Service / 183 RPC**（新增） | **A：确认 183 矩阵并同步修订 C5 文字** | 8 项信任根/业务语义硬冲突拆回各净增 +1（175+8=183），Service 仍 24；全部 183 项显式声明完整 `policy` 且 `inherit_default` 恒为 false | 死守 175 强行合并（已证越权或语义丢失） |
| **Q-15** | 废止 `View()` 五档反推与硬编码包前缀（新增） | **A：直接消费 `policy.Set` IR + DNF Rules + `TenantContext`** | `ScopeVocabulary`/`ScopeRuleOf`/`AllowedAdminRoles` 改读 `policy.Set` IR；`ProjectIDAllowlist` 改 `project` RequirementKind/`TenantContext`；审计与 `isClientFace` 删除 `/torchwood.*.v1.` 字符串匹配；`InvokeJSON` 去硬编码包前缀；`ScopeVocabulary` 统一 `:` 语法并做存量 Key scopes 幂等迁移 SQL | 扩展 `View` 兼容嵌套 DNF（保留五档历史包袱） |
| **Q-16** | 修复 `servePublic` 跳过后处理与多 session cookie 歧义（新增） | **A：认证出非 nil Principal 一律执行 `finalizePrincipal`（含 `ValidateAdminProjectAccess`）** | 匿名端点上只要携带合法凭证就完整建 Principal 并做 `X-Torchwood-Project` 覆盖与项目权限校验；无效凭证统一拒降级（401）或按明确凭证类型规则处理；多 cookie 在写操作/Auth 端点直接 401，读操作按目标项目精确消歧；同步补 `WithAPIKeyFailThrottle` | 维持 `servePublic` 现状由 handler 各自补偿 |
| **Q-20** | 拦截器链序与审计计量口径重构（新增） | **A：Authz 前移至审计/用量之前并改审计显式白名单** | 链序固定为 `ClientInfo → Authn → Authz → RateLimit → Validate → Audit → Usage`；authz 拒绝只由统一决策回调写 1 条拒绝审计；审计准入用显式写操作标签（默认不记成功读、记写与失败），`auditSilent*` 启动死键检查；脱敏词表补 `otp`/`code`/`secret`/`password` | 保留现链序仅补旧键字符串（authz 拒绝双审计与读风暴风险） |
| **Q-21** | 15 条裸 HTTP 路由鉴权统一纳入 `policy.Set`（新增） | **A：全部登记为 `KindHTTP` Operation 走 `authz.HTTPMiddleware`** | multipart 上传下载、文件 token 下载、支付渠道回调、函数 trigger、well-known 等 15 条路由在注册处绑定固定 `Operation`（验签回调类标记显式 `anonymous`/外部验签元数据），用同一 `Decider` 求值；废止 `ScopeRuleOf` 按 `StorageServiceCreateFile` 常量查找；加启动守卫保证无遗漏；保持现有计量口径（chunk 不重复计 API 调用） | 只改常量字符串名继续用 `ScopeRuleOf`（已证实非 server 面返回 nil） |

### 8.2 组 B：产品口径、业务与运维风险权衡项（请重点评审）

| 编号 | 议题 | 推荐选项 | 推荐方案与影响 | 备选方案（选 B 的效果） |
|---|---|---|---|---|
| **Q-04** | 换邮箱发起入口归口（原 §6.1.3） | **B：收口到 `StartChallenge` 的 `email_change` 分支** | `StartChallenge` 增加 `email_change` purpose（需登录分支，带 `new_email` 与确认 `url`），`UpdateUser` 不再接收 `url` 触发换邮箱；确认仍走 `CompleteChallenge(email_change_confirm)`（与源 `ConfirmEmailChange` 对齐）（两者 RPC 数均不变（183）；B 使所有发邮件动作集中在 `StartChallenge`） | A：发起仍走 `UpdateUser(email, url)`（需登录，走 User 管理 lane） |
| **Q-05** | `prefs` / `labels` 统一 Patch 规则（原 §4.3） | **第三方案：`prefs` RFC 7386 递归 merge + 显式全量选项；`labels` 移出自助 map** | `prefs` 统一为 RFC 7386 递归合并（`null` 删键），另设 `optional bool replace_prefs` 表达整体覆写；`labels` 因映射为 `RoleLabel` ACL 角色，移出通用 map 语义：自助硬拒（403），仅管理 lane 整体覆写（文档与 SDK 统一语义；根除 `labels` 越权） | prefs 顶层浅 merge / labels map merge（有提权与语义冲突风险） |
| **Q-09** | `PublishRuntimeVariableSet` 是否支持全量替换模式（原 §6.3.3） | **受限 A：支持 `replace_all`，但强制 CAS + 非空/确认护栏** | 默认 `replace_all=false` 为增量（`upsert[]` + `delete_keys[]`）；`replace_all=true` 时必须同时传 `base_revision`（CAS 乐观锁）且若结果为空集要求显式 `confirm_clear=true`，防误清空整组配置（防护误清空生产开关；RPC 数不变） | 不支持全量替换（只能增量 upsert/delete） |
| **Q-17** | 自助改密与改资料字段边界（配合 Q-04） | **A：`UpdateUserPassword` 唯一改密入口，`UpdateUser` 剥离自助密码/直改邮箱** | 改密唯一走已有的 `UsersService.UpdateUserPassword`（`PUT /v1/users/{id}/password`，本人必填 `old_password` 并注明撤销会话、管理端免填），`UpdateUser` 移除自助 `password`/`old_password` 与直改 `email`；`labels`/`status`/`email_verified` 自助硬禁（复用原 175 已收录的 `UpdateUserPassword`，**RPC 总数 183 不变**） | `UpdateUser` 保留 `password/old_password` 兼容源 `UpdateAccount` 习惯 |
| **Q-18** | 排行榜榜单读取的公开/跨主体口径（新增） | **A（推荐忠于源）：不借合并放宽源可见性** | `ListTop` 保持源策略（需登录或对应管理凭证，非匿名开放）；`GetEntry` 普通端用户只能查自己（`subject_id` 为本人/`me`），查他人需源管理策略；未来若要公开榜另立显式版本策略（仅 policy 注解与文档明确，RPC 数不变） | B：借统一 RPC 放开匿名看榜或登录用户互查他人分数（改变源隐私口径） |
| **Q-19** | 用户组可见性与成员邮箱暴露（新增） | **A（推荐忠于源并剔除敏感字段）或 B：请拍板** | A：本期保留源“登录用户可 ListGroups/GetGroup/ListMemberships”行为并在文档明示风险，但端用户响应剔除管理 `prefs` 与成员不必要 `email` 字段；B：本期直接收紧为仅群成员/管理员可读（影响 `Groups` 的 List/Get/ListMemberships 3 个 RPC） | B：收紧为群组成员或本人可读（改变源兼容行为，app 查询加成员过滤） |
| **Q-22** | Outbox 管理 RPC 是否开放 HTTP 网关（新增） | **A（推荐显式开放并精确鉴权）或 B：保持 gRPC-only** | A：统一 gateway 注册时显式注册 `OutboxService` 两 RPC，policy 已精确限定为 `admin_role(admin,owner) OR scope(outbox:...)` 并纳入权限矩阵测试；B：保持 gRPC-only（网关不注册 Outbox，运维排障用 gRPC 或内网端口）（决定运维死信查询/重投是否可经 HTTP 访问） | B：保持 `grpc_gateway.go` 中 Outbox 不注册 HTTP 路由 |
| **Q-23** | `tw_authenticator` 持 `tw_system` 成员资格的 DSN 信任边界（B 人类拍板 1） | **A（推荐内测接受风险并做纵深加固，GA 前拆）** | 内测不拆双连接池（避免 +600~1000 行复杂度与破坏同事务 `SystemPrincipal` 读回一致性 D5）；补齐 RLS `_tenant = public.tw_tenant()` 绑定、`tw_set_document_acl` update 权限自证与零残留纪律。明确接受残余风险：`tw_authenticator` 口令泄漏可被 `SET ROLE tw_system` 绕过 RLS。B：本期就拆独立登录角色连接池（属内测安全边界签字确认项） | B：本期直接拆业务连接池与 system 登录账号（更安全但改动大） |
| **Q-24** | API Key `allowPrivilegedGrant`（代授非自身角色 ACE）是否收紧（B 人类拍板 2） | **A（推荐收紧代授，保留自身角色授予）或 B 保留源兼容** | B 默认保留源 `server` 行为但强制 `keys` 调用授权接口必须命中写 scope；A 收紧为 API Key 只能给文档授予自身持有的角色（`key:<id>`/`keys` 或 scopes 对应角色标签）子集，跨角色代授仅允许 `owner/admin` 人类管理凭证。存量 Key `:`/`.` 混用 scope 迁移 SQL 均随 Q-15 执行（影响第三方通过 API Key 分配文档 ACL 的能力） | B：保留源兼容（API Key 持写 scope 即可授任意非自身角色标签 ACE） |
| **Q-25** | 轮换 `jwt.secret` 时的会话中断窗口（B 人类拍板 3） | **A（推荐内测接受）：不额外做 JWT 双钥验签** | 换 `jwt.secret` 后旧 JWT 立即失效（滚动期新旧 Pod 签发的 JWT 互拒），`roles_sig` 的 `previous` 双槽仍保留保证 API Key 与在途事务不断流。B：额外立项 `jwt.previous_secret` 双钥验签（改 `pkg/jwtparser` 与配置）实现 JWT 也无感滚动（运维换主密钥窗口操作约定） | B：做 `jwt.previous_secret` 双钥验签（增加配置与验签分支维护） |
| **Q-26** | 同步 `ALTER TYPE` 大表重写阈值与确认护栏（B 人类拍板 4） | **A（推荐）：设软阈值 + 显式确认参数，超阈值引导维护窗口** | `migrate_attribute` 非元数据类型转换（如 `TEXT→BIGINT` 会整表重写持 ACCESS EXCLUSIVE）设默认软阈值（建议 500 万行）与 `lock_timeout=5s`；超过阈值且未显式传 `allow_rewrite=true`（或 CLI 加 `--allow-rewrite`）时返回 `FailedPrecondition` 提示维护窗口执行，不保留 `catalog_migrations` 异步工具链。B：不设阈值仅靠 45s statement_timeout 自然超时回滚（防止大表业务高峰反复超时重试） | B：不设行数阈值（靠超时保护） |
| **Q-27** | 双 SDK `event_id` 去重与 TS `last_seq` 是否本批同步发布（B 人类拍板 5） | **A（推荐本批同步做）** | TS SDK `subscribe` 帧补按频道追踪的 `last_seq` 发送与 `resync:` 原因零退避分支；Go 与 TS SDK 各加约 1 万容量的有界 LRU `event_id` 去重。上线后 WS 重连重放与 overlap 补投完全闭环、可安全放大重放重叠窗。B：延后做（服务端暂不放大重放下界，业务自行容忍重叠事件）（改动量小（两端各约几十行）但直接决定实时重连不丢不重体验） | B：延后到下一批 SDK 发布（服务端保守控制重叠） |

---

## 附录 A：`api-v1-target-contract.json` 使用说明

该文件随本文一并提交（位于 `docs/design/api-v1-target-contract.json`），是**唯一权威的 183 RPC 机器清单**，用于后续自动编写 proto、生成权限矩阵测试、生成文档对照表，杜绝手写搬运出错。

- 顶层字段：`package`（`torchwood.api.v1`）、`service_count`（24）、`rpc_count`（183）、`services[]`（按本文 §4.2 顺序排列，每个含 `name`、`rpc_count`、`rpcs[]`）。
- 每个 RPC 条目字段：
  - `name`：目标 RPC 名；
  - `http_method` / `http_path`：统一 HTTP 方法与路径（含 `{id}`、`{collection_id}` 等已验证可绑定的参数名）；
  - `method_spec_text`：`option (grpcapi.v1.method) = { <此处文本> }` 的内嵌内容（`policy { ... }` 片段）。**全部 183 条已通过真实 Go `prototext.Unmarshal` + `policy.ValidateWith` 校验**。写 proto 时严禁添加 `inherit_default: true`；
  - `policy_compact`：供人快速阅读的紧凑表达式（与 `method_spec_text` 同源生成）；
  - `request_notes`：请求/响应语义要点摘要（含字段名提示；实施时须对照 `tw_proto_dump.json` 中的源 Request 真实字段名逐一落字段号，不能凭摘要省略字段）；
  - `sources`：该目标 RPC 精确承接的源 RPC 完整列表（格式 `<pkg>.<Service>.<Method>`），**183 项的 `sources` 拼起来恰好是全部 265 个源 RPC，无遗漏、无重复**；
  - `change_note`：变更或拆回说明。
- **实施 proto 编写方式**：建议写一个一次性生成脚本读取本 JSON 生成各 `.proto` 中的 `service X { rpc ... }` 骨架与 `(grpcapi.v1.method)` 选项块，Request/Response 消息引用在评审完模型字段后补齐并跑 `buf lint`/`buf build` 与 `protoc-gen-grpcapi` 生成注册代码。

## 附录 B：交叉验证过程产物索引（备查）

过程报告保存在本次会话的机器临时目录 `C:\Users\1234\AppData\Local\Temp\`（它们未提交进仓库，本文与 JSON 已吸收所有有效结论，后续实施**不依赖临时文件**）：
- 独立设计报告：`tw_design_r1_grpcapi.md`、`tw_design_r1_igniti.md`、`tw_design_r1_security.md`、`tw_design_r1_data.md`、`tw_design_r1_tooling.md`；
- 交叉验证裁决书：`tw_cross_a.md`（框架收敛与 F 表）、`tw_cross_b.md`（安全/存储/SRE 终裁）、`tw_cross_c.md`（契约/工具链终裁）；
- 真实反射与验证数据：`tw_proto_dump.json`（265 RPC/456 message 源字段与源 policy）、`tw_policy_fix.json`、`final183.json`、`verify_final183.go`（183 项策略编译验证器，输出 `PASS`）、`tw_route_check_b.py` 与 `tw_goroutecheck/`（Python + Go 真实路由匹配验证，183 RPC + 15 裸 HTTP 共 198 条 0 冲突）。
