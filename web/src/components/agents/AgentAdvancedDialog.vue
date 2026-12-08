<template>
  <app-dialog
    :model-value="open"
    title="高级设置"
    icon="settings"
    size="md"
    persistent
    :loading="saving"
    @update:model-value="$emit('update:open', $event)"
  >
    <div class="q-gutter-md">
      <q-banner rounded dense class="settings-info-banner">
        Ralph Loop（迭代验证）在
        <strong>Agent</strong>
        标签页配置；L0 窗口与裁剪策略请在
        <strong>记忆</strong>
        标签页调整。
      </q-banner>
      <section class="settings-section">
        <div class="section-heading">
          <div class="section-heading__main">
            <div class="section-title">
              <q-icon name="hub" color="primary" size="18px" />
              <span class="section-title__text">通道绑定</span>
            </div>
            <p class="settings-section__hint">绑定 Agent 与消息入口通道及默认会话。</p>
          </div>
        </div>
        <div class="app-form-field-grid app-form-field-grid--2col">
          <q-select
            v-model="selectedChannelId"
            dense
            outlined
            emit-value
            map-options
            label="Channel"
            :options="channelOptions"
            :loading="loadingChannels"
            hint="选择已配置的消息通道"
            clearable
            @update:model-value="onChannelChange"
          />
          <q-input
            v-model="chatId"
            dense
            outlined
            input-class="ar-mono"
            label="Chat ID"
            hint="外部平台的会话标识（如 chat_id / thread_id）"
            :disable="!selectedChannelId"
          />
        </div>
      </section>

      <section class="settings-section">
        <div class="section-heading">
          <div class="section-heading__main">
            <div class="section-title">
              <q-icon name="folder_open" color="primary" size="18px" />
              <span class="section-title__text">工作区</span>
            </div>
            <p class="settings-section__hint">Agent 运行时的文件系统根路径。</p>
          </div>
        </div>
        <q-input
          v-model="workspace"
          class="app-field-long"
          dense
          outlined
          input-class="ar-mono"
          label="工作区路径"
          hint="如 ~/.aranea/workspace/{agent_key}"
        />
      </section>

      <section class="settings-section">
        <div class="section-heading">
          <div class="section-heading__main">
            <div class="section-title">
              <q-icon name="psychology" color="primary" size="18px" />
              <span class="section-title__text">扩展思考（Reasoning）</span>
            </div>
            <p class="settings-section__hint">控制模型推理深度；仅当所选模型支持 Reasoning 时生效。</p>
          </div>
        </div>
        <div class="app-form-field-grid app-form-field-grid--2col">
          <q-select
            v-model="reasoningMode"
            dense
            outlined
            emit-value
            map-options
            label="策略"
            :options="reasoningModeOptions"
          />
          <q-select
            v-model="reasoningLevel"
            dense
            outlined
            emit-value
            map-options
            label="思考级别"
            :options="reasoningLevelOptions"
            :disable="reasoningMode !== 'custom'"
          />
        </div>
      </section>

      <section class="settings-section">
        <div class="section-heading">
          <div class="section-heading__main">
            <div class="section-title">
              <q-icon name="compress" color="primary" size="18px" />
              <span class="section-title__text">上下文压缩</span>
            </div>
            <p class="settings-section__hint">长对话自动压缩与会话摘要；溢出裁剪策略见「记忆」→ L0。</p>
          </div>
        </div>
        <div class="app-form-field-grid app-form-field-grid--2col">
          <q-toggle v-model="compactionEnabled" color="primary" label="启用上下文压缩" />
          <q-toggle v-model="sessionSummaryEnabled" color="primary" label="会话摘要" />
        </div>
      </section>
    </div>
    <template #actions>
      <q-btn flat no-caps label="取消" @click="$emit('update:open', false)" />
      <q-btn color="primary" unelevated no-caps label="保存" :loading="saving" @click="onSave" />
    </template>
  </app-dialog>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue';
import AppDialog from '../common/AppDialog.vue';

type ChannelOption = { label: string; value: string; caption?: string };

const props = defineProps<{
  open: boolean;
  saving: boolean;
  channelOptions: ChannelOption[];
  loadingChannels: boolean;
  channelId: string;
  chatIdInput: string;
  workspaceInput: string;
  reasoningModeInput: string;
  reasoningLevelInput: string;
  compactionEnabledInput: boolean;
  sessionSummaryEnabledInput: boolean;
}>();

const emit = defineEmits<{
  'update:open': [value: boolean];
  save: [
    payload: {
      channel_id: string;
      chat_id: string;
      workspace: string;
      reasoning_mode: string;
      reasoning_level: string;
      context_compaction_enabled: boolean;
      session_summary_enabled: boolean;
    },
  ];
}>();

const selectedChannelId = ref(props.channelId);
const chatId = ref(props.chatIdInput);
const workspace = ref(props.workspaceInput);
const reasoningMode = ref(props.reasoningModeInput || 'provider_default');
const reasoningLevel = ref(props.reasoningLevelInput || 'off');
const compactionEnabled = ref(props.compactionEnabledInput);
const sessionSummaryEnabled = ref(props.sessionSummaryEnabledInput);

const reasoningModeOptions = [
  { label: '跟随厂商', value: 'provider_default' },
  { label: '自定义', value: 'custom' },
];

const reasoningLevelOptions = [
  { label: '关闭', value: 'off' },
  { label: '低（~4K）', value: 'low' },
  { label: '中（~10-16K）', value: 'medium' },
  { label: '高（~32K）', value: 'high' },
];

function onChannelChange() {
  chatId.value = '';
}

function onSave() {
  emit('save', {
    channel_id: selectedChannelId.value ?? '',
    chat_id: chatId.value,
    workspace: workspace.value,
    reasoning_mode: reasoningMode.value,
    reasoning_level: reasoningLevel.value,
    context_compaction_enabled: compactionEnabled.value,
    session_summary_enabled: sessionSummaryEnabled.value,
  });
}

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return;
    selectedChannelId.value = props.channelId;
    chatId.value = props.chatIdInput;
    workspace.value = props.workspaceInput;
    reasoningMode.value = props.reasoningModeInput || 'provider_default';
    reasoningLevel.value = props.reasoningLevelInput || 'off';
    compactionEnabled.value = props.compactionEnabledInput;
    sessionSummaryEnabled.value = props.sessionSummaryEnabledInput;
  },
);
</script>
