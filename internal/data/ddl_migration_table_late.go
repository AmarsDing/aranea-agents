package data

// ddlMigrationsLate is the second half of the DDL migration registry table.
var ddlMigrationsLate = []ddlMigration{
	{Version: 20261109, Name: "steps_v2_session_seq", SQL: "sql/migrations/20261109_steps_v2_session_seq.sql"},
	// 20261110 agent_mission_domain: add mission_statement/domain_path columns to
	// agents (B.10.21 mission-driven matching). Ent Schema.Create() 不会为已存在表
	// 新增列，需要 ALTER TABLE 补列；存量行默认空串（走旧匹配管线）。
	{Version: 20261110, Name: "agent_mission_domain", SQL: "sql/migrations/20261110_agent_mission_domain.sql"},
	// 20261111 unified_evolution_convergence (A6): converge the four evolution-
	// suggestion stores into unified_evolution_suggestions. Rebuilds the
	// pending-dedup unique index (dialect-aware JSON path expression), backfills
	// legacy rows row-by-row (metadata JSON preserves legacy-only fields), and
	// drops the legacy tables. Pure Func: JSON functions are dialect-specific
	// and fresh databases never create the legacy tables.
	{Version: 20261111, Name: "unified_evolution_convergence", Func: ddlUnifiedEvolutionConvergence},
	// 20261112 organizations_enable_copy_position_backfill: set organizations.enabled=true
	// for the seeded agency hierarchy (legacy industry_taxonomy seed wrote enabled=false;
	// frontend taxonomy filter requires enabled=true), and backfill position_id/position_key
	// for copy agents created before the agent_duplicate.go fix cleared them.
	{Version: 20261112, Name: "organizations_enable_copy_position_backfill", Func: ddlOrganizationsEnableCopyPositionBackfill},
	// 20261113 a2a_remote_agents_org_id: add org_id column to a2a_remote_agents for
	// federation support. Links remote agents to federated organizations.
	{Version: 20261113, Name: "a2a_remote_agents_org_id", SQL: "sql/migrations/20261113_a2a_remote_agents_org_id.sql"},
	// 20261114 usage_events_trace_id_index: expression index on
	// model_token_usage_events metadata.trace_id so AggregateUsageByTrace
	// (trace completion + 6h backfill) does not seq-scan the events table.
	{Version: 20261114, Name: "usage_events_trace_id_index", Func: ddlUsageEventsTraceIDIndex},
	// 20261118 memory_episodes_l1_task_unique（原 20260802，版本碰撞重编号；
	// 20261116/20261117 已被生产 pack_it_ops_v1 种子记录占用，故取 20261118）：
	// memory_episodes 两个部分唯一索引——L1 归档 episode 按 (session_id,l1_task_id)
	// 去重，consolidation episode 按 (session_id,title,agent_id) WHERE l1_task_id=空串
	// 去重。缺索引时 ON CONFLICT ... WHERE 报 42P10，episode 写入全部失败。
	{Version: 20261118, Name: "memory_episodes_l1_task_unique", SQL: "sql/migrations/20261118_memory_episodes_l1_task_unique.sql"},
	// 20261119 cascade_saga_id_type_fix（原 20260803，版本碰撞重编号）：
	// cascade_saga_steps 重建为 TEXT 主键（旧 INTEGER 无法存 UUID）。
	{Version: 20261119, Name: "cascade_saga_id_type_fix", SQL: "sql/migrations/20261119_cascade_saga_id_type_fix.sql"},
	// 20261120 self_improvement_observing_index（原 20261115，与数据迁移
	// monitor_trace_interrupted_backfill 碰撞重编号）：partial index on
	// self_improvement_runs(observe_until) WHERE status='observing' for the V3
	// Watchdog scan. Tables are Ent-managed (Schema.Create); only the partial
	// index needs DDL.
	{Version: 20261120, Name: "self_improvement_observing_index", SQL: "sql/migrations/20261120_self_improvement_observing_index.sql"},
	// 20261201 si_risk_rule_columns（原 20261121，与数据迁移
	// team_copy_ownership_to_user 的历史编号碰撞重编号——该数据迁移在以
	// 20261124 落库前曾用 20261121，凡在此窗口跑过它的库会把本迁移误判为
	// 已应用而永久跳过，si_risk_* 列缺失导致 GetRiskRules 500）：P5 console
	// risk-rule config on the system_settings singleton (same raw-SQL pattern
	// as planner_model_columns)。SQL 逐句幂等（AlreadyExistsErr 跳过），
	// 已建列库重跑安全。
	{Version: 20261201, Name: "si_risk_rule_columns", SQL: "sql/migrations/20261201_si_risk_rule_columns.sql"},
	// 20261125 memory_fact_three_counters: FR-12.6 recalled/injected/cited
	// three-stage counters replacing the semantically-wrong use_count, plus the
	// memory_fact_citations dedup ledger for the citation backfill worker.
	{Version: 20261125, Name: "memory_fact_three_counters", SQL: "sql/migrations/20261125_memory_fact_three_counters.sql"},
	// 20261126 memory_profile_cards: FR-12.7 resident profile card store, one
	// card per (agent_id, user_id) distilled by Sleep-time and injected 100%.
	{Version: 20261126, Name: "memory_profile_cards", SQL: "sql/migrations/20261126_memory_profile_cards.sql"},
	// 20261128 memory_facts_fts_index: P2-3 GIN index for L3 fact full-text
	// search (to_tsvector over statement+details_markdown). Postgres-only;
	// gated by Func so SQLite CLI/tests skip it.
	{Version: 20261128, Name: "memory_facts_fts_index", Func: ddlMemoryFactsFTSIndex},
	// 20261129 knowledge_entity_governance: G5-F B9/B12 实体治理——
	// knowledge_entities 加 name_norm 归一化列（Go 回填，PG 无 NFKC）+
	// knowledge_entity_aliases 别名表 + 归一化冲突组自动合并（keeper=id 最小者）
	// + (collection_id, name_norm) 唯一索引。Postgres-only（knowledge 依赖
	// pgvector）；fresh 库由 EnsureKnowledgeSchema 以新形态建表，Func 整体跳过。
	{Version: 20261129, Name: "knowledge_entity_governance", Func: ddlKnowledgeEntityGovernance},
	// 20261130 memory_recall_defaults_fix: P0-3/P0-4 记忆召回默认值修正——
	// l0_inject_l4 历史默认 false 导致 L4 图谱从未注入（存量 l4_enabled=true 的行
	// 全部置 true）；l3_recall_min_score 历史默认 0.55 按加权分布误杀典型相关命中
	// （≈0.4-0.5），存量 0.55 行降到 0.35（显式 0.00 = 用户关过滤，不动）。
	{Version: 20261130, Name: "memory_recall_defaults_fix", Func: ddlMemoryRecallDefaultsFix},
	// 20261202 builtin_platform_tools_client_reseed（M74 V2-T8 差距1修复）：
	// 20260610 builtin_platform_tools 在 client_open_app/client_open_url 加入种子
	// 列表之前已在存量库应用，schema_migrations 门控使其永不重跑 → 存量库 tools
	// 表缺 client 桥接工具（语音「打开微信」因查无工具行而误报客户端离线）。
	// 种子函数幂等（ON CONFLICT DO NOTHING + catalog/registry UPDATE），重跑安全。
	{Version: 20261202, Name: "builtin_platform_tools_client_reseed", Func: ddlBuiltinPlatformTools},
	// SP1-B 块级双链派生索引表（knowledge 域 Raw SQL 通道：TEXT id 与 knowledge_documents 一致；
	// 部分唯一索引/FK 级联语义超出 Ent 表达能力，版本化 DDL 显式控制）。
	{Version: 20261203, Name: "knowledge_blocks", SQL: "sql/migrations/20261203_knowledge_blocks.sql"},
	// SP1-C 跨库双链解析支撑列：documents.title/aliases（Resolver 文档键）+ links.weight（N-3 投影权重）。
	{Version: 20261204, Name: "knowledge_resolve", SQL: "sql/migrations/20261204_knowledge_resolve.sql"},
	// SP1-F 团队库后端维度：knowledge_collections.vault_backend（local=文件真相源 /
	// team=PG 真相源，设计 S6）。存量行默认 local 与历史语义一致，无需回填。
	{Version: 20261205, Name: "knowledge_vault_backend", SQL: "sql/migrations/20261205_knowledge_vault_backend.sql"},
	// SP2 #9 embedding 熔断：knowledge_documents.embed_fail_count/embed_last_tried
	// （embed 失败降级词法索引 + 指数退避后台重试）+ 降级文档扫描部分索引。
	{Version: 20261206, Name: "knowledge_embed_circuit", SQL: "sql/migrations/20261206_knowledge_embed_circuit.sql"},
	// 20261207 memory_agent_cases: P3 M2 Agent Case 经验记忆（EverOS Agent
	// Memory 启发）。会话结束后 AutoMemoryWorker 追加提取结构化任务经验
	// （goal/approach/outcome/pitfalls/tools_used），唯一锚点
	// (agent_id, source_session_id) 保证重试幂等。供 M3 召回注入与 M4
	// case→skill 蒸馏消费。
	{Version: 20261207, Name: "memory_agent_cases", SQL: "sql/migrations/20261207_memory_agent_cases.sql"},
	// 20261208 builtin_platform_tools_cua_reseed（75-computer-use + 76-coding-agent-bridge 修复）：
	// computer_use_*/coding_* 种子在 20260610/20261202 已应用的存量库中从未插入 →
	// spirit profile（group:computeruse）生效工具计算查无工具行，桌面自动化工具集整体缺席。
	// 种子函数幂等（ON CONFLICT DO NOTHING + catalog/registry UPDATE），重跑安全；
	// 顺带把 computer_use_act 的 actions[] 批量参数 schema 带给存量库。
	{Version: 20261208, Name: "builtin_platform_tools_cua_reseed", Func: ddlBuiltinPlatformTools},
	// 20261209 mcp_partial_unique_index（MCP 管理模块 R1 修复）：mcp_server.server_key
	// 列级 UNIQUE 与 mcp_server_user_credential 复合唯一索引均含软删除墓碑行，
	// 同 key 软删后重建报 23505。改为仅约束活跃行（deleted_at = 空串）的部分唯一索引。
	// 新索引已声明进 Ent Schema（新库自动创建）；本迁移清理存量库旧约束/索引并补齐，
	// 逐句 IF EXISTS/IF NOT EXISTS 幂等。生产 Schema.Create 不删索引（无 WithDropIndex），
	// dev 模式 Ent 会先自动删旧建新，本迁移兜底 no-op。
	{Version: 20261209, Name: "mcp_partial_unique_index", SQL: "sql/migrations/20261209_mcp_partial_unique_index.sql"},
	// 20261210 plugin_cost_guard_usage_schema（plugin 模块 GAP-01 / I-2）：
	// cost_guard 日预算持久化表此前无 DDL 注册，全新部署 AddTokens 必败
	// （fail-closed 路径会持续报 plugin.cost_guard.try_consume_fail_closed）。
	// 版本须超过目标库 schema_migrations 已记录最大值（20261209）。
	{Version: 20261210, Name: "plugin_cost_guard_usage_schema", SQL: "sql/migrations/20261210_plugin_cost_guard_usage.sql"},
	// 20261211 plugin_runs_workspace（N-B5）：plugin_runs 加 workspace_id 列 +
	// 普通索引，支撑运行审计的租户可见性过滤（空串共享行全员可见，存量行为不变）。
	{Version: 20261211, Name: "plugin_runs_workspace", SQL: "sql/migrations/20261211_plugin_runs_workspace.sql"},
	// 20261212 unified_evolution_workspace（进化建议模块 P0-1a，IDOR 修复）：
	// unified_evolution_suggestions 加 workspace_id 列 + 索引 + 从宿主表
	// （skill/agents）backfill + RLS 策略（同 20261011 模板，ENABLE only）。
	// 含 RLS 语句，Postgres-only，经 Func 守卫跳过其他方言。
	{Version: 20261212, Name: "unified_evolution_workspace", Func: ddlUnifiedEvolutionWorkspace},
	// 20261213 tool_invocation_time_indexes（tools 模块 C2 修复）：
	// tool_invocations.started_at 与 tool_invocation_audit.created_at 的
	// 单列索引，支撑 24h 汇总、List 查询、ORDER BY created_at DESC、批量清理
	// 的时间范围扫描。复合索引 (tool_key, started_at) 不覆盖纯 started_at 过滤。
	{Version: 20261213, Name: "tool_invocation_time_indexes", SQL: "sql/migrations/20261213_tool_invocation_time_indexes.sql"},
	// 20261214 graph_execution_spirit_hash: Y4/Y5 恢复路径正确性——
	// graph_executions 增加 spirit_session_id（重启后 resume 的会话归属）与
	// definition_hash（C1 物化后 resume 的图定义一致性校验）；
	// team_graph_sessions 增加 spirit_session_id（RecoverSessions 恢复 watch 订阅过滤键）。
	{Version: 20261214, Name: "graph_execution_spirit_hash", SQL: "sql/migrations/20261214_graph_execution_spirit_hash.sql"},
	// 20261215 knowledge_citation_counters（29-token P2-2）：
	// knowledge_chunks 增加 cited_count（助手回复显式引用计数，回填 worker 维护）；
	// knowledge_chunk_citations(chunk_id, turn_id) 引用去重账本，重叠窗口重扫幂等。
	// 知识侧无 recalled/injected 计数（检索走工具调用而非 prompt 注入），只追踪 cited 段。
	{Version: 20261215, Name: "knowledge_citation_counters", SQL: "sql/migrations/20261215_knowledge_citation_counters.sql"},
	// 20261216 builtin_platform_tools_twinops_reseed（方案10 TwinOps 工具集）：
	// 17 个 twin_*/gns3_* 种子在 20260610 等已应用的存量库中从未插入 →
	// ops_* 岗位 effective keys 查无工具行。种子函数幂等
	// （ON CONFLICT DO NOTHING + catalog/registry UPDATE），重跑安全。
	{Version: 20261216, Name: "builtin_platform_tools_twinops_reseed", Func: ddlBuiltinPlatformTools},
	// 20261217 si_trigger_cooldown_multipliers（P1-14）：D8 触发器冷却倍率
	// 持久化到 system_settings 单例 JSON 列。重启后 Hydrate，避免冷却被
	// 重置后立刻再 auto-apply。语句天然幂等（AlreadyExistsErr 跳过）。
	{Version: 20261217, Name: "si_trigger_cooldown_multipliers", SQL: "sql/migrations/20261217_si_trigger_cooldown_multipliers.sql"},
	// 20261218 builtin_platform_tools_knowledge_write_reseed（知识库评审 P1）：
	// knowledge_write 种子在 20260610 已应用的存量库中不会插入（同 20261216
	// twinops 的情形）→ effective keys 查无工具行，工具永不装配。种子函数幂等
	// （ON CONFLICT DO NOTHING + catalog UPDATE），重跑安全。
	{Version: 20261218, Name: "builtin_platform_tools_knowledge_write_reseed", Func: ddlBuiltinPlatformTools},
	// 20261219 builtin_platform_tools_officecli_reseed（OfficeCLI 办公工具集）：
	// officecli_read/write/render 种子在 20260610 等已应用的存量库中不会插入
	// （同 20261216 twinops 的情形）→ effective keys 查无工具行，工具永不装配。
	// 种子函数幂等（ON CONFLICT DO NOTHING + catalog UPDATE），重跑安全。
	{Version: 20261219, Name: "builtin_platform_tools_officecli_reseed", Func: ddlBuiltinPlatformTools},
	// 20261220 knowledge_links_bitemporal: 自治理知识图谱 M1 时序地基——
	// links 加双时态列（valid_from/valid_to + recorded_at）、语义谓词 relation、
	// 浮点权重 weight_f、置信度 confidence；新建 knowledge_access_log（base-level 激活分
	// 与 Hebbian 共激活的检索命中日志）。幂等 IF NOT EXISTS。
	{Version: 20261220, Name: "knowledge_links_bitemporal", SQL: "sql/migrations/20261220_knowledge_links_bitemporal.sql"},
	// 20261221 knowledge_relation_vocab: 自治理知识图谱 M2 语义关系层地基——
	// knowledge_relation_vocab 受控涌现谓词词表（core 硬编码 8 谓词 + candidate LLM 提议），
	// knowledge_relation_state 抽取幂等状态（content_hash 一致跳过，控 LLM 成本）。
	// 种子幂等 ON CONFLICT DO NOTHING，重跑安全。
	{Version: 20261221, Name: "knowledge_relation_vocab", SQL: "sql/migrations/20261221_knowledge_relation_vocab.sql"},
	// 20261222 knowledge_fact_version: 自治理知识图谱 M3 演化时序层地基——
	// knowledge_fact_version supersedes 版本链旧段快照（演化可审计可回滚，不污染 links 表），
	// knowledge_governance_proposal 治理提案（M3.2 矛盾仲裁高风险人工二审；M4 dream_cycle 复用）。
	// 幂等 IF NOT EXISTS，重跑安全。
	{Version: 20261222, Name: "knowledge_fact_version", SQL: "sql/migrations/20261222_knowledge_fact_version.sql"},
	// 20261223 knowledge_stale_mark: 自治理知识图谱 M4 stale 标记落地（深度检查
	// P1-c）——stale 治理任务原只在提案表留痕（status=applied），文档本身无标记，
	// 检索侧无从消费 → 陈旧词条照常满分命中。documents.stale_at 可空列承载标记，
	// 检索三路径统一降权 ×0.5（降权非排除），内容变更清 NULL 复活。
	{Version: 20261223, Name: "knowledge_stale_mark", SQL: "sql/migrations/20261223_knowledge_stale_mark.sql"},
	// 20261224 session_summaries_task_state_json: v4 压缩契约——session_summaries
	// 加 task_state_json 列，承载压缩 LLM 产出的结构化任务状态段（双段化）。
	{Version: 20261224, Name: "session_summaries_task_state_json", SQL: "sql/migrations/20261224_session_summaries_task_state_json.sql"},
	// 20261225 agents_position_variant_partial_unique: BUG-01（2026-08-17 真机 P1）——
	// 原全量唯一索引把无岗位 agent（position_key=空串）与软删墓碑行纳入唯一键，
	// 无岗位创建必败、岗位删后无法重建。改部分唯一：仅约束「一岗一变体一在任」。
	{Version: 20261225, Name: "agents_position_variant_partial_unique", Func: ddlAgentsPositionPartialUnique},
	// 20261226 drop_retired_legacy_tables: BUG-02 F4 附带处置——activities/event_store
	// 为已退役死表（fresh install 已 drop；存量库因旧二进制 Ent auto-migrate 复活残留，
	// 现行代码无 Ent schema 无引用）。幂等 DROP IF EXISTS。
	// 注意：sessions_v2 不在此列——实施复核（2026-08-17）确认其为 spirit 会话根实体
	// （session_v2_repo.go 活跃读写、Ent schema 现存），属活跃表，严禁 drop。
	{Version: 20261226, Name: "drop_retired_legacy_tables", Func: ddlDropRetiredLegacyTables},
	// 20261227 tool_grants_expires_at: BUG-MON-B（2026-08-17 真机 P3）——
	// 持久化"始终允许"授权无 TTL（演练残留高危授权永存）。加 expires_at 列 +
	// 存量行按 created_at+72h 回填（多数立即过期，读径惰性清理）；
	// 新授权由 biz GrantTool 写 now+72h，读径过滤过期行。幂等可重跑。
	{Version: 20261227, Name: "tool_grants_expires_at", Func: ddlToolGrantsExpiresAt},
	// 20261228 tools_retry_parallel_default_on: product default flipped to
	// true (selective retry + LLM parallel tools). Ent/frontend defaults
	// already true for new rows; this one-shot UPDATE enables existing
	// agents that still carry the historical false. Idempotent: value-guarded.
	{Version: 20261228, Name: "tools_retry_parallel_default_on", Func: ddlToolsRetryParallelDefaultOn},
	// 20261229 monitor_alert_firing_ms_bigint（2026-08-17 真机 P2）：
	// monitor_alert_rules 三个毫秒时间戳列（last_fired_at/last_fired_window_start/
	// recovered_at）ensure DDL 误建为 INTEGER（int4 放不下 ms epoch ≈1.7e12），
	// MarkAlertFiredPersistent 每次写入 22003 越界静默失败（Warn 级），告警状态机
	// 永不持久化。存量库 ALTER TYPE BIGINT（列值恒 NULL——写入从未成功，转换无损）；
	// fresh 库由 ensure DDL 直接建 BIGINT。SQLite INTEGER 为 64 位不受影响，跳过。
	{Version: 20261229, Name: "monitor_alert_firing_ms_bigint", Func: ddlMonitorAlertFiringMsBigint},

	// agent_runtime_settings.reply_reminder_enabled：代码层（biz.AgentRuntimeSettings +
	// ent schema）已有该字段，但存量库缺列 → 查询组装 settings 时列不存在直接报错/
	// 开关恒 false，reply_reminder 无法按 agent 关闭。补列，默认 1 保持旧行为。
	{Version: 20261230, Name: "agent_runtime_reply_reminder", SQL: "sql/migrations/20261230_agent_runtime_reply_reminder.sql"},
	// 2026-08-19 自我改进排障事故：closed_reason MaxLen(64) 把失败根因（git stderr
	// 摘要）截成 "exit status 255: exit statu..."，详情永久丢失。扩到 512（与 ent
	// schema 同步）；PG varchar 加宽仅目录变更、无损，SQLite 不校验长度直接跳过。
	{Version: 20261231, Name: "si_run_closed_reason_widen", Func: ddlSIRunClosedReasonWiden},
	// 20261232 agent_runtime_token_budget（2026-08-20 token 成本审查）：
	// 方案A 新增 l2_recall_budget_tokens（L2 独立召回预算，此前复用
	// l3_recall_budget_tokens，两块互相挤占）；方案B 新增 l3_inject_provenance
	// （L3 事实 provenance 注入开关，此前硬编码 true 无法关闭省 token）。
	// ent schema 默认值已同步（800 / true）；存量库补列，默认保持旧行为。
	{Version: 20261232, Name: "agent_runtime_token_budget", SQL: "sql/migrations/20261232_agent_runtime_token_budget.sql"},

	// 20261233: cron 深度审查 F1 — 内置任务 model-registry-sync 的 cron_task.id 为 空串
	//（seed 直插 repo 绕过 ID 生成），其 cron_task_run.task_id 亦全为 空串，导致 UI 启停/触发
	// 禁用碰撞、编辑死胡同、执行历史无法按该任务筛选。统一改为显式 ID 并回填运行记录。
	{Version: 20261233, Name: "cron_model_registry_sync_id", SQL: "sql/migrations/20261233_cron_model_registry_sync_id.sql"},

	// 20261234 builtin_platform_tools_config_reseed（TwinMonitor × Aranea Phase B 配置自动化）：
	// twin_config_diff/push/rollback 三工具种子在 20260610 等已应用的存量库中不会插入
	//（同 20261216 twinops 的情形）→ effective keys 查无工具行，工具永不装配。
	// 种子函数幂等（ON CONFLICT DO NOTHING + catalog UPDATE），重跑安全。
	{Version: 20261234, Name: "builtin_platform_tools_config_reseed", Func: ddlBuiltinPlatformTools},
	// 20261235 orchestrations_cancel_reason（2026-08-21 P6 修复）：
	// cancel_reason 的 ALTER 此前嵌在 EnsureOrchestrationSchema（20260713）中，
	// 仅在初次建表时执行；存量 PG 库已应用 20260713 后不会重跑 → 列永久缺失，
	// orchestrator trigger check 持续报 pq: column "cancel_reason" does not exist (42703)。
	// 幂等 IF NOT EXISTS，重跑安全。
	{Version: 20261235, Name: "orchestrations_cancel_reason", SQL: "sql/migrations/20261235_orchestrations_cancel_reason.sql"},
	// 20261236 audit_logs_user_agent（2026-08-21 P6 类审计第二例）：
	// user_agent 的 ALTER 嵌在 sessionMemoryEnsureMonitorSchemaPatches（20260606）中，
	// 存量库已应用 20260606 后不会重跑 → 列永久缺失，InsertAuditLog 每次写入必报
	// pq: column "user_agent" does not exist (42703)。幂等 IF NOT EXISTS，重跑安全。
	{Version: 20261236, Name: "audit_logs_user_agent", SQL: "sql/migrations/20261236_audit_logs_user_agent.sql"},
	// 20261237 remove_workspace_exec_tool（2026-08-21 工具契约评审 S5）：workspace_exec
	// 运行时装配路径从未实现（registry 占位 + prune 强关），目录行「撒谎」。种子已删；
	// 存量库由版本化迁移 20260610 写入的行永不自动消失，需显式 DELETE。幂等，重跑安全。
	{Version: 20261237, Name: "remove_workspace_exec_tool", SQL: "sql/migrations/20261237_remove_workspace_exec_tool.sql"},
	// 20261238 builtin_platform_tools_mcp_labels_reseed（2026-08-21 全链路审查 B2）：
	// mcp_broker 标注「推荐默认」、mcp_tool_set 标注「仅限小工具面」。存量库行由
	// 20260610 等迁移 INSERT（ON CONFLICT DO NOTHING）写入，文案永不刷新 → 需重跑
	// 种子函数驱动 syncBuiltinMCPToolCatalogPatches 刷 display_name/description。
	// 幂等（纯 UPDATE 展示元数据，不动 enabled），重跑安全。
	{Version: 20261238, Name: "builtin_platform_tools_mcp_labels_reseed", Func: ddlBuiltinPlatformTools},
	// 20261239 session_turn_cached_input: session_turns 加 cached_input_tokens 列
	// （turn 级 prompt 缓存命中数，与 input_tokens 同语义）。Ent Schema.Create()
	// 不为存量表 ALTER 补列，存量库必须走此补丁（同 20261236 先例）。幂等。
	{Version: 20261239, Name: "session_turn_cached_input", SQL: "sql/migrations/20261239_session_turn_cached_input.sql"},
	// 20261240 pending_queue_entries: 追问队列落库，启动回放优先于 JSON 快照。
	{Version: 20261240, Name: "pending_queue_entries", SQL: "sql/migrations/20261240_pending_queue_entries.sql"},
	// 20261241 remove_read_image_tool（2026-08-24 agent 配置全面审计 P5）：read_image
	// 无任何 factory/装配实现，enabled=false 且非 opt-in → 全员硬 deny，目录行「撒谎」。
	// 种子行与 toolGroupsMedia 引用已删；存量库行需显式 DELETE（同 20261237 先例）。
	// 幂等，重跑安全。
	{Version: 20261241, Name: "remove_read_image_tool", SQL: "sql/migrations/20261241_remove_read_image_tool.sql"},
	// 20261242 memory_facts_trgm_index: P1-2 GIN trigram index on
	// memory_facts.statement so CJK / short queries enter the L3 candidate
	// pool via word_similarity (FTS 'simple' does not segment CJK).
	// Postgres-only; gated by Func so SQLite CLI/tests skip it.
	{Version: 20261242, Name: "memory_facts_trgm_index", Func: ddlMemoryFactsTrgmIndex},
	// 20261243 builtin_platform_tools_spirit_cleanup_reseed: 精灵工具治理——
	// 新增 get_team_deliverable 目录行（此前仅在 profile/实现层，catalog 缺失导致
	// effective-tools 展示与确认门禁覆盖不到），并软删 6 个已被 plan_and_execute
	// 取代的 legacy spirit 工具（DEAD-3）。种子幂等（ON CONFLICT DO NOTHING +
	// 条件 UPDATE），重跑安全。
	{Version: 20261243, Name: "builtin_platform_tools_spirit_cleanup_reseed", Func: ddlBuiltinPlatformTools},
	// 20261244 agent_runtime_assembly_budget（2026-08-25 包A A1/A4）：装配预算
	// soft/hard 两列。Ent Schema.Create 不为存量表 ALTER 补列（同 20261230/
	// 20261232 先例），INTEGER 兼容双方言。幂等，重跑安全。
	{Version: 20261244, Name: "agent_runtime_assembly_budget", SQL: "sql/migrations/20261244_agent_runtime_assembly_budget.sql"},
	// 20261245 agent_runtime_intent_skip（2026-08-25 包B B1）：简单轮 skip 快路径
	// agent 维度开关。DEFAULT 1 存量零行为变化；管理层 agent SQL 置 0（P-INTENT-SKIP，
	// 宁重勿轻 R4）。INTEGER 兼容双方言，幂等。
	{Version: 20261245, Name: "agent_runtime_intent_skip", SQL: "sql/migrations/20261245_agent_runtime_intent_skip.sql"},
	// 20261246 usage_events_kind_message_index（2026-08-25 79-runtime-governance
	// Phase 0 任务 0.1）：run 级 cache_hit_ratio 读路径按 message_id 查 events，
	// 无索引会 seq scan 持续增长的事件表。双方言通用，幂等。
	{Version: 20261246, Name: "usage_events_kind_message_index", SQL: "sql/migrations/20261246_usage_events_kind_message_index.sql"},
	// 20261247 builtin_platform_tools_sandbox_fs_reseed（M82 P1-2）：种子表新增
	// sandbox_fs_write / sandbox_fs_read 两行，存量库不会重跑版本化种子迁移
	// 20260610，照 20261216/20261243 先例以 reseed 迁移补齐（种子幂等
	// ON CONFLICT DO NOTHING，重跑安全）。
	{Version: 20261247, Name: "builtin_platform_tools_sandbox_fs_reseed", Func: ddlBuiltinPlatformTools},
	// 20261248 sessions_fork_from_turn（79-runtime-governance R6 Phase 4.1）：
	// 会话 Fork-from-Turn 血缘列——parent_session_id 记来源会话（既有），
	// fork_from_turn_id 记分叉点 turn id（v2 turn id / invocation id）。
	// 双方言通用，幂等（DB-N6 duplicate column 视为成功）。
	// 注：本注册曾在 48ddb3001 提交重写时被误删、2026-08-27 二轮审查恢复；
	// 迁移 runner 逐版本独立判 applied，存量库下次启动自动补应用。
	{Version: 20261248, Name: "sessions_fork_from_turn", SQL: "sql/migrations/20261248_sessions_fork_from_turn.sql"},
	// 20261249 memory_fact_pending（79-runtime-governance R3）：记忆高风险写
	// 人工审批层暂存表——自动管线 UPDATE / DELETE / contested 判决落 pending，
	// 审批通过执行原 bi-temporal 写，拒绝留痕。原分配 20261246 已被 0.1 索引
	// 占用，顺延 20261249（65 交叉参考号段统一分配）。双方言通用，幂等。
	{Version: 20261249, Name: "memory_fact_pending", SQL: "sql/migrations/20261249_memory_fact_pending.sql"},
	// 20261250/51/52 decision_records（M80 决策智能 Phase 1）：统一决策记录层——
	// 五类高价值决策（HITL/planner/系统闸/知识仲裁/进化应用）归一为可查询、
	// 可审计、可追溯的一等资产。20261250 主表（单父链 parent_decision_id，
	// ADR-3；JSON 列双方言 TEXT 惯例）；20261251 异步落库 outbox（E5 新表，
	// 模式复用 event_delivery_outbox 但不共用）；20261252 查询索引（常规索引
	// 双方言 SQL 先行，PG-only GIN 表达式索引由 Func 门控补建，SQLite 跳过）。
	// 号段经 2026-08-25 三方案统一分配，20261253-59 预留缓冲。幂等，重跑安全。
	{Version: 20261250, Name: "decision_records", SQL: "sql/migrations/20261250_decision_records.sql"},
	{Version: 20261251, Name: "decision_record_outbox", SQL: "sql/migrations/20261251_decision_record_outbox.sql"},
	{Version: 20261252, Name: "decision_records_idx", SQL: "sql/migrations/20261252_decision_records_idx.sql", Func: ddlDecisionRecordsGINIndexes},
	// 20261254 decision_records_runid_idx（M80 1.10 压测调优）：source_run_id
	// 等值过滤的 btree 表达式索引（GIN 只服务 @>，实测 1M 行全表扫 P95≈125ms
	// 虽过门禁但 10 倍量即破；补索引后 <5ms）。PG-only，号段取预留缓冲。
	{Version: 20261254, Name: "decision_records_runid_idx", Func: ddlDecisionRecordsRunIDIndex},
	// 20261255 memory_fact_pending_payload（79-runtime-governance R3 Phase 3.3）：
	// pending 表加 payload_json 存扣留时刻的 FactWriteDecision 快照——approve 回写后
	// 忠实重放原 bi-temporal 写（候选全字段元数据不丢失）。号段取 20261253-59
	// 预留缓冲。双方言通用，幂等（duplicate column 视为成功）。
	{Version: 20261255, Name: "memory_fact_pending_payload", SQL: "sql/migrations/20261255_memory_fact_pending_payload.sql"},
	// 20261256 memory_fact_allow_rules（79-runtime-governance R3 Phase 3.4，E4）：
	// approve_always 以 (agent_id, verdict) 维度持久化 allow 规则，命中后同 agent
	// 同类 verdict 免审直写（仍记 audit）。号段取 20261253-59 预留缓冲。双方言
	// 通用，幂等（IF NOT EXISTS + 唯一索引防重）。
	{Version: 20261256, Name: "memory_fact_allow_rules", SQL: "sql/migrations/20261256_memory_fact_allow_rules.sql"},
	// 20261260 config_graph（M81 配置资产图谱 P0-0.1）：配置资产依赖图
	// config_graph_nodes（12 类资产节点）+ config_graph_edges（27 类引用边），
	// generation 双代切换支撑全量重建无清表窗口。双方言通用，幂等。
	{Version: 20261260, Name: "config_graph", SQL: "sql/migrations/20261260_config_graph.sql"},
	// 20261261 config_graph_composite_pk（M81 P1-3 回放实测 bugfix）：20261260 的
	// PRIMARY KEY(id) 与「双代共存」设计冲突——同 id 跨代插入必现 23505，第二次
	// 全量重建永远失败。主键改 (id, generation)。PG：DROP+ADD 幂等；SQLite：整表
	// 重建。双方言，幂等。
	// 注：本注册曾在 48ddb3001 提交重写时被误删、2026-08-27 二轮审查恢复；
	// 未应用过的存量库下次启动自动补应用（Func 体全程幂等）。
	{Version: 20261261, Name: "config_graph_composite_pk", Func: ddlConfigGraphCompositePK},
	// 20261262/20261263 tool_param_rules（79-runtime-governance R9 Phase 5.4/5.5）：
	// 工具参数模式权限表 + 首批 builtin 种子（gns3_exec 白名单+兜底 ask；
	// exec_command 危险模式 deny）。双方言通用，幂等（IF NOT EXISTS +
	// INSERT OR IGNORE）。**2026-08-27 审计补注册**：两文件此前已存在但漏登
	// registry，已部署库的表从未创建（单测直接执行 SQL 文件绕过 registry
	// 所以全绿）——任何新迁移文件必须同步注册本表。
	{Version: 20261262, Name: "tool_param_rules", SQL: "sql/migrations/20261262_tool_param_rules.sql"},
	{Version: 20261263, Name: "tool_param_rules_seed", SQL: "sql/migrations/20261263_tool_param_rules_seed.sql"},
	// 20261264 tool_param_rules_reseed_regex（R9 P5.4 审计 P5）：builtin deny
	// 规则从整串锚定 glob 升级为正则子串语义——旧 glob 对多余空白/命令包装
	// （sudo、sh -c、绝对路径）敏感易绕过。UPDATE 幂等，仅命中旧 glob 文本的行。
	{Version: 20261264, Name: "tool_param_rules_reseed_regex", SQL: "sql/migrations/20261264_tool_param_rules_reseed_regex.sql"},
	// 20261265 tool_param_rules_reseed_harden（2026-08-27 二轮审查 H4）：builtin
	// deny 分隔符类补 ( $ 反引号 + rm flags 归一（命令替换/子 shell/flags 变形
	// 绕过修复）；gns3 allow glob 改单行锚定 regex（glob 跨换行后的多行注入
	// 修复）。UPDATE WHERE 旧 pattern 幂等，不回冲管理员自定义。
	{Version: 20261265, Name: "tool_param_rules_reseed_harden", SQL: "sql/migrations/20261265_tool_param_rules_reseed_harden.sql"},
	// 20261266 agent_runtime_loop_guard_gates（2026-08-27 二轮 Q1，S02「合法失控」
	// 根修）：agent_runtime_settings 补 loop_guard_tool_load_max / loop_guard_wall_soft_sec
	// / loop_guard_wall_hard_sec 三列（0=内置默认，>0 覆盖），PolicyResolver 每调用读取。
	{Version: 20261266, Name: "agent_runtime_loop_guard_gates", SQL: "sql/migrations/20261266_agent_runtime_loop_guard_gates.sql"},
	// 20261267 tool_param_rules_reseed_rmflags（2026-08-27 三轮审查）：rm deny
	// flags 全覆盖——--no-preserve-root/长选项 --recursive/粘连字母 -rfv/--
	// 分隔变形此前全部绕过；顺手修 gns3 allow 三行 created_at=0 占位。
	// UPDATE WHERE 旧 pattern 幂等，不回冲管理员自定义。
	{Version: 20261267, Name: "tool_param_rules_reseed_rmflags", SQL: "sql/migrations/20261267_tool_param_rules_reseed_rmflags.sql"},
	// 20261268 decision_records_sessionid_idx（T5 chat 侧闸事件聚合面）：
	// source_session_id 过滤 / SessionGateStats 聚合的会话归属表达式索引，
	// 新记录 SourceRef.SessionID 一等公民、旧记录仅 metadata.session_id，
	// COALESCE 两路兼容；表达式与 gateSessionExpr 生成串精确一致。
	{Version: 20261268, Name: "decision_records_sessionid_idx", Func: ddlDecisionRecordsSessionIDIndex},
	// 20261269 runtime_cost_defaults（Wave 2）：ReplyReminder 存量 DEFAULT 1
	// 回填 0（记忆管家除外）；L3 provenance 非 __memory__ 回填关。幂等 UPDATE。
	{Version: 20261269, Name: "runtime_cost_defaults", SQL: "sql/migrations/20261269_runtime_cost_defaults.sql"},
	// 20261270 intent_skip_governance（P0 档位）：Spirit + GM + dept_lead 关闭
	// simple-turn skip。存量 DEFAULT 1 导致管理层任务被 confident_simple 短路
	// （S06/S08）。幂等 UPDATE。
	{Version: 20261270, Name: "intent_skip_governance", SQL: "sql/migrations/20261270_intent_skip_governance.sql"},
	// 20261271 usage_wait_ms_columns（P2）：HITL wait 从 metadata_json 提升为
	// 独立列，便于 SQL 分析 latency 不含确认等待。幂等 ADD COLUMN + JSON 回填。
	{Version: 20261271, Name: "usage_wait_ms_columns", Func: ddlUsageWaitMSColumns},
	// 20261272 knowledge_chunks_embedding_hnsw（P2）：知识检索 ANN 从 ivfflat
	// 切 HNSW。存量 DROP ivfflat；fresh 库由 EnsureKnowledgeSchema 直接建 HNSW。
	{Version: 20261272, Name: "knowledge_chunks_embedding_hnsw", Func: ddlKnowledgeChunksEmbeddingHNSW},
	// 20261273 turns_v2_seq_per_session（R4-Q3）：turns_v2.seq 重排为
	// per-session 单调计数（此前与 step 共享全局计数器，同会话 seq 呈
	// 1→23→428）。按 (session_id, started_at, id) ROW_NUMBER 重排，幂等。
	{Version: 20261273, Name: "turns_v2_seq_per_session", SQL: "sql/migrations/20261273_turns_v2_seq_per_session.sql"},
	// 20261274 team_runs_v2_bridge（2026-09-01 取证断裂修复）：team_runs 添加
	// team_run_v2_id 桥接列，使 v1 team_run_steps.run_id 可与 v2 team_runs_v2.id
	// 按 team_run_v2_id 精确 join，取代时间窗对齐。
	{Version: 20261274, Name: "team_runs_v2_bridge", SQL: "sql/migrations/20261274_team_runs_v2_bridge.sql"},
	// 20261276 steps_v2_updated_at（P4-1 行级新鲜度）：steps_v2 添加
	// updated_at（ent UpdateDefault 每次写入自动刷新），idle 探测信号升级为
	// GREATEST(started_at, updated_at)。
	{Version: 20261276, Name: "steps_v2_updated_at", SQL: "sql/migrations/20261276_steps_v2_updated_at.sql"},
	// 20261277 team_runs_v2_heartbeat（P2-1 持久化心跳）：runner 流式节流写
	// heartbeat_at；idle 探测取 max(steps.started_at, heartbeat_at)，根治长
	// 流式生成误判 idle（P3-C）。原编号 20261275 与 SeedPackTwinMonitorV1
	// 撞号（schema_migrations 版本全局唯一），重编号至 20261277。
	{Version: 20261277, Name: "team_runs_v2_heartbeat", SQL: "sql/migrations/20261277_team_runs_v2_heartbeat.sql"},
	{Version: 20261278, Name: "chat_turn_submit_claim", Func: ddlChatTurnSubmitClaimSchema},
	// 20261280 knowledge_writeback_outbox（G-10，2026-10-19）：AutoMemory 写回
	// 团队库失败仅 Warn 即永久丢失（违反 AS-EVT-01 Important 分级）。写回批次
	// 重试队列——失败落 payload，knowledge_writeback worker 周期重放，触达
	// attempts 上限翻 dead；batch_key 幂等键（模式复用 decision_record_outbox）。
	{Version: 20261280, Name: "knowledge_writeback_outbox", SQL: "sql/migrations/20261280_knowledge_writeback_outbox.sql"},
	// 20261282 knowledge_access_log_columns（G-15，2026-10-19）：access_log 此前
	// 只落 collection/doc/query_hash，session_id 列建了从不写。补 user/agent/
	// rank/score/latency 列并接通写入（检索命中路径透传请求上下文），为「我的
	// 足迹」与审计查询建 (user_id, accessed_at DESC) 索引。20261281 为
	// twinmonitor 种子重编号（schema_migrations 版本全局唯一）。
	{Version: 20261282, Name: "knowledge_access_log_columns", SQL: "sql/migrations/20261282_knowledge_access_log_columns.sql"},
	// 20261283 knowledge_parent_child（G-06，2026-10-20）：knowledge_chunks 增
	// parent_chunk_id/chunk_role（父块语境行不入召回，部分索引支撑回填批量取）；
	// knowledge_documents 落库摄取生效的分块三元组（reembed 保形）。父子一致性由
	// 应用层 CommitIndexedDocument 单事务保证，不加自引用 FK。
	{Version: 20261283, Name: "knowledge_parent_child", SQL: "sql/migrations/20261283_knowledge_parent_child.sql"},
	// 20261284 knowledge_shared_visibility（G-08，2026-10-20）：knowledge_documents
	// 增 shared_with TEXT[]（visibility='shared' 的 org 部门/岗位名单）+ GIN
	// 重叠索引（谓词 `shared_with && $n`）。TEXT[] 为 knowledge 域数组先例
	// （heading_path），JSON-in-TEXT 双方言惯例不适用于 PG-only 域。
	{Version: 20261284, Name: "knowledge_shared_visibility", SQL: "sql/migrations/20261284_knowledge_shared_visibility.sql"},
	// 20261285 tool_invocations_workspace（A2，tools 端到端审计跟进）：tool_invocations
	// 加 workspace_id 列 + (workspace_id, started_at) 索引 + 自 agents 表按 agent_id
	// backfill；宿主缺失行保持 空串（仅系统调用方在 KPI 聚合可见）。Postgres-only
	// （SQLite/测试由 Ent schema 建列）；不加 RLS（本表租户边界一直在 service 层）。
	// dev 分支原编号 20261279 与 origin/dev 合并重排的 skill_invocation_analysis_retry
	//（20261278→20261279，见 ddlMigrationsMergeAuditFixes）撞号，重编号至 20261285
	// （20261280-20261284 已为本批 knowledge/审计条目占用，20261281 为 twinmonitor
	// 种子）；SQL 文件保留原磁盘文件名——版本唯一性由注册表 Version 字段保证。
	{Version: 20261285, Name: "tool_invocations_workspace", Func: ddlToolInvocationsWorkspace},
	// 20261286 knowledge_graph_embeddings（G-33，2026-10-20，ADR-KN-20261020-H）：
	// 图谱卡片独立向量档——词条文（kind='entity'，每实体一卡）与谓词文（kind='edge'，
	// 每 active semantic 边一卡）注入 RRF 第三腿。ref_id 不建 FK（kind 复用实体/链接
	// 两宿主表，孤儿行由 GraphProjectionWorker 墓碑回收）；可见性不落列，读路径经
	// 宿主文档投影下推 G-08 中央谓词。迁移不带 embedding 列（迁移轨道免 pgvector
	// 依赖先例）：存量库由 EnsureKnowledgeSchema ALTER 补列 + HNSW，维度与
	// knowledge_chunks 同源由 reconcileEmbeddingDim 对账。原拟 20261285 与
	// tool_invocations_workspace 撞号（合并重排后的注册版本唯一）→ 重编号 20261286。
	{Version: 20261286, Name: "knowledge_graph_embeddings", SQL: "sql/migrations/20261286_knowledge_graph_embeddings.sql"},
	// 20261287 knowledge_links_recorded_idx（G-05-asof，2026-10-20，ADR-KN-20261020-J，
	// 索引维度复审 F1[major]）：R 轴 as-of 读索引——ListCollectionLinksAsOf 的
	// R-only/双轴谓词 recorded_at <= $R 原有零索引，valid_to > $R 分支与 GiST 表达式
	// 索引凑不起 BitmapOr → 全库 as-of 图读退化全表 seq scan，且双时态表历史行只增
	// 不删代价线性膨胀。(collection_id, recorded_at) 组合序：collection_id 前置等值
	// + recorded_at 驱动范围，单索引同服务 R-only 与双轴两条 SQL 变体。
	{Version: 20261287, Name: "knowledge_links_recorded_idx", SQL: "sql/migrations/20261287_knowledge_links_recorded_idx.sql"},
	// 20261288 orchestration_cache_entries（D7-F5，2026-10-21）：编排配方缓存
	// 逐行持久化表（PK(workspace_id, task_pattern)，D7-F6 租户分桶）。legacy
	// system_settings 整包 JSON 由应用层 InitFromRepo 一次性逐条导入本表。
	// 原拟 20261287 与 knowledge_links_recorded_idx 撞号 → 重编号 20261288；
	// SQL 文件 2026-10-21 改 canonical 名（migration_version_guard_test 护栏）——
	// schema_migrations 版本唯一性本由注册表 Version 保证，文件名绑定经护栏转正。
	{Version: 20261288, Name: "orchestration_cache_entries", SQL: "sql/migrations/20261288_orchestration_cache_entries.sql"},
	// 20261289 coding_liveness（M4，2026-10-21，ADR-88）：coding_tasks 增 child_pid
	// （进程组根 PID，重启收割 taskkill /T /F）＋ liveness 四字段；coding_agents 增
	// liveness_override（按 key 覆盖阈值，JSON 文本）。存量行 last_active_at 回填
	// updated_at 基线（76 设计「活跃性监管」§B）。两表均为 Ent Schema.Create 管理
	// 的新表，fresh 建表自带全列，本迁移只服务存量库（重复列错误按 DB-N6 视为成功）。
	{Version: 20261289, Name: "coding_liveness", SQL: "sql/migrations/20261289_coding_liveness.sql"},
	// 20261290 chunk_embeddings（G-39，2026-10-21，ADR-KN-20261021-G）：多维度
	// 向量共存侧表——chunk 向量从 knowledge_chunks.embedding（typmod 固化
	// vector(N)，换模型须 ALTER 全表 + reconcileEmbeddingDim 置 NULL 作废，
	// 08-10 事故根因）迁至按 (chunk_id, dim) 分列的 chunk_embeddings；
	// embedding 列裸型 vector（typmod 无关先决，per-dim partial HNSW 由
	// EnsureKnowledgeSchema 注册），reconcileEmbeddingDim 随本轮原子退役。
	// G-33 卡片档（20261286 同源账，ADR-KN-20261020-H）同轮补 dim 列，
	// 裸型化/per-dim 索引与 backfill（JOIN collections 账本 dim，ON CONFLICT
	// 幂等、崩溃可断点续补）走 Ensure 双轨。迁移轨道免 pgvector 依赖先例
	//（20261286）：本 .sql 不建 vector 列、不建 HNSW。编号紧跟 20261289。
	{Version: 20261290, Name: "chunk_embeddings", SQL: "sql/migrations/20261290_chunk_embeddings.sql"},
	// 20261291 session_approval_policies（P0-5 审批工程化，批 A11，2026-10-22）：
	// 会话/Agent 作用域的确定性审批姿态表（ask|never|trusted × tool_pattern ×
	// command_prefix × args_pattern × priority × shadow_only × expires_at），
	// 消费链 BeforeTool 审批策略 gate（paramRuleGate 之后、循环守卫之前）。
	// 档位枚举不落 CHECK（mode TEXT）——D5（P0-5 phase 2）增补 auto 第四档
	// 零迁移直接可写（96-approval-policy-phase2）。
	// 仅建表：不加 ent schema、不播种内置规则；幂等，重跑安全。编号紧跟 20261290。
	{Version: 20261291, Name: "session_approval_policies", SQL: "sql/migrations/20261291_session_approval_policies.sql"},
	// 20261292 memory_facts_cjk_bigram_fts（AMC C3-B 召回基建，2026-10-20 trgm
	// 风暴治本配套——编号顺延 20261291+1）：
	// bigram_text() IMMUTABLE STRICT SQL 函数（连续 CJK 段滑窗二元组 +
	// ASCII 段小写原词）+ 对该表达式的函数式 GIN 索引，L3 召回新增 CJK
	// 全文通道——FTS 'simple' 不分词中文整段成单 lexeme，原 CJK 召回仅靠
	// 20261242 trgm 单通道（其全表 GIN 候选扫描即 10-20 事故根因）。
	// AMC C3 修复 #9：弃用 STORED 生成列（PG≤17 全表重写 + 启动迁移窗口
	// 阻塞写），改函数式 GIN（零 heap 重写）；查询侧写同构表达式命中索引。
	// 幂等（CREATE OR REPLACE FUNCTION / IF NOT EXISTS），存量库重跑安全。
	{Version: 20261292, Name: "memory_facts_cjk_bigram_fts", SQL: "sql/migrations/20261292_memory_facts_cjk_bigram_fts.sql"},
	// 20261293 memory_facts_embedding_due_idx（AMC C3 修复 #7）：
	// MemoryFactIndexSweeper 每 30s 按 (embedding_status IN stale/pending/failed,
	// status='active', deleted_at=空串, attempts 上限+退避) ORDER BY updated_at
	// 拾取行批——无支撑索引时 38 万行/8.2GB 表每 30s 全表排序扫描并挤压
	// 评测期 32 并发搜索。部分索引只覆盖 due 候选谓词，体积极小写放大趋零。
	{Version: 20261293, Name: "memory_facts_embedding_due_idx", SQL: "sql/migrations/20261293_memory_facts_embedding_due_idx.sql"},
	// 20261294 document_versions_chunk_archive（G-32 内容版本链+增量重建基座，
	// 2026-10-22 拍板，ADR-KN-20261022-I）：document_versions 轻版本账本
	//（seed|create|edit|rename|supersede|tombstone）+ chunk_archive（删块同事务
	// 物化归档，无 FK，cited_count 快照随行）+ chunk_embeddings_archive（死化身
	// 向量镜档，与 20261290 同型——embedding 列与 per-dim partial HNSW 由
	// EnsureKnowledgeSchema 双轨补齐，迁移轨道免 pgvector 依赖先例）+
	// knowledge_chunks.content_key 稳定键列（'sha1:'+hex 口径登记）+
	// (doc_id, content_key) 索引 + knowledge_chunk_incarnations 化身区间视图
	//（G-05 as-of 向 chunk 推广的全量时态读基座）。种子=迁移内一次性纯 SQL
	//（content_hash=空串 未知档+asset_hash=正文列值），Ensure 不挂种子循环；
	// 存量 content_key 与文本档版本行 body-hash 富化由 Go 启动回填 runner
	// 幂等分批跑。初稿占用 20261292，当日 C3 连占 20261292/20261293
	//（ee29fca85）→ 顺延（canonical 铁律：SQL 文件名/注册行/设计引用同改
	// 同 commit）；TK-G39-01 DROP 顺延 ≥20261295。
	{Version: 20261294, Name: "document_versions_chunk_archive", SQL: "sql/migrations/20261294_document_versions_chunk_archive.sql"},
	// 20261295 board_run_leases（P0-6 阶段 1a，90-multi-replica-board-lease，
	// 2026-10-22）：PlanBoard DAG 执行租约 PG 行锁表——board_id 主键 +
	// owner_id/expires_at 心跳取址，TryClaim ON CONFLICT 仅过期可收养；
	// (session_id, expires_at) 索引支撑 HasActiveForSession 跨副本门控。
	// 编号顺延当时最大值（20261294）+1，无撞号；仅建表，默认 flag=off
	// 字节级旧行为，ARANEA_BOARD_RUN_LEASE=pg 才消费。幂等，重跑安全。
	{Version: 20261295, Name: "board_run_leases", SQL: "sql/migrations/20261295_board_run_leases.sql"},
	// 20261296 tool_result_spills（C-5 PG SpillStore，91-multi-replica-spill-store，
	// 2026-10-24）：toolspill.Store PG 第二实现——content BYTEA 原字节落行、
	// created_at 定宽布局（C-e #0/#11 教训，不抄 RFC3339Nano 先例）、
	// (session_hash, created_at) 联合索引服务 Put 会话配额 SUM（leading 列
	// 等值，跨会话行过滤走主键）；GC 全表扫为刻意选择（C-f SPILL-PG-01/GC-3
	// 裁断：表量受 MaxTotalBytes 缺省 64MiB 界限定，Q7 接线时再评估单列
	// created_at 索引）。
	// 编号顺延当时最大值（20261295）+1，无撞号。默认 env=fs 档字节级旧行为，
	// ARANEA_TOOLSPILL_STORE=pg 才消费。仅建表：不加 ent schema。幂等，重跑安全。
	{Version: 20261296, Name: "tool_result_spills", SQL: "sql/migrations/20261296_tool_result_spills.sql"},
	// 20261297 skill_trust_columns（P0-7 批 D1，deferred ① Skills ent 两列落账，
	// 2026-10-25）：skill 表增 trust_level/source 两列（TEXT 可空零默认，
	// NULL=未回填）；Func 段 ddlSkillTrustBackfill 三档 value-guarded UPDATE
	// 幂等回填——source 凭 metadata_json.sync_origin 溯源（import→zip_import
	// 余→user_created），trust T2=绑定岗位（agent_runtime_settings 表存在性
	// 探测 + skill_runtime_json.allowed_slugs 与 skill_key 之 SQL 转写
	// NormalizeSlug 比对，CASE 铸型 + jsonb_typeof 双防卫畸形 JSON/非标量行）、
	// T3=存量兼容默认档、T1 本轮恒空集。回填顺序 T2 先于 T3（T3 兜底否则
	// 吃掉 T2 候选）。三处写入路径 Go 侧由 biz.ResolveSkillTrustForPersist
	// 落值（声明只能更严）。列同时由 ent schema 声明，双写幂等。
	// 编号顺延当时最大值（20261296）+1，无撞号。幂等，重跑安全。
	{Version: 20261297, Name: "skill_trust_columns", SQL: "sql/migrations/20261297_skill_trust_columns.sql", Func: ddlSkillTrustBackfill},
	// 20261298 knowledge_source_connectors（G-38 SourceSync W1，37-knowledge
	// §G-38 拍板 P7 重锚——20261297 已被 skill D1 占用，开工 glob 重查
	// 确认 max=20261297 后顺占 20261298–20261301）：连接器主表（kind CHECK
	// 两值）。仅建表+索引：due 拾取部分索引＋workspace＋collection 活性部分
	// 唯一（''::text 谓词规范）＋sync_state 四值 CHECK＋预算三列默认值；双轨
	// EnsureSourceSyncSchema 与四迁移同 commit 镜像。
	{Version: 20261298, Name: "knowledge_source_connectors", SQL: "sql/migrations/20261298_knowledge_source_connectors.sql"},
	// 20261299 knowledge_source_connector_items：指纹表（P3 拍板 a 身份寻址
	// 唯一真相）——(connector_id,external_id) PK＋own_lifecycle adopt 档＋
	// missing 部分索引＋document 倒查。Upsert 语义钉（出席清零 miss）由
	// hand-repo 承担。
	{Version: 20261299, Name: "knowledge_source_connector_items", SQL: "sql/migrations/20261299_knowledge_source_connector_items.sql"},
	// 20261300 knowledge_source_connector_credential：凭据行表（P1 拍板 A，
	// channel_credential 同构；secret_ref 仅存 enc: 信封）＋MCP 20261209
	// ''::text 谓词 partial-unique 活性唯一（软删重建放行）。
	{Version: 20261300, Name: "knowledge_source_connector_credential", SQL: "sql/migrations/20261300_knowledge_source_connector_credential.sql"},
	// 20261301 knowledge_source_connector_runs：轮次史表（finalize单独收口）。
	// P10 硬前置索引 idx_src_runs_conn (connector_id, started_at DESC) 同批；
	// 同事务保 100 轮+90 天 items 姊妹 DELETE 由 hand-repo
	// InsertRunWithRetention 承担（常量 biz/sourcesync.RunKeep/ItemRetention）。
	{Version: 20261301, Name: "knowledge_source_connector_runs", SQL: "sql/migrations/20261301_knowledge_source_connector_runs.sql"},
	// 20261302 executor_waiter_decisions（P0-6 阶段 1b，deferred 战役 D6，
	// 2026-10-26）：跨副本执行等待器决议表——(kind,session_id,scope_id) 三列
	// 主键，TryRecordDecision=INSERT ON CONFLICT DO NOTHING CAS（先到者赢，
	// 严禁 UPDATE 翻案；0 行命中→LoadDecision 读现值）。kind=playbook_confirm
	//（R18 阶段确认）/board_startup（P2-② 首次团队派发对账）/team_agent_loads
	//（DEV-03 槽位快照）。decision BOOLEAN；decided_at 定宽布局同
	// board_run_leases 律。行生命周期：无 sweeper（行量≈决议次数低频有界，
	// 看板清理带删评估记档 97 三件套）。编号顺延当时最大值（20261301
	// knowledge 外商占满 298-301）+1；消费面藏 ARANEA_EXECUTOR_WAITER 档位
	//（缺省 off 字节级旧行为）之后，off 档零写零读。仅建表：不加 ent schema、
	// 不播种。幂等，重跑安全。
	{Version: 20261302, Name: "executor_waiter_decisions", SQL: "sql/migrations/20261302_executor_waiter_decisions.sql"},
	// 20261303 session_seq_counters（P0-6 阶段 2，deferred 战役 D7-1，
	// 2026-10-26）：每会话关键事件 outbox delivery seq 持久计数器——
	// UPSERT ... ON CONFLICT (session_id) DO UPDATE next_seq+1 RETURNING
	// next_seq-1 与 outbox INSERT 同事务，并发副本在计数器行锁上串行，
	// 取号序==提交序==可见序（last_event_id 严格游标回放不吃双副本号段
	// 倒置）。首分配种子 MAX(seq)+2 吸收 off→pg 翻档存量行；混版本窗口
	// 残余冲突由分配器 repair-bump 有界重试（3 次）吸收。消费面藏
	// ARANEA_SEQ_ALLOCATOR=off|pg（缺省 off 字节级旧行为）之后。仅建表：
	// 不加 ent schema、不播种。幂等，重跑安全。
	{Version: 20261303, Name: "session_seq_counters", SQL: "sql/migrations/20261303_session_seq_counters.sql"},
	// 20261304 event_delivery_outbox 认领列（D7-2，2026-10-26）：
	// claimed_by/claimed_at TEXT NOT NULL DEFAULT ''（''=未认领，与
	// executor_waiter_decisions 同律免 NULL 三值；claimed_at 定宽布局
	// 字典序==时序）。ClaimPendingOutboxDeliveries=单语句 CTE
	// FOR UPDATE SKIP LOCKED 认领（channel_delivery_claim 先例），认领
	// 租约缺省 60s 过期可回收。混版本窗口记档：列先行，旧二进制
	// sweeper 不感知认领列仍全扫，重复广播由 at-least-once 契约容重；
	// ARANEA_OUTBOX_SWEEP_CLAIM=off|on（缺省 off=ListPending 字节级旧
	// 行为）须全副本带新二进制后开启。幂等，重跑安全。
	{Version: 20261304, Name: "event_delivery_outbox_claim", SQL: "sql/migrations/20261304_event_delivery_outbox_claim.sql"},
	// 20261305 memory_facts.embedder_epoch（JEV Phase 0 / T4，P20 双 epoch
	// 组合坐标系，2026-10-28）：嵌入流水线世代戳（语义版本串），组合键
	// (provider, model, dim, epoch) 定位一族向量；空串=迁移前存量未分级行。
	// 解决同名模型静默升级/预处理变更后向量不可比的漂移归因缺口。列先行，
	// 消费面（写入盖章+stale 回 pending 清扫+组合键指标分桶）随 T8 shadow
	// 链与后续批次落地，旧二进制零读零写字节级旧行为。raw-SQL 管理表不动
	// ent schema、不播种。编号顺延当时最大值（20261304）+1。幂等，重跑安全。
	{Version: 20261305, Name: "memory_facts_embedder_epoch", SQL: "sql/migrations/20261305_memory_facts_embedder_epoch.sql"},
	// 20261306 twin_openapi_idempotency（三仓联动 P0 底座安全前置，
	// 2026-11-02）：机器面 run 提交幂等键持久化——原进程内 map 重启即
	// 失效，消费方（HCF AGT / NT harness）at-least-once 契约在底座重启
	// 窗口内会产出重复 run。(caller, idem_key) 复合主键，Store=INSERT
	// ... ON CONFLICT DO NOTHING 先到者赢；Store 同事务 lazy GC 早于 7
	// 天的行。旧二进制对本表零读零写。仅建表：不加 ent schema、不播种。
	// 幂等，重跑安全。
	{Version: 20261306, Name: "twin_openapi_idempotency", SQL: "sql/migrations/20261306_twin_openapi_idempotency.sql"},
	// 20261307 turns_v2.runtime_invocation_id（trpc 出库 / session fork
	// 事件边界定位解耦，2026-11-03）：fork 的 WithRunInvocationID 补丁
	// 随出库移除后，框架 invocation id 退化为随机 uuid，turn id 不再能
	// 直连 event->>'invocationId'。本列由 v2 projector 捕获真实
	// invocation id 落库，FindTurnEventBoundary 优先按本列匹配、空值
	// 回退旧语义兼容存量行。仅加列（NOT NULL DEFAULT ''）、不加索引
	// （查询经主键 id 定位），旧二进制零读零写。幂等，重跑安全。
	{Version: 20261307, Name: "turns_v2_runtime_invocation_id", SQL: "sql/migrations/20261307_turns_v2_runtime_invocation_id.sql"},
	// 20261308 coding_workbench（03 方案 P0 外部编码工具看板，2026-11-03）：
	// coding_agents +icon_url/capabilities/default_autonomy（注册表驱动前端渲染），
	// coding_tasks +origin/review_status/review_comment/reviewed_at（看板来源与验收），
	// 新建 coding_task_events 统一步骤事件表（raw-SQL 管理，不加 ent schema，
	// 先例 20261295_board_run_leases）。旧二进制零读零写。幂等，重跑安全。
	{Version: 20261308, Name: "coding_workbench", SQL: "sql/migrations/20261308_coding_workbench.sql"},
	// 20261309 coding_agents_seed（03 方案 P0，2026-11-03）：种 Codex/Claude Code 两条
	// 注册记录（真实图标 + 能力声明 + 默认自治级别），默认 enabled=false，探测后再启用。
	// 幂等：按 (workspace, agent_key) 存在即跳过；不覆盖用户已改配置。
	{Version: 20261309, Name: "coding_agents_seed", Func: ddlCodingAgentsSeed},
	// 20261310 ceoboard_dead_letters 库层幂等兜底部分唯一索引（评审 2026-11-09 M2）：
	// 先清理存量同 (kind,source,ref_key) 未重放重复（保留 id 最大者，与查重
	// "最新优先"语义一致），再建部分唯一索引 ref_key<>'' AND replayed_at IS NULL。
	// DEV 模式 auto-migrate WithDropIndex 会抹掉 schema 外索引——启动期 reconcile
	// （EnsureCeoboardDeadLetterIdemSchema，本表同体 SQL）每次幂等重建。
	// ent schema 不动（部分索引无法经 model 表达）；旧二进制无感知。幂等，重跑安全。
	{Version: 20261310, Name: "ceoboard_dead_letters_unreplayed_ref_uidx", SQL: "sql/migrations/20261310_ceoboard_dead_letters_unreplayed_ref_uidx.sql"},
	// 20261311 ceoboard_webhook_deliveries 幂等维度化 (source,key)（评审 2026-11-09
	// MEDIUM-7）：存储主键改 source:幂等键 复合串（store 层收口拼接），存量裸键行
	// 先复制再删回填；复制失败/超长残留在读侧恒等兼容。DDL/数据均可重入，重跑安全。
	{Version: 20261311, Name: "ceoboard_webhook_deliveries_source_key", SQL: "sql/migrations/20261311_ceoboard_webhook_deliveries_source_key.sql"},
	// 20261312 ceoboard_events_drop_redundant_idx（评审 2026-11-09 D1）：
	// (platform, received_at) 两列索引是 (platform, received_at, event_uid) 的
	// 左前缀冗余，ent schema 已删声明（on-model 收敛）；生产 Schema.Create 不删
	// 索引（无 WithDropIndex），本迁移 DROP INDEX IF EXISTS 收敛存量库；DEV 模式
	// auto-migrate 先删则本迁移 no-op。不改数据，幂等，重跑安全。
	{Version: 20261312, Name: "ceoboard_events_drop_redundant_idx", SQL: "sql/migrations/20261312_ceoboard_events_drop_redundant_idx.sql"},
	// 20261320 builtin_platform_tools_credential_reseed（E 阶段 W1a 凭据托管，
	// 2026-11-09）：credential 工具种子（高风险/默认关/需确认 + ARANEA_CREDENTIAL_TOOLS
	// 环境闸）在存量库中从未插入 → effective keys 查无工具行，credential_*
	// 动词永不装配。种子函数幂等（ON CONFLICT DO NOTHING），重跑安全。
	// 注：credentials / credential_executions 两表为 ent 管理表，生产由
	// Schema.Create 自动建表（ceoboard 先例），无需 CREATE TABLE 迁移。
	{Version: 20261320, Name: "builtin_platform_tools_credential_reseed", Func: ddlBuiltinPlatformTools},
	// 20261321 office_suite（E 阶段 W1c 日程+通知+apps，需求文档 §2，拍板
	// K-1..K-5）：office_events（原生 TIMESTAMPTZ 承载范围聚合与 409 重叠
	// 检测）/office_notifications/office_ical_tokens（token 只存哈希）/
	// office_apps/office_schedule_drafts（审批中心 schedule_draft 领域承载）。
	// 幂等 IF NOT EXISTS，不重写存量行，重跑安全。
	{Version: 20261321, Name: "office_suite", SQL: "sql/migrations/20261321_office_suite.sql"},
	// 20261322 office_mail（E 阶段 W1d 邮件，需求文档 §1，拍板 E-1..E-5）：
	// office_mail_accounts（password_enc 信封密文、无明文列）/office_mail_messages
	//（(account_id,uid) 部分唯一索引幂等 + classification 密级列 + quadrant
	// 预留 + task_ref 回写）/office_mail_attachments（BYTEA+16MB 上限+
	// knowledge_doc_id 回链，ON DELETE CASCADE）/office_tasks（邮件转任务
	// F1 落点，统一任务中心前身）。幂等 IF NOT EXISTS，重跑安全。
	{Version: 20261322, Name: "office_mail", SQL: "sql/migrations/20261322_office_mail.sql"},
	// 20261323 approval_risk_matrix（E 阶段 W1b 审批中心，拍板 A-4）：三级风险 ×
	// approval-policy 四档默认档映射配置表（matcher_key 主键），配置存库可审计
	// 变更（PutRiskMatrix 走 audit）。消费点=approval-policy 求值默认档建议
	// （W3 接线）。幂等 IF NOT EXISTS，双方言一致。
	{Version: 20261323, Name: "approval_risk_matrix", SQL: "sql/migrations/20261323_approval_risk_matrix.sql"},
	// 20261325 memory_content_offboard（E 阶段 W2a D3，拍板 N-1/N-2/N-3）：
	// memory_facts 增 content_enc 信封列（字段级 AES-GCM，CredentialCrypto 密钥，
	// 召回透明解密）+ secops_offboard_requests 离职处置五步台账。content_enc 对历
	// 史行为零影响：列默认空串、写路径补信封、读路径按存在性透明解密。
	{Version: 20261325, Name: "memory_content_offboard", SQL: "sql/migrations/20261325_memory_content_offboard.sql"},
	// 20261326 cron_run_resolved（个人工作台告警 lane 核销）：cron_task_run 增
	// resolved_at/resolved_by（空 = 未核销）与 (status,resolved_at) 索引。Ent
	// Schema.Create 不为存量表补列，故走 ALTER TABLE；幂等 IF NOT EXISTS。
	{Version: 20261326, Name: "cron_run_resolved", SQL: "sql/migrations/20261326_cron_run_resolved.sql"},
	// 20261327 secops_classification_mask（E 阶段 W2b D6，拍板 L-1/L-2/L-4）：
	// 密级体系 + 脱敏五闸数据面，自 workbench schema.sql 语义平移——
	// classification_labels（L1-L5 种子，L3=强制本地）/ model_policy（单行
	// local_threshold 默认 3）/ mask_rules / mask_samples（7 条种子）/
	// mask_proposals（五闸状态机）；sessions + session_runs 增 ceiling 水位线
	// 列（0=未定级；GREATEST 只升不降由写路径保证，Dialect.Greatest）。
	// wb 词表列 TEXT[] 收敛为 wordlist_json；布尔统一 INTEGER 0/1。幂等
	// （IF NOT EXISTS / ON CONFLICT DO NOTHING），双方言一致。
	{Version: 20261327, Name: "secops_classification_mask", SQL: "sql/migrations/20261327_secops_classification_mask.sql"},
	// 20261328 secops_mask_rules_seed（E 阶段 W2b D6 L-2）：脱敏闸四类高频
	// PII 出厂基线规则（身份证/手机号/银行卡/邮箱，占位符算子，全量灰度）。
	// 理由：V3 BeforeModel 钩子的 secondCheck 命中即 fail-closed，规则全空
	// 会让云通道路由对常见 PII 硬失败——基线种子保证开箱可用；后续变更走
	// 五闸流程（V4）。id ASC 顺序保证身份证先于银行卡匹配。幂等 DO NOTHING。
	{Version: 20261328, Name: "secops_mask_rules_seed", SQL: "sql/migrations/20261328_secops_mask_rules_seed.sql"},
	// 20261329 knowledge_doc_classification（E 阶段 W2b D6 L-3 embedding 闸）：
	// knowledge_documents 增 classification 密级列（0=未标，L1-L5 语义随
	// 20261327 标签体系）。embedding 密级闸（验收 #7）按文档密级判定
	// cloud/local 通道；首个写入方为 office 附件 sink 透传。幂等 ALTER，
	// 默认 0 对存量行零影响。
	{Version: 20261329, Name: "knowledge_doc_classification", SQL: "sql/migrations/20261329_knowledge_doc_classification.sql"},
	// 20261330 github_panel（E 阶段 W2c G，需求 §4）：GitHub 研发情报面板
	// 四表——github_repos（watch 清单+健康快照列随行）、github_events
	//（webhook 落库，delivery_id 唯一幂等）、github_sla_snapshots（PR/issue
	// 生命周期一对象一行）、github_trending_reports（热榜结构化分析回链
	// 知识库 L1）。幂等 IF NOT EXISTS。
	{Version: 20261330, Name: "github_panel", SQL: "sql/migrations/20261330_github_panel.sql"},
	// 20261331 office_task_assignee（工作台重新设计第 3 步）：office_tasks 增
	// assignee_kind/assignee_id/assignee_name 三列，任务可指派给 Agent 或团队
	//（source='delegate'，source_ref=承载会话 id）；随手记录 source='note'。
	// 存量行默认空串零影响。幂等 IF NOT EXISTS。
	{Version: 20261331, Name: "office_task_assignee", SQL: "sql/migrations/20261331_office_task_assignee.sql"},
	// 20261332 fleet_records（Harness 多任务运行台，复刻 Orca）：单表 JSON
	// 文档存 worktree/批注/动态/编排/自动化记录，主键 (kind,id)。终端进程
	// 是运行态不落库。幂等 IF NOT EXISTS。
	{Version: 20261332, Name: "fleet_records", SQL: "sql/migrations/20261332_fleet_records.sql"},
	// 20261333 office_events_plan_log（工作台 › 日程 P1）：office_events 增
	// kind（plan|log）/status（todo|doing|done|cancelled）/all_day/outcome，
	// 日程成为「计划 + 工作内容」两本账；log 与全天不参与 409 重叠检测，
	// 提醒只扫未完成的计划。存量行默认值即原语义。幂等 IF NOT EXISTS。
	{Version: 20261333, Name: "office_events_plan_log", SQL: "sql/migrations/20261333_office_events_plan_log.sql"},
	// 20261334 office_mail_p1（工作台 › 邮件 P1）：账号增发件地址 / 服务商 /
	// SMTP / 连接状态 / 首次同步范围；邮件增收件人抄送、已读星标归档、文件夹
	// （inbox|sent|drafts）、清洗后 HTML、Message-ID/References。uid 改存 IMAP
	// UID，唯一索引收窄为收件箱同步行（已发送/草稿 uid=0）。存量邮件按已读入列。
	{Version: 20261334, Name: "office_mail_p1", SQL: "sql/migrations/20261334_office_mail_p1.sql"},
	// 20261335 gateway_webhook_workspace（Harness › 连接 P0）：出站推送按工作区隔离——
	// 原表无 workspace，任一工作区的运行事件推给所有工作区的订阅。存量行空串按 default 对待。
	{Version: 20261335, Name: "gateway_webhook_workspace", SQL: "sql/migrations/20261335_gateway_webhook_workspace.sql"},
	// 20261336 office_task_lifecycle（工作台任务生命周期）：office_tasks 增 session_id
	//（AI 执行的承载会话，存量交办行从 source_ref 回填）与 due_at；status 扩为
	// open|doing|done；新表 office_task_files（BYTEA 附件，任务删除级联）。幂等。
	{Version: 20261336, Name: "office_task_lifecycle", SQL: "sql/migrations/20261336_office_task_lifecycle.sql"},
	// 20261337 knowledge_collection_space（工作台 › 资料 P1）：knowledge_collections 增 space
	//（mine|company）。空串 = 未登记，按后端归（team→company，其余→mine），存量行不回填。幂等。
	{Version: 20261337, Name: "knowledge_collection_space", SQL: "sql/migrations/20261337_knowledge_collection_space.sql"},
	// 20261338 office_mail_trash_spam（工作台 › 邮件）：邮件增 trashed_at（已删除，可恢复）/
	// spam（垃圾邮件）；folder 多 junk（服务器垃圾邮件文件夹同步来的，独立唯一索引）；
	// 账号增 junk_last_uid 游标。幂等。
	{Version: 20261338, Name: "office_mail_trash_spam", SQL: "sql/migrations/20261338_office_mail_trash_spam.sql"},
	// 20261339 office_events_more（工作台 › 日程）：地点、会议链接、分类色、重复规则（RRULE 子集）与
	// 跳过的日期；重复系列 reminded_at 记已提醒那次的开始时间。幂等。
	{Version: 20261339, Name: "office_events_more", SQL: "sql/migrations/20261339_office_events_more.sql"},
	// 20261340 office_mail_more（工作台 › 邮件第二轮）：账号签名 / 存已发送；邮件标签、定时发送；
	// Message-ID 去重索引；拒收名单表 office_mail_blocked。幂等。
	{Version: 20261340, Name: "office_mail_more", SQL: "sql/migrations/20261340_office_mail_more.sql"},
	// 20261341 office_task_executions（任务 ↔ 执行关联）：一个任务挂多次执行（会话、团队运行、流程运行、
	// 编码任务、运行台终端 / 编排、定时任务一轮），取代记在会话 metadata 里的关系。任务删除级联。幂等。
	{Version: 20261341, Name: "office_task_executions", SQL: "sql/migrations/20261341_office_task_executions.sql"},
	// 20261342 control_plane_command_receipt（88-agent-control-plane Slice 1）：
	// 命令 receipt 与 accepted intent 同事务；request_hash 防幂等键改写，
	// dispatch token/lease  fencing 支撑提交后、派发前崩溃的安全重试。
	{Version: 20261342, Name: "control_plane_command_receipt", SQL: "sql/migrations/20261342_control_plane_command_receipt.sql"},
	// 20261343 team_graph_project_workspace：共享 Team 项目根随 Graph 会话持久化，
	// resume/孤儿恢复重注同一受信任根，避免 TeamKey 改名或重启导致工作区漂移。
	{Version: 20261343, Name: "team_graph_project_workspace", SQL: "sql/migrations/20261343_team_graph_project_workspace.sql"},
	// 20261344 agent_bridge_approval：持久审批是真相源，终态 CAS 与唯一审计同事务。
	{Version: 20261344, Name: "agent_bridge_approval", SQL: "sql/migrations/20261344_agent_bridge_approval.sql"},
	// 20261345 control_plane_automation：scoped automation devices / pairing codes / OAuth codes。
	{Version: 20261345, Name: "control_plane_automation", SQL: "sql/migrations/20261345_control_plane_automation.sql"},
	// 20261346 unified_memory_indexes_and_media_cache（统一记忆架构 Phase 2/4，2026-11-30，
	// 避开 20261345 control_plane_automation 顺延至 20261346）：
	// 新增 SHA-256 持久化多模态转写缓存表 memory_media_caption_cache、跨模态视觉向量表
	// memory_visual_vectors，以及 memory_facts 编程域 / 多模态域 / embedder_epoch 漂移扫描部分索引。幂等重跑安全。
	{Version: 20261346, Name: "unified_memory_indexes_and_media_cache", SQL: "sql/migrations/20261346_unified_memory_indexes_and_media_cache.sql"},
	// 20261347 memory_v2_scenes_entity_facts_and_visual_patches（统一记忆 V2 Wave A/C，2026-12-01）：
	// 新增中观主题聚类持久化表 memory_scenes、二值量化多向量晚交互表 memory_visual_patches（PG MaxSim）
	// 以及 memory_entity_facts(entity_id, fact_id) 索引以激活 L3↔L4 HippoRAG 2 二部图桥接。幂等重跑安全。
	{Version: 20261347, Name: "memory_v2_scenes_entity_facts_and_visual_patches", SQL: "sql/migrations/20261347_memory_v2_scenes_entity_facts_and_visual_patches.sql"},
	{Version: 20261348, Name: "coding_dispatch_receipts", SQL: "sql/migrations/20261348_coding_dispatch_receipts.sql"},
	// 20261349 team_agent_audit_columns（Team & Agent 深度审计）：
	// 补齐 agents.metadata_json、agent_runtime_settings.l0_compress_max_trigger_tokens、
	// team_runs.workspace_id、task_dead_letters.workspace_id 及索引。幂等。
	{Version: 20261349, Name: "team_agent_audit_columns", SQL: "sql/migrations/20261349_team_agent_audit_columns.sql"},
	// 20261350 coding_dispatch_receipts_reconcile（2026-12-06 真机回归修复）：
	// 存量库在 2026-12-03 曾以版本号 20261348 记录 agent_bridge_powertools，导致同号
	// 20261348_coding_dispatch_receipts 被迁移器跳过，缺表/缺 review_evidence_id 列致
	// GET /v1/agentbridge/tasks 500。幂等补齐，新旧库重跑均安全。
	{Version: 20261350, Name: "coding_dispatch_receipts_reconcile", SQL: "sql/migrations/20261350_coding_dispatch_receipts_reconcile.sql"},
	// 20261351 llmgateway_persistence（Single-User Production Phase 3）：
	// 嵌入式合规 AI Gateway 状态持久化（llmgateway_state / llmgateway_members /
	// llmgateway_groups / llmgateway_virtual_keys，虚拟密钥仅存 SHA-256 哈希与前缀）。幂等。
	{Version: 20261351, Name: "llmgateway_persistence", SQL: "sql/migrations/20261351_llmgateway_persistence.sql"},
	// 20261352 pending_queue_continuation：追问队列持久行补齐 parent_task_id /
	// synthesis 两列，防止进程重启后排队中的团队收口/续传消息丢失父任务关联。幂等。
	{Version: 20261352, Name: "pending_queue_continuation", SQL: "sql/migrations/20261352_pending_queue_continuation.sql"},
	// 20261353 office_apps_desktop：应用启动器扩展网页 favicon（icon_data）与
	// 操作系统桌面快捷方式（kind / target_path / launch_args / working_dir）。幂等。
	{Version: 20261353, Name: "office_apps_desktop", SQL: "sql/migrations/20261353_office_apps_desktop.sql"},
	// 20261354 office_apps_auth：网页应用支持加密登录凭据（auth_secret_enc）与
	// 独立持久浏览器会话（persist_session / auth_mode / 填表选择器 / 请求头配置）。幂等。
	{Version: 20261354, Name: "office_apps_auth", SQL: "sql/migrations/20261354_office_apps_auth.sql"},
	// 20261360 memory_evidence_chunks（原文证据层，2026-12-07）：逐字保存用户与助手
	// 原话的约 300 词切块（说话人、时间），配合 memory_evidence_vectors 向量表做
	// 词面+向量融合召回并带回相邻轮次。20261355–20261359 留给并行会话。幂等。
	{Version: 20261360, Name: "memory_evidence_chunks", SQL: "sql/migrations/20261360_memory_evidence_chunks.sql"},
	// 20261361 memory_evidence_text_index：证据层 pg_trgm + FTS GIN 索引，仅 Postgres。
	{Version: 20261361, Name: "memory_evidence_text_index", Func: ddlMemoryEvidenceTextIndex},
	// 20261371 session_summary_heading_backfill（工作台对话页检查 B3）：清空被误存成
	// 摘要模板标题（"# 0. Handoff Card"）的会话列表摘要。20261362–20261370 留给并行会话。幂等。
	{Version: 20261371, Name: "session_summary_heading_backfill", SQL: "sql/migrations/20261371_session_summary_heading_backfill.sql"},
	{Version: 20261372, Name: "office_event_occurrences", SQL: "sql/migrations/20261372_office_event_occurrences.sql"},
	// 20261380 llmgateway_key_purpose（多套餐汇聚 P0）：虚拟密钥加用途列，编码套餐只给
	// 编码命令行的密钥用；空值 = 平台自己的 Agent。20261373–20261379 留给并行会话。幂等。
	{Version: 20261380, Name: "llmgateway_key_purpose", SQL: "sql/migrations/20261380_llmgateway_key_purpose.sql"},
	// 20261381 office_projects（工作台 › 项目）：新增 office_projects（五阶段 + 三态健康度双维度）、
	// office_project_milestones（里程碑）、office_project_seeds（首次示例幂等记账），
	// 以及 office_tasks.project_id 关联列。幂等。
	{Version: 20261381, Name: "office_projects", SQL: "sql/migrations/20261381_office_projects.sql"},
	// 20261382 office_project_seed_v2：示例账本增加 seed_version 列，增量补齐覆盖全五阶段的 8 条模拟项目。幂等。
	{Version: 20261382, Name: "office_project_seed_v2", SQL: "sql/migrations/20261382_office_project_seed_v2.sql"},
	// 20261383 office_mail_contacts_and_bcc：邮件写信通讯录联系人表（office_mail_contacts）与密送列（bcc_addrs）。幂等。
	{Version: 20261383, Name: "office_mail_contacts_and_bcc", SQL: "sql/migrations/20261383_office_mail_contacts_and_bcc.sql"},
}
