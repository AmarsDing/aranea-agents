import { defineStore } from 'pinia';
import { ref, watch } from 'vue';
import { useToolsStore } from './index';
import { useAgentsCatalogStore } from '../agents/catalog';
import {
  fetchToolAgentBindingSummary,
  type ToolAgentBindingSummary,
} from '../../features/tools/toolAgentBindingSummary';
import { toolToUpsertInput } from '../../features/tools/toolFormPatch';
import { countToolParamRules } from '../../features/tools/api';
import { listPlugins } from '../../features/plugins/api';
import type { ToolPolicyInput } from '../../components/tools/toolPolicyLayers';
import { i18n } from '../../i18n';
import type { Tool, ToolAgentOverride, ToolInvocation, ToolTestResult } from '../../features/tools/types';

export type ToolOverrideForm = {
  agent_id: string;
  mode: string;
  requires_confirmation: boolean;
  config_override_json: string;
};

export const useToolDetailStore = defineStore('toolDetail', () => {
  const toolsStore = useToolsStore();
  const agentsCatalog = useAgentsCatalogStore();

  const open = ref(false);
  const tool = ref<Tool | null>(null);
  const activeTab = ref('overview');

  const overrides = ref<ToolAgentOverride[]>([]);
  const overridesLoading = ref(false);
  const recentRuns = ref<ToolInvocation[]>([]);
  const runsLoading = ref(false);
  const testArgsJson = ref('{}');
  const testTimeoutSec = ref(30);
  const testRunning = ref(false);
  const testResult = ref<ToolTestResult | null>(null);
  const overrideEditorOpen = ref(false);
  const editingOverride = ref<ToolAgentOverride | null>(null);
  const overrideSaving = ref(false);
  const overrideForm = ref<ToolOverrideForm>({
    agent_id: '',
    mode: 'inherit',
    requires_confirmation: false,
    config_override_json: '{}',
  });
  const configJson = ref('{}');
  const configSaving = ref(false);
  const agentBindingSummary = ref<ToolAgentBindingSummary | null>(null);
  const agentBindingLoading = ref(false);
  // 聚合接口失败标记：失败时 Agent Tab 展示错误条 + 重试，避免空白面板。
  const agentBindingError = ref(false);
  const agentOptions = ref<{ label: string; value: string }[]>([]);
  const agentsLoading = ref(false);

  // Tab 懒加载标记：每个 tab 的远端数据仅在首次进入时请求，
  // 避免打开抽屉时并发所有接口（曾叠加 N+1 扫描导致长时间白屏）。
  const runsLoaded = ref(false);
  const agentsTabLoaded = ref(false);

  // 抽屉会话序号：切换工具或关闭抽屉时递增，丢弃旧工具滞后返回的响应避免数据串台。
  let detailSeq = 0;

  function toolKey(): string {
    return tool.value?.key?.trim() || tool.value?.id?.trim() || '';
  }

  function syncConfigFromTool() {
    configJson.value = tool.value?.config_json || '{}';
  }

  async function loadOverrides() {
    const key = toolKey();
    if (!key) return;
    const seq = detailSeq;
    overridesLoading.value = true;
    try {
      const result = await toolsStore.fetchOverrides(key);
      if (seq !== detailSeq) return;
      overrides.value = result;
    } catch (err) {
      if (seq !== detailSeq) return;
      console.warn('[toolDetail] loadOverrides failed:', err);
      overrides.value = [];
    } finally {
      if (seq === detailSeq) overridesLoading.value = false;
    }
  }

  async function loadRecentRuns() {
    const key = toolKey();
    if (!key) return;
    const seq = detailSeq;
    runsLoading.value = true;
    try {
      const res = await toolsStore.fetchToolRuns(key, { page: 1, page_size: 20 });
      if (seq !== detailSeq) return;
      recentRuns.value = res.items;
    } catch (err) {
      if (seq !== detailSeq) return;
      // 失败回退空态并保持可重试（tab 懒加载标记不置位前的失败会在下次进入重试）；
      // warn 预警避免与真「无调用记录」不可区分。
      console.warn('[toolDetail] loadRecentRuns failed:', err);
      recentRuns.value = [];
    } finally {
      if (seq === detailSeq) runsLoading.value = false;
    }
  }

  async function loadAgentBindingSummary() {
    const key = toolKey();
    if (!key) {
      agentBindingSummary.value = null;
      agentBindingError.value = false;
      return;
    }
    const seq = detailSeq;
    agentBindingLoading.value = true;
    agentBindingError.value = false;
    try {
      const summary = await fetchToolAgentBindingSummary(key);
      if (seq !== detailSeq) return;
      agentBindingSummary.value = summary;
    } catch {
      if (seq !== detailSeq) return;
      agentBindingSummary.value = null;
      agentBindingError.value = true;
    } finally {
      if (seq === detailSeq) agentBindingLoading.value = false;
    }
  }

  // 「生效规则」页签：确认守卫 / 权限守卫两个插件的启用与配置 + 这个工具的参数规则条数
  const policy = ref<ToolPolicyInput | null>(null);
  const policyLoading = ref(false);
  const policyLoaded = ref(false);

  async function loadPolicy() {
    const key = toolKey();
    if (!key) return;
    const seq = detailSeq;
    policyLoading.value = true;
    try {
      const [plugins, rules] = await Promise.all([
        listPlugins({ page_size: 100 }).catch(() => null),
        countToolParamRules(key).catch(() => null),
      ]);
      if (seq !== detailSeq) return;
      const pick = (k: string) => {
        const p = plugins?.items.find((x) => x.key === k);
        return p
          ? { enabled: p.enabled, config_json: p.config_json, default_config_json: p.default_config_json }
          : null;
      };
      policy.value = {
        confirmationGuard: pick('confirmation_guard'),
        permissionGuard: pick('permission_guard'),
        paramRuleCount: rules,
      };
    } finally {
      if (seq === detailSeq) policyLoading.value = false;
    }
  }

  function ensureTabData(tab: string) {
    if (tab === 'policy' && !policyLoaded.value) {
      policyLoaded.value = true;
      void loadPolicy();
      return;
    }
    if (tab === 'overview' && !runsLoaded.value) {
      runsLoaded.value = true;
      void loadRecentRuns();
      return;
    }
    if (tab === 'agents' && !agentsTabLoaded.value) {
      agentsTabLoaded.value = true;
      void Promise.all([loadAgentBindingSummary(), loadOverrides()]);
    }
  }

  function resetDetailState() {
    detailSeq++;
    runsLoaded.value = false;
    policyLoaded.value = false;
    policy.value = null;
    agentsTabLoaded.value = false;
    overrides.value = [];
    recentRuns.value = [];
    agentBindingSummary.value = null;
    agentBindingError.value = false;
    testResult.value = null;
    testArgsJson.value = '{}';
    overridesLoading.value = false;
    runsLoading.value = false;
    agentBindingLoading.value = false;
    policyLoading.value = false;
  }

  function openDetail(t: Tool) {
    resetDetailState();
    tool.value = t;
    activeTab.value = 'overview';
    syncConfigFromTool();
    open.value = true;
    ensureTabData('overview');
  }

  /** 后台静默刷新 tool 对象（不重置 tab 与已加载数据）。 */
  function updateTool(t: Tool) {
    tool.value = t;
    syncConfigFromTool();
  }

  function closeDetail() {
    open.value = false;
  }

  /** 执行在线测试。失败抛错（UI 反馈由 Page 层编排，红线 #4）。 */
  async function runToolTest(): Promise<ToolTestResult> {
    const t = tool.value;
    if (!t?.id) {
      throw new Error(i18n.global.t('toolsPage.detail.testMissingId'));
    }
    testRunning.value = true;
    testResult.value = null;
    try {
      testResult.value = await toolsStore.runToolTest(t.id, testArgsJson.value, testTimeoutSec.value);
      await loadRecentRuns();
      return testResult.value;
    } finally {
      testRunning.value = false;
    }
  }

  function openOverrideEditor(o: ToolAgentOverride | null, presetAgentId?: string) {
    editingOverride.value = o;
    if (o) {
      overrideForm.value = {
        agent_id: o.agent_id,
        mode: o.mode,
        requires_confirmation: o.requires_confirmation,
        config_override_json: o.config_override_json,
      };
    } else {
      overrideForm.value = {
        agent_id: presetAgentId ?? '',
        mode: 'inherit',
        requires_confirmation: false,
        config_override_json: '{}',
      };
    }
    overrideEditorOpen.value = true;
    loadAgentOptions();
  }

  async function loadAgentOptions() {
    if (agentOptions.value.length > 0) return;
    agentsLoading.value = true;
    try {
      const agents = await agentsCatalog.fetchAgents({ limit: 500 }); // shortcut: 后端上限 500；Agent 超过 500 个时改成服务端搜索
      agentOptions.value = agents.map((a) => ({
        label: a.display_name || a.agent_key || a.id,
        value: a.id,
      }));
    } catch (err) {
      console.warn('[toolDetail] loadAgentOptions failed:', err);
      agentOptions.value = [];
    } finally {
      agentsLoading.value = false;
    }
  }

  /** 保存 Agent 覆盖。JSON 非法或 API 失败时抛出用户可读 Error（UI 反馈由 Page 层编排）。 */
  async function saveOverride() {
    const key = toolKey();
    if (!key) return;
    try {
      JSON.parse(overrideForm.value.config_override_json.trim() || '{}');
    } catch {
      throw new Error(i18n.global.t('toolsPage.override.invalidJson'));
    }
    overrideSaving.value = true;
    try {
      await toolsStore.saveOverride({
        tool_id: key,
        agent_id: overrideForm.value.agent_id,
        // enabled 列在运行时不参与判定（启停由 mode 决定），恒置 true 归一化存储。
        enabled: true,
        mode: overrideForm.value.mode,
        config_override_json: overrideForm.value.config_override_json,
        requires_confirmation: overrideForm.value.requires_confirmation,
      });
      overrideEditorOpen.value = false;
      await loadOverrides();
      await loadAgentBindingSummary();
    } finally {
      overrideSaving.value = false;
    }
  }

  /** 删除 Agent 覆盖（确认弹窗在 Page 层）。失败抛错。 */
  async function removeOverride(o: ToolAgentOverride) {
    const key = toolKey();
    if (!key) return;
    await toolsStore.removeOverride(key, o.agent_id);
    await loadOverrides();
    await loadAgentBindingSummary();
  }

  /** 保存配置 Schema。JSON 非法或 API 失败时抛出用户可读 Error。 */
  async function saveConfigSchema(schemaJson: string) {
    const t = tool.value;
    if (!t?.id) return;
    try {
      JSON.parse(schemaJson || '{}');
    } catch (err) {
      const detail = err instanceof Error ? err.message : '';
      throw new Error(i18n.global.t('toolsPage.detail.invalidSchemaJson', { detail }), { cause: err });
    }
    configSaving.value = true;
    try {
      const updated = await toolsStore.editTool(t.id, toolToUpsertInput(t, { config_schema_json: schemaJson }));
      tool.value = updated;
    } finally {
      configSaving.value = false;
    }
  }

  /** 保存当前配置。JSON 非法或 API 失败时抛出用户可读 Error。 */
  async function saveConfig() {
    const t = tool.value;
    if (!t?.id) return;
    try {
      JSON.parse(configJson.value || '{}');
    } catch (err) {
      const detail = err instanceof Error ? err.message : '';
      throw new Error(i18n.global.t('toolsPage.detail.invalidConfigJson', { detail }), { cause: err });
    }
    configSaving.value = true;
    try {
      const updated = await toolsStore.editToolConfig(t.id, configJson.value);
      tool.value = updated;
      configJson.value = updated.config_json || configJson.value;
      // 配置影响生效状态（如 web_research API Key → missing_api_key），
      // Agent Tab 已加载过则静默刷新，避免展示过期状态。
      if (agentsTabLoaded.value) {
        await loadAgentBindingSummary();
      }
    } finally {
      configSaving.value = false;
    }
  }

  watch(activeTab, (tab) => {
    if (open.value) ensureTabData(tab);
  });

  return {
    open,
    tool,
    activeTab,
    overrides,
    overridesLoading,
    recentRuns,
    runsLoading,
    testArgsJson,
    testTimeoutSec,
    testRunning,
    testResult,
    overrideEditorOpen,
    editingOverride,
    overrideSaving,
    overrideForm,
    configJson,
    configSaving,
    agentBindingSummary,
    agentBindingLoading,
    agentBindingError,
    agentOptions,
    agentsLoading,
    policy,
    policyLoading,
    openDetail,
    updateTool,
    closeDetail,
    loadAgentBindingSummary,
    runToolTest,
    saveConfig,
    saveConfigSchema,
    openOverrideEditor,
    saveOverride,
    removeOverride,
  };
});
