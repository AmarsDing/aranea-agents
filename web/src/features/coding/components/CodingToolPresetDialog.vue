<template>
  <AppDialog
    v-model="open"
    size="xl"
    :persistent="saving"
    :title="t('cap.coding.tool.preset.title')"
    :subtitle="t('cap.coding.tool.preset.subtitle')"
    inline-subtitle
  >
    <div class="preset-mgr">
      <!-- 左栏：当前预设清单（内置 + 自定义/覆写） -->
      <aside class="preset-mgr__side">
        <header class="preset-mgr__head">
          <span class="preset-mgr__title">{{ t('cap.coding.tool.preset.listTitle') }}</span>
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            color="primary"
            icon="add"
            :label="t('cap.coding.tool.preset.newBtn')"
            @click="resetForm()"
          />
        </header>

        <ul class="preset-mgr__list" role="list">
          <li v-for="item in records" :key="item.id">
            <button
              type="button"
              class="preset-mgr__row"
              :class="{ 'is-active': form.id === item.id }"
              @click="pickRecord(item)"
            >
              <img
                v-if="toolIcon(item.id, item.icon_url)"
                :src="toolIcon(item.id, item.icon_url)"
                alt=""
                class="preset-mgr__logo"
              />
              <span v-else class="preset-mgr__logo preset-mgr__logo--letter" aria-hidden="true">
                {{ (item.label || item.id).slice(0, 1).toUpperCase() }}
              </span>
              <span class="preset-mgr__name">{{ item.label || item.id }}</span>
              <span v-if="!item.builtin" class="preset-mgr__tag preset-mgr__tag--custom">
                {{ t('cap.coding.tool.preset.customTag') }}
              </span>
              <span v-else-if="item.overridden" class="preset-mgr__tag preset-mgr__tag--over">
                {{ t('cap.coding.tool.preset.overriddenTag') }}
              </span>
              <span v-else class="preset-mgr__tag">
                {{ t('cap.coding.tool.preset.builtinTag') }}
              </span>
            </button>
          </li>
        </ul>
      </aside>

      <!-- 右栏：预设参数可视化配置表单 -->
      <section class="preset-mgr__main">
        <header class="preset-mgr__head">
          <span class="preset-mgr__title">{{ t('cap.coding.tool.preset.formTitle') }}</span>
          <div class="preset-mgr__tpls">
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              icon="bolt"
              :label="t('cap.coding.tool.preset.tplAntigravity')"
              @click="applyTemplate('antigravity')"
            />
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              icon="bolt"
              :label="t('cap.coding.tool.preset.tplDeepseek')"
              @click="applyTemplate('deepseek')"
            />
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              icon="terminal"
              :label="t('cap.coding.tool.preset.tplGenericAcp')"
              @click="applyTemplate('generic')"
            />
          </div>
        </header>

        <p v-if="errorMsg" class="preset-mgr__err" role="alert">{{ errorMsg }}</p>

        <q-form class="app-form-field-grid app-form-field-grid--2col" @submit.prevent="submit(false)">
          <q-input v-model="form.id" dense outlined :label="t('cap.coding.tool.preset.id')">
            <template #append>
              <q-icon name="error_outline" size="16px" class="preset-mgr__hint">
                <q-tooltip>{{ t('cap.coding.tool.preset.idTip') }}</q-tooltip>
              </q-icon>
            </template>
          </q-input>

          <q-input v-model="form.label" dense outlined :label="t('cap.coding.tool.preset.label')" />

          <q-input v-model="form.command" dense outlined :label="t('cap.coding.tool.preset.command')">
            <template #append>
              <q-icon name="error_outline" size="16px" class="preset-mgr__hint">
                <q-tooltip>{{ t('cap.coding.tool.preset.commandTip') }}</q-tooltip>
              </q-icon>
            </template>
          </q-input>

          <q-input v-model="form.install" dense outlined :label="t('cap.coding.tool.preset.install')">
            <template #append>
              <q-icon name="error_outline" size="16px" class="preset-mgr__hint">
                <q-tooltip>{{ t('cap.coding.tool.preset.installTip') }}</q-tooltip>
              </q-icon>
            </template>
          </q-input>

          <q-input v-model="form.acpArgsText" dense outlined :label="t('cap.coding.tool.preset.acpArgs')">
            <template #append>
              <q-icon name="error_outline" size="16px" class="preset-mgr__hint">
                <q-tooltip>{{ t('cap.coding.tool.preset.acpArgsTip') }}</q-tooltip>
              </q-icon>
            </template>
          </q-input>

          <q-input v-model="form.launchArgsText" dense outlined :label="t('cap.coding.tool.preset.launchArgs')">
            <template #append>
              <q-icon name="error_outline" size="16px" class="preset-mgr__hint">
                <q-tooltip>{{ t('cap.coding.tool.preset.launchArgsTip') }}</q-tooltip>
              </q-icon>
            </template>
          </q-input>

          <q-input v-model="form.testArgsText" dense outlined :label="t('cap.coding.tool.preset.testArgs')">
            <template #append>
              <q-icon name="error_outline" size="16px" class="preset-mgr__hint">
                <q-tooltip>{{ t('cap.coding.tool.preset.testArgsTip') }}</q-tooltip>
              </q-icon>
            </template>
          </q-input>

          <q-input v-model="form.fullAccessFlag" dense outlined :label="t('cap.coding.tool.preset.fullAccessFlag')" />
          <q-input v-model="form.autoEditFlag" dense outlined :label="t('cap.coding.tool.preset.autoEditFlag')" />
          <q-input v-model="form.modelFlag" dense outlined :label="t('cap.coding.tool.preset.modelFlag')" />
          <q-input v-model="form.modelsArgsText" dense outlined :label="t('cap.coding.tool.preset.modelsArgs')" />
          <q-input v-model="form.effortArgsText" dense outlined :label="t('cap.coding.tool.preset.effortArgs')" />
          <q-input v-model="form.effortsText" dense outlined :label="t('cap.coding.tool.preset.efforts')" />
          <q-input v-model="form.keyEnv" dense outlined :label="t('cap.coding.tool.preset.keyEnv')" />
          <q-input v-model="form.iconUrl" dense outlined :label="t('cap.coding.tool.preset.iconUrl')" />
          <q-input v-model="form.loginHint" dense outlined :label="t('cap.coding.tool.preset.loginHint')" />
        </q-form>
      </section>
    </div>

    <template #actions>
      <q-btn
        v-if="selectedRecord && (selectedRecord.overridden || !selectedRecord.builtin)"
        flat
        rounded
        no-caps
        color="negative"
        :disable="saving"
        :label="
          selectedRecord.builtin
            ? t('cap.coding.tool.preset.resetBuiltin')
            : t('cap.coding.tool.preset.deleteCustom')
        "
        @click="removeSelected"
      />
      <q-space />
      <q-btn flat rounded no-caps :disable="saving" :label="t('cap.coding.form.cancel')" @click="open = false" />
      <q-btn
        outline
        rounded
        no-caps
        color="primary"
        :loading="saving && !registerAfterSave"
        :disable="!canSubmit"
        :label="t('cap.coding.tool.preset.saveOnly')"
        @click="submit(false)"
      />
      <q-btn
        unelevated
        rounded
        no-caps
        color="primary"
        :loading="saving && registerAfterSave"
        :disable="!canSubmit"
        :label="t('cap.coding.tool.preset.saveAndRegister')"
        @click="submit(true)"
      />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import AppDialog from '../../../components/common/AppDialog.vue';
import {
  addToCodingTools,
  deletePresetConfig,
  errText,
  listAgents,
  listPresetConfigs,
  toolIcon,
  upsertPresetConfig,
  type PresetConfigRecord,
} from '../../fleet/api';
import { probeCodingAgent } from '../api';

const open = defineModel<boolean>({ default: false });
const emit = defineEmits<{ changed: [] }>();
const { t } = useI18n();
const $q = useQuasar();

const records = ref<PresetConfigRecord[]>([]);
const saving = ref(false);
const registerAfterSave = ref(false);
const errorMsg = ref('');

const form = reactive({
  id: '',
  label: '',
  command: '',
  install: '',
  acpArgsText: '',
  launchArgsText: '',
  testArgsText: '',
  fullAccessFlag: '',
  autoEditFlag: '',
  modelFlag: '',
  modelsArgsText: '',
  effortArgsText: '',
  effortsText: '',
  keyEnv: '',
  iconUrl: '',
  loginHint: '',
});

const splitWords = (v: string): string[] =>
  v
    .trim()
    .split(/\s+/)
    .filter(Boolean);

const canSubmit = computed(() => Boolean(form.id.trim() && form.command.trim()));
const selectedRecord = computed(() => records.value.find((r) => r.id === form.id.trim()) ?? null);

function resetForm() {
  errorMsg.value = '';
  form.id = '';
  form.label = '';
  form.command = '';
  form.install = '';
  form.acpArgsText = '';
  form.launchArgsText = '';
  form.testArgsText = '-p {prompt}';
  form.fullAccessFlag = '';
  form.autoEditFlag = '';
  form.modelFlag = '--model';
  form.modelsArgsText = '';
  form.effortArgsText = '';
  form.effortsText = '';
  form.keyEnv = '';
  form.iconUrl = '';
  form.loginHint = '';
}

function pickRecord(rec: PresetConfigRecord) {
  errorMsg.value = '';
  form.id = rec.id;
  form.label = rec.label || rec.id;
  form.command = rec.command;
  form.install = rec.install || '';
  form.acpArgsText = (rec.acp_args ?? []).join(' ');
  form.launchArgsText = (rec.launch_args ?? []).join(' ');
  form.testArgsText = (rec.test_args ?? []).join(' ');
  form.fullAccessFlag = rec.full_access_flag || '';
  form.autoEditFlag = rec.auto_edit_flag || '';
  form.modelFlag = rec.model_flag || '';
  form.modelsArgsText = (rec.models_args ?? []).join(' ');
  form.effortArgsText = (rec.effort_args ?? []).join(' ');
  form.effortsText = (rec.efforts ?? []).join(' ');
  form.keyEnv = rec.key_env || '';
  form.iconUrl = rec.icon_url || '';
  form.loginHint = rec.login_hint || '';
}

function applyTemplate(kind: 'antigravity' | 'deepseek' | 'generic') {
  errorMsg.value = '';
  if (kind === 'antigravity') {
    form.id = 'antigravity';
    form.label = 'Antigravity';
    form.command = 'agy';
    form.install = 'cmd:agy update';
    form.acpArgsText = 'acp';
    form.launchArgsText = '';
    form.testArgsText = '-p {prompt}';
    form.fullAccessFlag = '--dangerously-skip-permissions';
    form.autoEditFlag = '--mode accept-edits';
    form.modelFlag = '--model';
    form.modelsArgsText = 'models';
    form.effortArgsText = '--effort {effort}';
    form.effortsText = 'low medium high max';
    form.keyEnv = '';
    form.iconUrl = '';
    form.loginHint = t('cap.coding.tool.preset.tplAntigravityHint');
    return;
  }
  if (kind === 'deepseek') {
    form.id = 'deepseek';
    form.label = 'DeepSeek Harness';
    form.command = 'dsh';
    form.install = 'npm:@deepseek-ai/dsh';
    form.acpArgsText = '--profile acp';
    form.launchArgsText = 'web';
    form.testArgsText = '--profile headless {prompt}';
    form.fullAccessFlag = '--approval-policy never';
    form.autoEditFlag = '--permission-mode workspace-write';
    form.modelFlag = '';
    form.modelsArgsText = '';
    form.effortArgsText = '';
    form.effortsText = '';
    form.keyEnv = 'DEEPSEEK_API_KEY';
    form.iconUrl = '';
    form.loginHint = t('cap.coding.tool.preset.tplDeepseekHint');
    return;
  }
  form.id = 'my_acp_cli';
  form.label = 'My ACP CLI';
  form.command = 'my-cli';
  form.install = 'npm:my-cli-pkg';
  form.acpArgsText = 'acp';
  form.launchArgsText = '';
  form.testArgsText = '-p {prompt}';
  form.fullAccessFlag = '--yolo';
  form.autoEditFlag = '';
  form.modelFlag = '--model';
  form.modelsArgsText = 'models';
  form.effortArgsText = '--effort {effort}';
  form.effortsText = 'low medium high';
  form.keyEnv = '';
  form.iconUrl = '';
  form.loginHint = '';
}

async function load() {
  try {
    const res = await listPresetConfigs();
    records.value = res.items;
    if (!form.id && res.items[0]) {
      pickRecord(res.items.find((r) => r.id === 'antigravity') ?? res.items[0]);
    }
    errorMsg.value = '';
  } catch (e) {
    errorMsg.value = errText(e);
  }
}

watch(open, (v) => {
  if (v) void load();
});

async function submit(andRegister: boolean) {
  if (!canSubmit.value || saving.value) return;
  saving.value = true;
  registerAfterSave.value = andRegister;
  errorMsg.value = '';
  try {
    const saved = await upsertPresetConfig({
      id: form.id.trim().toLowerCase(),
      label: form.label.trim() || form.id.trim(),
      command: form.command.trim(),
      install: form.install.trim(),
      acp_args: splitWords(form.acpArgsText),
      launch_args: splitWords(form.launchArgsText),
      test_args: splitWords(form.testArgsText),
      full_access_flag: form.fullAccessFlag.trim(),
      auto_edit_flag: form.autoEditFlag.trim(),
      model_flag: form.modelFlag.trim(),
      models_args: splitWords(form.modelsArgsText),
      effort_args: splitWords(form.effortArgsText),
      efforts: splitWords(form.effortsText),
      key_env: form.keyEnv.trim(),
      icon_url: form.iconUrl.trim(),
      login_hint: form.loginHint.trim(),
    });
    await load();
    pickRecord(saved);

    if (andRegister) {
      const all = await listAgents();
      const target = all.items.find((x) => x.id === saved.id);
      if (target) {
        await addToCodingTools(target);
        await probeCodingAgent(`cli_${target.id}`).catch(() => undefined);
      }
      $q.notify({
        type: 'positive',
        message: t('cap.coding.tool.preset.savedAndRegistered', { name: saved.label || saved.id }),
      });
    } else {
      $q.notify({
        type: 'positive',
        message: t('cap.coding.tool.preset.saved', { name: saved.label || saved.id }),
      });
    }
    emit('changed');
  } catch (e) {
    errorMsg.value = errText(e);
  } finally {
    saving.value = false;
  }
}

async function removeSelected() {
  const cur = selectedRecord.value;
  if (!cur || saving.value) return;
  saving.value = true;
  errorMsg.value = '';
  try {
    await deletePresetConfig(cur.id);
    $q.notify({ type: 'positive', message: t('cap.coding.tool.preset.deleted', { id: cur.id }) });
    await load();
    const after = records.value.find((r) => r.id === cur.id) ?? records.value[0];
    if (after) pickRecord(after);
    else resetForm();
    emit('changed');
  } catch (e) {
    errorMsg.value = errText(e);
  } finally {
    saving.value = false;
  }
}
</script>

<style scoped lang="sass">
.preset-mgr
  display: grid
  grid-template-columns: 240px minmax(0, 1fr)
  gap: var(--nt-space-4)
  min-height: 420px

.preset-mgr__side
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding-right: var(--nt-space-3)
  border-right: 1px solid var(--nt-border-0)

.preset-mgr__main
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  min-width: 0

.preset-mgr__head
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  min-height: 34px
  padding-bottom: var(--nt-space-2)
  border-bottom: 1px solid var(--nt-border-0)

.preset-mgr__title
  color: var(--nt-text-0)
  font-size: var(--nt-fs-panel)
  font-weight: 600
  line-height: 1.35

.preset-mgr__tpls
  display: flex
  flex-wrap: nowrap
  align-items: center
  gap: var(--nt-space-1)

.preset-mgr__list
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
  max-height: 440px
  margin: 0
  padding: 0
  list-style: none
  overflow-y: auto

.preset-mgr__row
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  width: 100%
  padding: var(--nt-space-2)
  border: 1px solid transparent
  border-radius: var(--nt-radius-s)
  background: transparent
  color: var(--nt-text-1)
  text-align: left
  cursor: pointer
  &:hover
    background: var(--nt-tile-hover, var(--nt-bg-2))
  &.is-active
    border-color: var(--nt-accent-border)
    background: var(--nt-accent-soft)

.preset-mgr__logo
  flex: none
  width: 20px
  height: 20px
  border-radius: var(--nt-radius-s)
  object-fit: cover

.preset-mgr__logo--letter
  display: inline-flex
  align-items: center
  justify-content: center
  background: var(--nt-accent-soft)
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)
  font-weight: 600

.preset-mgr__name
  flex: 1
  min-width: 0
  overflow: hidden
  font-size: var(--nt-fs-caption)
  font-weight: 600
  text-overflow: ellipsis
  white-space: nowrap

.preset-mgr__tag
  flex: none
  padding: 1px var(--nt-space-1)
  border-radius: var(--nt-radius-s)
  background: var(--nt-bg-2)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

.preset-mgr__tag--custom
  background: var(--nt-accent-soft)
  color: var(--nt-accent)

.preset-mgr__tag--over
  color: var(--nt-warn)

.preset-mgr__err
  margin: 0
  color: var(--nt-danger)
  font-size: var(--nt-fs-caption)

.preset-mgr__hint
  color: var(--nt-text-3)
  cursor: help
</style>
