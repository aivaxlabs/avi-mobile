package avi

import (
	"cmp"
	"time"
)

type conversation struct {
	ID, Title, ProjectPath, ConversationType, ParentConversationID, Model string
	Goal                                                                  struct{ Status string }
	IsArchived, IsSideChat                                                bool
}

type folder struct{ Path, Name, DisplayPath string }
type bot struct{ ConversationID, Name string }

type group struct {
	Title string   `json:"title"`
	Path  string   `json:"path"`
	Bots  bool     `json:"bots"`
	Items []object `json:"items"`
}

func (c *Client) groups() ([]group, error) {
	var folders []folder
	var threads []conversation
	var inventory struct{ Bots []bot }
	if err := c.global.call("conversations:list", nil, &threads); err != nil {
		return nil, err
	}
	if c.global.supports("folders:list") {
		if err := c.global.call("folders:list", nil, &folders); err != nil {
			return nil, err
		}
	}
	if c.global.supports("bots:list") {
		if err := c.global.call("bots:list", object{"includeData": false}, &inventory); err != nil {
			return nil, err
		}
	}
	c.nextGroups = time.Now().Add(45 * time.Second)
	return c.groupThreads(folders, threads, inventory.Bots), nil
}

func (c *Client) groupThreads(folders []folder, threads []conversation, bots []bot) []group {
	groups := []group{}
	c.titles = make(map[string]string)
	if c.global.supports("bots:list") {
		section := group{Title: "Bots", Bots: true, Items: []object{}}
		for _, b := range bots {
			if b.ConversationID == "" {
				continue
			}
			c.titles[b.ConversationID] = b.Name
			section.Items = append(section.Items, object{"id": b.ConversationID, "title": b.Name})
		}
		groups = append(groups, section)
	}
	indexes := make(map[string]int)
	addFolder := func(path, title string) int {
		if index, ok := indexes[path]; ok {
			return index
		}
		index := len(groups)
		indexes[path] = index
		groups = append(groups, group{Title: cmp.Or(title, path, "Home"), Path: path, Items: []object{}})
		return index
	}
	for _, f := range folders {
		addFolder(f.Path, cmp.Or(f.Name, f.DisplayPath))
	}
	for _, thread := range threads {
		if _, exists := c.titles[thread.ID]; exists || thread.IsArchived || thread.ID == "" {
			continue
		}
		if thread.ConversationType != "" && thread.ConversationType != "thread" {
			continue
		}
		title := cmp.Or(thread.Title, "New chat")
		c.titles[thread.ID] = title
		index := addFolder(thread.ProjectPath, "")
		groups[index].Items = append(groups[index].Items, object{"id": thread.ID, "title": title})
	}
	if len(indexes) == 0 {
		addFolder("", "")
	}
	return groups
}

func (c *Client) notifications() ([]object, error) {
	if !c.global.supports("sidebar:status") {
		return nil, nil
	}
	var status struct {
		ApprovalPendingConversationIDs, InputPendingConversationIDs, CompletedUnseenConversationIDs []string
	}
	if err := c.global.call("sidebar:status", nil, &status); err != nil {
		return nil, err
	}
	c.nextStatus = time.Now().Add(5 * time.Second)
	next := make(map[string]bool)
	notices := []object{}
	for kind, ids := range map[string][]string{
		"approval":  status.ApprovalPendingConversationIDs,
		"input":     status.InputPendingConversationIDs,
		"completed": status.CompletedUnseenConversationIDs,
	} {
		for _, id := range ids {
			key := kind + ":" + id
			if c.alerts != nil && !c.alerts[key] && !next[key] {
				notices = append(notices, object{"id": id, "kind": kind, "title": cmp.Or(c.titles[id], "Avi")})
			}
			next[key] = true
		}
	}
	c.alerts = next
	return notices, nil
}
