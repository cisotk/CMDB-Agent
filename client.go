package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Client talks to CISOTK. It makes two calls, both going out over HTTPS:
//
//	POST /cmdb/agent/join    once: the join key against this machine's own token
//	POST /cmdb/agent/report  the facts, or only "nothing changed"
//
// CISOTK can only answer with the Answer below. There is no way to send the
// agent a command, a file, a path or an update.
type Client struct {
	api, token string
	http       *http.Client
}

// Answer is all that CISOTK can say.
type Answer struct {
	Token string `json:"token"` // to join: this machine's token
	Again bool   `json:"again"` // to "nothing changed": I don't have your facts, send them
}

var (
	errRemoved = errors.New("this machine was removed from the CMDB in CISOTK")
	errRefused = errors.New("CISOTK refused the key or token")
)

func newClient(api, token string) *Client {
	tr := http.DefaultTransport.(*http.Transport).Clone() // honours HTTPS_PROXY
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	return &Client{api: api, token: token, http: &http.Client{Transport: tr, Timeout: 60 * time.Second,
		// a redirect could carry the token elsewhere
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (c *Client) post(ctx context.Context, path string, in any) (Answer, error) {
	var a struct {
		Message string `json:"message"`
		Data    Answer `json:"data"`
	}
	var body bytes.Buffer
	z := gzip.NewWriter(&body)
	if err := json.NewEncoder(z).Encode(in); err != nil {
		return a.Data, err
	}
	if err := z.Close(); err != nil {
		return a.Data, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.api+path, &body)
	if err != nil {
		return a.Data, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set("User-Agent", "cisotk-cmdb-agent/"+version)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return a.Data, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	parsed := json.Unmarshal(raw, &a) == nil
	switch {
	case res.StatusCode == http.StatusOK && parsed:
		return a.Data, nil
	case res.StatusCode == http.StatusGone && parsed:
		return a.Data, errRemoved
	case res.StatusCode == http.StatusUnauthorized:
		return a.Data, errRefused
	}
	return a.Data, fmt.Errorf("CISOTK answered %d %s", res.StatusCode, a.Message)
}

// State is the only file the agent writes.
type State struct {
	Token string    `json:"token,omitempty"`
	Key   string    `json:"key,omitempty"`   // fingerprint of the key it joined with: a new key joins again
	Print string    `json:"print,omitempty"` // fingerprint of the facts sent last
	Full  time.Time `json:"full"`            // when they were sent
	Gone  bool      `json:"gone,omitempty"`  // removed in CISOTK: stay quiet
}

func hash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:16]) }

func loadState(dir string) State {
	var s State
	if b, err := os.ReadFile(filepath.Join(dir, "state.json")); err == nil {
		_ = json.Unmarshal(b, &s) // unreadable: the same as the first time
	}
	return s
}

func (s State) save(dir string) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(dir, "state.new")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "state.json"))
}

const fullEvery = 24 * time.Hour // the facts are sent again at least this often

// report tells CISOTK about the machine, joining first when it has to.
func report(ctx context.Context, c Config, dir string, f Facts, now time.Time) (string, error) {
	s := loadState(dir)
	if c.Key != "" && s.Key != hash(c.Key) { // new, or installed again with another key
		a, err := newClient(c.API, "").post(ctx, "/cmdb/agent/join", map[string]string{"key": c.Key, "machine": hash("cisotk-cmdb|" + machineID()), "version": version})
		if err != nil {
			return "", fmt.Errorf("couldn't join: %w", err)
		}
		if a.Token == "" {
			return "", errors.New("couldn't join: CISOTK sent no token")
		}
		s = State{Token: a.Token, Key: hash(c.Key)}
		if err := s.save(dir); err != nil {
			return "", err
		}
	}
	if s.Gone {
		return "This machine was removed in CISOTK. Nothing is sent.", nil
	}
	if s.Token == "" {
		return "", errors.New("no join key: put the one from the CMDB page in agent.conf (key = ...)")
	}
	cl := newClient(c.API, s.Token)
	print := f.print()
	said := ""
	if print == s.Print && now.Sub(s.Full) < fullEvery {
		a, err := cl.post(ctx, "/cmdb/agent/report", map[string]any{"version": version, "same": true})
		if err != nil {
			return "", s.end(dir, err)
		}
		if !a.Again {
			return "Nothing changed since the last report.", nil
		}
	}
	if _, err := cl.post(ctx, "/cmdb/agent/report", map[string]any{"version": version, "facts": f}); err != nil {
		return "", s.end(dir, err)
	}
	s.Print, s.Full, said = print, now, "Sent."
	return said, s.save(dir)
}

// end remembers that the machine was removed, so that it stops asking.
func (s State) end(dir string, err error) error {
	if errors.Is(err, errRemoved) {
		return errors.Join(err, State{Key: s.Key, Gone: true}.save(dir))
	}
	return err
}
