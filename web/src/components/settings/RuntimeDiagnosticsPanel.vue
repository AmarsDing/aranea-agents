<template>
  <div class="sys-diag">
    <div class="sys-diag-toolbar">
      <div class="sys-diag-toolbar__left">
        <div class="sys-card__title-group">
          <q-icon name="health_and_safety" size="18px" class="sys-card__icon" aria-hidden="true" />
          <h2 class="sys-card__title">{{ t('settingsPage.diagnostics.title') }}</h2>
          <button type="button" class="app-hint-btn" :aria-label="t('settingsPage.helpAria')">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
              {{ t('settingsPage.diagnostics.hint') }}
            </q-tooltip>
          </button>
        </div>

        <div v-if="items.length > 0" class="sys-diag-pills">
          <span class="sys-stat-pill sys-stat-pill--success">
            <span class="sys-stat-pill__dot" />
            {{ t('settingsPage.diagnostics.statusPass') }}
            <strong class="sys-mono">{{ counts.pass }}</strong>
          </span>
          <span v-if="counts.warn > 0" class="sys-stat-pill sys-stat-pill--warn">
            <span class="sys-stat-pill__dot" />
            {{ t('settingsPage.diagnostics.statusWarn') }}
            <strong class="sys-mono">{{ counts.warn }}</strong>
          </span>
          <span v-if="counts.fail > 0" class="sys-stat-pill sys-stat-pill--danger">
            <span class="sys-stat-pill__dot" />
            {{ t('settingsPage.diagnostics.statusFail') }}
            <strong class="sys-mono">{{ counts.fail }}</strong>
          </span>
        </div>
      </div>

      <div class="sys-diag-toolbar__right">
        <div v-if="items.length > 0 && issueCount > 0" class="sys-seg" role="tablist">
          <button
            type="button"
            role="tab"
            class="sys-seg__btn"
            :class="{ 'is-active': filterMode === 'all' }"
            :aria-selected="filterMode === 'all'"
            @click="filterMode = 'all'"
          >
            {{ t('settingsPage.diagnostics.filterAll') }}
          </button>
          <button
            type="button"
            role="tab"
            class="sys-seg__btn"
            :class="{ 'is-active': filterMode === 'issues' }"
            :aria-selected="filterMode === 'issues'"
            @click="filterMode = 'issues'"
          >
            {{ t('settingsPage.diagnostics.filterIssues') }} ({{ issueCount }})
          </button>
        </div>

        <span v-if="lastRunAt" class="sys-meta-time sys-mono">
          {{ lastRunAt }}
        </span>

        <q-btn
          color="primary"
          unelevated
          dense
          no-caps
          icon="refresh"
          :label="t('settingsPage.diagnostics.refresh')"
          :loading="loading"
          @click="load"
        />
      </div>
    </div>

    <q-banner v-if="error" rounded dense class="sys-error-banner" role="alert">
      <template #avatar>
        <q-icon name="error_outline" size="18px" />
      </template>
      {{ t('settingsPage.diagnostics.loadFailed') }}: {{ error }}
    </q-banner>

    <div v-if="loading && items.length === 0" class="sys-diag-loading">
      <q-spinner-dots color="primary" size="28px" />
      <span>{{ t('settingsPage.diagnostics.loading') }}</span>
    </div>

    <div v-else-if="items.length === 0 && !error" class="sys-empty-line">
      <q-icon name="info_outline" size="18px" />
      <span>{{ t('settingsPage.diagnostics.empty') }}</span>
    </div>

    <div v-else class="sys-diag-grid">
      <article
        v-for="item in visibleItems"
        :key="item.key"
        class="sys-diag-card"
        :class="[`sys-diag-card--${toneOf(item.status)}`, { 'is-clickable': item.status !== 'pass' }]"
        :tabindex="item.status !== 'pass' ? 0 : undefined"
        :role="item.status !== 'pass' ? 'button' : undefined"
        @click="item.status !== 'pass' && goDetail(item)"
        @keydown.enter.prevent="item.status !== 'pass' && goDetail(item)"
      >
        <header class="sys-diag-card__head">
          <div class="sys-diag-card__title-wrap">
            <q-icon :name="statusIcon(item.status)" :color="statusColor(item.status)" size="18px" />
            <h3 class="sys-diag-card__title">{{ itemLabel(item.key) }}</h3>
          </div>
          <AppStatusChip :status="item.status" />
        </header>

        <p class="sys-diag-card__summary">{{ item.summary }}</p>

        <footer class="sys-diag-card__foot">
          <span class="sys-diag-card__ref sys-mono">{{ item.detail_ref || '—' }}</span>
          <q-btn
            v-if="item.status !== 'pass' && item.detail_ref"
            flat
            dense
            no-caps
            size="sm"
            color="primary"
            icon-right="arrow_forward"
            :label="t('settingsPage.diagnostics.goto')"
            @click.stop="goDetail(item)"
          />
        </footer>
      </article>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useRouter } from 'vue-router';
import { useI18n } from 'vue-i18n';
import { useRuntimeDiagnostics } from '../../features/system-settings/useRuntimeDiagnostics';
import type { DiagnosticsItem } from '../../features/system-settings/types';
import AppStatusChip from '../common/AppStatusChip.vue';

const { t } = useI18n();
const router = useRouter();

const { items, loading, error, lastRunAt, load, itemLabel, statusIcon, statusColor } = useRuntimeDiagnostics();
const filterMode = ref<'all' | 'issues'>('all');

const counts = computed(() => {
  let pass = 0;
  let warn = 0;
  let fail = 0;
  for (const item of items.value) {
    if (item.status === 'pass') pass++;
    else if (item.status === 'warn') warn++;
    else fail++;
  }
  return { pass, warn, fail };
});

const issueCount = computed(() => counts.value.warn + counts.value.fail);

const visibleItems = computed(() => {
  if (filterMode.value === 'issues' && issueCount.value > 0) {
    return items.value.filter((item) => item.status !== 'pass');
  }
  return items.value;
});

function toneOf(status: string): 'success' | 'warn' | 'danger' | 'neutral' {
  if (status === 'pass') return 'success';
  if (status === 'warn') return 'warn';
  if (status === 'fail') return 'danger';
  return 'neutral';
}

function goDetail(item: DiagnosticsItem) {
  const refPath = (item.detail_ref || '').trim();
  if (refPath.startsWith('/')) {
    void router.push(refPath);
  }
}
</script>
