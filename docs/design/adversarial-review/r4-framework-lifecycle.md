> **存档说明**：本文件为「R4 框架下沉 F-01~F-20 / 发布铁律 / 生命周期红队（子代理 adv-framework）」提交的原始报告全文，未删改其正文，作为审计证据留档。
> 主代理交叉复核后确认的结论、归并去重结果，以及对本报告中个别措辞/过期日志的修正，**一律以主裁决报告 `../api-v1-adversarial-review.md` 为准**。

---

# Torchwood API v1 终稿：框架下沉 F-01~F-20、发布铁律与进程生命周期红队审查报告（R4）

## 审查基线、路径约定与纪律确认

- **审查对象**：`docs/design/api-v1-cross-review.md`（下称「终稿」，行号均指该文件）及 `api-v1-target-contract.json`。
- **对照源码基线**（均只读核查，未改动任何文件）：
  - `grpcapi` 根：`D:/Codes/qiulin/deeplooplabs/grpcapi`，HEAD = `625895a` = tag `v0.6.0`（同一 commit 同时是 tag `genproto/v0.5.0`）。
  - `igniti` 根：`D:/Codes/qiulin/deeplooplabs/igniti`，core `v0.2.0`，contrib 按各自独立 tag/module（`builtin` `v0.2.1`、`schedule` `v0.1.0`、`cluster` `v0.1.0`、`config` `v0.2.0`、`web` `v0.1.0`、`grpc` `v0.1.0`）。
  - `torchwood` 根：`D:/Codes/qiulin/deeplooplabs/torchwood`，根 module 全名为 `github.com/torchwoodcloud/torchwood`。
- **文中路径简写**：`grpcapi/<path>`、`igniti/<path>`、`torchwood/<path>` 分别相对上述三仓根目录；module cache 文件写明模块版本；`decode.go` 指 `google.golang.org/protobuf@v1.36.12/encoding/protojson/decode.go`。
- **证据级别**：
  - 【实测复现】：在 `C:/Users/1234/AppData/Local/Temp/adv_fw_work/` 实际执行 Go 命令或公网 proxy 查询得到的结果。
  - 【源码实证】：直接阅读指定文件与行号核实的事实。
  - 【逻辑推演】：由上述源码控制流/Go module 语义推导出的必然或高概率后果。
- **纪律复核**：报告完成后三仓 `git status --short`：`grpcapi`、`igniti` 完全干净；`torchwood` 仅有任务开始前就存在的 `?? .workbuddy/`。所有实验文件均在 `Temp/adv_fw_work/`（`rawbadconn.go`、`reltest/`、`sdktest/`、`modcache/`）。未在三仓执行 `go get`/`go mod tidy`/`buf generate`。

---

# 第一部分 F-01~F-20 逐项裁决

## 1.1 裁决汇总

| 裁决类别 | 数量 | 编号 |
|---|---:|---|
| **维持原提案可行**（方向与 module 归属正确，仅需常规实现细节/措辞小修） | **6** | F-04、F-05、F-07、F-14、F-16、F-19 |
| **方案有缺陷需修改后可行** | **12** | F-01、F-03、F-06、F-08、F-09、F-10、F-11、F-12、F-13、F-17、F-18、F-20 |
| **当前策略 IR 下技术不可行**（代数契约自相矛盾/目标函数不可表达） | **1** | F-02 |
| **重复造轮子 / 零收益范围膨胀，建议移出本批** | **1** | F-15 |
| **合计** | **20** | 非「维持原提案可行」共 **14** 项，详述见 1.3 |

## 1.2 逐项裁决总表

| 编号 | 名称 | 裁决 | 关键代码证据（`file:line`） | 一句话理由 |
|---|---|---|---|---|
| F-01 | `MethodSpec.metadata` 与 Manifest 透传 | 方案有缺陷需修改后可行 | `grpcapi:proto/grpcapi/v1/policy.proto:49`；`grpcapi:policy/spec.go:195`；`grpcapi:policy/build.go:333-334`；`grpcapi:policy/protopolicy/protopolicy.go:104` | field 9 空闲、链路真实，但 `policy.Operation.Metadata` **已存在**且被 `preset`、`method`/`path` 占用键，且 BSR push 不在 CI、旧库遇 field 9 会 fail-closed 拒绝启动。 |
| F-02 | `policy` 显式 DNF `Intersect`/`Union`/`Normalize` | 当前策略 IR 下技术不可行 | `grpcapi:policy/spec.go:74-81`；`grpcapi:authz/decider.go:92,104,120`；`grpcapi:policy/build.go:272,393-405` | `Policy.Forbid` 是全局否决且无组内取反，`Union` 不同 `Forbid` 或含匿名分支的策略会算错；签名返回 `Policy` 无 `error` 却要「超 256 组报错」；冻结 `andPolicy` 又造第二个 `Intersect`。 |
| F-03 | ExtraRoute 规则闭环 + `Metadata`/`Middleware` + 反向守卫 | 方案有缺陷需修改后可行 | `torchwood:cmd/server/internal/runtime/grpc.go:154`；`grpcapi:server/server.go:181,289,518-528`；`grpcapi:server/registration.go:157-165`；`torchwood:cmd/server/internal/runtime/grpc_gateway.go`（`mux.HandlePath`） | Torchwood 开了 `DisableHTTP: true` 且 15 条裸路由挂在 gateway `mux.HandlePath` 上，根本不走 `server.ExtraRoute`；`cfg.Policy != nil` 时 `PolicyOptions.Rules` 在 `server.New` 里被跳过；`AssertRouteTable` 收 `testing.TB` 无法直接给普通 preflight 用。 |
| F-04 | `authn` `ContextEnricher` 与结构化失败事件 | 维持原提案可行 | `grpcapi:authn/authn.go:166-168`；`grpcapi:authn/interceptor.go:92,114,150,190` | 现有 `Enricher` 在 `principal.With` 前原地改 `*Principal` 且改不了 ctx，新增返回新 ctx 的 `ContextEnricher` 是纯增量通用 SPI。 |
| F-05 | `authz` 公开单谓词 `Match` 与合成策略 `Check` | 维持原提案可行 | `grpcapi:authz/decider.go:38,66,111,124,167` | 纯导出包装已有 `matchRequirement`/`Decide`，不改 `Decider` 接口；需写死方法签名与 nil Principal 短路边界（见 1.4）。 |
| F-06 | `scope` HTTP `FieldID` PathValue、`CombineID`、`Token` | 方案有缺陷需修改后可行 | `grpcapi:policy/scope/resource.go:144,232-239,263-271` | `FieldID` 缺失参数返回 error 而非空串 nil，与 `CombineID`「遇错短路、空串才继续」直接冲突；`r.PathValue` 在 gateway `mux.HandlePath` 下为空；`Token` 受 `isOp` 只认 `read/write/admin` 限制。 |
| F-07 | `ClientInfoInterceptor.HTTP()` | 维持原提案可行 | `grpcapi:interceptor/trusted_proxy.go:68-78,120`；`grpcapi:interceptor/clientinfo.go` | 直接复用现有 `TrustedProxies.ResolveClientIP` + `contextx.WithClientInfo` 即可实现，只需同步清理 `X-Real-IP`。 |
| F-08 | `authz` `Obligations` 写入下游 ctx（含 PerMessage） | 方案有缺陷需修改后可行 | `grpcapi:authz/http.go:74-76`；`grpcapi:authz/interceptor.go:100,202,208`；`grpcapi:authz/http.go:37` | Unary/HTTP 容易；但 `authzStream` 未实现 `Context()` 且流实例贯穿整个 handler，逐消息改写 `Context()` 有并发竞态与语义歧义，Torchwood 净收益仅 30~80 行。 |
| F-09 | `csrf.Config.ErrorWriter` | 方案有缺陷需修改后可行 | `grpcapi:csrf/csrf.go:19-40,98,103,108`；`torchwood:cmd/server/internal/runtime/grpc.go:161` | API 本身通用易加，但 Torchwood 未 import `csrf` 且显式 `AllowNoCSRF: true`，40~80 行收益对 Torchwood 是虚的，非本批必要项。 |
| F-10 | `openapi` 保真与 `SecurityMapper` | 方案有缺陷需修改后可行 | `grpcapi:openapi/openapi.go:46,60,105,113,132,330`；`grpcapi:policy/spec.go:79` | `SecurityMapper` 若收 `openapi.Operation` 拿不到未拍平的 DNF `Policy`；OAS 3.0 `Discriminator` 不适用于「分支字段名做 key」的 protojson oneof；`Build` 不含 15 条裸 HTTP；漏 `uint64` 等整型。 |
| F-11 | `openapi` `FilterDocument`/`Summarize`/`OperationInputSchema` | 方案有缺陷需修改后可行 | `torchwood:docs/design/api-v1-cross-review.md:1063,1079-1081`；`grpcapi:policy/spec.go:79` | `scope_required` 单数与按 `scope_prefix` 裁剪把 DNF 多分支 OR 压扁、隐藏有权工具；`{path,query,body}` 三段式与 F-13 扁平 `req` 入参不一致；工具变体展开属 LLM 适配层，不该全塞进通用库。 |
| F-12 | `protoc-gen-grpcapi` 聚合/`scope`/`Clients` | 方案有缺陷需修改后可行 | `grpcapi:cmd/protoc-gen-grpcapi/main.go:25,32,66,76-115`；`torchwood:genproto/go.mod:1-10`；`torchwood:cmd/server/internal/runtime/provides.go:47,58-59` | 未加 `ParamFunc` 传参会报错；无条件生成 import `grpcapi/server` 的默认 Registration 会污染 `genproto`/`sdk/go` 子模块（且根 `go test ./...` 不编译它们）；`scope` 实为 descriptor option 而非 AST，`preset` 静态提取不到，`apiOfPackage` 在新包名下全落 `default`。 |
| F-13 | `protoc-gen-grpcapi-ts` | 方案有缺陷需修改后可行 | `torchwood:docs/design/api-v1-target-contract.json`（183 RPC 统计）；`torchwood:sdk/typescript/src/http.ts` | 护栏一刀切拒绝非 `body:"*"` 会留下大量 POST/GET query 手写洞；`{path,query,body}` 切分规则未定义；单键 oneof 丢公共字段；4,500~6,000 净减未扣 Console 3,417 行与现有 `Transport` 适配成本。 |
| F-14 | `testkit/authzmatrix` | 维持原提案可行 | `grpcapi:guard/route.go:32`；`grpcapi:guard/matrix.go:33` | 测试辅助包直调 `Decider` 与纯变异器不碰运行时默认行为，归属合理；仅需先收敛最小签名（P2 不阻塞本批 P0/P1）。 |
| F-15 | `ratelimit` 多桶 `Buckets`/`RequestKey` | 重复造轮子/低收益，建议移出本批 | `grpcapi:ratelimit/ratelimit.go:4-6,28-39`；`torchwood:docs/design/api-v1-cross-review.md:275` | Torchwood 生产用 Redis 限流、终稿 §3.5 自己写明「不换 ratelimit」（净减 0~50 行），给内存参考实现加多桶是零收益膨胀。 |
| F-16 | `schedule` `WithObserver`/`WithInitialDelay` | 维持原提案可行 | `igniti:contrib/schedule/schedule.go:60,63,67,74,182-191,305,343-346,358-408` | 在独立 module `contrib/schedule` 内加 Observer 能拿到外部包装拿不到的 skip/panic 原因；`WithExclusive/WithLock/WithTaskTimeout` 现版 `v0.1.0` 已有无需等发版（observer 隔离与 ctx 取消注意见 1.4）。 |
| F-17 | `contrib/pglock` | 方案有缺陷需修改后可行 | `igniti:contrib/cluster/cluster.go:28-41,239-257`；GOROOT `database/sql/sql.go` `Conn.Raw` | `driver.ErrBadConn` 丢物理连接经实测有效，但 session 级 advisory lock **没有 TTL**，不能等价实现 `cluster.Elector` 的租约语义；需补 Renew 探活、轮询退避、连接池占用约束与 `sql.ErrConnDone` 忽略。 |
| F-18 | `builtin/health` `Tracker` | 方案有缺陷需修改后可行 | `igniti:contrib/builtin/health/health.go:58`；`igniti:contrib/builtin/clock/clock.go` | 同模块 `builtin/clock` 与 `builtin/v0.2.2` tag 可行；但 `Register(h, maxAge)` 单阈值注册整个 Tracker，无法同时监控 1m 心跳任务和 5~10m 清理任务（不是误报就是漏报）。 |
| F-19 | `builtin/ordered` 死锁修复 | 维持原提案可行 | `igniti:contrib/builtin/ordered/ordered.go:45,70,91-95,132-138` | 死锁源码级属实（子 unit 失败返回后 `collect` 阻塞等健康常驻兄弟 unit，外层永远收不到错误）；`runCtx+cancel` 修复正确，仅「不改 `NewWithBudgets`」一句提到的函数**根本不存在**，删掉该名即可。 |
| F-20 | `contrib/pgnotify` | 方案有缺陷需修改后可行 | `pgdriver@v1.3.0/listener.go:57,74-84,110-146,225,253,298` | `pgdriver` **已导出 `NewListener(*bun.DB)` 与 `Listener.ReceiveTimeout`**（提案称未导出失实）；需明确是包装 `pgdriver.Listener` 还是自建裸连接循环，处理内部自动重连与外层 `Resync` 的顺序、Close 幂等及 60s ReadTimeout。 |

## 1.3 非「维持原提案可行」14 项详述（问题 / 后果 / 修正）

### F-01 `MethodSpec.metadata` —— 方案有缺陷需修改后可行（P0）

1. **「给 `policy.Operation` 增加 `Metadata`」与现状不符，且有键冲突风险**（终稿 176 行）。
   - 【源码实证】`policy.Operation.Metadata map[string]string` 已存在于 `grpcapi:policy/spec.go:195`，`Clone` 已深拷贝（`spec.go:203-207`）。它已被框架自用：`policy/build.go:333-334` 写入 `"preset": presetName`；`server/registration.go:157-165` 为 `ExtraRoute` 生成 `Operation` 时写入 `Metadata: {"method":..., "path":...}`，且 `server/server.go:814-816` 的 `validateExtraConflicts` 依赖这两个键。
   - 同理 `surface.Operation` 内嵌 `policy.Operation`，已自动携带 `Metadata`，无需另加字段（`protopolicy/protopolicy.go:71` `Method()` 返回的 `policy.MethodSpec`（定义于 `policy/provider.go:21`）当前**没有** `Metadata` 字段，这一层才真要加）。
   - 【逻辑推演】后果：若按终稿字面「新增字段」实现会编译失败；若把 proto `metadata` 整体覆盖赋值给 `op.Metadata`（而不是并入已有 map），会抹掉框架写入的 `"preset"`，导致 preset 追踪或 ExtraRoute 冲突检查异常。
   - **修正**：明确改为「`policy.MethodSpec` 增 `Metadata`；`protopolicy` 在 `buildOperation` 既有 metadata 基础上**并入**（遇 `preset`/`method`/`path` 保留键冲突显式报错或前缀约定如 `x-`）」；`ManifestOperation`（`policy/manifest.go:22`）增 `json:"metadata,omitempty"` 可行。

2. **Git tag `genproto/v0.6.0` 与 BSR `buf push` 不同步，且旧库 fail-closed**。
   - 【源码实证】proto 源在 `grpcapi/proto/grpcapi/v1/policy.proto`（`MethodSpec` 当前最大字段 49 行 `stream_auth = 8`，无 `reserved`），Go 生成物在独立 module `genproto/`（`go_package` 为 `genproto/grpcapi/v1`）。`grpcapi/.github/workflows/release.yml:1-51` **没有任何 `buf push` 步骤**（也没有安装 buf）；`ci.yml:39-63` 只跑 `buf lint`、`buf generate` 和 `git diff`，没有 `buf breaking`。
   - 【源码实证】`protopolicy.go:104` 的 `checkUnknownTree` 默认拒绝未知字段字节；Torchwood 以默认选项加载 `protopolicy`（`torchwood:cmd/server/internal/runtime/provides.go:47` 附近构建）。一旦新 proto 先于新库发出，旧 `grpcapi` 二进制解析带 field 9 的 `MethodSpec` 会报 unknown field 而启动失败。
   - **修正**：顺序必须是「发 `grpcapi/genproto` `v0.6.0` → 发 `grpcapi v0.7.0`（代码支持 field 9）→ Torchwood 升级 `go.mod` 并重新 `buf generate`」。BSR 侧手工 `buf push` 后把 commit/revision 钉进 Torchwood `buf.lock`，与 `go.mod` 在同一 PR 更新（详见第二部分）。

### F-02 `policy` DNF 代数 —— 当前策略 IR 下技术不可行（P1）

这是 20 项中唯一一个**数学/契约层面按现签名无法实现**的提案。

1. **全局 `Forbid` 无法表达分支级否定（DNF 的 `Union`/`Intersect` 会算错）**。
   - 【源码实证】`Policy` 结构（`grpcapi:policy/spec.go:74-81`）为 `AnyOf [][]Requirement`（`spec.go:79` 注释明确每个内层切片是 AND 组）+ **顶层全局** `Forbid []Requirement`（80 行）+ `Require`（AND）+ `Anonymous`。`Requirement`（`spec.go:44-55`）没有取反/`not` 字段，`Alternative`（`proto/grpcapi/v1/policy.proto:84-90`）同样只有正向 authenticated/roles/permissions/scopes/require。
   - 【源码实证】`authz/decider.go:92`（匿名分支）与 `:104`（非匿名分支）都是**在进入 `AnyOf` 循环之前**先 `matchAny(p.Forbid)`，命中即整体拒绝；只有非全局的 `AnyOf` 组在 `:120` 起做 OR 求值。
   - 【逻辑推演】设策略 `P1 = {AnyOf:[[A]], Forbid:[F1]}`，语义为 `(A ∧ ¬F1)`；`P2 = {AnyOf:[[B]], Forbid:[F2]}`，语义为 `(B ∧ ¬F2)`。真实并集 `(A ∧ ¬F1) ∨ (B ∧ ¬F2)` 展开为 `(A∧¬F1∧¬F2) ∨ (B∧¬F1∧¬F2)`。由于 `Forbid` 只能全局前置否决、不能下推到单个 `[]Requirement` 分支内部，用 `Policy` 拼 `AnyOf: [[A],[B]]` 只能表达 `(A∨B) ∧ ¬F1 ∧ ¬F2`，会**错误放行同时满足 `F2` 的 `A` 分支用户**（授权放大/越权）。同理，`Intersect` 两个 `AnyOf` 需要笛卡尔积合并组内 Requirement，但两组的 `Forbid` 交集若不同也无法表达；`Anonymous: true` 分支与非匿名分支合并同样无法用一个 `Anonymous` 布尔表达。
   - **修正**：两条路二选一——(a) 本批只做不跨 `Forbid`/`Anonymous` 边界的安全子集：`Intersect` 在合并前校验两策略 `Forbid` 与 `Anonymous` 完全一致（或一方无 `AnyOf` 退化为纯 `Require` 交集），不一致直接报错；`Union` 只允许 `Forbid`/`Anonymous` 完全相同的策略合并（同 `Forbid` 下 `(A∧¬F)∨(B∧¬F) = (A∨B)∧¬F` 成立）；(b) 若一定要通用布尔代数，必须先把 IR 改成 per-branch `Alternative` 支持 `forbid`/`not` 并同步改 `authz` 求值器——那将触及 `authz` 核心求值，工程量与风险远超 60~120 行。

2. **返回类型与报错契约直接矛盾**。
   - 【源码实证】终稿 181 行（§3.2 F-02）写纯函数签名 `Union(policies ...Policy) Policy`、`Intersect(a, b Policy) Policy`、`Normalize(p Policy, ...) Policy` 均无 `error` 返回值，却同段要求「超出 256 组上限时报错拒绝（防策略树指数爆炸）」。
   - 【逻辑推演】无 `error` 返回时「报错拒绝」要么只能 panic（违反纯函数库惯例、运行期可被打挂），要么静默截断前 256 组（**直接丢弃合法权限分支，造成越权或误拒**）。
   - **修正**：签名改为 `(Policy, error)`（或 `Build` 期一次性 `ValidateAndNormalize` 返回 error），256 组在构造阶段显式报错。

3. **一边骂跨层 AND 注释误导、一边冻结 `andPolicy` 的混合拼接语义**。
   - 【源码实证】`andPolicy`（`policy/build.go:393-405`）在 `build.go:272` 被用于 `defaultPolicy` 与 `methodPolicy` 合并：它把 `Require` 和 `Forbid` 各自 append（交并集），`Anonymous` 取 `&&`，但 `AnyOf` 用 `append(base.AnyOf, extra.AnyOf...)` **拼接 OR 组**（401 行），注释自己写着「AND」。
   - 【逻辑推演】当 `base.AnyOf=[[a1,a2]]`（要求同时满足 a1,a2）与 `extra.AnyOf=[[b1]]` 合并时，真正的 AND 应是 `[[a1,a2,b1]]`，而 `andPolicy` 得到 `[[a1,a2],[b1]]`（满足 b1 即可绕过 a1/a2！）。终稿 182 行一面说要修正「跨层 AND 误导文案」、一面又要求「既有 `andPolicy` 的 OR 拼接保持不变」并新增一个数学语义不同的 `Intersect`——同一包里两个都叫 AND/继承的函数语义相反。
   - **修正**：若 `andPolicy` 是既有兼容契约不敢改行为，至少在终稿中承认其真实语义是「`Require`/`Forbid` 取交集、`AnyOf` 取并集（弱 OR 放宽）」并修掉误导注释，说明 `Intersect` 是**全新严格代数**而非替代 `andPolicy`；若发现 `inherit_default` 存在上述放宽越权，应单独立安全 issue 而不是用文案把它合法化。

### F-03 ExtraRoute 闭环 —— 方案有缺陷需修改后可行（P0）

1. **F-03 改的是 Torchwood 根本没用的 HTTP 注册机制**。
   - 【源码实证】Torchwood `server.New` 显式传 `DisableHTTP: true`（`torchwood:cmd/server/internal/runtime/grpc.go:154`），且不传 `ExtraRoutes`（`server/server.go:181` 规定 `DisableHTTP` 与 `ExtraRoutes` 互斥，同时设置直接启动报错）。Torchwood 的 15 条裸 HTTP 是用 `mux.HandlePath` 直接挂在 grpc-gateway 的 `runtime.ServeMux` 上（`file_handler.go:130-139` 9 条、`function_triggers_handler.go:73-74` 2 条、`oauth_handler.go:74,79` 2 条、`payments_handler.go:42` 1 条、`wellknown.go:188` 1 条，共 15 条）。
   - 【逻辑推演】后果：F-03 给 `server.ExtraRoute` 加 `Middleware`、`server.New` 在合并 ExtraRoute 后跑 `Rules`、给 `KindHTTP` 加反向守卫——对 Torchwood 当前 15 条裸路由**一条都不生效**。若为了用 F-03 把 15 条路由迁进 `server.ExtraRoute`，`server.go:181` 禁止与 gateway 同时开启，等于要废掉整个 grpc-gateway `ServeMux` 或把 gateway handler 再包一层 `ExtraRoute` 反代——终稿完全没有这笔迁移成本。
   - **修正**：明确 F-03 的服务对象是「真正使用 `server.ExtraRoute` 的用户」；Torchwood 的 15 条 `HandlePath` 裸路由守卫必须在 Torchwood 侧用路由清单（包装注册 `HandlePath` 时同步登记 `RouteInfo`）喂给 `guard`，或者让 `guard` 只收 `[]surface.RouteInfo` 纯数据、由 Torchwood 提供从 gateway `ServeMux` 提取路由的适配器。

2. **`server.New` 在 Torchwood 模式下跳过 `PolicyOptions.Rules`，且 `ExtraRoute` 已自动包鉴权中间件**。
   - 【源码实证】`server/server.go:289` 处 `buildPolicy` 只要 `cfg.Policy != nil` 就直接返回；Torchwood `grpc.go:152` 传的正是已构建好的 `Policy: policySet`，所以即使不加 F-03，`PolicyOptions.Rules` 在 `server` 层也根本没执行（Torchwood 在 `provides.go:47` 自己调 `policy.Build` 时执行 Rules）。终稿 185 行说「当前 `Build` 里的 `Rules` 扫不到晚并入的 ExtraRoute」属实，但漏了 `cfg.Policy != nil` 分支连 gRPC 部分的 Rules 都不跑。
   - 【源码实证】`ExtraRoute` 的 `Metadata` 不是完全空白：其 `operation()` 已在 `Metadata` 写 `"method"` 和 `"path"`（`registration.go:157-165`）；且 `server` 在 `server.go:511-530` 对每条 `ExtraRoute` **已经自动**套了 `withBodyLimit`（517）、`authz.HTTPMiddleware`（518）和 `authenticator.HTTPMiddleware`（524）。
   - 【逻辑推演】如果调用方按终稿「给 `ExtraRoute.Middleware` 传统一鉴权中间件」或按 §4.3.5/§3.5 再手工包一层 `authz.HTTPMiddleware`，会出现**同一请求双重鉴权决策、双重 `OnDecision` 审计回调**（`authz/http.go:37` 注释明确警告不要套两层）。
   - **修正**：`ExtraRoute.Metadata` 合并时保留 `method`/`path` 系统键（或拒绝覆盖）；`Middleware` 明确执行顺序是在 `authn`/`authz` 之前（外层）还是之后（内层，例如适合放业务限流/幂等，不能放替代鉴权的中间件）；文档禁止在 `Middleware` 里重复放 `authn`/`authz` HTTP 中间件。同时 `Rules` 执行时机要说明「仅当框架负责 build policy 时由 `server.New` 执行；若用户传 `cfg.Policy` 则框架不重复执行，避免双跑 Rules」。

3. **反向守卫的匿名内建路由与 `testing.TB` 签名问题**。
   - 【源码实证】`guard.AssertRouteTable(t testing.TB, routes []surface.RouteInfo, o RouteTableOptions)`（`guard/route.go:32`）返回 void、失败 `t.Fatalf`；`testing.TB` 在 GOROOT `testing.go` 接口末尾含未导出 `private()` 方法（【实测复现】用普通 struct 实现编译失败，必须嵌入 `testing.TB` 并覆写被调用方法）。
   - 【逻辑推演】后果：终稿 986 行要把 `guard.AssertRouteTable` 放进 preflight 同步执行（非测试代码），直接传 nil 会在失败时 panic；写 wrapper struct 会把 `testing` 包拉进生产二进制且脆弱。另外框架内建 `/healthz`、`/readyz` 也是 `KindHTTP` 匿名路由（`server.go:191-204` 合并进 operations），「凡 `KindHTTP` 必须有路由 / 凡路由必须在 `policy.Set`」若不排除内建健康路由或 Torchwood 自报的 metrics/debug/wellknown 匿名路由，要么误报要么被迫把框架健康路由塞进业务 `policy.Set`。
   - **修正**：在 `policy` 或 `guard` 提供返回 `error` 的纯函数 `CheckRouteTable(routes []RouteInfo, opts...) error`（`AssertRouteTable` 仅做 `t.Helper()` + 调它），并为内建路由设置明确的 `Source`/`builtin` 豁免白名单。

### F-06 `scope` HTTP `FieldID` / `CombineID` / `Token` —— 方案有缺陷需修改后可行（P1）

1. **`CombineID` 的短路规则与 `FieldID` 的返回值语义直接矛盾**。
   - 【源码实证】`grpcapi:policy/scope/resource.go:239`：当 HTTP 请求找不到任一候选 query 参数时，`FieldID` 返回的是 `"", fmt.Errorf("no id query param %v", fields)`（**非 nil error**），而不是 `"", nil`。
   - 【逻辑推演】终稿定义 `CombineID`「遇错短路、空串才尝试下一个」。如果把多个 `FieldID(...)` 组合起来，第一个候选字段缺失返回 error，`CombineID` 会立刻短路报错，**永远轮不到第二个候选字段**——组合器变成只查第一个字段的摆设。
   - **修正**：明确区分「参数不存在（返回空串 + nil）」与「参数存在但类型/解析非法（返回 error）」：让新的 HTTP `FieldID` 在 path/query 都缺失时返回 `"", nil`，由 `CombineID` 统一在所有候选皆空时返回 `ErrNotFound` 类错误；或直接让 `CombineID` 对 `ErrNotFound` 哨兵继续尝试、其他 error 短路。

2. **`r.PathValue` 在 Torchwood gateway `HandlePath` 下拿不到值，`Token` 被 `isOp` 卡死**。
   - 【源码实证】`PathID`（`resource.go:263-271`）与 F-06 拟改的 `FieldID` 依赖 `r.PathValue(name)`，该值只由 Go 1.22 `http.ServeMux` 匹配 pattern 时填充。Torchwood 15 条裸路由走 grpc-gateway 的 `mux.HandlePath`（见 F-03 证据），【逻辑推演】其路径参数存于 gateway 的 annotated context（`runtime.HTTPPathPattern`/path params）而非 `r.PathValue`，直接上线会全部报 `path value is empty`。
   - 【源码实证】`Token` 构造 `<resource>:<op>`，而 `resource.go:144` 的校验明确写死 `<resource>:<op> (read/write/admin)`（`scope.go:213-220` `isOp` 硬编码 `read`/`write`/`admin`）。
   - 【逻辑推演】Torchwood 大量业务 scope 是 `databases:read`、`runtime_variables:write` 这类 `scope`（`resource:op` 中 op 恰好是 read/write 尚可，但若想编码 `users:ban` 或非 CRUD 动词就会被拒）。且终稿 §4.3.1（648 行）要求 `FieldID` 支持「含 body 解析」，超出 F-06 表内承诺的 path+query 范围。
   - **修正**：`FieldID` HTTP 版支持注入一个 `PathParam func(*http.Request, string) string` 钩子（Torchwood 传 gateway path params 提取器），或在 Torchwood 的 `HandlePath` wrapper 里调 `r.SetPathValue(name, val)` 桥接（一行代码即可让标准 `r.PathValue` 生效，推荐后者并在终稿写明）；`Token` 若只用于标准 CRUD scope 需写明 op 限制，通用 token 构造函数不应复用 `scope.parse` 的 `isOp` 白名单。

### F-08 `Obligations` 写入下游 ctx —— 方案有缺陷需修改后可行（P1）

- 【源码实证】Unary Allow 后直接 `handler(ctx, req)`（`authz/interceptor.go:100`），HTTP Allow 后 `next.ServeHTTP(w, r)`（`authz/http.go:74-76`），这两处派生 `context.WithValue` 简单无风险。
- 【源码实证】Stream 的 PerMessage 实现 `authzStream`（`authz/interceptor.go:202`）只覆写了 `RecvMsg`（`:208`），**没有覆写 `Context()`**。而 gRPC stream handler 通常只拿一次 `stream.Context()` 存局部变量循环处理；即便补 `Context()` 从 `s.ctx` 动态读，由于一个 `authzStream` 被整个流生命周期共享、客户端消息由 handler 单 goroutine 或业务多 goroutine 并发 `RecvMsg`，「逐消息把最新 `Decision.Obligations` 写回 `Context()`」会出现：① 旧消息 handler 尚未处理完，`Context()` 已被下一条消息覆盖的 TOCTOU 竞态；② handler 在循环外缓存的 `ctx` 根本看不到更新。
- 【逻辑推演】且 `authz/http.go:37` 明确告诫 proto 路由由 gRPC 拦截器授权、HTTP 不要再套一层；`fieldguard` 仍留在 Torchwood（终稿表自注「不含 fieldguard」），净收益仅 30~80 行。
- **修正**：本批只做 Unary + HTTP + StreamOpen（连接级 obligations，静态不变）；PerMessage obligations **不要塞进 `Context()`**，改为由 `authzStream.RecvMsg` 存入带锁的 `LastObligations()` 访问器或随返回值传递（这需要改 handler 签名，侵入大，故建议 PerMessage 直接移出 F-08 范围，留在 Torchwood 现有 fieldguard 里逐消息显式调 `Decide` 拿 `Decision`）。若保留 HTTP 注入，确保不与 `ExtraRoute` 已自动包的 `authz.HTTPMiddleware` 叠两层。

### F-09 `csrf.Config.ErrorWriter` —— 方案有缺陷需修改后可行（P1，建议降级移出本批）

- 【源码实证】`csrf.Config`（`csrf/csrf.go:19-40`）确实只有三处硬编码 `http.Error`（`csrf.go:98,103,108`），加 `ErrorWriter func(w http.ResponseWriter, r *http.Request, code int, msg string)` 字段并在 nil 时保持 `http.Error` 是纯增量通用改进，`server.New` 注入时拷贝 `cfg.CSRF` struct 值而非改调用方指针即可避免数据竞争。
- 【源码实证】Torchwood 没有 import `grpcapi/csrf`，并在 `grpc.go:161` 设置 `AllowNoCSRF: true`。
- 【逻辑推演】预估的「Torchwood 净减 40~80 行」在 Torchwood 当前没有任何 CSRF 调用代码的情况下无法兑现（除非本批新引入 Cookie CSRF 校验）。归属框架本身没问题，但它不是 Torchwood API v1 的阻塞依赖。
- **修正**：可保留在 grpcapi 路线图中作为独立小 PR（改动本身只需 ~30 行含测试），但从 Torchwood 本批净减收益和关键路径中剔除（P1 → backlog）。

### F-10 `openapi` 保真与 `SecurityMapper` —— 方案有缺陷需修改后可行（P1，§6.2 强依赖）

1. **`SecurityMapper` 入参 `Operation` 类型歧义，拿不到完整 DNF `Policy`**。
   - 【源码实证】`openapi.Operation`（`openapi/openapi.go:46-57`）只有 `XRequirements`，没有 `Policy` 字段；而 `XRequirements` 元素 `RequirementJSON`（`openapi.go:60-66`）无 `GroupIndex`/`Params`，`applyPolicy` 把每个 requirement 拍平并统一写 `Group: "any_of"`（`openapi.go:286-297` 一带）。
   - 【逻辑推演】若 `SecurityMapper` 签名是终稿 195 行写的 `func(op Operation) []map[string][]string`（指 `openapi.Operation`），调用方只能看到拍平后的 `x-requirements`，`GroupIndex` 即使补上也只是事后分组标注，仍需自己重新解析 DNF 且拿不到 `Policy.Forbid` / `Anonymous` 的完整组合。终稿虽口头说「`SecurityMapper` 把 `Policy` 的 DNF `any_of` 组展开为 OR-of-Security-Requirements」，但给的签名拿不到原始 `policy.Policy`。
   - **修正**：签名显式写成 `SecurityMapper func(surfOp surface.Operation) ([]map[string][]string, error)`（或自定义 `SecurityContext{ Operation: policy.Operation; Route: surface.RouteInfo }`），直接给完整的 `policy.Policy`（含 `AnyOf` 分组、`Require`、`Forbid`、`Anonymous`），并支持返回 error 以便映射失败时 `BuildWithOptions` 报错而非静默降级为无 `security`。

2. **protojson `oneof` 与 OAS 3.0 `Discriminator` 模型错配**。
   - 【源码实证】当前 `messageSchema`（`openapi.go:330`）字段名用 `fd.JSONName()`，oneof 信息只拼进 Description 文本（`openapi.go:339-345`），`Schema` 结构（`openapi.go:113-124`）无 `OneOf`/`Required` 字段。
   - 【逻辑推演】protojson 编码 oneof 时是 `{"password": {...}}` 或 `{"otp": {...}}`——**判别依据是「哪个属性名存在」，不是某个名为 `grant_type` 的字段值等于 `"PasswordGrant"`**。OAS 3.0.3 的 `Discriminator.propertyName` 要求该属性的**字符串值**映射到 schema 名；硬写一个 `Discriminator` 会让 OpenAPI Generator / 部分客户端代码生成器生成按固定字段值 switch 的错误反序列化逻辑（OAS 3.0.3 也没有 `oneOf` 隐式按属性名判别的标准行为，部分校验器遇到纯属性名判别需要 `required` 约束）。
   - **修正**：输出 `oneOf: [ {$ref: BranchA}, {$ref: BranchB} ]`（每个分支 schema 含公共字段 + 该分支字段，且 `required: [<branch_field_json_name>]`，并为非选中分支加 `not: {required: [<other_branch>]}` 或说明由服务端 protojson 拒绝多分支），**不写 `Discriminator`**（除非额外生成一个真实存在的字符串判别字段，但那会改变 wire 格式）。排除 proto3 optional 合成 oneof 用 `fd.HasOptionalKeyword() && fd.ContainingOneof() != nil && fd.ContainingOneof().IsSynthetic()` 判断。

3. **线格式与类型覆盖细节缺口**。
   - 【源码实证】`gateway/marshaler.go:40-51` 网关 `UseProtoNames: true`，所以 `UseProtoNames: true` 时 path/query/body 属性名都要统一用 `fd.Name()`（当前 `queryParams` 已用 proto name，`openapi.go:488` 起，而 message body 用 `JSONName()`，`openapi.go:330`——开 `UseProtoNames` 时必须全链路一致，否则 body 字段是 camelCase 而 query 是 snake_case）。
   - `Int64AsString` 必须覆盖 `int64`/`sint64`/`sfixed64` **以及 `uint64`/`fixed64`**（JS `number` 53 位精度对 uint64 同样溢出）。`int32`/`uint32` 可保持 integer。
   - 【源码实证】`Build`（`openapi.go:132`）只遍历 `surf.Operations()` 中有 HTTP binding 的 RPC（`openapi.go:147-155`）加 `Source == "extra"` 的 `routes`（`:157-163`）。Torchwood `DisableHTTP: true`（`grpc.go:154`）时 `surf.Operations()` 是否有 HTTP binding 取决于 `policy.Build` 是否仍收 `google.api.http` options——需要核实：若 Torchwood proto 改用新 `MethodSpec` 而不再生成 `server.RegisterHTTP`，`Build` 依赖的是 descriptor 上的 `google.api.http` annotation；而 **15 条 `HandlePath` 裸 HTTP 不在 descriptor 上**，必须像终稿 1063 行隐含的那样由 Torchwood 显式构造 `Source: "extra"` 的 `RouteInfo` 列表传入 `routes` 参数，否则「单一权威 `openapi.json`」会漏掉文件上传、OAuth 回调、支付回调、well-known 等 15 个端点。
   - `SecurityScheme`（`openapi.go:105-110`）补 `Name`/`In` 后，匿名 `security` 建议保留 `[]`（与 `{}` 在 OAS 3.0 中语义等价：可选匿名访问时 `security: [{}]` 或 `[{}, {bearerAuth:[]}]` 的语义差异要测试清楚：**纯匿名接口用 `security: []` 最标准**；`anonymous` 作为 `any_of` 一个分支时应展开成 `[{}, {bearerAuth: []}, ...]`，`{}` 放在 OR 列表里是合法的空 requirement object）。

### F-11 `FilterDocument` / `Summarize` / `OperationInputSchema` —— 方案有缺陷需修改后可行（P2，但被 §6.2 当 P1 强依赖）

1. **单数 `scope_required` 和按 API Key scope 藏接口会把 DNF OR 权限压错**。
   - 【源码实证】终稿 1079 行 `Summarize` 输出单数 `scope_required`；1080 行 `FilterDocument` 按 `scope_prefix`「只返回调用方 API Key scope 有权访问的接口」。而策略 IR 的 `AnyOf` 是 **OR-of-AND**（`policy/spec.go:79`），且很多接口支持「API Key scope 满足 **或** 用户 session 权限满足」或「scope A **或** scope B」。
   - 【逻辑推演】① 把 `any_of: [ [scope:A], [scope:B] ]` 压成单数 `scope_required: "A"` 会直接误导 Agent「我只有 B 所以不能调」，漏掉本可用工具。② 「按 scope_prefix 过滤文档隐藏无权限接口」把权限边界建立在**文档可见性**上，而后端真正 403 边界仍在 `authz`——若过滤逻辑漏判 OR 分支会误藏可用工具；若未来有人误以为「文档没展示=服务端已鉴权」则是安全假象。另外按 `scope_prefix`（如 `databases:`）过滤 operation 本身不是合法 scope 语义（`databases:read` 和 `databases:write` 是不同权限，前缀过滤只看前缀会把没有 write scope 的写接口也放出来）。
   - **修正**：`Summarize` 改为 `scopes_any_of: [][]string`（或直接输出紧凑的 `scopes` 数组 + `any_of` 结构，不要单数字段）；第 2 层裁剪**默认只按 `tags`/`method`/`path` 过滤**，权限提示只作为非约束性标注（`x-required-scopes` 全量 OR 组），不要按调用方 scope 静默删 operation（或把「隐藏无权限接口」做成显式 opt-in `HideInaccessible: true` 并承认它只做启发式提示、不参与授权）。

2. **`{path, query, body}` 三段式外层包装与 F-13 生成的 `req` 扁平入参、真实 HTTP 请求体三方不一致**。
   - 【源码实证】终稿 1063 行与 1081 行要求 `OperationInputSchema` 返回 `{"path": {...}, "query": {...}, "body": {...}}` 三段式；而 6.1.3（§6.1.3）F-13 生成的方法签名是 `databases.listDocuments(req)`、`auth.createSession(req)` 的**扁平 req**，HTTP 真实 wire 格式中 body 字段平铺在 JSON 根、path 参数嵌在 URL 路径里——真实 HTTP body **并没有一层叫 `"body"` 的 JSON key**！
   - 【逻辑推演】如果 LLM 按第 4 层工具 Schema 生成 `{"body": {"database_id": "x", "name": "foo"}, "path": {"database_id": "x"}}` 这样的 JSON，直接发给 HTTP endpoint（或喂给期望扁平 `req` 的 SDK 方法）会被服务端当未知字段 `body`/`path` 拒绝（protojson `DiscardUnknown: false` 或业务校验报 400）。同时 1063 行说要生成「按分支拆开的扁平变体输入 Schema」，又与「三段式嵌套」在同一节里自相矛盾。
   - **修正**：二选一并写死契约——(a) 面向 Agent function-calling 的 Schema 采用**扁平对象**（顶层就是 body 字段 + 非 body 的 path/query 字段合并，重名时按显式规则命名，与服务端扁平 `req` 一致），由 `Transport` 负责把字段拆回 URL path/query 和 body；或 (b) 保留 `{path,query,body}` 三段式，但必须提供配套的 adapter 函数 `UnwrapToolArgs(args) -> {pathParams, query, body}` 并同时改 F-13 生成的方法签名接受三段式入参。考虑到 F-13 明确只收扁平 `req`，推荐 (a)。

3. **通用库边界与优先级矛盾**。
   - 【逻辑推演】`FilterDocument`（深拷贝 + `$ref` 可达闭包剪枝 + 悬空 `$ref` 校验）是纯通用 OpenAPI 算法，放 `grpcapi/openapi` 合理；但「`Filter` 递归限深 4 内联展开」「oneof 按分支拆成多个独立工具变体」是 Torchwood 针对 LLM function-calling 特性的定制投影，规则会随模型能力演进，硬编码进 `grpcapi/openapi` 会污染通用 OpenAPI 包。建议通用库只收 `FilterDocument(doc, keep func(path string, op Operation) bool) (*Document, error)` 和 `ResolveRefs` 内联工具；工具变体拆分和限深内联放 Torchwood 的 well-known adapter 里。
   - 优先级：表中 F-11 标 P2，§6.2.1 第 2 步（下线 Swagger 2.0）和 §6.2.2 四层渐进披露却强依赖它，§7 排期必须把它与本批 OpenAPI 迁移绑定（要么提前到 P1，要么 §6.2 本批不上线）。

### F-12 `protoc-gen-grpcapi` 增强 —— 方案有缺陷需修改后可行（P1）

1. **插件参数解析与「零参数默认不变」边界**。
   - 【源码实证】`cmd/protoc-gen-grpcapi/main.go:32` 直接 `protogen.Options{}.Run(generateInto)`——**未设置 `ParamFunc`**。protobuf `protogen` 对无法识别的插件参数（非已知 `Mfoo=bar`/`paths=...` 等）默认直接报错退出。
   - **修正**：加 `opts := protogen.Options{ParamFunc: flags.Set}`（`flag.NewFlagSet`），为所有新增参数注册 flag；未传时走原路径（回归测试断言零参数产物与 v0.6.0 字节级一致）。

2. **无条件生成的默认 `New*Registration` 会把 `grpcapi/server` 拖进子模块并破坏构建**。
   - 【源码实证】插件固定输出 `<file>_grpcapi.pb.go`（`main.go:66`），并为每个 service **无条件**生成 `NewXxxServiceRegistration`（`main.go:76-78`、`:94-115`），这些代码 `import "github.com/deeplooplabs/grpcapi/server"`（`main.go:25`）并返回 `server.Registration`。
   - 【源码实证】Torchwood 的 `genproto/go.mod` 和 `sdk/go/go.mod` 都是**独立嵌套 Go module**（`torchwood:genproto/go.mod:1`），其中 `genproto/go.mod` 只 require `deeplooplabs/grpcapi/genproto v0.5.0`（第 9 行），**不 require `grpcapi` 根模块**。根仓 `go build ./...` / `go test ./...` 不会跨嵌套 module 边界（【实测复现】在 `torchwood` 根执行 `go list ./...` 中包含 `genproto` 的包数为 **0**）；`mise.toml` 测试任务只有根 `go test` 和 `cd sdk/go && go test`（`mise.toml:159-162`），没有任何任务单独构建/测试 `genproto` 子模块！
   - 【逻辑推演】后果：若 `aggregate` 或 `clients_file` 输出到 `genproto/` 或 `sdk/go/` 目录，要么因为同目录已有 `_grpcapi.pb.go` 的 `package` 名/重复符号冲突，要么新文件 import `grpcapi/server` 导致嵌套 module 缺依赖、而根仓 CI `go test ./...` 全绿毫无察觉。
   - **修正**：① 增加显式模式开关，如 `registration=false`（或 `mode=aggregate,clients` 时不生成逐文件 `New*Registration`，只生成纯 `pb` 依赖的聚合注册/Clients）；② `clients_file` 只 import `genproto` 的 pb client 接口与 `google.golang.org/grpc`，绝不 import `grpcapi/server`；③ 输出跨目录时（`out` 默认是相对当前 buf 工作目录），在 `buf.gen.yaml` 中为不同目标目录配置**独立的 plugin 条目**并精确指定 `module=`/`paths=` 与输出文件名，防止同一文件被生成两次；④ `mise.toml` 新增 `test:genproto`（`cd genproto && GOWORK=off go test ./...`）并挂进总门禁。

3. **「静态 AST 解析 scope」用词与能力边界失真；`apiOfPackage` 在新包名下全部落到 default**。
   - 【源码实证】插件是 protoc 插件，拿到的是 `protogen.Plugin`（FileDescriptor 图），不是 Go AST；`MethodSpec` 是 protobuf 扩展 option（field 号 53003，`policy.proto:124`），通过 `proto.GetExtension(md.Options(), grpcapiv1.E_Method)` 即可读取 `MethodSpec` 的 `scope` values（终稿 208 行括号里写的「解析 `policy` option」才是对的）。
   - 【逻辑推演】对 `kind: "scope"` 字面 values（`target-contract.json` 的 `method_spec_text` 大多如此）静态提取可行；但若 option 写的是 `preset` + `preset_args` 模板参数，静态插件不跑 preset 展开器就拿不到展开后的 scope 列表（终稿已明智驳回「插件内跑 `policy.Build`」）。此外 `ValueSet` 类型是 `map[string]struct{}`（`grpcapi:policy/vocabulary.go:9`），若 `scope_json_file` 直接 `json.Marshal(ValueSet)` 会输出 `{"scope":{}}` 对象而非字符串数组。
   - **修正**：`scope_json_file` 显式序列化为排序后的 `[]string`（或 `{"scopes":[...]}` 带版本元数据）；对 `preset` 引用的 scope 要么要求 proto 显式列字面 scope、要么由 Torchwood 在 `policy.Build` 后导出补充清单并 CI 比对。生成文件头 `pluginVersion()` 本地 `go run` 时是 `"dev"`（`main.go:40-45`），入库生成物的 CI `git diff` 断言在本地跑和 CI 跑会产生版本戳差异（grpcapi 仓靠 `go build` 二进制注入，Torchwood `buf.gen.yaml` 用 remote 插件不经过该 main，但若改用本地插件需注意版本戳稳定）。

4. **描述符表与 `APIResolver` 在新统一包名下失效（跨提案联动坑）**。
   - 【源码实证】Torchwood 当前 `policy.Build` 用 `APIResolver: apiOfPackage`（`torchwood:cmd/server/internal/runtime/provides.go:47`），`apiOfPackage`（`:58-59` 起）按 `torchwood.client.`/`torchwood.server.`/`torchwood.console.` 包名前缀判断 API 面。而 API v1 目标契约把 RPC 收敛到统一包（`apiv1` / `torchwood.api.v1`），且 Torchwood proto 未在文件上设置 `(grpcapi.v1.api)` 文件级 option（`protopolicy` 的 `fileAPI` 返回空，依赖 `APIResolver` 补）。
   - 【逻辑推演】终稿 F-12「描述符文件列表常量供 `protopolicy` 加载」落地后，若沿用 `apiOfPackage` 按旧三包前缀分流，`torchwood.api.v1` 下所有方法会全部落入 `"default"` 面（`APIs` 面校验/隔离失效）；而 `protopolicy` 的 `MethodSpec` 与文件级 `api` option 若依赖 descriptor 在编译期打标签，需在 proto 文件显式加 `(grpcapi.v1.api)` 或扩展 `MethodSpec.api` 字段并在 Torchwood 按 service 白名单显式映射 API 面，不能靠包前缀猜。

### F-13 `protoc-gen-grpcapi-ts` —— 方案有缺陷需修改后可行（P1）

1. **「非 `body: "*"` 一律报错拒绝」护栏会误伤大量正常 REST 映射，留下大面积手写洞**。
   - 【实测复现】解析 `api-v1-target-contract.json`：183 个 RPC 中 HTTP 方法分布 GET 72 / POST 63 / DELETE 24 / PATCH 17 / PUT 7；**26 种带冒号自定义动词**（含连字符如 `:bulk-write`、`:execute-tx`、`:rotate-secret`）；现有 proto `body` 以 `"*"` 为主（112+9 处），另有 `body: "query"`（2 处）。
   - 【逻辑推演】除 `body:"*"` 外，proto `google.api.http` 大量合法用法是 `body: ""`（字段放 query）或 `body: "query"` / 部分子消息字段做 body（如 `body: "spec"`），以及 `additional_bindings`。对 `POST`/`PATCH`/`PUT` + `body: ""` 的非平凡请求，grpc-gateway 把非 path 字段序列化为 query 参数（嵌套 message 点分 key、repeated 多值、enum 名字符串或数字、bool/int64 字符串），规则非常复杂。F-13 若一概「显式报错拒绝生成」，这几十~上百个 RPC 就得继续手写 TS——净减 4,500~6,000 行里一大部分是门面清单和重复接口定义，真实可机械消除的部分要先扣除拒绝项。
   - **修正**：把护栏从「非 `body:"*"` 拒绝」细化为可证明等价的白名单：
     - `body: "*"`：除 path 参数外全部字段进 `body`（JSON 序列化）；
     - `body: ""` / `body: "query"`（限定顶层标量、repeated 标量、enum、无嵌套 message/map）：生成 `encodeQuery` 按 proto 字段名拼 URLSearchParams（与网关 `UseProtoNames` 及 grpc-gateway query parser 行为对齐，写 10 个黄金测试向量对拍真实网关）；
     - 其余复杂 `HttpRule`（`body` 指向子消息、map query、多模板自定义动词冲突）才显式拒绝，并输出「本次跳过 N 个方法、保留手写」的生成摘要，纳入覆盖率统计。

2. **请求入参切分、响应错误与类型生成细节未闭环**。
   - 【逻辑推演】F-13 方法只调 `Transport.request({method, path, query?, body?})`（§6.1.3），但 F-11 给的入参 Schema 却是 `{path,query,body}` 三段式（见 F-11 分析）。F-13 方法入参 `req` 到底是扁平 proto message 类型（生成器自己按 path binding 拆 `req.database_id` 进 URL、其余进 query/body）还是三段式？终稿应明确：**`req` 类型用扁平 wire 类型（`types_gen.ts` 的消息类型）**，插件生成代码内部负责从 `req` 中剥离 path 字段后把剩余字段作为 query/body（并避免把 path 字段重复塞进 query，grpc-gateway 虽会忽略已消费字段但显式剥离更干净）；`path` 拼接对含 `/` 的自定义动词（如 `:bulk-write`）要把冒号动词留在 path 模板常量里，只对 `{}` 占位值 `encodeURIComponent`（注意 `encodeURIComponent` 不转义 `'()*!` 但会转义 `/`，符合段内编码要求）。
   - `types_gen.ts` 单键 oneof 联合（§6.1.3 例子 `{ password: ... } | { otp: ... }`）必须与 message 公共字段做交叉类型：`type CreateSessionRequest = CommonFields & ({ password: PasswordGrant } | { otp: OtpGrant })`，否则消息顶层其它非 oneof 字段在 TS 类型里直接丢失！`snake_case` 属性名正确对应网关 `UseProtoNames: true`（`torchwood:grpc_gateway.go` 使用 `gateway.NewMarshaler`，默认 `UseProtoNames: true` 见 `grpcapi:gateway/marshaler.go:40-51`）。`int64`→`string` 对应请求序列化与响应解码，若服务端 `Int64AsString` 开启后一致（protojson 默认 int64 就是字符串）。

3. **4,500~6,000 行净减与「单管线全覆盖」口径高估**。
   - 【实测复现】`torchwood/sdk/typescript/src` 现有手写 TS 约 **8,530 行**（含 `types.ts`、`http.ts` 等），`console/src/api/*.ts` 另有约 **3,417 行**手写接口层。
   - 【源码实证】现有 `sdk/typescript/src/http.ts` 已围绕 `AuthMode`（apiKey/user/execution/none）、`timeoutMs`、token refresh 构建；F-13 的 `Transport` 接口（`request<T>({method,path,query,body,signal,headers})`）与现有 `http.ts` 的调用签名不同，需要在 `http.ts` 外层写适配器或改造全部 `AuthMode`/超时/项目头逻辑。Console 从 `src/api/*.ts` 切到 `@torchwood/sdk`（Vite alias + `file:` 依赖 + `tsc` 生成顺序，`mise.toml` 要改 `console:build` 依赖）属于额外改造工作，不在生成器净减数字里。
   - 【逻辑推演】15 条 `mux.HandlePath` 裸路由（文件上传下载、WebSocket、OAuth/支付回调、well-known）本就不在 `google.api.http` descriptor 里，不会出现在 `services_gen.ts` 中——保留手写薄 helper 合理，但终稿/§7 门禁不能宣称「TS SDK 由 proto 100% 单源生成」，应写「168 个 `google.api.http` RPC（扣除拒绝项后实际生成数）生成 + 15 条裸 HTTP 手写 transport helper，路由清单 CI 断言无遗漏」。另注意 3 个 NDJSON 流式端点非 unary JSON，生成方法不能套普通 `Promise<T>` JSON Transport。

### F-15 `ratelimit` 多桶 —— 重复造轮子 / 零收益范围膨胀，建议移出本批（P2）

- 【源码实证】`grpcapi:ratelimit/ratelimit.go:4-6` 注释自认该实现只是内存固定窗口参考实现（多副本限流不精确）；`Options`（`ratelimit.go:28-39`）当前只有 `Limit/Window/Key/OnLimited/Logger`。
- 【源码实证】终稿 §3.5 复用表（275 行）自己写明 Torchwood 生产用 Redis 限流、「不换 ratelimit」，F-15 预估净减 **0~50 行**；且 F-15 表中 `Bucket.Match` 的具体函数签名、`RequestKey` 的入参/返回签名均未给出。
- 【逻辑推演】给一个不被任何一方生产使用的内存参考实现加多桶路由、单锁预检再计数，不仅零业务收益，还会引入桶匹配优先级/重叠匹配歧义和新的并发测试面，违背 §3 自己的收敛原则。
- **修正**：移出本批（从 20 项收敛清单中剔除）。若未来有人需要多桶参考实现，再单独立项给出完整 `Bucket{Match func(*http.Request) bool, Limit int, Window time.Duration}` 规格。

### F-17 `contrib/pglock` —— 方案有缺陷需修改后可行（P1）

1. **已核实有效的部分（先给肯定结论）**：
   - 【实测复现】在 `Temp/adv_fw_work/rawbadconn.go` 实测：对 `database/sql` 的独占 `*sql.Conn` 执行 `c.Raw(func(dc any) error { return driver.ErrBadConn })` 后，底层物理连接立即被池废弃（在 `c` 尚未 `Close` 前再次 `db.Conn` 就新建了物理连接），随后调用 `c.Close()` 返回 `sql: connection is already closed`（`sql.ErrConnDone`）。因此「unlock 失败（SQL 执行报错或连接断开）时在 `c.Raw` 回调里返回 `driver.ErrBadConn` 强制丢弃物理连接，利用 PG session 结束自动释放 advisory lock」的机制**确实可靠**；实现上须忽略随后的 `sql.ErrConnDone`，不能把它当成二次错误上报。
   - 【源码实证】`contrib/cluster` 是已发布的独立 module（`v0.1.0`），`Elector.Acquire(ctx, name, ttl) (Lease, error)`（`cluster/cluster.go:28-41`）与 `schedule.Locker.TryLock(ctx, key) (release func(ctx) error, ok bool, err error)`（`contrib/schedule/schedule.go:35-37`）签名互不冲突，新独立 module `contrib/pglock` 只 require 已发布 `contrib/cluster v0.1.0`（结构化满足 `schedule.Locker` 无需 import `schedule`）的依赖方向正确，不污染 core/builtin。key 用 FNV 哈希成双 int32（`pg_advisory_lock(int, int)` 或 bigint）并避免不同业务 key 碰撞即可。

2. **致命契约缺口：PG session 级 advisory lock 没有 TTL，不等价于 `cluster.Lease` 租约**。
   - 【源码实证】`cluster.Elector` 契约依赖 `ttl` 与周期 `Renew`：`contrib/cluster/cluster.go:239-257` 的 `Singleton` 按 `ttl/3` 周期调用 `lease.Renew(ctx)`，Renew 失败视为租约丢失、取消 term 并重新竞选。
   - 【逻辑推演】`pg_advisory_lock` 绑定数据库 session 生命周期，PG 服务端**不会因为你停止 `Renew` 就超时释放锁**！如果 `NewElector` 的 `Renew` 实现为空操作，当 worker 进程发生 GC 长停顿或客户端到 PG 的网络分区（客户端认为租约过期、但 PG 后端 TCP session 还活着且持锁），集群里没有人能抢到锁；反之若旧 session 死而不僵、新 `Elector` 又尝试重选，会出现自锁或双主窗口（PG advisory lock 同一 session 可重入，不同 session 互斥）。
   - **修正**：`pglock` 的 `Elector` 必须在文档与接口注释明确写「**基于 session 存活而非时间 TTL 的互斥**（`ttl` 参数仅作为客户端 `Renew` 探活周期，服务端锁没有 TTL）」；`Renew(ctx)` **必须**在钉住的同一 `*sql.Conn` 上执行 `SELECT 1`（带短超时）探活 session 连接，一旦失败立即触发丢物理连接逻辑（`Raw` 返回 `driver.ErrBadConn`）并返回错误让 `cluster` 放弃竞选；若网络分区导致客户端与 PG 双向不可见但 PG 后端 session 因 TCP keepalive 长时间存活，这是 session 锁固有局限，必须写进模块 README 并确保 Torchwood 关键任务（如 DDL/基线迁移）即便多实例并发进入也有数据库自身的幂等/版本保护兜底。`Acquire` 锁被占用时返回 `(nil, nil)` 还是阻塞轮询要符合 `cluster.Elector` 现有约定，需先读 `contrib/cluster` 对 `Acquire` 返回 nil lease 的处理并规定轮询退避（建议非阻塞单次尝试 + 外层 backoff，避免 `Acquire` 内无上限自旋）。

3. **连接池资源放大**。
   - 【逻辑推演】`NewLocker` 每次持锁在锁生命周期内独占 1 条池连接。Torchwood DB 连接池若上限较小（例如 20~50），16 个周期任务若在重叠窗口同时持锁（再加 worker 业务查询和 `FanoutService` 的 `SKIP LOCKED` 事务），会把池耗尽导致业务请求等连接超时。
   - **修正**：`pglock` README 与 Torchwood 接入处写明「最大并发持锁数计入 DB 池预算」（如池上限 ≥ 最大并发锁数 + 业务峰值连接数），`TryLock` 的 `release` 支持幂等且显式关闭底层 `*sql.Conn`；非阻塞 `TryLock` 用 `pg_try_advisory_lock`（避免用阻塞 `pg_advisory_lock` 卡住 `execCtx` 直到超时）。

### F-18 `builtin/health` `Tracker` —— 方案有缺陷需修改后可行（P1）

- 【源码实证】模块归属正确：`clock` 不是独立 module（虽有旧 tag 残留），实际位于 `contrib/builtin/clock`（`clock.go` 提供 `Clock`/`Fake`/`Advance`），与 `contrib/builtin/health` 同属 `contrib/builtin` module，共用 tag `contrib/builtin/v0.2.2` 不会产生跨 module 发版顺序问题；`Health.Add(name, check)` 已存在（`igniti:contrib/builtin/health/health.go:58`）。
- 【逻辑推演】**单 `maxAge` 注册整个 Tracker 无法适配异构周期任务**：`Register(h *igniti.Health, maxAge)` 把 Tracker 里所有任务用同一个 `maxAge` 注册成一个健康检查。Torchwood 任务间隔/预算跨度极大：有的秒级/分钟级心跳（如 `10s` trimmer），有的 1 分钟轮询，有的维护窗口数分钟跑一次——若 `maxAge` 取 60s，小时级/低频任务永远 Unhealthy；若取 30m，10s 任务死了半小时才报警。
  - 另外「首 Beat 前按创建时刻宽限」如果任务首次执行被 `WithInitialDelay` 推迟超过 `maxAge`，也会误报。
  - `Health` 是 liveness 还是 readiness 挂载点必须区分：周期后台任务短暂抖动（例如一次数据库慢查询超时未 Beat）若挂进前台 `apiHealth` 的 readiness，会把**健康的前台 API Pod** 摘出流量（可用性放大事故）。终稿 988 行第 7 点已提出独立 `workerHealth`（好设计），但需明确禁止把 worker `Tracker` 挂到前台 `apiHealth` readiness 上（最多挂 liveness 或独立 ops `/healthz/tasks`）。
- **修正**：API 改为按任务注册：`RegisterTask(h *igniti.Health, taskName string, maxAge time.Duration) error`（内部每个任务独立 `h.Add("periodic_"+taskName, check)`，重名注册返回 error），`Tracker` 内维护 `map[taskName]lastBeat`；`maxAge` 默认建议取 `3 × interval + taskTimeout`（由各任务显式传入）；首 Beat 宽限起点取 `max(创建时刻, 计划首次执行时刻)`。

### F-20 `contrib/pgnotify` —— 方案有缺陷需修改后可行（P1）

1. **核心论证失实：`pgdriver` 已导出 LISTEN 客户端与 `ReceiveTimeout`，无需从 `Conn.Raw` 发明底层读取**。
   - 【源码实证】在 Torchwood 已锁定的 `github.com/uptrace/bun/driver/pgdriver@v1.3.0` 中，`listener.go:57` 公开导出 `func NewListener(db *bun.DB) *Listener`；`Listener.ReceiveTimeout(ctx, timeout)`（`listener.go:225`）和 `Listener.Receive(ctx)`（`listener.go:219`）都是公开方法；内部用 `ln.driver.Connect(ctx)` 建立**专用物理连接**（`listener.go:110-115`，根本不走 `database/sql.Conn`/`Conn.Raw`）；断线时 `checkConn`（`listener.go:128-146`）自动 `reconnect`、重连后自动重放已 `Listen` 的 channels（`listener.go:117-119` 重连恢复 channel 列表）；还有 `Channel(opts...)`（`:253`）支持 `WithChannelSize` 和 `WithChannelOverflowHandler`（缓冲满溢出回调，`:348-355`）。
   - 【逻辑推演】终稿 F-20 写「内部包低层 `ReceiveTimeout` 而非 `Conn.Raw`」「pgdriver 未导出异步通知读取方法」——前半句说的 `ReceiveTimeout` 是 `*pgdriver.Listener` 的方法而非 `*pgdriver.Conn` 的方法，如果实现者照字面去找 `Conn.ReceiveTimeout` 会发现不存在；而如果外层包的是**会自动重连的 `pgdriver.Listener`**，断线发生时 `ReceiveTimeout` 内部的 `checkConn` 会**先阻塞在内部重连+重 LISTEN 上直到成功**（`listener.go:128-146`），外层 `pgnotify` 的 `Run` 循环只有等它返回错误时才有机会回调 `Resync`——结果出现「**pgdriver 已经悄悄重连并重 LISTEN 完毕，外层才收到旧连接错误并触发 `Resync` 补偿**」，时序倒置（虽因 NOTIFY 只作唤醒、游标拉取靠 DB 补偿所以最终能拉齐，但 `reason` 分类与触发时机与提案设想不同）。

2. **封装细节与超时冲突**。
   - 【源码实证】`pgdriver.Listener` 非并发安全（`listener.go:40` 注释），`Close()` 第二次调用返回非 nil 的 `errListenerClosed`（`listener.go:74-84`）；`Channel()` 内部用 `context.TODO()`（`listener.go:298`）；Torchwood DB 连接器设了 `pgdriver.WithReadTimeout(60*time.Second)`（`torchwood:internal/infra/clients/database.go:99`），而 `Listener` 内部走 `ln.driver.Connect(ctx)`（独立连接是否继承 connector 的 `ReadTimeout` 配置及底层 `cn.reader(ctx, timeout)` 如何以 `ctx` 截止时间优先，需写集成测试验证，否则长 LISTEN 每 60s 被底层 read timeout 打断当成异常断线刷告警）。
   - 【实测复现/逻辑推演】当前 Torchwood 生产代码**没有使用 LISTEN/NOTIFY**（全仓只有 `outbox_seq_test.go:84` 测试文件用了 `pgdriver.NewListener`）。因此 F-20 预估净减 150~220 行主要来自未来新增功能替代旧轮询，而非替换现有成熟代码。
- **修正**：二选一写清楚——
  - **方案 A（推荐，最省事）**：直接包装 `pgdriver.NewListener(db)`。由于 `Listener` 内部已保证断线重连后先重 LISTEN 再恢复 Receive，外层的 `Resync` 语义定义改为「**每次启动及每次检测到接收错误/溢出/长时间空闲心跳时执行一次游标补偿拉取**」，不需要精确区分「连接断开时刻」，因为游标补偿本身幂等。`Close()` 用 `sync.Once` + 吞掉 `errListenerClosed`；慢消费溢出走游标重拉而非丢事件；固定 `ReceiveTimeout` 用 `min(空闲唤醒间隔, 30s)` 定期醒来检查 `ctx.Done()`。
  - **方案 B**：不复用 `pgdriver.Listener`，而用 `pgdriver.NewConnector(...)` 自行 `Connect(ctx)` 拿专用 `*pgdriver.Conn` 执行 `LISTEN` → 初始游标 Resync → 循环 `ReceiveTimeout`（这才是提案「自己控制 LISTEN→Resync→Receive 顺序」能成立的唯一方式，避免方案 A 内部先自动重连导致丢 NOTIFY 窗口与 Resync 顺序颠倒）。若提案坚持「先 LISTEN → 再 Resync → 再循环 Receive（保证 LISTEN 与快照游标之间零丢通知窗口）」，**必须选方案 B**——因为 `pgdriver.Listener` 的内部重连不会替你重跑游标快照 Resync！这是关键架构取舍，终稿必须写明选 B（包 `pgdriver.NewConnector` 而非 `sql.Conn.Raw`，避开 sql 池），修正「pgdriver 未导出」的错误措辞。同时测试 `WithReadTimeout(60s)` 对 `ReceiveTimeout(ctx, 0)` 长阻塞的影响（传有限 timeout 如 30s 主动轮询最稳）。

## 1.4 六项「维持原提案可行」的实施注意点（不推翻裁决，落地时必须遵守）

- **F-04（`authn` `ContextEnricher` + `FailureEvent`）**：【源码实证】现 `Enricher` 在 `authn/interceptor.go:190` 被调，而 `principal.With` 分别在 Unary `:92`、Stream `:114`、HTTP `:150` 执行，三者都位于 `Enrich` 之后——这正解释了为什么旧 `Enricher` 改不了注入后的 ctx。`ContextEnricher` 放在 `principal.With` 之后、handler 之前即可同时覆盖三种传输。需写清：返回 error 时是否复用 `OnFailure`/`InvalidCredentialByKind`（默认 `InvalidCredentialReject` 拒绝匿名降级，见 `authn/interceptor.go:31-35`），建议 `ContextEnricher` 失败一律 fail-closed 返回错误（身份已认证但上下文富化失败通常不应匿名放行），并在 `FailureEvent` 里加 `Stage: "context_enrich"` 区分认证失败与富化失败。归属通用 SPI、不含业务逻辑，成立。
- **F-05（`authz` `Match`/`Check`）**：【源码实证】`RequirementDecider`（`authz/decider.go:38`）内部已有 `matchRequirement`（`:167`）与 `Decide`（`:66`），新增导出方法不破坏 `Decider` 接口（`:33-35`）。【逻辑推演】终稿表写「`Match`（nil Principal 短路 false）」，但 `decidePolicy` 对匿名策略在 nil Principal 时是查 `Forbid` 后可能放行的（`decider.go:91-98`）；单谓词 `Match(ctx, principal, req)` 若遇 `r.Kind` 支持匿名的情形行为要与文档一致——建议签名定为 `Match(ctx context.Context, req Request, r policy.Requirement) (bool, error)`，直接复用 `matchRequirement`，由调用方自己决定 nil Principal 是否传入，避免与 `Decide` 内部语义分叉。`Check` 用克隆并替换 `Policy` 后的 `Request` 调 `d.Decide` 即可，注意保留 `req.Principal`、`req.Request`、`req.Metadata` 等字段。
- **F-07（`ClientInfoInterceptor.HTTP()`）**：【源码实证】`TrustedProxies.ResolveClientIP`（`interceptor/trusted_proxy.go:68-78`）和 `PeerIPFromAddr`（`:120`）均现成。实现 `HTTP()` 时把解析后的可信 IP 通过 `contextx.WithClientInfo` 写入 `r.WithContext(...)`，重写 `X-Forwarded-For` 时**同时覆写或删除 `X-Real-IP`**，否则下游若优先读 `X-Real-IP` 仍会拿到伪造值；`User-Agent` 不必重写。通用归属正确。
- **F-14（`testkit/authzmatrix`）**：【源码实证】纯函数式 `Suite`/`BranchCase`/`Mutator` 直调 `Decider.Decide`（`authz/decider.go:66`）不启动网络服务（区别于 `testkit/testkit.go` 启动真实 `server.New` 的重夹具），也不受 `testing.TB` 的 `private()` 限制（可用 `*testing.T` 具体类型或标准最小接口）。注意 P2 优先级，不要在 F-14 上阻塞 P0 鉴权迁移；`BranchCase` 工厂返回 `(req authz.Request, wantAllow bool, label string)` 的最小三元组足够。
- **F-16（`schedule` `WithObserver`/`WithInitialDelay`）**：【源码实证】`WithExclusive()`（`schedule.go:60`）、`WithImmediate()`（`:63`）、`WithTaskTimeout(d)`（`:67`）、`WithLock(l, key)`（`:74`）在已发布 `contrib/schedule/v0.1.0` **全部已存在**（终稿 1.4 注「注意它是 `TaskOption` 不是 `Option`」完全正确，它们确实都是 `TaskOption`）。F-16 真正需要新发的只有 `WithObserver`/`Observation` 和 `WithInitialDelay`。
  - 关键实现护栏：① 【源码实证】`execute` 的 recover 在 `:358-362`，它只包住 `execute` 内部函数体；而外层 loop 每轮起的匿名 goroutine（`:343-346`）自身**没有 recover**（外层 goroutine 的 recover 在 `:305`，属于另一条循环 goroutine）。因此 `WithObserver` 回调必须在 `execute` 内或自身带 `defer recover()` 中调用，否则 observer panic 会沿 `:343` 的 goroutine 直接打崩整个进程。② 终稿承诺 7 种 Outcome，实现时要把「ctx 取消（含停机取消）」与「锁错误/锁占用/overlap 跳过/panic/普通 error/成功」对齐实际 `:366-396` 分支。③ `WithInitialDelay` 与 `WithImmediate` 互斥在 `Add` 报错合理（`Add` 已在 `:191` 校验 `timeout<0`、`:182` 拒绝启动后加任务）。④ 若 `schedule/v0.2.0` 的 `go.mod` 顺手抬了其他 contrib 版本，tag 发布顺序需先发布被依赖 contrib tag。
- **F-19（`builtin/ordered` 死锁修复）**：【源码实证】死锁属实：`Group.Run` 循环中 ctx 预检失败（`ordered.go:69-70`）、子 unit `i` 提前失败返回（`:91-93`）和 ctx 取消（`:94-95`）都调用 `g.collect(...)` 后 `return`（**不向外返回 error**，`Group.Run` 是阻塞跑完才退出的签名），而 `collect`（`:132-138`）对前序健康常驻 unit 的 channel 做裸 `<-ch` 阻塞等待、**不 select `ctx.Done()`**；这些健康常驻 unit 的 `Run` 只在收到 cancel 后才退出，而外层 `igniti.Run` 因为还没收到 Group 的退出 result，**永远不会触发 `cancelWork`** → 永久死锁。改成内部派生 `runCtx, cancel := context.WithCancel(ctx)`，子 unit 提前失败先 `cancel()`，`collect` 用 `select { case err := <-ch: ...; case <-ctx.Done(): }` 收集，改法正确且只动 `contrib/builtin/ordered`（跟 F-18 共用 `contrib/builtin/v0.2.2` tag 合理）。
  - 唯一文字硬伤：终稿写「不改 `New`/`NewWithBudgets` 公开签名」，但源码中只有 `New(name string, units ...Unit)`（`ordered.go:45`），**不存在 `NewWithBudgets`**（【源码实证】全仓 grep 无此符号）——删掉 `NewWithBudgets` 字样即可。
  - 顺带提醒（可在本 PR 一并修或记录）：`Group.Shutdown` 若串行逆序调子 unit Shutdown 并共享同一个 `stopCtx`，靠前 unit 卡满预算会饿死靠后 unit；`collect` 在响应 `ctx.Done()` 提前返回后，残留的子 unit goroutine 最终向带缓冲 channel 写结果（确认 `results` channel 容量 `>= len(units)`，否则 goroutine 泄漏）。

---

# 第二部分 发布铁律、Module & BSR、插件生成管线

## 2.1 `go.work` 与 `go env` 实际解析（避免「改了本地框架，下游其实已经测到」的幻觉）

- 【实测复现】在 `D:/Codes/qiulin/deeplooplabs` 及其上级目录搜索：唯一存在的 `go.work` 是 `D:/Codes/qiulin/deeplooplabs/igniti/go.work`（仅 igniti 本地联调使用，内含大量按版本 replace）。在 `torchwood` 目录执行 `go env GOWORK` 输出为空；执行 `go list -mod=readonly -m all` 实测解析结果为远端发布版本：
  - `github.com/deeplooplabs/grpcapi v0.6.0`
  - `github.com/deeplooplabs/grpcapi/genproto v0.5.0`
  - `github.com/deeplooplabs/igniti v0.2.0`
  - `github.com/deeplooplabs/igniti/contrib/builtin v0.2.1`、`contrib/log-zap v0.1.0`、`contrib/web v0.1.0`
  - 没有任何一个解析到本地目录。
- 【实测复现】`go env`：`GOPROXY=https://goproxy.cn,direct`、`GOSUMDB=sum.golang.org`、`GONOSUMDB` 为空、`GOPRIVATE`/`GONOSUMCHECK` 为 `code.dandanvoice.com`、`GOFLAGS` 为空。即 **`deeplooplabs` 模块走公网 `sum.golang.org` 校验和公网 `goproxy.cn` 缓存**，本地打 tag 或本地 push 到自建 origin 若 goproxy.cn 尚未同步，拉取会 404/unknown revision。
- 结论：Torchwood 联调未发布的 `grpcapi`/`igniti` 时，必须显式用**临时 `go.work`** 或临时 `go mod edit -replace`（仅在本地实验、绝不 commit 到主干）+ 在干净目录用 `GOWORK=off` 验证真实 tag 解析。终稿 §3.3 对「不能用本地 replace 蒙混过关」的方向判断正确。

## 2.2 `grpcapi` 嵌套 module 发布铁律核验：两步 Commit 方向正确，但有 4 个未写透的卡点

### （1）两步 Commit（Commit A proto+genproto → tag → Commit B 抬根 require → tag）是必要的，且 Commit A 到打根 tag 之间不能碰 `genproto/`

- 【源码实证】`grpcapi/go.mod:3` `go 1.26.0`，第 9 行附近 require `github.com/deeplooplabs/grpcapi/genproto v0.5.0`，第 **31** 行 committed 了 `replace github.com/deeplooplabs/grpcapi/genproto => ./genproto`。
- 【源码实证】`grpcapi/.github/workflows/release.yml` 仅在 push `v*` tag 时触发（`:7-9`）：
  - `:26-30` 从根 `go.mod` grep 出 `genproto` require 版本 `want`，断言 git tag `refs/tags/genproto/<want>` 存在；
  - `:35-40` 断言 `git diff refs/tags/genproto/<want> -- genproto` **为空**（即打根 tag 那一刻，HEAD 的 `genproto/` 目录必须与 genproto tag **零差异**）；
  - `:41-43` 跑 `go build ./...`、`go vet ./...`、`go test -race ./...`——**带着第 31 行的 `replace` 编译**，所以 CI 全绿本身不能证明下游 `GOWORK=off` 拉远端 `genproto` module 能编译通过，真正兜住下游编译的是 `:35` 的「`genproto/` 与远端 tag 零 diff」断言（`replace ./genproto` 编的内容 == 远端 `genproto@want` tag 的内容，传递成立）。这套机器检查设计是扎实的。
- 【逻辑推演】由此推出终稿未明写的硬约束：**Commit B 抬根 require 合入主干后，到打 `grpcapi v0.7.0` tag 之前，主干上绝不能再有任何改动 `genproto/` 目录的 PR 合入**（例如再合并一个修生成物 typo 的 PR），否则 `release.yml:35` 直接失败，被迫再发一个 `genproto/v0.6.1` 补丁 tag 并再抬一次根 require。建议终稿 §3.3 明确加一条「根 tag 冻结窗口」：从 Commit B 合入到根 tag 推送完成，`genproto/` 目录冻结。

### （2）PR CI 不校验 genproto tag 一致性，也不校验 `GOWORK=off` 脱离 replace 编译

- 【源码实证】`grpcapi/.github/workflows/ci.yml:15-37` 根 Go job 带 `replace` 跑测试；`:39-63` 的 `buf` job 只跑 `buf lint`、`buf generate`、`git diff --exit-code -- genproto example`（验证 proto 与生成物同 PR 同步，这点做得好），**没有** `buf breaking`，也**没有** `GOWORK=off go build` 或检查 `genproto/` 是否含未打 tag 的变更。
- 【逻辑推演】后果：Commit A（改 proto + `genproto`）和 Commit B（抬根 `require` + 根 `policy`/`protopolicy` 代码使用 `GetMetadata()`）若被拆成两个 PR 串行合入，Commit A 合入后到 `genproto/v0.6.0` tag 推送前，主干上根 `go.mod` 仍指向 `genproto v0.5.0` 但有本地 `replace` 兜底编译；若有人在窗口期单独 checkout Commit A 发一个不含 genproto tag 的根 tag 会被 release.yml 拦住（好事）。真正的风险是**步骤顺序执行错**：如果开发者先合 Commit B（根代码引用 `MethodSpec.GetMetadata()`、`require genproto v0.6.0`）再打 `genproto/v0.6.0` tag，那么 release.yml 的 `genproto-sync` 虽能拦住打根 tag，但主干在这段窗口期内任何开发者 `go build`（若用 `-mod=mod` 去掉 replace）都会失败。
- **修正**：终稿 §7 阶段 1（1220 行附近）把 Commit A、打 tag、Commit B 写在一个阶段里连续做完不够硬，应写成带机器门禁的四步命令序列，并在打 tag 前跑第（4）点的真实干净缓存预验。

### （3）`-dropreplace` 在 tag 推送远端前**必然失败**——【实测复现】

- 【实测复现】在 `Temp/adv_fw_work/reltest/` 构造模拟根 module + 嵌套子 module：本地仓库已打子模块 git tag、但远端/proxy 不存在该 tag 时，执行 `go build -dropreplace` 在 `GOWORK=off GOPROXY=off` 下失败（原因：① `go.mod`/`go.sum` 缺新 tag 的 sum 记录；② Go 的 `-dropreplace` 只删 `replace` 指令，**绝不读取本地仓库的 tag**，仍然按 `require` 版本去 GOPROXY 拉取；若开启 `GOPROXY` 则报 404 或 `unknown revision`，同时报 missing `go.sum` entry）。把 `replace` 临时指回本地目录（`-replace=...=./genproto`）则构建成功。
- 【逻辑推演】后果：如果按字面理解终稿「打 tag 前先跑 `-dropreplace` 测试确保能拉公网版本」，会发现**永远过不了**——因为新 tag 还没 push 到远端，proxy 上根本没有！这不是操作失误，是 `-dropreplace` 的语义决定的时间先后矛盾。
- **修正**：把门禁拆成前后两道、各叫各的名字，不要再统称 `-dropreplace`：
  1. **打 tag 前预验（验证生成物与源码自洽、无未声明依赖）**：在临时目录复制 `genproto/`，用临时 `replace github.com/deeplooplabs/grpcapi/genproto => /abs/path/genproto_copy`（配合 `-mod=mod` 让临时副本的 `go.sum` 可写）在 `GOWORK=off` 下跑 `go test ./...`。这验证的是「把 `genproto` 当独立 module 脱离根 module 上下文能独立编译测试通过」（模拟下游 `go get`，等价于 `igniti/scripts/test.sh` 的 `GOWORK=off` 思路）。
  2. **push `genproto/v0.6.0` tag 后、发根 tag 前的公网真实验证（唯一权威）**：`git push origin genproto/v0.6.0` 后，用**全新的 `GOMODCACHE` 目录**（避免本地已有旧缓存/失败缓存）+ `GOWORK=off GOPROXY=https://proxy.golang.org,direct`（或直接查 `https://goproxy.cn` 与 `proxy.golang.org` 的 `@v/v0.6.0.mod` 返回 200）在干净模块里 `go get github.com/deeplooplabs/grpcapi/genproto@v0.6.0 && go test ./...`。
     - 注意 **goproxy.cn 与 proxy.golang.org 同步延迟**：`sum.golang.org` 透明日志首次记录某 module 版本可能需要几十秒到几分钟，脚本应带有限次退避重试（如每 10s 一次、最多 3 分钟），且必须断言拉下来的 `.mod` 内容哈希与本地 `genproto/go.mod` 一致。
     - 只有这一步通过后才打 `grpcapi v0.7.0` tag；`release.yml` 建议把 `go build/vet/test` 改为先执行一次 `go mod edit -dropreplace=github.com/deeplooplabs/grpcapi/genproto`（在 CI checkout 副本里改，不回写仓库）再跑测试，让 CI 在根 tag 发布时真正模拟下游无 `replace` 编译！这比靠 `:35` 的间接 diff 断言更直观（diff 断言保留作双保险）。

### （4）BSR `buf push` 与 Git tag 是两套独立发布物，当前完全没有自动同步门禁

- 【源码实证】`grpcapi/buf.yaml` 模块为 `buf.build/deeplooplabs/grpcapi`（`path: proto`），另含未命名 `example/echo/v1` 模块；`buf.gen.yaml` 根插件 `bin/protoc-gen-grpcapi` 本地生成 `_grpcapi.pb.go`。`release.yml` 没有 `buf` 安装、没有 `buf push`；`ci.yml:39-63` 有 `bufbuild/buf-setup-action`（1.65.0），但只跑 `buf lint` 与 `buf generate` diff，**没有 `buf breaking`**（即使 `buf.yaml` 配置了 breaking 规则不执行也不生效），也没有任何 BSR tag/label 推送步骤。
- 【源码实证】Torchwood `buf.yaml` 的 `deps` 含 `buf.build/deeplooplabs/grpcapi`，由 `torchwood/buf.lock` 钉 revision；Torchwood `buf.gen.yaml` 当前用 remote 插件 `protocolbuffers/go`、`gateway:v2.27.4`、`grpc`、`openapiv2:v2.27.3`（**版本确实错位**：gateway 2.27.4 vs openapiv2 2.27.3），且**没有接入 `protoc-gen-grpcapi`**。
- 【逻辑推演】后果：
  1. 只打 `genproto/v0.6.0` Git tag 后，Torchwood 的 `buf generate` 通过 BSR 拉到的仍是**旧版 `buf.build/deeplooplabs/grpcapi`**——proto 里如果引用了新的 `MethodSpec.metadata` 编译期定义，只要字段号 9 已经在旧 BSR 版本的 `MethodSpec` 里？不，旧 BSR 版本没有 field 9 `metadata` 字段定义，`buf build`/`protoc` 编 Torchwood proto 时**直接报 `unknown field "metadata"`**！所以 BSR `buf push` 不是「发版收尾可选项」，而是 **Torchwood 侧 `buf lint`/`buf generate` 能通过的前置硬条件**。
  2. 若手工 `buf push` 没打 BSR 版本 tag，下游 `buf dep update` 解析的是 branch head（main），存在 BSR main 后续被他人推进导致不同步的风险；且 CI 不跑 `buf breaking` 时，`MethodSpec` 加 map 字段 9 本身不破坏 wire 兼容，但 `protopolicy` fail-closed 属于运行期行为兼容问题（`buf breaking` 查不出来）。
- **修正**：终稿 §3.3/§7 必须把 BSR 发布写成显式、可机器检查的一步：
  - 在 `grpcapi` CI `buf` job 增加 `buf breaking --against 'https://github.com/<owner>/<repo>.git#branch=main,subdir=proto'`（或 `--against '.git#branch=main'` 对应 module 路径）及 BSR 发布步骤：用 `bufbuild/buf-push-action` 或安装 buf 后 `buf push proto --tag <bsr-label>`（建议 BSR label 直接用 Git tag 名如 `genproto-v0.6.0`，实现 BSR 与 Git tag 同名可追溯）。
  - Torchwood 侧在同一升级 PR 执行 `buf dep update buf.build/deeplooplabs/grpcapi`（或 `buf dep pin` 钉到刚 push 的 commit digest）更新 `buf.lock`，同时 `go.mod` 升 `deeplooplabs/grpcapi/genproto v0.6.0` 与根 `grpcapi v0.7.0`；CI 加 `buf build` 冒烟断言 Torchwood 拉到的 BSR `MethodSpec` 含 field 9。

### （5）`igniti` 侧 `scripts/test.sh` 的跳过范围比终稿描述的更大

- 【源码实证】`igniti/scripts/test.sh:67-72`：
  ```bash
  if grep -Eq 'github\.com/deeplooplabs/igniti(/[^[:space:]]*)? v[0-9]' "$d/go.mod"; then
      continue
  fi
  ...
  (cd "$d" && GOWORK=off go build -o /dev/null ./...)
  ```
  只要某个 contrib module 的 `go.mod` **require 了任何内部模块**（哪怕 `contrib/cluster` require 的是**已经发布在公网**的 `builtin v0.2.1` 或已发布的 `cluster v0.1.0`），都会被无条件 `continue` 跳过 `GOWORK=off` 验证；且即便不跳过，也只跑 `go build` **不跑 `GOWORK=off go test`**。这与 `test.sh` 注释「对不引用本地未发布模块的 module」的意图不符（grep 分不清「已发布」与「未发布」）。
- 【逻辑推演】对 F-17 `contrib/pglock`（require `contrib/cluster v0.1.0`）和 F-16 `contrib/schedule`：它们的 `go.mod` 都含 `deeplooplabs/igniti/... v...`，在 igniti 仓 CI 里**永远不会被 `GOWORK=off` 独立编译验证**——只有脱离 `igniti/go.work` 在公网缓存下跑 `go test` 才能暴露漏进 `go.mod` 的本地未发布版本或多余 replace。
- **修正**：终稿要求补发版前手工 `GOWORK=off` 验证方向正确，但建议直接给 `igniti/scripts/test.sh` 提一个小改进：判断依赖版本是否能在公网 proxy 解析（或比对 `go.work` 的 `use` 目录对应模块版本是否属于本次待发布 tag），而不是一刀切 grep 跳过；新独立 module `contrib/pglock`、`contrib/pgnotify` 发 tag 前在干净目录用 `GOWORK=off GOMODCACHE=<empty> go test ./...` 验证。另注意 F-17 的 `go.mod` 必须包含正确的 `module github.com/deeplooplabs/igniti/contrib/pglock` 和对应 tag `contrib/pglock/v0.1.0`（独立 module tag 前缀必须带目录路径）。

## 2.3 Torchwood 自身多模块发布：线上 `sdk/go` 公网包已经坏了（实测复现 404 / unknown revision）

- 【源码实证】Torchwood 仓内有两个已 committed 的 `replace`（`torchwood:go.mod:113,115`）：
  - `replace github.com/torchwoodcloud/torchwood/genproto => ./genproto`
  - `replace github.com/torchwoodcloud/torchwood/sdk/go => ./sdk/go`
  - `torchwood:genproto/go.mod` 与 `torchwood:sdk/go/go.mod` 都是独立 module；`sdk/go/go.mod` 内含 **`replace github.com/torchwoodcloud/torchwood/genproto => ../../genproto`**，同时 require `github.com/torchwoodcloud/torchwood/genproto v0.0.0-00010101000000-000000000000`（假零伪版本，commit hash 全零）。
- 【源码实证】Go module 规则：**依赖模块（dependency）里的 `replace` 指令会被下游忽略**。因此公网用户 `require github.com/torchwoodcloud/torchwood/sdk/go v0.4.0` 时，`sdk/go` 里的 `replace => ../../genproto` 完全无效，Go 会去公网找 `genproto@v0.0.0-00010101000000-000000000000`。
- 【实测复现】在 `Temp/adv_fw_work/sdktest/`（独立干净 `GOMODCACHE`，`GOWORK=off GOPROXY=https://goproxy.cn,direct`）执行 `go build -mod=mod ./...`（`require github.com/torchwoodcloud/torchwood/sdk/go v0.4.0`），真实输出：
  ```
  go: downloading github.com/torchwoodcloud/torchwood/genproto v0.0.0-00010101000000-000000000000
  .../client/account.go:6:2: github.com/torchwoodcloud/torchwood/genproto@v0.0.0-00010101000000-000000000000: invalid version: unknown revision 000000000000
  ```
  公网 proxy 上 `sdk/go` 已发布 `v0.1.0`~`v0.4.0`，全部带这个坏 `genproto` 伪版本要求。
- 【逻辑推演】后果：终稿 §6.1.2 让外部用户用 `sdk/go`、F-12 又要往 `sdk/go` 里生成 `Clients` struct 嵌进 `sdk/go` 根包——**在修复 `sdk/go` 发布铁律之前，外部 Go 用户 `go get` SDK 100% 编译失败**。而且 `sdk/go` 里手写的 `Client` 若依赖 `genproto` 新 `apiv1` 包，新 tag 若不同步抬 `sdk/go/go.mod` 的 `genproto` 真实版本，`replace` 一失效就会拉旧版 `genproto` 报缺符号编译错。
- **修正**（必须作为 §3.3 铁律在 Torchwood 侧的镜像条款写入 §7 阶段 0/1）：
  1. `sdk/go` 与 `genproto` 同仓按子目录 tag 顺序发布：先发 `genproto/v0.X.0`（Torchwood `genproto` 子 module 的 tag 前缀是 `genproto/`），push 后用干净 GOMODCACHE 公网拉通；再更新 `sdk/go/go.mod` 把 `torchwood/genproto` 的 `require` 从全零伪版本抬到**真实的 `v0.X.0`**，并 **`go mod edit -dropreplace=github.com/torchwoodcloud/torchwood/genproto`** 去掉 `sdk/go/go.mod` 里的 `replace`（`sdk/go` 本地联调交给临时 `go.work`，不要把 `replace` commit 进任何会发布的子 module `go.mod`！）；然后打 `sdk/go/v0.Y.0` tag。
  2. 加 CI 公网冒烟任务：每次推送 `genproto/v*` 或 `sdk/go/v*` tag 后，用全新 `GOMODCACHE` 在 `GOWORK=off` 下建空 module `go get ...@tag && go build ./...`，失败立即阻断 Release。
  3. 根仓 `mise.toml` 门禁补 `genproto` 子模块测试（当前根 `go test` 覆盖不到它），否则 F-12 生成到 `genproto` 的代码出问题无人发现。

## 2.4 插件与生成管线综合评估

- 【源码实证】Torchwood `cmd/server/internal/runtime/grpc.go` 手写 `apiRegistrations` 用 `f.Services().Get(0)`（约 187-188 行）确实有多 service 文件漏注册的隐患，而当前 Torchwood 恰好「一文件一 service」所以没炸；F-12 的 `aggregate` 统一生成 `Impls`/聚合注册能消除 `Services().Get(0)` 和 `grpc.go`/`grpc_gateway.go`/SDK 根对象 4 份手写清单，收益真实（200~320 行偏保守或合理，但主要是消除漏注册风险而非减行）。
- 【源码实证】插件默认 `New*ServiceRegistration` 只在 `hasHTTP(svc)` 时生成 `RegisterHTTP`（`main.go:107-110`），`RegisterHTTP` 用 `RegisterXxxHandlerClient`（需要 `*grpc.ClientConn`），所以生成物依赖 `server.Registration` 里的 loopback 连接。Torchwood `grpc.go:182` 附近注释说明 `DisableHTTP: true` 跳过 `server` 内建 HTTP 注册——因此 Torchwood 的 `aggregate` 模式应支持只聚合 gRPC `RegisterXxxServer`（`grpc_registration`）而不要求 `RegisterHTTP`，或者与 `server.Registration` 的 `RegisterHTTP` 字段保持兼容（默认包含 `RegisterHTTP` 函数值不调用即可，不增加运行时副作用，只 import `server` 包）。
- 【源码实证】`cmd/protoc-gen-grpcapi-ts` 与 `protoc-gen-grpcapi` 共用 `internal/codegen` 纯函数解析 `HttpRule` 合理；`buf.gen.yaml` 接入方式建议用 **remote 插件发布（`buf.build/deeplooplabs/protoc-gen-grpcapi-ts`）或本地构建二进制**，若用 remote 插件，plugin version 戳固定（解决 F-12 提到的 `"dev"` 版本戳漂移问题）；注意 Torchwood `mise.toml` 的 `generate:proto`（`:30`）当前只跑 `buf lint` + `buf generate`，加插件后要在 CI 加生成物零漂移检查（`git diff --exit-code genproto sdk/typescript/src/gen`）。

---

# 第三部分 进程拓扑、启停时序与多副本周期任务

## 3.1 网关到底是回环还是直调？双重鉴权会不会发生？

1. **网关是 `Register*HandlerClient` 走真实 loopback TCP 回环，不是 `Register*HandlerServer` 直调**（核实用户关切点）。
   - 【源码实证】`torchwood:cmd/server/internal/runtime/grpc_gateway.go:92` 用 `gateway.Dial(ctx, grpcAddr, ...)` 建立共享 `*grpc.ClientConn`；`:98-146` 全部通过 `registerClient(..., RegisterXxxServiceHandlerClient)` 注册，底层 `registerClient` 调用 buf 生成的 `Register*HandlerClient(ctx, mux, conn)`。`grpcapi:gateway/marshaler.go:40-51` 默认 `UseProtoNames: true`、`DiscardUnknown: true`；`grpcapi:gateway/headers.go:12-45` 默认 Deny `authorization` 系列 header matcher 是**正确的**（因为 grpc-gateway 内置已经把 `Authorization` 头透传为 gRPC metadata，matcher 再放行会双写成两个凭证）。
   - 【逻辑推演】结论：经 proto 生成的网关 HTTP 请求通过 loopback TCP 打到本进程 gRPC server，**会完整执行 gRPC unary server 拦截器链**（`ClientInfo → Authn → ... → Authz → Validate`），不存在「本地直调绕过 gRPC 拦截器」的问题。因为走真实 TCP loopback，`peer.FromContext` 拿到的是 `127.0.0.1` 客户端地址（这正是 `ClientInfo` 必须从原始 HTTP 请求提取真实 IP 再透传，而不能靠 gRPC `peer` 的原因——终稿 1013 行「禁用 `bufconn` 保留 loopback TCP 让 `peer.FromContext` 拿真实地址」的措辞需要纠正：**loopback TCP 的 `peer` 地址永远是 `127.0.0.1` 而不是终端用户 IP**！保留 TCP 的价值是真实 socket 行为与 grpc-gateway 兼容，`peer` 拿到的是网关本机地址，真实客户端 IP 依赖 `ClientInfo` 链透传）。建议修正 1013 行这句错误解释。

2. **真正绕过 gRPC 拦截器的是 15 条 `mux.HandlePath` 裸路由；换 `authz.HTTPMiddleware` 有个 Principal 类型大坑**。
   - 【源码实证】15 条裸 HTTP（文件处理 9、函数触发器 2、OAuth 2、支付 1、well-known 1）用 `mux.HandlePath` 直接挂在 gateway `runtime.ServeMux` 上，在 HTTP 进程本地执行 handler，**不经过 gRPC server 拦截器**；而 Torchwood 当前给它们套的是自有 `serverhttp/auth.go` 的 `httpAuth`（用 Torchwood 自有 `AuthValidator` 认证 + `ScopeRuleOf` 查 API key scope，产出 **Torchwood 自有 `shared.Principal`**）。
   - 【源码实证】`grpcapi:authz/http.go` 的 `HTTPMiddleware` 从 context 里读的是 **`github.com/deeplooplabs/grpcapi/principal` 包的 `principal.Principal`**（由 `grpcapi:authn/authn.go` 的 `authn.HTTPMiddleware` 在 `authn/interceptor.go:150` 通过 `principal.With` 写入）。`authz.HTTPMiddleware` 不会自己认证请求——如果前面没有 `authn.HTTPMiddleware`（或 Torchwood 自定义 HTTP 认证中间件调 `grpcapi/principal.With`），context 里就没有 `grpcapi` 的 Principal！
   - 【逻辑推演】严重隐患：如果 §4.3.5（685 行）按字面把 15 条裸路由的现有 `httpAuth` 换成库 `authz.HTTPMiddleware` 而不接 `authn.HTTPMiddleware`（或适配器把 `shared.Principal` 转成 `grpcapi/principal.Principal` 写入 ctx），那么 `authz.HTTPMiddleware` 读到的 `Principal` 是 nil——非匿名策略在 `authz` 里一律拒绝（401/403），**15 条路由全部线上事故**；若路由 policy 误标 `Anonymous: true` 则反过来裸奔！此外 §4.3.1 的自定义 `FieldID` 从 `req` 解析资源、多值 `X-Torchwood-Project` 头拒绝、项目成员权限 `ValidateAdminProjectAccess` 等 Torchwood 特有校验，在 `authz.HTTPMiddleware` 里需要通过 `authn` 的 `Enricher`/`ContextEnricher` 和 `authz` 的 `ResourceResolver`/自定义 `Kind` 注册器承接，终稿 §4.3.5 必须画出完整调用链：`authn.HTTPMiddleware`（自定义 Authenticator 验证 API Key/JWT/Cookie）→ `ContextEnricher`（写 `project_id`/`tenant` 到 Principal claims 并校验 `X-Torchwood-Project` 单值与成员关系）→ `authz.HTTPMiddleware`（用 `policy.Set` 里的 `KindHTTP` Operation 决策）→ handler。
   - 【源码实证】关于「双重执行」：`authz/http.go:37` 注释明确写「proto 路由由 gRPC 拦截器授权，不要再套这一层，避免双重决策」；`server/server.go:518` 对 `server.ExtraRoute` 已自动包了一层 `authz.HTTPMiddleware`（连 `OnDecision` 都从 `s.cfg.AuthzOptions.OnDecision` 传入）。
     - 对 proto 网关路由（走 `HandlePath` 以外的 `Register*HandlerClient`）：HTTP 外层不要套 `authz.HTTPMiddleware`（否则一次 HTTP 请求先被 HTTP middleware 决策一次、loopback 到 gRPC 又被拦截器决策一次，`OnDecision` 双写、限流/审计计数翻倍——虽然决策结果大概率一致，但审计行和计费埋点口径会被破坏）。
     - 对 15 条 `mux.HandlePath` 裸路由：它们不经过 gRPC 拦截器，所以**只包一层** `authz.HTTPMiddleware`（在自定义 `mux` wrapper 上包，不要迁进 `server.ExtraRoute` 再包一层）不会双重执行，是正确的改造路径。终稿 §3.5 和 §4.3.5 要把「哪些路由包 HTTP 鉴权」用白名单边界写死，避免全局 HTTP 中间件一刀切套在所有 HTTP 路由上导致 proto 网关双重授权。

## 3.2 启动时序与 readiness 真实性（§5.6.3）

1. **提前绑端口（半开端口）诊断属实**。
   - 【源码实证】`cmd/server/main.go:63` 先 `wireApp`（依赖注入构造所有组件）再 `bootkit.RunPreStart`（`:72`）再 `igniti.Run`（`:76` 起）。4 个 server 的构造函数里**已经全部调用了 `net.Listen`**：gRPC `grpcapi_service.go:60`、HTTP 网关 `grpc_gateway.go:217`、metrics `metrics.go:31`、debug `debug.go:69`。所以 `RunPreStart` 失败退出时这些端口曾短暂被 bind（虽尚未 Accept/Run），若旧进程未退净或迁移失败会出现端口占用/探针误连。
   - 终稿改为 `preflight(sigCtx)` 全部通过后再 `net.Listen` 是正确方向，且**无需改 igniti core**（`Unit` 接口本来就只有 `Run/Shutdown`），只需把 listener 创建从各构造函数移到 `preflight` 通过后统一创建并注入 Unit。preflight 期间若要满足编排器「进程起来了先探活」的需求，可只暴露一个不占业务端口名的独立临时 liveness 或不暴露端口（`run.go:60` 启动后 ready 见下）。

2. **「readiness 在最后一步 Unit 启动完成后转 ready」与 igniti 源码不符（§5.6.3 988 行硬伤）**。
   - 【源码实证】`igniti/run.go:86-88` 在并发启动任何 Unit goroutine **之前**就调用了 `o.health.setRunning()` 并发出 `EventAppRunning`；Unit 是在 `:95-104` 才逐个 `go safeRun(u, workCtx, ...)` 启动的。`contrib/builtin/health/health.go` 的 `ReadinessHandler` 逻辑是：状态为 `StateStarting`/`StateDraining` 返回 503，`StateRunning` 时执行 `h.Report(ctx)` 所有注册的 check 全过才返回 200。
   - 【逻辑推演】由于 `setRunning()` 在 `igniti.Run` 开头就执行，且 `igniti.Run` 并发启动所有 Unit（**没有「最后一步 Unit」概念**，`Unit` 接口没有 `Start` 完成信号，只有 `Run(ctx)` 阻塞运行），readiness 变成 200 的真实时刻是「`igniti.Run` 一进来把状态设为 Running **且** 注册的 health checks 恰好通过」。如果 health checks 只查 DB ping，在 gRPC server / HTTP server 的 `Run` goroutine 刚被调度（甚至还没 `Serve`）时 readiness 就可能返回 200；反过来若配置了 `WithDrain` 窗口，启动阶段根本不受 drain 保护。
   - **修正**（无需改 igniti core）：应用层加一个 `var ready atomic.Bool` 健康检查项 `h.Add("api_serving", ...)`，初始 false → readiness 503；在 `preflight` 后 `net.Listen` 成功（socket 已绑定、内核已 listen backlog）时其实端口已可 Accept 排队，随后在各 server Unit 的 `Run` 入口设置各自 `serving=true`，全部 serving 后置总 `ready=true`；或者更稳妥地**利用 socket 已 listen 事实**——既然 `net.Listen` 在 `igniti.Run` 前已完成，内核已开始 Accept 排队（listen backlog），只要 gRPC `Serve` 和 HTTP `Server.Serve` 在微秒内接管即可，把 `ready` 门控挂在「listener 创建完成 + health checks 通过」上即可，不要再在文档里写「最后一步 Unit 启动完成后」这种 igniti 不存在的状态点。

3. **信号处理与看门狗（修正一个容易误判的细节）**。
   - 【源码实证】现状 `cmd/server/main.go:79` 传的是 `igniti.WithSignals(os.Interrupt, syscall.SIGTERM)`（非空参数 → `run.go:69-72` 内建 `signal.NotifyContext`）。终稿 988 行改为外层 `sigCtx, stopSignals := signal.NotifyContext(...)` 并传**无参 `igniti.WithSignals()`**——查 `igniti/options.go:125-129`，无参 `WithSignals()` 的语义是 `o.signals = nil` 即**关闭 igniti 内建信号处理**（`run.go:69` `if len(o.signals) > 0` 为 false）。所以终稿这个写法**不会产生双层信号订阅**，是对的！
   - 【逻辑推演】但注意：`stopSignals` 若 `defer` 到 `run()` 结束才执行，在关停期间外层 `signal.NotifyContext` 仍然持有信号订阅，用户按**第二次 Ctrl+C** 时信号会被 `signal.NotifyContext` 的内部 channel 接收吞掉（不会走 OS 默认立即终止进程），而 igniti 的 `stopCtx`/`closeCtx`（`run.go:146` 基于 `WithoutCancel(sigCtx)`）确实不受第二次信号缩短——因此终稿设 **65s 进程内硬退出看门狗**是完全必要且合理的（比编排器 75s SIGKILL 早 10s）。建议看门狗启动同时调 `stopSignals()` 恢复 OS 默认信号行为，这样第二次 Ctrl+C 还能给用户一个「立即强杀」的手动逃生口（非必须，65s 看门狗已保底）。

## 3.3 优雅关停预算与 Stop 顺序（§5.6.4）

1. **预算公式 `max(W, F) + S + C` 与 `WithoutCancel` 属实**。
   - 【源码实证】`igniti/run.go:245` 起 `runDrain`：drain fns 并发执行、共享 `DrainFuncTimeout` 预算，与 `W=DrainTimeout` 窗口并行计算上界 `max(W,F)`（`run.go:37-40` 注释及实现）；`:146` `stopCtx` 带 `ShutdownTimeout`、所有 Unit **并发** `Shutdown`（`:179-185`）；Close 阶段 `:222-235` LIFO **串行**调 `closeBounded` 共享 `closeCtx`（`CloseTimeout`）。
   - 纯 worker `W=0, F=5s` 时 drain fns **仍会执行**（`runDrain` 只判断 len(fns) 与 trigger 类型，优雅退出时 `W=0` 只是不等传播窗口），所以 `StopIntake` 放 `WithDrain` 在 worker 角色能跑到，上界 `0+5+30+15=50s` 数学成立。
   - 【注意】`cmd/server/main.go:80-82` 当前只传了 `WithDrainTimeout`/`WithShutdownTimeout`/`WithCloseTimeout`，**没有显式传 `WithDrainFuncTimeout(5s)`**——终稿表格列了 `DrainFuncTimeout F=5s` 就必须在代码里显式加上 `igniti.WithDrainFuncTimeout(5*time.Second)`（先核实 igniti 默认 `DrainFuncTimeout` 是多少，不能假设默认值就是 5s）。

2. **`cancelWork` 在 Stop 起点立即取消，worker「已在跑的 `execCtx` 不受影响继续收尾」的前提没写 detach**。
   - 【源码实证】`run.go:164` 在 Stop 阶段一开始（所有 Unit `Shutdown` 启动**之前**）就调用了 `cancelWork(cause)`，把 `workCtx` 取消！`workCtx` 派生自 `WithoutCancel(sigCtx)` 只在 drain 窗口期间活着，一进 Stop 立即死。
   - 【逻辑推演】终稿 1013 行第 2 点说 `StopIntake()` 后「已在跑的 `execCtx` 任务不受影响继续收尾」，第 3 点又说在 `Shutdown` 里 `execGroup.Wait()` 等任务收尾并给 `execCtx` 二次上限 `min(剩余预算-5s, 25s)`——**如果任务的 `execCtx` 是从 igniti 传给 `Run(ctx)` 的 `workCtx`（或 scheduler 的 `ctx`）派生的，那么 T=W 进入 Stop 一 `cancelWork`，所有在途 `execCtx` 立即被取消，根本轮不到 `execGroup.Wait()` 慢慢收尾**！
   - 更糟的是 `contrib/schedule` 自己的行为：【源码实证】`schedule` 的 `runCtx` 派生自 `Run(ctx)` 的 `ctx`（`schedule.go:228`），进入停机 `beginStop(runCancel)`（`:247,271-283`）会**立即 cancel 在途任务的 `execCtx`**（`execCtx` 由 `WithTimeout(ctx, t.timeout)` 派生，`:379-384`），因为锁仍在 session 里若放任在途任务跑完会有锁双跑风险。
   - **修正**：明确区分两类后台任务——
     - 交给 `contrib/schedule` 的任务：接受「进入 Stop 立即取消在途任务 ctx、任务必须响应 `execCtx.Done()` 快速回滚事务（配合 30s S 预算兜底退出）」语义，不要幻想还能再跑完 25s；任务函数内做 DB 写操作时必须尊重 `execCtx` 取消（pgx/bun 查询传 `execCtx` 会自动取消 SQL）。
     - 非 scheduler 的自管 worker（如 `FanoutService`、长任务执行器）：`execCtx` 必须显式从 `context.WithoutCancel(workCtx)` 派生并自建超时 `WithTimeout(WithoutCancel(workCtx), taskBudget)`，由自己的 `Shutdown` 方法先置 `StopIntake` 标志再 `Wait()` 等待收尾——因为 Unit `Shutdown` 拿到的是 `stopCtx`（30s 预算），用这个 `stopCtx` 的 deadline 去约束 `execCtx` 剩余时间才对。终稿 1013 行把 `StopIntake`（drain 阶段做）和 `execCtx` 生命周期混在一起写，必须按上述 detach 关系改写清楚。

3. **复合 `apiUnit.Shutdown` 串行关 HTTP → gRPC → ClientConn 方向正确，但预算表自相重复**。
   - 【源码实证】当前 Torchwood 组件在 `cmd/server/provides.go:116-122` 分散注册（grpc、gateway、realtime-subscriber、metrics、debug），igniti 并发调它们的 `Shutdown`（`run.go:179-185`），确实可能出现 gRPC server 先 `GracefulStop` 完、而 HTTP 网关还在处理请求并向 loopback gRPC 发子调用导致失败断开的竞态。
   - 终稿把 HTTP server、gRPC server、gateway `ClientConn` 合成**单一 `apiUnit`**，在 `apiUnit.Shutdown` 内严格串行 ① `httpSrv.Shutdown(stopCtx)` → ② `gs.GracefulStop`（带 `select stopCtx.Done()` → `Stop()` 兜底，现 `grpcapi_service.go:134-159` 已有该模式）→ ③ 关 gateway `*grpc.ClientConn`：顺序完全正确（先断外部入站并等 in-flight HTTP 包括其 loopback gRPC 子调用完成，再停 gRPC，最后关连接池）。
   - 【源码实证】但终稿预算表（1002 行）`CloseTimeout C` 的说明列仍写着「关 gateway `ClientConn`、停 ops/metrics server」，而第 3 点（1013 行）又把「关闭 gateway 专用 `*grpc.ClientConn`」放在 `apiUnit.Shutdown` 第③步（S 阶段，T+10s~40s）——**同一动作在两个阶段各写了一遍**。
   - **修正**：统一放一处。建议 `ClientConn.Close()` 放在 `apiUnit.Shutdown` 第③步（确保 gRPC server 停了再关 conn，其实先关 ClientConn 或后关都可以，放在 Shutdown 里和 HTTP/gRPC 生命周期最内聚），把 C 列（1002 行）改为「关 DB 池、关 Redis 池、logger flush（以及非 `apiUnit` 管理的独立 ops/metrics server 若不放 `apiUnit` 则在此关，但推荐 ops/metrics 也做成普通 Unit 在 S 阶段关）」。另外 DB/Redis 池放 `WithClosers` 后要移除或改造 `main.go` 原有的 `defer cleanup()`（`main.go:63` wire cleanup），避免 `Closer` 关一次、`defer cleanup()` 再关一次（虽 sql.DB.Close 幂等，但 Redis/自定义 client closer 不一定幂等）——终稿 1013 行已提「防双关」，落地时直接删掉 wire 返回的 `cleanup` 对 DB/Redis 的关闭责任，改由 `Closer` 独占。

## 3.4 16 个周期任务迁移 `contrib/schedule`：≤25s 一刀切会腰斩生产任务（严重）

- 【源码实证】`worker/periodic.go:90` 现有 `Periodic` 用 `context.WithTimeout(context.WithoutCancel(ctx), p.budget)`——**正是因为脱离了父 ctx 取消，任务才不会一进 Stop 就被腰斩**，同时 Start 串行 `runOnce` 保证单进程内上一轮不完下一轮不开。
- 【实测复现】grep 全 `worker/*.go` 的真实 timeout 常量，**15 个大于 20s、14 个大于 25s**：
  - `10m`：`worker/analytics_maintenance.go:20`（`analyticsMaintenanceTimeout`）、`worker/analytics_rollup.go:21`（`analyticsRollupTimeout`）、`worker/cleaner.go:21`（`chunkCleanerTimeout`）
  - `5m`：`worker/leaderboards_cleaner.go:17`、`worker/leaderboards_settler.go:19`、`worker/worker.go:44`（`pruneTimeout`）、`worker/worker.go:81`（`webhookPruneTimeout`）
  - `4m`：`worker/usage_rollup.go:16`（`usageRollupTimeout`）
  - `50s`：`worker/asset_expirer.go:16`、`worker/payment_closer.go:17`、`worker/subscription_biller.go:16`、`worker/worker.go:57`（`cronDispatchTimeout`）、`worker/worker.go:75`（`webhookScanTimeout`）
  - `30s`：`worker/worker.go:36`（`orphanRecoverTimeout`）
  - 真正 ≤25s 的只有 `worker/event_triggers.go:62`（`10s`）、`worker/trimmer.go:16`（`10s`）等个别任务。
- 【逻辑推演】终稿 §5.6.3 第 7 点（988 行）与 §3.2 F-16/17 段（213 行）一刀切写「`WithTaskTimeout` ≤25s，杜绝 10 分钟 `WithoutCancel`」：
  1. 动机搞错了：`Periodic` 的 10m 问题不是「任务需要 10m 不合理」，而是 `WithoutCancel(ctx)` **彻底脱离了关停取消**且 budget 设得过大导致故障任务空转 10m。改成 `WithTaskTimeout` 本身已经是 detach 后带硬 deadline（`schedule.go:379-384` 用 `context.WithTimeout(ctx, t.timeout)`），不是必须把所有任务压到 25s。
  2. 若机械执行 ≤25s：`usage_rollup`（4m）、`analytics_rollup`（10m）、`chunkCleaner`（10m）、`leaderboards`（5m）跑到 25s 就被强制 cancel 事务回滚，**下一轮重新从头跑再回滚，造成永久性活锁（任务永远完不成、数据越积越多、DB 每轮白烧 25s 写事务）**；`cronDispatch`/`subscriptionBiller`/`paymentCloser` 50s 预算被砍半也可能在慢批时反复回滚漏结算。
- **修正**：废弃「≤25s 一刀切」文案，改为**按任务逐个显式设定 `WithTaskTimeout`**：默认沿用原预算（`10m`/`5m`/`4m`/`50s`/`30s`），仅对确认可快速中断重入的任务收紧；配合 `execCtx` 取消事务回滚 + 幂等批次处理（大清理任务改为每轮限量分批删除，如每轮最多删 N 行、可在 20s 内完成一轮，把「10m 大事务」拆成「短事务多批次」才是正解，而不是直接砍 deadline）。停机时按 3.3 第 2 点处理 `schedule` 立即取消在途任务的行为（所有周期任务 SQL 必须传 `execCtx` 且能处理 `context.Canceled` 快速回滚）。

- **单进程重叠退化风险（换骨架最容易踩的坑）**：
  - 【源码实证】现有 `Periodic` 单进程内**天然串行不重叠**（Start 串行 `runOnce`）；而 `contrib/schedule` 的 loop 每轮在 `schedule.go:342-346` 是 `s.execWG.Add(1); go func() { ... s.execute(ctx, t) }()` **另起 goroutine 并发执行**！只有给任务加了 `TaskOption` `WithExclusive()`（`schedule.go:60`，`schedule.go:366-370` 检查 overlap 跳过）才会防单进程重入。
  - 【逻辑推演】终稿 213 行确实写了 `WithExclusive()`，但语气是「仅防单进程内重入」作为可选项介绍。迁移清单必须明确：**原 16 个 `Periodic` 全部强制默认加 `WithExclusive()`**（可用 Torchwood 包一层统一构造 helper 默认带上，个别任务确认可重叠才显式关闭），否则慢轮次（如上轮 DB 卡顿 40s、interval 10s）会导致同一进程内同任务 4 个 goroutine 叠加跑，比旧版行为倒退。

- **跨实例互斥不是全部都需要 `pglock`**：
  - 【逻辑推演】Torchwood 现有不少领取类任务已用数据库原子 CAS（`ClaimDue` / `UPDATE ... RETURNING` / 唯一约束）防多副本重复领取——这类任务加 `WithLock` 全局限流虽然安全但会把「N 个副本并行分片处理」退化/限流成「单实例串行持锁」，吞吐下降！终稿应把 16 个任务分两类列表写清：① 天然幂等或已靠行级 CAS 原子领取的（保留多副本并行、只用 `WithExclusive` 防单进程内重叠，或可选锁）；② 非幂等的全局清理/rollup/分区维护/leaderboard 结算（加 `WithLock(pglock.NewLocker(db), key)` + `WithExclusive()`）。另外 F-17 `pglock` 未发版前（`contrib/pglock/v0.1.0` tag 发布并入 `go.mod` 前），周期任务迁移若依赖 `pglock` 会被发版卡脖子——§7 排期上 `pglock` 发版必须早于 Torchwood 周期任务切换 PR。

- **`FanoutService` 多副本游标与重投**：
  - 【逻辑推演】`SELECT ... FOR UPDATE SKIP LOCKED` 只保护单轮物化事务内不被其他副本同时领取同一批游标行（抢不到锁副本 sleep 跳过合理）；终稿自己也承认事务提交后才异步 Enqueue Redis 以及崩溃重投清扫器存在重复入队窗口，依赖消费端 `queued→running` 状态 CAS 原子吸收。审查要求：必须在测试中断言该 `queued→running` CAS 是单条原子 SQL（`UPDATE ... SET status='running' WHERE id=$1 AND status='queued'` 检查 affected rows == 1）而非「先 SELECT 再 UPDATE」，否则重复入队会导致同一 execution 并发执行两次。

## 3.5 配置加载桥接（§5.6.2）：两处源码级硬伤

1. **`protojson.Unmarshal` 不会「合并进带默认值的 pb 实例」，它会先清空整个消息**。
   - 【源码实证】`google.golang.org/protobuf@v1.36.12/encoding/protojson/decode.go:70`：`UnmarshalOptions.Unmarshal` 函数体第一件事就是 **`proto.Reset(m)`**。
   - 【逻辑推演】终稿 977 行写「用 `protojson.Unmarshal`（`DiscardUnknown: false` 严格拒绝未知键）合并进带默认值的 pb 实例」——如果先 `protojson.Unmarshal(defaultJSON, cfg)` 填充了默认值，再对 YAML/env 合并后的 JSON 调 `protojson.Unmarshal(partialJSON, cfg)`，**第二次调用会把第一次填的默认值全部 Reset 掉**！未在 YAML 里显式写出的字段全部变回零值（例如默认 `true` 的布尔、默认超时 30s 全丢成 0/空），生产配置灾难。
   - **修正**：改为**在 JSON map（`map[string]any`）层面做深合并**，最后一次 `Unmarshal`：
     ① `defaultsJSON`（protojson.Marshal 默认实例 + `EmitUnpopulated` 或显式 defaults）→ `map[string]any`；
     ② YAML 文件用 `yaml.v3` 转 JSON map（键统一用 proto `fd.Name()` snake_case）深合并到 ①（标量覆盖、map 递归合并、slice 整体替换——写明 slice 不 append 语义）；
     ③ 应用 `envOverrides`（`protoreflect` 严格类型解析，非法 bool/int/duration 直接报错）深合并到 ②；
     ④ 把 `${VAR}` 占位符展开放在第 ② 步 YAML→map 之后（对字符串值展开，未设置的环境变量报错而非替换空串），最后一次性 `protojson.Unmarshal(mergedJSONBytes, cfg)`（`DiscardUnknown: false`，注意 protojson 默认接受 proto field name 和 json_name camelCase 两种键，若强制只认 snake_case 需在 map 层校验所有 key 属于 `fd.Name()` 集合后报错——仅靠 `DiscardUnknown:false` **挡不住 camelCase 键**，因为 protojson 原生就接受 camelCase！终稿「键名统一用 `fd.Name()` 保证合法」只是约定，不是机器拒绝 camelCase 的保障，这点也要写准）。

2. **`contrib/config.Load` 不能直接吃 pb struct 或 map 做这件事**。
   - 【源码实证】`igniti:contrib/config/config.go:63-90` `Load[T]` 流程为 defaults → YAML 文件（`yaml.KnownFields(true)`，走 yaml struct tag）→ `applyEnv`（`config.go:210-213` 用 `reflect` 遍历 struct 字段的 `env` tag 并调 `t.NumField()`）。
     - 如果 `Load[map[string]any]`：`applyEnv` 在 `210-213` 对非 struct kind（map）调 `t.NumField()` **会 panic**（`reflect.Value.NumField of non-struct type`）。
     - 如果 `Load[config.Config]`（pb 生成 struct）：pb struct 没有 `yaml` tag（Go 字段名是 CamelCase，如 `AllowOrigins`），`yaml.KnownFields(true)` 遇到 YAML 里的 `allow_origins` **直接报字段不存在错误**；pb struct 也没有 `env` tag，env 覆盖全部失效。
     - 且 `WithoutEnv()`（`config.go:45-49,83-85`）是**一刀切同时关掉 env tag 和 `${VAR}` 占位符展开**——终稿想「关掉 `env` tag 但保留 `${ENV}` 展开」用 `contrib/config` 的开关做不到！
   - **修正**：终稿 I-01「本仓自做、不改 `contrib/config`」的决定是对的，但文字不要再写「复用 `contrib/config` 的 `Load`（负责默认值、YAML 文件合并、`${ENV}` 占位符展开）」让人误以为调一个 `Load` 就行。改为：本仓直接用 `os.ReadFile` + `yaml.v3` 解析为 `map[string]any` + 自写 20 行递归 `${VAR}` 展开器（保持与本仓 strict env 规则一致）+ 上述 map 深合并 + `protojson.Unmarshal`。`WatchUnit`（`contrib/config/watch.go:138`）可以只用来监听文件变更并执行 `decodeAppConfig` 闭包（传任意 decode 闭包可行），但动态热更 Store 快照后，几百处持有旧 `*config.AppConfig` 指针的 `cfg.GetPayments().GetStripe()` **读的还是旧指针**——终稿 970 行承诺「几百处 getter 零改动」与热更生效不能兼得：本批建议**所有配置静态加载**（`WatchUnit` 仅记录变更日志提示重启，或仅对显式无状态每次读 Store 的少数配置项开放热更），不要在文档里暗示「getter 零改动就能热更」。

## 3.6 多副本、角色合并与批次顺序矛盾（§5.6.1 vs §7）

1. **`cmd/worker` 退役时间与 PG `FanoutService` 上线批次错位**。
   - 【源码实证】终稿 §5.6.1（961-966 行）写「保留 2 个二进制、退役 `cmd/worker`、compose 改为 `server --role=worker`」；但 §7 门禁把「删 `cmd/worker`、compose/Helm 切 role」放在**阶段 5**（1223 行），而**阶段 2**（1220 行）就要上依赖 `--role=worker|all` 运行的 PG `FanoutService` 并切事件链！
   - 【逻辑推演】阶段 2~4 期间线上仍是 3 个二进制（`server`、`worker`、旧任务混跑）：
     - 若阶段 2 的 `FanoutService` 只在新 `--role=worker` 下启动，而 `--role` 支持虽在阶段 2 代码里有了、但 compose 还是跑 `/usr/local/bin/worker`（Dockerfile 入口/`entrypoint` 旧模式），那 PG Fanout 在新 role 下根本起不来；若兼容旧 `cmd/worker` 也跑 `FanoutService`，则旧 Redis Stream 消费与新 PG 物化消费**双跑**——必须写清双跑期幂等键（`event_id` 唯一约束）与切换顺序（先部署支持 `--role` 的二进制但暂不启用 PG 消费 → 停旧 Redis consumer 组 → 启 PG Fanout → 观察无积压后再删 `cmd/worker`）。
   - 【源码实证】配套未列清理清单（需同批处理，否则 CI/镜像构建直接挂）：
     - `torchwood:Dockerfile:38-46` 构建并 `COPY` `server`/`worker`/`torchwood` 三个二进制，`docker/dokploy/docker-compose.yml:247-264` worker 用 `entrypoint: ["/usr/local/bin/worker"]`（且 §5.6.4 要求 compose 加 `stop_grace_period: 75s`，Dokploy 线上若有平台外存 compose 也要同步改，不能只改仓内 yml）；
     - `torchwood:mise.toml:140` `dev:worker`（`go run ./cmd/worker`）、`:144-156` `build` 任务 `go build ./cmd/worker`、`:70` `wire:all`（若 `cmd/worker` 有独立 wire injector 目录也要清理）；
     - `cmd/worker` 里 12 个 Unit 和 16 个 `Periodic` 的迁移关系（`cmd/worker/provides.go:188-203`）要合并进 `workerapp` 包由 `server --role=worker` 复用，避免删二进制时把 `provides.go` 里的注册逻辑删丢。

2. **Preflight 项目 schema advisory lock 在多副本同时启动时只是「串行化」不是「消除」**。
   - 【源码实证/逻辑推演】终稿 986 行第 4 步：全局迁移改只读版本探针（好，避免 N 副本 `EnsureAll` 互踩）；但「项目 schema 仅对版本落后的项目执行带 per-project xact advisory lock 的基线确保」——当 N 个新扩容 API 副本同时启动且恰好有项目版本落后时，N 个副本都会读到「版本落后」并同时冲进 per-project advisory lock 排队，第 1 个跑 DDL，后 N-1 个阻塞在锁上（每个项目的锁还要按 key 哈希竞争），可能把 preflight 拖到超过启动超时/readiness 超时（readiness 虽 503 但 K8s liveness 探针若没隔离启动窗口会重启 Pod 雪崩）。
   - **修正**：在 per-project 锁内**二次检查 schema 版本**（抢到锁后重读 version，已达标立刻释放返回，防止 N-1 个副本重复跑 DDL——这是双检锁标准动作）；长期建议把存量项目基线升级也收敛到 `roles-sig` 同类的单例迁移 Job（部署流水线先跑 Job 再滚 Deployment），业务 Pod preflight 纯只读探针失败即快速报错退出，不在业务启动路径跑 DDL。

3. **`--role` flag 与配置解析**。
   - 【源码实证】`cmd/server/main.go:40` 附近用自有 `config.NewFlagSet("server")` / viper 体系解析参数。终稿废弃 viper/mapstructure（§5.6.2）改自研 `envOverrides`，加 `--role` 时需确保 flag 优先级（`--role` CLI flag > `TORCHWOOD_ROLE` env > config yaml）明确，且 worker 角色 `DrainTimeout=0` 与 API 角色 `10s` 切换按 role 选择参数表传入 `igniti.Run`（同一二进制两套静态 option 集合，不要在运行期热改 role）。

4. **隐藏的后台 goroutine 漏网之鱼**。
   - 【源码实证】除 16 个 `NewPeriodic` 外，`cmd/server/provides.go:231-241` 的 `NewScaleMetricsHook` 内部还直接 `go func()` 起一个 hourly ticker，用 `context.Background()` 跑 DB 查询且没有任何停止机制（不属 `Unit`、不属 `Closer`、不受 `igniti` 关停管理）。终稿盘点后台周期任务只提了 16 个 `Periodic` 和 `FanoutService`，漏了这处！换骨架盘点后台任务时应把这类散落的 `go func() + time.NewTicker` 一并 grep 收编进 `schedule` 或 `Unit`（否则进程关停最后 15s DB 池关闭时，这个野 goroutine 还在用 `context.Background()` 查 DB 刷错误日志）。

---

# 第四部分 已尝试但未攻破的面（核实成立或攻不破的点）

以下是我们主动尝试找反例/源码矛盾但**未能攻破**、或源码核实确实如终稿所说的点，供终稿作者放心保留：

1. **`MethodSpec` field 9 确实空闲且 proto 字段号分配无冲突**：【源码实证】`grpcapi/proto/grpcapi/v1/policy.proto:33-50` 现有字段 1~8（`:49` `stream_auth = 8`），无 `reserved` 声明，field 9 `map<string,string> metadata = 9` wire 合法；`MethodSpec` 扩展号 `53003`（`:124`）无冲突。【实测复现】公网 proxy（goproxy.cn）可正常查询到根模块 `v0.1.0..v0.6.0` 与 `genproto` `v0.1.0..v0.5.0` 的发布记录，HEAD `625895a` 确为 `v0.6.0` 与 `genproto/v0.5.0` 同一 commit，两步 tag 机制在 Git 侧自洽。
2. **网关 loopback 回环让 proto HTTP 网关确实走 gRPC 拦截器链，未绕过鉴权**：【源码实证】`grpc_gateway.go:92,98-148` 确为 `gateway.Dial` + `Register*HandlerClient`，不是 `Register*HandlerServer` 直调；`gateway/headers.go:12-45` 默认 Deny `authorization` 防双写头有理有据；`UseProtoNames: true`（`gateway/marshaler.go:40-51`）与终稿 6.1.1 线格式 snake_case 结论一致。
3. **`grpcapi` 根 `release.yml` 的 genproto tag 同步检查真实有效**：【源码实证】`release.yml:26-40` 从 `go.mod` 提取 require 版本并校验 tag 存在且 `git diff` 零漂移，能阻止「忘记打 genproto tag 就发主仓 tag」；配套 `buf` job 的 `buf lint` + `buf generate` + `git diff --exit-code -- genproto example`（`ci.yml:39-63`）保证 proto 与生成物同 PR 提交。
4. **igniti core 关停预算公式、Close 顺序与信号 detach 属实**：【源码实证】`igniti/run.go:37-40,146,179-185,222-235` 证实优雅上界确为 `max(W,F)+S+C`（F 仅在存在 drain fn 且非异常失败触发时计入，`runDrain` 在 `triggerFailed` 时跳过 drain fn），Closer 确实 LIFO 串行共享 `closeCtx`，`stopCtx`/`closeCtx` 确用 `WithoutCancel(sigCtx)` 派生；无参 `igniti.WithSignals()`（`options.go:125-129`）确实关闭内建信号处理，终稿外层自管 `sigCtx` 的方案与 core 兼容，无需改 core。
5. **F-17 的 `Conn.Raw` 返回 `driver.ErrBadConn` 丢物理连接机制实测成立**：【实测复现】`Temp/adv_fw_work/rawbadconn.go` 证实返回 `driver.ErrBadConn` 后 `database/sql` 立即废弃物理连接（后续新建 `db.Conn` 触发新物理连接计数），从而利用 PG session 断开释放 advisory lock；只需处理紧随的 `c.Close()` 返回 `sql.ErrConnDone`（忽略即可）。`cluster.Elector`/`schedule.Locker` 接口签名与独立 module 依赖方向也属实。
6. **F-16 / F-18 依赖的现有 API 和 module 边界基本属实**：【源码实证】`schedule.WithExclusive`/`WithImmediate`/`WithTaskTimeout`/`WithLock` 在已发布 `v0.1.0` 中确为 `TaskOption` 且存在；`contrib/builtin/clock` 确实与 `contrib/builtin/health` 同 module，`clock.Fake`/`Advance` 已存在；`contrib/cluster v0.1.0` 在公网可拉，满足 `pglock` 新独立 module 不依赖未发布本地 contrib 的要求。F-16 在 `schedule` 包内加 Observer 确实是唯一能区分 `lock occupied` skip（`schedule.go:393-396`）与 `overlap` skip（`:366-370`）的位置（外部 wrapper 无法区分，因为内部都直接 `return` nil）。
7. **F-19 死锁诊断 100% 真实且修复不碰 core**：【源码实证】`ordered.go:91-95` + `:132-138` 的 `<-ch` 无 select ctx 死锁路径确凿，在 `contrib/builtin/ordered` 内部用 `runCtx+cancel` 修复不触碰 `igniti` 根 module，不需要动 core 发版。
8. **F-04 / F-05 / F-07 / F-14 的归属与不污染通用框架边界成立**：【源码实证】四项均为纯增量 SPI/导出包装/测试辅助，不含 Torchwood 具体业务名词（不把 `Tenant`、`Project` 写进 grpcapi），不修改 `Decider`/`Enricher` 既有接口签名，向后兼容。
9. **既有代码行号引用抽查属实**：【源码实证】终稿引用的 `guard/matrix.go:33`（`RenderMatrix` 确实存在）、`policy/spec.go` 的 `Format`、`igniti/contrib/config/watch.go:138`（`WatchUnit` 接收自定义 decode 闭包）、`igniti/run.go` 公式引用均真实存在，未发现编造源码引用的行为。
