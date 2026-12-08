declare module 'claude-code' {
  interface PluginState {
    'pitwall-inbox': { requestsByCall: Shaped<RequestsByCall>; subagentFileTracking: Shaped<SubagentFileTracking> }
  }
}

// Requests handed to Claude with a tool call's result, by the call's tool_use_id.
export type RequestsByCall = Record<string, string>

// By subagent id, the file a subagent handed a step keeps its steps in, and which of its tool calls, counted
// from 1, last did more than read and last wrote that file.
export type SubagentFileTracking = Record<string, { file: string; lastNonReadCall?: number; lastOwnFileWriteCall?: number }>
