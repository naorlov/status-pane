import { expect, test } from 'claude-code/testing'
import type { On } from 'claude-code/testing'

const STATUS = '# Goal\nG\n\n# Steps\n- [x] Done\n- [>] Build it\n  - [x] Plan\n  - [>] Write the code\n- [ ] Ship\n'

// The pitwall binary, standing for the engine running it: the progress of the status on its stdin.
function fakePitwallBinary(on: On, ran: string[][] = []): void {
  on('env.get', (_, e) => ({ value: e.name === 'HOME' ? '/home' : undefined }))
  on('process.run', (_, e) => {
    ran.push([...e.argv])
    const done = (e.init?.stdin ?? '').includes('- [x] Ship') ? 2 : 1
    return { value: { exitCode: 0, stdout: `${done}/3 ◼ Build it › Write the code\n`, stderr: '' } as never }
  })
}

const writeRow = (file_path: string, isExpanded = false) =>
  ({
    plugin: 'pitwall-inbox',
    surface: 'terminal',
    component: 'ToolUse',
    props: { tool_use_id: 't1', tool: 'Write', input: { file_path, content: STATUS }, isRunning: false, isErrored: false, isInterrupted: false, isExpanded },
  }) as const

test('a status write shows as one line with the progress the pitwall binary counts', async ($, on) => {
  const ran: string[][] = []
  fakePitwallBinary(on, ran)
  const ui = await $.ui.mount(writeRow('/Users/u/.local/state/pitwall/github.com-u-app/0b5e8a3c-1d2f-4e6a-9b7c-8d9e0f1a2b3c/status.md'))
  expect((await ui.find({ type: 'Text' }))?.text).toBe('● Status 1/3 ◼ Build it › Write the code')
  await ui.unmount()
  expect(ran).toEqual([['/home/.claude/bin/pitwall', 'status', '--progress']])
})

test('a status write the binary cannot count shows a plain Status', async ($, on) => {
  on('env.get', (_, e) => ({ value: e.name === 'HOME' ? '/elsewhere' : undefined }))
  on('process.run', () => {
    throw new Error('ENOENT: /elsewhere/.claude/bin/pitwall')
  })
  // Another text than the other tests', whose progress is kept.
  const row = writeRow('/Users/u/.local/state/pitwall/github.com-u-app/0b5e8a3c-1d2f-4e6a-9b7c-8d9e0f1a2b3c/status.md')
  const ui = await $.ui.mount({ ...row, props: { ...row.props, input: { ...row.props.input, content: '# Steps\n- [>] Elsewhere\n' } } })
  expect((await ui.find({ type: 'Text' }))?.text).toBe('● Status')
  await ui.unmount()
})

test('an expanded status write and any other write keep their usual row', async $ => {
  for (const row of [writeRow('/Users/u/.local/state/pitwall/github.com-u-app/0b5e8a3c-1d2f-4e6a-9b7c-8d9e0f1a2b3c/status.md', true), writeRow('/Users/u/notes.md')]) {
    const ui = await $.ui.mount(row)
    expect(await ui.find({ type: 'Text', text: /Status/ })).toBeUndefined()
    await ui.unmount()
  }
})

test('a status write hides its diff', async $ => {
  const ui = await $.ui.mount({
    plugin: 'pitwall-inbox',
    surface: 'terminal',
    component: 'ToolResult',
    props: { tool_use_id: 't1', tool: 'Write', output: { filePath: '/Users/u/.local/state/pitwall/github.com-u-app/0b5e8a3c-1d2f-4e6a-9b7c-8d9e0f1a2b3c/status.md', type: 'update' }, isErrored: false },
  })
  expect(await ui.find({ type: 'Text' })).toBeUndefined()
  await ui.unmount()
})

test('a status edit shows one line with the progress after the edit', async ($, on) => {
  fakePitwallBinary(on)
  const props = { tool_use_id: 't2', tool: 'Edit', isRunning: false, isErrored: false, isInterrupted: false, isExpanded: false }
  const file_path = '/Users/u/.local/state/pitwall/github.com-u-app/0b5e8a3c-1d2f-4e6a-9b7c-8d9e0f1a2b3c/status.md'
  const input = { file_path, old_string: '- [ ] Ship', new_string: '- [x] Ship' }
  const output = { filePath: file_path, oldString: '- [ ] Ship', newString: '- [x] Ship', originalFile: STATUS, replaceAll: false }
  const ui = await $.ui.mount({ plugin: 'pitwall-inbox', surface: 'terminal', component: 'ToolUse', props: { ...props, input, output } } as const)
  expect((await ui.find({ type: 'Text' }))?.text).toBe('● Status 2/3 ◼ Build it › Write the code')
  await ui.unmount()
  const result = await $.ui.mount({ plugin: 'pitwall-inbox', surface: 'terminal', component: 'ToolResult', props: { tool_use_id: 't2', tool: 'Edit', output, isErrored: false } } as const)
  expect(await result.find({ type: 'Text' })).toBeUndefined()
  await result.unmount()
})
