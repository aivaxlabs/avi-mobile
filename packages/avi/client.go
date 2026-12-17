package avi

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Client struct {
	pendingDiscovery       object
	mu                     sync.Mutex
	ctx                    context.Context
	cancel                 context.CancelFunc
	tlsConfig              *tls.Config
	origin, token          string
	global, selected       *peer
	parent, goal           string
	catalog                modelCatalog
	titles                 map[string]string
	alerts                 map[string]bool
	nextStatus, nextGroups time.Time
	retryAfter             time.Time
	backoff                time.Duration
}

type command struct {
	Op, QR, Origin, Token                                  string
	ID, Path, Model, Effort, Mode, Permission, Text, Audio string
}

func NewClient() *Client {
	ctx, cancel := context.WithCancel(context.Background())
	return &Client{ctx: ctx, cancel: cancel}
}

func (c *Client) Close() {
	if c.cancel != nil {
		c.cancel()
	}
}

func (c *Client) Execute(input string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var request command
	if c.ctx == nil || c.ctx.Err() != nil || len(input) > maxContent || json.Unmarshal([]byte(input), &request) != nil {
		return `{"error":"Invalid or closed Avi session."}`
	}
	result, err := c.execute(request)
	if err != nil {
		result = object{"error": err.Error()}
	}
	encoded, _ := json.Marshal(result)
	return string(encoded)
}

func tunnel(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.TrimSuffix(raw, "/") != "https://"+u.Host || strings.ContainsAny(raw, "?#\\%") {
		return "", errors.New("Use the HTTPS tunnel origin without a path or credentials.")
	}
	return "https://" + u.Host, nil
}

var codePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{32}$`)

func (c *Client) pair(raw string) (object, error) {
	var qr struct {
		Type, Origin, Code string
		Version            int
	}
	if len(raw) > 4096 || json.Unmarshal([]byte(raw), &qr) != nil || qr.Type != "avi-app" || qr.Version != 1 || !codePattern.MatchString(qr.Code) {
		return nil, errors.New("Invalid Avi App QR code.")
	}
	origin, err := tunnel(qr.Origin)
	if err != nil {
		return nil, err
	}
	data, _ := json.Marshal(object{"code": qr.Code})
	req, err := http.NewRequestWithContext(c.ctx, http.MethodPost, origin+"/rpc/pair", bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("Invalid Avi tunnel.")
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{
		Timeout:       15 * time.Second,
		Transport:     &http.Transport{TLSClientConfig: c.tlsConfig, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(req)
	if err != nil {
		return nil, errors.New("Could not reach the Avi tunnel.")
	}
	defer response.Body.Close()
	var credential struct {
		Token     string
		ExpiresAt int64
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, 16385))
	if err != nil || response.StatusCode != 200 || len(payload) > 16384 || json.Unmarshal(payload, &credential) != nil || credential.Token == "" || credential.ExpiresAt <= time.Now().UnixMilli() {
		return nil, errors.New("Could not pair. Generate a new QR code on Desktop.")
	}
	return object{"origin": origin, "token": credential.Token, "expiresAt": credential.ExpiresAt}, nil
}

func (c *Client) execute(r command) (object, error) {
	if r.Op == "pair" {
		return c.pair(r.QR)
	}
	if r.Op == "connect" {
		origin, err := tunnel(r.Origin)
		if err != nil {
			return nil, err
		}
		if c.global != nil || r.Token == "" || strings.ContainsAny(r.Token, "\r\n\t ") {
			return nil, errors.New("Expected a new session with an Avi credential.")
		}
		c.origin, c.token = origin, r.Token
		return c.bootstrap()
	}
	if c.global == nil {
		return nil, disconnected
	}
	result := object{}
	switch r.Op {
	case "tick":
		return c.tick()
	case "refresh":
		return c.refresh()
	case "server":
		var server object
		err := c.global.call("server:info", nil, &server)
		return object{"server": server}, err
	case "open":
		return c.open(r.ID)
	case "create":
		params := object{}
		if r.Path != "" {
			params["projectPath"] = r.Path
		}
		var created conversation
		if err := c.global.call("conversations:create", params, &created); err != nil {
			return nil, err
		}
		c.nextGroups = time.Time{}
		return c.open(created.ID)
	}
	if c.selected == nil || r.ID != c.selected.thread {
		return nil, errors.New("Open the conversation again.")
	}
	switch r.Op {
	case "send":
		return result, c.send(r)
	case "stop":
		return result, c.selected.call("chat:stop", nil, nil)
	case "side":
		if c.parent != "" {
			return nil, unavailable
		}
		var side struct{ Conversation conversation }
		if err := c.selected.call("side-chats:create", nil, &side); err != nil {
			return nil, err
		}
		return c.open(side.Conversation.ID)
	default:
		return nil, unavailable
	}
}

func (c *Client) bootstrap() (object, error) {
	global, err := connect(c.ctx, c.origin, c.token, "", c.tlsConfig)
	if err != nil {
		return nil, err
	}
	previous := c.global
	c.global = global
	result, err := c.refresh()
	if err == nil && previous == nil {
		_, err = c.notifications()
	}
	if err != nil {
		global.close()
		c.global = previous
		return nil, err
	}
	result["methods"] = global.methods
	return result, nil
}

func (c *Client) refresh() (object, error) {
	var catalog modelCatalog
	if err := c.global.call("models:list", nil, &catalog); err != nil {
		return nil, err
	}
	groups, err := c.groups()
	if err != nil {
		return nil, err
	}
	c.catalog = catalog
	return object{"groups": groups, "catalog": catalog.view()}, nil
}

func (c *Client) tick() (object, error) {
	if time.Now().Before(c.retryAfter) {
		return nil, disconnected
	}
	result, err := c.syncSession()
	if err != nil {
		c.backoff = min(30*time.Second, max(2*time.Second, c.backoff*2))
		c.retryAfter = time.Now().Add(c.backoff)
		return nil, err
	}
	c.backoff = 0
	c.pendingDiscovery = nil
	return result, nil
}

func (c *Client) syncSession() (object, error) {
	result := object{}
	for key, value := range c.pendingDiscovery {
		result[key] = value
	}
	select {
	case <-c.global.done:
		fresh, err := c.bootstrap()
		if err != nil {
			return nil, err
		}
		// 2026-12-17: Keep revoked capabilities until the UI receives a successful tick, even if the thread fails to reopen.
		c.pendingDiscovery = fresh
		for key, value := range fresh {
			result[key] = value
		}
		c.nextStatus = time.Time{}
		if c.selected != nil {
			c.selected.close()
		}
	default:
	}
	if c.selected != nil {
		select {
		case <-c.selected.done:
			reopened, err := c.open(c.selected.thread)
			if err != nil {
				return nil, err
			}
			result["chat"] = reopened["chat"]
		default:
			if c.selected.dirty.Load() {
				chat, err := c.snapshot(c.selected)
				if err != nil {
					return nil, err
				}
				result["chat"] = chat
			}
		}
	}
	if time.Now().After(c.nextGroups) {
		groups, err := c.groups()
		if err != nil {
			return nil, err
		}
		result["groups"] = groups
	}
	if time.Now().After(c.nextStatus) {
		notices, err := c.notifications()
		if err != nil {
			return nil, err
		}
		if len(notices) > 0 {
			result["notifications"] = notices
		}
	}
	return result, nil
}
