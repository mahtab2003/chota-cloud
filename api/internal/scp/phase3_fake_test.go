package scp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeDockerAPI is the scp package's copy of the Docker Engine API
// test double (the agent package has its own for its unit tests). It
// implements exactly the endpoints the node agent's Docker client
// uses, with Docker's response shapes and failure injection. It is
// NOT a Docker daemon.
type fakeDockerAPI struct {
	srv *httptest.Server

	mu         sync.Mutex
	containers map[string]*fakeDockerContainer
	seq        int
	lastCreate map[string]any

	FailPull bool
}

type fakeDockerContainer struct {
	ID    string
	Name  string
	Image string
	State string
	// HostConfig stored from create/update bodies; inspect reads
	// it back like a real daemon (Altare Part B).
	HostConfig map[string]any
}

func newFakeDockerAPI(t *testing.T) *fakeDockerAPI {
	t.Helper()
	f := &fakeDockerAPI{containers: map[string]*fakeDockerContainer{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/", f.handle)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeDockerAPI) URL() string { return f.srv.URL }

func (f *fakeDockerAPI) Count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.containers)
}

func (f *fakeDockerAPI) LastCreateBody() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastCreate
}

func (f *fakeDockerAPI) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := r.URL.Path
	derr := func(code int, msg string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": msg})
	}
	switch {
	case r.Method == "POST" && path == "/images/create":
		if f.FailPull {
			derr(500, "pull access denied")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, "{\"status\":\"Pull complete\"}\n")
	case r.Method == "POST" && path == "/containers/create":
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			derr(400, "bad body")
			return
		}
		f.lastCreate = body
		f.seq++
		id := fmt.Sprintf("scpcontainer%04d", f.seq)
		img, _ := body["Image"].(string)
		hc, _ := body["HostConfig"].(map[string]any)
		f.containers[id] = &fakeDockerContainer{ID: id, Name: r.URL.Query().Get("name"), Image: img, State: "created", HostConfig: hc}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(map[string]string{"Id": id})
	case r.Method == "GET" && path == "/containers/json":
		out := []map[string]any{}
		for _, c := range f.containers {
			out = append(out, map[string]any{"Id": c.ID, "Names": []string{"/" + c.Name}, "Image": c.Image, "State": c.State, "Status": c.State})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	case strings.HasPrefix(path, "/containers/"):
		parts := strings.Split(strings.TrimPrefix(path, "/containers/"), "/")
		c, ok := f.containers[parts[0]]
		if !ok {
			derr(404, "No such container: "+parts[0])
			return
		}
		switch {
		case r.Method == "GET" && len(parts) == 2 && parts[1] == "json":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": c.ID, "HostConfig": c.HostConfig})
		case r.Method == "POST" && len(parts) == 2 && parts[1] == "update":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				derr(400, "bad body")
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
			delete(f.containers, parts[0])
			w.WriteHeader(204)
		case r.Method == "GET" && len(parts) == 2 && parts[1] == "logs":
			w.Header().Set("Content-Type", "application/octet-stream")
			fmt.Fprintf(w, "boot ok\nlistening on %s\n", c.Image)
		default:
			derr(404, "unknown container route")
		}
	default:
		derr(404, "unknown route "+path)
	}
}
