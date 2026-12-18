package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
	"github.com/Anthonyz5527083/ops-agent/internal/source"
	"k8s.io/client-go/rest"
)

const (
	podPath    = "/api/v1/namespaces/test/pods/api"
	eventsPath = "/api/v1/namespaces/test/events"
)

func clientServer(t *testing.T, handler http.HandlerFunc) *Server {
	t.Helper()
	upstream := httptest.NewServer(handler)
	t.Cleanup(upstream.Close)
	client, err := source.NewClientGo(&rest.Config{Host: upstream.URL, QPS: 100, Burst: 100})
	if err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t)
	s.ClientGo = client
	s.SourceMode = "client-go"
	s.Planner = agent.RulesPlanner{}
	s.Namespace, s.Pod = "test", "api"
	s.Fix.Dir = filepath.Join(s.DataDir, "absent")
	s.LearnedDir = filepath.Join(s.DataDir, "learned")
	s.RunTimeout = 3 * time.Second
	return s
}

func pendingPod(w http.ResponseWriter, uid string) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"metadata":{"name":"api","namespace":"test","uid":%q},"spec":{"containers":[{"name":"main"}]},"status":{"phase":"Pending","containerStatuses":[{"name":"main","state":{"waiting":{"reason":"PodInitializing"}}}]}}`, uid)
}

func apiFailure(w http.ResponseWriter, code int, reason string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	fmt.Fprintf(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":%q,"message":"private upstream detail","code":%d}`, reason, code)
}

func postRun(ctx context.Context, h http.Handler, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, "POST", "/api/run", strings.NewReader(body)))
	return rec
}

func TestClientGoConcurrentRunsKeepSnapshotsAndRecordingsSeparate(t *testing.T) {
	const n = 8
	var reads atomic.Int32
	// Hold each run at its first API read until all sessions have started.
	release := make(chan struct{})

	srv := clientServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("unexpected verb %s", r.Method)
		}
		switch r.URL.Path {
		case podPath:
			id := reads.Add(1)
			if id == n {
				close(release)
			}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			pendingPod(w, fmt.Sprintf("uid-%d", id))
		case eventsPath:
			_, suffix, ok := strings.Cut(r.URL.Query().Get("fieldSelector"), "involvedObject.uid=")
			uid, _, _ := strings.Cut(suffix, ",")
			if !ok || uid == "" {
				t.Error("missing UID selector")
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"items":[{"involvedObject":{"name":"api","kind":"Pod","namespace":"test","uid":%q},"type":"Warning","reason":"FailedMount","message":"configmap \"%s\" not found"}]}`, uid, uid)
		case podPath + "/log":
			apiFailure(w, 400, "BadRequest")
		default:
			t.Errorf("server target escaped: %s", r.URL)
			http.NotFound(w, r)
		}
	})
	srv.MaxInflight = n
	h := srv.Handler()
	meta := httptest.NewRecorder()
	h.ServeHTTP(meta, httptest.NewRequest("GET", "/api/meta", nil))
	if meta.Code != 200 || !strings.Contains(meta.Body.String(), `"cases":[]`) || strings.Contains(meta.Body.String(), "get_metrics") {
		t.Fatal(meta.Body.String())
	}
	var wg sync.WaitGroup
	seen := sync.Map{}
	for i := range n {
		wg.Go(func() {
			input := fmt.Sprintf("request-%d", i)
			rec := postRun(t.Context(), h, fmt.Sprintf(`{"input":%q,"pod":"other","namespace":"prod","record":true}`, input))
			if rec.Code != 200 {
				t.Errorf("%d %s", rec.Code, rec.Body)
				return
			}
			var res struct{ Session agent.Session }
			if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
				t.Error(err)
				return
			}
			s := res.Session
			if s.UserInput != input || s.Diagnosis != agent.ConfigMissing || s.StepsUsed != 4 || len(s.History) != 3 || len(s.Evidence) != 1 || s.Evidence[0].Observation != 2 || s.Evidence[0].Line != 1 || s.History[2].Err == "" {
				t.Errorf("session %d: %+v", i, s)
				return
			}
			fields := strings.Fields(s.History[0].Output)
			if len(fields) < 10 {
				t.Errorf("missing status: %+v", s)
				return
			}
			uid := fields[9]
			for _, key := range []string{s.ID, s.LearnedPath, uid} {
				if _, dup := seen.LoadOrStore(key, true); dup || key == "" {
					t.Errorf("duplicate or empty session/recording/uid %q", key)
				}
			}
			quote := s.Evidence[0].Quote
			if !strings.Contains(quote, uid) || strings.Contains(rec.Body.String(), "private upstream detail") {
				t.Errorf("wrong quote or leaked error: %s", rec.Body)
			}
			saved, err := agent.NewStore(srv.DataDir).Load(s.ID)
			if err != nil || saved.UserInput != input {
				t.Errorf("session mismatch %v", err)
			}
			data, err := os.ReadFile(filepath.Join(s.LearnedPath, "events.txt"))
			if err != nil || string(data) != quote {
				t.Errorf("recording mismatch %q %v", data, err)
			}
			data, err = os.ReadFile(filepath.Join(s.LearnedPath, "meta.json"))
			var meta agent.LearnedMeta
			if err != nil || json.Unmarshal(data, &meta) != nil || meta.SessionID != s.ID || meta.UserInput != input {
				t.Errorf("recording metadata mismatch %s", data)
			}
		})
	}
	wg.Wait()
	if reads.Load() != n {
		t.Fatalf("pod reads=%d, want %d", reads.Load(), n)
	}
}

func TestForbiddenEventListCancelsParallelLog(t *testing.T) {
	logStarted, logStopped := make(chan struct{}), make(chan struct{})
	srv := clientServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case podPath:
			pendingPod(w, "abc")
		case podPath + "/log":
			close(logStarted)
			<-r.Context().Done()
			close(logStopped)
		case eventsPath:
			select {
			case <-logStarted:
				apiFailure(w, 403, "Forbidden")
			case <-r.Context().Done():
				return
			}
		default:
			http.NotFound(w, r)
		}
	})
	rec := postRun(t.Context(), srv.Handler(), `{"record":true}`)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), "list events") || strings.Contains(rec.Body.String(), "private upstream detail") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	select {
	case <-logStopped:
	case <-time.After(2 * time.Second):
		t.Fatal("parallel log was not canceled")
	}
	if _, err := os.Stat(srv.LearnedDir); !os.IsNotExist(err) {
		t.Fatal("recorded incomplete evidence after permission failure")
	}
}

func TestRunCancellationAndAdmission(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		t.Run(fmt.Sprintf("deadline=%t", deadline), func(t *testing.T) {
			started, stopped := make(chan struct{}), make(chan struct{})
			var calls atomic.Int32
			srv := clientServer(t, func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					close(started)
					<-r.Context().Done()
					close(stopped)
					return
				}
				apiFailure(w, 404, "NotFound")
			})
			srv.MaxInflight = 1
			if deadline {
				srv.RunTimeout = 300 * time.Millisecond
			}
			h := srv.Handler()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			result := make(chan *httptest.ResponseRecorder, 1)
			go func() { result <- postRun(ctx, h, "{}") }()
			select {
			case <-started:
			case <-time.After(2 * time.Second):
				t.Fatal("request never reached upstream")
			}
			busy := postRun(t.Context(), h, "{}")
			if busy.Code != 429 || busy.Header().Get("Retry-After") == "" || calls.Load() != 1 {
				t.Fatalf("admission: %d %v", busy.Code, busy.Header())
			}
			want := 504
			if !deadline {
				cancel()
				want = 408
			}
			rec := <-result
			if rec.Code != want {
				t.Fatalf("got %d %s, want %d", rec.Code, rec.Body, want)
			}
			select {
			case <-stopped:
			case <-time.After(time.Second):
				t.Fatal("upstream still running")
			}
			next := postRun(t.Context(), h, "{}")
			if next.Code != 404 {
				t.Fatalf("slot not released or not found swallowed: %d %s", next.Code, next.Body)
			}
		})
	}
}
