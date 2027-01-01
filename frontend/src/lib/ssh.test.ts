import { describe, expect, it } from 'bun:test'
import { parseSSHCommand } from './ssh'

function parse(command: string) {
  const { name, host, user, port, identityFile } = parseSSHCommand(command)
  return { name, host, user, port, identityFile }
}

const server = { name: 'host', host: 'host', user: 'me', port: 0, identityFile: '' }

describe('parseSSHCommand', () => {
  it('reads options before and after the host', () => {
    expect(parse('ssh me@host')).toEqual(server)
    expect(parse('ssh me@host -p 2222')).toEqual({ ...server, port: 2222 })
    expect(parse('ssh -p2222 host -l me -i "~/.ssh/my key"')).toEqual({ ...server, port: 2222, identityFile: '~/.ssh/my key' })
    expect(parse('ssh -tvp 2222 -- me@host')).toEqual({ ...server, port: 2222 })
  })

  it('reads -o settings', () => {
    expect(parse('ssh -o Port=2222 -oUser=me -o "IdentityFile ~/.ssh/a" host')).toEqual({
      ...server,
      port: 2222,
      identityFile: '~/.ssh/a',
    })
  })

  it('splits the user from the host at the last @', () => {
    expect(parse('ssh me@corp.com@host')).toEqual({ ...server, user: 'me@corp.com' })
  })

  it('keeps the first value, like ssh', () => {
    expect(parse('ssh -l me other@host')).toEqual(server)
    expect(parse('ssh me@host -l other')).toEqual(server)
    expect(parse('ssh -o Port=3 -p 4 me@host -i a -i b')).toEqual({ ...server, port: 3, identityFile: 'a' })
  })

  it.each([
    'ssh -J jump me@host',
    'ssh me@host -Jjump',
    'ssh -L 8080:localhost:80 me@host',
    'ssh -o ProxyJump=jump me@host',
    'ssh -A me@host',
    'ssh me@host uptime',
    'ssh me@host -p',
    'ssh me@host -p 70000',
    'ssh -p 22',
  ])('refuses %s', (command) => {
    expect(() => parseSSHCommand(command)).toThrow()
  })
})
