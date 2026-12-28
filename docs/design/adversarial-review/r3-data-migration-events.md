> **存档说明**：本文件为「R3 数据库迁移 / CIC / 事件链红队（子代理 adv-data）」提交的原始报告全文，未删改其正文，作为审计证据留档。
> 主代理交叉复核后确认的结论、归并去重结果，以及对本报告中个别措辞/过期日志的修正，**一律以主裁决报告 `../api-v1-adversarial-review.md` 为准**。

---

# Torchwood API v1 终稿数据 / RLS / 迁移 / 事件链红队对抗审查报告

- **审查对象**：`docs/design/api-v1-cross-review.md`（重点 §2、§4.4.3、§5.1~§5.6、§6.3、§7、§8）与 `docs/design/api-v1-target-contract.json`。
- **代码只读核实**：仓库内 SQL、Go、bun/pgdriver 与 compose/脚本；未修改仓库任何 tracked 文件（`git diff` 为空）。所有测试脚本均写入 `C:/Users/1234/AppData/Local/Temp/adv_data_work/`。
- **实测环境**：Docker daemon 29.10.2，专用临时容器 `tw-adv-pg-data`（本机现成 `postgres:16-alpine`，PG 16.16，`--tmpfs /var/lib/postgresql/data`，映射 `127.0.0.1:55442`）。**未连接宿主 5432 或项目 `.env` DSN，未对任何既有容器/卷执行 down/stop/rm，也未拉取新镜像。**
- **安全收尾**：测试结束已执行 `docker rm -f tw-adv-pg-data` 并确认删除；结束 `docker ps` 与开测前快照逐行 `diff` 完全一致。既有容器原封不动。
- **实测记录文件**（保留于 Temp）：`adv_data_work/results.txt`（Go/lib-pq 与 bun pgdriver 测试）、`psql_results.txt`、`psql_results2.txt`、`psql_results3.txt`、测试源码与脚本 `verify_pg.py`、`pg_psql_tests*.sh`。下文贴出的输出均为真实运行结果；个别编排脚本尾部超时清理报错不影响已打印并落盘的观测，已单独核实锁阻塞链真实存在并在释放后恢复。
- **证据级别约定**：严格区分【实测复现】（在隔离临时 PG 实际跑出）、【源码实证】（真实文件:行号或外部官方源码）与【逻辑推演】。对终稿尚未写出的实现代码，不把设想中的实现当作已运行代码。

## 总体结论

终稿方向中有正确部分（保留 HMAC 防 GUC 伪造、运行 DSN 不持 `tw_secrets`、密钥同步 Job 用独立 owner `MIGRATE_DSN`、属性与索引分开批、CIC 放事务外、函数幂等键、修 BUG-04），但**当前版本不可直接作为实施终稿**：

1. **基线合并（§5.1）实质默认 wipe 存量内测库，却没有写明 wipe，也没有给出可保全业务数据的升级路径**；所有非 wipe 路径实测均导致 `golang-migrate` 报错/Dirty 或静默跳过终态基线并漏建对象。若按 `docker:purge` 门禁直接重建，会丢失用户、OAuth 配置、API Key、邀请码、经济账本/支付订单/订阅、Runtime Variables 和 Runbook 状态；文档导出/导入明确不覆盖这些静态平面。
2. **PG 物化扇出（§5.5）并未消灭事件丢失**：identity `seq` 非提交序与固定 `W=2000` 回扫组合，只需一个挂起低 `seq` 的事务和一笔 2000 行后续提交，即可在 T1 提交后**永久跳过**该事件，且不写死信、无错误告警。`ListChanges` 改 RR 也不能阻止跨 RPC 游标越过晚提交低 `seq`。
3. **在线 CIC 通道（§5.4）存在唯一性假象和锁队列停服链**：沿用代码首轮不清理存量 INVALID 索引，却用 `CREATE ... CONCURRENTLY IF NOT EXISTS`，实测对残留 INVALID 唯一索引返回成功并可在事务 B 标 `active`，随后插入重复值成功；失败清理使用非并发 `DROP INDEX`，在 §6.3 30m RR 导出快照背景下形成 `导出快照 → CIC 超时 → DROP 等锁 → 全表读写堵死`。
4. **RLS/roles_sig 的新增部署编排有硬时序死锁和池化清理误区**：Helm `post-upgrade` + `--wait` 会在密钥 Job 执行前等待新 Pod Ready，而新 Pod PreStart 因新钥未落库必失败；终稿 BUG-10 建议的 `SET LOCAL`/`RESET ALL` 实测不能同时清理 CIC 的会话 `lock_timeout` 和 `SET ROLE`。

---

# Blocker

## B-01 基线 squash 使存量内测库“升级失败或假升级”，唯一可行门禁是清库，但文档未拍板清库代价

- **严重度**：Blocker
- **证据级别**：【实测复现】（golang-migrate `v4.18.3` 库代码驱动真实临时 PG）+【源码实证】
- **终稿主张**：
  - §5.1（771–773）：全局合并为 `db/migrations/000001_baseline.up.sql`，由 golang-migrate 执行，删除全部 30 个 `down.sql`；项目模板压成 `000001_baseline.up.sql`，`migrator.go` 瘦身；`internal_id`/Runtime Variables 表名/列名/`physical_name` 直接在终态基线改。
  - §5.6.3 第 4 步（986）：“`schema_migrations` 版本是否等于终态基线版本，落后则报错提示先跑 `db:migrate`”；项目 schema 仅对“版本落后”执行基线确保。
  - §7 阶段 2 门禁（1220）：`全新库 docker:purge && db:migrate 从零一键建库成功`。全文没有为“已运行过 000001~000012、项目 schema 已到 000029 的内测库”定义迁移脚本或明确批准 wipe。
- **反证（实测三条路径全败）**：
  1. **老库 `schema_migrations.version=12, dirty=false`**：替换为只含 `000001_baseline` 的目录后调 `migrate.Up()`，真实输出：
     `err=no migration found for version 12: read down for version 12 .: file does not exist`，`version=12, dirty=false`，`baseline_marker` 不存在（删除 `down.sql` 与缺失版本 12 同时触发错误）。版本永远到不了 1，§5.6.3 preflight 永久拒绝启动，提示再跑 `db:migrate` 形成死循环。
  2. **老库恰好 `version=1`**（内测机只跑过早期 000001 后中断/对齐过版本号）：换新基线后 `Up()` 实测返回 `err=no change`（`ErrNoChange=true`），`version=1, dirty=false`，新 `baseline_marker` **不存在**，旧 `old_t1` 残留。§5.6.3 `version==1` preflight **反而通过**，服务带着残缺/旧结构上线。
  3. **已有同名对象但无迁移账本（或运维 `force 0` 重放）**：执行非 `IF NOT EXISTS` 的基线 `CREATE TABLE` 实测报 `relation "baseline_marker" already exists`，写入 **`version=1, dirty=true`**；再次 `Up()` 报 `Dirty database version 1. Fix and force version.`。
  4. **项目内 schema 账本版本冲突**：现有项目 `schema_migrations` 是多行 `(version, dirty, applied_at)` 账本，最大迁移文件为 `000029`（源码目录共 29 个 `.up.sql`，终稿只写删 18 个 `down.sql`——down 数碰巧是 18，但存量版本号已到 29）。`projectschema/migrator.go:140-166` 现有逻辑按 `MAX(version)` 跳过 `f.version <= applied`：新基线 version=1 必被跳过；若新 preflight 要求 `MAX(version)==1`，存量项目全卡在“27→1 不落后”或重复执行基线撞 `CREATE TABLE` 之间。
  5. **`mise` 本地迁移 DSN 回落坑未同步清除**：`mise.toml:56` 的 `DSN="${MIGRATE_DSN:-${TORCHWOOD_DATA_DATABASE_SOURCE:-...}}"` 在无 `MIGRATE_DSN` 时会拿运行态 authenticator DSN 跑 golang-migrate；§5.2（805）只说追加 `server roles-sig-sync`（它强制 `MIGRATE_DSN` 非空），未要求把 `db:migrate` 自身的回落改成 fail-fast。结果 golang-migrate 先以低权运行账号跑 DDL/ROLE/非 trusted `vector` 扩展并标 Dirty，随后密钥 Job 退出。
- **具体故障时序与数据代价**：
  - 时序 A（保库直接上线）：部署新镜像 → 外部 `migrate` 服务因源目录无版本 12 失败/跳过 → `schema_migrations` 仍为 12 → `roles-sig-sync` 可成功 → server preflight 版本检查失败退出，Deployment 无法滚完。
  - 时序 B（运维手动把版本 force 到 1 绕过）：新 preflight `version==1` 通过，但 Runtime Variables 新表名、`internal_id` 非 identity 触发器等基线变更从未执行 → 启动后 `runtime_variable_sets` 查询 `42P01` 或旧表继续写入。
  - 时序 C（按唯一通过门禁 `docker:purge` 清库）：清空 PG 库后重建 → `projects`、`admins`、项目 schema 内用户/OAuth 身份、API Keys、`project_oauth_providers.client_secret`、OAuth redirect allowlist、邀请码、`payment_orders`/订阅/资产/扣费账本、Runtime Variables 及 50 版历史、Runbook 状态全部丢失。即便事前用旧二进制导出文档，`documentdb/import.go:58-60` 明确“目标项目必须已存在；项目行与静态平面不在文档面往返范围内”；且新 server 在老库上被 preflight 拦死，无法调用 §6.3 新导出端点，`torchwood` 直连 DB 导出又被 §6.3.1 删除。存量 `projects.internal_id` 序列重置还可能改变数据面 `_tenant` 锚点。这与“API 不向后兼容但内测业务范围/数据有意义”冲突。
- **最小修复建议**：
  - **默认保数据升级**：全局基线只服务全新库，并新增连续的桥接迁移 `000013_baseline_converge.up.sql`（项目面新增 `000030_baseline_converge.up.sql` 或对新旧双套账本做明确映射，**绝不能把版本号倒退到 1**），显式执行 `ALTER`、表/列改名、`internal_id` 序列对齐、旧表清理与幂等数据回填。项目 `schema_migrations` 改用单行当前版本/单调迁移序列或显式 baseline 标记，不用“重跑整份终态 DDL”代替收敛迁移。
  - 若业务拍板确实允许清库，必须在 §8 增加显式拍板项写明 wipe，并给出**旧二进制全量备份（含控制面所有业务表和项目静态表）→ 停写 → 重建 → 恢复 + 序列/`internal_id` 原值映射**的运维剧本；不能拿文档集合导出冒充全业务备份。

## B-02 Fanout `W=2000` 重叠回扫不能解决 sequence 提交乱序：两笔事务即可永久丢事件

- **严重度**：Blocker
- **证据级别**：【实测复现】（在 `000002` 真实 `GENERATED ALWAYS AS IDENTITY` outbox 表上实现 §5.5.2 精确 SQL 逻辑）+【源码实证】
- **终稿主张**：
  - §5.5.2（916–920）：回扫 `WHERE seq > GREATEST(c-2000,0) AND seq <= c ORDER BY seq ASC LIMIT 8000`（称“数学上区间最多 2000 行”）+ 前沿 `seq > c ORDER BY seq ASC LIMIT 500`（单轮最多 4 页 2000 行，游标推进到本轮最大前沿 seq）；同事务物化并更新 `last_seq`。
  - §1 第 10 行与 §5.5.5（944, 949–950）：承认 `seq` 是 INSERT 时分配非提交序；承诺 fanout overlap 解决晚提交空洞，`execute-tx`/`Bulk` 把 outbox INSERT 挪到 `COMMIT` 前即可“压到毫秒级”。
- **反证（实测）**：
  - `document_events_outbox.seq` 是 identity（`db/migrations/000002_events_outbox.up.sql:21`），在 INSERT 时即分配。只要 T1 先拿到 seq=1 未提交，后续事务就可拿到 seq≥2 并先提交。
  - 在临时 PG 内写了 `fan_round()` PL/pgSQL 函数，严格实现“锁游标行 → 回扫 `(c-2000,c]` → 前沿 4 页×500 → 写 `fan_d` 幂等表 → 更新 `last_seq` 并提交”。真实输出：
    - 小窗口（T1 持 seq=1，只先提交 seq=2）：第 1 轮 `cursor=2`，T1 提交后第 2 轮 seq=1 被回补（`delivered count=1`）——证明小乱序确实被 overlap 救回。
    - **超窗口（实测关键结果）**：T1 `BEGIN` 插入拿 `seq=1` 挂起；T2 单条事务插入 `generate_series(1,2000)` 得到 `seq=2..2001` 并先提交；执行 fanout：第 1 轮前沿 4 页×500 把游标推到 `c1=2001`，再跑两轮均 `c=2001`（此时 `c-2000=1`）。随后 T1 `COMMIT`，再连续执行 5 轮 fanout，实测统计 `(seq1_delivered, total_delivered, min_seq, max_seq, cursor) = (0, 2000, 2, 2001, 2001)`。**T1 的事件永久未物化**，且因为不在死信表，连死信 RPC 都看不到。
  - 原因极简单：回扫条件是**严格** `seq > c-2000`（不是 `>=`），`c=2001` 时下界恰好为 1，`seq=1` 永远落不进任何后续区间。
  - “COMMIT 前统一批量 INSERT”（§5.5.5:949）也不能从数学上消除：T1 和 T2 都在各自事务尾部先执行 outbox INSERT 拿 `seq`，T2 完成 COMMIT 完全可能早于 T1 COMMIT（Go 调度、锁、磁盘刷盘、触发器均可在两次 COMMIT 之间插入延迟）；高吞吐下一笔批量操作分配 2000 个 seq 只需一条语句，**不需要 2000 个并发事务**就能击穿 W=2000。
- **具体故障时序**：
  1. 文档 A 的写事务开启，`INSERT document_events_outbox` 获 `seq=1`，随后做其他 SQL 或等应用收尾而暂未 COMMIT。
  2. 另一个批量事务/高吞吐业务写入分配并提交 2000 条 `seq=2..2001`。
  3. `FanoutService` 正常物化这 2000 条，推进 `webhooks`（或 `functions-triggers`）`last_seq=2001` 并提交。
  4. T1 提交，低 `seq=1` 首次可见；此后 fanout 回扫下界为 `>1`、前沿条件为 `>2001`，两边都永不包含 `seq=1`；监控 `outboxPending`（`seq > webhooks last_seq`）显示无积压，Webhook/函数静默漏调用。
- **最小修复建议**：
  - 游标推进必须感知**仍存活事务持有的最小未提交 outbox seq**：例如同事务写一张轻量 `outbox_open_tx(txid/pg_current_xact_id, min_seq, heartbeat)` 或在 `pg_stat_activity.backend_xmin`/逻辑复制 `xmin` 地平线跟踪在途写事务，游标只允许推进到“不大于所有在途写事务最小 seq 的安全水位”；或对真正的高 `seq` 空洞保留待解区间而不是无条件推到 `max(frontier_seq)`。
  - 若坚持无状态 `seq` 游标，必须承认 W 只是降低概率的启发式，在文档中把“保证不丢”降级，并为 fanout 提供补偿审计（定期按 `event_id` 对账 outbox 与 `webhook_deliveries`/`function_invocations` 的缺失集合并补物化，而不只是按 seq 区间回扫——按缺失 `event_id` 反查 outbox 集合才能捞出超窗晚到事件）。
  - 把“超 2000 行单批晚提交 + T1 后提交”纳入必过门禁，替换现在只测小乱序 overlap 的验收。

## B-03 CIC 首轮不清残留 INVALID + `IF NOT EXISTS`：实测把 INVALID 唯一索引置 active，重复数据照样写入

- **严重度**：Blocker（数据完整性 + 唯一约束失效 + 在线清理锁停服）
- **证据级别**：【实测复现】+【源码实证】
- **终稿主张**：§5.4.1 第 3 点（870–872）“每个 `create_index` 沿用源码已有的两阶段 CIC……`CREATE INDEX CONCURRENTLY IF NOT EXISTS` → 事务 B 置 `active`；失败清理 INVALID 索引并置 `failed`”；保留 `schema_reconcile.go` 清理超时 INVALID 残留能力。
- **反证（源码缺陷链 + 实测）**：
  1. `internal/infra/documentdb/postgres_online_ddl.go:213-224`：`if lastErr != nil` 才执行清理 `dropStmt`，**第 1 次 attempt 时 `lastErr` 为 nil，不清理进入函数前已存在的 INVALID 索引**。随后直接跑 `CREATE ... CONCURRENTLY IF NOT EXISTS`。而 `indexBeginBuilding`（`postgres_online_ddl.go:269-278`）明确允许 `building/failed` 重入，注释（250–251）却错误声称“重入前清理已由 createIndexConcurrently 覆盖”。
  2. 外层 `CreateIndex` 失败路径（`postgres_collection_ddl.go:484-495`）清理 INVALID 用 `dropIndexStatement` → 生成的是普通 **`DROP INDEX IF EXISTS`（无 `CONCURRENTLY`）**，并经 `execOwnerStatement` 放进 `withOwnerTx` 事务执行（`postgres_collection_ddl.go:567-576`）。清理失败只记日志继续把 catalog 置 `failed`，给下一轮 `IF NOT EXISTS` 留出假成功窗口。
  3. **临时 PG 实测复现**：
     - 表 `uq_cic(id int PK, a int)` 插入 `(1,7),(2,7)`；跑生产形态 `CREATE UNIQUE INDEX CONCURRENTLY idx_uq_a ON uq_cic(a)` → 失败 `could not create unique index`，`pg_index` 实测 `indisvalid=false, indisready=false`。
     - 删除一行重复值后执行原样重入语句 `CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS idx_uq_a ON uq_cic(a)` → **`err=<nil>`（成功）**，但 `indisvalid` 仍为 **`false`**。
     - 紧接着执行 `INSERT INTO uq_cic VALUES(3,7)`（制造重复 `a=7`）→ **`err=<nil>`，重复值插入成功**。若在事务 B 把 `status` 写成 `active`，catalog 和 API 都认为唯一索引已生效，数据库实际不保证唯一性。
     - CIC 因锁超时失败（`lock_timeout`）时残留形态实测为 **`indisvalid=false, indisready=true`**（比首次建表失败 `indisready=false` 更隐蔽，索引已在维护写入）。
  4. **同名并发 CIC 实测**：CIC1 在 RR 旧快照持有期间保持 building（`indisvalid=false, indisready=true`），CIC2 以同名不同列执行 `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_cic_same ON cic_rr(id)`。CIC2 不是立即跳过，而是 `pg_stat_activity` 显示 `wait_event_type=Lock, wait_event=relation, pg_blocking_pids={CIC1_pid}` 长时间阻塞；释放快照后 CIC1 完成，CIC2 返回 `rc=0` 和 `NOTICE: relation "idx_cic_same" already exists, skipping`，但 `pg_get_indexdef` 仍是 `(v)`，不是 CIC2 申请的 `(id)`。另一轮高并发重叠还实测到 CIC2 报 `deadlock detected`。
  5. **锁队列停服链实测**：
     - RR 导出快照（长事务持有旧 snapshot）+ CIC 设置生产同款 `lock_timeout='2s'` → CIC 在 `Lock virtualxid` 上等旧事务，2s 后报 `ERROR: canceling statement due to lock timeout` 并留下 INVALID 索引。
     - 随后执行终稿沿用的非并发 `DROP INDEX IF EXISTS idx_chain`（外层 `execOwnerStatement` 不带 `lock_timeout`）：DROP 的 `pg_blocking_pids` 指向导出快照会话，表上申请锁模式实测为 **`AccessExclusiveLock`**；此时普通业务 `INSERT` 又被排在 DROP 后面（实测链：`pid 1016 (INSERT) blockers={1009}`，`pid 1009 (DROP INDEX) blockers={978 (RR holder)}`）。在持有期间，普通读写被后续 DDL 排队拖死；§6.3 导出允许 `REPEATABLE READ` 快照持续 **30 分钟**（1147）。
- **具体故障时序**：
  1. 第 1 次 CIC 进程崩溃或客户端超时，留下同名 INVALID 索引；外层清理 DROP 被长查询/导出 RR 快照阻塞而失败（只打日志），catalog 记 `failed` 或 `building`。
  2. 客户端/Runbook 重试同一 `create_index` → `indexBeginBuilding` 允许重入 → `createIndexConcurrently` 首轮不删残留 → `IF NOT EXISTS` 立即成功 → 事务 B 写 `active`。
  3. 业务继续写入重复值（唯一索引场景），事后才发现约束从未生效。
- **最小修复建议**：
  - 状态机管理的物理 CIC **去掉 `IF NOT EXISTS`**，改为“进 CIC 前先显式处理同名残留”：在独立连接上用 `DROP INDEX CONCURRENTLY`（事务外，`lock_timeout` 有界 + 重试退避）清理非 valid 或不匹配定义的同名索引；重入首轮也必须检查并清理。
  - CIC 成功返回后、事务 B 写 `active` 前，强制查 `pg_index` 断言 `indisvalid AND indisready`，并核对 `pg_get_indexdef` 与本次期望定义完全一致；任何不符都视为失败，绝不标 `active`。
  - 删除所有失败/对账路径的普通 `DROP INDEX`，统一改 `DROP INDEX CONCURRENTLY`（独立连接、显式短 `lock_timeout`）；清理失败时把索引隔离标记并告警，不让后续 DDL 在业务表上无限持锁排队。

## B-04 §6.3 HTTP `:import` 先全量 DROP 后逐批提交，叠加 `projects:write` + `RoleSystem`：既越权又可瞬间毁数

- **严重度**：Blocker
- **证据级别**：【源码实证】（执行体代码与终稿执行契约逐行对应）+【逻辑推演】
- **终稿主张**：
  - §6.3.1（1137）：`import` 改走 HTTP，复用服务端运行连接池与 `RoleSystem` 内部执行身份，CLI 不再持 DB DSN。
  - §6.3.2（1148）：`:import` policy 为 `admin_role(admin,owner) OR scope(projects:write)`；解析第一帧 manifest 校验版本/项目/确认参数后即“执行任何 DDL/DROP”；NDJSON 每批 500 行一个事务，客户端断连“立即中断当前批回滚”；内部 deadline 60m。响应最后给一份 `ImportReport`。
  - §5.3.1（833）：API Key 即便有任何 scope 也走 `tw_app` 永不 bypass RLS，scopes 只决定能否调方法、不改变 RLS。
- **反证（源码）**：
  - 现有执行体 `internal/infra/documentdb/import.go` 正是终稿改接 HTTP 的实现：
    - 第 14–15 行注释与 **147–208 行阶段一**：对 manifest 中每个集合先 `DROP TABLE IF EXISTS ... CASCADE`（173 行）+ 删 catalog 行 + 重建空物理表；**这一阶段循环完所有集合后才开始导任何一行数据**。
    - **222–245 行阶段二**：再逐集合按 500 行分批事务插入（`importBatchRows = 500`，44–46 行）；`row count mismatch`（241–245 行）是在该集合行已提交之后才检查！
  - 终稿把这套执行体暴露成流式 HTTP：NDJSON 文件/目录里的坏行、反序列化失败、唯一约束冲突、客户端上传中途断网、60m 截止，都会发生在**所有目标表已被 DROP 重建**之后。断连只回滚“当前这一批”，此前阶段一全部 DROP 和阶段二已提交批次绝不回滚。
  - 终稿 1148 只写了校验 `format_version/project_id/confirm_project_id` 和 MaxBytesReader，没有规定在 DROP 前完整接收并校验每个 `collection_end.sha256`/`row_count`；即便出口端给了 hash，也是边收边执行破坏性重建。
- **权限越权链**：
  - 一个持有项目 `projects:write` scope 的服务器 API Key（常见用途：CI 改项目配置/Schema）原本在文档 CRUD 上仍被 `tw_app` + RLS 限制（§5.3.1:833）。
  - 现在该 Key 可调 `POST /v1/projects/{id}:import` 和 `:export`；服务端在内部用 `RoleSystem`（`BYPASSRLS`）读写所有表（`import.go:10-11` 明示 `tw_system` 直写、RLS 由 BYPASSRLS 旁路；导出亦在 §6.3.1 复用 RoleSystem），从而**绕过所有文档 `_acl`** 导出全量私有数据，并可 DROP/覆盖任意集合。CI Key 由此升级为全项目数据备份读取与销毁权。
- **具体故障时序**：
  1. 运维或 CI 对现有 20 个集合、共 5000 万行数据的项目发起 `:import`。
  2. 服务端先执行阶段一，20 个原物理表全部 `DROP TABLE CASCADE`，建出 20 张空表（原表外键/依赖视图等被 CASCADE 顺带波及风险也要排查）。
  3. 导入到第 1 个集合第 2 批时遇到一条非法类型数据（或客户端网络闪断）→ 仅当前 500 行事务回滚；接口 60 分钟未用完即返回非 2xx。结果：全项目 20 个集合原有数据已清空，只有极少数前序批次落库。且 outbox 因 `RoleSystem` 直写不一定生成与导出快照一致的补偿语义。
- **最小修复建议**：
  - 撤销 `scope(projects:write)` 对 import/export 的准入；改为 Console 人类 owner/admin（或独立的 owner 级运维凭证/单独高敏 scope）+ MFA/二次确认。导出若面向 API Key，应使用调用者自身 `tw_app` RLS 身份而非 `RoleSystem`。
  - 导入改为“**先完整落地并校验，再原子切换**”：把上传 NDJSON 全部写入隔离 staging schema/新物理表 → 校验全部集合的 SHA-256、行数、Schema 定义和主键唯一性 → 最后在一个受控维护窗口/单事务内 `RENAME`（或按库/集合原子 swap）替换旧表；任何中途断连/校验失败都直接丢弃 staging，**线上原表一个不动**。

---

# High

## H-01 Helm `post-upgrade` 密钥 Job + 新 Pod PreStart 自检形成循环等待；双槽在第 3 次换钥实测踢掉旧 Pod

- **严重度**：High
- **证据级别**：【实测复现】（A→B→C 三次 sync 后槽位和验签）+【源码实证】（Helm 官方源码/文档与本仓 SQL）+【逻辑推演】（K8s 滚动时序）
- **终稿主张**：
  - §5.2（806–820）：K8s/Helm 把 `roles-sig-sync` 放在 release migration Job，明确写 **`post-install, post-upgrade` hook 或 init Job**；同时 PreStart 必须先通过 `tw_sig_match` 自检才启动，否则退出；§5.6.3（985）把该自检放在 listen 之前。§5.2:821 认为 `previous` 双槽足以覆盖滚动/换钥窗口。
- **反证**：
  1. **Helm `--wait` 死锁顺序（官方源码）**：Helm v3.16 `pkg/action/upgrade.go` 的 `releasingUpgrade` 顺序为 `KubeClient.Update(...)` → 若 `u.Wait` 则 `KubeClient.Wait/WaitWithJobs(...)` → 最后 `execHook(..., HookPostUpgrade, ...)`（https://raw.githubusercontent.com/helm/helm/v3.16.0/pkg/action/upgrade.go ；官方 `charts_hooks` 文档亦写明 `--wait` 时资源 Ready 前不运行 post hook）。
  2. 于是 `--wait` 下新 Deployment（环境已是新 `jwt.secret` B）先启动；B 尚未写入 `tw_secrets`，新 Pod PreStart 按 §5.2:820 返回 false 直接退出 → Deployment 永远凑不齐 Ready → Helm 等到 `--timeout`（默认 5m）报错返回，**提前 return 而不执行 post-upgrade hook**，B 仍不落库。老 ReplicaSet 在 RollingUpdate 中还可能已按 `maxUnavailable` 缩容，造成长时间部分停服，必须人工跑 Job 解死锁。
  3. **不用 `--wait`** 时 hook 在 Deployment spec 更新后立即执行，首次 A→B 靠 `previous` 兼容；但 **A→B→C 连续两次升级/换钥尝试**而 A 版本旧 Pod（例如另一 Release 的 worker、慢终止/卡住的旧 Pod、回滚重新拉起的 A 模板）仍在跑：实测严格按 `SyncRolesSigKey`（`internal/infra/clients/tx.go:245-258`）执行 A→B→C 后，`tw_secrets` 只剩 `key2:true(current)` 与 `key1:false(previous)`，真实结果：
     - `key0: TW_ROLES={}`，在 `tw_system` 下 `tw_sig_match()` = **`false`**；
     - `key1`（previous）：`TW_ROLES={abc}`，`MATCH=true`；`key2`（current）：`true`。
     已运行中的 A Pod **不会再次跑 PreStart**，因此不会被 K8s 判死重启，而是持续接流量并对 API Key / 用户 RLS 请求 fail-closed 返回空结果或权限错误。终稿只对 `post-install,post-upgrade` 挂 hook，未挂 `pre-rollback/post-rollback`，回滚后不会主动重新提升 A 钥（单次回滚尚可靠 previous 兜底，连续回滚/再升级时叠加双槽淘汰）。
- **具体故障时序**：上述 `--wait` 两条链与无 `--wait` 的 A→B→C 链均可直接由文本契约推出。
- **最小修复建议**：
  - 密钥同步必须放在 **`pre-install, pre-upgrade` hook**（或显式 migration Job 阶段且 Deployment `depends`/Helm hook 保证先完成），绝不能放 `post-upgrade`；同时增加 **`pre-rollback`** hook 并设 `before-hook-creation` 清理策略，保证回滚前也执行同步/幂等提升。
  - 将 `roles_sig` 派生主密钥与 JWT 签名 secret **解耦**（独立 `security.roles_sig.secret`），避免每次普通 JWT 密钥调整都滚动 API Key/RLS 信任根；或在签名中引入显式 `kid` 并按活动 Deployment/ReplicaSet 的密钥引用保留密钥，而不是硬编码只留 2 把。

## H-02 集群级角色在多 database / 非 superuser owner 下引导失败；终稿“superuser/owner”口径不成立

- **严重度**：High
- **证据级别**：【实测复现】+【源码实证】
- **终稿主张**：§5.1（771）全局基线由 golang-migrate 以 **“superuser/owner”** 执行；§5.2（806–807）Dokploy 保留 `db-grants`、Helm 放 release Job；默认内测路径倾向于把基线直接重放。
- **反证（实测 + PG16 权限规则）**：
  - `tw_owner/tw_app/tw_system` 是 **cluster 级全局角色**，业务表是 **database 级**。`CREATE ROLE` 本身也不支持 `IF NOT EXISTS`；现有 `000004_rbac_rls_roles_sig.up.sql:16-31` 用的是 PL/pgSQL 捕获 `duplicate_object`，不是裸 `CREATE ROLE`（这点比任务假设好，superuser 重放可容忍同名角色）。
  - 但在**非 superuser**身份下实测：
    1. 仅 `CREATEROLE` 的非 superuser 角色 `CREATE ROLE test_bypass NOLOGIN BYPASSRLS` → **`ERROR: permission denied to create role`**；创建普通 `NOLOGIN` 角色成功。终稿合并基线仍要建 `tw_system BYPASSRLS`，普通 DB owner（没有 superuser/CREATEROLE）更必败。
    2. 集群中角色已由别的 DB/超级用户建好，以另一个 `CREATEROLE` 用户跑 `000004` 的 DO 块：实测并未进入 `duplicate_object` 容错，而是直接报 **`ERROR: permission denied to create role`**（PG 先校验 CREATE ROLE 权限，且 `tw_system` 的 BYPASSRLS 属性校验失败），DO 原样中止。
    3. 即便跳过 CREATE 直接执行 `GRANT tw_owner, tw_app, tw_system TO CURRENT_USER`：实测报 **`ERROR: permission denied to grant role "tw_owner"`**，因为后建库的非 superuser 用户对已由 superuser 创建的角色没有 `ADMIN OPTION`。
  - 同集群建第 2 个 Torchwood database（dev/test/staging 共用一个 PG 实例）时，`GRANT tw_* TO CURRENT_USER`（`000004:34`）只授给本次执行迁移的登录用户；若迁移用户是 `postgres` 而运行 DSN 是 `tw_authenticator`，必须靠额外 `db-grants` 脚本补齐，而 §5.2:805 的 `mise db:migrate` 只串接 `roles-sig-sync`，不含 `db-grants`。
- **具体故障时序**：在共享 PG 实例为团队/测试建第二个库 → 运维按文档用该库 owner（非 superuser）或 `CREATEROLE` 角色跑基线 → 基线在建 `tw_system BYPASSRLS`、DO 或 `GRANT` 处失败 → golang-migrate 标 `dirty=true` → 后续迁移全部锁死；或迁移以 superuser 跑完但漏跑 `db-grants` → 运行 DSN 无三角色成员资格，PreStart `SET LOCAL ROLE tw_system` 报 `42501 permission denied to set role`。
- **最小修复建议**：
  - 文档明确写死迁移执行身份必须是**集群 superuser（或具有 BYPASSRLS 创建权限与既有三角色 ADMIN OPTION 的引导角色）**，删掉含糊的“/owner”。
  - 把角色预创建/授权从数据库内迁移脚本中拆到集群级一次性 bootstrap（`CREATE ROLE` 前查 `pg_roles` 并用 CREATEROLE/管理员身份执行），`GRANT` 成员资格与 `ADMIN` 语义明确处理；所有环境（mise、compose、Helm）统一走同一套 `migrate → db-grants → roles-sig-sync` 门禁。
  - `mise db:migrate` 删除 `TORCHWOOD_DATA_DATABASE_SOURCE` 回退，缺 `MIGRATE_DSN` 立即在运行迁移前失败。

## H-03 终稿推荐的 BUG-10 修法（`SET LOCAL` / `RESET ALL`）实测双双破坏 CIC 会话状态与连接池隔离

- **严重度**：High（角色残留 + 锁超时保护失效）
- **证据级别**：【实测复现】（bun `pgdriver` + `database/sql` 池，MaxOpenConns=1）+【源码实证】
- **终稿主张**：§2 BUG-10（124）修复栏写“会话级参数一律用事务内 `SET LOCAL` 或显式 `RESET ALL`（含 `RESET ROLE`），或连接归还钩子强制清理”；§5.4.1（873）写“同时修 BUG-10”；§5.3.1（827）写归还前断言无 GUC 泄漏，“可用 `RESET ALL` 兜底”。
- **反证（真实输出）**：
  - 使用项目同款 `sql.OpenDB(pgdriver.NewConnector(...))` 连接池（非 pq）实测：会话执行 `SET ROLE tw_app; SET lock_timeout TO '2s'` 后只跑 `RESET ROLE`（即现网 `postgres_online_ddl.go:208` 的清理），从同一池再借用该连接：`role="none"`，`SHOW lock_timeout` = **`2s`**。BUG-10 本身属实。
  - **实测 `SET LOCAL` 无效**：在事务外执行 `SET LOCAL ROLE tw_app`，随后查 `current_setting('role',true)` 仍为 `"none"`（非预期角色）。PG 的 `SET LOCAL` 只存活于当前事务，CIC 必须在事务外执行；若每次单独语句里用 `SET LOCAL lock_timeout=...` 结束即复位，后续 `CREATE INDEX CONCURRENTLY` 根本享受不到这个超时保护，等价 `lock_timeout=0` 无限等锁。
  - **实测 `RESET ALL` 清不掉 `SET ROLE`**：执行 `SET ROLE tw_app; RESET ALL;` 后，`current_user` 仍为 **`tw_app`**、`current_setting('role')` 仍为 **`tw_app`**（只有自定义 `app.roles` 被清掉）。若在 CIC 前会话用了 `SET ROLE tw_owner`，用 `RESET ALL` 兜底归还池，下一个普通业务请求借到这条连接就**自带 `tw_owner` 角色运行**。同理事务外 `set_config(..., false)` 实测跨语句残留（`app.roles=leaked`），也不能靠 `RESET ALL` 保证角色清理。
  - 现网 `tx.go:138` 的正常路径把 `SET LOCAL ROLE` 与三个 `set_config(..., true)` 都放在 `RunInTx` 事务内，这条正常路径是干净的；问题出在终稿把 `RESET ALL` 当兜底写进新纪律，以及把 `SET LOCAL` 推广到事务外 CIC。
  - 附带纠正 §5.2:810 的注释：它说 `000004:220` 已把 `tw_sig_match()` 授给 `tw_authenticator`；实际 `000004:220` 只 `GRANT ... TO tw_system`。运行账号之所以能用是因为它是 `tw_system` 成员，必须先 `SET LOCAL ROLE tw_system`（终稿 SQL 812–813 这么写了，能跑通，实测为 true；但直接以 authenticator 未切 role 执行虽因成员继承 EXECUTE 成功，依赖 db-grants 已跑）。
- **具体故障时序**：CIC 归还连接时按终稿建议跑 `RESET ALL`（或认为 `SET LOCAL` 已自动清理而未清理 `SET ROLE`）→ 池内物理连接残留 `role=tw_owner` 或残留 `lock_timeout` → 后续业务借到该连接，在 `FORCE RLS` 的表上以 owner 身份运行或带上意外 lock_timeout → 权限模型失真/偶发锁超时。
- **最小修复建议**：
  - CIC 只用钉住的 `*sql.Conn`，语句顺序固定为：独立一次 `SET ROLE tw_owner; SET lock_timeout = '2s'; SET statement_timeout = '...'` → CIC 单独语句 → 独立一次 **`RESET ROLE; RESET lock_timeout; RESET statement_timeout;`**（显式逐参数 RESET，不用 `RESET ALL` 代替 `RESET ROLE`）。清理失败必须走 `conn.Raw(... driver.ErrBadConn)` 销毁物理连接。更稳妥做法是 CIC 连接用完直接归还前强制 discard，或建一个专用的最小权限 DDL 登录账号小池，不做会话变色龙。

## H-04 去 `catalog_collections.physical_name` 列漏改 SQL 函数体与多处 SQL/model：实测 ACL 函数直接 `42703`

- **严重度**：High
- **证据级别**：【实测复现】+【源码实证】
- **终稿主张**：§5.1（793）去掉 `physical_name` 冗余列，称“`rls_policy.go` 中 `cc.physical_name` 全改为 `collection_id`；删除物理名缓存、导入导出兼容分支”，基线不留兼容视图；§5.4.1 又保留 `schema_reconcile.go`。
- **反证**：
  - `db/migrations/000004_rbac_rls_roles_sig.up.sql:259-263` 的 **`tw_set_document_acl` PL/pgSQL 函数体**硬编码 `AND cc.physical_name = p_table`。函数 SQL 字符串在基线里不是改 Go 的 `rls_policy.go` 就会变的。
  - 在隔离库应用真实 `000001~000004` 后，令 policy 不再依赖 `physical_name` 并执行 `ALTER TABLE public.catalog_collections DROP COLUMN physical_name CASCADE`（模拟重写 Go policy 后的终态表结构），用合法签名 GUC + `SET LOCAL ROLE tw_app` 调用 `public.tw_set_document_acl(...)`，实测输出：
    `ERROR: column cc.physical_name does not exist`，`QUERY: SELECT cc.document_security ... AND cc.physical_name = p_table`，`CONTEXT: PL/pgSQL function ... line 21`。也就是说**所有 ACL 修改功能上线即炸**，直到第一次运行调用才暴露（CREATE FUNCTION 时不校验列存在）。
  - 其他未在 §5.1 点名的残留点：
    - `internal/infra/documentdb/schema_reconcile.go:132-134`：`SELECT ..., physical_name, ... FROM public.catalog_collections ... ORDER BY ..., physical_name`（而 §5.4.1:871 明确保留该恢复扫描）。
    - `internal/infra/documentdb/grants_reconcile.go` 同样 `SELECT project_id, database_id, physical_name ...`。
    - `internal/infra/bun/model/document.go` `DocumentCollection` 结构仍有 `PhysicalName bun:"physical_name,notnull"`；`postgres_catalog.go:172-175` 查询 `Column("physical_name")`；`import.go:236` 传 `c.PhysicalName` 等。若 bun model 字段不删，后续任何 `.NewSelect().Model(...)` 不带显式列白名单或 `.NewInsert()` 都会引用已删列。
- **具体故障时序**：按新基线建新库/迁移旧库 → 服务启动、常规 List/Get 可能正常（如果 policy 改了）→ 用户第一次调用修改权限 `tw_set_document_acl`，或后台/手动触发 reconcile/grants 对账 → `42703` 报错；PG 错误在事务中使当前事务 aborted（`25P02`），若被通用重试捕获后在同事务重试会连炸。
- **最小修复建议**：用一次代码库 SQL/函数静态引用扫描列出所有 `physical_name`（含 PL/pgSQL 字符串与 `information_schema` 断言、导出 manifest 导入参数、bun model tag），把 `tw_set_document_acl` 改为按 `(project_id, database_id, collection_id)` 校验并同步重签/测试；在终态基线验收门禁中实际执行一次“建集合→写文档→改 ACL→索引失败/reconcile→导出/导入”端到端 SQL 测试，而不只测建库成功。

## H-05 `event_fanout_cursors` DDL 没有任何 GRANT：实测三角色全 `42501`，权限依赖 bootstrap 脚本意外兜底

- **严重度**：High
- **证据级别**：【实测复现】+【源码实证】
- **终稿主张**：§5.5.2（902–911）给出 `event_fanout_cursors` 完整建表与初始化 SQL，只有 `CREATE TABLE` 和 `INSERT`，无任何 `GRANT`；§5.5.2 Fanout 在 worker 内跨 `webhooks` 与项目 schema 的投递/调用表物化。
- **反证（实测）**：在已建 `tw_owner/tw_app/tw_system/tw_authenticator` 并执行过真实 `000004` 授权的库中，原样执行终稿 `event_fanout_cursors` DDL，然后分别以 `SET ROLE tw_owner`、`SET ROLE tw_system`、`SET ROLE tw_authenticator` 查询：三者全部报 **`ERROR: permission denied for table event_fanout_cursors`**。
  - 为何权限矩阵脆弱：
    - Dokploy 的 `docker/dokploy/bootstrap-roles.sql:17-23` 有一段“把 public 下除 3 张表外所有表 `GRANT SELECT,INSERT,UPDATE,DELETE TO tw_authenticator`”的兜底循环，**没有排除 `event_fanout_cursors`**。若 Fanout 不切角色、直接以 `tw_authenticator` 跑 `RunInTx`，Dokploy 在 migrate 后跑过 `db-grants` 时会“碰巧”给 authenticator 授上 DML——既依赖外部执行顺序，又让运行登录账号直接持有游标表 DML（`bootstrap-roles.sql` 每次新增表不重跑就缺失）。
    - 本地/非 Dokploy 路径 `mise.toml:53-58` 根本不跑 `bootstrap-roles.sql`，§5.2:805 也不补跑 → 实测就是 `tw_authenticator` 无权限，两组 fanout goroutine 启动后每轮 500ms 报 `42501` 永久卡住。
    - 若实现者改为给 Fanout 事务设置 `ExecIdentity{Role: RoleSystem}`（想用 `tw_system` 跨项目静态表写）：`tw_system` 对 `event_fanout_cursors` 仍无表权限（实测 `42501`）；同时 `projectschema/migrator.go:115-118` 只对项目 schema 授 `USAGE`，对项目静态表（如 `webhook_deliveries`/`function_invocations`）没有给 `tw_system` 表级 GRANT（这些表在现有模型下由 base identity 建表并作为 owner 访问），切 `tw_system` 后还会在项目表上继续 `42501`。
- **具体故障时序**：全新环境按 `mise db:migrate` 或 Helm 迁移 Job 建基线 → 没有跑 Dokploy 特有 `db-grants` → worker FanoutService 启动 LISTEN `tw_outbox` → 每轮 `SELECT ... FROM event_fanout_cursors FOR UPDATE` 返回 `42501` → 两组游标永远 `last_seq=0`、Webhook/函数触发物化全停，只有实时 Tailer 因读 outbox（`000004:41` 给 tw_app INSERT/SELECT，但 worker 若切角色也需注意）而部分工作。
- **最小修复建议**：
  - 明确 Fanout 的**唯一数据库执行身份**和 ACL：建议专用 `NOLOGIN` 角色（如 `tw_fanout`）或显式授权的 `tw_system`；在基线迁移里**直接写死**对 `event_fanout_cursors` 的 `SELECT, UPDATE` 以及目标投递/调用表的必要 `INSERT/SELECT/UPDATE` 权限（及 RLS/BYPASSRLS 策略），不要依赖 `bootstrap-roles.sql` 的 public 全表扫循环。
  - 同时在 `bootstrap-roles.sql` 排除游标/内部调度表，避免运行 authenticator 获得旁路改游标能力。

## H-06 函数物化批次把单触发器业务校验错误升级成整组事务回滚：一个禁用函数卡死全组

- **严重度**：High
- **证据级别**：【源码实证】+【逻辑推演】
- **终稿主张**：
  - §5.5.2（915, 921）：“物化 SQL 失败/连接瞬态错误 → **整个事务回滚，游标不动**”；只对“确定性毒消息（如 `UnmarshalEnvelope` 失败）”在同事务 UPSERT 死信后跳过并推进游标。
  - §5.5.3（925）保留 `SubscriptionIndex` **15s 快照刷新**；`event_triggers` 现有快照刷新也是 15s（`worker/event_triggers.go:43-46`）。
  - §5.5.4（931–935）`MaterializeEventInvocations(ctx, items []EventInvokeItem) (enqueued [][]byte, err error)` 抽取 `validateAsyncInvocation` 共用 `invokeInternal` 的非网络校验（`fn.Enabled`、`TargetURL` 非空、32KB、JSON object），返回单个 `err`。
- **反证（源码对照）**：
  - 现有 `invokeInternal`（`internal/app/functions/invocations.go:138-171`）对函数不存在、`!fn.Enabled`（`145-147`）、`TargetURL == ""`（`150-152`）、data 超限（`154-157`）均**返回非 nil error**，而不是返回一条失败记录。
  - 现有 Stream 触发器消费在 `worker/event_triggers.go:401-423` 是**逐订阅**调用 `InvokeTrigger`：某个订阅失败只记指标/日志，`continue` 下一个订阅，绝不让一个坏触发器阻塞其他触发器。
  - 终稿 `MaterializeEventInvocations` 是一个批次 `(items...) → err` 签名；§5.5.2 第 3 步在 fanout 事务内调用它，第 4 步才更新游标。终稿只把 **`UnmarshalEnvelope` 失败**定义为可跳过的毒消息，**没有把 `fn.Enabled=false` / `TargetURL=""` / 函数刚删除（`NotFound`）列为逐订阅跳过项**，反而说校验函数返回 error。
  - **15s 快照刷新也不会消除该毒源**：`domain/functions/eventmatch.go:169-178` 的 `NewEventTriggerIndex` 只检查 `t.Type == event` 和 **`t.Enabled`（触发器自己的 enabled）**，完全不检查目标函数 `Function.Enabled` 或 `TargetURL`。因此用户只是禁用函数 F（不清触发器）时，15s 后重新刷新的快照**仍然包含该触发器 T**，毒条件无限期存在。
  - 触发必现条件：函数 F 下有启用的事件触发器 T（`Function.Enabled=false` 或 `TargetURL=""`）→ 文档事件 E1 命中 T → fanout 事务内 `validateAsyncInvocation` 因 `!fn.Enabled` 返回 `FailedPrecondition` → 整事务回滚，游标不动。更糟的是即便某轮跳过或推进了游标，§5.5.2 每轮固定回扫 `(c-2000,c]` 区间，**E1 在未来约 2000 个后续 seq 内仍会在每一轮被重新匹配、再次触发校验失败回滚**。于是只要 F 保持禁用且 T 保持启用，一个常见业务配置状态就会把 `functions-triggers` 组永久锁死，连一个未禁用函数的新事件也无法再推进（因为同批事务一起回滚）。
- **具体故障时序**：用户在 Console 禁用函数 F（不删事件触发器）→ 匹配订阅串的文档写入产生事件 E1 → Fanout 命中 T → `validateAsyncInvocation` 返回 `function is disabled` → fanout 事务回滚，`event_fanout_cursors('functions-triggers')` 不动 → 同一轮其他健康函数的 2000 个事件全部回滚不物化 → 500ms 后及每轮 backfill 持续重放 E1，形成永久重试与告警风暴。
- **最小修复建议**：`MaterializeEventInvocations` 改为**逐项返回结果**（新插入、幂等冲突跳过、确定性拒绝）且**绝不因单个 item 业务校验失败返回 batch-level error**；对 `fn==nil/disabled/无 target` 在物化时写一条 `status='failed'`、固定原因、固定幂等键的 `function_invocations` 审计行（或独立 `event_fanout_skips` 表）后直接视为该项已处理，随同事务游标一起前进。只有基础设施/死锁/连接/未分类 SQL 错误才回滚整批。另外明确 `ON CONFLICT` 必须带与部分唯一索引完全匹配的谓词 `WHERE client_idempotency_key <> ''`（索引定义见 `000016_function_client_invoke.up.sql:29-31`，改名见 `000028:30`），否则 PG 会报 `42P10` 并同样卡死全组。

## H-07 Outbox 清理职责随 `OutboxWorker` 一起消失；若简单改 24h 时间窗则会删掉游标未消费行且 `RESUME_EXPIRED` 判不出

- **严重度**：High
- **证据级别**：【源码实证】+【实测复现】
- **终稿主张**：§5.5.5（945）去掉 `published_at` 回写并建议删除 `published_at` 等列，outbox 清理改为 `WHERE ingested_at < now() - interval '24 hours'`，新增 `ingested_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()` 与索引；保留窗 24h > 承诺窗 1h。§5.5.2（913）`FanoutService` 内含 2 个 fanout goroutine。
- **反证**：
  - **清理任务原本没有独立 Unit**：现有 24h 清理在 `internal/infra/events/outbox_worker.go` 的 `OutboxWorker.cleanupOnce`（228–269 行）内，由 `OutboxWorker.Run` 的 `cleanup` ticker（109–122 行）驱动；同一方法还负责 `transport.Trim` 和 `SweepIdleGroups`。终稿退役 OutboxWorker 和 Stream 后，§5.5.2 明确 FanoutService 只有 2 个 fanout 循环，§5.5.5 未指定新的清理 Unit/角色/调度锁。若实施者直接删旧类而不移植新清理，**PG outbox 表无限增长**；若把旧清理 SQL 忘改，基线删掉 `published_at` 后会每轮 `42703`（代码在错误分支只打日志，`outbox_worker.go:246-248`，清理静默失败）。
  - **时间窗清理不看消费游标底线**：实测模拟游标 `c=5`（fanout 已卡在后面未读位置）后，按保留策略删除游标前方的 `seq=6..15` 共 10 行（模拟停机/卡滞超过 24h 后清理），随后运行正常 fanout：游标越过缺口，被删的 10 行物化数 = **0**，没有死信、没有游标错误、没有任何重同步信号。终稿的 fanout 算法只读现存行，无法区分“回滚空洞”和“未读行被清理”。
  - `outboxPending` 新公式（945）只减 `group_name='webhooks'` 的 `last_seq`，不看 `functions-triggers` 游标；清理删掉积压后 `outboxPending` 还直接归零，监控掩盖事故。
  - `clock_timestamp()` 默认在 **INSERT 时**取值而非 COMMIT 时取值：长事务在 T0 插入并拿到 `ingested_at=T0`，T0+23.5h 才 COMMIT，行刚对外可见 30 分钟就被 24h 清理删掉，远短于承诺的 1h 重放窗。
  - 客户端重放的 `EVENTS.RESUME_EXPIRED` 判定（`postgres_changes.go:141-153`）只看当前表内该 `(project_id, topic)` 的 `MIN(seq)`：
    - 若某 topic 的所有旧行都被删光（`oldest IS NULL`），函数直接返回 nil（不报错，`136-152` 注释和代码如此）。客户端携带早已被淘汰的 `since_seq` 重连，得到空集 `has_more=false`，漏掉曾经发生并已清理的变更，随后从下一条未来新 seq 开始消费。
    - 若因上述 `ingested_at` 提前于提交导致清理产生“中间空洞”（高位 seq 尚在、中间 seq 被删，`since_seq` 又不小于当前最小 seq），`since_seq < MIN(seq)` 判断同样漏报过期。
- **具体故障时序**：Fanout 因 H-06 卡死或某项目表锁死超过 24h → 清理任务按 `ingested_at` 删掉游标未读的事件 → 故障修复后游标直接跳到现存行继续跑，中间事件从未生成 webhook/invocation 也不写死信，且告警显示 `outboxPending=0`。另：普通 WS 用户停读 2 小时、期间某低频集合唯一几条历史全被清理且表空 → 重连带 `last_seq` 返回成功空集而非 `EVENTS.RESUME_EXPIRED`。
- **最小修复建议**：
  - 新建独立的 `OutboxJanitor` Unit（worker role，`pglock`/advisory lock 单实例执行）负责 outbox 和死信清理，并在终稿点名。
  - 清理必须同时满足 `时间超过保留窗` **且** `seq <= min(所有 event_fanout_cursors.last_seq) - 安全余量`（不可删除仍落后消费组的行；若落后超过硬上限，应停止清理并发 P0 告警，或先落盘/归档为死信）。
  - 为每个 `(project_id, topic)` 持久化 **`last_pruned_seq` 水位元数据**（清理同事务推进）：`checkChangesCursor` 改为 `sinceSeq < last_pruned_seq` 即返回 `ErrResumeExpired`，这样即使该集合行已清空或存在内部删洞，也能准确返回 `EVENTS.RESUME_EXPIRED`。
  - `outboxPending` 按各消费组游标分别报 lag，再取最大值，不要用单行 webhooks 掩盖 functions 组。

## H-08 `ListChanges` 改单只读 RR 事务治不了跨请求晚提交低 `seq`：实测客户端游标跨过 seq=11

- **严重度**：High（BUG-20 修复论据错误 + 增量数据静默漏读）
- **证据级别**：【实测复现】+【源码实证】
- **终稿主张**：§2 BUG-20（134）与 §5.5.5（948）把 `ListChanges` 改为单只读 `REPEATABLE READ` 事务作为漏低 `seq` 的修复；§5.5.5:950 又承认无状态 `GET :changes?since_seq=` 对悬挂事务不能 100% 不漏。
- **反证**：
  - 先看 BUG-20 对现有代码的多页判断是对的：`ListChanges` 在一次 RPC 内部循环多次 `scanChanges`（`postgres_changes.go:76-84`），每次独立 SELECT 各拿一个 READ COMMITTED 快照，确有跨批快照漂移。
  - 但改成“每个 RPC 一个 RR 事务”后，**客户端下一次 RPC 仍是新事务、且用上一页返回的最大 seq 作 `since_seq`**。只要第 1 个请求返回过较高 seq 而较低 seq 的事务尚未提交，第 2 个请求的 `WHERE seq > since_seq` 就会永久跳过它。SDK 在 `next_since_seq=0`（自然耗尽）时会回退用 `changes` 最后一条的 seq（`sdk/go/server/databases.go:447-453`），所以游标照样推进到高 seq。
  - **实测复现（真实 outbox identity 与 RR 只读事务）**：
    - 已提交 `seq=1..10`；Tlate 开启事务 INSERT 获 **`seq=11`** 未提交；另一连接 INSERT 提交 **`seq=12`**。
    - 第 1 次模拟 `ListChanges(since=10)`（`sql.LevelRepeatableRead, ReadOnly=true`，内跑 `MIN(seq)` 校验 + `WHERE seq > 10 ORDER BY seq LIMIT 500`）返回 `[12]`，`hasMore=false`，SDK 游标回退值为 **`12`**。
    - Tlate `COMMIT`（seq=11 现在已提交可见）。
    - 第 2 次调用 `since=12`：`checkChangesCursor` 因 `MIN(seq)=1` 通过（不报 RESUME_EXPIRED），扫描 `seq > 12` 返回 **`[]`**。**seq=11 永远不再出现。**
  - §5.5.5:949 把 outbox flush 移到 commit 前只是缩短“取号→提交”间隔，不能消除两个并发事务都在 commit 前 flush 时 T2 先提交的相对顺序。
- **具体故障时序**：移动端/Web 客户端用 `ListChanges` 做离线补偿同步 → 拉一批拿到最大 seq=12 → 下一页之前挂起的事务 11 提交 → 客户端以 12 续拉 → 文档 11 的变更永远漏同步；若期间文档 11 未再产生更新，本地副本长期停留在旧状态且无任何 RESUME_EXPIRED 提示。
- **最小修复建议**：不要宣称 RR 修复跨请求不丢。补偿 API 必须改成**服务端带重叠下界 + 客户端 `event_id` 去重**的续传协议（例如 `ListChanges` 请求新增 `overlap_seq` 或 SDK 续传固定 `effectiveSince = lastReturnedSeq - K`），并用 H-07 的持久化 `last_pruned_seq` 做过期判断；对一致性敏感场景按终稿 950 自己写的建议提供定期全量对账。B-02 的在途事务地平线若实现，也可同时用于限制 `ListChanges` 的可见上界 `maxSafeSeq`，使游标不推进到仍在途的低 seq 之后。

## H-09 纯索引批并非全或无却与机器契约 `request_notes` 冲突；超时/取消路径留 `building` 且错误响应带不回 `Collection`

- **严重度**：High（契约自相矛盾 + 状态机悬挂 + 部分提交重试混乱）
- **证据级别**：【源码实证】+【逻辑推演】
- **终稿主张**：
  - §5.4.1（870–872）纯索引批 1~32 项逐 `create_index` 走两阶段 CIC，公开 RPC **同步等待到 `active`/`failed` 终态**才返回；若某项 failed，“整次调用返回错误及当前最新 `Collection` 状态或错误详情”；`Index` proto 不加 `status`。
  - **机器契约** `docs/design/api-v1-target-contract.json`（第 916 行）同一 RPC `ApplySchemaChanges.request_notes` 写的是：**`应用后完整 Collection（单事务原子顺序执行，失败全回滚）`**。
  - §4.4.3 proto 片段（717–724）只有 `changes` 的 `min_items=1, max_items=32`，没有禁混批的 message-level CEL；§5.4.1:852 说混批由执行器直接返回 `InvalidArgument`。
- **反证与故障链**：
  1. 纯索引批 `[create_index A, create_index B]` 中 A 的 CIC 已提交物理索引并在事务 B 标 `active`，随后 B 因重复值/锁超时失败：整次 RPC 报错，但 A 不会回滚。这与 JSON `request_notes`“失败全回滚”正面冲突（若下游按 JSON 自动生成 proto 注释、文档或 SDK 契约测试，会按原子批写错误预期）。
  2. “返回错误及当前最新 `Collection`”在标准 gRPC 调用中**给不到成功响应消息**：非 OK status 时 `resp` 为 nil，调用方只拿到 `status.Error`。除非把 `Collection` 塞进 `google.rpc.Status` details（终稿没设计），否则调用方必须再发一次 `GetCollection` 猜测哪些子项已生效。
  3. **同步等终态与已有 `CreateIndex` 取消路径冲突**：现有 `CreateIndex`（`postgres_collection_ddl.go:484-495`）在 `createIndexConcurrently` 返回 err 后，用**同一个 `ctx`** 调 `indexSetStatus(..., failed)`。如果 err 是客户端断连、Go ctx deadline 或 `pgdriver` 60s `ReadTimeout`（`internal/infra/clients/database.go:99`）导致的，`ctx` 已取消/超时，事务 B 和清理 DROP 大概率立即失败（源码只 `slog.Error` 后忽略 `dropErr`/`markErr`）→ catalog 里留下 **`status=building`**，而调用方已收到失败返回。
  4. CIC 本身只设了 `lock_timeout=2s`（`postgres_online_ddl.go:39-45,202`），**没有 `statement_timeout`**；建大表索引超过 60s 时，客户端 socket `ReadTimeout=60s` 先到，触发上面的取消链，服务端 CIC 还可能继续在跑，与紧接着的重试/清理 DROP 互相打架（B-03 实测过同名并发冲突/死锁）。
  5. 混批禁则只靠 handler 内存预检：若实现者在纯属性事务里先跑了几项属性变更后才检查到混批（违反 852 顺序但 proto 无 CEL 强制），单事务回滚可兜底属性；反过来若混批检查放在某些前置 catalog 变更之后且已提交，就没有干净语义。`SchemaChange.change` oneof 在片段里也未标 `(buf.validate.field).required = true`，客户端可发送 `[{}]` 空分支，契约未定义行为。
- **最小修复建议**：
  - 立刻同步修改 JSON `request_notes`、proto 注释和文档，统一写成“属性纯批单事务全或无；索引纯批逐项独立提交、失败即停止后续项并返回已完成项明细，整体非原子”，并在 proto 增加 message CEL 校验禁混批与每个 `SchemaChange` oneof 必填（`has()` 校验）。
  - 响应契约不要口头承诺“错误时带最新 Collection”；要么统一用结构化错误详情携带 per-index outcome，要么在 RPC 文档明确要求失败后调 `GetCollection`（且 `GetCollection` 必须如实反映失败项，见 H-10）。
  - CIC 超时/失败后的状态落账与清理必须使用独立的 `context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)`；给 CIC 连接显式设置与服务端匹配的 `statement_timeout` 并处理超 60s 构建的连接读超时（否则大表 CIC 永远过不了 60s）。

## H-10 `Index` 不带 status 但 `GetCollection` 原样返回 failed/building 项：Runbook 会把失败索引误判已存在并 skip

- **严重度**：High（声明式对账失真、坏索引长期假上线）
- **证据级别**：【源码实证】
- **终稿主张**：
  - §5.4.1（870–872）：`domain Index.Status` 保留内部恢复用，公开 `Index` proto **不加 `status`**；同步返回的 `Collection.indexes` 均为已生效索引。
  - §6.4 第 9 行（1189）Runbook `create_index`：`Find` 从 `GetCollection` 的 `indexes[]` 按 `id` 找，复用 `compareRunbookIndex`，并特别声称“`compareRunbookIndex` 本来就不比较 `building`，因此内部 CIC 中间态对 Runbook **零影响**”。
- **反证（现有映射与 Runbook 代码）**：
  - 失败索引条目**不会被移出 `catalog_collections.indexes`**：`indexSetStatus`（`postgres_online_ddl.go:310-317`）只是原地修改匹配项的 `Status` 为 `failed`，然后写回整个 JSONB 数组。
  - `mapCollectionRow` 对 `m.Indexes` 直接 `decodeIndexes` 后 `c.Indexes = idxs`（`postgres_collection_ddl.go:1122-1126`）；API 映射 `mapCollection` 在 `internal/api/servergrpc/databases.go:977-988` **for 遍历所有 `c.Indexes` 全部 append 到 proto `out.Indexes`**，没有任何 `StatusOrDefault() == active` 过滤（对比上面 `Attributes` 有 status 字段，而 Index 没有可投影的 status）。`GetCollection` 走同一映射。
  - Runbook 现有 `ensureIndex` 流程（`internal/pkg/runbook/runbook_reconcile.go:1216-1231`，终稿声明复用这套语义）：
    `if online := runbookFindIndex(coll, id); online != nil { if diffs := compareRunbookIndex(...); len(diffs)>0 { drift } ; return "skipped", nil }`。
  - 因此一旦 catalog `indexes` 里留下 `failed` 或崩溃残留的 `building` 条目（终稿特意保留这两个状态供恢复），`GetCollection` 就会把它当成普通 `Index` 输出；Runbook 下一次执行看到同 `id`、字段比较相等，直接返回 **`"skipped"`（Runbook step 成功）**，而物理索引根本不存在或 `indisvalid=false`！终稿 1189 那句“不比较 building 对 Runbook 零影响”把状态可见性缺失当成了优点。
- **附带 reconcile 放大器（同文件源码）**：
  - `schema_reconcile.go:369-372` 对所有 `failed` 条目每轮**自动重试重建**（`attempt(DriftFailedRebuilt...)`），并不区分“唯一约束重复数据”这种永久确定性失败；如果 `repair`/reconcile 被定期调用，会与返回给调用方的“failed 终态”打架，反复触发昂贵的清理和 CIC。
  - `building` 是否超时的判据是整行 `catalog_collections.updated_at`（`schema_reconcile.go:32-36,311`），而不是该索引项的独立时间戳。任何无关的软删属性、加列、其他索引成功都会刷新整行 `updated_at`（§5.4.1:862 每次成功批都 `UPDATE catalog_collections`），导致真正卡死的 `building` 条目**永不超时**；反之一条跑了很久的正常大表 CIC，若 30min 窗口内发生过别的 DDL 看似问题方向相反——但只要无关 DDL 停手 30min 后该 CIC 若仍在跑（未受 60s/statement_timeout 限制或异步通道触发），reconcile 会把仍在运行的 `building` 当僵尸清理重建。更常见结果是前者：卡死项一直被无关 `updated_at` 刷新而永不收敛。
- **具体故障时序**：Runbook 声明 `create_index` → 首次 CIC 因数据重复失败，catalog 写入 `status=failed` 的同名条目 → 用户清理了业务重复数据后重新执行 Runbook 期望补齐索引 → Runbook `GetCollection` 看到该 `id` 已存在且字段匹配 → 直接返回 `skipped` 并把 Runbook step 记为成功，索引物理上永远没有建出来。
- **最小修复建议**：
  - 既然决定 `Index` proto 不暴露 `status`，公开 `Collection.indexes` 和 `GetCollection` 的映射就**必须只输出 `StatusOrDefault()==active` 且物理生效的索引**（终稿 872 对同步返回做的承诺推广到 `GetCollection`）；`building`/`failed` 信息只放在内部恢复表或专用运维诊断接口中。更干净的做法是把 `building/failed` 从 `catalog_collections.indexes` JSONB 拆到独立的内部 `catalog_index_operations` 表，物理生效后才写入 `indexes`，彻底杜绝混读。
  - Runbook `ensureIndex` 对同步 RPC 失败不要先依赖 `Find` 短路；重入时内部 RPC 能处理非 active 重试，而 Runbook 不能先 skip。reconcile 对 `failed` 默认只报告不自动重建（除非显式 `repair` 请求），`building` 超时判定使用每项操作独立 `started_at` 并先核实 `pg_stat_activity` 是否仍有对应 CIC 会话。

## H-11 `delete_index` 未定义在线删除通道：若复用 `DeleteIndex` 即事务内普通 `DROP INDEX`（`ACCESS EXCLUSIVE` 阻塞全表读写）

- **严重度**：High
- **证据级别**：【源码实证】+【实测复现】（普通 DROP INDEX 锁阻塞）
- **终稿主张**：§5.4.1 标题与第 3 点（869）把“纯索引批”统称“走在线 CIC”，第 1 点禁属性/索引混批的理由是“CIC 必须在事务外执行，混批无法给出干净 ACID”；但第 3 点 870 行只详细描述了 `create_index`，**没有给 `delete_index` 的执行规则**（是否用 `DROP INDEX CONCURRENTLY`、catalog 如何回写、失败如何对账）。Q-07（1239）同样写“索引纯批 CIC”。
- **反证**：
  - `CREATE INDEX CONCURRENTLY` 的语法不能直接套用到删除。PostgreSQL 在线删除索引对应的是 **`DROP INDEX CONCURRENTLY`**，它同样**不能在显式事务块中运行**（终稿通篇写“CIC 不能在事务内”，但删除的 DCIC 约束没有被提出）。
  - 现有 `DeleteIndex`（`internal/infra/documentdb/postgres_permissions.go:864-905`）把 `DROP INDEX IF EXISTS ...`（普通、无 `CONCURRENTLY`）和 `UPDATE catalog_collections` 放进 **`p.db.RunInTx` 同一个事务**里执行。普通 `DROP INDEX` 对底层表取 **`ACCESS EXCLUSIVE` 锁**。
  - 实测（隔离 PG）：事务先 `SELECT` 持有表锁未提交，另会话执行普通 `DROP INDEX idx_drop_t` → `pg_locks` 观测其等待锁模式为 `AccessExclusiveLock`；此时并发 `INSERT INTO drop_t` 也被阻塞（500ms 后仍在等待，直到原事务回滚后才完成）。在在线业务表上若 DROP 排在长查询之后，后续 SELECT 也会排进锁队列（同 M-02 机制）。
  - 如果把 `DeleteIndex` 放进纯索引批的事务 A/B 之间直接调用，还可能在 `withOwnerTx` 外层事务中触发 `DROP INDEX CONCURRENTLY` 报 `25001`，或普通 DROP 直接阻塞线上读写。批内第 1 项索引删成功、第 2 项失败时同样部分提交，且 catalog 元数据与物理索引删除顺序必须与创建不同（先删物理还是先删元数据，崩溃恢复方向相反）。
- **最小修复建议**：为 `delete_index` 明确单列规则：在事务外独立连接上执行 `DROP INDEX CONCURRENTLY IF EXISTS`（设置短 `lock_timeout` 重试），删除成功后再用短事务更新 `catalog_collections.indexes`（删除场景 catalog 晚于物理提交造成的短暂漂移可由幂等重试吸收）；若要求删除也事务内，必须在文档承认会短暂取排他锁并设置 `lock_timeout`，不能笼统挂“在线 CIC”名头。

---

# Medium

## M-01 `roles_sig` 的 180s TTL 用 `now()` 比较：实测过期 2 秒后，同事务内 `tw_roles()` 依然返回角色

- **严重度**：Medium（安全模型解释错误；`tw_sig_match` 与 Go/终稿注释假设不符）
- **证据级别**：【实测复现】+【源码实证】
- **终稿主张**：§5.2（821）称 `previous` 只覆盖旧 Pod 剩余生命周期，“exp 在事务注入时固定为 `now+180s` 的在途签名尾巴……到期自然失效（000004 先判 `exp >= now`）”；`internal/infra/clients/tx.go:166-172` 的注释更明确声称超过 180s 后“后半段每条语句的 `tw_roles()` 验签过期 → 零角色 fail-closed”。
- **反证（实测）**：`000004_rbac_rls_roles_sig.up.sql:98` 的过期判断是 `(sig.exp)::bigint >= (EXTRACT(epoch FROM now()))::bigint`。在 PostgreSQL 中 `now()` = `transaction_timestamp()`，**同一事务从开始到结束是常量**（实测不随 `pg_sleep` 改变），不是墙钟。
  - 实测在同一事务 `BEGIN` 中注入 `exp = clock_timestamp()+2s` 的有效签名：`T0` 查 `tw_roles()` 为 `{ttlrole}`；执行 `SELECT pg_sleep(4)` 后墙钟已超过 `exp` 约 2 秒，`now()` 仍等于 T0，再查 `tw_roles()` **依然返回 `{ttlrole}`**。
- **具体影响（双向都错）**：
  1. 安全上：一个已打开的恶意/失控长事务（或连接泄漏长期不提交的 idle 事务）在 TTL 到期后仍可无限期使用当时注入的 `app.roles` 和 `app.tenant`（只要密钥本身没被移出 `tw_secrets`），TTL 并不是事务内 180s 强制断权。
  2. 设计上：终稿/`tx.go` 担心的“长事务跑到 180s 后语句陆续 fail-closed”在当前 SQL 下**根本不会发生**，所以相关注释和容量推算是误诊；将来若有人按文字建议把 TTL 从 180s 调小来“加快回收”，也不会达到效果，反而会影响“新事务开启”边界。
- **最小修复建议**：明确二选一并测试：若要墙钟 TTL 严格生效，把 000004/基线中比较时钟改成 `clock_timestamp()`，并配套事务最大时长 < TTL（或事务内定期刷新本地重新签发的 sig），同时验证过期时各查询是明确报会话/权限错误而非静默返回空集误导业务；若接受 TTL 只用于“进入事务时的准入校验”，就保留 `now()` 并删改所有“长事务中途到期自动失效”的错误文案。

## M-02 属性批 `lock_timeout=5s` 仍会形成锁队列堆积与重试雪崩；`allow_rewrite=true` 在 45s 上限内可能必败

- **严重度**：Medium
- **证据级别**：【实测复现】+【逻辑推演】
- **终稿主张**：§5.4.1（854–862）属性纯批单事务，`lock_timeout=5s`、`statement_timeout=45s`，`pg_advisory_xact_lock` + catalog `FOR UPDATE`，失败全回滚；Q-26（1265）>500 万行类型转换需显式 `allow_rewrite=true`，配合 `lock_timeout=5s`。
- **反证（实测锁队列）**：`lock_timeout` 只决定**自己等锁多久后放弃**，不改变 PostgreSQL 锁管理器的排队顺序。实测：事务 A 对表持普通 `SELECT`（`AccessShareLock`）不提交；事务 B 执行 `SET LOCAL lock_timeout='5s'` 后 `ALTER TABLE ... ADD COLUMN`（请求 `AccessExclusiveLock`）排在 A 后；随后普通业务 `SELECT` 到来，`pg_blocking_pids(SELECT_pid)` 实测返回 **`{ALTER_pid}`**——即便当前持锁的是普通 SELECT，后来的 SELECT 也被排在对它并不冲突的 A 后、只因为前面排着申请排他锁的 ALTER B。直到约 5s 后 B 报 `lock timeout` 回滚，SELECT 才放行。
  - 若客户端/Runbook 收到 `DeadlineExceeded`/`lock timeout` 后自动每 5s 重试同一批，每次重试都让业务 SELECT/INSERT 在 B 排队期间被堵 5s，形成周期性锁车队雪崩。`pg_advisory_xact_lock` 虽可拦同一集合的 schema 变更，却拦不住正在跑业务 SQL 的普通事务持有 `AccessShareLock`。
  - `optional→required` 先 `SELECT ... WHERE col IS NULL LIMIT 1` 预检（868）在 READ COMMITTED 下只能减少无谓扫描，不能代替原子 `SET NOT NULL` 的最终校验（并发 INSERT NULL 仍可发生在预检后），最终失败会干净回滚（这点未攻破），但大表并发 NULL 少时也会在锁队列里等完 5s 并扫表。
  - `allow_rewrite=true` 只允许用户跨过 500 万行软确认阈值，**45s `statement_timeout` 并不会因此放宽**。对数百万行执行 `ALTER TYPE USING` 全表重写一旦超过 45s 就被服务端取消，之前写入的临时重写文件和持锁等待全部作废；多几次客户端重试就是反复全表 IO 与周期性写停服。§6.3 又把 CLI 直连 DB 清掉，DBA 反而失去在维护窗口用长 `statement_timeout` 手工跑同一条收敛 SQL 的 CLI 通道（只能手写 psql）。
- **最小修复建议**：区分“锁等待超时”与“DDL 执行超时”：DDL 只允许极短等待（如 1–2s）+ 有上限（最多 1–2 次）带随机抖动的服务端有界退避，不在后台无限 5s 周期重试；明确告诉客户端错误是“未执行/已回滚”。`allow_rewrite=true` 必须绑定离线/维护窗口专用执行路径和独立更长（或显式无）`statement_timeout` 预算，不能复用 45s 同步 HTTP/RPC 预算；保留一条受审计的运维 SQL 执行手册供 DBA 在停写窗口手工执行。

## M-03 实时三层去重（Tailer 20k LRU + Hub 32768 map + SDK 10k LRU）并不能兑现 Q-27 的“不丢不重”

- **严重度**：Medium
- **证据级别**：【源码实证】+【逻辑推演】
- **终稿主张**：§5.5.5（944–947）`RealtimeTailer` 用 `seenEventIDs` **20,000 容量 LRU** 去重，`Hub` `dedupMax` 提至 **32,768**；Q-27 A（1266）给双 SDK 加约 1 万容量有界 LRU，声称“上线后 WS 重连重放与 overlap 补投**完全闭环、可安全放大重叠窗**”，推荐不丢不重体验。
- **反证（源码）**：`internal/infra/realtime/hub.go:235-265` 的 `markSeen` **不是真 LRU**，而是固定容量 map + 满了只删除 `now.Sub(t) > 5min` 的过期项；若 32,768 个 ID 全在 5 分钟窗口内活跃，代码走 **`if len(h.dedup) >= dedupMax { return true }`（250–262 行）——把当前新 `eventID` 视为首次出现，但不把它登记进 map**。32,768 / 300s ≈ **109.2 个事件/秒**，在全局多项目/多集合实例上这只是极普通的负载，不是天文洪峰。
  - 一旦超过约 109 ev/s 持续 5 分钟，大量新事件根本进不了 Hub 去重表；此时 Tailer 的任何 overlap 回扫重复项若也不在 Tailer 自己的 20k 窗口内，就会再次调用 `Hub.Dispatch` 造成二次扇出。
  - Tailer 的 20k LRU 按本轮返回顺序先查旧 overlap 再读新行：若两次轮询之间产生了远超 20k 的新事件（例如 LISTEN 断线重连、1s 兜底 tick 前大事务瞬间提交数万行），overlap 窗口头部事件在下一轮到达前已挤出 20k；此时若 Hub 的 32,768 也已满（高吞吐下必然满），两层同时失守。客户端 10k LRU 在收到 >10k 个交错事件后也淘汰得比重放窗口快，重连后同样会收到重复事件并再次插入前端列表/触发回调。
- **最小修复建议**：明确 WS 推送契约是 **at-least-once**（前端 reducer 对 `event_id` 幂等、按文档版本/时间处理乱序），删除 Q-27“完全闭环不丢不重”的措辞；若保留服务端去重，把 Hub 的满时 `return true` 不登记行为改为真正的 O(1) LRU（淘汰最老 ID 并登记新 ID），容量按峰值速率×窗口计算并加命中率指标；SDK 端按订阅 channel 维护有界去重集合并给出窗口大小边界。

## M-04 死信表缺 `seq` 且 `payload` 内 `Seq` 为 0：`ReplayDeadLetter` 重驱后事件轴序号丢失；监控漏看第二组游标

- **严重度**：Medium
- **证据级别**：【源码实证】
- **终稿主张**：§5.5.6（954–955）死信表保持 `event_id` 单 PK 与原列不动；`ReplayDeadLetter` 锁死信行 → **反序列化原 `Envelope`** → 同事务对两组 `MaterializeSingleEvent(txCtx, env)` → 删除死信行。
- **反证（源码）**：
  - `000002_events_outbox.up.sql:31-41` 的 `document_events_outbox_dead` **没有 `seq` 列**（只有 `event_id, project_id, topic, payload, attempts, last_error, failed_at, created_at, channel`）。
  - outbox 写入顺序（`internal/infra/events/outbox.go:45-82`）是先 `marshalEnvelope(ev)` 序列化进 `payload`，再 INSERT 时由数据库生成 `seq`；`seq` 不会自动写回已序列化的 JSON。现有 `OutboxWorker.dispatch` 是在搬运时才从行 `row.Seq` 回填 `ev.Seq`（见 `outbox_worker_test.go` 对 `EnqueueCarriesSeq` 的断言），fanout 正常路径也是 SELECT 出 `row.Seq` 后手工回填 `ev.Seq`（终稿 944 也专门写了“回填 `ev.Seq`”）。
  - 因此毒消息写入死信时保存的 `payload` 里 `seq` 通常为 **0**；`ReplayDeadLetter` 只反序列化 `payload` 而不联查原 outbox 行补 `seq`，重驱生成的 `EventAxis.Seq` 与 CloudEvent `twseq` 就是 **0**（原 outbox 行若已被 24h 清理，原 seq 永久无从找回）。同时重驱直接物化业务行、不再产生新 outbox 记录，实时 WS 和 `:changes` 不会感知这次补偿事件。
  - 另外 `outboxPending`（945）只看 `webhooks` 游标，不看 `functions-triggers`，死信与积压监控失真（已部分并入 H-07，此处侧重重放载荷序号）。
- **最小修复建议**：重放死信时在事务内先按 `event_id` 从 `document_events_outbox` 查原 `seq` 回填 `env.Seq`；查不到（已清理）时在重放审计字段明确标记 `seq_unavailable` 而不是静默填 0，或在死信记录写入时把 `row.Seq` 一并保存到 payload/新审计元数据（不改死信 PK 也可以给 JSON 信封或新增非主键列做扩展）。死信重放若涉及数据可见性，应明确是否触发一条补偿审计事件，而不是让外部系统看到 `twseq=0`。

## M-05 §2 “20 条已证实生产缺陷”抽样复核（抽 8 条 DB/事件/事务相关项）：5 条成立、1 条半误诊、1 条机制写错、1 条是已修复历史问题

- **严重度**：Medium（误诊导致基线方案治疗方向偏移、阶段 0 验收误判）
- **证据级别**：【源码实证】（部分交叉引用前述实测）

| BUG | 复核结论 | 源码证据与偏差 |
|---|---|---|
| **BUG-03** `tw_set_document_acl` 只查可读越权 | **成立（P0）** | `000004_rbac_rls_roles_sig.up.sql:272-281` 确实只调 `tw_visible`（read/update/delete 任一可见）就执行 UPDATE `_acl`，且 `288` 把 EXECUTE 授给 `tw_app`。改 update 权限谓词方向正确；注意 `n=0` 同时包含“行不存在、跨租户、不可读、无写权”，Go 侧全部映射成 `PermissionDenied` 会把不存在的文档也报 403（安全上可接受但需写明，别当 NotFound）。 |
| **BUG-04** 失败收尾用已取消 ctx + 吞错导致 XACK 丢任务 | **成立（P0），且终稿漏列同函数另外两处吞错** | `invocations.go:466-473` 用超时 `runCtx` 跑 `runInvocation`，`failInvocation` 在 `323` 用该 ctx 更新 DB，失败返回 uerr 后被 `ProcessInvocation` 在 `470-473` 直接 `return nil` 吞掉；`worker/worker.go:339,368` 拿到 nil 就 `ackDone()`。除终稿点名的 `failInvocation` 外，`invocations.go:448,455`（函数已删/无 TargetURL）也是 `_ = f.repo.UpdateInvocation(ctx, rec)` 吞掉 DB 错后 `return nil`——DB 抖动时同样 ACK 把卡 `running` 的调用丢给超时孤儿标 failed、不再执行。终稿 BUG-04 修复点必须把这两处一并改为写库失败向上返回 error 且不 ACK。 |
| **BUG-05** 事件触发函数无幂等键 | **成立（P0）** | `worker/event_triggers.go:402-416` 构造 `InvokeTriggerCommand` 确实未设置 `IdempotencyKey`；`000016:29-31` 部分唯一索引只约束 `client_idempotency_key <> ''`。代码注释（`event_triggers.go:54`）说“由 event_id/seq 幂等吸收”确实没有 DB 唯一约束兜底。 |
| **BUG-06** 建行失败仍 ACK 并推进全局 maxSeq | **成立（P0），代码自身注释也误导** | `worker/webhook_events.go:282-284` 注释声称失败“延迟至停机补投路径”，实际 `deliver/enqueue` 失败只打日志（334–338），`processEntry` 照样返回 `ev.Seq`（279），调用方 `205–221` 把所有 `msg.ID` 都放进 `XAck` 并推进 `maxSeq`。批内第 1 条成功（seq 200）第 2 条失败（seq 199）时，Lua 单调 max 把水位推到 200，补投区间 `(W,F]` 也不会补 199。终稿物化同事务推进游标确实能治根。 |
| **BUG-07** `SweepIdleGroups` 无白名单误删他业务组、`$` 重建漏区间 | **部分误诊：范围夸大且重建 ID 写错** | 代码 `internal/infra/realtime/stream.go:23,81` 固定只对 `shared.EventsStream`（`torchwood:events`）执行 `XInfoGroups`，**不可能误删其他 Redis Stream（如函数执行队列）上的消费组**；它还有 consumer idle、PEL idle 和落后 stream head 三重检查（94–113, 139–158），正常活跃的 webhooks/functions 组不会删。且 Stream 遇到 NOGROUP 时 `webhook_events.go:160-163` 和 `event_triggers.go:221-223` 实际调用的是 **`ensureGroup(ctx, "0")`**（从头重放），不是 BUG-07 所写的 `$`；只有启动 `Run` 首建组才用 `$`。仍建议加 `rtinst-` 组名白名单防同 Stream 共享组在极端无 consumer 时被误删，但论据应按真实代码改写。 |
| **BUG-10** CIC 会话 `lock_timeout` 泄漏回池 | **BUG 成立；终稿给的两个修法实测错误** | `postgres_online_ddl.go:201-211` 只 `RESET ROLE` 不重置 `lock_timeout` 属实，pgdriver 池实测归还后 `lock_timeout=2s` 残留；但修法 `SET LOCAL`（事务外不持续）和 `RESET ALL`（清不掉 `SET ROLE`）均会造成 H-03 的更严重问题。 |
| **BUG-19** TS 不发 `last_seq`、Hub 4096 去重被挤穿 | **BUG 成立；建议容量仍不能兑现不丢不重** | `sdk/typescript/src/client/realtime.ts` 全文 grep 不到 `last_seq`；`hub.go:18` `dedupMax=4096` 且满时拒登记新 ID（250–262），13.6 ev/s 数学正确。提到 32768 只是把阈值抬到 ~109 ev/s，Q-27“完全闭环”承诺过头（见 M-03）。 |
| **BUG-20** `ListChanges` 跨快照 + `internal_id` 被 bun `SET DEFAULT` 烧号 | **前半成立；后半是已修复的历史事故，误诊为现存 Bug；RR 治不了跨请求漏号** | `ListChanges` 单次 RPC 内多轮扫描确实跨快照（`postgres_changes.go:76-84`），但改单 RR 解决不了下一 RPC 游标跳过低 seq（H-08 实测）。而 `internal_id` 当前已有 `skipupdate` 防线（`internal/infra/bun/model/project.go:14-19`），更新仓储只用列白名单 `.Column("name","description","registration_policy","updated_at")`（`internal/infra/bun/bunrepo/project_repo.go:102-111`），并已有事故回归测试 `project_repo_internal_id_test.go` 和 `project_repo_sqlshape_test.go` 钉死 SQL 不含 `internal_id`。2026-09-08 烧号事故是真实历史，但把它列成当前代码“已证实生产缺陷”并据此加静默吞值触发器，论据失真。 |

## M-06 `MIGRATE_DSN` 是否等于运行 DSN 只做字符串不等比较，且密钥 Job 无跨进程互斥

- **严重度**：Medium
- **证据级别**：【源码实证】+【逻辑推演】
- **终稿主张**：§5.2（801–802）`roles-sig-sync` 强制 `MIGRATE_DSN` 非空且“启动断言它不等于 `data.database.source`——绝不回退”；Job 用 30s ctx 调 `SyncRolesSigKey`（4 条 SQL 包进显式 `db.RunInTx`）。
- **反证与故障时序**：
  - 字符串不等比较非常弱：`postgres://u:p@host:5432/db` 与 `postgres://u:p@host:5432/db?sslmode=disable`、大小写/别名主机名、URL 编码差异都会让字符串不等但实际连到**同一个 runtime authenticator 账号**。如果运维只是用不同 query 参数写了同一个 authenticator DSN，断言放行，随后 Job 写 `tw_secrets` 被权限拒绝（安全底线靠 REVOKE 守住，但 CI 看到误导性失败原因而非“你给的还是运行 DSN”）。反过来 owner 的 `postgres://` 与 `postgresql://` scheme 差异也可能绕过或误杀。正确做法是连接后查 `current_user`、`SELECT rolsuper FROM pg_roles` 并实际探测对 `tw_secrets` 的 owner/写权限（Job 本来就要写，权限探测可放在事务内报错清晰化）。
  - 多个并发 Job（例如 Helm hook 与人工重跑同时执行）用同一 ctx 并发跑 4 条 DML：终稿从当前 `tx.go` 的简单协议单隐式事务改为显式 `RunInTx` 四条语句后，没有 `pg_advisory_xact_lock` 或 `SERIALIZABLE` 隔离。若初始表无 current（例如被人手工清空 current 行），两个并发 Job 在 `WHERE NOT EXISTS` 上都读到无 current，会同时尝试 INSERT → 一个撞主键 `23505`；若并发目标 key 不同（两个 CI 流水线用不同配置），后提交者覆盖先提交者而前一批新 Pod 可能仍拿着先提交的密钥启动。虽然部分唯一索引能防止出现两行 current，但 Job 会以 `23505` 偶发失败，在 `depends_on` / Helm hook 重试逻辑不完备时卡住部署。
- **最小修复建议**：Job 启动时做连接身份校验（不是字符串比较）；`SyncRolesSigKey` 在事务第一条执行 `SELECT pg_advisory_xact_lock(<固定 int4>, <固定 int4>)` 串行化所有密钥同步，并将 SQL 写为幂等可重入；CI/Helm 保证 Job 名唯一或同锁串行。

---

# Low

## L-01 通用 `tw_immutable_column()` 硬编码 `NEW.internal_id`，注释建议挂多表容易误挂；序列未 `OWNED BY`

- **严重度**：Low
- **证据级别**：【源码实证】+【逻辑推演】
- **终稿主张**：§5.1（775–791）给出通用触发器函数 `tw_immutable_column()`（内部直接引用 `NEW.internal_id` / `OLD.internal_id`），注释写“在各含 `internal_id` 的项目引用表/或 `projects` 本表按需挂载”，正文末尾又澄清按根因挂在 `projects`。
- **反证与后果**：PL/pgSQL 对 `NEW.internal_id` 的字段解析发生在触发器实际触发时；若实施者照注释把该函数挂到没有 `internal_id` 列的项目引用表上，**每次 UPDATE 都抛 `record "new" has no field "internal_id"`**，直接阻断业务更新。另外序列不设 `OWNED BY projects.internal_id`（775）使 DROP/重建表不会自动清理或归属该序列（虽是刻意设计，但需要运维文档明确序列生命周期由迁移管理），且触发器选择“静默保持旧值”会把任何真实尝试修正 `internal_id` 的运维 SQL 也静默吞掉并返回成功——事故场景下这是用“看似成功”掩盖问题。由于 BUG-20 当前代码已有 `skipupdate` + 列白名单，防御触发器只需挂 `public.projects` 一处。
- **最小修复建议**：函数改名为 `tw_projects_internal_id_immutable()` 并注释严禁挂其他表；挂载点只写 `public.projects`；如给运维提供改值逃生口，要求显式会话 GUC 开关（默认关闭）而不是无条件静默吞值，序列显式 `OWNED BY public.projects.internal_id` 并保留非 identity `DEFAULT nextval` 避免 bun 特判。

## L-02 `SchemaChange` oneof 未声明 `required`，空 `{}` 元素在契约中无定义

- **严重度**：Low
- **证据级别**：【源码实证】
- **终稿主张**：§4.4.3（717–735）`ApplySchemaChangesRequest.changes` 限制 1~32 项，`SchemaChange` 是 7 分支 `oneof change`，但未加 `(buf.validate.field).required = true`；§5.4.1 只说 `changes` 1~32 项和混批校验。
- **反证与后果**：proto3 `oneof` 字段在 buf.validate 中不自动必填，客户端可以合法通过 CEL 发送 `changes: [{}]`（或 32 个全空对象）。如果 handler 预演 `switch change := c.Change.(type)` 没有 `default` 分支，可能把空项当“零变更”忽略但仍在末尾递增 `ddl_seq`、触发 catalog 缓存广播，或者 panic；不同 handler 实现漂移。
- **最小修复建议**：在 `SchemaChange` 的 `oneof` 上加 `(buf.validate.field).required = true`，并在服务端预演循环显式拒绝未知/空分支。

---

# 已尝试但未攻破的面（正向核验结果）

1. **`CREATE ROLE IF NOT EXISTS` 语法雷在当前 SQL 中不存在**：当前 `000004:16-31` 没有用 PG 不支持的 `CREATE ROLE IF NOT EXISTS`，而是 PL/pgSQL 子块捕获 `duplicate_object`。在**集群 superuser**身份下跨库重放，同名角色确实能被容错（这部分未攻破）。真正的失败面是非 superuser 的 CREATEROLE/BYPASSRLS/ADMIN OPTION 权限与共享集群 bootstrap（见 H-02），而不是语法本身。
2. **事务内 `SET LOCAL` + `set_config(..., true)` 的常规池化路径实测无残留**：`clients/tx.go:138-139` 把 `SET LOCAL ROLE` 和三个 GUC 都放在显式 `RunInTx` 内，事务 COMMIT/ROLLBACK 后角色和 GUC 自动失效；`InjectExecIdentity` 对 `RoleApp/RoleOwner/RoleSystem` 白名单校验拒绝任意角色名拼接（`tx.go:115-119`），`app.roles` 用 `?` 参数传值。在事务内报错进入 `25P02` 后，任何后续 SQL（包括想执行 `RESET ROLE` 或重试查询）都会被 PG 拒绝，必须直接 ROLLBACK 外层事务——终稿 §5.3.1:840 对此纪律的认识是正确的。只有“事务外 session SET / CIC 清理不当”才会泄漏回池（H-03）。
3. **运行期 Go 代码确实没有直接读 `tw_secrets` 的业务路径**：全仓非测试 Go 文件 grep `tw_secrets`，唯一执行 SQL 读写处是 `clients/tx.go` 的 `SyncRolesSigKey`（部署期 owner Job 专用），其余全是注释；运行签名使用进程内 `RolesSigKeyHex()`（`tx.go:137,204-207`）。砍掉 authenticator 对 `tw_secrets` 的权限不会让运行签名崩溃。实测 `tw_authenticator` 在未执行额外 GRANT 时对 `tw_secrets` 无表权限；`tw_sig_match()` 在 `SET LOCAL ROLE tw_system` 下能正确返回真假。
4. **PreStart 自检用“本地派生钥签新签名 + 调 `tw_sig_match`”的思路本身可行**：用 Go 完全相同的派生算法（`HMAC-SHA256(master, "tw-roles-guc-v1")` 得 hex，再用 `keyHex` 字符串字节做 HMAC）生成 `exp|mac`，按终稿 SQL `SET LOCAL ROLE tw_system` 注入后实测返回 `t`，错签名返回 `f`；把旧 key 放在 `previous` 位时也实测通过。`tw_sig_match` 先校验 `exp >= now` 再匹配 current/previous 两行的顺序是对的。它的致命点在 Helm Job 时序（H-01），不在探针 SQL 本身。
5. **当前双槽 `SyncRolesSigKey` 单次顺序执行（A→B 或 B→A 回滚提升）本身原子且无唯一约束冲突**：实测每次 sync 后都恰好 1 行 `is_current=true`、最多 1 行 previous（部分唯一索引 `tw_secrets_single_current` 兜底有效）；回滚提升时第 ① 步先删目标 previous 行再重插 current 避免了 PK 冲突。攻破的是**连续换三把钥**导致最老一代掉出双槽以及并发 Job 无锁（H-01、M-06）。
6. **纯属性批“单事务 + 最后一次性 UPDATE catalog”的回滚原子性成立**：PG 支持事务内 DDL；在属性纯批中若中途某条 DDL 失败或 `statement_timeout=45s` 触发，前面已执行的 `ADD COLUMN`/`GRANT`/`DROP COLUMN` 与 catalog 更新都会一起 ROLLBACK，不会出现半批 catalog 漂移（前提混批预检确实在事务内第一条业务 DDL 前完成，并且不抓“报 `25P02` 后继续同事务重试”的反模式）。`lock_timeout` 风险在锁等待排队雪崩（M-02），不在回滚不彻底。
7. **`optional→required` 预检的 TOCTOU 不会造成约束被绕过**：虽然预检 `SELECT ... WHERE col IS NULL` 与后续 `ALTER TABLE SET NOT NULL` 之间可以有并发 INSERT 写入 NULL（预检 SELECT 只拿 `AccessShareLock`），但最终 `ALTER TABLE ... SET NOT NULL` 自身会全表扫描验证并在发现 NULL 时报错、整事务回滚，不会留下含 NULL 的 `NOT NULL` 列。它只会带来延迟/失败体验问题，不是静默数据破坏。
8. **fanout 游标行不会被每个用户写事务争抢、也不是多组共一行游标**：终稿把“物化”放在独立 worker Fanout 循环里（§5.5.2），用户文档写事务只 `INSERT document_events_outbox` + 触发器 `pg_notify`（`000002:48-58`），**不更新 `event_fanout_cursors`**。两组 `webhooks` 和 `functions-triggers` 各占独立行，`FOR UPDATE SKIP LOCKED` 只锁对应那一行；同组多个 worker 抢不到锁就跳过，不存在跨组一行游标互卡或用户写事务因游标行锁串行化/死锁的问题。这点比原任务中担心的“多事务更新同一游标行”设计健康，真正的丢事件根因是 **seq 提交乱序超出回扫窗**（B-02）与**清理越界**（H-07）。
9. **普通 CIC 在事务外确实不阻塞常规 SELECT/INSERT（前提未进入表级锁排他阶段）**：实测 CIC 工作期间并发 `INSERT` 约 3ms、`SELECT count` 约 4ms；CIC 的 `ShareUpdateExclusiveLock` 本身与 DML 兼容。阻塞链来自**超长快照导致 CIC 锁超时/失败后，非并发清理 DDL 或并发属性 DDL 排入锁队列**（B-03、H-11、M-02），而非 CIC 正常扫描阶段天然锁死业务写。
10. **连接底座确认**：本仓运行 PG 池是 `database/sql` + `uptrace/bun` + `pgdriver`（`clients/database.go:95-127`），全程 simple protocol，不是 pgx 原生 pool，也未发现 PgBouncer / transaction pooling 配置；因此 `SET ROLE`（非 LOCAL）确实是跨语句粘滞在物理连接上的（H-03 的实测基础），不存在 PgBouncer 事务池自动换连接隔离的兜底假象。
