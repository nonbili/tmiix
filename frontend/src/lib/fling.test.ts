import { expect, test } from 'bun:test'
import { flingDecay, flingStep, flingVelocity } from './fling'

const drag = (speed: number, until = 200) =>
  Array.from({ length: until / 10 + 1 }, (_, i) => ({ time: i * 10, y: 500 - speed * i * 10 }))

test('a quick flick keeps its direction and speed', () => {
  expect(flingVelocity(drag(1), 205)).toBeCloseTo(1)
  expect(flingVelocity(drag(-1), 205)).toBeCloseTo(-1)
  expect(flingVelocity(drag(50), 205)).toBe(6)
})

test('a slow drag or a finger that stopped does not fling', () => {
  expect(flingVelocity(drag(0.1), 205)).toBe(0)
  expect(flingVelocity(drag(1), 330)).toBe(0)
  expect(flingVelocity([{ time: 0, y: 500 }], 5)).toBe(0)
  expect(flingVelocity([], 5)).toBe(0)
})

test('a faster fling lasts longer', () => {
  expect(flingDecay(-1)).toBe(325)
  expect(flingDecay(5)).toBeGreaterThan(600)
  expect(flingDecay(-5)).toBe(flingDecay(5))
})

test('rare samples still give a speed', () => {
  expect(flingVelocity([{ time: 0, y: 500 }, { time: 130, y: 370 }], 210)).toBeCloseTo(1)
})

test('a fling covers the same distance at any frame rate', () => {
  const run = (frame: number) => {
    let velocity = 2
    let total = 0
    for (let time = 0; time < 960; time += frame) {
      const step = flingStep(velocity, frame, flingDecay(2))
      velocity = step.velocity
      total += step.distance
    }
    return total
  }
  expect(run(8)).toBeCloseTo(run(16))
  expect(run(16)).toBeGreaterThan(500)
})
