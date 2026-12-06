import { expect, test } from 'claude-code/testing'

test("a request from the pane shows as typed, with each @N item's text dimmed under it, even when expanded", async ($, on) => {
  let drawnText = ''
  on('ui.render', { component: 'UserMessage' }, (_, e, next) => {
    drawnText = e.props.text
    return next(e)
  })
  const ui = await $.ui.mount({
    plugin: 'status-pane-inbox',
    surface: 'terminal',
    component: 'UserMessage',
    props: {
      text: 'The user queued these requests in the status pane:\n@2 ("Pick (a) or (b)") a; see [Image #1] (/h/.claude/status/s.images/1.png)',
      origin: { kind: 'plugin', name: 'status-pane-inbox' },
      isExpanded: true,
    },
  })
  expect(drawnText).toBe('@2 a; see [Image #1]')
  expect(await ui.find({ type: 'Text', text: /@2 Pick \(a\) or \(b\)/ })).toBeDefined()
  await ui.unmount()
})

test("an item's **bold** loses its markers, but a ** inside backticks stays", async $ => {
  const ui = await $.ui.mount({
    plugin: 'status-pane-inbox',
    surface: 'terminal',
    component: 'UserMessage',
    props: {
      text: 'The user queued these requests in the status pane:\n@1 ("**Push?** after the `**` fix, see `**`") ok',
      origin: { kind: 'plugin', name: 'status-pane-inbox' },
      isExpanded: true,
    },
  })
  expect(await ui.find({ type: 'Text', text: '@1 Push? after the `**` fix, see `**`' })).toBeDefined()
  await ui.unmount()
})
