package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Anthonyz5527083/ops-agent/internal/knowledge"
	"github.com/Anthonyz5527083/ops-agent/internal/why"
)

func TestOfflineFlags(t *testing.T) {
	t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "missing"))
	for name, kind := range map[string]string{"mount": "FailedMount", "oom": "OOMKilled", "exit137": "Exit137", "image": "ImagePullBackOff"} {
		var b bytes.Buffer
		if e := run([]string{"--demo", name, "--lang", "zh", "-o", "json"}, &b); e != nil {
			t.Fatal(e)
		}
		var got why.Report
		if json.Unmarshal(b.Bytes(), &got) != nil || got.Kind != kind || got.Next == "" {
			t.Fatal(b.String())
		}
	}
	for _, args := range [][]string{{"pod", "--demo", "oom"}, {"--demo", "bad"}, {"--demo", "oom", "--history", "file"}, {"--timeout", "0s"}, {"pod", "-n", "INVALID"}, {"--demo", "image", "-o", "yaml"}} {
		if run(args, &bytes.Buffer{}) == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}
func TestClientReadOnlyAndPinned(t *testing.T) {
	for _, mode := range []string{"mount", "forbidden", "replaced", "ready", "old", "missing", "partial-list", "paged"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					t.Errorf("unexpected %s", r.Method)
				}
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/v1/namespaces/lab/pods/app":
					id := "uid"
					if calls.Add(1) > 1 && mode == "replaced" {
						id = "other"
					}
					if mode == "missing" {
						http.NotFound(w, r)
						return
					}
					phase := "Pending"
					if mode == "ready" {
						phase = "Running"
					}
					fmt.Fprintf(w, `{"metadata":{"namespace":"lab","name":"app","uid":%q},"spec":{"volumes":[{"name":"cfg","configMap":{"name":"settings","items":[{"key":"mode","path":"mode"}]}}]},"status":{"phase":%q,"conditions":[{"type":"Ready","status":"True"}]}}`, id, phase)
				case "/api/v1/namespaces/lab/events":
					if !strings.Contains(r.URL.Query().Get("fieldSelector"), "involvedObject.uid=uid") {
						t.Error("no UID filter")
					}
					if mode == "forbidden" {
						http.Error(w, "PRIVATE", 403)
						return
					}
					id := "uid"
					if mode == "old" {
						id = "replaced"
					}
					token := ""
					if mode == "paged" && r.URL.Query().Get("continue") == "" {
						fmt.Fprint(w, `{"metadata":{"continue":"more"},"items":[]}`)
						return
					}
					if mode == "partial-list" {
						token = "more"
					}
					fmt.Fprintf(w, `{"metadata":{"continue":%q},"items":[{"metadata":{"namespace":"lab"},"involvedObject":{"kind":"Pod","uid":%q,"name":"app","namespace":"lab"},"type":"Warning","reason":"FailedMount","message":"PRIVATE configmap references non-existent config key: mode"}]}`, token, id)
				default:
					t.Errorf("unexpected path %s", r.URL)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			dir := t.TempDir()
			config := fmt.Sprintf(`apiVersion: v1
kind: Config
clusters:
- name: local
  cluster:
    server: %s
contexts:
- name: dev
  context:
    cluster: local
    namespace: lab
current-context: dev
`, server.URL)
			filename := filepath.Join(dir, "config")
			if e := os.WriteFile(filename, []byte(config), 0600); e != nil {
				t.Fatal(e)
			}
			lib := knowledge.Library{Version: knowledge.Version, Namespace: "lab", Entries: []knowledge.Entry{{ID: "prior", Target: "app", Proof: "Ready x2", Kind: "FailedMount", Signature: "config-key:mode@settings", Source: "pod", Action: "verified fix", ResolvedAt: time.Now().Add(-time.Hour)}}}
			history := filepath.Join(dir, "kb.json")
			data, _ := json.Marshal(lib)
			if e := os.WriteFile(history, data, 0600); e != nil {
				t.Fatal(e)
			}
			var b bytes.Buffer
			err := run([]string{"app", "--kubeconfig", filename, "--context", "dev", "--history", history, "-o", "json"}, &b)
			if mode == "replaced" || mode == "missing" {
				if err == nil || b.Len() != 0 {
					t.Fatal("unconfirmed Pod accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var got why.Report
			if json.Unmarshal(b.Bytes(), &got) != nil || strings.Contains(b.String(), "PRIVATE") {
				t.Fatal("raw or invalid output")
			}
			want := map[string]string{"old": "Unknown", "forbidden": "Unknown", "ready": "Ready", "partial-list": "Unknown"}[mode]
			if want == "" {
				want = "FailedMount"
			}
			if got.Kind != want || got.Partial != (mode == "forbidden" || mode == "partial-list") || got.History == nil || (got.History.Total == 1) != (want == "FailedMount") {
				t.Fatal(b.String())
			}
			if _, e := readLibrary(history, "other"); e == nil {
				t.Fatal("mismatched archive")
			}
		})
	}
}

func TestHistoryRejectsInvalidEntries(t *testing.T) {
	e := knowledge.Entry{ID: "one", Target: "app", Kind: "OOMKilled", Proof: "verified", Source: "pod", ResolvedAt: time.Now()}
	bad := e
	bad.Proof = ""
	control := e
	control.Note = "unsafe\x1b"
	for _, entries := range [][]knowledge.Entry{{bad}, {e, e}, {control}} {
		blob, _ := json.Marshal(knowledge.Library{Version: knowledge.Version, Namespace: "lab", Entries: entries})
		path := filepath.Join(t.TempDir(), "knowledge.json")
		if err := os.WriteFile(path, blob, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readLibrary(path, "lab"); err == nil {
			t.Fatal("unsafe history accepted")
		}
	}
}
