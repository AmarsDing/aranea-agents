<template>
  <div class="kbv-insp">
    <!-- 检索路径 -->
    <template v-if="trace && !sel">
      <div class="kbv-insp__head">
        <div class="kbv-insp__kicker">{{ t('kbView.graph.traceTitle') }}</div>
        <h3 class="kbv-insp__title">{{ trace.query }}</h3>
        <div class="kbv-insp__acts">
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            icon="route"
            :label="t('kbView.graph.openInHit')"
            @click="$emit('go-hit')"
          />
        </div>
      </div>
      <section class="kbv-sec">
        <h4 class="kbv-sec__t">
          {{ t('kbView.graph.traceHits') }}<span class="kbv-sec__n">{{ trace.hits.length }}</span>
        </h4>
        <button
          v-for="(h, r) in trace.hits"
          :key="h.docId"
          type="button"
          class="kbv-li"
          @click="$emit('select', `d:${h.docId}`)"
        >
          <span class="kbv-rank">{{ r + 1 }}</span>
          <span class="kbv-li__name ellipsis">{{ docName(h.docId) }}</span>
          <span class="kbv-li__dir ellipsis">{{ docDir(h.docId) }}</span>
          <span class="kbv-num kbv-li__n">{{ h.score.toFixed(2) }}</span>
        </button>
      </section>
      <section class="kbv-sec">
        <h4 class="kbv-sec__t">
          <span class="kbv-dia" />{{ t('kbView.graph.traceEntities') }}
          <AppHintTip :text="t('kbView.graph.traceEntitiesTip')" />
          <span class="kbv-sec__n">{{ trace.entityIds.length }}</span>
        </h4>
        <div v-if="trace.entityIds.length" class="kbv-chips">
          <button
            v-for="id in trace.entityIds"
            :key="id"
            type="button"
            class="kbv-chip"
            :class="{ 'kbv-chip--static': !entOnGraph(id) }"
            :disabled="!entOnGraph(id)"
            @click="$emit('select', `e:${id}`)"
          >
            {{ entName(id) }}
            <q-tooltip v-if="!entOnGraph(id)">{{ t('kbView.graph.entNotOnGraph') }}</q-tooltip>
          </button>
        </div>
        <div v-else class="kbv-note">{{ t('kbView.graph.traceNoEntities') }}</div>
      </section>
    </template>

    <!-- 没选中：全库概览 -->
    <template v-else-if="!selParsed || !model">
      <section class="kbv-sec">
        <h4 class="kbv-sec__t">
          {{ scope ? t('kbView.graph.scopeOverview', { name: scope }) : t('kbView.graph.overview') }}
        </h4>
        <div class="kbv-tiles">
          <div class="kbv-tile">
            <div class="kbv-tile__k">{{ t('kbView.graph.tDocs') }}</div>
            <div class="kbv-tile__v kbv-num">{{ num(totals?.docs) }}</div>
          </div>
          <!-- 实体和显式链接的总数是全库口径；收窄到某个目录后改放「图上」的两个数，免得和范围内的篇数混在一起看 -->
          <template v-if="scope">
            <div class="kbv-tile">
              <div class="kbv-tile__k">{{ t('kbView.graph.tOnGraph') }}</div>
              <div class="kbv-tile__v kbv-num">{{ num(model?.docs.length) }}</div>
            </div>
            <div class="kbv-tile">
              <div class="kbv-tile__k">{{ t('kbView.graph.tLinksOnGraph') }}</div>
              <div class="kbv-tile__v kbv-num">{{ num(model?.explicit.length) }}</div>
            </div>
          </template>
          <template v-else>
            <div class="kbv-tile">
              <div class="kbv-tile__k">{{ t('kbView.graph.tEntities') }}</div>
              <div class="kbv-tile__v kbv-num">{{ num(totals?.entities) }}</div>
            </div>
            <div class="kbv-tile">
              <div class="kbv-tile__k">{{ t('kbView.graph.tExplicit') }}</div>
              <div class="kbv-tile__v kbv-num">{{ num(totals?.explicit) }}</div>
            </div>
          </template>
          <button type="button" class="kbv-tile kbv-tile--warn" @click="$emit('go-gov', 'lint')">
            <div class="kbv-tile__k">
              {{ t('kbView.graph.tIsolated') }}
              <q-tooltip>{{ t('kbView.graph.tIsolatedTip') }}</q-tooltip>
            </div>
            <div class="kbv-tile__v kbv-num">
              {{ num(totals?.isolated) }}<small v-if="isolatedPct">{{ isolatedPct }}</small>
            </div>
          </button>
        </div>
      </section>
      <!-- 健康着色时：先把要处理的文档列出来，点一下就定位过去 -->
      <section v-if="color === 'health' && model" class="kbv-sec" data-test="graph-problems">
        <h4 class="kbv-sec__t">
          {{ t('kbView.graph.problems') }}
          <AppHintTip :text="t('kbView.graph.problemsTip')" />
          <span class="kbv-sec__n">{{ problems.length }}</span>
        </h4>
        <button
          v-for="d in problems.slice(0, 10)"
          :key="d.doc_id"
          type="button"
          class="kbv-li"
          :title="d.rel_path"
          @click="$emit('select', `d:${d.doc_id}`)"
        >
          <span class="kbv-dot" :class="d.health === 'error' ? 'kbv-dot--err' : 'kbv-dot--warn'" />
          <span class="kbv-li__name ellipsis">{{ docLabel(d) }}</span>
          <span class="kbv-li__n kbv-li__n--note">{{
            d.health === 'error' ? t('kbView.graph.problemError') : t('kbView.graph.problemBig', { n: d.chunk_count })
          }}</span>
        </button>
        <div v-if="problems.length > 10" class="kbv-note">
          {{ t('kbView.graph.more', { n: problems.length - 10 }) }}
        </div>
        <div v-if="!problems.length" class="kbv-note">{{ t('kbView.graph.problemsNone') }}</div>
      </section>
      <section v-if="hubs.length" class="kbv-sec">
        <h4 class="kbv-sec__t">
          {{ t('kbView.graph.hubs') }}<span class="kbv-sec__n">{{ t('kbView.graph.hubsUnit') }}</span>
        </h4>
        <button
          v-for="d in hubs"
          :key="d.doc_id"
          type="button"
          class="kbv-li"
          @click="$emit('select', `d:${d.doc_id}`)"
        >
          <span class="kbv-li__name kbv-li__name--fixed ellipsis">{{ docLabel(d) }}</span>
          <span class="kbv-minibar"><i :style="{ width: `${Math.max(4, (d.in / hubMax) * 100)}%` }" /></span>
          <span class="kbv-num kbv-li__n">{{ d.in }}</span>
        </button>
      </section>
      <section v-if="model && model.ents.length" class="kbv-sec">
        <h4 class="kbv-sec__t">
          <span class="kbv-dia" />{{ t('kbView.graph.topEntities')
          }}<span class="kbv-sec__n">{{ t('kbView.graph.topEntitiesUnit') }}</span>
        </h4>
        <button
          v-for="e in model.ents.slice(0, 8)"
          :key="e.id"
          type="button"
          class="kbv-li"
          @click="$emit('select', `e:${e.id}`)"
        >
          <span class="kbv-dia" />
          <span class="kbv-li__name ellipsis">{{ e.name }}</span>
          <span class="kbv-num kbv-li__n">{{ e.doc_count }}</span>
        </button>
      </section>
      <section v-else-if="degraded" class="kbv-sec">
        <div class="kbv-note">{{ t('kbView.graph.degraded') }}</div>
      </section>
    </template>

    <!-- 选中一篇文档 -->
    <template v-else-if="selDoc">
      <div class="kbv-insp__head">
        <h3 class="kbv-insp__title">{{ selDoc.name }}</h3>
        <div class="kbv-insp__path kbv-num">{{ dirOf(selDoc.rel_path) || '/' }}</div>
        <div class="kbv-chips">
          <span v-if="selDoc.doc_type" class="kbv-chip kbv-chip--static">
            <span class="kbv-dot" :style="{ background: typeTokenVar(selDoc.doc_type) }" />{{
              typeLabel(selDoc.doc_type)
            }}
          </span>
          <span class="kbv-chip kbv-chip--static">
            <span class="kbv-dot" :class="`kbv-dot--${statusTone(selDoc.status)}`" />{{ statusLabel(selDoc.status) }}
          </span>
        </div>
        <div class="kbv-metrics">
          <div>
            <b class="kbv-num">{{ num(selDoc.chunk_count) }}</b
            >{{ t('kbView.graph.mChunks') }}
          </div>
          <div>
            <b class="kbv-num">{{ selDoc.in }}</b
            >{{ t('kbView.graph.mIn') }}
          </div>
          <div>
            <b class="kbv-num">{{ selDoc.out }}</b
            >{{ t('kbView.graph.mOut') }}
          </div>
          <div>
            <b class="kbv-num">{{ selDoc.entities }}</b
            >{{ t('kbView.graph.mEntities') }}
          </div>
        </div>
        <div class="kbv-insp__acts">
          <q-btn
            unelevated
            dense
            no-caps
            size="sm"
            color="primary"
            icon="visibility"
            :label="t('kbView.graph.open')"
            @click="$emit('open', selDoc.doc_id)"
          />
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            icon="hub"
            :label="t('kbView.graph.expandNet')"
            @click="$emit('expand-net', sel as string)"
          />
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            icon="chat_bubble_outline"
            :label="t('kbView.graph.ask')"
            @click="$emit('ask')"
          />
        </div>
      </div>
      <section v-if="selDoc.status === 'error'" class="kbv-sec kbv-alert" role="alert">
        <q-icon name="warning_amber" size="16px" />
        <span>{{ selDoc.error_message || t('kbView.docs.statusError') }}</span>
      </section>
      <section class="kbv-sec">
        <h4 class="kbv-sec__t">
          <q-icon name="login" size="14px" />{{ t('kbView.graph.citedBy')
          }}<span class="kbv-sec__n">{{ selIn.length }}</span>
        </h4>
        <button
          v-for="d in selIn.slice(0, LIST_MAX)"
          :key="d.doc_id"
          type="button"
          class="kbv-li"
          @click="$emit('select', `d:${d.doc_id}`)"
        >
          <q-icon name="description" size="14px" />
          <span class="kbv-li__name ellipsis">{{ docLabel(d) }}</span>
        </button>
        <div v-if="selIn.length > LIST_MAX" class="kbv-note">
          {{ t('kbView.graph.more', { n: selIn.length - LIST_MAX }) }}
        </div>
        <div v-if="!selIn.length" class="kbv-note">
          {{ selDoc.in ? t('kbView.graph.notLoaded', { n: selDoc.in }) : t('kbView.graph.noCitedBy') }}
        </div>
      </section>
      <section class="kbv-sec">
        <h4 class="kbv-sec__t">
          <q-icon name="logout" size="14px" />{{ t('kbView.graph.cites')
          }}<span class="kbv-sec__n">{{ selOut.length }}</span>
        </h4>
        <button
          v-for="d in selOut.slice(0, LIST_MAX)"
          :key="d.doc_id"
          type="button"
          class="kbv-li"
          @click="$emit('select', `d:${d.doc_id}`)"
        >
          <q-icon name="description" size="14px" />
          <span class="kbv-li__name ellipsis">{{ docLabel(d) }}</span>
        </button>
        <div v-if="!selOut.length" class="kbv-note">
          {{ selDoc.out ? t('kbView.graph.notLoaded', { n: selDoc.out }) : t('kbView.graph.noCites') }}
        </div>
      </section>
      <section class="kbv-sec">
        <h4 class="kbv-sec__t">
          <span class="kbv-dia" />{{ t('kbView.graph.entities') }}
          <span class="kbv-sec__n">{{
            selEnts.length < selDoc.entities
              ? t('kbView.graph.loadedOf', { a: selEnts.length, b: selDoc.entities })
              : selDoc.entities
          }}</span>
        </h4>
        <div v-if="selEnts.length" class="kbv-chips">
          <button v-for="e in selEnts" :key="e.id" type="button" class="kbv-chip" @click="$emit('select', `e:${e.id}`)">
            {{ e.name }}
          </button>
        </div>
        <div v-else class="kbv-note">
          {{ selDoc.entities ? t('kbView.graph.entitiesNotShown') : t('kbView.graph.noEntities') }}
        </div>
      </section>
    </template>

    <!-- 选中一个实体 -->
    <template v-else-if="selEnt">
      <div class="kbv-insp__head">
        <h3 class="kbv-insp__title"><span class="kbv-dia kbv-dia--lg" />{{ selEnt.name }}</h3>
        <div class="kbv-insp__path">{{ t('kbView.graph.entityKind', { type: entTypeLabel(selEnt.type) }) }}</div>
        <div class="kbv-insp__acts">
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            icon="hub"
            :label="t('kbView.graph.expandNet')"
            @click="$emit('expand-net', sel as string)"
          />
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            icon="merge_type"
            :label="t('kbView.graph.mergeSuggest')"
            @click="$emit('go-gov', 'merge')"
          />
        </div>
      </div>
      <section class="kbv-sec">
        <h4 class="kbv-sec__t">
          {{ t('kbView.graph.appearsIn') }}
          <span class="kbv-sec__n">{{
            selEntDocs.length < selEnt.doc_count
              ? t('kbView.graph.loadedOf', { a: selEntDocs.length, b: selEnt.doc_count })
              : selEnt.doc_count
          }}</span>
        </h4>
        <button
          v-for="d in selEntDocs.slice(0, 14)"
          :key="d.doc_id"
          type="button"
          class="kbv-li"
          @click="$emit('select', `d:${d.doc_id}`)"
        >
          <q-icon name="description" size="14px" />
          <span class="kbv-li__name ellipsis">{{ docLabel(d) }}</span>
        </button>
        <div v-if="!selEntDocs.length" class="kbv-note">{{ t('kbView.graph.entityDocsNotLoaded') }}</div>
      </section>
    </template>

    <!-- 选中一个目录簇 -->
    <template v-else-if="selCluster">
      <div class="kbv-insp__head">
        <h3 class="kbv-insp__title">{{ selCluster.key || t('kbView.graph.rootCluster') }}</h3>
        <div class="kbv-insp__path">{{ t('kbView.graph.clusterKind') }}</div>
        <div class="kbv-metrics kbv-metrics--2">
          <div>
            <b class="kbv-num">{{ num(selCluster.n) }}</b
            >{{ t('kbView.graph.mDocs') }}
          </div>
          <div>
            <b class="kbv-num">{{ selCluster.docs.length }}</b
            >{{ t('kbView.graph.mLoaded') }}
          </div>
        </div>
        <div class="kbv-insp__acts">
          <q-btn
            v-if="selCluster.key && selCluster.key !== scope"
            unelevated
            dense
            no-caps
            size="sm"
            color="primary"
            icon="subdirectory_arrow_right"
            :label="t('kbView.graph.enterDir')"
            data-test="graph-enter-dir"
            @click="$emit('drill', selCluster.key)"
          />
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            icon="table_rows"
            :label="t('kbView.graph.openDir')"
            @click="$emit('open-dir', selCluster.key)"
          />
          <q-btn
            v-if="selCluster.n > selCluster.docs.length"
            flat
            dense
            no-caps
            size="sm"
            icon="unfold_more"
            :label="t('kbView.graph.expandCluster', { n: selCluster.n - selCluster.docs.length })"
            @click="$emit('expand-cluster', selCluster.key)"
          />
        </div>
      </div>
      <section v-if="clusterStats && selCluster.docs.length" class="kbv-sec">
        <h4 class="kbv-sec__t">
          {{ t('kbView.graph.clusterMix') }}
          <AppHintTip :text="t('kbView.graph.clusterMixTip')" />
        </h4>
        <div class="kbv-chips">
          <span v-for="[type, n] in clusterStats.types" :key="type || '-'" class="kbv-chip kbv-chip--static">
            <span class="kbv-dot" :style="{ background: typeTokenVar(type) }" />{{
              type ? typeLabel(type) : t('kbView.graph.typeNone')
            }}
            <b class="kbv-num">{{ n }}</b>
          </span>
          <span v-if="clusterStats.error" class="kbv-chip kbv-chip--static">
            <span class="kbv-dot kbv-dot--err" />{{ t('kbView.graph.issueError', { n: clusterStats.error }) }}
          </span>
          <span v-if="clusterStats.big" class="kbv-chip kbv-chip--static">
            <span class="kbv-dot kbv-dot--warn" />{{ t('kbView.graph.issueBig', { n: clusterStats.big }) }}
          </span>
          <span v-if="clusterStats.nolink" class="kbv-chip kbv-chip--static">
            <span class="kbv-ring" />{{ t('kbView.graph.issueNolink', { n: clusterStats.nolink }) }}
          </span>
        </div>
      </section>
      <section v-if="clusterStats && clusterStats.ents.length" class="kbv-sec">
        <h4 class="kbv-sec__t"><span class="kbv-dia" />{{ t('kbView.graph.clusterEntities') }}</h4>
        <button
          v-for="x in clusterStats.ents"
          :key="x.e.id"
          type="button"
          class="kbv-li"
          @click="$emit('select', `e:${x.e.id}`)"
        >
          <span class="kbv-dia" />
          <span class="kbv-li__name ellipsis">{{ x.e.name }}</span>
          <span class="kbv-num kbv-li__n">{{ x.n }}</span>
        </button>
      </section>
      <section class="kbv-sec">
        <h4 class="kbv-sec__t">{{ t('kbView.graph.clusterHubs') }}</h4>
        <button
          v-for="d in selClusterDocs"
          :key="d.doc_id"
          type="button"
          class="kbv-li"
          @click="$emit('select', `d:${d.doc_id}`)"
        >
          <q-icon name="description" size="14px" />
          <span class="kbv-li__name ellipsis">{{ docLabel(d) }}</span>
          <span class="kbv-num kbv-li__n">{{ d.in + d.out }}</span>
        </button>
        <div v-if="!selClusterDocs.length" class="kbv-note">{{ t('kbView.graph.clusterEmpty') }}</div>
      </section>
    </template>
  </div>
</template>

<script setup lang="ts">
// 图谱右栏检视：没选中时是全库概览，选中文档 / 实体 / 目录簇时是它的详情。纯展示。
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import AppHintTip from '../../common/AppHintTip.vue';
import type { TopoModel } from '../../../features/knowledge/topology/layout';
import { TYPE_SLOT_TOKENS } from '../../../features/knowledge/topology/palette';
import { typeSlot, type TopoColorMode } from '../../../features/knowledge/topology/draw';
import type { TraceState } from '../../../features/knowledge/topology/useKnowledgeTopology';
import { docLabel, parseNodeKey, type NodeKey, type TopoTotals } from '../../../features/knowledge/topology/types';
import {
  docStatusTone,
  docTypeLabelKey,
  entityTypeLabelKey,
  statusLabelKey,
} from '../../../features/knowledge/kbViewUi';

const props = defineProps<{
  model: TopoModel | null;
  totals: TopoTotals | null;
  sel: NodeKey | null;
  trace: TraceState | null;
  scope: string;
  /** 当前着色：健康着色时概览里多一栏「需要处理」。 */
  color: TopoColorMode;
  degraded: boolean;
}>();

defineEmits<{
  select: [key: NodeKey];
  open: [docId: string];
  'expand-net': [key: NodeKey];
  'expand-cluster': [key: string];
  /** 进入一个目录（逐级下钻）。 */
  drill: [key: string];
  'open-dir': [prefix: string];
  'go-gov': [section: string];
  'go-hit': [];
  ask: [];
}>();

const { t, te } = useI18n();
const LIST_MAX = 8;

const num = (n: number | null | undefined) => (n == null || n < 0 ? '—' : n.toLocaleString('en-US'));
const dirOf = (rel: string) => (rel.includes('/') ? rel.slice(0, rel.lastIndexOf('/')) : '');

const selParsed = computed(() => parseNodeKey(props.sel ?? ''));

const selDoc = computed(() => {
  const p = selParsed.value;
  if (!p || p.kind !== 'd' || !props.model) return null;
  const i = props.model.docIndex.get(p.id);
  return i == null ? null : props.model.docs[i];
});
const selIn = computed(() =>
  selDoc.value && props.model ? props.model.inn[selDoc.value.i].map((i) => props.model!.docs[i]) : [],
);
const selOut = computed(() =>
  selDoc.value && props.model ? props.model.out[selDoc.value.i].map((i) => props.model!.docs[i]) : [],
);
const selEnts = computed(() =>
  selDoc.value && props.model ? props.model.docEnts[selDoc.value.i].map((x) => props.model!.ents[x.j]) : [],
);

const selEnt = computed(() => {
  const p = selParsed.value;
  if (!p || p.kind !== 'e' || !props.model) return null;
  const j = props.model.entIndex.get(Number(p.id));
  return j == null ? null : props.model.ents[j];
});
const selEntDocs = computed(() =>
  selEnt.value && props.model ? props.model.entDocs[selEnt.value.j].map((i) => props.model!.docs[i]) : [],
);

const selCluster = computed(() => {
  const p = selParsed.value;
  if (!p || p.kind !== 'c' || !props.model) return null;
  const c = props.model.clusterIndex.get(p.id);
  return c == null ? null : props.model.clusters[c];
});
const selClusterDocs = computed(() => {
  const c = selCluster.value;
  if (!c || !props.model) return [];
  return c.docs
    .map((i) => props.model!.docs[i])
    .sort((a, b) => b.in + b.out - (a.in + a.out))
    .slice(0, 10);
});

/** 目录簇里已载入的文档：类型构成、问题数、提到最多的实体。 */
const clusterStats = computed(() => {
  const c = selCluster.value;
  const m = props.model;
  if (!c || !m) return null;
  const types = new Map<string, number>();
  const ent = new Map<number, number>();
  let error = 0;
  let big = 0;
  let nolink = 0;
  for (const i of c.docs) {
    const d = m.docs[i];
    const ty = (d.doc_type || '').trim();
    types.set(ty, (types.get(ty) ?? 0) + 1);
    if (d.health === 'error') error += 1;
    else if (d.health === 'big') big += 1;
    else if (d.health === 'nolink') nolink += 1;
    for (const x of m.docEnts[i]) ent.set(x.j, (ent.get(x.j) ?? 0) + 1);
  }
  return {
    types: [...types.entries()].sort((a, b) => b[1] - a[1]).slice(0, 5),
    error,
    big,
    nolink,
    ents: [...ent.entries()]
      .sort((a, b) => b[1] - a[1])
      .slice(0, 6)
      .map(([j, n]) => ({ e: m.ents[j], n })),
  };
});

/** 已载入的文档里解析失败、分段过多的：失败的排前面，其余按分段数。 */
const problems = computed(() =>
  props.model
    ? props.model.docs
        .filter((d) => d.health === 'error' || d.health === 'big')
        .sort((a, b) => (a.health === b.health ? b.chunk_count - a.chunk_count : a.health === 'error' ? -1 : 1))
    : [],
);

const hubs = computed(() =>
  props.model
    ? [...props.model.docs]
        .filter((d) => d.in > 0)
        .sort((a, b) => b.in - a.in)
        .slice(0, 8)
    : [],
);
const hubMax = computed(() => Math.max(1, hubs.value[0]?.in ?? 1));

const isolatedPct = computed(() => {
  const tt = props.totals;
  if (!tt || tt.isolated < 0 || !tt.docs) return '';
  return `${Math.round((tt.isolated / tt.docs) * 100)}%`;
});

function docName(id: string): string {
  const i = props.model?.docIndex.get(id);
  return i == null ? id : docLabel(props.model!.docs[i]);
}
function docDir(id: string): string {
  const i = props.model?.docIndex.get(id);
  if (i == null) return '';
  const dir = dirOf(props.model!.docs[i].rel_path);
  return dir.slice(dir.lastIndexOf('/') + 1);
}
function entOnGraph(id: number): boolean {
  return props.model?.entIndex.has(id) ?? false;
}
function entName(id: number): string {
  const j = props.model?.entIndex.get(id);
  if (j != null) return props.model!.ents[j].name;
  return props.trace?.entityNames?.[id] ?? String(id);
}

function typeTokenVar(docType: string): string {
  const i = typeSlot(docType, TYPE_SLOT_TOKENS.length);
  return i < 0 ? 'var(--nt-text-3)' : `var(${TYPE_SLOT_TOKENS[i]})`;
}
function typeLabel(docType: string): string {
  const k = docTypeLabelKey(docType);
  return te(k) ? t(k) : docType;
}
function entTypeLabel(type: string): string {
  const k = entityTypeLabelKey(type);
  return te(k) ? t(k) : type || t('kbView.entityType.other');
}
function statusLabel(status: string): string {
  const k = statusLabelKey(status);
  return te(k) ? t(k) : status;
}
const statusTone = docStatusTone;
</script>
