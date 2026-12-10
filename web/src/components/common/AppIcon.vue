<template>
  <svg
    class="ui-svg-ic"
    :class="{ 'ui-svg-ic--spin': spin }"
    :width="size"
    :height="size"
    viewBox="0 0 20 20"
    fill="none"
    aria-hidden="true"
  >
    <!-- 全域 / 看板网格 -->
    <template v-if="name === 'space_dashboard'">
      <rect x="3" y="3" width="6" height="7.5" rx="1.6" stroke="currentColor" stroke-width="1.65" />
      <rect x="11" y="3" width="6" height="4.5" rx="1.6" stroke="currentColor" stroke-width="1.65" />
      <rect x="11" y="9.5" width="6" height="7.5" rx="1.6" stroke="currentColor" stroke-width="1.65" />
      <rect x="3" y="12.5" width="6" height="4.5" rx="1.6" stroke="currentColor" stroke-width="1.65" />
    </template>

    <!-- 老板视角 / 经营与预算 -->
    <template v-else-if="name === 'account_balance'">
      <path
        d="M3.2 7.4L10 3.2l6.8 4.2M4.5 16.5h11M5.6 7.8v6.2M10 7.8v6.2M14.4 7.8v6.2"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </template>

    <!-- 管理者视角 / 组织团队 -->
    <template v-else-if="name === 'groups'">
      <circle cx="7.5" cy="7" r="2.5" stroke="currentColor" stroke-width="1.65" />
      <path
        d="M3.2 15.8c0-2.3 1.9-4.1 4.3-4.1s4.3 1.8 4.3 4.1"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linecap="round"
      />
      <circle cx="13.6" cy="7.6" r="2" stroke="currentColor" stroke-width="1.6" />
      <path
        d="M13.2 12c2 .2 3.6 1.7 3.6 3.8"
        stroke="currentColor"
        stroke-width="1.6"
        stroke-linecap="round"
      />
    </template>

    <!-- 我的事项 / 个人待办 -->
    <template v-else-if="name === 'assignment_ind'">
      <rect x="3.8" y="3.5" width="12.4" height="13.5" rx="2.2" stroke="currentColor" stroke-width="1.65" />
      <path
        d="M7.2 8.2h5.6M7.2 11.5h5.6M7.2 14.4h3.4"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linecap="round"
      />
    </template>

    <!-- 项目排期 / 甘特时间线 -->
    <template v-else-if="name === 'view_timeline'">
      <rect x="3" y="3.5" width="14" height="13" rx="2.2" stroke="currentColor" stroke-width="1.65" />
      <path
        d="M6.2 7.5h4.2M9.6 10.2h4.2M6.8 12.9h5.2"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linecap="round"
      />
    </template>

    <!-- 占比 / 健康度圆环 -->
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

    <!-- 趋势折线 -->
    <template v-else-if="name === 'trending_up' || name === 'trend'">
      <path
        d="M3.2 14l4.1-4.1 3.1 2.9 6.4-6.6M13 6.2h3.8V10"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </template>

    <!-- AI 智能 / 星芒 -->
    <template v-else-if="name === 'auto_awesome'">
      <path
        d="M9.5 3.2l1.4 4.1 4.1 1.4-4.1 1.4-1.4 4.1-1.4-4.1L4 8.7l4.1-1.4 1.4-4.1z"
        stroke="currentColor"
        stroke-width="1.6"
        stroke-linejoin="round"
      />
      <path
        d="M15.2 12.6l.6 1.7 1.7.6-1.7.6-.6 1.7-.6-1.7-1.7-.6 1.7-.6.6-1.7z"
        stroke="currentColor"
        stroke-width="1.45"
        stroke-linejoin="round"
      />
    </template>

    <!-- 风险告警（八角感叹号） -->
    <template v-else-if="name === 'warning_amber'">
      <path
        d="M7.3 3.2h5.4l3.8 3.8v5.4l-3.8 3.8H7.3l-3.8-3.8V7l3.8-3.8z"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linejoin="round"
      />
      <path d="M10 6.8v3.8" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" />
      <circle cx="10" cy="13.4" r="0.85" fill="currentColor" />
    </template>

    <!-- 项目文件夹 -->
    <template v-else-if="name === 'folder_open'">
      <path
        d="M3.2 6.2a1.8 1.8 0 0 1 1.8-1.8h3.2l1.6 1.7H15a1.8 1.8 0 0 1 1.8 1.8v6.5a1.8 1.8 0 0 1-1.8 1.8H5a1.8 1.8 0 0 1-1.8-1.8V6.2z"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linejoin="round"
      />
    </template>

    <!-- 下达交办 / 发送 -->
    <template v-else-if="name === 'send'">
      <path
        d="M16.6 3.4L9.2 10.8M16.6 3.4l-4.5 13.2-2.9-5.8-5.8-2.9 13.2-4.5z"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </template>

    <!-- 刷新 -->
    <template v-else-if="name === 'refresh'">
      <path
        d="M16.2 10a6.2 6.2 0 1 1-1.7-4.3M16.4 3.6v2.8h-2.8"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </template>

    <!-- 外部打开 -->
    <template v-else-if="name === 'open_in_new'">
      <path
        d="M11.6 3.8h4.6v4.6M16 4L9.4 10.6M14.6 11.4v3.2a1.6 1.6 0 0 1-1.6 1.6H5.4a1.6 1.6 0 0 1-1.6-1.6V7a1.6 1.6 0 0 1 1.6-1.6h3.2"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </template>

    <!-- 调节 / 视图切换 -->
    <template v-else-if="name === 'tune'">
      <path
        d="M3.5 6.5h13M3.5 13.5h13"
        stroke="currentColor"
        stroke-width="1.65"
        stroke-linecap="round"
      />
      <circle cx="7.5" cy="6.5" r="2" fill="var(--nt-shell)" stroke="currentColor" stroke-width="1.65" />
      <circle cx="12.8" cy="13.5" r="2" fill="var(--nt-shell)" stroke="currentColor" stroke-width="1.65" />
    </template>

    <!-- 雷达巡视 -->
    <template v-else-if="name === 'radar'">
      <circle cx="10" cy="10" r="6.5" stroke="currentColor" stroke-width="1.55" />
      <circle cx="10" cy="10" r="3" stroke="currentColor" stroke-width="1.5" />
      <path d="M10 10l4.5-4.5" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" />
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

    <!-- 新增 -->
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

    <!-- 兜底圆环 -->
    <template v-else>
      <circle cx="10" cy="10" r="6" stroke="currentColor" stroke-width="1.65" />
    </template>
  </svg>
</template>

<script setup lang="ts">
withDefaults(
  defineProps<{
    name: string;
    size?: number | string;
    spin?: boolean;
  }>(),
  {
    size: 16,
    spin: false,
  },
);
</script>
