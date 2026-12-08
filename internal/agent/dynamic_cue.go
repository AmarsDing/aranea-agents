package agent

import (
	"strings"

	trpcmodel "trpc.group/trpc-go/trpc-agent-go/model"
)

// dynamicCueToolName is a local sentinel on trailing dynamic-cue messages.
// Consecutive-message merger skips any message with ToolName set, so a
// user-role cue that follows the real user turn is not concatenated into
// that turn's content (which would diverge the cacheable prefix on the
// next model call). The OpenAI/DeepSeek converter does not send ToolName
// on role=user, so the sentinel never leaves the process.
const dynamicCueToolName = "aranea.dynamic_cue"

// asDynamicCue builds a trailing per-turn cue as role=user so DeepSeek's
// system-prefix cache does not treat it as part of the prompt prefix.
func asDynamicCue(content string) trpcmodel.Message {
	msg := trpcmodel.NewUserMessage(content)
	msg.ToolName = dynamicCueToolName
	return msg
}

// appendDynamicCue appends a per-turn cue at the end of the message list.
func appendDynamicCue(msgs []trpcmodel.Message, content string) []trpcmodel.Message {
	return append(msgs, asDynamicCue(content))
}

// replaceDynamicCue drops any existing dynamic cue whose content starts with
// marker, then appends content (which should itself start with marker). Tool
// loops re-enter BeforeModel; without the strip, the same cue restacks.
func replaceDynamicCue(msgs []trpcmodel.Message, marker, content string) []trpcmodel.Message {
	if marker != "" {
		msgs = stripDynamicCueByMarker(msgs, marker)
	}
	return appendDynamicCue(msgs, content)
}

// dynamicCueText returns the text body of a dynamic cue message, falling back
// to the leading text ContentPart when multimodal attachments moved Content
// into ContentParts.
func dynamicCueText(m trpcmodel.Message) string {
	if m.Content != "" {
		return m.Content
	}
	for _, p := range m.ContentParts {
		if p.Type == trpcmodel.ContentTypeText && p.Text != nil {
			return *p.Text
		}
	}
	return ""
}

// stripDynamicCueByMarker 摘除内容以 marker 开头的 dynamic cue 消息
// （续轮去重：保证同一类 cue 在请求中只有一条最新文案）。
func stripDynamicCueByMarker(msgs []trpcmodel.Message, marker string) []trpcmodel.Message {
	out := make([]trpcmodel.Message, 0, len(msgs))
	for _, m := range msgs {
		if isDynamicCueMessage(m) && strings.HasPrefix(dynamicCueText(m), marker) {
			continue
		}
		out = append(out, m)
	}
	return out
}

// isDynamicCueMessage reports whether msg was injected by appendDynamicCue
// (or converted to a cue by the intent reorder hook).
func isDynamicCueMessage(msg trpcmodel.Message) bool {
	return msg.ToolName == dynamicCueToolName
}

// isPromptFixedMessage reports messages that compression must not evict as
// conversation history: the static system head and trailing dynamic cues.
func isPromptFixedMessage(msg trpcmodel.Message) bool {
	return msg.Role == trpcmodel.RoleSystem || isDynamicCueMessage(msg)
}
