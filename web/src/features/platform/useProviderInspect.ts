import { computed, ref } from 'vue';
import { useQuasar } from 'quasar';
import { i18n } from '../../i18n';
import { errorMessage } from './providerUtils';
import { usePlatformStore } from '../../stores/platform';
import { findModelPreset, type ProviderModelPreset } from '../../config/providerPresets';
import { microPer1KToUsdPer1M } from '../../config/providerRuntimeOverlay';
import type { Ref, ComputedRef } from 'vue';
import type { ProviderForm } from './types';
import type { CatalogModelSummary } from '../../services/kratos/model_catalog/v1/index';

export function useProviderInspect(deps: {
  providerForm: ProviderForm;
  providerAddMode: Ref<'catalog' | 'custom'>;
  providerCreateInspectFingerprint: Ref<string>;
  providerEditIdentityAtOpen: Ref<string>;
  editingId: Ref<string>;
  isProviderResource: ComputedRef<boolean>;
  currentProviderPreset: ComputedRef<{ key?: string; authType?: string } | undefined>;
  applyModelPresetValues: (preset: ProviderModelPreset, overwrite?: boolean) => void;
  findCatalogModel: (modelId: string) => CatalogModelSummary | undefined;
  applyCatalogModel: (modelId: string) => void;
  catalogProviderId: Ref<string>;
  catalogModels: Ref<CatalogModelSummary[]>;
}) {
  const platformStore = usePlatformStore();
  const $q = useQuasar();

  const checkingModel = ref(false);
  const inspectStatus = ref<'idle' | 'ok' | 'warn' | 'error'>('idle');
  const inspectMessage = ref('');

  function resetInspectStatus() {
    inspectStatus.value = 'idle';
    inspectMessage.value = '';
  }

  const isLocalProviderModel = computed(() => {
    if (deps.providerForm.provider_type === 'ollama') return true;
    const raw = deps.providerForm.api_base_url.trim();
    if (!raw) return false;
    return /^(https?|wss?):\/\/(localhost|127\.0\.0\.1|\[::1\])([/:?#]|$)/i.test(raw);
  });

  const hasInspectApiKey = computed(() => {
    if (deps.providerForm.api_key.trim()) return true;
    if (deps.providerForm.secret_id.trim() && deps.providerForm.secret_key.trim()) return true;
    if (deps.providerForm.aws_region.trim()) return true;
    if (deps.editingId.value && deps.providerForm.api_key_set) return true;
    return false;
  });

  const canInspectProviderModel = computed(() => {
    if (!deps.providerForm.provider_code.trim() || !deps.providerForm.model_api_id.trim()) return false;
    if (isLocalProviderModel.value) return true;
    return hasInspectApiKey.value;
  });

  const providerIdentityChanged = computed(() => {
    if (!deps.editingId.value || !deps.isProviderResource.value) return false;
    const cur = `${deps.providerForm.provider_code.trim()}\0${deps.providerForm.model_api_id.trim()}`;
    return cur !== deps.providerEditIdentityAtOpen.value;
  });

  function providerCreateInspectFingerprintValue(): string {
    return [
      deps.providerForm.provider_code.trim(),
      deps.providerForm.model_api_id.trim(),
      deps.providerForm.api_base_url.trim(),
      deps.providerForm.api_key.trim(),
      deps.providerForm.provider_type.trim(),
      deps.providerForm.variant.trim(),
      deps.providerForm.secret_id.trim(),
      deps.providerForm.secret_key.trim(),
      deps.providerForm.aws_region.trim(),
    ].join('\0');
  }

  const canSkipCustomProbe = computed(() => {
    if (deps.editingId.value || deps.providerAddMode.value !== 'custom') return false;
    if (deps.providerForm.metadata_source !== 'manual-skip-inspect') return false;
    return Boolean(
      deps.providerForm.provider_code.trim() &&
      deps.providerForm.api_base_url.trim() &&
      deps.providerForm.model_api_id.trim() &&
      (isLocalProviderModel.value || hasInspectApiKey.value),
    );
  });

  const canSubmitNewProviderModel = computed(() => {
    if (!deps.isProviderResource.value) return true;
    if (deps.editingId.value && !providerIdentityChanged.value) return true;
    if (isLocalProviderModel.value) return true;
    // 编辑模式下身份已变更：必须重新通过「检查」（指纹匹配），catalog 命中不得放行，
    // 否则把 provider_code 改成未验证的值也能直接保存
    if (deps.editingId.value) {
      const savedFingerprint = deps.providerCreateInspectFingerprint.value;
      return Boolean(savedFingerprint) && savedFingerprint === providerCreateInspectFingerprintValue();
    }
    if (!hasInspectApiKey.value) {
      return false;
    }
    if (
      deps.catalogProviderId.value &&
      deps.providerForm.model_api_id.trim() &&
      deps.catalogModels.value.some((m) => m.id === deps.providerForm.model_api_id.trim())
    ) {
      return true;
    }
    if (
      deps.providerAddMode.value === 'catalog' &&
      deps.catalogProviderId.value &&
      deps.providerForm.catalog_managed &&
      deps.providerForm.model_api_id.trim()
    ) {
      return true;
    }
    if (canSkipCustomProbe.value) {
      return true;
    }
    const saved = deps.providerCreateInspectFingerprint.value;
    if (!saved) return false;
    return saved === providerCreateInspectFingerprintValue();
  });

  /**
   * 创建/保存按钮被禁用时给出的具体原因文案。
   * 供禁用按钮的悬停 tooltip 与底栏常显提示共用——禁用按钮 pointer-events:none，
   * tooltip 必须挂在外层 wrapper 上才能触发。
   */
  const submitBlockReason = computed(() => {
    if (!deps.isProviderResource.value || canSubmitNewProviderModel.value) return '';
    if (!deps.providerForm.provider_code.trim() || !deps.providerForm.model_api_id.trim()) {
      return i18n.global.t('resourceManager.selectProviderAndModelFirst');
    }
    if (!isLocalProviderModel.value && !hasInspectApiKey.value) {
      return i18n.global.t('shell.onboarding.providerKeyRequired');
    }
    if (deps.editingId.value && providerIdentityChanged.value) {
      return i18n.global.t('resourceManager.checkRequiredEdit');
    }
    return i18n.global.t('resourceManager.checkRequiredCreate');
  });

  async function inspectCurrentProviderModel() {
    const code = deps.providerForm.provider_code.trim();
    const model = deps.providerForm.model_api_id.trim();
    if (!code || !model) {
      $q.notify({ type: 'negative', message: '请先填写 Provider 名称和模型ID' });
      return;
    }
    if (!canInspectProviderModel.value) {
      $q.notify({ type: 'warning', message: '非本地模型需填写 API 密钥后才能检查' });
      return;
    }
    checkingModel.value = true;
    inspectStatus.value = 'idle';
    inspectMessage.value = '';
    try {
      const result = await platformStore.inspectModel({
        resource_id: deps.editingId.value,
        provider_code: code,
        provider_type: deps.providerForm.provider_type,
        model_api_id: model,
        api_base_url: deps.providerForm.api_base_url.trim(),
        api_key: deps.providerForm.api_key.trim(),
        variant: deps.providerForm.variant,
        secret_id: deps.providerForm.secret_id.trim(),
        secret_key: deps.providerForm.secret_key.trim(),
        aws_region: deps.providerForm.aws_region.trim(),
      });
      if (!result.ok) {
        deps.providerCreateInspectFingerprint.value = '';
        const preset = findModelPreset(deps.currentProviderPreset.value?.key || code, model);
        const catalogModel = deps.findCatalogModel(model);
        if (catalogModel && deps.catalogProviderId.value) {
          deps.applyCatalogModel(catalogModel.id || model);
          deps.providerForm.catalog_managed = true;
          deps.providerCreateInspectFingerprint.value = providerCreateInspectFingerprintValue();
          const msg = `${result.message || '未获取到模型参数'}；已使用 models.dev 目录参数回填`;
          inspectStatus.value = 'warn';
          inspectMessage.value = msg;
          $q.notify({
            type: 'warning',
            message: msg,
          });
          return;
        }
        if (preset) {
          deps.applyModelPresetValues(preset, true);
          deps.providerForm.metadata_source = `${deps.currentProviderPreset.value?.key || code}-preset`;
          deps.providerForm.raw_metadata_json = JSON.stringify({
            source: 'frontend-provider-preset',
            provider: deps.currentProviderPreset.value?.key || code,
            model,
          });
          const msg = `${result.message || '未获取到模型参数'}；已使用前端预设参数回填`;
          inspectStatus.value = 'warn';
          inspectMessage.value = msg;
          $q.notify({ type: 'warning', message: msg });
          return;
        }
        const msg = result.message || '未获取到模型参数，也没有匹配的预设参数';
        inspectStatus.value = 'error';
        inspectMessage.value = msg;
        $q.notify({ type: 'warning', message: msg });
        return;
      }
      deps.providerCreateInspectFingerprint.value = providerCreateInspectFingerprintValue();
      if (deps.catalogProviderId.value && deps.providerForm.model_api_id.trim()) {
        const cm = deps.findCatalogModel(deps.providerForm.model_api_id.trim());
        if (cm && !deps.providerForm.input_price_usd_per_1m && !deps.providerForm.output_price_usd_per_1m) {
          deps.applyCatalogModel(cm.id || deps.providerForm.model_api_id.trim());
        }
      }
      if (result.enable_token_tailoring) deps.providerForm.enable_token_tailoring = true;
      if (result.context_window_k && !deps.providerForm.context_window_k) {
        deps.providerForm.context_window_k = result.context_window_k;
      }
      if (
        result.max_output_tokens &&
        (!deps.providerForm.max_output_tokens || deps.providerForm.max_output_tokens === 4096)
      ) {
        deps.providerForm.max_output_tokens = result.max_output_tokens;
      }
      if (result.input_price_micro_usd_per_1k && !deps.providerForm.input_price_usd_per_1m) {
        deps.providerForm.input_price_usd_per_1m = microPer1KToUsdPer1M(result.input_price_micro_usd_per_1k);
      }
      if (result.output_price_micro_usd_per_1k && !deps.providerForm.output_price_usd_per_1m) {
        deps.providerForm.output_price_usd_per_1m = microPer1KToUsdPer1M(result.output_price_micro_usd_per_1k);
      }
      if (result.cached_input_price_micro_usd_per_1k && !deps.providerForm.cache_read_usd_per_1m) {
        deps.providerForm.cache_read_usd_per_1m = microPer1KToUsdPer1M(result.cached_input_price_micro_usd_per_1k);
      }
      if (result.reasoning_price_micro_usd_per_1k && !deps.providerForm.reasoning_price_usd_per_1m) {
        deps.providerForm.reasoning_price_usd_per_1m = microPer1KToUsdPer1M(result.reasoning_price_micro_usd_per_1k);
      }
      if (result.embedding_price_micro_usd_per_1k && !deps.providerForm.embedding_price_usd_per_1m) {
        deps.providerForm.embedding_price_usd_per_1m = microPer1KToUsdPer1M(result.embedding_price_micro_usd_per_1k);
      }
      if (!deps.providerForm.model_display_name.trim()) {
        deps.providerForm.model_display_name = result.model_display_name || model;
      }
      if (result.model_size_label && !deps.providerForm.model_size_label.trim()) {
        deps.providerForm.model_size_label = result.model_size_label;
      }
      if (result.raw_metadata_json && !deps.providerForm.raw_metadata_json.trim()) {
        deps.providerForm.raw_metadata_json = result.raw_metadata_json;
      }
      const okMsg = result.message || '已验证 Provider 连通性';
      inspectStatus.value = 'ok';
      inspectMessage.value = okMsg;
      $q.notify({ type: 'positive', message: okMsg });
    } catch (error) {
      deps.providerCreateInspectFingerprint.value = '';
      const errMsg = errorMessage(error);
      inspectStatus.value = 'error';
      inspectMessage.value = errMsg;
      $q.notify({ type: 'negative', message: errMsg });
    } finally {
      checkingModel.value = false;
    }
  }

  return {
    checkingModel,
    inspectStatus,
    inspectMessage,
    resetInspectStatus,
    isLocalProviderModel,
    hasInspectApiKey,
    canInspectProviderModel,
    providerIdentityChanged,
    canSubmitNewProviderModel,
    submitBlockReason,
    providerCreateInspectFingerprintValue,
    inspectCurrentProviderModel,
  };
}
