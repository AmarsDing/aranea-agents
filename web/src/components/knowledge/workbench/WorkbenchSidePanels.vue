<template>
  <div v-if="activeTab" class="kbv-panel kb-side-panels">
    <div class="kb-side-panels__tabs">
      <div class="kbv-seg kbv-seg--fill" role="tablist" :aria-label="t('kbView.inspector.aria')">
        <button
          v-for="p in TABS"
          :key="p"
          type="button"
          role="tab"
          :aria-selected="tab === p"
          :class="{ 'kbv-seg__on': tab === p }"
          :data-test="`insp-tab-${p}`"
          @click="setTab(p)"
        >
          {{ t(`kbView.inspector.${p}`) }}
          <span v-if="p === 'rel' && relCount" class="kbv-num kbv-muted">{{ relCount }}</span>
        </button>
      </div>
    </div>

    <div class="kb-side-panels__body">
      <!-- 关联：局部关系、被引用、引用了 -->
      <template v-if="tab === 'rel'">
        <section class="kbv-sec">
          <h4 class="kbv-sec__t">{{ t('kbView.inspector.localGraph') }}</h4>
          <!-- 没有直接关系时不画只有一个点的图 -->
          <div v-if="rel.nodes.length <= 1" class="kbv-note">{{ t('kbView.inspector.noDirect') }}</div>
          <PanelLocalGraph
            v-else
            :nodes="rel.nodes"
            :edges="rel.edges"
            :root-id="activeTab.docId"
            :hops="hops"
            @update:hops="hops = $event"
            @open-doc-id="(id: string) => $emit('open-doc-id', id)"
            @expand="$emit('expand-graph', activeTab.docId)"
          />
        </section>
        <section class="kbv-sec">
          <h4 class="kbv-sec__t">
            <q-icon name="login" size="14px" />{{ t('kbView.inspector.backlinks')
            }}<span class="kbv-sec__n">{{ backlinkCount }}</span>
          </h4>
          <PanelBacklinks
            :groups="backlinkGroups"
            :dangling="danglingHere"
            :mentions="mentions"
            @open-doc-id="(id: string) => $emit('open-doc-id', id)"
            @open-doc-at="(id: string, ctx: string, raw: string) => $emit('open-doc-at', id, ctx, raw)"
            @apply-autolink="$emit('apply-autolink')"
          />
        </section>
        <section class="kbv-sec">
          <h4 class="kbv-sec__t">
            <q-icon name="logout" size="14px" />{{ t('kbView.inspector.outlinks')
            }}<span class="kbv-sec__n">{{ directOutlinks.length }}</span>
          </h4>
          <PanelOutlinks :links="directOutlinks" @open-doc-id="(id: string) => $emit('open-doc-id', id)" />
          <!-- 实体共现不逐条列（一篇文档常有上百条），只给个数，要看去图谱 -->
          <button
            v-if="coOccurCount"
            type="button"
            class="kbv-li kbv-muted"
            @click="$emit('expand-graph', activeTab.docId)"
          >
            <span class="kbv-dia" />
            <span class="kbv-li__name">{{ t('kbView.inspector.coOccur', { n: coOccurCount }) }}</span>
            <q-icon name="chevron_right" size="14px" class="kbv-li__n" />
          </button>
        </section>
      </template>

      <!-- 大纲 -->
      <section v-else-if="tab === 'outline'" class="kbv-sec kbv-sec--flush">
        <PanelOutline :items="outlineItems" @jump="(offset: number) => $emit('jump-outline', offset)" />
      </section>

      <!-- 属性：摘要卡 + frontmatter -->
      <template v-else>
        <section v-if="summary || docType || tags.length" class="kbv-sec">
          <DocumentSummaryCard :summary="summary" :tags="tags" :doc-type="docType" />
        </section>
        <section class="kbv-sec kbv-sec--flush">
          <PanelProperties :frontmatter="frontmatter" />
        </section>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
// 文档右侧检视（2026-12-08 界面重设计）：关联 / 大纲 / 属性三个页签。
// 原来是五个各限高 320px 的折叠面板；数据仍由 useWorkbenchSidePanels 收口（缓存 + 竞态守卫 + 防抖解析）。
// 没有打开的文档时整栏不渲染，把宽度还给文档表。
import { computed, ref, toRef } from 'vue';
import { useI18n } from 'vue-i18n';
import DocumentSummaryCard from '../DocumentSummaryCard.vue';
import PanelBacklinks from '../panels/PanelBacklinks.vue';
import PanelOutlinks from '../panels/PanelOutlinks.vue';
import PanelOutline from '../panels/PanelOutline.vue';
import PanelProperties from '../panels/PanelProperties.vue';
import PanelLocalGraph from '../panels/PanelLocalGraph.vue';
import { useWorkbenchSidePanels } from '../../../features/knowledge/useWorkbenchSidePanels';
import { directNeighborhood } from '../../../features/knowledge/kbViewUi';
import type { WorkbenchTab } from '../../../features/knowledge/useKnowledgeWorkbench';

const props = defineProps<{
  activeTab: WorkbenchTab | null;
  collectionId: string;
  /** 图谱增量刷新信号（knowledge.graph.delta → 页面失效缓存后 +1，本栏据此重拉）。 */
  refreshNonce?: number;
  summary?: string;
  tags?: string[];
  docType?: string;
}>();

defineEmits<{
  'open-doc-id': [docId: string];
  /** 反链项点击 → 打开来源文档并滚动到引用现场。 */
  'open-doc-at': [docId: string, context: string, rawTarget: string];
  'expand-graph': [docId: string];
  'jump-outline': [offset: number];
  'apply-autolink': [];
}>();

const { t } = useI18n();
const tags = computed(() => props.tags ?? []);
const summary = computed(() => props.summary ?? '');
const docType = computed(() => props.docType ?? '');

const { outlinks, mentions, hops, localNodes, localEdges, backlinkGroups, danglingHere, outlineItems, frontmatter } =
  useWorkbenchSidePanels({
    activeTab: toRef(props, 'activeTab'),
    collectionId: toRef(props, 'collectionId'),
    refreshNonce: toRef(props, 'refreshNonce'),
  });

// 「引用了」只列显式链接和语义近邻；实体共现只报个数。局部关系图同理（见 directNeighborhood）。
const directOutlinks = computed(() => outlinks.value.filter((l) => l.link_type !== 'entity'));
const coOccurCount = computed(() => outlinks.value.length - directOutlinks.value.length);
const rel = computed(() =>
  directNeighborhood(localNodes.value, localEdges.value, props.activeTab?.docId ?? '', hops.value),
);

const backlinkCount = computed(() => backlinkGroups.value.reduce((s, g) => s + g.items.length, 0));
const relCount = computed(() => backlinkCount.value + directOutlinks.value.length);

// ---------- 当前页签（记住上次选的） ----------
const TABS = ['rel', 'outline', 'prop'] as const;
type InspTab = (typeof TABS)[number];
const STORE_KEY = 'kb-insp-tab';

function loadTab(): InspTab {
  try {
    const raw = localStorage.getItem(STORE_KEY);
    return (TABS as readonly string[]).includes(raw ?? '') ? (raw as InspTab) : 'rel';
  } catch {
    return 'rel';
  }
}
const tab = ref<InspTab>(loadTab());

function setTab(p: InspTab) {
  tab.value = p;
  try {
    localStorage.setItem(STORE_KEY, p);
  } catch {
    // localStorage 不可用时静默（隐私模式）
  }
}
</script>

<style lang="sass" scoped>
.kb-side-panels
  display: flex
  flex-direction: column
  height: 100%
  min-height: 0

  &__tabs
    flex: none
    display: flex
    align-items: center
    height: 40px
    padding: 0 var(--nt-space-2)
    border-bottom: 1px solid var(--nt-border-0)

  &__body
    flex: 1
    min-height: 0
    overflow-y: auto
</style>
