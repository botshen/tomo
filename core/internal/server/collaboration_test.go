package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tomo.dev/core/internal/model"
	"tomo.dev/core/internal/room"
	"tomo.dev/core/internal/runtime"
)

type bridge chan *runtime.Team

func (b bridge) Run(ctx context.Context, req runtime.Request, emit func(runtime.Chunk)) (runtime.Result, error) {
	if req.Prompt == "hold" {
		select {
		case b <- req.Team:
		case <-ctx.Done():
		}
		<-ctx.Done()
		return runtime.Result{}, ctx.Err()
	}
	emit(runtime.Chunk{TextDelta: "ready"})
	return runtime.Result{}, nil
}

func TestToolGrantAndCollaborationAPI(t *testing.T) {
	calls := make(bridge, 8)
	svc := room.NewService(t.TempDir(), calls)
	rm := svc.CreateRoom("API", []model.Member{{Alias: "A"}, {Alias: "B"}}, "")
	api := New(svc, nil, nil)
	call := func(method, path, body, grant string, status int, dest any) {
		t.Helper()
		r := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
		if grant != "" {
			r.Header.Set("Authorization", "Bearer "+grant)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: expected %d, got %d %s", path, status, w.Code, w.Body)
		}
		if dest != nil {
			if err := json.Unmarshal(w.Body.Bytes(), dest); err != nil {
				t.Fatal(err)
			}
		}
	}
	req := httptest.NewRequest("POST", "/api/rooms/"+rm.ID+"/messages", strings.NewReader(`{"content":"hold"}`))
	req.Header.Set("Origin", "https://untrusted.example")
	w := httptest.NewRecorder()
	api.ServeHTTP(w, req)
	if w.Code != 403 || len(svc.Runs("", "", true)) > 0 {
		t.Fatal("drive-by delegation")
	}
	call("POST", "rooms/"+rm.ID+"/messages", `{"content":"hold"}`, "", 202, nil)
	var team *runtime.Team
	select {
	case team = <-calls:
	case <-time.After(time.Second):
		t.Fatal("model not started")
	}
	cmd := `{"name":"tomo_delegate","arguments":{"tasks":[{"member":"B","prompt":"from A","context":"relevant"}]}}`
	call("POST", "agent/tools", cmd, "", 403, nil)
	call("POST", "agent/tools", cmd, strings.Repeat("A", 48), 403, nil)
	call("POST", "agent/tools", `{"name":"tomo_delegate","arguments":{},"room_id":"overridden"}`, team.Grant, 400, nil)
	var data struct{ Tasks []model.Dispatch }
	call("POST", "agent/tools", cmd, team.Grant, 200, &data)
	if len(data.Tasks) != 1 {
		t.Fatal("missing handoff")
	}
	call("GET", "runs/"+data.Tasks[0].RunID+"/wait?timeout=2", "", "", 200, nil)
	var refs struct{ References []model.Reference }
	call("GET", "rooms/"+data.Tasks[0].RoomID+"/context", "", "", 200, &refs)
	if len(refs.References) != 1 || refs.References[0].Text != "hold" {
		t.Fatal(refs)
	}
	call("POST", "runs/"+team.RunID+"/steer", `{"queue":true,"content":"later"}`, "", 202, nil)
	call("POST", "runs/"+team.RunID+"/stop", "", "", 200, nil)
	call("GET", "runs/"+team.RunID+"/wait?timeout=2", "", "", 200, nil)
	call("POST", "agent/tools", cmd, team.Grant, 403, nil)
	call("POST", "runs/"+team.RunID+"/steer", `{"content":"late"}`, "", 409, nil)
	var result room.Batch
	call("POST", "rooms/"+rm.ID+"/delegate", `{"tasks":[{"member":"A","prompt":"first"},{"member":"B","prompt":"second"}],"auto_resume":false}`, "", 202, &result)
	call("GET", "runs/"+result.Run.ID+"/wait?timeout=2", "", "", 200, nil)
	var resumed struct{ Run model.Run }
	call("POST", "runs/"+result.Run.ID+"/resume", "{}", "", 200, &resumed)
	call("GET", "runs/"+resumed.Run.ID+"/wait?timeout=2", "", "", 200, nil)
	var resultText struct{ Result string }
	call("GET", "runs/"+resumed.Run.ID+"/result", "", "", 200, &resultText)
	if resultText.Result != "ready" {
		t.Fatal(resultText)
	}
	var history struct{ Runs []model.RunListItem }
	call("GET", "runs?room_id="+rm.ID+"&view=history", "", "", 200, &history)
	if len(history.Runs) == 0 || history.Runs[0].ID != resumed.Run.ID {
		t.Fatal("missing latest run in task history")
	}
	call("GET", "runs?view=history", "", "", 400, nil)
	call("GET", "runs?room_id="+rm.ID+"&view=history&active=true", "", "", 400, nil)
	call("GET", "runs?room_id="+rm.ID+"&view=history&root_id=other", "", "", 400, nil)
	call(http.MethodPatch, "rooms/"+rm.ID+"/team", `{"mode":"off"}`, "", 200, nil)
}
