type AudioCtxCtor = new () => AudioContext;

function audioContextCtor(): AudioCtxCtor | undefined {
  if (typeof globalThis === "undefined") return undefined;
  const g = globalThis as unknown as { AudioContext?: AudioCtxCtor; webkitAudioContext?: AudioCtxCtor };
  return g.AudioContext ?? g.webkitAudioContext;
}

/**
 * Synthesizes a looping local ringtone with WebAudio so no binary asset is
 * required. Falls back to a silent no-op when WebAudio is unavailable.
 */
export class RingtonePlayer {
  private ctx: AudioContext | null = null;
  private timer: ReturnType<typeof setInterval> | null = null;
  private readonly periodMs = 1600;

  start(): void {
    if (this.timer !== null) return;
    this.playTone();
    this.timer = setInterval(() => this.playTone(), this.periodMs);
  }

  stop(): void {
    if (this.timer !== null) clearInterval(this.timer);
    this.timer = null;
    if (this.ctx) {
      void this.ctx.close().catch(() => undefined);
      this.ctx = null;
    }
  }

  private playTone(): void {
    const Ctor = audioContextCtor();
    if (!Ctor) return;
    try {
      this.ctx ??= new Ctor();
      if (this.ctx.state === "suspended") void this.ctx.resume().catch(() => undefined);
      const now = this.ctx.currentTime;
      this.scheduleBeep(now, 880, 0.25);
      this.scheduleBeep(now + 0.32, 660, 0.25);
    } catch {
      // Autoplay policy or missing audio device; ringing is visual-only then.
    }
  }

  private scheduleBeep(startAt: number, frequency: number, duration: number): void {
    const ctx = this.ctx;
    if (!ctx) return;
    const osc = ctx.createOscillator();
    const gain = ctx.createGain();
    osc.type = "sine";
    osc.frequency.setValueAtTime(frequency, startAt);
    gain.gain.setValueAtTime(0.0001, startAt);
    gain.gain.exponentialRampToValueAtTime(0.2, startAt + 0.03);
    gain.gain.exponentialRampToValueAtTime(0.0001, startAt + duration);
    osc.connect(gain);
    gain.connect(ctx.destination);
    osc.start(startAt);
    osc.stop(startAt + duration + 0.02);
  }
}