/**
 * Synthesized wooden Xiangqi/Jieqi sound effects powered by Web Audio API.
 *
 * Generates crisp hardwood tap, heavy capture thud, hidden-piece flip chime,
 * light selection touch, and restrained check warning without external audio
 * files. All AudioContext operations degrade silently if blocked by autoplay
 * policies or unsupported in the current environment.
 */

const STORAGE_SOUND_MUTED_KEY = 'xiangqi_sound_muted';

interface WindowWithWebkitAudio extends Window {
  webkitAudioContext?: typeof AudioContext;
}

/** Procedural wooden board & piece sound synthesizer. */
export class SoundEngine {
  private ctx: AudioContext | null = null;
  private noiseBuffer: AudioBuffer | null = null;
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
  }

  /** Toggles mute state and returns the new muted value. */
  toggleMuted(): boolean {
    this.setMuted(!this.muted);
    return this.muted;
  }

  /** Plays a soft wooden fingertip touch when selecting a piece. */
  playSelect(): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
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

  /** Plays a crisp two-stage wooden flip sound when revealing a hidden piece. */
  playReveal(captured = false): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    try {
      const now = ctx.currentTime;
      if (captured) {
        this.playCapture();
      } else {
        this.playMove();
      }
      // Crisp wooden flip snap aligned with the mid-flip animation turn.
      this.triggerWoodKnock(ctx, now + 0.14, {
        bodyFreq: 640,
        overtoneFreq: 1760,
        bodyGain: 0.16,
        clickGain: 0.16,
        decaySec: 0.075,
        filterFreq: 2400,
      });
    } catch {
      // Never throw from optional audio feedback.
    }
  }

  /** Plays a restrained resonant two-note wooden chime for check warnings. */
  playCheck(): void {
    const ctx = this.ensureContext();
    if (!ctx) return;
    try {
      const now = ctx.currentTime;
      this.triggerBellTone(ctx, now + 0.05, 587.33, 0.11, 0.22);
      this.triggerBellTone(ctx, now + 0.16, 440.0, 0.13, 0.32);
    } catch {
      // Never throw from optional audio feedback.
    }
  }

  /** Releases AudioContext resources on teardown. */
  dispose(): void {
    if (!this.ctx) return;
    try {
      void this.ctx.close();
    } catch {
      // Ignore close errors.
    }
    this.ctx = null;
    this.noiseBuffer = null;
  }

  private readStoredMute(): boolean {
    try {
      return localStorage.getItem(STORAGE_SOUND_MUTED_KEY) === '1';
    } catch {
      return false;
    }
  }

  private ensureContext(): AudioContext | null {
    if (this.muted || typeof window === 'undefined') {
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
    if (this.ctx.state === 'suspended') {
      void this.ctx.resume().catch(() => {
        // Autoplay policy blocked resume until next user gesture.
      });
    }
    return this.ctx;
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
