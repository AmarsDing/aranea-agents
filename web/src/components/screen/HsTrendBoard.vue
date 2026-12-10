<template>
  <section class="hs-panel hs-trend">
    <header class="hs-head">
      <span class="hs-head__icon hs-head__icon--ai" aria-hidden="true">
        <HsIcon name="trend" :size="15" />
      </span>
      <h2 class="hs-head__title">{{ t('harnessScreen.trend.title') }}</h2>
      <span class="hs-head__tag">{{ t(hourly ? 'harnessScreen.trend.hourly' : 'harnessScreen.trend.daily') }}</span>
      <RouterLink v-if="to" :to="to" class="hs-pill-link hs-head__link">
        <span>{{ t('harnessScreen.detail') }}</span>
        <HsIcon name="chevron_right" :size="13" />
      </RouterLink>
    </header>
    <div v-if="!labels.length" class="hs-empty">{{ t('harnessScreen.trend.empty') }}</div>
    <HsChart
      v-else
      class="hs-trend__chart"
      :build="build"
      :deps="[labels, calls, costsUsd]"
      :label="t('harnessScreen.trend.title')"
    />
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n';
import { RouterLink } from 'vue-router';
import HsChart from './HsChart.vue';
import HsIcon from './HsIcon.vue';
import { trendOption } from './hsCharts';

const props = defineProps<{ labels: string[]; calls: number[]; costsUsd: number[]; hourly: boolean; to?: string }>();
const { t } = useI18n();
const build = () =>
  trendOption(props.labels, props.calls, props.costsUsd, {
    calls: t('harnessScreen.trend.calls'),
    cost: t('harnessScreen.trend.cost'),
  });
</script>
