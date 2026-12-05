package agent

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeDocker is an in-repo test double for the Docker Engine API. It
// implements exactly the endpoints the agent's Docker client uses,
// with Docker's response shapes ({"Id": ...} on create, plain arrays
// on list, {"message": ...} on errors) and failure injection. It is
// NOT a Docker daemon: passing tests against it prove the client's
// HTTP behaviour, not real-daemon compatibility.
type fakeDocker struct {
	srv *httptest.Server

	mu         sync.Mutex
	containers map[string]*fakeContainer
	seq        int
	pulled     []string
	lastCreate map[string]any // decoded body of the last containers/create

	FailPull bool // images/create returns 500
	// TamperMemoryOnInspect makes the inspect endpoint report double
	// the stored Memory (create read-back drift injection).
	TamperMemoryOnInspect bool
}

type fakeContainer struct {
	ID    string
	Name  string
	Image string
	State string // created | running | exited
	// HostConfig as stored from the create/update bodies (inspect
	// reads it back, like a real daemon).
	HostConfig map[string]any
}

func newFakeDocker(t *testing.T) *fakeDocker {
	t.Helper()
	f := &fakeDocker{containers: map[string]*fakeContainer{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/", f.handle)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeDocker) URL() string { return f.srv.URL }

func (f *fakeDocker) Count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.containers)
}

func (f *fakeDocker) Pulled() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.pulled...)
}

func (f *fakeDocker) LastCreateBody() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastCreate
}

func dockerErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": msg})
}

func (f *fakeDocker) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := r.URL.Path
	switch {
	case r.Method == "POST" && path == "/images/create":
		img := r.URL.Query().Get("fromImage")
		if tag := r.URL.Query().Get("tag"); tag != "" {
			img += ":" + tag
		}
		if f.FailPull {
			dockerErr(w, 500, "pull access denied for "+img)
			return
		}
		f.pulled = append(f.pulled, img)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"status":"Pull complete"}`+"\n")
	case r.Method == "POST" && path == "/containers/create":
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			dockerErr(w, 400, "bad body")
			return
		}
		f.lastCreate = body
		f.seq++
		id := fmt.Sprintf("fakecontainer%04d", f.seq)
		img, _ := body["Image"].(string)
		hc, _ := body["HostConfig"].(map[string]any)
		f.containers[id] = &fakeContainer{ID: id, Name: r.URL.Query().Get("name"), Image: img, State: "created", HostConfig: hc}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(map[string]string{"Id": id})
	case r.Method == "GET" && path == "/containers/json":
		var out []map[string]any
		for _, c := range f.containers {
			out = append(out, map[string]any{
				"Id": c.ID, "Names": []string{"/" + c.Name}, "Image": c.Image, "State": c.State, "Status": c.State,
			})
		}
		if out == nil {
			out = []map[string]any{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	case strings.HasPrefix(path, "/containers/"):
		rest := strings.TrimPrefix(path, "/containers/")
		parts := strings.Split(rest, "/")
		id := parts[0]
		c, ok := f.containers[id]
		if !ok {
			dockerErr(w, 404, "No such container: "+id)
			return
		}
		switch {
		case r.Method == "GET" && len(parts) == 2 && parts[1] == "json":
			hc := map[string]any{}
			for k, v := range c.HostConfig {
				hc[k] = v
			}
			if f.TamperMemoryOnInspect {
				if m, ok := hc["Memory"].(float64); ok {
					hc["Memory"] = m * 2
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": c.ID, "HostConfig": hc})
		case r.Method == "POST" && len(parts) == 2 && parts[1] == "update":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				dockerErr(w, 400, "bad body")
				return
			}
			if c.HostConfig == nil {
				c.HostConfig = map[string]any{}
			}
			for k, v := range body {
				c.HostConfig[k] = v
			}
			w.WriteHeader(200)
			_ = json.NewEncoder(w).Encode(map[string]any{})
		case r.Method == "POST" && len(parts) == 2 && parts[1] == "start":
			c.State = "running"
			w.WriteHeader(204)
		case r.Method == "POST" && len(parts) == 2 && parts[1] == "stop":
			c.State = "exited"
			w.WriteHeader(204)
		case r.Method == "DELETE" && len(parts) == 1:
			delete(f.containers, id)
			w.WriteHeader(204)
		case r.Method == "GET" && len(parts) == 2 && parts[1] == "logs":
			// Plain-text logs (a TTY container's shape; the client's
			// frame stripper passes plain text through untouched).
			w.Header().Set("Content-Type", "application/octet-stream")
			fmt.Fprintf(w, "boot ok\nlistening on %s\n", c.Image)
		default:
			dockerErr(w, 404, "unknown container route")
		}
	default:
		dockerErr(w, 404, "unknown route "+path)
	}
}
