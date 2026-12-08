import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import {
  cloneHookRuleConfig,
  defaultHookRuleConfig,
  serializeHookConfig,
  type HookRuleConfig,
} from '../../features/hooks/types';
import { isOnEventPoint, isToolCallbackPoint, parseModifyPatchText, stringifyModifyPatch } from './callbackEditorUi';
import { HOOK_EVENT_TYPE_VALUES, useCallbackPointOptions } from '../../features/callback/constants';

type SelectOption = { label: string; value: string };

type CallbackEditorProps = {
  modelValue: HookRuleConfig;
  sortOrder?: number;
  agentId?: string;
  agentKey?: string;
  /** Agent 面板上下文：锁定 condition.agent_id 为当前 Agent，禁止清空/篡改。 */
  lockAgentId?: boolean;
  /** 工具目录选项；传入后 tool_name 渲染为下拉，未传入回退为手输文本。 */
  toolOptions?: SelectOption[];
  loadingToolOptions?: boolean;
};

/** Private IP / localhost patterns that must not be used as webhook targets. */
const PRIVATE_URL_PATTERN =
  /^(https?:\/\/)(localhost|127\.\d+\.\d+\.\d+|0\.0\.0\.0|10\.\d+\.\d+\.\d+|172\.(1[6-9]|2\d|3[01])\.\d+\.\d+|192\.168\.\d+\.\d+|::1|\[::1\])/i;

function validateWebhookUrl(url: string, t: (key: string) => string): string {
  const trimmed = url.trim();
  if (!trimmed) return '';
  if (!/^https:\/\//i.test(trimmed)) {
    return t('hooksPage.callbackEditor.webhookUrlMustBeHttps');
  }
  if (PRIVATE_URL_PATTERN.test(trimmed)) {
    return t('hooksPage.callbackEditor.webhookUrlPrivate');
  }
  return '';
}

function isOptionalIntInRange(raw: unknown, min: number, max: number): boolean {
  if (raw === undefined || raw === null || raw === '') return true;
  const n = Number(raw);
  return Number.isInteger(n) && n >= min && n <= max;
}

function normalizeOptionalNumber(raw: unknown): number | undefined {
  if (raw === undefined || raw === null || raw === '') return undefined;
  const n = Number(raw);
  return Number.isNaN(n) ? undefined : n;
}

export function useCallbackEditor(
  props: Readonly<CallbackEditorProps>,
  emit: {
    (event: 'update:modelValue', value: HookRuleConfig): void;
    (event: 'update:sortOrder', value: number): void;
    (event: 'update:valid', value: boolean): void;
  },
) {
  const { t } = useI18n();
  const localRule = ref<HookRuleConfig>(defaultHookRuleConfig(props.agentId, props.agentKey));
  const sortOrder = ref(props.sortOrder ?? 0);
  const modifyPatchText = ref('{}');
  const modifyPatchError = ref('');
  const showSecret = ref(false);
  const webhookUrlError = ref('');
  /** 记录本组件最近一次向上 emit 的快照，避免父级回传触发重复格式化导致光标跳动。 */
  let lastEmittedRuleJson = '';

  const pointOptions = useCallbackPointOptions();
  const actionOptions = computed(() => [
    { label: t('hooksPage.actionTypes.log'), value: 'log' as const },
    { label: t('hooksPage.actionTypes.notify'), value: 'notify' as const },
    { label: t('hooksPage.actionTypes.block'), value: 'block' as const },
    { label: t('hooksPage.actionTypes.modify'), value: 'modify' as const },
  ]);

  const toolPoint = computed(() => isToolCallbackPoint(localRule.value.callback_point));
  const onEventPoint = computed(() => isOnEventPoint(localRule.value.callback_point));
  const showNotifyFields = computed(() => localRule.value.action.type === 'notify');
  const showLogFields = computed(() => localRule.value.action.type === 'log');
  const showModifyFields = computed(() => localRule.value.action.type === 'modify');
  const showMessageField = computed(() => localRule.value.action.type === 'block');

  const useToolSelect = computed(() => props.toolOptions !== undefined);
  const toolFilter = ref('');
  const filteredToolOptions = computed(() => {
    const all = props.toolOptions ?? [];
    const needle = toolFilter.value.trim().toLowerCase();
    if (!needle) return all;
    return all.filter((o) => o.label.toLowerCase().includes(needle) || o.value.toLowerCase().includes(needle));
  });
  const eventTypeOptions = computed(() => HOOK_EVENT_TYPE_VALUES.map((v) => ({ label: v, value: v })));

  function onToolFilter(val: string, update: (cb: () => void) => void) {
    update(() => {
      toolFilter.value = val;
    });
  }

  watch(
    () => props.modelValue,
    (value) => {
      const incoming = value ? cloneHookRuleConfig(value) : defaultHookRuleConfig(props.agentId, props.agentKey);
      const incomingJson = serializeHookConfig(incoming);
      if (lastEmittedRuleJson && incomingJson === lastEmittedRuleJson) {
        lastEmittedRuleJson = '';
        return;
      }
      lastEmittedRuleJson = '';
      localRule.value = incoming;
      webhookUrlError.value =
        incoming.action.type === 'notify' ? validateWebhookUrl(String(incoming.action.webhook_url ?? ''), t) : '';
      syncModifyText();
    },
    { immediate: true, deep: true },
  );

  watch(
    () => props.sortOrder,
    (value) => {
      sortOrder.value = value ?? 0;
    },
    { immediate: true },
  );

  watch(
    () => localRule.value.callback_point,
    (point, prev) => {
      if (point === prev) return;
      if (!isToolCallbackPoint(point)) {
        localRule.value.condition.tool_name = '';
      }
      if (!isOnEventPoint(point)) {
        localRule.value.condition.event_type = '';
      }
      emitChange();
    },
  );

  watch(
    () => localRule.value.action.type,
    (type, prev) => {
      if (type === prev) return;
      // Clear action fields that are irrelevant for the new type
      const action = localRule.value.action;
      if (type !== 'notify') {
        action.webhook_url = '';
        action.webhook_secret = '';
        action.notify_max_retries = undefined;
        action.notify_timeout_sec = undefined;
        webhookUrlError.value = '';
      } else {
        webhookUrlError.value = validateWebhookUrl(String(action.webhook_url ?? ''), t);
      }
      if (type !== 'log') {
        action.log_level = undefined;
      }
      if (type !== 'block') {
        action.message = '';
      }
      if (type !== 'modify') {
        action.modify_patch = undefined;
        modifyPatchError.value = '';
      }
      if (type === 'modify') {
        syncModifyText();
      }
      emitChange();
    },
  );

  function syncModifyText() {
    modifyPatchError.value = '';
    modifyPatchText.value = stringifyModifyPatch(localRule.value.action.modify_patch);
  }

  const webhookUrlMissing = computed(
    () => showNotifyFields.value && !String(localRule.value.action.webhook_url ?? '').trim(),
  );
  const notifyRetriesInvalid = computed(
    () => showNotifyFields.value && !isOptionalIntInRange(localRule.value.action.notify_max_retries, 0, 10),
  );
  const notifyTimeoutInvalid = computed(
    () => showNotifyFields.value && !isOptionalIntInRange(localRule.value.action.notify_timeout_sec, 0, 60),
  );

  const valid = computed(
    () =>
      !webhookUrlMissing.value &&
      !webhookUrlError.value &&
      !modifyPatchError.value &&
      !notifyRetriesInvalid.value &&
      !notifyTimeoutInvalid.value,
  );

  watch(valid, (v) => emit('update:valid', v), { immediate: true });

  function emitChange() {
    const cloned = cloneHookRuleConfig(localRule.value);
    if (cloned.action.type === 'notify') {
      cloned.action.notify_max_retries = normalizeOptionalNumber(cloned.action.notify_max_retries);
      cloned.action.notify_timeout_sec = normalizeOptionalNumber(cloned.action.notify_timeout_sec);
    }
    lastEmittedRuleJson = serializeHookConfig(cloned);
    emit('update:modelValue', cloned);
  }

  function emitMeta() {
    emit('update:sortOrder', Number(sortOrder.value) || 0);
  }

  function onModifyPatchInput(raw: string | number | null) {
    const { patch, error } = parseModifyPatchText(raw, t);
    modifyPatchError.value = error;
    if (error) return;
    localRule.value.action.modify_patch = patch;
    emitChange();
  }

  function onWebhookUrlChange(url: string | number | null) {
    const str = String(url ?? '');
    webhookUrlError.value = validateWebhookUrl(str, t);
    emitChange();
  }

  return {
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
    webhookUrlMissing,
    notifyRetriesInvalid,
    notifyTimeoutInvalid,
    valid,
    useToolSelect,
    filteredToolOptions,
    eventTypeOptions,
    emitChange,
    emitMeta,
    onModifyPatchInput,
    onWebhookUrlChange,
    onToolFilter,
  };
}
