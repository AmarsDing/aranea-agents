<template>
  <!--
    延期与风险项目集中处置弹框（严格遵循 AGENTS.md §6 #19）：
      批量延期/风险清单绝不在页面顶部平铺大横幅，统一收敛为工具栏紧凑告警按钮，点击弹框逐条顺延/恢复/催办。
  -->
  <AppDialog
    :model-value="open"
    position="standard"
    size="md"
    icon="warning_amber"
    :title="t('projects.riskDialog.title', { n: items.length })"
    @update:model-value="!$event && emit('close')"
  >
    <p v-if="items.length === 0" class="today-empty">{{ t('projects.riskDialog.empty') }}</p>
    <ul v-else class="proj-risk-list">
      <li v-for="proj in items" :key="proj.id" class="proj-risk-row">
        <div class="proj-risk-row__main">
          <div class="proj-risk-row__top">
            <span class="proj-health-pill" :class="`proj-health-pill--${proj.effective_health}`">
              {{
                proj.effective_health === 'delayed' && proj.overdue_days > 0
                  ? t('projects.overdueBadge', { n: proj.overdue_days })
                  : t(`projects.health.${proj.effective_health}`)
              }}
            </span>
            <strong class="proj-risk-row__name">{{ proj.name }}</strong>
            <span class="today-tag">{{ t(`projects.stage.${proj.stage}`) }}</span>
          </div>
          <p v-if="proj.risk_note" class="proj-risk-row__note">{{ proj.risk_note }}</p>
          <span class="proj-risk-row__meta today-mono">
            {{ proj.company_name || t('projects.form.companyDirect') }} · {{ t('projects.detail.targetDate') }}
            {{ formatShortDate(proj.target_date) }} · {{ proj.effective_progress_pct }}%
          </span>
        </div>
        <div class="proj-risk-row__acts">
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            icon="update"
            :label="t('projects.actions.extend7d')"
            @click="emit('extend7d', proj)"
          />
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            icon="visibility"
            :label="t('workbenchCtx.openDetail')"
            @click="onInspect(proj)"
          />
        </div>
      </li>
    </ul>
    <template #actions>
      <q-btn flat dense no-caps :label="t('ops.common.close')" @click="emit('close')" />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n';
import AppDialog from '../../../components/common/AppDialog.vue';
import type { OfficeProjectRow } from '../../office/types';
import { formatShortDate } from '../model';

defineProps<{
  open: boolean;
  items: OfficeProjectRow[];
}>();

const emit = defineEmits<{
  close: [];
  inspect: [project: OfficeProjectRow];
  extend7d: [project: OfficeProjectRow];
}>();

const { t } = useI18n();

function onInspect(proj: OfficeProjectRow) {
  emit('close');
  emit('inspect', proj);
}
</script>
