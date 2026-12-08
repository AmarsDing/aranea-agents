<template>
  <teleport to="body">
    <transition name="drawer-backdrop">
      <div v-if="open" class="mcp-drawer-backdrop" @click="closeDrawer" />
    </transition>
  </teleport>
  <q-drawer
    :model-value="open"
    :width="580"
    :breakpoint="0"
    side="right"
    overlay
    bordered
    class="mcp-detail-drawer"
    @update:model-value="onDrawerUpdate"
  >
    <template v-if="server">
      <header class="mcp-drawer__head">
        <span class="cap-card__icon" aria-hidden="true"><q-icon name="hub" size="18px" /></span>
        <div class="mcp-drawer__head-info">
          <div class="mcp-drawer__title-row">
            <h2 class="mcp-drawer__title">{{ server.name || server.key }}</h2>
            <span class="cap-card__status">
              <i class="cap-dot" :class="`cap-dot--${statusTone}`" aria-hidden="true" />
              {{ statusLabel }}
            </span>
          </div>
          <div class="mcp-drawer__sub cap-mono">
            {{ server.key }} · {{ transportLabel }}
            <span v-if="server.shared"> · {{ t('cap.mcp.shared') }}</span>
          </div>
        </div>
        <div class="mcp-drawer__head-actions">
          <q-btn
            flat
            dense
            round
            icon="science"
            color="primary"
            :loading="testing"
            :aria-label="t('cap.mcp.test')"
            @click="$emit('test', server)"
          >
            <q-tooltip>{{ t('cap.mcp.test') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            icon="edit"
            color="primary"
            :disable="server.shared"
            :aria-label="t('cap.common.edit')"
            @click="$emit('edit', server)"
          >
            <q-tooltip>{{ server.shared ? t('cap.mcp.sharedLocked') : t('cap.common.edit') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            icon="content_copy"
            :aria-label="t('cap.mcp.drawer.copyJson')"
            @click="copyServerJson"
          >
            <q-tooltip>{{ t('cap.mcp.drawer.copyJson') }}</q-tooltip>
          </q-btn>
          <q-btn flat dense round icon="close" :aria-label="t('domains.mcpForm.close')" @click="closeDrawer" />
        </div>
      </header>

      <q-tabs
        v-model="activeTab"
        dense
        class="mcp-drawer__tabs"
        active-color="primary"
        indicator-color="primary"
        align="left"
        no-caps
      >
        <q-tab name="overview" :label="t('cap.mcp.drawer.tabOverview')" />
        <q-tab name="tools" :label="toolsTabLabel" />
        <q-tab name="agents" :label="agentsTabLabel" />
        <q-tab v-if="parsedConfig.require_user_credentials" name="credentials" :label="t('cap.mcp.userCredentials')" />
      </q-tabs>

      <div class="mcp-drawer__body">
        <!-- Tab 1: 概要与诊断 -->
        <section v-if="activeTab === 'overview'" class="mcp-drawer__section">
          <p v-if="server.description" class="mcp-drawer__desc">{{ server.description }}</p>

          <div v-if="errorMessage" class="cap-note cap-note--alert" role="alert">
            <q-icon name="error_outline" size="16px" aria-hidden="true" />
            <div class="cap-note__body">
              <div>{{ errorMessage }}</div>
              <div v-if="errorDiagnosis" class="mcp-drawer__diag">{{ errorDiagnosis }}</div>
            </div>
          </div>

          <dl class="mcp-drawer__facts">
            <div class="mcp-drawer__fact">
              <dt>{{ t('cap.mcp.transport') }}</dt>
              <dd class="cap-mono">{{ transportLabel }}</dd>
            </div>
            <div class="mcp-drawer__fact">
              <dt>{{ t('cap.mcp.drawer.endpoint') }}</dt>
              <dd class="cap-mono mcp-drawer__break">{{ endpointLabel }}</dd>
            </div>
            <div class="mcp-drawer__fact">
              <dt>{{ t('domains.mcpForm.toolPrefix') }}</dt>
              <dd class="cap-mono">{{ parsedConfig.tool_prefix ? `mcp_${parsedConfig.tool_prefix}__` : '—' }}</dd>
            </div>
            <div class="mcp-drawer__fact">
              <dt>{{ t('cap.mcp.timeout') }}</dt>
              <dd class="cap-mono">{{ parsedConfig.timeout_sec ?? 60 }}s</dd>
            </div>
            <div class="mcp-drawer__fact">
              <dt>{{ t('domains.mcpForm.probeMode') }}</dt>
              <dd class="cap-mono">{{ parsedConfig.probe_mode || 'connectivity' }}</dd>
            </div>
            <div class="mcp-drawer__fact">
              <dt>{{ t('domains.mcpForm.authType') }}</dt>
              <dd class="cap-mono">{{ parsedConfig.auth?.type || t('cap.mcp.drawer.authNone') }}</dd>
            </div>
            <div class="mcp-drawer__fact">
              <dt>{{ t('cap.mcp.drawer.lastHealth') }}</dt>
              <dd class="cap-mono">{{ formatTime(parsedMeta.last_health_at) }}</dd>
            </div>
            <div class="mcp-drawer__fact">
              <dt>{{ t('cap.mcp.tools') }}</dt>
              <dd class="cap-mono">{{ typeof parsedMeta.tool_count === 'number' ? parsedMeta.tool_count : '—' }}</dd>
            </div>
          </dl>

          <div class="mcp-drawer__export">
            <div class="mcp-drawer__export-head">
              <span>{{ t('cap.mcp.drawer.exportTitle') }}</span>
              <q-btn
                flat
                dense
                no-caps
                size="sm"
                color="primary"
                icon="content_copy"
                :label="t('cap.mcp.drawer.copy')"
                @click="copyServerJson"
              />
            </div>
            <pre class="mcp-drawer__code cap-mono">{{ exportedJson }}</pre>
          </div>
        </section>

        <!-- Tab 2: 工具清单与在线试运行 (Playground) -->
        <section v-else-if="activeTab === 'tools'" class="mcp-drawer__section">
          <div class="mcp-drawer__toolbar">
            <q-input
              v-model="toolSearch"
              dense
              outlined
              clearable
              class="mcp-drawer__search"
              :placeholder="t('cap.mcp.drawer.toolSearchPlaceholder')"
            >
              <template #prepend><q-icon name="search" size="16px" /></template>
            </q-input>
            <q-btn
              outline
              dense
              no-caps
              color="primary"
              icon="refresh"
              :loading="inspectLoading"
              :label="t('cap.mcp.drawer.refreshTools')"
              @click="loadInspection"
            />
          </div>

          <div v-if="inspectResult && inspectResult.ok" class="mcp-drawer__meta-line cap-mono">
            {{ t('cap.mcp.drawer.inspectSummary', { n: inspectResult.tools.length, ms: inspectResult.duration_ms }) }}
            <span v-if="disabledToolCount > 0">
              · {{ t('cap.mcp.drawer.disabledCount', { n: disabledToolCount }) }}</span
            >
          </div>

          <div v-if="inspectLoading && !inspectResult" class="mcp-drawer__center">
            <q-spinner color="primary" size="24px" />
            <span>{{ t('cap.mcp.drawer.inspecting') }}</span>
          </div>

          <div v-else-if="inspectError" class="cap-note cap-note--alert" role="alert">
            <q-icon name="error_outline" size="16px" aria-hidden="true" />
            <div class="cap-note__body">
              <div>{{ inspectError }}</div>
              <div v-if="diagnoseMcpErrorKey(inspectError)" class="mcp-drawer__diag">
                {{ t(diagnoseMcpErrorKey(inspectError)) }}
              </div>
            </div>
          </div>

          <div v-else-if="filteredTools.length === 0" class="mcp-drawer__empty">
            {{ t('cap.mcp.drawer.noTools') }}
          </div>

          <div v-else class="mcp-drawer__tool-list">
            <article
              v-for="tool in filteredTools"
              :key="tool.name"
              class="mcp-tool-card"
              :class="{ 'mcp-tool-card--disabled': tool.disabled }"
            >
              <div class="mcp-tool-card__head">
                <button type="button" class="mcp-tool-card__trigger" @click="toggleToolExpand(tool)">
                  <q-icon
                    :name="expandedToolName === tool.name ? 'expand_more' : 'chevron_right'"
                    size="18px"
                    aria-hidden="true"
                  />
                  <span class="mcp-tool-card__name cap-mono">{{ tool.name }}</span>
                </button>
                <q-toggle
                  dense
                  size="sm"
                  color="primary"
                  :model-value="!tool.disabled"
                  :disable="server.shared || togglingTool === tool.name"
                  :aria-label="tool.name"
                  @update:model-value="toggleToolEnabled(tool, Boolean($event))"
                >
                  <q-tooltip>
                    {{
                      server.shared
                        ? t('cap.mcp.sharedLocked')
                        : tool.disabled
                          ? t('cap.mcp.drawer.enableTool')
                          : t('cap.mcp.drawer.disableTool')
                    }}
                  </q-tooltip>
                </q-toggle>
              </div>
              <p v-if="tool.description" class="mcp-tool-card__desc">{{ tool.description }}</p>

              <!-- 展开：参数 Schema + 在线试运行 Playground -->
              <div v-if="expandedToolName === tool.name" class="mcp-tool-card__playground">
                <div v-if="schemaFields(tool).length" class="mcp-tool-card__params">
                  <div class="mcp-tool-card__subhead">{{ t('cap.mcp.drawer.parameters') }}</div>
                  <div v-for="pf in schemaFields(tool)" :key="pf.name" class="mcp-tool-card__param">
                    <span class="cap-mono mcp-tool-card__param-name">
                      {{ pf.name }}
                      <em v-if="pf.required" class="mcp-tool-card__req">*</em>
                    </span>
                    <span class="cap-tag cap-mono">{{ pf.type }}</span>
                    <span v-if="pf.description" class="mcp-tool-card__param-desc">{{ pf.description }}</span>
                  </div>
                </div>

                <div class="mcp-tool-card__run-box">
                  <div class="mcp-tool-card__subhead">{{ t('cap.mcp.drawer.playgroundArgs') }}</div>
                  <q-input
                    v-model="playgroundArgs[tool.name]"
                    type="textarea"
                    outlined
                    dense
                    :rows="4"
                    class="mcp-drawer__json-input"
                  />
                  <div class="mcp-tool-card__run-actions">
                    <q-btn
                      unelevated
                      dense
                      no-caps
                      color="primary"
                      icon="play_arrow"
                      :loading="runningTool === tool.name"
                      :label="t('cap.mcp.drawer.runTool')"
                      @click="runPlaygroundTool(tool.name)"
                    />
                  </div>

                  <div
                    v-if="playgroundResults[tool.name]"
                    class="mcp-tool-card__output"
                    :class="
                      playgroundResults[tool.name].ok ? 'mcp-tool-card__output--ok' : 'mcp-tool-card__output--err'
                    "
                  >
                    <div class="mcp-tool-card__output-head cap-mono">
                      <span>{{ playgroundResults[tool.name].ok ? 'OK' : 'ERROR' }}</span>
                      <span>{{ playgroundResults[tool.name].duration_ms }}ms</span>
                    </div>
                    <pre class="mcp-drawer__code cap-mono">{{ formatToolOutput(playgroundResults[tool.name]) }}</pre>
                  </div>
                </div>
              </div>
            </article>
          </div>

          <!-- Resources 列表（若服务器支持） -->
          <div v-if="inspectResult?.resources?.length" class="mcp-drawer__resources">
            <div class="mcp-tool-card__subhead">
              {{ t('cap.mcp.drawer.resourcesTitle', { n: inspectResult.resources.length }) }}
            </div>
            <div v-for="res in inspectResult.resources" :key="res.uri" class="mcp-drawer__res-row">
              <div class="mcp-drawer__res-name">{{ res.name || res.uri }}</div>
              <div class="mcp-drawer__res-uri cap-mono">{{ res.uri }}</div>
              <div v-if="res.description" class="mcp-drawer__res-desc">{{ res.description }}</div>
            </div>
          </div>
        </section>

        <!-- Tab 3: Agent 授权关系 -->
        <section v-else-if="activeTab === 'agents'" class="mcp-drawer__section">
          <div class="mcp-drawer__toolbar">
            <span class="mcp-drawer__meta-line">
              {{ t('cap.mcp.drawer.agentsSummary', { n: serverAgents.length }) }}
            </span>
            <q-btn
              outline
              dense
              no-caps
              color="primary"
              icon="bolt"
              :label="t('cap.mcp.grant.openBtn')"
              @click="$emit('openGrant')"
            />
          </div>

          <div v-if="agentsLoading" class="mcp-drawer__center">
            <q-spinner color="primary" size="24px" />
          </div>
          <div v-else-if="serverAgents.length === 0" class="mcp-drawer__empty">
            {{ t('cap.mcp.drawer.noAgents') }}
          </div>
          <ul v-else class="mcp-drawer__agent-list" role="list">
            <li v-for="ag in serverAgents" :key="ag.agent_id" class="mcp-drawer__agent-item">
              <div class="mcp-drawer__agent-info">
                <div class="mcp-drawer__agent-name">{{ ag.display_name || ag.agent_key }}</div>
                <div class="mcp-drawer__agent-key cap-mono">{{ ag.agent_key }}</div>
              </div>
              <span class="cap-tag cap-mono">{{ ag.mode }}</span>
            </li>
          </ul>
        </section>

        <!-- Tab 4: 用户凭据快捷入口 -->
        <section v-else-if="activeTab === 'credentials'" class="mcp-drawer__section">
          <p class="mcp-drawer__desc">{{ t('cap.mcp.drawer.credentialsHint') }}</p>
          <q-btn
            unelevated
            no-caps
            color="primary"
            icon="vpn_key"
            :label="t('cap.mcp.userCredentials')"
            @click="$emit('credentials', server)"
          />
        </section>
      </div>
    </template>
  </q-drawer>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import { useMcpStore } from '../../stores/mcp';
import type {
  McpServerAgentRef,
  McpServerCallToolResult,
  McpServerConfig,
  McpServerInspectResult,
  McpServerMetadata,
  McpServerRow,
  McpServerToolInfo,
} from './types';
import { diagnoseMcpErrorKey, parseJSON } from './utils';
import { exportServerToMcpJson } from './importers';

export type McpDetailTab = 'overview' | 'tools' | 'agents' | 'credentials';

const props = withDefaults(
  defineProps<{
    open: boolean;
    server: McpServerRow | null;
    initialTab?: McpDetailTab;
    testing?: boolean;
  }>(),
  {
    initialTab: 'overview',
    testing: false,
  },
);

const emit = defineEmits<{
  close: [];
  edit: [row: McpServerRow];
  test: [row: McpServerRow];
  credentials: [row: McpServerRow];
  openGrant: [];
  updated: [];
}>();

const { t } = useI18n();
const $q = useQuasar();
const mcpStore = useMcpStore();

const activeTab = ref<McpDetailTab>('overview');
const toolSearch = ref('');
const inspectLoading = ref(false);
const inspectError = ref('');
const inspectResult = ref<McpServerInspectResult | null>(null);
const expandedToolName = ref('');
const togglingTool = ref('');
const runningTool = ref('');
const playgroundArgs = reactive<Record<string, string>>({});
const playgroundResults = reactive<Record<string, McpServerCallToolResult>>({});

const agentsLoading = ref(false);
const serverAgents = ref<McpServerAgentRef[]>([]);
const agentsLoadedForId = ref('');

const parsedConfig = computed(() => parseJSON<McpServerConfig>(props.server?.config_json, {}));
const parsedMeta = computed(() => parseJSON<McpServerMetadata>(props.server?.metadata_json, {}));

const transportLabel = computed(() => {
  const tr = parsedConfig.value.transport;
  if (tr === 'streamable_http' || (tr as string) === 'streamable') return 'Streamable HTTP';
  if (tr === 'sse') return 'SSE';
  return 'stdio';
});

const endpointLabel = computed(() => {
  const c = parsedConfig.value;
  if (c.transport === 'stdio') return [c.command, ...(c.args ?? [])].filter(Boolean).join(' ') || '—';
  return c.url || '—';
});

const statusTone = computed(() => {
  if (!props.server?.enabled) return 'off';
  const hs = parsedMeta.value.health_status;
  if (hs === 'ok') return 'ok';
  if (hs === 'error') return 'alert';
  if (hs === 'degraded' || hs === 'auth_required') return 'watch';
  return 'pending';
});

const statusLabel = computed(() => {
  if (!props.server?.enabled) return t('cap.common.disabled');
  const hs = parsedMeta.value.health_status;
  if (hs === 'ok') return t('cap.mcp.healthOk');
  if (hs === 'error') return t('cap.mcp.healthError');
  if (hs === 'degraded' || hs === 'auth_required') return t('cap.mcp.healthDegraded');
  return t('cap.mcp.healthUnknown');
});

const errorMessage = computed(() => parsedMeta.value.last_error_message || parsedMeta.value.tools_error_message || '');
const errorDiagnosis = computed(() => {
  const key = diagnoseMcpErrorKey(errorMessage.value);
  return key ? t(key) : '';
});
const exportedJson = computed(() => (props.server ? exportServerToMcpJson(props.server) : ''));

const toolsTabLabel = computed(() => {
  const count = inspectResult.value?.tools.length ?? parsedMeta.value.tool_count;
  return typeof count === 'number' ? `${t('cap.mcp.drawer.tabTools')} (${count})` : t('cap.mcp.drawer.tabTools');
});

const agentsTabLabel = computed(() => {
  const count = agentsLoadedForId.value === props.server?.id ? serverAgents.value.length : props.server?.agent_count;
  return typeof count === 'number' ? `${t('cap.mcp.drawer.tabAgents')} (${count})` : t('cap.mcp.drawer.tabAgents');
});

const filteredTools = computed(() => {
  const list = inspectResult.value?.tools ?? [];
  const kw = toolSearch.value.trim().toLowerCase();
  if (!kw) return list;
  return list.filter((item) => item.name.toLowerCase().includes(kw) || item.description.toLowerCase().includes(kw));
});

const disabledToolCount = computed(() => (inspectResult.value?.tools ?? []).filter((x) => x.disabled).length);

watch(
  () => [props.open, props.server?.id, props.initialTab] as const,
  ([isOpen, srvId, initTab]) => {
    if (!isOpen || !srvId) return;
    activeTab.value = initTab || 'overview';
    inspectResult.value = null;
    inspectError.value = '';
    expandedToolName.value = '';
    toolSearch.value = '';
    serverAgents.value = [];
    agentsLoadedForId.value = '';
    if (activeTab.value === 'tools') void loadInspection();
    if (activeTab.value === 'agents') void loadAgents();
  },
);

watch(activeTab, (tab) => {
  if (!props.open || !props.server) return;
  if (tab === 'tools' && !inspectResult.value && !inspectLoading.value) {
    void loadInspection();
  }
  if (tab === 'agents' && agentsLoadedForId.value !== props.server.id && !agentsLoading.value) {
    void loadAgents();
  }
});

function closeDrawer() {
  emit('close');
}

function onDrawerUpdate(val: boolean) {
  if (!val) emit('close');
}

async function loadInspection() {
  if (!props.server) return;
  inspectLoading.value = true;
  inspectError.value = '';
  try {
    const res = await mcpStore.inspectServer(props.server.id);
    inspectResult.value = res;
    if (!res.ok) {
      inspectError.value = res.message || t('cap.mcp.discoverFailed');
    } else {
      emit('updated');
    }
  } catch (err) {
    inspectError.value = err instanceof Error ? err.message : t('cap.mcp.discoverFailed');
  } finally {
    inspectLoading.value = false;
  }
}

async function loadAgents() {
  if (!props.server) return;
  agentsLoading.value = true;
  try {
    serverAgents.value = await mcpStore.fetchServerAgents(props.server.id);
    agentsLoadedForId.value = props.server.id;
  } catch {
    serverAgents.value = [];
  } finally {
    agentsLoading.value = false;
  }
}

function schemaFields(
  tool: McpServerToolInfo,
): Array<{ name: string; type: string; required: boolean; description: string }> {
  const schema = parseJSON<{
    properties?: Record<string, { type?: string; description?: string }>;
    required?: string[];
  }>(tool.input_schema_json, {});
  const propsObj = schema.properties ?? {};
  const reqSet = new Set(Array.isArray(schema.required) ? schema.required : []);
  return Object.entries(propsObj).map(([name, def]) => ({
    name,
    type: def?.type || 'any',
    required: reqSet.has(name),
    description: def?.description || '',
  }));
}

function buildDefaultArgsJson(tool: McpServerToolInfo): string {
  const fields = schemaFields(tool);
  if (!fields.length) return '{}';
  const obj: Record<string, unknown> = {};
  for (const f of fields) {
    if (!f.required) continue;
    if (f.type === 'number' || f.type === 'integer') obj[f.name] = 0;
    else if (f.type === 'boolean') obj[f.name] = false;
    else if (f.type === 'array') obj[f.name] = [];
    else if (f.type === 'object') obj[f.name] = {};
    else obj[f.name] = '';
  }
  return JSON.stringify(obj, null, 2);
}

function toggleToolExpand(tool: McpServerToolInfo) {
  if (expandedToolName.value === tool.name) {
    expandedToolName.value = '';
    return;
  }
  expandedToolName.value = tool.name;
  if (!(tool.name in playgroundArgs)) {
    playgroundArgs[tool.name] = buildDefaultArgsJson(tool);
  }
}

async function toggleToolEnabled(tool: McpServerToolInfo, enabled: boolean) {
  if (!props.server || props.server.shared) return;
  togglingTool.value = tool.name;
  try {
    const cfg = parseJSON<McpServerConfig>(props.server.config_json, {});
    const set = new Set((cfg.disabled_tools ?? []).map((x) => x.trim()).filter(Boolean));
    if (enabled) set.delete(tool.name);
    else set.add(tool.name);
    cfg.disabled_tools = [...set];
    await mcpStore.editServer(props.server.id, { config_json: JSON.stringify(cfg) });
    tool.disabled = !enabled;
    $q.notify({
      type: 'positive',
      message: enabled
        ? t('cap.mcp.drawer.toolEnabledToast', { name: tool.name })
        : t('cap.mcp.drawer.toolDisabledToast', { name: tool.name }),
      timeout: 1800,
    });
    emit('updated');
  } catch (err) {
    $q.notify({ type: 'negative', message: err instanceof Error ? err.message : t('cap.mcp.drawer.toolToggleFailed') });
  } finally {
    togglingTool.value = '';
  }
}

async function runPlaygroundTool(toolName: string) {
  if (!props.server || runningTool.value) return;
  runningTool.value = toolName;
  try {
    const rawArgs = (playgroundArgs[toolName] || '{}').trim() || '{}';
    const res = await mcpStore.callTool(props.server.id, toolName, rawArgs);
    playgroundResults[toolName] = res;
  } catch (err) {
    playgroundResults[toolName] = {
      ok: false,
      result_json: '',
      error_message: err instanceof Error ? err.message : String(err),
      duration_ms: 0,
    };
  } finally {
    runningTool.value = '';
  }
}

function formatToolOutput(res: McpServerCallToolResult): string {
  if (res.error_message && !res.result_json) return res.error_message;
  try {
    return JSON.stringify(JSON.parse(res.result_json), null, 2);
  } catch {
    return res.result_json || res.error_message || '';
  }
}

async function copyServerJson() {
  if (!exportedJson.value) return;
  try {
    await navigator.clipboard.writeText(exportedJson.value);
    $q.notify({ type: 'positive', message: t('cap.mcp.drawer.copiedJson'), timeout: 1800 });
  } catch {
    $q.notify({ type: 'warning', message: t('cap.mcp.drawer.copyFailed') });
  }
}

function formatTime(val?: string): string {
  if (!val) return '—';
  const d = new Date(val);
  return Number.isNaN(d.getTime()) ? val : d.toLocaleString();
}
</script>

<style scoped lang="sass">
.mcp-drawer-backdrop
  position: fixed
  inset: 0
  z-index: 2999
  background: var(--nt-scrim-light)

.mcp-detail-drawer
  background: var(--nt-bg-1)
  color: var(--nt-text-1)

.mcp-drawer__head
  display: flex
  align-items: flex-start
  gap: var(--nt-space-3)
  padding: var(--nt-space-4)
  border-bottom: 1px solid var(--nt-border-1)

.mcp-drawer__head-info
  flex: 1
  min-width: 0

.mcp-drawer__title-row
  display: flex
  align-items: center
  gap: var(--nt-space-2)

.mcp-drawer__title
  margin: 0
  color: var(--nt-text-0)
  font-size: var(--nt-fs-title)
  font-weight: 600
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.mcp-drawer__sub
  margin-top: 2px
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)

.mcp-drawer__head-actions
  display: flex
  align-items: center
  gap: 2px

.mcp-drawer__tabs
  padding: 0 var(--nt-space-3)
  border-bottom: 1px solid var(--nt-border-1)

.mcp-drawer__body
  height: calc(100% - 120px)
  overflow-y: auto
  padding: var(--nt-space-4)

.mcp-drawer__section
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)

.mcp-drawer__desc
  margin: 0
  color: var(--nt-text-1)
  font-size: var(--nt-fs-body)
  line-height: 1.55

.mcp-drawer__diag
  margin-top: var(--nt-space-1)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)

.mcp-drawer__facts
  display: grid
  grid-template-columns: repeat(2, minmax(0, 1fr))
  gap: var(--nt-space-3)
  margin: 0
  padding: var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-bg)

.mcp-drawer__fact
  min-width: 0

  dt
    color: var(--nt-text-3)
    font-size: var(--nt-fs-micro)
    margin-bottom: 2px

  dd
    margin: 0
    color: var(--nt-text-0)
    font-size: var(--nt-fs-caption)

.mcp-drawer__break
  overflow-wrap: anywhere

.mcp-drawer__export
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

.mcp-drawer__export-head
  display: flex
  align-items: center
  justify-content: space-between
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  font-weight: 600

.mcp-drawer__code
  margin: 0
  padding: var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-inset)
  color: var(--nt-text-1)
  font-size: var(--nt-fs-micro)
  line-height: 1.5
  overflow-x: auto
  max-height: 260px
  white-space: pre-wrap
  word-break: break-word

.mcp-drawer__toolbar
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)

.mcp-drawer__search
  flex: 1

.mcp-drawer__meta-line
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)

.mcp-drawer__center,
.mcp-drawer__empty
  display: flex
  flex-direction: column
  align-items: center
  justify-content: center
  gap: var(--nt-space-2)
  min-height: 120px
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  text-align: center

.mcp-drawer__tool-list
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

.mcp-tool-card
  padding: var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-bg)

.mcp-tool-card--disabled
  opacity: 0.6

.mcp-tool-card__head
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)

.mcp-tool-card__trigger
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  flex: 1
  min-width: 0
  padding: 0
  background: none
  border: 0
  color: var(--nt-text-0)
  font: inherit
  text-align: left
  cursor: pointer

.mcp-tool-card__name
  font-size: var(--nt-fs-panel)
  font-weight: 600
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.mcp-tool-card__desc
  margin: var(--nt-space-1) 0 0 22px
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  line-height: 1.5

.mcp-tool-card__playground
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  margin-top: var(--nt-space-3)
  padding-top: var(--nt-space-3)
  border-top: 1px solid var(--nt-border-0)

.mcp-tool-card__subhead
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  font-weight: 600
  margin-bottom: var(--nt-space-1)

.mcp-tool-card__params
  display: flex
  flex-direction: column
  gap: 6px

.mcp-tool-card__param
  display: flex
  flex-wrap: wrap
  align-items: baseline
  gap: var(--nt-space-2)
  font-size: var(--nt-fs-caption)

.mcp-tool-card__param-name
  color: var(--nt-text-0)
  font-weight: 600

.mcp-tool-card__req
  color: var(--nt-danger)
  font-style: normal

.mcp-tool-card__param-desc
  color: var(--nt-text-2)

.mcp-drawer__json-input :deep(textarea)
  font-family: var(--nt-font-mono)
  font-size: var(--nt-fs-caption)

.mcp-tool-card__run-actions
  display: flex
  justify-content: flex-end
  margin-top: var(--nt-space-2)

.mcp-tool-card__output
  margin-top: var(--nt-space-2)
  border-radius: var(--nt-radius-s)
  overflow: hidden
  border: 1px solid var(--nt-border-1)

.mcp-tool-card__output--ok
  border-color: color-mix(in srgb, var(--nt-success) 45%, transparent)

.mcp-tool-card__output--err
  border-color: color-mix(in srgb, var(--nt-danger) 45%, transparent)

.mcp-tool-card__output-head
  display: flex
  justify-content: space-between
  padding: 4px var(--nt-space-2)
  background: var(--nt-bg-2)
  font-size: var(--nt-fs-micro)
  color: var(--nt-text-1)

.mcp-drawer__resources
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding-top: var(--nt-space-2)
  border-top: 1px solid var(--nt-border-1)

.mcp-drawer__res-row
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-s)
  background: var(--nt-tile-bg)

.mcp-drawer__res-name
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 600

.mcp-drawer__res-uri
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)
  overflow-wrap: anywhere

.mcp-drawer__res-desc
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)

.mcp-drawer__agent-list
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  margin: 0
  padding: 0
  list-style: none

.mcp-drawer__agent-item
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-s)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-bg)

.mcp-drawer__agent-info
  min-width: 0

.mcp-drawer__agent-name
  color: var(--nt-text-0)
  font-size: var(--nt-fs-panel)
  font-weight: 500

.mcp-drawer__agent-key
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
</style>
