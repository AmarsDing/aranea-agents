<template>
  <!--
    任务详情（右侧抽屉，今日页与任务页共用；2026-12-06 蓝图美学重设计）：
      1. 任务档案头   大标题（就地编辑）+ 2×2 精密属性网格（状态 / 负责人 / 截止时间 / 来源）+ 阶段进度轨
      2. 行动指挥卡   全页唯一视觉重心卡片：32px 域色图标座 + 结论与指引 + 主次分明操作 + 追问/返工闭环
      3. 任务说明     去框化文档式多行写作区（失焦自动保存）
      4. 附件资料     单入口拖放带（空态）或紧凑文件列表
      5. 日程安排     扁平化排期区（未排期极简提示 / 已排期时间块 / 展开双列表单）
    底栏左侧「删除任务」，右侧蓝图风格 Esc 键盘微标。
  -->
  <AppDialog
    :model-value="open"
    position="right"
    size="md"
    icon="pending_actions"
    :title="t('taskBoard.detail.title')"
    :subtitle="assignedAtText ? t('taskBoard.detail.assignedAt', { time: assignedAtText }) : ''"
    inline-subtitle
    @update:model-value="!$event && emit('close')"
  >
    <div
      v-if="task"
      class="tk-detail"
      :class="{ 'tk-detail--drag': dragging }"
      @dragenter.prevent="onDragEnter"
      @dragover.prevent
      @dragleave="onDragLeave"
      @drop.prevent="onDrop"
      @paste="onPaste"
    >
      <!-- 1. 任务档案头：「任务：具体名称」 + 2×2 精密属性网格 -->
      <section class="tk-brief">
        <div class="tk-detail__title-wrap">
          <span class="tk-detail__title-prefix">{{ t('taskBoard.detail.titlePrefix') }}</span>
          <label class="tk-sr" for="tk-detail-title">{{ t('taskBoard.detail.titleLabel') }}</label>
          <input
            id="tk-detail-title"
            v-model="form.title"
            class="tk-detail__title"
            maxlength="200"
            :title="t('taskBoard.detail.editTitleHint')"
            @blur="saveField('title')"
            @keydown.enter.prevent="($event.target as HTMLInputElement).blur()"
          />
          <q-icon name="edit" size="16px" class="tk-detail__title-edit" aria-hidden="true" />
        </div>

        <dl class="tk-facts">
          <div class="tk-facts__cell">
            <dt class="tk-facts__label">{{ t('taskBoard.detail.propStatus') }}</dt>
            <dd class="tk-facts__val">
              <span class="today-state" :class="`today-state--${badge}`">
                <span v-if="state === 'running'" class="tk-live" aria-hidden="true" />
                {{ t(`taskBoard.state.${state}`) }}
              </span>
            </dd>
          </div>

          <div class="tk-facts__cell">
            <dt class="tk-facts__label">{{ t('taskBoard.detail.propOwner') }}</dt>
            <dd class="tk-facts__val tk-facts__val--row">
              <q-icon
                :name="assigned ? assigneeIcon(task.assignee_kind) : 'person_outline'"
                size="16px"
                class="tk-facts__icon"
                aria-hidden="true"
              />
              <span class="tk-facts__text">
                {{ assigned ? task.assignee_name || task.assignee_id : t('taskBoard.detail.ownerMe') }}
              </span>
            </dd>
          </div>

          <div class="tk-facts__cell">
            <dt class="tk-facts__label">
              <label for="tk-detail-due">{{ t('taskBoard.detail.propDue') }}</label>
            </dt>
            <dd class="tk-facts__val tk-facts__val--due" :class="due ? `tk-due--${due}` : ''">
              <AppDateTimePicker
                v-model="form.due"
                input-id="tk-detail-due"
                dense
                clearable
                @change="onDueChange"
              />
            </dd>
          </div>

          <div class="tk-facts__cell">
            <dt class="tk-facts__label">{{ t('taskBoard.detail.propSource') }}</dt>
            <dd class="tk-facts__val tk-facts__val--row">
              <template v-if="task.source === 'mail' && task.source_ref">
                <q-icon name="mail_outline" size="16px" class="tk-facts__icon" aria-hidden="true" />
                <router-link class="today-link" :to="{ path: '/mail', query: { message: task.source_ref } }">
                  {{ t('taskBoard.detail.openMail') }}
                </router-link>
              </template>
              <template v-else>
                <q-icon
                  :name="assigned ? 'smart_toy' : 'edit_note'"
                  size="16px"
                  class="tk-facts__icon"
                  aria-hidden="true"
                />
                <span class="tk-facts__text">{{ sourceLabel }}</span>
              </template>
            </dd>
          </div>
        </dl>
      </section>

      <!-- 2. 任务说明（文档式去框化正文区） -->
      <section class="tk-detail__block" aria-labelledby="tk-detail-basic">
        <div class="tk-detail__block-head">
          <h3 id="tk-detail-basic" class="tk-detail__h">
            <q-icon name="notes" size="16px" aria-hidden="true" />
            <label for="tk-detail-body">{{ t('taskBoard.detail.body') }}</label>
          </h3>
          <span class="tk-detail__head-hint">{{ t('taskBoard.detail.autoSaveHint') }}</span>
        </div>

        <q-input
          id="tk-detail-body"
          v-model="form.body"
          dense
          outlined
          autogrow
          type="textarea"
          class="tk-textarea tk-textarea--doc"
          :input-style="{ minHeight: '88px' }"
          maxlength="8000"
          :placeholder="t('taskBoard.detail.bodyPlaceholder')"
          @blur="saveField('body')"
        />
      </section>

      <!-- 4. 附件资料 -->
      <section class="tk-detail__block" aria-labelledby="tk-detail-files">
        <div class="tk-detail__block-head">
          <h3 id="tk-detail-files" class="tk-detail__h">
            <q-icon name="attach_file" size="16px" aria-hidden="true" />{{ t('taskBoard.detail.files') }}
            <span v-if="files.length" class="tk-detail__badge today-mono">{{ files.length }}</span>
          </h3>
          <q-btn
            v-if="files.length > 0 || uploads.length > 0"
            flat
            dense
            no-caps
            size="sm"
            icon="add"
            class="tk-detail__h-act"
            :label="t('taskBoard.detail.upload')"
            @click="fileEl?.click()"
          />
        </div>

        <button
          v-if="files.length === 0 && uploads.length === 0"
          type="button"
          class="tk-drop"
          :class="{ 'tk-drop--on': dragging }"
          @click="fileEl?.click()"
        >
          <span class="tk-drop__icon" aria-hidden="true">
            <q-icon name="cloud_upload" size="16px" />
          </span>
          <span class="tk-drop__copy">
            <span class="tk-drop__title">{{ t('taskBoard.detail.filesHint') }}</span>
            <span class="tk-drop__sub">{{ t('taskBoard.detail.filesSubHint') }}</span>
          </span>
        </button>

        <ul v-else class="tk-files">
          <li v-for="f in files" :key="f.id" class="tk-file">
            <a
              v-if="thumbs[f.id]"
              class="tk-file__thumb-link"
              :href="thumbs[f.id]"
              target="_blank"
              rel="noopener"
              :title="f.filename"
            >
              <img class="tk-file__thumb" :src="thumbs[f.id]" :alt="f.filename" />
            </a>
            <span v-else class="tk-file__seat" aria-hidden="true">
              <q-icon :name="fileIcon(f.filename, f.content_type)" size="16px" />
            </span>
            <span class="tk-file__name" :title="f.filename">{{ f.filename }}</span>
            <span class="tk-file__meta today-mono">{{ fileSize(f.size) }}</span>
            <q-btn
              flat
              dense
              round
              size="sm"
              icon="download"
              :aria-label="t('taskBoard.detail.download', { name: f.filename })"
              @click="download(f)"
            />
            <q-btn
              flat
              dense
              round
              size="sm"
              icon="delete_outline"
              :aria-label="t('taskBoard.detail.removeFile', { name: f.filename })"
              @click="removeFile(f)"
            />
          </li>
          <li v-for="u in uploads" :key="u.key" class="tk-file tk-file--pending">
            <span class="tk-file__seat" aria-hidden="true">
              <q-icon name="upload" size="16px" />
            </span>
            <span class="tk-file__name">{{ u.name }}</span>
            <span class="tk-file__meta today-mono" aria-live="polite">
              {{ t('taskBoard.detail.uploading', { pct: u.pct }) }}
            </span>
          </li>
        </ul>

        <p v-if="assigned && state !== 'done'" class="tk-detail__muted">{{ t('taskBoard.detail.filesForward') }}</p>
        <input
          ref="fileEl"
          type="file"
          multiple
          class="tk-hidden-input"
          tabindex="-1"
          aria-hidden="true"
          @change="onPick"
        />
        <p v-if="fileError" class="today-note today-note--danger" role="alert">{{ fileError }}</p>
      </section>

      <!-- 5. 日程安排（扁平化排期区） -->
      <section class="tk-detail__block" aria-labelledby="tk-detail-schedule">
        <div class="tk-detail__block-head">
          <h3 id="tk-detail-schedule" class="tk-detail__h">
            <q-icon name="event_note" size="16px" aria-hidden="true" />{{ t('taskBoard.detail.schedule') }}
            <span v-if="events.length" class="tk-detail__badge today-mono">{{ events.length }}</span>
          </h3>
          <q-btn
            v-if="!schedOpen"
            flat
            dense
            no-caps
            size="sm"
            icon="event_available"
            class="tk-detail__h-act"
            :label="t('taskBoard.detail.scheduleAdd')"
            @click="schedOpen = true"
          />
        </div>

        <p v-if="eventsFailed" class="today-note">{{ t('taskBoard.detail.scheduleFailed') }}</p>
        <p v-else-if="events.length === 0 && !schedOpen" class="tk-detail__muted">
          {{ t('taskBoard.detail.scheduleNone') }}
        </p>

        <ul v-if="events.length" class="tk-events">
          <li v-for="ev in events" :key="ev.id" class="tk-events__item">
            <q-icon name="schedule" size="16px" class="tk-events__icon" aria-hidden="true" />
            <span class="tk-events__time today-mono">{{ dayOrClock(ev.start_at, now) }} – {{ clock(ev.end_at) }}</span>
            <span class="tk-events__title">{{ ev.title }}</span>
          </li>
        </ul>

        <form v-if="schedOpen" class="tk-sched-form" @submit.prevent="addSchedule">
          <div class="tk-sched-form__grid">
            <div class="tk-field">
              <label class="tk-field__label" for="tk-sched-start">{{ t('taskBoard.detail.scheduleStart') }}</label>
              <AppDateTimePicker
                v-model="sched.start"
                input-id="tk-sched-start"
                :clearable="false"
                :default-hour="9"
              />
            </div>
            <div class="tk-field">
              <label class="tk-field__label" for="tk-sched-end">{{ t('taskBoard.detail.scheduleEnd') }}</label>
              <AppDateTimePicker
                v-model="sched.end"
                input-id="tk-sched-end"
                :clearable="false"
                :default-hour="10"
              />
            </div>
          </div>
          <div class="tk-sched-form__acts">
            <q-btn
              type="submit"
              unelevated
              dense
              no-caps
              size="sm"
              color="primary"
              text-color="dark"
              :label="t('taskBoard.detail.scheduleOk')"
              :loading="busy === 'schedule'"
            />
            <q-btn flat dense no-caps size="sm" :label="t('taskBoard.detail.cancel')" @click="schedOpen = false" />
          </div>
        </form>
      </section>

      <!-- 5. 倒数第二行：核心行动指挥卡（任务尚未开始 / AI 执行中 / 成果待验收） -->
      <section class="tk-exec" :class="`tk-exec--${badge}`" aria-labelledby="tk-detail-exec">
        <div class="tk-exec__head">
          <span class="tk-exec__icon" :class="`tk-exec__icon--${badge}`" aria-hidden="true">
            <q-icon :name="execIcon" size="16px" />
          </span>
          <div class="tk-exec__copy">
            <h3 id="tk-detail-exec" class="tk-exec__title">
              {{ t(`taskBoard.detail.execHeading.${state}`) }}
              <span v-if="reason" class="tk-exec__reason">· {{ reason }}</span>
            </h3>
            <p class="tk-exec__desc">{{ execDescription }}</p>
          </div>
        </div>

        <!-- AI 当前步骤播报 -->
        <blockquote v-if="assigned && state !== 'done' && run?.detail" class="tk-exec__step" aria-live="polite">
          <span class="tk-exec__step-label">{{ t('taskBoard.detail.step') }}</span>
          <span class="tk-exec__step-text">{{ run.detail }}</span>
        </blockquote>

        <!-- AI 真实执行回执与最新回复摘要 -->
        <div v-if="assigned && task.session_id && receiptLoaded" class="tk-receipt">
          <div class="tk-receipt__head">
            <span class="tk-receipt__title">
              <q-icon name="receipt_long" size="14px" aria-hidden="true" />
              {{ t('taskBoard.detail.receiptTitle') }}
            </span>
            <span
              v-if="receiptTools.length > 0"
              class="tk-receipt__count today-mono"
            >
              {{ t('taskBoard.detail.receiptToolCount', { n: receiptTools.length }) }}
            </span>
            <span v-else-if="state === 'review'" class="tk-receipt__warn">
              <q-icon name="warning_amber" size="13px" aria-hidden="true" />
              {{ t('taskBoard.detail.receiptNoTools') }}
            </span>
          </div>

          <div v-if="receiptTools.length > 0" class="tk-receipt__tools">
            <span
              v-for="tool in receiptTools"
              :key="tool.id"
              class="tk-receipt__pill today-mono"
              :class="tool.ok ? 'tk-receipt__pill--ok' : 'tk-receipt__pill--fail'"
              :title="tool.summary"
            >
              <q-icon :name="tool.ok ? 'check_circle' : 'cancel'" size="13px" aria-hidden="true" />
              <span>{{ tool.name }}</span>
              <span v-if="tool.note" class="tk-receipt__pill-note">· {{ tool.note }}</span>
            </span>
          </div>

          <div v-if="latestReply" class="tk-receipt__reply">
            <span class="tk-receipt__reply-label">{{ t('taskBoard.detail.latestReply') }}</span>
            <p class="tk-receipt__reply-text">{{ latestReply }}</p>
          </div>
        </div>

        <!-- 已完成操作 -->
        <template v-if="state === 'done'">
          <div class="tk-exec__acts">
            <q-btn
              outline
              dense
              no-caps
              icon="replay"
              class="tk-btn-action"
              :label="t('tasksPage.reopen')"
              :loading="busy === 'status'"
              @click="setStatus('open')"
            />
          </div>
        </template>

        <!-- 我的任务：待办 / 我在做 -->
        <template v-else-if="!assigned">
          <div class="tk-exec__acts">
            <q-btn
              v-if="state === 'todo'"
              unelevated
              dense
              no-caps
              color="primary"
              text-color="dark"
              icon="play_arrow"
              class="tk-btn-action tk-btn-action--primary"
              :label="t('taskBoard.actions.start')"
              :loading="busy === 'status'"
              @click="setStatus('doing')"
            />
            <q-btn
              v-else
              unelevated
              dense
              no-caps
              color="primary"
              text-color="dark"
              icon="check"
              class="tk-btn-action tk-btn-action--primary"
              :label="t('taskBoard.actions.complete')"
              :loading="busy === 'status'"
              @click="setStatus('done')"
            />
            <q-btn
              outline
              dense
              no-caps
              icon="smart_toy"
              class="tk-btn-action tk-btn-action--secondary tk-btn-action--ai"
              :label="t('taskBoard.actions.dispatch')"
              :loading="busy === 'dispatch'"
            >
              <TaskRecipientMenu @pick="onDispatch" />
            </q-btn>
            <q-btn
              v-if="state === 'todo'"
              flat
              dense
              no-caps
              icon="check"
              class="tk-btn-action tk-btn-action--ghost tk-btn-action--end"
              :label="t('taskBoard.actions.complete')"
              :loading="busy === 'status'"
              @click="setStatus('done')"
            />
            <q-btn
              v-else
              flat
              dense
              no-caps
              icon="undo"
              class="tk-btn-action tk-btn-action--ghost tk-btn-action--end"
              :label="t('taskBoard.actions.toTodo')"
              :loading="busy === 'status'"
              @click="setStatus('open')"
            />
          </div>

          <div class="tk-exec__note-box">
            <button
              type="button"
              class="tk-exec__note-toggle"
              :aria-expanded="noteOpen || Boolean(note.trim())"
              @click="noteOpen = !noteOpen"
            >
              <q-icon :name="noteOpen || note.trim() ? 'expand_more' : 'add'" size="16px" aria-hidden="true" />
              <span>{{ t('taskBoard.detail.noteToggle') }}</span>
            </button>
            <div v-if="noteOpen || note.trim()" class="tk-exec__note-panel">
              <p class="tk-exec__note-hint">{{ t('taskBoard.detail.noteHint') }}</p>
              <q-input
                v-model="note"
                dense
                outlined
                autogrow
                type="textarea"
                class="tk-exec__note tk-textarea"
                :placeholder="t('taskBoard.detail.notePlaceholder')"
                :aria-label="t('taskBoard.detail.note')"
              />
            </div>
          </div>
        </template>

        <!-- AI 任务：执行中 / 等待回复 / 受阻 / 待验收 -->
        <template v-else>
          <div class="tk-exec__acts">
            <q-btn
              v-if="state === 'review'"
              unelevated
              dense
              no-caps
              color="primary"
              text-color="dark"
              icon="verified"
              class="tk-btn-action tk-btn-action--primary"
              :label="t('today.delegated.accept')"
              :loading="busy === 'status'"
              @click="setStatus('done')"
            />
            <q-btn
              v-if="canRetry && talks && state === 'stuck'"
              unelevated
              dense
              no-caps
              color="primary"
              text-color="dark"
              icon="refresh"
              class="tk-btn-action tk-btn-action--primary"
              :label="t('taskBoard.detail.retry')"
              :loading="busy === 'retry'"
              @click="retry"
            />
            <q-btn
              :unelevated="state !== 'review' && !(canRetry && talks && state === 'stuck')"
              :outline="state === 'review' || (canRetry && talks && state === 'stuck')"
              dense
              no-caps
              :color="state !== 'review' && !(canRetry && talks && state === 'stuck') ? 'primary' : undefined"
              :text-color="state !== 'review' && !(canRetry && talks && state === 'stuck') ? 'dark' : undefined"
              icon="forum"
              class="tk-btn-action"
              :class="
                state !== 'review' && !(canRetry && talks && state === 'stuck')
                  ? 'tk-btn-action--primary'
                  : 'tk-btn-action--secondary'
              "
              :label="t('taskBoard.detail.openSession')"
              :to="sessionTo"
            />
            <q-btn
              v-if="state === 'running' && talks"
              outline
              dense
              no-caps
              icon="stop_circle"
              class="tk-btn-action tk-btn-action--secondary"
              :label="t('taskBoard.detail.stop')"
              :loading="busy === 'stop'"
              @click="stop"
            />
            <q-btn
              flat
              dense
              no-caps
              icon="more_horiz"
              class="tk-btn-action tk-btn-action--ghost tk-btn-action--end"
              :label="t('taskBoard.detail.more')"
            >
              <q-menu anchor="bottom right" self="top right">
                <q-list dense class="tk-moves">
                  <q-item clickable :disable="busy !== ''">
                    <q-item-section avatar><q-icon name="swap_horiz" size="16px" /></q-item-section>
                    <q-item-section>{{ t('taskBoard.detail.reassign') }}</q-item-section>
                    <TaskRecipientMenu @pick="onReassign" />
                  </q-item>
                  <q-item v-close-popup clickable :disable="busy !== ''" @click="takeBack">
                    <q-item-section avatar><q-icon name="person_outline" size="16px" /></q-item-section>
                    <q-item-section>{{ t('taskBoard.detail.takeBack') }}</q-item-section>
                  </q-item>
                  <q-item v-if="state !== 'review'" v-close-popup clickable :disable="busy !== ''" @click="drop">
                    <q-item-section avatar><q-icon name="task_alt" size="16px" /></q-item-section>
                    <q-item-section>{{ t('taskBoard.detail.drop') }}</q-item-section>
                  </q-item>
                </q-list>
              </q-menu>
            </q-btn>
          </div>

          <p v-if="!talks" class="tk-detail__muted tk-exec__divider">{{ t('taskBoard.detail.noSession') }}</p>
          <form v-else class="tk-exec__follow tk-exec__divider" @submit.prevent="sendFollow">
            <label class="tk-field__label" for="tk-detail-follow">
              {{ t(state === 'review' ? 'taskBoard.detail.rework' : 'taskBoard.detail.followUp') }}
            </label>
            <q-input
              id="tk-detail-follow"
              v-model="follow"
              dense
              outlined
              autogrow
              type="textarea"
              class="tk-textarea"
              :placeholder="
                t(state === 'review' ? 'taskBoard.detail.reworkPlaceholder' : 'taskBoard.detail.followUpPlaceholder')
              "
              @keydown.enter.ctrl.prevent="sendFollow"
            />
            <div class="tk-exec__follow-bar">
              <span class="tk-detail__muted">{{ t('taskBoard.detail.sendHint') }}</span>
              <q-btn
                unelevated
                dense
                no-caps
                size="sm"
                color="primary"
                text-color="dark"
                icon="send"
                :label="t(state === 'review' ? 'taskBoard.detail.reworkSend' : 'taskBoard.detail.send')"
                :loading="busy === 'follow'"
                :disable="!follow.trim()"
                @click="sendFollow"
              />
            </div>
          </form>
        </template>
      </section>

      <!-- 6. 最底部：阶段进度轨 -->
      <ol
        class="tk-steps tk-steps--bottom"
        :class="{ 'tk-steps--three': lifecycleColumns.length === 3 }"
        :aria-label="t('taskBoard.detail.lifecycle')"
      >
        <li
          v-for="(col, index) in lifecycleColumns"
          :key="col"
          class="tk-steps__item"
          :class="{
            'tk-steps__item--done': index < stepIndex,
            'tk-steps__item--on': index === stepIndex,
          }"
          :aria-current="index === stepIndex ? 'step' : undefined"
        >
          <span class="tk-steps__node" aria-hidden="true">
            <q-icon v-if="index < stepIndex" name="check" size="12px" />
            <span v-else class="today-mono">{{ index + 1 }}</span>
          </span>
          <span class="tk-steps__label">{{ t(`taskBoard.col.${col}`) }}</span>
        </li>
      </ol>

      <p v-if="dragging" class="tk-detail__drop" aria-hidden="true">{{ t('taskBoard.composer.dropHint') }}</p>
    </div>

    <template #actions>
      <q-btn
        flat
        no-caps
        color="negative"
        icon="delete_outline"
        class="tk-detail__delete"
        :label="t('taskBoard.detail.delete')"
        :loading="busy === 'delete'"
        @click="remove"
      />
      <span class="tk-detail__esc">
        <kbd class="tk-kbd">Esc</kbd>
        <span>{{ t('taskBoard.detail.escHint') }}</span>
      </span>
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, onUnmounted, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDateTimePicker from '../../../components/common/AppDateTimePicker.vue';
import AppDialog from '../../../components/common/AppDialog.vue';
import TaskRecipientMenu from '../../../components/tasks/TaskRecipientMenu.vue';
import { confirm } from '../../../composables/useAppConfirm';
import { parseKratosApiError } from '../../../utils/kratosError';
import { retrySession, stopGeneration } from '../../chat/api';
import { getSessionTimeline } from '../../session/api';
import {
  assignOfficeTask,
  deleteOfficeTask,
  deleteTaskFile,
  downloadTaskFile,
  fetchTaskFile,
  listTaskEvents,
  listTaskFiles,
  scheduleTask,
  setOfficeTaskStatus,
  TASK_FILE_MAX_BYTES,
  TASK_FILES_MAX,
  updateOfficeTask,
  uploadTaskFile,
} from '../../office/api';
import type { OfficeEventRow, OfficeTaskFileRow, OfficeTaskRow, OfficeTaskStatus } from '../../office/types';
import type { Recipient } from '../../today/command';
import { clock, dayOrClock, type DelegatedRow } from '../../today/logic';
import { BOARD_COLUMNS, assigneeIcon, dueState, fileIcon, fileSize, talksInSession } from '../board';
import { useTaskDispatch } from '../useTaskDispatch';

const props = defineProps<{
  open: boolean;
  task: OfficeTaskRow | null;
  /** AI 执行进度（派给 AI 的任务才有） */
  run: DelegatedRow | null;
  now: Date;
}>();

const emit = defineEmits<{
  close: [];
  /** 任务变了（或被删），父级重读列表 */
  changed: [];
  say: [text: string, error: boolean, link?: string];
  /** 状态变了的那一行（页面列表里可能已经没有它了，比如今日页不读已完成的） */
  updated: [task: OfficeTaskRow];
}>();

const { t, locale } = useI18n();
const { dispatch, sendFollowUp, sendFiles, ensureRecipients } = useTaskDispatch();

type Busy = '' | 'status' | 'dispatch' | 'assign' | 'stop' | 'retry' | 'follow' | 'schedule' | 'delete';

const form = reactive({ title: '', body: '', due: '' });
const files = ref<OfficeTaskFileRow[]>([]);
const thumbs = reactive<Record<string, string>>({});
const uploads = ref<{ key: string; name: string; pct: number }[]>([]);
const fileError = ref('');
const events = ref<OfficeEventRow[]>([]);
const eventsFailed = ref(false);
const note = ref('');
const noteOpen = ref(false);
const follow = ref('');
const busy = ref<Busy>('');
const dragging = ref(false);
const fileEl = ref<HTMLInputElement | null>(null);
const sched = reactive({ start: '', end: '' });
const schedOpen = ref(false);
let dragDepth = 0;

type ReceiptToolItem = { id: string; name: string; ok: boolean; note: string; summary: string };
const receiptLoaded = ref(false);
const receiptTools = ref<ReceiptToolItem[]>([]);
const latestReply = ref('');

async function loadSessionReceipt(sessionId: string) {
  if (!sessionId) {
    receiptLoaded.value = false;
    receiptTools.value = [];
    latestReply.value = '';
    return;
  }
  try {
    const tl = await getSessionTimeline(sessionId, { limit: 30, sort_order: 'desc' });
    if (props.task?.session_id !== sessionId) return;
    const tools: ReceiptToolItem[] = [];
    let reply = '';
    for (const item of tl.items) {
      if (item.kind === 'tool' && tools.length < 6) {
        const ok = item.status === 'success' || item.status === 'ok' || item.status === 'completed';
        let note = '';
        const raw = item.detail_json || item.preview || '';
        if (item.title === 'mail_send' && ok) {
          try {
            const parsed = JSON.parse(raw) as { to?: string; sent?: boolean; attachment_count?: number };
            if (parsed.to) {
              note = `已发至 ${parsed.to}${parsed.attachment_count ? ` (${parsed.attachment_count}附件)` : ''}`;
            }
          } catch {
            note = '已发送';
          }
        } else if (!ok) {
          note = '失败';
        }
        tools.push({
          id: item.id,
          name: item.title || 'tool',
          ok,
          note,
          summary: (item.preview || '').slice(0, 160),
        });
      } else if (!reply && item.kind === 'message' && item.side !== 'right') {
        const txt = (item.content_markdown || item.preview || '').trim();
        if (txt) reply = txt.length > 260 ? `${txt.slice(0, 260)}…` : txt;
      }
    }
    receiptTools.value = tools.reverse();
    latestReply.value = reply;
    receiptLoaded.value = true;
  } catch {
    receiptLoaded.value = false;
  }
}

const assigned = computed(() => Boolean(props.task?.assignee_kind));
const talks = computed(() => talksInSession(props.task?.assignee_kind));

/** todo 待办 | doing 我在做 | running AI 在做 | waiting 等你回复 | stuck 卡住了 | review 待验收 | done 已完成 */
const state = computed(() => {
  const task = props.task;
  if (!task) return 'todo';
  if (task.status === 'done') return 'done';
  if (assigned.value) {
    if (props.run?.state === 'review') return 'review';
    if (props.run?.state === 'stuck') return props.run.waiting ? 'waiting' : 'stuck';
    return 'running';
  }
  return task.status === 'doing' ? 'doing' : 'todo';
});

const badge = computed(() => {
  switch (state.value) {
    case 'stuck':
    case 'waiting':
      return 'stuck';
    case 'review':
      return 'review';
    case 'done':
      return 'done';
    case 'todo':
      return 'idle';
    default:
      return 'running';
  }
});

const lifecycleColumns = computed(() => (assigned.value ? BOARD_COLUMNS : (['todo', 'doing', 'done'] as const)));

const stepIndex = computed(() => {
  if (state.value === 'todo') return 0;
  if (state.value === 'done') return lifecycleColumns.value.length - 1;
  if (state.value === 'review') return 2;
  return 1;
});

const execIcon = computed(() => {
  switch (state.value) {
    case 'todo':
      return 'play_circle_outline';
    case 'doing':
      return 'bolt';
    case 'running':
      return 'smart_toy';
    case 'waiting':
      return 'help_outline';
    case 'stuck':
      return 'error_outline';
    case 'review':
      return 'fact_check';
    case 'done':
      return 'check_circle_outline';
    default:
      return 'play_circle_outline';
  }
});

const execDescription = computed(() => {
  switch (state.value) {
    case 'done':
      return t('taskBoard.detail.doneLine', { time: updatedAt.value || '—' });
    case 'todo':
      return t('taskBoard.detail.notAssigned');
    case 'doing':
      return t('taskBoard.detail.mineDoing');
    case 'review':
      return t('taskBoard.detail.aiReviewHint');
    case 'waiting':
      return t('taskBoard.detail.aiWaitingHint');
    case 'stuck':
      return t('taskBoard.detail.aiStuckHint');
    default:
      return t('taskBoard.detail.aiRunningHint');
  }
});

const sourceLabel = computed(() => {
  const task = props.task;
  if (!task) return '';
  if (task.source === 'mail') return t('taskBoard.detail.sourceMail');
  if (task.source === 'delegate' || assigned.value) return t('taskBoard.detail.sourceDelegate');
  return t('taskBoard.detail.sourceManual');
});

// 卡住的原因：失败 / 被取消 / 等你回复；刚派出去还没有态势的写「刚派出」
const reason = computed(() => {
  const situation = props.run?.situation ?? '';
  if (state.value === 'running' && !situation) return t('taskBoard.detail.reasonFresh');
  if (['failed', 'cancelled', 'waiting', 'queued'].includes(situation))
    return t(`taskBoard.detail.reason.${situation}`);
  return '';
});

// 失败 / 取消的可以重试上一轮（会话说能重试，或明确失败了）
const canRetry = computed(
  () => state.value === 'stuck' && (props.run?.retryAvailable || props.run?.situation === 'failed'),
);

const due = computed(() => (props.task && state.value !== 'done' ? dueState(props.task.due_at, props.now) : ''));

const updatedAt = computed(() => dayOrClock(props.run?.at || props.task?.updated_at || '', props.now));

/** 顶栏「下达任务 月日 时分」格式（如 12月09日 18:07） */
const assignedAtText = computed(() => {
  const raw = props.task?.created_at || props.task?.updated_at || '';
  if (!raw) return '';
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  const mm = pad(d.getMonth() + 1);
  const dd = pad(d.getDate());
  const hh = pad(d.getHours());
  const min = pad(d.getMinutes());
  return locale.value.startsWith('zh') ? `${mm}月${dd}日 ${hh}:${min}` : `${mm}-${dd} ${hh}:${min}`;
});

const sessionTo = computed(() => {
  const task = props.task;
  if (!task?.session_id) return task ? { path: '/chat', query: { task: `office:${task.id}` } } : '/chat';
  if (task.assignee_kind !== 'agent' && task.assignee_kind !== 'team') {
    return { path: '/chat', query: { session: task.session_id } };
  }
  const owner = task.assignee_kind === 'team' ? 'team' : 'agent';
  return { path: '/chat', query: { session: task.session_id, [owner]: task.assignee_id } };
});

const runRef = computed(() => ({
  sessionId: props.task?.session_id,
  assigneeKind: props.task?.assignee_kind,
  assigneeId: props.task?.assignee_id,
}));

/** ISO → datetime-local 输入框的本地时间串 */
function toLocalInput(iso: string): string {
  const d = new Date(iso);
  if (!iso || Number.isNaN(d.getTime())) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function errText(err: unknown): string {
  return parseKratosApiError(err).message || (err instanceof Error ? err.message : '') || 'error';
}

function clearThumbs() {
  for (const key of Object.keys(thumbs)) {
    URL.revokeObjectURL(thumbs[key]!);
    delete thumbs[key];
  }
}
onUnmounted(clearThumbs);

async function loadFiles(taskId: string) {
  try {
    files.value = await listTaskFiles(taskId);
  } catch (err) {
    fileError.value = t('taskBoard.detail.filesFailed', { message: errText(err) });
    return;
  }
  // 图片附件给缩略图（只取 2MB 以内的，免得一打开就拉一堆大图）
  for (const f of files.value) {
    if (!f.content_type.startsWith('image/') || f.size > 2 * 1024 * 1024 || thumbs[f.id]) continue;
    fetchTaskFile(f.id)
      .then((blob) => {
        if (props.task?.id === taskId) thumbs[f.id] = URL.createObjectURL(blob);
      })
      .catch(() => undefined);
  }
}

async function loadEvents(taskId: string) {
  eventsFailed.value = false;
  try {
    events.value = await listTaskEvents(taskId);
  } catch {
    events.value = [];
    eventsFailed.value = true;
  }
}

function resetSchedule() {
  const start = new Date(Date.now() + 60 * 60 * 1000);
  start.setMinutes(0, 0, 0);
  sched.start = toLocalInput(start.toISOString());
  sched.end = toLocalInput(new Date(start.getTime() + 60 * 60 * 1000).toISOString());
}

// 换了任务（或打开）时重置表单并读附件、日程
watch(
  () => [props.open, props.task?.id] as const,
  ([open, id], prev) => {
    if (!open || !id) return;
    const task = props.task!;
    form.title = task.title;
    form.body = task.body;
    form.due = toLocalInput(task.due_at);
    if (prev?.[1] !== id) {
      clearThumbs();
      files.value = [];
      events.value = [];
      note.value = '';
      noteOpen.value = false;
      follow.value = '';
      fileError.value = '';
      schedOpen.value = false;
      resetSchedule();
    }
    void loadFiles(id);
    void loadEvents(id);
    void loadSessionReceipt(task.session_id);
    void ensureRecipients();
  },
  { immediate: true },
);

// 列表刷新带来新数据时，没在编辑的字段跟着更新
watch(
  () => props.task,
  (task) => {
    if (!task) return;
    const active = document.activeElement as HTMLElement | null;
    if (!active?.closest('.tk-detail')) {
      form.title = task.title;
      form.body = task.body;
      form.due = toLocalInput(task.due_at);
    }
  },
);

async function saveField(field: 'title' | 'body') {
  const task = props.task;
  if (!task) return;
  const value = form[field].trim();
  if (value === task[field].trim()) return;
  if (field === 'title' && !value) {
    form.title = task.title;
    return;
  }
  try {
    await updateOfficeTask(task.id, { [field]: value });
    emit('say', t('taskBoard.detail.saved'), false);
    emit('changed');
  } catch (err) {
    emit('say', t('today.tasks.saveFailed', { message: errText(err) }), true);
  }
}

async function saveDue() {
  const task = props.task;
  if (!task || !form.due) return;
  try {
    await updateOfficeTask(task.id, { dueAt: new Date(form.due).toISOString() });
    emit('changed');
  } catch (err) {
    emit('say', t('today.tasks.saveFailed', { message: errText(err) }), true);
  }
}

async function clearDue() {
  const task = props.task;
  if (!task) return;
  form.due = '';
  try {
    await updateOfficeTask(task.id, { dueAt: null });
    emit('changed');
  } catch (err) {
    emit('say', t('today.tasks.saveFailed', { message: errText(err) }), true);
  }
}

async function onDueChange(val: string) {
  if (val) await saveDue();
  else await clearDue();
}

// ——— 附件（派给 AI 后新加的，同时转给执行者）———

async function upload(list: FileList | File[] | null | undefined) {
  const task = props.task;
  if (!task) return;
  fileError.value = '';
  const done: File[] = [];
  for (const file of Array.from(list ?? [])) {
    if (files.value.length + uploads.value.length >= TASK_FILES_MAX) {
      fileError.value = t('taskBoard.composer.tooMany', { n: TASK_FILES_MAX });
      break;
    }
    if (file.size > TASK_FILE_MAX_BYTES) {
      fileError.value = t('taskBoard.composer.tooLarge', { name: file.name });
      continue;
    }
    const entry = reactive({ key: `${Date.now()}:${file.name}`, name: file.name, pct: 0 });
    uploads.value.push(entry);
    try {
      const row = await uploadTaskFile(task.id, file, (ratio) => (entry.pct = Math.round(ratio * 100)));
      files.value.push(row);
      done.push(file);
    } catch (err) {
      fileError.value = t('taskBoard.composer.uploadFailed', { names: `${file.name}（${errText(err)}）` });
    } finally {
      uploads.value = uploads.value.filter((u) => u !== entry);
    }
  }
  if (done.length && assigned.value && state.value !== 'done') {
    const error = await sendFiles(runRef.value, done);
    emit(
      'say',
      error ? t('taskBoard.detail.forwardFailed', { message: error }) : t('taskBoard.detail.forwarded'),
      !!error,
    );
  }
  void loadFiles(task.id);
  emit('changed');
}

function onPick(event: Event) {
  const input = event.target as HTMLInputElement;
  void upload(input.files);
  input.value = '';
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
  void upload(event.dataTransfer?.files);
}

function onPaste(event: ClipboardEvent) {
  const pasted = Array.from(event.clipboardData?.files ?? []);
  if (pasted.length) {
    event.preventDefault();
    void upload(pasted);
  }
}

async function download(f: OfficeTaskFileRow) {
  try {
    await downloadTaskFile(f);
  } catch (err) {
    fileError.value = errText(err);
  }
}

async function removeFile(f: OfficeTaskFileRow) {
  const ok = await confirm({
    title: t('taskBoard.detail.removeFileTitle'),
    message: t('taskBoard.detail.removeFileConfirm', { name: f.filename }),
    tone: 'danger',
    confirmLabel: t('taskBoard.detail.removeFileOk'),
  });
  if (!ok) return;
  try {
    await deleteTaskFile(f.id);
    files.value = files.value.filter((x) => x.id !== f.id);
    emit('changed');
  } catch (err) {
    fileError.value = errText(err);
  }
}

// ——— 执行 ———

async function act(kind: Busy, action: () => Promise<string | void>, okText = '') {
  busy.value = kind;
  try {
    const error = await action();
    if (error) emit('say', error, true);
    else {
      if (okText) emit('say', okText, false);
      emit('changed');
    }
  } catch (err) {
    emit('say', t('today.tasks.saveFailed', { message: errText(err) }), true);
  } finally {
    busy.value = '';
  }
}

function setStatus(status: OfficeTaskStatus) {
  const task = props.task;
  if (!task) return;
  const text =
    status === 'done'
      ? t(assigned.value ? 'today.delegated.accepted' : 'today.tasks.completed', { title: task.title })
      : '';
  return act('status', async () => void emit('updated', await setOfficeTaskStatus(task.id, status)), text);
}

/** 不再跟进：卡住 / 在做的 AI 任务直接结掉（会话不动） */
function drop() {
  const task = props.task;
  if (!task) return;
  return act(
    'status',
    async () => void emit('updated', await setOfficeTaskStatus(task.id, 'done')),
    t('today.delegated.dropped', { title: task.title }),
  );
}

async function onDispatch(recipient: Recipient) {
  const task = props.task;
  if (!task) return;
  busy.value = 'dispatch';
  const outcome = await dispatch({ ...task, file_count: files.value.length }, recipient, note.value);
  busy.value = '';
  if (outcome.ok) {
    note.value = '';
    noteOpen.value = false;
    emit(
      'say',
      outcome.task ? t('taskBoard.dispatch.ok', { name: recipient.name }) : t('taskBoard.dispatch.notRecorded'),
      !outcome.task,
      outcome.link,
    );
    emit('changed');
  } else {
    emit('say', t('taskBoard.dispatch.failed', { message: outcome.message }), true, outcome.link);
  }
}

/** 改派：在跑的先停下，再开新会话派给另一个执行者（原会话留着可查） */
async function onReassign(recipient: Recipient) {
  if (state.value === 'running' && props.task?.session_id) {
    await stopGeneration(props.task.session_id).catch(() => false);
  }
  await onDispatch(recipient);
}

function takeBack() {
  const task = props.task;
  if (!task) return;
  return act(
    'assign',
    async () => void emit('updated', await assignOfficeTask(task.id, null)),
    t('taskBoard.detail.takenBack', { title: task.title }),
  );
}

function stop() {
  const sessionId = props.task?.session_id;
  if (!sessionId) return;
  return act(
    'stop',
    async () => ((await stopGeneration(sessionId)) ? '' : t('taskBoard.detail.stopNothing')),
    t('taskBoard.detail.stopped'),
  );
}

/**
 * 重试：先让会话重跑上一轮；会话里没有可重跑的回合（比如执行者还没接手就失败了）时，
 * 把任务说明在同一个会话里再发一遍，效果一样是「重新开始」。
 */
function retry() {
  const task = props.task;
  const sessionId = task?.session_id;
  if (!task || !sessionId) return;
  return act(
    'retry',
    async () => {
      const retried = await retrySession(sessionId).catch(() => false);
      if (retried) return;
      const error = await sendFollowUp(runRef.value, [task.title, task.body].filter((s) => s.trim()).join('\n\n'));
      if (error) return t('taskBoard.detail.retryFailed', { message: error });
    },
    t('taskBoard.detail.retried'),
  );
}

async function sendFollow() {
  const task = props.task;
  if (!task || !follow.value.trim() || busy.value) return;
  const rework = state.value === 'review';
  const text = rework ? t('taskBoard.detail.reworkPrefix', { text: follow.value.trim() }) : follow.value;
  await act(
    'follow',
    async () => {
      const error = await sendFollowUp(runRef.value, text);
      if (error) return t('taskBoard.detail.sendFailed', { message: error });
      follow.value = '';
    },
    t(rework ? 'taskBoard.detail.reworkSent' : 'taskBoard.detail.sent', { title: task.title }),
  );
}

// ——— 关联 ———

async function addSchedule() {
  const task = props.task;
  if (!task || !sched.start || !sched.end) return;
  const start = new Date(sched.start);
  const end = new Date(sched.end);
  if (!(end > start)) return emit('say', t('taskBoard.detail.scheduleOrder'), true);
  busy.value = 'schedule';
  try {
    await scheduleTask(task, start.toISOString(), end.toISOString());
    emit('say', t('taskBoard.detail.scheduled'), false);
    schedOpen.value = false;
    resetSchedule();
    void loadEvents(task.id);
  } catch (err) {
    const conflict = parseKratosApiError(err).status === 409;
    emit(
      'say',
      conflict ? t('taskBoard.detail.conflict') : t('today.tasks.saveFailed', { message: errText(err) }),
      true,
    );
  } finally {
    busy.value = '';
  }
}

async function remove() {
  const task = props.task;
  if (!task) return;
  const ok = await confirm({
    title: t('taskBoard.detail.delete'),
    message: t('taskBoard.detail.deleteConfirm', { title: task.title }),
    tone: 'danger',
    confirmLabel: t('taskBoard.detail.deleteOk'),
  });
  if (!ok) return;
  busy.value = 'delete';
  try {
    await deleteOfficeTask(task.id);
    emit('say', t('taskBoard.detail.deleted', { title: task.title }), false);
    emit('changed');
    emit('close');
  } catch (err) {
    emit('say', t('today.tasks.saveFailed', { message: errText(err) }), true);
  } finally {
    busy.value = '';
  }
}
</script>
