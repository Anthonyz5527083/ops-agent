// oncall collects namespace-scoped incidents and keeps an operator-readable journal.
package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"github.com/Anthonyz5527083/ops-agent/internal/source"
	core "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Case struct {
	ID, Key, Kind, Target, Node, UID, State, Finding, Next string
	First, Last                                            time.Time
	Count                                                  int
	History                                                []string
	Plan, TargetUID, Version                               string
	Until                                                  time.Time
	Verified                                               int
	SensorAt                                               time.Time
	// Source marks new sensor records explicitly. Older books encode it in Key.
	Source     string    `json:",omitempty"`
	Signature  string    `json:",omitempty"`
	Action     string    `json:",omitempty"`
	ResolvedAt time.Time `json:",omitzero"`
	Proof      string    `json:",omitempty"`
	Note       string    `json:",omitempty"`
}
type Book struct {
	Namespace string
	Cases     []*Case
	Seen      map[string]string
}
type Desk struct {
	Book
	K      core.CoreV1Interface
	Reader *source.ClientGo
	Path   string
	Now    time.Time
	Repair bool
	Notes  bool
	dirty  bool
	mu     sync.RWMutex
	public []byte
	LastOK time.Time
}

func (d *Desk) change(c *Case, state, note string) {
	c.State = state
	if state == "RECOVERED" {
		c.ResolvedAt, c.Proof = d.Now, note
	}
	c.History = append(c.History, d.Now.Format(time.RFC3339)+"  "+state+" · "+note)
	d.dirty = true
	// JSONL is the local notification stream. Never forward raw log or event text.
	b, _ := json.Marshal(map[string]any{"case": c.ID, "namespace": d.Namespace, "target": c.Target, "node": c.Node, "kind": c.Kind, "state": state, "summary": note, "next": c.Next})
	fmt.Println(string(b))
}
func (c *Case) closed() bool {
	return c.State == "RECOVERED" || c.State == "GONE" || c.State == "COMPLETED"
}
func (d *Desk) active(key string) *Case {
	for i := len(d.Cases) - 1; i >= 0; i-- {
		c := d.Cases[i]
		if c.Key == key && !c.closed() {
			return c
		}
	}
	return nil
}
func (d *Desk) record(key, kind, target, node, uid, finding, next string, count int) *Case {
	if c := d.active(key); c != nil {
		if count > c.Count || c.Finding != finding {
			c.Count = count
			c.Last = d.Now
			c.Finding = finding
			d.dirty = true
		}
		return c
	}
	c := &Case{ID: rand.Text()[:12], Key: key, Kind: kind, Target: target, Node: node, UID: uid, First: d.Now, Last: d.Now, Finding: finding, Next: next, Count: count}
	d.Cases = append(d.Cases, c)
	d.change(c, "OPEN", finding)
	return c
}
func (d *Desk) save() error {
	if !d.dirty {
		return nil
	}
	b, err := json.MarshalIndent(d.Book, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(d.Path), ".incident-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	finalErr := f.Close()
	if err != nil {
		return err
	}
	if finalErr != nil {
		return finalErr
	}
	if err = os.Rename(f.Name(), d.Path); err != nil {
		return err
	}
	// Record the directory update before accepting a new execution intent.
	dir, err := os.Open(filepath.Dir(d.Path))
	if err != nil {
		return err
	}
	err = dir.Sync()
	dir.Close()
	if err != nil {
		return err
	}
	d.mu.Lock()
	d.public = b
	d.mu.Unlock()
	d.dirty = false
	return nil
}
func (d *Desk) load(ns string) error {
	b, e := os.ReadFile(d.Path)
	if os.IsNotExist(e) {
		d.Namespace = ns
		d.Seen = map[string]string{}
		d.dirty = true
		return d.save()
	}
	if e != nil {
		return e
	}
	if json.Unmarshal(b, &d.Book) != nil || d.Namespace != ns || d.Seen == nil {
		return fmt.Errorf("refuse invalid archive or namespace mismatch")
	}
	for _, c := range d.Cases {
		if c == nil {
			return fmt.Errorf("invalid case")
		}
		if c.State == "EXECUTING" {
			c.Plan = ""
			c.Next = "先核对配置版本与实例日志，禁止重放审批。"
			d.change(c, "REVIEW", "重启时发现未完成操作，禁止重试，先核对配置。")
		}
		if c.State != "RECOVERED" && c.Verified != 0 {
			c.Verified = 0
			d.dirty = true
		}
	}
	d.public = b
	return d.save()
}
func (d *Desk) cycle() {
	d.Now = time.Now().UTC()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	// Do not attempt new actions if previous evidence could not be persisted.
	if err := d.save(); err != nil {
		log.Print("storage unavailable")
		return
	}
	sensorsOK := d.sensors(ctx)
	podsOK := d.pods(ctx)
	notesOK := !d.Notes || d.readNotes(ctx)
	if !podsOK {
		// An unavailable API interrupts a consecutive Pod verification.
		for _, c := range d.Cases {
			if c.UID != "" && c.State != "RECOVERED" {
				d.resetCheck(c)
			}
		}
	}
	if err := d.save(); err != nil {
		log.Print("storage unavailable")
		return
	}
	if podsOK && sensorsOK && notesOK {
		d.mu.Lock()
		d.LastOK = time.Now()
		d.mu.Unlock()
	} else {
		log.Print("partial collection: check RBAC, sensors or API availability")
	}
}
func main() {
	ns := os.Getenv("POD_NAMESPACE")
	if ns == "" {
		log.Fatal("POD_NAMESPACE required")
	}
	cfg, err := rest.InClusterConfig()
	if err != nil {
		log.Fatal("in-cluster config required")
	}
	cfg.Timeout = 6 * time.Second
	k, e := core.NewForConfig(cfg)
	if e != nil {
		log.Fatal("client init")
	}
	reader, e := source.NewClientGo(cfg)
	if e != nil {
		log.Fatal("reader init")
	}
	d := &Desk{K: k, Reader: reader, Path: "/cases/book.json", Now: time.Now().UTC(), Repair: ns == lab && os.Getenv("ALLOW_LAB_REPAIR") == "mode-v1"}
	d.Notes = os.Getenv("READ_SOLUTION_NOTES") == "true"
	if e = d.load(ns); e != nil {
		log.Fatal(e)
	}
	go func() {
		for {
			d.cycle()
			time.Sleep(6 * time.Second)
		}
	}()
	srv := http.Server{Addr: "127.0.0.1:8090", ReadHeaderTimeout: 4 * time.Second, WriteTimeout: 12 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || (!strings.HasPrefix(r.Host, "127.0.0.1:") && !strings.HasPrefix(r.Host, "localhost:")) {
			http.Error(w, "local read-only", 403)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		switch r.URL.Path {
		case "/api/knowledge":
			b, err := d.knowledgeJSON()
			if err != nil {
				http.Error(w, "knowledge unavailable", 503)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write(b)
		case "/api/cases":
			d.mu.RLock()
			b, ts := d.public, d.LastOK
			d.mu.RUnlock()
			w.Header().Set("X-Last-Success", ts.UTC().Format(time.RFC3339))
			w.Header().Set("Content-Type", "application/json")
			w.Write(b)
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(page)
		default:
			http.NotFound(w, r)
		}
	})}
	log.Fatal(srv.ListenAndServe())
}
