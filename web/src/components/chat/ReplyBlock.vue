<template>
  <div class="reply-block" :class="{ 'reply-block--streaming': streaming }">
    <!-- 回复就是正文，不再套「💬 回复」标题和卡片框；只有精灵总结（全部任务的总结报告）挂一枚徽章 -->
    <div v-if="isSynthesis" class="reply-block__label">
      <span class="reply-block__synthesis-badge">{{ t('chat.v2.synthesisBadge') }}</span>
    </div>
    <div class="reply-block__content">
      <div v-segmented-markdown="parts" class="reply-block__markdown chat-message-prose" @click="onCiteClick"></div>
      <span v-if="streaming" class="cursor-blink"></span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import type { Step } from '../../features/chat/v2Types';
import { renderChatMarkdownParts } from '../../features/chat/chatMessageMarkdown';
import { vSegmentedMarkdown } from '../../features/chat/vSegmentedMarkdown';
import { useActivityQueries } from '../../features/chat/composables/useActivityQueries';
import { knowledgeDocRoute, linkKnowledgeCitations } from '../../features/chat/knowledgeRecall';
import type { ChatMarkdownParts } from '../../features/chat/chatMessageMarkdown';

// Safe i18n wrapper — falls back to key/fallback when the i18n plugin isn't
// installed (e.g., during unit tests without app.use(i18n)).
function useSafeI18n() {
  try {
    return useI18n();
  } catch {
    return { t: (key: string, fallback?: string) => fallback ?? key };
  }
}

const props = defineProps<{ step: Step }>();

const store = useActivityQueries();
const kbChunks = computed(() => store.getTurnKnowledgeChunks(props.step.TurnID));

let router: ReturnType<typeof useRouter> | null = null;
try {
  router = useRouter();
} catch {
  router = null;
}

function citeParts(raw: ChatMarkdownParts): ChatMarkdownParts {
  const chunks = kbChunks.value;
  if (chunks.length === 0) return raw;
  return {
    ...raw,
    frozenHtml: linkKnowledgeCitations(raw.frozenHtml, chunks),
    tailHtml: linkKnowledgeCitations(raw.tailHtml, chunks),
    frozenSegments: raw.frozenSegments.map((seg) => linkKnowledgeCitations(seg, chunks)),
  };
}

function onCiteClick(ev: MouseEvent) {
  const el = ev.target;
  if (!(el instanceof Element)) return;
  const btn = el.closest('.kb-cite');
  if (!(btn instanceof HTMLElement)) return;
  const docId = btn.getAttribute('data-doc-id');
  if (!docId || !router) return;
  // G-17 引用锚定：经 data-chunk-id 取回该引用的 chunk 开头片段 line，
  // 随跳链传给知识页精确锚定 + 闪烁（无 chunk 时退化为原 doc 跳链）。
  const ck = btn.getAttribute('data-chunk-id') ?? '';
  const hit = ck ? kbChunks.value.find((c) => c.chunk_id === ck) : undefined;
  void router.push(
    knowledgeDocRoute(docId, {
      line: hit?.line ?? '',
      evidence_kind: hit?.evidence_kind,
      collection_id: hit?.collection_id,
    }),
  );
}

// --- Bridge computeds: derive legacy fields from Step prop ---
const content = computed(() => props.step.Content);
const streaming = computed(() => props.step.Status === 'running');
const messageId = computed(() => props.step.ID);

const { t } = useSafeI18n();

// 与后端 biz.SynthesisAuthorAgentKey 对齐：synthesis turn 的 reply step 作者标记。
const SYNTHESIS_AUTHOR_KEY = 'spirit-synthesis';
const isSynthesis = computed(() => props.step.AuthorAgentKey === SYNTHESIS_AUTHOR_KEY);

const parts = computed(() => citeParts(renderChatMarkdownParts(messageId.value, content.value, streaming.value)));
</script>

<style lang="sass" scoped>
// 助手回复：左侧正文，不加框（经典聊天窗口里只有用户那一侧是气泡）
.reply-block
  margin: var(--nt-space-1) 0

  &__label
    padding: var(--nt-space-1) 0

  // 精灵总结徽章（2026-07-27）：与普通回复区分
  &__synthesis-badge
    padding: 2px var(--nt-space-2)
    border-radius: var(--nt-radius-pill)
    color: var(--nt-accent)
    background: var(--nt-accent-soft)
    font-size: var(--nt-fs-micro)
    font-weight: 600

  &__content
    color: var(--nt-text-1)
    font-size: var(--nt-fs-body)
    line-height: 1.7
    word-break: break-word

    :deep(.kb-cite)
      display: inline
      padding: 0 calc(var(--nt-space-1) / 2)
      margin: 0 calc(var(--nt-space-1) / 2)
      border: 0
      border-radius: var(--nt-radius-s)
      font: inherit
      font-size: 0.85em
      font-weight: 700
      line-height: 1
      vertical-align: super
      color: var(--color-accent)
      background: color-mix(in srgb, var(--color-accent) 12%, transparent)
      cursor: pointer

      &:hover
        background: color-mix(in srgb, var(--color-accent) 22%, transparent)
</style>
