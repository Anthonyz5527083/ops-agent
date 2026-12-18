package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	v1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	core "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// ClientGo shares only the transport and API rate limiter between runs.
type ClientGo struct{ core core.CoreV1Interface }

func LoadClientGo() (*ClientGo, error) {
	config, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(), &clientcmd.ConfigOverrides{},
	).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("client-go config: %w", err)
	}
	return NewClientGo(config)
}

func NewClientGo(config *rest.Config) (*ClientGo, error) {
	cfg := rest.CopyConfig(config)
	if cfg.Timeout == 0 {
		cfg.Timeout = 10 * time.Second
	}
	if cfg.QPS == 0 {
		cfg.QPS = 10
	}
	if cfg.Burst == 0 {
		cfg.Burst = 20
	}
	client, err := core.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("client-go: %w", err)
	}
	return &ClientGo{core: client}, nil
}

// ReadError stops the investigation. Never forward raw API response bodies.
type ReadError struct {
	Status int
	Action string
}

func (e *ReadError) Error() string {
	return fmt.Sprintf("client-go: %s (%d %s)", e.Action, e.Status, http.StatusText(e.Status))
}

func readError(ctx context.Context, action string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	code := http.StatusBadGateway
	switch {
	case apierrors.IsUnauthorized(err):
		code = http.StatusUnauthorized
	case apierrors.IsForbidden(err):
		code = http.StatusForbidden
	case apierrors.IsNotFound(err):
		code = http.StatusNotFound
	case apierrors.IsTooManyRequests(err):
		code = http.StatusTooManyRequests
	case apierrors.IsTimeout(err), apierrors.IsServerTimeout(err), errors.Is(err, context.DeadlineExceeded):
		code = http.StatusGatewayTimeout
	}
	return &ReadError{code, action}
}

// A podReader belongs to exactly one investigation. The first tool pins a
// single Pod snapshot even when an LLM asks for events or logs first.
type podReader struct {
	client *ClientGo
	mu     sync.Mutex
	pod    *v1.Pod
}

func (*podReader) Mode() Mode { return ModeClientGo }

func (r *podReader) snapshot(ctx context.Context, q Query) (*v1.Pod, error) {
	if err := ValidateTarget(q.Namespace, q.Pod); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.pod == nil {
		p, err := r.client.core.Pods(q.Namespace).Get(ctx, q.Pod, metav1.GetOptions{})
		if err != nil {
			return nil, readError(ctx, "get pods", err)
		}
		if p.UID == "" || p.Name != q.Pod || p.Namespace != q.Namespace {
			return nil, &ReadError{http.StatusBadGateway, "invalid pod identity"}
		}
		r.pod = p
	}
	if r.pod.Name != q.Pod || r.pod.Namespace != q.Namespace {
		return nil, &ReadError{http.StatusConflict, "pod target changed"}
	}
	return r.pod, nil
}

func (r *podReader) PodStatus(ctx context.Context, q Query) (string, error) {
	pod, err := r.snapshot(ctx, q)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	ready, restarts := 0, int32(0)
	for _, s := range pod.Status.ContainerStatuses {
		if s.Ready {
			ready++
		}
		restarts += s.RestartCount
	}
	fmt.Fprintf(&b, "NAME READY STATUS RESTARTS UID\n%s %d/%d %s %d %s\n", pod.Name, ready, len(pod.Spec.Containers), pod.Status.Phase, restarts, pod.UID)
	// Keep status lines compatible with the offline rules. Never dump the Pod spec.
	for _, group := range [][]v1.ContainerStatus{pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses} {
		for _, s := range group {
			fmt.Fprintf(&b, "Container: %s\n", s.Name)
			if w := s.State.Waiting; w != nil {
				fmt.Fprintf(&b, "Reason: %s\n", w.Reason)
			}
			if s.State.Running != nil {
				b.WriteString("State: Running\n")
			}
			for _, state := range []v1.ContainerState{s.State, s.LastTerminationState} {
				if term := state.Terminated; term != nil {
					fmt.Fprintf(&b, "Reason: %s\nExit Code: %d\n", term.Reason, term.ExitCode)
				}
			}
		}
	}
	return strings.TrimSpace(b.String()), nil
}

func eventTime(e *v1.Event) time.Time {
	if e.Series != nil && !e.Series.LastObservedTime.IsZero() {
		return e.Series.LastObservedTime.Time
	}
	if !e.LastTimestamp.IsZero() {
		return e.LastTimestamp.Time
	}
	if !e.EventTime.IsZero() {
		return e.EventTime.Time
	}
	return e.CreationTimestamp.Time
}

func (r *podReader) Events(ctx context.Context, q Query) (string, error) {
	pod, err := r.snapshot(ctx, q)
	if err != nil {
		return "", err
	}
	selector := fields.Set{"involvedObject.uid": string(pod.UID), "involvedObject.kind": "Pod", "involvedObject.name": pod.Name}.AsSelector()
	list, err := r.client.core.Events(pod.Namespace).List(ctx, metav1.ListOptions{FieldSelector: selector.String()})
	if err != nil {
		return "", readError(ctx, "list events", err)
	}
	events := make([]*v1.Event, 0, len(list.Items))
	for i := range list.Items {
		e := &list.Items[i]
		ref := e.InvolvedObject
		if ref.Kind == "Pod" && ref.UID == pod.UID && ref.Name == pod.Name && ref.Namespace == pod.Namespace {
			events = append(events, e)
		}
	}
	// The planner sees a short window. Surface recent warnings first.
	sort.SliceStable(events, func(i, j int) bool {
		a, b := events[i], events[j]
		if (a.Type == v1.EventTypeWarning) != (b.Type == v1.EventTypeWarning) {
			return a.Type == v1.EventTypeWarning
		}
		return eventTime(a).After(eventTime(b))
	})
	var b strings.Builder
	for _, e := range events {
		fmt.Fprintf(&b, "%s %s %s\n", e.Type, e.Reason, strings.Join(strings.Fields(e.Message), " "))
	}
	return strings.TrimSpace(b.String()), nil
}

func (r *podReader) Log(ctx context.Context, q Query) (string, error) {
	p, err := r.snapshot(ctx, q)
	if err != nil {
		return "", err
	}
	container := q.Container
	if container == "" && len(p.Spec.Containers) > 0 {
		container = p.Spec.Containers[0].Name
	}
	tail, limit := int64(200), int64(32<<10)
	pods := r.client.core.Pods(p.Namespace)
	stream, err := pods.GetLogs(p.Name, &v1.PodLogOptions{Container: container, TailLines: &tail, LimitBytes: &limit}).Stream(ctx)
	if err != nil {
		// A Pending Pod may never have produced a log. Its events still matter.
		if apierrors.IsBadRequest(err) {
			return "", errors.New("pod log unavailable (container may not have started)")
		}
		return "", readError(ctx, "get pods/log", err)
	}
	data, err := io.ReadAll(io.LimitReader(stream, limit))
	stream.Close()
	if err != nil {
		return "", readError(ctx, "read pods/log", err)
	}
	// The log subresource takes a name, not a UID. Discard bytes on replacement.
	current, err := pods.Get(ctx, p.Name, metav1.GetOptions{})
	if err != nil {
		return "", readError(ctx, "recheck pods after log", err)
	}
	if current.UID != p.UID {
		return "", &ReadError{http.StatusConflict, "pod replaced during log read"}
	}
	return string(data), nil
}

func (*podReader) Metrics(context.Context, Query) (string, error) {
	return "", errors.New("metrics are unavailable for client-go")
}
