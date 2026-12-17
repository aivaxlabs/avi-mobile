package avi

import (
	"cmp"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
)

type model struct {
	ID, ModelID, ProviderID string
	Reasoning               []string
	Capabilities            struct{ Audio bool }
}

type modelCatalog struct {
	Models                         []model
	LastModel, MessageDeliveryMode string
	DefaultModels                  struct {
		Intelligence struct {
			Levels []struct{ ID, ModelID, ReasoningEffort string }
		}
	}
}

func (catalog modelCatalog) find(id string) *model {
	for i := range catalog.Models {
		if catalog.Models[i].ID == id {
			return &catalog.Models[i]
		}
	}
	return nil
}

func (catalog modelCatalog) preferred(id string) string {
	if catalog.find(id) != nil {
		return id
	}
	if catalog.find(catalog.LastModel) != nil {
		return catalog.LastModel
	}
	if len(catalog.Models) > 0 {
		return catalog.Models[0].ID
	}
	return ""
}

func (catalog modelCatalog) view() object {
	models := []object{}
	levels := []object{}
	for _, item := range catalog.Models {
		label := strings.Replace(item.ID, ":", "/", 1)
		if item.ProviderID != "" && item.ModelID != "" {
			label = item.ProviderID + "/" + item.ModelID
		}
		models = append(models, object{
			"id": item.ID, "label": label,
			"efforts": append([]string{}, item.Reasoning...), "audio": item.Capabilities.Audio,
		})
	}
	for _, level := range catalog.DefaultModels.Intelligence.Levels {
		item := catalog.find(level.ModelID)
		if item == nil {
			continue
		}
		effort := level.ReasoningEffort
		if !slices.Contains(item.Reasoning, effort) {
			effort = ""
			if slices.Contains(item.Reasoning, "medium") {
				effort = "medium"
			} else if len(item.Reasoning) > 0 {
				effort = item.Reasoning[0]
			}
		}
		levels = append(levels, object{"id": level.ID, "model": level.ModelID, "effort": effort})
	}
	return object{"model": catalog.preferred(""), "models": models, "levels": levels}
}

type composer struct {
	WorkMode, Model, ReasoningEffort, PermissionMode string
	UltraMode                                        bool
}

func (draft composer) mode() string {
	if draft.WorkMode == "plan" {
		return "plan"
	}
	if draft.UltraMode {
		if draft.WorkMode == "goal" {
			return "pursuit"
		}
		return "ultra"
	}
	return cmp.Or(draft.WorkMode, "chat")
}

func (c *Client) prompt(r command) (string, object, error) {
	item := c.catalog.find(r.Model)
	if item == nil || (r.Effort != "" && !slices.Contains(item.Reasoning, r.Effort)) {
		return "", nil, errors.New("Choose an available model and effort.")
	}
	switch r.Permission {
	case "read_only", "ask_for_approval", "approve_for_me", "full_access":
	default:
		return "", nil, errors.New("Choose a permission level.")
	}
	params := object{
		"model": r.Model, "permissionMode": r.Permission,
		"ultraMode": r.Mode == "ultra" || r.Mode == "pursuit",
	}
	if r.Effort != "" {
		params["reasoningEffort"] = r.Effort
	}
	if r.Audio != "" {
		audio, err := base64.StdEncoding.DecodeString(r.Audio)
		if !item.Capabilities.Audio || err != nil || len(audio) <= 44 || len(audio) > 5<<20 || string(audio[:4]) != "RIFF" || string(audio[8:12]) != "WAVE" {
			return "", nil, errors.New("Choose an audio model and a WAV recording up to 5 MiB.")
		}
		params["attachments"] = []object{{
			"id": identifier(), "kind": "input_audio", "mime": "audio/wav",
			"format": "wav", "name": "voice.wav", "base64": r.Audio, "size": len(audio),
		}}
	} else if strings.TrimSpace(r.Text) == "" {
		return "", nil, errors.New("Add a message or audio.")
	}
	switch r.Mode {
	case "goal", "pursuit":
		if c.goal != "active" && c.goal != "paused" {
			if strings.TrimSpace(r.Text) == "" {
				return "", nil, errors.New("Enter a Goal specification.")
			}
			params["specification"] = r.Text
			return "goals:start", params, nil
		}
		params["workMode"] = "goal"
	case "plan":
		params["workMode"] = "plan"
	case "chat", "ultra":
		params["workMode"] = nil
	default:
		return "", nil, unavailable
	}
	params["text"] = r.Text
	params["steer"] = c.catalog.MessageDeliveryMode == "steer"
	return "chat:send", params, nil
}

func (c *Client) send(r command) error {
	method, params, err := c.prompt(r)
	if err != nil {
		return err
	}
	if err = c.selected.call(method, params, nil); err != nil {
		return err
	}
	if method == "goals:start" {
		c.goal = "active"
	}
	c.selected.dirty.Store(true)
	return nil
}
