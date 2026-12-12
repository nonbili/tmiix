import { beforeEach, expect, test } from 'bun:test'
import { WriteTab } from '../../bindings/tmiix/app'
import { forgetTabInput, holdTabInput, writeTab } from './tabInput'

const write = WriteTab as unknown as ReturnType<typeof import('bun:test').mock>
const written = () => write.mock.calls.map(([tab, data]) => `${tab}:${data}`)
const settle = () => new Promise((resolve) => setTimeout(resolve, 0))

beforeEach(() => write.mockClear())

test('input made together is sent together and in order', async () => {
  writeTab('a', '1')
  writeTab('a', '2')
  await settle()
  writeTab('a', '3')
  await settle()
  expect(written()).toEqual(['a:12', 'a:3'])
})

test('input waits for the switch it was made after', async () => {
  writeTab('b', 'before')
  const first = holdTabInput('b')
  writeTab('b', 'first')
  const second = holdTabInput('b')
  writeTab('b', 'second')
  writeTab('other', 'x')
  await settle()
  expect(written()).toEqual(['b:before', 'other:x'])
  await first.release(true)
  expect(written()).toEqual(['b:before', 'other:x', 'b:first'])
  await second.release(true)
  writeTab('b', 'after')
  await settle()
  expect(written().slice(3)).toEqual(['b:second', 'b:after'])
})

test('a failed switch drops only its own input', async () => {
  const first = holdTabInput('c')
  writeTab('c', 'lost')
  const second = holdTabInput('c')
  writeTab('c', 'kept')
  await first.release(false)
  await second.release(true)
  expect(written()).toEqual(['c:kept'])
})

test('a new connection gets nothing from the old one', async () => {
  const old = holdTabInput('d')
  writeTab('d', 'old')
  forgetTabInput('d')
  writeTab('d', 'new')
  await old.release(true)
  await settle()
  expect(written()).toEqual(['d:new'])
})
