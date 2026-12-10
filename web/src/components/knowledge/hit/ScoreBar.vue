<template>
  <span class="kbv-score" :class="`kbv-score--${tone}`">
    <span class="kbv-score__bar" aria-hidden="true"><i :style="{ width: `${pct}%` }" /></span>
    <span class="kbv-num kbv-score__v">{{ text }}</span>
  </span>
</template>

<script setup lang="ts">
// 检索分数：一条横条 + 数字。横条按 0–1 画，超出的截到两端；数字照原值显示。
import { computed } from 'vue';

const props = defineProps<{
  value: number;
  /** dense 向量 / sparse 词法 / final 最终 */
  tone: 'dense' | 'sparse' | 'final';
}>();

const v = computed(() => Number(props.value) || 0);
const pct = computed(() => Math.round(Math.max(0, Math.min(1, v.value)) * 100));
// 融合分很小（百分位级），多给一位小数才看得出差别。
const text = computed(() => (v.value !== 0 && Math.abs(v.value) < 0.1 ? v.value.toFixed(4) : v.value.toFixed(3)));
</script>
