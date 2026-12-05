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
	vms      map[int]*fakeVM
	nextVMID int
	tasks    map[string]string // upid -> exitstatus ("OK" or error text)
	seq      int
	requests []string

	// Failure injection.
	FailCreateTask bool // create task finishes with a non-OK exit status
	FailStartTask  bool
	RejectAuth     bool
	// Phase 4 (QEMU) failure injection.
	FailVMCreateTask bool // clone/create task finishes non-OK
	FailResize       bool // resize endpoint returns HTTP 500
	// Phase 7 failure injection.
	FailSnapshot bool // snapshot create returns HTTP 500
	// Altare Part B: limit read-back tampering + payload recording.
	// TamperOnce inflates reported memory until the first config PUT
	// (the driver's corrective fix clears it); TamperAlways inflates
	// it forever (the fix can never land).
	TamperOnce        bool
	TamperAlways      bool
	LastLXCCreateForm map[string]string
	LastLXCConfigForm map[string]string
	LXCConfigPUTs     int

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
	// Phase 7: native snapshots (name -> snaptime).
	Snapshots map[string]int64
	// Altare Part B: strict-limit fields as sent by the driver.
	CPULimit string
	CPUUnits int
	Swap     int
}

// fakeVM is a QEMU guest in the fake node (Phase 4). Config holds the
// raw config keys (scsi0, ostype, ciuser, ...) like a real node's
// config endpoint returns; cores/memory are kept typed.
type fakeVM struct {
	Name     string
	Cores    int
	Memory   int
	Config   map[string]string
	Status   string // running | stopped
	Template bool
	// Phase 7: native snapshots (name -> snaptime).
	Snapshots map[string]int64
}

func newFakeProxmox(t interface{ Helper() }) *fakeProxmox {
	f := &fakeProxmox{
		cts:      map[int]*fakeCT{},
		vms:      map[int]*fakeVM{},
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

func (f *fakeProxmox) VMCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.vms)
}

// VM returns a copy of a fake QEMU guest (nil when absent).
func (f *fakeProxmox) VM(vmid int) *fakeVM {
	f.mu.Lock()
	defer f.mu.Unlock()
	vm, ok := f.vms[vmid]
	if !ok {
		return nil
	}
	cp := *vm
	cfg := map[string]string{}
	for k, v := range vm.Config {
		cfg[k] = v
	}
	cp.Config = cfg
	return &cp
}

// SeedTemplate installs a template VM on the fake node, the way an
// operator prepares one on a real node (cloud image, marked template).
func (f *fakeProxmox) SeedTemplate(vmid, diskGB int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vms[vmid] = &fakeVM{
		Name:   fmt.Sprintf("tpl-%d", vmid),
		Cores:  1,
		Memory: 512,
		Config: map[string]string{
			"scsi0": fmt.Sprintf("local-lvm:%d", diskGB), "ostype": "l26", "template": "1",
		},
		Status: "stopped", Template: true,
	}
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
		swap, _ := strconv.Atoi(r.FormValue("swap"))
		units, _ := strconv.Atoi(r.FormValue("cpuunits"))
		f.LastLXCCreateForm = map[string]string{}
		for k := range r.Form {
			f.LastLXCCreateForm[k] = r.FormValue(k)
		}
		f.cts[vmid] = &fakeCT{
			Hostname: r.FormValue("hostname"), Cores: cores, Memory: mem,
			RootFS: r.FormValue("rootfs"), Status: "stopped",
			CPULimit: r.FormValue("cpulimit"), CPUUnits: units, Swap: swap,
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

	case len(parts) == 5 && parts[0] == "nodes" && parts[2] == "lxc" && parts[4] == "config" && r.Method == http.MethodPut:
		_ = r.ParseForm()
		vmid, _ := strconv.Atoi(parts[3])
		ct, ok := f.cts[vmid]
		if !ok {
			writeData(w, 500, nil)
			return
		}
		f.LXCConfigPUTs++
		f.LastLXCConfigForm = map[string]string{}
		for k := range r.Form {
			f.LastLXCConfigForm[k] = r.FormValue(k)
		}
		if v := r.FormValue("cores"); v != "" {
			ct.Cores, _ = strconv.Atoi(v)
		}
		if v := r.FormValue("memory"); v != "" {
			ct.Memory, _ = strconv.Atoi(v)
		}
		if v := r.FormValue("swap"); v != "" {
			ct.Swap, _ = strconv.Atoi(v)
		}
		if v := r.FormValue("cpulimit"); v != "" {
			ct.CPULimit = v
		}
		if v := r.FormValue("cpuunits"); v != "" {
			ct.CPUUnits, _ = strconv.Atoi(v)
		}
		if f.TamperOnce {
			f.TamperOnce = false // the corrective PUT landed
		}
		writeData(w, 200, nil)

	case len(parts) == 5 && parts[0] == "nodes" && parts[2] == "lxc" && parts[4] == "resize" && r.Method == http.MethodPut:
		_ = r.ParseForm()
		vmid, _ := strconv.Atoi(parts[3])
		ct, ok := f.cts[vmid]
		if !ok {
			writeData(w, 500, nil)
			return
		}
		// size arrives as "+NG": grow the rootfs string's GB figure.
		size := strings.TrimSuffix(strings.TrimPrefix(r.FormValue("size"), "+"), "G")
		if delta, err := strconv.Atoi(size); err == nil {
			if i := strings.LastIndex(ct.RootFS, ":"); i >= 0 {
				if gb, err := strconv.Atoi(ct.RootFS[i+1:]); err == nil {
					ct.RootFS = ct.RootFS[:i+1] + strconv.Itoa(gb+delta)
				}
			}
		}
		writeData(w, 200, f.newTask("OK"))

	case len(parts) == 5 && parts[0] == "nodes" && parts[2] == "lxc" && parts[4] == "config":
		vmid, _ := strconv.Atoi(parts[3])
		ct, ok := f.cts[vmid]
		if !ok {
			writeData(w, 500, nil)
			return
		}
		mem := ct.Memory
		if f.TamperAlways || f.TamperOnce {
			mem = ct.Memory * 2 // node reports double the reserved RAM
		}
		out := map[string]any{
			"hostname": ct.Hostname, "cores": ct.Cores, "memory": mem, "rootfs": ct.RootFS,
			"swap": ct.Swap, "cpuunits": ct.CPUUnits,
		}
		if ct.CPULimit != "" {
			if fl, err := strconv.ParseFloat(ct.CPULimit, 64); err == nil {
				out["cpulimit"] = fl
			}
		}
		writeData(w, 200, out)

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

	// ---- QEMU / KVM (Phase 4) ----

	case len(parts) == 3 && parts[0] == "nodes" && parts[2] == "qemu" && r.Method == http.MethodPost:
		_ = r.ParseForm()
		vmid, _ := strconv.Atoi(r.FormValue("vmid"))
		cores, _ := strconv.Atoi(r.FormValue("cores"))
		mem, _ := strconv.Atoi(r.FormValue("memory"))
		cfg := map[string]string{}
		for k := range r.Form {
			cfg[k] = r.FormValue(k)
		}
		f.vms[vmid] = &fakeVM{Name: r.FormValue("name"), Cores: cores, Memory: mem, Config: cfg, Status: "stopped"}
		exit := "OK"
		if f.FailVMCreateTask {
			exit = "create failed: injected node error"
		}
		writeData(w, 200, f.newTask(exit))

	case len(parts) == 5 && parts[0] == "nodes" && parts[2] == "qemu" && parts[4] == "clone" && r.Method == http.MethodPost:
		_ = r.ParseForm()
		srcID, _ := strconv.Atoi(parts[3])
		src, ok := f.vms[srcID]
		if !ok {
			writeData(w, 500, nil)
			return
		}
		newID, _ := strconv.Atoi(r.FormValue("newid"))
		cfg := map[string]string{}
		for k, v := range src.Config {
			cfg[k] = v
		}
		delete(cfg, "template")
		if storage := r.FormValue("storage"); storage != "" {
			// Full clone onto the target storage: keep the disk size.
			size := ""
			if i := strings.LastIndex(cfg["scsi0"], ":"); i >= 0 {
				size = cfg["scsi0"][i+1:]
			}
			cfg["scsi0"] = storage + ":" + size
		}
		f.vms[newID] = &fakeVM{Name: r.FormValue("name"), Cores: src.Cores, Memory: src.Memory, Config: cfg, Status: "stopped"}
		exit := "OK"
		if f.FailVMCreateTask {
			exit = "clone failed: injected node error"
		}
		writeData(w, 200, f.newTask(exit))

	case len(parts) == 5 && parts[0] == "nodes" && parts[2] == "qemu" && parts[4] == "config" && r.Method == http.MethodPut:
		_ = r.ParseForm()
		vmid, _ := strconv.Atoi(parts[3])
		vm, ok := f.vms[vmid]
		if !ok {
			writeData(w, 500, nil)
			return
		}
		for k := range r.Form {
			vm.Config[k] = r.FormValue(k)
		}
		if v := r.FormValue("name"); v != "" {
			vm.Name = v
		}
		if v, err := strconv.Atoi(r.FormValue("cores")); err == nil && r.FormValue("cores") != "" {
			vm.Cores = v
		}
		if v, err := strconv.Atoi(r.FormValue("memory")); err == nil && r.FormValue("memory") != "" {
			vm.Memory = v
		}
		writeData(w, 200, nil)

	case len(parts) == 5 && parts[0] == "nodes" && parts[2] == "qemu" && parts[4] == "config" && r.Method == http.MethodGet:
		vmid, _ := strconv.Atoi(parts[3])
		vm, ok := f.vms[vmid]
		if !ok {
			writeData(w, 500, nil)
			return
		}
		out := map[string]any{"name": vm.Name, "cores": vm.Cores, "memory": vm.Memory}
		for k, v := range vm.Config {
			if k != "name" && k != "cores" && k != "memory" {
				out[k] = v
			}
		}
		writeData(w, 200, out)

	case len(parts) == 5 && parts[0] == "nodes" && parts[2] == "qemu" && parts[4] == "resize" && r.Method == http.MethodPost:
		_ = r.ParseForm()
		vmid, _ := strconv.Atoi(parts[3])
		vm, ok := f.vms[vmid]
		if !ok || f.FailResize {
			writeData(w, 500, nil)
			return
		}
		disk := r.FormValue("disk") // e.g. scsi0
		size := strings.TrimSuffix(r.FormValue("size"), "G")
		storage := ""
		if i := strings.Index(vm.Config[disk], ":"); i >= 0 {
			storage = vm.Config[disk][:i]
		}
		vm.Config[disk] = storage + ":" + size
		writeData(w, 200, f.newTask("OK"))

	case len(parts) == 4 && parts[0] == "nodes" && parts[2] == "qemu" && r.Method == http.MethodDelete:
		vmid, _ := strconv.Atoi(parts[3])
		if _, ok := f.vms[vmid]; !ok {
			writeData(w, 500, nil)
			return
		}
		delete(f.vms, vmid)
		writeData(w, 200, f.newTask("OK"))

	case len(parts) == 6 && parts[0] == "nodes" && parts[2] == "qemu" && parts[4] == "status" && parts[5] == "current":
		vmid, _ := strconv.Atoi(parts[3])
		vm, ok := f.vms[vmid]
		if !ok {
			writeData(w, 500, nil)
			return
		}
		writeData(w, 200, map[string]string{"status": vm.Status})

	case len(parts) == 6 && parts[0] == "nodes" && parts[2] == "qemu" && parts[4] == "status" && (parts[5] == "start" || parts[5] == "stop"):
		vmid, _ := strconv.Atoi(parts[3])
		vm, ok := f.vms[vmid]
		if !ok {
			writeData(w, 500, nil)
			return
		}
		exit := "OK"
		if parts[5] == "start" {
			if f.FailStartTask {
				exit = "start failed: injected node error"
			} else {
				vm.Status = "running"
			}
		} else {
			vm.Status = "stopped"
		}
		writeData(w, 200, f.newTask(exit))

	// ---- native snapshots, both kinds (Phase 7) ----

	case len(parts) == 5 && parts[0] == "nodes" && (parts[2] == "lxc" || parts[2] == "qemu") && parts[4] == "snapshot" && r.Method == http.MethodPost:
		_ = r.ParseForm()
		vmid, _ := strconv.Atoi(parts[3])
		snaps := f.snapMap(parts[2], vmid, true)
		if snaps == nil || f.FailSnapshot {
			writeData(w, 500, nil)
			return
		}
		snaps[r.FormValue("snapname")] = 1764806400 // fixed snaptime; tests assert presence, not the clock
		writeData(w, 200, f.newTask("OK"))

	case len(parts) == 5 && parts[0] == "nodes" && (parts[2] == "lxc" || parts[2] == "qemu") && parts[4] == "snapshot" && r.Method == http.MethodGet:
		vmid, _ := strconv.Atoi(parts[3])
		snaps := f.snapMap(parts[2], vmid, false)
		if snaps == nil {
			writeData(w, 500, nil)
			return
		}
		out := []map[string]any{{"name": "current"}}
		for name, ts := range snaps {
			out = append(out, map[string]any{"name": name, "snaptime": ts, "description": "fake snapshot"})
		}
		writeData(w, 200, out)

	case len(parts) == 7 && parts[0] == "nodes" && (parts[2] == "lxc" || parts[2] == "qemu") && parts[4] == "snapshot" && parts[6] == "rollback" && r.Method == http.MethodPost:
		vmid, _ := strconv.Atoi(parts[3])
		snaps := f.snapMap(parts[2], vmid, false)
		if snaps == nil {
			writeData(w, 500, nil)
			return
		}
		if _, ok := snaps[parts[5]]; !ok {
			writeData(w, 500, nil)
			return
		}
		writeData(w, 200, f.newTask("OK"))

	case len(parts) == 6 && parts[0] == "nodes" && (parts[2] == "lxc" || parts[2] == "qemu") && parts[4] == "snapshot" && r.Method == http.MethodDelete:
		vmid, _ := strconv.Atoi(parts[3])
		snaps := f.snapMap(parts[2], vmid, false)
		if snaps == nil {
			writeData(w, 500, nil)
			return
		}
		if _, ok := snaps[parts[5]]; !ok {
			writeData(w, 500, nil)
			return
		}
		delete(snaps, parts[5])
		writeData(w, 200, f.newTask("OK"))

	default:
		writeData(w, 404, nil)
	}
}

// snapMap returns the snapshot map of a fake guest (nil when the
// guest does not exist). create=true initialises the map on first
// use. Caller holds f.mu (handleAPI does).
func (f *fakeProxmox) snapMap(seg string, vmid int, create bool) map[string]int64 {
	if seg == "lxc" {
		ct, ok := f.cts[vmid]
		if !ok {
			return nil
		}
		if ct.Snapshots == nil && create {
			ct.Snapshots = map[string]int64{}
		}
		return ct.Snapshots
	}
	vm, ok := f.vms[vmid]
	if !ok {
		return nil
	}
	if vm.Snapshots == nil && create {
		vm.Snapshots = map[string]int64{}
	}
	return vm.Snapshots
}

// SnapshotNames lists a fake guest's snapshot names (tests).
func (f *fakeProxmox) SnapshotNames(seg string, vmid int) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	snaps := f.snapMap(seg, vmid, false)
	out := []string{}
	for name := range snaps {
		out = append(out, name)
	}
	return out
}
