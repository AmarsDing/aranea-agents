import { useQuasar } from 'quasar';
import type { PlatformResource, PlatformResourceName, ProviderConfig, ProviderForm } from './types';
import { errorMessage, getConfig } from './providerUtils';
import { usePlatformStore } from '../../stores/platform';
import type { Ref, ComputedRef } from 'vue';
import type { ProviderHAForm } from './types';
import { i18n } from '../../i18n';

export function useProviderSave(deps: {
  editingId: Ref<string>;
  dialogOpen: Ref<boolean>;
  saving: Ref<boolean>;
  resource: ComputedRef<string>;
  isProviderResource: ComputedRef<boolean>;
  rows: Ref<PlatformResource[]>;
  providerForm: ProviderForm;
  providerHAForm: ProviderHAForm;
  providerAddMode: Ref<'catalog' | 'custom'>;
  canSubmitNewProviderModel: ComputedRef<boolean>;
  providerIdentityChanged: ComputedRef<boolean>;
  isProviderCodeValid: (value: string) => boolean;
}) {
  const platformStore = usePlatformStore();
  const $q = useQuasar();
  const t = i18n.global.t;

  function buildProviderPayload() {
    const editingRow = deps.editingId.value
      ? deps.rows.value.find((row) => row.id === deps.editingId.value)
      : undefined;
    const existingConfig = editingRow ? getConfig(editingRow) : {};
    const nextApiKey = deps.providerForm.api_key.trim();
    const config: ProviderConfig = {
      // 以已存配置为底：表单不认识的键（重试、熔断、缓存、预算、capabilities 等）原样保留，
      // 否则后端把补丁当新底（只拷回密钥），保存一次就静默丢掉这些设置。
      ...existingConfig,
      provider_type: deps.providerForm.provider_type,
      variant: deps.providerForm.provider_type === 'openai' ? deps.providerForm.variant : undefined,
      provider_display_name: deps.providerForm.provider_display_name.trim(),
      api_base_url: deps.providerForm.api_base_url.trim(),
      api_key_set: Boolean(nextApiKey) || deps.providerForm.api_key_set,
      model_category: deps.providerForm.model_category,
      model_size_label: deps.providerForm.model_size_label.trim(),
      context_window_k: deps.providerForm.context_window_k,
      max_output_tokens: deps.providerForm.max_output_tokens,
      tokens_per_second: existingConfig.tokens_per_second,
      model_hotness_score: existingConfig.model_hotness_score,
      usage_call_count_30d: existingConfig.usage_call_count_30d,
      usage_total_tokens_30d: existingConfig.usage_total_tokens_30d,
      usage_cost_micro_usd_30d: existingConfig.usage_cost_micro_usd_30d,
      success_rate_30d: existingConfig.success_rate_30d,
      avg_latency_ms_30d: existingConfig.avg_latency_ms_30d,
      cost: {
        input_usd_per_1m: deps.providerForm.input_price_usd_per_1m,
        output_usd_per_1m: deps.providerForm.output_price_usd_per_1m,
        cache_read_usd_per_1m: deps.providerForm.cache_read_usd_per_1m,
        cache_write_usd_per_1m: deps.providerForm.cache_write_usd_per_1m,
        reasoning_usd_per_1m: deps.providerForm.reasoning_price_usd_per_1m,
        embedding_usd_per_1m: deps.providerForm.embedding_price_usd_per_1m,
      },
      capability_chips: deps.providerForm.capability_chips,
      catalog_source: deps.providerForm.catalog_source || (deps.providerAddMode.value === 'custom' ? 'custom' : ''),
      catalog_managed: deps.providerForm.catalog_managed,
      raw_metadata_json: deps.providerForm.raw_metadata_json,
      metadata_source: deps.providerForm.metadata_source,
      last_used_at: existingConfig.last_used_at,
      model_rating: deps.providerForm.model_rating,
      ha_mode: deps.providerHAForm.haMode || undefined,
      ha_candidates: deps.providerHAForm.haCandidates
        .filter((c) => c.name.trim())
        .map((c) => ({
          name: c.name.trim(),
          provider_type: c.providerType,
          base_url: c.baseUrl.trim(),
          api_key: c.apiKey.trim() || undefined,
        })),
      ha_hedge_delay_ms: deps.providerHAForm.haMode === 'hedge' ? deps.providerHAForm.haHedgeDelayMs : undefined,
      enable_token_tailoring: deps.providerForm.enable_token_tailoring,
      optimize_for_cache: deps.providerForm.optimize_for_cache,
      reasoning_content_backfill: deps.providerForm.reasoning_backfill,
      show_tool_call_delta: deps.providerForm.show_tool_call_delta,
      keep_alive_minutes: deps.providerForm.keep_alive_minutes,
      rate_limit_rpm: deps.providerForm.rate_limit_rpm || undefined,
    };
    if (nextApiKey) {
      config.api_key = nextApiKey;
      config.api_key_set = true;
    }
    if (deps.providerForm.secret_id.trim()) {
      config.secret_id = deps.providerForm.secret_id.trim();
    }
    if (deps.providerForm.secret_key.trim()) {
      config.secret_key = deps.providerForm.secret_key.trim();
    }
    if (deps.providerForm.aws_region.trim()) {
      config.aws_region = deps.providerForm.aws_region.trim();
    }

    const existingMeta = (() => {
      if (!editingRow?.metadata_json) return {};
      try {
        const parsed = JSON.parse(editingRow.metadata_json);
        return parsed && typeof parsed === 'object' && !Array.isArray(parsed)
          ? (parsed as Record<string, unknown>)
          : {};
      } catch {
        return {};
      }
    })();

    const code = deps.providerForm.provider_code.trim();
    const model = deps.providerForm.model_api_id.trim();
    return {
      key: `${code}:${model}`,
      name: deps.providerForm.model_display_name.trim() || model,
      description: deps.providerForm.description.trim(),
      enabled: deps.providerForm.enabled,
      sort_order: deps.providerForm.sort_order,
      provider: code,
      model,
      config_json: JSON.stringify(config),
      metadata_json: JSON.stringify({ ...existingMeta, model_rating: deps.providerForm.model_rating }),
    };
  }

  async function saveProviderRow() {
    const code = deps.providerForm.provider_code.trim();
    const model = deps.providerForm.model_api_id.trim();
    if (!code || !model || !deps.isProviderCodeValid(code)) {
      $q.notify({ type: 'negative', message: t('providerWorkflow.save.requiredIds') });
      return;
    }
    if (!deps.canSubmitNewProviderModel.value) {
      $q.notify({
        type: 'warning',
        message:
          deps.providerAddMode.value === 'catalog'
            ? t('providerWorkflow.save.selectFromCatalog')
            : deps.editingId.value && deps.providerIdentityChanged.value
              ? t('providerWorkflow.save.checkChangedIds')
              : t('providerWorkflow.save.checkBeforeCreate'),
      });
      return;
    }

    // 预检查走 validate-model，只认已启用的条目：停用中的模型跳过，否则停用状态下永远存不了
    const editingEnabled = deps.rows.value.find((row) => row.id === deps.editingId.value)?.enabled ?? true;
    if (deps.editingId.value && !deps.providerIdentityChanged.value && editingEnabled) {
      const pre = await platformStore.checkModel(code, model);
      if (!pre.ok) {
        $q.notify({
          type: 'negative',
            message: pre.message || t('providerWorkflow.save.noEnabledModel'),
        });
        return;
      }
    }

    const payload = buildProviderPayload();
    deps.saving.value = true;
    try {
      if (deps.editingId.value) {
        const resourceName = deps.resource.value as PlatformResourceName;
        const updated = await platformStore.editResource(resourceName, deps.editingId.value, payload);
        deps.rows.value = deps.rows.value.map((row) => (row.id === updated.id ? updated : row));
      } else {
        const resourceName = deps.resource.value as PlatformResourceName;
        const created = await platformStore.addResource(resourceName, payload);
        deps.rows.value = [created, ...deps.rows.value];
      }
      deps.dialogOpen.value = false;
      if (!payload.enabled) {
        $q.notify({ type: 'positive', message: t('providerWorkflow.save.saved') });
      } else {
        try {
          const post = await platformStore.checkModel(code, model);
          if (!post.ok) {
            $q.notify({
              type: 'warning',
              message: post.message || t('providerWorkflow.save.runtimeCheckFailed'),
            });
          } else {
            $q.notify({ type: 'positive', message: t('providerWorkflow.save.saved') });
          }
        } catch {
          $q.notify({ type: 'positive', message: t('providerWorkflow.save.saved') });
        }
      }
    } catch (error) {
      $q.notify({ type: 'negative', message: errorMessage(error) || t('providerWorkflow.save.failed') });
    } finally {
      deps.saving.value = false;
    }
  }

  return { buildProviderPayload, saveProviderRow };
}
