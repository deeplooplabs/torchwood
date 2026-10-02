# Torchwood —— fleetly 部署指南（新平台形态，F1.15 dogfooding）

| 状态 | 日期 | 关联 |
|---|---|---|
| 现行（staging 双节点现役） | 2026-10-02 | fleetly ADR-0030/0033（firstBootJobs intake）、ADR-0034（服务名别名）、ADR-0029（受管数据库）、ADR-0012/0013（Task/网络）；割接实录见 fleetly 仓 docs/runbooks/staging-fleetly.md |

本目录是 torchwood 栈的 fleetly（新平台，N0+F1.x）部署形态：六常驻服务
（redis/minio/server/worker/dispatcher/packer）+ 两个部署期作业
（migrate/roles-sig，`x-fleetly-first-boot-jobs` 串行执行）。本文件取代
归档仓 v0.1 形态的 README（`fleetly env set`/`fleetly.job: init` label/
`fleetly.databases` label/`expose` 等旧面均不存在）。

## 1. 形态总览

| 项 | 形态 |
|---|---|
| app 名 | `torchwood`（`fleetly apps create` 显式建；项目 = `torchwood`） |
| 常驻服务 | `redis`（AOF 卷）、`minio`（pgsty/silo SILO）、`server`（9080 HTTP + 9060 gRPC h2c）、`worker`、`dispatcher`（fleetly Tasks/build 客户端）、`packer`（git 源打包） |
| 部署期作业 | `migrate`（golang-migrate，github:// 钉 commit 源）→ `roles-sig`（B15 密钥落库）——**串行**，失败即回滚（ADR-0030；v0.1 的有界等待环不再需要） |
| 数据库 | 受管 pgvector 实例 `torchwood-pg`（db-\<id\> 寻址；连接 URL = Secret `database:torchwood-pg` 完整值——作业与运行态同源） |
| 网络 | 项目网 `default`（服务声明挂靠；受管库自动挂全部活跃项目网）；dispatcher/server 额外跨挂 `taskGroup:dispatcher`（函数 Run 回访面） |
| 密钥 | Project Secret 文件注入（`/run/secrets/<name>`）+ sh -c 包装导出 env（平台无 env-from-secret 插值，ADR-0014） |
| 配置 | **无 config.yaml 挂载**：镜像默认 config + `TORCHWOOD_*` env 覆盖（viper 点号→下划线全键可表达） |
| 入口 | Route 两条：`tw.dev.fleetly.run`（9080 http）+ `tw-grpc.dev.fleetly.run`（9060 h2c）；TLS 平台边缘终结 |

## 2. 从零部署（命令序）

```sh
# 变量：FLEETLY_ADDR/FLEETLY_TOKEN 已配置（staging manager 上 credentials 在位）
P=$(fleetly projects create torchwood --json | jq -r .project.id)
fleetly networks create --project $P default
fleetly volumes create --project $P redis_data
fleetly volumes create --project $P minio_data

# Secret 面（值经 openssl 生成；绝不进仓库/对话/日志）
fleetly secrets put --project $P --value "$(openssl rand -hex 32)" tw-jwt-secret
fleetly secrets put --project $P --value "$(openssl rand -hex 32)" tw-setup-token
fleetly secrets put --project $P --value "$(openssl rand -hex 16)" tw-minio-user
fleetly secrets put --project $P --value "$(openssl rand -hex 24)" tw-minio-password
fleetly secrets put --project $P --value "$(openssl rand -hex 32)" tw-dispatcher-token
fleetly secrets put --project $P --value "$(openssl rand -hex 32)" tw-packer-token
# 机具令牌：角色面（scope 自角色）→ 铸 token
R=$(fleetly roles create torchwood-fn --scope tasks:write --scope builds:write --json | jq -r .role.id)
T=$(fleetly tokens create dispatcher --role $R --json | jq -r .token.secret)
fleetly secrets put --project $P --value "$T" tw-fleetly-token

# 受管数据库（pgvector 模板；凭证 Secret database:torchwood-pg 自动铸造）
fleetly databases create --project $P --engine pgvector torchwood-pg

# App + 部署（compose 带 firstBootJobs：migrate → roles-sig 串行先行）
A=$(fleetly apps create --project $P torchwood --json | jq -r .app.id)
fleetly deploy --app $A --compose-file docker/fleetly/docker-compose.yml --wait

# Route（两条）
fleetly routes create --project $P --host tw.dev.fleetly.run --app $A --process server --port 9080 --protocol http
fleetly routes create --project $P --host tw-grpc.dev.fleetly.run --app $A --process server --port 9060 --protocol h2c
```

## 3. 镜像与迁移源纪律

- 应用镜像钉 sha tag：`ghcr.io/torchwoodcloud/torchwood:sha-<short>`（不用
  latest；升级 = 改 tag 重部署，平台部署期解析 digest 入 Revision）。
- **迁移源与镜像同 commit**：migrate 作业的 `#<ref>` 必须与镜像 tag 同 sha
  （GHCR 镜像不含 `db/migrations`，从公开仓库 `github://torchwoodcloud/
  torchwood/db/migrations#<ref>` 拉取；匿名 GitHub API 60 req/h/IP，首次
  全量 ~13 请求）。两处成对更新。

## 4. 与 dokploy 现役栈的差异

1. 无 80→443 重定向（客户端直接 https://）；无宿主回环端口（gRPC 走域名
   h2c 直连）；
2. 编排顺序归平台（depends_on 显式拒）：redis/minio 未就绪的秒级窗口内
   server/worker 崩溃重启自愈；**部署期作业是串行原语**（v0.1 并行 + 等待
   环的复杂度不存在了）；
3. Secret 是文件不是 env：容器内可见性 = 显式 secrets 列表（比 v0.1 的
   app 级全服务注入更窄）；
4. postgres 管理面归平台（`fleetly databases get/backup`）。

## 5. 诚实边界（staging 现役形态）

- **运行态以受管实例 owner 用户连接**（URL 单真源）：tw_authenticator
  变色龙账号与 RLS 分离未执行——owner 绕过 RLS。迁移 000004 已把
  tw_owner/tw_app/tw_system 授给 CURRENT_USER（SET LOCAL ROLE 链路成立），
  但表 owner 绕过行安全。生产割接时以 owner psql 手动等价执行本目录
  bootstrap-runtime.sql + bootstrap-roles.sql（config 挂载面材料化落地后
  可回迁为部署期作业）；
- **dispatcher 客户端 = v0.1 vendored 契约**：对新平台 Tasks API（resident
  池/RenewTask/WaitRun）的移植是 torchwood 侧独立批（fleetly ADR-0012
  consequences 既定）；池语义的平台面真机回归以 CLI/脚本驱动承担
  （fleetly 仓 runbook 记录）；
- config_refs 运行期材料化（config.yaml 挂载）是 fleetly 平台挂账；
  当前 env 覆盖全键可表达，无功能缺口；
- percona-postgresql-18 模板不存在（fleetly ADR-0029 事实修正：percona
  无 pgvector 单独镜像）——受管 pgvector = pgvector/pgvector:0.8.6-pg17
  基座（torchwood 000005 只需 `CREATE EXTENSION vector`，兼容）。

## 6. 文件清单

| 文件 | 用途 |
|---|---|
| `docker-compose.yml` | 六常驻 + firstBootJobs 两作业（受控子集） |
| `bootstrap-runtime.sql` / `bootstrap-roles.sql` | 生产割接的手动等价 SQL（staging 不执行，见 §5） |
| `config.yaml` | v0.1 形态遗留（Config 挂载面参考；现役形态不消费——env 覆盖等价） |
| `cutover-runbook.md` | v0.1 割接 runbook（历史参考；实录以 fleetly 仓 runbook 为准） |
