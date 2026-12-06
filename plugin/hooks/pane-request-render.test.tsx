import { expect, test } from 'claude-code/testing'

test('a request from the pane shows as typed, without the item texts and image paths it carries', async ($, on) => {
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
      isExpanded: false,
    },
  })
  expect(drawnText).toBe('The user queued these requests in the status pane:\n@2 a; see [Image #1]')
  await ui.unmount()
})
