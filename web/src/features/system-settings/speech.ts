import type { SpeechSettings } from '../../services/kratos/system_setting/v1/index';

// SpeechFormState mirrors the System Settings「语音服务」分组 (M74 V2-T7).
// Credential fields (api_key / app_key / access_key) are write-only: never
// populated from the server; empty on save = keep stored (same convention as
// web-research). Volcengine supports either X-Api-Key (preferred) or legacy
// AppKey + AccessKey pair.
export type SpeechFormState = {
  asr_driver: string;
  asr_endpoint: string;
  asr_api_key: string;
  asr_app_key: string;
  asr_access_key: string;
  asr_resource_id: string;
  asr_language: string;
  tts_driver: string;
  tts_endpoint: string;
  tts_api_key: string;
  tts_app_key: string;
  tts_access_key: string;
  tts_resource_id: string;
  tts_voice: string;
  tts_speed_ratio: number;
  archive_user_audio: boolean;
};

export type SpeechStoredMeta = {
  asrDriverStored: boolean;
  ttsDriverStored: boolean;
};

export const DEFAULT_SPEECH_FORM: SpeechFormState = {
  asr_driver: 'volcengine',
  asr_endpoint: '',
  asr_api_key: '',
  asr_app_key: '',
  asr_access_key: '',
  asr_resource_id: '',
  asr_language: 'zh-CN',
  tts_driver: 'volcengine',
  tts_endpoint: '',
  tts_api_key: '',
  tts_app_key: '',
  tts_access_key: '',
  tts_resource_id: '',
  tts_voice: '',
  tts_speed_ratio: 1.0,
  archive_user_audio: false,
};

export const SPEECH_DRIVER_OPTIONS = [{ label: 'Volcengine', value: 'volcengine' }] as const;

export const SPEECH_ASR_LANGUAGE_OPTIONS = [
  { label: 'zh-CN', value: 'zh-CN' },
  { label: 'en-US', value: 'en-US' },
] as const;

export function speechStoredMetaFromSettings(row?: SpeechSettings | null): SpeechStoredMeta {
  return {
    asrDriverStored: Boolean(row?.asr?.driver?.trim()),
    ttsDriverStored: Boolean(row?.tts?.driver?.trim()),
  };
}

export function speechFromSettings(row?: SpeechSettings | null): SpeechFormState {
  if (!row) return { ...DEFAULT_SPEECH_FORM };
  return {
    asr_driver: row.asr?.driver || DEFAULT_SPEECH_FORM.asr_driver,
    asr_endpoint: row.asr?.endpoint || '',
    asr_api_key: '',
    asr_app_key: '',
    asr_access_key: '',
    asr_resource_id: row.asr?.resourceId || '',
    asr_language: row.asr?.language || DEFAULT_SPEECH_FORM.asr_language,
    tts_driver: row.tts?.driver || DEFAULT_SPEECH_FORM.tts_driver,
    tts_endpoint: row.tts?.endpoint || '',
    tts_api_key: '',
    tts_app_key: '',
    tts_access_key: '',
    tts_resource_id: row.tts?.resourceId || '',
    tts_voice: row.tts?.voice || '',
    tts_speed_ratio: (row.tts?.speedRatio ?? 0) > 0 ? row.tts!.speedRatio! : DEFAULT_SPEECH_FORM.tts_speed_ratio,
    archive_user_audio: Boolean(row.archiveUserAudio),
  };
}

export type SpeechPatch = {
  asrDriver?: string;
  asrEndpoint?: string;
  asrResourceId?: string;
  asrLanguage?: string;
  asrApiKey?: string;
  asrAppKey?: string;
  asrAccessKey?: string;
  ttsDriver?: string;
  ttsEndpoint?: string;
  ttsResourceId?: string;
  ttsVoice?: string;
  ttsSpeedRatio?: number;
  ttsApiKey?: string;
  ttsAppKey?: string;
  ttsAccessKey?: string;
  // Tri-state: undefined = keep stored (proto3 optional not set); boolean =
  // explicit set (ends env SPEECH_ARCHIVE_USER_AUDIO fallback).
  archiveUserAudio?: boolean;
};

// speechToPatch builds the update payload as a DIFF against the loaded
// snapshot: only changed fields are included, plus any non-empty credentials
// (write-only). Returns undefined when nothing changed — the request then
// omits the whole speech group (hasSpeechUpdate=false server-side).
//
// When a sub-section (ASR or TTS) has edits on a fresh DB where driver was not
// yet persisted (meta.asrDriverStored === false), the selected default driver
// is also emitted so backend SpeechASRConfigured/SpeechTTSConfigured can turn
// ready without requiring the user to toggle a single-option dropdown.
export function speechToPatch(
  form: SpeechFormState,
  loaded: SpeechFormState,
  meta?: SpeechStoredMeta,
): SpeechPatch | undefined {
  const patch: SpeechPatch = {};
  let changed = false;
  let asrChanged = false;
  let ttsChanged = false;
  type StrKey =
    | 'asrDriver'
    | 'asrEndpoint'
    | 'asrResourceId'
    | 'asrLanguage'
    | 'ttsDriver'
    | 'ttsEndpoint'
    | 'ttsResourceId'
    | 'ttsVoice';
  const setStr = (key: StrKey, next: string, prev: string, group: 'asr' | 'tts') => {
    const v = next.trim();
    if (v !== prev) {
      patch[key] = v;
      changed = true;
      if (group === 'asr') asrChanged = true;
      else ttsChanged = true;
    }
  };
  setStr('asrDriver', form.asr_driver, loaded.asr_driver, 'asr');
  setStr('asrEndpoint', form.asr_endpoint, loaded.asr_endpoint, 'asr');
  setStr('asrResourceId', form.asr_resource_id, loaded.asr_resource_id, 'asr');
  setStr('asrLanguage', form.asr_language, loaded.asr_language, 'asr');
  setStr('ttsDriver', form.tts_driver, loaded.tts_driver, 'tts');
  setStr('ttsEndpoint', form.tts_endpoint, loaded.tts_endpoint, 'tts');
  setStr('ttsResourceId', form.tts_resource_id, loaded.tts_resource_id, 'tts');
  setStr('ttsVoice', form.tts_voice, loaded.tts_voice, 'tts');
  if (form.tts_speed_ratio !== loaded.tts_speed_ratio) {
    patch.ttsSpeedRatio = form.tts_speed_ratio;
    changed = true;
    ttsChanged = true;
  }
  if (form.archive_user_audio !== loaded.archive_user_audio) {
    patch.archiveUserAudio = form.archive_user_audio;
    changed = true;
  }
  const asrApiKey = form.asr_api_key.trim();
  if (asrApiKey) {
    patch.asrApiKey = asrApiKey;
    changed = true;
    asrChanged = true;
  }
  const asrAppKey = form.asr_app_key.trim();
  if (asrAppKey) {
    patch.asrAppKey = asrAppKey;
    changed = true;
    asrChanged = true;
  }
  const asrAccessKey = form.asr_access_key.trim();
  if (asrAccessKey) {
    patch.asrAccessKey = asrAccessKey;
    changed = true;
    asrChanged = true;
  }
  const ttsApiKey = form.tts_api_key.trim();
  if (ttsApiKey) {
    patch.ttsApiKey = ttsApiKey;
    changed = true;
    ttsChanged = true;
  }
  const ttsAppKey = form.tts_app_key.trim();
  if (ttsAppKey) {
    patch.ttsAppKey = ttsAppKey;
    changed = true;
    ttsChanged = true;
  }
  const ttsAccessKey = form.tts_access_key.trim();
  if (ttsAccessKey) {
    patch.ttsAccessKey = ttsAccessKey;
    changed = true;
    ttsChanged = true;
  }
  if (asrChanged && !patch.asrDriver && meta && !meta.asrDriverStored && form.asr_driver.trim()) {
    patch.asrDriver = form.asr_driver.trim();
  }
  if (ttsChanged && !patch.ttsDriver && meta && !meta.ttsDriverStored && form.tts_driver.trim()) {
    patch.ttsDriver = form.tts_driver.trim();
  }
  return changed ? patch : undefined;
}
