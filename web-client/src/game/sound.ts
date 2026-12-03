/**
 * Real-sampled Xiangqi/Jieqi sound engine powered exclusively by Web Audio API
 * AudioBuffers decoded from `/assets/sounds/*.mp3`.
 *
 * Preloads `/assets/sounds/*.mp3?v=${__ASSET_CONTENT_VERSION__}` into decoded
 * AudioBuffers for zero-latency concurrent playback. Failed sample fetches are
 * never permanently blacklisted and retry automatically on subsequent preload
 * calls or user gestures. All AudioContext operations degrade silently if
 * blocked by autoplay policies or unsupported in the current environment.
 */

const STORAGE_SOUND_MUTED_KEY = 'xiangqi_sound_muted';
const INVALID_SOUND_GAIN = 0.28;
const INVALID_PLAYBACK_RATE = 0.72;
const DEFAULT_PLAYBACK_RATE = 1.0;

type SoundKey =
  | 'select'
  | 'move'
  | 'capture'
  | 'flip'
  | 'check'
  | 'win'
  | 'lose'
  | 'lowtime';

const SOUND_KEYS: readonly SoundKey[] = [
  'select',
  'move',
  'capture',
  'flip',
  'check',
  'win',
  'lose',
  'lowtime',
];

const SOUND_GAIN: Readonly<Record<SoundKey, number>> = {
  select: 0.72,
  move: 0.9,
  capture: 0.95,
  flip: 0.88,
  check: 0.85,
  win: 0.88,
  lose: 0.84,
  lowtime: 0.6,
};

interface SamplePlayOptions {
  gain?: number;
  playbackRate?: number;
}

interface WindowWithWebkitAudio extends Window {
  webkitAudioContext?: typeof AudioContext;
}

function getSoundAssetUrl(key: SoundKey): string {
  const version =
    typeof __ASSET_CONTENT_VERSION__ === 'string' && __ASSET_CONTENT_VERSION__
      ? __ASSET_CONTENT_VERSION__
      : 'dev';
  return `/assets/sounds/${key}.mp3?v=${encodeURIComponent(version)}`;
}

/** Sample-backed wooden Xiangqi sound engine using preloaded MP3 AudioBuffers. */
export class SoundEngine {
  private ctx: AudioContext | null = null;
  private readonly buffers = new Map<SoundKey, AudioBuffer>();
  private readonly loading = new Map<SoundKey, Promise<void>>();
  private muted: boolean;

  constructor() {
    this.muted = this.readStoredMute();
  }

  /** Returns whether audio playback is currently muted. */
  isMuted(): boolean {
    return this.muted;
  }

  /** Updates mute state and persists preference to localStorage. */
  setMuted(muted: boolean): void {
    this.muted = muted;
    try {
      localStorage.setItem(STORAGE_SOUND_MUTED_KEY, muted ? '1' : '0');
    } catch {
      // Ignore storage restrictions.
    }
    if (!muted) {
      this.preload();
    }
  }

  /** Toggles mute state and returns the new muted value. */
  toggleMuted(): boolean {
    this.setMuted(!this.muted);
    return this.muted;
  }

  /** Preloads and decodes all MP3 sound samples into Web Audio AudioBuffers. */
  preload(): void {
    if (typeof window === 'undefined' || typeof fetch !== 'function') {
      return;
    }
    const ctx = this.ensureContext(true);
    if (!ctx) return;
    for (const key of SOUND_KEYS) {
      if (!this.buffers.has(key) && !this.loading.has(key)) {
        void this.loadSample(ctx, key);
      }
    }
  }

  /** Plays a soft wooden fingertip touch when selecting a piece. */
  playSelect(): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    this.playSample(ctx, 'select');
  }

  /** Plays a crisp low-time countdown tick using the Lichess LowTime sample (with WebAudio synth fallback). */
  playCountdownTick(urgent = false): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    if (this.buffers.has('lowtime')) {
      this.playSample(ctx, 'lowtime', {
        gain: urgent ? 0.68 : 0.44,
        playbackRate: urgent ? 1.12 : 1.0,
      });
      return;
    }
    if (!this.loading.has('lowtime')) {
      void this.loadSample(ctx, 'lowtime');
    }
    this.playSynthCountdownTick(ctx, urgent);
  }

  private playSynthCountdownTick(ctx: AudioContext, urgent: boolean): void {
    const trigger = (): void => {
      try {
        if (ctx.state !== 'running') return;
        const now = ctx.currentTime;
        const osc = ctx.createOscillator();
        const gain = ctx.createGain();
        osc.type = 'triangle';
        osc.frequency.setValueAtTime(urgent ? 880 : 660, now);
        gain.gain.setValueAtTime(urgent ? 0.16 : 0.1, now);
        gain.gain.exponentialRampToValueAtTime(0.001, now + 0.075);
        osc.connect(gain);
        gain.connect(ctx.destination);
        osc.start(now);
        osc.stop(now + 0.08);
      } catch {
        // Ignore playback errors on closed/interrupted contexts.
      }
    };
    if (ctx.state === 'suspended') {
      void ctx.resume().then(trigger, () => {
        // Autoplay policy blocked resume until next user gesture.
      });
      return;
    }
    trigger();
  }

  /** Plays a crisp hardwood placement click ("da") for a standard move. */
  playMove(): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    this.playSample(ctx, 'move');
  }

  /** Plays a deeper, heavier wooden impact when capturing a piece. */
  playCapture(): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    this.playSample(ctx, 'capture');
  }

  /** Plays a crisp wooden flip sound when revealing a hidden Jieqi piece. */
  playFlip(): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    this.playSample(ctx, 'flip');
  }

  /**
   * Plays a soft, lower-pitched variant of the sampled wooden `select` sound
   * for tapping an illegal destination (stays silent if not yet loaded).
   */
  playInvalid(): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    this.playSample(ctx, 'select', {
      gain: INVALID_SOUND_GAIN,
      playbackRate: INVALID_PLAYBACK_RATE,
    });
  }

  /** Plays the check warning sample. */
  playCheck(): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    this.playSample(ctx, 'check');
  }

  /** Plays the victory sample on match win. */
  playWin(): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    this.playSample(ctx, 'win');
  }

  /** Plays the defeat sample on match loss. */
  playLose(): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    this.playSample(ctx, 'lose');
  }

  /** Releases AudioContext resources on teardown. */
  dispose(): void {
    if (this.ctx) {
      try {
        void this.ctx.close();
      } catch {
        // Ignore close errors.
      }
      this.ctx = null;
    }
    this.buffers.clear();
    this.loading.clear();
  }

  private readStoredMute(): boolean {
    try {
      return localStorage.getItem(STORAGE_SOUND_MUTED_KEY) === '1';
    } catch {
      return false;
    }
  }

  private ensureContext(allowWhenMuted = false): AudioContext | null {
    if ((!allowWhenMuted && this.muted) || typeof window === 'undefined') {
      return null;
    }
    if (!this.ctx) {
      try {
        const AudioCtx =
          window.AudioContext ||
          (window as WindowWithWebkitAudio).webkitAudioContext;
        if (!AudioCtx) {
          return null;
        }
        this.ctx = new AudioCtx();
      } catch {
        return null;
      }
    }
    if (!allowWhenMuted && this.ctx.state === 'suspended') {
      void this.ctx.resume().catch(() => {
        // Autoplay policy blocked resume until next user gesture.
      });
    }
    return this.ctx;
  }

  private async loadSample(ctx: AudioContext, key: SoundKey): Promise<void> {
    if (this.buffers.has(key)) {
      return;
    }
    const existing = this.loading.get(key);
    if (existing) {
      return existing;
    }
    const task = (async () => {
      try {
        const resp = await fetch(getSoundAssetUrl(key));
        if (!resp.ok) {
          return;
        }
        const arrayBuf = await resp.arrayBuffer();
        const decoded = await ctx.decodeAudioData(arrayBuf.slice(0));
        if (this.ctx === ctx) {
          this.buffers.set(key, decoded);
        }
      } catch {
        // Transient network or decode failure: allow automatic retry on next gesture/preload.
      } finally {
        this.loading.delete(key);
      }
    })();
    this.loading.set(key, task);
    return task;
  }

  private playSample(
    ctx: AudioContext,
    key: SoundKey,
    opts?: SamplePlayOptions,
  ): void {
    if (!this.buffers.has(key) && !this.loading.has(key)) {
      void this.loadSample(ctx, key);
    }
    const buffer = this.buffers.get(key);
    if (!buffer) {
      return;
    }
    const targetGain = opts?.gain ?? SOUND_GAIN[key];
    const targetRate = opts?.playbackRate ?? DEFAULT_PLAYBACK_RATE;
    const startPlayback = (): void => {
      try {
        if (ctx.state !== 'running') {
          return;
        }
        const source = ctx.createBufferSource();
        source.buffer = buffer;
        source.playbackRate.setValueAtTime(targetRate, ctx.currentTime);
        const gain = ctx.createGain();
        gain.gain.setValueAtTime(targetGain, ctx.currentTime);
        source.connect(gain);
        gain.connect(ctx.destination);
        source.start(0);
      } catch {
        // Ignore playback errors on closed/interrupted contexts.
      }
    };
    if (ctx.state === 'suspended') {
      void ctx.resume().then(startPlayback, () => {
        // Autoplay policy blocked resume until next user gesture.
      });
      return;
    }
    startPlayback();
  }
}

/** Shared singleton wooden sound engine for the web client. */
export const soundEngine = new SoundEngine();
