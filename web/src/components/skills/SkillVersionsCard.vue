<template>
  <section class="cap-section skill-versions-panel" aria-label="版本历史">
    <div class="skill-versions-panel__head">
      <div class="skill-versions-panel__title-row">
        <h2 class="cap-section__title">版本历史</h2>
        <span class="skill-versions-panel__count cap-mono">{{ versions.length }}</span>
      </div>
      <q-btn
        flat
        dense
        round
        size="sm"
        icon="refresh"
        aria-label="刷新版本历史"
        :loading="loading"
        @click="$emit('refresh')"
      >
        <q-tooltip>刷新</q-tooltip>
      </q-btn>
    </div>

    <div v-if="error" class="cap-note cap-note--alert" role="alert">
      <q-icon name="error_outline" size="16px" aria-hidden="true" />
      <span class="cap-note__body">{{ error }}</span>
    </div>
    <div v-else-if="loading && versions.length === 0" class="skill-versions-panel__empty">加载中…</div>
    <div v-else-if="versions.length === 0" class="skill-versions-panel__empty">暂无版本记录</div>

    <ul v-else class="skill-versions-panel__list" role="list">
      <li v-for="v in versions" :key="v.id" class="skill-versions-panel__item">
        <div class="skill-versions-panel__main">
          <div class="skill-versions-panel__top">
            <span class="skill-versions-panel__ver cap-mono">v{{ v.version || v.id }}</span>
            <span class="cap-tag" :class="validationToneClass(v.validation_status)">
              {{ validationLabel(v.validation_status) }}
            </span>
          </div>
          <div class="skill-versions-panel__time cap-mono">
            {{ formatDate(v.published_at || v.created_at) }}
          </div>
        </div>
        <q-btn
          flat
          dense
          round
          size="sm"
          color="primary"
          icon="restore"
          aria-label="回滚到此版本"
          :disable="!canRollback || rollingId === v.id"
          :loading="rollingId === v.id"
          @click="$emit('rollback', v)"
        >
          <q-tooltip>回滚到此版本（新建版本并保留历史）</q-tooltip>
        </q-btn>
      </li>
    </ul>
  </section>
</template>

<script setup lang="ts">
import type { SkillVersionDetail } from '../../features/skills/types';

defineProps<{
  versions: SkillVersionDetail[];
  loading?: boolean;
  error?: string;
  canRollback?: boolean;
  rollingId?: string;
}>();

defineEmits<{
  refresh: [];
  rollback: [version: SkillVersionDetail];
}>();

function validationLabel(status?: string): string {
  if (status === 'pass') return '校验通过';
  if (status === 'warn') return '有告警';
  if (status === 'block') return '已拦截';
  return status || '未校验';
}

function validationToneClass(status?: string): string {
  if (status === 'pass') return 'cap-tag--ok';
  if (status === 'warn') return 'cap-tag--watch';
  if (status === 'block') return 'cap-tag--alert';
  return '';
}

function formatDate(value?: string) {
  if (!value) return '—';
  return new Date(value).toLocaleString();
}
</script>
