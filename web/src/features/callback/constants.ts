import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { HookCallbackPoint } from '../hooks/types';

export const CALLBACK_POINT_VALUES: HookCallbackPoint[] = [
  'before_agent',
  'after_agent',
  'before_model',
  'after_model',
  'before_tool',
  'after_tool',
  'on_event',
];

export const CALLBACK_POINT_OPTIONS: { label: string; value: HookCallbackPoint }[] = [
  { label: 'Before Agent', value: 'before_agent' },
  { label: 'After Agent', value: 'after_agent' },
  { label: 'Before Model', value: 'before_model' },
  { label: 'After Model', value: 'after_model' },
  { label: 'Before Tool', value: 'before_tool' },
  { label: 'After Tool', value: 'after_tool' },
  { label: 'On Event', value: 'on_event' },
];

const CALLBACK_POINT_I18N_KEYS: Record<HookCallbackPoint, string> = {
  before_agent: 'hooksPage.callbackPoints.beforeAgent',
  after_agent: 'hooksPage.callbackPoints.afterAgent',
  before_model: 'hooksPage.callbackPoints.beforeModel',
  after_model: 'hooksPage.callbackPoints.afterModel',
  before_tool: 'hooksPage.callbackPoints.beforeTool',
  after_tool: 'hooksPage.callbackPoints.afterTool',
  on_event: 'hooksPage.callbackPoints.onEvent',
};

export function useCallbackPointOptions() {
  const { t } = useI18n();
  return computed(() =>
    CALLBACK_POINT_VALUES.map((v) => ({
      label: t(CALLBACK_POINT_I18N_KEYS[v]),
      value: v,
    })),
  );
}

/** Localized label for a callback point tag; falls back to the raw point. */
export function callbackPointLabel(point: string, t: (key: string) => string) {
  const key = CALLBACK_POINT_I18N_KEYS[point as HookCallbackPoint];
  return key ? t(key) : point;
}

/**
 * on_event condition.event_type 合法值，与后端 eventTypeLabel 对齐
 * （internal/plugin/trpc/hook_events.go）。label 直接使用技术原值，
 * 便于与运行记录/日志对照。
 */
export const HOOK_EVENT_TYPE_VALUES: string[] = [
  'runner_completion',
  'model_response',
  'chat.completion',
  'chat.completion.chunk',
  'tool.response',
  'error',
  'agent.transfer',
  'state.update',
  'preprocessing',
  'postprocessing',
  'event',
];

const PLUGIN_RUN_STATUS_I18N_KEYS = {
  success: 'pluginsPage.runs.statusSuccess',
  blocked: 'pluginsPage.runs.statusBlocked',
  error: 'pluginsPage.runs.statusError',
} as const;

export const PLUGIN_RUN_STATUS_VALUES = ['success', 'blocked', 'error'] as const;
export type PluginRunStatus = (typeof PLUGIN_RUN_STATUS_VALUES)[number];

/** Localized plugin-run status options. */
export function usePluginRunStatusOptions() {
  const { t } = useI18n();
  return computed(() =>
    PLUGIN_RUN_STATUS_VALUES.map((value) => ({
      label: t(PLUGIN_RUN_STATUS_I18N_KEYS[value]),
      value,
    })),
  );
}

/** Static status descriptors carrying i18n keys (backward-compatible with `.value` consumers). */
export const PLUGIN_RUN_STATUS_OPTIONS = [
  { labelKey: PLUGIN_RUN_STATUS_I18N_KEYS.success, value: 'success' },
  { labelKey: PLUGIN_RUN_STATUS_I18N_KEYS.blocked, value: 'blocked' },
  { labelKey: PLUGIN_RUN_STATUS_I18N_KEYS.error, value: 'error' },
] as const;

export function createPluginRunKeyPresets(t: (key: string) => string) {
  return [
    { label: 'audit_log', value: 'audit_log' },
    { label: 'permission_guard', value: 'permission_guard' },
    { label: 'cost_guard', value: 'cost_guard' },
    { label: `${t('ops.nav.hooks')} (hook:*)`, value: 'hook:' },
  ] as const;
}

export function usePluginRunKeyPresets() {
  const { t } = useI18n();
  return computed(() => createPluginRunKeyPresets(t));
}

export const PLUGIN_RUN_KEY_PRESETS = [
  { label: 'audit_log', value: 'audit_log' },
  { label: 'permission_guard', value: 'permission_guard' },
  { label: 'cost_guard', value: 'cost_guard' },
  { labelKey: 'ops.nav.hooks', value: 'hook:' },
] as const;

export function pluginRunsQueryFromRoute(query: Record<string, unknown>) {
  const str = (k: string) => {
    const v = query[k];
    return typeof v === 'string' ? v : '';
  };
  return {
    plugin_key: str('plugin_key'),
    agent_id: str('agent_id'),
    callback_point: str('callback_point'),
    status: str('status'),
    from: str('from'),
    to: str('to'),
  };
}
