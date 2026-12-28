> **存档说明**：本文件为「R2 Protobuf / HTTP 路由 / OpenAPI 契约红队（子代理 adv-contract）」提交的原始报告全文，未删改其正文，作为审计证据留档。
> 主代理交叉复核后确认的结论、归并去重结果，以及对本报告中个别措辞/过期日志的修正，**一律以主裁决报告 `../api-v1-adversarial-review.md` 为准**。

---

# Torchwood API v1 终稿契约红队审查报告（R2 对抗实证）

- **审查对象**：`docs/design/api-v1-cross-review.md`（终稿主文档）与 `docs/design/api-v1-target-contract.json`（机器契约）；原稿 `api-v1-consolidation.md` 仅作参考。
- **审查日期**：2026-12-28
- **环境**：Windows + Git Bash，`buf 1.72.0`、`protoc 31.1`、Go `1.26.8`；`grpc-gateway/v2` 以 Torchwood `go.mod` 锁定的 `v2.29.0`（运行时）与 `buf.gen.yaml` 钉版的 `protoc-gen-grpc-gateway@v2.27.4` / `protoc-gen-openapiv2@v2.27.3` / `protoc-gen-go-grpc@v1.6.0` 实跑。grpcapi 本地检出 commit `625895a`（tag `genproto/v0.5.0`），`policy.proto` 尚无 `metadata` 字段。
- **硬性纪律执行声明**：未修改 Torchwood / grpcapi 仓库任何文件。所有生成、测试与构建均在 `C:/Users/1234/AppData/Local/Temp/adv_contract_work/` 下进行（`buf build -o` 输出到 Temp，草稿 proto 与 `gen` 全部生成在 Temp 目录，Go 程序放在 Temp module 内并 `replace` 指向本机仓库）。审查前后 `git status --short` 核对：Torchwood 仅存在审查前就有的未跟踪 `.workbuddy/`，grpcapi 完全干净。
- **关键工作目录与日志（全部可复查）**：
  - 源描述符镜像（新跑 `buf build`）：`adv_contract_work/source_image.binpb`；从中独立提取的 265 源 RPC：`source_rpcs_extracted.json`。
  - 策略验证与 DNF 比较：Go 源码 `gowork/policycheck/main.go`、`gowork/dnfcmp/main.go`；日志 `logs/policycheck.log`、`logs/dnfcmp.log`。
  - ServeMux 实测：Go 源码 `gowork/routecheck/main.go`、`gowork/pathvalcheck/main.go`；日志 `logs/routecheck.log`、`logs/pathvalcheck.log`。
  - 24 个草稿 proto 与生成物（Temp）：`protodraft_withexp/`、`protodraft_noexp/`（各含 25 个 `.proto` 含 `common.proto`、独立 `buf.yaml`/`buf.gen.yaml`/`buf.lock`、`gen/`）；日志 `logs/buf_lint_*.log`、`logs/buf_build_*.log`、`logs/buf_gen_*.log`。
  - 真实生成的 gateway handler `httptest` 测试：`gwtest/main.go`、`gwtest/querycheck2/main.go`；日志 `logs/gwtest.log`（或 stdout 备份 `logs/gwtest_run.log`）、`logs/query_flat.log`、真实 `Query` 测试 `logs/query_real.log`。
  - `openapi.Build` 实测：`gwtest/openapicheck/main.go`；日志 `logs/openapicheck.log`，产物 `openapi_grpcapi_raw.json`。
  - `FilterOp` CEL 实测：proto `celproto/celpb/filter.proto`（生成到 `gowork/celpb/filter.pb.go`），验证器 `gowork/celtest/main.go`；日志 `logs/celtest.log`。

---

## 结论速览

**契约不能直接照抄上线。** 终稿的 183 个 RPC 骨架在“补齐 path 标量字段 + 补 `exposure` + 改 scope 词表代码常量”后可以生成 Go 代码并编译通过，183 项 `policy` 树本身也确实是源策略的 DNF 并集（`StartChallenge` 除外项在代数上并集为匿名、靠 `branchDecider` 收紧），同方法 HTTP 路由在 198 条范围内也无静态冲突。

但按终稿与 JSON 机器契约当前内容直接落地，存在**三个 Blocker**：① Q-17 把自助改密从 `UpdateAccount` 剥离后指向的 `UpdateUserPassword` 在 policy 与 app `RequireServerPrincipal` 两层都拒绝普通用户，且该 server 用例根本不校验 `old_password`——**用户自助改密能力整体断链**；② `StartChallenge` 唯一 JSON 契约是裸 `anonymous:true` 且不含 `branchDecider` 启用所需的 `metadata`（当前 proto/BSR/IR 也根本不支持 `metadata`），照 JSON“禁止手写改动”粘贴会让两个需登录分支在分支守卫未启用时裸奔；③ 原验证脚本用硬编码假 scope 词表替代仓库真实 `PolicyVocabulary()` 才报出“183/183 ValidateWith PASS”，用仓库真实 Registry+Vocabulary 实测只有 **176/183** 通过，跑完整 `policy.Build` 报 **190 项违例**（183 缺 `exposure` + 7 scope 词表），而 CI 门禁 `buf lint`/`buf build` 都不会发现。此外 JSON 的 `request_notes` 与拆回结论大面积自相矛盾、多源合并丢失关键查询参数语义、OpenAPI 单管线实测产出 15 个违反 OAS 规范的缺路径参数 operation 且嵌套 `Filter` 在 GET query 中直接 400。

---

## Blocker

### B-01 自助改密被 Q-17 切断：`UpdateUserPassword` policy 拒绝 `user`，目标 server 用例 `RequireServerPrincipal` 再拒且根本不校验 `old_password`

- **严重度**：Blocker（核心账户生命周期能力丢失：普通登录用户无法改密）
- **证据级别**：【源码实证】+【实测复现】（真实 `policy.Build`/`protopolicy` 解析 JSON policy 树 + 逐行核对 app 源码）
- **终稿主张**：
  - §4.2 row 20：`UsersService.UpdateUserPassword` `PUT /v1/users/{id}/password`，policy 为 `admin_role(member, admin, owner) OR scope(users:write)`，请求要点 `{old_password?（本人改必填，管理员改免填）, new_password}`，`sources` 仅 `server.UsersService.UpdateUserPassword`。
  - §4.4.1（`api-v1-cross-review.md:703`）：“**`UsersService.UpdateUserPassword`…为唯一自助/管理改密入口**（`id="me"` 或本人 ID 时必须填 `old_password`；管理面按 policy 免旧密码…）”。Q-17（`:1258`）拍板 A：把自助改密收口到该方法，并从 `UpdateUser` 剥离 `password`/`old_password`。
  - 终稿核心保证（`:16`、`:61`）：265 个源 RPC 每个映射且仅映射一次即保证“业务全保留”。
- **反证**：
  1. **policy 层即拒绝终端用户**：JSON 中 `UpdateUserPassword.method_spec_text` 只有两个 `any_of` 组（`kind:"admin_role"` values `member,admin,owner`；`kind:"scope"` values `users:write`），**没有 `principal_kind(user)` 组**。用真实 `domainauth.PolicyRegistry()` 转 IR 确认后，持有 `principal_kind(user)` 的普通 JWT/session 用户在 grpcapi 授权拦截器处就会得到 403 PermissionDenied，根本进不了 handler，`id="me"` 永远用不上。
  2. **app 用例首行再拒用户**：`internal/app/server/users.go:263-265`：
     `func (u *Users) UpdateUserPassword(ctx context.Context, projectID, userID, newPassword string) ...` 首行调用 `if err := appshared.RequireServerPrincipal(ctx); err != nil { return nil, err }`。而 `internal/app/shared/authz.go:64-75` 的 `RequireServerPrincipal` 只允许 `shared.ActorKindAdmin / ActorKindService / ActorKindExecution`，对终端用户直接返回 `codes.PermissionDenied ("server api write not allowed for this principal")`。
  3. **该用例签名与实现没有 `old_password`**：`users.go:263` 入参只有 `newPassword`，内部直接 `password.Hash(newPassword)` 后 `Update({"password_hash": hash})` 并 `DeleteSessionsByUser`（`users.go:276-287`），是管理员直接重置密码。
  4. **真正校验 `old_password` 的代码被 Q-17 剥掉了**：全 `internal/app` 中校验 `OldPassword` 的位置在 `internal/app/client/account.go:229,785-788`（`if cmd.OldPassword == ""` / `password.Verify(cmd.OldPassword, hash)`），属于源 `client.AccountService.UpdateAccount` 用例。而 JSON 把 `client.AccountService.UpdateAccount` 只列在 `UsersService.UpdateUser` 的 `sources` 里（`UpdateUser` 的 `sources` 为 `server.UpdateUser + client.UpdateAccount + client.UpdatePrefs`）；Q-17 禁止 `UpdateUser` 接收 `password`/`old_password` 后，这部分源业务就从契约上消失了。
- **触发场景**：已登录终端用户通过 Web/Mobile 客户端发起“修改本人密码（输入当前密码 + 新密码）”，改不了 `UpdateUser`（Q-17 剥离字段），改走 `UpdateUserPassword` 被 policy 403 拒绝。即使开发者为绕过 403 手工给 policy 加 `principal_kind(user)`，handler 若复用 `sources` 指向的 `server.Users.UpdateUserPassword` 仍会被 `RequireServerPrincipal` 拒（或者更糟：若开发者为了让它通过而放宽该 server 用例，则未校验 `old_password` 直接重置密码）。
- **最小修复建议**：
  - 将 `client.AccountService.UpdateAccount`（或其 password 分支对应的消息）显式纳入 `UpdateUserPassword` 的 `sources` 与 `method_spec_text`（增加 `any_of { require { kind:"principal_kind" values:"user" } }` 组，保持管理 lane 不变）；
  - 在 `laneSpec` 中明确：user lane（校验 `id=="me"` 或 `id==principal.ID`）调用提取自 `client/account.go:785-788` 的自助验旧密码域用例并保留源“改密后撤销会话”语义；管理 lane 调用 `server.UpdateUserPassword`；
  - 增加矩阵测试：无 `old_password` 的本人改密被拒、错误 `old_password` 被拒、跨用户 `id` 改密被拒、管理 lane 免旧密码可改。

---

### B-02 `StartChallenge` 机器契约只有 `anonymous:true` 且无 `metadata` 字段支撑 `branchDecider` 启用条件；按 JSON“禁止手写改动”落地会让需登录分支失去子策略守卫

- **严重度**：Blocker（鉴权降级风险：未认证调用源需登录的验证/绑定发起用例）
- **证据级别**：【实测复现】+【源码实证】
- **终稿主张**：
  - §4.1.3（`:315-318`）：`StartChallenge` 外层 `anonymous: true`；`email_verify`（源 `CreateVerification`）与 `oauth_link_authorize`（源 `CreateOAuth2LinkSession`）子策略为 `principal_kind(user)`；并规定“**`branchDecider` 仅在方法外层标记 `metadata: {"authz_mode": "branch"}` 时启用**”。
  - §4.2 图例（`:334`）与附录 A（`:1272,1278`）：JSON 是“唯一权威的 183 RPC 机器清单”，`method_spec_text` “均可直接粘贴进 `option (grpcapi.v1.method)`…**禁止手写改动**”。
- **反证**：
  1. **JSON 里根本没有 `metadata` 标记**：`StartChallenge.method_spec_text` 完整内容就是 `policy {\n  anonymous: true\n}`。全 JSON 所有 `method_spec_text` 中包含 `metadata` 字段的条目数为 **0**（JSON 中出现的 2 个 `metadata` 子串是 Assets 两个 RPC 的 `metadata?` 业务字段备注）。
  2. **当前 proto 与 Go IR 不支持 `metadata` 字段**：本地 grpcapi `proto/grpcapi/v1/policy.proto:35-50` 中 `MethodSpec` 只有字段号 1..8（`stream_auth = 8`），**没有 `metadata` 字段**（也无 `reserved` 段）；`genproto` 当前 tag 为 `v0.5.0`。我们的 Go 程序用 `prototext.UnmarshalOptions{DiscardUnknown:false}` 解析 `method_spec_text` 全部通过，恰恰反证了任何 `method_spec_text` 里都不可能包含 `metadata`（若包含，当前 `genproto` 会直接报 unknown field 拒绝解析）。
  3. **IR 与 provider 层同样未实现**：`policy/provider.go:21-28` 的 `MethodSpec` struct 无 `Metadata` 字段；`policy/protopolicy/protopolicy.go:80-88` 的 `Method()` 没有透传 `Metadata`；`policy/build.go:332-348` 构造 `Operation` 时 `Metadata` 只被设置为 `{"preset": presetName}`。也就是说即使 proto 加了字段，F-01 提案正文的透传链（§3.2 line 176）漏写了 `policy.MethodSpec.Metadata` 与 `policy.Build` 合并步骤，分支标记仍到不了 `Operation.Metadata`。
  4. **后果链**：若实施者遵守附录 A / §4.2 从 JSON 自动填充 `method_spec_text`（§7 阶段 3 门禁甚至要求 proto 中生成的 policy 与 JSON `method_spec_text` 逐项 `prototext` 等价），则 `StartChallenge` 外层 `anonymous:true` 上**不存在** `metadata.authz_mode="branch"`。按 §4.1.3 的启用条件，`branchDecider` 不启用，于是 `email_verify` 和 `oauth_link_authorize` 分支只受外层 `anonymous:true` 约束到达 handler。源 `CreateVerification` 与 `CreateOAuth2LinkSession` 的真实源策略我们从新编译的镜像反射提取，均为 `{"require":[{"kind":"principal_kind","values":["user"]}]}`（登录用户专属）。若 handler 按“外层已过 policy 即可信”或假设分支守卫已跑（§4.1.3 正是把安全寄托在 `branchDecider` 上）而直接调源用例，未登录请求即可发起他人邮箱验证邮件、或进入已登录账号的 OAuth link 发起流程。
  5. **依赖未就绪即无法编译**：即便开发者手工给 `StartChallenge` 加 `metadata`，F-01 属于框架侧未实施 P0（需先发 `genproto/v0.6.0`、`grpcapi v0.7.0` 并 `buf push` BSR `buf.build/deeplooplabs/grpcapi`），而 Torchwood `buf.yaml` 依赖的是 BSR 远程 `grpcapi` proto——在 F-01 完整发版并 push BSR 之前，本仓 proto 写 `metadata` 直接 `buf build` 失败。
  6. **附带口径漂移**：Q-04 推荐项 B（`:1255`）要求给 `StartChallenge` 增加第 8 个需登录分支 `email_change`，而 JSON 的 `StartChallenge.request_notes` 与顶层 `notes[3]` 仍写死“7 分支”且 `request_notes` 的 7 分支列表不含 `email_change`。
- **触发场景**：阶段 1 未完成 F-01 发版或实施者按阶段 3“JSON `method_spec_text` 禁止手写改动 + CI 等价断言”直接生成 proto；`StartChallenge` 上线后分支守卫因缺 `metadata` 静默不生效。
- **最小修复建议**：
  - 不要用 `metadata` 字符串作为 `StartChallenge` 分支守卫启用的唯一开关：对本仓唯一一个方法（`AuthService.StartChallenge`）在 handler/拦截器装配处**显式按方法描述符（全名常量）绑定 `branchDecider`**，或强制 `metadata` 存在性启动断言（无 `authz_mode` 标记即启动失败，fail-closed）；
  - 补齐 F-01 规格：`policy.MethodSpec` 增 `Metadata map[string]string`、`build.go` 把 `ms.Metadata`（与 preset 产生的 `metadata`）合并进 `Operation.Metadata`；
  - JSON 增加独立的机器可读 `branch_policies`（分支名 → `MethodSpec` text）字段和 `exposure`/`metadata` 完整 option 文本，使 JSON 自身可编译、可断言，而不是只给外层 `anonymous` policy 文本再让实施者“按需补”；
  - Q-04 若选 B，同步更新 JSON 的 `request_notes`/`notes`/`branch_policies` 为 8 分支。

---

### B-03 “183 项全过 ValidateWith”系用硬编码假 scope 词表测得；用仓库真实 Registry+Vocabulary 只有 176/183 通过，完整 `policy.Build` 报 190 项违例，且 CI 门禁抓不到

- **严重度**：Blocker（按附录 A/JSON 生成 proto 后服务端 `policy.Build` 启动必失败）
- **证据级别**：【实测复现】
- **终稿主张**：
  - 主文档 `:5`、`:19`、`:1278` 与 JSON `notes[1]`：“全部 183 项已通过真实 Go `prototext.Unmarshal` 与 `grpcapi policy.ValidateWith` 校验”。
  - JSON `notes[2]`：`method_spec_text` 填入 method option，“并按需补 label/exposure”。
  - §7 阶段 3 验收门禁（`:1221`）：`buf lint` + `buf build` 通过；policy 与 JSON 逐项 `prototext` 等价。
- **反证**（独立编写 `gowork/policycheck/main.go`，import 本仓真实 `internal/domain/auth` 与本地 grpcapi，非自造验证逻辑）：
  - 命令（工作目录 `C:/Users/1234/AppData/Local/Temp/adv_contract_work/gowork`）：`go run ./policycheck`（完整输出 `logs/policycheck.log`）。
  - 关键输出原文：
    ```
    SOURCE policy.Build err: <nil>
    Source RPC count extracted from fresh buf image (torchwood.{client,server,console}.v1): 265
    prototext.Unmarshal strict pass: 183/183
    ValidateWith via real protopolicy + repo PolicyRegistry + repo PolicyVocabulary: pass=176 fail=7
      VW-FAIL: RuntimeVariablesService.ListRuntimeVariableSets: policy build failed, 1 violation(s):
      - method policy: scope resource "runtime_variables" is not in vocabulary domain "scope"
      ...（共 7 个 RuntimeVariablesService 方法全部失败）
    ValidateWith via prior verify_repo_contract.go hardcoded outRes vocab: pass=183/183
    policy.Build(addExposure=false): ops=0 errNil=false violationLines=191
      BUILD[false] line0: policy build failed, 190 violation(s):
      BUILD[false] line1:   - method /torchwood.api.v1.AuthService/SignUp: missing exposure (no method/service/file exposure)
    policy.Build(addExposure=true): ops=0 errNil=false violationLines=8
      BUILD[true] line0: policy build failed, 7 violation(s):
      BUILD[true] line1:   - method /torchwood.api.v1.RuntimeVariablesService/ListRuntimeVariableSets: scope resource "runtime_variables" is not in vocabulary domain "scope"
    ```
  - **原因 1（假词表）**：原脚本 `C:/Users/1234/AppData/Local/Temp/verify_repo_contract.go:107-108` 手写 `outRes := []string{... "runtime_variables"}` 构造 `vocab`，而没有调用仓库真实的 `domainauth.PolicyVocabulary()`（`internal/domain/auth/registry.go:60-65`）。真实 `PolicyVocabulary()` 用的是 `ScopeVocabularyResources()`（`policy.go:72-78`），其中的资源常量是 `ScopeRuntimeVars ScopeResource = "runtime_vars"`（`internal/domain/auth/policy.go:59`），**词表里只有 `"runtime_vars"`，没有 `"runtime_variables"`**。`scope.Kind` 的 Validate（`grpcapi/policy/scope/scope.go:74-76`）会把 `runtime_variables:read` 解析出 resource=`runtime_variables` 并在词表中查不到。
  - **原因 2（`policy.Build` 比 `ValidateWith` 多查 exposure 等）**：`policy/build.go:305` 对每个 `Exposure == ExposureUnspecified` 且无 service/file 默认的方法报 `missing exposure`。JSON 的 183 条 `method_spec_text` **全部不含 `exposure` 或 `label`**（脚本统计：`method_spec_text without exposure: 183`），JSON 顶层也没有给 file/service 级 `default_exposure` 的具体取值。因此原样构造带 `(grpcapi.v1.method)` option 的真实 `FileDescriptor` 跑 `policy.Build`（Provider 为真实 `protopolicy.New(protopolicy.Options{})`），得到 **183 missing exposure + 7 scope 词表 = 190 violations**。手工补上 `EXPOSURE_PUBLIC` 后仍剩 7 violations。
  - **原因 3（门禁无效）**：`buf lint` 与 `buf build` 只做 proto 语法/描述符构建与 lint 规则检查，**不会调用 `policy.Build` 或 `protopolicy` 校验 scope 词表**。我们在 Temp 对同一批 183 RPC 草稿 proto 实测 `buf build` exit=0、`buf lint` exit=0（`logs/buf_build_withexp.log`、`logs/buf_lint_withexp.log`），而 `policy.Build` 照样失败。CI 全绿但进程启动挂。
  - **附带未定义项**：“按需补 exposure”在契约中无映射表。`grpcapi/surface/surface.go:134-153` 强制规定 `EXPOSURE_PUBLIC`/`EXPOSURE_DEPRECATED` 必须有 HTTP binding，`EXPOSURE_INTERNAL` 有 HTTP binding 直接报错，`EXPOSURE_UNSPECIFIED` 报错；因此 183 个都有 HTTP 规则的 RPC 只能填 `EXPOSURE_PUBLIC`/`EXPOSURE_DEPRECATED`/`EXPOSURE_HIDDEN`，但文档从未写明选哪一个、语义是什么。另外源 `method_spec` 的 `label` 是 `"PUBLIC"/"END_USER"/"SERVER"/"PERMISSION"`（源反射导出 `method_spec` 可见），而 Q-11 又规定 `label` 用 Service 短名（如 `Databases`、`Auth`）作 OpenAPI tag，旧 `label` 语义已变但未给出与 `policy` 解耦后的完整取值表。
- **触发场景**：阶段 3 按 JSON 自动生成 proto 后合入主干，CI `buf lint`/`buf build` 全绿，部署或本地启动 `server` 时在 `buildMethodPolicies()`（`cmd/server/internal/runtime/provides.go:43` 的 `policy.Build`）直接报错退出。
- **最小修复建议**：
  - 重写契约验证器：禁止硬编码 vocab，必须直接 import 并调用 `domainauth.PolicyRegistry()` 和 `domainauth.PolicyVocabulary()`；并且断言标准必须是 **`policy.Build`（非裸 `ValidateWith`）+ `surface.Build` 全部 0 error**。
  - JSON 顶层增加机器可读的 `file_default_exposure` / 每方法完整 `method_spec`（含 `exposure` 与 `label`），消除“按需补”。
  - 把 `ScopeRuntimeVars` 常量改为 `"runtime_variables"` 以及 `ScopeVocabulary` 派生/存量校验兼容（`policy.go:59,72-78,90-170`）列入阶段 3 同一原子提交，与 §4.3.4 的 key scopes 迁移 SQL 同批上线，并在 CI 加 `policy.Build` 测试门。

---

## High

### H-01 JSON `request_notes` 大量残留拆回前“母体吸收拆出侧”旧语义，与自身 `change_note`/`sources` 冲突；§4.2 正文表格 2 处截断残句且 1 行仍写 `4 分支`

- **严重度**：High（JSON 被附录 A 指定为“唯一权威机器清单”且提示实施者按 `request_notes` 提示落字段，照做会实现已否决的合并方案）
- **证据级别**：【源码实证】（Python 脚本逐字段读取 JSON 比对 `request_notes` vs `change_note`/`sources`/`method_spec_text`，并与 §4.2 Markdown 表 diff）
- **终稿主张**：附录 A（`:1272,1280`）：JSON 是“唯一权威的 183 RPC 机器清单…杜绝手写搬运出错”，`request_notes` 为“请求/响应语义要点摘要（含字段名提示；实施时须对照 `tw_proto_dump.json`…逐一落字段号）”；§4.1.1 与 `change_note` 声称 8 项拆回已把信任根/字段彻底分离。
- **反证**：以下是直接从 `api-v1-target-contract.json` 原样抽取的同一条目内部矛盾（非转述）：

  | 目标 RPC | `request_notes`（照做会实现什么） | `change_note` / §4.1 / §4.4 / `sources` 矛盾点 |
  |---|---|---|
  | `AuthService.VerifyToken` | `{token?}：传 token 校验外部令牌；不传则自省当前凭证（替代 WhoAmI） → PrincipalInfo` | `change_note` 是 `token required -> VerifyTokenResponse`；`WhoAmI` 已拆到 `APIKeysService`（row 50），且 JSON `VerifyToken.sources` 只有 `server.AuthService.VerifyToken` 1 个源。`request_notes` 仍写 `token?` 可选和“替代 WhoAmI”。 |
  | `AuthService.CompleteChallenge` | `oneof payload（4 分支）: email_verify… / password_reset… / email_change_confirm… / oauth_link{provider,code,state} → CompleteChallengeResponse{user?}（除 password_reset 外返回 user…` | `sources` 只有 3 个（`UpdateVerification`、`UpdateRecovery`、`ConfirmEmailChange`），**没有 `oauth_link` 源**；§4.4.1（`:702`）明确“拆出 `LinkOAuthIdentity` 后只剩 **3 个**纯 `anonymous` secret 自证分支”。JSON `request_notes` 却写 4 分支含 `oauth_link`。且 §4.2 Markdown 表该行在 `（除 password_reset 外返回` 处**被截断**，JSON 里才补全后半句但保留了错误的 4 分支。 |
  | `ProjectsService.UpdateProject` | `Project 字段更新 + optional redirect_allowlist（吸收 UpdateOAuthRedirectAllowlist）` | `change_note` 是 `server.Projects.UpdateProject (original 4 fields)`；§4.1.1 #6（`:294`）说保留侧恢复源 4 字段 `id,name,description,registration_policy`，拆出侧才叫 `urls`。`request_notes` 仍写已拆走的 `redirect_allowlist` 和“吸收 `UpdateOAuthRedirectAllowlist`”。 |
  | `GroupsService.UpdateMembership` | `{optional roles, optional status}（吸收 UpdateMembershipStatus 与 UpdateMembership） → Membership` | `change_note` 是 `(roles only)`；§4.1.1 #5 明确“（**只收 `roles`**）”。`request_notes` 仍写 `status` 和“吸收 `UpdateMembershipStatus`”。 |
  | `FunctionsService.InvokeFunction` | `function_id + 调用载荷/方法/headers（管理调用可带 user_id 模拟用户） → 执行结果` | §4.1.1 #4（`:292`）明文“**严禁**原稿臆造的 `user_id` 模拟他人字段”；`change_note` 为 `client.Functions.InvokeFunction (ClientInvoke)`，`sources` 也只有 client 源。`request_notes` 仍在宣传 `user_id` 模拟他人。 |
  | `WebhooksService.ListDeliveries` | `ListDeliveriesRequest + 可选 delivery_id 单查（吸收 GetDelivery） → ListDeliveriesResponse 或单条详情` | `change_note` 是 `ListDeliveriesResponse only; no delivery_id`；§4.1.1 #8 与 Q-13 明确去掉 `delivery_id` 单查、独立 `GetDelivery`。`request_notes` 与独立 `GetDelivery` RPC 直接重叠且语义相反。 |
  | `UsersService.DeleteUser` | `删除用户（注销/管理删除） → Empty` | `change_note` 是 `(hard delete + analytics tombstone)`；“注销”（软删账号）已拆给 `DeleteAccount`，`request_notes` 仍保留“注销”。 |
  | `LeaderboardsService.DeleteBoard` / `GroupsService.UpdateGroup` | `change_note` 仍标 `【能力补齐】`（`DeleteBoard`）；`UpdateGroup` `change_note` 为 `【能力补齐】吸收 UpdateGroupPrefs，并开放 optional name 更新（源 proto 未提供改组名入口）` | Q-03（`:1237`）拍板 B：“**不引入超出源 265 的新能力；更正备注**…保留并去掉【能力补齐】误标”。正文却仍未去掉 `DeleteBoard` 的 `【能力补齐】`，且给 `UpdateGroup` 保留了源 265 中根本不存在的“修改组名”新能力（`sources` 只有 `server.Groups.UpdateGroupPrefs`）。 |
  | `RuntimeVariablesService.PublishRuntimeVariableSet` | §4.2 Markdown 表（`:540`）该行的“请求与语义要点”单元格在 `（含新 revision/e` 处戛然而止 | JSON 中该字段完整（`含新 revision/etag`），说明 Markdown 表与 JSON 并不同步生成。 |

  （注：用支持 `\|` 转义的 GFM 表格切分重新核对 §4.2 全部 183 行后，目标 RPC 名、HTTP method+path、`policy_compact`、`sources` 与 JSON 全部一致；不一致的正是上述 2 个被截断的 `request_notes` 单元格，外加 JSON 内部 `request_notes` 与 `change_note` 的自相矛盾。）
- **触发场景**：实施阶段 3 由不同子分支/开发者认领 handler 和 Request message 时，有人看 `change_note`、有人看 `request_notes`（附录 A 指定它是字段提示来源），在 `UpdateProject` 加回 `redirect_allowlist`、在 `UpdateMembership` 加回 `status`、在 `VerifyToken` 把 `token` 设为可选，把 8 项拆回安全收益改回去。
- **最小修复建议**：`request_notes` 不允许人工自由填写，由结构化的请求模型 spec 生成或做 CI 禁词断言（例如拆回保留侧 `request_notes` 禁止出现已拆出 RPC 名及 `delivery_id`、`redirect_allowlist`、`oauth_link`、`user_id`）；`UpdateGroup` 去掉源中不存在的 `name` 字段或补充正式拍板；修复 Markdown 表 2 处截断并从同一数据源脚本生成 Markdown 与 JSON。

---

### H-02 实测 `grpcapi/openapi.Build` 在 183 RPC 上产生 15 个缺少必填路径参数的非法 OAS operation，query 参数文档与网关运行时行为脱节；F-10 规格与预算未覆盖这些缺口

- **严重度**：High（F-10 落地后输出的“唯一权威 `openapi.json`”仍有不符合 OAS 3.0.3 规范的 operation 和误导性 query schema，导致 SDK/Agent 工具生成失败或运行时报 400）
- **证据级别**：【实测复现】+【源码实证】
- **终稿主张**：
  - §1 #17（`:101`）与 §6.1.1（`:1027`）：`protoc-gen-openapiv2` 的 `.swagger.json` 对 `oneof` 生成 0 个 `oneOf`，必须走 F-10 修复 `grpcapi/openapi` 输出 OAS 3.0.3 单管线（§6.2.1）。
  - F-10（`:160`、`:189-197`）：预估 `150~300` 行补齐 8 项缺口（`SecurityScheme` Name/In、`BuildOptions`/`UseProtoNames`/`Int64AsString`/排除 synthetic optional 的 `oneOf`+`Discriminator`+`XRequirements.GroupIndex`、`SecurityMapper`），Torchwood 传 `UseProtoNames:true` 即与网关 snake_case 严格对齐。
- **反证**：
  1. **包确实存在且已输出 `OpenAPI: "3.0.3"`**，但在我们的 24 个草稿服务（183 RPC、真实 `google.api.http` path/body、真实 `method_spec_text` 转出的 `policy.Set`）上跑真实 `surface.Build` + `openapi.Build`（程序 `gwtest/openapicheck/main.go`，日志 `logs/openapicheck.log`）输出：
     ```
     policy.Build (withexp, nil vocab): err=<nil> ops=183
     surface.Build err=<nil>
     openapi.Build: doc.OpenAPI=3.0.3 paths=126 operations=183 (surf ops=183) verbPaths=28 oneOf=0 discriminator=0
     OpenAPI operations MISSING required path parameters (15):
       MISSING-PARAM: post /v1/webhooks/{webhook_id}:rotate-secret missing=[webhook_id]
       MISSING-PARAM: post /v1/leaderboards/boards/{board_id}/settlements/{period}:rerun missing=[period]
       ...（共 15 个，含 {factor_id}:verify、{order_id}:fulfill、{order_id}:refund、{function_id}:execute 等）
     ```
     根因：`openapi/openapi.go:453-461` 的 `pathVars` 只把**整段**满足 `strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}")` 的段当路径变量。于是 `{period}:void`、`{function_id}:execute` 这类“参数+verb 同段”的路径变量被完全漏掉。OAS 3.0.3 Specification（Path Templating）要求路径模板中每个 `{name}` 都必须在 operation `parameters` 中有对应的 `in: "path"` 且 `required: true` 参数，缺一个即 Schema 校验不通过。F-10 列出的 8 项缺口**没有包含 `pathVars` 修复**。
  2. **`Schema` struct 连 `Required` 字段都没有**：`openapi.go:113-124` 的 `Schema` 只有 `Ref/Type/Format/Description/Items/Properties/AdditionalProperties/Enum/Nullable/Deprecated`。而 F-10 规格只提了 `oneOf`/`Discriminator` 和 `XRequirements.GroupIndex`，§6.2.1（`:1063`）却承诺生成“`oneOf` + 必要 `required` 判别字段约束”——`required` 字段本身的模型改造在 F-10 规格与预算里双双漏项。
  3. **`queryParams` 描述与真实网关解析不符（实测网关 400 / 静默丢值）**：`openapi.go:508-518` 对 message/map 字段一律生成 `schema: {type: "string"}`，描述写 `"nested filter, dot-separated (e.g. filter.sub)"` 或 `"map filter (grpc-gateway query params)"`。用真实生成的 `.pb.gw.go` handler 挂 `ServeMux` 发 `httptest` 请求（`logs/gwtest_run.log`、`logs/query_flat.log`）实测：
     - `?prefs.foo=bar&prefs.num=3`（按文档“点分隔”传 `google.protobuf.Struct`）→ **HTTP 200，但 `prefs` 解析为 `{}`**（所有键值被静默丢弃，`PopulateQueryParameters` 把 `prefs.foo` 当嵌套路径进入 Struct 但不接受 map key 下钻）；
     - `?prefs={"foo":"bar"}`（JSON 字符串作为值）→ 正确得到 `{"prefs":{"foo":"bar"}}`；
     - `?labels.admin=true`（按文档“点分隔”传 `map<string,bool>`）→ **HTTP 400** `invalid path: "labels" is not a message`；
     - `?labels={"admin":true}` 或 `?labels=admin:true` → **HTTP 400** `more than one value provided for key ...`；唯一成功格式是同一参数名重复传两个值 `?labels=admin&labels=true`（`query.go:186-201` `populateMapField` 强制 `len(values)==2`）；
     - `?filter={"attribute":"email"}` → **HTTP 400** `parsing field "filter": unsupported message type: "torchwood.api.v1.Filter"`（`query.go:374`）；
     - `?filter.children.attribute=x&filter.children.op=FILTER_OP_EQUAL`（§6.2.3 新扁平 `Filter` 的递归 `children`）→ **HTTP 400** `invalid path: "children" is not a message`（`query.go:144` 禁止跨 repeated 下钻）。
  4. **`body` 规则未定义 + 非 GET `body==""` 丢参数**：JSON 条目只有 `http_method` 和 `http_path`，**没有 `body` 字段**（也没有 `additional_bindings`）。而 `openapi.go:231-246` 逻辑是：`body=="*"` 用完整 `messageSchema(op.Input)`（包含已在 path 中绑定的字段，未剔除）；`body` 非空非 `*` 用 `fieldPathSchema`；其余仅当 `verb` 为 GET/DELETE 时才生成 query 参数——即若实施者漏写某个 POST/PUT/PATCH 的 `body`，OpenAPI 里该 operation 既无 `requestBody` 也无任何 query 参数。若全按 POST `body:"*"` 写，F-13 虽能过 `body:"*"` 护栏，但对 `ListDocuments` 这类需要 POST body 承载复杂查询的接口语义不匹配（见 H-03）。
  5. **int64 schema 默认与 protojson 线格式不符**：`openapi.go:373-378` 对 `Int64Kind` 和 `Uint64Kind` 都输出 `type: "integer", format: "int64"`（protojson 规范中 64 位整数字段在 JSON 里是十进制字符串）；F-10 的 `Int64AsString` 默认 false，Torchwood 需显式传 true（这点终稿传参写对了），但 `uint64` 在 F-10 文字中未提（`openapi.go:377` 把 `Uint64` 也放进了同一分支）。`queryItemSchema`（`openapi.go:528`）query 中的 int64 同样输出 `type: integer`，query string 里传数字没问题，但若 TS `types_gen.ts` 统一把 int64 类型生成成 `string`（F-13 承诺 `int64`→`string`），query 参数类型定义与 TS 属性类型一个是 `number` 一个是 `string`，TS 传参类型会对不上。
  6. **protojson `oneof` 的 `discriminator` 表达问题**：protojson 的 `oneof` 编码是单键对象（如 `{"password": {...}}`），对象里**没有**一个值为字符串分支名的判别字段。OpenAPI 3.0 的 `discriminator` 要求 `propertyName` 指向对象内一个值为字符串（schema 名/映射键）的属性。F-10 写“`oneOf` + `Discriminator`”而不加说明，容易误导实现给 protojson `oneof` 加上不存在的 `propertyName`（非法或不可校验）；正确表达是 `oneOf` 各子 schema 带 `required: [branch_key]`（且 `additionalProperties`/`not` 互斥约束）加可选 mapping 而不强设 `discriminator`。
- **触发场景**：F-10 按现有 8 项清单实现并交付后，CI 若只断言“有 `oneOf`”而不跑严格 OAS 3.0.3 validator（如 Redocly/kin-openapi 校验 `required` path param 规则），`openapi.json` 带 15 处规范违例入库；LLM/TS 客户端按 `queryParams` 文档发请求遭遇静默丢过滤条件或 400。
- **最小修复建议**：F-10 必补项加入：① `pathVars` 用正则 `\{([^}]+)\}` 扫描整串 path（含 `{x}:verb`），并加 CI 断言“每个 `{var}` 在 path parameters 中出现且仅一次且 `required:true`”；② `Schema` 增 `Required []string`（并列出 message 字段 required 规则）；③ 按上面实测的网关 `PopulateQueryParameters` 真实行为重写 `queryParams` 或声明 `style/explode`，嵌套 `Filter.children`/map 不得写成 `type:string` 点分隔；④ 明确 protojson oneof 用 `oneOf + required` 而非伪 `discriminator`；⑤ JSON 显式声明每 RPC `body` 并在 OpenAPI 中从 body schema 排除 path 字段；⑥ F-10 预算上调并配 OAS 规范校验器测试。

---

### H-03 源 5 个 RPC 的 `additional_bindings`（含 `POST .../documents:list` `body:"query"`）被 JSON 模型丢掉；递归 `Filter` 无法在 GET query 表达，而 F-13 又拒绝 `body:"*"` 之外的映射

- **严重度**：High（复杂文档查询/计数 HTTP 入口断裂，TS 生成器护栏与契约字段模型互相卡死）
- **证据级别**：【实测复现】+【源码实证】
- **终稿主张**：
  - §4.2 row 68 `ListDocuments`：目标仅 `GET /v1/databases/{database_id}/collections/{collection_id}/documents`，备注写 `shared.v1.Query / typed filter、分页 + count_only / with_total → ListDocumentsResponse（count_only=true 时只跑 count）`，声称吸收 `ListDocuments` + `CountDocuments`（共 4 个源）。JSON 中该条目只有 `http_method`/`http_path`，无 `additional_bindings` 字段。
  - §6.2.3（`:1089-1123`）：`Filter` 改为带递归 `repeated Filter children = 4` 的扁平 `FilterOp` 模型，同时 `Query` 收敛只留 `Filter filter`，`ListUsers` 切到 typed `Filter`。
  - F-13 护栏（§3.2 `:206`）：遇到“`body: "*"` 之外的复杂映射”**显式报错拒绝生成**。
- **反证**：
  1. **源 `additional_bindings` 实锤**：我们从新跑的 `buf build` 镜像与源 proto 核对（`proto/client/v1/databases.proto`、`proto/server/v1/databases.proto`、`proto/server/v1/health.proto`），源共 5 个 RPC 声明了 `additional_bindings`（在提取的 `source_rpcs_extracted.json` 中 `extra_bnd>0` 计数为 5）：
     - client 与 server `DatabasesService.ListDocuments`：主 `GET .../documents` + **`additional_bindings { post: ".../documents:list" body: "query" }`**；
     - client 与 server `DatabasesService.CountDocuments`：主 `GET .../documents:count` + **`additional_bindings { post: ".../documents:count" body: "*" }`**；
     - server `HealthService.Check`：`get: "/v1/health"` + `additional_bindings { get: "/v1/server/health" }`。
     源 `ListDocuments` 专门设计 `POST :list` 且 `body:"query"`，就是为了把复杂的 `shared.v1.Query` 消息放进 HTTP body 传输，而不是硬塞进 GET query。目标 JSON 模型只有一个 `(http_method, http_path)` 槽位，生成脚本无法表达任何 `additional_bindings`；`CountDocuments` 并成 `GET` 的 `count_only=true` 后，客户端想做复杂条件 count 同样失去了 POST body 通道。
  2. **递归 `Filter` 在 GET query 上实测 400**：用 `PopulateQueryParameters` 对 §6.2.3 结构（`filter` 为含 `children` 的 message）实测：单层叶子 `filter.attribute=email&filter.op=FILTER_OP_EQUAL` 能成功，但**一旦用到逻辑组合节点 `children`（AND/OR/NOT）就报错** `invalid path: "children" is not a message`（grpc-gateway `query.go:144` 规定路径中间段不能是 `Repeated` 字段）；把整个 `filter` JSON 字符串作为单个 query 值传入则报 `unsupported message type`（`query.go:374`，只支持部分 WKT 如 Timestamp/Struct）。因此只要查询带嵌套 AND/OR/NOT，HTTP `GET .../documents` 就无法把过滤条件传给后端。
  3. **与 F-13 护栏死锁**：如果把文档查询改为 `POST .../documents` 配非 `*` 的 `body`（例如 `body: "query"` 或 `body: "filter"`）或 `additional_bindings` 的 `body:"query"`，F-13 现规格直接“显式报错拒绝生成”；TS `Transport` 接口（`:1047` `query?` 字段）也没有定义嵌套 `Filter` 在 query 上的编码规则。
- **触发场景**：Web/TS 客户端对文档集合做组合条件查询（例如 `(status='paid' AND amount>100) OR priority='urgent'`），映射到扁平 `Filter` 的 `OR`/`AND` 根节点带 `children`；客户端只能发 `GET .../documents` 并把 `filter` 放 query，网关 400 拒绝或解析不出 `children`。
- **最小修复建议**：在契约中正式给复杂过滤查询一条 HTTP POST body 路径（例如为 `ListDocuments` 明确设置 `POST .../documents:search` 且 `body:"*"`，或将主方法改为 POST 并保留 GET 简化分页 `additional_bindings`），JSON 增加 `body` 与 `additional_bindings` 字段；F-13 明确支持“`body:"*"` 或简单标量 `body`”的准确边界（避免一刀切拒绝所有非 `*`，或者契约统一不用非 `*` `body`）；OpenAPI 与 TS 查询序列化器同步支持。

---

### H-04 多个合并 RPC 的源业务参数/语义在契约中丢失或字段名错位（`GetMySubscription`、`GetRuntimeVar`、`ListDefAssets`、`SubmitScore`、`SetFunctionScopes` 等）

- **严重度**：High（违反“业务全保留”硬约束；部分字段名在源 Request 中根本不存在，实施者照 `request_notes` 建 message 会编译过但行为错）
- **证据级别**：【源码实证】（源 request 字段列表来自真实 proto 反射 dump `tw_proto_dump.json` 与 `source_image.binpb`；用例逻辑核对 `internal/app`）
- **反证**（逐条给出源字段、源码位置与目标字段对照）：
  1. **`SubscriptionsService.GetSubscription`（row 157）丢失 `plan_code` 查询方式与 `Plan` 信息**：
     - 源 `client.SubscriptionsService.GetMySubscription`：HTTP `GET /v1/subscriptions/me`，入参字段只有 **`plan_code:string`**（无 `subscription_id`）。
     - app 实现 `internal/app/subscriptions/lifecycle.go:13`：`func (s *Subscriptions) GetMySubscription(ctx context.Context, planCode string) (*domainsubs.Subscription, *domainsubs.Plan, error)`；gRPC handler `internal/api/clientgrpc/subscriptions.go:69-75,125` 把返回的 `plan.Code` 写入 `out.PlanCode`，返回模型含套餐信息。
     - 目标：`GET /v1/subscriptions/{subscription_id}`，`request_notes` 只写 `{subscription_id} → Subscription（本人可查自己，管理可查任意）`。合并后调用者**必须先知道 `subscription_id` UUID** 才能查订阅，原本“按套餐 `plan_code` 查我当前订阅（返回 Plan 信息）”的客户端高频入口消失（例如用户点“查看当前套餐”时手里只有套餐 code 而没有订阅 ID）。
  2. **`RuntimeVariablesService.GetRuntimeVariableSet`（row 128）4 合一丢失 `key` 单变量读取与分页**：
     - 4 个源请求字段实测：`GetVarSet{var_set_id}`、`ListRuntimeVars{var_set_id, page_size, page_token}`、`GetRuntimeVar{var_set_id, key}`、`GetRuntimeVarVersion{var_set_id, revision:int64}`。
     - 目标只有一个 `GET .../{runtime_variable_set_id}`，`request_notes` 为 `{runtime_variable_set_id, optional revision} → RuntimeVariableSet（内联 variables 快照）`：**没有 `key` 字段**（源 `GetRuntimeVar` 按 key 取单个变量的能力没了，`internal/app/server/runtimevars.go:432` 的 `GetRuntimeVar(ctx, projectID, varSetID, key)` 对应请求无处安放），**没有 `page_size`/`page_token`**（变量很多时快照内联返回是否截断未定义），且响应类型从 `RuntimeVar`/列表/集合统一压成 `RuntimeVariableSet`。
  3. **`AssetsService.ListAssets`（row 139）`def_id` 变 `def_code` 且无映射说明**：源 `ListDefAssets`（`proto/server/v1/assets.proto` `get: /v1/server/assets/defs/{def_id}/holders`）请求字段是 **`def_id:string`**，目标备注却写 `{owner_id?, def_code?, 分页}`。`def_id`（UUID/ID）与 `def_code`（业务编码）是不同标识符；同时源 `ListDefAssets` 的 `sort_order` 未提。类似地 `ListAssetLedger`（row 140）源 `ListUserLedger` 有 `ascending:bool` 字段，目标备注只写 `{owner_id?, def_code?, 分页}` 漏了排序方向。
  4. **`LeaderboardsService.SubmitScore`（row 117）把源 `value` 写成不存在的 `score` 字段并漏 `period`**：源 client/server `SubmitLeaderboardScore` 入参都是 `board_id:string, value:int64, tiebreak_value:int64?, period:string, request_id:string`（无 `score` 字段，`period` 非 optional）。目标 `request_notes` 写 `{board_id, score, subject_id?（缺省/"me"=本人…）}`——字段名 `value`→`score` 未在任何更名清单中声明，`tiebreak_value`/`period`/`request_id` 在备注中消失（`§6.1.3` 一次性 codemod 示例只列了 `id→document_id`、Board 方法名、`runtimeVars→runtimeVariables`，没列 `value→score`）。
  5. **`FunctionsService.UpdateFunction`（row 93）把 `declared_scopes` 写成 `optional scopes`，PUT 全量替换语义混入 PATCH**：
     - 源 `SetFunctionScopes` 请求字段名是 **`declared_scopes:string[]`**，HTTP 是 `PUT /v1/server/functions/{function_id}/scopes`；`internal/app/functions/management.go:281-296` 注释为“全量替换函数 `declared_scopes`（P0 执行身份…）”，`invocations.go:666` 用 `fn.DeclaredScopes` 作为函数执行身份权限。它是**函数运行身份权限**，不是普通配置 `scopes`。
     - 目标 `UpdateFunction`（PATCH，`body` 通常 `*`）备注写 `optional 更新字段 + optional scopes（吸收 SetFunctionScopes）`。名字错成 `scopes`，且未说明 presence 规则（未传 = 不动，`[]` = 清空）——在 PATCH 中若误用普通 slice 判空或 TS 默认发 `scopes: []`（若 message 里 `optional repeated` 设计不当），会把函数执行 `declared_scopes` 清空导致函数运行时权限故障。
  6. **`UsersService.DeleteSessions`（row 22）极性改名未入映射表**：源 client `DeleteSessions` 字段是 `keep_current:bool`（保留当前会话），目标备注改为 `except_current?: bool`（`except_current` 取反命名）。`§6.1.3` codemod 若只按字段名机械替换漏掉 `keep_current`→`except_current`，或后端把 `except_current` 当成 `keep_current` 直接透传，会造成“想保留当前会话结果注销了当前会话”或相反。
  7. **`AdminsService.GetAdmin`（row 32）从“只查本人”映射到 `{id}` 路径**：
     - `sources` 只有 `console.AdminsService.GetCurrentAdmin`（源 HTTP `GET /v1/console/admins/me`，源 Request 为空消息），目标路径却是 `GET /v1/console/admins/{id}`，备注写 `id（新声明目标字段，支持 "me"…）`——既没有说明非 `"me"` 的 `id` 对应哪个源用例（源里并没有 `GetAdminByID`），也没说明是否允许按 ID 查别的管理员。
  8. **参数命名风格在同一资源族内分裂**：`GroupsService.UpdateGroup` 路径是 `PATCH /v1/groups/{id}` 而 `request_notes` 写 `{group_id, optional name, optional prefs}`（`{id}` vs `group_id`）；`ProjectsService` CRUD 用 `{id}` 但 `CreateInviteCode`/`UpdateOAuthRedirectAllowlist` 等子资源用 `{project_id}`；`StorageService` 桶 CRUD 用 `{id}` 但文件接口用 `{bucket_id}`；`DatabasesService` 库 CRUD 用 `{id}` 但集合接口用 `{database_id}`。同一实体 ID 在不同接口路径里参数名不同，增加 `FieldID`/path 参数绑定与 SDK 路径参数类型生成的出错面。
- **最小修复建议**：在 JSON 为每个多源合并 RPC 增加机器可校验的 `source_field_map`（源 RPC 全名 → `{source_field: target_path_or_omit_reason}`），CI 断言每个源必填字段都有目标承接字段或显式拍板豁免；修正 `GetSubscription`（至少保留 `plan_code` oneof 分支与 `Plan` 信息返回）与 `GetRuntimeVariableSet`（补 `key` 或拆回单变量读）；修正 `def_code`→`def_id`（或显式定义 code 转换用例）、`score`→`value`、`scopes`→`declared_scopes` 并写明清空 presence 语义；统一同一资源的路径参数名。

---

### H-05 OAuth 发起位置在 `StartChallenge` JSON 分支与 Q-10 裸 HTTP 302 路由之间自相矛盾；JSON fetch 发起会丢 `SameSite=Lax` nonce cookie 导致回调 CSRF 校验必失败

- **严重度**：High（OAuth 登录/绑定流程按 JSON `StartChallenge` 分支实现后，跨源浏览器前端无法完成登录回调）
- **证据级别**：【源码实证】+【逻辑推演】（基于浏览器 Cookie SameSite 处理规则与现有 OAuth 实现源码）
- **终稿主张**：
  - JSON row 2 `CreateSession.change_note`：“OAuth 跳转发起移至 `StartChallenge`”；row 6 `StartChallenge` 的 `request_notes` 与 §4.4.1（`:699-700`）均把 `oauth_authorize`、`oauth_link_authorize` 作为 `POST /v1/auth/challenges` 的分支，返回 JSON `StartChallengeResponse.redirect_url`。
  - 但同一文档 Q-10（`:1241`）拍板推荐 A：“**OAuth 授权发起重定向与 provider 回调保持专用裸 HTTP 路由（浏览器 302 跳转无法走 JSON gRPC 响应）**，并纳入 `KindHTTP` 策略登记”。
- **反证**：
  1. **现有实现已因 SameSite=Lax 跨源问题废弃“前端 fetch 发起 OAuth”**：`internal/api/serverhttp/oauth_handler.go:74-80` 注册的裸路由是 `GET /v1/account/oauth2/{provider}/callback` 和 `GET /v1/account/oauth2/{provider}/authorize`。其中 `authorize` 上方注释（`:76-79`）与 `oauth_handler.go:160` 上方注释明确写道：“发起从‘前端跨源 fetch’变为 top-level 导航，nonce cookie 在 API 域第一方上下文落库，回调（同为 top-level 导航）必然携带——任意客户前端域零 CORS 配置”。
  2. **nonce cookie 是 `SameSite=Lax`**：源 gRPC `CreateOAuth2Session` / `CreateOAuth2LinkSession` handler 通过 `setOAuth2NonceCookie`（`internal/api/clientgrpc/account.go:247,342,701-714`）用 `grpc.SetHeader` 发 `set-cookie` metadata，cookie 构造处（`:710`）写死 `SameSite: http.SameSiteLaxMode`。裸 `authorize`（`oauth_handler.go:209-216`）同样写 `SameSite: http.SameSiteLaxMode`。
  3. **失败链**：若前端 SPA 在客户自己的域名下用 `fetch("https://api.../v1/auth/challenges", {method:"POST", credentials:"include", body: JSON {oauth_authorize: ...}})` 调用 `StartChallenge` 的 `oauth_authorize` 分支：响应是跨站 fetch/XHR 响应，`Set-Cookie` 中的 `SameSite=Lax` cookie **会被浏览器拒绝写入**（Lax 仅允许顶层导航 GET 等发送/设置场景，跨站子资源/fetch 不可种 Lax cookie）。随后前端拿 JSON `redirect_url` 做 `window.location.href` 跳转，浏览器带 code/state 回调到 `/v1/account/oauth2/{provider}/callback`（裸回调路径仍是 `/v1/account/...`），回调在 `oauth_handler.go:100-102` 强制读取 `oauthCookiesOf(r, oauthNonceCookiePrefix, "")` 并传给 `HandleOAuth2Callback` 校验——cookie 从未落库，回调校验失败跳 `/?error=oauth_failed`。
  4. **裸路径能力与覆盖不全**：`oauth_handler.go:166-206` 的现有 `h.authorize` 只调用 `h.account.CreateOAuth2Session`（login 流），并不支持 link 流（`CreateOAuth2LinkSession`）；且其裸路径挂在 `/v1/account/oauth2/...`（旧 `/account` 前缀），而 `LinkOAuthIdentity` 走的是新路径 `/v1/auth/oauth2/{provider}/link/token`。Q-10 说“保持专用裸 HTTP 路由（发起与回调）”，JSON 的 15 条裸路由数量里到底包含哪个“发起”路由、路径是什么，JSON 根本没写（见下）。
  5. **裸 HTTP 路由清单没有机器可读契约**：JSON 顶层只有 `"bare_http_route_count_checked": 15` 这个**整数计数**，没有 15 条裸路由的 `[method, path, policy]` 数组（`keys` 实测仅 `['package','proto_dir','service_count','rpc_count','bare_http_route_count_checked','source_rpc_count','notes','services']`）。附录 A 只讲 `services`/`rpcs`，因此 F-03 要求的 `KindHTTP` 裸路由策略闭环、§4.3.5 要求的“15 条裸路由绑定精确 policy”在机器契约 JSON 里是无米之炊。同理 §6.3.2 新增的 3 条裸路由（`POST /v1/projects/{id}:export`、`:import`、`:repair-schema`）也不在 JSON 中，终稿宣称的“183+15=198 路由验证”未覆盖这 3 条新裸路由。
- **最小修复建议**：统一以 Q-10 为准：OAuth login 与 link 的**发起**都走专用裸 HTTP `GET` 302 顶层导航端点（login 发起复用/迁移 `/v1/auth/oauth2/{provider}/authorize` 或明确保留 `/v1/account/...` 路径并文档化；补齐 link 发起裸 302 端点），并从 `StartChallenge.purpose` 中删掉 `oauth_authorize` 和 `oauth_link_authorize`（这样 `StartChallenge` 也减少一个需登录分支和一个裸跳转分支）；若坚持保留 `StartChallenge` JSON 返回 `redirect_url`，则必须显式设计跨域 cookie 策略（如 `SameSite=None; Secure` + 严格 `Origin` 校验/CSRF 评估）并给出浏览器集成测试。JSON 增加 `bare_http_routes` 完整数组（含 15 条现有 + 3 条新 CLI 流式端点的 method/path/policy/超时豁免标记）。

---

### H-06 框架下沉规格内部遗漏与 `KindHTTP` 裁剪语义漏洞：F-01 漏 `MethodSpec` IR 字段与 `build.go` 合并；`FilterDocument` 按 `scope_prefix` 字符串裁剪不能实现“只返回调用方有权接口”

- **严重度**：High（F-01 按规格文字实现会导致 `metadata` 到不了 `Operation.Metadata`；`/.well-known` 第 2 层越权接口不会被隐藏反而误导 Agent）
- **证据级别**：【源码实证】
- **反证与依据**：
  1. **F-01 链路断点**：§3.2 line 176 写的链路是“`protopolicy` 构建时拷贝 `Metadata` → `policy.Operation` 增加 `Metadata` → `ManifestOperation`…”。但 `protopolicy.Method()` 返回的 `policy.MethodSpec`（`policy/provider.go:21-28`）没有 `Metadata` 字段；且真正给 `policy.Operation` 赋值的是 `policy/build.go` 的 `buildOperation`（当前 `:332-348` `metadata` 只由 `presetName` 生成，完全没读 `ms`）。规格没写 `policy.MethodSpec.Metadata` 和 `build.go` 对 `ms.Metadata` 的拷贝/与 preset metadata 合并规则，实施者只改 `protopolicy` 会发现 `MethodSpec` 结构体没字段；只改到 `MethodSpec` 而不改 `build.go` 则 `Operation.Metadata` 永远为空。这直接影响 B-02 的 `branchDecider` 和 §4.3.3 的 `metadata: {"audit": "always"}` 审计开关（`:665`）。
  2. **第 2 层按需裁剪承诺越权隐藏，参数设计却是字符串前缀**：§6.2.2（`:1079`）承诺 `GET /.well-known/torchwood/openapi.json?tags=Databases,Documents&scope_prefix=databases:` “只返回调用方 API Key scope 有权访问的接口（`anonymous` 公开接口对所有凭证开放；**无权限接口默认隐藏**）”。但：
     - `scope_prefix=databases:` 只是**请求方传入的字符串前缀**——字符串前缀无法区分调用者持有的是 `databases:read` 还是 `databases:write`；若调用者只有 `databases:read` 而请求 `scope_prefix=databases:`，`databases:write` 的操作（策略是 `scope(databases:write)`）若仅按 scope 字符串前缀匹配会被一并返回，违背“无权限接口默认隐藏”。
     - 目标 `policy` 是任意 DNF 组合（如 `principal_kind(user) OR admin_role(...) OR scope(...)`，还有 `permission`、`forbid`、`StartChallenge` 的私有 `branchPolicies`）。`FilterDocument`（F-11）是纯 OpenAPI 文档深拷贝+`$ref` 剪枝投影，本身不持有 `Decider`/`Principal` 求值上下文；要实现“只返回调用者有权访问的 operation”，必须服务端在调用 `FilterDocument` 前先用当前请求认证出的 `Principal` 对每个 `Operation` 跑授权判定（或保守按凭证类型+scope 子集判断，并对混合 `user` lane 接口定义明确策略），而不是 `scope_prefix` 字符串比较。F-11 的 `FilterDocument` 提案描述（`:161` `深拷贝 + $ref 可达闭包剪枝`）完全不包含逐 operation 鉴权过滤 SPI。
- **最小修复建议**：F-01 正文补全 `policy.MethodSpec.Metadata` 与 `policy/build.go` 合并逻辑（及 `Metadata` 保留键冲突规则）；`FilterDocument` 的 `Keep` 谓词文档化明确接收 `(op Operation) bool` 并由 Torchwood 服务端闭包基于已认证的 `Principal` + 保守权限判定构造（或把“无权限接口默认隐藏”降级表述为“按调用方显式请求的 tag/scope 维度过滤，不代表授权过滤”，避免安全语义误导）。

---

## Medium

### M-01 `FilterOp` CEL 经真实 `protovalidate` 实测：未定义枚举 `op=150` 被当作 `NOT` 放行，`IS_NULL` 带值通过，叶子可零 `values`，300 层递归不限深；枚举示意与源 23 算子未闭合

- **严重度**：Medium（schema 校验形同虚设的部分形状可被绕过，服务端 SQL 编译器遇到未知 op 或深树易出错；枚举编号未定稿）
- **证据级别**：【实测复现】
- **终稿主张**：§6.2.3（`:1089-1124`）给出可直接使用的 `Filter` proto（含 `buf.validate.field.enum = {not_in: [0]}` 与 `buf.validate.message.cel`），并称“写 proto 后用 `buf build` 与 protovalidate 测试编译验证通过才允许合入”（`:1123`），以及“所有源 `Filter` 已有查询算子一个不少地映射进 `FilterOp` 枚举”（`:1124`）；§6.2.1（`:1065`）称递归 `Filter`“超出深度（限深 4）由服务端返回明确 `InvalidArgument`”。
- **反证**：把该片段原样写入 Temp proto 用 `protoc` + BSR `protovalidate`（torchwood `buf.lock` 锁定的 `511051f7f437...`）编译通过（`rc=0`），再用 `gowork` 中真实的 `buf.build/go/protovalidate` 调 `protovalidate.New().Validate()`（`logs/celtest.log` 及补充输出）：
  ```
  valid leaf                                               -> err=<nil>
  IS_NULL with attribute and non-empty values              -> err=<nil>
  EQUAL leaf with zero values                              -> err=<nil>
  undefined enum op=150 treated as NOT branch              -> err=<nil>
  undefined enum op=150 with attribute (rejected?)         -> err=validation error: ...
  UNSPECIFIED op=0                                         -> err=... must not be in list [0]
  leaf missing attribute                                   -> err=validation error: ...
  depth-300 nested NOT                                     -> err=<nil>
  ```
  - 原因：`enum` 规则只写了 `not_in: [0]` 而**没写 `defined_only: true`**，proto3 开放枚举允许 `150` 过 enum 校验；CEL 逻辑 `(this.op >= 1 && this.op < 100) ? ... : (this.attribute == '' && this.values.size() == 0 && (... ? ... : this.children.size() == 1))` 的 else 分支把**一切 `op >= 100` 且非 100/101 的整数**都当成 `NOT` 处理（150、200、9999 都一样）。
  - `IS_NULL` 带 `values` 和 `EQUAL` 零 `values` 在 CEL 里都未限制（文档括号里承认 `IS_NULL` 校验“可作为一条补充 CEL 规则加上”即尚未加，但把它放在号称可粘贴定稿的代码块外）。后续按 `FilterOp` switch 的 SQL 编译器收到 `op=150` 或 `EQUAL` 无 value 会落入 default 报错（500）或生成非法 SQL。
  - 递归 `Filter` 没有深度 CEL/校验规则，300 层 `NOT` 嵌套轻松通过验证——§6.2.1 说的“超出深度由服务端返回 `InvalidArgument`”没有对应的契约/拦截器规格落点（只说了工具 Schema 限深 4 是 LLM 侧 JSON Schema，不等于服务端 proto 校验）。
  - 源 `Filter` 真实 23 臂（反射自 `torchwood.shared.v1.Filter`）：`eq, ne, lt, lte, gt, gte, in, contains, starts_with, ends_with, search, and, or, between, is_null, is_not_null, not_between, not_contains, not_starts_with, not_ends_with, not_search, contains_any, contains_all`（23 个）。而示意 `FilterOp` 只有 15 个叶子值（缺 `not_between`、`not_contains`、`not_starts_with`、`not_ends_with`、`not_search` 这 5 个源负向算子的同名枚举，虽然逻辑上可用 `NOT` 包一层表达，但与“一个不少映射进 `FilterOp` 枚举”的字面承诺不符），且逻辑算子编号硬编码为 100/101/102，注释却说“编满叶子枚举（全部保持 `< 100`）”——23 个叶子编不满 100 余量没问题，但若把源 `and`/`or` 也算进“23 个源算子”去凑“23 个 `<100` 叶子”就会与 `AND=100` 语义重复。终稿并未给出真正钉死编号的 23 行对照表，属于“终稿里留着待填表”。
- **最小修复建议**：`enum` 规则加 `defined_only: true`（并考虑 `in` 白名单）；CEL 改为显式枚举叶子算子范围（或直接列合法 op 集合）并校验各类算子的 `values.size()` 下限/上限与 `IS_NULL` 零值约束；服务端拦截器增加 AST 最大深度（如 ≤16）与最大节点数检查并写进 §6.2.3 实施清单；在终稿给出唯一一份 23 源算子 → `FilterOp` 数值编号对照表。

---

### M-02 路径参数名在 CRUD 与子资源间混用导致 `project` 守卫规则漏检；`policy_tree.go`“整文件退役”指令误伤仍被引用的符号且漏删 `AssertSemantic` 真身

- **严重度**：Medium（按字面规则配置 `project` 断言会漏掉项目 CRUD 上的 `id`；按 §4.3.1 删文件会编译失败或残留旧断言）
- **证据级别**：【源码实证】
- **反证**：
  - **项目 ID 参数名混用与 §4.3.1 字面规则冲突**：§4.3.1（`:648`）写 `TenantContext`/`project` RequirementKind 规则：“若请求含 `project_id`/`project_id` 路径参数，必须与 Principal 绑定项目或 `TenantContext` 一致”。但 JSON 里 `ProjectsService` 自己的 `GetProject`/`UpdateProject`/`DeleteProject`（rows 38,39,41）路径是 `/v1/projects/{id}`（参数名 **`id`**，源 `GetProjectRequest` 字段也确实是 `id`），只有 `UpdateOAuthRedirectAllowlist`/`CreateInviteCode`/`ListInviteCodes`/`DeleteInviteCode`（rows 40,42,43,44）用 `{project_id}`。字面按 `project_id` 名匹配路径参数的守卫在这 3 个项目 CRUD 上取不到 `project_id`，漏掉项目归属校验；而 `{id}` 在用户接口（`GetUser/UpdateUser/DeleteUser`）里又是**用户 ID 不是项目 ID**，不能简单把全局 `id` 都当项目 ID 校验。
  - **“整文件退役”文件清单与代码事实不符**：
    - §4.3.1（`:646`）写“`internal/domain/auth/policy_tree.go` `View()`/`ClassifyTier`/`AssertSemantic`…整文件退役”。实测 `AssertSemantic` 函数体在 **`internal/domain/auth/policy.go:328`**（内部调用 `View(op)` 和含旧硬编码包名 `/torchwood.client.v1...` 的 `clientPublicMethodWhitelist`），不在 `policy_tree.go`。
    - 同时 `policy_tree.go:67` 定义了 `InstanceExtractorFields = []string{"database_id","bucket_id","id"}`、`:72` 定义了 `TargetedRequest`——这两个符号被**要保留的** `internal/domain/auth/registry.go` 引用（`registry.go:85 case TargetedRequest:` 和 `:89 slices.Contains(InstanceExtractorFields...)`，而 `registry.go:33` 的 `PolicyRegistry()` 是我们和终稿都依赖的真实 Registry 构造函数，F-03 `PolicyRegistry` 继续用）。
    - 且 `cmd/server/internal/runtime/provides.go:53` 在生产入口 `buildMethodPolicies()` 里显式调用 `if err := domainauth.AssertSemantic(set); err != nil { return nil, err }`——只删 `policy_tree.go` 文件既让 `registry.go` 编译报错，又删不掉 `policy.go` 里的 `AssertSemantic` 和 `provides.go:53` 的旧断言调用（保留它则新包 `torchwood.api.v1` 过不了 `View` 与 `clientPublicMethodWhitelist`）。
- **最小修复建议**：统一所有路径上同一实体 ID 的参数命名（例如项目 ID 全用 `project_id` 或守卫显式声明每个 RPC 的项目字段路径而非按参数名猜测）；§4.3.1 精确列出：删除 `policy_tree.go` 中 `View`/`ClassifyTier`/`TreeSpec` 等目标，**迁移保留** `InstanceExtractorFields` 和 `TargetedRequest`（移入 `registry.go` 或独立小文件），删除 `policy.go:328` 的 `AssertSemantic` 与旧白名单，删除 `provides.go:53` 调用。

---

### M-03 F-06 `FieldID` 与 F-03/§4.3.5 裸 HTTP 鉴权在 `HandlePath` 下取不到路径参数；15 条裸路由参数名还是 camelCase，易静默回退到 query 参数

- **严重度**：Medium（裸 HTTP 路由接 `authz.HTTPMiddleware` + `FieldID` 后，实例级 `resource` 门提取不到路径中的桶/文件 ID，或退化为读取攻击者可控的 query 参数）
- **证据级别**：【实测复现】+【源码实证】
- **反证**：
  - 我们用真实 `runtime.NewServeMux` + `mux.HandlePath` 测试（程序 `gowork/pathvalcheck/main.go`，日志 `logs/pathvalcheck.log`）：
    ```
    HandlePath callback: pp=map[bucketId:b1 fileId:f1] r.PathValue(bucketId)="" r.PathValue(bucket_id)="" r.PathValue(fileId)=""
    ```
    `mux.HandlePath` 把路径参数放在回调**第三个参数 `map[string]string`** 里，不写 Go 1.22 `r.PathValue`（终稿 §6.3.2 自己在 CLI 端点上也承认了这个坑，但没把它应用到 §4.3.5 与 F-06）。
  - 但 §4.3.5（`:685`）要求 15 条裸路由“在注册处绑定固定 `Operation`…用 `authz.HTTPMiddleware(decider, op, opts)` 包装”：读 `grpcapi/authz/http.go:36-45` 可见 `HTTPMiddleware` 是标准 `func(http.Handler) http.Handler`，构造 `EvalContext{Request: r}` 后直接 `next.ServeHTTP(w, r)`——它的签名里**根本没有 `pathParams` 参数**。如果在 `mux.HandlePath` 外面包一层 `HTTPMiddleware`，它读到的 `*http.Request` 的 `r.PathValue(...)` 恒为 `""`。
  - 再看 F-06 `FieldID`（`policy/scope/resource.go:208-242`）：当前对 `*http.Request` 只查 `v.URL.Query().Get(name)`（`:235`）；F-06 改成“先 path 后 query”，若 path 走 `r.PathValue(name)` 则恒空并**回退查 query**——攻击者若在某个裸路由上能通过 query 传 `?database_id=...` / `?bucket_id=...` 指定实例，资源实例 `resource` 门读到的就不是 URL 路径里那个资源实例。而且现有 15 条裸路由里 9 条 storage 路由的模板参数名是 **camelCase**（`file_handler.go:130-139` 的 `{bucketId}`、`{fileId}`、`{uploadId}`、`{partNumber}`），而 `resource`/`FieldID` 按 proto snake_case 名（`bucket_id`、`file_id`）查键——即使把 `pathParams` map 塞给 `FieldID`，键名 `bucketId` 和 `bucket_id` 对不上照样查不到。
- **最小修复建议**：F-06 `FieldID` 对 HTTP 请求的路径参数提取明确规定读取来源（例如由 Torchwood 在 `HandlePath` 回调**内部**写一个 `http.Handler` 桥接层：先把 `params` 的键从 camelCase 归一为 snake_case 后逐个 `r.SetPathValue(k, v)`，再执行 `HTTPMiddleware` 包装的下游 handler；并把 `resource` kind 对裸路由的 ID 提取器配置为直接从已桥接的 `r.PathValue` 读，禁止 path 匹配失败时静默回退 query）。同时把 15 条裸路由的 path 模板参数名统一为 snake_case（注意这改变的是网关内部 `pathParams` map 的键名而非外部 URL，外部客户端无感）。

---

## Low

### L-01 跨方法访问 `:verb` URL 会被普通 `GET` 路由静默吞掉后缀并以 200 执行（实测）

- **严重度**：Low（终稿 BUG-09 已部分记录 `GET` 吞 `:verb` 现象，本报告补充 183 终稿实测确认仍存在且返回 200 而非 4xx，需在上线前明确行为边界）
- **证据级别**：【实测复现】
- **反证**（真实生成 gateway handler 挂 `ServeMux` `httptest` 实测，`logs/gwtest_run.log` 与 `logs/routecheck.log`；三条输出中的 URL 分别为 `GET /v1/leaderboards/boards/b1/settlements/p1:void` 等）：
  ```
  GET /v1/leaderboards/boards/b1/settlements/p1:void -> HTTP 200 hit=GetSettlement params={"board_id":"b1","period":"p1:void"}
  GET /v1/projects/abc:export                        -> HTTP 200 hit=GetProject params={"id":"abc:export"}
  GET /v1/api-keys/foo:whoami                        -> HTTP 200 hit=GetAPIKey params={"id":"foo:whoami"}
  ```
  另外当只注册了 `GET /v1/projects/{id}` 而未注册 `POST ...:export` 时，`POST /v1/projects/abc:export` 返回 **HTTP 501**（grpc-gateway `ServeHTTP` 的 path-length POST→GET fallback 找不到可降级 GET 后报 `Unimplemented`，见 `mux.go:492-540`），而非直观的 404/405。
- **影响**：同方法路由无冲突（50 次随机顺序 0 失败已复现），但客户端/运维用错 HTTP 方法访问动作端点（例如浏览器或 curl 默认 GET 打开 `.../settlements/2026-01:void` 或 `:export`）不会得到方法不允许错误，而是静默当成 ID/period 查询业务数据。对合法 ID 字符集不含 `:` 的资源来说业务层一般报 NotFound，但 `period`、`runbook`、`version`、`provider` 这类自由字符串参数可能带特殊字符进入查询逻辑。
- **最小修复建议**：在网关或 `ServeMux` 外层增加对已知自定义 verb 后缀在非匹配 method 请求上的显式 405 响应（或 CI 测试明确断言并接受该行为并写进 API 指南）；保证 `:export` 等长耗时操作绝不会被非预期 method 触发。

### L-02 `protoc-gen-grpcapi` 接入 `buf.gen.yaml` 时若漏配 `paths=source_relative` 会生成到嵌套目录导致编译失败；BUG-08 文件路径笔误

- **严重度**：Low（配置细节提醒，终稿 §3.5 未写明 `protoc-gen-grpcapi` 的 `opt`）
- **证据级别**：【实测复现】+【源码实证】
- **反证**：
  - 我们在 Temp 的 `buf.gen.yaml` 中让 `protoc-gen-go`、`protoc-gen-go-grpc`、`protoc-gen-grpc-gateway`、`protoc-gen-openapiv2` 都用 `opt: paths=source_relative`，唯独给 `protoc-gen-grpcapi` 省略 `opt`（对应 §3.5 `:265` 只说“在 `buf.gen.yaml` 接入本地 `go run .../cmd/protoc-gen-grpcapi`”未提 `opt`）时，`buf generate` 虽退出 0，但生成了嵌套路径 `gen/github.com/torchwoodcloud/torchwood/genproto/api/v1/*_grpcapi.pb.go`；在 `gen` 目录跑 `go build ./...` 报 `undefined: APIKeysServiceServer` 等 24 个错误（文件脱离 `api/v1` 包）。补上 `opt: paths=source_relative` 后，`go build ./...` **rc=0 全通过**。
  - BUG-08 表格（`:122`）把 `ParseScopeToken` 位置标为“`pkg/query` / `policy/scope` 的 `ParseScopeToken`”；实际 `ParseScopeToken` 定义在 **`internal/domain/auth/scope_target.go:68`**（BUG-08 描述的缺陷本质成立：`:85-90` 用 `strings.Index(s, ":")` 切分，`databases:read` 会被当成 `head="databases"`、`target="read"` 的实例 token，仅文件路径写错）。
- **最小修复建议**：§3.5 给出完整 `buf.gen.yaml` 片段（显式含 `opt: paths=source_relative`），CI 跑 `mise run generate:proto` 的零漂移 diff 检查；把 BUG-08 位置更正为 `internal/domain/auth/scope_target.go:68`。

---

## 已尝试但未攻破的面（实证成立的终稿主张）

以下主张我们同样用真编译、真运行、真 ServeMux 去证伪，结果**未能攻破、验证成立**，如实记录以免把审查变成单方面凑数：

1. **265 源 RPC 数量与 `sources` 映射计数（未攻破）**：
   - 在仓库直接 `buf build -o <Temp>/source_image.binpb` 后用 Go 解析 `FileDescriptorSet`，`torchwood.client.v1` / `torchwood.server.v1` / `torchwood.console.v1` 三包下 RPC 总数恰为 **265**（非靠旧 JSON 抄数）。
   - JSON 183 个条目共携带 **265 个 `sources` 引用，去重后也是 265 个，与 265 个真实源 RPC 全名集合完全相等**（重复 0、遗漏 0、虚构 0）。24 个 service、`service_count=24`、`rpc_count=183`、各 service `rpc_count` 与实际长度一致；`(service, name)` 无重复；`inherit_default: true` 出现 0 次；顶层 `package` 为 `torchwood.api.v1`。
   - **限定说明**：计数零遗漏不代表语义零丢失（见 H-04、B-01：源虽然挂进某个 `sources` 列表，其关键字段/用例语义可能被剥离或合并错）。
2. **183 项 `prototext.Unmarshal` 与 policy DNF 代数一致性（语法与并集推导基本成立）**：
   - 用真实 `grpcapiv1.MethodSpec` 在 `DiscardUnknown:false` 严格模式下 `prototext.Unmarshal`，**183/183 全部成功**；`method_spec_text` 中没有使用不存在的 `Alternative.anonymous` 字段，也没有 `anonymous` 与 `require`/`any_of` 混用。
   - 用真实 `protopolicy` 转成 `policy.Policy` IR 后，与“该 RPC 所有源 RPC 的有效 `policy` 并集”做精确 DNF 代数比较（`MatchDefault` 归一到 kind 默认、`Require`×`AnyOf` 笛卡尔展开、组内去重、超集吸收去冗）：
     - **176 项与源并集完全等价**；
     - **7 项（全部 RuntimeVariables 写/读管理接口）仅差 `runtime_vars:` → `runtime_variables:` 前缀改名**，其余结构完全一致；
     - 加上这 7 项后 **`realDiffs=0`**（`StartChallenge` 外层 `anonymous:true` 在布尔代数上也等于“5 个匿名源 ∪ 2 个 `user` 源”的并集，因为匿名集合是全集——它的风险不在外层 policy 偏离并集，而在 B-02 所述的 `branchDecider` 启用标记缺失）。
   - 结论：终稿“183 项 `policy` 来自源精确 DNF 并集”的推导过程是真的做对了；它的验证声明失真在 **vocab 造假、缺 `exposure`、缺 `metadata`**，不在 `policy` 树本身。
3. **F-01 `MethodSpec.metadata = 9` 字段号本身无冲突（未攻破）**：
   - 读 `proto/grpcapi/v1/policy.proto:35-50`：`MethodSpec` 已用字段号为 `1(policy), 2(exposure), 3(label), 4(operation_id), 5(idempotent), 6(deprecation), 7(inherit_default), 8(stream_auth)`，文件中没有 `reserved` 字段号或区间声明。**字段号 9 确实空闲**。终稿 F-01 写的“当前最大字段号为 8 `stream_auth`”属实。
4. **proto 骨架生成、codegen 与 Go 编译（补齐字段/exposure 后可过）**：
   - 在 Temp 为全部 24 个 Service 生成 25 个 `.proto`（package `torchwood.api.v1`，每个 RPC 带全部 path 参数对应的 string/源数值类型字段及代表性 `Filter`/`Struct`/`map`/`bytes`/`Timestamp`/`repeated` 字段，`google.api.http` 严格用 JSON 的 method+path，POST/PUT/PATCH 用 `body:"*"`），分别测试原样 `method_spec_text` 与补 `exposure: EXPOSURE_PUBLIC` 两个变体：
     - `buf build` exit=0，`buf lint`（沿用项目 `buf.yaml` 的 `STANDARD` + except 规则）在去掉我们测试模板自带的未使用 `empty.proto` import 后 **exit=0**；
     - `protoc-gen-go`、`protoc-gen-go-grpc@v1.6.0`、`protoc-gen-grpc-gateway@v2.27.4`、`protoc-gen-openapiv2@v2.27.3` 以及从本机 grpcapi 源码真实编译出的 `protoc-gen-grpcapi` **全部生成成功**；配置 `paths=source_relative` 后生成 Go 代码 `go build ./...` **rc=0 全通过**。
   - 负向测试确认 `protoc-gen-grpc-gateway` 的严格性：`body` 指向不存在字段报 `no field "nonexistent_field" found in Req` 并拒绝产出任何文件；path 模板变量若为 message（`{sub}`）或 map（`{tags}`）字段，报 `... is a protobuf message type. Protobuf message types cannot be used as path parameters` 并拒绝产出文件。目标 183 条 path 参数全部对应标量 ID/字符串类参数（如 `{period}`、`{version}` 源为 string/int64），未发现 message 类型 path 参数。
   - 183 个目标 path 参数中有 8 个不在对应源 Request 字段集合里，但**全部是终稿明牌声明的新增/改名**（`GetAdmin`/`ListUserLogs` 的 `id` 备注写了“新声明目标字段”，6 个 RV 接口的 `runtime_variable_set_id` 是 §5.1/§4.3.4 明牌的全称改名，源字段叫 `var_set_id`）。只要实施时按 JSON path 同步建 Request 字段就不会因缺字段编译失败。
5. **ServeMux 同方法路由冲突与 `:whoami` 吞噬（终稿结论成立）**：
   - 用真实 `runtime.NewServeMux()`（`grpc-gateway/v2 v2.29.0`）+ `HandlePath` 注册 **183 条目标路由 + 15 条从源码逐行核对的现有裸 HTTP 路由（共 198 条）**，跑 **50 次随机注册顺序**，每条路由用 3 组不同参数值生成探针 URL 发真实 `httptest` 请求：
     - 结果 `ordersWithFailures=0/50, totalFailedProbeEvents=0`（`logs/routecheck.log`）。
     - 静态检查 183 条路由：完全相同 `(method, path)` 0 组，参数名归一后相同结构的路由也是 0 组。
     - **`GET /v1/api-keys:whoami` 不会被 `GET /v1/api-keys/{id}` 吞噬**：在显式正序、反序以及 50 次随机序下都稳定命中 `APIKeysService.WhoAmI`（`params` 为空，`GetAPIKey` 拿不到它），因为 `api-keys:whoami` 整段是一个字面量+verb 段，路径总段数为 2，而 `{id}` 路由总段数为 3。终稿 §4.1.1 关于 `:whoami` 不被 `{id}` 吞掉的判断成立（§1 #19 早期担心的 `exportSchema` 吞噬是因为它当时挂在 `.../{collection_id}:exportSchema` 同一参数段后，终稿改成 `/schema/export` 后段数不同也确实免疫）。
     - `POST /v1/functions/{function_id}:invoke` 与 `POST .../{function_id}/triggers`、`POST /v1/assets:adjust` 等 verb 路由在两种注册顺序下均正确命中自身。
6. **SPA 静态路由与 Console Cookie Path 不冲突（假设证伪）**：
   - 我们怀疑 `PUT /v1/console/profile` 会被 Console SPA fallback 吞掉或收不到 cookie，核查后证伪：`cmd/server/internal/runtime/grpc_gateway.go:193` 的外层分发只对 `r.URL.Path == "/console"` 或 `strings.HasPrefix(r.URL.Path, "/console/")` 走 `consoleHandler`，`/v1/console/profile` 走 `default` 分支进网关 `mux`，不会返回 `index.html`。
   - Console session access cookie 的 `Path` 是 `"/"`（`internal/api/consolegrpc/cookies.go:40`），浏览器会向 `PUT /v1/console/profile` 正常发送 session cookie；refresh cookie 的 `Path` 是 `"/v1/console/auth"`（`cookies.go:31,41`），而 `ConsoleAuthService` 5 条 RPC 路径全部保留在 `/v1/console/auth/*` 下（`/sign-in`、`/refresh`、`/sign-out`、`/setup-status`、`/sign-up`），refresh cookie Path 安全边界未破坏。
7. **`UseProtoNames:true` 线格式与路径覆盖安全性（部分终稿主张成立）**：
   - 读 `grpcapi/gateway/marshaler.go:38-48` 并用其真实 `gateway.NewMarshaler()` 挂到 `ServeMux` 跑 `httptest`：网关输出确实 `UseProtoNames:true`（snake_case）+ `DiscardUnknown:true`；protojson **入站反序列化同时接受 snake_case proto 字段名和 camelCase `json_name`**（实测 `{"page_size":50}` 与 `{"pageSize":50}` 都正确写入 `page_size:50`；query 参数解析器 `PopulateFieldFromPath` 也是先 `ByName` 再 `ByJSONName`（`query.go:118-121`），`?page_size=20` 与 `?pageSize=20` 都解析成功）。
   - `body:"*"` 下 body 伪造路径字段不会覆盖路径值：实测 `PATCH /v1/users/u123` 携带 body `{"id":"evil-body-id","name":"alice"}`，后端收到的 proto request 中 `id` 是 `"u123"` 而非 `"evil-body-id"`（路径绑定在 body decode 之后覆盖写入）。这排除了“老 SDK 往 body 传 `id` 会覆盖 path 参数造成越权”的担忧（前提是 request message 正确包含 path 字段）。
   - 注意附带风险（已计入 H-02 同类线格式问题而非独立高危）：正因为 `DiscardUnknown:true`，若客户端把字段名拼错或包错外层 key（如多包一层不存在的包装字段），网关返回 **200 但字段被静默丢弃**（实测 `{"data":{"name":"wrapped"}}` 在没有 `data` 顶层字段的 message 上返回 200 且 `name` 为空）。
8. **`protoc-gen-openapiv2` 的 `oneOf` 现状与 `grpcapi/openapi` 包存在性（终稿事实判断成立）**：
   - 我们对 Temp 生成的全部 25 个 `.swagger.json` 搜索 `"oneOf"`，**总出现次数为 0**——终稿 §6.1.1 “`.swagger.json` 对 `oneof` 生成 0 个 `oneOf`”属实。
   - `grpcapi/openapi` 包**确实存在**（`openapi/openapi.go` 576 行），不是从零开始写，且当前 `Build` 输出的 `Document.OpenAPI` 已经是 `"3.0.3"`。终稿把它说成需要增强的现有包是对的；我们对它“现状产出有缺陷”的批评见 H-02（缺陷实测成立，但“已有 OAS 3.0.3 骨架”这一基础判断无误），`surface.Build` 也会拒绝重复 `verb+path`（`surface.go:111-115`），因此 `openapi.Build` 内部 `appendOperation` 在 `surface.Build` 前置下不会因重复 method+path 静默覆盖。
9. **`RequirementDecider.Decide` 支持外层包装器替换 `Operation.Policy`（机制本身可行）**：
   - 读 `grpcapi/authz/decider.go:67-69` 与 `policy/spec.go:255-264`：`Decide` 直接对传入 `req` 中的 `req.Operation.Policy`（`EvalContext.Operation` 是值类型 `policy.Operation`）求值，不反查全局 `Set`。因此本仓写一个 `branchDecider` 包装器、在 `req` 副本上替换 `req.Operation.Policy = 子策略` 后调用内层 `Decide` 在源码机制上可行（问题只在 B-02 的启用条件与 F-01 依赖，不在求值机制）。

---

## 建议处置顺序（最小止损路径）

1. **先修 B-01 与 B-02 的安全/能力语义断点**，并把 `UpdateUserPassword` 的 `sources`/policy/lane 映射、`StartChallenge` 的 `branchDecider` 显式绑定（去掉仅靠 `metadata` 隐式开关或强制 fail-closed 断言）写进契约；同步统一 OAuth 发起通道（H-05）。
2. **重写契约验证器**（B-03）：必须用 `domainauth.PolicyRegistry()` + `domainauth.PolicyVocabulary()` + `protopolicy` + **`policy.Build`** + `surface.Build` 在真实 `FileDescriptorSet` 上跑通；把 `exposure`、`label`、`body`、`metadata`（及 F-01 前置依赖）、`bare_http_routes` 全量写进 JSON，取消一切“按需补/禁止手写”的模糊交叉指令；CI 门禁从 `buf lint + buf build` 升级为真实 `policy.Build` + `buf build`。
3. **清理 JSON `request_notes` 与 §4.2 表（H-01）**，给 51 个合并 RPC 建立机器可读 `source_field_map` 并修复 H-04 具体丢字段项；补 `additional_bindings` 或统一复杂 `Filter` 查询的 POST 入口（H-03）。
4. **修正 F-10/F-11/F-06/F-01 规格与验收测试**（H-02、H-06、M-03）：`openapi` 先加 `pathVars` 含 verb 支持、`Schema.Required`、符合真实网关行为的 query schema，并用 OAS 3.0.3 严格 validator 做门禁后再替换 `.swagger.json`；F-06 `FieldID` 明确 `HandlePath` 的 pathParams 桥接与 camelCase 归一；F-01 补 `policy.MethodSpec` 与 `build.go` 透传。
5. **修补 `FilterOp` CEL 与深度护栏（M-01）**，先钉死 23 源算子 → `FilterOp` 完整编号表再生成 proto。
