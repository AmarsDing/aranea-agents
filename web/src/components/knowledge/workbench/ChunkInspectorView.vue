<template>
  <div class="kb-chunks-view">
    <div class="kb-chunks-view__header">
      <div class="row items-center q-gutter-xs">
        <span class="kb-chunks-view__title">分段检查</span>
        <span class="kb-chunks-view__count">{{ chunks.length }} 块</span>
        <q-btn flat dense round size="xs" icon="error_outline" class="app-hint-btn" aria-label="分段检查说明">
          <q-tooltip>检查是否出现单块混入多主题或表格被截断；调整源文档 Markdown 标题结构可优化分段边界</q-tooltip>
        </q-btn>
      </div>
      <q-btn flat dense round size="sm" icon="refresh" aria-label="刷新分段" :loading="loading" @click="load" />
    </div>

    <div v-if="loading && !chunks.length" class="kb-chunks-view__empty">加载分段中…</div>
    <div v-else-if="!chunks.length" class="kb-chunks-view__empty">当前文档暂无索引分段。</div>
    <div v-else class="kb-chunks-view__list">
      <div v-for="ch in chunks" :key="ch.id" class="kb-chunk-card" @contextmenu.prevent>
        <q-menu context-menu>
          <q-list dense>
            <q-item v-close-popup clickable @click="copyText(ch.content)">
              <q-item-section>复制分块内容</q-item-section>
            </q-item>
            <q-item v-close-popup clickable @click="copyText(ch.id)">
              <q-item-section>复制分块 ID</q-item-section>
            </q-item>
          </q-list>
        </q-menu>
        <div class="kb-chunk-card__meta">
          <span class="kb-mono">#{{ ch.chunk_index }}</span>
          <span class="kb-mono">{{ ch.char_count }} 字</span>
          <span class="kb-chunk-badge" :data-vec="ch.has_vector ? 'yes' : 'no'">
            {{ ch.has_vector ? '已向量化' : '仅词法' }}
          </span>
          <span v-if="ch.cited_count > 0" class="kb-chunk-badge kb-mono">引用 {{ ch.cited_count }}</span>
        </div>
        <pre class="kb-chunk-card__body">{{ ch.content }}</pre>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue';
import { listDocumentChunks, type DocumentChunkView } from '../../../features/knowledge/governanceApi';

const props = defineProps<{
  docId: string;
}>();

const loading = ref(false);
const chunks = ref<DocumentChunkView[]>([]);

function copyText(text: string) {
  if (typeof navigator !== 'undefined' && navigator.clipboard) {
    void navigator.clipboard.writeText(text);
  }
}

async function load() {
  if (!props.docId) {
    chunks.value = [];
    return;
  }
  loading.value = true;
  try {
    chunks.value = await listDocumentChunks(props.docId);
  } finally {
    loading.value = false;
  }
}

watch(
  () => props.docId,
  () => {
    void load();
  },
  { immediate: true },
);
</script>

<style scoped lang="sass">
.kb-chunks-view
  display: flex
  flex-direction: column
  height: 100%
  min-height: 0

.kb-chunks-view__header
  display: flex
  align-items: center
  justify-content: space-between
  height: 36px
  padding: 0 12px
  border-bottom: 1px solid var(--nt-border-0)

.kb-chunks-view__title
  font-size: 14px
  font-weight: 600
  line-height: 1.35
  color: var(--nt-text-0)

.kb-chunks-view__count
  font-size: 12px
  color: var(--nt-text-2)
  font-family: var(--nt-font-mono)

.kb-chunks-view__list
  flex: 1
  overflow-y: auto
  padding: 12px
  display: flex
  flex-direction: column
  gap: 8px

.kb-chunks-view__empty
  padding: 24px
  text-align: center
  font-size: 13px
  color: var(--nt-text-2)

.kb-chunk-card
  padding: 10px 12px
  border-radius: var(--nt-radius-md)
  background: var(--nt-bg-2)
  border: 1px solid var(--nt-border-0)

.kb-chunk-card__meta
  display: flex
  align-items: center
  gap: 8px
  font-size: 12px
  color: var(--nt-text-2)
  margin-bottom: 6px

.kb-chunk-badge
  padding: 1px 6px
  border-radius: var(--nt-radius-sm)
  background: var(--nt-bg-3)
  color: var(--nt-text-1)
  &[data-vec='yes']
    color: var(--nt-accent)

.kb-chunk-card__body
  margin: 0
  white-space: pre-wrap
  word-break: break-word
  font-size: 13px
  line-height: 1.5
  color: var(--nt-text-0)
  font-family: var(--nt-font-sans)

.kb-mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums
</style>
