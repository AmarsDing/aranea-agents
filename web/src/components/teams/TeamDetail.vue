<template>
  <div class="tm-detail">
    <!-- 状态与职责概览 -->
    <div class="tm-detail__hero">
      <div class="tm-detail__badges">
        <span class="tm-pill" :class="`tm-pill--${statusTone}`">
          <span class="tm-pill__dot" aria-hidden="true" />
          <span>{{ statusLabel }}</span>
        </span>
        <span v-if="kindLabel" class="tm-pill tm-pill--gov">{{ kindLabel }}</span>
        <button
          v-if="team.has_active_run"
          type="button"
          class="tm-pill tm-pill--running tm-pill--action"
          @click="emit('open-observatory')"
        >
          <span class="tm-pill__dot" aria-hidden="true" />
          <span>{{ t('teamsHub.detail.openObservatory') }}</span>
          <q-icon name="chevron_right" size="14px" aria-hidden="true" />
        </button>
      </div>
      <p class="tm-detail__desc">{{ definition.description || t('shell.registry.noDescription') }}</p>

      <!-- 主从双层等宽操作栏：核心主操作满宽实色 + 两个配置次操作 1:1 等宽对齐 -->
      <div class="tm-detail__actions">
        <q-btn
          unelevated
          no-caps
          color="primary"
          icon="play_arrow"
          class="tm-detail__cta-primary"
          :label="t('teamsHub.tryRun')"
          :disable="!hasEnabledMember"
          @click="emit('run-test')"
        >
          <q-tooltip v-if="!hasEnabledMember">{{ t('teamsHub.detail.noEnabledMembers') }}</q-tooltip>
        </q-btn>
        <div class="tm-detail__cta-row">
          <q-btn
            flat
            no-caps
            icon="edit"
            class="tm-detail__cta-sec"
            :label="t('teamsHub.detail.editConfig')"
            @click="emit('edit')"
          />
          <q-btn
            flat
            no-caps
            icon="account_tree"
            class="tm-detail__cta-sec"
            :label="t('teamsHub.orchestrate')"
            @click="emit('orchestrate')"
          />
        </div>
      </div>
    </div>

    <!-- 协作结构 -->
    <section class="tm-detail__section">
      <div class="tm-detail__sec-head">
        <h3>{{ t('teamsHub.structure') }}</h3>
        <span v-if="totalMembers > 0" class="tm-detail__sec-meta org-mono">{{ memberSummary }}</span>
      </div>
      <TeamStructure :definition="definition" :agents="agents" />
    </section>

    <!-- 组织与运行配置（只放用户看得懂、做决策需要的业务信息） -->
    <section class="tm-detail__section">
      <div class="tm-detail__sec-head">
        <h3>{{ t('teamsHub.detail.orgSection') }}</h3>
      </div>
      <div class="tm-info-card">
        <div class="tm-info-row">
          <span class="tm-info-row__k">{{ t('shell.registry.department') }}</span>
          <div class="tm-info-row__v">
            <template v-if="departmentSegments.length">
              <template v-for="(seg, idx) in departmentSegments" :key="`${seg}:${idx}`">
                <span v-if="idx > 0" class="tm-info-sep" aria-hidden="true">›</span>
                <span :class="{ 'tm-info-leaf': idx === departmentSegments.length - 1 }">{{ seg }}</span>
              </template>
            </template>
            <span v-else class="tm-info-muted">{{ t('teamsHub.unassigned') }}</span>
          </div>
        </div>

        <div v-if="lead" class="tm-info-row tm-info-row--center">
          <span class="tm-info-row__k">{{ t('orgChart.deptLead') }}</span>
          <div class="tm-info-row__v">
            <OrgAgentChip :agent="lead" compact @open="(a) => emit('open-agent', a)" />
          </div>
        </div>

        <div class="tm-info-row">
          <span class="tm-info-row__k">{{ t('teamsHub.detail.topologyLabel') }}</span>
          <div class="tm-info-row__v">
            <span v-if="graphSource !== 'linked_external'">{{ topologyLabel }}</span>
            <button v-else type="button" class="tm-detail__inline-link" @click="emit('orchestrate')">
              <span>{{ linkedGraphName || t('teamsHub.detail.externalGraphFallback') }}</span>
              <q-icon name="open_in_new" size="13px" aria-hidden="true" />
            </button>
          </div>
        </div>

        <div v-if="runtimeSpecs.length" class="tm-info-row">
          <span class="tm-info-row__k">{{ t('teamsHub.detail.runtimeSummary') }}</span>
          <div class="tm-info-row__v tm-spec-list">
            <span v-for="spec in runtimeSpecs" :key="spec" class="tm-spec-chip">{{ spec }}</span>
          </div>
        </div>
      </div>
    </section>

    <!-- 最近运行 -->
    <section class="tm-detail__section">
      <div class="tm-detail__sec-head">
        <h3>{{ t('teamsHub.recentRuns') }}</h3>
        <button type="button" class="tm-detail__link" @click="emit('runs')">
          <span>{{ t('teamsHub.detail.allRunsShort') }}</span>
          <q-icon name="chevron_right" size="15px" aria-hidden="true" />
        </button>
      </div>
      <AppStatePanel v-if="runsLoading" variant="loading" dense :rows="2" />
      <p v-else-if="runsError" class="org-note" role="alert">{{ runsError }}</p>
      <ul v-else-if="runs.length" class="tm-runs" role="list">
        <li v-for="run in runs" :key="run.id">
          <button type="button" class="tm-run org-team-row" @click="emit('open-run', run.id)">
            <span class="tm-pill" :class="`tm-pill--${runTone(run.status)}`">
              <span class="tm-pill__dot" aria-hidden="true" />
              <span>{{ teamRunStatusLabel(run.status) }}</span>
            </span>
            <span class="tm-run__preview">{{ run.input_preview || run.id }}</span>
            <span class="tm-run__meta org-mono">{{ formatShortTime(run.created_at) }}</span>
          </button>
        </li>
      </ul>
      <p v-else class="org-note">{{ t('teamsHub.noRuns') }}</p>
    </section>

    <!-- 默认折叠的技术信息：标识 Key、内部执行图 ID 与时间戳收纳在此，避免干扰日常浏览 -->
    <details class="tm-detail__section tm-fold">
      <summary class="tm-fold__sum">
        <span>{{ t('teamsHub.detail.techInfo') }}</span>
        <span v-if="updatedDay" class="tm-fold__meta org-mono">
          {{ t('teamsHub.detail.updatedShort', { time: updatedDay }) }}
        </span>
        <q-icon name="expand_more" size="16px" class="tm-fold__ic" aria-hidden="true" />
      </summary>
      <div class="tm-fold__body">
        <dl class="tm-tech-facts">
          <div>
            <dt>{{ t('teamsHub.detail.teamKey') }}</dt>
            <dd>
              <button
                type="button"
                class="tm-copy-val org-mono"
                :title="`${t('teamsHub.detail.copy')} ${team.team_key}`"
                @click="copyValue('key', team.team_key)"
              >
                <span class="tm-copy-val__text">{{ team.team_key }}</span>
                <q-icon
                  :name="copiedField === 'key' ? 'check' : 'content_copy'"
                  size="13px"
                  class="tm-copy-val__ic"
                  :class="{ 'tm-copy-val__ic--done': copiedField === 'key' }"
                  aria-hidden="true"
                />
              </button>
            </dd>
          </div>
          <div v-if="definition.linked_graph_id">
            <dt>{{ t('teamsHub.detail.internalGraphId') }}</dt>
            <dd>
              <button
                type="button"
                class="tm-copy-val org-mono"
                :title="`${t('teamsHub.detail.copy')} ${definition.linked_graph_id}`"
                @click="copyValue('graph', definition.linked_graph_id)"
              >
                <span class="tm-copy-val__text">{{ shortId(definition.linked_graph_id) }}</span>
                <q-icon
                  :name="copiedField === 'graph' ? 'check' : 'content_copy'"
                  size="13px"
                  class="tm-copy-val__ic"
                  :class="{ 'tm-copy-val__ic--done': copiedField === 'graph' }"
                  aria-hidden="true"
                />
              </button>
            </dd>
          </div>
          <div>
            <dt>{{ t('shell.registry.updatedAt') }}</dt>
            <dd class="org-mono">{{ updatedDateTime || '—' }}</dd>
          </div>
          <div v-if="createdDateTime">
            <dt>{{ t('teamsHub.detail.createdAt') }}</dt>
            <dd class="org-mono">{{ createdDateTime }}</dd>
          </div>
        </dl>
      </div>
    </details>
    <span class="sr-only" aria-live="polite">{{ copyAnnouncement }}</span>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import AppStatePanel from '../common/AppStatePanel.vue';
import OrgAgentChip from '../organization/OrgAgentChip.vue';
import TeamStructure from './TeamStructure.vue';
import { definitionGraphSource, teamRunStatusLabel, teamStatusMap } from './teamUtils';
import type { Agent } from '../../features/agents/types';
import type { Team, TeamDefinition, TeamRun } from '../../features/teams/types';

const props = defineProps<{
  team: Team;
  definition: TeamDefinition;
  agents: Agent[];
  departmentLabel: string;
  lead: Agent | null;
  kindLabel: string;
  linkedGraphName?: string;
  runs: TeamRun[];
  runsLoading: boolean;
  runsError: string;
}>();

const emit = defineEmits<{
  'run-test': [];
  edit: [];
  runs: [];
  orchestrate: [];
  'open-observatory': [];
  'open-agent': [agent: Agent];
  'open-run': [runId: string];
}>();

const { t } = useI18n();

type PillTone = 'running' | 'ok' | 'watch' | 'alert' | 'neutral';

const STATUS_TONE: Record<string, PillTone> = {
  running: 'running',
  completed: 'ok',
  active: 'ok',
  success: 'ok',
  ok: 'ok',
  partial_failure: 'watch',
  interrupted: 'watch',
  failed: 'alert',
  error: 'alert',
};

const statusTone = computed<PillTone>(() => STATUS_TONE[String(props.team.status || '').toLowerCase()] ?? 'neutral');
const statusLabel = computed(() => teamStatusMap[props.team.status]?.label ?? props.team.status);

function runTone(status?: string): PillTone {
  return STATUS_TONE[String(status || '').toLowerCase()] ?? 'neutral';
}

const totalMembers = computed(() => props.definition.members.length);
const enabledMembers = computed(() => props.definition.members.filter((m) => m.enabled !== false).length);
const hasEnabledMember = computed(() => enabledMembers.value > 0);
const memberSummary = computed(() =>
  enabledMembers.value === totalMembers.value
    ? t('teamsHub.memberCount', { n: totalMembers.value })
    : t('teamsHub.detail.memberActiveCount', { enabled: enabledMembers.value, total: totalMembers.value }),
);

const departmentSegments = computed(() =>
  props.departmentLabel
    ? props.departmentLabel
        .split(' / ')
        .map((s) => s.trim())
        .filter(Boolean)
    : [],
);

const graphSource = computed(() => definitionGraphSource(props.definition));
const topologyLabel = computed(() => {
  if (graphSource.value === 'custom') return t('teamsHub.detail.topologyCustom');
  if (graphSource.value === 'linked_external') return t('teamsHub.detail.topologyExternal');
  return t('teamsHub.detail.topologyPreset');
});

const runtimeSpecs = computed(() => {
  const specs: string[] = [];
  const def = props.definition;
  const mode = String(def.mode || 'sequential').toLowerCase();

  if (mode === 'critic_loop') {
    const rounds = def.critic_loop?.max_iterations ?? 3;
    specs.push(t('teamsHub.detail.criticRoundsValue', { n: rounds }));
  } else if (
    ['parallel', 'coordinator', 'swarm', 'adaptive'].includes(mode) &&
    typeof def.max_concurrency === 'number' &&
    def.max_concurrency > 0
  ) {
    specs.push(t('teamsHub.detail.concurrencyValue', { n: def.max_concurrency }));
  }

  if (typeof def.timeout_seconds === 'number' && def.timeout_seconds > 0) {
    if (def.timeout_seconds >= 60 && def.timeout_seconds % 60 === 0) {
      specs.push(t('teamsHub.detail.timeoutMinutes', { n: def.timeout_seconds / 60 }));
    } else {
      specs.push(t('teamsHub.detail.timeoutSeconds', { n: def.timeout_seconds }));
    }
  }

  if (def.enable_checkpoint) {
    specs.push(t('teamsHub.detail.checkpointEnabled'));
  }
  return specs;
});

function formatDateTime(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

function formatDay(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

function formatShortTime(iso?: string): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const p = (n: number) => String(n).padStart(2, '0');
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

function shortId(value: string): string {
  const s = value.trim();
  if (s.length <= 16) return s;
  return `${s.slice(0, 8)}…${s.slice(-6)}`;
}

const updatedDay = computed(() => formatDay(props.team.updated_at));
const updatedDateTime = computed(() => formatDateTime(props.team.updated_at));
const createdDateTime = computed(() => formatDateTime(props.team.created_at));

const copiedField = ref<'key' | 'graph' | ''>('');
const copyAnnouncement = ref('');
let copyTimer: ReturnType<typeof setTimeout> | null = null;

async function copyValue(field: 'key' | 'graph', value: string) {
  if (!value) return;
  try {
    await navigator.clipboard?.writeText(value);
  } catch {
    // 剪贴板权限受限时仍保持静默，不中断界面
  }
  copiedField.value = field;
  copyAnnouncement.value = `${t('teamsHub.detail.copied')} ${value}`;
  if (copyTimer) clearTimeout(copyTimer);
  copyTimer = setTimeout(() => {
    copiedField.value = '';
    copyAnnouncement.value = '';
  }, 1600);
}

onBeforeUnmount(() => {
  if (copyTimer) clearTimeout(copyTimer);
});
</script>
