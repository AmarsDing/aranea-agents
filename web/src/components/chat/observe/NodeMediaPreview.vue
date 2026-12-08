<template>
  <div class="node-media-preview">
    <div
      v-for="art in displayArtifacts"
      :key="art.artifact_id"
      class="node-media-preview__item"
      role="button"
      tabindex="0"
      @click="$emit('preview', art)"
      @keydown.enter.prevent="$emit('preview', art)"
      @keydown.space.prevent="$emit('preview', art)"
    >
      <video
        v-if="art.mime_type.startsWith('video/')"
        :src="mediaSrc(art)"
        :poster="art.thumbnail"
        muted
        preload="metadata"
        class="node-media-preview__media"
      />
      <img v-else :src="mediaSrc(art)" loading="lazy" class="node-media-preview__media" />
    </div>
    <span v-if="artifacts.length > 3" class="node-media-preview__more"> +{{ artifacts.length - 3 }} </span>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import type { MediaArtifact } from '../../../features/chat/mediaTypes';
import { useMediaUrl } from '../../../features/chat/useMediaUrl';

const props = defineProps<{ artifacts: MediaArtifact[] }>();
defineEmits<{ preview: [art: MediaArtifact] }>();

const { mediaSrc } = useMediaUrl();

const displayArtifacts = computed(() => props.artifacts.slice(0, 3));
</script>

<style scoped lang="sass">
.node-media-preview
  display: flex
  gap: var(--nt-space-1)
  align-items: center
  margin-top: var(--nt-space-2)

.node-media-preview__item
  width: 64px
  height: 64px
  border-radius: var(--nt-radius-s)
  overflow: hidden
  cursor: pointer
  border: 1px solid var(--color-border-soft)
  flex-shrink: 0

  &:hover
    border-color: var(--q-primary)

.node-media-preview__media
  width: 100%
  height: 100%
  object-fit: cover

.node-media-preview__more
  font-size: var(--nt-fs-micro)
  color: var(--color-text-tertiary)
  margin-left: var(--nt-space-1)
</style>
