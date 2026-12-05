import type { EngineInterface, Register } from 'claude-code'

const exists = ($: EngineInterface, path: string) => $.fs.stat(path).then(() => true, () => false)

// Claude Code records each running process's session in ~/.claude/sessions/<pid>.json
// (undocumented). The status-gate hook takes a live pid in <session>.waiter.pid to mean
// something will deliver the inbox, so the pid of the Claude running this session stands in for status-pane-inbox-wait.
async function claudePidForSession($: EngineInterface, home: string, sessionId: string): Promise<string | undefined> {
  const dir = `${home}/.claude/sessions`
  for (const entry of await $.fs.list(dir)) {
    if (!entry.name.endsWith('.json')) continue
    const record = await $.fs.read(`${dir}/${entry.name}`).then(JSON.parse, () => undefined)
    if (record?.sessionId === sessionId) return String(record.pid)
  }
  return undefined
}

async function deliverInbox($: EngineInterface, home: string, claudePidBySession: Map<string, string | undefined>): Promise<void> {
  const { transcriptPath } = await $.session.info()
  const sessionId = transcriptPath.split('/').pop()?.replace(/\.jsonl$/, '')
  if (!sessionId) return
  const sessionFilePrefix = `${home}/.claude/status/${sessionId}`
  if (!(await exists($, `${sessionFilePrefix}.md`))) return
  if (!claudePidBySession.has(sessionId)) claudePidBySession.set(sessionId, await claudePidForSession($, home, sessionId))
  const pid = claudePidBySession.get(sessionId)
  const pidFile = `${sessionFilePrefix}.waiter.pid`
  // A resumed session finds the pid of the Claude that ran it before, now dead.
  if (pid && (await $.fs.read(pidFile).catch(() => '')).trim() !== pid) await $.fs.write(pidFile, pid)
  // Take requests only when Claude reads them at once; mid-turn, the Stop hook hands them over.
  if ((await $.session.info()).state?.status !== 'idle') return
  const inbox = `${sessionFilePrefix}.inbox`
  const taken = `${inbox}.taken`
  const size = await $.fs.stat(inbox).then(s => s.size, () => 0)
  if (size === 0) return
  // Renaming first means a line the pane appends meanwhile lands in a fresh inbox, not lost.
  await $.fs.rename(inbox, taken)
  const requests = (await $.fs.read(taken)).trim()
  const deliveredPath = `${sessionFilePrefix}.delivered`
  const previouslyDelivered = await $.fs.read(deliveredPath).catch(() => "")
  await $.fs.write(deliveredPath, previouslyDelivered + (await $.fs.read(taken)))
  await $.fs.remove(taken)
  if (requests === '') return
  void $.prompt.submit({
    text: `The user queued these requests in the status pane:\n${requests}`,
    asUser: true,
  })
}

export const register: Register = on => {
  on('session.start', async ($, e, next) => {
    const started = await next(e)
    const home = await $.env.get('HOME')
    if (!home) return started
    let isDelivering = false
    const claudePidBySession = new Map<string, string | undefined>()
    $.clock.every(1000, () => {
      if (isDelivering) return
      isDelivering = true
      deliverInbox($, home, claudePidBySession).finally(() => {
        isDelivering = false
      })
    })
    return started
  })
}
