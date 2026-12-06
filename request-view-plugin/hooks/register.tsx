import type { Register } from 'claude-code'

// Claude Code skips a plugin's own hooks on the events its actions raise, so the plugin that
// submits a pane request cannot redraw its row; this one does it from outside.
const INBOX_PLUGIN_NAME = 'status-pane-inbox'
const INBOX_PROMPT_HEADER = 'The user queued these requests in the status pane:'

// What the viewer appends to a request for Claude: the text of each @N item and the path of each pasted image.
const ITEM_TEXT = /(@\d+) \("(.*?)"\)/g
const IMAGE_PATH = /(\[Image #\d+\]) \([^)]*\)/g
const BOLD = /\*\*([^*]+)\*\*/g
const CODE_SPAN = /(`[^`]*`)/

// Code spans are split out first, so a literal ** inside one stays.
const withoutBoldMarkers = (text: string) =>
  text
    .split(CODE_SPAN)
    .map((part, i) => (i % 2 === 1 ? part : part.replace(BOLD, '$1')))
    .join('')

export const register: Register = on => {
  // A request from the pane shows as typed, with the text Claude received for each @N dimmed under it.
  // Rewritten even when isExpanded is set, because the host sets it for any short prompt, not only after ctrl+o.
  // The origin is checked here because a props matcher on the nested `origin` does not match.
  on('ui.render', { component: 'UserMessage' }, async ($, e, next) => {
    const { origin } = e.props
    if (origin.kind !== 'plugin' || origin.name !== INBOX_PLUGIN_NAME) return next(e)
    const request = e.props.text.replace(`${INBOX_PROMPT_HEADER}\n`, '')
    // The status file's bold markers would show as raw asterisks.
    const itemLines = [...request.matchAll(ITEM_TEXT)].map(([, reference, itemText]) => `${reference} ${withoutBoldMarkers(itemText)}`)
    const text = request.replace(ITEM_TEXT, '$1').replace(IMAGE_PATH, '$1')
    const row = await next({ ...e, props: { ...e.props, text } })
    if (itemLines.length === 0) return row
    const { Box, Text } = $.ui.resolve(e)
    return (
      <Box flexDirection="column">
        {row}
        {itemLines.map(item => (
          <Box key={item} paddingLeft={2} flexDirection="row">
            <Text dimColor>↳ </Text>
            <Text dimColor wrap="wrap">
              {item}
            </Text>
          </Box>
        ))}
      </Box>
    )
  })
}
