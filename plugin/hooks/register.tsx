import { atom, read, update } from 'claude-code'
import type { EngineInterface, Register, ToolCallInput } from 'claude-code'
import type { SubagentFileTracking } from '../types'

const exists = ($: EngineInterface, path: string) => $.fs.stat(path).then(() => true, () => false)

// Claude Code records each running process's session in ~/.claude/sessions/<pid>.json
// (undocumented). The pitwall-gate hook takes a live pid in <session>.waiter.pid to mean
// something will deliver the inbox, so the pid of the Claude running this session stands in for pitwall-inbox-wait.
async function claudePidForSession($: EngineInterface, home: string, sessionId: string): Promise<string | undefined> {
  const dir = `${home}/.claude/sessions`
  for (const entry of await $.fs.list(dir)) {
    if (!entry.name.endsWith('.json')) continue
    const record = await $.fs.read(`${dir}/${entry.name}`).then(JSON.parse, () => undefined)
    if (record?.sessionId === sessionId) return String(record.pid)
  }
  return undefined
}

// Where the pane keeps each session's files: $XDG_STATE_HOME/pitwall, by default ~/.local/state/pitwall.
async function pitwallStateDir($: EngineInterface, home: string): Promise<string> {
  return `${(await $.env.get('XDG_STATE_HOME')) || `${home}/.local/state`}/pitwall`
}

// A session's files: in its folder, <state dir>/<project>/<session id>/, as status.md, inbox and so
// on, with its project's plans and artifacts beside it; or, from before session folders, side by
// side in the state dir as <session id>.md, <session id>.inbox and so on.
type SessionFiles = { file: (name: string) => string; projectDir?: string }

// Each session's folder once found: a session stays in its folder unless the user moves it.
const sessionFolders = new Map<string, string>()

// The session's files; none without a status file.
async function findSessionFiles($: EngineInterface, home: string, sessionId: string): Promise<SessionFiles | undefined> {
  const stateDir = await pitwallStateDir($, home)
  const inFolder = (folder: string): SessionFiles => ({
    file: name => `${folder}/${name}`,
    projectDir: folder.slice(0, folder.lastIndexOf('/')),
  })
  const known = sessionFolders.get(sessionId)
  if (known && (await exists($, `${known}/status.md`))) return inFolder(known)
  for (const entry of await $.fs.list(stateDir).catch(() => [])) {
    const folder = `${stateDir}/${entry.name}/${sessionId}`
    if (await exists($, `${folder}/status.md`)) {
      sessionFolders.set(sessionId, folder)
      return inFolder(folder)
    }
  }
  const prefix = `${stateDir}/${sessionId}`
  return (await exists($, `${prefix}.md`)) ? { file: name => `${prefix}.${name}` } : undefined
}

// A Claude the pitwall pane started itself has the user's requests typed into its input by the pane.
const panePastesRequests = async ($: EngineInterface) => (await $.env.get('PITWALL_PANE_PASTES_REQUESTS')) === '1'

async function deliverInbox(
  $: EngineInterface,
  home: string,
  claudePidBySession: Map<string, string | undefined>,
  isMainTurnRunning: () => boolean | undefined,
): Promise<'delivered' | 'dropped' | 'skipped'> {
  if (await panePastesRequests($)) return 'skipped'
  const { transcriptPath } = await $.session.info()
  const sessionId = transcriptPath.split('/').pop()?.replace(/\.jsonl$/, '')
  if (!sessionId) return 'skipped'
  const files = await findSessionFiles($, home, sessionId)
  if (!files) return 'skipped'
  if (!claudePidBySession.has(sessionId)) claudePidBySession.set(sessionId, await claudePidForSession($, home, sessionId))
  const pid = claudePidBySession.get(sessionId)
  const pidFile = files.file('waiter.pid')
  // A resumed session finds the pid of the Claude that ran it before, now dead.
  if (pid && (await $.fs.read(pidFile).catch(() => '')).trim() !== pid) await $.fs.write(pidFile, pid)
  // Take requests only when Claude reads them at once; mid-turn, the Stop hook hands them over.
  // A running background agent keeps the session busy after Claude's own turn ends, so go by
  // Claude's turns, and by the session being idle only until a turn of Claude's has been heard.
  const status = (await $.session.info()).state?.status
  if (status === 'waiting' || (isMainTurnRunning() ?? status !== 'idle')) return 'skipped'
  const inbox = files.file('inbox')
  const taken = `${inbox}.taken`
  const size = await $.fs.stat(inbox).then(s => s.size, () => 0)
  if (size === 0) return 'skipped'
  // Renaming first means a line the pane appends meanwhile lands in a fresh inbox, not lost.
  await $.fs.rename(inbox, taken)
  const takenText = await $.fs.read(taken)
  const requests = takenText.trim()
  if (requests !== '') {
    const submitResult = await $.prompt.submit({
      text: `${INBOX_PROMPT_HEADER}\n${requests}`,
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
  const deliveredPath = files.file('delivered')
  const previouslyDelivered = await $.fs.read(deliveredPath).catch(() => "")
  await $.fs.write(deliveredPath, previouslyDelivered + takenText)
  await $.fs.remove(taken)
  return 'delivered'
}

// A session's status file, in its folder in the state dir wherever $XDG_STATE_HOME puts it, or
// named by its id from before session folders.
const STATUS_FILE = /\/pitwall\/(?:[^/]+\/[0-9a-f-]{36}\/status|[0-9a-f-]{36})\.md$/

// The pitwall-request-view plugin strips this line when it draws the request.
const INBOX_PROMPT_HEADER = 'The user queued these requests in the pitwall pane:'

// The most recent status texts whose progress lines are kept, so a row drawn again runs nothing.
const MAX_KEPT_PROGRESS_LINES = 200
const progressLineCache = new Map<string, Promise<string | undefined>>()

// Top-level steps done out of the total, and the current step with its parent steps, as the viewer
// counts them: from `pitwall status --progress`. None when it can't run.
function progressLine($: EngineInterface, status: string): Promise<string | undefined> {
  let line = progressLineCache.get(status)
  if (line === undefined) {
    line = $.env
      .get('HOME')
      .then(home => $.process.run([`${home}/.claude/bin/pitwall`, 'status', '--progress'], { stdin: status, timeoutMs: 5000 }))
      .then(ran => (ran.exitCode === 0 ? ran.stdout.trim() || undefined : undefined), () => undefined)
    progressLineCache.set(status, line)
    if (progressLineCache.size > MAX_KEPT_PROGRESS_LINES) progressLineCache.delete(progressLineCache.keys().next().value!)
  }
  return line
}

type EditOutput = { originalFile?: string; oldString: string; newString: string; replaceAll?: boolean }

// The file as an edit left it: the tool's output carries the file before the edit, not after.
function editedFile(output: EditOutput): string | undefined {
  if (output.originalFile == null) return undefined
  return output.replaceAll
    ? output.originalFile.split(output.oldString).join(output.newString)
    : output.originalFile.replace(output.oldString, () => output.newString)
}

// A pause can end the turn only after these: tool.run hears just the tools a hook names.
const PAUSABLE_TOOLS = ['Bash', 'Read', 'Edit', 'Write', 'Grep', 'Glob', 'Agent', 'WebFetch', 'WebSearch', 'NotebookEdit', 'Skill'] as const
// What the viewer appends to a request for Claude: the text of each @N item and the path of each pasted image.
const ITEM_TEXT = /(@\d+) \("(.*?)"\)/g
const IMAGE_PATH = /(\[Image #\d+\]) \([^)]*\)/g
// The most recent calls whose results carried requests, kept to draw the requests under them.
const MAX_CALLS_WITH_DRAWN_REQUESTS = 50

// The requests handed to Claude with each tool call's result, by the call's tool_use_id.
const requestsByCall = atom({ plugin: 'pitwall-inbox', key: 'requestsByCall' } as const, {}, { shape: 'requests-by-call-1' })

// A subagent's own status file, agents/<name>.md in the session's folder, or <session id>.agents/<name>.md
// from before session folders, as its brief names it.
const HANDED_OVER_FILE = /(?:~|\/)[^\s'"`]*\/pitwall\/(?:[^\s'"`/]+\/[0-9a-f-]{36}\/agents|[0-9a-f-]{36}\.agents)\/[A-Za-z0-9][A-Za-z0-9._-]*\.md/
// Tools that only read, so a call of one leaves a subagent's file as up to date as it was.
const READ_ONLY_TOOLS = new Set(['Read', 'Grep', 'Glob'])
// The most recent subagents handed a step, kept to check their files when they stop.
const MAX_HANDED_OVER_FILES = 50

const subagentFileTracking = atom({ plugin: 'pitwall-inbox', key: 'subagentFileTracking' } as const, {}, { shape: 'subagent-file-tracking-1' })

// Records when a subagent handed a step last worked, or last wrote its file, so its stop can tell
// whether the file is behind.
async function noteHandedOverWork($: EngineInterface, agentId: string, call: ToolCallInput, failed: boolean): Promise<void> {
  const handedOver = (await read($, subagentFileTracking))[agentId]
  if (!handedOver) return
  const path = call.tool === 'Write' || call.tool === 'Edit' ? call.file_path : undefined
  const wroteItsFile = path === handedOver.file && !failed
  if (!wroteItsFile && READ_ONLY_TOOLS.has(call.tool)) return
  await update($, subagentFileTracking, files => {
    const noted = files[agentId] ?? handedOver
    const call = Math.max(noted.lastNonReadCall ?? 0, noted.lastOwnFileWriteCall ?? 0) + 1
    return { ...files, [agentId]: wroteItsFile ? { ...noted, lastOwnFileWriteCall: call } : { ...noted, lastNonReadCall: call } }
  })
}

// Why a subagent may not stop yet: its file is missing or behind its work, or reads as `pitwall status
// --stop-reasons` says it may not.
async function subagentStopReasons(
  $: EngineInterface,
  home: string,
  { file, lastNonReadCall, lastOwnFileWriteCall }: SubagentFileTracking[string],
): Promise<string[]> {
  const text = await $.fs.read(file).catch(() => undefined)
  if (text === undefined) return [`${file} doesn't exist: write your steps there, in the status file's format.`]
  const reasons: string[] = []
  if ((lastNonReadCall ?? 0) > (lastOwnFileWriteCall ?? 0)) reasons.push(`${file} is behind your work: rewrite it with Write or Edit so its steps match where things stand.`)
  const ran = await $.process
    .run([`${home}/.claude/bin/pitwall`, 'status', '--stop-reasons'], { stdin: text, timeoutMs: 5000 })
    .catch(() => undefined)
  if (ran?.exitCode === 0) reasons.push(...ran.stdout.split('\n').filter(line => line.trim() !== ''))
  return reasons
}

// This session's id, and its files; none without a status file.
async function thisSession($: EngineInterface): Promise<{ id: string; files: SessionFiles } | undefined> {
  const home = await $.env.get('HOME')
  const id = (await $.session.info()).transcriptPath.split('/').pop()?.replace(/\.jsonl$/, '')
  if (!home || !id) return undefined
  const files = await findSessionFiles($, home, id)
  return files && { id, files }
}

// A plan or an artifact of a project, by its folder: the project's, its kind, whether archived, and its name.
const PROJECT_DOCUMENT = /^(.*)\/(plans|artifacts)\/(archive\/)?([A-Za-z0-9][A-Za-z0-9._-]*)\.md$/

// A plan or an artifact the session or one of its subagents writes in its project, and no session
// owns yet, becomes the session's: <name>.owner beside it names it, and comments on it go to its agent.
async function claimDocument($: EngineInterface, session: { id: string; files: SessionFiles }, path: string): Promise<void> {
  const [, projectDir, kind, archived, name] = path.match(PROJECT_DOCUMENT) ?? []
  if (!projectDir || projectDir !== session.files.projectDir || (archived && kind !== 'artifacts')) return
  const ownerFile = `${projectDir}/${kind}/${name}.owner`
  if (!(await exists($, ownerFile))) await $.fs.write(ownerFile, `${session.id}\n`)
}

// Takes the queued requests and records them as delivered; empty when none are queued.
async function takeInbox($: EngineInterface, files: SessionFiles): Promise<string> {
  const inbox = files.file('inbox')
  const taken = `${inbox}.taken`
  if ((await $.fs.stat(inbox).then(s => s.size, () => 0)) === 0) return ''
  if (!(await $.fs.rename(inbox, taken).then(() => true, () => false))) return ''
  const takenText = await $.fs.read(taken)
  const delivered = files.file('delivered')
  await $.fs.write(delivered, (await $.fs.read(delivered).catch(() => '')) + takenText)
  await $.fs.remove(taken)
  return takenText.trim()
}

export const register: Register = on => {
  // A brief that names a file under <session id>.agents/ hands the subagent a step: it keeps that file.
  on('agent.spawn', async ($, e, next) => {
    const spawned = await next(e)
    const named = e.prompt.match(HANDED_OVER_FILE)?.[0]
    const home = await $.env.get('HOME')
    if (spawned.deny !== undefined || !spawned.agentId || !named || !home) return spawned
    const file = named.replace(/^~/, home)
    const agentId = spawned.agentId
    await update($, subagentFileTracking, files => Object.fromEntries([...Object.entries(files), [agentId, { file }]].slice(-MAX_HANDED_OVER_FILES)))
    return spawned
  })
  // A subagent handed a step stops only with its file up to date and agreeing with itself, as the Stop hook holds Claude to the status file.
  on('classic.SubagentStop', async ($, e, next) => {
    const stopped = await next(e)
    const handedOver = (await read($, subagentFileTracking))[e.agent_id]
    const home = await $.env.get('HOME')
    if (stopped.block !== undefined || e.stop_hook_active || !handedOver || !home) return stopped
    const reasons = await subagentStopReasons($, home, handedOver)
    if (reasons.length === 0) return stopped
    return { ...stopped, block: `Before you stop, bring your file up to date:\n- ${reasons.join('\n- ')}` }
  })
  // Requests queued while Claude works reach it with the next tool result, not when the turn ends.
  on('tool.call', async ($, e, next) => {
    const ran = await next(e)
    if (e.agentId && ran.deny === undefined) await noteHandedOverWork($, e.agentId, e, ran.isError === true)
    if (ran.deny !== undefined || ran.isError) return ran
    const session = await thisSession($)
    if (session && (e.tool === 'Write' || e.tool === 'Edit')) await claimDocument($, session, e.file_path)
    // A subagent's call has an agentId; requests are for the main Claude, who would never see them there.
    if (e.agentId) return ran
    const requests = session && !(await panePastesRequests($)) ? await takeInbox($, session.files) : ''
    if (!requests) return ran
    const callId = e.tool_use_id
    if (callId) await update($, requestsByCall, byCall => Object.fromEntries([...Object.entries(byCall), [callId, requests]].slice(-MAX_CALLS_WITH_DRAWN_REQUESTS)))
    return { ...ran, context: [...(ran.context ?? []), `${INBOX_PROMPT_HEADER}\n${requests}`] }
  })
  // A pause asked for in the pane ends the turn after the tool call that is running; the pane then shows it paused.
  for (const tool of PAUSABLE_TOOLS) {
    // Typed as one tool so a single overload applies; the hook reads nothing of the tool's own.
    on('tool.run', { tool: tool as 'Bash' }, async ($, e, next) => {
      const ran = await next(e)
      if (ran.deny !== undefined || ran.isError || e.agentId) return ran
      const files = (await thisSession($))?.files
      if (!files || !(await $.fs.rename(files.file('pause'), files.file('paused')).then(() => true, () => false))) return ran
      return { ...ran, isEnd: true }
    })
  }
  // A request handed over with a tool's result shows under that result, as typed, with each @N's item text dimmed.
  on('ui.render', { component: 'ToolResult' }, async ($, e, next) => {
    const row = await next(e)
    const requests = (await read($, requestsByCall))[e.props.tool_use_id]
    if (!requests) return row
    const { Box, Text } = $.ui.resolve(e)
    return (
      <Box flexDirection="column">
        {row}
        {requests.split('\n').map((request, i) => (
          <Box key={String(i)} flexDirection="column">
            <Text wrap="wrap">▷ {request.replace(ITEM_TEXT, '$1').replace(IMAGE_PATH, '$1')}</Text>
            {[...request.matchAll(ITEM_TEXT)].map(([, reference, itemText]) => (
              <Box key={reference} paddingLeft={2} flexDirection="row">
                <Text dimColor>↳ </Text>
                <Text dimColor wrap="wrap">
                  {reference} {itemText}
                </Text>
              </Box>
            ))}
          </Box>
        ))}
      </Box>
    )
  })
  // A status update shows as one tool-like line with the progress and the current step, not the whole diff; ctrl+o still shows all.
  for (const tool of ['Write', 'Edit'] as const) {
    on('ui.render', { component: 'ToolUse', props: { tool } }, async ($, e, next) => {
      const input = e.props.input as { file_path?: string; content?: string }
      if (e.props.isExpanded || e.props.isErrored || !STATUS_FILE.test(input.file_path ?? '')) return next(e)
      // An edit's progress is known only once it has run.
      const status = tool === 'Write' ? input.content ?? '' : e.props.output ? editedFile(e.props.output as EditOutput) : undefined
      const progress = status === undefined ? undefined : await progressLine($, status)
      const { Text } = $.ui.resolve(e)
      return (
        <Text wrap="truncate-end">
          ● <Text bold>Status</Text>{progress === undefined ? '' : <Text dimColor> {progress}</Text>}
        </Text>
      )
    })
  }
  on('ui.render', { component: 'ToolResult', props: { tool: 'Edit' } }, ($, e, next) => {
    const output = e.props.output as { filePath?: string } | undefined
    if (e.props.isExpanded || e.props.isErrored || !STATUS_FILE.test(output?.filePath ?? '')) return next(e)
    const { Box } = $.ui.resolve(e)
    return <Box />
  })
  on('ui.render', { component: 'ToolResult', props: { tool: 'Write' } }, ($, e, next) => {
    const output = e.props.output as { filePath?: string } | undefined
    if (e.props.isExpanded || e.props.isErrored || !STATUS_FILE.test(output?.filePath ?? '')) return next(e)
    const { Box } = $.ui.resolve(e)
    return <Box />
  })
  // After Esc, the engine drops plugin prompts until the user's next turn starts, so don't retry before then.
  let promptsBlockedUntilNextTurn = false
  let turnsStarted = 0
  // Unknown until this module hears a turn of Claude's start or end.
  let isMainTurnRunning: boolean | undefined
  // A subagent's turns, a background one's included, fire these too, with its agentId.
  on('turn.start', ($, e, next) => {
    if (e.agentId === undefined) {
      isMainTurnRunning = true
      turnsStarted += 1
      promptsBlockedUntilNextTurn = false
    }
    return next(e)
  })
  // It fires after the Stop hooks, so a turn they send back to work still counts as running.
  on('turn.complete', ($, e, next) => {
    if (e.agentId === undefined) isMainTurnRunning = false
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
      deliverInbox($, home, claudePidBySession, () => isMainTurnRunning)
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
