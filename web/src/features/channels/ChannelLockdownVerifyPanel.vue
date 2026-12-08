<template>
  <section
    class="lockdown-panel"
    :class="{ 'lockdown-panel--embedded': embedded }"
    :aria-label="t('cap.extensionsHub.lockdownPanelTitle')"
  >
    <button
      v-if="!embedded"
      type="button"
      class="lockdown-panel__head"
      :aria-expanded="expanded"
      @click="expanded = !expanded"
    >
      <span class="lockdown-panel__icon" aria-hidden="true">
        <q-icon name="shield" size="18px" />
      </span>
      <div class="lockdown-panel__head-text">
        <h2 class="lockdown-panel__title">{{ t('cap.extensionsHub.lockdownPanelTitle') }}</h2>
        <p class="lockdown-panel__subtitle">{{ t('cap.extensionsHub.lockdownTitle') }}</p>
      </div>
      <q-icon :name="expanded ? 'expand_less' : 'expand_more'" size="20px" class="lockdown-panel__chevron" />
    </button>

    <div v-if="embedded || expanded" class="lockdown-panel__body">
      <div class="lockdown-panel__form">
        <q-select
          v-model="form.agent"
          dense
          outlined
          :options="agentOptions"
          :label="t('cap.extensionsHub.lockdownAgent')"
        />
        <q-select
          v-model="form.platform"
          dense
          outlined
          :options="platformOptions"
          :label="t('cap.extensionsHub.lockdownPlatform')"
        />
        <q-input
          v-model="form.sample_text"
          dense
          outlined
          type="textarea"
          rows="2"
          class="lockdown-panel__full"
          :label="t('cap.extensionsHub.lockdownSample')"
        />
      </div>

      <div class="lockdown-panel__actions">
        <q-btn
          unelevated
          no-caps
          color="primary"
          icon="verified_user"
          :loading="verifying"
          :disable="verifying"
          :label="t('cap.extensionsHub.verifyLockdownBtn')"
          @click="onVerify"
        />
      </div>

      <p v-if="errorMsg" class="lockdown-panel__error" role="alert">{{ errorMsg }}</p>

      <div v-if="result" class="lockdown-panel__result">
        <div class="lockdown-panel__result-head">
          <span
            class="lockdown-panel__badge"
            :class="result.redacted ? 'lockdown-panel__badge--warn' : 'lockdown-panel__badge--ok'"
          >
            {{ result.redacted ? t('cap.extensionsHub.lockdownRedacted') : t('cap.extensionsHub.lockdownClean') }}
          </span>
          <div class="lockdown-panel__caps">
            <span class="lockdown-panel__cap">
              {{ t('cap.extensionsHub.lockdownSupported') }}:
              {{ result.capabilities.supported ? t('cap.common.enabled') : t('cap.common.disabled') }}
            </span>
            <span class="lockdown-panel__cap">
              {{ t('cap.extensionsHub.lockdownImages') }}:
              {{ result.capabilities.images ? t('cap.common.enabled') : t('cap.common.disabled') }}
            </span>
          </div>
        </div>
        <div class="lockdown-panel__output-label">{{ t('cap.extensionsHub.lockdownSanitizedOutput') }}</div>
        <div class="lockdown-panel__output lockdown-panel__mono">{{ result.sanitized_output }}</div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { verifyChannelLockdown, type LockdownVerifyResponse } from '../extensions/api';

withDefaults(defineProps<{ embedded?: boolean }>(), { embedded: false });

const { t } = useI18n();

const expanded = ref(false);
const verifying = ref(false);
const errorMsg = ref('');
const result = ref<LockdownVerifyResponse | null>(null);

const agentOptions = ['claude', 'codex', 'pi', 'cursor'] as const;
const platformOptions = ['feishu', 'dingtalk', 'wecom', 'slack'] as const;

const form = reactive({
  agent: 'claude',
  platform: 'feishu',
  sample_text: '<at user_id="all"> key sk-proj-ExampleSecretValue1234567890',
});

async function onVerify() {
  if (verifying.value) return;
  verifying.value = true;
  errorMsg.value = '';
  try {
    result.value = await verifyChannelLockdown({ ...form });
  } catch (err) {
    errorMsg.value = `${t('cap.extensionsHub.actionFailed')}: ${err instanceof Error ? err.message : String(err)}`;
  } finally {
    verifying.value = false;
  }
}
</script>

<style scoped>
.lockdown-panel {
  margin-top: var(--nt-space-4);
  border-radius: var(--nt-radius-l);
  background: var(--nt-bg-1);
  border: 1px solid var(--nt-border-1);
}

.lockdown-panel--embedded {
  margin-top: 0;
  border: 0;
  background: transparent;
}

.lockdown-panel__head {
  display: flex;
  align-items: center;
  gap: var(--nt-space-3);
  width: 100%;
  padding: var(--nt-space-3) var(--nt-space-4);
  background: transparent;
  border: 0;
  border-radius: var(--nt-radius-l);
  color: var(--nt-text-1);
  text-align: left;
  cursor: pointer;
}

.lockdown-panel__head:hover {
  background: var(--nt-tile-hover);
}

.lockdown-panel__head:focus-visible {
  outline: var(--focus-ring);
  outline-offset: 2px;
}

.lockdown-panel__icon {
  display: inline-flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border-radius: var(--nt-radius-m);
  background: var(--nt-accent-soft);
  color: var(--nt-accent);
}

.lockdown-panel__head-text {
  flex: 1;
  min-width: 0;
}

.lockdown-panel__title {
  margin: 0;
  font-size: var(--nt-fs-panel);
  font-weight: 600;
  color: var(--nt-text-0);
}

.lockdown-panel__subtitle {
  margin: var(--nt-space-1) 0 0;
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
}

.lockdown-panel__chevron {
  flex: none;
  color: var(--nt-text-2);
}

.lockdown-panel__body {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-3);
  padding: var(--nt-space-3) var(--nt-space-4) var(--nt-space-4);
  border-top: 1px solid var(--nt-border-1);
}

.lockdown-panel--embedded .lockdown-panel__body {
  padding: 0;
  border-top: 0;
}

.lockdown-panel__form {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--nt-space-2);
}

.lockdown-panel__full {
  grid-column: 1 / -1;
}

.lockdown-panel__actions {
  display: flex;
  gap: var(--nt-space-2);
}

.lockdown-panel__error {
  margin: 0;
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  border: 1px solid color-mix(in srgb, var(--nt-danger) 45%, transparent);
  color: var(--nt-danger);
  font-size: var(--nt-fs-caption);
}

.lockdown-panel__result {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  padding: var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-1);
}

.lockdown-panel__result-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
}

.lockdown-panel__badge {
  padding: var(--nt-space-1) var(--nt-space-2);
  border-radius: var(--nt-radius-pill);
  font-size: var(--nt-fs-micro);
  font-weight: 600;
}

.lockdown-panel__badge--warn {
  background: color-mix(in srgb, var(--nt-warn) 16%, transparent);
  border: 1px solid color-mix(in srgb, var(--nt-warn) 45%, transparent);
  color: var(--nt-warn);
}

.lockdown-panel__badge--ok {
  background: color-mix(in srgb, var(--nt-success) 16%, transparent);
  border: 1px solid color-mix(in srgb, var(--nt-success) 45%, transparent);
  color: var(--nt-success);
}

.lockdown-panel__caps {
  display: flex;
  flex-wrap: wrap;
  gap: var(--nt-space-2);
}

.lockdown-panel__cap {
  font-size: var(--nt-fs-micro);
  color: var(--nt-text-2);
}

.lockdown-panel__output-label {
  font-size: var(--nt-fs-micro);
  color: var(--nt-text-3);
}

.lockdown-panel__output {
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-s);
  background: var(--nt-data-inset);
  border: 1px solid var(--nt-border-1);
  color: var(--nt-text-0);
  font-size: var(--nt-fs-caption);
  max-height: 240px;
  overflow-y: auto;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}

.lockdown-panel__mono {
  font-family: var(--nt-font-mono);
  font-variant-numeric: tabular-nums;
}

@media (width <= 640px) {
  .lockdown-panel__form {
    grid-template-columns: 1fr;
  }
}
</style>
