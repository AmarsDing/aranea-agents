<template>
  <AppRegistryTable
    table-class="tools-data-table"
    row-key="id"
    :rows="rows"
    :columns="columns"
    :loading="loading"
    :pagination="tablePagination"
    :selected="selected"
    selection="multiple"
    :total="total"
    hide-pagination
    @update:selected="$emit('update:selected', $event)"
  >
    <!-- 卡片视图：构件卡。整卡点开检视抽屉；开关直接启停；风险、编辑、删除收在「更多」里 -->
    <template #item="props">
      <CapCard
        :icon="toolIcon(props.row)"
        :code="props.row.key"
        :title="props.row.display_name || props.row.key"
        :description="props.row.description"
        :status="toolStatus(props.row, t)"
        :facts="toolFacts(props.row, t)"
        :tags="toolTags(props.row, t)"
        :selected="props.row.id === activeId"
        :checked="props.selected"
        @open="$emit('viewDetail', props.row)"
        @update:checked="props.selected = $event"
      >
        <template #switch>
          <q-toggle
            dense
            color="primary"
            :model-value="props.row.enabled"
            :disable="busyId === props.row.id"
            :aria-label="props.row.enabled ? t('cap.common.batchDisable') : t('cap.common.batchEnable')"
            @update:model-value="$emit('toggleEnabled', props.row, Boolean($event))"
          />
        </template>
        <template #relation>{{ toolRelation(props.row, t) }}</template>
        <template #actions>
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            color="primary"
            icon="play_arrow"
            :label="t('cap.tools.tryRun')"
            @click="$emit('viewDetail', props.row)"
          />
          <q-btn flat dense round size="sm" icon="more_horiz" :aria-label="t('cap.common.more')">
            <q-menu anchor="bottom right" self="top right">
              <q-list dense class="cap-menu">
                <q-item v-close-popup clickable @click="$emit('edit', props.row)">
                  <q-item-section avatar><q-icon name="edit" size="18px" /></q-item-section>
                  <q-item-section>{{ t('cap.common.edit') }}</q-item-section>
                </q-item>
                <q-item v-close-popup clickable @click="$emit('viewAgents', props.row)">
                  <q-item-section avatar><q-icon name="groups" size="18px" /></q-item-section>
                  <q-item-section>{{ t('cap.tools.viewAgents') }}</q-item-section>
                </q-item>
                <q-item clickable :to="{ name: 'tool-runs', query: { tool_key: props.row.key } }">
                  <q-item-section avatar><q-icon name="history" size="18px" /></q-item-section>
                  <q-item-section>{{ t('cap.common.runs') }}</q-item-section>
                </q-item>
                <q-separator />
                <q-item-label header class="cap-menu__header">{{ t('cap.tools.setRisk') }}</q-item-label>
                <q-item
                  v-for="opt in riskLevelOptions()"
                  :key="opt.value"
                  v-close-popup
                  clickable
                  :active="opt.value === props.row.risk_level"
                  @click="opt.value !== props.row.risk_level && $emit('updateRisk', props.row, opt.value)"
                >
                  <q-item-section avatar>
                    <i class="cap-dot" :class="`cap-dot--${riskTone(opt.value)}`" aria-hidden="true" />
                  </q-item-section>
                  <q-item-section>{{ opt.label }}</q-item-section>
                </q-item>
                <q-separator />
                <q-item
                  v-close-popup
                  clickable
                  class="text-negative"
                  :disable="props.row.readonly"
                  @click="$emit('remove', props.row)"
                >
                  <q-item-section avatar><q-icon name="delete" size="18px" /></q-item-section>
                  <q-item-section>
                    {{ props.row.readonly ? $t('toolsPage.table.readonlyNoRemove') : t('cap.common.remove') }}
                  </q-item-section>
                </q-item>
              </q-list>
            </q-menu>
          </q-btn>
        </template>
      </CapCard>
    </template>

    <template #body-cell-name="props">
      <q-td :props="props">
        <div class="app-registry-cell-primary">{{ props.row.display_name }}</div>
        <div class="app-registry-cell-sub app-registry-muted-caption">{{ props.row.key }}</div>
      </q-td>
    </template>

    <template #body-cell-category="props">
      <q-td :props="props">
        <q-chip dense color="primary" text-color="white">{{ props.row.category || 'custom' }}</q-chip>
        <q-chip dense outline class="q-ml-xs app-registry-source-chip">{{ props.row.source || 'external' }}</q-chip>
      </q-td>
    </template>

    <template #body-cell-risk="props">
      <q-td :props="props">
        <div class="row items-center no-wrap">
          <q-icon name="circle" size="8px" :color="riskQuasarColor(props.row.risk_level)" class="q-mr-xs" />
          <q-select
            dense
            outlined
            emit-value
            map-options
            :model-value="props.row.risk_level"
            :options="riskLevelOptions()"
            class="tool-risk-inline-select"
            :loading="busyId === props.row.id"
            @update:model-value="$emit('updateRisk', props.row, String($event ?? 'low'))"
          >
            <template #option="scope">
              <q-item v-bind="scope.itemProps">
                <q-item-section avatar class="tool-risk-option-dot">
                  <q-icon name="circle" size="8px" :color="riskQuasarColor(scope.opt.value)" />
                </q-item-section>
                <q-item-section>{{ scope.opt.label }}</q-item-section>
              </q-item>
            </template>
          </q-select>
        </div>
        <q-badge v-if="props.row.requires_confirmation" rounded color="warning" class="q-ml-xs">
          {{ policyChip.requires_confirmation.label }}
          <q-tooltip>{{ policyChip.requires_confirmation.tooltip }}</q-tooltip>
        </q-badge>
      </q-td>
    </template>

    <template #body-cell-runtime="props">
      <q-td :props="props">
        <AppStatusChip :status="props.row.runtime_status" />
        <div class="text-caption app-registry-muted-caption q-mt-xs">{{ runtimeKindHint(props.row) }}</div>
      </q-td>
    </template>

    <template #body-cell-enabled="props">
      <q-td :props="props">
        <q-toggle
          dense
          color="primary"
          :model-value="props.row.enabled"
          :disable="busyId === props.row.id"
          @update:model-value="$emit('toggleEnabled', props.row, Boolean($event))"
        />
      </q-td>
    </template>

    <template #body-cell-overrides="props">
      <q-td :props="props">
        <q-badge
          rounded
          :color="props.row.agent_override_count > 0 ? 'primary' : 'grey'"
          :outline="props.row.agent_override_count <= 0"
        >
          {{ props.row.agent_override_count }}
        </q-badge>
        <q-tooltip>{{ $t('toolsPage.table.overridesTip') }}</q-tooltip>
      </q-td>
    </template>

    <template #body-cell-stats="props">
      <q-td :props="props">
        <div class="text-weight-medium">{{ $t('toolsPage.table.invokeTimes', { count: props.row.invoke_count }) }}</div>
        <div class="text-caption app-registry-muted-caption">24h {{ props.row.invoke_count_24h }}</div>
      </q-td>
    </template>

    <template #body-cell-success_rate="props">
      <q-td :props="props">
        <div class="text-weight-medium" :class="`text-${toolSuccessRateColor(props.row)}`">
          {{ formatToolSuccessRate(props.row) }}
        </div>
        <div class="text-caption app-registry-muted-caption">
          {{
            $t('toolsPage.table.successFailLine', {
              success: props.row.success_count,
              failure: props.row.failure_count + props.row.blocked_count,
            })
          }}
        </div>
        <div
          v-if="props.row.invoke_count > 0"
          class="text-caption"
          :class="`text-${toolArgsFirstPassRateColor(props.row)}`"
        >
          {{ $t('toolsPage.argsQuality.firstPassShort', { rate: formatToolArgsFirstPassRate(props.row) }) }}
          <q-tooltip>
            {{
              $t('toolsPage.argsQuality.firstPassTip', {
                repaired: props.row.repaired_count,
                invalid: props.row.invalid_count,
                invoke: props.row.invoke_count,
              })
            }}
          </q-tooltip>
        </div>
      </q-td>
    </template>

    <template #body-cell-duration="props">
      <q-td :props="props">
        <div>avg {{ formatInvocationDuration(props.row.avg_duration_ms ?? undefined) }}</div>
        <div class="text-caption app-registry-muted-caption">
          P95 {{ formatInvocationDuration(props.row.p95_duration_ms) }}
        </div>
      </q-td>
    </template>

    <template #body-cell-last="props">
      <q-td :props="props">
        <template v-if="props.row.last_invoked_at">
          <div class="row items-center no-wrap q-gutter-xs">
            <AppStatusChip :status="props.row.last_status" />
          </div>
          <div class="text-caption app-registry-muted-caption q-mt-xs">
            {{ formatInvocationWhen(props.row.last_invoked_at) }}
          </div>
        </template>
        <span v-else class="app-registry-muted-caption">{{ $t('toolsPage.table.notInvoked') }}</span>
      </q-td>
    </template>

    <template #body-cell-actions="props">
      <q-td :props="props">
        <div class="app-registry-cell-actions">
          <q-btn
            flat
            dense
            round
            class="app-registry-icon-btn"
            color="primary"
            icon="visibility"
            :aria-label="$t('toolsPage.table.view')"
            @click="$emit('viewDetail', props.row)"
          >
            <q-tooltip>{{ $t('toolsPage.table.view') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            class="app-registry-icon-btn"
            color="primary"
            icon="edit"
            :aria-label="$t('toolsPage.table.edit')"
            @click="$emit('edit', props.row)"
          >
            <q-tooltip>{{ $t('toolsPage.table.edit') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            class="app-registry-icon-btn"
            color="negative"
            icon="delete"
            :aria-label="$t('toolsPage.table.remove')"
            :disable="props.row.readonly"
            :loading="busyId === props.row.id"
            @click="$emit('remove', props.row)"
          >
            <q-tooltip>{{
              props.row.readonly ? $t('toolsPage.table.readonlyNoRemove') : $t('toolsPage.table.remove')
            }}</q-tooltip>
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
import AppStatusChip from '../common/AppStatusChip.vue';
import CapCard from '../capability/CapCard.vue';
import { riskTone } from '../capability/capTypes';
import { toolFacts, toolIcon, toolRelation, toolStatus, toolTags } from './toolCapCard';
import type { Tool } from '../../features/tools/types';
import { toolPolicyChipCopy } from '../../features/tools/toolEditorCopy';
import {
  toolTableColumns,
  formatInvocationDuration,
  formatInvocationWhen,
  formatToolSuccessRate,
  formatToolArgsFirstPassRate,
  riskLevelOptions,
  riskQuasarColor,
  runtimeKindHint,
  toolSuccessRateColor,
  toolArgsFirstPassRateColor,
} from './toolUi';

defineProps<{
  rows: Tool[];
  loading: boolean;
  busyId: string;
  selected?: Tool[];
  /** 检视抽屉里正在看的工具，卡片高亮 */
  activeId?: string;
  /** 服务端总条数（视图条上的计数） */
  total?: number;
}>();

const { t } = useI18n();

defineEmits<{
  toggleEnabled: [tool: Tool, value: boolean];
  updateRisk: [tool: Tool, value: string];
  viewDetail: [tool: Tool];
  viewAgents: [tool: Tool];
  edit: [tool: Tool];
  remove: [tool: Tool];
  'update:selected': [value: Tool[]];
}>();

const tablePagination = { rowsPerPage: 0 };
const columns = computed(() => toolTableColumns());
const policyChip = computed(() => toolPolicyChipCopy());
</script>

<style scoped>
/* 风险下拉选项的色点列：压缩 Quasar avatar 默认 56px 最小宽度 */
.tool-risk-option-dot {
  min-width: 16px;
  padding-right: var(--nt-space-1);
}
</style>
