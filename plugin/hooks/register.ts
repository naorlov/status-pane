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

async function deliverInbox($: EngineInterface, home: string, claudePidBySession: Map<string, string | undefined>): Promise<'delivered' | 'dropped' | 'skipped'> {
  const { transcriptPath } = await $.session.info()
  const sessionId = transcriptPath.split('/').pop()?.replace(/\.jsonl$/, '')
  if (!sessionId) return 'skipped'
  const sessionFilePrefix = `${home}/.claude/status/${sessionId}`
  if (!(await exists($, `${sessionFilePrefix}.md`))) return 'skipped'
  if (!claudePidBySession.has(sessionId)) claudePidBySession.set(sessionId, await claudePidForSession($, home, sessionId))
  const pid = claudePidBySession.get(sessionId)
  const pidFile = `${sessionFilePrefix}.waiter.pid`
  // A resumed session finds the pid of the Claude that ran it before, now dead.
  if (pid && (await $.fs.read(pidFile).catch(() => '')).trim() !== pid) await $.fs.write(pidFile, pid)
  // Take requests only when Claude reads them at once; mid-turn, the Stop hook hands them over.
  if ((await $.session.info()).state?.status !== 'idle') return 'skipped'
  const inbox = `${sessionFilePrefix}.inbox`
  const taken = `${inbox}.taken`
  const size = await $.fs.stat(inbox).then(s => s.size, () => 0)
  if (size === 0) return 'skipped'
  // Renaming first means a line the pane appends meanwhile lands in a fresh inbox, not lost.
  await $.fs.rename(inbox, taken)
  const takenText = await $.fs.read(taken)
  const requests = takenText.trim()
  if (requests !== '') {
    const submitResult = await $.prompt.submit({
      text: `The user queued these requests in the status pane:\n${requests}`,
      asUser: true,
    })
    // After the user presses Esc, the engine drops every plugin prompt until the user's next turn starts.
    if (submitResult.drop !== undefined) {
      const appendedSinceTake = await $.fs.read(inbox).catch(() => '')
      await $.fs.write(taken, takenText + appendedSinceTake)
      await $.fs.rename(taken, inbox)
      return 'dropped'
    }
  }
  const deliveredPath = `${sessionFilePrefix}.delivered`
  const previouslyDelivered = await $.fs.read(deliveredPath).catch(() => "")
  await $.fs.write(deliveredPath, previouslyDelivered + takenText)
  await $.fs.remove(taken)
  return 'delivered'
}

export const register: Register = on => {
  // After Esc, the engine drops plugin prompts until the user's next turn starts, so don't retry before then.
  let promptsBlockedUntilNextTurn = false
  let turnsStarted = 0
  on('turn.start', ($, e, next) => {
    turnsStarted += 1
    promptsBlockedUntilNextTurn = false
    return next(e)
  })
  on('session.start', async ($, e, next) => {
    const started = await next(e)
    const home = await $.env.get('HOME')
    if (!home) return started
    let isDelivering = false
    const claudePidBySession = new Map<string, string | undefined>()
    $.clock.every(1000, () => {
      if (isDelivering || promptsBlockedUntilNextTurn) return
      isDelivering = true
      const turnsStartedBeforeDelivery = turnsStarted
      deliverInbox($, home, claudePidBySession)
        .then(outcome => {
          // If a turn started during this delivery, prompts are accepted again, so a drop it reports is out of date.
          promptsBlockedUntilNextTurn = outcome === 'dropped' && turnsStarted === turnsStartedBeforeDelivery
        })
        .finally(() => {
          isDelivering = false
        })
    })
    return started
  })
}
