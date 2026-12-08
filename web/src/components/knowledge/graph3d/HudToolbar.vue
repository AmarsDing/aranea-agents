<template>
  <!-- D5：左中竖排图标胶囊（玻璃、青描边、tooltip）。纯展示组件：props in / emits out。 -->
  <div class="hud-toolbar">
    <q-btn
      flat
      dense
      round
      size="sm"
      icon="fit_screen"
      :aria-label="t('knowledgePage.graphFitView')"
      @click="$emit('fit')"
    >
      <q-tooltip anchor="center right" self="center left">{{ t('knowledgePage.graphFitView') }}</q-tooltip>
    </q-btn>
    <q-btn
      flat
      dense
      round
      size="sm"
      :icon="layout === 'galaxy' ? 'blur_circular' : 'hub'"
      :aria-label="t('knowledgePage.graphLayoutSwitch')"
      @click="$emit('toggle-layout')"
    >
      <q-tooltip anchor="center right" self="center left">
        {{ t('knowledgePage.graphLayoutSwitch') }} ·
        {{ layout === 'galaxy' ? t('knowledgePage.graphLayoutGalaxy') : t('knowledgePage.graphLayoutForce') }}
      </q-tooltip>
    </q-btn>
    <q-btn
      flat
      dense
      round
      size="sm"
      icon="color_lens"
      :class="{ 'hud-toolbar__btn--on': colorMode === 'structure' }"
      :aria-label="t('knowledgePage.graphColorModeSwitch')"
      @click="$emit('toggle-color-mode')"
    >
      <q-tooltip anchor="center right" self="center left">
        {{ t('knowledgePage.graphColorModeSwitch') }} ·
        {{
          colorMode === 'structure'
            ? t('knowledgePage.graphColorModeStructure')
            : t('knowledgePage.graphColorModeGroup')
        }}
      </q-tooltip>
    </q-btn>
    <q-btn
      flat
      dense
      round
      size="sm"
      icon="rotate_right"
      :class="{ 'hud-toolbar__btn--on': autoRotate }"
      :aria-label="t('knowledgePage.graphAutoRotate')"
      @click="$emit('toggle-auto-rotate')"
    >
      <q-tooltip anchor="center right" self="center left">
        {{ t('knowledgePage.graphAutoRotate') }} [ {{ autoRotate ? 'ON' : 'OFF' }} ]
      </q-tooltip>
    </q-btn>
    <q-btn
      flat
      dense
      round
      size="sm"
      :icon="showLabels ? 'label' : 'label_off'"
      :class="{ 'hud-toolbar__btn--on': showLabels }"
      :aria-label="t('knowledgePage.graphShowLabels')"
      @click="$emit('toggle-labels')"
    >
      <q-tooltip anchor="center right" self="center left">
        {{ t('knowledgePage.graphShowLabels') }} [ {{ showLabels ? 'ON' : 'OFF' }} ]
      </q-tooltip>
    </q-btn>
    <q-btn flat dense round size="sm" icon="palette" :aria-label="t('knowledgePage.graphLegendTitle')">
      <q-tooltip anchor="center right" self="center left">{{ t('knowledgePage.graphLegendTitle') }}</q-tooltip>
      <q-menu anchor="top right" self="top left" class="hud-toolbar__legend">
        <div class="hud-toolbar__legend-section">
          <div class="hud-toolbar__legend-title">{{ t('knowledgePage.graphLegendNodes') }}</div>
          <div v-for="item in nodeLegend" :key="item.type" class="hud-toolbar__legend-row">
            <span class="hud-toolbar__chip-dot" :style="{ background: item.color, color: item.color }" />
            <span class="ellipsis">{{ item.type }}</span>
            <span class="hud-toolbar__legend-count">{{ item.count }}</span>
          </div>
        </div>
        <div class="hud-toolbar__legend-section">
          <div class="hud-toolbar__legend-title">{{ t('knowledgePage.graphLegendEdges') }}</div>
          <div v-for="lt in linkTypes" :key="lt" class="hud-toolbar__legend-row">
            <span class="hud-toolbar__chip-dot" :class="`hud-toolbar__chip-dot--${graphLinkTone(lt)}`" />
            <span>{{ t(`knowledgePage.linkType${lt.charAt(0).toUpperCase() + lt.slice(1)}`) }}</span>
          </div>
        </div>
      </q-menu>
    </q-btn>
    <q-btn
      flat
      dense
      round
      size="sm"
      :icon="fullscreen ? 'fullscreen_exit' : 'fullscreen'"
      :aria-label="fullscreen ? t('knowledgePage.graphExitFullscreen') : t('knowledgePage.graphFullscreen')"
      @click="$emit('toggle-fullscreen')"
    >
      <q-tooltip anchor="center right" self="center left">
        {{ fullscreen ? `${t('knowledgePage.graphExitFullscreen')} (Esc)` : t('knowledgePage.graphFullscreen') }}
      </q-tooltip>
    </q-btn>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n';
import { graphLinkTone } from '../../../features/knowledge/graphUi';
import type { GraphColorMode } from '../../../features/knowledge/graph3d/structurePalette';

defineProps<{
  /** 当前布局（图标随态）。 */
  layout: 'force' | 'galaxy';
  /** 节点着色模式（structure 高亮态）。 */
  colorMode: GraphColorMode;
  autoRotate: boolean;
  showLabels: boolean;
  fullscreen: boolean;
  /** 图例弹层：doc_type 计数（Top8）。 */
  nodeLegend: { type: string; count: number; color: string }[];
  /** 图例弹层：边类型清单。 */
  linkTypes: readonly string[];
}>();

defineEmits<{
  fit: [];
  'toggle-layout': [];
  'toggle-color-mode': [];
  'toggle-auto-rotate': [];
  'toggle-labels': [];
  'toggle-fullscreen': [];
}>();

const { t } = useI18n();
</script>

<style lang="scss" scoped>
// 玻璃胶囊：CSS 变量由祖先 .kg-hud 提供（G5-E 深空皮肤）。
.hud-toolbar {
  display: flex;
  flex-direction: column;
  gap: calc(var(--nt-space-1) / 2);
  padding: var(--nt-space-1) calc(var(--nt-space-1) / 2);
  border-radius: 999px;
  background: rgba(var(--hud-abyss-rgb), 0.72);
  border: 1px solid var(--kg-edge);
  backdrop-filter: blur(var(--glass-blur-subtle));

  :deep(.q-btn) {
    color: var(--kg-text-dim);

    &:hover {
      color: var(--kg-cyan);
    }
  }

  &__btn--on {
    color: var(--kg-cyan) !important;
    text-shadow: 0 0 6px rgba(var(--hud-cyan-rgb), 0.35);
  }

  &__legend {
    min-width: 180px;
    max-width: 240px;
    padding: var(--nt-space-3);
    background: var(--kg-panel);
    border: 1px solid var(--kg-edge);
    box-shadow: var(--nt-shadow-depth);
    color: var(--kg-text);
  }

  &__legend-section + &__legend-section {
    margin-top: var(--nt-space-2);
    padding-top: var(--nt-space-2);
    border-top: 1px solid var(--kg-edge);
  }

  &__legend-title {
    font-size: var(--nt-fs-micro);
    font-weight: 600;
    letter-spacing: 0.04em;
    color: var(--kg-text);
    margin-bottom: var(--nt-space-2);
  }

  &__legend-row {
    display: flex;
    align-items: center;
    gap: var(--nt-space-2);
    font-size: var(--nt-fs-caption);
    padding: var(--nt-space-1) 0;
    min-width: 0;
  }

  &__legend-count {
    margin-left: auto;
    font-size: var(--nt-fs-micro);
    color: var(--kg-text-dim);
    font-variant-numeric: tabular-nums;
  }

  &__chip-dot {
    display: inline-block;
    width: 8px;
    height: 8px;
    border-radius: 50%;
    margin-right: var(--nt-space-1);
    box-shadow: var(--nt-glow-soft);
  }

  // 边类型色：与 graphLinkColor 的取值域（--nt-graph-link-*）一一对应
  &__chip-dot--explicit {
    background: var(--nt-graph-link-explicit);
    color: var(--nt-graph-link-explicit);
  }

  &__chip-dot--entity {
    background: var(--nt-graph-link-entity);
    color: var(--nt-graph-link-entity);
  }

  &__chip-dot--semantic {
    background: var(--nt-graph-link-semantic);
    color: var(--nt-graph-link-semantic);
  }

  &__chip-dot--unknown {
    background: var(--nt-graph-link-unknown);
    color: var(--nt-graph-link-unknown);
  }
}
</style>
