<template>
  <!-- 功能说明：18px 感叹号，悬停或键盘聚焦时弹出说明（AGENTS.md §6 第 20 条）。样式见 _ui-controls 的 .app-hint-btn -->
  <button type="button" class="app-hint-btn" :aria-label="label || text">
    <q-icon name="error_outline" size="15px" aria-hidden="true" />
    <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">{{ text }}</q-tooltip>
  </button>
</template>

<script setup lang="ts">
defineProps<{
  /** 悬停时显示的说明 */
  text: string;
  /** 读屏用的名字；不给就读说明本身 */
  label?: string;
}>();
</script>
