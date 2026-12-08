import { ref, watch, type ComputedRef, type Ref } from 'vue';
import { useAvatarCatalogStore } from '../../stores/avatar';
import { isStoredAvatarAssetId, shouldRenderAgentAvatarImage } from './iconModel';
import { resolveAvatarAssetFetchId } from './resolveAvatarAssetFetchId';

type IconRef = Ref<string | undefined | null> | ComputedRef<string | undefined | null>;

export function useAvatarThumbnailSrc(iconRef: IconRef) {
  const store = useAvatarCatalogStore();
  const src = ref('');

  watch(
    iconRef,
    (raw, _old, onCleanup) => {
      const trimmed = raw?.trim() ?? '';
      // 空值或纯 Material icon 名（如 smart_toy）同步短路，零异步与网络开销
      if (!trimmed || !shouldRenderAgentAvatarImage(trimmed)) {
        src.value = '';
        return;
      }
      if (/^(https?:|data:|blob:)/i.test(trimmed)) {
        src.value = trimmed;
        return;
      }
      // 已缓存缩略图直接同步命中，避免重建微任务链
      if (isStoredAvatarAssetId(trimmed) && Object.prototype.hasOwnProperty.call(store.thumbnailById, trimmed)) {
        src.value = store.thumbnailById[trimmed] ?? '';
        return;
      }
      let cancelled = false;
      onCleanup(() => {
        cancelled = true;
      });
      void (async () => {
        try {
          const fetchId = await resolveAvatarAssetFetchId(store, trimmed);
          if (cancelled) return;
          if (!fetchId) {
            src.value = '';
            return;
          }
          await store.ensureThumbnail(fetchId);
          if (cancelled) return;
          src.value = store.thumbnailById[fetchId] ?? '';
        } catch {
          if (cancelled) return;
          src.value = '';
        }
      })();
    },
    { immediate: true },
  );

  return src;
}
