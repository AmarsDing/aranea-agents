<template>
  <div class="kbv-panel kbv-side">
    <div class="kbv-panel__head">
      <span class="kbv-panel__title">{{ t('kbView.docs.libraries') }}</span>
      <span class="kbv-panel__count kbv-num">{{ collections.length }}</span>
    </div>
    <!-- 库和目录（文件不进树，在中间的文档表里看） -->
    <div class="kbv-side__tree">
      <KnowledgeVaultTree
        :nodes="nodes"
        :selected-key="selectedKey"
        :expanded-keys="expandedKeys"
        :loading="loading"
        :error="combinedError"
        :drag-file="dragFile"
        :lexical-vault-ids="lexicalVaultIds"
        :dir-counts="dirCounts"
        :dir-counts-vault-id="currentVaultId"
        @select-node="$emit('select-node', $event)"
        @update:expanded-keys="$emit('update:expanded-keys', $event)"
        @lazy-load="$emit('lazy-load', $event)"
        @node-action="(a, n) => $emit('node-action', a, n)"
        @create-vault="$emit('create-vault')"
        @drop-node="$emit('drop-node', $event)"
        @retry="$emit('retry')"
      />
    </div>
    <!-- 上传队列收在左栏底部 -->
    <slot name="footer" />
  </div>
</template>

<script setup lang="ts">
// 文档视图左栏（2026-12-08 界面重设计）：只放库和目录。
// 原来下半的文件列表搬到了中间的 DocTable；多选、批量、行菜单、拖拽都跟着过去了。
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import KnowledgeVaultTree from '../KnowledgeVaultTree.vue';
import type { DragFileRef } from '../../../features/knowledge/vaultTreeUi';
import type { VaultLazyLoadPayload, VaultQTreeNode } from '../../../features/knowledge/useVaultExplorer';
import type { KnowledgeCollection } from '../../../features/knowledge/types';

const props = withDefaults(
  defineProps<{
    nodes: VaultQTreeNode[];
    selectedKey: string | null;
    expandedKeys: string[];
    loading: boolean;
    error: string;
    dragFile: DragFileRef | null;
    currentVaultId: string;
    collections?: KnowledgeCollection[];
    /** 当前库每个目录下的篇数（kbViewUi.dirDocCounts）。 */
    dirCounts?: Map<string, number> | null;
    /** 页面级加载失败：和树自身的错误合并，出错时不显示空态。 */
    loadError?: string;
  }>(),
  { collections: () => [], dirCounts: null, loadError: '' },
);

defineEmits<{
  'select-node': [key: string];
  'update:expanded-keys': [keys: string[]];
  'lazy-load': [payload: VaultLazyLoadPayload];
  'node-action': [action: string, node: VaultQTreeNode];
  'create-vault': [];
  'drop-node': [node: VaultQTreeNode];
  retry: [];
}>();

const { t } = useI18n();

const combinedError = computed(() => props.error || props.loadError || '');
/** 仅词法的库（没绑向量模型）：树根菜单据此显示「启用语义检索」。 */
const lexicalVaultIds = computed(() => props.collections.filter((c) => !c.embedding_model).map((c) => c.id));
</script>
