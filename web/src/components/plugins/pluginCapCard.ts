// 插件 → 构件卡（CapCard）的取值。纯函数，单测见 __tests__/pluginCapCard.spec.ts。
import type { Plugin } from '../../features/plugins/types';
import { formatCount, riskTone, type CapFact, type CapStatus, type CapTag } from '../capability/capTypes';

type T = (key: string, named?: Record<string, unknown>) => string;

const CATEGORY_ICON: Record<string, string> = {
  observability: 'visibility',
  tracking: 'track_changes',
  reliability: 'autorenew',
  security: 'shield',
  governance: 'gavel',
  routing: 'alt_route',
};

/** 安全类：关掉后运行链路上就没有这层防护，页面要单独提醒 */
export const SECURITY_CATEGORY = 'security';

/** 没开的安全插件各自少了哪层保护 */
export const PLUGIN_SECURITY_GAP_KEYS: Record<string, string> = {
  sensitive_data_mask: 'cap.plugins.gap.mask',
  output_policy: 'cap.plugins.gap.output',
  confirmation_guard: 'cap.plugins.gap.confirm',
  permission_guard: 'cap.plugins.gap.permission',
};

/** 和平台内置机制有重叠的插件：说清它在内置之外多做了什么 */
export const PLUGIN_OVERLAP_KEYS: Record<string, string> = {
  skill_usage_tracker: 'cap.plugins.overlap.skillTracker',
  confirmation_guard: 'cap.plugins.overlap.confirmation',
  permission_guard: 'cap.plugins.overlap.permission',
  cost_guard: 'cap.plugins.overlap.cost',
};

const CATEGORY_LABEL_KEYS: Record<string, string> = {
  observability: 'cap.plugins.categories.observability',
  tracking: 'cap.plugins.categories.tracking',
  reliability: 'cap.plugins.categories.reliability',
  security: 'cap.plugins.categories.security',
  governance: 'cap.plugins.categories.governance',
  routing: 'cap.plugins.categories.routing',
};

export function pluginSecurityGapKey(key: string): string | undefined {
  return PLUGIN_SECURITY_GAP_KEYS[key];
}

export function pluginOverlapKey(key: string): string | undefined {
  return PLUGIN_OVERLAP_KEYS[key];
}

export function pluginCategoryLabel(category: string, t: T): string {
  const i18nKey = CATEGORY_LABEL_KEYS[category];
  return i18nKey ? t(i18nKey) : category || '—';
}

export type PluginConfigSummaryRow = {
  key: string;
  title: string;
  description: string;
  type: string;
  value: unknown;
  defaultValue: unknown;
  isModified: boolean;
};

type RawSchemaProperty = {
  type?: string;
  title?: string;
  description?: string;
  default?: unknown;
  items?: { type?: string };
};

function safeParseObject(raw?: string): Record<string, unknown> {
  if (!raw) return {};
  try {
    const parsed = JSON.parse(raw);
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? (parsed as Record<string, unknown>) : {};
  } catch {
    return {};
  }
}

function sameConfigValue(a: unknown, b: unknown): boolean {
  if (a === b) return true;
  if (a == null && b == null) return true;
  try {
    return JSON.stringify(a) === JSON.stringify(b);
  } catch {
    return false;
  }
}

/** 合并 Schema、默认配置与当前生效配置，输出可供右侧面板直接阅读的参数摘要行 */
export function parsePluginConfigRows(
  schemaJson?: string,
  configJson?: string,
  defaultConfigJson?: string,
): PluginConfigSummaryRow[] {
  const schema = safeParseObject(schemaJson);
  const props =
    schema.properties && typeof schema.properties === 'object' && !Array.isArray(schema.properties)
      ? (schema.properties as Record<string, RawSchemaProperty>)
      : {};
  const current = safeParseObject(configJson);
  const defaults = safeParseObject(defaultConfigJson);

  const keys = Array.from(new Set([...Object.keys(props), ...Object.keys(current), ...Object.keys(defaults)]));
  return keys.map((key) => {
    const def = props[key] ?? {};
    const defaultValue = key in defaults ? defaults[key] : def.default;
    const hasCurrent = key in current;
    const value = hasCurrent ? current[key] : defaultValue;
    const inferredType =
      def.type ??
      (Array.isArray(value)
        ? 'array'
        : typeof value === 'boolean'
          ? 'boolean'
          : typeof value === 'number'
            ? 'number'
            : 'string');
    return {
      key,
      title: def.title || key,
      description: def.description || '',
      type: inferredType,
      value,
      defaultValue,
      isModified: hasCurrent && !sameConfigValue(current[key], defaultValue),
    };
  });
}

export function pluginIcon(plugin: Pick<Plugin, 'category'>): string {
  return CATEGORY_ICON[plugin.category] ?? 'extension';
}

export function pluginStatus(plugin: Plugin, t: T): CapStatus {
  if (!plugin.enabled) return { tone: 'off', label: t('cap.common.disabled') };
  const last = (plugin.last_status || '').toLowerCase();
  if (last.includes('error') || last.includes('fail')) return { tone: 'alert', label: t('cap.plugins.lastError') };
  return { tone: 'ok', label: t('cap.common.enabled') };
}

export function pluginFacts(plugin: Plugin, t: T): CapFact[] {
  return [
    {
      label: t('cap.common.risk'),
      value: t(`cap.common.risk${cap(plugin.risk_level || 'low')}`),
      tone: riskTone(plugin.risk_level),
    },
    {
      label: t('cap.plugins.hooks'),
      value: (plugin.callback_points ?? []).length,
      hint: (plugin.callback_points ?? []).join(', '),
    },
    {
      label: t('cap.plugins.runs'),
      value: formatCount(plugin.invoke_count),
      tone: plugin.error_count > 0 ? 'alert' : plugin.block_count > 0 ? 'watch' : undefined,
      hint: t('cap.plugins.runsHint', { block: plugin.block_count, error: plugin.error_count }),
    },
  ];
}

export function pluginTags(plugin: Plugin, t?: T): CapTag[] {
  const categoryLabel = t ? pluginCategoryLabel(plugin.category, t) : plugin.category;
  const tags: CapTag[] = [
    {
      label: categoryLabel,
      tone: plugin.category === SECURITY_CATEGORY ? 'watch' : undefined,
    },
  ];
  for (const point of (plugin.callback_points ?? []).slice(0, 2)) tags.push({ label: point, tone: 'pending' });
  const more = (plugin.callback_points ?? []).length - 2;
  if (more > 0) tags.push({ label: `+${more}` });
  return tags;
}

/** 作用域：空或 global = 全部 Agent；否则是某个 Agent 的 ID（与后端 PluginMatchesScope 一致） */
export function pluginScopeText(plugin: Plugin, t: T, agentName: (id: string) => string): string {
  const scope = (plugin.scope || '').trim();
  if (scope === '' || scope.toLowerCase() === 'global') return t('cap.plugins.scopeGlobal');
  return t('cap.plugins.scopeAgent', { agent: agentName(scope) });
}

function cap(level: string): string {
  return level.charAt(0).toUpperCase() + level.slice(1);
}
