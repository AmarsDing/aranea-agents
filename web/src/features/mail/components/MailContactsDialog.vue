<template>
  <!-- 邮件通讯录与选人弹窗：既可在写信时一键勾选填入收件人 / 抄送 / 密送，也可独立管理个人通讯录（星标、分组、公司、备注） -->
  <AppDialog
    :model-value="modelValue"
    size="lg"
    position="standard"
    :title="t('mailPage.contactsTitle')"
    :loading="loading"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="ml-ab">
      <!-- 顶部单行筛选与新建工具栏（AGENTS.md §6 #19） -->
      <div class="ml-ab__bar">
        <label class="ml-search ml-ab__search">
          <q-icon name="search" size="18px" aria-hidden="true" />
          <span class="ml-sr">{{ t('mailPage.contactsSearch') }}</span>
          <input
            v-model="keyword"
            type="search"
            :placeholder="t('mailPage.contactsSearch')"
            @keydown.esc.stop="keyword = ''"
          />
        </label>

        <div class="ml-ab__tabs" role="tablist">
          <button
            v-for="tab in tabs"
            :key="tab.key"
            type="button"
            role="tab"
            class="ml-ab__tab"
            :class="{ 'ml-ab__tab--on': activeTab === tab.key }"
            :aria-selected="activeTab === tab.key"
            @click="activeTab = tab.key"
          >
            {{ tab.label }}
          </button>
        </div>

        <q-btn
          outline
          dense
          no-caps
          icon="cloud_sync"
          :label="t('mailPage.syncContacts')"
          :loading="syncing"
          :aria-label="t('mailPage.syncContacts')"
          @click="syncFromMailboxes"
        >
          <q-tooltip>{{ t('mailPage.syncContactsHint') }}</q-tooltip>
        </q-btn>

        <q-btn
          flat
          dense
          round
          icon="upload_file"
          :loading="importing"
          :aria-label="t('mailPage.importContacts')"
          @click="contactFileInput?.click()"
        >
          <q-tooltip>{{ t('mailPage.importContactsHint') }}</q-tooltip>
        </q-btn>
        <input
          ref="contactFileInput"
          class="ml-sr"
          type="file"
          accept=".vcf,.vcard,.csv,text/vcard,text/csv"
          @change="onImportContactsFile"
        />

        <q-btn
          unelevated
          dense
          no-caps
          color="primary"
          icon="person_add_alt"
          :label="t('mailPage.contactNew')"
          @click="startCreate()"
        />
      </div>

      <!-- 新建 / 编辑联系人内联紧凑表单（铺满可用宽，无常驻说明墙） -->
      <form v-if="editorOpen" class="ml-ab__form" @submit.prevent="saveContact">
        <div class="ml-ab__form-head">
          <b>{{ editingId ? t('mailPage.contactEdit') : t('mailPage.contactNew') }}</b>
          <q-checkbox v-model="form.starred" dense size="sm" :label="t('mailPage.contactStarred')" />
          <span class="ml-sp" />
          <q-btn
            flat
            dense
            round
            size="sm"
            icon="close"
            :aria-label="t('mailPage.close')"
            @click="editorOpen = false"
          />
        </div>
        <div class="ml-ab__grid">
          <q-input v-model="form.name" outlined dense :label="t('mailPage.contactName')" />
          <q-input v-model="form.address" outlined dense type="email" required :label="t('mailPage.contactEmail')" />
          <q-input v-model="form.company" outlined dense :label="t('mailPage.contactCompany')" />
          <q-input v-model="form.group_name" outlined dense :label="t('mailPage.contactGroup')" />
        </div>
        <div class="ml-ab__form-foot">
          <q-input v-model="form.note" outlined dense class="ml-ab__note" :label="t('mailPage.contactNote')" />
          <q-btn flat dense no-caps :label="t('mailPage.cancel')" @click="editorOpen = false" />
          <q-btn
            unelevated
            dense
            no-caps
            color="primary"
            type="submit"
            :label="t('mailPage.save')"
            :loading="saving"
            :disable="!form.address.trim()"
          />
        </div>
      </form>

      <!-- 联系人列表 -->
      <div class="ml-ab__list">
        <div v-if="!filtered.length && !loading" class="ml-empty ml-ab__empty">
          <q-icon name="contacts" size="32px" aria-hidden="true" />
          <p class="ml-hint">{{ t('mailPage.contactsEmpty') }}</p>
        </div>

        <div v-for="c in filtered" :key="c.address" class="ml-ab__row" @contextmenu.stop>
          <button
            type="button"
            class="ml-ab__star"
            :class="{ 'ml-star': c.starred }"
            :aria-label="t('mailPage.contactStarred')"
            :aria-pressed="c.starred"
            @click="toggleStar(c)"
          >
            <q-icon :name="c.starred ? 'star' : 'star_border'" size="18px" />
          </button>

          <span class="ml-av" :class="`ml-av--${avatarTone(c.address)}`" aria-hidden="true">
            {{ initial(c.name || c.address) }}
          </span>

          <div class="ml-ab__info">
            <div class="ml-ab__top">
              <b>{{ c.name || displayName(c.address) }}</b>
              <span class="ml-chip ml-addr__tag" :class="`ml-addr__tag--${c.source || 'frequent'}`">
                {{ sourceLabel(c) }}
              </span>
              <span v-if="c.group_name" class="ml-chip">{{ c.group_name }}</span>
              <span v-if="c.company" class="ml-hint">{{ c.company }}</span>
            </div>
            <div class="ml-ab__addr ml-num">
              {{ c.address }}
              <span v-if="c.note" class="ml-ab__memo">· {{ c.note }}</span>
            </div>
          </div>

          <div class="ml-ab__acts">
            <template v-if="picker">
              <button
                type="button"
                class="ml-ab__pick-btn"
                :class="{ 'ml-ab__pick-btn--on': inBucket('to', c.address) }"
                @click="toggleBucket('to', c)"
              >
                {{ t('mailPage.contactAddTo') }}
              </button>
              <button
                type="button"
                class="ml-ab__pick-btn"
                :class="{ 'ml-ab__pick-btn--on': inBucket('cc', c.address) }"
                @click="toggleBucket('cc', c)"
              >
                {{ t('mailPage.contactAddCc') }}
              </button>
              <button
                type="button"
                class="ml-ab__pick-btn"
                :class="{ 'ml-ab__pick-btn--on': inBucket('bcc', c.address) }"
                @click="toggleBucket('bcc', c)"
              >
                {{ t('mailPage.contactAddBcc') }}
              </button>
            </template>
            <template v-else>
              <q-btn flat dense no-caps size="sm" icon="edit" :label="t('mailPage.compose')" @click="composeTo(c)" />
            </template>

            <q-btn
              flat
              dense
              round
              size="sm"
              :icon="c.source === 'saved' ? 'edit_note' : 'person_add_alt'"
              :aria-label="c.source === 'saved' ? t('mailPage.contactEdit') : t('mailPage.saveToContacts')"
              @click="startEdit(c)"
            >
              <q-tooltip>{{
                c.source === 'saved' ? t('mailPage.contactEdit') : t('mailPage.saveToContacts')
              }}</q-tooltip>
            </q-btn>
            <q-btn
              v-if="c.id"
              flat
              dense
              round
              size="sm"
              icon="delete_outline"
              color="negative"
              :aria-label="t('mailPage.delete')"
              @click="removeContact(c)"
            >
              <q-tooltip>{{ t('mailPage.delete') }}</q-tooltip>
            </q-btn>
          </div>
        </div>
      </div>
    </div>

    <template #actions>
      <template v-if="picker">
        <span class="ml-hint ml-num">
          {{ t('mailPage.to') }} {{ buckets.to.size }} · {{ t('mailPage.cc') }} {{ buckets.cc.size }} ·
          {{ t('mailPage.bcc') }} {{ buckets.bcc.size }}
        </span>
        <span class="ml-sp" />
        <q-btn flat no-caps :label="t('mailPage.cancel')" @click="emit('update:modelValue', false)" />
        <q-btn unelevated no-caps color="primary" :label="t('mailPage.contactApply')" @click="applySelection" />
      </template>
      <template v-else>
        <q-btn flat no-caps :label="t('mailPage.close')" @click="emit('update:modelValue', false)" />
      </template>
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useQuasar } from 'quasar';
import AppDialog from '../../../components/common/AppDialog.vue';
import { confirm } from '../../../composables/useAppConfirm';
import {
  deleteMailContact,
  importMailContactsFile,
  listMailContacts,
  syncMailContacts,
  upsertMailContact,
  type MailContactRow,
} from '../../office/api';
import { avatarTone, displayName, formatAddr, initial, parseRecipientChips } from '../model';
import type { RecipientFieldKey } from './MailAddressInput.vue';

const props = withDefaults(
  defineProps<{
    modelValue: boolean;
    picker?: boolean;
    defaultBucket?: RecipientFieldKey;
    to?: string;
    cc?: string;
    bcc?: string;
    seedContact?: { name: string; address: string } | null;
  }>(),
  {
    picker: false,
    defaultBucket: 'to',
    to: '',
    cc: '',
    bcc: '',
    seedContact: null,
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: boolean];
  apply: [payload: { to: string; cc: string; bcc: string }];
  compose: [formattedAddr: string];
  changed: [];
}>();

const { t } = useI18n();
const $q = useQuasar();

type TabKey = 'all' | 'starred' | 'saved' | 'workspace' | 'frequent';

const loading = ref(false);
const saving = ref(false);
const syncing = ref(false);
const importing = ref(false);
const contactFileInput = ref<HTMLInputElement | null>(null);
const keyword = ref('');
const activeTab = ref<TabKey>('all');
const items = ref<MailContactRow[]>([]);

const editorOpen = ref(false);
const editingId = ref('');
const form = reactive({
  name: '',
  address: '',
  company: '',
  group_name: '',
  note: '',
  starred: false,
});

// 选人模式下的暂存桶：小写邮箱 → 格式化地址串
const buckets = reactive<Record<RecipientFieldKey, Map<string, string>>>({
  to: new Map(),
  cc: new Map(),
  bcc: new Map(),
});

const tabs = computed<Array<{ key: TabKey; label: string }>>(() => [
  { key: 'all', label: t('mailPage.contactsTabAll') },
  { key: 'starred', label: t('mailPage.contactsTabStarred') },
  { key: 'saved', label: t('mailPage.contactsTabSaved') },
  { key: 'workspace', label: t('mailPage.contactsTabWorkspace') },
  { key: 'frequent', label: t('mailPage.contactsTabFrequent') },
]);

const filtered = computed(() => {
  const q = keyword.value.trim().toLowerCase();
  return items.value.filter((c) => {
    if (activeTab.value === 'starred' && !c.starred) return false;
    if (activeTab.value === 'saved' && c.source !== 'saved') return false;
    if (activeTab.value === 'workspace' && c.source !== 'workspace') return false;
    if (activeTab.value === 'frequent' && c.source !== 'frequent') return false;
    if (!q) return true;
    return (
      c.address.toLowerCase().includes(q) ||
      c.name.toLowerCase().includes(q) ||
      c.company.toLowerCase().includes(q) ||
      c.group_name.toLowerCase().includes(q) ||
      c.note.toLowerCase().includes(q)
    );
  });
});

function sourceLabel(c: MailContactRow): string {
  if (c.source === 'saved') return t('mailPage.contactSourceSaved');
  if (c.source === 'workspace') return t('mailPage.contactSourceWorkspace');
  if (c.source === 'account') return t('mailPage.contactSourceAccount');
  return t('mailPage.contactSourceFrequent', { n: Math.max(1, c.count) });
}

function hydrateBuckets() {
  const fill = (key: RecipientFieldKey, raw: string) => {
    buckets[key].clear();
    for (const chip of parseRecipientChips(raw)) {
      const k = (chip.address || chip.raw).toLowerCase();
      buckets[key].set(k, chip.raw);
    }
  };
  fill('to', props.to);
  fill('cc', props.cc);
  fill('bcc', props.bcc);
}

async function load() {
  loading.value = true;
  try {
    items.value = await listMailContacts({ include_suggested: true });
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  } finally {
    loading.value = false;
  }
}

watch(
  () => props.modelValue,
  async (open) => {
    if (!open) return;
    keyword.value = '';
    activeTab.value = 'all';
    editorOpen.value = false;
    hydrateBuckets();
    await load();
    if (props.seedContact?.address) {
      const existing = items.value.find((x) => x.address.toLowerCase() === props.seedContact!.address.toLowerCase());
      if (existing) startEdit(existing);
      else startCreate(props.seedContact);
    }
  },
);

function inBucket(field: RecipientFieldKey, address: string): boolean {
  return buckets[field].has(address.toLowerCase());
}

function toggleBucket(field: RecipientFieldKey, c: MailContactRow) {
  const key = c.address.toLowerCase();
  if (buckets[field].has(key)) {
    buckets[field].delete(key);
  } else {
    // 同一邮箱在 To / Cc / Bcc 间互斥，避免重复投递
    (['to', 'cc', 'bcc'] as RecipientFieldKey[]).forEach((f) => buckets[f].delete(key));
    buckets[field].set(key, formatAddr(c.name, c.address));
  }
}

function applySelection() {
  emit('apply', {
    to: [...buckets.to.values()].join(', '),
    cc: [...buckets.cc.values()].join(', '),
    bcc: [...buckets.bcc.values()].join(', '),
  });
  emit('update:modelValue', false);
}

function composeTo(c: MailContactRow) {
  emit('compose', formatAddr(c.name, c.address));
  emit('update:modelValue', false);
}

function startCreate(seed?: { name: string; address: string }) {
  editingId.value = '';
  form.name = seed?.name ?? '';
  form.address = seed?.address ?? '';
  form.company = '';
  form.group_name = '';
  form.note = '';
  form.starred = false;
  editorOpen.value = true;
}

function startEdit(c: MailContactRow) {
  editingId.value = c.id;
  form.name = c.name;
  form.address = c.address;
  form.company = c.company;
  form.group_name = c.group_name;
  form.note = c.note;
  form.starred = c.starred;
  editorOpen.value = true;
}

async function saveContact() {
  if (!form.address.trim()) return;
  saving.value = true;
  try {
    await upsertMailContact({
      id: editingId.value,
      name: form.name.trim(),
      address: form.address.trim(),
      company: form.company.trim(),
      group_name: form.group_name.trim(),
      note: form.note.trim(),
      starred: form.starred,
    });
    $q.notify({ type: 'positive', message: t('mailPage.contactSaved') });
    editorOpen.value = false;
    emit('changed');
    await load();
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  } finally {
    saving.value = false;
  }
}

async function toggleStar(c: MailContactRow) {
  try {
    await upsertMailContact({
      id: c.id,
      name: c.name,
      address: c.address,
      company: c.company,
      group_name: c.group_name,
      note: c.note,
      starred: !c.starred,
    });
    emit('changed');
    await load();
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  }
}

async function syncFromMailboxes() {
  if (syncing.value) return;
  syncing.value = true;
  try {
    const r = await syncMailContacts();
    $q.notify({
      type: r.imported_count > 0 ? 'positive' : 'info',
      message:
        r.imported_count > 0
          ? t('mailPage.syncContactsDone', {
              n: r.imported_count,
              dav: r.carddav_count,
              sent: r.imap_sent_count,
            })
          : t('mailPage.syncContactsNone'),
    });
    emit('changed');
    await load();
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  } finally {
    syncing.value = false;
  }
}

async function onImportContactsFile(ev: Event) {
  const input = ev.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = '';
  if (!file || importing.value) return;
  importing.value = true;
  try {
    const n = await importMailContactsFile(file);
    $q.notify({
      type: n > 0 ? 'positive' : 'info',
      message: n > 0 ? t('mailPage.importContactsDone', { n }) : t('mailPage.syncContactsNone'),
    });
    emit('changed');
    await load();
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  } finally {
    importing.value = false;
  }
}

async function removeContact(c: MailContactRow) {
  if (!c.id) return;
  const ok = await confirm({
    title: t('mailPage.contactsTitle'),
    message: t('mailPage.contactDeleteConfirm', { name: c.name || c.address }),
    tone: 'danger',
    confirmLabel: t('mailPage.delete'),
  });
  if (!ok) return;
  try {
    await deleteMailContact(c.id);
    $q.notify({ message: t('mailPage.contactDeleted') });
    emit('changed');
    await load();
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  }
}
</script>
