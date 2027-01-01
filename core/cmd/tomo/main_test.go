package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestFlagOrdering(t *testing.T) {
	fs := flag.NewFlagSet("send", flag.ContinueOnError)
	target := fs.String("target", "", "")
	wait := fs.Bool("wait", false, "")
	if err := parseFlags(fs, []string{"room", "hello", "--target", "A", "--wait", "--", "--prompt"}); err != nil {
		t.Fatal(err)
	}
	if !*wait || *target != "A" || !slices.Equal(fs.Args(), []string{"room", "hello", "--prompt"}) {
		t.Fatal("flag incorrectly included in prompt")
	}
}
func TestMCPStdioForwarding(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent/tools" || r.Header.Get("Authorization") != "Bearer private-grant" {
			t.Error("missing capability")
		}
		var in struct {
			Name      string
			Arguments map[string]string
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Name != "tomo_ask_user" || in.Arguments["question"] != "which?" {
			t.Error("wrong input")
		}
		fmt.Fprintln(w, `{"next":"accepted"}`)
	}))
	defer srv.Close()
	t.Setenv("TOMO_GRANT", "private-grant")
	in := strings.NewReader(`{"id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"method":"notifications/initialized"}
{"id":"2","method":"tools/list"}
{"id":3,"method":"tools/call","params":{"name":"tomo_ask_user","arguments":{"question":"which?"}}}
{"id":4,"method":"unhandled"}
`)
	var buf bytes.Buffer
	if err := serveMCP(srv.URL, in, &buf); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 4 || !strings.Contains(lines[1], "tomo_delegate") || !strings.Contains(lines[2], "accepted") || !strings.Contains(lines[3], "-32601") || strings.Contains(buf.String(), "private-grant") {
		t.Fatal("bad stdio response")
	}
	for _, name := range []string{"tomo_handoff", "tomo_retry", "tomo_checkpoint", "tomo_verify"} {
		if !strings.Contains(lines[1], name) {
			t.Errorf("missing %s", name)
		}
	}
}
func TestGrantedTaskCLI(t *testing.T) {
	t.Setenv("TOMO_GRANT", "test")
	type request struct {
		Name      string
		Arguments map[string]any
	}
	requests := make(chan request, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent/tools" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("unexpected client")
		}
		var q request
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			t.Error(err)
		}
		requests <- q
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer srv.Close()
	if err := cmdAgent(srv.URL, "tasks", []string{"open", "child", "--view", "tiles"}); err != nil {
		t.Fatal(err)
	}
	if q := <-requests; q.Name != "tomo_tasks" || q.Arguments["action"] != "open" || q.Arguments["run_id"] != "child" || q.Arguments["view"] != "tiles" {
		t.Fatal(q)
	}
	if err := cmdAgent(srv.URL, "relay", []string{"--steer", "child", "change"}); err != nil {
		t.Fatal(err)
	}
	if q := <-requests; q.Name != "tomo_send" || q.Arguments["steer"] != true {
		t.Fatal(q)
	}
	if err := cmdDelegate(srv.URL, []string{`{"tasks":[]}`, "--view", "window"}); err != nil {
		t.Fatal(err)
	}
	if q := <-requests; q.Name != "tomo_delegate" || q.Arguments["view"] != "window" {
		t.Fatal(q)
	}
	for _, tc := range []struct{ name, field, value string }{
		{"checkpoint", "summary", "still working"}, {"handoff", "member", "A"}, {"retry", "run_id", "last"}, {"verify", "action", "start"},
	} {
		data, _ := json.Marshal(map[string]string{tc.field: tc.value})
		if err := cmdAgent(srv.URL, tc.name, []string{string(data)}); err != nil {
			t.Fatal(err)
		}
		if q := <-requests; q.Name != "tomo_"+tc.name || q.Arguments[tc.field] != tc.value {
			t.Fatal(q)
		}
		if err := cmdAgent(srv.URL, tc.name, []string{"[]"}); err == nil {
			t.Fatal("accepted a non-object")
		}
	}
	if err := cmdAgent(srv.URL, "tasks", []string{"update", "msg_test"}); err != nil {
		t.Fatal(err)
	}
	if q := <-requests; q.Name != "tomo_tasks" || q.Arguments["message_id"] != "msg_test" {
		t.Fatal(q)
	}
	if err := cmdAgent(srv.URL, "tasks", []string{"results", "prior"}); err != nil {
		t.Fatal(err)
	}
	if q := <-requests; q.Name != "tomo_tasks" || q.Arguments["action"] != "results" || q.Arguments["run_id"] != "prior" {
		t.Fatal(q)
	}
	if err := cmdAgent(srv.URL, "tasks", []string{"continuation", "off"}); err != nil {
		t.Fatal(err)
	}
	if q := <-requests; q.Name != "tomo_tasks" || q.Arguments["action"] != "continuation" || q.Arguments["auto_resume"] != false {
		t.Fatal(q)
	}
	if err := cmdAgent(srv.URL, "tasks", []string{"continuation", "other"}); err == nil {
		t.Fatal("invalid mode")
	}
	if err := cmdDelegate(srv.URL, []string{`{"tasks":[]}`, "--manual"}); err != nil {
		t.Fatal(err)
	}
	if q := <-requests; q.Name != "tomo_delegate" || q.Arguments["auto_resume"] != false {
		t.Fatal(q)
	}
	if err := cmdAgent(srv.URL, "tasks", []string{"stop"}); err == nil {
		t.Fatal("no id")
	}
	if err := cmdDelegate(srv.URL, []string{`{"tasks":[]}`, "--wait"}); err == nil {
		t.Fatal("agent cannot wait on its own turn")
	}
}
func TestOpenSeveralViews(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data struct {
			View string
			IDs  []string `json:"room_ids"`
		}
		if r.Method != "POST" || r.URL.Path != "/api/rooms/main/open" || json.NewDecoder(r.Body).Decode(&data) != nil || data.View != "tiles" || !slices.Equal(data.IDs, []string{"second", "first"}) {
			t.Error("invalid selection", data)
		}
		requests++
		fmt.Fprint(w, `{"requested":"tiles"}`)
	}))
	defer srv.Close()
	if err := cmdOpen(srv.URL, []string{"main", "--view", "tiles", "--with", "second, first"}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"main", "--with", "a,b"}, {"main", "--view", "window", "--with", "a, "}, {"main", "--view", "tiles", "--with", "a", "--message", "m"}} {
		if err := cmdOpen(srv.URL, args); err == nil {
			t.Fatal("invalid layout", args)
		}
	}
	if requests != 1 {
		t.Fatal("multiple calls", requests)
	}
}
