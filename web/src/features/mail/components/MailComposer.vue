<template>
  <!-- 专业写信工作台：右下停靠 / 最小化折叠 / 放大全屏三态；胶囊收件人 + 通讯录选人；抄送 + 密送；
       自动存稿；全场景 AI 帮写/润色/翻译；快捷商务模板；拖拽与剪贴板粘贴附件；忘带附件/无主题防漏检 -->
  <section
    class="ml-cmp"
    :class="{
      'ml-cmp--min': winMode === 'min',
      'ml-cmp--max': winMode === 'max',
      'ml-cmp--drop': dropActive,
    }"
    role="dialog"
    :aria-label="heading"
    @keydown.esc.stop="onEsc"
    @keydown.ctrl.enter.prevent="send"
    @keydown.meta.enter.prevent="send"
    @dragover.stop.prevent="onDragOver"
    @dragleave.stop="onDragLeave"
    @drop.stop.prevent="onDropFiles"
    @paste="onPasteFiles"
    @contextmenu.stop
  >
    <header class="ml-cmp__head" @dblclick="toggleMax">
      <q-icon :name="kindIcon" size="18px" class="ml-cmp__kind-ic" aria-hidden="true" />
      <button
        v-if="winMode === 'min'"
        type="button"
        class="ml-cmp__title-btn"
        :aria-label="t('mailPage.restoreWindow')"
        @click="winMode = 'normal'"
      >
        {{ heading }}
      </button>
      <span v-else class="ml-cmp__title">{{ heading }}</span>

      <span v-if="autoSaving" class="ml-cmp__saved" aria-live="polite">{{ t('mailPage.autoSaving') }}</span>
      <span v-else-if="savedAt" class="ml-cmp__saved ml-num" aria-live="polite">
        {{ t('mailPage.draftSavedAt', { time: savedAt }) }}
      </span>
      <span class="ml-sp" />

      <q-btn
        flat
        dense
        round
        size="sm"
        :icon="winMode === 'min' ? 'expand_less' : 'minimize'"
        :aria-label="winMode === 'min' ? t('mailPage.restoreWindow') : t('mailPage.minimize')"
        @click.stop="toggleMin"
      >
        <q-tooltip>{{ winMode === 'min' ? t('mailPage.restoreWindow') : t('mailPage.minimize') }}</q-tooltip>
      </q-btn>
      <q-btn
        flat
        dense
        round
        size="sm"
        :icon="winMode === 'max' ? 'close_fullscreen' : 'open_in_full'"
        :aria-label="winMode === 'max' ? t('mailPage.shrinkWindow') : t('mailPage.expandWindow')"
        @click.stop="toggleMax"
      >
        <q-tooltip>{{ winMode === 'max' ? t('mailPage.shrinkWindow') : t('mailPage.expandWindow') }}</q-tooltip>
      </q-btn>
      <q-btn flat dense round size="sm" icon="close" :aria-label="t('mailPage.close')" @click.stop="close">
        <q-tooltip>{{ t('mailPage.close') }}</q-tooltip>
      </q-btn>
    </header>

    <template v-if="winMode !== 'min'">
      <!-- 拖拽文件遮罩提示 -->
      <div v-if="dropActive" class="ml-cmp__drop-mask" aria-hidden="true">
        <q-icon name="attach_file" size="28px" />
        <span>{{ t('mailPage.dropAttachHint') }}</span>
      </div>

      <q-banner v-if="!sendable.length" rounded class="app-page-error-banner q-ma-sm" role="alert">
        {{ t('mailPage.noSendAccount') }}
      </q-banner>
      <q-banner v-if="error" rounded class="app-page-error-banner q-ma-sm" role="alert">{{ error }}</q-banner>

      <div class="ml-cmp__rows" :inert="undoLeft > 0">
        <div class="ml-cmp__row">
          <span class="ml-cmp__lab">{{ t('mailPage.from') }}</span>
          <q-select
            v-model="accountId"
            class="ml-cmp__field"
            borderless
            dense
            emit-value
            map-options
            :options="accountOptions"
            :aria-label="t('mailPage.from')"
          />
        </div>

        <div class="ml-cmp__row ml-cmp__row--addr">
          <span class="ml-cmp__lab">{{ t('mailPage.to') }}</span>
          <MailAddressInput
            ref="toInput"
            v-model="to"
            field="to"
            :placeholder="t('mailPage.toPlaceholder')"
            :label="t('mailPage.to')"
            @open-picker="openPicker('to')"
            @move-recipient="onMoveRecipient('to', $event)"
            @save-contact="quickSaveContact"
          />
          <div v-if="!showCc || !showBcc" class="ml-cmp__cc-toggles">
            <button v-if="!showCc" type="button" class="ml-cmp__cc-btn" @click="openCc">
              {{ t('mailPage.addCc') }}
            </button>
            <button v-if="!showBcc" type="button" class="ml-cmp__cc-btn" @click="openBcc">
              {{ t('mailPage.addBcc') }}
            </button>
          </div>
        </div>

        <div v-if="showCc" class="ml-cmp__row ml-cmp__row--addr">
          <span class="ml-cmp__lab">{{ t('mailPage.cc') }}</span>
          <MailAddressInput
            ref="ccInput"
            v-model="cc"
            field="cc"
            :label="t('mailPage.cc')"
            @open-picker="openPicker('cc')"
            @move-recipient="onMoveRecipient('cc', $event)"
            @save-contact="quickSaveContact"
          />
        </div>

        <div v-if="showBcc" class="ml-cmp__row ml-cmp__row--addr">
          <span class="ml-cmp__lab">{{ t('mailPage.bcc') }}</span>
          <MailAddressInput
            ref="bccInput"
            v-model="bcc"
            field="bcc"
            :label="t('mailPage.bcc')"
            @open-picker="openPicker('bcc')"
            @move-recipient="onMoveRecipient('bcc', $event)"
            @save-contact="quickSaveContact"
          />
        </div>

        <div class="ml-cmp__row">
          <span class="ml-cmp__lab">{{ t('mailPage.subject') }}</span>
          <q-input
            v-model="subject"
            class="ml-cmp__field"
            borderless
            dense
            :placeholder="t('mailPage.subjectPlaceholder')"
            :aria-label="t('mailPage.subject')"
          />
        </div>
      </div>

      <!-- AI 写信与润色内联工作条 -->
      <div v-if="aiBarOpen" class="ml-cmp__aibar" :inert="undoLeft > 0">
        <div class="ml-cmp__aibar-top">
          <q-icon name="auto_awesome" size="16px" class="ml-ai__ic" aria-hidden="true" />
          <input
            ref="aiPromptInput"
            v-model="aiInstruction"
            type="text"
            class="ml-cmp__ai-in"
            :placeholder="t('mailPage.aiPromptPlaceholder')"
            :aria-label="t('mailPage.aiCompose')"
            @keydown.enter.prevent="runAiAssist('draft')"
            @keydown.esc.stop="aiBarOpen = false"
          />
          <q-btn
            unelevated
            dense
            no-caps
            size="sm"
            color="primary"
            :label="t('mailPage.aiGenerate')"
            :loading="aiDrafting"
            :disable="aiDrafting"
            @click="runAiAssist('draft')"
          />
          <q-btn flat dense round size="xs" icon="close" :aria-label="t('mailPage.close')" @click="aiBarOpen = false" />
        </div>
        <div class="ml-cmp__aibar-modes">
          <button
            v-for="m in aiModes"
            :key="m.mode"
            type="button"
            class="ml-cmp__ai-chip"
            :disabled="aiDrafting"
            @click="runAiAssist(m.mode)"
          >
            {{ m.label }}
          </button>
        </div>
      </div>

      <q-editor
        v-if="rich"
        v-model="html"
        class="ml-cmp__rich"
        flat
        min-height="0"
        :toolbar="richEditorToolbar"
        :definitions="richEditorDefinitions"
        :placeholder="t('mailPage.bodyPlaceholder')"
      />
      <textarea
        v-else
        ref="bodyInput"
        v-model="body"
        class="ml-cmp__body"
        :aria-label="t('mailPage.body')"
        :placeholder="t('mailPage.bodyPlaceholder')"
      />

      <div v-if="carried.length || files.length" class="ml-cmp__atts">
        <div class="ml-cmp__atts-head">
          <span class="ml-hint ml-num">
            {{ t('mailPage.attSummary', { n: totalAttCount, size: fileSize(totalAttBytes) }) }}
          </span>
        </div>
        <div class="ml-cmp__atts-list">
          <span v-for="(a, i) in carried" :key="a.id" class="ml-cmp__att" :title="t('mailPage.carriedHint')">
            <span
              class="ml-cmp__att-badge ml-num"
              :class="`ml-att__ic--${fileBadge(a.filename, a.content_type).toLowerCase()}`"
            >
              {{ fileBadge(a.filename, a.content_type) }}
            </span>
            <span class="ml-cmp__att-name" :title="a.filename">{{ a.filename }}</span>
            <span class="ml-num ml-hint">{{ fileSize(a.size) }}</span>
            <q-btn
              flat
              dense
              round
              size="xs"
              icon="close"
              :aria-label="t('mailPage.removeFile', { name: a.filename })"
              @click="removeCarried(i)"
            />
          </span>
          <span v-for="(f, i) in files" :key="`${f.name}-${i}`" class="ml-cmp__att">
            <span class="ml-cmp__att-badge ml-num" :class="`ml-att__ic--${fileBadge(f.name, f.type).toLowerCase()}`">
              {{ fileBadge(f.name, f.type) }}
            </span>
            <span class="ml-cmp__att-name" :title="f.name">{{ f.name }}</span>
            <span class="ml-num ml-hint">{{ fileSize(f.size) }}</span>
            <q-btn
              flat
              dense
              round
              size="xs"
              icon="close"
              :aria-label="t('mailPage.removeFile', { name: f.name })"
              @click="files.splice(i, 1)"
            />
          </span>
        </div>
      </div>

      <!-- 撤销发送：点了发送先等 5 秒，期间可以撤回 -->
      <div v-if="undoLeft > 0" class="ml-cmp__undo" role="status" aria-live="polite">
        <q-icon name="schedule_send" size="18px" aria-hidden="true" />
        <span>{{ t('mailPage.sendingIn', { n: undoLeft }) }}</span>
        <span class="ml-sp" />
        <q-btn flat dense no-caps color="primary" :label="t('mailPage.undoSend')" @click="cancelSend" />
      </div>

      <div v-if="scheduleOpen" class="ml-cmp__sched">
        <span class="ml-hint ml-cmp__sched-lab">{{ t('mailPage.scheduleAt') }}</span>
        <div class="ml-cmp__sched-presets">
          <button
            v-for="p in schedulePresets"
            :key="p.label"
            type="button"
            class="ml-cmp__preset"
            :class="{ 'ml-cmp__preset--on': scheduleAt === p.value }"
            @click="scheduleAt = p.value"
          >
            {{ p.label }}
          </button>
        </div>
        <AppDateTimePicker
          v-model="scheduleAt"
          dense
          :clearable="false"
          class="ml-cmp__dt"
          :aria-label="t('mailPage.scheduleAt')"
        />
        <span class="ml-sp" />
        <q-btn
          unelevated
          dense
          no-caps
          color="primary"
          :label="t('mailPage.scheduleConfirm')"
          :disable="!scheduleValid || !canSend"
          :loading="sending"
          @click="sendScheduled"
        />
        <q-btn
          flat
          dense
          round
          size="sm"
          icon="close"
          :aria-label="t('mailPage.close')"
          @click="scheduleOpen = false"
        />
      </div>

      <footer class="ml-cmp__foot">
        <!-- 左侧：AI 帮写 + 一体化插入/格式图标工具组 -->
        <div class="ml-cmp__foot-left">
          <button
            type="button"
            class="ml-cmp__btn ml-cmp__ai-trigger"
            :class="{ 'ml-cmp__ai-trigger--on': aiBarOpen }"
            :disabled="undoLeft > 0 || aiDrafting"
            @click="toggleAiBar"
          >
            <svg
              class="ml-svg-ic"
              :class="{ 'ml-svg-ic--spin': aiDrafting }"
              width="16"
              height="16"
              viewBox="0 0 20 20"
              fill="none"
              aria-hidden="true"
            >
              <path
                d="M9.5 2.6l1.45 4.05L15 8.1l-4.05 1.45L9.5 13.6 8.05 9.55 4 8.1l4.05-1.45L9.5 2.6zM15.4 12.2l.8 2.1 2.1.8-2.1.8-.8 2.1-.8-2.1-2.1-.8 2.1-.8.8-2.1z"
                fill="currentColor"
              />
            </svg>
            <span>{{ t('mailPage.aiCompose') }}</span>
          </button>

          <div class="ml-cmp__tools" role="group" :aria-label="t('mailPage.compose')">
            <button type="button" class="ml-cmp__tool" :aria-label="t('mailPage.attach')" @click="filePicker?.click()">
              <svg class="ml-svg-ic" width="18" height="18" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                <path
                  d="M14.6 9.4l-5.5 5.5a3.6 3.6 0 0 1-5.1-5.1l6-6a2.4 2.4 0 0 1 3.4 3.4l-5.9 5.9a1.2 1.2 0 0 1-1.7-1.7l5.3-5.3"
                  stroke="currentColor"
                  stroke-width="1.65"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                />
              </svg>
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 8]">{{
                t('mailPage.attach')
              }}</q-tooltip>
            </button>

            <button
              type="button"
              class="ml-cmp__tool"
              :aria-label="t('mailPage.attachLibrary')"
              @click="libPickerOpen = true"
            >
              <svg class="ml-svg-ic" width="18" height="18" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                <path
                  d="M2.8 6a1.6 1.6 0 0 1 1.6-1.6h3.5l1.6 1.7h6.1A1.6 1.6 0 0 1 17.2 7.7v6.9a1.6 1.6 0 0 1-1.6 1.6H4.4a1.6 1.6 0 0 1-1.6-1.6V6z"
                  stroke="currentColor"
                  stroke-width="1.6"
                  stroke-linejoin="round"
                />
              </svg>
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 8]">{{
                t('mailPage.attachLibrary')
              }}</q-tooltip>
            </button>

            <button
              type="button"
              class="ml-cmp__tool"
              :aria-label="t('mailPage.pickContact')"
              @click="openPicker('to')"
            >
              <svg class="ml-svg-ic" width="18" height="18" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                <rect x="4" y="2.8" width="12.5" height="14.4" rx="2" stroke="currentColor" stroke-width="1.6" />
                <path
                  d="M2.5 6.2h1.5M2.5 10h1.5M2.5 13.8h1.5"
                  stroke="currentColor"
                  stroke-width="1.6"
                  stroke-linecap="round"
                />
                <circle cx="10.3" cy="8.2" r="2" stroke="currentColor" stroke-width="1.5" />
                <path
                  d="M7.3 13.8c.5-1.5 1.6-2.3 3-2.3s2.5.8 3 2.3"
                  stroke="currentColor"
                  stroke-width="1.5"
                  stroke-linecap="round"
                />
              </svg>
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 8]">{{
                t('mailPage.pickContact')
              }}</q-tooltip>
            </button>

            <button
              type="button"
              class="ml-cmp__tool ml-cmp__tpl-btn"
              :disabled="undoLeft > 0"
              :aria-label="t('mailPage.tplButton')"
            >
              <svg class="ml-svg-ic" width="18" height="18" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                <path
                  d="M5.2 3.2h6.8l3.6 3.6v9.2a1.4 1.4 0 0 1-1.4 1.4H5.2a1.4 1.4 0 0 1-1.4-1.4V4.6a1.4 1.4 0 0 1 1.4-1.4z"
                  stroke="currentColor"
                  stroke-width="1.6"
                  stroke-linejoin="round"
                />
                <path d="M6.8 9.8h6M6.8 12.8h4.2" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
              </svg>
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 8]">{{
                t('mailPage.tplButton')
              }}</q-tooltip>
              <q-menu v-model="tplMenuOpen" anchor="top left" self="bottom left" :offset="[0, 8]">
                <div class="ml-tpl-pop" @contextmenu.stop>
                  <div class="ml-tpl-pop__head">
                    <span class="ml-tpl-pop__title">{{ t('mailPage.tplButton') }}</span>
                    <div class="ml-tpl-pop__head-acts">
                      <button
                        v-if="tplCustomized"
                        type="button"
                        class="ml-tpl-pop__act"
                        :aria-label="t('mailPage.tplRestoreDefaults')"
                        @click.stop="restoreDefaultTemplates"
                      >
                        <svg
                          class="ml-svg-ic"
                          width="15"
                          height="15"
                          viewBox="0 0 20 20"
                          fill="none"
                          aria-hidden="true"
                        >
                          <path
                            d="M4.2 7.4V3.8m0 3.6h3.6M4.6 7.1a6.4 6.4 0 1 1-.5 4.8"
                            stroke="currentColor"
                            stroke-width="1.65"
                            stroke-linecap="round"
                            stroke-linejoin="round"
                          />
                        </svg>
                        <q-tooltip>{{ t('mailPage.tplRestoreDefaults') }}</q-tooltip>
                      </button>

                      <button
                        type="button"
                        class="ml-tpl-pop__act"
                        :aria-label="t('mailPage.tplFromCurrent')"
                        @click.stop="startCreateTemplateFromDraft"
                      >
                        <svg
                          class="ml-svg-ic"
                          width="15"
                          height="15"
                          viewBox="0 0 20 20"
                          fill="none"
                          aria-hidden="true"
                        >
                          <path
                            d="M5.2 3.2h9.6a1.2 1.2 0 0 1 1.2 1.2v12.4l-6-3.4-6 3.4V4.4a1.2 1.2 0 0 1 1.2-1.2zM10 6.3v4.2M7.9 8.4h4.2"
                            stroke="currentColor"
                            stroke-width="1.6"
                            stroke-linecap="round"
                            stroke-linejoin="round"
                          />
                        </svg>
                        <q-tooltip>{{ t('mailPage.tplFromCurrent') }}</q-tooltip>
                      </button>

                      <button
                        type="button"
                        class="ml-tpl-pop__act ml-tpl-pop__act--add"
                        :aria-label="t('mailPage.tplNew')"
                        @click.stop="startCreateTemplate"
                      >
                        <svg
                          class="ml-svg-ic"
                          width="15"
                          height="15"
                          viewBox="0 0 20 20"
                          fill="none"
                          aria-hidden="true"
                        >
                          <path
                            d="M10 4.2v11.6M4.2 10h11.6"
                            stroke="currentColor"
                            stroke-width="1.8"
                            stroke-linecap="round"
                          />
                        </svg>
                        <q-tooltip>{{ t('mailPage.tplNew') }}</q-tooltip>
                      </button>
                    </div>
                  </div>

                  <div v-if="!templates.length" class="ml-tpl-pop__empty ml-hint">
                    {{ t('mailPage.tplEmpty') }}
                  </div>

                  <div v-else class="ml-tpl-pop__list">
                    <div v-for="tpl in templates" :key="tpl.key" class="ml-tpl-row">
                      <button type="button" class="ml-tpl-row__pick" @click="pickTemplate(tpl)">
                        <q-icon :name="tpl.icon" size="17px" class="ml-tpl-row__ic" aria-hidden="true" />
                        <span class="ml-tpl-row__name" :title="tpl.title">{{ tpl.title }}</span>
                      </button>

                      <div class="ml-tpl-row__acts">
                        <button
                          type="button"
                          class="ml-tpl-row__btn"
                          :aria-label="t('mailPage.tplEdit')"
                          @click.stop="startEditTemplate(tpl)"
                        >
                          <svg
                            class="ml-svg-ic"
                            width="14"
                            height="14"
                            viewBox="0 0 20 20"
                            fill="none"
                            aria-hidden="true"
                          >
                            <path
                              d="M13.6 3.6l2.8 2.8-9.2 9.2-3.6.8.8-3.6 9.2-9.2zM11.8 5.4l2.8 2.8"
                              stroke="currentColor"
                              stroke-width="1.6"
                              stroke-linecap="round"
                              stroke-linejoin="round"
                            />
                          </svg>
                          <q-tooltip>{{ t('mailPage.tplEdit') }}</q-tooltip>
                        </button>

                        <button
                          type="button"
                          class="ml-tpl-row__btn ml-tpl-row__btn--danger"
                          :aria-label="t('mailPage.tplDelete')"
                          @click.stop="removeTemplate(tpl)"
                        >
                          <svg
                            class="ml-svg-ic"
                            width="14"
                            height="14"
                            viewBox="0 0 20 20"
                            fill="none"
                            aria-hidden="true"
                          >
                            <path
                              d="M4.8 6h10.4l-.7 9.6a1.5 1.5 0 0 1-1.5 1.4H7a1.5 1.5 0 0 1-1.5-1.4L4.8 6zM3.4 5.2h13.2M7.6 5.2V3.8a1 1 0 0 1 1-1h2.8a1 1 0 0 1 1 1v1.4"
                              stroke="currentColor"
                              stroke-width="1.6"
                              stroke-linecap="round"
                              stroke-linejoin="round"
                            />
                          </svg>
                          <q-tooltip>{{ t('mailPage.tplDelete') }}</q-tooltip>
                        </button>
                      </div>
                    </div>
                  </div>
                </div>
              </q-menu>
            </button>

            <button
              type="button"
              class="ml-cmp__tool"
              :class="{ 'ml-cmp__tool--on': rich }"
              :aria-pressed="rich"
              :aria-label="t('mailPage.richText')"
              @click="toggleRich"
            >
              <svg class="ml-svg-ic" width="18" height="18" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                <path
                  d="M4.2 14.5L7.6 5h1.1l3.4 9.5M5.4 11.4h5.5M14.2 8.6c1.4 0 2.3.7 2.3 2v3.9m0-2.2h-1.8c-1.1 0-1.8.5-1.8 1.2 0 .7.6 1.1 1.5 1.1 1 0 1.8-.5 2.1-1.1"
                  stroke="currentColor"
                  stroke-width="1.6"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                />
              </svg>
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 8]">{{
                t('mailPage.richText')
              }}</q-tooltip>
            </button>
          </div>
        </div>

        <input ref="filePicker" type="file" multiple class="ml-sr" @change="onFiles" />
        <span class="ml-sp" />

        <!-- 右侧：草稿操作 + 主发送按钮居最右 -->
        <div class="ml-cmp__foot-right">
          <button
            v-if="draftId"
            type="button"
            class="ml-cmp__icon-danger"
            :aria-label="t('mailPage.deleteDraft')"
            :disabled="undoLeft > 0 || saving"
            @click="discardSavedDraft"
          >
            <svg class="ml-svg-ic" width="17" height="17" viewBox="0 0 20 20" fill="none" aria-hidden="true">
              <path
                d="M4.8 6h10.4l-.7 9.6a1.5 1.5 0 0 1-1.5 1.4H7a1.5 1.5 0 0 1-1.5-1.4L4.8 6zM3.4 5.2h13.2M7.6 5.2V3.8a1 1 0 0 1 1-1h2.8a1 1 0 0 1 1 1v1.4"
                stroke="currentColor"
                stroke-width="1.6"
                stroke-linecap="round"
                stroke-linejoin="round"
              />
            </svg>
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 8]">{{
              t('mailPage.deleteDraft')
            }}</q-tooltip>
          </button>

          <button
            type="button"
            class="ml-cmp__btn ml-cmp__draft-btn"
            :disabled="!accountId || undoLeft > 0 || (saving && !autoSaving)"
            @click="saveDraft(false)"
          >
            <svg class="ml-svg-ic" width="16" height="16" viewBox="0 0 20 20" fill="none" aria-hidden="true">
              <path
                d="M4.5 3.5h8.8l3.2 3.2v8.8a1.3 1.3 0 0 1-1.3 1.3H4.5a1.3 1.3 0 0 1-1.3-1.3V4.8a1.3 1.3 0 0 1 1.3-1.3z"
                stroke="currentColor"
                stroke-width="1.6"
                stroke-linejoin="round"
              />
              <path
                d="M6.8 3.5v4.1h5.6V3.5M6.4 16.8v-4.6h7.2v4.6"
                stroke="currentColor"
                stroke-width="1.5"
                stroke-linejoin="round"
              />
            </svg>
            <span>{{ t('mailPage.saveDraft') }}</span>
          </button>

          <div class="ml-cmp__send" :class="{ 'ml-cmp__send--disabled': !canSend || undoLeft > 0 }">
            <button
              type="button"
              class="ml-cmp__send-main"
              :disabled="!canSend || undoLeft > 0 || (sending && undoLeft === 0)"
              @click="send"
            >
              <svg
                v-if="sending && undoLeft === 0"
                class="ml-svg-ic ml-svg-ic--spin"
                width="16"
                height="16"
                viewBox="0 0 20 20"
                fill="none"
                aria-hidden="true"
              >
                <path d="M10 3.2a6.8 6.8 0 1 1-4.8 2" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" />
              </svg>
              <svg v-else class="ml-svg-ic" width="16" height="16" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                <path
                  d="M17.2 3.2L2.8 8.9l5.6 2.3 2.3 5.6 6.5-13.6zM8.4 11.2l5.1-4.7"
                  stroke="currentColor"
                  stroke-width="1.65"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                />
              </svg>
              <span>{{ t('mailPage.send') }}</span>
            </button>

            <button
              type="button"
              class="ml-cmp__send-more"
              :disabled="!canSend || undoLeft > 0"
              :aria-label="t('mailPage.scheduleSend')"
            >
              <svg class="ml-svg-ic" width="14" height="14" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                <path
                  d="M5.8 8l4.2 4.2L14.2 8"
                  stroke="currentColor"
                  stroke-width="1.75"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                />
              </svg>
              <q-menu anchor="top right" self="bottom right" :offset="[0, 8]">
                <q-list dense class="ml-ctx">
                  <q-item v-close-popup clickable @click="openSchedule">
                    <q-item-section avatar><q-icon name="schedule_send" size="18px" /></q-item-section>
                    <q-item-section>{{ t('mailPage.scheduleSend') }}</q-item-section>
                  </q-item>
                </q-list>
              </q-menu>
            </button>
          </div>
        </div>
      </footer>
    </template>

    <LibraryFilePicker v-model="libPickerOpen" @picked="addFiles" />
    <MailContactsDialog
      v-model="pickerOpen"
      picker
      :default-bucket="pickerField"
      :to="to"
      :cc="cc"
      :bcc="bcc"
      @apply="onContactsPicked"
    />

    <AppDialog
      v-model="tplEditorOpen"
      size="lg"
      position="standard"
      :title="tplEditingKey ? t('mailPage.tplEdit') : t('mailPage.tplNew')"
    >
      <form class="ml-tpl-form" @submit.prevent="saveTemplateForm">
        <div class="ml-tpl-form__meta">
          <q-input
            v-model="tplForm.title"
            outlined
            dense
            :label="t('mailPage.tplNameLabel')"
            :placeholder="t('mailPage.tplNamePlaceholder')"
          />
          <q-input
            v-model="tplForm.subject"
            outlined
            dense
            :label="t('mailPage.tplSubjLabel')"
            :placeholder="t('mailPage.tplSubjPlaceholder')"
          />
        </div>

        <div class="ml-tpl-form__body">
          <span class="ml-tpl-form__lab">{{ t('mailPage.tplBodyLabel') }}</span>
          <q-editor
            v-model="tplForm.bodyHtml"
            class="ml-tpl-editor"
            flat
            min-height="0"
            :toolbar="richEditorToolbar"
            :definitions="richEditorDefinitions"
            :placeholder="t('mailPage.tplBodyPlaceholder')"
          />
        </div>
      </form>
      <template #actions>
        <q-btn flat no-caps :label="t('mailPage.cancel')" @click="tplEditorOpen = false" />
        <q-btn
          unelevated
          no-caps
          color="primary"
          :label="t('mailPage.save')"
          :disable="!tplForm.title.trim() || !tplBodyPlain"
          @click="saveTemplateForm"
        />
      </template>
    </AppDialog>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useQuasar } from 'quasar';
import AppDateTimePicker from '../../../components/common/AppDateTimePicker.vue';
import AppDialog from '../../../components/common/AppDialog.vue';
import { confirm } from '../../../composables/useAppConfirm';
import { composeMailAssist, deleteMailMessage, saveMailDraft, sendMail, upsertMailContact } from '../../office/api';
import LibraryFilePicker from '../../library/components/LibraryFilePicker.vue';
import MailAddressInput, { type RecipientFieldKey } from './MailAddressInput.vue';
import MailContactsDialog from './MailContactsDialog.vue';
import type { MailAccountRow, MailAttachmentRow, MailComposeAssistMode } from '../../office/types';
import {
  accountAddress,
  fileBadge,
  fileSize,
  fullTime,
  isValidEmail,
  mentionsAttachmentWithoutFiles,
  parseAddr,
  parseRecipientChips,
  prefixedSubject,
  quotedOriginal,
  replyRecipients,
  splitAddrs,
  splitComposeBodyParts,
  type ComposeSeed,
} from '../model';

const props = defineProps<{ seed: ComposeSeed; accounts: MailAccountRow[]; defaultAccountId: string }>();
const emit = defineEmits<{ close: []; changed: [kind: 'sent' | 'saved'] }>();

const { t } = useI18n();
const $q = useQuasar();

const MAX_TOTAL = 25 * 1024 * 1024;
const AUTO_SAVE_MS = 3500;

type WinMode = 'min' | 'normal' | 'max';

const winMode = ref<WinMode>('normal');
const dropActive = ref(false);

const sendable = computed(() => props.accounts.filter((a) => a.smtp_host));
const accountOptions = computed(() =>
  props.accounts.map((a) => {
    const addr = accountAddress(a);
    return {
      value: a.id,
      label: a.name && a.name !== addr ? `${addr} · ${a.name}` : addr,
      disable: !a.smtp_host,
    };
  }),
);

const msg = props.seed.message;
const kind = props.seed.kind;
const mine = props.accounts.map((a) => (a.email || a.username).toLowerCase());
const pickAccount = () => {
  const preferred = msg?.account_id && props.accounts.find((a) => a.id === msg.account_id && a.smtp_host);
  return (
    (preferred ? preferred.id : '') ||
    sendable.value.find((a) => a.id === props.defaultAccountId)?.id ||
    sendable.value[0]?.id ||
    ''
  );
};

const accountId = ref(pickAccount());
const to = ref(props.seed.initialTo ?? '');
const cc = ref('');
const bcc = ref('');
const subject = ref(props.seed.initialSubject ?? '');
const body = ref('');
const files = ref<File[]>([]);
const carried = ref<MailAttachmentRow[]>([...(props.seed.carried ?? [])]);
const excludedCarriedIds = ref<string[]>([]);
const draftId = ref(kind === 'draft' && msg ? msg.id : '');
const sending = ref(false);
const saving = ref(false);
const autoSaving = ref(false);
const aiDrafting = ref(false);
const aiBarOpen = ref(false);
const aiInstruction = ref('');
const error = ref('');
const savedAt = ref('');
const showCc = ref(false);
const showBcc = ref(false);
const rich = ref(false);
const html = ref('');
const libPickerOpen = ref(false);
const pickerOpen = ref(false);
const pickerField = ref<RecipientFieldKey>('to');
let savedSnapshot = '';
let autoSaveTimer: ReturnType<typeof setTimeout> | undefined;

if (msg && kind === 'draft') {
  to.value = msg.to;
  cc.value = msg.cc;
  bcc.value = msg.bcc ?? '';
  subject.value = msg.subject;
  body.value = props.seed.body ?? '';
} else if (msg) {
  const r = replyRecipients(msg, kind, mine);
  to.value = r.to;
  cc.value = r.cc;
  subject.value = prefixedSubject(msg.subject, kind);
  body.value = quotedOriginal(msg, props.seed.body ?? '', {
    header: t('mailPage.quoteHeader'),
    from: t('mailPage.from'),
    to: t('mailPage.to'),
    time: t('mailPage.quoteTime'),
    subject: t('mailPage.subject'),
  });
}
showCc.value = !!cc.value;
showBcc.value = !!bcc.value;

if (kind !== 'draft') {
  const sig = props.accounts.find((a) => a.id === accountId.value)?.signature?.trim();
  const draftPrefix = props.seed.draftBody?.trim() ?? '';
  if (sig) body.value = msg ? `${draftPrefix}\n\n-- \n${sig}${body.value}` : `${draftPrefix}\n\n-- \n${sig}`;
  else if (draftPrefix) body.value = msg ? `${draftPrefix}${body.value}` : draftPrefix;
}

// 切换发件账户时同步替换签名块
watch(accountId, (nextId, prevId) => {
  if (kind === 'draft' || nextId === prevId) return;
  const oldSig = props.accounts.find((a) => a.id === prevId)?.signature?.trim() ?? '';
  const newSig = props.accounts.find((a) => a.id === nextId)?.signature?.trim() ?? '';
  if (oldSig === newSig) return;
  const oldBlock = oldSig ? `\n\n-- \n${oldSig}` : '';
  const newBlock = newSig ? `\n\n-- \n${newSig}` : '';
  if (rich.value) {
    const oldHtml = oldSig ? textToHtml(oldBlock) : '';
    const newHtml = newSig ? textToHtml(newBlock) : '';
    if (oldHtml && html.value.includes(oldHtml)) html.value = html.value.replace(oldHtml, newHtml);
    else if (newHtml) html.value = `${html.value}${newHtml}`;
  } else if (oldBlock && body.value.includes(oldBlock)) {
    body.value = body.value.replace(oldBlock, newBlock);
  } else if (newBlock) {
    body.value = `${body.value}${newBlock}`;
  }
});

// 草稿带 HTML：自动切换为富文本编辑器
if (kind === 'draft' && props.seed.bodyHtml) {
  rich.value = true;
  html.value = props.seed.bodyHtml;
}

const snapshot = () =>
  JSON.stringify([
    accountId.value,
    to.value,
    cc.value,
    bcc.value,
    subject.value,
    body.value,
    html.value,
    files.value.length,
    excludedCarriedIds.value.length,
  ]);
savedSnapshot = snapshot();

// 自动保存草稿：有实际修改且未处于发信/倒计时状态时 3.5 秒防抖落盘
watch([accountId, to, cc, bcc, subject, body, html], () => {
  clearTimeout(autoSaveTimer);
  if (!accountId.value || sending.value || saving.value || undoLeft.value > 0) return;
  if (snapshot() === savedSnapshot) return;
  const plain = rich.value ? htmlToText(html.value).trim() : body.value.trim();
  if (!plain && !to.value.trim() && !cc.value.trim() && !bcc.value.trim() && !subject.value.trim()) return;
  autoSaveTimer = setTimeout(() => {
    if (!sending.value && !saving.value && undoLeft.value === 0 && snapshot() !== savedSnapshot) {
      void saveDraft(true);
    }
  }, AUTO_SAVE_MS);
});

const heading = computed(() => {
  if (subject.value.trim() && kind === 'new') return subject.value.trim();
  return {
    new: t('mailPage.composeNew'),
    reply: t('mailPage.composeReply', { subject: msg?.subject ?? '' }),
    replyAll: t('mailPage.composeReply', { subject: msg?.subject ?? '' }),
    forward: t('mailPage.composeForward', { subject: msg?.subject ?? '' }),
    draft: subject.value.trim() || t('mailPage.composeDraft'),
  }[kind];
});

const kindIcon = computed(
  () => ({ new: 'edit', reply: 'reply', replyAll: 'reply_all', forward: 'forward', draft: 'drafts' })[kind],
);

const recipients = computed(() => [...splitAddrs(to.value), ...splitAddrs(cc.value), ...splitAddrs(bcc.value)]);
const canSend = computed(() => !!accountId.value && splitAddrs(to.value).length > 0 && !sending.value);

const totalAttCount = computed(() => carried.value.length + files.value.length);
const totalAttBytes = computed(
  () => carried.value.reduce((n, a) => n + a.size, 0) + files.value.reduce((n, f) => n + f.size, 0),
);

const toInput = ref<InstanceType<typeof MailAddressInput> | null>(null);
const ccInput = ref<InstanceType<typeof MailAddressInput> | null>(null);
const bccInput = ref<InstanceType<typeof MailAddressInput> | null>(null);
const bodyInput = ref<HTMLTextAreaElement | null>(null);
const filePicker = ref<HTMLInputElement | null>(null);
const aiPromptInput = ref<HTMLInputElement | null>(null);

onMounted(() => {
  void nextTick(() => {
    if (!to.value) toInput.value?.focus();
    else if (bodyInput.value) {
      bodyInput.value.focus();
      bodyInput.value.setSelectionRange(0, 0);
      bodyInput.value.scrollTop = 0;
    }
  });
});

function toggleMin() {
  winMode.value = winMode.value === 'min' ? 'normal' : 'min';
}

function toggleMax() {
  winMode.value = winMode.value === 'max' ? 'normal' : 'max';
}

function onEsc() {
  if (aiBarOpen.value) {
    aiBarOpen.value = false;
    return;
  }
  if (scheduleOpen.value) {
    scheduleOpen.value = false;
    return;
  }
  if (winMode.value === 'max') {
    winMode.value = 'normal';
    return;
  }
  void close();
}

function openCc() {
  showCc.value = true;
  void nextTick(() => ccInput.value?.focus());
}

function openBcc() {
  showBcc.value = true;
  void nextTick(() => bccInput.value?.focus());
}

function flushAllAddressInputs() {
  toInput.value?.flushPending();
  ccInput.value?.flushPending();
  bccInput.value?.flushPending();
}

function openPicker(field: RecipientFieldKey) {
  flushAllAddressInputs();
  pickerField.value = field;
  pickerOpen.value = true;
}

function onContactsPicked(picked: { to: string; cc: string; bcc: string }) {
  to.value = picked.to;
  cc.value = picked.cc;
  bcc.value = picked.bcc;
  if (picked.cc) showCc.value = true;
  if (picked.bcc) showBcc.value = true;
}

function onMoveRecipient(_from: RecipientFieldKey, payload: { raw: string; toField: RecipientFieldKey }) {
  const appendTo = (cur: string, raw: string) =>
    parseRecipientChips([cur, raw].filter(Boolean).join(', '))
      .map((c) => c.raw)
      .join(', ');
  if (payload.toField === 'to') to.value = appendTo(to.value, payload.raw);
  else if (payload.toField === 'cc') {
    showCc.value = true;
    cc.value = appendTo(cc.value, payload.raw);
  } else {
    showBcc.value = true;
    bcc.value = appendTo(bcc.value, payload.raw);
  }
}

async function quickSaveContact(payload: { name: string; address: string }) {
  try {
    await upsertMailContact({ name: payload.name, address: payload.address });
    $q.notify({ type: 'positive', message: t('mailPage.savedToContacts', { addr: payload.address }) });
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  }
}

// ---------- 附件（文件选择 / 拖拽上传 / 剪贴板粘贴截图或文件） ----------

function onFiles(ev: Event) {
  const inputEl = ev.target as HTMLInputElement;
  const picked = Array.from(inputEl.files ?? []);
  inputEl.value = '';
  addFiles(picked);
}

function onDragOver(ev: DragEvent) {
  if (ev.dataTransfer?.types.includes('Files')) dropActive.value = true;
}

function onDragLeave(ev: DragEvent) {
  const current = ev.currentTarget as HTMLElement | null;
  const related = ev.relatedTarget as Node | null;
  if (current && related && current.contains(related)) return;
  dropActive.value = false;
}

function onDropFiles(ev: DragEvent) {
  dropActive.value = false;
  const dropped = Array.from(ev.dataTransfer?.files ?? []);
  if (dropped.length) addFiles(dropped);
}

function onPasteFiles(ev: ClipboardEvent) {
  const items = Array.from(ev.clipboardData?.items ?? []);
  const fileList: File[] = [];
  for (const item of items) {
    if (item.kind === 'file') {
      const f = item.getAsFile();
      if (f) {
        if (!f.name || f.name === 'image.png') {
          const d = new Date();
          const stamp = `${String(d.getHours()).padStart(2, '0')}${String(d.getMinutes()).padStart(2, '0')}${String(d.getSeconds()).padStart(2, '0')}`;
          const ext = (f.type.split('/')[1] || 'png').replace(/[^a-z0-9]/gi, '');
          fileList.push(new File([f], `clipboard-${stamp}.${ext}`, { type: f.type }));
        } else {
          fileList.push(f);
        }
      }
    }
  }
  if (fileList.length) {
    addFiles(fileList);
  }
}

function removeCarried(index: number) {
  const [removed] = carried.value.splice(index, 1);
  if (removed && !removed.id.startsWith('new-')) excludedCarriedIds.value.push(removed.id);
}

function addFiles(picked: File[]) {
  const total =
    [...files.value, ...picked].reduce((n, f) => n + f.size, 0) + carried.value.reduce((n, a) => n + a.size, 0);
  if (total > MAX_TOTAL) {
    error.value = t('mailPage.tooLarge');
    return;
  }
  error.value = '';
  files.value.push(...picked);
}

// ---------- 富文本 ↔ 纯文本 ----------

function toggleRich() {
  if (rich.value) {
    body.value = htmlToText(html.value);
  } else {
    html.value = textToHtml(body.value);
  }
  rich.value = !rich.value;
}

function textToHtml(text: string): string {
  const d = document.createElement('div');
  d.textContent = text;
  return d.innerHTML.replace(/\n/g, '<br>');
}

function htmlToText(h: string): string {
  const d = document.createElement('div');
  d.innerHTML = h.replace(/<br\s*\/?>/gi, '\n').replace(/<\/(p|div|li|blockquote|h[1-6])>/gi, '\n');
  return (d.textContent ?? '').replace(/\n{3,}/g, '\n\n').trim();
}

function hasRichHtmlFormatting(rawHtml?: string): boolean {
  return (
    !!rawHtml &&
    /<(font|b|strong|i|em|u|strike|s|ul|ol|li|blockquote|h[1-6]|pre|code|hr|a)\b|style=|align=/i.test(rawHtml)
  );
}

function readThemeToken(varName: string): string {
  if (typeof window === 'undefined') return '';
  return window.getComputedStyle(document.documentElement).getPropertyValue(varName).trim();
}

// 写信富文本与模板编辑器共用的字体、字号、段落、字色、对齐及列表工具栏
const richEditorDefinitions = computed(() => {
  const cDefault = readThemeToken('--nt-text-0');
  const cBlue = readThemeToken('--nt-accent');
  const cRed = readThemeToken('--nt-danger');
  const cAmber = readThemeToken('--nt-warn');
  const cGreen = readThemeToken('--nt-success');
  const cGray = readThemeToken('--nt-text-3');

  const fontItem = (face: string, label: string) => ({
    cmd: 'fontName',
    param: face,
    icon: null,
    tip: label,
    htmlTip: `<font face="${face}">${label}</font>`,
  });
  const sizeItem = (sz: string, label: string) => ({
    cmd: 'fontSize',
    param: sz,
    icon: null,
    tip: label,
    htmlTip: `<font size="${sz}">${label}</font>`,
  });
  const colorItem = (colorVal: string, label: string) => ({
    cmd: 'foreColor',
    param: colorVal,
    icon: null,
    tip: label,
    htmlTip: colorVal ? `<span style="color:${colorVal}">${label}</span>` : label,
  });

  return {
    font_default: fontItem('sans-serif', t('mailPage.edFontDefault')),
    font_yahei: fontItem('Microsoft YaHei', t('mailPage.edFontYahei')),
    font_heiti: fontItem('PingFang SC, SimHei, sans-serif', t('mailPage.edFontHeiti')),
    font_simsun: fontItem('SimSun, serif', t('mailPage.edFontSimsun')),
    font_kaiti: fontItem('KaiTi, STKaiti, serif', t('mailPage.edFontKaiti')),
    font_arial: fontItem('Arial, Helvetica, sans-serif', 'Arial'),
    font_times: fontItem('Times New Roman, Times, serif', 'Times New Roman'),
    font_georgia: fontItem('Georgia, serif', 'Georgia'),
    font_mono: fontItem('Consolas, JetBrains Mono, monospace', t('mailPage.edFontMono')),

    fsize_sm: sizeItem('2', t('mailPage.edSizeSm')),
    fsize_md: sizeItem('3', t('mailPage.edSizeMd')),
    fsize_lg: sizeItem('4', t('mailPage.edSizeLg')),
    fsize_xl: sizeItem('5', t('mailPage.edSizeXl')),
    fsize_xxl: sizeItem('6', t('mailPage.edSizeXxl')),

    color_default: colorItem(cDefault, t('mailPage.edColorDefault')),
    color_blue: colorItem(cBlue, t('mailPage.edColorBlue')),
    color_red: colorItem(cRed, t('mailPage.edColorRed')),
    color_amber: colorItem(cAmber, t('mailPage.edColorAmber')),
    color_green: colorItem(cGreen, t('mailPage.edColorGreen')),
    color_gray: colorItem(cGray, t('mailPage.edColorGray')),
  };
});

const richEditorToolbar = computed(() => [
  [
    {
      label: t('mailPage.edFont'),
      icon: 'font_download',
      fixedIcon: true,
      list: 'no-icons',
      options: [
        'font_default',
        'font_yahei',
        'font_heiti',
        'font_simsun',
        'font_kaiti',
        'font_arial',
        'font_times',
        'font_georgia',
        'font_mono',
      ],
    },
    {
      label: t('mailPage.edSize'),
      icon: 'format_size',
      fixedLabel: true,
      fixedIcon: true,
      list: 'no-icons',
      options: ['fsize_sm', 'fsize_md', 'fsize_lg', 'fsize_xl', 'fsize_xxl'],
    },
    {
      label: t('mailPage.edFormat'),
      icon: 'title',
      fixedLabel: true,
      fixedIcon: true,
      list: 'no-icons',
      options: ['p', 'h2', 'h3', 'code'],
    },
  ],
  [
    'bold',
    'italic',
    'underline',
    'strike',
    {
      label: t('mailPage.edColor'),
      icon: 'palette',
      fixedLabel: true,
      fixedIcon: true,
      list: 'no-icons',
      options: ['color_default', 'color_blue', 'color_red', 'color_amber', 'color_green', 'color_gray'],
    },
  ],
  [
    {
      icon: 'format_align_left',
      fixedLabel: true,
      list: 'only-icons',
      options: ['left', 'center', 'right', 'justify'],
    },
    'unordered',
    'ordered',
    'quote',
  ],
  ['link', 'hr', 'removeFormat', 'undo', 'redo'],
]);

// ---------- AI 帮写与润色 / 快捷模板 ----------

const aiModes = computed<Array<{ mode: MailComposeAssistMode; label: string }>>(() => [
  { mode: 'formal', label: t('mailPage.aiModeFormal') },
  { mode: 'concise', label: t('mailPage.aiModeConcise') },
  { mode: 'polite', label: t('mailPage.aiModePolite') },
  { mode: 'translate_en', label: t('mailPage.aiModeEn') },
  { mode: 'translate_zh', label: t('mailPage.aiModeZh') },
]);

function toggleAiBar() {
  aiBarOpen.value = !aiBarOpen.value;
  if (aiBarOpen.value) {
    void nextTick(() => aiPromptInput.value?.focus());
  }
}

function setDraftContentPreservingTail(newDraft: string) {
  const currentPlain = rich.value ? htmlToText(html.value) : body.value;
  const parts = splitComposeBodyParts(currentPlain);
  const sig =
    parts.signatureBlock ||
    (() => {
      const s = props.accounts.find((a) => a.id === accountId.value)?.signature?.trim();
      return s ? `\n\n-- \n${s}` : '';
    })();
  const assembled = `${newDraft.trim()}${sig}${parts.quoteBlock}`;
  if (rich.value) {
    html.value = textToHtml(assembled);
  } else {
    body.value = assembled;
  }
}

function setDraftHtmlPreservingTail(newDraftHtml: string) {
  const currentPlain = rich.value ? htmlToText(html.value) : body.value;
  const parts = splitComposeBodyParts(currentPlain);
  const sig =
    parts.signatureBlock ||
    (() => {
      const s = props.accounts.find((a) => a.id === accountId.value)?.signature?.trim();
      return s ? `\n\n-- \n${s}` : '';
    })();
  const tailHtml = `${sig ? textToHtml(sig) : ''}${parts.quoteBlock ? textToHtml(parts.quoteBlock) : ''}`;
  rich.value = true;
  html.value = `${newDraftHtml.trim()}${tailHtml}`;
  body.value = htmlToText(html.value);
}

async function runAiAssist(mode: MailComposeAssistMode) {
  if (aiDrafting.value) return;
  const currentPlain = rich.value ? htmlToText(html.value) : body.value;
  const parts = splitComposeBodyParts(currentPlain);
  aiDrafting.value = true;
  error.value = '';
  try {
    const res = await composeMailAssist({
      mode,
      instruction: aiInstruction.value.trim(),
      subject: subject.value.trim(),
      body: parts.draft,
      reply_to_id: msg?.id ?? '',
    });
    if (res.subject && !subject.value.trim()) {
      subject.value = res.subject;
    }
    if (res.body.trim()) {
      setDraftContentPreservingTail(res.body);
      $q.notify({ type: 'info', message: t('mailPage.aiApplied') });
    }
    if (mode === 'draft') aiInstruction.value = '';
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    aiDrafting.value = false;
  }
}

type MailQuickTemplate = {
  key: string;
  icon: string;
  title: string;
  subject: string;
  body: string;
  bodyHtml?: string;
};
const TPL_STORAGE_KEY = 'aranea.mail.quickTemplates.v1';

function buildDefaultTemplates(): MailQuickTemplate[] {
  return [
    {
      key: 'meeting',
      icon: 'event',
      title: t('mailPage.tplMeetingTitle'),
      subject: t('mailPage.tplMeetingSubj'),
      body: t('mailPage.tplMeetingBody'),
    },
    {
      key: 'weekly',
      icon: 'summarize',
      title: t('mailPage.tplWeeklyTitle'),
      subject: t('mailPage.tplWeeklySubj'),
      body: t('mailPage.tplWeeklyBody'),
    },
    {
      key: 'follow',
      icon: 'forward_to_inbox',
      title: t('mailPage.tplFollowTitle'),
      subject: t('mailPage.tplFollowSubj'),
      body: t('mailPage.tplFollowBody'),
    },
    {
      key: 'confirm',
      icon: 'fact_check',
      title: t('mailPage.tplConfirmTitle'),
      subject: t('mailPage.tplConfirmSubj'),
      body: t('mailPage.tplConfirmBody'),
    },
  ];
}

function loadStoredTemplates(): { list: MailQuickTemplate[]; customized: boolean } {
  try {
    const raw = window.localStorage.getItem(TPL_STORAGE_KEY);
    if (!raw) return { list: buildDefaultTemplates(), customized: false };
    const parsed = JSON.parse(raw) as unknown;
    if (!Array.isArray(parsed)) return { list: buildDefaultTemplates(), customized: false };
    const valid = parsed
      .filter((x): x is Record<string, unknown> => !!x && typeof x === 'object')
      .map((x, idx) => {
        const rawHtml = typeof x.bodyHtml === 'string' ? x.bodyHtml.trim() : '';
        const plain = String(x.body ?? '').trim() || (rawHtml ? htmlToText(rawHtml) : '');
        return {
          key: String(x.key ?? `tpl_${idx}`),
          icon: String(x.icon ?? 'description') || 'description',
          title: String(x.title ?? '').trim(),
          subject: String(x.subject ?? ''),
          body: plain,
          bodyHtml: rawHtml || undefined,
        };
      })
      .filter((x) => x.title && x.body);
    return { list: valid, customized: true };
  } catch {
    return { list: buildDefaultTemplates(), customized: false };
  }
}

const initialTemplates = loadStoredTemplates();
const templates = ref<MailQuickTemplate[]>(initialTemplates.list);
const tplCustomized = ref(initialTemplates.customized);
const tplMenuOpen = ref(false);
const tplEditorOpen = ref(false);
const tplEditingKey = ref('');
const tplForm = reactive({
  title: '',
  subject: '',
  bodyHtml: '',
  icon: 'description',
});
const tplBodyPlain = computed(() => htmlToText(tplForm.bodyHtml).trim());

function persistTemplates(list: MailQuickTemplate[], customized = true) {
  templates.value = list;
  tplCustomized.value = customized;
  try {
    if (customized) window.localStorage.setItem(TPL_STORAGE_KEY, JSON.stringify(list));
    else window.localStorage.removeItem(TPL_STORAGE_KEY);
  } catch {
    // storage 不可用时仅保持当前会话内存态
  }
}

function applyTemplate(tpl: MailQuickTemplate) {
  if (!subject.value.trim() && tpl.subject.trim()) {
    subject.value = tpl.subject;
  }
  if (tpl.bodyHtml && (rich.value || hasRichHtmlFormatting(tpl.bodyHtml))) {
    setDraftHtmlPreservingTail(tpl.bodyHtml);
  } else {
    setDraftContentPreservingTail(tpl.body);
  }
}

function pickTemplate(tpl: MailQuickTemplate) {
  applyTemplate(tpl);
  tplMenuOpen.value = false;
}

function startCreateTemplate() {
  tplMenuOpen.value = false;
  tplEditingKey.value = '';
  tplForm.title = '';
  tplForm.subject = '';
  tplForm.bodyHtml = '';
  tplForm.icon = 'description';
  tplEditorOpen.value = true;
}

function startCreateTemplateFromDraft() {
  tplMenuOpen.value = false;
  const currentPlain = rich.value ? htmlToText(html.value) : body.value;
  const parts = splitComposeBodyParts(currentPlain);
  tplEditingKey.value = '';
  tplForm.title = subject.value.trim().slice(0, 24);
  tplForm.subject = subject.value.trim();
  tplForm.bodyHtml = rich.value && html.value.trim() ? html.value.trim() : textToHtml(parts.draft.trim());
  tplForm.icon = 'bookmark_added';
  tplEditorOpen.value = true;
}

function startEditTemplate(tpl: MailQuickTemplate) {
  tplMenuOpen.value = false;
  tplEditingKey.value = tpl.key;
  tplForm.title = tpl.title;
  tplForm.subject = tpl.subject;
  tplForm.bodyHtml = tpl.bodyHtml?.trim() || textToHtml(tpl.body);
  tplForm.icon = tpl.icon || 'description';
  tplEditorOpen.value = true;
}

function saveTemplateForm() {
  const title = tplForm.title.trim();
  const plain = tplBodyPlain.value;
  const rawHtml = tplForm.bodyHtml.trim();
  if (!title || !plain) return;
  const nextItem: MailQuickTemplate = {
    key: tplEditingKey.value || `tpl_${Date.now().toString(36)}`,
    icon: tplForm.icon || 'description',
    title,
    subject: tplForm.subject.trim(),
    body: plain,
    bodyHtml: hasRichHtmlFormatting(rawHtml) ? rawHtml : undefined,
  };
  if (tplEditingKey.value) {
    const idx = templates.value.findIndex((x) => x.key === tplEditingKey.value);
    const next = [...templates.value];
    if (idx >= 0) next[idx] = nextItem;
    else next.push(nextItem);
    persistTemplates(next, true);
  } else {
    persistTemplates([...templates.value, nextItem], true);
  }
  tplEditorOpen.value = false;
  $q.notify({ type: 'positive', message: t('mailPage.tplSaved') });
}

async function removeTemplate(tpl: MailQuickTemplate) {
  tplMenuOpen.value = false;
  const ok = await confirm({
    title: t('mailPage.tplDelete'),
    message: t('mailPage.tplDeleteConfirm', { name: tpl.title }),
    tone: 'danger',
    confirmLabel: t('mailPage.delete'),
  });
  if (!ok) return;
  persistTemplates(
    templates.value.filter((x) => x.key !== tpl.key),
    true,
  );
  $q.notify({ message: t('mailPage.tplDeleted', { name: tpl.title }) });
}

function restoreDefaultTemplates() {
  persistTemplates(buildDefaultTemplates(), false);
  $q.notify({ type: 'positive', message: t('mailPage.tplRestored') });
}

// ---------- 发信 / 防漏检 / 定时发送 / 草稿 ----------

function input(sendAt = '') {
  return {
    account_id: accountId.value,
    to: to.value,
    cc: cc.value,
    bcc: bcc.value,
    subject: subject.value,
    body: rich.value ? htmlToText(html.value) : body.value,
    body_html: rich.value ? html.value : '',
    send_at: sendAt,
    reply_to_id: msg && (kind === 'reply' || kind === 'replyAll') ? msg.id : '',
    forward_of_id: msg && kind === 'forward' && !draftId.value ? msg.id : '',
    draft_id: draftId.value,
    files: files.value,
    exclude_attachment_ids: excludedCarriedIds.value,
  };
}

function errText(e: unknown): string {
  const status = (e as { response?: { status?: number } })?.response?.status;
  if (status === 502) return t('mailPage.sendUpstream');
  return e instanceof Error ? e.message : String(e);
}

function validateRecipients(): boolean {
  const bad = recipients.value.find((r) => !isValidEmail(parseAddr(r).address));
  if (bad) {
    error.value = t('mailPage.badRecipient', { addr: bad });
    return false;
  }
  return true;
}

async function runPreSendGuards(): Promise<boolean> {
  flushAllAddressInputs();
  if (!canSend.value) return false;
  if (!validateRecipients()) return false;

  const plainBody = rich.value ? htmlToText(html.value) : body.value;
  if (mentionsAttachmentWithoutFiles(plainBody, totalAttCount.value)) {
    const ok = await confirm({
      title: t('mailPage.missingAttachTitle'),
      message: t('mailPage.missingAttachBody'),
      confirmLabel: t('mailPage.sendAnyway'),
    });
    if (!ok) return false;
  }

  if (!subject.value.trim()) {
    const ok = await confirm({
      title: t('mailPage.emptySubjectTitle'),
      message: t('mailPage.emptySubjectBody'),
      confirmLabel: t('mailPage.sendAnyway'),
    });
    if (!ok) return false;
  }

  return true;
}

async function send() {
  if (!(await runPreSendGuards())) return;
  clearTimeout(autoSaveTimer);
  sending.value = true;
  error.value = '';
  undoLeft.value = UNDO_SECONDS;
  undoTimer = setInterval(() => {
    undoLeft.value -= 1;
    if (undoLeft.value <= 0) {
      clearInterval(undoTimer);
      void reallySend('');
    }
  }, 1000);
}

const UNDO_SECONDS = 5;
const undoLeft = ref(0);
let undoTimer: ReturnType<typeof setInterval> | undefined;
onBeforeUnmount(() => {
  clearInterval(undoTimer);
  clearTimeout(autoSaveTimer);
});

function cancelSend() {
  clearInterval(undoTimer);
  undoLeft.value = 0;
  sending.value = false;
  $q.notify({ message: t('mailPage.sendUndone') });
}

async function reallySend(sendAt: string) {
  undoLeft.value = 0;
  sending.value = true;
  try {
    await sendMail(input(sendAt));
    $q.notify({
      type: 'positive',
      message: sendAt ? t('mailPage.scheduled', { at: fullTime(sendAt) }) : t('mailPage.sent'),
    });
    emit('changed', sendAt ? 'saved' : 'sent');
    emit('close');
  } catch (e) {
    error.value = errText(e);
  } finally {
    sending.value = false;
  }
}

const scheduleOpen = ref(false);
const scheduleAt = ref('');

function localValue(d: Date): string {
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
}

const schedulePresets = computed(() => {
  const now = new Date();
  const at = (days: number, h: number) => new Date(now.getFullYear(), now.getMonth(), now.getDate() + days, h, 0);
  const monday = (8 - now.getDay()) % 7 || 7;
  return [
    { label: t('mailPage.schedTomorrow8'), value: localValue(at(1, 8)) },
    { label: t('mailPage.schedTomorrow14'), value: localValue(at(1, 14)) },
    { label: t('mailPage.schedMonday8'), value: localValue(at(monday, 8)) },
  ];
});
const scheduleValid = computed(() => !!scheduleAt.value && new Date(scheduleAt.value).getTime() > Date.now() + 60_000);

function openSchedule() {
  scheduleAt.value = schedulePresets.value[0]?.value ?? '';
  scheduleOpen.value = true;
}

async function sendScheduled() {
  if (!scheduleValid.value) return;
  if (!(await runPreSendGuards())) return;
  clearTimeout(autoSaveTimer);
  error.value = '';
  await reallySend(new Date(scheduleAt.value).toISOString());
}

async function saveDraft(isAuto = false) {
  if (!accountId.value) return;
  if (!isAuto) flushAllAddressInputs();
  clearTimeout(autoSaveTimer);
  saving.value = true;
  autoSaving.value = isAuto;
  if (!isAuto) error.value = '';
  try {
    draftId.value = await saveMailDraft(input());
    carried.value = [
      ...carried.value,
      ...files.value.map((f, i) => ({
        id: `new-${i}-${f.name}`,
        message_id: draftId.value,
        filename: f.name,
        content_type: f.type,
        size: f.size,
        knowledge_doc_id: '',
      })),
    ];
    files.value = [];
    excludedCarriedIds.value = [];
    savedSnapshot = snapshot();
    const d = new Date();
    savedAt.value = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
    emit('changed', 'saved');
  } catch (e) {
    if (!isAuto) error.value = errText(e);
  } finally {
    saving.value = false;
    autoSaving.value = false;
  }
}

async function discardSavedDraft() {
  if (!draftId.value) return;
  const ok = await confirm({
    title: t('mailPage.deleteDraftTitle'),
    message: t('mailPage.deleteDraftBody'),
    tone: 'danger',
    confirmLabel: t('mailPage.deleteDraft'),
  });
  if (!ok) return;
  clearTimeout(autoSaveTimer);
  try {
    await deleteMailMessage(draftId.value);
    $q.notify({ message: t('mailPage.draftDeleted') });
    emit('changed', 'saved');
    emit('close');
  } catch (e) {
    error.value = errText(e);
  }
}

async function close() {
  if (undoLeft.value > 0) {
    cancelSend();
    return;
  }
  clearTimeout(autoSaveTimer);
  flushAllAddressInputs();
  const hasContent =
    (rich.value ? htmlToText(html.value).trim() : body.value.trim()) ||
    to.value.trim() ||
    cc.value.trim() ||
    bcc.value.trim() ||
    subject.value.trim();
  if (snapshot() !== savedSnapshot && hasContent) {
    // 若已选发件账户，关闭时自动保存草稿不丢内容；若无发件账户无法存草稿，则弹窗确认放弃
    if (accountId.value) {
      await saveDraft(true);
      emit('close');
      return;
    }
    const ok = await confirm({
      title: t('mailPage.discardTitle'),
      message: t('mailPage.discardBody'),
      tone: 'danger',
      confirmLabel: t('mailPage.discard'),
    });
    if (!ok) return;
  }
  emit('close');
}
</script>
