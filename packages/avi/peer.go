package avi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
)

const protocol = "avi-orpc-draft2"

var disconnected = errors.New("Lost connection to Avi. Check the conversation before sending again.")
var unavailable = errors.New("This Avi server does not support this action.")

type object = map[string]any

type peer struct {
	ctx     context.Context
	socket  *websocket.Conn
	writeMu sync.Mutex
	done    chan struct{}
	replies chan frame
	dirty   atomic.Bool
	thread  string
	methods []string
	inbox   inbox
	seen    map[string][32]byte
}

func identifier() string {
	var id [16]byte
	rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

func connect(ctx context.Context, origin, token, thread string, config *tls.Config) (*peer, error) {
	scope := "global"
	endpoint := "wss" + strings.TrimPrefix(origin, "https") + "/rpc"
	if thread != "" {
		scope = "conversation"
		endpoint += "/conversations/streams/" + url.PathEscape(thread)
	}
	dialer := websocket.Dialer{Subprotocols: []string{protocol}, HandshakeTimeout: 12 * time.Second, TLSClientConfig: config}
	auth := http.Header{}
	auth.Set("Authorization", "Bearer "+token)
	socket, response, err := dialer.DialContext(ctx, endpoint, auth)
	if err != nil {
		if response != nil && response.StatusCode == 401 {
			return nil, errors.New("Avi rejected this credential. Pair again.")
		}
		return nil, errors.New("Could not connect to the Avi tunnel.")
	}
	if socket.Subprotocol() != protocol {
		socket.Close()
		return nil, unavailable
	}
	socket.SetReadLimit(maxFrame)
	p := &peer{
		ctx: ctx, socket: socket, thread: thread,
		done: make(chan struct{}), replies: make(chan frame, 2), seen: make(map[string][32]byte),
	}
	go p.read()
	go p.heartbeat()
	var discovery struct {
		Scope        string
		Versions     struct{ RPC int }
		Methods      []string
		Capabilities []string
	}
	if err := p.call("rpc:discover", nil, &discovery); err != nil {
		p.close()
		return nil, err
	}
	if discovery.Scope != scope || discovery.Versions.RPC != 1 || len(discovery.Methods) == 0 {
		p.close()
		return nil, unavailable
	}
	has := func(name string) bool { return slices.Contains(discovery.Capabilities, name) }
	if scope == "global" && (!has("models") || !has("conversations")) ||
		scope == "conversation" && (!has("conversation-events") || !has("acknowledged-events")) {
		p.close()
		return nil, unavailable
	}
	p.methods = slices.DeleteFunc(discovery.Methods, func(method string) bool {
		switch method {
		case "folders:list":
			return !has("folders")
		case "bots:list":
			return !has("bots")
		case "sidebar:status":
			return !has("sidebar-status")
		}
		return false
	})
	return p, nil
}

func (p *peer) supports(method string) bool { return slices.Contains(p.methods, method) }

func (p *peer) heartbeat() {
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-p.done:
			return
		case <-p.ctx.Done():
			p.close()
			return
		case <-ticker.C:
			if p.control("REQ", "#PING", nil) != nil {
				return
			}
		}
	}
}

func (p *peer) close() {
	select {
	case <-p.done:
		return
	default:
	}
	if p.control("REQ", "#EXIT", nil) == nil {
		select {
		case <-p.done:
			return
		case <-time.After(2 * time.Second):
		}
	}
	p.socket.Close()
}

func (p *peer) write(data []byte) error {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	p.socket.SetWriteDeadline(time.Now().Add(8 * time.Second))
	if p.socket.WriteMessage(websocket.BinaryMessage, data) != nil {
		p.socket.Close()
		return disconnected
	}
	return nil
}

func (p *peer) control(direction, id string, content []byte) error {
	route := direction + id
	if direction == "REQ" {
		route += " 0"
	}
	return p.write(encode(route, 1, true, content))
}

func (p *peer) read() {
	defer close(p.done)
	defer p.socket.Close()
	for {
		p.socket.SetReadDeadline(time.Now().Add(75 * time.Second))
		kind, data, err := p.socket.ReadMessage()
		if err != nil || kind != websocket.BinaryMessage {
			return
		}
		f, err := decode(data)
		if err != nil || p.accept(f) != nil {
			return
		}
	}
}

func (p *peer) accept(f frame) error {
	if f.control == "" {
		return p.inbox.add(f)
	}
	reply := "REQ"
	if f.direction == "REQ" {
		reply = "RES"
	}
	if f.id == "" {
		switch f.control {
		case "PING":
			return p.control(reply, "#PONG", nil)
		case "PONG":
			return nil
		case "EXIT":
			p.control(reply, "#BYE", nil)
			return disconnected
		case "BYE":
			return disconnected
		default:
			return invalidFrame
		}
	}
	switch f.control {
	case "CHECKSEND":
		t := p.inbox.take(f.direction + f.id)
		body, ok := t.verified(f.body)
		if !ok {
			if err := p.control(reply, f.id+"#CHECKFAIL", nil); err != nil {
				return err
			}
			if f.direction == "REQ" {
				p.dirty.Store(true)
				return nil
			}
			f.control = "CHECKFAIL"
		} else {
			if err := p.control(reply, f.id+"#CHECKOK", nil); err != nil {
				return err
			}
			if !utf8.Valid(body) {
				return invalidFrame
			}
			if f.direction == "REQ" {
				return p.event(f.id, t.method, body)
			}
			f.body = body
		}
	case "CANCEL":
		p.inbox.take("REQ" + f.id)
		return p.control(reply, f.id+"#CANCELACK", nil)
	case "CHECKOK", "CANCELACK":
		return nil
	case "RESEND", "CHECKFAIL", "LOCKED":
		if f.control == "RESEND" {
			if err := p.control("RES", f.id+"#RESEND", nil); err != nil {
				return err
			}
		}
		if f.direction == "REQ" {
			p.inbox.take("REQ" + f.id)
			p.dirty.Store(true)
			return nil
		}
		p.inbox.take("RES" + f.id)
	default:
		return invalidFrame
	}
	select {
	case p.replies <- f:
		return nil
	default:
		return invalidFrame
	}
}

func (p *peer) event(id, method string, body []byte) error {
	var event struct {
		EventID   string
		ExpiresAt int64
		Params    struct{ ConversationID string }
	}
	if p.thread == "" || (method != "conversation.ready" && method != "conversation.event") || json.Unmarshal(body, &event) != nil || event.EventID == "" || event.Params.ConversationID != p.thread {
		return invalidFrame
	}
	hash := sha256.Sum256(body)
	previous, known := p.seen[event.EventID]
	ack := []byte("OK")
	if event.ExpiresAt <= time.Now().UnixMilli() || (known && hash != previous) {
		ack = []byte("ERROR")
	}
	if !known {
		if len(p.seen) >= 4096 {
			clear(p.seen)
		}
		p.seen[event.EventID] = hash
		// 2026-12-17: Coalesce deltas and recover from the authoritative context even after a sequence gap.
		p.dirty.Store(true)
	}
	if err := p.write(encode("RES"+id, 1, true, ack)); err != nil {
		return err
	}
	return p.control("RES", id+"#CHECKSEND", checksum(ack))
}

func (p *peer) transmit(id, method string, body []byte) error {
	route := "REQ" + id + " " + strings.ReplaceAll(method, ":", ".")
	for offset := 0; offset < len(body); offset += chunk {
		if offset > 0 {
			select {
			case <-p.ctx.Done():
				return disconnected
			case <-time.After(time.Second / 16):
			}
		}
		end := min(offset+chunk, len(body))
		if err := p.write(encode(route, 1+offset/chunk, end == len(body), body[offset:end])); err != nil {
			return err
		}
	}
	return p.control("REQ", id+"#CHECKSEND", checksum(body))
}

func (p *peer) call(method string, params object, destination any) error {
	if method != "rpc:discover" && !p.supports(method) {
		return unavailable
	}
	envelope := object{"operationId": identifier(), "expiresAt": time.Now().Add(180 * time.Second).UnixMilli()}
	if params != nil {
		envelope["params"] = params
	}
	body, err := json.Marshal(envelope)
	if err != nil || len(body) > maxContent {
		return errors.New("Avi request too large.")
	}
	for attempt := 0; attempt < 2; attempt++ {
		id := identifier()
		if err := p.transmit(id, method, body); err != nil {
			return err
		}
		deadline := time.After(time.Minute)
		for {
			select {
			case <-p.done:
				return disconnected
			case <-p.ctx.Done():
				return disconnected
			case <-deadline:
				p.control("REQ", id+"#CANCEL", nil)
				return disconnected
			case result := <-p.replies:
				if id != result.id {
					continue
				}
				if result.control == "CHECKSEND" {
					return unpack(result.body, destination)
				}
			}
			break
		}
	}
	return disconnected
}

func unpack(content []byte, destination any) error {
	var response struct {
		Result json.RawMessage
		Error  *struct{ Code any }
	}
	if json.Unmarshal(content, &response) != nil {
		return invalidFrame
	}
	if response.Error != nil {
		switch response.Error.Code {
		case "OUTCOME_UNKNOWN":
			return disconnected
		case "LIMIT":
			return errors.New("Avi server limit reached.")
		case float64(-32601):
			return unavailable
		default:
			return errors.New("Avi could not complete this action. Check Desktop.")
		}
	}
	if response.Result == nil || (destination != nil && json.Unmarshal(response.Result, destination) != nil) {
		return invalidFrame
	}
	return nil
}
