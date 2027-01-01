import * as main from '../../bindings/tmiix/models'

// The options of ssh that take a value.
const VALUE_OPTIONS = 'BbcDEeFIiJLlmOoPpQRSWw'
// Options that make no difference to the saved server.
const IGNORED_OPTIONS = '46CkqTtvx'

function parsePort(value: string): number {
  const port = Number(value)
  if (!Number.isInteger(port) || port <= 0 || port > 65535) throw new Error('invalid ssh port')
  return port
}

/** Reads a server from an ssh command. It throws for anything that tmiix cannot
 * save, rather than connect in another way than the command would. */
export function parseSSHCommand(input: string): main.SSHServer {
  const tokens = splitShellWords(input.trim())
  if (tokens.length === 0) {
    throw new Error('enter an ssh command')
  }
  if (tokens[0] !== 'ssh') {
    throw new Error('command must start with ssh')
  }

  let user = ''
  let port = 0
  let identityFile = ''
  let target = ''

  // Like ssh, keep the first value of an option that is given twice.
  const setOption = (option: string, value: string) => {
    if (option === 'p') {
      port ||= parsePort(value)
    } else if (option === 'i') {
      identityFile ||= value
    } else if (option === 'l') {
      user ||= value
    } else if (option === 'o') {
      const [, key, setting] = value.match(/^\s*(\w+)(?:\s*=\s*|\s+)(.*)$/) ?? []
      switch (key?.toLowerCase()) {
        case 'port':
          port ||= parsePort(setting)
          break
        case 'user':
          user ||= setting
          break
        case 'identityfile':
          identityFile ||= setting
          break
        default:
          throw new Error(`ssh option -o ${value} is not supported`)
      }
    } else {
      throw new Error(`ssh option -${option} is not supported`)
    }
  }

  let onlyTarget = false
  for (let i = 1; i < tokens.length; i += 1) {
    const token = tokens[i]
    if (onlyTarget || !token.startsWith('-')) {
      if (target) throw new Error('a command to run on the server is not supported')
      target = token
      user ||= token.slice(0, Math.max(token.lastIndexOf('@'), 0))
      continue
    }
    if (token === '--') {
      onlyTarget = true
      continue
    }
    // Options can share a dash, and a value can follow without a space.
    for (let j = 1; j < token.length; j += 1) {
      const option = token[j]
      if (VALUE_OPTIONS.includes(option)) {
        let value = token.slice(j + 1)
        if (!value) {
          i += 1
          value = tokens[i] ?? ''
        }
        if (!value) throw new Error(`missing value for -${option}`)
        setOption(option, value)
        break
      }
      if (!IGNORED_OPTIONS.includes(option)) throw new Error(`ssh option -${option} is not supported`)
    }
  }

  if (!target) {
    throw new Error('ssh target is required')
  }

  const host = target.slice(target.lastIndexOf('@') + 1).trim()
  if (!host) {
    throw new Error('ssh host is required')
  }

  return main.SSHServer.createFrom({
    name: host,
    host,
    user: user.trim(),
    port,
    identityFile: identityFile.trim(),
  })
}

function splitShellWords(input: string): string[] {
  const out: string[] = []
  let current = ''
  let quote: "'" | '"' | null = null

  for (let i = 0; i < input.length; i += 1) {
    const char = input[i]
    if (quote) {
      if (char === quote) {
        quote = null
      } else if (char === '\\' && quote === '"' && i + 1 < input.length) {
        current += input[i + 1]
        i += 1
      } else {
        current += char
      }
      continue
    }
    if (char === "'" || char === '"') {
      quote = char
      continue
    }
    if (/\s/.test(char)) {
      if (current) {
        out.push(current)
        current = ''
      }
      continue
    }
    if (char === '\\' && i + 1 < input.length) {
      current += input[i + 1]
      i += 1
      continue
    }
    current += char
  }

  if (quote) {
    throw new Error('unterminated quote')
  }
  if (current) out.push(current)
  return out
}
