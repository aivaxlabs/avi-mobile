package avi

import (
	"bytes"
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
)

type visualBlock struct {
	Kind     string        `json:"kind"`
	Text     string        `json:"text"`
	Title    string        `json:"title"`
	Style    string        `json:"style"`
	Points   []visualPoint `json:"points,omitempty"`
	Children []visualBlock `json:"children,omitempty"`
}

type visualPoint struct {
	Label    string  `json:"label"`
	Display  string  `json:"display"`
	Fraction float64 `json:"fraction"`
}

var visualHeader = regexp.MustCompile(`^(:{1,16})([a-z-]+)(?:\[(.*?)\])?(?:\{(.*)\})?$`)
var visualAttribute = regexp.MustCompile(`^([a-z-]+)=("[^"]*"|'[^']*'|[a-zA-Z0-9_.-]+)(?:\s+|$)`)
var visualFence = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
var visualInline = regexp.MustCompile("`+[^`]*`+|::?(?:secret|callout|fileref|mention|aside-toggle)(?:\\[[^\\]]*\\])?(?:\\{(?:\"[^\"]*\"|'[^']*'|[^{}\"'])*\\})?")

// Visualize converts an assistant response to local display data, never commands.
// 2026-12-17: return [] on budget exhaustion so both hosts can show the original
// as plain text without allocating an unbounded tree of native controls.
func Visualize(text string) string {
	if len(text) > 512*1024 {
		return "[]"
	}
	budget := 256
	blocks := visualBlocks(strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n"), 0, &budget)
	if budget < 0 || len(blocks) == 0 {
		return "[]"
	}
	encoded, err := json.Marshal(blocks)
	if err != nil {
		return "[]"
	}
	return string(encoded)
}

func visualBlocks(lines []string, depth int, budget *int) []visualBlock {
	var result []visualBlock
	var prose strings.Builder
	flush := func() {
		text := strings.Trim(prose.String(), "\n")
		if strings.TrimSpace(text) != "" {
			result = append(result, visualBlock{Kind: "markdown", Text: text})
		}
		prose.Reset()
	}
	add := func(block visualBlock) {
		flush()
		result = append(result, block)
		*budget--
	}
	for index := 0; index < len(lines) && *budget >= 0; index++ {
		line := lines[index]
		if fence := visualFence.FindStringSubmatch(line); fence != nil {
			end := visualEnd(lines, index, fence[1], true)
			prose.WriteString(strings.Join(lines[index:min(end+1, len(lines))], "\n") + "\n")
			index = end
			continue
		}
		if strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t") || !strings.Contains(line, ":") {
			prose.WriteString(line + "\n")
			continue
		}
		header := visualHeader.FindStringSubmatch(strings.TrimSpace(line))
		if header != nil && !(len(header[1]) == 1 && strings.Contains(header[3], "]")) {
			container := len(header[1]) >= 3 || header[2] == "aside"
			end := index
			var body []string
			if container {
				end = visualEnd(lines, index, header[1], false)
				if end == len(lines) {
					prose.WriteString(strings.Join(lines[index:], "\n"))
					break
				}
				body = lines[index+1 : end]
			}
			if block := visualDirective(header, body, depth, budget); block.Kind != "" {
				add(block)
			} else {
				prose.WriteString(strings.Join(lines[index:end+1], "\n") + "\n")
			}
			index = end
			continue
		}
		offset := 0
		for _, span := range visualInline.FindAllStringIndex(line, -1) {
			raw := line[span[0]:span[1]]
			if raw[0] == '`' || (span[0] > 0 && line[span[0]-1] == '\\') {
				continue
			}
			match := visualHeader.FindStringSubmatch(raw)
			if match == nil {
				continue
			}
			block := visualDirective(match, nil, depth, budget)
			if block.Kind == "" {
				continue
			}
			prose.WriteString(line[offset:span[0]])
			offset = span[1]
			if block.Kind == "reference" || block.Kind == "aside-toggle" {
				prose.WriteString("`" + strings.NewReplacer("`", "ʼ", "|", "¦").Replace(block.Text) + "`")
			} else {
				add(block)
			}
			if *budget < 0 {
				return nil
			}
		}
		prose.WriteString(line[offset:] + "\n")
	}
	flush()
	return result
}

func visualEnd(lines []string, start int, marker string, code bool) int {
	for index := start + 1; index < len(lines); index++ {
		line := strings.TrimSpace(lines[index])
		if line == marker || (code && strings.HasPrefix(line, marker) && strings.Trim(line, marker[:1]) == "") {
			return index
		}
		if !code {
			if fence := visualFence.FindStringSubmatch(lines[index]); fence != nil {
				index = visualEnd(lines, index, fence[1], true)
			}
		}
	}
	return len(lines)
}

func visualDirective(header, body []string, depth int, budget *int) visualBlock {
	var invalid visualBlock
	attributes := map[string]string{}
	for rest := strings.TrimSpace(header[4]); rest != ""; {
		match := visualAttribute.FindStringSubmatch(rest)
		if match == nil {
			return invalid
		}
		if _, duplicate := attributes[match[1]]; duplicate {
			return invalid
		}
		value := match[2]
		if value[0] == '\'' || value[0] == '"' {
			value = value[1 : len(value)-1]
		}
		attributes[match[1]] = value
		rest = rest[len(match[0]):]
	}
	name, label := header[2], header[3]
	if len(attributes["title"]) > 240 || len(attributes["label"]) > 240 || depth > 8 {
		return invalid
	}
	block := visualBlock{Kind: name, Title: attributes["title"], Text: label}
	if body != nil {
		block.Text = strings.Join(body, "\n")
		switch name {
		case "avi-copy", "secret", "latex", "avi-diff", "mermaid-diagram", "avi-file-mention", "avi-tabs", "avi-tab", "aside":
		default:
			return invalid
		}
	} else if len(header[1]) == 1 && name != "secret" && name != "callout" && name != "fileref" && name != "mention" {
		return invalid
	}
	switch name {
	case "callout":
		block.Style = attributes["kind"]
		switch block.Style {
		case "info", "warning", "danger", "success":
		default:
			return invalid
		}
	case "finding":
		block.Style = attributes["level"]
		switch block.Style {
		case "P0", "P1", "P2", "P3":
		default:
			return invalid
		}
	case "avi-copy", "secret":
		block.Title = attributes["label"]
		if body == nil && label == "" {
			block.Text = attributes["value"]
		}
		if len(block.Text) > 20000 {
			return invalid
		}
	case "message-mention":
		block.Text = attributes["quote"]
	case "mention":
		bot, thread := attributes["bot-id"], attributes["thread-id"]
		if (bot == "") == (thread == "") {
			return invalid
		}
		block.Kind = "reference"
		block.Text = "@" + bot + thread
	case "aside-toggle":
		block.Text = attributes["id"]
	case "fileref", "avi-file-mention":
		path := attributes["path"]
		if strings.TrimSpace(path) == "" || strings.ContainsAny(path, ":`\x00") || strings.HasPrefix(path, "/") || strings.HasPrefix(path, "\\") {
			return invalid
		}
		from, to := attributes["line-from"], attributes["line-to"]
		if from != "" || to != "" {
			start, err := strconv.Atoi(from)
			if err != nil || start <= 0 {
				return invalid
			}
			path += ":" + from
			if to != "" {
				end, err := strconv.Atoi(to)
				if err != nil || end < start {
					return invalid
				}
				path += "–" + to
			}
		}
		if name == "fileref" {
			return visualBlock{Kind: "reference", Text: path}
		}
		block.Title = path
		if body == nil {
			return invalid
		}
		block.Children = visualBlocks(body, depth+1, budget)
		block.Text = ""
	case "avi-tabs", "avi-tab", "aside":
		if body == nil || (name == "avi-tab" && depth == 0) {
			return invalid
		}
		if label != "" {
			block.Title = label
		}
		if name == "aside" {
			block.Title = attributes["id"]
			if block.Title == "" {
				return invalid
			}
		}
		block.Children = visualBlocks(body, depth+1, budget)
		block.Text = ""
		if name == "avi-tabs" {
			if len(block.Children) > 12 {
				return invalid
			}
			for index, child := range block.Children {
				if child.Kind != "avi-tab" {
					return invalid
				}
				if child.Title == "" {
					block.Children[index].Title = strconv.Itoa(index + 1)
				}
			}
		}
	case "latex":
		if strings.TrimSpace(block.Text) == "" || strings.Contains(block.Text, "$$") || len(block.Text) > 8192 {
			return invalid
		}
		block.Kind = "markdown"
		block.Text = "$$\n" + block.Text + "\n$$"
	case "avi-diff", "mermaid-diagram":
		language := "diff"
		if name == "mermaid-diagram" {
			language = "mermaid"
		}
		if len(body) < 3 || len(body) > 502 || strings.TrimSpace(body[0]) != "```"+language || visualEnd(body, 0, "```", true) != len(body)-1 {
			return invalid
		}
		source := strings.Join(body[1:len(body)-1], "\n")
		if strings.TrimSpace(source) == "" || len(source) > 65536 {
			return invalid
		}
		if name == "mermaid-diagram" {
			block.Kind = "markdown"
		} else {
			block.Text = source
		}
	case "avi-chart":
		block.Style = attributes["type"]
		block.Points = visualPoints(block.Style, attributes["data"])
		if len(block.Points) == 0 {
			return invalid
		}
	default:
		return invalid
	}
	if len(block.Children) == 0 && len(block.Points) == 0 && strings.TrimSpace(block.Text) == "" {
		return invalid
	}
	return block
}

func visualPoints(style, data string) []visualPoint {
	switch style {
	case "progress", "bar", "pie", "line":
	default:
		return nil
	}
	var values []struct {
		Label string   `json:"label"`
		Value *float64 `json:"value"`
		Max   *float64 `json:"max"`
	}
	decoder := json.NewDecoder(bytes.NewBufferString(data))
	decoder.DisallowUnknownFields()
	if !json.Valid([]byte(data)) || decoder.Decode(&values) != nil || len(values) > 24 {
		return nil
	}
	seen := map[string]bool{}
	points := make([]visualPoint, 0, len(values))
	var scale float64
	for _, item := range values {
		label := strings.TrimSpace(item.Label)
		if label == "" || len(label) > 120 || seen[label] || item.Value == nil || *item.Value < 0 {
			return nil
		}
		seen[label] = true
		value := *item.Value
		display := strconv.FormatFloat(value, 'g', -1, 64)
		switch style {
		case "progress":
			if item.Max == nil || *item.Max <= 0 || value > *item.Max {
				return nil
			}
			display += " / " + strconv.FormatFloat(*item.Max, 'g', -1, 64)
			value /= *item.Max
		case "pie":
			scale += value
		default:
			scale = max(scale, value)
		}
		points = append(points, visualPoint{Label: label, Display: display, Fraction: value})
	}
	if math.IsInf(scale, 0) {
		return nil
	}
	if scale > 0 {
		for index := range points {
			points[index].Fraction /= scale
		}
	}
	return points
}
