// Command fakedocker is a standalone fake Docker Engine API server.
//
// It implements exactly the Docker Engine API surface the Single
// Cloud Platform node agent's Docker client uses (see
// api/internal/agent/docker.go):
//
//	POST   /images/create?fromImage=<name>&tag=<tag>   (PullImage)
//	POST   /containers/create?name=<name>              (CreateContainer)
//	POST   /containers/{id}/start                      (StartContainer)
//	POST   /containers/{id}/stop                       (StopContainer)
//	DELETE /containers/{id}?force=true                 (RemoveContainer)
//	GET    /containers/{id}/logs?stdout&stderr&tail    (Logs)
//	GET    /containers/json?all=true                   (ListContainers)
//	GET    /containers/{id}/json                       (InspectLimits)
//	POST   /containers/{id}/update                     (UpdateLimits)
//
// The agent's backup paths (api/internal/agent/backups.go) do NOT
// call Docker at all — they are filesystem operations on the agent's
// local data directory — so there is nothing backup-shaped here.
//
// State is in-memory only (no persistence): containers move through
// created -> running -> exited, list reflects the live state, logs
// return plausible per-image lines, and errors use Docker's
// {"message": ...} shape. It is NOT a Docker daemon: it exists so the
// real agent binary (and its real Docker client) can be exercised
// end-to-end on machines with no Docker installed.
//
// Env:
//
//	FAKE_DOCKER_ADDR   listen address (default 127.0.0.1:23750)
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
)

type container struct {
	ID    string
	Name  string
	Image string
	State string // created | running | exited
	// HostConfig as stored from the create/update bodies; the
	// inspect endpoint reads it back like a real daemon.
	HostConfig map[string]any
}

// server is the fake's in-memory container store plus HTTP surface.
// It generalises the agent package's test fake
// (internal/agent/fake_docker_test.go) into a real binary; the test
// fake is unchanged and keeps serving the unit tests.
type server struct {
	mu         sync.Mutex
	containers map[string]*container
	order      []string // creation order, for deterministic lists
	seq        int
	pulled     []string
	lastCreate map[string]any
}

func newServer() *server {
	return &server{containers: map[string]*container{}}
}

func dockerErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": msg})
}

// handler returns the HTTP handler with low-volume request logging
// (method + path only) to stderr.
func (f *server) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s", r.Method, r.URL.Path)
		f.serve(w, r)
	})
}

func (f *server) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := r.URL.Path
	switch {
	case r.Method == "POST" && path == "/images/create":
		img := r.URL.Query().Get("fromImage")
		if tag := r.URL.Query().Get("tag"); tag != "" {
			img += ":" + tag
		}
		f.pulled = append(f.pulled, img)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"status":"Pulling from %s"}`+"\n", img)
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
		f.containers[id] = &container{ID: id, Name: r.URL.Query().Get("name"), Image: img, State: "created", HostConfig: hc}
		f.order = append(f.order, id)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(map[string]string{"Id": id})
	case r.Method == "GET" && path == "/containers/json":
		out := []map[string]any{}
		for _, id := range f.order {
			c, ok := f.containers[id]
			if !ok {
				continue
			}
			status := c.State
			if c.State == "running" {
				status = "Up 1 minute (fake)"
			} else if c.State == "exited" {
				status = "Exited (0) 1 minute ago (fake)"
			}
			out = append(out, map[string]any{
				"Id": c.ID, "Names": []string{"/" + c.Name}, "Image": c.Image,
				"State": c.State, "Status": status,
			})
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
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": c.ID, "HostConfig": c.HostConfig})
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
			fmt.Fprintf(w, "boot ok\nlistening on %s\ncontainer %s ready (fake docker)\n", c.Image, c.Name)
		default:
			dockerErr(w, 404, "unknown container route")
		}
	default:
		dockerErr(w, 404, "unknown route "+path)
	}
}

// Pulled returns the image refs pulled so far (diagnostics/tests).
func (f *server) Pulled() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.pulled...)
}

// Count returns how many containers currently exist.
func (f *server) Count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.containers)
}

// States returns container states keyed by id, sorted by id
// (diagnostics/tests).
func (f *server) States() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	ids := make([]string, 0, len(f.containers))
	for id := range f.containers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		out[id] = f.containers[id].State
	}
	return out
}

func main() {
	addr := os.Getenv("FAKE_DOCKER_ADDR")
	if addr == "" {
		addr = "127.0.0.1:23750"
	}
	s := newServer()
	log.Printf("fakedocker: fake Docker Engine API listening on %s (in-memory, NOT a real daemon)", addr)
	log.Fatal(http.ListenAndServe(addr, s.handler()))
}
