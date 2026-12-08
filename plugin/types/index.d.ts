declare module 'claude-code' {
  interface PluginState {
    'pitwall-inbox': { requestsByCall: Shaped<RequestsByCall> }
  }
}

// Requests handed to Claude with a tool call's result, by the call's tool_use_id.
export type RequestsByCall = Record<string, string>
