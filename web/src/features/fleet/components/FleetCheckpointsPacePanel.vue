<template>
  <div class="fcp-root">
    <header class="fcp-head">
      <div>
        <h2 class="fcp-title">{{ t('cap.extensionsHub.fleetCheckpointsTab') }}</h2>
        <p class="fcp-subtitle">{{ t('cap.extensionsHub.fleetCheckpointsSubtitle') }}</p>
      </div>
      <q-btn
        flat
        dense
        no-caps
        icon="refresh"
        :loading="loading"
        :label="t('cap.extensionsHub.refresh')"
        @click="() => loadOverview()"
      />
    </header>

    <p
      v-if="statusBanner"
      class="fcp-banner"
      :class="{ 'fcp-banner--error': statusError }"
      :role="statusError ? 'alert' : 'status'"
      aria-live="polite"
    >
      {{ statusBanner }}
    </p>

    <div class="fcp-grid">
      <!-- Left: Worktree Checkpoints -->
      <section class="fcp-card">
        <h3 class="fcp-card__title">{{ t('cap.extensionsHub.checkpointsTitle') }}</h3>
        <div class="fcp-form">
          <q-select
            v-if="workspaceOptions.length"
            v-model="cpForm.workspace_id"
            dense
            outlined
            use-input
            fill-input
            hide-selected
            new-value-mode="add-unique"
            :options="workspaceOptions"
            :label="t('cap.extensionsHub.workspaceId')"
            @input-value="onWorkspaceInput"
          />
          <q-input v-else v-model="cpForm.workspace_id" dense outlined :label="t('cap.extensionsHub.workspaceId')" />
          <q-select
            v-model="cpForm.status"
            dense
            outlined
            :options="checkpointStatusOptions"
            :label="t('cap.extensionsHub.checkpointStatus')"
          />
          <q-input
            v-model="cpForm.comment"
            dense
            outlined
            class="fcp-form__full"
            :label="t('cap.extensionsHub.checkpointComment')"
          />
        </div>
        <div class="fcp-actions">
          <q-btn
            unelevated
            no-caps
            color="primary"
            icon="flag"
            :loading="saving"
            :disable="saving || !trimmedWorkspaceId"
            :label="t('cap.extensionsHub.saveCheckpointBtn')"
            @click="onSaveCheckpoint"
          />
        </div>

        <p v-if="!checkpoints.length" class="fcp-muted">{{ t('cap.extensionsHub.noCheckpoints') }}</p>
        <ul v-else class="fcp-list" role="list">
          <li v-for="cp in checkpoints" :key="`${cp.workspace_id}-${cp.updated_at}`" class="fcp-list__item">
            <span class="fcp-pill fcp-mono">{{ cp.status }}</span>
            <strong class="fcp-list__ws fcp-mono">{{ cp.workspace_id }}</strong>
            <span class="fcp-list__comment">{{ cp.comment }}</span>
          </li>
        </ul>
      </section>

      <!-- Right: Quota Pace & Idle Hibernation -->
      <div class="fcp-col">
        <section class="fcp-card">
          <h3 class="fcp-card__title">{{ t('cap.extensionsHub.quotaPaceTitle') }}</h3>
          <p v-if="!quotaRows.length" class="fcp-muted">{{ t('cap.extensionsHub.quotaPaceEmpty') }}</p>
          <ul v-else class="fcp-list" role="list">
            <li v-for="row in quotaRows" :key="row.key" class="fcp-pace-row">
              <div class="fcp-pace-row__top">
                <strong class="fcp-pace-row__name">{{ row.agent }} · {{ row.windowLabel }}</strong>
                <span class="fcp-pill fcp-mono" :class="`fcp-pill--${row.verdict}`">
                  {{ t(`cap.extensionsHub.paceVerdict.${row.verdict}`) }}
                </span>
              </div>
              <div class="fcp-pace-row__meta fcp-mono">
                <span>{{ t('cap.extensionsHub.paceUsed', { pct: row.usedPercent }) }}</span>
                <span>{{ t('cap.extensionsHub.paceProjected', { pct: row.projectedEndPercent }) }}</span>
              </div>
            </li>
          </ul>
        </section>

        <section class="fcp-card">
          <h3 class="fcp-card__title">{{ t('cap.extensionsHub.hibernationTitle') }}</h3>
          <dl class="fcp-kv">
            <div>
              <dt>{{ t('cap.extensionsHub.hibernationWindow') }}</dt>
              <dd class="fcp-mono">{{ overview?.fleet_phase3?.hibernation_idle ?? '30m0s' }}</dd>
            </div>
            <div>
              <dt>{{ t('cap.extensionsHub.smallModelSaved') }}</dt>
              <dd class="fcp-mono">
                {{ formatMicroUsdAsUsd(overview?.fleet_phase3?.savings_summary?.total_saved_micro_usd) }}
              </dd>
            </div>
            <div>
              <dt>{{ t('cap.extensionsHub.resumableAgents') }}</dt>
              <dd class="fcp-chips">
                <span v-for="ag in overview?.fleet_phase3?.resumable_agents ?? []" :key="ag" class="fcp-pill fcp-mono">
                  {{ ag }}
                </span>
              </dd>
            </div>
          </dl>
        </section>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { fetchExtensionsOverview, saveFleetCheckpoint, type ExtensionsOverviewResponse } from '../../extensions/api';
import { formatMicroUsdAsUsd } from '../../extensions/formatUsd';
import { computeQuotaPace, type QuotaPaceVerdict } from '../quotaPace';
import { useFleet } from '../useFleet';

const { t } = useI18n();
const { state } = useFleet();

const loading = ref(false);
const saving = ref(false);
const statusBanner = ref('');
const statusError = ref(false);
const overview = ref<ExtensionsOverviewResponse | null>(null);

const checkpointStatusOptions = ['todo', 'in-progress', 'in-review', 'blocked', 'completed'] as const;

const workspaceOptions = computed(() => state.workspaces.map((w) => w.id));

const cpForm = reactive({
  workspace_id: state.currentWs || state.workspaces[0]?.id || '',
  status: 'in-progress',
  comment: '',
});

const trimmedWorkspaceId = computed(() => String(cpForm.workspace_id ?? '').trim());

function onWorkspaceInput(val: string) {
  cpForm.workspace_id = val;
}

watch(
  () => [state.currentWs, state.workspaces[0]?.id ?? ''] as const,
  ([cur, first]) => {
    if (!String(cpForm.workspace_id ?? '').trim()) {
      cpForm.workspace_id = cur || first || '';
    }
  },
  { immediate: true },
);

const checkpoints = computed(() => overview.value?.fleet_phase3?.checkpoints ?? []);

function inferWindowMs(label: string): number {
  const lower = label.toLowerCase();
  if (lower.includes('7d') || lower.includes('week')) return 7 * 86_400_000;
  if (lower.includes('24h') || lower.includes('day')) return 86_400_000;
  return 5 * 3_600_000;
}

const quotaRows = computed(() => {
  const rows: Array<{
    key: string;
    agent: string;
    windowLabel: string;
    usedPercent: number;
    projectedEndPercent: number;
    verdict: QuotaPaceVerdict;
  }> = [];
  for (const item of state.usage) {
    for (const win of item.windows ?? []) {
      const resetsAtMs = Date.parse(win.resetsAt || '');
      const pace = computeQuotaPace(win.percent, inferWindowMs(win.label), Number.isNaN(resetsAtMs) ? 0 : resetsAtMs);
      rows.push({
        key: `${item.agent}:${win.label}`,
        agent: item.agent,
        windowLabel: win.label,
        usedPercent: Math.round(win.percent * 10) / 10,
        projectedEndPercent: pace.projectedEndPercent,
        verdict: pace.verdict,
      });
    }
  }
  return rows;
});

async function loadOverview(preserveStatus = false) {
  loading.value = true;
  if (!preserveStatus) {
    statusError.value = false;
  }
  try {
    overview.value = await fetchExtensionsOverview();
    if (!preserveStatus) {
      statusBanner.value = '';
    }
  } catch (err) {
    statusError.value = true;
    statusBanner.value = `${t('cap.extensionsHub.actionFailed')}: ${err instanceof Error ? err.message : String(err)}`;
  } finally {
    loading.value = false;
  }
}

async function onSaveCheckpoint() {
  const workspaceId = trimmedWorkspaceId.value;
  if (saving.value || !workspaceId) return;
  saving.value = true;
  statusError.value = false;
  try {
    await saveFleetCheckpoint({
      workspace_id: workspaceId,
      status: cpForm.status,
      comment: String(cpForm.comment ?? '').trim(),
    });
    cpForm.comment = '';
    statusBanner.value = t('cap.extensionsHub.actionOk');
    await loadOverview(true);
  } catch (err) {
    statusError.value = true;
    statusBanner.value = `${t('cap.extensionsHub.actionFailed')}: ${err instanceof Error ? err.message : String(err)}`;
  } finally {
    saving.value = false;
  }
}

onMounted(() => {
  void loadOverview();
});
</script>

<style scoped>
.fcp-root {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: var(--nt-space-4);
  padding: var(--nt-space-4);
  overflow-y: auto;
  color: var(--nt-text-1);
}

.fcp-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-3);
}

.fcp-title {
  margin: 0;
  font-size: var(--nt-fs-title);
  font-weight: 600;
  color: var(--nt-text-0);
}

.fcp-subtitle {
  margin: var(--nt-space-1) 0 0;
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
}

.fcp-banner {
  margin: 0;
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-bg-1);
  border: 1px solid var(--nt-border-1);
  color: var(--nt-accent);
  font-size: var(--nt-fs-caption);
}

.fcp-banner--error {
  border-color: color-mix(in srgb, var(--nt-danger) 45%, transparent);
  color: var(--nt-danger);
}

.fcp-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr);
  gap: var(--nt-space-4);
  align-items: start;
}

.fcp-col {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-4);
}

.fcp-card {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-3);
  padding: var(--nt-space-4);
  border-radius: var(--nt-radius-l);
  background: var(--nt-bg-1);
  border: 1px solid var(--nt-border-1);
}

.fcp-card__title {
  margin: 0;
  font-size: var(--nt-fs-panel);
  font-weight: 600;
  color: var(--nt-text-0);
}

.fcp-form {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--nt-space-2);
}

.fcp-form__full {
  grid-column: 1 / -1;
}

.fcp-actions {
  display: flex;
  gap: var(--nt-space-2);
}

.fcp-muted {
  margin: 0;
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-3);
}

.fcp-list {
  margin: 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
}

.fcp-list__item {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-2);
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
}

.fcp-list__ws {
  color: var(--nt-text-0);
  font-size: var(--nt-fs-caption);
}

.fcp-list__comment {
  color: var(--nt-text-2);
  font-size: var(--nt-fs-caption);
}

.fcp-pace-row {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-1);
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
}

.fcp-pace-row__top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
}

.fcp-pace-row__name {
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-0);
}

.fcp-pace-row__meta {
  display: flex;
  gap: var(--nt-space-3);
  font-size: var(--nt-fs-micro);
  color: var(--nt-text-2);
}

.fcp-kv {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  margin: 0;
}

.fcp-kv > div {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--nt-space-2);
  padding: var(--nt-space-2) 0;
  border-bottom: 1px solid var(--nt-border-1);
}

.fcp-kv > div:last-child {
  border-bottom: 0;
}

.fcp-kv dt {
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
}

.fcp-kv dd {
  margin: 0;
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-0);
}

.fcp-chips {
  display: flex;
  flex-wrap: wrap;
  gap: var(--nt-space-1);
}

.fcp-pill {
  padding: var(--nt-space-1) var(--nt-space-2);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-bg-2);
  border: 1px solid var(--nt-border-1);
  color: var(--nt-accent);
  font-size: var(--nt-fs-micro);
}

.fcp-pill--fast {
  color: var(--nt-warn);
  border-color: color-mix(in srgb, var(--nt-warn) 45%, transparent);
}

.fcp-pill--exhausted {
  color: var(--nt-danger);
  border-color: color-mix(in srgb, var(--nt-danger) 45%, transparent);
}

.fcp-pill--underused {
  color: var(--nt-success);
  border-color: color-mix(in srgb, var(--nt-success) 45%, transparent);
}

.fcp-mono {
  font-family: var(--nt-font-mono);
  font-variant-numeric: tabular-nums;
}

@media (width <= 960px) {
  .fcp-grid {
    grid-template-columns: 1fr;
  }

  .fcp-form {
    grid-template-columns: 1fr;
  }
}
</style>
