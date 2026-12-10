<template>
  <AppGlassPanel
    :title="t('harnessScreen.task.title')"
    icon="task_done"
    tone="ok"
    :hint="t('harnessScreen.task.cap')"
    class="hs-panel hs-task"
  >
    <template #actions>
      <RouterLink v-if="to" :to="to" class="ui-pill-btn ui-pill-btn--sm">
        <span>{{ t('harnessScreen.detail') }}</span>
        <AppIcon name="chevron_right" :size="13" />
      </RouterLink>
    </template>

    <div class="hs-task__stats">
      <div v-for="s in stats" :key="s.key" class="hs-task__stat ui-tile" :class="s.tone && `hs-tone--${s.tone}`">
        <span class="hs-task__stat-value hs-num">{{ s.value }}</span>
        <span class="hs-task__stat-label">{{ s.label }}</span>
      </div>
    </div>
    <div class="hs-task__dist">
      <div class="hs-task__dist-head">
        <span>{{ t('harnessScreen.task.byStatus') }}</span>
        <span class="hs-num">{{ bars.length ? t('harnessScreen.task.total', { count: total }) : '—' }}</span>
      </div>
      <div v-if="total > 0" class="hs-task__stack ui-meter" aria-hidden="true">
        <i v-for="b in bars" :key="b.key" :class="`hs-st--${b.key}`" :style="{ flexGrow: b.share }" />
      </div>
      <ul class="hs-task__legend">
        <li v-for="b in bars" :key="b.key">
          <i class="hs-legend__swatch" :class="`hs-st--${b.key}`" aria-hidden="true" />
          <span>{{ b.label }}</span>
          <span class="hs-num">{{ b.count }}</span>
        </li>
      </ul>
    </div>
  </AppGlassPanel>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n';
import { RouterLink } from 'vue-router';
import AppGlassPanel from '../common/AppGlassPanel.vue';
import AppIcon from '../common/AppIcon.vue';
import type { HsStat, HsTaskBar } from './hsTypes';

defineProps<{ stats: HsStat[]; bars: HsTaskBar[]; total: number; to?: string }>();
const { t } = useI18n();
</script>
