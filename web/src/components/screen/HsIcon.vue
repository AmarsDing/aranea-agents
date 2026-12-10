<template>
  <svg
    class="hs-svg-ic"
    :class="{ 'hs-svg-ic--spin': spin }"
    :width="size"
    :height="size"
    viewBox="0 0 20 20"
    fill="none"
    aria-hidden="true"
  >
    <!-- 刷新 -->
    <template v-if="name === 'refresh'">
      <path
        d="M16.2 10a6.2 6.2 0 1 1-1.7-4.3M16.4 3.6v2.7h-2.7"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </template>

    <!-- 模型消耗：分段圆环 -->
    <template v-else-if="name === 'donut_large'">
      <path
        d="M10 3.2a6.8 6.8 0 1 0 6.8 6.8"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linecap="round"
      />
      <path
        d="M13.1 3.9A6.8 6.8 0 0 1 16.1 6.9"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linecap="round"
      />
      <circle cx="10" cy="10" r="2.5" stroke="currentColor" stroke-width="1.55" />
    </template>

    <!-- 工具消耗：精密扳手 -->
    <template v-else-if="name === 'handyman'">
      <path
        d="M12.3 4.1a3.6 3.6 0 0 0-3.2 5.2l-4.7 4.7a1.5 1.5 0 0 0 2.1 2.1l4.7-4.7a3.6 3.6 0 0 0 5.2-3.2l-2.2 2.2-1.9-.4-.4-1.9 2.2-2.2a3.6 3.6 0 0 0-1.8-1.8Z"
        stroke="currentColor"
        stroke-width="1.6"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </template>

    <!-- 积分与额度：双层圆币 -->
    <template v-else-if="name === 'coins'">
      <circle cx="8.2" cy="8.2" r="4.6" stroke="currentColor" stroke-width="1.65" />
      <path
        d="M13.6 7.4a4.6 4.6 0 0 1-6.2 6.2"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linecap="round"
      />
      <path d="M8.2 6.5v3.4M6.9 8.2h2.6" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
    </template>

    <!-- 费用与调用趋势：平滑折线 -->
    <template v-else-if="name === 'trend'">
      <path
        d="M3.2 14.2l4.1-4.1 3 2.8 6.5-6.7M13.2 6.2h3.6v3.6"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </template>

    <!-- 执行任务量：圆角核验板 -->
    <template v-else-if="name === 'task_done'">
      <rect x="3.5" y="3.5" width="13" height="13" rx="3.2" stroke="currentColor" stroke-width="1.65" />
      <path
        d="M7.1 10.2l2 2 3.9-4.1"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </template>

    <!-- 编辑 / 登记 -->
    <template v-else-if="name === 'edit'">
      <path
        d="M12.9 4.1a1.6 1.6 0 0 1 2.3 2.3l-7.5 7.5-3.2.8.8-3.2 7.6-7.4Z"
        stroke="currentColor"
        stroke-width="1.6"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </template>

    <!-- 新增登记 -->
    <template v-else-if="name === 'plus'">
      <path d="M10 5.2v9.6M5.2 10h9.6" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" />
    </template>

    <!-- 右箭头 -->
    <template v-else-if="name === 'chevron_right'">
      <path
        d="M7.8 5.4L12.4 10l-4.6 4.6"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </template>

    <!-- 自动同步闪电 -->
    <template v-else-if="name === 'bolt'">
      <path
        d="M10.8 3.4L5.6 10.4h4.1l-.5 6.2 5.2-7h-4.1l.5-6.2Z"
        stroke="currentColor"
        stroke-width="1.55"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </template>

    <!-- 预算卡包 -->
    <template v-else-if="name === 'wallet'">
      <rect x="3.2" y="4.8" width="13.6" height="10.4" rx="2.4" stroke="currentColor" stroke-width="1.6" />
      <path
        d="M12.6 10h4.2M3.6 7.8h12.8"
        stroke="currentColor"
        stroke-width="1.5"
        stroke-linecap="round"
      />
    </template>
  </svg>
</template>

<script setup lang="ts">
export type HsIconName =
  | 'refresh'
  | 'donut_large'
  | 'handyman'
  | 'coins'
  | 'trend'
  | 'task_done'
  | 'edit'
  | 'plus'
  | 'chevron_right'
  | 'bolt'
  | 'wallet';

withDefaults(
  defineProps<{
    name: HsIconName;
    size?: number;
    spin?: boolean;
  }>(),
  {
    size: 16,
    spin: false,
  },
);
</script>
