import { expect, test } from 'claude-code/testing'
import type { On } from 'claude-code/testing'

const PREFIX = '/home/.local/state/pitwall/abc'
const REQUEST = '@3 ("Write the code") use a dataclass'

const missing = (path: string) => new Error(`ENOENT: ${path}`)

// The session abc's files, kept in `files`; each hook here stands for the engine.
function sessionWithFiles(on: On, files: Map<string, string>, env: Record<string, string> = {}): void {
  on('env.get', (_, e) => ({ value: ({ HOME: '/home', ...env } as Record<string, string | undefined>)[e.name] }))
  on('session.info', () => ({ value: { transcriptPath: '/home/.claude/projects/p/abc.jsonl' } as never }))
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
  const files = new Map([[`${PREFIX}.md`, '# Goal\nG\n'], [`${PREFIX}.inbox`, `${REQUEST}\n`]])
  sessionWithFiles(on, files)
  const ran = await $.tool.call({ tool: 'Bash', command: 'ls', tool_use_id: 't1' })
  expect(ran.context?.join('\n')).toBe(`The user queued these requests in the pitwall pane:\n${REQUEST}`)
  expect(files.has(`${PREFIX}.inbox`)).toBe(false)
  expect(files.get(`${PREFIX}.delivered`)).toBe(`${REQUEST}\n`)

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
  const files = new Map([[`${PREFIX}.md`, '# Goal\nG\n'], [`${PREFIX}.inbox`, `${REQUEST}\n`]])
  sessionWithFiles(on, files, { PITWALL_PANE_PASTES_REQUESTS: '1' })
  const ran = await $.tool.call({ tool: 'Bash', command: 'ls', tool_use_id: 't1' })
  expect(ran.context?.join('\n') ?? '').not.toContain(REQUEST)
  expect(files.get(`${PREFIX}.inbox`)).toBe(`${REQUEST}\n`)
})

test('with nothing queued, a tool result is left as it was', async ($, on) => {
  sessionWithFiles(on, new Map([[`${PREFIX}.md`, '# Goal\nG\n']]))
  const ran = await $.tool.call({ tool: 'Bash', command: 'ls' })
  expect(ran.context ?? []).toEqual([])
})

test('a pause asked for in the pane ends the turn after the running call and marks the session paused', async ($, on) => {
  const files = new Map([[`${PREFIX}.md`, '# Goal\nG\n'], [`${PREFIX}.pause`, '']])
  sessionWithFiles(on, files)
  const ran = await $.tool.call({ tool: 'Bash', command: 'ls' })
  expect(ran.isEnd).toBe(true)
  expect(files.has(`${PREFIX}.pause`)).toBe(false)
  expect(files.has(`${PREFIX}.paused`)).toBe(true)
})

test("a subagent's tool call leaves the requests and the pause for the main Claude", async ($, on) => {
  const files = new Map([[`${PREFIX}.md`, '# Goal\nG\n'], [`${PREFIX}.inbox`, `${REQUEST}\n`], [`${PREFIX}.pause`, '']])
  sessionWithFiles(on, files)
  const ran = await $.tool.call({ tool: 'Bash', command: 'ls', agentId: 'reviewer' })
  expect(ran.context ?? []).toEqual([])
  expect(ran.isEnd).not.toBe(true)
  expect(files.get(`${PREFIX}.inbox`)).toBe(`${REQUEST}\n`)
  expect(files.has(`${PREFIX}.pause`)).toBe(true)
})
