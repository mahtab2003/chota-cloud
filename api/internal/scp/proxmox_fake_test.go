package scp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
)

// fakeProxmox is an in-repo test double for the Proxmox VE HTTP API. It
// implements exactly the endpoints the LXC driver uses, with the same
// {"data": ...} envelope, ticket/token auth checks, async task results,
// and failure injection. It is NOT a Proxmox node: passing tests against
// it proves the driver's HTTP behaviour, not real-node compatibility.
type fakeProxmox struct {
	srv *httptest.Server

	mu       sync.Mutex
	cts      map[int]*fakeCT
	nextVMID int
	tasks    map[string]string // upid -> exitstatus ("OK" or error text)
	seq      int
	requests []string

	// Failure injection.
	FailCreateTask bool // create task finishes with a non-OK exit status
	FailStartTask  bool
	RejectAuth     bool

	// Expected credentials.
	Token    string // full "user@realm!id=secret" for PVEAPIToken
	Username string
	Password string
}

type fakeCT struct {
	Hostname string
	Cores    int
	Memory   int
	RootFS   string
	Status   string // running | stopped
}

func newFakeProxmox(t interface{ Helper() }) *fakeProxmox {
	f := &fakeProxmox{
		cts:      map[int]*fakeCT{},
		nextVMID: 200,
		tasks:    map[string]string{},
		Token:    "root@pam!scp=toksecret",
		Username: "root@pam",
		Password: "pw123456",
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api2/json/access/ticket", f.handleTicket)
	mux.HandleFunc("/api2/json/", f.handleAPI)
	f.srv = httptest.NewServer(mux)
	return f
}

func (f *fakeProxmox) URL() string { return f.srv.URL }
func (f *fakeProxmox) Close()      { f.srv.Close() }

func (f *fakeProxmox) CTCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.cts)
}

func (f *fakeProxmox) Requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.requests...)
}

func writeData(w http.ResponseWriter, code int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}

func (f *fakeProxmox) handleTicket(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	if f.RejectAuth || r.FormValue("username") != f.Username || r.FormValue("password") != f.Password {
		writeData(w, 401, nil)
		return
	}
	writeData(w, 200, map[string]string{"ticket": "PVE:fake-ticket", "CSRFPreventionToken": "fake-csrf"})
}

func (f *fakeProxmox) authed(r *http.Request) bool {
	if f.RejectAuth {
		return false
	}
	if r.Header.Get("Authorization") == "PVEAPIToken="+f.Token {
		return true
	}
	if strings.Contains(r.Header.Get("Cookie"), "PVEAuthCookie=PVE:fake-ticket") {
		if r.Method != http.MethodGet && r.Header.Get("CSRFPreventionToken") != "fake-csrf" {
			return false
		}
		return true
	}
	return false
}

func (f *fakeProxmox) newTask(exit string) string {
	f.seq++
	upid := fmt.Sprintf("UPID:fake:%08d", f.seq)
	f.tasks[upid] = exit
	return upid
}

func (f *fakeProxmox) handleAPI(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	if !f.authed(r) {
		writeData(w, 401, nil)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api2/json")
	parts := strings.Split(strings.Trim(path, "/"), "/")

	switch {
	case path == "/cluster/nextid" && r.Method == http.MethodGet:
		vmid := f.nextVMID
		f.nextVMID++
		writeData(w, 200, strconv.Itoa(vmid))

	case len(parts) == 5 && parts[0] == "nodes" && parts[2] == "tasks" && parts[4] == "status":
		upid, _ := strconv.Unquote(`"` + parts[3] + `"`)
		exit, ok := f.tasks[upid]
		if !ok {
			// UPID arrives URL-escaped in the path; httptest already decoded it.
			exit, ok = f.tasks[parts[3]]
		}
		if !ok {
			writeData(w, 500, nil)
			return
		}
		writeData(w, 200, map[string]string{"status": "stopped", "exitstatus": exit})

	case len(parts) == 3 && parts[0] == "nodes" && parts[2] == "lxc" && r.Method == http.MethodPost:
		_ = r.ParseForm()
		vmid, _ := strconv.Atoi(r.FormValue("vmid"))
		cores, _ := strconv.Atoi(r.FormValue("cores"))
		mem, _ := strconv.Atoi(r.FormValue("memory"))
		f.cts[vmid] = &fakeCT{
			Hostname: r.FormValue("hostname"), Cores: cores, Memory: mem,
			RootFS: r.FormValue("rootfs"), Status: "stopped",
		}
		exit := "OK"
		if f.FailCreateTask {
			exit = "create failed: template not found (injected)"
		}
		writeData(w, 200, f.newTask(exit))

	case len(parts) == 4 && parts[0] == "nodes" && parts[2] == "lxc" && r.Method == http.MethodDelete:
		vmid, _ := strconv.Atoi(parts[3])
		if _, ok := f.cts[vmid]; !ok {
			writeData(w, 500, nil)
			return
		}
		delete(f.cts, vmid)
		writeData(w, 200, f.newTask("OK"))

	case len(parts) == 5 && parts[0] == "nodes" && parts[2] == "lxc" && parts[4] == "config":
		vmid, _ := strconv.Atoi(parts[3])
		ct, ok := f.cts[vmid]
		if !ok {
			writeData(w, 500, nil)
			return
		}
		writeData(w, 200, map[string]any{
			"hostname": ct.Hostname, "cores": ct.Cores, "memory": ct.Memory, "rootfs": ct.RootFS,
		})

	case len(parts) == 6 && parts[0] == "nodes" && parts[2] == "lxc" && parts[4] == "status" && parts[5] == "current":
		vmid, _ := strconv.Atoi(parts[3])
		ct, ok := f.cts[vmid]
		if !ok {
			writeData(w, 500, nil)
			return
		}
		writeData(w, 200, map[string]string{"status": ct.Status})

	case len(parts) == 6 && parts[0] == "nodes" && parts[2] == "lxc" && parts[4] == "status" && (parts[5] == "start" || parts[5] == "stop"):
		vmid, _ := strconv.Atoi(parts[3])
		ct, ok := f.cts[vmid]
		if !ok {
			writeData(w, 500, nil)
			return
		}
		exit := "OK"
		if parts[5] == "start" {
			if f.FailStartTask {
				exit = "start failed: injected node error"
			} else {
				ct.Status = "running"
			}
		} else {
			ct.Status = "stopped"
		}
		writeData(w, 200, f.newTask(exit))

	default:
		writeData(w, 404, nil)
	}
}
