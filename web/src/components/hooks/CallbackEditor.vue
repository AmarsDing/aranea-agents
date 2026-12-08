<template>
  <div class="callback-editor">
    <section class="callback-editor__section">
      <div class="callback-editor__section-head">
        <span class="callback-editor__section-title">{{ t('hooksPage.callbackEditor.sectionSummary') }}</span>
        <span class="hook-tag hook-tag--point">{{ callbackPointLabel(localRule.callback_point, t) }}</span>
        <span :class="actionTagClass(localRule.action.type)">{{ actionTypeLabel(localRule.action.type, t) }}</span>
      </div>
      <div class="op-form-grid-2">
        <div class="op-form-field">
          <label class="op-form-field__label">{{ t('hooksPage.callbackEditor.fieldCallbackPoint') }}</label>
          <q-select
            v-model="localRule.callback_point"
            dense
            outlined
            emit-value
            map-options
            :options="pointOptions"
            @update:model-value="emitChange"
          />
        </div>
        <div class="op-form-field">
          <label class="op-form-field__label">{{ t('hooksPage.callbackEditor.fieldAction') }}</label>
          <q-select
            v-model="localRule.action.type"
            dense
            outlined
            emit-value
            map-options
            :options="actionOptions"
            @update:model-value="emitChange"
          />
        </div>
        <div class="op-form-field">
          <label class="op-form-field__label">
            <span>{{ t('hooksPage.callbackEditor.fieldSortOrder') }}</span>
            <button type="button" class="app-hint-btn" :aria-label="t('hooksPage.callbackEditor.fieldSortOrder')">
              <q-icon name="error_outline" size="16px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
                {{ t('hooksPage.callbackEditor.sortOrderHint') }}
              </q-tooltip>
            </button>
          </label>
          <q-input v-model.number="sortOrder" dense outlined type="number" @update:model-value="emitMeta" />
        </div>
      </div>
    </section>

    <q-expansion-item
      dense-toggle
      default-opened
      icon="filter_alt"
      :label="t('hooksPage.callbackEditor.expansionCondition')"
      header-class="callback-editor__expansion-head"
    >
      <div class="callback-editor__panel op-form-grid-2">
        <div class="op-form-field">
          <label class="op-form-field__label">
            <span>{{ t('hooksPage.callbackEditor.fieldAgentId') }}</span>
            <button type="button" class="app-hint-btn" :aria-label="t('hooksPage.callbackEditor.fieldAgentId')">
              <q-icon name="error_outline" size="16px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
                {{
                  lockAgentId
                    ? t('hooksPage.callbackEditor.agentIdLockedHint')
                    : t('hooksPage.callbackEditor.agentIdHint')
                }}
              </q-tooltip>
            </button>
          </label>
          <q-input
            v-model="localRule.condition.agent_id"
            dense
            outlined
            :clearable="!lockAgentId"
            :disable="lockAgentId"
            @update:model-value="emitChange"
          />
        </div>

        <div class="op-form-field">
          <label class="op-form-field__label">
            <span>{{ t('hooksPage.callbackEditor.fieldToolName') }}</span>
            <button type="button" class="app-hint-btn" :aria-label="t('hooksPage.callbackEditor.fieldToolName')">
              <q-icon name="error_outline" size="16px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
                {{ t('hooksPage.callbackEditor.toolNameHint') }}
              </q-tooltip>
            </button>
          </label>
          <q-select
            v-if="useToolSelect"
            v-model="localRule.condition.tool_name"
            dense
            outlined
            clearable
            use-input
            emit-value
            map-options
            :disable="!toolPoint"
            :options="filteredToolOptions"
            :loading="loadingToolOptions"
            @filter="onToolFilter"
            @update:model-value="emitChange"
          >
            <template #option="scope">
              <q-item v-bind="scope.itemProps">
                <q-item-section>
                  <q-item-label>{{ scope.opt.label }}</q-item-label>
                </q-item-section>
                <q-item-section v-if="enabledToolSet.has(scope.opt.value)" side>
                  <q-badge outline color="positive" :label="t('hooksPage.callbackEditor.toolEnabledBadge')" />
                </q-item-section>
              </q-item>
            </template>
          </q-select>
          <q-input
            v-else
            v-model="localRule.condition.tool_name"
            dense
            outlined
            clearable
            :disable="!toolPoint"
            @update:model-value="emitChange"
          />
        </div>

        <div class="op-form-field">
          <label class="op-form-field__label">
            <span>{{ t('hooksPage.callbackEditor.fieldEventType') }}</span>
            <button type="button" class="app-hint-btn" :aria-label="t('hooksPage.callbackEditor.fieldEventType')">
              <q-icon name="error_outline" size="16px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
                {{ t('hooksPage.callbackEditor.eventTypeHint') }}
              </q-tooltip>
            </button>
          </label>
          <q-select
            v-model="localRule.condition.event_type"
            dense
            outlined
            clearable
            emit-value
            map-options
            :disable="!onEventPoint"
            :options="eventTypeOptions"
            @update:model-value="emitChange"
          />
        </div>
      </div>
    </q-expansion-item>

    <q-expansion-item
      dense-toggle
      default-opened
      icon="bolt"
      :label="t('hooksPage.callbackEditor.expansionAction')"
      header-class="callback-editor__expansion-head"
    >
      <div class="callback-editor__panel callback-editor__action-stack">
        <template v-if="showNotifyFields">
          <div class="op-form-field">
            <label class="op-form-field__label">{{ t('hooksPage.callbackEditor.fieldWebhookUrl') }}</label>
            <q-input
              v-model="localRule.action.webhook_url"
              dense
              outlined
              :error="webhookUrlError !== ''"
              :error-message="webhookUrlError"
              @update:model-value="onWebhookUrlChange"
            />
          </div>

          <div class="op-form-field">
            <label class="op-form-field__label">
              <span>{{ t('hooksPage.callbackEditor.fieldWebhookSecret') }}</span>
              <button type="button" class="app-hint-btn" :aria-label="t('hooksPage.callbackEditor.fieldWebhookSecret')">
                <q-icon name="error_outline" size="16px" aria-hidden="true" />
                <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
                  {{ t('hooksPage.callbackEditor.webhookSecretHint') }} · {{ t('ops.hooks.secretKeepHint') }}
                </q-tooltip>
              </button>
            </label>
            <q-input
              v-model="localRule.action.webhook_secret"
              dense
              outlined
              :type="showSecret ? 'text' : 'password'"
              :placeholder="t('ops.hooks.secretKeepHint')"
              @update:model-value="emitChange"
            >
              <template #append>
                <q-btn
                  flat
                  dense
                  round
                  size="xs"
                  :icon="showSecret ? 'visibility_off' : 'visibility'"
                  :aria-label="
                    showSecret ? t('connect.credentials.editor.hideSecret') : t('connect.credentials.editor.showSecret')
                  "
                  @click="showSecret = !showSecret"
                >
                  <q-tooltip>{{
                    showSecret ? t('connect.credentials.editor.hideSecret') : t('connect.credentials.editor.showSecret')
                  }}</q-tooltip>
                </q-btn>
              </template>
            </q-input>
          </div>

          <div class="op-form-grid-2">
            <div class="op-form-field">
              <label class="op-form-field__label">
                <span>{{ t('hooksPage.callbackEditor.fieldMaxRetries') }}</span>
                <button type="button" class="app-hint-btn" :aria-label="t('hooksPage.callbackEditor.fieldMaxRetries')">
                  <q-icon name="error_outline" size="16px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="280px">
                    {{ t('hooksPage.callbackEditor.maxRetriesHint') }} (0–10)
                  </q-tooltip>
                </button>
              </label>
              <q-input
                v-model.number="localRule.action.notify_max_retries"
                dense
                outlined
                type="number"
                :min="0"
                :max="10"
                step="1"
                :error="notifyRetriesInvalid"
                @update:model-value="emitChange"
              />
            </div>

            <div class="op-form-field">
              <label class="op-form-field__label">
                <span>{{ t('hooksPage.callbackEditor.fieldTimeoutSec') }}</span>
                <button type="button" class="app-hint-btn" :aria-label="t('hooksPage.callbackEditor.fieldTimeoutSec')">
                  <q-icon name="error_outline" size="16px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="280px">
                    {{ t('hooksPage.callbackEditor.timeoutSecHint') }} (0–60)
                  </q-tooltip>
                </button>
              </label>
              <q-input
                v-model.number="localRule.action.notify_timeout_sec"
                dense
                outlined
                type="number"
                :min="0"
                :max="60"
                step="1"
                :error="notifyTimeoutInvalid"
                @update:model-value="emitChange"
              />
            </div>
          </div>
        </template>

        <div v-if="showLogFields" class="op-form-grid-2">
          <div class="op-form-field">
            <label class="op-form-field__label">{{ t('hooksPage.callbackEditor.fieldLogLevel') }}</label>
            <q-select
              v-model="localRule.action.log_level"
              dense
              outlined
              emit-value
              map-options
              :options="logLevelOptions"
              @update:model-value="emitChange"
            />
          </div>
        </div>

        <div v-if="showMessageField" class="op-form-field">
          <label class="op-form-field__label">{{ t('hooksPage.callbackEditor.fieldMessage') }}</label>
          <q-input
            v-model="localRule.action.message"
            dense
            outlined
            type="textarea"
            autogrow
            @update:model-value="emitChange"
          />
        </div>

        <div v-if="showModifyFields" class="op-form-field">
          <label class="op-form-field__label">
            <span>{{ t('hooksPage.callbackEditor.modifyPatchLabel') }}</span>
            <button type="button" class="app-hint-btn" :aria-label="t('hooksPage.callbackEditor.modifyPatchLabel')">
              <q-icon name="error_outline" size="16px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
                {{ t('hooksPage.callbackEditor.modifyPatchHint') }}
              </q-tooltip>
            </button>
          </label>
          <q-input
            v-model="modifyPatchText"
            dense
            outlined
            type="textarea"
            rows="8"
            input-class="op-num"
            :error="Boolean(modifyPatchError)"
            :error-message="modifyPatchError"
            @update:model-value="onModifyPatchInput"
          />
        </div>
      </div>
    </q-expansion-item>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import { actionTagClass, actionTypeLabel } from './callbackEditorUi';
import { callbackPointLabel } from '../../features/callback/constants';
import { useCallbackEditor } from './useCallbackEditor';
import type { HookRuleConfig } from '../../features/hooks/types';

const { t } = useI18n();

const logLevelOptions = computed(() => [
  { label: t('hooksPage.logLevels.debug'), value: 'debug' },
  { label: t('hooksPage.logLevels.info'), value: 'info' },
  { label: t('hooksPage.logLevels.warn'), value: 'warn' },
  { label: t('hooksPage.logLevels.error'), value: 'error' },
]);

const props = defineProps<{
  modelValue: HookRuleConfig;
  sortOrder?: number;
  agentId?: string;
  agentKey?: string;
  lockAgentId?: boolean;
  toolOptions?: { label: string; value: string }[];
  loadingToolOptions?: boolean;
  /** 当前 Agent 生效工具 key（用于 Tool 下拉「已启用」标注；不传则不标注）。 */
  enabledToolKeys?: string[];
}>();

const emit = defineEmits<{
  'update:modelValue': [HookRuleConfig];
  'update:sortOrder': [number];
  'update:valid': [boolean];
}>();

const enabledToolSet = computed(() => new Set(props.enabledToolKeys ?? []));

const {
  localRule,
  sortOrder,
  modifyPatchText,
  modifyPatchError,
  pointOptions,
  actionOptions,
  toolPoint,
  onEventPoint,
  showNotifyFields,
  showLogFields,
  showModifyFields,
  showMessageField,
  showSecret,
  webhookUrlError,
  notifyRetriesInvalid,
  notifyTimeoutInvalid,
  useToolSelect,
  filteredToolOptions,
  eventTypeOptions,
  emitChange,
  emitMeta,
  onModifyPatchInput,
  onWebhookUrlChange,
  onToolFilter,
} = useCallbackEditor(props, emit);
</script>

<style scoped lang="sass">
.callback-editor__action-stack
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
</style>
