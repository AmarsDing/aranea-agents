import { kratosApi } from '../../services/axiosHandler';

export interface WorktreeCheckpointItem {
  workspace_id: string;
  status: string;
  comment: string;
  agent?: string;
  updated_at: string;
}

export interface ExtensionsOverviewResponse {
  workspace_id: string;
  gateway: {
    active: boolean;
    models: string[];
    recent_requests: number;
    total_cost_micro: number;
    redacted_hits: number;
  };
  mcphub: {
    active: boolean;
    tool_count: number;
    on_demand_threshold: number;
    tools?: string[];
  };
  fleet_phase3: {
    checkpoints: WorktreeCheckpointItem[];
    hibernation_idle: string;
    resumable_agents: string[];
    savings_summary: {
      job_count: number;
      small_spend_micro_usd: number;
      total_saved_micro_usd: number;
    };
  };
  duty_engine: {
    max_daily_claims: number;
    max_questions_per_cycle: number;
    max_rework_cycles: number;
    max_pr_handbacks: number;
    observation_days: number;
    reconcile_minutes: number;
    lockdown_agents: string[];
  };
}

export interface RegisterMemberPayload {
  id: string;
  provider_name: string;
  protocol: 'openai-chat' | 'openai-responses' | 'anthropic' | 'gemini';
  base_url: string;
  api_key?: string;
  model: string;
  auth_kind: 'api_key' | 'coding_plan' | 'local_model';
}

export interface IssueVirtualKeyPayload {
  agent_key: string;
  budget_micro_usd: number;
  ttl_minutes: number;
}

export interface IssuedVirtualKeyResponse {
  id: string;
  token: string;
  workspace_id: string;
  budget_micro_usd: number;
  expires_at: string;
  fleet_env: string[];
}

export interface DiscussionRecommendResponse {
  format: 'roundtable' | 'review' | 'research';
  reason: string;
  anonymous_aliases: Record<string, string>;
  coding_task_brief?: string;
}

export interface HandoffPreviewResponse {
  from_agent: string;
  to_agent: string;
  target_permission: string;
  markdown_prompt: string;
}

export interface LockdownVerifyResponse {
  agent: string;
  capabilities: { supported: boolean; images: boolean };
  sanitized_output: string;
  redacted: boolean;
}

export async function fetchExtensionsOverview(): Promise<ExtensionsOverviewResponse> {
  const { data } = await kratosApi.get<ExtensionsOverviewResponse>('/v1/extensions/overview');
  return data;
}

export async function registerGatewayMember(
  payload: RegisterMemberPayload,
): Promise<{ ok: boolean; models: string[] }> {
  const { data } = await kratosApi.post<{ ok: boolean; models: string[] }>('/v1/extensions/gateway/members', payload);
  return data;
}

export async function issueGatewayVirtualKey(payload: IssueVirtualKeyPayload): Promise<IssuedVirtualKeyResponse> {
  const { data } = await kratosApi.post<IssuedVirtualKeyResponse>('/v1/extensions/gateway/keys', payload);
  return data;
}

export async function searchMCPHubTools(query: string): Promise<Record<string, unknown>> {
  const { data } = await kratosApi.post<Record<string, unknown>>('/v1/extensions/mcphub/search', { query });
  return data;
}

export async function saveFleetCheckpoint(payload: {
  workspace_id: string;
  status: string;
  comment: string;
  agent?: string;
}): Promise<WorktreeCheckpointItem> {
  const { data } = await kratosApi.post<WorktreeCheckpointItem>('/v1/extensions/fleet/checkpoints', payload);
  return data;
}

export async function recommendDiscussionFormat(topic: string): Promise<DiscussionRecommendResponse> {
  const { data } = await kratosApi.post<DiscussionRecommendResponse>('/v1/extensions/discussion/recommend', {
    topic,
    members: [
      { id: 'm1', display_name: 'Claude', is_moderator: true },
      { id: 'm2', display_name: 'Codex' },
      { id: 'm3', display_name: 'Gemini' },
    ],
  });
  return data;
}

export async function previewCrossCLIHandoff(payload: {
  from_agent: string;
  to_agent: string;
  permission: string;
  target_perms: string[];
  work_dir: string;
  branch: string;
  user_note: string;
}): Promise<HandoffPreviewResponse> {
  const { data } = await kratosApi.post<HandoffPreviewResponse>('/v1/extensions/handoff/preview', {
    ...payload,
    turns: [],
  });
  return data;
}

export async function verifyChannelLockdown(payload: {
  agent: string;
  platform: string;
  sample_text: string;
}): Promise<LockdownVerifyResponse> {
  const { data } = await kratosApi.post<LockdownVerifyResponse>('/v1/extensions/lockdown/verify', payload);
  return data;
}
