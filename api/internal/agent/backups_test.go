package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scp/api/internal/agentproto"
)

// Phase 5: the agent's backup endpoints tar the workload's data
// directory, restore rolls it back, delete removes the archive —
// all against the fake Docker daemon (the data directory itself is
// agent-local by design; see backups.go).

func TestAgentBackupCreateRestoreDelete(t *testing.T) {
	f := newFakeDocker(t)
	ts, s := newAgentServer(t, f)
	s.DataDir = t.TempDir()

	code, out := agentCall(t, "POST", ts.URL+"/v1/workloads", testSecret, agentproto.CreateRequest{
		WorkloadID: "wl-bak", Name: "mc", Image: "itzg/minecraft-server:latest", CPUPercent: 25, RAMMB: 256,
	})
	if code != 201 {
		t.Fatalf("create = %d (%v)", code, out)
	}
	pid, _ := out["provider_id"].(string)
	cid := strings.TrimPrefix(pid, "agent:")
	if cid == pid || cid == "" {
		t.Fatalf("provider id %q", pid)
	}
	dataDir := s.dataDir(cid)
	if _, err := os.Stat(filepath.Join(dataDir, "manifest.json")); err != nil {
		t.Fatalf("data dir manifest missing after create: %v", err)
	}
	// Seed workload data, then back it up.
	world := filepath.Join(dataDir, "world.txt")
	if err := os.WriteFile(world, []byte("level-1"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, bout := agentCall(t, "POST", ts.URL+"/v1/workloads/"+cid+"/backups", testSecret, agentproto.BackupCreateRequest{Name: "before-upgrade"})
	if code != 201 {
		t.Fatalf("backup create = %d (%v)", code, bout)
	}
	ref, _ := bout["archive_ref"].(string)
	if ref == "" || bout["size_bytes"].(float64) <= 0 {
		t.Fatalf("backup response = %v", bout)
	}
	// Mutate the data, restore, and the original bytes must be back —
	// including the manifest, and a file created after the backup
	// must be gone.
	if err := os.WriteFile(world, []byte("level-2-corrupted"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "junk.txt"), []byte("junk"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, rout := agentCall(t, "POST", ts.URL+"/v1/workloads/"+cid+"/backups/restore", testSecret, agentproto.BackupRestoreRequest{ArchiveRef: ref})
	if code != 200 {
		t.Fatalf("restore = %d (%v)", code, rout)
	}
	got, err := os.ReadFile(world)
	if err != nil || string(got) != "level-1" {
		t.Fatalf("world after restore = %q, %v — want level-1", got, err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "junk.txt")); !os.IsNotExist(err) {
		t.Fatalf("junk.txt survived restore (err=%v) — restore must replace the directory", err)
	}
	// Auth + unknown archive behaviour.
	if code, _ := agentCall(t, "POST", ts.URL+"/v1/workloads/"+cid+"/backups", "wrong-secret", agentproto.BackupCreateRequest{Name: "x"}); code != 401 {
		t.Fatalf("backup with bad secret = %d, want 401", code)
	}
	if code, _ := agentCall(t, "POST", ts.URL+"/v1/workloads/"+cid+"/backups/restore", testSecret, agentproto.BackupRestoreRequest{ArchiveRef: "backup-nope.tar.gz"}); code != 404 {
		t.Fatalf("restore unknown archive = %d, want 404", code)
	}
	if code, _ := agentCall(t, "POST", ts.URL+"/v1/workloads/"+cid+"/backups/restore", testSecret, agentproto.BackupRestoreRequest{ArchiveRef: "../escape.tar.gz"}); code != 400 {
		t.Fatalf("restore traversal ref = %d, want 400", code)
	}
	// Delete removes the archive; restoring it afterwards 404s.
	if code, _ := agentCall(t, "DELETE", ts.URL+"/v1/workloads/"+cid+"/backups/"+ref, testSecret, nil); code != 200 {
		t.Fatalf("backup delete = %d, want 200", code)
	}
	if code, _ := agentCall(t, "POST", ts.URL+"/v1/workloads/"+cid+"/backups/restore", testSecret, agentproto.BackupRestoreRequest{ArchiveRef: ref}); code != 404 {
		t.Fatalf("restore after delete = %d, want 404", code)
	}
	// Backup for an unknown container 404s.
	if code, _ := agentCall(t, "POST", ts.URL+"/v1/workloads/ghost/backups", testSecret, agentproto.BackupCreateRequest{Name: "x"}); code != 404 {
		t.Fatalf("backup for ghost container = %d, want 404", code)
	}
}
