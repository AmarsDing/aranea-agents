<template>
  <AppGlassPanel :title="t('harnessScreen.trend.title')" icon="trend" tone="ai" class="hs-panel hs-trend">
    <template #header>
      <span class="ui-pill ui-pill--xs">{{ t(hourly ? 'harnessScreen.trend.hourly' : 'harnessScreen.trend.daily') }}</span>
    </template>
    <template #actions>
      <RouterLink v-if="to" :to="to" class="ui-pill-btn ui-pill-btn--sm">
        <span>{{ t('harnessScreen.detail') }}</span>
        <AppIcon name="chevron_right" :size="13" />
      </RouterLink>
    </template>

    <div v-if="!labels.length" class="hs-empty">{{ t('harnessScreen.trend.empty') }}</div>
    <HsChart
      v-else
      class="hs-trend__chart"
      :build="build"
      :deps="[labels, calls, costsUsd]"
      :label="t('harnessScreen.trend.title')"
    />
  </AppGlassPanel>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n';
import { RouterLink } from 'vue-router';
import AppGlassPanel from '../common/AppGlassPanel.vue';
import AppIcon from '../common/AppIcon.vue';
import HsChart from './HsChart.vue';
import { trendOption } from './hsCharts';

const props = defineProps<{ labels: string[]; calls: number[]; costsUsd: number[]; hourly: boolean; to?: string }>();
const { t } = useI18n();
const build = () =>
  trendOption(props.labels, props.calls, props.costsUsd, {
    calls: t('harnessScreen.trend.calls'),
    cost: t('harnessScreen.trend.cost'),
  });
</script>
