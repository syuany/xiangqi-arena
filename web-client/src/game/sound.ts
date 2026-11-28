/**
 * Real-sampled Xiangqi/Jieqi sound engine powered by Web Audio API AudioBuffers,
 * with automatic procedural Web Audio synthesizer fallback when samples are
 * still loading or unavailable.
 *
 * Preloads `/assets/sounds/*.mp3?v=${__ASSET_CONTENT_VERSION__}` into decoded
 * AudioBuffers for zero-latency concurrent playback. All AudioContext
 * operations degrade silently if blocked by autoplay policies or unsupported
 * in the current environment.
 */

const STORAGE_SOUND_MUTED_KEY = 'xiangqi_sound_muted';

type SoundKey = 'select' | 'move' | 'capture' | 'flip' | 'check' | 'win' | 'lose';

const SOUND_KEYS: readonly SoundKey[] = [
  'select',
  'move',
  'capture',
  'flip',
  'check',
  'win',
  'lose',
];

const SOUND_GAIN: Record<SoundKey, number> = {
  select: 0.72,
  move: 0.9,
  capture: 0.95,
  flip: 0.88,
  check: 0.85,
  win: 0.88,
  lose: 0.84,
};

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

/** Sample-backed wooden Xiangqi sound engine with procedural fallback. */
export class SoundEngine {
  private ctx: AudioContext | null = null;
  private noiseBuffer: AudioBuffer | null = null;
  private buffers = new Map<SoundKey, AudioBuffer>();
  private loading = new Map<SoundKey, Promise<void>>();
  private failed = new Set<SoundKey>();
  private preloadStarted = false;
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
    if (this.preloadStarted || typeof window === 'undefined' || typeof fetch !== 'function') {
      return;
    }
    const ctx = this.ensureContext(true);
    if (!ctx) return;
    this.preloadStarted = true;
    for (const key of SOUND_KEYS) {
      void this.loadSample(ctx, key);
    }
  }

  /** Plays a soft wooden fingertip touch when selecting a piece. */
  playSelect(): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    if (this.playSample(ctx, 'select')) return;
    try {
      const now = ctx.currentTime;
      this.triggerWoodKnock(ctx, now, {
        bodyFreq: 520,
        overtoneFreq: 1380,
        bodyGain: 0.09,
        clickGain: 0.07,
        decaySec: 0.045,
        filterFreq: 1900,
      });
    } catch {
      // Never throw from optional audio feedback.
    }
  }

  /** Plays a crisp hardwood placement click ("da") for a standard move. */
  playMove(): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    if (this.playSample(ctx, 'move')) return;
    try {
      const now = ctx.currentTime;
      this.triggerWoodKnock(ctx, now, {
        bodyFreq: 310,
        overtoneFreq: 980,
        bodyGain: 0.24,
        clickGain: 0.22,
        decaySec: 0.085,
        filterFreq: 1650,
      });
    } catch {
      // Never throw from optional audio feedback.
    }
  }

  /** Plays a deeper, heavier wooden impact when capturing a piece. */
  playCapture(): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    if (this.playSample(ctx, 'capture')) return;
    try {
      const now = ctx.currentTime;
      this.triggerWoodKnock(ctx, now, {
        bodyFreq: 195,
        overtoneFreq: 740,
        bodyGain: 0.34,
        clickGain: 0.3,
        decaySec: 0.13,
        filterFreq: 1200,
      });
      // Subtle secondary clack of displaced piece.
      this.triggerWoodKnock(ctx, now + 0.032, {
        bodyFreq: 420,
        overtoneFreq: 1240,
        bodyGain: 0.12,
        clickGain: 0.14,
        decaySec: 0.06,
        filterFreq: 1850,
      });
    } catch {
      // Never throw from optional audio feedback.
    }
  }

  /** Plays a crisp wooden flip sound when revealing a hidden Jieqi piece. */
  playFlip(): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    if (this.playSample(ctx, 'flip')) return;
    try {
      const now = ctx.currentTime;
      this.triggerWoodKnock(ctx, now, {
        bodyFreq: 460,
        overtoneFreq: 1320,
        bodyGain: 0.15,
        clickGain: 0.16,
        decaySec: 0.05,
        filterFreq: 2100,
      });
      this.triggerWoodKnock(ctx, now + 0.045, {
        bodyFreq: 330,
        overtoneFreq: 1060,
        bodyGain: 0.22,
        clickGain: 0.2,
        decaySec: 0.08,
        filterFreq: 1750,
      });
    } catch {
      // Never throw from optional audio feedback.
    }
  }

  /** Plays a restrained resonant two-note chime for check warnings. */
  playCheck(): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    if (this.playSample(ctx, 'check')) return;
    try {
      const now = ctx.currentTime;
      this.triggerBellTone(ctx, now + 0.05, 587.33, 0.11, 0.22);
      this.triggerBellTone(ctx, now + 0.16, 440.0, 0.13, 0.32);
    } catch {
      // Never throw from optional audio feedback.
    }
  }

  /** Plays an uplifting pentatonic victory chime on match win. */
  playWin(): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    if (this.playSample(ctx, 'win')) return;
    try {
      const now = ctx.currentTime;
      this.triggerBellTone(ctx, now + 0.02, 523.25, 0.12, 0.24);
      this.triggerBellTone(ctx, now + 0.12, 659.25, 0.13, 0.26);
      this.triggerBellTone(ctx, now + 0.22, 783.99, 0.14, 0.38);
      this.triggerBellTone(ctx, now + 0.34, 1046.5, 0.15, 0.46);
    } catch {
      // Never throw from optional audio feedback.
    }
  }

  /** Plays a restrained descending cadence on match defeat. */
  playLose(): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    if (this.playSample(ctx, 'lose')) return;
    try {
      const now = ctx.currentTime;
      this.triggerBellTone(ctx, now + 0.02, 440.0, 0.11, 0.26);
      this.triggerBellTone(ctx, now + 0.16, 392.0, 0.11, 0.28);
      this.triggerBellTone(ctx, now + 0.32, 329.63, 0.12, 0.44);
    } catch {
      // Never throw from optional audio feedback.
    }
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
    this.noiseBuffer = null;
    this.buffers.clear();
    this.loading.clear();
    this.failed.clear();
    this.preloadStarted = false;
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
    if (this.buffers.has(key) || this.failed.has(key)) {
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
          if (this.ctx === ctx) {
            this.failed.add(key);
          }
          return;
        }
        const arrayBuf = await resp.arrayBuffer();
        const decoded = await ctx.decodeAudioData(arrayBuf.slice(0));
        if (this.ctx === ctx) {
          this.buffers.set(key, decoded);
        }
      } catch {
        if (this.ctx === ctx) {
          this.failed.add(key);
        }
      } finally {
        this.loading.delete(key);
      }
    })();
    this.loading.set(key, task);
    return task;
  }

  private playSample(ctx: AudioContext, key: SoundKey): boolean {
    if (!this.preloadStarted) {
      this.preload();
    } else if (!this.buffers.has(key) && !this.failed.has(key) && !this.loading.has(key)) {
      void this.loadSample(ctx, key);
    }
    const buffer = this.buffers.get(key);
    if (!buffer) {
      return false;
    }
    try {
      const source = ctx.createBufferSource();
      source.buffer = buffer;
      const gain = ctx.createGain();
      gain.gain.setValueAtTime(SOUND_GAIN[key], ctx.currentTime);
      source.connect(gain);
      gain.connect(ctx.destination);
      source.start(0);
      return true;
    } catch {
      return false;
    }
  }

  private getNoiseBuffer(ctx: AudioContext): AudioBuffer {
    if (this.noiseBuffer && this.noiseBuffer.sampleRate === ctx.sampleRate) {
      return this.noiseBuffer;
    }
    const sampleCount = Math.floor(ctx.sampleRate * 0.06);
    const buffer = ctx.createBuffer(1, sampleCount, ctx.sampleRate);
    const data = buffer.getChannelData(0);
    for (let i = 0; i < sampleCount; i++) {
      const env = Math.exp(-i / (sampleCount * 0.22));
      data[i] = (Math.random() * 2 - 1) * env;
    }
    this.noiseBuffer = buffer;
    return buffer;
  }

  private triggerWoodKnock(
    ctx: AudioContext,
    startTime: number,
    opts: {
      bodyFreq: number;
      overtoneFreq: number;
      bodyGain: number;
      clickGain: number;
      decaySec: number;
      filterFreq: number;
    },
  ): void {
    // 1. Primary hardwood body resonance (pitch drops slightly on impact).
    const bodyOsc = ctx.createOscillator();
    const bodyGainNode = ctx.createGain();
    bodyOsc.type = 'triangle';
    bodyOsc.frequency.setValueAtTime(opts.bodyFreq * 1.18, startTime);
    bodyOsc.frequency.exponentialRampToValueAtTime(
      opts.bodyFreq,
      startTime + opts.decaySec * 0.65,
    );
    bodyGainNode.gain.setValueAtTime(0.0001, startTime);
    bodyGainNode.gain.linearRampToValueAtTime(opts.bodyGain, startTime + 0.002);
    bodyGainNode.gain.exponentialRampToValueAtTime(
      0.0001,
      startTime + opts.decaySec,
    );
    bodyOsc.connect(bodyGainNode);
    bodyGainNode.connect(ctx.destination);
    bodyOsc.start(startTime);
    bodyOsc.stop(startTime + opts.decaySec + 0.01);

    // 2. Crisp upper wood overtone.
    const overtoneOsc = ctx.createOscillator();
    const overtoneGain = ctx.createGain();
    overtoneOsc.type = 'sine';
    overtoneOsc.frequency.setValueAtTime(opts.overtoneFreq, startTime);
    overtoneOsc.frequency.exponentialRampToValueAtTime(
      opts.overtoneFreq * 0.72,
      startTime + opts.decaySec * 0.5,
    );
    overtoneGain.gain.setValueAtTime(0.0001, startTime);
    overtoneGain.gain.linearRampToValueAtTime(
      opts.bodyGain * 0.42,
      startTime + 0.0015,
    );
    overtoneGain.gain.exponentialRampToValueAtTime(
      0.0001,
      startTime + opts.decaySec * 0.55,
    );
    overtoneOsc.connect(overtoneGain);
    overtoneGain.connect(ctx.destination);
    overtoneOsc.start(startTime);
    overtoneOsc.stop(startTime + opts.decaySec * 0.6 + 0.01);

    // 3. Bandpass-filtered noise transient for crisp piece-on-board tap.
    const noiseSrc = ctx.createBufferSource();
    noiseSrc.buffer = this.getNoiseBuffer(ctx);
    const filter = ctx.createBiquadFilter();
    filter.type = 'bandpass';
    filter.frequency.setValueAtTime(opts.filterFreq, startTime);
    filter.Q.setValueAtTime(2.6, startTime);
    const noiseGain = ctx.createGain();
    noiseGain.gain.setValueAtTime(opts.clickGain, startTime);
    noiseGain.gain.exponentialRampToValueAtTime(0.0001, startTime + 0.032);
    noiseSrc.connect(filter);
    filter.connect(noiseGain);
    noiseGain.connect(ctx.destination);
    noiseSrc.start(startTime);
    noiseSrc.stop(startTime + 0.04);
  }

  private triggerBellTone(
    ctx: AudioContext,
    startTime: number,
    freq: number,
    peakGain: number,
    durationSec: number,
  ): void {
    const osc = ctx.createOscillator();
    const gain = ctx.createGain();
    osc.type = 'sine';
    osc.frequency.setValueAtTime(freq, startTime);
    gain.gain.setValueAtTime(0.0001, startTime);
    gain.gain.linearRampToValueAtTime(peakGain, startTime + 0.008);
    gain.gain.exponentialRampToValueAtTime(0.0001, startTime + durationSec);
    osc.connect(gain);
    gain.connect(ctx.destination);
    osc.start(startTime);
    osc.stop(startTime + durationSec + 0.02);
  }
}

/** Shared singleton wooden sound engine for the web client. */
export const soundEngine = new SoundEngine();
