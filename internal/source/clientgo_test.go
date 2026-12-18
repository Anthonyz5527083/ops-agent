package source

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/client-go/rest"
)

func testReader(t *testing.T, handler http.HandlerFunc) Reader {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClientGo(&rest.Config{Host: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	reader, err := NewReader(ModeClientGo, "", nil, client)
	if err != nil {
		t.Fatal(err)
	}
	return reader
}

func TestEventsFirstPinsPodAndFiltersOldUID(t *testing.T) {
	var gets atomic.Int32
	reader := testReader(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/namespaces/test/pods/app":
			gets.Add(1)
			fmt.Fprint(w, `{"metadata":{"namespace":"test","name":"app","uid":"fresh"},"spec":{"containers":[{"name":"worker","env":[{"name":"PASSWORD","value":"never-copy"}]}]},"status":{"phase":"Pending","initContainerStatuses":[{"name":"init","state":{"waiting":{"reason":"PodInitializing"}}}]}}`)
		case "/api/v1/namespaces/test/events":
			sel, err := fields.ParseSelector(r.URL.Query().Get("fieldSelector"))
			if err != nil {
				t.Error(err)
				return
			}
			for key, want := range map[string]string{"involvedObject.name": "app", "involvedObject.kind": "Pod", "involvedObject.uid": "fresh"} {
				if got, ok := sel.RequiresExactMatch(key); !ok || got != want {
					t.Errorf("selector %v missing %s=%s", sel, key, want)
				}
			}
			// Deliberately ignore the selector on the server.
			fmt.Fprint(w, `{"items":[
                {"involvedObject":{"kind":"Pod","name":"app","namespace":"test","uid":"old"},"type":"Warning","reason":"FailedScheduling","message":"Insufficient cpu"},
                {"involvedObject":{"kind":"Pod","name":"app","namespace":"test","uid":"fresh"},"type":"Normal","reason":"Scheduled","message":"done"},
                {"involvedObject":{"kind":"Pod","name":"app","namespace":"test","uid":"fresh"},"type":"Warning","reason":"FailedMount","message":"missing\nconfig"}
            ]}`)
		default:
			t.Errorf("unexpected API path %s", r.URL)
			http.NotFound(w, r)
		}
	})
	q := Query{Namespace: "test", Pod: "app"}
	events, err := reader.Events(t.Context(), q)
	if err != nil || events != "Warning FailedMount missing config\nNormal Scheduled done" {
		t.Fatalf("events=%q err=%v", events, err)
	}
	status, err := reader.PodStatus(t.Context(), q)
	if err != nil || !strings.Contains(status, "Reason: PodInitializing") || strings.Contains(status, "never-copy") || gets.Load() != 1 {
		t.Fatalf("status=%q gets=%d err=%v", status, gets.Load(), err)
	}
	if _, err := reader.Events(t.Context(), Query{Namespace: "other", Pod: "app"}); err == nil {
		t.Fatal("accepted a different target")
	}
}

func TestLogIsBoundedAndDiscardedOnReplacement(t *testing.T) {
	for _, replace := range []bool{false, true} {
		t.Run(fmt.Sprintf("replace=%t", replace), func(t *testing.T) {
			var gets atomic.Int32
			reader := testReader(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/namespaces/test/pods/app":
					uid := "initial"
					if gets.Add(1) > 1 && replace {
						uid = "next"
					}
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprintf(w, `{"metadata":{"namespace":"test","name":"app","uid":%q},"spec":{"containers":[{"name":"main"}]}}`, uid)
				case "/api/v1/namespaces/test/pods/app/log":
					q := r.URL.Query()
					if q.Get("container") != "main" || q.Get("tailLines") != "200" || q.Get("limitBytes") != "32768" {
						t.Errorf("bad log options: %v", q)
					}
					fmt.Fprint(w, strings.Repeat("x", 40000))
				default:
					t.Errorf("unknown request %s", r.URL)
					http.NotFound(w, r)
				}
			})
			out, err := reader.Log(t.Context(), Query{Namespace: "test", Pod: "app"})
			if replace {
				if e, ok := errors.AsType[*ReadError](err); !ok || e.Status != 409 || out != "" {
					t.Fatalf("replacement len=%d err=%v", len(out), err)
				}
			} else if err != nil || len(out) != 32768 {
				t.Fatalf("len=%d err=%v", len(out), err)
			}
		})
	}
}
