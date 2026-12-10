<template>
  <AppGlassPanel
    :title="t('harnessScreen.tools.title')"
    icon="handyman"
    tone="data"
    :hint="t('harnessScreen.tools.cap')"
    class="hs-panel hs-tools"
  >
    <template #actions>
      <span class="hs-legend ui-pill ui-pill--xs" aria-hidden="true">
        <i class="hs-legend__swatch hs-seg--ok" />{{ t('harnessScreen.tools.ok') }}
        <i class="hs-legend__swatch hs-seg--fail" />{{ t('harnessScreen.tools.fail') }}
        <i class="hs-legend__swatch hs-seg--block" />{{ t('harnessScreen.tools.block') }}
      </span>
      <RouterLink v-if="to" :to="to" class="ui-pill-btn ui-pill-btn--sm">
        <span>{{ t('harnessScreen.detail') }}</span>
        <AppIcon name="chevron_right" :size="13" />
      </RouterLink>
    </template>

    <div v-if="rows === undefined" class="hs-empty">{{ t('harnessScreen.loading') }}</div>
    <div v-else-if="rows === null" class="hs-empty">{{ t('harnessScreen.tools.unavailable') }}</div>
    <div v-else-if="!rows.length" class="hs-empty">{{ t('harnessScreen.tools.empty') }}</div>
    <ol v-else class="hs-tools__list">
      <li v-for="r in rows" :key="r.key" class="hs-tools__row">
        <span class="hs-tools__name" :title="r.key">{{ r.label }}</span>
        <span
          class="hs-tools__track ui-meter"
          role="img"
          :aria-label="t('harnessScreen.tools.rowAria', { name: r.label, calls: r.calls, fail: r.failRate })"
        >
          <span class="hs-tools__bar" :style="{ width: `${Math.max(r.ratio * 100, 2)}%` }">
            <i class="hs-seg--ok" :style="{ flexGrow: r.okPart }" />
            <i class="hs-seg--fail" :style="{ flexGrow: r.failPart }" />
            <i class="hs-seg--block" :style="{ flexGrow: r.blockPart }" />
            <i class="hs-seg--other" :style="{ flexGrow: Math.max(1 - r.okPart - r.failPart - r.blockPart, 0) }" />
          </span>
        </span>
        <span class="hs-tools__calls hs-num">{{ r.calls }}</span>
        <span class="hs-tools__fail hs-num">{{ r.failRate }}</span>
      </li>
    </ol>
  </AppGlassPanel>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n';
import { RouterLink } from 'vue-router';
import AppGlassPanel from '../common/AppGlassPanel.vue';
import AppIcon from '../common/AppIcon.vue';
import type { HsToolRow } from './hsTypes';

defineProps<{ rows: HsToolRow[] | null | undefined; to?: string }>();
const { t } = useI18n();
</script>
