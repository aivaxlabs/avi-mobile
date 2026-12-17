package avi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type fixture struct {
	globalConnections atomic.Int32
	threadConnections atomic.Int32
	eventAccepted     chan bool
}

func (s *fixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer local" || r.URL.RawQuery != "" {
		w.WriteHeader(401)
		return
	}
	upgrade := websocket.Upgrader{Subprotocols: []string{protocol}}
	ws, err := upgrade.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	scope := "conversation"
	attempt := int32(0)
	methods := []string{"conversations:context", "chat:send"}
	if r.URL.Path == "/rpc" {
		scope = "global"
		attempt = s.globalConnections.Add(1)
		methods = []string{"models:list", "conversations:list", "sidebar:status", "bots:list"}
		if attempt == 1 {
			methods = append(methods, "server:info")
		}
	} else if r.URL.Path != "/rpc/conversations/streams/one" || s.threadConnections.Add(1) == 2 {
		return
	}
	write := func(route string, body []byte) {
		_ = ws.WriteMessage(websocket.BinaryMessage, encode(route, 1, true, body))
	}
	var input inbox
	var retryID string
	var retryBody []byte
	recovered := false
	for {
		kind, data, err := ws.ReadMessage()
		if err != nil || kind != websocket.BinaryMessage {
			return
		}
		f, err := decode(data)
		if err != nil {
			return
		}
		switch f.control {
		case "EXIT":
			write("RES#BYE", nil)
			return
		case "CHECKOK":
			continue
		case "RESEND":
			recovered = f.id == retryID && f.direction == "RES"
			continue
		case "":
			if input.add(f) != nil {
				return
			}
			continue
		case "CHECKSEND":
		default:
			return
		}
		transfer := input.take(f.direction + f.id)
		body, valid := transfer.verified(f.body)
		if !valid {
			return
		}
		if f.direction == "RES" {
			s.eventAccepted <- string(body) == "OK" && f.id == "evt"
			write("REQevt#CHECKOK 0", nil)
			continue
		}
		var envelope struct {
			OperationID string
			ExpiresAt   int64
		}
		if json.Unmarshal(body, &envelope) != nil || len(envelope.OperationID) < 16 || envelope.ExpiresAt <= time.Now().UnixMilli() {
			return
		}
		if transfer.method == "chat.send" && retryID == "" {
			retryID, retryBody = f.id, body
			write("RES"+f.id+"#RESEND", nil)
			continue
		}
		write("RES"+f.id+"#CHECKOK", nil)
		var result any
		switch transfer.method {
		case "rpc.discover":
			result = object{
				"scope":        scope,
				"versions":     object{"rpc": 1},
				"methods":      methods,
				"capabilities": []string{"models", "conversations", "sidebar-status", "conversation-events", "acknowledged-events"},
			}
		case "models.list":
			if attempt == 2 {
				return
			}
			result = object{"models": []object{{"id": "provider:model"}}}
		case "conversations.list":
			result = []object{{"id": "one", "title": "Example"}}
		case "sidebar.status":
			ids := []string{"existing"}
			if attempt > 2 {
				ids = append(ids, "one")
			}
			result = object{"completedUnseenConversationIds": ids}
		case "conversations.context":
			result = object{
				"conversation": object{"id": "one"},
				"messages": []object{
					{"id": "secret", "hidden": true, "content": "hidden"},
					{"id": "ok", "role": "assistant", "content": "Olá"},
				},
			}
		case "chat.send":
			if f.id == retryID || !recovered || !bytes.Equal(body, retryBody) {
				return
			}
			event, _ := json.Marshal(object{
				"eventId": "event1", "expiresAt": time.Now().Add(time.Minute).UnixMilli(),
				"params": object{"conversationId": "one", "sequence": 4, "event": object{"type": "message"}},
			})
			write("REQevt conversation.event", event)
			write("REQevt#CHECKSEND 0", checksum(event))
			result = object{}
		default:
			return
		}
		response, _ := json.Marshal(object{"result": result})
		write("RES"+f.id, response)
		write("RES"+f.id+"#CHECKSEND", checksum(response))
	}
}

func TestSessionRecoversAfterBootstrapFailureAndDeliversMissedNoticeOnce(t *testing.T) {
	fixture := &fixture{eventAccepted: make(chan bool, 1)}
	server := httptest.NewTLSServer(fixture)
	defer server.Close()
	c := NewClient()
	defer c.Close()
	c.tlsConfig = server.Client().Transport.(*http.Transport).TLSClientConfig
	data, err := c.execute(command{Op: "connect", Token: "local", Origin: server.URL})
	if err != nil || data["notifications"] != nil {
		t.Fatal("unexpected first snapshot", err)
	}
	if c.global.supports("bots:list") {
		t.Fatal("method without capability exposed")
	}
	if !c.global.supports("server:info") {
		t.Fatal("missing advertised method")
	}
	if err = c.global.call("not:listed", nil, nil); err != unavailable {
		t.Fatal("unadvertised method allowed")
	}
	data, err = c.open("one")
	if err != nil || len(data["chat"].(object)["messages"].([]object)) != 1 {
		t.Fatal("wrong context", err)
	}
	if err = c.send(command{Model: "provider:model", Text: strings.Repeat("a", chunk+100), Permission: "ask_for_approval", Mode: "chat"}); err != nil {
		t.Fatal(err)
	}
	select {
	case accepted := <-fixture.eventAccepted:
		if !accepted {
			t.Fatal("bad acknowledgment")
		}
	case <-time.After(time.Second):
		t.Fatal("event not acknowledged")
	}
	c.global.socket.Close()
	<-c.global.done
	if _, err = c.tick(); err == nil {
		t.Fatal("failed connection not surfaced")
	}
	c.retryAfter = time.Time{}
	if _, err = c.tick(); err == nil {
		t.Fatal("failed conversation reopen not surfaced")
	}
	c.retryAfter = time.Time{}
	data, err = c.execute(command{Op: "tick"})
	if data["methods"] == nil || slices.Contains(data["methods"].([]string), "server:info") {
		t.Fatal("discovery revocation lost", err)
	}
	if err != nil || data["chat"] == nil || data["notifications"] == nil {
		t.Fatal("failed to recover", err)
	}
	notices := data["notifications"].([]object)
	if len(notices) != 1 || notices[0]["id"] != "one" {
		t.Fatal(notices)
	}
	c.nextStatus = time.Time{}
	data, err = c.tick()
	if err != nil || data["notifications"] != nil {
		t.Fatal("notice repeated", err)
	}
}
