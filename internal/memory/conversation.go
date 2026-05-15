package memory

import (
	"github.com/zhangzhen/ai-agent/internal/llm"
)

type Conversation struct {
	messages []llm.Message
	maxLen   int
}

func NewConversation(maxLen int) *Conversation {
	if maxLen <= 0 {
		maxLen = 50
	}
	return &Conversation{
		messages: make([]llm.Message, 0),
		maxLen:   maxLen,
	}
}

func (c *Conversation) Add(msg llm.Message) {
	c.messages = append(c.messages, msg)
}

func (c *Conversation) GetMessages() []llm.Message {
	result := make([]llm.Message, len(c.messages))
	copy(result, c.messages)
	return result
}

func (c *Conversation) Reset() {
	c.messages = make([]llm.Message, 0)
}

func (c *Conversation) Len() int {
	return len(c.messages)
}

func (c *Conversation) NeedsSummary() bool {
	return len(c.messages) > c.maxLen
}

func (c *Conversation) GetEarlyMessages(count int) []llm.Message {
	if count > len(c.messages) {
		count = len(c.messages)
	}
	result := make([]llm.Message, count)
	copy(result, c.messages[:count])
	return result
}

func (c *Conversation) CompactWithSummary(summary string, keepRecent int) {
	if keepRecent >= len(c.messages) {
		return
	}

	recentMessages := make([]llm.Message, keepRecent)
	copy(recentMessages, c.messages[len(c.messages)-keepRecent:])

	summaryMsg := llm.Message{
		Role:    llm.RoleSystem,
		Content: summary,
	}

	c.messages = make([]llm.Message, 0, keepRecent+1)
	c.messages = append(c.messages, summaryMsg)
	c.messages = append(c.messages, recentMessages...)
}
