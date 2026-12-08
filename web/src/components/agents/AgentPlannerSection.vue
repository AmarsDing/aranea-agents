<template>
  <section class="settings-section">
    <div class="section-heading">
      <div class="section-heading__main">
        <div class="section-title">
          <span class="section-title__text">规划模式</span>
          <q-icon name="info_outline" size="16px" class="section-title__info cursor-help">
            <q-tooltip max-width="360px" anchor="top middle" self="bottom middle">
              规划模式为 Agent
              级配置，保存后长期生效，与聊天页的「对话模式」互不影响。不选择策略时：保存不允许附带规划参数，仅当会话开启「深思考」时才临时启用内置规划；聊天记录仍会根据消息内容展示
              ReAct / A2UI 步骤标记，与此处配置无关。
            </q-tooltip>
          </q-icon>
        </div>
        <p class="settings-section__hint">Agent 级推理与规划策略，与聊天页对话模式互不影响。</p>
      </div>
    </div>

    <q-select
      v-model="form.kind"
      class="as-field-md"
      dense
      outlined
      emit-value
      map-options
      label="规划策略"
      :options="kindOptions"
    >
      <template #option="scope">
        <q-item v-bind="scope.itemProps">
          <q-item-section>
            <q-item-label>{{ scope.opt.label }}</q-item-label>
            <q-item-label caption>{{ scope.opt.caption }}</q-item-label>
          </q-item-section>
        </q-item>
      </template>
    </q-select>

    <q-banner v-if="form.kind === ''" rounded dense class="q-mt-sm settings-info-banner">
      <strong>未选择规划策略</strong>：保存时不允许附带规划参数；仅当会话开启「深思考」时临时使用内置规划。
    </q-banner>

    <div v-if="form.kind === 'builtin'" class="q-mt-md">
      <div class="settings-subsection__title q-mb-sm">内置规划推理参数</div>
      <div class="app-form-field-grid app-form-field-grid--3col">
        <q-select
          v-model="form.builtin.reasoning_effort"
          dense
          outlined
          emit-value
          map-options
          clearable
          label="推理力度"
          :options="effortOptions"
          :hint="effortHint"
        />
        <q-select
          v-model="thinkingEnabledChoice"
          dense
          outlined
          emit-value
          map-options
          label="启用思考"
          :options="thinkingEnabledOptions"
          hint="未设置 = 不向 API 下发，由模型默认决定"
        />
        <q-input
          v-model.number="form.builtin.thinking_tokens"
          dense
          outlined
          type="number"
          clearable
          label="思考 Token 数"
          hint="Claude / Gemini via OpenAI API；留空表示不下发"
        />
      </div>
    </div>

    <div v-else-if="form.kind === 'react'" class="q-mt-md">
      <q-banner rounded dense class="settings-info-banner">
        ReAct 无额外配置。启用后模型按「规划 → 推理 → 行动」分步输出，聊天页将展示对应的步骤卡片。
      </q-banner>
    </div>

    <div v-else-if="form.kind === 'a2ui'" class="q-mt-md q-gutter-sm">
      <div class="settings-subsection__title">A2UI 协议</div>
      <q-input
        v-model="form.a2ui.instruction"
        class="app-field-long"
        outlined
        autogrow
        type="textarea"
        label="自定义指令 (instruction)"
      />
      <q-expansion-item
        dense
        expand-separator
        icon="code"
        label="Schema JSON（高级）"
        caption="每项须为合法 JSON 对象；留空使用框架默认"
        class="planner-schema-expansion"
      >
        <div class="q-gutter-sm q-pa-sm">
          <q-input
            v-for="field in a2uiSchemaFields"
            :key="field.key"
            v-model="form.a2ui[field.key]"
            outlined
            autogrow
            type="textarea"
            :label="field.label"
          />
        </div>
      </q-expansion-item>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import type { PlannerFormState } from '../../features/agents/plannerConfig';
import { PLANNER_KIND_OPTIONS, reasoningEffortOptions } from '../../features/agents/plannerConfig';

const form = defineModel<PlannerFormState>('form', { required: true });

const props = defineProps<{
  modelProvider?: string;
}>();

const kindOptions = PLANNER_KIND_OPTIONS;

const effortOptions = computed(() => reasoningEffortOptions(props.modelProvider ?? ''));

const effortHint = computed(() => {
  const p = (props.modelProvider ?? '').toLowerCase();
  if (p.includes('deepseek')) return 'DeepSeek v4: high / max';
  return 'OpenAI o 系: low / medium / high';
});

const thinkingEnabledOptions = [
  { label: '未设置', value: 'unset' },
  { label: '启用', value: 'true' },
  { label: '禁用', value: 'false' },
];

const thinkingEnabledChoice = computed({
  get() {
    const v = form.value.builtin.thinking_enabled;
    if (v === null || v === undefined) return 'unset';
    return v ? 'true' : 'false';
  },
  set(raw: string) {
    if (raw === 'unset') form.value.builtin.thinking_enabled = null;
    else form.value.builtin.thinking_enabled = raw === 'true';
  },
});

const a2uiSchemaFields: { key: keyof PlannerFormState['a2ui']; label: string }[] = [
  {
    key: 'server_to_client_with_standard_catalog_schema_json',
    label: '服务端→客户端 Schema（含标准目录）',
  },
  { key: 'client_to_server_schema_json', label: '客户端→服务端 Schema' },
  { key: 'client_capabilities_schema_json', label: '客户端能力 Schema' },
  { key: 'server_to_client_only_schema_json', label: '服务端→客户端 Schema（仅服务端）' },
  { key: 'standard_catalog_definition_json', label: '标准目录定义 Schema' },
  { key: 'catalog_description_schema_json', label: '目录描述 Schema' },
];
</script>
