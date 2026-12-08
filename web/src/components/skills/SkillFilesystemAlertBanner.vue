<template>
  <div
    v-if="visible"
    class="cap-note skill-fs-note"
    :class="noteClass"
    :role="isCritical ? 'alert' : 'note'"
    aria-live="polite"
  >
    <q-icon :name="icon" size="16px" aria-hidden="true" />
    <span class="cap-note__body">{{ message }}</span>
    <div class="skill-fs-note__actions">
      <q-btn
        v-if="health && health.missing_count > 0"
        flat
        dense
        round
        size="sm"
        :color="missingActive ? 'primary' : undefined"
        :icon="missingActive ? 'filter_list_off' : 'folder_off'"
        :aria-label="missingActive ? '查看全部技能' : '仅看磁盘缺失技能'"
        :disable="batchPublishing"
        @click="emit('filter-missing')"
      >
        <q-tooltip>{{ missingActive ? '查看全部技能' : '仅看磁盘缺失技能' }}</q-tooltip>
      </q-btn>
      <q-btn
        v-if="health && health.pending_filesystem_count > 0"
        flat
        dense
        round
        size="sm"
        :color="pendingActive ? 'primary' : undefined"
        :icon="pendingActive ? 'filter_list_off' : 'filter_list'"
        :aria-label="pendingActive ? '查看全部技能' : '仅看待发布技能'"
        :disable="batchPublishing"
        @click="emit('filter-pending')"
      >
        <q-tooltip>{{ pendingActive ? '查看全部技能' : '仅看待发布技能' }}</q-tooltip>
      </q-btn>
      <q-btn
        v-if="health && health.pending_filesystem_count > 0"
        unelevated
        dense
        :round="!batchPublishing"
        no-caps
        size="sm"
        color="primary"
        icon="rocket_launch"
        :label="batchPublishing ? batchPublishLabel : undefined"
        aria-label="批量发布全部待发布技能"
        :loading="batchPublishing"
        @click="emit('batch-publish')"
      >
        <q-tooltip>{{ batchPublishing ? batchPublishLabel : '批量发布全部待发布磁盘技能' }}</q-tooltip>
      </q-btn>
      <q-btn
        v-if="!isCritical && !batchPublishing"
        flat
        dense
        round
        size="sm"
        icon="close"
        aria-label="暂时收起提示"
        @click="dismissed = true"
      >
        <q-tooltip>暂时收起提示</q-tooltip>
      </q-btn>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import type { SkillFilesystemHealth } from '../../features/skills/types';

const props = defineProps<{
  health: SkillFilesystemHealth | null;
  pendingActive?: boolean;
  missingActive?: boolean;
  batchPublishing?: boolean;
  batchProgress?: { done: number; total: number };
}>();

const emit = defineEmits<{
  'filter-pending': [];
  'filter-missing': [];
  'batch-publish': [];
}>();

const dismissed = ref(false);

const isCritical = computed(() => {
  const h = props.health;
  if (!h) return false;
  return !h.root_accessible || h.missing_count > 0;
});

// 一旦出现真实异常（根目录不可访问或缺失），强制恢复显示。
watch(isCritical, (crit) => {
  if (crit) dismissed.value = false;
});

const visible = computed(() => {
  const h = props.health;
  if (!h) return false;
  if (props.batchPublishing) return true;
  if (isCritical.value) return true;
  return h.pending_filesystem_count > 0 && !dismissed.value;
});

const noteClass = computed(() => {
  if (!props.health?.root_accessible) return 'cap-note--alert';
  if ((props.health?.missing_count ?? 0) > 0) return '';
  return 'cap-note--info';
});

const icon = computed(() => {
  if (!props.health?.root_accessible) return 'error_outline';
  if ((props.health?.missing_count ?? 0) > 0) return 'warning_amber';
  return 'folder_open';
});

const batchPublishLabel = computed(() => {
  if (!props.batchPublishing) return '批量发布';
  const total = props.batchProgress?.total ?? 0;
  const done = props.batchProgress?.done ?? 0;
  return total > 0 ? `发布中 ${done}/${total}` : '发布中…';
});

const message = computed(() => {
  if (props.batchPublishing) {
    const total = props.batchProgress?.total ?? 0;
    const done = props.batchProgress?.done ?? 0;
    return total > 0 ? `正在批量发布磁盘导入技能（${done} / ${total}）…` : '正在准备批量发布磁盘导入技能…';
  }
  const h = props.health;
  if (!h) return '';
  const parts: string[] = [];
  if (!h.root_accessible) {
    parts.push('技能根目录不可访问，请检查系统设置中的工作目录。');
  }
  if (h.missing_count > 0) {
    parts.push(`${h.missing_count} 个技能磁盘目录缺失`);
  }
  if (h.pending_filesystem_count > 0) {
    parts.push(`${h.pending_filesystem_count} 个磁盘导入技能待发布`);
  }
  return parts.join('；');
});
</script>
