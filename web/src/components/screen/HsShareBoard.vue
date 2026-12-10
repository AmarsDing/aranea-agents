<template>
  <section class="hs-panel hs-share">
    <header class="hs-head">
      <span class="hs-head__icon" aria-hidden="true">
        <HsIcon name="donut_large" :size="15" />
      </span>
      <h2 class="hs-head__title">{{ t('harnessScreen.share.title') }}</h2>
      <span v-if="rows.length" class="hs-head__tag">{{
        t(byCost ? 'harnessScreen.share.byCost' : 'harnessScreen.share.byTokens')
      }}</span>
      <div class="hs-seg hs-seg--sm hs-head__tail" role="radiogroup" :aria-label="t('harnessScreen.share.title')">
        <button
          type="button"
          role="radio"
          class="hs-seg__btn"
          :class="{ 'hs-seg__btn--active': mode === 'model' }"
          :aria-checked="mode === 'model'"
          @click="$emit('update:mode', 'model')"
        >
          {{ t('harnessScreen.share.model') }}
        </button>
        <button
          type="button"
          role="radio"
          class="hs-seg__btn"
          :class="{ 'hs-seg__btn--active': mode === 'agent' }"
          :aria-checked="mode === 'agent'"
          @click="$emit('update:mode', 'agent')"
        >
          {{ t('harnessScreen.share.agent') }}
        </button>
      </div>
      <RouterLink v-if="to" :to="to" class="hs-pill-link hs-head__link">
        <span>{{ t('harnessScreen.detail') }}</span>
        <HsIcon name="chevron_right" :size="13" />
      </RouterLink>
    </header>
    <div v-if="!rows.length" class="hs-empty">{{ t('harnessScreen.share.empty') }}</div>
    <div v-else class="hs-share__body">
      <div class="hs-share__donut">
        <HsChart :build="build" :deps="[rows]" :label="t('harnessScreen.share.title')" />
        <div class="hs-share__center" aria-hidden="true">
          <span class="hs-share__total hs-num">{{ total }}</span>
          <span class="hs-share__total-cap">{{ t('harnessScreen.share.total') }}</span>
        </div>
      </div>
      <ol class="hs-share__list">
        <li v-for="(r, i) in rows" :key="r.key" class="hs-share__row">
          <i class="hs-dot" :class="`hs-dot--${(i % 6) + 1}`" aria-hidden="true" />
          <span class="hs-share__name" :title="r.label">{{ r.label }}</span>
          <span class="hs-share__pct hs-num">{{ pct(r.share) }}</span>
          <span class="hs-share__cost hs-num" :class="{ 'hs-share__cost--unpriced': r.unpriced }">{{
            r.unpriced ? t('harnessScreen.share.unpriced') : r.cost
          }}</span>
          <span class="hs-share__meta hs-num">{{
            t('harnessScreen.share.meta', { tokens: r.tokens, calls: r.calls })
          }}</span>
          <span class="hs-share__bar" aria-hidden="true">
            <i :class="`hs-fill hs-fill--${(i % 6) + 1}`" :style="{ width: `${Math.max(r.share * 100, 1)}%` }" />
          </span>
        </li>
      </ol>
    </div>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n';
import { RouterLink } from 'vue-router';
import HsChart from './HsChart.vue';
import HsIcon from './HsIcon.vue';
import { donutOption } from './hsCharts';
import type { HsShareRow } from './hsTypes';

const props = defineProps<{
  rows: HsShareRow[];
  byCost: boolean;
  total: string;
  mode: 'model' | 'agent';
  to?: string;
}>();
defineEmits<{ 'update:mode': [value: 'model' | 'agent'] }>();
const { t } = useI18n();

const pct = (share: number) => `${(share * 100).toFixed(share >= 0.1 ? 0 : 1)}%`;
const build = () =>
  donutOption(
    props.rows.map((r) => ({
      label: r.label,
      share: r.share,
      tip: `${r.label}<br/>${pct(r.share)} · ${r.cost} · ${t('harnessScreen.share.meta', { tokens: r.tokens, calls: r.calls })}`,
    })),
  );
</script>
