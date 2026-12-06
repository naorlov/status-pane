import { expect, test } from 'claude-code/testing'

const STATUS = '# Goal\nG\n\n# Steps\n- [x] Done\n- [>] Build it\n  - [x] Plan\n  - [>] Write the code\n- [ ] Ship\n'

const writeRow = (file_path: string, isExpanded = false) =>
  ({
    plugin: 'status-pane-inbox',
    surface: 'terminal',
    component: 'ToolUse',
    props: { tool_use_id: 't1', tool: 'Write', input: { file_path, content: STATUS }, isRunning: false, isErrored: false, isInterrupted: false, isExpanded },
  }) as const

test('a status write shows as one line with the progress and the current step with its parent steps', async $ => {
  const ui = await $.ui.mount(writeRow('/Users/u/.claude/status/abc.md'))
  expect((await ui.find({ type: 'Text' }))?.text).toBe('● Status 1/3 ◼ Build it › Write the code')
  await ui.unmount()
})

test('an expanded status write and any other write keep their usual row', async $ => {
  for (const row of [writeRow('/Users/u/.claude/status/abc.md', true), writeRow('/Users/u/notes.md')]) {
    const ui = await $.ui.mount(row)
    expect(await ui.find({ type: 'Text', text: /Status/ })).toBeUndefined()
    await ui.unmount()
  }
})

test('a status write hides its diff', async $ => {
  const ui = await $.ui.mount({
    plugin: 'status-pane-inbox',
    surface: 'terminal',
    component: 'ToolResult',
    props: { tool_use_id: 't1', tool: 'Write', output: { filePath: '/Users/u/.claude/status/abc.md', type: 'update' }, isErrored: false },
  })
  expect(await ui.find({ type: 'Text' })).toBeUndefined()
  await ui.unmount()
})

test('a status edit shows one line with the progress after the edit', async $ => {
  const props = { tool_use_id: 't2', tool: 'Edit', isRunning: false, isErrored: false, isInterrupted: false, isExpanded: false }
  const file_path = '/Users/u/.claude/status/abc.md'
  const input = { file_path, old_string: '- [ ] Ship', new_string: '- [x] Ship' }
  const output = { filePath: file_path, oldString: '- [ ] Ship', newString: '- [x] Ship', originalFile: STATUS, replaceAll: false }
  const ui = await $.ui.mount({ plugin: 'status-pane-inbox', surface: 'terminal', component: 'ToolUse', props: { ...props, input, output } } as const)
  expect((await ui.find({ type: 'Text' }))?.text).toBe('● Status 2/3 ◼ Build it › Write the code')
  await ui.unmount()
  const result = await $.ui.mount({ plugin: 'status-pane-inbox', surface: 'terminal', component: 'ToolResult', props: { tool_use_id: 't2', tool: 'Edit', output, isErrored: false } } as const)
  expect(await result.find({ type: 'Text' })).toBeUndefined()
  await result.unmount()
})
