package avi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFramesVerifyAfterOutOfOrderBinaryAssembly(t *testing.T) {
	content := []byte("Ação! 🔊")
	var buffer inbox
	for _, part := range [][]byte{
		encode("RESabc", 2, true, content[2:]),
		encode("RESabc", 2, true, content[2:]),
		encode("RESabc", 1, false, content[:2]),
	} {
		f, err := decode(part)
		if err != nil || buffer.add(f) != nil {
			t.Fatal("invalid multipart")
		}
	}
	transfer := buffer.take("RESabc")
	if _, valid := transfer.verified(checksum([]byte("tampered"))); valid {
		t.Fatal("checksum bypass")
	}
	result, valid := transfer.verified(checksum(content))
	if !valid || !bytes.Equal(result, content) || buffer.total != 0 {
		t.Fatal("invalid reassembly")
	}
}

func TestRejectAmbiguousFrames(t *testing.T) {
	for _, data := range [][]byte{
		[]byte("1 ORPC/1 RESa 1 1\nOK"), encode("REQa", 1, true, nil),
		encode("RESabc#CHECKSEND", 2, true, nil), encode("REQ#PING x", 1, true, nil),
		encode("RESabc", 8193, true, nil), encode("RESabc", 1, true, make([]byte, maxFrame)),
	} {
		if _, err := decode(data); err == nil {
			t.Error("accepted invalid frame")
		}
	}
	var buffer inbox
	initial := frame{direction: "RES", id: "abc", part: 1, body: []byte("content")}
	if buffer.add(initial) != nil {
		t.Fatal("valid frame rejected")
	}
	initial.final = true
	if buffer.add(initial) == nil {
		t.Fatal("conflicting duplicate accepted")
	}
}

func TestPairRejectsRedirectsAndAmbiguousOrigins(t *testing.T) {
	for _, raw := range []string{"http://example.org", "https://user@example.org", "https://example.org:443/path", "https://a#", "https://a?code=x", "https://a%2fb"} {
		if _, err := tunnel(raw); err == nil {
			t.Error("accepted non-origin")
		}
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rpc/pair" || r.Method != "POST" || r.URL.RawQuery != "" {
			t.Error("leaked code via redirect or URL")
		}
		http.Redirect(w, r, "/forbidden", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	c := NewClient()
	defer c.Close()
	c.tlsConfig = server.Client().Transport.(*http.Transport).TLSClientConfig
	qr, _ := json.Marshal(object{"type": "avi-app", "version": 1, "origin": server.URL, "code": strings.Repeat("x", 32)})
	if _, err := c.pair(string(qr)); err == nil {
		t.Fatal("accepted redirect")
	}
}

func TestSidebarUsesPathsNotTitlesAndExcludesChildren(t *testing.T) {
	c := Client{global: &peer{methods: []string{"bots:list"}}}
	groups := c.groupThreads(
		[]folder{{Path: "/a", Name: "Same"}, {Path: "/b", Name: "Same"}},
		[]conversation{
			{ID: "one", ProjectPath: "/a"}, {ID: "two", ProjectPath: "/b"},
			{ID: "bot", ProjectPath: "/a"}, {ID: "hidden", ConversationType: "side", ProjectPath: "/b"},
		},
		[]bot{{Name: "A", ConversationID: "bot"}},
	)
	if len(groups) != 3 || !groups[0].Bots || groups[0].Items[0]["id"] != "bot" || len(groups[1].Items) != 1 || len(groups[2].Items) != 1 {
		t.Fatal(groups)
	}
}

func TestModelLevelsPreserveDesktopOrderAndUseDefaultEffort(t *testing.T) {
	var catalog modelCatalog
	err := json.Unmarshal([]byte(`{
  "models":[{"id":"p:a","reasoning":["low","medium"]},{"id":"p:b"}],
  "defaultModels":{"intelligence":{"levels":[
   {"id":"b","modelId":"p:b"},{"id":"missing","modelId":"removed"},
   {"id":"a","modelId":"p:a","reasoningEffort":null}
  ]}}
 }`), &catalog)
	if err != nil {
		t.Fatal(err)
	}
	levels := catalog.view()["levels"].([]object)
	if len(levels) != 2 || levels[0]["id"] != "b" || levels[1]["effort"] != "medium" {
		t.Fatal(levels)
	}
}

func TestPromptDistinguishesGoalStartFromFollowUp(t *testing.T) {
	c := Client{catalog: modelCatalog{Models: []model{{ID: "p:m", Reasoning: []string{"high"}}}}}
	for _, scenario := range []struct {
		mode, goal, method string
		work               any
		ultra              bool
	}{
		{"plan", "", "chat:send", "plan", false}, {"chat", "", "chat:send", nil, false},
		{"ultra", "", "chat:send", nil, true}, {"pursuit", "", "goals:start", nil, true},
		{"goal", "completed", "goals:start", nil, false}, {"pursuit", "active", "chat:send", "goal", true},
		{"goal", "paused", "chat:send", "goal", false},
	} {
		c.goal = scenario.goal
		method, params, err := c.prompt(command{Text: "Review", Model: "p:m", Permission: "read_only", Mode: scenario.mode, Effort: "high"})
		if err != nil || method != scenario.method || params["workMode"] != scenario.work || params["ultraMode"] != scenario.ultra || params["permissionMode"] != "read_only" || params["reasoningEffort"] != "high" {
			t.Fatal(scenario, params, err)
		}
		if method == "goals:start" && params["specification"] != "Review" {
			t.Fatal("missing goal")
		}
	}
}

func TestAudioPassesBytesOnlyToCapableModel(t *testing.T) {
	c := Client{catalog: modelCatalog{Models: []model{{ID: "m"}}}}
	raw, err := base64.StdEncoding.DecodeString("UklGRiYAAABXQVZFZm10IBAAAAABAAEAgD4AAAB9AAACABAAZGF0YQIAAAAAAA==")
	if err != nil {
		t.Fatal(err)
	}
	r := command{Model: "m", Permission: "read_only", Mode: "chat", Audio: base64.StdEncoding.EncodeToString(raw)}
	if _, _, err := c.prompt(r); err == nil {
		t.Fatal("audio silently accepted by text model")
	}
	c.catalog.Models[0].Capabilities.Audio = true
	_, params, err := c.prompt(r)
	if err != nil {
		t.Fatal(err)
	}
	file := params["attachments"].([]object)[0]
	if file["base64"] != r.Audio || file["format"] != "wav" || file["size"] != len(raw) || params["text"] != "" {
		t.Fatal("audio changed")
	}
}
