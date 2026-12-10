/**
 * 聊天页听写 Composable（M74 dictation 模式 + 浏览器原生 Web Speech 自动回退）：
 * 1. 当后端 `/v1/voice/status` 已配置流式 ASR 且当前已有会话 ID 时：麦克风 → `/v1/voice`（mode=dictation）→ ASR 终稿填入输入框；
 * 2. 当后端未配置云端 ASR（`asr_available=false` / `voice.error`）或处于新建空白对话（`sessionId=null`）时：
 *    自动无缝回退到浏览器原生 `SpeechRecognition / webkitSpeechRecognition`，支持实时流式字幕与按住松手尾句冲刷。
 */

import { getCurrentInstance, onUnmounted, ref, type Ref } from 'vue';
import type { VoiceError } from '../../companion/types';
import { fetchAsrAvailability } from '../../companion/voiceStatus';
import { createAudioCapture, type AudioCapture, type AudioCaptureOptions } from '../../companion/voice/audioCapture';
import { VOICE_TARGET_SAMPLE_RATE } from '../../companion/voice/pcm';
import {
  createVoiceSessionClient,
  VOICE_CLOSE_CODE_SESSION_REVOKED,
  type VoiceSessionClient,
  type VoiceSessionClientOptions,
} from '../../companion/voice/useVoiceSession';

/** voice.start 听写模式标识（与后端 voice.ModeDictation 对齐）。 */
export const VOICE_MODE_DICTATION = 'dictation';

/** 浏览器原生 Web Speech API 最小契约（规避 DOM lib 缺失 webkitSpeechRecognition 类型）。 */
export interface BrowserSpeechRecognitionLike {
  continuous: boolean;
  interimResults: boolean;
  lang: string;
  onresult: ((ev: BrowserSpeechRecognitionEventLike) => void) | null;
  onerror: ((ev: { error?: string; message?: string }) => void) | null;
  onend: (() => void) | null;
  start(): void;
  stop(): void;
  abort?(): void;
}

export interface BrowserSpeechRecognitionEventLike {
  resultIndex?: number;
  results: ArrayLike<{
    isFinal?: boolean;
    0?: { transcript?: string };
  }>;
}

export type BrowserSpeechRecognitionCtor = new () => BrowserSpeechRecognitionLike;

export type VoiceDictationDeps = {
  /** 当前聊天会话 ID（voice WS 按会话归属）；为 null 时优先回退浏览器本地听写，均不可用时上报 NO_SESSION。 */
  sessionId: () => string | null;
  /** ASR 终稿回调：由调用方拼入输入框。 */
  onFinalText: (text: string) => void;
  /** 错误上报（NO_SESSION / MIC_UNAVAILABLE / VOICE_CHANNEL_CLOSED / 服务端 voice.error）。 */
  onError: (err: VoiceError) => void;
  /** 测试注入：协议客户端工厂。 */
  clientFactory?: (opts: VoiceSessionClientOptions) => VoiceSessionClient;
  /** 测试注入：麦克风采集工厂。 */
  captureFactory?: (opts: AudioCaptureOptions) => AudioCapture;
  /** 测试注入：浏览器原生语音识别构造器（传 null 强制禁用回退）。 */
  speechRecognitionFactory?: BrowserSpeechRecognitionCtor | null;
};

export type UseVoiceDictationReturn = {
  /** 听写中（启动成功 → 再次点击/松手/出错/通道关闭后复位）。 */
  dictating: Ref<boolean>;
  /** 识别中的部分文本（输入框上方实时字幕）。 */
  partial: Ref<string>;
  /** 麦克风按钮：启动/停止切换。 */
  toggle(): Promise<void>;
  /** 显式停止（会话切换 / 组件卸载时调用）。 */
  stop(): void;
};

/**
 * 终稿文本拼入输入框：中文/标点语境直接拼接；
 * 英文或数字结尾且新增以英文/数字开头时补一个空格。
 */
export function joinDictationText(existing: string, addition: string): string {
  if (!existing) return addition;
  if (!addition) return existing;
  const needSpace = /[A-Za-z0-9]$/.test(existing) && /^[A-Za-z0-9]/.test(addition);
  return existing + (needSpace ? ' ' : '') + addition;
}

function getBrowserSpeechCtor(): BrowserSpeechRecognitionCtor | null {
  if (typeof window === 'undefined') return null;
  const w = window as unknown as {
    SpeechRecognition?: BrowserSpeechRecognitionCtor;
    webkitSpeechRecognition?: BrowserSpeechRecognitionCtor;
  };
  return w.SpeechRecognition ?? w.webkitSpeechRecognition ?? null;
}

function resolveDictationLanguage(): string {
  if (typeof document !== 'undefined' && document.documentElement.lang) {
    return document.documentElement.lang;
  }
  if (typeof navigator !== 'undefined' && navigator.language) {
    return navigator.language;
  }
  return 'zh-CN';
}

let cachedAsrProbe: { at: number; available: boolean } | null = null;
const ASR_PROBE_TTL_MS = 60_000;

function getFreshAsrProbe(): boolean | null {
  if (cachedAsrProbe && Date.now() - cachedAsrProbe.at < ASR_PROBE_TTL_MS) {
    return cachedAsrProbe.available;
  }
  return null;
}

async function probeBackendAsrAvailable(): Promise<boolean> {
  const cached = getFreshAsrProbe();
  if (cached !== null) return cached;
  const result = await fetchAsrAvailability();
  if (result === null) return false;
  cachedAsrProbe = { at: Date.now(), available: result };
  return result;
}

export function resetVoiceStatusProbeCache(): void {
  cachedAsrProbe = null;
}

export function useVoiceDictation(deps: VoiceDictationDeps): UseVoiceDictationReturn {
  const dictating = ref(false);
  const partial = ref('');

  let client: VoiceSessionClient | null = null;
  let capture: AudioCapture | null = null;
  let browserRec: BrowserSpeechRecognitionLike | null = null;
  let starting = false;
  let runGen = 0;

  const makeClient = deps.clientFactory ?? createVoiceSessionClient;
  const makeCapture = deps.captureFactory ?? createAudioCapture;

  function resolveSpeechCtor(): BrowserSpeechRecognitionCtor | null {
    if (deps.speechRecognitionFactory !== undefined) return deps.speechRecognitionFactory;
    return getBrowserSpeechCtor();
  }

  function stopBrowserRecognitionGracefully(rec: BrowserSpeechRecognitionLike, pendingInterim: string): void {
    let settled = false;
    let receivedFinal = false;
    let latestInterim = pendingInterim;
    let timer: ReturnType<typeof setTimeout> | undefined;

    const finish = () => {
      if (settled) return;
      settled = true;
      if (timer !== undefined) clearTimeout(timer);
      rec.onresult = null;
      rec.onerror = null;
      rec.onend = null;
      // 若按住说话松手太快、浏览器只来得及给出 interim 字幕尚未转 isFinal，兜底把字幕写入输入框
      if (!receivedFinal && latestInterim) {
        deps.onFinalText(latestInterim);
      }
    };

    rec.onresult = (ev) => {
      let finalChunk = '';
      let interimChunk = '';
      const startIdx = ev.resultIndex ?? 0;
      for (let i = startIdx; i < ev.results.length; i += 1) {
        const item = ev.results[i];
        const txt = (item?.[0]?.transcript ?? '').trim();
        if (!txt) continue;
        if (item?.isFinal) finalChunk += txt;
        else interimChunk += txt;
      }
      if (interimChunk) {
        latestInterim = interimChunk;
      }
      if (finalChunk) {
        receivedFinal = true;
        deps.onFinalText(finalChunk);
      }
    };
    rec.onerror = () => finish();
    rec.onend = () => finish();

    timer = setTimeout(() => {
      try {
        rec.abort?.();
      } catch {
        /* ignore */
      }
      finish();
    }, 480);

    try {
      rec.stop();
    } catch {
      finish();
    }
  }

  function teardown(flushBrowserInterim = false): void {
    const cap = capture;
    const cli = client;
    const rec = browserRec;
    const pendingInterim = flushBrowserInterim ? partial.value.trim() : '';
    capture = null;
    client = null;
    browserRec = null;
    starting = false;
    dictating.value = false;
    partial.value = '';
    try {
      cap?.stop();
    } catch {
      /* ignore capture stop error */
    }
    try {
      cli?.disconnect();
    } catch {
      /* ignore ws disconnect error */
    }
    if (rec) {
      if (flushBrowserInterim) {
        stopBrowserRecognitionGracefully(rec, pendingInterim);
      } else {
        rec.onresult = null;
        rec.onerror = null;
        rec.onend = null;
        try {
          if (rec.abort) rec.abort();
          else rec.stop();
        } catch {
          /* ignore */
        }
      }
    }
  }

  function startBrowserSpeech(SpeechCtor: BrowserSpeechRecognitionCtor, gen: number): boolean {
    try {
      const rec = new SpeechCtor();
      rec.continuous = true;
      rec.interimResults = true;
      rec.lang = resolveDictationLanguage();

      rec.onresult = (ev) => {
        if (gen !== runGen) return;
        let finalChunk = '';
        let interimChunk = '';
        const startIdx = ev.resultIndex ?? 0;
        for (let i = startIdx; i < ev.results.length; i += 1) {
          const res = ev.results[i];
          const transcript = res?.[0]?.transcript ?? '';
          if (!transcript) continue;
          if (res?.isFinal) finalChunk += transcript;
          else interimChunk += transcript;
        }
        partial.value = interimChunk.trim();
        if (finalChunk.trim()) {
          deps.onFinalText(finalChunk.trim());
        }
      };

      rec.onerror = (ev) => {
        if (gen !== runGen) return;
        const code = (ev?.error ?? '').toLowerCase();
        // 短按松手未说话触发 no-speech / aborted 时静默收口，不弹错误警告
        if (code === 'no-speech' || code === 'aborted') {
          teardown(false);
          return;
        }
        teardown(false);
        if (code === 'not-allowed' || code === 'audio-capture' || code === 'service-not-allowed') {
          deps.onError({ code: 'MIC_UNAVAILABLE', message: ev?.error ?? '', retryable: true });
          return;
        }
        deps.onError({ code: 'VOICE_SPEECH_ERROR', message: ev?.error ?? '', retryable: true });
      };

      rec.onend = () => {
        if (gen !== runGen) return;
        const leftover = partial.value.trim();
        teardown(false);
        if (leftover) {
          deps.onFinalText(leftover);
        }
      };

      browserRec = rec;
      rec.start();
      starting = false;
      dictating.value = true;
      return true;
    } catch {
      if (gen === runGen) {
        teardown(false);
        deps.onError({ code: 'MIC_UNAVAILABLE', message: '', retryable: true });
      }
      return false;
    }
  }

  async function start(): Promise<void> {
    const sessionId = deps.sessionId();
    const SpeechCtor = resolveSpeechCtor();

    // 新建空白对话尚未产生 sessionId 时：若浏览器支持本地 Web Speech，直接启动听写；否则保持原 NO_SESSION 契约
    if (!sessionId) {
      if (SpeechCtor) {
        const gen = ++runGen;
        starting = true;
        startBrowserSpeech(SpeechCtor, gen);
        return;
      }
      deps.onError({ code: 'NO_SESSION', message: '', retryable: true });
      return;
    }

    const gen = ++runGen;
    starting = true;

    // 真实环境（未注入测试 clientFactory）优先用预热缓存同步判定，保证按住说话时在同一用户手势栈内直接调用 SpeechRecognition.start()
    if (!deps.clientFactory && SpeechCtor) {
      const cachedReady = getFreshAsrProbe();
      if (cachedReady === false) {
        startBrowserSpeech(SpeechCtor, gen);
        return;
      }
      if (cachedReady === null) {
        const backendReady = await probeBackendAsrAvailable();
        if (gen !== runGen) return;
        if (!backendReady) {
          startBrowserSpeech(SpeechCtor, gen);
          return;
        }
      }
    }

    let gotAnyBackendSpeech = false;

    const nextClient = makeClient({
      sessionId,
      handlers: {
        // 听写态以前端 dictating 为准；服务端恒广播 listening，无需镜像。
        onState: () => undefined,
        onPartial: (text) => {
          if (gen !== runGen) return;
          if (text) gotAnyBackendSpeech = true;
          partial.value = text;
        },
        onFinal: (text) => {
          if (gen !== runGen) return;
          if (text) gotAnyBackendSpeech = true;
          partial.value = '';
          if (text) deps.onFinalText(text);
        },
        onTurnAccepted: () => undefined,
        onTtsStart: () => undefined,
        onTtsAudio: () => undefined,
        onTtsEnd: () => undefined,
        onVoiceError: (err) => {
          if (gen !== runGen) return;
          // 真实运行时若服务端上报 ASR 未配置/不可用且浏览器支持 Web Speech，平滑切换本地听写
          if (!deps.clientFactory && !gotAnyBackendSpeech && SpeechCtor) {
            cachedAsrProbe = { at: Date.now(), available: false };
            teardown(false);
            const fallbackGen = ++runGen;
            starting = true;
            startBrowserSpeech(SpeechCtor, fallbackGen);
            return;
          }
          teardown(false);
          deps.onError(err);
        },
        onReplaced: () => {
          if (gen !== runGen) return;
          // 同会话第二连接替换：本地静默停止（对方继续）
          teardown(false);
        },
        onClose: (info) => {
          if (gen !== runGen || (!dictating.value && !starting)) return; // 主动停止后的迟到 close 不报错
          teardown(false);
          // 评审 2026-11-09 V3：4401 = 会话被吊销（终态，与 useVoiceSession 同分支语义）
          if (info?.code === VOICE_CLOSE_CODE_SESSION_REVOKED) {
            deps.onError({ code: 'VOICE_SESSION_REVOKED', message: '', retryable: false });
            return;
          }
          deps.onError({ code: 'VOICE_CHANNEL_CLOSED', message: '', retryable: true });
        },
      },
    });
    client = nextClient;
    nextClient.connect();
    nextClient.startVoice({ sampleRate: VOICE_TARGET_SAMPLE_RATE, mode: VOICE_MODE_DICTATION });

    const nextCapture = makeCapture({
      onVoiceFrame: (frame) => {
        if (gen !== runGen) return;
        nextClient.sendAudio(frame);
      },
    });
    capture = nextCapture;
    try {
      await nextCapture.start();
    } catch {
      if (gen === runGen) {
        teardown(false);
        deps.onError({ code: 'MIC_UNAVAILABLE', message: '', retryable: true });
      }
      return;
    }
    // 若在等待麦克风授权/AudioWorklet 期间用户点击了停止或切换了会话，立即回收不再进入录音态
    if (gen !== runGen) {
      try {
        nextCapture.stop();
      } catch {
        /* ignore */
      }
      try {
        nextClient.disconnect();
      } catch {
        /* ignore */
      }
      return;
    }
    starting = false;
    dictating.value = true;
  }

  function stop(flushInterim = false): void {
    runGen++;
    if (!client && !capture && !browserRec && !dictating.value && !starting) return;
    try {
      client?.stopVoice();
    } catch {
      /* ignore stopVoice error */
    }
    teardown(flushInterim);
  }

  // 组件内使用时：预热后端 ASR 可用性缓存（使首次按住麦克风可同步拉起本地 Web Speech），并随卸载自动停止。
  if (getCurrentInstance()) {
    if (!deps.clientFactory) {
      void probeBackendAsrAvailable();
    }
    onUnmounted(() => stop(false));
  }

  return {
    dictating,
    partial,
    async toggle(): Promise<void> {
      if (dictating.value || starting) {
        stop(true);
      } else {
        await start();
      }
    },
    stop: () => stop(false),
  };
}
