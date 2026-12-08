<template>
  <div class="provider-wizard-panel pm-connect">
    <!-- 顶行：常用供应商标题 + 模式切换 -->
    <div class="pm-top-bar">
      <span class="pm-top-bar__label">
        {{
          providerAddMode === 'catalog'
            ? t('resourceManager.connect.popularAria')
            : t('resourceManager.connect.presetsAria')
        }}
      </span>
      <div v-if="!editingId" class="pm-mode-seg" role="group" :aria-label="t('resourceManager.connect.modeAria')">
        <button
          type="button"
          class="pm-mode-seg__btn"
          :aria-pressed="providerAddMode === 'catalog'"
          @click="$emit('update:providerAddMode', 'catalog')"
        >
          {{ t('resourceManager.connect.modeCatalog') }}
          <q-tooltip>{{ t('resourceManager.connect.modeCatalogTip') }}</q-tooltip>
        </button>
        <button
          type="button"
          class="pm-mode-seg__btn"
          :aria-pressed="providerAddMode === 'custom'"
          @click="$emit('update:providerAddMode', 'custom')"
        >
          {{ t('resourceManager.connect.modeCustom') }}
          <q-tooltip>{{ t('resourceManager.connect.modeCustomTip') }}</q-tooltip>
        </button>
      </div>
    </div>

    <!-- 目录模式 -->
    <template v-if="providerAddMode === 'catalog'">
      <!-- 热门厂商单行快捷选（6 个，不产生孤立换行） -->
      <div
        v-if="quickCatalogProviders.length"
        class="pm-quick-grid"
        role="group"
        :aria-label="t('resourceManager.connect.popularAria')"
      >
        <button
          v-for="item in quickCatalogProviders"
          :key="item.id"
          type="button"
          class="pm-quick-chip"
          :class="{ 'is-active': catalogProviderId === item.id }"
          @click="$emit('update:catalogProviderId', item.id)"
        >
          <ProviderLogo :provider-id="item.id" size="18px" :fetch-svg="fetchProviderLogoSvg" />
          <span class="pm-quick-chip__label">{{ item.name }}</span>
        </button>
      </div>

      <!-- 供应商 + 模型 并排一行，下拉菜单以卡片网格仅展示图标和名称 -->
      <div class="pm-grid-2col">
        <q-select
          :model-value="catalogProviderId"
          dense
          outlined
          emit-value
          map-options
          use-input
          fill-input
          hide-selected
          options-dense
          popup-content-class="pm-card-popup"
          input-debounce="150"
          :label="t('resourceManager.connect.catalogProviderLabel')"
          :loading="catalogLoading"
          :options="catalogProviderOptions"
          @filter="onProviderFilter"
          @update:model-value="$emit('update:catalogProviderId', String($event ?? ''))"
        >
          <template #prepend>
            <ProviderLogo
              v-if="catalogProviderId"
              :provider-id="catalogProviderId"
              size="20px"
              :fetch-svg="fetchProviderLogoSvg"
            />
            <q-icon v-else name="search" size="18px" />
          </template>
          <template #option="scope">
            <q-item v-bind="scope.itemProps" dense class="pm-opt-card">
              <ProviderLogo :provider-id="scope.opt.value" size="22px" :fetch-svg="fetchProviderLogoSvg" />
              <span class="pm-opt-card__name">{{ scope.opt.label }}</span>
              <q-tooltip :delay="400">{{ scope.opt.label }}</q-tooltip>
            </q-item>
          </template>
          <q-tooltip>{{ t('resourceManager.connect.catalogProviderTip') }}</q-tooltip>
        </q-select>

        <q-select
          v-model="providerForm.model_api_id"
          dense
          outlined
          options-dense
          popup-content-class="pm-card-popup"
          :use-input="useCatalogModelPicker"
          :fill-input="false"
          :hide-selected="false"
          input-debounce="0"
          emit-value
          map-options
          :label="t('resourceManager.fieldModel')"
          :loading="catalogModelsLoading"
          :options="providerModelOptions"
          @filter="onModelFilter"
          @update:model-value="$emit('update:model-api-id', $event)"
        >
          <template #prepend>
            <q-icon name="smart_toy" size="18px" />
          </template>
          <template #option="scope">
            <q-item v-bind="scope.itemProps" dense class="pm-opt-card">
              <ProviderLogo
                v-if="catalogProviderId"
                :provider-id="catalogProviderId"
                size="20px"
                fallback-icon="smart_toy"
                :fetch-svg="fetchProviderLogoSvg"
              />
              <span v-else class="pm-opt-card__icon" aria-hidden="true">
                <q-icon name="smart_toy" size="15px" />
              </span>
              <span class="pm-opt-card__name">{{ scope.opt.label }}</span>
              <q-tooltip :delay="400">{{ scope.opt.label }}</q-tooltip>
            </q-item>
          </template>
          <q-tooltip>{{ catalogModelsHint || t('resourceManager.connect.modelTipCatalog') }}</q-tooltip>
        </q-select>
      </div>

      <!-- 选定供应商/模型后的单行摘要条（身份 + 自动带出规格 + 调整规格入口） -->
      <div v-if="providerForm.provider_code || providerForm.model_api_id" class="pm-summary-strip">
        <div class="pm-summary-strip__main">
          <template v-if="providerForm.provider_code">
            <ProviderLogo :provider-id="providerForm.provider_code" size="20px" :fetch-svg="fetchProviderLogoSvg" />
            <span class="pm-pill cx-num" translate="no">{{ providerForm.provider_code }}</span>
            <span class="pm-pill">{{ providerRuntimeSummary }}</span>
          </template>
          <template v-if="providerForm.model_api_id">
            <span class="pm-spec-item">
              <span class="pm-spec-item__k">{{ t('resourceManager.connect.specContext') }}</span>
              <strong class="pm-spec-item__v cx-num">
                {{ providerForm.context_window_k ? `${providerForm.context_window_k}K` : '—' }}
              </strong>
            </span>
            <span class="pm-spec-item">
              <span class="pm-spec-item__k">{{ t('resourceManager.connect.specMaxOutput') }}</span>
              <strong class="pm-spec-item__v cx-num">
                {{ providerForm.max_output_tokens ? formatTokensShort(providerForm.max_output_tokens) : '—' }}
              </strong>
            </span>
            <span class="pm-spec-item">
              <span class="pm-spec-item__k">{{ t('resourceManager.connect.specPricing') }}</span>
              <strong v-if="!showPricingWarning" class="pm-spec-item__v cx-num">
                {{ formatPricePair }}
              </strong>
              <span v-else class="pm-spec-item__warn">{{ t('resourceManager.connect.specPricingMissing') }}</span>
            </span>
            <span
              v-for="chip in (providerForm.capability_chips ?? []).slice(0, 3)"
              :key="chip.key"
              class="pm-pill pm-pill--accent"
            >
              {{ chip.label }}
            </span>
          </template>
        </div>
        <div class="pm-summary-strip__actions">
          <a
            v-if="catalogProviderDocUrl"
            :href="catalogProviderDocUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="pm-doc-link"
          >
            {{ t('resourceManager.connect.docLink') }}
          </a>
          <button v-if="providerForm.model_api_id" type="button" class="pm-inline-link" @click="$emit('open-specs')">
            {{ t('resourceManager.connect.adjustSpecs') }}
          </button>
        </div>
      </div>
    </template>

    <!-- 自定义 / 兼容接口模式 -->
    <template v-else>
      <div
        v-if="quickPresetOptions.length"
        class="pm-quick-grid"
        role="group"
        :aria-label="t('resourceManager.connect.presetsAria')"
      >
        <button
          v-for="preset in quickPresetOptions"
          :key="preset.value"
          type="button"
          class="pm-quick-chip"
          :class="{ 'is-active': providerPresetKey === preset.value }"
          @click="$emit('update:providerPresetKey', preset.value)"
        >
          <ProviderLogo :provider-id="preset.value" size="18px" :fetch-svg="fetchProviderLogoSvg" />
          <span class="pm-quick-chip__label">{{ preset.label }}</span>
        </button>
      </div>

      <div class="pm-grid-2col">
        <q-select
          :model-value="providerPresetKey"
          dense
          outlined
          clearable
          emit-value
          map-options
          options-dense
          popup-content-class="pm-card-popup"
          :label="t('resourceManager.connect.presetLabel')"
          :options="providerPresetOptions"
          @update:model-value="$emit('update:providerPresetKey', String($event ?? ''))"
        >
          <template #option="scope">
            <q-item v-bind="scope.itemProps" dense class="pm-opt-card">
              <ProviderLogo :provider-id="scope.opt.value" size="22px" :fetch-svg="fetchProviderLogoSvg" />
              <span class="pm-opt-card__name">{{ scope.opt.label }}</span>
              <q-tooltip :delay="400">{{ scope.opt.label }}</q-tooltip>
            </q-item>
          </template>
          <q-tooltip>{{ t('resourceManager.connect.presetTip') }}</q-tooltip>
        </q-select>

        <q-input
          v-if="providerRuntimeLocked"
          dense
          outlined
          readonly
          :label="t('resourceManager.connect.protocolLabel')"
          :model-value="providerRuntimeSummary"
        >
          <q-tooltip>{{ t('resourceManager.connect.protocolLockedTip') }}</q-tooltip>
        </q-input>
        <q-select
          v-else
          v-model="providerForm.provider_type"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :label="t('resourceManager.connect.protocolRequiredLabel')"
          :options="providerTypeOptions"
        >
          <q-tooltip>{{ t('resourceManager.connect.protocolTip') }}</q-tooltip>
        </q-select>

        <q-input
          v-model="providerForm.provider_code"
          dense
          outlined
          :label="t('resourceManager.connect.providerIdLabel')"
          :rules="[providerCodeRule]"
          hide-bottom-space
        >
          <q-tooltip>{{ t('resourceManager.connect.providerIdHint') }}</q-tooltip>
        </q-input>
        <q-input
          v-model="providerForm.provider_display_name"
          dense
          outlined
          :label="t('resourceManager.connect.providerDisplayNameLabel')"
        >
          <q-tooltip>{{ t('resourceManager.connect.providerDisplayNameTip') }}</q-tooltip>
        </q-input>

        <q-input
          v-model="providerForm.api_base_url"
          dense
          outlined
          :label="t('resourceManager.connect.baseUrlRequiredLabel')"
        >
          <q-tooltip>{{ t('resourceManager.connect.baseUrlTip') }}</q-tooltip>
        </q-input>

        <q-select
          v-model="providerForm.model_api_id"
          dense
          outlined
          options-dense
          popup-content-class="pm-card-popup"
          use-input
          new-value-mode="add-unique"
          :fill-input="false"
          :hide-selected="false"
          input-debounce="0"
          emit-value
          map-options
          :label="t('resourceManager.fieldModel')"
          :loading="catalogModelsLoading"
          :options="providerModelOptions"
          @filter="onModelFilter"
          @new-value="onNewModelValue"
          @update:model-value="$emit('update:model-api-id', $event)"
        >
          <template #prepend>
            <q-icon name="smart_toy" size="18px" />
          </template>
          <template #option="scope">
            <q-item v-bind="scope.itemProps" dense class="pm-opt-card">
              <ProviderLogo
                v-if="providerForm.provider_code"
                :provider-id="providerForm.provider_code"
                size="20px"
                fallback-icon="smart_toy"
                :fetch-svg="fetchProviderLogoSvg"
              />
              <span v-else class="pm-opt-card__icon" aria-hidden="true">
                <q-icon name="smart_toy" size="15px" />
              </span>
              <span class="pm-opt-card__name">{{ scope.opt.label }}</span>
              <q-tooltip :delay="400">{{ scope.opt.label }}</q-tooltip>
            </q-item>
          </template>
          <q-tooltip>{{ t('resourceManager.connect.modelHintCustom') }}</q-tooltip>
        </q-select>

        <q-select
          v-if="!providerRuntimeLocked && providerForm.provider_type === 'openai'"
          v-model="providerForm.variant"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :label="t('resourceManager.connect.variantLabel')"
          :options="variantOptions"
        >
          <q-tooltip>{{ t('resourceManager.connect.variantTip') }}</q-tooltip>
        </q-select>
      </div>
    </template>

    <!-- 密钥与连通性测试（单行紧排，说明走悬浮提示） -->
    <div v-if="currentAuthType === 'none'" class="pm-local-auth">
      <div class="pm-local-auth__copy">
        <q-icon name="dns" size="18px" class="pm-local-auth__icon" />
        <span>{{ t('resourceManager.connect.localNoKeyShort') }}</span>
        <q-tooltip>{{ t('resourceManager.connect.localNoKeyHint') }}</q-tooltip>
      </div>
      <q-btn
        unelevated
        dense
        no-caps
        color="primary"
        icon="network_check"
        :label="t('resourceManager.connect.testConnection')"
        :loading="checkingModel"
        :disable="!canInspectProviderModel"
        @click="$emit('inspect-current-provider-model')"
      >
        <q-tooltip>{{ t('resourceManager.connect.testConnectionTip') }}</q-tooltip>
      </q-btn>
    </div>

    <div v-else-if="currentAuthType === 'secret_id_key'" class="pm-auth-row">
      <div class="pm-grid-2col pm-auth-row__input">
        <q-input v-model="providerForm.secret_id" dense outlined label="Secret ID *" autocomplete="off" />
        <q-input
          v-model="providerForm.secret_key"
          dense
          outlined
          :stack-label="Boolean(secretKeyMaskedPlaceholder)"
          :type="showSecretKey ? 'text' : 'password'"
          label="Secret Key *"
          autocomplete="new-password"
          :placeholder="secretKeyMaskedPlaceholder"
          :loading="revealingCredentials"
        >
          <template #append>
            <q-btn
              flat
              dense
              round
              class="pwd-vis-toggle"
              :icon="showSecretKey ? 'visibility_off' : 'visibility'"
              :aria-label="
                showSecretKey ? t('resourceManager.connect.hideSecretKey') : t('resourceManager.connect.showSecretKey')
              "
              :disable="revealingCredentials"
              @click="$emit('toggle-secret-key-visibility')"
            />
          </template>
          <q-tooltip v-if="editingId">{{ t('resourceManager.connect.secretKeyKeepHint') }}</q-tooltip>
        </q-input>
      </div>
      <q-btn
        unelevated
        dense
        no-caps
        color="primary"
        icon="network_check"
        class="pm-auth-row__btn"
        :label="t('resourceManager.connect.testConnection')"
        :loading="checkingModel"
        :disable="!canInspectProviderModel"
        @click="$emit('inspect-current-provider-model')"
      >
        <q-tooltip>{{ t('resourceManager.connect.testConnectionTip') }}</q-tooltip>
      </q-btn>
    </div>

    <div v-else-if="currentAuthType === 'aws_config'" class="pm-auth-row">
      <div class="pm-grid-2col pm-auth-row__input">
        <q-input v-model="providerForm.aws_region" dense outlined label="AWS Region *">
          <q-tooltip>{{ t('resourceManager.connect.awsRegionTip') }}</q-tooltip>
        </q-input>
        <q-input
          v-model="providerForm.api_key"
          dense
          outlined
          :stack-label="Boolean(apiKeyMaskedPlaceholder)"
          :type="showApiKey ? 'text' : 'password'"
          :label="t('resourceManager.connect.awsTokenLabel')"
          autocomplete="new-password"
          :placeholder="apiKeyMaskedPlaceholder"
          :loading="revealingCredentials"
        >
          <template #append>
            <q-btn
              flat
              dense
              round
              class="pwd-vis-toggle"
              :icon="showApiKey ? 'visibility_off' : 'visibility'"
              :aria-label="
                showApiKey ? t('resourceManager.connect.hideApiKey') : t('resourceManager.connect.showApiKey')
              "
              :disable="revealingCredentials"
              @click="$emit('toggle-api-key-visibility')"
            />
          </template>
          <q-tooltip>{{ t('resourceManager.connect.awsTokenPlaceholder') }}</q-tooltip>
        </q-input>
      </div>
      <q-btn
        unelevated
        dense
        no-caps
        color="primary"
        icon="network_check"
        class="pm-auth-row__btn"
        :label="t('resourceManager.connect.testConnection')"
        :loading="checkingModel"
        :disable="!canInspectProviderModel"
        @click="$emit('inspect-current-provider-model')"
      >
        <q-tooltip>{{ t('resourceManager.connect.testConnectionTip') }}</q-tooltip>
      </q-btn>
    </div>

    <div v-else class="pm-auth-row">
      <q-input
        v-model="providerForm.api_key"
        class="pm-auth-row__input"
        dense
        outlined
        :stack-label="Boolean(apiKeyMaskedPlaceholder)"
        autocomplete="new-password"
        :type="showApiKey ? 'text' : 'password'"
        :label="t('resourceManager.connect.apiKeyRequiredLabel')"
        :placeholder="apiKeyMaskedPlaceholder"
        :loading="revealingCredentials"
      >
        <template #prepend>
          <q-icon name="key" size="18px" />
        </template>
        <template #append>
          <q-btn
            flat
            dense
            round
            class="pwd-vis-toggle"
            :icon="showApiKey ? 'visibility_off' : 'visibility'"
            :aria-label="showApiKey ? t('resourceManager.connect.hideApiKey') : t('resourceManager.connect.showApiKey')"
            :disable="revealingCredentials"
            @click="$emit('toggle-api-key-visibility')"
          />
        </template>
        <q-tooltip>{{ apiKeyTooltip }}</q-tooltip>
      </q-input>
      <q-btn
        unelevated
        dense
        no-caps
        color="primary"
        icon="network_check"
        class="pm-auth-row__btn"
        :label="t('resourceManager.connect.testConnection')"
        :loading="checkingModel"
        :disable="!canInspectProviderModel"
        @click="$emit('inspect-current-provider-model')"
      >
        <q-tooltip>{{ t('resourceManager.connect.testConnectionTip') }}</q-tooltip>
      </q-btn>
    </div>

    <!-- 就地连通性回执条 -->
    <div
      v-if="inspectStatus && inspectStatus !== 'idle'"
      class="pm-inspect-result"
      :class="`pm-inspect-result--${inspectStatus}`"
      :role="inspectStatus === 'error' ? 'alert' : 'status'"
      aria-live="polite"
    >
      <q-icon
        :name="inspectStatus === 'ok' ? 'check_circle' : inspectStatus === 'warn' ? 'info' : 'error_outline'"
        size="16px"
      />
      <span>{{ inspectMessage }}</span>
    </div>

    <!-- 编辑态身份变更告警 -->
    <q-banner v-if="editingId && providerIdentityChanged" dense rounded class="app-banner-warning text-caption">
      {{ t('resourceManager.connect.identityChangedWarn') }}
    </q-banner>

    <!-- 自定义模式：探测解锁 / 跳过探测栏 -->
    <div v-if="!editingId && providerAddMode === 'custom'" class="provider-unlock-bar">
      <div class="provider-unlock-bar__skip">
        <q-toggle
          :model-value="providerForm.metadata_source === 'manual-skip-inspect'"
          dense
          :disable="!canSkipMetadataProbe"
          :label="t('shell.onboarding.skipProbeToggle')"
          @update:model-value="onToggleSkipProbe"
        >
          <q-tooltip>{{
            canSkipMetadataProbe ? t('shell.onboarding.unlockCreateHint') : t('shell.onboarding.skipProbeReadyHint')
          }}</q-tooltip>
        </q-toggle>
      </div>
    </div>

    <!-- 渐进披露：自定义展示名 / 代理地址覆写（默认折叠） -->
    <section class="pm-disclosure">
      <button
        type="button"
        class="pm-disclosure__trigger"
        :aria-expanded="showOverrides"
        @click="showOverrides = !showOverrides"
      >
        <q-icon :name="showOverrides ? 'expand_more' : 'chevron_right'" size="18px" />
        <span>{{ t('resourceManager.connect.overridesTrigger') }}</span>
        <span v-if="hasCustomOverride" class="pm-pill pm-pill--accent">
          {{ t('resourceManager.connect.overridesCustomized') }}
        </span>
        <q-tooltip>{{ t('resourceManager.connect.overridesTip') }}</q-tooltip>
      </button>

      <div v-show="showOverrides" class="pm-disclosure__body">
        <div class="pm-grid-2col">
          <q-input
            v-model="providerForm.model_display_name"
            dense
            outlined
            :label="t('resourceManager.connect.modelDisplayNameLabel')"
          >
            <q-tooltip>{{ t('resourceManager.connect.modelDisplayNamePlaceholder') }}</q-tooltip>
          </q-input>
          <q-input
            v-if="providerAddMode === 'catalog'"
            v-model="providerForm.api_base_url"
            dense
            outlined
            :label="t('resourceManager.connect.baseUrlOverrideLabel')"
          >
            <q-tooltip>{{ t('resourceManager.connect.baseUrlOverridePlaceholder') }}</q-tooltip>
          </q-input>
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { i18n } from '../../i18n';
import type { ProviderForm } from '../../features/platform/types';
import ProviderLogo from './ProviderLogo.vue';

const t = i18n.global.t;
const providerForm = defineModel<ProviderForm>('providerForm', { required: true });

type SelectOption = { label: string; value: string; caption?: string };
type CatalogProviderLite = { id?: string; name?: string; api?: string; modelCount?: number };

const POPULAR_CATALOG_IDS = [
  'deepseek',
  'openai',
  'anthropic',
  'google',
  'openrouter',
  'alibaba-cn',
  'zhipuai',
  'moonshotai-cn',
  'ollama',
  'xai',
  'groq',
  'mistral',
];

const QUICK_CUSTOM_PRESET_KEYS = ['custom', 'ollama', 'deepseek', 'openai', 'anthropic', 'openrouter'];

const props = withDefaults(
  defineProps<{
    editingId: string | null;
    providerAddMode: 'catalog' | 'custom';
    catalogProviderSearch: string;
    catalogProviderId: string;
    catalogProviderHint: string;
    catalogProviderDocUrl: string;
    catalogProviders?: CatalogProviderLite[];
    catalogProviderOptions: SelectOption[];
    catalogLoading: boolean;
    catalogModelsHint: string;
    catalogModelsLoading: boolean;
    providerPresetKey: string;
    providerPresetOptions: SelectOption[];
    providerRuntimeLocked: boolean;
    providerRuntimeSummary: string;
    providerTypeOptions: SelectOption[];
    showApiKey: boolean;
    apiKeyFieldHint: string;
    apiKeyMaskedPlaceholder: string;
    revealingCredentials: boolean;
    useCatalogModelPicker: boolean;
    providerModelOptions: SelectOption[];
    providerCodeRule: (val: string) => boolean | string;
    providerRuntimeBindingPreview: string;
    providerIdentityChanged: boolean;
    variantOptions: SelectOption[];
    currentAuthType: string;
    showSecretKey: boolean;
    secretKeyMaskedPlaceholder: string;
    canInspectProviderModel: boolean;
    checkingModel: boolean;
    inspectStatus?: 'idle' | 'ok' | 'warn' | 'error';
    inspectMessage?: string;
    showPricingWarning?: boolean;
    fetchProviderLogoSvg?: (id: string) => Promise<string>;
    filterCatalogProvidersLocal?: (val: string, update: (fn: () => void) => void) => void;
    filterCatalogModelsLocal: (val: string, update: (fn: () => void) => void) => void;
  }>(),
  {
    catalogProviders: () => [],
    inspectStatus: 'idle',
    inspectMessage: '',
    showPricingWarning: false,
    fetchProviderLogoSvg: undefined,
    filterCatalogProvidersLocal: undefined,
  },
);

const emit = defineEmits<{
  'update:providerAddMode': [value: string];
  'update:catalogProviderSearch': [value: string];
  'update:catalogProviderId': [value: string];
  'update:providerPresetKey': [value: string];
  'toggle-api-key-visibility': [];
  'set-custom-model-value': [value: string, done?: (value: string, mode?: 'add' | 'add-unique' | 'toggle') => void];
  'update:model-api-id': [value: string | number | null];
  'inspect-current-provider-model': [];
  'toggle-secret-key-visibility': [];
  'open-specs': [];
}>();

const showOverrides = ref(false);

const quickCatalogProviders = computed(() => {
  const map = new Map<string, { id: string; name: string }>();
  for (const item of props.catalogProviders) {
    if (item.id) {
      map.set(item.id, { id: item.id, name: item.name || item.id });
    }
  }
  const picked: Array<{ id: string; name: string }> = [];
  for (const id of POPULAR_CATALOG_IDS) {
    const found = map.get(id);
    if (found) picked.push(found);
    if (picked.length >= 6) break;
  }
  return picked;
});

const quickPresetOptions = computed(() => {
  const byValue = new Map(props.providerPresetOptions.map((o) => [o.value, o]));
  return QUICK_CUSTOM_PRESET_KEYS.map((k) => byValue.get(k)).filter((item): item is SelectOption => Boolean(item));
});

const hasCustomOverride = computed(() => {
  const f = providerForm.value;
  const display = (f.model_display_name ?? '').trim();
  const modelId = (f.model_api_id ?? '').trim();
  return Boolean(display && modelId && display !== modelId);
});

const apiKeyTooltip = computed(() => {
  const parts = [props.apiKeyFieldHint, props.catalogProviderHint].filter(Boolean);
  return parts.length ? parts.join(' · ') : t('resourceManager.connect.apiKeyPlaceholder');
});

const formatPricePair = computed(() => {
  const inp = providerForm.value.input_price_usd_per_1m;
  const out = providerForm.value.output_price_usd_per_1m;
  if (!inp && !out) return t('resourceManager.connect.specPricingConfigured');
  return `$${inp} / $${out} /M`;
});

function formatTokensShort(tokens: number): string {
  if (tokens >= 1000) {
    const k = tokens / 1000;
    return Number.isInteger(k) ? `${k}K` : `${k.toFixed(1)}K`;
  }
  return String(tokens);
}

function onProviderFilter(val: string, update: (fn: () => void) => void) {
  if (props.filterCatalogProvidersLocal) {
    props.filterCatalogProvidersLocal(val, update);
  } else {
    emit('update:catalogProviderSearch', val);
    update(() => {});
  }
}

function onNewModelValue(value: string, done?: (value: string, mode?: 'add' | 'add-unique' | 'toggle') => void) {
  emit('set-custom-model-value', value, done);
}

function onModelFilter(val: string, update: (fn: () => void) => void) {
  if (props.useCatalogModelPicker) {
    props.filterCatalogModelsLocal(val, update);
  } else {
    update(() => {});
  }
}

const canSkipMetadataProbe = computed(() => {
  const f = providerForm.value;
  const hasCred =
    Boolean(f.api_key.trim()) ||
    Boolean(f.secret_id.trim() && f.secret_key.trim()) ||
    Boolean(f.aws_region.trim()) ||
    f.provider_type === 'ollama';
  return Boolean(f.provider_code.trim() && f.api_base_url.trim() && f.model_api_id.trim() && hasCred);
});

function onToggleSkipProbe(enabled: boolean) {
  providerForm.value.metadata_source = enabled && canSkipMetadataProbe.value ? 'manual-skip-inspect' : '';
}
</script>

<style scoped>
.pm-connect {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-3);
}

.pm-top-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
}

.pm-top-bar__label {
  color: var(--nt-text-1);
  font-size: var(--nt-fs-caption);
  font-weight: 600;
}

.pm-mode-seg {
  display: inline-flex;
  gap: calc(var(--nt-space-1) / 2);
  padding: calc(var(--nt-space-1) / 2);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-tab-track-bg, var(--nt-tile-bg));
  border: 1px solid var(--nt-tab-track-border, var(--nt-border-1));
}

.pm-mode-seg__btn {
  min-height: 26px;
  padding: 0 var(--nt-space-3);
  border: 1px solid transparent;
  border-radius: var(--nt-radius-pill);
  background: transparent;
  color: var(--nt-text-2);
  font: inherit;
  font-size: var(--nt-fs-caption);
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition:
    background-color var(--nt-transition),
    border-color var(--nt-transition),
    color var(--nt-transition);
}

.pm-mode-seg__btn:hover {
  color: var(--nt-text-0);
}

.pm-mode-seg__btn[aria-pressed='true'] {
  background: var(--nt-tab-active-bg, var(--nt-accent-soft));
  border-color: var(--nt-tab-active-border, var(--nt-accent-border));
  color: var(--nt-accent);
}

.pm-mode-seg__btn:focus-visible {
  outline: 2px solid var(--nt-warn);
  outline-offset: 2px;
}

.pm-quick-grid {
  display: flex;
  flex-wrap: wrap;
  gap: var(--nt-space-2);
}

.pm-quick-chip {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  min-height: 32px;
  padding: var(--nt-space-1) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
  color: var(--nt-text-1);
  font: inherit;
  font-size: var(--nt-fs-caption);
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition:
    background-color var(--nt-transition),
    border-color var(--nt-transition),
    color var(--nt-transition);
}

.pm-quick-chip:hover {
  background: var(--nt-tile-hover);
  border-color: var(--nt-border-1);
  color: var(--nt-text-0);
}

.pm-quick-chip.is-active {
  background: var(--nt-tab-active-bg, var(--nt-accent-soft));
  border-color: var(--nt-tab-active-border, var(--nt-accent-border));
  color: var(--nt-accent);
}

.pm-quick-chip:focus-visible {
  outline: 2px solid var(--nt-warn);
  outline-offset: 2px;
}

.pm-quick-chip__label {
  line-height: 1.2;
}

.pm-select-avatar {
  min-width: 28px;
  padding-right: var(--nt-space-2);
}

.pm-grid-2col {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--nt-space-3);
}

.pm-summary-strip {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
}

.pm-summary-strip__main {
  display: flex;
  flex: 1 1 auto;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-2);
  min-width: 0;
}

.pm-summary-strip__actions {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  gap: var(--nt-space-3);
}

.pm-doc-link {
  flex-shrink: 0;
  color: var(--nt-accent);
  font-size: var(--nt-fs-caption);
  text-decoration: none;
  white-space: nowrap;
}

.pm-doc-link:hover {
  text-decoration: underline;
}

.pm-pill {
  display: inline-flex;
  align-items: center;
  padding: calc(var(--nt-space-1) / 2) var(--nt-space-2);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-tab-track-bg, var(--nt-tile-bg));
  border: 1px solid var(--nt-border-0);
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
  line-height: 1.3;
  white-space: nowrap;
}

.pm-pill--accent {
  background: var(--nt-accent-soft);
  border-color: color-mix(in srgb, var(--nt-accent) 28%, transparent);
  color: var(--nt-accent);
}

.pm-spec-item {
  display: inline-flex;
  align-items: baseline;
  gap: var(--nt-space-1);
}

.pm-spec-item__k {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

.pm-spec-item__v {
  color: var(--nt-text-0);
  font-size: var(--nt-fs-caption);
  font-weight: 600;
}

.pm-spec-item__warn {
  color: var(--nt-warn);
  font-size: var(--nt-fs-caption);
  font-weight: 500;
}

.pm-inline-link {
  flex-shrink: 0;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--nt-accent);
  font: inherit;
  font-size: var(--nt-fs-caption);
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
}

.pm-inline-link:hover {
  text-decoration: underline;
}

.pm-auth-row {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
}

.pm-auth-row__input {
  flex: 1 1 auto;
  min-width: 0;
}

.pm-auth-row__btn {
  flex: 0 0 auto;
  min-height: 40px;
  padding: 0 var(--nt-space-3);
  white-space: nowrap;
}

.pm-local-auth {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
}

.pm-local-auth__copy {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-2);
  color: var(--nt-text-1);
  font-size: var(--nt-fs-caption);
}

.pm-local-auth__icon {
  color: var(--nt-accent);
}

.pm-inspect-result {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  font-size: var(--nt-fs-caption);
  line-height: 1.45;
}

.pm-inspect-result--ok {
  background: color-mix(in srgb, var(--nt-success) 12%, transparent);
  border: 1px solid color-mix(in srgb, var(--nt-success) 38%, transparent);
  color: var(--nt-success);
}

.pm-inspect-result--warn {
  background: color-mix(in srgb, var(--nt-warn) 12%, transparent);
  border: 1px solid color-mix(in srgb, var(--nt-warn) 38%, transparent);
  color: var(--nt-warn);
}

.pm-inspect-result--error {
  background: color-mix(in srgb, var(--nt-danger) 12%, transparent);
  border: 1px solid color-mix(in srgb, var(--nt-danger) 38%, transparent);
  color: var(--nt-danger);
}

.provider-unlock-bar {
  display: flex;
  align-items: center;
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
}

.provider-unlock-bar__skip {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  font-size: var(--nt-fs-caption);
}

.pm-disclosure {
  border-top: 1px solid var(--nt-border-0);
  padding-top: var(--nt-space-2);
}

.pm-disclosure__trigger {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  padding: var(--nt-space-1) 0;
  border: 0;
  background: transparent;
  color: var(--nt-text-2);
  font: inherit;
  font-size: var(--nt-fs-caption);
  font-weight: 500;
  cursor: pointer;
}

.pm-disclosure__trigger:hover {
  color: var(--nt-text-0);
}

.pm-disclosure__trigger:focus-visible {
  outline: 2px solid var(--nt-warn);
  outline-offset: 2px;
}

.pm-disclosure__body {
  padding-top: var(--nt-space-2);
}

@media (width <= 640px) {
  .pm-grid-2col {
    grid-template-columns: minmax(0, 1fr);
  }

  .pm-auth-row {
    flex-direction: column;
    align-items: stretch;
  }
}
</style>
