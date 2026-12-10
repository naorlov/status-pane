import { expect, mock, test } from 'claude-code/testing'
import type { On } from 'claude-code'

const DIR = '/home/.local/state/pitwall/home-proj/abc'
const REQUEST = 'use a dataclass'

const missing = (path: string) => new Error(`ENOENT: ${path}`)

// The session abc, busy as a running background agent keeps it, with its files in `files`; each hook here stands for the engine.
function busySessionWithFiles(on: On, files: Map<string, string>, submitted: string[], env: Record<string, string> = {}): void {
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  on('turn.start', (_, e) => ({ turnId: e.turnId }))
  on('turn.complete', (_, e) => ({ text: e.answer }))
  on('env.get', (_, e) => ({ value: ({ HOME: '/home', ...env } as Record<string, string | undefined>)[e.name] }))
  on('session.info', () => ({ value: { transcriptPath: '/home/.claude/projects/p/abc.jsonl', state: { status: 'busy' } } as never }))
  on('fs.list', (_, e) => {
    const names = new Set([...files.keys()].filter(path => path.startsWith(`${e.path}/`)).map(path => path.slice(e.path.length + 1).split('/')[0]))
    return { value: [...names].map(name => ({ name, kind: 'dir' })) as never }
  })
  on('fs.stat', (_, e) => {
    const text = files.get(e.path)
    if (text === undefined) throw missing(e.path)
    return { value: { size: text.length, kind: 'file' } as never }
  })
  on('fs.read', (_, e) => {
    const text = files.get(e.path)
    if (text === undefined) throw missing(e.path)
    return { value: text }
  })
  on('fs.write', (_, e) => {
    files.set(e.path, e.text)
    return { value: undefined }
  })
  on('fs.rename', (_, e) => {
    const text = files.get(e.from)
    if (text === undefined) throw missing(e.from)
    files.delete(e.from)
    files.set(e.to, text)
    return { value: undefined }
  })
  on('fs.remove', (_, e) => {
    files.delete(e.path)
    return { value: undefined }
  })
  on('prompt.submit', (_, e) => {
    submitted.push(e.text)
    return { text: e.text }
  })
}

test("a request queued while a background agent runs is submitted once Claude's own turn ends", async ($, on) => {
  const clock = mock.clock(on)
  const files = new Map([[`${DIR}/status.md`, '# Goal\nG\n'], [`${DIR}/inbox`, `${REQUEST}\n`]])
  const submitted: string[] = []
  busySessionWithFiles(on, files, submitted)
  await $.session.start({ cwd: '/home', surface: 'terminal', isInteractive: true })
  await $.turn.start({ text: 'start a fork', turnId: 'main-1' })
  await $.turn.start({ text: 'sleep', turnId: 'fork-1', agentId: 'fork' })
  await clock.advance(1000)
  expect(submitted).toEqual([])

  await $.turn.complete({ answer: 'started', durationMs: 1, isAborted: false, turnId: 'main-1', reason: 'answer' })
  await clock.advance(1000)
  expect(submitted).toEqual([expect.stringContaining(REQUEST)])
  expect(files.has(`${DIR}/inbox`)).toBe(false)
  expect(files.get(`${DIR}/delivered`)).toBe(`${REQUEST}\n`)
})

test("until the plugin has seen a turn of Claude's, a busy session keeps the request queued", async ($, on) => {
  const clock = mock.clock(on)
  const files = new Map([[`${DIR}/status.md`, '# Goal\nG\n'], [`${DIR}/inbox`, `${REQUEST}\n`]])
  const submitted: string[] = []
  busySessionWithFiles(on, files, submitted)
  await $.session.start({ cwd: '/home', surface: 'terminal', isInteractive: true })
  await clock.advance(1000)
  expect(submitted).toEqual([])
  expect(files.get(`${DIR}/inbox`)).toBe(`${REQUEST}\n`)
})

test('in a Claude the pitwall pane started, which types requests into its input, nothing is submitted from the inbox', async ($, on) => {
  const clock = mock.clock(on)
  const files = new Map([[`${DIR}/status.md`, '# Goal\nG\n'], [`${DIR}/inbox`, `${REQUEST}\n`]])
  const submitted: string[] = []
  busySessionWithFiles(on, files, submitted, { PITWALL_PANE_PASTES_REQUESTS: '1' })
  await $.session.start({ cwd: '/home', surface: 'terminal', isInteractive: true })
  await $.turn.start({ text: 'go', turnId: 'main-1' })
  await $.turn.complete({ answer: 'done', durationMs: 1, isAborted: false, turnId: 'main-1', reason: 'answer' })
  await clock.advance(1000)
  expect(submitted).toEqual([])
  expect(files.get(`${DIR}/inbox`)).toBe(`${REQUEST}\n`)
})
