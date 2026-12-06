import type { Register } from 'claude-code'

// Claude Code skips a plugin's own hooks on the events its actions raise, so the plugin that
// submits a pane request cannot redraw its row; this one does it from outside.
const INBOX_PLUGIN_NAME = 'status-pane-inbox'
const INBOX_PROMPT_HEADER = 'The user queued these requests in the status pane:'

// What the viewer appends to a request for Claude: the text of each @N item and the path of each pasted image.
const ITEM_TEXT = /(@\d+) \(".*?"\)/g
const IMAGE_PATH = /(\[Image #\d+\]) \([^)]*\)/g

export const register: Register = on => {
  // A request from the pane shows as typed; Claude still reads the header, item texts and image paths.
  // Rewritten even when isExpanded is set, because the host sets it for any short prompt, not only after ctrl+o.
  // The origin is checked here because a props matcher on the nested `origin` does not match.
  on('ui.render', { component: 'UserMessage' }, ($, e, next) => {
    const { origin } = e.props
    if (origin.kind !== 'plugin' || origin.name !== INBOX_PLUGIN_NAME) return next(e)
    const text = e.props.text
      .replace(`${INBOX_PROMPT_HEADER}\n`, '')
      .replace(ITEM_TEXT, '$1')
      .replace(IMAGE_PATH, '$1')
    return next({ ...e, props: { ...e.props, text } })
  })
}
