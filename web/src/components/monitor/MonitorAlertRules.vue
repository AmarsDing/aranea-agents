<template>
  <div class="alert-rules-view">
    <!-- 单行设置工具栏（AGENTS.md §6 第 19 条） -->
    <header class="sys-diag-toolbar alert-rules-toolbar">
      <div class="alert-rules-toolbar__left">
        <div class="sys-card__title-group">
          <q-icon name="notifications_active" size="18px" class="sys-card__icon" aria-hidden="true" />
          <h2 class="sys-card__title">{{ t('monitorPage.alerts.title') }}</h2>
          <button type="button" class="app-hint-btn" :aria-label="t('monitorPage.alerts.title')">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
              {{ t('monitorPage.alerts.subtitle') }}
            </q-tooltip>
          </button>
        </div>

        <div class="sys-diag-pills">
          <span class="sys-stat-pill">
            {{ t('monitorPage.alerts.summary.total') }}
            <strong class="op-num">{{ stats.total }}</strong>
          </span>
          <span v-if="stats.firing > 0" class="sys-stat-pill sys-stat-pill--danger">
            <span class="sys-stat-pill__dot" />
            {{ t('monitorPage.alerts.summary.firing') }}
            <strong class="op-num">{{ stats.firing }}</strong>
          </span>
          <span v-if="stats.enabled > 0" class="sys-stat-pill sys-stat-pill--success">
            <span class="sys-stat-pill__dot" />
            {{ t('monitorPage.alerts.summary.enabled') }}
            <strong class="op-num">{{ stats.enabled }}</strong>
          </span>
          <span v-if="stats.disabled > 0" class="sys-stat-pill">
            {{ t('monitorPage.alerts.summary.disabled') }}
            <strong class="op-num">{{ stats.disabled }}</strong>
          </span>
        </div>
      </div>

      <div class="alert-rules-toolbar__right">
        <span v-if="isDirty" class="sys-dirty-pill">
          <span class="sys-dirty-pill__dot" />
          {{ t('settingsPage.unsavedChanges') }}
        </span>

        <q-btn
          v-if="isDirty"
          flat
          round
          dense
          icon="undo"
          :aria-label="t('monitorPage.alerts.discard')"
          @click="discardChanges"
        >
          <q-tooltip>{{ t('monitorPage.alerts.discard') }}</q-tooltip>
        </q-btn>

        <q-btn
          v-if="showHealthLink"
          flat
          dense
          no-caps
          icon="monitor_heart"
          class="alert-rules__nav-btn"
          :label="t('monitorPage.alerts.goHealth')"
          to="/monitor/health"
        />

        <q-btn
          flat
          round
          dense
          icon="refresh"
          :loading="loading"
          :aria-label="t('monitorPage.alerts.refresh')"
          @click="onReload"
        >
          <q-tooltip>{{ t('monitorPage.alerts.refresh') }}</q-tooltip>
        </q-btn>

        <q-btn outline dense no-caps color="primary" icon="add" :label="t('monitorPage.alerts.add')" @click="addRule" />

        <!-- span 包裹：disabled 按钮不触发 tooltip，需要宿主元素 -->
        <span class="alert-rules__save-wrap">
          <q-btn
            unelevated
            dense
            no-caps
            color="primary"
            class="app-accent-btn"
            :class="{ 'sys-save-btn--dirty': isDirty && !firstValidationReason }"
            icon="save"
            :label="t('monitorPage.alerts.save')"
            :loading="saving"
            :disable="saveDisabled"
            @click="onSave"
          />
          <q-tooltip v-if="saveDisabledTooltip">{{ saveDisabledTooltip }}</q-tooltip>
        </span>
      </div>
    </header>

    <!-- 筛选 + 可监控指标目录入口 -->
    <div class="alert-rules-filterbar">
      <q-input
        v-model.trim="searchQuery"
        dense
        outlined
        clearable
        class="app-glass-control alert-rules-filterbar__search"
        :placeholder="t('monitorPage.alerts.searchPlaceholder')"
        :aria-label="t('monitorPage.alerts.searchPlaceholder')"
      >
        <template #prepend>
          <q-icon name="search" size="16px" aria-hidden="true" />
        </template>
      </q-input>

      <div class="sys-seg" role="tablist" :aria-label="t('monitorPage.alerts.filterAria')">
        <button
          v-for="f in filterTabs"
          :key="f.key"
          type="button"
          role="tab"
          class="sys-seg__btn"
          :class="{ 'is-active': statusFilter === f.key }"
          :aria-selected="statusFilter === f.key"
          @click="statusFilter = f.key"
        >
          <span>{{ f.label }}</span>
          <span class="sys-seg__count op-num">{{ f.count }}</span>
        </button>
      </div>

      <button
        type="button"
        class="alert-catalog-pill"
        :class="{ 'is-open': catalogExpanded }"
        :aria-expanded="catalogExpanded ? 'true' : 'false'"
        @click="catalogExpanded = !catalogExpanded"
      >
        <q-icon name="speed" size="15px" aria-hidden="true" />
        <span>{{ t('monitorPage.alerts.catalog.title') }}</span>
        <span class="op-num alert-catalog-pill__count">{{ metrics.length }}</span>
        <q-spinner v-if="metricsLoading" size="12px" />
        <q-icon :name="catalogExpanded ? 'expand_less' : 'expand_more'" size="16px" aria-hidden="true" />
      </button>
    </div>

    <!-- 可折叠指标目录 -->
    <q-slide-transition>
      <section
        v-show="catalogExpanded"
        class="alert-catalog-section"
        :aria-label="t('monitorPage.alerts.catalog.title')"
      >
        <header class="alert-catalog-section__head">
          <div class="sys-card__title-group">
            <q-icon name="speed" size="16px" class="sys-card__icon" aria-hidden="true" />
            <h3 class="alert-catalog-section__title">{{ t('monitorPage.alerts.catalog.title') }}</h3>
            <button type="button" class="app-hint-btn" :aria-label="t('monitorPage.alerts.catalog.title')">
              <q-icon name="error_outline" size="15px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
                {{ t('monitorPage.alerts.catalog.subtitle') }}
              </q-tooltip>
            </button>
          </div>
          <span class="alert-catalog-section__coverage op-num">
            {{ t('monitorPage.alerts.catalog.coverage', { covered: coveredMetricCount, total: metrics.length }) }}
          </span>
        </header>
        <MonitorAlertMetricCatalog
          :metrics="metrics"
          :loading="metricsLoading"
          :rule-count-by-metric="ruleCountByMetric"
          @create-rule="addRuleFromMetric"
        />
      </section>
    </q-slide-transition>

    <!-- 加载骨架 -->
    <div v-if="loading && !editableItems.length" class="sys-diag-loading">
      <q-spinner-dots color="primary" size="24px" />
      <span>{{ t('ops.common.loading') }}</span>
    </div>

    <!-- 空规则态 -->
    <div v-else-if="!editableItems.length" class="op-empty alert-rules__empty">
      <p class="alert-rules__empty-text">{{ t('monitorPage.alerts.emptyRules') }}</p>
      <div class="alert-rules__empty-actions">
        <q-btn outline dense no-caps color="primary" icon="add" :label="t('monitorPage.alerts.add')" @click="addRule" />
        <q-btn
          v-if="!catalogExpanded && metrics.length > 0"
          flat
          dense
          no-caps
          icon="speed"
          :label="t('monitorPage.alerts.catalog.openDirectory')"
          @click="catalogExpanded = true"
        />
      </div>
    </div>

    <!-- 筛选无匹配态 -->
    <div v-else-if="!filteredItems.length" class="op-empty alert-rules__empty">
      <p class="alert-rules__empty-text">{{ t('monitorPage.alerts.emptyFiltered') }}</p>
      <q-btn flat dense no-caps color="primary" :label="t('ops.common.reset')" @click="resetFilters" />
    </div>

    <!-- 规则列表 -->
    <div v-else ref="listRef" class="alert-rules__list">
      <MonitorAlertRuleCard
        v-for="entry in filteredItems"
        :key="entry.item.localKey"
        v-model:rule="editableItems[entry.index].rule"
        :metrics="metrics"
        :channel-options="channelOptions"
        :validation-issues="validationByKey.get(entry.item.localKey) ?? []"
        @duplicate="duplicateRule(entry.index)"
        @remove="removeRule(entry.index)"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, toRaw, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { confirm } from '../../composables/useAppConfirm';
import type { AlertMetricInfo, MonitorAlertRule } from '../../features/monitor/types';
import { alertRuleStateOf, metricI18nKey } from '../../features/monitor/utils';
import {
  normalizeAlertRuleForCompare,
  validateAlertRuleDraft,
  type AlertRuleValidationIssue,
} from '../../features/monitor/alertRuleValidation';
import MonitorAlertMetricCatalog from './MonitorAlertMetricCatalog.vue';
import MonitorAlertRuleCard from './MonitorAlertRuleCard.vue';

type EditableRuleItem = {
  localKey: string;
  rule: MonitorAlertRule;
};

type RuleFilterKey = 'all' | 'firing' | 'enabled' | 'disabled';

let localKeySeq = 0;
function nextLocalKey(ruleId?: string): string {
  localKeySeq += 1;
  return ruleId ? `rule:${ruleId}:${localKeySeq}` : `draft:${localKeySeq}`;
}

const props = withDefaults(
  defineProps<{
    rules: MonitorAlertRule[];
    metrics: AlertMetricInfo[];
    channelOptions: { label: string; value: string }[];
    loading: boolean;
    saving: boolean;
    metricsLoading: boolean;
    /** 破坏性操作确认由 Page/composable 层承载（红线 #4），组件只在确认通过后修改本地状态。 */
    confirmRemove: (ruleName: string) => Promise<boolean>;
    confirmDiscard?: () => Promise<boolean>;
    /** 在设置页使用时提供跳回「健康与告警」的快捷入口。 */
    showHealthLink?: boolean;
  }>(),
  { confirmDiscard: undefined, showHealthLink: false },
);

const emit = defineEmits<{
  reload: [];
  save: [rules: MonitorAlertRule[]];
}>();

const { t, te } = useI18n();

const editableItems = ref<EditableRuleItem[]>([]);
const catalogExpanded = ref(false);
const searchQuery = ref('');
const statusFilter = ref<RuleFilterKey>('all');
const listRef = ref<HTMLElement | null>(null);

const metricsByKey = computed(() => new Map(props.metrics.map((m) => [m.key, m])));

const baselineSnapshot = computed(() => JSON.stringify(props.rules.map((r) => normalizeAlertRuleForCompare(toRaw(r)))));
const currentSnapshot = computed(() =>
  JSON.stringify(editableItems.value.map((item) => normalizeAlertRuleForCompare(toRaw(item.rule)))),
);
const isDirty = computed(() => currentSnapshot.value !== baselineSnapshot.value);

const validationByKey = computed(() => {
  const map = new Map<string, AlertRuleValidationIssue[]>();
  for (const item of editableItems.value) {
    const metric = metricsByKey.value.get(String(item.rule.metric_key ?? '').trim());
    map.set(item.localKey, validateAlertRuleDraft(item.rule, metric));
  }
  return map;
});

const firstValidationReason = computed(() => {
  for (const item of editableItems.value) {
    const issues = validationByKey.value.get(item.localKey);
    if (issues && issues.length > 0) {
      return t(`monitorPage.alerts.validation.${issues[0].code}`);
    }
  }
  return '';
});

const saveDisabled = computed(() => firstValidationReason.value !== '' || !isDirty.value);
const saveDisabledTooltip = computed(() => {
  if (firstValidationReason.value) return firstValidationReason.value;
  if (!isDirty.value) return t('monitorPage.alerts.noChanges');
  return '';
});

const ruleCountByMetric = computed<Record<string, number>>(() => {
  const out: Record<string, number> = {};
  for (const { rule } of editableItems.value) {
    const k = String(rule.metric_key ?? '').trim();
    if (!k) continue;
    out[k] = (out[k] ?? 0) + 1;
  }
  return out;
});

const coveredMetricCount = computed(
  () => props.metrics.filter((m) => (ruleCountByMetric.value[m.key] ?? 0) > 0).length,
);

const stats = computed(() => {
  let firing = 0;
  let enabled = 0;
  let disabled = 0;
  for (const { rule } of editableItems.value) {
    if (!rule.enabled) {
      disabled += 1;
      continue;
    }
    enabled += 1;
    const metric = metricsByKey.value.get(rule.metric_key);
    if (alertRuleStateOf(rule, metric) === 'firing') firing += 1;
  }
  return { total: editableItems.value.length, firing, enabled, disabled };
});

const filterTabs = computed(() => [
  { key: 'all' as const, label: t('ops.common.all'), count: stats.value.total },
  { key: 'firing' as const, label: t('monitorPage.alerts.summary.firing'), count: stats.value.firing },
  { key: 'enabled' as const, label: t('monitorPage.alerts.summary.enabled'), count: stats.value.enabled },
  { key: 'disabled' as const, label: t('monitorPage.alerts.summary.disabled'), count: stats.value.disabled },
]);

const filteredItems = computed(() => {
  const kw = searchQuery.value.trim().toLowerCase();
  const out: Array<{ item: EditableRuleItem; index: number }> = [];
  for (let i = 0; i < editableItems.value.length; i += 1) {
    const item = editableItems.value[i];
    const rule = item.rule;
    const metric = metricsByKey.value.get(rule.metric_key);
    const state = alertRuleStateOf(rule, metric);

    if (statusFilter.value === 'firing' && state !== 'firing') continue;
    if (statusFilter.value === 'enabled' && !rule.enabled) continue;
    if (statusFilter.value === 'disabled' && rule.enabled) continue;

    if (kw) {
      const mNameKey = rule.metric_key ? metricI18nKey(rule.metric_key, 'name') : '';
      const localizedMetric = mNameKey && te(mNameKey) ? t(mNameKey) : (metric?.name ?? '');
      const haystack = [rule.name, rule.metric_key, localizedMetric, rule.notify_webhook_url ?? '']
        .join(' ')
        .toLowerCase();
      if (!haystack.includes(kw)) continue;
    }
    out.push({ item, index: i });
  }
  return out;
});

watch(
  () => props.rules,
  (newRules) => {
    editableItems.value = newRules.map((r) => ({
      localKey: nextLocalKey(r.id),
      rule: { ...toRaw(r) },
    }));
  },
  { immediate: true },
);

function resetFilters() {
  searchQuery.value = '';
  statusFilter.value = 'all';
}

function scrollToBottomRule() {
  void nextTick(() => {
    const last = listRef.value?.lastElementChild as HTMLElement | null;
    last?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  });
}

function addRule() {
  resetFilters();
  editableItems.value.push({
    localKey: nextLocalKey(),
    rule: {
      id: '',
      name: '',
      metric_key: '',
      threshold: 0,
      window_minutes: 60,
      enabled: true,
      severity: 'warning',
      notify_webhook_url: '',
      notify_channel_id: '',
      cooldown_minutes: 60,
      reminder_minutes: 0,
    },
  });
  scrollToBottomRule();
}

function addRuleFromMetric(m: AlertMetricInfo) {
  resetFilters();
  const nameKey = metricI18nKey(m.key, 'name');
  editableItems.value.push({
    localKey: nextLocalKey(),
    rule: {
      id: '',
      name: te(nameKey) ? t(nameKey) : m.name,
      metric_key: m.key,
      threshold: m.suggested_threshold,
      window_minutes: m.default_window_minutes || 60,
      enabled: true,
      severity: 'warning',
      notify_webhook_url: '',
      notify_channel_id: '',
      cooldown_minutes: 60,
      reminder_minutes: 0,
    },
  });
  scrollToBottomRule();
}

function duplicateRule(idx: number) {
  const src = editableItems.value[idx]?.rule;
  if (!src) return;
  resetFilters();
  const copyName = src.name.trim() ? `${src.name.trim()} (${t('monitorPage.alerts.copySuffix')})` : '';
  editableItems.value.splice(idx + 1, 0, {
    localKey: nextLocalKey(),
    rule: {
      ...toRaw(src),
      id: '',
      name: copyName,
      firing_state: '',
      last_fired_at: '',
      last_fired_value: 0,
      recovered_at: '',
    },
  });
}

async function removeRule(idx: number) {
  const item = editableItems.value[idx];
  if (!item) return;
  if (item.rule.id && !(await props.confirmRemove(item.rule.name || item.rule.id))) return;
  editableItems.value.splice(idx, 1);
}

function discardChanges() {
  editableItems.value = props.rules.map((r) => ({
    localKey: nextLocalKey(r.id),
    rule: { ...toRaw(r) },
  }));
}

async function onReload() {
  if (isDirty.value) {
    const ok = props.confirmDiscard
      ? await props.confirmDiscard()
      : await confirm({
          title: t('ops.health.rulesTitle'),
          message: t('ops.health.rulesUnsavedConfirm'),
          cancelLabel: t('common.cancel'),
          confirmLabel: t('ops.common.refresh'),
          tone: 'danger',
        });
    if (!ok) return;
  }
  emit('reload');
}

function onSave() {
  if (saveDisabled.value) return;
  emit(
    'save',
    editableItems.value.map(({ rule: r }) => ({
      ...toRaw(r),
      id: String(r.id ?? '').trim(),
      name: String(r.name ?? '').trim(),
      metric_key: String(r.metric_key ?? '').trim(),
      notify_webhook_url: String(r.notify_webhook_url ?? '').trim(),
      notify_channel_id: String(r.notify_channel_id ?? '').trim(),
      cooldown_minutes: Number(r.cooldown_minutes ?? 0),
      reminder_minutes: Number(r.reminder_minutes ?? 0),
    })),
  );
}
</script>

<style scoped lang="sass">
.alert-rules-view
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)

.alert-rules-toolbar
  flex-wrap: nowrap

  @media (width <= 960px)
    flex-wrap: wrap

  &__left,
  &__right
    display: inline-flex
    align-items: center
    gap: var(--nt-space-2)
    flex-wrap: nowrap
    min-width: 0

  &__left
    flex: 1 1 auto
    flex-wrap: wrap

  &__right
    flex: 0 0 auto

.alert-rules__nav-btn
  color: var(--nt-text-2)
  white-space: nowrap

  &:hover
    color: var(--nt-accent)

.alert-rules__save-wrap
  display: inline-flex
  position: relative

.alert-rules-filterbar
  display: flex
  align-items: center
  flex-wrap: wrap
  gap: var(--nt-space-2)

  &__search
    flex: 1 1 240px
    min-width: 200px
    max-width: 380px

.alert-catalog-pill
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  margin-left: auto
  height: 32px
  padding: 0 var(--nt-space-3)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)
  background: var(--nt-tile-bg, var(--nt-data-raised))
  color: var(--nt-text-1)
  font: inherit
  font-size: var(--nt-fs-caption)
  font-weight: 500
  white-space: nowrap
  cursor: pointer
  transition: border-color var(--nt-transition), background var(--nt-transition), color var(--nt-transition)

  &:hover
    border-color: var(--nt-accent-border)
    background: var(--nt-tile-hover, var(--nt-accent-soft))

  &.is-open
    border-color: var(--nt-accent-border)
    background: var(--nt-accent-soft)
    color: var(--nt-accent)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

  &__count
    padding: 0 6px
    border-radius: var(--nt-radius-pill)
    background: var(--nt-data-inset)
    font-size: var(--nt-fs-micro)

.alert-catalog-section
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  padding: var(--nt-space-3) var(--nt-space-4)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-l)
  background: var(--nt-data-inset)

  &__head
    display: flex
    align-items: center
    justify-content: space-between
    gap: var(--nt-space-2)
    min-height: 28px
    padding-bottom: var(--nt-space-2)
    border-bottom: 1px solid var(--nt-border-0)

  &__title
    margin: 0
    font-size: var(--nt-fs-body)
    font-weight: 600
    line-height: 1.35
    color: var(--nt-text-1)

  &__coverage
    color: var(--nt-text-3)
    font-size: var(--nt-fs-caption)

.alert-rules__list
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)

.alert-rules__empty
  display: flex
  flex-direction: column
  align-items: center
  gap: var(--nt-space-2)

.alert-rules__empty-text
  margin: 0

.alert-rules__empty-actions
  display: inline-flex
  align-items: center
  gap: var(--nt-space-2)
</style>
