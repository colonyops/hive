// Package chats declares the agent workspace chat operations. They are served
// on their own token-guarded MCP server, because starting a chat runs the
// workspace's command, which can bypass the agent's permission prompts.
package chats

import "github.com/colonyops/hive/internal/ops"

var Toolset = ops.Toolset{Name: "chats", MCPPath: "/mcp/chats"}

func All() []ops.Op {
	return []ops.Op{ChatList, ChatCreate, ChatUpdate, ChatStart, ChatClose, ChatDelete, ChatEnd, ChatPinPut, ChatPinDelete}
}

type ChatListIn struct {
	Workspace string `json:"workspace,omitempty" jsonschema:"Only the chats of this workspace, by its directory name as workspace_list reports it in dir. Omit for every workspace."`
}

var ChatList = ops.Spec[ChatListIn]{
	Name: "chat.list", Owner: ops.OwnerEngine, Effect: ops.EffectRead, Toolset: Toolset,
	Summary: "List agent workspace chats",
	Guidance: "List chats newest first, with each one's workspace, name, whether a terminal is running it, and pinnedAt: " +
		"the Unix time in milliseconds when it was pinned to the Code sidebar, or 0 when it is not pinned. " +
		"A workspace that does not exist is not_found.",
}

type ChatCreateIn struct {
	Workspace string `json:"workspace"           jsonschema:"The workspace directory name, as workspace_list reports it in dir."`
	Name      string `json:"name"                jsonschema:"The chat's name, shown in the Chats sidebar."`
	Prompt    string `json:"prompt,omitempty"    jsonschema:"The agent's opening message, as plain text. Omit to start the agent with no message. The workspace command must pass .Prompt to take one."`
	PinToCode bool   `json:"pinToCode,omitempty" jsonschema:"true pins the new chat to the Code sidebar, as the New chat dialog's Pin to Code does."`
}

var ChatCreate = ops.Spec[ChatCreateIn]{
	Name: "chat.create", Owner: ops.OwnerEngine, Effect: ops.EffectExec, Toolset: Toolset,
	Summary: "Start an agent workspace chat",
	Guidance: "Start a new chat in a workspace, the same launch the New chat dialog makes, and return it with its id. " +
		"It runs the workspace's command, with the workspace's MCP servers and permission settings, so a workspace whose command bypasses permissions " +
		"starts an agent that acts without asking. The chat runs in the background until someone opens it. " +
		"Unlike a scheduled chat, Hive does not frame the prompt or tell the agent to end the session. " +
		"A workspace that does not exist is not_found. A prompt for a workspace whose command has no .Prompt is invalid, and nothing starts.",
}

type ChatIn struct {
	ID string `json:"id" jsonschema:"The chat id, from chat_list or chat_create."`
}

var ChatPinPut = ops.Spec[ChatIn]{
	Name: "chat_pin.put", Owner: ops.OwnerEngine, Effect: ops.EffectWrite, Toolset: Toolset,
	Summary: "Pin a chat to the Code sidebar",
	Guidance: "Pin one chat to the Code sidebar, after the chats already pinned, and return the chat. A chat that is already pinned keeps its place. " +
		"This changes the sidebar only: it starts and stops nothing. An id that matches no chat is not_found.",
	Args: []string{"id"},
}

var ChatPinDelete = ops.Spec[ChatIn]{
	Name: "chat_pin.delete", Owner: ops.OwnerEngine, Effect: ops.EffectWrite, Toolset: Toolset,
	Summary: "Unpin a chat from the Code sidebar",
	Guidance: "Remove one chat from the Code sidebar and return the chat. A chat that is not pinned is left as it is. " +
		"The chat itself, and any terminal that runs it, stays. An id that matches no chat is not_found.",
	Args: []string{"id"},
}

type ChatUpdateIn struct {
	ID   string `json:"id"   jsonschema:"The chat id, from chat_list or chat_create."`
	Name string `json:"name" jsonschema:"The chat's new name, shown in the Chats sidebar."`
}

var ChatUpdate = ops.Spec[ChatUpdateIn]{
	Name: "chat.update", Owner: ops.OwnerEngine, Effect: ops.EffectWrite, Toolset: Toolset,
	Summary: "Rename a chat",
	Guidance: "Set a chat's name and return the chat. Its terminal keeps running under the same tmux session. " +
		"An empty name is invalid. An id that matches no chat is not_found.",
	Args: []string{"id"},
}

var ChatStart = ops.Spec[ChatIn]{
	Name: "chat.start", Owner: ops.OwnerEngine, Effect: ops.EffectExec, Toolset: Toolset,
	Summary: "Start a chat's terminal again",
	Guidance: "Make a chat run again and return it. A chat whose terminal still runs is left as it is. " +
		"Otherwise its workspace's command starts again in the background, resuming the conversation when the agent supports it; " +
		"notice says when it could not and the chat starts fresh. It runs the workspace's command with the workspace's permission settings. " +
		"An id that matches no chat, or a chat whose workspace no longer loads, is not_found.",
	Args: []string{"id"},
}

var ChatClose = ops.Spec[ChatIn]{
	Name: "chat.close", Owner: ops.OwnerEngine, Effect: ops.EffectWrite, Toolset: Toolset,
	Summary: "Stop a chat's terminal",
	Guidance: "Stop the terminal that runs a chat, which ends its agent. The chat stays listed and chat_start continues it. " +
		"An id that matches no chat is not_found.",
	Args: []string{"id"},
}

var ChatDelete = ops.Spec[ChatIn]{
	Name: "chat.delete", Owner: ops.OwnerEngine, Effect: ops.EffectWrite, Toolset: Toolset,
	Summary: "Delete a chat",
	Guidance: "Stop the chat's terminal if one runs, then delete the chat. The workspace and its files stay. " +
		"An id that matches no chat is not_found.",
	Args: []string{"id"},
}

// TokenEnv is the variable a chat's launch hands it its end token in.
const TokenEnv = "HIVE_AGENT_SESSION_TOKEN"

type ChatEndIn struct {
	Token string `json:"token,omitempty" jsonschema:"The chat's end token. The CLI reads it from HIVE_AGENT_SESSION_TOKEN, which every chat's launch sets."`
}

var ChatEnd = ops.Spec[ChatEndIn]{
	Name: "chat.end", Owner: ops.OwnerEngine, Effect: ops.EffectWrite, Toolset: Toolset,
	Summary: "End the calling chat",
	Guidance: "End the chat whose launch handed out this token: after a short delay its terminal stops and the chat is deleted. " +
		"The answer comes first, so the agent's own call returns. A scheduled chat runs `hive chat end` when its task is done. " +
		"A token is the capability: it ends that one chat and nothing else. An empty or unknown token is unauthenticated.",
}
