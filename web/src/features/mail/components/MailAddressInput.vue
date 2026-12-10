<template>
  <!-- 胶囊化收件人输入：支持点击即联想（星标通讯录 / 团队成员 / 往来常用）、回车/逗号/粘贴自动拆成收件人胶囊、
       地址语法实时校验标红、双击编辑、右键移至收件/抄送/密送或存入通讯录、右侧一键调起通讯录选人 -->
  <div class="ml-addr" :class="{ 'ml-addr--focused': focused }" @click="focusInput">
    <div class="ml-addr__chips">
      <span
        v-for="(chip, idx) in chips"
        :key="`${chip.address || chip.raw}-${idx}`"
        class="ml-rcpt"
        :class="{ 'ml-rcpt--bad': !chip.valid }"
        :role="chip.valid ? undefined : 'alert'"
        :title="
          chip.valid
            ? chip.name
              ? `${chip.name} <${chip.address}>`
              : chip.address
            : t('mailPage.badRecipient', { addr: chip.raw })
        "
        @dblclick.stop="editChip(idx)"
        @contextmenu.stop
      >
        <span v-if="chip.valid" class="ml-rcpt__av" :class="`ml-av--${avatarTone(chip.address)}`" aria-hidden="true">
          {{ initial(chip.name || chip.address) }}
        </span>
        <q-icon v-else name="error_outline" size="14px" class="ml-rcpt__err" aria-hidden="true" />
        <span class="ml-rcpt__label" :class="{ 'ml-num': !chip.name }">
          {{ chip.name || chip.address || chip.raw }}
        </span>
        <button
          type="button"
          class="ml-rcpt__rm"
          :aria-label="t('mailPage.removeFile', { name: chip.name || chip.address || chip.raw })"
          @click.stop="removeChip(idx)"
        >
          <q-icon name="close" size="12px" aria-hidden="true" />
        </button>

        <q-menu touch-position context-menu>
          <q-list dense class="ml-ctx">
            <q-item v-close-popup clickable @click="editChip(idx)">
              <q-item-section avatar><q-icon name="edit" size="16px" /></q-item-section>
              <q-item-section>{{ t('mailPage.editRecipient') }}</q-item-section>
            </q-item>
            <q-item v-if="chip.address" v-close-popup clickable @click="copyAddr(chip.address)">
              <q-item-section avatar><q-icon name="content_copy" size="16px" /></q-item-section>
              <q-item-section>{{ t('mailPage.copySender') }}</q-item-section>
            </q-item>
            <q-item
              v-if="chip.valid"
              v-close-popup
              clickable
              @click="emit('save-contact', { name: chip.name, address: chip.address })"
            >
              <q-item-section avatar><q-icon name="person_add_alt" size="16px" /></q-item-section>
              <q-item-section>{{ t('mailPage.saveToContacts') }}</q-item-section>
            </q-item>
            <template v-if="field && moveTargets.length">
              <q-separator />
              <q-item
                v-for="target in moveTargets"
                :key="target.key"
                v-close-popup
                clickable
                @click="moveChipTo(idx, target.key)"
              >
                <q-item-section avatar><q-icon name="swap_horiz" size="16px" /></q-item-section>
                <q-item-section>{{ target.label }}</q-item-section>
              </q-item>
            </template>
            <q-separator />
            <q-item v-close-popup clickable class="text-negative" @click="removeChip(idx)">
              <q-item-section avatar><q-icon name="close" size="16px" /></q-item-section>
              <q-item-section>{{ t('mailPage.delete') }}</q-item-section>
            </q-item>
          </q-list>
        </q-menu>
      </span>

      <input
        ref="rawInput"
        v-model="draftText"
        type="text"
        class="ml-addr__in"
        :placeholder="chips.length ? '' : placeholder"
        :aria-label="label"
        aria-autocomplete="list"
        :aria-expanded="open"
        @focus="onFocus"
        @blur="onBlur"
        @input="onDraftInput"
        @keydown="onKey"
        @paste="onPaste"
      />
    </div>

    <button
      v-if="showPickerBtn"
      type="button"
      class="ml-addr__pick"
      :aria-label="t('mailPage.pickContact')"
      @mousedown.prevent
      @click.stop="emit('open-picker')"
    >
      <svg
        class="ml-svg-ic"
        width="16"
        height="16"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="1.75"
        stroke-linecap="round"
        stroke-linejoin="round"
        aria-hidden="true"
      >
        <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
        <circle cx="9" cy="7" r="4" />
        <path d="M19 8v6" />
        <path d="M22 11h-6" />
      </svg>
      <q-tooltip>{{ t('mailPage.pickContact') }}</q-tooltip>
    </button>

    <ul v-if="open && visibleHits.length" class="ml-addr__list" role="listbox" :aria-label="label">
      <li
        v-for="(c, i) in visibleHits"
        :key="c.address"
        role="option"
        class="ml-addr__opt"
        :class="{ 'ml-addr__opt--on': i === active }"
        :aria-selected="i === active"
        @mousedown.prevent="pick(c)"
      >
        <span class="ml-av ml-addr__av" :class="`ml-av--${avatarTone(c.address)}`" aria-hidden="true">
          {{ initial(c.name || c.address) }}
        </span>
        <span class="ml-addr__meta">
          <span class="ml-addr__main">
            <b>{{ c.name || c.address }}</b>
            <q-icon v-if="c.starred" name="star" size="13px" class="ml-star" aria-hidden="true" />
            <span v-if="c.company || c.group_name" class="ml-addr__org">
              {{ [c.company, c.group_name].filter(Boolean).join(' · ') }}
            </span>
          </span>
          <span class="ml-addr__sub ml-num">{{ c.address }}</span>
        </span>
        <span class="ml-chip ml-addr__tag" :class="`ml-addr__tag--${c.source || 'frequent'}`">
          {{ sourceLabel(c) }}
        </span>
      </li>
    </ul>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useQuasar } from 'quasar';
import { suggestMailContacts, type MailContactRow } from '../../office/api';
import { avatarTone, formatAddr, initial, parseRecipientChips, splitAddrs, type RecipientChip } from '../model';

export type RecipientFieldKey = 'to' | 'cc' | 'bcc';

const props = withDefaults(
  defineProps<{
    modelValue: string;
    placeholder?: string;
    label: string;
    field?: RecipientFieldKey;
    showPickerBtn?: boolean;
  }>(),
  {
    placeholder: '',
    field: undefined,
    showPickerBtn: true,
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: string];
  'open-picker': [];
  'move-recipient': [payload: { raw: string; toField: RecipientFieldKey }];
  'save-contact': [payload: { name: string; address: string }];
}>();

const { t } = useI18n();
const $q = useQuasar();

const rawInput = ref<HTMLInputElement | null>(null);
const chips = ref<RecipientChip[]>(parseRecipientChips(props.modelValue));
const draftText = ref('');
const focused = ref(false);
const hits = ref<MailContactRow[]>([]);
const open = ref(false);
const active = ref(0);

let timer: ReturnType<typeof setTimeout> | undefined;
let blurTimer: ReturnType<typeof setTimeout> | undefined;
let seq = 0;

function serialize(list: RecipientChip[], tail = ''): string {
  const tokens = list.map((c) => c.raw).filter(Boolean);
  if (tail.trim()) tokens.push(tail.trim());
  return tokens.join(', ');
}

// 外部同步更新（例如从通讯录弹窗填入或切换回复/转发种子）
watch(
  () => props.modelValue,
  (next) => {
    const currentSerialized = serialize(chips.value, draftText.value);
    if (next.trim() === currentSerialized.trim()) return;
    chips.value = parseRecipientChips(next);
    draftText.value = '';
  },
);

const existingSet = computed(() => new Set(chips.value.filter((c) => c.address).map((c) => c.address.toLowerCase())));

const visibleHits = computed(() => hits.value.filter((c) => !existingSet.value.has(c.address.toLowerCase())));

const moveTargets = computed(() => {
  if (!props.field) return [];
  const all: Array<{ key: RecipientFieldKey; label: string }> = [
    { key: 'to', label: t('mailPage.moveToTo') },
    { key: 'cc', label: t('mailPage.moveToCc') },
    { key: 'bcc', label: t('mailPage.moveToBcc') },
  ];
  return all.filter((x) => x.key !== props.field);
});

function sourceLabel(c: MailContactRow): string {
  if (c.source === 'saved') return t('mailPage.contactSourceSaved');
  if (c.source === 'workspace') return t('mailPage.contactSourceWorkspace');
  if (c.source === 'account') return t('mailPage.contactSourceAccount');
  return t('mailPage.contactSourceFrequent', { n: Math.max(1, c.count) });
}

function syncOut() {
  emit('update:modelValue', serialize(chips.value));
}

function commitTokens(raw: string) {
  const parts = splitAddrs(raw);
  if (!parts.length) return;
  const merged = parseRecipientChips([...chips.value.map((c) => c.raw), ...parts].join(', '));
  chips.value = merged;
  draftText.value = '';
  syncOut();
}

function fetchSuggestions(q: string, immediate = false) {
  clearTimeout(timer);
  const run = async () => {
    const mine = ++seq;
    try {
      const list = await suggestMailContacts(q.trim(), 10);
      if (mine !== seq) return;
      hits.value = list;
      active.value = 0;
      open.value = focused.value && visibleHits.value.length > 0;
    } catch {
      if (mine === seq) open.value = false;
    }
  };
  if (immediate) {
    void run();
  } else {
    timer = setTimeout(() => void run(), 160);
  }
}

function onFocus() {
  clearTimeout(blurTimer);
  focused.value = true;
  fetchSuggestions(draftText.value, true);
}

function onBlur() {
  focused.value = false;
  blurTimer = setTimeout(() => {
    open.value = false;
    if (draftText.value.trim()) {
      commitTokens(draftText.value);
    }
  }, 150);
}

function onDraftInput() {
  // 若用户输入了结尾分隔符（逗号/分号），且不在引号或尖括号中，立即固化为胶囊
  const val = draftText.value;
  if (/[,;，；]\s*$/.test(val)) {
    const quotes = (val.match(/"/g) ?? []).length;
    const openAngle = (val.match(/</g) ?? []).length;
    const closeAngle = (val.match(/>/g) ?? []).length;
    if (quotes % 2 === 0 && openAngle <= closeAngle) {
      commitTokens(val);
      fetchSuggestions('', true);
      return;
    }
  }
  fetchSuggestions(val, false);
}

function onPaste(e: ClipboardEvent) {
  const text = e.clipboardData?.getData('text') ?? '';
  if (!text) return;
  if (/[,;，；\n\r]/.test(text) || /<[^>]+@[^>]+>/.test(text)) {
    e.preventDefault();
    commitTokens(`${draftText.value ? `${draftText.value}, ` : ''}${text}`);
    fetchSuggestions('', true);
  }
}

function pick(c: MailContactRow) {
  const formatted = formatAddr(c.name, c.address);
  commitTokens(formatted);
  open.value = false;
  rawInput.value?.focus();
  fetchSuggestions('', true);
}

function removeChip(idx: number) {
  chips.value.splice(idx, 1);
  syncOut();
}

function editChip(idx: number) {
  const [target] = chips.value.splice(idx, 1);
  if (!target) return;
  syncOut();
  draftText.value = target.raw;
  rawInput.value?.focus();
  fetchSuggestions(target.address || target.raw, true);
}

function moveChipTo(idx: number, toField: RecipientFieldKey) {
  const [target] = chips.value.splice(idx, 1);
  if (!target) return;
  syncOut();
  emit('move-recipient', { raw: target.raw, toField });
}

async function copyAddr(addr: string) {
  try {
    await navigator.clipboard.writeText(addr);
    $q.notify({ message: t('mailPage.copied') });
  } catch {
    // ignore clipboard restrictions
  }
}

function onKey(e: KeyboardEvent) {
  if (open.value && visibleHits.value.length) {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      const n = visibleHits.value.length;
      active.value = (active.value + (e.key === 'ArrowDown' ? 1 : n - 1)) % n;
      return;
    }
    if (e.key === 'Enter' || e.key === 'Tab') {
      const hit = visibleHits.value[active.value];
      if (hit && (draftText.value.trim() || e.key === 'Enter')) {
        e.preventDefault();
        pick(hit);
        return;
      }
    }
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      open.value = false;
      return;
    }
  }

  if ((e.key === 'Enter' || e.key === 'Tab') && draftText.value.trim()) {
    if (e.key === 'Enter') e.preventDefault();
    commitTokens(draftText.value);
    return;
  }

  if (e.key === 'Backspace' && !draftText.value && chips.value.length > 0) {
    e.preventDefault();
    const last = chips.value.pop();
    syncOut();
    if (last && !last.valid) {
      draftText.value = last.raw;
    }
  }
}

function focusInput() {
  rawInput.value?.focus();
}

/** 提交当前输入框里尚未回车确认的尾随文本（发送/存草稿前调用）。 */
function flushPending() {
  if (draftText.value.trim()) {
    commitTokens(draftText.value);
  }
}

onBeforeUnmount(() => {
  clearTimeout(timer);
  clearTimeout(blurTimer);
});

defineExpose({
  focus: focusInput,
  flushPending,
});
</script>
