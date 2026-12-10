<template>
  <!--
    输入区：蓝图分层毛玻璃圆角对话舱——上方已选技能 / 附件，中间自适应输入区，
    底部单行工具栏：[文件 · 技能 · 模型(含按需思考强度)]  ⇄  [Powertools 遥测 + 观测图标]  [语音 · 停止 · 发送]。
    Enter 发送，Shift+Enter 换行。
  -->
  <q-card-section class="chat-composer">
    <div class="chat-composer-inner">
      <div
        v-if="contextPressureLevel"
        class="composer-pressure-pill"
        :class="`composer-pressure-pill--${contextPressureLevel}`"
        role="status"
      >
        <q-icon
          :name="contextPressureLevel === 'critical' ? 'warning_amber' : 'info_outline'"
          size="15px"
          aria-hidden="true"
        />
        <span class="composer-pressure-pill__text">
          {{
            contextPressureLevel === 'critical'
              ? t('chat.contextPressureCritical', '上下文窗口接近满载，回复可能被截断')
              : t('chat.contextPressureWarning', '上下文窗口使用率较高，建议开启新会话以获得更好效果')
          }}
        </span>
        <q-btn
          v-if="contextPressureLevel === 'critical'"
          flat
          dense
          no-caps
          class="composer-pressure-pill__act"
          :label="t('chat.contextPressureNewSession', '新会话')"
          @click="$emit('new-session')"
        />
      </div>

      <ChatEnqueueMessage
        v-if="showEnqueue && !workspaceMode"
        :is-dark="isDark"
        :disabled="inputDisabled ?? sending"
        @enqueue="(text) => $emit('enqueue-message', text)"
      />

      <div class="composer-card" :class="{ 'composer-card--running': sending || isRunnerActive }">
        <div v-if="selectedSkillEntries.length || attachments.length" class="composer-context-row">
          <q-chip
            v-for="skill in selectedSkillEntries"
            :key="skill.slug"
            removable
            dense
            square
            class="chat-skill-chip"
            icon="auto_awesome"
            @remove="$emit('toggle-skill', skill.slug)"
          >
            {{ skill.name || skill.slug }}
            <q-tooltip>{{ skill.description || skill.slug }}</q-tooltip>
          </q-chip>
          <div
            v-for="file in attachments"
            :key="file.id"
            class="chat-file-tile row items-center no-wrap"
            :class="{ 'chat-file-tile--image': isImageFileRef(file) }"
          >
            <button
              v-if="isImageFileRef(file)"
              type="button"
              class="chat-file-tile__preview-btn"
              :aria-label="t('chat.imageAnnotate.openHint', '点击放大并标注')"
              @click="openImageAnnotator(file)"
            >
              <q-circular-progress
                v-if="file.progress < 1"
                :value="file.progress * 100"
                size="16px"
                :thickness="0.22"
                color="primary"
              />
              <img v-else-if="file.previewUrl" :src="file.previewUrl" :alt="file.name" class="chat-file-tile__thumb" />
              <q-icon v-else name="image" size="15px" class="chat-file-tile__ico" />
              <span class="ellipsis">{{ file.name }}</span>
              <q-tooltip>{{ file.name }} · {{ t('chat.imageAnnotate.openHint', '点击放大并标注') }}</q-tooltip>
            </button>
            <template v-else>
              <q-circular-progress
                v-if="file.progress < 1"
                :value="file.progress * 100"
                size="16px"
                :thickness="0.22"
                color="primary"
              />
              <q-icon v-else name="insert_drive_file" size="15px" class="chat-file-tile__ico" />
              <span class="ellipsis">{{ file.name }}</span>
              <q-tooltip>{{ file.name }}</q-tooltip>
            </template>
            <q-btn
              icon="close"
              size="xs"
              round
              dense
              flat
              class="chat-file-tile__del"
              :aria-label="t('taskWorkspace.removeAttachment', { name: file.name })"
              @click.stop="$emit('remove-attachment', file.id)"
            />
          </div>
        </div>

        <div v-if="dictating" class="dictation-bar row items-center no-wrap" role="status">
          <span class="dictation-bar__dot" />
          <span class="ellipsis col">{{ dictationPartial || t('chat.voiceDictationListening') }}</span>
          <button
            type="button"
            class="dictation-bar__stop"
            :aria-label="t('chat.voiceDictationStop')"
            @click="$emit('voice')"
          >
            <q-icon name="stop_circle" size="14px" aria-hidden="true" />
            <span>{{ t('chat.stop') }}</span>
          </button>
        </div>

        <q-input
          :model-value="modelValue"
          borderless
          class="composer-input"
          :aria-label="t('taskWorkspace.inputName')"
          :placeholder="t(isRunnerActive ? 'taskWorkspace.followUpPlaceholder' : 'taskWorkspace.inputPlaceholder')"
          type="textarea"
          autogrow
          :input-style="{ maxHeight: '200px' }"
          :dark="isDark"
          :disable="isRunnerActive ? false : (inputDisabled ?? sending)"
          @keydown="onInputKeydown"
          @paste="handlePaste"
          @update:model-value="$emit('update:modelValue', String($event ?? ''))"
        />

        <p v-if="queueFileBlocked || uploading || draftSaveFailed" class="composer-warn" role="status">
          <q-icon name="error_outline" size="14px" aria-hidden="true" />
          <span>{{
            t(
              uploading
                ? 'taskWorkspace.uploadPending'
                : queueFileBlocked
                  ? 'taskWorkspace.attachmentsWhileRunning'
                  : 'taskWorkspace.draftSaveFailed',
            )
          }}</span>
        </p>

        <div class="composer-toolbar">
          <div class="composer-toolbar__left">
            <q-btn
              flat
              round
              dense
              class="composer-tool"
              :disable="fileSupported === false"
              :aria-label="t('chat.fileImport')"
              @click="$emit('pick-file')"
            >
              <q-icon name="add" size="15px" aria-hidden="true" />
              <q-tooltip>{{
                fileSupported === false
                  ? t('chat.fileNotSupported')
                  : fileAccept
                    ? t('chat.limitedFileTypes')
                    : artifactMaxSizeHint()
              }}</q-tooltip>
            </q-btn>
            <ChatSkillPicker
              v-if="skillCatalog?.length && spiritTarget"
              :skills="skillCatalog"
              :selected-slugs="selectedSkillSlugs ?? []"
              @toggle="(slug: string) => $emit('toggle-skill', slug)"
              @clear="$emit('clear-skills')"
            />
            <!-- 交给谁：精灵（默认）/ 编码工具 / 同事与团队；只在精灵对话里出现 -->
            <ChatComposerTarget
              v-if="dispatchTarget"
              :target="dispatchTarget"
              :current-owner="currentOwner"
              @update:target="(v: ComposerTarget) => $emit('update:dispatchTarget', v)"
            />

            <!-- 模型选择：平时无底色无边框仅显名称，悬停浮现两头圆形底色；点开时若模型支持思考则顶部提供思考强度 -->
            <button
              v-if="providerOptions.length && spiritTarget"
              type="button"
              class="composer-model-btn"
              :class="{ 'composer-model-btn--open': modelMenuOpen }"
              :aria-label="t('chat.modelProvider')"
              :aria-expanded="modelMenuOpen"
            >
              <span class="composer-model-btn__name">{{ activeModelLabel }}</span>
              <span v-if="activeEffortBadge" class="composer-model-btn__effort">· {{ activeEffortBadge }}</span>
              <q-icon name="expand_more" size="14px" class="composer-model-btn__arrow" aria-hidden="true" />
              <q-tooltip v-if="!modelMenuOpen && activeModelLabel" :delay="350">{{ activeModelLabel }}</q-tooltip>

              <q-menu
                v-model="modelMenuOpen"
                anchor="top left"
                self="bottom left"
                :offset="[0, 8]"
                class="composer-model-menu"
                @click.stop
              >
                <div class="composer-model-popover">
                  <!-- 仅当当前模型从拉取的资料中具备思考能力时显示思考强度选择 -->
                  <div v-if="showThinkingSection" class="composer-effort-box">
                    <div class="composer-effort-box__head">
                      <q-icon name="psychology" size="14px" aria-hidden="true" />
                      <span>{{ t('chat.thinkingEffort', '思考强度') }}</span>
                    </div>
                    <div
                      class="composer-effort-pills"
                      role="radiogroup"
                      :aria-label="t('chat.thinkingEffort', '思考强度')"
                    >
                      <button
                        v-for="opt in activeEffortOptions"
                        :key="opt.value || 'auto'"
                        type="button"
                        role="radio"
                        class="composer-effort-pill"
                        :class="{ 'composer-effort-pill--on': (thinkingEffort ?? '') === opt.value }"
                        :aria-checked="(thinkingEffort ?? '') === opt.value"
                        @click="$emit('update:thinkingEffort', opt.value)"
                      >
                        {{ opt.label }}
                      </button>
                    </div>
                  </div>

                  <q-list dense class="composer-model-list">
                    <q-item
                      v-for="o in providerOptions"
                      :key="o.value"
                      clickable
                      :active="o.value === modelProvider"
                      class="composer-model-item"
                      @click="onSelectModelOption(o)"
                    >
                      <q-item-section>
                        <q-item-label class="composer-model-item__name">
                          <span class="ellipsis">{{ o.label }}</span>
                          <q-icon
                            v-if="o.supportsThinking"
                            name="psychology"
                            size="13px"
                            class="composer-model-item__think"
                            :title="t('chat.thinkingSupported', '支持思考强度')"
                          />
                        </q-item-label>
                        <q-item-label v-if="o.caption" caption class="composer-model-item__cap ellipsis">
                          {{ o.caption }}
                        </q-item-label>
                      </q-item-section>
                      <q-item-section v-if="o.value === modelProvider" side>
                        <q-icon name="check" size="14px" class="composer-model-item__check" />
                      </q-item-section>
                    </q-item>
                  </q-list>
                </div>
              </q-menu>
            </button>

            <!-- 对话执行权限选择（对齐图二：逐项确认 / 默认 / 智能 / 全自动） -->
            <button
              v-if="permissionMode && spiritTarget"
              type="button"
              class="composer-model-btn composer-perm-btn"
              :class="[{ 'composer-model-btn--open': permMenuOpen }, `composer-perm-btn--${permissionMode}`]"
              :aria-label="t('chat.permission.label', '执行权限')"
              :aria-expanded="permMenuOpen"
            >
              <q-icon :name="activePermOption.icon" size="14px" class="composer-perm-btn__ico" aria-hidden="true" />
              <span class="composer-model-btn__name">{{ activePermOption.shortLabel }}</span>
              <q-icon name="expand_more" size="14px" class="composer-model-btn__arrow" aria-hidden="true" />
              <q-tooltip v-if="!permMenuOpen" :delay="350">
                {{ activePermOption.title }} · {{ activePermOption.desc }}
              </q-tooltip>

              <q-menu
                v-model="permMenuOpen"
                anchor="top left"
                self="bottom left"
                :offset="[0, 8]"
                class="composer-model-menu"
                @click.stop
              >
                <div class="composer-perm-popover">
                  <header class="composer-perm-popover__head">
                    <span>{{ t('chat.permission.thisConversation', '当前对话') }}</span>
                    <button
                      type="button"
                      class="app-hint-btn"
                      :aria-label="t('chat.permission.scopeHint', '控制当前对话中执行命令与工具调用的审批策略')"
                    >
                      <q-icon name="info_outline" size="14px" aria-hidden="true" />
                      <q-tooltip>{{
                        t('chat.permission.scopeHint', '控制当前对话中执行命令与工具调用的审批策略')
                      }}</q-tooltip>
                    </button>
                  </header>
                  <div
                    class="composer-perm-list"
                    role="radiogroup"
                    :aria-label="t('chat.permission.label', '执行权限')"
                  >
                    <button
                      v-for="item in permissionOptions"
                      :key="item.value"
                      type="button"
                      role="radio"
                      class="composer-perm-row"
                      :class="{ 'composer-perm-row--on': permissionMode === item.value }"
                      :aria-checked="permissionMode === item.value"
                      @click="onSelectPermission(item.value)"
                    >
                      <q-icon :name="item.icon" size="17px" class="composer-perm-row__ico" aria-hidden="true" />
                      <span class="composer-perm-row__body">
                        <span class="composer-perm-row__top">
                          <strong class="composer-perm-row__title">{{ item.title }}</strong>
                          <span v-if="item.badge" class="composer-perm-row__badge">
                            {{ item.badge }}
                            <q-icon name="info_outline" size="11px" aria-hidden="true" />
                          </span>
                        </span>
                        <span class="composer-perm-row__desc">{{ item.desc }}</span>
                      </span>
                      <q-icon
                        v-if="permissionMode === item.value"
                        name="check"
                        size="15px"
                        class="composer-perm-row__check"
                        aria-hidden="true"
                      />
                    </button>
                  </div>
                </div>
              </q-menu>
            </button>
            <ChatComposerToolPills
              v-if="dispatchTarget?.kind === 'tool'"
              :target="dispatchTarget"
              @update:target="(v: ToolTarget) => $emit('update:dispatchTarget', v)"
            />
          </div>

          <span class="composer-toolbar__gap" />

          <!-- 中右部：Powertools 用量统计 + 仅图标的观测视图按钮 -->
          <div v-if="$slots['toolbar-telemetry']" class="composer-toolbar__telemetry">
            <slot name="toolbar-telemetry" />
          </div>

          <!-- 最右部：语音、停止、发送图标与观测眼睛统一 15px / 26×26px -->
          <div class="composer-toolbar__actions">
            <q-btn
              flat
              round
              dense
              class="composer-tool"
              :class="{ 'composer-tool--recording': dictating }"
              data-test="composer-voice-btn"
              :aria-label="dictating ? t('chat.voiceDictationStop') : t('chat.voiceInput')"
              @pointerdown="onVoicePointerDown"
              @click="onVoiceButtonClick"
            >
              <q-icon :name="dictating ? 'stop_circle' : 'mic_none'" size="15px" aria-hidden="true" />
              <q-tooltip>{{ dictating ? t('chat.voiceDictationStop') : t('chat.voiceInput') }}</q-tooltip>
            </q-btn>
            <q-btn
              v-if="sending || isRunnerActive"
              round
              flat
              dense
              class="composer-stop"
              :aria-label="t('chat.stop')"
              @click="$emit('stop')"
            >
              <q-icon name="stop" size="15px" aria-hidden="true" />
              <q-tooltip>{{ t('chat.stop') }}</q-tooltip>
            </q-btn>
            <q-btn
              round
              flat
              dense
              class="composer-send"
              :class="{ 'composer-send--ready': !sendDisabled }"
              :disable="sendDisabled"
              :loading="spiritTarget ? submitPending : dispatchBusy"
              :aria-label="t(followUp ? 'taskWorkspace.followUp' : 'chat.send')"
              @click="submit"
            >
              <q-icon :name="followUp ? 'playlist_add' : 'arrow_upward'" size="15px" aria-hidden="true" />
              <q-tooltip>{{
                spiritTarget
                  ? t(followUp ? 'taskWorkspace.followUpKeyboardHint' : 'taskWorkspace.keyboardHint')
                  : t('chat.to.sendTo', { who: dispatchTarget?.kind === 'spirit' ? '' : dispatchTarget?.name })
              }}</q-tooltip>
            </q-btn>
          </div>
        </div>
      </div>

      <slot name="telemetry" />
    </div>

    <ChatImageAnnotatorDialog
      :open="Boolean(annotatingFile)"
      :src="annotatingFile?.previewUrl || ''"
      :artifact-id="annotatingFile && !annotatingFile.id.startsWith('pending-') ? annotatingFile.id : ''"
      :title="annotatingFile?.name || 'image.png'"
      editable
      @update:open="(v: boolean) => !v && (annotatingFile = null)"
      @save="onSaveAnnotatedImage"
    />
  </q-card-section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import ChatEnqueueMessage from './ChatEnqueueMessage.vue';
import ChatSkillPicker from './ChatSkillPicker.vue';
import ChatComposerTarget, { type CurrentConversationOwner } from './ChatComposerTarget.vue';
import ChatComposerToolPills from './ChatComposerToolPills.vue';
import type { ComposerTarget, ToolTarget } from '../../features/chat/composerTarget';
import ChatImageAnnotatorDialog from './ChatImageAnnotatorDialog.vue';
import type { ChatAttachment } from './types';
import type { SkillCatalogEntry } from '../../features/skills/types';
import type { ChatProviderOption } from '../../features/chat/composables/useChatProviderOptions';
import type { ConversationPermissionMode } from '../../features/chat/composables/useSessionApprovalPosture';
import { isImageFileRef } from '../../features/chat/imageAnnotator';
import { artifactMaxSizeHint } from '../../features/artifact/limits';
import { evaluateLargePaste } from '../../features/chat/largePasteAttachment';
import { Notify } from 'quasar';

type Option = { label: string; value: string; caption?: string };

const props = defineProps<{
  modelValue: string;
  attachments: ChatAttachment[];
  dialogMode?: string;
  modelProvider: string;
  modeOptions?: Option[];
  providerOptions: ChatProviderOption[];
  thinkingEffort?: string;
  permissionMode?: ConversationPermissionMode;
  contextRatio: number;
  contextStatus?: string;
  isDark: boolean;
  sending?: boolean;
  submitPending?: boolean;
  inputDisabled?: boolean;
  isRunnerActive?: boolean;
  showEnqueue?: boolean;
  sessionId?: string;
  fileSupported?: boolean;
  fileAccept?: string;
  /** M74 听写中（麦克风录音态 UI）。 */
  dictating?: boolean;
  /** 听写识别中的部分文本（输入框上方实时字幕）。 */
  dictationPartial?: string;
  /** 当前 agent 可用 skill 目录（后端 skill.catalog 事件推送）。 */
  skillCatalog?: SkillCatalogEntry[];
  /** skill 选择器已选中的 slug 列表（chips 区展示）。 */
  selectedSkillSlugs?: string[];
  workspaceMode?: boolean;
  draftSaveFailed?: boolean;
  /** 交给谁；不传 = 不显示 */
  dispatchTarget?: ComposerTarget;
  /** 当前会话归属对象（在非精灵直聊会话中用于回显当前对话者并支持平滑切换其他对象） */
  currentOwner?: CurrentConversationOwner | null;
  /** 正在直接派给编码工具 / 同事 */
  dispatchBusy?: boolean;
}>();

const emit = defineEmits<{
  'update:modelValue': [value: string];
  'update:dialogMode': [value: string];
  'update:modelProvider': [value: string];
  'update:thinkingEffort': [value: string];
  'update:permissionMode': [value: ConversationPermissionMode];
  'remove-attachment': [id: string];
  'replace-attachment': [payload: { id: string; file: File }];
  'pick-file': [];
  voice: [];
  send: [];
  stop: [];
  'enqueue-message': [content: string];
  'paste-file': [file: File];
  'paste-unsupported': [];
  'new-session': [];
  'toggle-skill': [slug: string];
  'clear-skills': [];
  'update:dispatchTarget': [value: ComposerTarget];
  /** 不交给精灵时，发送 = 直接派给选中的编码工具 / 同事 / 团队 */
  dispatch: [];
}>();

const { t } = useI18n();
const modelMenuOpen = ref(false);
const permMenuOpen = ref(false);
const annotatingFile = ref<ChatAttachment | null>(null);

function openImageAnnotator(file: ChatAttachment) {
  annotatingFile.value = file;
}

function onSaveAnnotatedImage(file: File) {
  const target = annotatingFile.value;
  annotatingFile.value = null;
  if (target) {
    emit('replace-attachment', { id: target.id, file });
  }
}

const permissionOptions = computed<
  Array<{
    value: ConversationPermissionMode;
    icon: string;
    title: string;
    shortLabel: string;
    desc: string;
    badge?: string;
  }>
>(() => [
  {
    value: 'ask',
    icon: 'visibility',
    title: t('chat.permission.askTitle', '逐项确认'),
    shortLabel: t('chat.permission.askShort', '逐项确认'),
    desc: t('chat.permission.askDesc', '每次执行命令与工具调用前均需审批。'),
  },
  {
    value: 'default',
    icon: 'lock_outline',
    title: t('chat.permission.defaultTitle', '默认'),
    shortLabel: t('chat.permission.defaultShort', '默认'),
    desc: t('chat.permission.defaultDesc', '敏感操作前询问确认。'),
    badge: t('chat.permission.fromSettings', '继承设置'),
  },
  {
    value: 'auto',
    icon: 'shield',
    title: t('chat.permission.autoTitle', '智能决策'),
    shortLabel: t('chat.permission.autoShort', '智能'),
    desc: t('chat.permission.autoDesc', '自动判断命令风险并决定是否运行。'),
  },
  {
    value: 'trusted',
    icon: 'gpp_maybe',
    title: t('chat.permission.trustedTitle', '全自动'),
    shortLabel: t('chat.permission.trustedShort', '全自动'),
    desc: t('chat.permission.trustedDesc', '无限制自动执行所有命令。'),
  },
]);
const activePermOption = computed(
  () => permissionOptions.value.find((o) => o.value === props.permissionMode) ?? permissionOptions.value[1]!,
);
function onSelectPermission(value: ConversationPermissionMode) {
  emit('update:permissionMode', value);
  permMenuOpen.value = false;
}

const activeProviderOption = computed(() => props.providerOptions.find((o) => o.value === props.modelProvider));
const activeModelLabel = computed(
  () => activeProviderOption.value?.label || props.modelProvider || t('chat.modelProvider'),
);
const activeEffortOptions = computed(() => activeProviderOption.value?.effortOptions ?? []);
const showThinkingSection = computed(() =>
  Boolean(activeProviderOption.value?.supportsThinking && activeEffortOptions.value.length > 0),
);
const activeEffortBadge = computed(() => {
  if (!showThinkingSection.value) return '';
  const val = (props.thinkingEffort ?? '').trim();
  if (!val) return '';
  return activeEffortOptions.value.find((o) => o.value === val)?.label ?? val;
});

function onSelectModelOption(option: ChatProviderOption) {
  emit('update:modelProvider', option.value);
  // 若目标模型支持思考强度，保持弹层打开以便紧接着选择思考强度；否则直接收起
  if (!option.supportsThinking) {
    modelMenuOpen.value = false;
  }
}

/** 选中 slug → catalog entry（chips 显示名称/简介；目录未到时回退 slug） */
const selectedSkillEntries = computed<SkillCatalogEntry[]>(() => {
  const slugs = props.selectedSkillSlugs ?? [];
  const catalog = props.skillCatalog ?? [];
  return slugs.map((slug) => catalog.find((s) => s.slug === slug) ?? { slug, name: '', description: '', tags: [] });
});

const uploading = computed(() => props.attachments.some((file) => file.progress < 1));
const queueFileBlocked = computed(() => Boolean(props.isRunnerActive && props.attachments.length));
const submitDisabled = computed(
  () =>
    props.submitPending ||
    (!props.modelValue.trim() && !props.selectedSkillSlugs?.length) ||
    uploading.value ||
    queueFileBlocked.value ||
    (!props.isRunnerActive && Boolean(props.inputDisabled ?? props.sending)),
);

/** 交给精灵（默认）：沿用原来的模型 / 权限 / 技能与发送 */
const spiritTarget = computed(() => !props.dispatchTarget || props.dispatchTarget.kind === 'spirit');
const followUp = computed(() => spiritTarget.value && Boolean(props.isRunnerActive));
/** 直接派：有话、附件传完、没在派就能发（不受精灵正在回复的影响） */
const sendDisabled = computed(() =>
  spiritTarget.value
    ? submitDisabled.value
    : Boolean(props.dispatchBusy) ||
      !props.modelValue.trim() ||
      uploading.value ||
      (props.dispatchTarget?.kind === 'tool' && !props.dispatchTarget.project),
);

function submit() {
  if (sendDisabled.value) return;
  if (spiritTarget.value) emit('send');
  else emit('dispatch');
}

const contextPressureLevel = computed<'warning' | 'critical' | null>(() => {
  const ratio = props.contextRatio ?? 0;
  const status = props.contextStatus?.trim();
  if (status === 'exceeded' || status === 'critical' || ratio >= 0.8) return 'critical';
  if (status === 'warning' || ratio >= 0.6) return 'warning';
  return null;
});

// 大段粘贴（报错日志、堆栈、JSON）自动转成 .txt 附件，输入框保持清爽；Ctrl/⌘+Shift+V 仍原样贴进输入框
let pasteSeq = 0;
let pasteInline = false;
function acceptsText() {
  if (!props.fileAccept) return true;
  // 逐项看：image/* 这类只收图片的不算；*、*/*、text/*、text/plain、.txt 算
  return props.fileAccept
    .split(',')
    .map((x) => x.trim().toLowerCase())
    .some((x) => x === '*' || x === '*/*' || x.startsWith('text/') || x === '.txt');
}

function handlePaste(event: ClipboardEvent) {
  const items = event.clipboardData?.items;
  const inline = pasteInline;
  pasteInline = false;
  if (!items || props.fileSupported === false) return;

  for (const item of Array.from(items)) {
    if (item.kind === 'file') {
      const file = item.getAsFile();
      if (!file) continue;
      const isImage =
        file.type?.toLowerCase().startsWith('image/') || /\.(png|jpe?g|gif|webp|bmp|svg|heic|heif)$/i.test(file.name);
      if (props.fileAccept && isImage && !props.fileAccept.includes('image/') && !props.fileAccept.includes('*')) {
        event.preventDefault();
        emit('paste-unsupported');
        return;
      }
      event.preventDefault();
      emit('paste-file', file);
      return;
    }
  }
  const text = event.clipboardData?.getData('text/plain') ?? '';
  if (inline || !text || !acceptsText()) return;
  const result = evaluateLargePaste(text, undefined, pasteSeq + 1);
  if (!result.converted || !result.filename) return;
  event.preventDefault();
  pasteSeq += 1;
  emit('paste-file', new File([result.content], result.filename, { type: 'text/plain' }));
  Notify.create({
    type: 'info',
    message: t('chat.paste.converted', { n: result.charLength, name: result.filename }),
    caption: t('chat.paste.keepInline'),
    timeout: 4000,
  });
}

function onPasteShortcut(event: KeyboardEvent) {
  // 浏览器里 Ctrl/⌘+Shift+V 是「粘贴为纯文本」，照样触发 paste：记下来，这一次不转附件
  if ((event.ctrlKey || event.metaKey) && event.shiftKey && event.key.toLowerCase() === 'v') pasteInline = true;
}

function onInputKeydown(event: KeyboardEvent) {
  onPasteShortcut(event);
  if (event.key !== 'Enter' || event.shiftKey || event.isComposing || event.keyCode === 229) return;
  event.preventDefault();
  submit();
}

// 语音按钮双交互：既支持「按住说话，松开即停并填入」（>= 320ms），也支持「轻点一下连续听写，再点停止」（< 320ms）
const VOICE_HOLD_THRESHOLD_MS = 320;
let voicePressAt = 0;
let suppressNextVoiceClick = false;
let voiceClickResetTimer: ReturnType<typeof setTimeout> | null = null;

function clearVoiceClickResetTimer() {
  if (voiceClickResetTimer !== null) {
    clearTimeout(voiceClickResetTimer);
    voiceClickResetTimer = null;
  }
}

function removeVoiceWindowListeners() {
  if (typeof window === 'undefined') return;
  window.removeEventListener('pointerup', finishVoiceHold);
  window.removeEventListener('pointercancel', finishVoiceHold);
}

function finishVoiceHold() {
  removeVoiceWindowListeners();
  if (!voicePressAt) return;
  const heldMs = Date.now() - voicePressAt;
  voicePressAt = 0;
  clearVoiceClickResetTimer();
  voiceClickResetTimer = setTimeout(() => {
    suppressNextVoiceClick = false;
    voiceClickResetTimer = null;
  }, 120);
  if (heldMs >= VOICE_HOLD_THRESHOLD_MS && props.dictating) {
    emit('voice');
  }
}

function onVoicePointerDown(event: PointerEvent) {
  if (event.button !== 0) return;
  // 已处于连续听写态时，交由 click 停止录音即可
  if (props.dictating) return;
  clearVoiceClickResetTimer();
  voicePressAt = Date.now();
  suppressNextVoiceClick = true;
  if (typeof window !== 'undefined') {
    window.addEventListener('pointerup', finishVoiceHold);
    window.addEventListener('pointercancel', finishVoiceHold);
  }
  emit('voice');
}

function onVoiceButtonClick() {
  if (suppressNextVoiceClick) {
    suppressNextVoiceClick = false;
    clearVoiceClickResetTimer();
    return;
  }
  emit('voice');
}

onBeforeUnmount(() => {
  clearVoiceClickResetTimer();
  removeVoiceWindowListeners();
});
</script>

<style scoped lang="sass">
.chat-composer
  padding: 0 var(--nt-space-3) 2px

.composer-pressure-pill
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  margin-bottom: var(--nt-space-2)
  padding: 5px var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  border: 1px solid color-mix(in srgb, var(--nt-warn) 36%, transparent)
  background: color-mix(in srgb, var(--nt-warn) 10%, var(--nt-bg-2))
  color: var(--nt-warn)
  font-size: var(--nt-fs-caption)
  line-height: 1.4

  &--critical
    border-color: color-mix(in srgb, var(--nt-danger) 42%, transparent)
    background: color-mix(in srgb, var(--nt-danger) 10%, var(--nt-bg-2))
    color: var(--nt-danger)

.composer-pressure-pill__text
  flex: 1
  min-width: 0

.composer-pressure-pill__act
  color: inherit
  font-size: var(--nt-fs-caption)
  font-weight: 600

.composer-card
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
  padding: 6px var(--nt-space-3) 4px
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-l)
  background: var(--nt-glass-panel), var(--nt-bg-2)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight), 0 4px 16px color-mix(in srgb, var(--nt-shell) 45%, transparent)
  transition: border-color var(--nt-transition), box-shadow var(--nt-transition), background-color var(--nt-transition)

  &:hover
    border-color: var(--nt-border-2)

  &:focus-within
    border-color: var(--nt-accent-border)
    box-shadow: inset 0 1px 0 var(--nt-glass-highlight), var(--nt-glow-soft), 0 6px 20px color-mix(in srgb, var(--nt-shell) 50%, transparent)

  &--running
    border-color: color-mix(in srgb, var(--nt-run) 42%, var(--nt-border-1))

.composer-context-row
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-1)
  max-height: 72px
  overflow-y: auto

.chat-file-tile
  gap: 6px
  max-width: 240px
  height: 28px
  padding: 0 var(--nt-space-1) 0 var(--nt-space-2)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)
  background: var(--nt-tile-bg)
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  transition: border-color var(--nt-transition), background-color var(--nt-transition)

  &--image
    padding-left: 4px

    &:hover
      border-color: var(--nt-accent-border)
      background: var(--nt-tile-hover)

.chat-file-tile__preview-btn
  display: inline-flex
  align-items: center
  gap: 6px
  min-width: 0
  flex: 1
  height: 100%
  padding: 0
  border: 0
  background: transparent
  color: inherit
  font: inherit
  cursor: pointer
  text-align: left

.chat-file-tile__thumb
  width: 20px
  height: 20px
  border-radius: 4px
  object-fit: cover
  flex: none
  border: 1px solid var(--nt-border-0)

.chat-file-tile__ico
  color: var(--nt-accent)
  flex: none

.chat-file-tile__del
  color: var(--nt-text-3)

  &:hover
    color: var(--nt-text-0)

.dictation-bar
  gap: var(--nt-space-2)
  padding: 4px var(--nt-space-2)
  border-radius: var(--nt-radius-s)
  background: color-mix(in srgb, var(--nt-danger) 10%, transparent)
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)

.dictation-bar__dot
  flex: none
  width: 8px
  height: 8px
  border-radius: var(--nt-radius-pill)
  background: var(--nt-danger)
  animation: dictation-pulse 1.2s ease-in-out infinite

.dictation-bar__stop
  display: inline-flex
  align-items: center
  gap: 3px
  flex: none
  margin-left: auto
  padding: 2px 8px
  border: 1px solid color-mix(in srgb, var(--nt-danger) 42%, transparent)
  border-radius: var(--nt-radius-pill)
  background: color-mix(in srgb, var(--nt-danger) 14%, transparent)
  color: var(--nt-danger)
  font-size: var(--nt-fs-micro)
  font-weight: 500
  cursor: pointer
  transition: background-color var(--nt-transition)

  &:hover
    background: color-mix(in srgb, var(--nt-danger) 24%, transparent)

@keyframes dictation-pulse
  0%, 100%
    opacity: 1
  50%
    opacity: 0.3

@media (prefers-reduced-motion: reduce)
  .dictation-bar__dot
    animation: none

:global(html[data-motion='reduced']) .dictation-bar__dot,
:global(html[data-visual-quality='eco']) .dictation-bar__dot
  animation: none

// 输入框本身不要任何底色 / 下划线：边界由外面的圆角框给
.composer-input :deep(.q-field__control)
  min-height: 0
  padding: 0
  background: none

.composer-input :deep(.q-field__control::before),
.composer-input :deep(.q-field__control::after)
  display: none

.composer-input :deep(.q-field__native)
  min-height: 28px
  padding: 2px 2px
  color: var(--nt-text-0)
  font-size: var(--nt-fs-body)
  line-height: 1.6
  overflow-y: auto !important
  scrollbar-width: thin

  &::placeholder
    color: var(--nt-text-3)

.composer-warn
  display: inline-flex
  align-items: center
  gap: 5px
  margin: 0
  color: var(--nt-warn)
  font-size: var(--nt-fs-caption)

.composer-toolbar
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  min-width: 0
  padding-top: 0
  // 子组件（交给谁 / 工具胶囊）按工具行宽度收起次要文字
  container-type: inline-size
  container-name: composer-toolbar

.composer-toolbar__left,
.composer-toolbar__telemetry,
.composer-toolbar__actions
  display: inline-flex
  align-items: center
  gap: 4px
  min-width: 0

.composer-toolbar__left
  flex: 0 1 auto

.composer-toolbar__telemetry
  flex: 0 1 auto
  overflow: hidden

.composer-toolbar__actions
  flex: none

.composer-toolbar__gap
  flex: 1
  min-width: var(--nt-space-2)

.composer-tool,
.composer-toolbar :deep(.skill-picker__btn)
  width: 26px
  min-width: 26px
  height: 26px
  min-height: 26px
  border-radius: var(--nt-radius-pill)
  color: var(--nt-text-2)
  transition: background-color var(--nt-transition), color var(--nt-transition)

  &:hover
    background: var(--nt-tile-hover)
    color: var(--nt-text-0)

.composer-tool--recording
  background: color-mix(in srgb, var(--nt-danger) 14%, transparent)
  color: var(--nt-danger)

.composer-perm-btn__ico
  flex: none
  color: var(--nt-text-2)

.composer-perm-btn--ask .composer-perm-btn__ico
  color: var(--nt-info)

.composer-perm-btn--auto .composer-perm-btn__ico
  color: var(--nt-accent)

.composer-perm-btn--trusted .composer-perm-btn__ico
  color: var(--nt-warn)

// 同心收尾发送圆钮（视觉 26×26px 与观测/语音图标等大，透明外扩热区 ≥44px）
.composer-send
  position: relative
  width: 26px
  min-width: 26px
  height: 26px
  min-height: 26px
  border-radius: var(--nt-radius-pill) !important
  border: 1px solid var(--nt-border-1)
  background: var(--nt-tile-bg)
  color: var(--nt-text-3)
  transition: background-color var(--nt-transition), border-color var(--nt-transition), color var(--nt-transition), box-shadow var(--nt-transition), transform var(--nt-transition)

  &::after
    content: ''
    position: absolute
    inset: -9px -1px

  &--ready
    border-color: var(--nt-accent)
    background: var(--nt-accent)
    color: var(--nt-on-accent)

    &:hover
      box-shadow: var(--nt-glow-accent)
      transform: translateY(-1px)

    &:active
      transform: translateY(0)

.composer-stop
  position: relative
  width: 26px
  min-width: 26px
  height: 26px
  min-height: 26px
  border-radius: var(--nt-radius-pill) !important
  border: 1px solid color-mix(in srgb, var(--nt-danger) 55%, transparent)
  background: color-mix(in srgb, var(--nt-danger) 14%, transparent)
  color: var(--nt-danger)
  transition: background-color var(--nt-transition), border-color var(--nt-transition), color var(--nt-transition), box-shadow var(--nt-transition)

  &::after
    content: ''
    position: absolute
    inset: -9px -1px

  &:hover
    border-color: var(--nt-danger)
    background: var(--nt-danger)
    color: var(--nt-on-accent)
    box-shadow: var(--nt-glow-danger)

@media (max-width: 720px)
  .composer-model-btn
    max-width: 130px
</style>

<style lang="sass">
// 胶囊按钮（模型 / 权限 / 交给谁 / 项目共用，子组件也用，所以放在非 scoped 块）
// 模型选择按钮：默认无底色无边框仅显名称，悬停/展开浮现两头圆形柔和背景
.composer-model-btn
  display: inline-flex
  align-items: center
  gap: 4px
  min-width: 0
  max-width: 220px
  height: 28px
  padding: 0 var(--nt-space-2)
  border: none
  border-radius: var(--nt-radius-pill)
  background: transparent
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  font-weight: 500
  line-height: 1
  cursor: pointer
  transition: background-color var(--nt-transition), color var(--nt-transition)

  &:hover,
  &:focus-visible,
  &--open
    background: var(--nt-tile-hover)
    color: var(--nt-text-0)
    outline: none

  &:focus-visible
    box-shadow: 0 0 0 2px var(--nt-focus-ring)

.composer-model-btn__name
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.composer-model-btn__effort
  flex: none
  color: var(--nt-ai)
  font-size: var(--nt-fs-micro)
  white-space: nowrap

.composer-model-btn__arrow
  flex: none
  color: var(--nt-text-3)
  transition: transform var(--nt-transition), color var(--nt-transition)

.composer-model-btn--open .composer-model-btn__arrow
  transform: rotate(180deg)
  color: var(--nt-text-1)

.composer-model-menu
  background: transparent !important
  box-shadow: none !important

.composer-model-popover
  width: min(calc(100vw - 24px), 300px)
  max-height: 340px
  display: flex
  flex-direction: column
  overflow: hidden
  background: var(--nt-glass-bg)
  backdrop-filter: var(--nt-glass-filter)
  border: 1px solid var(--nt-glass-border)
  border-radius: var(--nt-radius-l)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight), var(--nt-shadow-depth)

.composer-effort-box
  flex: none
  padding: var(--nt-space-2) var(--nt-space-3)
  border-bottom: 1px solid var(--nt-border-0)
  background: var(--nt-tile-bg)

.composer-effort-box__head
  display: flex
  align-items: center
  gap: 5px
  margin-bottom: 6px
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  font-weight: 600

  .q-icon
    color: var(--nt-ai)

.composer-effort-pills
  display: flex
  align-items: center
  gap: 4px
  padding: 2px
  border-radius: var(--nt-radius-pill)
  background: var(--nt-tab-track-bg)
  border: 1px solid var(--nt-tab-track-border)

.composer-effort-pill
  flex: 1
  height: 24px
  padding: 0 6px
  border: 1px solid transparent
  border-radius: var(--nt-radius-pill)
  background: transparent
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  font-weight: 500
  white-space: nowrap
  cursor: pointer
  transition: background-color var(--nt-transition), border-color var(--nt-transition), color var(--nt-transition)

  &:hover
    color: var(--nt-text-0)

  &--on
    background: var(--nt-tab-active-bg)
    border-color: var(--nt-tab-active-border)
    color: var(--nt-text-0)

.composer-model-list
  flex: 1
  overflow-y: auto
  padding: var(--nt-space-1)

.composer-model-item
  min-height: 36px
  border-radius: var(--nt-radius-m)
  padding: 4px var(--nt-space-2)

  &.q-item--active
    background: var(--nt-accent-soft)
    color: var(--nt-text-0)

.composer-model-item__name
  display: flex
  align-items: center
  gap: 5px
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 500

.composer-model-item__think
  color: var(--nt-ai)
  flex: none

.composer-model-item__cap
  color: var(--nt-text-3) !important
  font-size: var(--nt-fs-micro)
  font-family: var(--nt-font-mono)

.composer-model-item__check
  color: var(--nt-accent)

.composer-perm-popover
  width: min(calc(100vw - 24px), 312px)
  padding: var(--nt-space-2)
  background: var(--nt-glass-bg)
  backdrop-filter: var(--nt-glass-filter)
  border: 1px solid var(--nt-glass-border)
  border-radius: var(--nt-radius-l)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight), var(--nt-shadow-depth)

.composer-perm-popover__head
  display: flex
  align-items: center
  gap: 5px
  padding: 2px var(--nt-space-2) var(--nt-space-2)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  font-weight: 500

.composer-perm-list
  display: flex
  flex-direction: column
  gap: 2px

.composer-perm-row
  display: flex
  align-items: center
  gap: var(--nt-space-3)
  width: 100%
  padding: 8px var(--nt-space-2)
  border: 1px solid transparent
  border-radius: var(--nt-radius-m)
  background: transparent
  color: var(--nt-text-1)
  text-align: left
  cursor: pointer
  transition: background-color var(--nt-transition), border-color var(--nt-transition)

  &:hover
    background: var(--nt-tile-hover)

  &--on
    background: var(--nt-accent-soft)
    border-color: color-mix(in srgb, var(--nt-accent-border) 50%, transparent)

.composer-perm-row__ico
  flex: none
  color: var(--nt-text-2)

.composer-perm-row--on .composer-perm-row__ico
  color: var(--nt-text-0)

.composer-perm-row__body
  display: flex
  flex-direction: column
  gap: 2px
  flex: 1
  min-width: 0

.composer-perm-row__top
  display: flex
  align-items: center
  gap: 6px

.composer-perm-row__title
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 600
  line-height: 1.35

.composer-perm-row__badge
  display: inline-flex
  align-items: center
  gap: 3px
  padding: 1px 6px
  border-radius: var(--nt-radius-pill)
  background: var(--nt-tile-hover)
  border: 1px solid var(--nt-border-0)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  font-weight: 400
  line-height: 1.3

.composer-perm-row__desc
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  line-height: 1.4

.composer-perm-row__check
  flex: none
  color: var(--nt-accent)
</style>
