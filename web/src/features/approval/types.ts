// E 阶段 W1b 统一审批中心（需求文档 §5，拍板 A-1/A-4）页面类型。
// ApprovalItem 统一形状来自 approval.v1；决议出口仍走各领域 RPC
// （任务验收→agentbridge ReviewTask，进化建议→agent Apply/Reject，
// 技能审批→skill Approve/Reject）——聚合端点只读，不另开写旁路。

export type ApprovalKindKey =
  | 'task_review'
  | 'mask_proposal'
  | 'offboard_export'
  | 'evolution_suggestion'
  | 'skill_approval'
  | 'schedule_draft'
  | 'memory_fact';

export type RiskLevelKey = 'low' | 'medium' | 'high';

/** 决议动作。archive 仅 task_review 支持（ReviewTask 三动作契约）。 */
export type DecideAction = 'approve' | 'reject' | 'archive';

export type ApprovalItemRow = {
  kind: ApprovalKindKey;
  id: string;
  title: string;
  summary: string;
  /** context_json 解析后的对象；解析失败为 null（页面回退展示原文）。 */
  context: Record<string, unknown> | null;
  context_raw: string;
  risk_level: RiskLevelKey | '';
  requester: string;
  /** 归因专项 agent_key；空串 = 该源无法归因（业务线按 — 处理，不摊派） */
  agent_key: string;
  created_at: string;
};

/** 审批条目按需拉取的领域业务详情（诊断根因、变更预览、目标名称、沙箱结果与直达路由）。 */
export type ApprovalItemDetail = {
  /** 问题诊断 / 触发原因 / 任务摘要等完整业务说明 */
  diagnosis: string;
  /** 任务原始指令或额外背景（如 task_review.prompt） */
  prompt?: string;
  /** 失败报错信息（如 task_review.error） */
  errorText?: string;
  /** 建议修改预览 / 草案正文（unified diff 或 skill draft body） */
  diffPreview?: string;
  /** 细分建议类型（prompt / persona / skill / orchestration_optimization 等） */
  suggestionType?: string;
  /** 目标对象的可读名称（如 Agent 显示名 / 技能名 / 项目名） */
  targetName?: string;
  /** 目标对象副说明（如 Agent 模型或描述） */
  targetSub?: string;
  /** 是否携带可执行自动补丁；false 表示仅巡检提示，点击「通过」会被后端拦截 */
  applicable?: boolean;
  /** 沙箱验证详细结果对象 */
  sandboxResult?: Record<string, unknown> | null;
  /** 日程草案结构化条目（schedule_draft） */
  scheduleItems?: { title: string; start?: string; end?: string; note?: string }[];
  /** 跳转源对象的站内路由 */
  targetRoute?: string;
};

export type RiskMatrixRowModel = {
  matcher_key: string;
  risk: RiskLevelKey;
  default_mode: string; // never|auto|ask|trusted（与 approval-policy 四档一致）
  auto_approve_times: number;
  updated_by: string;
  updated_at: string;
};

/** 聚合器实际覆盖的四类（task_review/evolution_suggestion/skill_approval/
 *  schedule_draft，W1c 起）；其余三类为 proto 预留，列表恒空。 */
export const APPROVAL_KINDS: ApprovalKindKey[] = [
  'task_review',
  'evolution_suggestion',
  'skill_approval',
  'mask_proposal',
  'offboard_export',
  'schedule_draft',
  'memory_fact',
];

export const RISK_LEVELS: RiskLevelKey[] = ['low', 'medium', 'high'];

export const MATRIX_MODES = ['never', 'auto', 'ask', 'trusted'] as const;

/** 聚合器有写出口的四类；其余为 proto 预留，列表恒空，不可勾选/批量裁决。 */
export const DECIDABLE_KINDS: ApprovalKindKey[] = [
  'task_review',
  'evolution_suggestion',
  'skill_approval',
  'schedule_draft',
];

export function approvalItemKey(item: Pick<ApprovalItemRow, 'kind' | 'id'>): string {
  return `${item.kind}:${item.id}`;
}

/**
 * 该条审批是否支持某动作。archive 仅 task_review（ReviewTask 三动作契约）；
 * 其余可裁决类支持 approve / reject。
 */
export function canDecideApproval(kind: ApprovalKindKey, action: DecideAction = 'approve'): boolean {
  if (!DECIDABLE_KINDS.includes(kind)) return false;
  if (action === 'archive') return kind === 'task_review';
  return true;
}

export function emptyMatrixRow(): RiskMatrixRowModel {
  return {
    matcher_key: '',
    risk: 'medium',
    default_mode: 'ask',
    auto_approve_times: 0,
    updated_by: '',
    updated_at: '',
  };
}
