const SAMPLE_WINDOW = 100
const PAUSE = 120
const MIN_VELOCITY = 0.25
const MAX_VELOCITY = 6

export interface TouchSample {
  time: number
  y: number
}

// Speed of the finger when it lifted, in pixels per millisecond. Positive means
// the finger moved up. 0 when it was too slow, or had stopped before lifting.
// While the program redraws a lot, samples can be as rare as the frames.
export function flingVelocity(samples: TouchSample[], liftedAt: number): number {
  const last = samples[samples.length - 1]
  const previous = samples[samples.length - 2]
  if (!previous || liftedAt - last.time > PAUSE) return 0
  const first = samples.find((sample) => sample !== last && last.time - sample.time <= SAMPLE_WINDOW) ?? previous
  const elapsed = last.time - first.time
  if (elapsed <= 0) return 0
  const velocity = (first.y - last.y) / elapsed
  if (Math.abs(velocity) < MIN_VELOCITY) return 0
  return Math.max(-MAX_VELOCITY, Math.min(MAX_VELOCITY, velocity))
}

// How slowly a fling loses speed, in milliseconds. Faster ones last longer, close
// to how Android scrolls. A fling covers about velocity * decay pixels.
export function flingDecay(velocity: number): number {
  return Math.max(325, 200 * Math.abs(velocity) ** 0.74)
}

// Distance covered and remaining speed after elapsed milliseconds of slowing down.
export function flingStep(velocity: number, elapsed: number, decay: number): { distance: number; velocity: number } {
  const next = velocity * Math.exp(-elapsed / decay)
  return { distance: (velocity - next) * decay, velocity: next }
}
