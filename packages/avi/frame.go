package avi

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"strconv"
)

const (
	maxFrame   = 1 << 20
	maxContent = 32 << 20
	maxPart    = 8192
	chunk      = 64<<10 - 256
)

var (
	invalidFrame = errors.New("Invalid Avi ORPC frame.")
	header       = regexp.MustCompile(`^ORPC/1 (REQ|RES)([a-zA-Z0-9_.@]{0,64})(?:#([A-Z0-9]{1,16}))?(?: ([a-zA-Z0-9_.-]{1,128}))? ([1-9][0-9]{0,3}) ([01])$`)
)

type frame struct {
	direction, id, control, method string
	part                           int
	final                          bool
	body                           []byte
}

func encode(route string, part int, last bool, body []byte) []byte {
	final := 0
	if last {
		final = 1
	}
	line := fmt.Sprintf("ORPC/1 %s %d %d\n", route, part, final)
	return append(fmt.Appendf(nil, "%d %s", len(line)+len(body), line), body...)
}

func decode(data []byte) (frame, error) {
	prefix, payload, ok := bytes.Cut(data, []byte(" "))
	if !ok || len(data) > maxFrame || string(prefix) != strconv.Itoa(len(payload)) {
		return frame{}, invalidFrame
	}
	line, body, ok := bytes.Cut(payload, []byte("\n"))
	if !ok || len(line) > 256 {
		return frame{}, invalidFrame
	}
	match := header.FindStringSubmatch(string(line))
	if match == nil {
		return frame{}, invalidFrame
	}
	part, _ := strconv.Atoi(match[5])
	f := frame{match[1], match[2], match[3], match[4], part, match[6] == "1", body}
	if (f.direction == "REQ") != (f.method != "") || part > maxPart || (f.id == "" && f.control == "") {
		return frame{}, invalidFrame
	}
	if f.control != "" && (part != 1 || !f.final || (f.method != "" && f.method != "0")) {
		return frame{}, invalidFrame
	}
	return f, nil
}

func checksum(body []byte) []byte { return fmt.Appendf(nil, "sha256:%x", sha256.Sum256(body)) }

type transfer struct {
	parts               map[int][]byte
	method              string
	last, highest, size int
}

type inbox struct {
	transfers map[string]*transfer
	total     int
}

func (b *inbox) add(f frame) error {
	if b.transfers == nil {
		b.transfers = make(map[string]*transfer)
	}
	key := f.direction + f.id
	t := b.transfers[key]
	if t == nil {
		if len(b.transfers) >= 64 {
			return invalidFrame
		}
		t = &transfer{method: f.method, parts: make(map[int][]byte)}
		b.transfers[key] = t
	}
	if f.method != t.method || (t.last != 0 && (f.part > t.last || f.final != (f.part == t.last))) || (f.final && f.part < t.highest) {
		return invalidFrame
	}
	if previous, ok := t.parts[f.part]; ok {
		if !bytes.Equal(previous, f.body) || f.final != (f.part == t.last) {
			return invalidFrame
		}
		return nil
	}
	if f.final {
		t.last = f.part
	}
	t.highest = max(f.part, t.highest)
	t.size += len(f.body)
	b.total += len(f.body)
	if t.size > maxContent || b.total > 2*maxContent {
		return invalidFrame
	}
	t.parts[f.part] = bytes.Clone(f.body)
	return nil
}

func (b *inbox) take(key string) *transfer {
	t := b.transfers[key]
	if t != nil {
		b.total -= t.size
		delete(b.transfers, key)
	}
	return t
}

func (t *transfer) verified(check []byte) ([]byte, bool) {
	if t == nil || t.last == 0 || len(t.parts) != t.last {
		return nil, false
	}
	content := make([]byte, 0, t.size)
	for i := 1; i <= t.last; i++ {
		content = append(content, t.parts[i]...)
	}
	if !bytes.Equal(checksum(content), check) {
		return nil, false
	}
	return content, true
}
