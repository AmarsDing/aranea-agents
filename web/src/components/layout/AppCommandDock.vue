<template>
  <!--
    全局底部指令与对话舱：
    平时收成贴在底边正中的半圆按钮；点开浮起一条蓝图毛玻璃胶囊条（不挤占页面高度）。
    支持两种无缝切换的模式：
    1. 「对话」（默认）：原地向上展开轻量毛玻璃对话舱，自动恢复上次对话记录，支持紧凑切换历史对话、小按钮新建/删除对话、切 Agent、复制结论与一键「转为任务」；
    2. 「派任务」：一句话记进我的任务，「@某 Agent」建好即派，「记：…」记随手笔记。
    发送键采用 32×32px 同心收尾圆座 + 光学居中线性纸飞机矢量，空态克制微凹、输入后实色点亮。
  -->
  <div class="app-dock" @keydown.esc.stop="onEscape">
    <Transition name="app-dock">
      <section
        v-if="open"
        ref="panelEl"
        class="app-dock__panel"
        :class="{
          'app-dock__panel--drag': dragging,
          'app-dock__panel--card': showChatPod || files.length > 0,
          'app-dock__panel--active': isEngaged,
          'app-dock__panel--conversing': isConversing,
        }"
        tabindex="-1"
        :aria-label="t('shell.nav.dock')"
        @focusin="onPanelFocusIn"
        @focusout="onPanelFocusOut"
        @dragenter.prevent="onDragEnter"
        @dragover.prevent
        @dragleave="onDragLeave"
        @drop.prevent="onDrop"
      >
        <!-- 原地向上浮起的轻量对话舱 -->
        <div v-if="showChatPod" class="app-dock__chat" role="region" :aria-label="t('shell.nav.dockChatPanel')">
          <header class="app-dock__chat-head">
            <!-- 切换对话对象（统一使用全站公共 AppTargetPickerPopover 级联面板） -->
            <button
              type="button"
              class="app-dock__agent-btn"
              data-test="dock-chat-target-btn"
              :aria-label="t('shell.nav.dockChatSwitchAgent')"
            >
              <img
                v-if="chat.currentTarget.value?.kind === 'tool' && chat.currentTarget.value.icon"
                :src="chat.currentTarget.value.icon"
                alt=""
                class="app-dock__agent-logo"
              />
              <q-icon
                v-else-if="isSpiritTarget(chat.currentTarget.value)"
                name="auto_awesome"
                size="14px"
                class="app-dock__agent-badge"
                aria-hidden="true"
              />
              <q-icon
                v-else-if="chat.currentTarget.value?.kind === 'flow'"
                name="account_tree"
                size="14px"
                class="app-dock__agent-badge"
                aria-hidden="true"
              />
              <q-icon
                v-else-if="chat.currentTarget.value?.kind === 'team'"
                name="groups"
                size="14px"
                class="app-dock__agent-badge"
                aria-hidden="true"
              />
              <span v-else class="app-dock__agent-badge" aria-hidden="true">◆</span>
              <span class="app-dock__agent-name">{{ activeAgentName }}</span>
              <q-icon name="expand_more" size="14px" aria-hidden="true" />
              <q-menu
                v-model="chatTargetMenuOpen"
                anchor="top left"
                self="bottom left"
                :offset="[0, 6]"
                class="tk-pick"
                @before-show="onChatTargetMenuShow"
                @hide="onChatTargetMenuHide"
              >
                <AppTargetPickerPopover
                  ref="chatPickerRef"
                  :selected-key="activeChatTargetKey"
                  :project="activeToolProject"
                  @pick="onPickTarget"
                />
              </q-menu>
            </button>

            <AppSelect
              v-if="chat.currentTarget.value?.kind === 'tool' && codingProjects.length > 0"
              size="xs"
              icon="folder_open"
              class="app-dock__proj-select"
              :model-value="activeToolProject"
              :options="codingProjectOptions"
              :aria-label="t('taskBoard.createDialog.projectLabel')"
              :searchable="codingProjects.length >= 6"
              @update:model-value="onToolProjectPick"
              @menu-show="onMenuShow"
              @menu-hide="onMenuHide"
            />

            <!-- 紧凑历史对话切换下拉（点击切回旧对话，行内小 × 可单条删除） -->
            <button
              v-if="chat.recentSessions.value.length > 0"
              type="button"
              class="app-dock__hist-btn"
              :aria-label="t('shell.nav.dockChatHistory')"
              @click="void chat.ensureHydrated()"
            >
              <q-icon name="history" size="14px" aria-hidden="true" />
              <span class="app-dock__hist-title">{{ currentSessionLabel }}</span>
              <span v-if="chat.recentSessions.value.length > 1" class="app-dock__hist-count">
                {{ chat.recentSessions.value.length }}
              </span>
              <q-icon name="expand_more" size="13px" aria-hidden="true" />
              <q-menu
                anchor="top left"
                self="bottom left"
                max-height="220px"
                :offset="[0, 6]"
                class="app-dock__hist-menu"
                @show="onMenuShow"
                @hide="onMenuHide"
              >
                <q-list dense class="app-dock__menu-list">
                  <q-item
                    v-for="s in chat.recentSessions.value"
                    :key="s.id"
                    v-close-popup
                    clickable
                    :active="s.id === chat.sessionId.value"
                    @click="onSwitchSession(s.id)"
                  >
                    <q-item-section>
                      <q-item-label class="ellipsis">{{ s.title || t('shell.nav.dockChatUntitled') }}</q-item-label>
                    </q-item-section>
                    <q-item-section side>
                      <button
                        type="button"
                        class="app-dock__hist-del"
                        :aria-label="t('shell.nav.dockChatDeleteItem')"
                        @click.stop="onDeleteSession(s.id)"
                      >
                        <q-icon name="close" size="12px" aria-hidden="true" />
                      </button>
                    </q-item-section>
                  </q-item>
                </q-list>
              </q-menu>
            </button>

            <span
              v-if="chat.streaming.value"
              class="app-dock__chat-state app-dock__chat-state--live"
              aria-live="polite"
            >
              <span class="app-dock__state-dot" aria-hidden="true" />
              <span>{{ t('shell.nav.dockChatStreaming') }}</span>
            </span>

            <!-- 右侧小图标操作簇：新建对话 / 删除对话 / 转为任务 / 全屏打开 / 收起，统一 26×26px 不占空间 -->
            <div class="app-dock__chat-acts">
              <button
                type="button"
                class="app-dock__head-icon"
                data-test="dock-chat-new"
                :aria-label="t('shell.nav.dockChatNew')"
                @click="onNewChat"
              >
                <q-icon name="add" size="16px" aria-hidden="true" />
                <q-tooltip>{{ t('shell.nav.dockChatNew') }}</q-tooltip>
              </button>
              <button
                v-if="chat.sessionId.value || chat.messages.value.length"
                type="button"
                class="app-dock__head-icon app-dock__head-icon--danger"
                data-test="dock-chat-delete"
                :aria-label="t('shell.nav.dockChatDelete')"
                @click="onDeleteCurrentChat"
              >
                <q-icon name="delete_outline" size="15px" aria-hidden="true" />
                <q-tooltip>{{ t('shell.nav.dockChatDelete') }}</q-tooltip>
              </button>
              <button
                v-if="chat.messages.value.length"
                type="button"
                class="app-dock__head-icon app-dock__head-icon--accent"
                data-test="dock-chat-to-task"
                :aria-label="t('shell.nav.dockChatToTask')"
                @click="convertToTask()"
              >
                <q-icon name="assignment_turned_in" size="15px" aria-hidden="true" />
                <q-tooltip>{{ t('shell.nav.dockChatToTaskTip') }}</q-tooltip>
              </button>
              <button
                type="button"
                class="app-dock__head-icon"
                :aria-label="t('shell.nav.dockChatOpenFull')"
                @click="openFullChat"
              >
                <q-icon name="open_in_new" size="15px" aria-hidden="true" />
                <q-tooltip>{{ t('shell.nav.dockChatOpenFull') }}</q-tooltip>
              </button>
              <button
                type="button"
                class="app-dock__head-icon"
                data-test="dock-chat-minimize"
                :aria-label="t('shell.nav.dockChatToggleHide')"
                @click="minimizeChatPod"
              >
                <q-icon name="remove" size="16px" aria-hidden="true" />
                <q-tooltip>{{ t('shell.nav.dockChatToggleHide') }}</q-tooltip>
              </button>
            </div>
          </header>

          <div ref="chatBodyEl" class="app-dock__chat-body" @scroll="onChatScroll">
            <!-- 空白欢迎与快捷起手式 -->
            <div v-if="!chat.messages.value.length" class="app-dock__chat-empty">
              <div class="app-dock__empty-lead">
                <span class="app-dock__ai-seat" aria-hidden="true">◆</span>
                <div class="app-dock__empty-copy">
                  <strong>{{ t('shell.nav.dockChatEmptyTitle', { name: activeAgentName }) }}</strong>
                  <p>{{ t('shell.nav.dockChatEmptySub') }}</p>
                </div>
              </div>
              <div class="app-dock__starters">
                <button
                  v-for="prompt in starterPrompts"
                  :key="prompt"
                  type="button"
                  class="app-dock__starter"
                  @click="sendQuickPrompt(prompt)"
                >
                  {{ prompt }}
                </button>
              </div>
            </div>

            <!-- 多轮流式对话记录 -->
            <div v-else class="app-dock__msg-list" aria-live="polite">
              <article
                v-for="msg in chat.messages.value"
                :key="msg.id"
                class="app-dock__msg"
                :class="`app-dock__msg--${msg.role}`"
              >
                <template v-if="msg.role === 'user'">
                  <div class="app-dock__user-bubble">
                    <p class="app-dock__user-text">{{ msg.content }}</p>
                    <ul v-if="msg.files.length" class="app-dock__msg-files">
                      <li v-for="fname in msg.files" :key="fname">{{ fname }}</li>
                    </ul>
                  </div>
                </template>

                <template v-else>
                  <span class="app-dock__ai-seat" aria-hidden="true">◆</span>
                  <div class="app-dock__ai-main">
                    <div v-if="msg.activeTool" class="app-dock__step-pill app-dock__step-pill--tool">
                      <span class="app-dock__state-dot" aria-hidden="true" />
                      <span>{{ t('shell.nav.dockChatTool', { tool: msg.activeTool }) }}</span>
                    </div>
                    <div
                      v-else-if="msg.thinking || (msg.status === 'streaming' && !msg.content)"
                      class="app-dock__step-pill"
                    >
                      <span aria-hidden="true">◆</span>
                      <span class="app-dock__step-text">{{ msg.thinking || t('shell.nav.dockChatThinking') }}</span>
                    </div>

                    <!-- eslint-disable-next-line vue/no-v-html -- sanitized via DOMPurify in renderChatMarkdown -->
                    <div v-if="msg.html" class="app-dock__ai-md chat-message-prose" v-html="msg.html" />

                    <div v-if="msg.status === 'error'" class="app-dock__ai-err" role="alert">
                      <span>{{ msg.errorMessage || t('shell.nav.dockChatSendFailed') }}</span>
                      <button type="button" class="app-dock__msg-act" @click="chat.retryLast()">
                        <q-icon name="refresh" size="14px" aria-hidden="true" />
                        <span>{{ t('shell.nav.dockChatRetry') }}</span>
                      </button>
                    </div>

                    <div v-if="msg.status === 'done' && msg.content" class="app-dock__msg-bar">
                      <button
                        type="button"
                        class="app-dock__msg-act"
                        :class="{ 'app-dock__msg-act--ok': copiedId === msg.id }"
                        :aria-label="copiedId === msg.id ? t('shell.nav.dockChatCopied') : t('shell.nav.dockChatCopy')"
                        @click="copyReply(msg.id, msg.content)"
                      >
                        <q-icon :name="copiedId === msg.id ? 'check' : 'content_copy'" size="13px" aria-hidden="true" />
                        <span>{{
                          copiedId === msg.id ? t('shell.nav.dockChatCopied') : t('shell.nav.dockChatCopy')
                        }}</span>
                      </button>
                      <button type="button" class="app-dock__msg-act" @click="convertToTask(msg.content)">
                        <q-icon name="assignment_turned_in" size="13px" aria-hidden="true" />
                        <span>{{ t('shell.nav.dockChatToTask') }}</span>
                      </button>
                    </div>
                  </div>
                </template>
              </article>
            </div>
          </div>
        </div>

        <!-- 待发送附件缩略图行 -->
        <ul v-if="files.length" class="app-dock__files" :aria-label="t('shell.nav.dockFiles', { n: files.length })">
          <li
            v-for="(item, index) in files"
            :key="item.key"
            class="app-dock__file"
            :class="{ 'app-dock__file--img': item.url }"
            :title="`${item.file.name} · ${fileSize(item.file.size)}`"
          >
            <img v-if="item.url" :src="item.url" alt="" />
            <template v-else>
              <q-icon :name="fileIcon(item.file.name, item.file.type)" size="14px" aria-hidden="true" />
              <span class="app-dock__file-name">{{ item.file.name }}</span>
            </template>
            <button
              type="button"
              class="app-dock__file-x"
              :aria-label="t('taskBoard.composer.remove', { name: item.file.name })"
              @click="removeFile(index)"
            >
              <q-icon name="close" size="12px" aria-hidden="true" />
            </button>
          </li>
        </ul>

        <!-- 底部胶囊输入主条：左端同心分段器 | 附件 | 输入框 | 展开面板 | 收起 | 右端同心发送圆钮 -->
        <form class="app-dock__form" @submit.prevent="send">
          <div class="app-dock__modes" role="group" :aria-label="t('shell.nav.dock')">
            <button
              type="button"
              class="app-dock__mode-btn"
              :class="{ 'app-dock__mode-btn--active': mode === 'chat' }"
              data-test="dock-mode-chat"
              :aria-pressed="mode === 'chat'"
              @click="onChatModeClick"
            >
              <q-icon name="chat_bubble_outline" size="14px" aria-hidden="true" />
              <span>{{ t('shell.nav.dockModeChat') }}</span>
              <span v-if="chat.streaming.value && !showChatPod" class="app-dock__mode-dot" aria-hidden="true" />
              <q-tooltip :delay="200">{{ t('shell.nav.dockModeChatTip') }}</q-tooltip>
            </button>
            <button
              type="button"
              class="app-dock__mode-btn"
              :class="{ 'app-dock__mode-btn--active': mode === 'task' }"
              data-test="dock-mode-task"
              :aria-pressed="mode === 'task'"
              @click="setMode('task')"
            >
              <q-icon name="bolt" size="14px" aria-hidden="true" />
              <span>{{ t('shell.nav.dockModeTask') }}</span>
              <q-tooltip :delay="200">{{ t('shell.nav.dockModeTaskTip') }}</q-tooltip>
            </button>
          </div>

          <button
            type="button"
            class="app-dock__icon-btn app-dock__tool"
            :aria-label="t('taskBoard.composer.attach')"
            :disabled="busy"
            @click="fileEl?.click()"
          >
            <q-icon name="attach_file" size="18px" aria-hidden="true" />
            <q-tooltip>{{ t('taskBoard.composer.attach') }}</q-tooltip>
          </button>

          <input
            ref="inputEl"
            v-model="text"
            type="text"
            autocomplete="off"
            :placeholder="inputPlaceholder"
            :aria-label="inputPlaceholder"
            :disabled="busy"
            @paste="onPaste"
            @focus="onInputFocus"
          />

          <div class="app-dock__assign-wrap">
            <button
              type="button"
              class="app-dock__icon-btn app-dock__tool app-dock__assign"
              :class="{ 'app-dock__assign--picked': mode === 'task' && Boolean(taskAssignee) }"
              data-test="dock-handoff-btn"
              :aria-label="
                mode === 'task' && taskAssignee
                  ? t('shell.nav.dockAssignedTo', { name: taskAssignee.name })
                  : t('shell.nav.dockAssign')
              "
              :disabled="busy"
            >
              <svg
                class="app-dock__handover-svg"
                viewBox="0 0 20 20"
                width="18"
                height="18"
                fill="none"
                aria-hidden="true"
              >
                <circle cx="7.6" cy="6.4" r="2.7" stroke="currentColor" stroke-width="1.6" />
                <path
                  d="M2.8 16.2C3.1 13.5 5.1 11.8 7.6 11.8C8.8 11.8 9.9 12.1 10.7 12.7M12.2 13.6H17.4M17.4 13.6L15.2 11.4M17.4 13.6L15.2 15.8"
                  stroke="currentColor"
                  stroke-width="1.6"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                />
              </svg>
              <span v-if="mode === 'task' && taskAssignee" class="app-dock__assign-name">
                {{ isSpiritTarget(taskAssignee) ? t('chat.to.spirit') : taskAssignee.name }}
              </span>
              <q-tooltip v-if="!handoffMenuOpen">
                {{
                  mode === 'task' && taskAssignee
                    ? t('shell.nav.dockAssignedTo', { name: taskAssignee.name })
                    : t('shell.nav.dockAssign')
                }}
              </q-tooltip>

              <q-menu
                v-model="handoffMenuOpen"
                anchor="top right"
                self="bottom right"
                :offset="[0, 8]"
                class="tk-pick"
                @before-show="onHandoffMenuShow"
                @hide="onHandoffMenuHide"
              >
                <AppTargetPickerPopover
                  ref="handoffPickerRef"
                  :selected-key="handoffSelectedKey"
                  :project="handoffProject"
                  @pick="onPickHandoffTarget"
                />
              </q-menu>
            </button>

            <button
              v-if="mode === 'task' && taskAssignee"
              type="button"
              class="app-dock__assign-clear"
              data-test="dock-handoff-clear"
              :aria-label="t('shell.nav.dockAssignClear')"
              @click.stop="taskAssignee = null"
            >
              <q-icon name="close" size="12px" aria-hidden="true" />
              <q-tooltip>{{ t('shell.nav.dockAssignClear') }}</q-tooltip>
            </button>
          </div>

          <button
            type="button"
            class="app-dock__icon-btn app-dock__collapse"
            :aria-label="t('shell.nav.dockCollapse')"
            @click="collapse(true)"
          >
            <q-icon name="expand_more" size="18px" aria-hidden="true" />
            <q-tooltip>{{ t('shell.nav.dockCollapse') }}</q-tooltip>
          </button>

          <!-- 流式生成中：原位切换为停止按钮 -->
          <button
            v-if="mode === 'chat' && chat.streaming.value"
            type="button"
            class="app-dock__send app-dock__send--stop"
            :aria-label="t('shell.nav.dockStop')"
            @click="chat.stopChat()"
          >
            <svg class="app-dock__stop-svg" viewBox="0 0 20 20" width="16" height="16" fill="none" aria-hidden="true">
              <rect x="5" y="5" width="10" height="10" rx="2" fill="currentColor" />
            </svg>
            <q-tooltip>{{ t('shell.nav.dockStop') }}</q-tooltip>
          </button>

          <!-- 常态 / 就绪态发送按钮：32×32px 同心圆座 + 光学居中斜飞纸飞机矢量 -->
          <button
            v-else
            type="submit"
            class="app-dock__send"
            :class="{ 'app-dock__send--ready': canSend, 'app-dock__send--busy': busy }"
            :aria-label="sendTip"
            :disabled="!canSend || busy"
          >
            <span v-if="busy" class="app-dock__spinner" aria-hidden="true" />
            <svg
              v-else
              class="app-dock__plane"
              viewBox="0 0 20 20"
              width="18"
              height="18"
              fill="none"
              aria-hidden="true"
            >
              <path
                d="M17.2 2.8L9.1 10.9M17.2 2.8L11.9 17.4L9.1 10.9L2.6 8.1L17.2 2.8Z"
                stroke="currentColor"
                stroke-width="1.65"
                stroke-linecap="round"
                stroke-linejoin="round"
              />
            </svg>
            <q-tooltip>{{ sendTip }}</q-tooltip>
          </button>
        </form>

        <p v-if="dragging" class="app-dock__drop" aria-hidden="true">{{ t('taskBoard.composer.dropHint') }}</p>
        <input
          ref="fileEl"
          type="file"
          multiple
          class="app-dock__picker"
          tabindex="-1"
          aria-hidden="true"
          @change="onPick"
        />
      </section>
    </Transition>

    <button
      v-show="!open"
      ref="tabEl"
      type="button"
      class="app-dock__tab"
      :aria-label="t('shell.nav.dock')"
      :title="t('shell.nav.dock')"
      @click="expand()"
    >
      <q-icon name="bolt" size="20px" aria-hidden="true" />
      <span v-if="chat.streaming.value" class="app-dock__tab-live" aria-hidden="true" />
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import { useDockChat } from '../../features/chat/useDockChat';
import { openAssign } from '../../features/conversations/assign';
import { SPIRIT_AGENT_KEY } from '../../features/spirit/types';
import { fileIcon, fileSize } from '../../features/tasks/board';
import { acceptFiles, OPEN_DOCK_EVENT, quickAdd, quickAddPlan } from '../../features/tasks/quickAdd';
import { useDispatchCatalog } from '../../features/tasks/useDispatchCatalog';
import { useTaskDispatch } from '../../features/tasks/useTaskDispatch';
import { recipientRef, type Recipient } from '../../features/today/command';
import AppSelect, { type AppSelectOption } from '../common/AppSelect.vue';
import AppTargetPickerPopover from '../common/AppTargetPickerPopover.vue';

const STORE_KEY = 'aranea.dock.open';
const MODE_KEY = 'aranea.dock.mode.v2';
export type DockMode = 'chat' | 'task';

const { t } = useI18n();
const $q = useQuasar();
const router = useRouter();
const { recipients, ensureRecipients, dispatch } = useTaskDispatch();
const { catalog, ensureCatalog } = useDispatchCatalog();

const chat = useDockChat({
  recipients,
  ensureRecipients,
  fallbackErrorText: () => t('shell.nav.dockChatSendFailed'),
  noAgentText: () => t('shell.nav.dockChatNoAgent'),
});

function readOpen(): boolean {
  try {
    return window.localStorage.getItem(STORE_KEY) === '1';
  } catch {
    return false;
  }
}

function readMode(): DockMode {
  try {
    return window.localStorage.getItem(MODE_KEY) === 'chat' ? 'chat' : 'task';
  } catch {
    return 'task';
  }
}

const open = ref(readOpen());
const mode = ref<DockMode>(readMode());
const text = ref('');
const taskAssignee = ref<Recipient | null>(null);
const chatTargetMenuOpen = ref(false);
const handoffMenuOpen = ref(false);
const files = ref<{ key: string; file: File; url: string }[]>([]);
const busy = ref(false);
const dragging = ref(false);
const panelFocused = ref(false);
const menuOpenCount = ref(0);
const copiedId = ref('');
const stickBottom = ref(true);

const panelEl = ref<HTMLElement | null>(null);
const inputEl = ref<HTMLInputElement | null>(null);
const tabEl = ref<HTMLButtonElement | null>(null);
const fileEl = ref<HTMLInputElement | null>(null);
const chatBodyEl = ref<HTMLElement | null>(null);
const chatPickerRef = ref<{ focusSearch: () => void; closeFlyoutNow: () => void } | null>(null);
const handoffPickerRef = ref<{ focusSearch: () => void; closeFlyoutNow: () => void } | null>(null);

let dragDepth = 0;
let copyTimer: ReturnType<typeof setTimeout> | null = null;

const showChatPod = computed(() => mode.value === 'chat' && chat.podOpen.value);
const isSelected = computed(() => panelFocused.value || menuOpenCount.value > 0);
const isConversing = computed(
  () => busy.value || chat.streaming.value || dragging.value || text.value.trim().length > 0 || files.value.length > 0,
);
const isEngaged = computed(() => isSelected.value || isConversing.value);
const activeAgentName = computed(() => {
  const cur = chat.currentTarget.value;
  if (!cur) return t('shell.nav.dockDefaultAgent');
  return isSpiritTarget(cur) ? t('chat.to.spirit') : cur.name;
});
const canSend = computed(() => Boolean(text.value.trim()) || (mode.value === 'chat' && files.value.length > 0));

const codingProjects = computed(() => catalog.value?.projects ?? []);
const codingProjectOptions = computed<AppSelectOption[]>(() =>
  codingProjects.value
    .filter((proj) => Boolean(proj.name))
    .map((proj) => ({
      value: proj.name ?? '',
      label: proj.name ?? '',
      caption: proj.path || undefined,
      icon: 'folder_open',
    })),
);
const activeToolProject = computed(
  () => chat.currentTarget.value?.project || catalog.value?.defaultProject || '',
);
const activeChatTargetKey = computed(() =>
  chat.currentTarget.value ? recipientRef(chat.currentTarget.value) : 'spirit',
);
const handoffSelectedKey = computed(() => {
  if (mode.value === 'chat') return activeChatTargetKey.value;
  return taskAssignee.value ? recipientRef(taskAssignee.value) : '';
});
const handoffProject = computed(() =>
  mode.value === 'chat' ? activeToolProject.value : (taskAssignee.value?.project || catalog.value?.defaultProject || ''),
);

function isSpiritTarget(r: Recipient | null | undefined): boolean {
  if (!r || r.kind !== 'agent') return false;
  return r.key === SPIRIT_AGENT_KEY || r.key === 'spirit' || r.name.includes('精灵');
}

const currentSessionLabel = computed(() => {
  if (!chat.sessionId.value) return t('shell.nav.dockChatNew');
  return chat.sessionTitle.value || t('shell.nav.dockChatUntitled');
});

const starterPrompts = computed(() => [
  t('shell.nav.dockChatPrompt1'),
  t('shell.nav.dockChatPrompt2'),
  t('shell.nav.dockChatPrompt3'),
]);

const inputPlaceholder = computed(() =>
  mode.value === 'chat'
    ? t('shell.nav.dockPlaceholderChat', { name: activeAgentName.value })
    : t('shell.nav.dockPlaceholder'),
);

const sendTip = computed(() => {
  if (mode.value === 'chat') {
    return t('shell.nav.dockSendChat', { name: activeAgentName.value });
  }
  const plan = quickAddPlan(text.value, recipients.value, files.value.length > 0, null, {
    explicitRecipient: taskAssignee.value,
    requireAtForInlineDelegate: true,
  });
  if (plan.kind === 'delegate') return t('taskBoard.composer.willDelegate', { name: plan.recipient?.name ?? '' });
  if (plan.kind === 'note') return t('shell.nav.dockWillNote');
  return t('shell.nav.dockSend');
});

watch(open, (value) => {
  if (!value) {
    panelFocused.value = false;
    menuOpenCount.value = 0;
  }
  try {
    window.localStorage.setItem(STORE_KEY, value ? '1' : '0');
  } catch {
    /* keep in-memory state when storage is unavailable */
  }
});

watch(showChatPod, (value) => {
  if (!value) menuOpenCount.value = 0;
});

watch(mode, (value) => {
  try {
    window.localStorage.setItem(MODE_KEY, value);
  } catch {
    /* keep in-memory state when storage is unavailable */
  }
});

function scrollChatToBottom(force = false) {
  const el = chatBodyEl.value;
  if (!el || (!force && !stickBottom.value)) return;
  el.scrollTop = el.scrollHeight;
}

function onChatScroll() {
  const el = chatBodyEl.value;
  if (!el) return;
  stickBottom.value = el.scrollHeight - el.scrollTop - el.clientHeight < 36;
}

watch(
  () => [
    showChatPod.value,
    chat.messages.value.length,
    chat.messages.value[chat.messages.value.length - 1]?.content,
    chat.messages.value[chat.messages.value.length - 1]?.thinking,
    chat.messages.value[chat.messages.value.length - 1]?.activeTool,
  ],
  async () => {
    await nextTick();
    scrollChatToBottom();
  },
);

function setMode(next: DockMode) {
  mode.value = next;
  if (next === 'chat') void chat.ensureHydrated();
  inputEl.value?.focus();
}

function onChatModeClick() {
  if (mode.value !== 'chat') {
    mode.value = 'chat';
    chat.podOpen.value = true;
    void chat.ensureHydrated();
  } else {
    chat.podOpen.value = !chat.podOpen.value;
    if (chat.podOpen.value) void chat.ensureHydrated();
  }
  inputEl.value?.focus();
}

function onPanelFocusIn() {
  panelFocused.value = true;
}

function onPanelFocusOut(event: FocusEvent) {
  const next = event.relatedTarget as Node | null;
  if (next && panelEl.value?.contains(next)) return;
  panelFocused.value = false;
}

function onMenuShow() {
  menuOpenCount.value += 1;
}

function onMenuHide() {
  menuOpenCount.value = Math.max(0, menuOpenCount.value - 1);
}

async function onInputFocus() {
  if (mode.value === 'chat') {
    await chat.ensureHydrated();
    return;
  }
  void ensureRecipients();
}

function onChatTargetMenuShow() {
  onMenuShow();
  void ensureCatalog();
  chatPickerRef.value?.focusSearch();
}

function onChatTargetMenuHide() {
  onMenuHide();
  chatPickerRef.value?.closeFlyoutNow();
}

function onHandoffMenuShow() {
  onMenuShow();
  void ensureCatalog();
  handoffPickerRef.value?.focusSearch();
}

function onHandoffMenuHide() {
  onMenuHide();
  handoffPickerRef.value?.closeFlyoutNow();
}

function minimizeChatPod() {
  chat.podOpen.value = false;
  inputEl.value?.focus();
}

async function onPickTarget(r: Recipient) {
  chatTargetMenuOpen.value = false;
  await chat.selectTarget(r);
  inputEl.value?.focus();
}

async function onPickHandoffTarget(r: Recipient) {
  handoffMenuOpen.value = false;
  if (mode.value === 'chat') {
    chat.podOpen.value = true;
    await chat.selectTarget(r);
    inputEl.value?.focus();
    return;
  }
  taskAssignee.value = r;
  inputEl.value?.focus();
}

function onToolProjectPick(val: string) {
  chat.setToolProject(val);
}

async function onSwitchSession(sid: string) {
  stickBottom.value = true;
  await chat.switchSession(sid);
  await nextTick();
  scrollChatToBottom(true);
  inputEl.value?.focus();
}

async function onNewChat() {
  await chat.startNewChat();
  inputEl.value?.focus();
}

async function onDeleteCurrentChat() {
  const ok = await chat.removeSession();
  if (ok) notify(t('shell.nav.dockChatDeleted'), true);
  inputEl.value?.focus();
}

async function onDeleteSession(sid: string) {
  const ok = await chat.removeSession(sid);
  if (ok) notify(t('shell.nav.dockChatDeleted'), true);
}

function openFullChat() {
  void router.push(chat.fullChatLink.value);
}

async function copyReply(id: string, content: string) {
  if (!content || !navigator.clipboard?.writeText) return;
  try {
    await navigator.clipboard.writeText(content);
    copiedId.value = id;
    if (copyTimer) clearTimeout(copyTimer);
    copyTimer = setTimeout(() => {
      if (copiedId.value === id) copiedId.value = '';
    }, 1600);
  } catch {
    /* clipboard denied — do not fake success state */
  }
}

function convertToTask(specificContent?: string) {
  const seed = chat.buildTaskSeed(
    {
      userPrefix: t('shell.nav.dockTaskSeedUser'),
      aiPrefix: t('shell.nav.dockTaskSeedAi'),
    },
    specificContent,
  );
  const target = chat.currentTarget.value;
  openAssign({
    text: text.value.trim() || seed,
    files: files.value.map((item) => item.file),
    to:
      target?.kind === 'tool'
        ? 'tool'
        : target?.kind === 'flow'
          ? 'flow'
          : target
            ? 'agent'
            : 'spirit',
    prefer: target
      ? target.kind === 'tool'
        ? target.key
        : `${target.kind}:${target.id}`
      : undefined,
  });
  text.value = '';
  clearFiles();
}

async function sendQuickPrompt(prompt: string) {
  text.value = prompt;
  await send();
}

const root = document.documentElement;
const onOpenDock = (event: Event) => {
  const detail = (event as CustomEvent<unknown>).detail;
  const requestedMode: DockMode = detail === 'chat' ? 'chat' : 'task';
  mode.value = requestedMode;
  if (requestedMode === 'chat') chat.podOpen.value = true;
  void expand();
};

onMounted(() => {
  root.style.setProperty('--app-dock-space', '40px');
  window.addEventListener(OPEN_DOCK_EVENT, onOpenDock);
  if (open.value) {
    if (mode.value === 'chat') void chat.ensureHydrated();
    else void ensureRecipients();
  }
});

onBeforeUnmount(() => {
  root.style.removeProperty('--app-dock-space');
  window.removeEventListener(OPEN_DOCK_EVENT, onOpenDock);
  if (copyTimer) clearTimeout(copyTimer);
  for (const item of files.value) if (item.url) URL.revokeObjectURL(item.url);
});

async function expand() {
  open.value = true;
  if (mode.value === 'chat') {
    void chat.ensureHydrated();
  } else {
    void ensureRecipients();
  }
  await nextTick();
  inputEl.value?.focus();
}

async function collapse(refocus: boolean) {
  if (!open.value) return;
  open.value = false;
  await nextTick();
  if (refocus) tabEl.value?.focus();
}

function onEscape() {
  if (showChatPod.value) {
    chat.podOpen.value = false;
    inputEl.value?.focus();
    return;
  }
  void collapse(true);
}

function notify(message: string, ok: boolean, link = '') {
  $q.notify({
    type: ok ? 'positive' : 'negative',
    message,
    timeout: ok ? 3000 : 8000,
    actions: link
      ? [{ label: t('today.command.openSession'), color: 'white', handler: () => void router.push(link) }]
      : undefined,
  });
}

// ——— 附件 ———

function addFiles(list: FileList | File[] | null | undefined) {
  const { accepted, rejected } = acceptFiles(files.value.length, Array.from(list ?? []));
  for (const file of accepted) {
    const url = file.type.startsWith('image/') ? URL.createObjectURL(file) : '';
    files.value.push({ key: `${Date.now()}-${files.value.length}-${file.name}`, file, url });
  }
  const tooLarge = rejected.find((r) => r.reason === 'tooLarge');
  if (tooLarge) notify(t('taskBoard.composer.tooLarge', { name: tooLarge.name }), false);
  else if (rejected.length) notify(t('taskBoard.composer.tooMany', { n: 20 }), false);
}

function removeFile(index: number) {
  const [item] = files.value.splice(index, 1);
  if (item?.url) URL.revokeObjectURL(item.url);
}

function clearFiles() {
  for (const item of files.value) if (item.url) URL.revokeObjectURL(item.url);
  files.value = [];
}

function onPick(event: Event) {
  const input = event.target as HTMLInputElement;
  addFiles(input.files);
  input.value = '';
  inputEl.value?.focus();
}

function onPaste(event: ClipboardEvent) {
  const pasted = Array.from(event.clipboardData?.files ?? []);
  if (!pasted.length) return;
  event.preventDefault();
  addFiles(
    pasted.map((f) =>
      f.name && f.name !== 'image.png'
        ? f
        : new File([f], `paste-${Date.now()}.${f.type.split('/')[1] || 'png'}`, { type: f.type }),
    ),
  );
}

function onDragEnter(event: DragEvent) {
  if (!event.dataTransfer?.types.includes('Files')) return;
  dragDepth += 1;
  dragging.value = true;
}

function onDragLeave() {
  dragDepth = Math.max(0, dragDepth - 1);
  if (!dragDepth) dragging.value = false;
}

function onDrop(event: DragEvent) {
  dragDepth = 0;
  dragging.value = false;
  addFiles(event.dataTransfer?.files);
  inputEl.value?.focus();
}

// ——— 发送：对话模式直连流式会话；派任务模式默认记入待办（不立马执行），显式选了交接对象或 @某人时派发 ———

async function send() {
  const raw = text.value.trim();
  const currentFiles = files.value.map((item) => item.file);
  if (busy.value) return;

  if (mode.value === 'chat') {
    if (!raw && !currentFiles.length) return;
    if (chat.streaming.value) return;
    busy.value = true;
    text.value = '';
    clearFiles();
    stickBottom.value = true;
    try {
      await nextTick();
      scrollChatToBottom(true);
      await chat.sendChat(raw, currentFiles);
    } finally {
      busy.value = false;
      await nextTick();
      inputEl.value?.focus();
    }
    return;
  }

  if (!raw) return;
  busy.value = true;
  try {
    await ensureRecipients();
    const outcome = await quickAdd(raw, currentFiles, {
      recipients: recipients.value,
      explicitRecipient: taskAssignee.value,
      requireAtForInlineDelegate: true,
      dispatch: (task, recipient) => dispatch(task, recipient),
    });
    if (!outcome.ok) {
      notify(t('taskBoard.dispatch.failed', { message: outcome.message }), false, outcome.link);
      return;
    }
    text.value = '';
    taskAssignee.value = null;
    clearFiles();
    if (outcome.failedFiles.length)
      notify(t('taskBoard.composer.uploadFailed', { names: outcome.failedFiles.join(', ') }), false);
    if (outcome.kind === 'delegate')
      notify(t('taskBoard.dispatch.ok', { name: outcome.recipient?.name ?? '' }), true, outcome.link);
    else notify(t(outcome.kind === 'note' ? 'shell.nav.dockNoted' : 'shell.nav.dockAdded'), true);
  } finally {
    busy.value = false;
    await nextTick();
    inputEl.value?.focus();
  }
}
</script>
