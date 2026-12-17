package avi

import (
	"cmp"
	"slices"
	"strings"
)

type chatMessage struct {
	ID, Role, Content string
	Hidden            bool
	Attachments       []struct{ Name string }
}

type threadContext struct {
	Conversation conversation
	Composer     composer
	Run          struct{ Active bool }
	SideChats    []conversation
	Messages     []chatMessage
}

func (c *Client) open(id string) (object, error) {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\?#") {
		return nil, unavailable
	}
	next, err := connect(c.ctx, c.origin, c.token, id, c.tlsConfig)
	if err != nil {
		return nil, err
	}
	chat, err := c.snapshot(next)
	if err != nil {
		next.close()
		return nil, err
	}
	if c.selected != nil {
		c.selected.close()
	}
	c.selected = next
	return object{"chat": chat}, nil
}

func (c *Client) snapshot(p *peer) (object, error) {
	p.dirty.Store(false)
	var state threadContext
	if err := p.call("conversations:context", nil, &state); err != nil {
		p.dirty.Store(true)
		return nil, err
	}
	if state.Conversation.ID != p.thread {
		return nil, invalidFrame
	}
	c.parent = ""
	if state.Conversation.IsSideChat {
		c.parent = state.Conversation.ParentConversationID
	}
	c.goal = state.Conversation.Goal.Status
	methods := p.methods
	messages := []object{}
	for _, message := range state.Messages {
		if message.Hidden || message.ID == "" {
			continue
		}
		text := message.Content
		for _, file := range message.Attachments {
			text += "\n📎 " + file.Name
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		messages = append(messages, object{"id": message.ID, "role": message.Role, "text": text})
	}
	sides := []object{}
	for _, side := range state.SideChats {
		sides = append(sides, object{"id": side.ID, "title": cmp.Or(side.Title, "Side chat")})
	}
	draft := state.Composer
	selected := c.catalog.preferred(cmp.Or(draft.Model, state.Conversation.Model))
	effort := draft.ReasoningEffort
	if item := c.catalog.find(selected); item == nil || !slices.Contains(item.Reasoning, effort) {
		effort = ""
	}
	return object{
		"id": p.thread, "title": cmp.Or(state.Conversation.Title, c.titles[p.thread], "New chat"),
		"messages": messages, "methods": methods, "running": state.Run.Active,
		"parent": c.parent, "sides": sides, "mode": draft.mode(),
		"model": selected, "effort": effort, "permission": cmp.Or(draft.PermissionMode, "read_only"),
	}, nil
}
