import { expect, test } from 'claude-code/testing'
import type { On } from 'claude-code'

const AGENT_FILE = '/home/.local/state/pitwall/home/11111111-2222-3333-4444-555555555555/agents/porter.md'
const BRIEF = 'You are a subagent. Keep your steps in ~/.local/state/pitwall/home/11111111-2222-3333-4444-555555555555/agents/porter.md.'
const IN_PROGRESS = '`Port` is still [>]: tick it [x] if it is done, or mark it [~] with a substep saying why you stopped'

const missing = (path: string) => new Error(`ENOENT: ${path}`)

// Files kept in `files`, agents spawned as agent-1, agent-2…, and `pitwall status --stop-reasons` printing
// the in-progress reason for a file with a [>] step; each hook here stands for the engine.
function engineWithFiles(on: On, files: Map<string, string>): void {
  let spawned = 0
  on('env.get', (_, e) => ({ value: e.name === 'HOME' ? '/home' : undefined }))
  on('fs.read', (_, e) => {
    const text = files.get(e.path)
    if (text === undefined) throw missing(e.path)
    return { value: text }
  })
  on('agent.spawn', () => ({ model: 'haiku', agentId: `agent-${++spawned}` }))
  on('tool.call', () => ({ result: { stdout: 'ok', stderr: '', interrupted: false } as never }))
  on('process.run', (_, e) => ({
    value: { exitCode: 0, stdout: e.argv.includes('--stop-reasons') && (e.init?.stdin ?? '').includes('- [>]') ? `${IN_PROGRESS}\n` : '', stderr: '' } as never,
  }))
  on('classic.SubagentStop', () => ({}))
}

const spawn = (prompt: string, subagentType: string) => ({
  tool_use_id: 'call-1',
  prompt,
  description: 'a step',
  subagentType,
  provider: { plugin: 'engine', tier: 'core' } as never,
  parentModel: 'haiku',
  background: true,
  fork: subagentType === 'fork',
})

const stop = (agentId: string, stopHookActive = false) => ({
  hook_event_name: 'SubagentStop' as const,
  session_id: '11111111-2222-3333-4444-555555555555',
  transcript_path: '/home/t.jsonl',
  cwd: '/home',
  agent_id: agentId,
  agent_type: 'fork',
  agent_transcript_path: '/home/a.jsonl',
  stop_hook_active: stopHookActive,
})

test('a subagent handed a step may not stop while its file is behind its work or leaves a step in progress', async ($, on) => {
  const files = new Map([[AGENT_FILE, '# Steps\n- [>] Port\n']])
  engineWithFiles(on, files)
  await $.agent.spawn(spawn(BRIEF, 'fork'))
  await $.tool.call({ tool: 'Write', file_path: AGENT_FILE, content: files.get(AGENT_FILE)!, agentId: 'agent-1' })
  await $.tool.call({ tool: 'Bash', command: 'go test ./...', agentId: 'agent-1' })
  const blocked = await $.classic.SubagentStop(stop('agent-1'))
  expect(blocked.block).toContain(`${AGENT_FILE} is behind your work`)
  expect(blocked.block).toContain(IN_PROGRESS)

  files.set(AGENT_FILE, '# Steps\n- [x] Port\n')
  await $.tool.call({ tool: 'Read', file_path: '/home/x.go', agentId: 'agent-1' })
  await $.tool.call({ tool: 'Edit', file_path: AGENT_FILE, old_string: '>', new_string: 'x', agentId: 'agent-1' })
  expect((await $.classic.SubagentStop(stop('agent-1'))).block).toBeUndefined()
})

test('a subagent with no file named in its brief, or stopping after a block, is let go', async ($, on) => {
  engineWithFiles(on, new Map())
  await $.agent.spawn(spawn('Review the diff.', 'general-purpose'))
  await $.agent.spawn(spawn(BRIEF, 'fork'))
  expect((await $.classic.SubagentStop(stop('agent-1'))).block).toBeUndefined()
  expect((await $.classic.SubagentStop(stop('agent-2'))).block).toContain(`${AGENT_FILE} doesn't exist`)
  expect((await $.classic.SubagentStop(stop('agent-2', true))).block).toBeUndefined()
})
