<template>
  <div class="provider-wizard-panel pm-specs">
    <!-- 第一行：模型类型 + 模型评级，左右对称铺满 -->
    <div class="pm-specs__row-2">
      <q-select
        v-model="providerForm.model_category"
        dense
        outlined
        multiple
        use-chips
        options-dense
        :label="t('resourceManager.specs.modelCategory')"
        :options="categoryOptions"
        option-label="label"
        option-value="value"
      >
        <template #option="scope">
          <q-item v-bind="scope.itemProps" dense>
            <q-item-section>
              <q-item-label>{{ scope.opt.label }}</q-item-label>
              <q-item-label caption>{{ scope.opt.tooltip }}</q-item-label>
            </q-item-section>
          </q-item>
        </template>
        <q-tooltip>{{ t('resourceManager.specs.modelCategoryTip') }}</q-tooltip>
      </q-select>

      <div class="pm-specs__rating">
        <div class="pm-specs__rating-head">
          <span class="pm-specs__rating-label">{{ t('resourceManager.specs.rating') }}</span>
          <strong class="pm-specs__rating-val cx-num">{{ providerForm.model_rating ?? 0 }}</strong>
        </div>
        <q-slider v-model="providerForm.model_rating" dense class="provider-rating-slider" :min="1" :max="100" />
        <q-tooltip>{{ t('resourceManager.specs.ratingTip') }}</q-tooltip>
      </div>
    </div>

    <!-- 第二行：4 格核心数值规格，一行铺满 -->
    <div class="pm-specs__row-4">
      <q-input v-model="providerForm.model_size_label" dense outlined :label="t('resourceManager.specs.modelSize')">
        <q-tooltip>{{ t('resourceManager.specs.modelSizeTip') }}</q-tooltip>
      </q-input>

      <q-input
        v-model.number="providerForm.context_window_k"
        dense
        outlined
        type="number"
        min="0"
        suffix="K"
        :label="t('resourceManager.specs.contextWindow')"
      >
        <q-tooltip>{{ t('resourceManager.specs.contextWindowTip') }}</q-tooltip>
      </q-input>

      <q-input
        v-model.number="providerForm.max_output_tokens"
        dense
        outlined
        type="number"
        min="1"
        :label="t('resourceManager.specs.maxOutput')"
      >
        <q-tooltip>{{ t('resourceManager.specs.maxOutputTip') }}</q-tooltip>
      </q-input>

      <q-input
        v-model.number="providerForm.sort_order"
        dense
        outlined
        type="number"
        :label="t('resourceManager.fieldSortOrder')"
      >
        <q-tooltip>{{ t('resourceManager.specs.sortOrderTip') }}</q-tooltip>
      </q-input>
    </div>

    <!-- 目录能力标签：仅在存在标签时紧凑呈现 -->
    <div v-if="providerForm.capability_chips?.length" class="pm-specs__caps">
      <span class="pm-specs__section-label">{{ t('resourceManager.specs.catalogCapabilities') }}</span>
      <div class="pm-specs__chips">
        <span v-for="chip in providerForm.capability_chips" :key="chip.key" class="provider-tag provider-tag--type">
          {{ chip.label }}
        </span>
      </div>
      <q-tooltip>{{ t('resourceManager.specs.catalogCapabilitiesTip') }}</q-tooltip>
    </div>

    <!-- 价格快照：标题 + 紧凑告警胶囊（详情悬浮）+ 3×2 满宽网格 -->
    <section class="pm-specs__pricing">
      <div class="pm-specs__section-head">
        <span class="pm-specs__section-label">{{ t('resourceManager.specs.pricingTitle') }}</span>
        <span v-if="pricingAlertTooltip" class="pm-specs__warn-pill" role="status">
          <q-icon name="info_outline" size="14px" />
          <span>{{ t('resourceManager.connect.specPricingMissing') }}</span>
          <q-tooltip>{{ pricingAlertTooltip }}</q-tooltip>
        </span>
      </div>

      <div class="pm-specs__row-3">
        <q-input
          v-model.number="providerForm.input_price_usd_per_1m"
          dense
          outlined
          type="number"
          min="0"
          step="0.0001"
          :label="t('resourceManager.specs.inputPrice')"
        >
          <q-tooltip>{{ t('resourceManager.specs.inputPriceTip') }}</q-tooltip>
        </q-input>
        <q-input
          v-model.number="providerForm.output_price_usd_per_1m"
          dense
          outlined
          type="number"
          min="0"
          step="0.0001"
          :label="t('resourceManager.specs.outputPrice')"
        >
          <q-tooltip>{{ t('resourceManager.specs.outputPriceTip') }}</q-tooltip>
        </q-input>
        <q-input
          v-model.number="providerForm.cache_read_usd_per_1m"
          dense
          outlined
          type="number"
          min="0"
          step="0.0001"
          :label="t('resourceManager.specs.cacheReadPrice')"
        >
          <q-tooltip>{{ t('resourceManager.specs.cacheReadPriceTip') }}</q-tooltip>
        </q-input>
        <q-input
          v-model.number="providerForm.cache_write_usd_per_1m"
          dense
          outlined
          type="number"
          min="0"
          step="0.0001"
          :label="t('resourceManager.specs.cacheWritePrice')"
        >
          <q-tooltip>{{ t('resourceManager.specs.cacheWritePriceTip') }}</q-tooltip>
        </q-input>
        <q-input
          v-model.number="providerForm.reasoning_price_usd_per_1m"
          dense
          outlined
          type="number"
          min="0"
          step="0.0001"
          :label="t('resourceManager.specs.reasoningPrice')"
        >
          <q-tooltip>{{ t('resourceManager.specs.reasoningPriceTip') }}</q-tooltip>
        </q-input>
        <q-input
          v-model.number="providerForm.embedding_price_usd_per_1m"
          dense
          outlined
          type="number"
          min="0"
          step="0.0001"
          :label="t('resourceManager.specs.embeddingPrice')"
        >
          <q-tooltip>{{ t('resourceManager.specs.embeddingPriceTip') }}</q-tooltip>
        </q-input>
      </div>
    </section>

    <!-- 备注描述 -->
    <q-input
      v-model="providerForm.description"
      dense
      outlined
      autogrow
      type="textarea"
      :rows="1"
      :label="t('resourceManager.fieldDescription')"
    >
      <q-tooltip>{{ t('resourceManager.specs.descriptionTip') }}</q-tooltip>
    </q-input>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { ProviderForm, ModelCategory } from '../../features/platform/types';

const { t } = useI18n();
const providerForm = defineModel<ProviderForm>('providerForm', { required: true });

const props = defineProps<{
  providerAddMode: 'catalog' | 'custom';
  categoryOptions: ModelCategory[];
  catalogPricingMissing: boolean;
  showPricingWarning: boolean;
  pricingWarningMessage: () => string;
}>();

const pricingAlertTooltip = computed(() => {
  if (props.providerAddMode === 'catalog' && props.catalogPricingMissing) {
    return t('resourceManager.specs.catalogPricingMissingTip');
  }
  if (props.showPricingWarning) {
    return props.pricingWarningMessage();
  }
  return '';
});
</script>

<style scoped>
.pm-specs {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-3);
}

.pm-specs__row-2 {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--nt-space-3);
  align-items: stretch;
}

.pm-specs__row-4 {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: var(--nt-space-3);
}

.pm-specs__row-3 {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--nt-space-3);
}

.pm-specs__rating {
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: calc(var(--nt-space-1) / 2);
  padding: var(--nt-space-1) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
}

.pm-specs__rating-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
}

.pm-specs__rating-label {
  color: var(--nt-text-2);
  font-size: var(--nt-fs-caption);
  font-weight: 500;
}

.pm-specs__rating-val {
  color: var(--nt-accent);
  font-size: var(--nt-fs-caption);
  font-weight: 600;
}

.pm-specs__caps {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-2);
}

.pm-specs__chips {
  display: inline-flex;
  flex-wrap: wrap;
  gap: var(--nt-space-1);
}

.pm-specs__pricing {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
}

.pm-specs__section-head {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
}

.pm-specs__section-label {
  color: var(--nt-text-1);
  font-size: var(--nt-fs-caption);
  font-weight: 600;
}

.pm-specs__warn-pill {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  padding: calc(var(--nt-space-1) / 2) var(--nt-space-2);
  border-radius: var(--nt-radius-pill);
  background: color-mix(in srgb, var(--nt-warn) 12%, transparent);
  border: 1px solid color-mix(in srgb, var(--nt-warn) 36%, transparent);
  color: var(--nt-warn);
  font-size: var(--nt-fs-micro);
  font-weight: 500;
}

@media (width <= 768px) {
  .pm-specs__row-4 {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .pm-specs__row-3 {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (width <= 540px) {
  .pm-specs__row-2,
  .pm-specs__row-4,
  .pm-specs__row-3 {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
