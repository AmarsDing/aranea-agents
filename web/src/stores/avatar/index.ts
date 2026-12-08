import { defineStore } from 'pinia';
import {
  getAvatarThumbnailDataUrl,
  listAvatarAssets,
  refreshChannelPlatformIcons,
  uploadAvatarAsset,
} from '../../features/avatar/api';
import type { AvatarAsset } from '../../features/avatar/types';
import { isAvatarAssetRef } from '../../features/avatar/iconModel';
import { onSessionMutation } from '../sessionMutationBus';

/** 按 store 实例隔离并发去重表（防止多组件同时挂载重复请求，同时保证单测创建新 Pinia 实例互不污染） */
const inflightCatalogByStore = new WeakMap<object, Promise<void>>();
const inflightThumbsByStore = new WeakMap<object, Map<string, Promise<void>>>();

function getThumbInflightMap(store: object): Map<string, Promise<void>> {
  let map = inflightThumbsByStore.get(store);
  if (!map) {
    map = new Map();
    inflightThumbsByStore.set(store, map);
  }
  return map;
}

/** 头像域：目录缓存 + 缩略图缓存 + 上传；对外业务均由 actions 经 api 层访问后端 */
export const useAvatarCatalogStore = defineStore('avatarCatalog', {
  state: () => ({
    agentsCatalog: [] as AvatarAsset[],
    agentsCatalogLoaded: false,
    pickerSystem: [] as AvatarAsset[],
    pickerMine: [] as AvatarAsset[],
    pickerLoaded: false,
    /** assetId → data URL，空字符串表示已请求过但无图 */
    thumbnailById: {} as Record<string, string>,
  }),
  actions: {
    async ensureAgentsCatalog() {
      if (this.agentsCatalogLoaded) return;
      const pending = inflightCatalogByStore.get(this);
      if (pending) return pending;
      const req = listAvatarAssets()
        .then((items) => {
          this.agentsCatalog = items;
          this.agentsCatalogLoaded = true;
        })
        .finally(() => {
          inflightCatalogByStore.delete(this);
        });
      inflightCatalogByStore.set(this, req);
      return req;
    },
    async ensurePickerAssets(force = false) {
      if (this.pickerLoaded && !force) return;
      const [system, mine] = await Promise.all([listAvatarAssets('system'), listAvatarAssets('mine')]);
      this.pickerSystem = system;
      this.pickerMine = mine;
      this.pickerLoaded = true;
    },
    /** 丢弃缩略图缓存项（用于路由切换后强制重拉，或清理错误写入的空串缓存） */
    forgetThumbnail(rawId: string) {
      const trimmed = String(rawId || '').trim();
      if (!trimmed) return;
      if (!Object.prototype.hasOwnProperty.call(this.thumbnailById, trimmed)) return;
      delete this.thumbnailById[trimmed];
    },
    /** 拉取并写入缩略图缓存（幂等 + 并发去重：已有 key 则跳过，含空串表示已请求过） */
    async ensureThumbnail(rawId: string) {
      const trimmed = String(rawId || '').trim();
      if (!trimmed || /^(https?:|data:|blob:)/i.test(trimmed)) return;
      if (!isAvatarAssetRef(trimmed)) return;
      if (Object.prototype.hasOwnProperty.call(this.thumbnailById, trimmed)) return;
      const inflight = getThumbInflightMap(this);
      const pending = inflight.get(trimmed);
      if (pending) return pending;
      const req = getAvatarThumbnailDataUrl(trimmed)
        .then((dataUrl) => {
          this.thumbnailById[trimmed] = dataUrl;
        })
        .finally(() => {
          inflight.delete(trimmed);
        });
      inflight.set(trimmed, req);
      return req;
    },
    mergeUploaded(asset: AvatarAsset) {
      this.pickerMine = [asset, ...this.pickerMine.filter((a) => a.id !== asset.id)];
      if (!this.agentsCatalog.some((a) => a.id === asset.id)) {
        this.agentsCatalog = [asset, ...this.agentsCatalog];
      }
    },
    async uploadAvatarFromFile(file: File): Promise<AvatarAsset> {
      const asset = await uploadAvatarAsset(file);
      this.mergeUploaded(asset);
      this.forgetThumbnail(asset.id);
      await this.ensureThumbnail(asset.id);
      return asset;
    },
    invalidateAll() {
      inflightCatalogByStore.delete(this);
      inflightThumbsByStore.delete(this);
      this.agentsCatalogLoaded = false;
      this.pickerLoaded = false;
      this.agentsCatalog = [];
      this.pickerSystem = [];
      this.pickerMine = [];
      this.thumbnailById = {};
    },
    /** 从 Iconify API 重新获取渠道平台图标，刷新后清除缓存 */
    async refreshChannelIcons(): Promise<{ updated: number; failed: number }> {
      const result = await refreshChannelPlatformIcons();
      this.invalidateAll();
      return result;
    },
  },
});

onSessionMutation((mutation) => {
  if (mutation.type === 'agents_dependencies_loaded') {
    const store = useAvatarCatalogStore();
    store.ensureAgentsCatalog();
  }
});
