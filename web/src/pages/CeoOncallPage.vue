<script setup lang="ts">
// Harness › 运行与治理 › 流程健康（/ceo/oncall，2026-11-19 由「值班视图」重排）：
// 回答「外部业务流程的节点是否通畅」。后端没启用流程看板时（404）给接入引导，不显示成故障；
// 启用后：四格状态 → 页签（流程 / 死信与重放 / 消费者 / 注册表）。老板视图在 看板 › 总览，这里只放一个链接。
import { computed, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useI18n } from 'vue-i18n';
import { copyToClipboard, useQuasar } from 'quasar';
import OpsGuide from '../components/ops/OpsGuide.vue';
import AppDialog from '../components/common/AppDialog.vue';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import CeoPlatformChips from '../components/ceoboard/CeoPlatformChips.vue';
import CeoAlertList from '../components/ceoboard/CeoAlertList.vue';
import CeoApprovalsPanel from '../components/ceoboard/CeoApprovalsPanel.vue';
import CeoLaneGroup from '../components/ceoboard/CeoLaneGroup.vue';
import CeoNodeDrawer from '../components/ceoboard/CeoNodeDrawer.vue';
import { useCeoboard } from '../features/ceoboard/useCeoboard';
import { useFlowOps } from '../features/ceoboard/useFlowOps';
import type { DeadLetter } from '../features/ceoboard/types';
import { confirm } from '../composables/useAppConfirm';
import { relativeTime } from '../features/monitor/eventView';
import { formatDate } from '../features/monitor/utils';

const VALID_TABS = ['flows', 'dead', 'consumers', 'registry'] as const;
type OncallTab = (typeof VALID_TABS)[number];

const { t } = useI18n();
const $q = useQuasar();
const route = useRoute();
const router = useRouter();
const { ov, err, notConfigured, loading, drawer, refresh, openNode, closeDrawer } = useCeoboard({
  includeCompany: false,
});
const ops = useFlowOps();
const { deadLetters, deadPending, deadState, consumers, consumerState, backlog, disconnected, replaying } = ops;

function parseTab(raw: unknown): OncallTab {
  const s = String(raw || '').trim();
  return VALID_TABS.includes(s as OncallTab) ? (s as OncallTab) : 'flows';
}

const tab = ref<OncallTab>(parseTab(route.query.tab));

// 双向同步 route.query.tab
watch(tab, (v) => {
  if (String(route.query.tab || '') !== v) {
    void router.replace({ query: { ...route.query, tab: v } });
  }
  if (v === 'dead') void ops.loadDeadLetters();
  if (v === 'consumers') void ops.loadConsumers();
});
watch(
  () => route.query.tab,
  (raw) => {
    const next = parseTab(raw);
    if (next !== tab.value) tab.value = next;
  },
);

// 首次接通后顺手读一次死信与消费者，状态格里的数才不是「—」
watch(
  () => Boolean(ov.value),
  (ready) => {
    if (!ready) return;
    void ops.loadDeadLetters();
    void ops.loadConsumers();
  },
);

const refreshing = computed(() => loading.value || deadState.value.loading || consumerState.value.loading);

const workflows = computed(() => ov.value?.lanes.flatMap((l) => l.workflows) ?? []);
const badFlows = computed(() => workflows.value.filter((w) => w.health === 'red' || w.health === 'yellow').length);

type Tone = 'ok' | 'watch' | 'alert' | 'off';
const kpis = computed(() => {
  const none = t('ops.common.none');
  const alerts = ov.value?.alerts.length ?? 0;
  const approvals = ov.value?.approvals.count ?? 0;
  return [
    {
      key: 'flows',
      label: t('ops.flows.kpi.flows'),
      value: String(workflows.value.length),
      sub: t('ops.flows.kpi.flowsSub', { bad: badFlows.value }),
      tone: (badFlows.value ? 'watch' : 'ok') as Tone,
    },
    {
      key: 'alerts',
      label: t('ops.flows.kpi.alerts'),
      value: String(alerts),
      sub: t('ops.flows.kpi.approvalsSub', { n: approvals }),
      tone: (alerts ? 'alert' : 'ok') as Tone,
    },
    {
      key: 'dead',
      label: t('ops.flows.kpi.dead'),
      value: deadState.value.forbidden || deadState.value.error ? none : String(deadPending.value),
      sub: deadState.value.forbidden
        ? t('ops.flows.noPermission')
        : t('ops.flows.kpi.deadSub', { n: deadLetters.value.length }),
      tone: (deadPending.value ? 'alert' : deadState.value.forbidden ? 'off' : 'ok') as Tone,
    },
    {
      key: 'consumers',
      label: t('ops.flows.kpi.backlog'),
      value: consumerState.value.error ? none : String(backlog.value),
      sub: t('ops.flows.kpi.backlogSub', { n: consumers.value.length, off: disconnected.value }),
      tone: (disconnected.value ? 'alert' : backlog.value ? 'watch' : 'ok') as Tone,
    },
  ];
});

const registry = computed(() => ov.value?.registry ?? null);
const registryEmpty = computed(
  () =>
    !registry.value ||
    (!registry.value.loaded.length && !registry.value.failed.length && !registry.value.skipped.length),
);

// ── 死信筛选与详情弹框 ──
type DeadFilter = 'all' | 'pending' | 'done';
const deadSearch = ref('');
const deadFilter = ref<DeadFilter>('all');
const deadFilterOptions = computed(() => [
  { value: 'all', label: t('ops.common.all') },
  { value: 'pending', label: t('ops.flows.dead.pending') },
  { value: 'done', label: t('ops.flows.dead.done') },
]);

const filteredDeadLetters = computed(() => {
  const q = deadSearch.value.trim().toLowerCase();
  return deadLetters.value.filter((d) => {
    if (deadFilter.value === 'pending' && d.replayed_at) return false;
    if (deadFilter.value === 'done' && !d.replayed_at) return false;
    if (!q) return true;
    return [d.source, d.kind, d.ref_key, d.reason].some((v) =>
      String(v || '')
        .toLowerCase()
        .includes(q),
    );
  });
});

const deadDetailOpen = ref(false);
const selectedDead = ref<DeadLetter | null>(null);

function isWebhookDeadLetter(d: DeadLetter): boolean {
  return String(d.kind || '').startsWith('webhook');
}

function openDeadDetail(d: DeadLetter) {
  selectedDead.value = d;
  deadDetailOpen.value = true;
}

async function copyRefKey(key: string) {
  if (!key) return;
  await copyToClipboard(key);
  $q.notify({ type: 'positive', message: t('ops.common.copied'), position: 'top' });
}

async function onReplay(id: number, refKey: string) {
  const ok = await confirm({
    title: t('ops.flows.dead.replayTitle'),
    message: t('ops.flows.dead.replayMessage', { key: refKey || id }),
    cancelLabel: t('common.cancel'),
    confirmLabel: t('ops.flows.dead.replay'),
  });
  if (!ok) return;
  const res = await ops.replay(id);
  if (res.busy) return;
  if (res.error) {
    $q.notify({ type: 'negative', message: t('ops.flows.dead.replayFailed', { msg: res.error }) });
    return;
  }
  $q.notify({ type: 'positive', message: res.deduped ? t('ops.flows.dead.deduped') : t('ops.flows.dead.replayed') });
  if (selectedDead.value?.id === id) {
    const updated = deadLetters.value.find((d) => d.id === id) ?? null;
    if (updated) selectedDead.value = updated;
  }
}

function refreshAll() {
  void refresh();
  if (ov.value || tab.value === 'dead') void ops.loadDeadLetters();
  if (ov.value || tab.value === 'consumers') void ops.loadConsumers();
}
</script>

<template>
  <q-page class="app-standard-page op-page ceo-page">
    <OpsGuide
      v-if="notConfigured"
      data-state="empty"
      icon="device_hub"
      :title="t('ops.flows.guide.title')"
      :description="t('ops.flows.guide.desc')"
      :steps="[t('ops.flows.guide.step1'), t('ops.flows.guide.step2'), t('ops.flows.guide.step3')]"
    />

    <p v-else-if="err" class="op-note op-note--danger" role="alert">{{ err }}</p>

    <AppStatePanel v-if="!ov && !notConfigured && !err" variant="loading" :rows="4" />

    <template v-if="ov && !notConfigured">
      <div class="op-kpis" role="list">
        <div v-for="k in kpis" :key="k.key" class="op-kpi" :class="`op-kpi--${k.tone}`" role="listitem">
          <span class="op-kpi__label">{{ k.label }}</span>
          <span class="op-kpi__value op-num">{{ k.value }}</span>
          <span class="op-kpi__sub">{{ k.sub }}</span>
        </div>
      </div>

      <div v-if="ov.registry_notice || ov.notice" class="ceo-alerts">
        <div v-if="ov.registry_notice" class="ceo-alert yellow">
          <span class="lvl">{{ t('ceoboard.page.bannerRegistry') }}</span
          ><span>{{ ov.registry_notice }}</span>
        </div>
        <div v-if="ov.notice" class="ceo-alert yellow">
          <span class="lvl">{{ t('ceoboard.page.bannerPermission') }}</span
          ><span>{{ ov.notice }}</span>
        </div>
      </div>

      <div class="op-tabs-bar">
        <q-tabs v-model="tab" class="op-tabs" align="left" no-caps dense inline-label>
          <q-tab name="flows" icon="account_tree" :label="t('ops.flows.tab.flows')" />
          <q-tab name="dead" icon="replay" :label="t('ops.flows.tab.dead')" />
          <q-tab name="consumers" icon="hub" :label="t('ops.flows.tab.consumers')" />
          <q-tab name="registry" icon="folder_open" :label="t('ops.flows.tab.registry')" />
        </q-tabs>
        <div class="op-tabs-bar__actions">
          <button type="button" class="app-hint-btn" :aria-label="t('ops.flows.hint')">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 6]" max-width="380px">
              {{ t('ops.flows.hint') }}
            </q-tooltip>
          </button>
          <q-btn
            flat
            dense
            no-caps
            icon="account_tree"
            class="oncall-action-btn"
            :label="t('ops.flows.bossView')"
            to="/ceo/company"
          />
          <q-btn
            flat
            round
            dense
            icon="refresh"
            class="oncall-action-btn"
            :loading="refreshing"
            :aria-label="t('ops.common.refresh')"
            @click="refreshAll"
          >
            <q-tooltip>{{ t('ops.common.refresh') }}</q-tooltip>
          </q-btn>
        </div>
      </div>

      <section v-if="tab === 'flows'" class="op-flows" :aria-label="t('ops.flows.tab.flows')">
        <CeoPlatformChips :platforms="ov.platforms" />
        <CeoAlertList :alerts="ov.alerts" />
        <CeoApprovalsPanel :approvals="ov.approvals" />
        <CeoLaneGroup v-for="lane in ov.lanes" :key="lane.biz_line" :lane="lane" :oncall="true" @open-node="openNode" />
        <p v-if="!ov.lanes.length" class="op-empty">{{ t('ops.flows.noFlows') }}</p>
      </section>

      <section v-else-if="tab === 'dead'" class="op-panel" :aria-label="t('ops.flows.tab.dead')">
        <header class="op-panel__head">
          <h2 class="op-panel__title">
            {{ t('ops.flows.tab.dead') }}<span class="op-panel__count op-num">{{ deadPending }}</span>
          </h2>
          <button type="button" class="app-hint-btn" :aria-label="t('ops.flows.dead.hint')">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
              {{ t('ops.flows.dead.hint') }}
            </q-tooltip>
          </button>
          <div class="oncall-dead-filters">
            <q-input
              v-model="deadSearch"
              dense
              outlined
              clearable
              hide-bottom-space
              debounce="200"
              class="oncall-dead-search"
              :placeholder="t('ops.flows.dead.searchPlaceholder')"
            >
              <template #prepend><q-icon name="search" size="16px" /></template>
            </q-input>
            <q-btn-toggle
              v-model="deadFilter"
              dense
              no-caps
              unelevated
              toggle-color="accent"
              class="oncall-dead-toggle"
              :options="deadFilterOptions"
            />
          </div>
        </header>
        <p v-if="deadState.forbidden" class="op-empty">{{ t('ops.flows.dead.forbidden') }}</p>
        <p v-else-if="deadState.error" class="op-note op-note--danger" role="alert">
          {{ t('ops.common.loadFailed', { msg: deadState.error }) }}
        </p>
        <AppStatePanel v-else-if="deadState.loading && !deadLetters.length" variant="loading" dense :rows="3" />
        <p v-else-if="!filteredDeadLetters.length" class="op-empty">{{ t('ops.flows.dead.empty') }}</p>
        <ul v-else class="op-list">
          <li
            v-for="d in filteredDeadLetters"
            :key="d.id"
            class="op-row oncall-dead-row"
            role="button"
            tabindex="0"
            @click="openDeadDetail(d)"
            @keydown.enter.prevent="openDeadDetail(d)"
            @keydown.space.prevent="openDeadDetail(d)"
          >
            <span class="op-dot" :class="d.replayed_at ? 'op-dot--ok' : 'op-dot--alert'" aria-hidden="true" />
            <span class="op-row__main">
              <span class="op-row__title op-num">{{ d.source }} · {{ d.kind }} · {{ d.ref_key }}</span>
              <span class="op-row__sub" :title="d.reason">{{ d.reason }}</span>
            </span>
            <span class="op-row__time op-num">{{ relativeTime(t, d.failed_at) }}</span>
            <span v-if="d.replayed_at" class="op-tag op-tag--ok">{{ t('ops.flows.dead.done') }}</span>
            <span v-else class="oncall-replay-wrap" @click.stop>
              <q-btn
                outline
                dense
                no-caps
                color="primary"
                icon="replay"
                class="oncall-action-btn"
                :label="t('ops.flows.dead.replay')"
                :disable="!isWebhookDeadLetter(d)"
                :loading="replaying === d.id"
                @click="onReplay(d.id, d.ref_key)"
              />
              <q-tooltip v-if="!isWebhookDeadLetter(d)">{{ t('ops.flows.dead.nonWebhookTip') }}</q-tooltip>
            </span>
          </li>
        </ul>
      </section>

      <section v-else-if="tab === 'consumers'" class="op-panel" :aria-label="t('ops.flows.tab.consumers')">
        <header class="op-panel__head">
          <h2 class="op-panel__title">
            {{ t('ops.flows.tab.consumers') }}<span class="op-panel__count op-num">{{ consumers.length }}</span>
          </h2>
          <button type="button" class="app-hint-btn" :aria-label="t('ops.flows.consumers.hint')">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
              {{ t('ops.flows.consumers.hint') }}
            </q-tooltip>
          </button>
        </header>
        <p v-if="consumerState.error" class="op-note op-note--danger" role="alert">
          {{ t('ops.common.loadFailed', { msg: consumerState.error }) }}
        </p>
        <AppStatePanel v-else-if="consumerState.loading && !consumers.length" variant="loading" dense :rows="3" />
        <p v-else-if="!consumers.length" class="op-empty">
          {{ t('ops.flows.consumers.empty') }}
        </p>
        <ul v-else class="op-list">
          <li v-for="c in consumers" :key="c.key" class="op-row">
            <span class="op-dot" :class="c.connected ? 'op-dot--ok' : 'op-dot--alert'" aria-hidden="true" />
            <span class="op-row__main">
              <span class="op-row__title op-num">{{ c.platform }} · {{ c.stream }} / {{ c.durable }}</span>
              <span class="op-row__sub">{{ c.error || c.subject || c.node }}</span>
            </span>
            <span class="op-tag" :class="c.connected ? 'op-tag--ok' : 'op-tag--alert'">
              {{ c.connected ? t('ops.flows.consumers.connected') : t('ops.flows.consumers.disconnected') }}
            </span>
            <span class="op-row__num op-num">{{ t('ops.flows.consumers.pending', { n: c.pending }) }}</span>
          </li>
        </ul>
      </section>

      <section v-else class="op-panel" :aria-label="t('ops.flows.tab.registry')">
        <header class="op-panel__head">
          <h2 class="op-panel__title">{{ t('ops.flows.tab.registry') }}</h2>
          <span v-if="registry?.dir" class="op-panel__meta op-num">{{ registry.dir }}</span>
        </header>
        <p v-if="registryEmpty" class="op-empty">{{ t('ops.flows.noFlows') }}</p>
        <template v-else-if="registry">
          <h3 class="op-panel__sub">{{ t('ops.flows.registry.loaded', { n: registry.loaded.length }) }}</h3>
          <ul v-if="registry.loaded.length" class="op-chips">
            <li v-for="f in registry.loaded" :key="f" class="op-tag op-tag--ok op-num">{{ f }}</li>
          </ul>
          <template v-if="registry.failed.length">
            <h3 class="op-panel__sub">{{ t('ops.flows.registry.failed', { n: registry.failed.length }) }}</h3>
            <ul class="op-list">
              <li v-for="f in registry.failed" :key="f.file" class="op-row">
                <span class="op-dot op-dot--alert" aria-hidden="true" />
                <span class="op-row__main">
                  <span class="op-row__title op-num">{{ f.file }}</span>
                  <span class="op-row__sub">{{ f.errors.join('；') }}</span>
                </span>
              </li>
            </ul>
          </template>
          <template v-if="registry.skipped.length">
            <h3 class="op-panel__sub">{{ t('ops.flows.registry.skipped', { n: registry.skipped.length }) }}</h3>
            <ul class="op-list">
              <li v-for="(k, i) in registry.skipped" :key="i" class="op-row">
                <span class="op-dot op-dot--watch" aria-hidden="true" />
                <span class="op-row__main">
                  <span class="op-row__title op-num">{{
                    [k.workflow, k.node, k.metric].filter(Boolean).join(' / ')
                  }}</span>
                  <span class="op-row__sub">{{ k.field }} · {{ k.reason }}</span>
                </span>
              </li>
            </ul>
          </template>
        </template>
      </section>

      <p class="op-note op-num">{{ t('ops.flows.asOf', { time: relativeTime(t, ov.as_of) }) }}</p>
    </template>

    <AppDialog v-model="deadDetailOpen" :title="t('ops.flows.dead.detailTitle')" size="lg">
      <template v-if="selectedDead">
        <div class="op-kv-grid q-mb-md">
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.flows.dead.source') }}</span>
            <span class="op-kv-grid__val op-num">{{ selectedDead.source || t('ops.common.none') }}</span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.flows.dead.kind') }}</span>
            <span class="op-kv-grid__val op-num">{{ selectedDead.kind || t('ops.common.none') }}</span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.flows.dead.refKey') }}</span>
            <span class="op-kv-grid__val oncall-dead-refkey op-num">
              <span class="ellipsis">{{ selectedDead.ref_key || t('ops.common.none') }}</span>
              <q-btn
                v-if="selectedDead.ref_key"
                flat
                dense
                round
                size="xs"
                icon="content_copy"
                :aria-label="t('ops.common.copy')"
                @click="copyRefKey(selectedDead.ref_key)"
              />
            </span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.flows.dead.createdAt') }}</span>
            <span class="op-kv-grid__val op-num">{{ formatDate(selectedDead.failed_at) || t('ops.common.none') }}</span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.flows.dead.replayedAt') }}</span>
            <span class="op-kv-grid__val op-num">
              {{ selectedDead.replayed_at ? formatDate(selectedDead.replayed_at) : t('ops.common.none') }}
            </span>
          </div>
        </div>

        <div class="oncall-dead-section">
          <div class="oncall-dead-section__label">{{ t('ops.flows.dead.reason') }}</div>
          <pre class="op-code-block">{{ selectedDead.reason || t('ops.common.none') }}</pre>
        </div>

        <div v-if="selectedDead.payload" class="oncall-dead-section q-mt-md">
          <div class="oncall-dead-section__label">Payload</div>
          <pre class="op-code-block">{{ selectedDead.payload }}</pre>
        </div>
      </template>

      <template #actions>
        <span v-if="selectedDead && !selectedDead.replayed_at" class="oncall-replay-wrap">
          <q-btn
            outline
            dense
            no-caps
            color="primary"
            icon="replay"
            class="oncall-action-btn"
            :label="t('ops.flows.dead.replay')"
            :disable="!isWebhookDeadLetter(selectedDead)"
            :loading="replaying === selectedDead.id"
            @click="onReplay(selectedDead.id, selectedDead.ref_key)"
          />
          <q-tooltip v-if="!isWebhookDeadLetter(selectedDead)">{{ t('ops.flows.dead.nonWebhookTip') }}</q-tooltip>
        </span>
      </template>
    </AppDialog>

    <CeoNodeDrawer v-if="drawer" :detail="drawer" @close="closeDrawer" />
  </q-page>
</template>

<style scoped>
.oncall-action-btn {
  white-space: nowrap;
  flex-shrink: 0;
}

.oncall-dead-filters {
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  gap: var(--nt-space-2);
  margin-left: auto;
}

.oncall-dead-search {
  width: 240px;
}

.oncall-dead-toggle {
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-s);
  flex-shrink: 0;
}

.oncall-dead-row {
  cursor: pointer;
  transition:
    background var(--nt-transition),
    border-color var(--nt-transition);
}

.oncall-dead-row:hover {
  background: var(--nt-tile-hover, var(--nt-accent-soft));
  border-color: var(--nt-border-1);
}

.oncall-dead-row:focus-visible {
  outline: var(--focus-ring);
  outline-offset: 2px;
}

.oncall-replay-wrap {
  display: inline-flex;
  flex-shrink: 0;
}

.oncall-dead-refkey {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
}

.oncall-dead-section__label {
  font-size: var(--nt-fs-caption);
  font-weight: 600;
  color: var(--nt-text-2);
  margin-bottom: var(--nt-space-1);
}

@media (width <= 799px) {
  .oncall-dead-filters {
    flex-wrap: wrap;
    margin-left: 0;
    width: 100%;
  }

  .oncall-dead-search {
    width: 100%;
  }
}
</style>
