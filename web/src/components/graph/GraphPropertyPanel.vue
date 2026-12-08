<template>
  <div
    :class="[
      'graph-property-panel',
      {
        'is-dark': isDark,
        'graph-property-panel--collapsed': collapsed,
      },
      selectedNode ? `graph-property-panel--node-${selectedNode.type}` : null,
    ]"
  >
    <!-- 折叠态：仅显示展开按钮 -->
    <div v-if="collapsed" class="graph-property-panel__collapsed-bar">
      <q-btn flat dense round icon="chevron_left" size="sm" @click="collapsed = false">
        <q-tooltip>{{ t('graphs.propertyExpand') }}</q-tooltip>
      </q-btn>
    </div>

    <template v-else-if="selectedNode">
      <div class="graph-property-panel__header">
        <div class="graph-property-panel__title">{{ t('graphs.propertyTitle') }}</div>
        <div class="row items-center q-gutter-xs">
          <q-btn
            flat
            dense
            no-caps
            color="primary"
            size="sm"
            icon="settings"
            :label="t('graphs.propertyGlobalSettings')"
            @click="$emit('deselect')"
          />
          <q-btn flat dense round icon="chevron_right" size="sm" @click="collapsed = true">
            <q-tooltip>{{ t('graphs.propertyCollapse') }}</q-tooltip>
          </q-btn>
          <q-btn flat dense round icon="close" size="sm" @click="$emit('deselect')" />
        </div>
      </div>
      <q-separator />

      <q-expansion-item
        dense
        expand-separator
        :label="t('graphs.propertyGroupBasic')"
        class="graph-property-panel__group graph-property-panel__group--basic"
        header-class="graph-property-panel__group-header"
      >
        <div class="graph-property-panel__group-body q-gutter-sm">
          <q-input :model-value="selectedNode.id" dense outlined :label="t('graphs.fieldNodeId')" disable />
          <q-select
            :model-value="selectedNode.type"
            dense
            outlined
            emit-value
            map-options
            :label="t('graphs.fieldNodeType')"
            :options="nodeTypeOptions"
            @update:model-value="(v: string) => updateNodeField('type', v as NodeType)"
          />
          <q-input
            :model-value="selectedNode.description"
            dense
            outlined
            autogrow
            type="textarea"
            :label="t('graphs.fieldNodeDesc')"
            @update:model-value="(v: string | number | null) => updateNodeField('description', String(v ?? ''))"
          />
          <GraphVariablePicker
            :model-value="selectedNode.instruction"
            :label="t('graphs.fieldInstruction')"
            :nodes="upstreamNodes"
            :state-fields="stateFields ?? []"
            @update:model-value="(v: string) => updateNodeField('instruction', v)"
          />
          <template v-if="selectedNode.type === 'function' || selectedNode.type === 'router'">
            <q-input
              :model-value="selectedNode.funcRef"
              dense
              outlined
              :label="t('graphs.fieldFuncRefFull')"
              :hint="selectedNode.type === 'function' ? t('graphs.fieldFuncRefHint') : undefined"
              @update:model-value="(v: string | number | null) => updateNodeField('funcRef', String(v ?? ''))"
            />
            <div class="graph-preset-bar">
              <span class="graph-preset-bar__label">{{ t('domains.graphEditor.presetsLabel') }}</span>
              <button
                v-for="preset in FUNC_REF_PRESETS"
                :key="preset"
                type="button"
                class="graph-preset-chip"
                :class="{ 'graph-preset-chip--active': selectedNode.funcRef === preset }"
                data-test="func-ref-preset"
                @click="updateNodeField('funcRef', preset)"
              >
                {{ preset }}
              </button>
            </div>
          </template>
        </div>
      </q-expansion-item>

      <q-expansion-item
        v-if="selectedNode.type === 'router'"
        dense
        expand-separator
        :label="t('graphs.groupConditionalRoute')"
        class="graph-property-panel__group graph-property-panel__group--conditional"
        header-class="graph-property-panel__group-header"
      >
        <div class="graph-property-panel__group-body q-gutter-sm">
          <template v-if="routerConditionalEdges.length > 0">
            <div v-for="(ce, ceIdx) in routerConditionalEdges" :key="ceIdx" class="graph-property-panel__section">
              <div class="graph-property-panel__section-title">
                {{ t('graphs.routeNumberLabel', { n: ceIdx + 1 })
                }}<span v-if="ce.condFuncRef" class="text-grey-7 q-ml-xs">({{ ce.condFuncRef }})</span>
              </div>
              <q-input
                :model-value="ce.condFuncRef"
                dense
                outlined
                :label="t('graphs.fieldCondFuncRef')"
                :hint="t('graphs.fieldCondFuncRefHint')"
                @update:model-value="(v: string | number | null) => updateCondFuncRef(ceIdx, String(v ?? ''))"
              />
              <div class="graph-preset-bar">
                <span class="graph-preset-bar__label">{{ t('domains.graphEditor.presetsLabel') }}</span>
                <button
                  v-for="preset in condFuncPresets"
                  :key="preset"
                  type="button"
                  class="graph-preset-chip"
                  :class="{ 'graph-preset-chip--active': ce.condFuncRef === preset }"
                  data-test="cond-func-preset"
                  @click="updateCondFuncRef(ceIdx, preset)"
                >
                  {{ preset }}
                </button>
              </div>
              <div v-for="(target, label) in ce.pathMap" :key="label" class="row q-col-gutter-xs items-center q-mb-xs">
                <q-input
                  :model-value="label"
                  class="col-5"
                  dense
                  outlined
                  :label="t('graphs.fieldPathMapLabel')"
                  @update:model-value="(v: string | number | null) => updatePathMapLabel(ceIdx, label, String(v ?? ''))"
                />
                <q-select
                  :model-value="target"
                  class="col-5"
                  dense
                  outlined
                  emit-value
                  map-options
                  :label="t('graphs.fieldPathMapTarget')"
                  :options="destinationOptions"
                  @update:model-value="(v: string) => updatePathMapTarget(ceIdx, label, v)"
                />
                <q-btn
                  class="col-2"
                  flat
                  dense
                  round
                  color="negative"
                  icon="delete"
                  size="sm"
                  @click="removePathMapEntry(ceIdx, label)"
                />
              </div>
              <q-btn
                flat
                dense
                color="primary"
                icon="add"
                :label="t('graphs.buttonAddRouteBranch')"
                size="sm"
                @click="addPathMapEntry(ceIdx)"
              />
            </div>
          </template>
          <div v-else class="text-caption text-grey-7">{{ t('graphs.emptyConditionalRoute') }}</div>
          <q-btn
            flat
            dense
            color="primary"
            icon="add"
            :label="t('graphs.buttonAddConditionalRoute')"
            size="sm"
            @click="addConditionalEdge"
          />
        </div>
      </q-expansion-item>

      <q-expansion-item
        v-if="selectedNode.type === 'llm' || selectedNode.type === 'agent' || selectedNode.type === 'tool'"
        dense
        expand-separator
        :label="t('graphs.groupModelAgent')"
        class="graph-property-panel__group graph-property-panel__group--model"
        header-class="graph-property-panel__group-header"
      >
        <div class="graph-property-panel__group-body q-gutter-sm">
          <q-select
            v-if="selectedNode.type === 'llm' || selectedNode.type === 'agent'"
            :model-value="selectedNode.modelName || null"
            dense
            outlined
            clearable
            use-input
            emit-value
            map-options
            new-value-mode="add-unique"
            input-debounce="0"
            :label="t('graphs.fieldModelName')"
            :placeholder="t('domains.graphEditor.modelPlaceholder')"
            :options="filteredModelOptions"
            @filter="onFilterModels"
            @new-value="onNewModelValue"
            @update:model-value="(v: string | null) => updateNodeField('modelName', String(v ?? ''))"
          />
          <q-select
            v-if="selectedNode.type === 'agent'"
            :model-value="selectedNode.agentName || null"
            dense
            outlined
            clearable
            use-input
            emit-value
            map-options
            new-value-mode="add-unique"
            input-debounce="0"
            :label="t('graphs.fieldAgentName')"
            :placeholder="t('domains.graphEditor.agentPlaceholder')"
            :options="filteredAgentOptionsFor(selectedNode.agentName)"
            @filter="onFilterAgents"
            @new-value="onNewAgentValue"
            @update:model-value="(v: string | null) => updateNodeField('agentName', String(v ?? ''))"
          />
          <q-select
            v-if="selectedNode.type === 'tool' || selectedNode.type === 'agent'"
            :model-value="selectedNode.toolNames"
            dense
            outlined
            multiple
            use-chips
            :label="t('graphs.fieldToolNames')"
            :options="availableTools"
            @update:model-value="(v: string[]) => updateNodeField('toolNames', v)"
          />
        </div>
      </q-expansion-item>

      <q-expansion-item
        dense
        expand-separator
        :label="t('graphs.propertyGroupInterrupt')"
        class="graph-property-panel__group graph-property-panel__group--interrupt"
        header-class="graph-property-panel__group-header"
      >
        <div class="graph-property-panel__group-body q-gutter-sm">
          <!-- 中断开关为通用字段（NodeDef.InterruptBefore/After 不限节点类型） -->
          <q-toggle
            :model-value="selectedNode.interruptBefore"
            dense
            :label="t('graphs.fieldInterruptBefore')"
            @update:model-value="(v: boolean) => updateNodeField('interruptBefore', v)"
          />
          <q-toggle
            :model-value="selectedNode.interruptAfter"
            dense
            :label="t('graphs.fieldInterruptAfter')"
            @update:model-value="(v: boolean) => updateNodeField('interruptAfter', v)"
          />
          <!-- 审批指派与超时租约仅 agent/hitl 节点有意义 -->
          <template v-if="selectedNode.type === 'hitl' || selectedNode.type === 'agent'">
            <q-separator class="q-my-xs" />
            <div class="graph-property-panel__section-title">{{ t('graphs.sectionApprovalAssign') }}</div>
            <q-input
              :model-value="selectedNode.requiredRole"
              dense
              outlined
              :label="t('graphs.fieldRequiredRole')"
              @update:model-value="(v: string | number | null) => updateNodeField('requiredRole', String(v ?? ''))"
            />
            <q-select
              :model-value="selectedNode.assignmentMode"
              dense
              outlined
              emit-value
              map-options
              :label="t('graphs.fieldAssignmentMode')"
              :options="assignmentModeOptions"
              @update:model-value="(v: string) => updateNodeField('assignmentMode', v)"
            />
            <q-input
              :model-value="selectedNode.assignmentStrategy"
              dense
              outlined
              :label="t('graphs.fieldAssignmentStrategy')"
              @update:model-value="
                (v: string | number | null) => updateNodeField('assignmentStrategy', String(v ?? ''))
              "
            />
            <q-select
              :model-value="selectedNode.reviewerAgent || null"
              dense
              outlined
              clearable
              use-input
              emit-value
              map-options
              new-value-mode="add-unique"
              input-debounce="0"
              :label="t('graphs.fieldReviewerAgent')"
              :placeholder="t('domains.graphEditor.agentPlaceholder')"
              :options="filteredAgentOptionsFor(selectedNode.reviewerAgent)"
              @filter="onFilterAgents"
              @new-value="onNewAgentValue"
              @update:model-value="(v: string | null) => updateNodeField('reviewerAgent', String(v ?? ''))"
            />
            <q-input
              :model-value="selectedNode.reviewRules"
              dense
              outlined
              autogrow
              type="textarea"
              :label="t('graphs.fieldReviewRules')"
              @update:model-value="(v: string | number | null) => updateNodeField('reviewRules', String(v ?? ''))"
            />
          </template>
          <template v-if="selectedNode.type === 'hitl' || selectedNode.type === 'agent'">
            <q-separator class="q-my-xs" />
            <div class="graph-property-panel__section-title">{{ t('graphs.sectionTimeoutHeartbeat') }}</div>
            <q-input
              :model-value="selectedNode.timeoutSeconds"
              dense
              outlined
              type="number"
              :label="t('graphs.fieldTimeoutSeconds')"
              min="0"
              @update:model-value="(v: string | number | null) => updateNodeField('timeoutSeconds', Number(v ?? 0))"
            />
            <q-input
              :model-value="selectedNode.heartbeatIntervalSeconds"
              dense
              outlined
              type="number"
              :label="t('graphs.fieldHeartbeatIntervalFull')"
              min="0"
              @update:model-value="
                (v: string | number | null) => updateNodeField('heartbeatIntervalSeconds', Number(v ?? 0))
              "
            />
            <q-toggle
              :model-value="selectedNode.enableLeaseExtension"
              dense
              :label="t('graphs.fieldEnableLeaseExtension')"
              @update:model-value="(v: boolean) => updateNodeField('enableLeaseExtension', v)"
            />
          </template>
        </div>
      </q-expansion-item>

      <q-expansion-item
        dense
        expand-separator
        :label="t('graphs.groupAdvanced')"
        class="graph-property-panel__group graph-property-panel__group--advanced"
        header-class="graph-property-panel__group-header"
      >
        <div class="graph-property-panel__group-body q-gutter-sm">
          <div
            v-if="selectedNode.type === 'agent' || selectedNode.type === 'router'"
            class="graph-property-panel__section"
          >
            <div class="graph-property-panel__section-title">{{ t('graphs.sectionRetryPolicy') }}</div>
            <q-input
              :model-value="selectedNode.retryMaxAttempts"
              dense
              outlined
              type="number"
              :label="t('graphs.fieldRetryMaxAttempts')"
              min="0"
              @update:model-value="(v: string | number | null) => updateNodeField('retryMaxAttempts', Number(v ?? 0))"
            />
            <q-select
              :model-value="selectedNode.failureAction"
              dense
              outlined
              emit-value
              map-options
              :label="t('graphs.fieldFailureAction')"
              :options="failureActionOptions"
              @update:model-value="(v: string) => updateNodeField('failureAction', v)"
            />
            <q-select
              :model-value="selectedNode.fallbackAgent || null"
              dense
              outlined
              clearable
              use-input
              emit-value
              map-options
              new-value-mode="add-unique"
              input-debounce="0"
              :label="t('graphs.fieldFallbackAgent')"
              :placeholder="t('domains.graphEditor.agentPlaceholder')"
              :options="filteredAgentOptionsFor(selectedNode.fallbackAgent)"
              @filter="onFilterAgents"
              @new-value="onNewAgentValue"
              @update:model-value="(v: string | null) => updateNodeField('fallbackAgent', String(v ?? ''))"
            />
          </div>

          <div
            v-if="selectedNode.type === 'agent' || selectedNode.type === 'router'"
            class="graph-property-panel__section"
          >
            <div class="graph-property-panel__section-title">{{ t('graphs.sectionDestinations') }}</div>
            <q-select
              :model-value="selectedNode.destinations"
              dense
              outlined
              multiple
              use-chips
              emit-value
              map-options
              :label="t('graphs.fieldGotoTargets')"
              :options="destinationOptions"
              @update:model-value="(v: string[]) => updateNodeField('destinations', v)"
            />
          </div>

          <div v-if="selectedNode.type === 'agent'" class="graph-property-panel__section">
            <div class="graph-property-panel__section-title">{{ t('graphs.sectionMapper') }}</div>
            <q-input
              :model-value="selectedNode.inputMapperJson"
              dense
              outlined
              autogrow
              type="textarea"
              :label="t('graphs.fieldInputMapperJson')"
              :hint="t('graphs.hintInputMapperExample')"
              @update:model-value="(v: string | number | null) => updateNodeField('inputMapperJson', String(v ?? ''))"
            />
            <q-input
              :model-value="selectedNode.outputMapperJson"
              dense
              outlined
              autogrow
              type="textarea"
              :label="t('graphs.fieldOutputMapperJson')"
              @update:model-value="(v: string | number | null) => updateNodeField('outputMapperJson', String(v ?? ''))"
            />
            <q-toggle
              :model-value="selectedNode.isolatedMessages"
              dense
              :label="t('graphs.fieldIsolatedMessages')"
              @update:model-value="(v: boolean) => updateNodeField('isolatedMessages', v)"
            />
            <q-toggle
              :model-value="selectedNode.inputFromLastResponse"
              dense
              :label="t('graphs.fieldInputFromLastResponse')"
              @update:model-value="(v: boolean) => updateNodeField('inputFromLastResponse', v)"
            />
          </div>

          <q-expansion-item
            dense
            expand-separator
            :label="t('graphs.propertyGroupCache')"
            header-class="text-caption text-weight-bold"
          >
            <div class="q-gutter-sm q-pt-xs">
              <q-toggle
                :model-value="selectedNode.cacheEnabled"
                dense
                :label="t('graphs.fieldEnableNodeCache')"
                @update:model-value="(v: boolean) => updateNodeField('cacheEnabled', v)"
              />
              <q-input
                v-if="selectedNode.cacheEnabled"
                :model-value="selectedNode.cacheTtlSeconds"
                dense
                outlined
                type="number"
                :label="t('graphs.fieldCacheTtl')"
                min="0"
                @update:model-value="(v: string | number | null) => updateNodeField('cacheTtlSeconds', Number(v ?? 0))"
              />
            </div>
          </q-expansion-item>
        </div>
      </q-expansion-item>
    </template>

    <template v-else-if="graphDef">
      <div class="graph-property-panel__header">
        <div class="graph-property-panel__title">{{ t('graphs.propertyGroupGraph') }}</div>
        <q-btn flat dense round icon="chevron_right" size="sm" @click="collapsed = true">
          <q-tooltip>{{ t('graphs.propertyCollapse') }}</q-tooltip>
        </q-btn>
      </div>
      <q-separator />

      <q-expansion-item
        dense
        expand-separator
        :label="t('graphs.propertyGroupGraph')"
        class="graph-property-panel__group"
        header-class="graph-property-panel__group-header"
      >
        <div class="graph-property-panel__group-body q-gutter-sm">
          <q-input
            :model-value="graphDef.name"
            dense
            outlined
            :label="t('graphs.fieldGraphName')"
            @update:model-value="(v: string | number | null) => updateGraphField('name', String(v ?? ''))"
          />
          <q-input
            :model-value="graphDef.description"
            dense
            outlined
            autogrow
            type="textarea"
            :label="t('graphs.fieldDescription')"
            @update:model-value="(v: string | number | null) => updateGraphField('description', String(v ?? ''))"
          />
          <q-select
            :model-value="graphDef.entryPoint"
            dense
            outlined
            emit-value
            map-options
            :label="t('graphs.fieldEntryNode')"
            :options="nodeIdOptions"
            @update:model-value="(v: string) => updateGraphField('entryPoint', v)"
          />
          <q-select
            :model-value="graphDef.finishPoint"
            dense
            outlined
            emit-value
            map-options
            :label="t('graphs.fieldFinishNode')"
            :options="nodeIdOptions"
            @update:model-value="(v: string) => updateGraphField('finishPoint', v)"
          />
          <q-select
            :model-value="graphDef.executionEngine"
            dense
            outlined
            emit-value
            map-options
            :label="t('graphs.fieldExecutionEngine')"
            :options="engineOptions"
            @update:model-value="(v: string) => updateGraphField('executionEngine', v)"
          >
            <template #option="{ itemProps, opt }">
              <q-item v-bind="itemProps">
                <q-item-section>
                  <q-item-label>{{ opt.label }}</q-item-label>
                  <q-item-label caption>{{ opt.hint }}</q-item-label>
                </q-item-section>
              </q-item>
            </template>
          </q-select>
          <q-toggle
            :model-value="graphDef.enableCheckpoint"
            dense
            :disable="graphDef.executionEngine === 'dag'"
            :label="t('graphs.fieldEnableCheckpoint')"
            @update:model-value="(v: boolean) => updateGraphField('enableCheckpoint', v)"
          >
            <q-tooltip v-if="graphDef.executionEngine === 'dag'">
              {{ t('graphs.engineDAGNoCheckpoint') }}
            </q-tooltip>
          </q-toggle>
          <div v-if="graphDef.version > 0" class="text-caption text-grey-7">
            {{ t('graphs.fieldCurrentVersion', { version: graphDef.version }) }}
          </div>
        </div>
      </q-expansion-item>

      <q-expansion-item
        dense
        expand-separator
        :label="t('graphs.propertyGroupStateSchema')"
        class="graph-property-panel__group"
        header-class="graph-property-panel__group-header"
      >
        <div class="graph-property-panel__group-body">
          <div v-for="(field, idx) in graphDef.stateFields" :key="idx" class="state-field-row q-mb-sm">
            <div class="row q-col-gutter-xs items-center">
              <q-input
                :model-value="field.name"
                class="col-5"
                dense
                outlined
                :label="t('graphs.stateFieldColumnName')"
                @update:model-value="(v: string | number | null) => updateStateField(idx, 'name', String(v ?? ''))"
              />
              <q-select
                :model-value="normalizeStateFieldType(field.type)"
                class="col-3"
                dense
                outlined
                emit-value
                map-options
                :label="t('graphs.stateFieldColumnType')"
                :options="fieldTypeOptions"
                @update:model-value="(v: string) => updateStateField(idx, 'type', v)"
              />
              <q-select
                :model-value="field.reducer"
                class="col-3"
                dense
                outlined
                emit-value
                map-options
                :label="t('graphs.stateFieldColumnReducer')"
                :options="reducerOptions"
                @update:model-value="(v: ReducerType) => updateStateField(idx, 'reducer', v)"
              />
              <q-btn
                class="col-1"
                flat
                dense
                round
                color="negative"
                icon="delete"
                size="sm"
                @click="removeStateField(idx)"
              />
            </div>
          </div>
          <q-btn
            flat
            dense
            color="primary"
            icon="add"
            :label="t('graphs.stateFieldAddButton')"
            @click="addStateField"
          />
        </div>
      </q-expansion-item>
    </template>

    <template v-else>
      <div class="graph-property-panel__empty">
        <q-icon name="touch_app" size="32px" color="grey-6" />
        <div class="text-caption text-grey-7 q-mt-sm">{{ t('graphs.propertyEmptyHint') }}</div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import type {
  ConditionalEdgeDef,
  EdgeDef,
  NodeDef,
  GraphDefinition,
  ReducerType,
  NodeType,
  StateFieldDef,
} from '../../features/graph/types';
import {
  NODE_TYPE_STYLES,
  REDUCER_OPTIONS,
  STATE_FIELD_TYPE_OPTIONS,
  ENGINE_OPTIONS,
  FAILURE_ACTION_OPTIONS,
  normalizeStateFieldType,
} from '../../features/graph/types';
import type { useGraphUndoRedo } from '../../features/graph/useGraphUndoRedo';
import type { GraphSelectOption } from '../../features/graph/useGraphEditorPage';
import { useConditionalRoutes } from '../../features/graph/useConditionalRoutes';
import GraphVariablePicker from './GraphVariablePicker.vue';

function resolveUpstreamPredecessors(
  nodes: readonly NodeDef[],
  edges: readonly EdgeDef[],
  conditionalEdges: readonly ConditionalEdgeDef[],
  targetNodeId: string,
): NodeDef[] {
  if (!targetNodeId) return [];
  const incoming = new Map<string, Set<string>>();
  const addLink = (from: string, to: string) => {
    if (!from || !to) return;
    let set = incoming.get(to);
    if (!set) {
      set = new Set<string>();
      incoming.set(to, set);
    }
    set.add(from);
  };
  for (const edge of edges) addLink(edge.from, edge.to);
  for (const ce of conditionalEdges) {
    for (const target of Object.values(ce.pathMap ?? {})) addLink(ce.from, target);
  }
  const upstreamIds = new Set<string>();
  const visited = new Set<string>([targetNodeId]);
  const queue: string[] = [...(incoming.get(targetNodeId) ?? [])];
  while (queue.length > 0) {
    const cur = queue.shift()!;
    if (visited.has(cur)) continue;
    visited.add(cur);
    upstreamIds.add(cur);
    for (const prev of incoming.get(cur) ?? []) {
      if (!visited.has(prev)) queue.push(prev);
    }
  }
  return nodes.filter((n) => n.id !== targetNodeId && upstreamIds.has(n.id));
}

const { t } = useI18n();

const FUNC_REF_PRESETS = ['orchestration.skip', 'state.passthrough', 'state.merge'] as const;
const BASE_COND_FUNC_PRESETS = ['state.route:verdict', 'state.route:category', 'state.route:review_result'] as const;

/** P0-1：属性面板折叠状态（折叠为窄条，释放画布空间） */
const collapsed = ref(false);

const selectedNode = defineModel<NodeDef | null>('selectedNode', { required: true });
const graphDef = defineModel<GraphDefinition | null>('graphDef', { required: true });

const props = withDefaults(
  defineProps<{
    availableTools: string[];
    availableModels?: GraphSelectOption[];
    availableAgents?: GraphSelectOption[];
    isDark: boolean;
    undoRedo?: ReturnType<typeof useGraphUndoRedo>;
    allNodes?: NodeDef[];
    stateFields?: StateFieldDef[];
  }>(),
  {
    availableModels: () => [],
    availableAgents: () => [],
    undoRedo: undefined,
    allNodes: undefined,
    stateFields: undefined,
  },
);

const upstreamNodes = computed<NodeDef[]>(() => {
  const current = selectedNode.value;
  const def = graphDef.value;
  if (!current) return [];
  const nodes = props.allNodes ?? def?.nodes ?? [];
  return resolveUpstreamPredecessors(nodes, def?.edges ?? [], def?.conditionalEdges ?? [], current.id);
});

const condFuncPresets = computed<string[]>(() => {
  const dynamic = (props.stateFields ?? [])
    .map((f) => f.name.trim())
    .filter(Boolean)
    .map((name) => `state.route:${name}`);
  return [...new Set([...BASE_COND_FUNC_PRESETS, ...dynamic])].slice(0, 6);
});

const modelFilterKw = ref('');
const customModels = ref<GraphSelectOption[]>([]);
const agentFilterKw = ref('');
const customAgents = ref<GraphSelectOption[]>([]);

const filteredModelOptions = computed<GraphSelectOption[]>(() => {
  const merged = [...props.availableModels, ...customModels.value];
  const currentVal = selectedNode.value?.modelName?.trim() ?? '';
  if (currentVal && !merged.some((o) => o.value === currentVal)) {
    merged.unshift({ label: currentVal, value: currentVal });
  }
  const kw = modelFilterKw.value.trim().toLowerCase();
  if (!kw) return merged;
  return merged.filter((o) => o.label.toLowerCase().includes(kw) || o.value.toLowerCase().includes(kw));
});

function filteredAgentOptionsFor(currentValue?: string): GraphSelectOption[] {
  const merged = [...props.availableAgents, ...customAgents.value];
  const currentVal = (currentValue ?? '').trim();
  if (currentVal && !merged.some((o) => o.value === currentVal)) {
    merged.unshift({ label: currentVal, value: currentVal });
  }
  const kw = agentFilterKw.value.trim().toLowerCase();
  if (!kw) return merged;
  return merged.filter((o) => o.label.toLowerCase().includes(kw) || o.value.toLowerCase().includes(kw));
}

function onFilterModels(val: string, update: (fn: () => void) => void) {
  update(() => {
    modelFilterKw.value = val;
  });
}

function onFilterAgents(val: string, update: (fn: () => void) => void) {
  update(() => {
    agentFilterKw.value = val;
  });
}

function onNewModelValue(val: string, done: (item?: unknown, mode?: 'add' | 'add-unique' | 'toggle') => void) {
  const trimmed = val.trim();
  if (!trimmed) return;
  if (!customModels.value.some((o) => o.value === trimmed) && !props.availableModels.some((o) => o.value === trimmed)) {
    customModels.value.push({ label: trimmed, value: trimmed });
  }
  done(trimmed, 'add-unique');
}

function onNewAgentValue(val: string, done: (item?: unknown, mode?: 'add' | 'add-unique' | 'toggle') => void) {
  const trimmed = val.trim();
  if (!trimmed) return;
  if (!customAgents.value.some((o) => o.value === trimmed) && !props.availableAgents.some((o) => o.value === trimmed)) {
    customAgents.value.push({ label: trimmed, value: trimmed });
  }
  done(trimmed, 'add-unique');
}

const emit = defineEmits<{
  deselect: [];
  selectNode: [nodeId: string | null];
  change: [];
}>();

function notifyChange() {
  emit('change');
}

function updateNodeField<K extends keyof NodeDef>(field: K, value: NodeDef[K]) {
  if (selectedNode.value) {
    const oldValue = selectedNode.value[field];
    if (props.undoRedo) {
      props.undoRedo.pushSetProperty(selectedNode.value.id, field, oldValue, value);
    } else {
      selectedNode.value[field] = value;
      notifyChange();
    }
  }
}

function updateGraphField<K extends keyof GraphDefinition>(field: K, value: GraphDefinition[K]) {
  if (graphDef.value) {
    const oldValue = graphDef.value[field];
    if (props.undoRedo) {
      props.undoRedo.pushSetGraphProperty(field, oldValue, value);
    } else {
      graphDef.value[field] = value;
      notifyChange();
    }
  }
}

function updateStateField<K extends keyof StateFieldDef>(idx: number, field: K, value: StateFieldDef[K]) {
  if (graphDef.value && graphDef.value.stateFields[idx]) {
    const oldValue = graphDef.value.stateFields[idx][field];
    if (props.undoRedo) {
      props.undoRedo.pushSetStateProperty(idx, field, oldValue, value);
    } else {
      graphDef.value.stateFields[idx][field] = value;
      notifyChange();
    }
  }
}

const nodeTypeOptions = computed(() =>
  Object.entries(NODE_TYPE_STYLES).map(([key, val]) => ({ label: t(val.labelKey), value: key })),
);

const nodeIdOptions = computed(() => (graphDef.value?.nodes ?? []).map((n) => ({ label: n.id, value: n.id })));

const destinationOptions = computed(() =>
  (graphDef.value?.nodes ?? [])
    .filter((n) => n.id !== selectedNode.value?.id)
    .map((n) => ({ label: `${n.id} (${n.type})`, value: n.id })),
);

const fieldTypeOptions = computed(() =>
  STATE_FIELD_TYPE_OPTIONS.map((opt) => ({ label: t(opt.labelKey), value: opt.value })),
);
const reducerOptions = computed(() => REDUCER_OPTIONS.map((opt) => ({ label: t(opt.labelKey), value: opt.value })));
const engineOptions = computed(() =>
  ENGINE_OPTIONS.map((opt) => ({
    label: t(opt.labelKey),
    value: opt.value,
    hint: t(`${opt.labelKey}Hint`),
  })),
);
const failureActionOptions = computed(() =>
  FAILURE_ACTION_OPTIONS.map((opt) => ({ label: t(opt.labelKey), value: opt.value })),
);
const assignmentModeOptions = computed(() => [
  { label: t('graphs.assignmentModeAuto'), value: 'auto' },
  { label: t('graphs.assignmentModeManual'), value: 'manual' },
  { label: t('graphs.assignmentModeRoundRobin'), value: 'round_robin' },
  { label: t('graphs.assignmentModeLeastBusy'), value: 'least_busy' },
]);

const {
  routerConditionalEdges,
  updateCondFuncRef,
  updatePathMapLabel,
  updatePathMapTarget,
  removePathMapEntry,
  addPathMapEntry,
  addConditionalEdge,
} = useConditionalRoutes(
  computed(() => graphDef.value),
  computed(() => selectedNode.value?.id ?? null),
  computed(() => props.undoRedo),
  notifyChange,
  destinationOptions,
);

function addStateField() {
  if (graphDef.value) {
    const field = {
      name: '',
      type: 'string' as const,
      reducer: 'cover' as ReducerType,
      required: false,
      disableDeepCopy: false,
    };
    const idx = graphDef.value.stateFields.length;
    if (props.undoRedo) {
      // execute() 会通过 redo() 完成首次插入，此处禁止预改 graphDef
      props.undoRedo.pushAddStateField(field, idx);
    } else {
      graphDef.value.stateFields.push(field);
      notifyChange();
    }
  }
}

function removeStateField(index: number) {
  if (graphDef.value) {
    const field = graphDef.value.stateFields[index];
    if (field) {
      if (props.undoRedo) {
        // execute() 会通过 redo() 完成首次删除，此处禁止预改 graphDef
        props.undoRedo.pushRemoveStateField(field, index);
      } else {
        graphDef.value.stateFields.splice(index, 1);
        notifyChange();
      }
    }
  }
}
</script>

<style scoped lang="sass">
.graph-preset-bar
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-1)
  margin-top: var(--nt-space-1)

.graph-preset-bar__label
  font-size: var(--nt-fs-micro)
  color: var(--nt-text-2)

.graph-preset-chip
  padding: 2px var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-data-bg)
  color: var(--nt-text-1)
  font-family: var(--nt-font-mono, monospace)
  font-size: var(--nt-fs-micro)
  cursor: pointer
  transition: border-color var(--nt-transition), background-color var(--nt-transition)
  &:hover
    background: var(--nt-bg-2)
    border-color: var(--nt-accent-border)
    color: var(--nt-accent)
  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
  &--active
    background: var(--nt-bg-2)
    border-color: var(--nt-accent-border)
    color: var(--nt-accent)
</style>
