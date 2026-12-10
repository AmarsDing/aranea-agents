<template>
  <div class="ofc-ext" :data-provider="session.provider">
    <div v-if="booting" class="ofc-ext__loading" role="status">
      <q-linear-progress indeterminate size="2px" color="primary" />
      <span class="ofc-ext__loading-txt">{{ t('library.office.externalLoading') }}</span>
    </div>

    <!-- 1. ONLYOFFICE Docs 容器挂载宿主 -->
    <div v-if="session.provider === 'onlyoffice'" class="ofc-ext__stage">
      <div :id="mountId" class="ofc-ext__host" />
    </div>

    <!-- 2. Collabora Online 标准 WOPI POST -> iframe 挂载宿主 -->
    <div v-else-if="session.provider === 'collabora' && session.collabora" class="ofc-ext__stage">
      <form
        ref="wopiFormRef"
        class="ofc-ext__form"
        method="POST"
        :action="session.collabora.iframe_url"
        :target="frameName"
      >
        <input type="hidden" name="access_token" :value="session.collabora.access_token" />
        <input type="hidden" name="access_token_ttl" :value="String(session.collabora.access_token_ttl)" />
      </form>
      <iframe
        ref="wopiFrameRef"
        :name="frameName"
        class="ofc-ext__frame"
        :title="fileName"
        allow="clipboard-read; clipboard-write; fullscreen"
        allowfullscreen
        @load="onCollaboraFrameLoad"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { OfficeSessionResponse } from '../../knowledge/api';

interface OnlyOfficeEditorInstance {
  destroyEditor?: () => void;
}

interface DocsAPIGlobal {
  DocEditor: new (placeholderId: string, config: Record<string, unknown>) => OnlyOfficeEditorInstance;
}

declare global {
  interface Window {
    DocsAPI?: DocsAPIGlobal;
  }
}

const props = defineProps<{
  docId: string;
  fileName: string;
  session: OfficeSessionResponse;
}>();

const emit = defineEmits<{
  saved: [];
  'dirty-change': [dirty: boolean];
  'fallback-builtin': [];
}>();

const { t } = useI18n();

const uidSuffix = Math.random().toString(36).slice(2, 9);
const mountId = `ofc-oo-mount-${uidSuffix}`;
const frameName = `ofc-wopi-frame-${uidSuffix}`;

const booting = ref(true);
const wopiFormRef = ref<HTMLFormElement | null>(null);
const wopiFrameRef = ref<HTMLIFrameElement | null>(null);

let ooEditor: OnlyOfficeEditorInstance | null = null;
let wasDirty = false;
let mountSeq = 0;

// 按 scriptUrl 去重加载 ONLYOFFICE api.js，避免重复插入 <script>
const scriptLoadPromises = new Map<string, Promise<DocsAPIGlobal>>();

function loadOnlyOfficeScript(scriptUrl: string): Promise<DocsAPIGlobal> {
  if (window.DocsAPI?.DocEditor) {
    return Promise.resolve(window.DocsAPI);
  }
  const existing = scriptLoadPromises.get(scriptUrl);
  if (existing) return existing;

  const p = new Promise<DocsAPIGlobal>((resolve, reject) => {
    const script = document.createElement('script');
    script.src = scriptUrl;
    script.async = true;
    const timer = window.setTimeout(() => {
      scriptLoadPromises.delete(scriptUrl);
      script.remove();
      reject(new Error('ONLYOFFICE api.js load timeout'));
    }, 12_000);

    script.onload = () => {
      window.clearTimeout(timer);
      if (window.DocsAPI?.DocEditor) {
        resolve(window.DocsAPI);
      } else {
        scriptLoadPromises.delete(scriptUrl);
        reject(new Error('DocsAPI.DocEditor missing after script load'));
      }
    };
    script.onerror = () => {
      window.clearTimeout(timer);
      scriptLoadPromises.delete(scriptUrl);
      script.remove();
      reject(new Error('ONLYOFFICE api.js network error'));
    };
    document.head.appendChild(script);
  });

  scriptLoadPromises.set(scriptUrl, p);
  return p;
}

function destroyCurrentEditor() {
  if (ooEditor?.destroyEditor) {
    try {
      ooEditor.destroyEditor();
    } catch {
      // 忽略销毁期 DOM 已卸载异常
    }
  }
  ooEditor = null;
  if (wasDirty) {
    wasDirty = false;
    emit('dirty-change', false);
  }
}

async function mountExternalOffice() {
  const seq = ++mountSeq;
  destroyCurrentEditor();
  booting.value = true;
  await nextTick();
  if (seq !== mountSeq) return;

  if (props.session.provider === 'onlyoffice') {
    const scriptUrl = props.session.script_url;
    const baseCfg = props.session.onlyoffice?.config;
    if (!scriptUrl || !baseCfg) {
      emit('fallback-builtin');
      return;
    }
    try {
      const api = await loadOnlyOfficeScript(scriptUrl);
      if (seq !== mountSeq) return;
      const hostEl = document.getElementById(mountId);
      if (!hostEl) return;
      hostEl.innerHTML = '';

      let appReady = false;
      const cfg: Record<string, unknown> = {
        ...baseCfg,
        width: '100%',
        height: '100%',
        events: {
          onAppReady: () => {
            appReady = true;
            if (seq === mountSeq) booting.value = false;
          },
          onDocumentReady: () => {
            appReady = true;
            if (seq === mountSeq) booting.value = false;
          },
          onDocumentStateChange: (ev?: { data?: boolean }) => {
            if (seq !== mountSeq) return;
            const isDirty = Boolean(ev?.data);
            if (wasDirty && !isDirty) {
              emit('saved');
            }
            wasDirty = isDirty;
            emit('dirty-change', isDirty);
          },
          onError: () => {
            if (seq !== mountSeq) return;
            if (!appReady) {
              emit('fallback-builtin');
            }
          },
        },
      };
      ooEditor = new api.DocEditor(mountId, cfg);
    } catch {
      if (seq === mountSeq) {
        emit('fallback-builtin');
      }
    }
    return;
  }

  if (props.session.provider === 'collabora' && props.session.collabora) {
    try {
      wopiFormRef.value?.submit();
    } catch {
      emit('fallback-builtin');
    }
    return;
  }

  emit('fallback-builtin');
}

function onCollaboraFrameLoad() {
  booting.value = false;
}

function expectedCollaboraOrigin(): string {
  const pub = props.session.public_url || props.session.collabora?.iframe_url || '';
  if (!pub) return '';
  try {
    return new URL(pub, window.location.origin).origin;
  } catch {
    return '';
  }
}

function onWopiPostMessage(ev: MessageEvent) {
  if (props.session.provider !== 'collabora') return;
  const wantOrigin = expectedCollaboraOrigin();
  if (wantOrigin && ev.origin !== wantOrigin) return;

  let msg: { MessageId?: string; Values?: Record<string, unknown> } | null = null;
  if (typeof ev.data === 'string') {
    try {
      msg = JSON.parse(ev.data) as { MessageId?: string; Values?: Record<string, unknown> };
    } catch {
      return;
    }
  } else if (ev.data && typeof ev.data === 'object') {
    msg = ev.data as { MessageId?: string; Values?: Record<string, unknown> };
  }
  if (!msg?.MessageId) return;

  if (msg.MessageId === 'App_LoadingStatus') {
    const status = String(msg.Values?.Status ?? '');
    if (status === 'Document_Loaded' || status === 'Frame_Ready') {
      booting.value = false;
      wopiFrameRef.value?.contentWindow?.postMessage(
        JSON.stringify({ MessageId: 'Host_PostmessageReady' }),
        wantOrigin || '*',
      );
    } else if (status === 'Failed') {
      emit('fallback-builtin');
    }
  } else if (msg.MessageId === 'Doc_ModifiedStatus') {
    const isDirty = Boolean(msg.Values?.Modified);
    if (wasDirty && !isDirty) {
      emit('saved');
    }
    wasDirty = isDirty;
    emit('dirty-change', isDirty);
  } else if (msg.MessageId === 'Action_Save_Resp' && msg.Values?.success) {
    wasDirty = false;
    emit('dirty-change', false);
    emit('saved');
  }
}

watch(
  () => [props.docId, props.session],
  () => {
    void mountExternalOffice();
  },
);

onMounted(() => {
  window.addEventListener('message', onWopiPostMessage);
  void mountExternalOffice();
});

onBeforeUnmount(() => {
  mountSeq++;
  window.removeEventListener('message', onWopiPostMessage);
  destroyCurrentEditor();
});
</script>
