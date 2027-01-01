import { beforeEach, expect, it } from 'bun:test'
import { AddSSHServer } from '../../bindings/tmiix/app'
import type * as main from '../../bindings/tmiix/models'
import { servers$ } from './servers'
import { addServerFromCommand } from './sidebar'
import { resolveConfirm, ui$ } from './ui'

const add = AddSSHServer as unknown as ReturnType<typeof import('bun:test').mock>
const saved = { name: 'host', host: 'host', user: 'me', port: 2222, color: 'red' } as main.SSHServer
const alias = { name: 'alias', host: '10.0.0.1', user: 'me', port: 22, fromConfig: true } as main.SSHServer

beforeEach(() => {
  add.mockClear()
  servers$.items.set([saved])
  servers$.configHosts.set([alias])
})

it('connects to a saved server instead of replacing it', async () => {
  await addServerFromCommand('ssh host')
  await addServerFromCommand('ssh me@host -p 2222')
  expect(add).not.toHaveBeenCalled()
  expect(ui$.confirm.open.peek()).toBe(false)
})

it('asks before replacing a saved server', async () => {
  for (const replace of [false, true]) {
    const added = addServerFromCommand('ssh other@host')
    expect(ui$.confirm.open.peek()).toBe(true)
    resolveConfirm(replace)
    await added
    expect(add).toHaveBeenCalledTimes(replace ? 1 : 0)
  }
})

it('keeps options given with a config host', async () => {
  await addServerFromCommand('ssh alias')
  expect(add.mock.calls[0][0]).toMatchObject({ name: 'alias', fromConfig: true })
  await addServerFromCommand('ssh alias -p 2200')
  expect(add.mock.calls[1][0]).toMatchObject({ host: 'alias', port: 2200 })
  expect(add.mock.calls[1][0].fromConfig).toBeFalsy()
})
