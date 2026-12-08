<template>
  <AppDialog
    :model-value="modelValue"
    persistent
    size="xl"
    position="standard"
    card-class="channel-editor-dialog"
    :title="row ? t('channelEditor.editTitle') : t('channelEditor.createTitle')"
    :subtitle="dialogSubtitle"
    @update:model-value="$emit('update:modelValue', $event)"
  >
    <div
      class="ch-editor-shell"
      @keydown.ctrl.s.prevent="handleShortcutSave"
      @keydown.meta.s.prevent="handleShortcutSave"
    >
      <!-- 左侧导航与就绪检查 -->
      <aside class="ch-editor-aside" :aria-label="t('channelEditor.navTitle')">
        <div v-if="selectedCatalog" class="ch-editor-platform-card">
          <channel-platform-avatar
            :type="selectedType"
            :label="form.name || selectedCatalog.label"
            :metadata="iconPreviewMetadata"
            size="32px"
          />
          <div class="ch-editor-platform-card__copy">
            <div class="ch-editor-platform-card__name">{{ selectedCatalog.label }}</div>
            <div class="ch-editor-platform-card__meta" translate="no">
              {{ selectedCatalog.receive_modes.join(' · ') }}
            </div>
          </div>
          <q-btn
            v-if="!row"
            flat
            dense
            no-caps
            size="sm"
            class="ch-editor-platform-card__switch"
            :label="
              platformPickerExpanded ? t('channelEditor.collapsePlatformPicker') : t('channelEditor.changePlatform')
            "
            @click="togglePlatformPicker"
          />
        </div>

        <nav class="ch-editor-aside__nav" :aria-label="t('channelEditor.navTitle')">
          <div class="ch-editor-aside__title">{{ t('channelEditor.navTitle') }}</div>
          <button
            v-for="(item, idx) in navItems"
            :key="item.id"
            type="button"
            class="ch-editor-aside__item"
            :class="{ 'ch-editor-aside__item--active': activeSection === item.id }"
            @click="scrollToSection(item.id)"
          >
            <span class="ch-editor-aside__num cap-mono">{{ idx + 1 }}</span>
            <span class="ch-editor-aside__text">
              <span class="ch-editor-aside__label">{{ item.label }}</span>
              <span v-if="item.hint" class="ch-editor-aside__hint">{{ item.hint }}</span>
            </span>
          </button>
        </nav>

        <div class="ch-editor-aside__checks">
          <div class="ch-editor-aside__title">{{ t('channelEditor.readinessTitle') }}</div>
          <div v-for="check in readinessChecks" :key="check.key" class="ch-editor-aside__check">
            <span
              class="cap-dot"
              :class="check.ok ? 'cap-dot--ok' : check.tone === 'alert' ? 'cap-dot--alert' : 'cap-dot--watch'"
              aria-hidden="true"
            />
            <span class="ch-editor-aside__check-label" :class="{ 'ch-editor-aside__check-label--warn': !check.ok }">
              {{ check.label }}
            </span>
          </div>
        </div>
      </aside>

      <!-- 右侧主表单区 -->
      <main class="ch-editor-main">
        <div ref="scrollContainer" class="ch-editor-main__scroll" @scroll="onScroll">
          <div class="ch-editor-main__content">
            <!-- 新建态 · 平台选择（可收起，预选平台时默认折叠直达表单） -->
            <section v-if="!row" id="channel-section-platform" class="ch-editor-section">
              <header class="ch-editor-section__header">
                <span class="ch-editor-section__step cap-mono">0</span>
                <h3 class="ch-editor-section__title">{{ t('channelEditor.pickPlatformTitle') }}</h3>
                <button type="button" class="app-hint-btn" :aria-label="t('channelEditor.fieldHelpAria')">
                  <q-icon name="error_outline" size="15px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
                    {{ t('channelEditor.pickPlatformHint') }}
                  </q-tooltip>
                </button>
                <span class="ch-editor-section__spacer" />
                <q-btn
                  v-if="selectedCatalog"
                  flat
                  dense
                  no-caps
                  :icon="platformPickerExpanded ? 'expand_less' : 'swap_horiz'"
                  :label="
                    platformPickerExpanded
                      ? t('channelEditor.collapsePlatformPicker')
                      : t('channelEditor.changePlatform')
                  "
                  @click="platformPickerExpanded = !platformPickerExpanded"
                />
              </header>

              <div v-if="!platformPickerExpanded && selectedCatalog" class="ch-platform-summary">
                <channel-platform-avatar
                  :type="selectedType"
                  :label="selectedCatalog.label"
                  :metadata="iconPreviewMetadata"
                  size="32px"
                />
                <div class="ch-platform-summary__body">
                  <div class="ch-platform-summary__title">
                    <span>{{ selectedCatalog.label }}</span>
                    <span class="ch-platform-summary__group">{{ selectedCatalog.group }}</span>
                    <span v-for="mode in selectedCatalog.receive_modes" :key="mode" class="ch-mode-chip" translate="no">
                      {{ mode }}
                    </span>
                  </div>
                  <p v-if="catalogDescription" class="ch-platform-summary__desc">{{ catalogDescription }}</p>
                </div>
              </div>

              <ChannelCatalogPicker v-else v-model="selectedType" :catalog="catalog" />
            </section>

            <!-- 平台动态分区 -->
            <template v-if="selectedCatalog">
              <section
                v-for="(section, sIdx) in platformSections"
                :id="sectionDomId(section.id)"
                :key="section.id"
                class="ch-editor-section"
              >
                <header class="ch-editor-section__header">
                  <span class="ch-editor-section__step cap-mono">{{ sIdx + 1 }}</span>
                  <h3 class="ch-editor-section__title">{{ sectionTitle(section) }}</h3>
                  <button
                    v-if="sectionTooltip(section)"
                    type="button"
                    class="app-hint-btn"
                    :aria-label="t('channelEditor.fieldHelpAria')"
                  >
                    <q-icon name="error_outline" size="15px" aria-hidden="true" />
                    <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="360px">
                      {{ sectionTooltip(section) }}
                    </q-tooltip>
                  </button>
                  <span class="ch-editor-section__spacer" />
                  <q-btn
                    v-if="section.id === 'base' && credentialKeys.length"
                    flat
                    dense
                    no-caps
                    :icon="showSecrets ? 'visibility_off' : 'visibility'"
                    :label="showSecrets ? t('channelEditor.hideSecrets') : t('channelEditor.showSecrets')"
                    @click="showSecrets = !showSecrets"
                  />
                </header>

                <!-- 路由专属表单 -->
                <ChannelRoutingFields
                  v-if="section.id === 'routing'"
                  v-model:target-type="routingTargetType"
                  v-model:agent-id="defaultAgentId"
                  v-model:team-id="defaultTeamId"
                  v-model:dm-scope="dmScope"
                  v-model:routing-rules="routingRules"
                  :agents="routingAgents"
                  :teams="routingTeams"
                  :loading="routingOptionsLoading"
                  :routing-agent-provider="selectedRoutingAgent?.provider"
                  :routing-agent-model="selectedRoutingAgent?.model"
                  :routing-agent-model-checking="routingAgentModelChecking"
                  :routing-agent-model-ok="routingAgentModelOk"
                  :routing-agent-model-message="routingAgentModelMessage"
                />

                <!-- 长任务预设 -->
                <div v-if="section.id === 'long_task'" class="ch-preset-bar">
                  <channel-config-row
                    :label="t('channelEditor.longTaskPresetLabel')"
                    field-key="long_task_preset"
                    :help="longTaskPresetHelp"
                    full-width
                  >
                    <q-select
                      :model-value="selectedLongTaskPreset"
                      dense
                      outlined
                      emit-value
                      map-options
                      options-dense
                      clearable
                      :options="longTaskPresetOptions"
                      :placeholder="t('channelEditor.longTaskPresetPlaceholder')"
                      @update:model-value="applyLongTaskPreset(String($event ?? ''))"
                    />
                  </channel-config-row>
                </div>

                <!-- 图标分区：横向紧凑条 -->
                <template v-if="section.id === 'avatar'">
                  <div class="ch-avatar-row">
                    <button
                      type="button"
                      class="ch-avatar-row__preview"
                      :aria-label="t('channelEditor.changeIcon')"
                      @click="iconPickerOpen = true"
                    >
                      <channel-platform-avatar
                        :type="selectedType"
                        :label="form.name || selectedCatalog.label || selectedType"
                        :metadata="iconPreviewMetadata"
                        size="40px"
                      />
                    </button>
                    <div class="ch-avatar-row__info">
                      <div class="ch-field__label-group">
                        <span class="ch-field__label">{{ t('channelEditor.fields.icon_asset_id.label') }}</span>
                        <button type="button" class="app-hint-btn" :aria-label="t('channelEditor.fieldHelpAria')">
                          <q-icon name="error_outline" size="15px" aria-hidden="true" />
                          <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                            {{ t('channelEditor.fields.icon_asset_id.help') }}
                          </q-tooltip>
                        </button>
                      </div>
                      <span class="ch-avatar-row__sub">{{ selectedCatalog.label }}</span>
                    </div>
                    <div class="ch-avatar-row__actions">
                      <q-btn
                        outline
                        dense
                        no-caps
                        icon="image"
                        :label="t('channelEditor.changeIcon')"
                        @click="iconPickerOpen = true"
                      />
                      <q-btn
                        v-if="iconAssetId"
                        flat
                        dense
                        no-caps
                        :label="t('channelEditor.resetPlatformIcon')"
                        @click="iconAssetId = ''"
                      />
                      <q-btn
                        flat
                        dense
                        no-caps
                        icon="refresh"
                        :label="t('channelEditor.refreshPlatformIcons')"
                        :loading="refreshingIcons"
                        @click="refreshPlatformIcons"
                      />
                    </div>
                    <agent-avatar-picker v-model="iconAssetId" v-model:open="iconPickerOpen" scope="channel" />
                  </div>
                </template>

                <!-- 常规字段：平衡两列满宽网格 -->
                <div v-else-if="visibleSectionFields(section).length" class="ch-form-grid">
                  <template v-for="field in visibleSectionFields(section)" :key="field.museKey">
                    <channel-config-row
                      v-if="field.bind.source === 'webhook' && field.bind.key === 'preview'"
                      :label="fieldLabel(field)"
                      :field-key="field.museKey"
                      :help="fieldHelp(field)"
                      :status="fieldStatusLabel(fieldStatus(field))"
                      :status-tone="fieldStatusTone(fieldStatus(field))"
                      full-width
                    >
                      <div class="ch-webhook-preview">
                        <q-input
                          :model-value="webhookPreview"
                          dense
                          outlined
                          readonly
                          class="col cap-mono"
                          :placeholder="t('channelEditor.webhookPreviewPlaceholder')"
                        />
                        <q-btn
                          flat
                          dense
                          no-caps
                          :icon="webhookCopied ? 'check' : 'content_copy'"
                          :color="webhookCopied ? 'positive' : undefined"
                          :label="webhookCopied ? t('connect.common.copied') : t('connect.common.copy')"
                          :disable="!webhookPreview"
                          @click="handleCopyWebhook"
                        />
                      </div>
                    </channel-config-row>

                    <channel-config-row
                      v-else-if="fieldKind(field) === 'toggle'"
                      :label="fieldLabel(field)"
                      :field-key="field.museKey"
                      :help="fieldHelp(field)"
                      inline
                    >
                      <q-toggle
                        :model-value="readFieldBool(field)"
                        dense
                        @update:model-value="writeFieldBool(field, $event)"
                      />
                    </channel-config-row>

                    <channel-config-row
                      v-else
                      :label="fieldLabel(field)"
                      :field-key="field.museKey"
                      :help="fieldHelp(field)"
                      :status="fieldStatusLabel(fieldStatus(field))"
                      :status-tone="fieldStatusTone(fieldStatus(field))"
                      :full-width="isFullWidthField(field)"
                    >
                      <q-select
                        v-if="fieldKind(field) === 'select'"
                        :model-value="readField(field)"
                        dense
                        outlined
                        emit-value
                        map-options
                        options-dense
                        :options="selectOptions(field)"
                        @update:model-value="writeField(field, String($event ?? ''))"
                      />
                      <q-input
                        v-else-if="fieldKind(field) === 'textarea'"
                        :model-value="readField(field)"
                        dense
                        outlined
                        autogrow
                        type="textarea"
                        :class="{ 'cap-mono': isMonoField(field) }"
                        :placeholder="fieldPlaceholder(field)"
                        @update:model-value="writeField(field, String($event ?? ''))"
                      />
                      <q-input
                        v-else
                        :model-value="readField(field)"
                        dense
                        outlined
                        :class="{ 'cap-mono': isMonoField(field) }"
                        :type="fieldKind(field) === 'password' && !showSecrets ? 'password' : 'text'"
                        :placeholder="fieldPlaceholder(field)"
                        @update:model-value="writeField(field, String($event ?? ''))"
                      />
                    </channel-config-row>
                  </template>
                </div>

                <!-- 微信 iLink 扫码登录 -->
                <div v-if="section.id === 'base' && selectedType === 'wechat_ilink'" class="channel-wechat-ilink">
                  <div class="channel-wechat-ilink__title">{{ t('channelEditor.wechatILink.title') }}</div>
                  <template v-if="row?.id">
                    <div v-if="wechatILink.status === 'idle' || wechatILink.status === 'error'">
                      <q-btn
                        outline
                        dense
                        no-caps
                        color="primary"
                        icon="qr_code_2"
                        :label="t('channelEditor.wechatILink.start')"
                        @click="startWechatILinkLogin"
                      />
                      <div
                        v-if="wechatILink.status === 'error'"
                        class="text-negative text-caption q-mt-xs"
                        role="alert"
                      >
                        {{ t('channelEditor.wechatILink.error', { msg: wechatILink.errorMsg }) }}
                      </div>
                    </div>
                    <div v-else-if="wechatILink.status === 'wait'" class="channel-wechat-ilink__qrcode">
                      <img v-if="wechatILink.qrcode" :src="wechatILink.qrcode" alt="wechat ilink qrcode" />
                      <div class="text-caption app-text-secondary q-mt-xs">
                        {{ t('channelEditor.wechatILink.waiting') }}
                      </div>
                    </div>
                    <div v-else-if="wechatILink.status === 'confirmed'" class="row items-center no-wrap q-gutter-xs">
                      <q-icon name="check_circle" color="positive" />
                      <span>{{ t('channelEditor.wechatILink.confirmed') }}</span>
                    </div>
                    <div v-else-if="wechatILink.status === 'expired'" class="row items-center no-wrap q-gutter-xs">
                      <q-icon name="error_outline" color="warning" />
                      <span>{{ t('channelEditor.wechatILink.expired') }}</span>
                      <q-btn
                        flat
                        dense
                        no-caps
                        color="primary"
                        :label="t('channelEditor.wechatILink.restart')"
                        @click="startWechatILinkLogin"
                      />
                    </div>
                  </template>
                  <div v-else class="text-caption app-text-secondary">
                    {{ t('channelEditor.wechatILink.needSave') }}
                  </div>
                </div>

                <!-- Webhook 本地地址提醒 -->
                <div v-if="section.id === 'connection' && webhookIsLocalhost" class="ch-local-notice" role="status">
                  <q-icon name="info_outline" size="18px" class="ch-local-notice__icon" aria-hidden="true" />
                  <div class="ch-local-notice__body">
                    <div class="ch-local-notice__title">{{ t('channelEditor.webhookLocalTitle') }}</div>
                    <ol class="ch-local-notice__steps">
                      <li>{{ t('channelEditor.webhookLocalStep1') }}</li>
                      <li>{{ t('channelEditor.webhookLocalStep2') }}</li>
                      <li>{{ t('channelEditor.webhookLocalStep3') }}</li>
                    </ol>
                  </div>
                </div>
              </section>

              <!-- 高级 JSON 与编辑态近期作业 -->
              <section id="channel-section-advanced" class="ch-editor-section">
                <q-expansion-item
                  dense
                  dense-toggle
                  icon="data_object"
                  :label="t('channelEditor.advancedTitle')"
                  class="channel-editor-expansion"
                  header-class="ch-editor-expansion__head"
                >
                  <template #header>
                    <q-item-section avatar class="ch-editor-expansion__icon">
                      <q-icon name="data_object" size="18px" />
                    </q-item-section>
                    <q-item-section>
                      <div class="ch-field__label-group">
                        <span class="ch-editor-expansion__title">{{ t('channelEditor.advancedTitle') }}</span>
                        <button
                          type="button"
                          class="app-hint-btn"
                          :aria-label="t('channelEditor.fieldHelpAria')"
                          @click.stop
                        >
                          <q-icon name="error_outline" size="15px" aria-hidden="true" />
                          <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
                            {{ t('channelEditor.advancedHint') }}
                          </q-tooltip>
                        </button>
                      </div>
                    </q-item-section>
                  </template>
                  <div class="ch-form-grid ch-editor-expansion__body">
                    <q-input
                      v-model="configExtraText"
                      dense
                      outlined
                      autogrow
                      type="textarea"
                      class="cap-mono"
                      :label="t('channelEditor.configExtraLabel')"
                      :error="Boolean(configError)"
                      :error-message="configError"
                    />
                    <q-input
                      v-model="metadataExtraText"
                      dense
                      outlined
                      autogrow
                      type="textarea"
                      class="cap-mono"
                      :label="t('channelEditor.metadataExtraLabel')"
                      :error="Boolean(metadataError)"
                      :error-message="metadataError"
                    />
                  </div>
                </q-expansion-item>

                <div v-if="row?.id" class="ch-editor-jobs">
                  <ChannelTurnJobsPanel :channel-id="row.id" />
                </div>
              </section>
            </template>
          </div>
        </div>
      </main>
    </div>

    <template #actions>
      <div class="ch-editor-footer">
        <div class="ch-editor-footer__status">
          <span class="cap-dot" :class="canSave ? 'cap-dot--ok' : 'cap-dot--watch'" aria-hidden="true" />
          <span :class="{ 'ch-editor-footer__status-warn': !canSave }">{{ readinessSummary }}</span>
        </div>
        <div class="ch-editor-footer__btns">
          <q-btn flat dense no-caps :label="t('channelEditor.cancel')" @click="$emit('update:modelValue', false)" />
          <q-btn
            outline
            dense
            no-caps
            icon="science"
            :label="t('channelEditor.saveAndTest')"
            :loading="testing"
            :disable="!canSave || saving"
            @click="saveAndTest"
          />
          <q-btn
            unelevated
            dense
            no-caps
            color="primary"
            icon="save"
            :label="t('channelEditor.save')"
            :loading="saving"
            :disable="!canSave"
            @click="save"
          />
        </div>
      </div>
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, toRef, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../../components/common/AppDialog.vue';
import ChannelCatalogPicker from '../../components/channels/ChannelCatalogPicker.vue';
import ChannelConfigRow from '../../components/channels/ChannelConfigRow.vue';
import ChannelRoutingFields from '../../components/channels/ChannelRoutingFields.vue';
import ChannelPlatformAvatar from '../../components/channels/ChannelPlatformAvatar.vue';
import AgentAvatarPicker from '../../components/avatar/AgentAvatarPicker.vue';
import ChannelTurnJobsPanel from './ChannelTurnJobsPanel.vue';
import { useChannelEditorForm } from './useChannelEditorForm';
import { useChannelEditorLabels } from './useChannelEditorLabels';
import { useChannelIconRefresh } from './useChannelIconRefresh';
import { isChannelRoutingValid, type ChannelPlatformField, type ChannelPlatformSection } from '../../domain/channel';
import type { ChannelTypeItem, ChannelCredential, ChannelRow } from './types';

const props = defineProps<{
  modelValue: boolean;
  catalog: ChannelTypeItem[];
  row: ChannelRow | null;
  credentials: ChannelCredential[];
  initialType?: string;
}>();

const emit = defineEmits<{
  'update:modelValue': [value: boolean];
  saved: [row: ChannelRow];
  tested: [];
}>();

const { t } = useI18n();

const {
  saving,
  testing,
  selectedType,
  showSecrets,
  iconAssetId,
  iconPickerOpen,
  configExtraText,
  metadataExtraText,
  form,
  selectedCatalog,
  platformSections,
  credentialKeys,
  configError,
  metadataError,
  canSave,
  webhookPreview,
  webhookIsLocalhost,
  iconPreviewMetadata,
  routingTargetType,
  defaultAgentId,
  defaultTeamId,
  dmScope,
  routingRules,
  routingAgents,
  routingTeams,
  routingOptionsLoading,
  selectedRoutingAgent,
  routingAgentModelChecking,
  routingAgentModelOk,
  routingAgentModelMessage,
  selectedLongTaskPreset,
  longTaskPresetOptions,
  applyLongTaskPreset,
  visibleSectionFields,
  fieldKind,
  readField,
  writeField,
  readFieldBool,
  writeFieldBool,
  fieldStatus,
  save,
  saveAndTest,
  copyWebhookPreview,
  wechatILink,
  startWechatILinkLogin,
} = useChannelEditorForm(props, toRef(props, 'modelValue'), emit);

const {
  catalogDescription,
  sectionTitle,
  sectionHint,
  fieldLabel,
  fieldHelp,
  fieldStatusLabel,
  fieldPlaceholder,
  selectOptions,
} = useChannelEditorLabels(selectedCatalog);

const { refreshingIcons, refreshPlatformIcons } = useChannelIconRefresh();

const scrollContainer = ref<HTMLElement | null>(null);
const activeSection = ref('base');
const platformPickerExpanded = ref(true);
const webhookCopied = ref(false);
let copyResetTimer: ReturnType<typeof setTimeout> | undefined;
let scrollSpySuppressUntil = 0;
let scrollSpyTimer: ReturnType<typeof setTimeout> | undefined;

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return;
    platformPickerExpanded.value = !props.row && !props.initialType;
    activeSection.value = !props.row && !props.initialType ? 'platform' : 'base';
  },
  { immediate: true },
);

const dialogSubtitle = computed(() => {
  if (!selectedCatalog.value) return '';
  const suffix = form.key.trim() || selectedCatalog.value.type;
  return `${selectedCatalog.value.label} · ${suffix}`;
});

const navItems = computed(() => {
  const items: Array<{ id: string; label: string; hint: string }> = [];
  if (!props.row) {
    items.push({
      id: 'platform',
      label: t('channelEditor.navPlatform'),
      hint: selectedCatalog.value?.label || t('channelEditor.navPlatformHint'),
    });
  }
  for (const section of platformSections.value) {
    items.push({
      id: section.id,
      label: sectionTitle(section),
      hint: sectionHint(section),
    });
  }
  items.push({
    id: 'advanced',
    label: t('channelEditor.navAdvanced'),
    hint: t('channelEditor.navAdvancedHint'),
  });
  return items;
});

const credentialsReady = computed(() => {
  const base = platformSections.value.find((s) => s.id === 'base');
  if (!base) return true;
  for (const field of base.fields) {
    if (!field.required) continue;
    if (field.bind.source === 'form') continue;
    if (field.bind.source === 'credential') {
      const status = fieldStatus(field);
      if (status === 'required') return false;
    } else if (!readField(field).trim()) {
      return false;
    }
  }
  return true;
});

const readinessChecks = computed(() => [
  {
    key: 'basic',
    label: t('channelEditor.checkBasic'),
    ok: Boolean(form.name.trim() && form.key.trim() && selectedType.value),
    tone: 'watch' as const,
  },
  {
    key: 'credentials',
    label: t('channelEditor.checkCredentials'),
    ok: credentialsReady.value,
    tone: 'watch' as const,
  },
  {
    key: 'routing',
    label: t('channelEditor.checkRouting'),
    ok: isChannelRoutingValid(routingTargetType.value, defaultAgentId.value, defaultTeamId.value),
    tone: 'watch' as const,
  },
  {
    key: 'json',
    label: t('channelEditor.checkJson'),
    ok: !configError.value && !metadataError.value,
    tone: 'alert' as const,
  },
]);

const readinessSummary = computed(() => {
  if (canSave.value) return t('channelEditor.readinessReady');
  const missing = readinessChecks.value.filter((c) => !c.ok).map((c) => c.label);
  return t('channelEditor.readinessMissing', { items: missing.join('、') || t('channelEditor.checkBasic') });
});

const longTaskPresetHelp = computed(() => ({
  description: t('channelEditor.longTaskPresetHelp'),
  example: t('channelEditor.longTaskPresetExample'),
}));

const MONO_FIELD_KEYS = new Set([
  'channel_key',
  'lark_app_id',
  'ding_client_id',
  'com_wechat_corp_id',
  'com_wechat_agent_id',
  'wechat_app_id',
  'qq_app_id',
  'qq_one_bot_http_server',
  'external_id',
  'webhook_path',
  'public_webhook_origin',
  'webhook_url_preview',
  'allowed_user_ids',
  'allowed_group_ids',
  'async_graph_id',
  'async_team_id',
  'async_cron_task_id',
]);

function isMonoField(field: ChannelPlatformField): boolean {
  return MONO_FIELD_KEYS.has(field.museKey);
}

function isFullWidthField(field: ChannelPlatformField): boolean {
  if (fieldKind(field) === 'textarea') return true;
  if (field.bind.source === 'webhook' && field.bind.key === 'preview') return true;
  if (field.museKey === 'public_webhook_origin' || field.museKey === 'qq_one_bot_http_server') return true;
  return false;
}

function fieldStatusTone(statusKey: string): 'required' | 'configured' | 'pending' | 'info' | '' {
  if (statusKey === 'required') return 'required';
  if (statusKey === 'configured') return 'configured';
  if (statusKey === 'pendingSave') return 'pending';
  if (statusKey === 'copyable') return 'info';
  return '';
}

function sectionTooltip(section: ChannelPlatformSection): string {
  const hint = sectionHint(section);
  if (section.id === 'base') {
    const parts = [catalogDescription.value, hint, t('channelEditor.credentialsNote')].filter(Boolean);
    return parts.join(' · ');
  }
  return hint;
}

function sectionDomId(id: string) {
  return `channel-section-${id}`;
}

function togglePlatformPicker() {
  platformPickerExpanded.value = !platformPickerExpanded.value;
  if (platformPickerExpanded.value) {
    scrollToSection('platform');
  }
}

function scrollToSection(id: string) {
  activeSection.value = id;
  if (id === 'platform') {
    platformPickerExpanded.value = true;
  }
  const el = document.getElementById(sectionDomId(id));
  const scroller = scrollContainer.value;
  if (!el || !scroller) return;
  scrollSpySuppressUntil = Date.now() + 700;
  clearTimeout(scrollSpyTimer);
  scrollSpyTimer = setTimeout(() => {
    scrollSpySuppressUntil = 0;
  }, 750);
  const top = el.getBoundingClientRect().top - scroller.getBoundingClientRect().top + scroller.scrollTop - 16;
  scroller.scrollTo({ top: Math.max(0, top), behavior: 'smooth' });
}

function onScroll() {
  if (Date.now() < scrollSpySuppressUntil) return;
  const scroller = scrollContainer.value;
  if (!scroller) return;
  const scrollerTop = scroller.getBoundingClientRect().top;
  const items = navItems.value;
  for (let i = items.length - 1; i >= 0; i--) {
    const item = items[i];
    if (!item) continue;
    const el = document.getElementById(sectionDomId(item.id));
    if (el && el.getBoundingClientRect().top - scrollerTop - 36 <= 0) {
      activeSection.value = item.id;
      break;
    }
  }
}

async function handleCopyWebhook() {
  await copyWebhookPreview();
  if (!webhookPreview.value) return;
  webhookCopied.value = true;
  clearTimeout(copyResetTimer);
  copyResetTimer = setTimeout(() => {
    webhookCopied.value = false;
  }, 1600);
}

function handleShortcutSave() {
  if (!canSave.value || saving.value) return;
  void save();
}

onBeforeUnmount(() => {
  clearTimeout(copyResetTimer);
  clearTimeout(scrollSpyTimer);
});
</script>

<style scoped>
.channel-wechat-ilink {
  margin-top: var(--nt-space-3);
  padding: var(--nt-space-3);
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
}

.channel-wechat-ilink__title {
  font-size: var(--nt-fs-caption);
  font-weight: 600;
  color: var(--nt-text-0);
  margin-bottom: var(--nt-space-2);
}

.channel-wechat-ilink__qrcode img {
  max-width: 200px;
  border-radius: var(--nt-radius-s);

  /* 二维码底色须高对比亮色（扫码识别率），使用最亮文字令牌作为底色 */
  background: var(--nt-text-0);
  padding: var(--nt-space-2);
}
</style>
