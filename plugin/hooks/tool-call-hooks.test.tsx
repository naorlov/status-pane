import { expect, test } from 'claude-code/testing'
import type { On } from 'claude-code/testing'

const DIR = '/home/.local/state/pitwall/home-proj/abc'
const REQUEST = '@3 ("Write the code") use a dataclass'

const missing = (path: string) => new Error(`ENOENT: ${path}`)

// The session abc's files, kept in `files`; each hook here stands for the engine.
function sessionWithFiles(on: On, files: Map<string, string>, env: Record<string, string> = {}): void {
  on('env.get', (_, e) => ({ value: ({ HOME: '/home', ...env } as Record<string, string | undefined>)[e.name] }))
  on('session.info', () => ({ value: { transcriptPath: '/home/.claude/projects/p/abc.jsonl' } as never }))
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
  on('tool.run', () => ({ result: { stdout: 'ok', stderr: '', interrupted: false } as never }))
}

test('a request queued while a tool runs reaches Claude with its result and counts as delivered', async ($, on) => {
  const files = new Map([[`${DIR}/status.md`, '# Goal\nG\n'], [`${DIR}/inbox`, `${REQUEST}\n`]])
  sessionWithFiles(on, files)
  const ran = await $.tool.call({ tool: 'Bash', command: 'ls', tool_use_id: 't1' })
  expect(ran.context?.join('\n')).toBe(`The user queued these requests in the pitwall pane:\n${REQUEST}`)
  expect(files.has(`${DIR}/inbox`)).toBe(false)
  expect(files.get(`${DIR}/delivered`)).toBe(`${REQUEST}\n`)

  const ui = await $.ui.mount({
    plugin: 'pitwall-inbox',
    surface: 'terminal',
    component: 'ToolResult',
    props: { tool_use_id: 't1', tool: 'Bash', output: { stdout: 'ok', stderr: '', interrupted: false }, isErrored: false },
  })
  expect((await ui.find({ type: 'Text', text: /▷/ }))?.text).toBe('▷ @3 use a dataclass')
  expect((await ui.find({ type: 'Text', text: /Write the code/ }))?.text).toBe('@3 Write the code')
  await ui.unmount()
})

test('in a Claude the pitwall pane started, which types requests into its input, a tool result leaves the inbox', async ($, on) => {
  const files = new Map([[`${DIR}/status.md`, '# Goal\nG\n'], [`${DIR}/inbox`, `${REQUEST}\n`]])
  sessionWithFiles(on, files, { PITWALL_PANE_PASTES_REQUESTS: '1' })
  const ran = await $.tool.call({ tool: 'Bash', command: 'ls', tool_use_id: 't1' })
  expect(ran.context?.join('\n') ?? '').not.toContain(REQUEST)
  expect(files.get(`${DIR}/inbox`)).toBe(`${REQUEST}\n`)
})

test('with nothing queued, a tool result is left as it was', async ($, on) => {
  sessionWithFiles(on, new Map([[`${DIR}/status.md`, '# Goal\nG\n']]))
  const ran = await $.tool.call({ tool: 'Bash', command: 'ls' })
  expect(ran.context ?? []).toEqual([])
})

test('a pause asked for in the pane ends the turn after the running call and marks the session paused', async ($, on) => {
  const files = new Map([[`${DIR}/status.md`, '# Goal\nG\n'], [`${DIR}/pause`, '']])
  sessionWithFiles(on, files)
  const ran = await $.tool.call({ tool: 'Bash', command: 'ls' })
  expect(ran.isEnd).toBe(true)
  expect(files.has(`${DIR}/pause`)).toBe(false)
  expect(files.has(`${DIR}/paused`)).toBe(true)
})

test("a subagent's tool call leaves the requests and the pause for the main Claude", async ($, on) => {
  const files = new Map([[`${DIR}/status.md`, '# Goal\nG\n'], [`${DIR}/inbox`, `${REQUEST}\n`], [`${DIR}/pause`, '']])
  sessionWithFiles(on, files)
  const ran = await $.tool.call({ tool: 'Bash', command: 'ls', agentId: 'reviewer' })
  expect(ran.context ?? []).toEqual([])
  expect(ran.isEnd).not.toBe(true)
  expect(files.get(`${DIR}/inbox`)).toBe(`${REQUEST}\n`)
  expect(files.has(`${DIR}/pause`)).toBe(true)
})

test("a plan or an artifact the session writes in its project becomes its own, unless another session's already", async ($, on) => {
  const project = '/home/.local/state/pitwall/home-proj'
  const files = new Map([[`${DIR}/status.md`, '# Goal\nG\n'], [`${project}/artifacts/merge.owner`, 'other\n']])
  sessionWithFiles(on, files)
  await $.tool.call({ tool: 'Write', file_path: `${project}/plans/cache.md`, content: '# Cache\n' })
  await $.tool.call({ tool: 'Write', file_path: `${project}/artifacts/merge.md`, content: '# Merge\n' })
  await $.tool.call({ tool: 'Write', file_path: '/home/.local/state/pitwall/elsewhere/plans/cache.md', content: '# Cache\n' })
  expect(files.get(`${project}/plans/cache.owner`)).toBe('abc\n')
  expect(files.get(`${project}/artifacts/merge.owner`)).toBe('other\n')
  expect(files.has('/home/.local/state/pitwall/elsewhere/plans/cache.owner')).toBe(false)
})

test('a session from before session folders has its requests delivered from <id>.inbox', async ($, on) => {
  const prefix = '/home/.local/state/pitwall/abc'
  const files = new Map([[`${prefix}.md`, '# Goal\nG\n'], [`${prefix}.inbox`, `${REQUEST}\n`]])
  sessionWithFiles(on, files)
  const ran = await $.tool.call({ tool: 'Bash', command: 'ls', tool_use_id: 't1' })
  expect(ran.context?.join('\n')).toBe(`The user queued these requests in the pitwall pane:\n${REQUEST}`)
  expect(files.get(`${prefix}.delivered`)).toBe(`${REQUEST}\n`)
})
