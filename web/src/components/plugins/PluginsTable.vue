<template>
  <AppRegistryTable
    :shell="shell"
    table-class="plugins-table"
    :rows="rows"
    :columns="tableColumns"
    row-key="id"
    :loading="loading"
    hide-pagination
    :pagination="{ rowsPerPage: 0 }"
    column-persist-key="plugins-table"
  >
    <!-- 卡片视图：构件卡。整卡打开详情（作用域、执行顺序、配置摘要、运行记录）；主操作是改配置 -->
    <template #item="props">
      <CapCard
        :icon="pluginIcon(props.row)"
        :code="props.row.key"
        :title="props.row.name"
        :description="props.row.description"
        :status="pluginStatus(props.row, t)"
        :facts="pluginFacts(props.row, t)"
        :tags="pluginTags(props.row, t)"
        :selected="Boolean(activeId && activeId === props.row.id)"
        @open="props.row.permissions?.can_view && $emit('viewDetail', props.row)"
      >
        <template #switch>
          <q-toggle
            dense
            color="primary"
            :model-value="props.row.enabled"
            :disable="!props.row.permissions?.can_toggle || togglingId === props.row.id"
            :aria-label="props.row.enabled ? t('cap.common.batchDisable') : t('cap.common.batchEnable')"
            @update:model-value="$emit('toggleEnabled', props.row, Boolean($event))"
          />
        </template>

        <!-- 与平台内置机制有重叠的插件：收敛为标题右侧紧凑 ⓘ 图标，悬停/聚焦显示说明，不再占卡片版面 -->
        <template v-if="overlapText(props.row.key)" #title-after>
          <button
            type="button"
            class="plugin-card__hint-btn"
            :aria-label="`${t('cap.plugins.overlapHintTitle')}：${overlapText(props.row.key)}`"
          >
            <q-icon name="info_outline" size="15px" aria-hidden="true" />
            <q-tooltip class="plugin-hint-tooltip" anchor="top middle" self="bottom middle" :offset="[0, 8]">
              <div class="plugin-hint-tooltip__title">{{ t('cap.plugins.overlapHintTitle') }}</div>
              <div class="plugin-hint-tooltip__body">{{ overlapText(props.row.key) }}</div>
            </q-tooltip>
          </button>
        </template>

        <template #relation>{{ pluginScopeText(props.row, t, agentName) }}</template>
        <template #actions>
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            color="primary"
            icon="tune"
            :label="t('cap.plugins.config')"
            :disable="!props.row.permissions?.can_edit_config"
            @click="$emit('editConfig', props.row)"
          />
          <q-btn flat dense round size="sm" icon="more_horiz" :aria-label="t('cap.common.more')">
            <q-menu anchor="bottom right" self="top right">
              <q-list dense class="cap-menu">
                <q-item
                  v-close-popup
                  clickable
                  :disable="!props.row.permissions?.can_view"
                  @click="$emit('viewDetail', props.row)"
                >
                  <q-item-section avatar><q-icon name="info" size="18px" /></q-item-section>
                  <q-item-section>{{ t('cap.plugins.scopeAndOrder') }}</q-item-section>
                </q-item>
                <q-item clickable :disable="!props.row.permissions?.can_view" :to="pluginRunsTo(props.row)">
                  <q-item-section avatar><q-icon name="history" size="18px" /></q-item-section>
                  <q-item-section>{{ t('cap.common.runs') }}</q-item-section>
                </q-item>
              </q-list>
            </q-menu>
          </q-btn>
        </template>
      </CapCard>
    </template>

    <template #body-cell-name="props">
      <q-td :props="props">
        <AppRegistryHoverTip :text="props.row.description" :empty-label="t('pluginsPage.noDescription')">
          <div class="plugins-table__name-hit min-width-0">
            <div class="plugins-table__name-row">
              <span class="app-registry-cell-primary ellipsis">{{ props.row.name }}</span>
              <button
                v-if="overlapText(props.row.key)"
                type="button"
                class="plugin-card__hint-btn"
                :aria-label="`${t('cap.plugins.overlapHintTitle')}：${overlapText(props.row.key)}`"
                @click.stop
              >
                <q-icon name="info_outline" size="14px" aria-hidden="true" />
                <q-tooltip class="plugin-hint-tooltip" anchor="top middle" self="bottom middle" :offset="[0, 8]">
                  <div class="plugin-hint-tooltip__title">{{ t('cap.plugins.overlapHintTitle') }}</div>
                  <div class="plugin-hint-tooltip__body">{{ overlapText(props.row.key) }}</div>
                </q-tooltip>
              </button>
            </div>
            <div class="app-registry-cell-sub cap-mono ellipsis">{{ props.row.key }}</div>
          </div>
        </AppRegistryHoverTip>
      </q-td>
    </template>

    <template #body-cell-category="props">
      <q-td :props="props">
        <div class="app-registry-chip-wrap plugins-table__tag-wrap">
          <span class="plugin-tag plugin-tag--category">{{ pluginCategoryLabel(props.row.category, t) }}</span>
          <span class="plugin-tag" :class="riskTagClass(props.row.risk_level)">{{
            riskText(props.row.risk_level)
          }}</span>
        </div>
      </q-td>
    </template>

    <template #body-cell-callbacks="props">
      <q-td :props="props">
        <AppRegistryHoverTip
          :text="formatCallbacksSummary(props.row.callback_points)"
          :empty-label="t('pluginsPage.noCallbacks')"
        >
          <div v-if="props.row.callback_points?.length" class="app-registry-chip-wrap plugins-table__callback-chips">
            <span
              v-for="point in visibleCallbackPoints(props.row.callback_points)"
              :key="point"
              class="plugin-tag plugin-tag--callback"
            >
              {{ point }}
            </span>
            <span v-if="hiddenCallbackCount(props.row.callback_points)" class="plugin-tag plugin-tag--more">
              +{{ hiddenCallbackCount(props.row.callback_points) }}
            </span>
          </div>
          <span v-else class="text-caption text-grey-7">—</span>
        </AppRegistryHoverTip>
      </q-td>
    </template>

    <template #body-cell-stats="props">
      <q-td :props="props">
        <div class="plugin-stats-cell min-width-0">
          <div class="app-registry-cell-primary cap-mono">
            {{ t('pluginsPage.invokeTimes', { count: props.row.invoke_count }) }}
          </div>
          <div class="plugin-stats-cell__meta">
            <span class="plugin-status-dot" :class="`plugin-status-dot--${lastStatusTone(props.row)}`" />
            <span class="app-registry-cell-sub ellipsis">{{ lastStatusLabel(props.row, t) }}</span>
          </div>
          <div v-if="props.row.error_count || props.row.block_count" class="app-registry-cell-sub cap-mono ellipsis">
            {{ t('pluginsPage.statsBlockError', { block: props.row.block_count, error: props.row.error_count }) }}
          </div>
        </div>
      </q-td>
    </template>

    <template #body-cell-enabled="props">
      <q-td :props="props" class="plugins-table__toggle-cell">
        <q-toggle
          :model-value="props.row.enabled"
          color="primary"
          dense
          :disable="!props.row.permissions?.can_toggle || togglingId === props.row.id"
          @update:model-value="$emit('toggleEnabled', props.row, Boolean($event))"
        />
      </q-td>
    </template>

    <template #body-cell-scope="props">
      <q-td :props="props">
        <span class="plugin-tag plugin-tag--scope ellipsis" :title="scopeTooltip(props.row.scope, t)">
          {{ pluginScopeText(props.row, t, agentName) }}
        </span>
      </q-td>
    </template>

    <template #body-cell-actions="props">
      <q-td :props="props" class="plugins-table__actions-cell">
        <div class="app-registry-cell-actions">
          <q-btn
            v-if="props.row.permissions?.can_view"
            flat
            dense
            round
            class="app-registry-icon-btn"
            color="secondary"
            icon="history"
            :aria-label="t('plugins.actionViewRuns')"
            :to="pluginRunsTo(props.row)"
          >
            <q-tooltip>{{ t('plugins.actionViewRuns') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            class="app-registry-icon-btn"
            color="primary"
            icon="visibility"
            :aria-label="t('plugins.actionViewDetail')"
            :disable="!props.row.permissions?.can_view"
            @click="$emit('viewDetail', props.row)"
          >
            <q-tooltip>{{ t('plugins.actionViewDetail') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            class="app-registry-icon-btn"
            color="primary"
            icon="settings"
            :aria-label="t('plugins.actionEditConfig')"
            :disable="!props.row.permissions?.can_edit_config"
            @click="$emit('editConfig', props.row)"
          >
            <q-tooltip>{{ t('plugins.actionEditConfig') }}</q-tooltip>
          </q-btn>
        </div>
      </q-td>
    </template>
  </AppRegistryTable>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import AppRegistryTable from '../layout/AppRegistryTable.vue';
import AppRegistryHoverTip from '../layout/AppRegistryHoverTip.vue';
import CapCard from '../capability/CapCard.vue';
import type { Plugin } from '../../features/plugins/types';
import {
  pluginCategoryLabel,
  pluginFacts,
  pluginIcon,
  pluginOverlapKey,
  pluginScopeText,
  pluginStatus,
  pluginTags,
} from './pluginCapCard';
import {
  createPluginTableColumns,
  formatCallbacksSummary,
  hiddenCallbackCount,
  lastStatusLabel,
  lastStatusTone,
  pluginRunsTo,
  riskTagClass,
  scopeTooltip,
  visibleCallbackPoints,
} from './pluginUi';

const props = withDefaults(
  defineProps<{
    rows: Plugin[];
    loading: boolean;
    togglingId: string;
    activeId?: string;
    shell?: boolean;
    /** Agent id → 名称，卡片上把作用域写成人能看懂的名字 */
    agentOptions?: Array<{ label: string; value: string }>;
  }>(),
  { activeId: '', shell: false, agentOptions: () => [] },
);

function overlapText(key: string): string {
  const i18nKey = pluginOverlapKey(key);
  return i18nKey ? t(i18nKey) : '';
}

function riskText(level?: string): string {
  const normalized = (level || 'low').toLowerCase();
  return t(`cap.common.risk${normalized.charAt(0).toUpperCase()}${normalized.slice(1)}`);
}

function agentName(id: string): string {
  return props.agentOptions.find((o) => o.value === id)?.label ?? id;
}

defineEmits<{
  toggleEnabled: [row: Plugin, value: boolean];
  viewDetail: [row: Plugin];
  editConfig: [row: Plugin];
}>();

const { t } = useI18n();

const tableColumns = computed(() => createPluginTableColumns(t));
</script>
