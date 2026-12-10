// office 套件页内模型（E 阶段 W1c；字段 snake_case 与页内既有行模型同约，
// wire 映射集中在 api.ts）。

export type OfficeEventSource = 'manual' | 'task_schedule' | 'agent_draft' | '';

export type OfficeEventRow = {
  id: string;
  task_ref: string;
  task_title: string;
  title: string;
  note: string;
  /** RFC3339（ proto Timestamp 线格式）。 */
  start_at: string;
  end_at: string;
  timezone: string;
  reminder_minutes: number;
  source: OfficeEventSource;
  /** 日程 P1：plan 计划（打算做的）| log 工作内容（已经做了的） */
  kind: OfficeEventKind;
  /** todo 未开始 | doing 进行中 | done 已完成 | cancelled 已取消；逾期不存，按结束时间算 */
  status: OfficeEventStatus;
  all_day: boolean;
  /** 完成情况 / 结果 */
  outcome: string;
  location: string;
  url: string;
  /** 分类色：'' 默认 | work | meeting | personal | focus | travel */
  color: string;
  /** 重复规则（RRULE 子集）；空 = 不重复 */
  rrule: string;
  /** 跳过的日期 YYYY-MM-DD，逗号分隔 */
  exdates: string;
  /** 原始重复日期 YYYY-MM-DD；分离实例改期后仍保留，空 = 非重复实例。 */
  recurrence_day: string;
  /** 分离实例所属的根系列 ID；普通日程与根系列的展开项为空。 */
  series_id?: string;
};

export type OfficeEventKind = 'plan' | 'log';
export type OfficeEventStatus = 'todo' | 'doing' | 'done' | 'cancelled';

export type OfficeNotificationRow = {
  id: string;
  kind: string;
  title: string;
  body: string;
  link: string;
  read: boolean;
  created_at: string;
};

export type ICalTokenRow = {
  id: string;
  name: string;
  /** 仅创建当次响应携带（相对路径，前端拼 origin）；列表恒空。 */
  feed_url: string;
  created_at: string;
  revoked_at: string;
};

export type OfficeAppKind = 'web' | 'desktop';
export type OfficeAppAuthMode = 'none' | 'form' | 'cookie' | 'header';

export type OfficeAppRow = {
  id: string;
  name: string;
  url: string;
  icon: string;
  group_name: string;
  sort_order: number;
  kind: OfficeAppKind;
  target_path: string;
  launch_args: string;
  working_dir: string;
  icon_data: string;
  auth_mode: OfficeAppAuthMode;
  auth_username: string;
  has_auth_secret: boolean;
  persist_session: boolean;
  auth_login_url: string;
  auth_user_selector: string;
  auth_pass_selector: string;
  auth_submit_selector: string;
  auth_header_name: string;
  auth_auto_submit: boolean;
};

export type WebIconFetchResult = {
  icon_data: string;
  page_title: string;
  resolved_url: string;
};

export type LocalShortcutRow = {
  name: string;
  shortcut_path: string;
  target_path: string;
  source: 'desktop' | 'start_menu' | string;
};

// ---------- W1d 邮件聚合 ----------

export type MailTlsMode = 'TLS_MODE_TLS' | 'TLS_MODE_STARTTLS' | 'TLS_MODE_NONE';

export type MailAccountRow = {
  id: string;
  name: string;
  host: string;
  port: number;
  tls_mode: MailTlsMode;
  username: string;
  last_uid: number;
  /** RFC3339；空串 = 从未同步。 */
  last_sync_at: string;
  /** 发件地址 */
  email: string;
  /** 服务商预设键（qq / exmail / 163 …）；手动填为空 */
  provider: string;
  smtp_host: string;
  smtp_port: number;
  smtp_tls: MailTlsMode | 'TLS_MODE_UNSPECIFIED';
  /** '' 未检查 | ok | auth_failed | unreachable */
  status: '' | 'ok' | 'auth_failed' | 'unreachable' | string;
  /** dns | unreachable | tls | auth | protocol */
  last_error: string;
  /** 签名（纯文本），写信时自动带上 */
  signature: string;
  /** 发出的信同时存一份到服务器「已发送」 */
  save_sent: boolean;
};

/** 邮件页视图（左栏）。 */
export type MailView =
  | 'inbox'
  | 'unread'
  | 'action'
  | 'flagged'
  | 'task'
  | 'attachments'
  | 'sent'
  | 'drafts'
  | 'archived'
  | 'spam'
  | 'trash';

export type MailboxSummaryRow = {
  inbox_unread: number;
  action_needed: number;
  flagged: number;
  task: number;
  attachments: number;
  sent: number;
  drafts: number;
  archived: number;
  /** 垃圾邮件里没读的 */
  spam_unread: number;
  /** 已删除里的总数 */
  trash: number;
  /** 各标签的邮件数 */
  labels: Array<{ name: string; count: number }>;
  /** 账号 id → 收件箱未读 */
  accounts: Record<string, number>;
};

export type MailProviderRow = {
  found: boolean;
  key: string;
  name: string;
  imap_host: string;
  imap_port: number;
  imap_tls: MailTlsMode;
  smtp_host: string;
  smtp_port: number;
  smtp_tls: MailTlsMode;
  /** false = 要 OAuth 登录，暂不支持 */
  supported: boolean;
  detected_by: '' | 'domain' | 'mx' | string;
};

export type MailTestResult = {
  imap_ok: boolean;
  imap_error: string;
  inbox_count: number;
  smtp_ok: boolean;
  smtp_error: string;
  smtp_skipped: boolean;
};

export type MailTriageResult = {
  quadrant: string;
  label: string;
  reason: string;
  source: string;
};

export type MailReplyDraftResult = {
  subject: string;
  to: string;
  body: string;
  source: string;
};

export type MailComposeAssistMode = 'draft' | 'formal' | 'concise' | 'polite' | 'translate_en' | 'translate_zh';

export type MailComposeAssistResult = {
  subject: string;
  body: string;
  source: string;
};

export type MailContactSource = 'saved' | 'workspace' | 'frequent' | 'account' | string;

export type MailMessageRow = {
  id: string;
  account_id: string;
  subject: string;
  sender: string;
  snippet: string;
  /** RFC3339；空串 = 无 Date 头（按 created_at 兜底排序）。 */
  received_at: string;
  task_ref: string;
  /** 四象限分拣（Q1/Q2/Q3/Q4），未分拣为空 */
  quadrant?: string;
  has_attachments: boolean;
  /** 收件人 / 抄送 / 密送（解码后原文） */
  to: string;
  cc: string;
  bcc?: string;
  seen: boolean;
  flagged: boolean;
  archived: boolean;
  /** inbox | sent | drafts | junk（服务器垃圾邮件文件夹同步来的） */
  folder: string;
  /** 在「已删除」里 */
  trashed: boolean;
  spam: boolean;
  labels: string[];
  /** 定时发送的草稿：RFC3339；空 = 普通草稿 */
  send_at: string;
};

export type MailAttachmentRow = {
  id: string;
  message_id: string;
  filename: string;
  content_type: string;
  size: number;
  knowledge_doc_id: string;
};

/** 个人任务（负责人是当前用户；邮件转任务与手工新建同表）。 */
export type OfficeTaskRow = {
  id: string;
  title: string;
  body: string;
  source: 'manual' | 'mail' | 'delegate' | 'note' | string;
  /** 邮件转任务：邮件 id；指令栏交办：承载会话 id */
  source_ref: string;
  /** open 待办 | doing 我在做 | done 已完成（派给 AI 的保持 open，进度看会话） */
  status: OfficeTaskStatus | string;
  /** 空 = 负责人是本人；agent / team = 派给了 AI */
  assignee_kind: string;
  assignee_id: string;
  assignee_name: string;
  /** AI 执行的承载会话；没派给 AI 为空 */
  session_id: string;
  /** 归属项目 id（office_projects.id）；空 = 未归属项目 */
  project_id?: string;
  /** RFC3339；空串 = 没设到期 */
  due_at: string;
  file_count: number;
  created_at: string;
  updated_at: string;
};

export type OfficeTaskStatus = 'open' | 'doing' | 'done';

/** 任务附件元数据。 */
export type OfficeTaskFileRow = {
  id: string;
  task_id: string;
  filename: string;
  content_type: string;
  size: number;
  created_at: string;
};

// ---------- 工作台 › 项目（五阶段生命周期 + 独立三态健康度 + 里程碑） ----------

export type OfficeProjectStage = 'planning' | 'active' | 'review' | 'paused' | 'completed';
export type OfficeProjectHealth = 'on_track' | 'at_risk' | 'delayed';
export type OfficeProjectCategory = 'product_rd' | 'business_ops' | 'infra_internal';
export type OfficeProjectPriority = 'urgent' | 'high' | 'normal';
export type OfficeProjectOwnerKind = 'me' | 'agent' | 'team';

export type OfficeProjectMilestoneRow = {
  id: string;
  project_id: string;
  title: string;
  target_date: string;
  done: boolean;
  done_at: string;
  sort_order: number;
  created_at: string;
};

export type OfficeProjectRow = {
  id: string;
  code: string;
  name: string;
  category: OfficeProjectCategory;
  stage: OfficeProjectStage;
  health: OfficeProjectHealth;
  effective_health: OfficeProjectHealth;
  overdue_days: number;
  priority: OfficeProjectPriority;
  goal: string;
  risk_note: string;
  company_id: string;
  company_name: string;
  owner_kind: OfficeProjectOwnerKind;
  owner_id: string;
  owner_name: string;
  coding_project_name: string;
  repo_path: string;
  progress_pct: number;
  effective_progress_pct: number;
  start_date: string;
  target_date: string;
  completed_at: string;
  task_total: number;
  task_done: number;
  task_doing: number;
  milestone_total: number;
  milestone_done: number;
  milestones: OfficeProjectMilestoneRow[];
  created_at: string;
  updated_at: string;
};
