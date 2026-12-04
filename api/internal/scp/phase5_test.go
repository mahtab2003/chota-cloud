package scp

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Phase 5 tests: start queue, limbo, backups, Runtime clock.
// Everything runs on the fake clock — no real waiting anywhere.

// ---------- start queue ----------

func TestQueueCreateAtCapacityQueuesInsteadOfFailing(t *testing.T) {
	s, _, _ := newTestService(t)
	s.MockCapacityRAMMB = 512
	a := mustAccount(t, s, "qcreate")
	w1, err := s.CreateWorkload(a, "first", "game", 25, 256, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartWorkload(a, w1.ID); err != nil {
		t.Fatal(err)
	}
	w2, err := s.CreateWorkload(a, "second", "game", 25, 256, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartWorkload(a, w2.ID); err != nil {
		t.Fatal(err)
	}
	// Platform RAM is now fully used by running workloads (512/512).
	w3, err := s.CreateWorkload(a, "third", "game", 25, 256, 1024)
	if err != nil {
		t.Fatalf("create at capacity must queue, not fail: %v", err)
	}
	if w3.State != "queued" || w3.ProviderID != "" {
		t.Fatalf("w3 = state %q provider %q, want queued with no provider yet", w3.State, w3.ProviderID)
	}
	got, err := s.GetWorkload(a.ID, w3.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.QueuePosition != 1 {
		t.Fatalf("queue position = %d, want 1", got.QueuePosition)
	}
	// Free capacity: the worker releases the queued create (driver
	// create + start happen now, not before).
	if _, err := s.StopWorkload(a, w1.ID); err != nil {
		t.Fatal(err)
	}
	n, err := s.ProcessQueue()
	if err != nil || n != 1 {
		t.Fatalf("ProcessQueue = %d, %v — want 1", n, err)
	}
	got, _ = s.GetWorkload(a.ID, w3.ID)
	if got.State != "running" || got.ProviderID == "" {
		t.Fatalf("after release w3 = state %q provider %q, want running with provider", got.State, got.ProviderID)
	}
}

func TestQueueStartAtCapacityQueues(t *testing.T) {
	s, _, _ := newTestService(t)
	s.MockCapacityRAMMB = 512
	a := mustAccount(t, s, "qstart")
	var ws []*Workload
	for _, name := range []string{"a", "b", "c"} {
		w, err := s.CreateWorkload(a, name, "game", 25, 256, 1024)
		if err != nil {
			t.Fatal(err)
		}
		ws = append(ws, w)
	}
	if _, err := s.StartWorkload(a, ws[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartWorkload(a, ws[1].ID); err != nil {
		t.Fatal(err)
	}
	w3, err := s.StartWorkload(a, ws[2].ID)
	if err != nil {
		t.Fatalf("start at capacity must queue, not fail: %v", err)
	}
	if w3.State != "queued" || w3.ProviderID == "" {
		t.Fatalf("queued-at-start keeps its provider instance: state %q provider %q", w3.State, w3.ProviderID)
	}
	// Dequeue via Stop returns it to stopped.
	w3, err = s.StopWorkload(a, ws[2].ID)
	if err != nil || w3.State != "stopped" {
		t.Fatalf("dequeue = state %q, %v", w3.State, err)
	}
}

func TestQueueFIFOWithRoundRobinFairness(t *testing.T) {
	s, fc, _ := newTestService(t)
	s.MockCapacityRAMMB = 256 // exactly one 256MB workload runs at a time
	blockerAcct := mustAccount(t, s, "blocker")
	b, err := s.CreateWorkload(blockerAcct, "blocker", "game", 25, 256, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartWorkload(blockerAcct, b.ID); err != nil {
		t.Fatal(err)
	}
	aA := mustAccount(t, s, "flooder")
	aB := mustAccount(t, s, "patient")
	mk := func(a *Account, name string) *Workload {
		w, err := s.CreateWorkload(a, name, "game", 25, 256, 1024)
		if err != nil {
			t.Fatal(err)
		}
		if w.State != "queued" {
			t.Fatalf("%s state = %q, want queued (platform full)", name, w.State)
		}
		fc.Advance(time.Second) // strictly increasing queue times
		return w
	}
	a1 := mk(aA, "a1")
	a2 := mk(aA, "a2")
	b1 := mk(aB, "b1")
	// Fair order: a1 (oldest), then b1 (the other account's oldest),
	// then a2 — pure FIFO would have put a2 second.
	qa, _ := s.QueueFor(aA.ID)
	qb, _ := s.QueueFor(aB.ID)
	pos := map[string]int{}
	for _, w := range qa {
		pos[w.ID] = w.QueuePosition
	}
	for _, w := range qb {
		pos[w.ID] = w.QueuePosition
	}
	if pos[a1.ID] != 1 || pos[b1.ID] != 2 || pos[a2.ID] != 3 {
		t.Fatalf("positions = a1:%d b1:%d a2:%d, want 1/2/3 (round-robin fairness)", pos[a1.ID], pos[b1.ID], pos[a2.ID])
	}
	// Release one slot at a time: a1, then b1 (NOT a2), then a2.
	if _, err := s.StopWorkload(blockerAcct, b.ID); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.ProcessQueue(); n != 1 {
		t.Fatalf("first release started %d, want 1", n)
	}
	if got, _ := s.GetWorkload(aA.ID, a1.ID); got.State != "running" {
		t.Fatalf("a1 = %q, want running", got.State)
	}
	if _, err := s.StopWorkload(aA, a1.ID); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.ProcessQueue(); n != 1 {
		t.Fatalf("second release started %d, want 1", n)
	}
	if got, _ := s.GetWorkload(aB.ID, b1.ID); got.State != "running" {
		t.Fatalf("b1 = %q, want running (fairness beats the flooder's a2)", got.State)
	}
	if got, _ := s.GetWorkload(aA.ID, a2.ID); got.State != "queued" {
		t.Fatalf("a2 = %q, want still queued", got.State)
	}
}

func TestQueuePriorityTierJumpsTheQueue(t *testing.T) {
	s, fc, _ := newTestService(t)
	s.MockCapacityRAMMB = 256
	admin := mustAccount(t, s, "qadmin")
	admin.Role = "admin"
	blocker := mustAccount(t, s, "pblocker")
	b, _ := s.CreateWorkload(blocker, "blocker", "game", 25, 256, 1024)
	if _, err := s.StartWorkload(blocker, b.ID); err != nil {
		t.Fatal(err)
	}
	free := mustAccount(t, s, "freeuser")
	fw, err := s.CreateWorkload(free, "free-one", "game", 25, 256, 1024)
	if err != nil || fw.State != "queued" {
		t.Fatalf("free workload = %q, %v — want queued", fw.State, err)
	}
	fc.Advance(time.Second)
	vip := mustAccount(t, s, "vipuser")
	if _, err := s.SetAccountTier(admin.ID, vip.ID, "premium"); err != nil {
		t.Fatal(err)
	}
	vipAcct, _ := s.AccountByID(vip.ID)
	vw, err := s.CreateWorkload(vipAcct, "vip-one", "game", 25, 256, 1024)
	if err != nil || vw.State != "queued" {
		t.Fatalf("vip workload = %q, %v — want queued", vw.State, err)
	}
	if vw.QueuePriority != 2 {
		t.Fatalf("vip queue priority = %d, want 2 (premium)", vw.QueuePriority)
	}
	q, _ := s.QueueFor(vip.ID)
	if len(q) != 1 || q[0].QueuePosition != 1 {
		t.Fatalf("vip position = %+v, want position 1 despite arriving later", q)
	}
	// And the release order follows: vip starts before the free user.
	if _, err := s.StopWorkload(blocker, b.ID); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.ProcessQueue(); n != 1 {
		t.Fatalf("release = %d, want 1", n)
	}
	if got, _ := s.GetWorkload(vip.ID, vw.ID); got.State != "running" {
		t.Fatalf("vip = %q, want running first", got.State)
	}
	if got, _ := s.GetWorkload(free.ID, fw.ID); got.State != "queued" {
		t.Fatalf("free = %q, want still queued", got.State)
	}
}

func TestQueueConcurrentStartsRaceForLastSlot(t *testing.T) {
	s, _, _ := newTestService(t)
	s.MockCapacityRAMMB = 256
	a := mustAccount(t, s, "racer")
	var ids []string
	for _, name := range []string{"r1", "r2", "r3", "r4"} {
		w, err := s.CreateWorkload(a, name, "game", 25, 256, 1024)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, w.ID)
	}
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			_, _ = s.StartWorkload(a, id)
		}(id)
	}
	wg.Wait()
	running, queued := 0, 0
	for _, id := range ids {
		w, err := s.GetWorkload(a.ID, id)
		if err != nil {
			t.Fatal(err)
		}
		switch w.State {
		case "running":
			running++
		case "queued":
			queued++
		default:
			t.Fatalf("workload state %q after race — want running or queued only", w.State)
		}
	}
	if running != 1 || queued != 3 {
		t.Fatalf("race outcome running=%d queued=%d, want exactly 1/3 (capacity is one slot)", running, queued)
	}
}

func TestListWorkloadsWithQueuedDoesNotDeadlock(t *testing.T) {
	// Regression (found by the Phase 5 screenshot gate): decorating
	// a queued workload runs a nested query for its queue position;
	// doing that inside ListWorkloads' rows loop deadlocks the
	// single-connection SQLite store. The list must return promptly.
	s, _, _ := newTestService(t)
	s.MockCapacityRAMMB = 256
	a := mustAccount(t, s, "lister")
	b, _ := s.CreateWorkload(a, "blocker", "game", 25, 256, 1024)
	if _, err := s.StartWorkload(a, b.ID); err != nil {
		t.Fatal(err)
	}
	q, err := s.CreateWorkload(a, "queued", "game", 25, 256, 1024)
	if err != nil || q.State != "queued" {
		t.Fatalf("second workload = %q, %v — want queued", q.State, err)
	}
	done := make(chan []Workload, 1)
	go func() {
		ws, err := s.ListWorkloads(a.ID)
		if err != nil {
			t.Error(err)
		}
		done <- ws
	}()
	select {
	case ws := <-done:
		if len(ws) != 2 {
			t.Fatalf("listed %d workloads, want 2", len(ws))
		}
		for _, w := range ws {
			if w.ID == q.ID && w.QueuePosition != 1 {
				t.Fatalf("queued workload position = %d, want 1", w.QueuePosition)
			}
		}
	case <-time.After(10 * time.Second):
		t.Fatal("ListWorkloads deadlocked with a queued workload present")
	}
}

// ---------- limbo ----------

func TestLimboTransitionsAtExactThresholds(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "idler")
	w, err := s.CreateWorkload(a, "mc", "game", 25, 256, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartWorkload(a, w.ID); err != nil {
		t.Fatal(err)
	}
	// 1 minute before the 48h stop threshold: nothing happens.
	fc.Advance(48*time.Hour - time.Minute)
	if c, _ := s.LimboTick(); c["parked"] != 0 {
		t.Fatalf("parked early: %v", c)
	}
	if got, _ := s.GetWorkload(a.ID, w.ID); got.State != "running" {
		t.Fatalf("state = %q before threshold", got.State)
	}
	// Exactly at 48h idle: parked (limbo stop), with the hibernate
	// deadline exposed for the panel countdown.
	fc.Advance(time.Minute)
	if c, _ := s.LimboTick(); c["parked"] != 1 {
		t.Fatalf("park counts = %v, want 1", c)
	}
	got, _ := s.GetWorkload(a.ID, w.ID)
	if got.State != "parked" || got.HibernatesAt == nil {
		t.Fatalf("after park: state %q hibernates_at %v", got.State, got.HibernatesAt)
	}
	if want := fc.Now().Add(72 * time.Hour); !got.HibernatesAt.Equal(want) {
		t.Fatalf("hibernates_at = %v, want %v", got.HibernatesAt, want)
	}
	// Hibernate at exactly parked+72h.
	fc.Advance(72*time.Hour - time.Minute)
	if c, _ := s.LimboTick(); c["hibernated"] != 0 {
		t.Fatalf("hibernated early: %v", c)
	}
	fc.Advance(time.Minute)
	if c, _ := s.LimboTick(); c["hibernated"] != 1 {
		t.Fatalf("hibernate counts = %v, want 1", c)
	}
	got, _ = s.GetWorkload(a.ID, w.ID)
	if got.State != "hibernated" || got.DeletesAt == nil {
		t.Fatalf("after hibernate: state %q deletes_at %v", got.State, got.DeletesAt)
	}
	// Delete at exactly hibernated+7d; the pool reservation is freed.
	fc.Advance(7*24*time.Hour - time.Minute)
	if c, _ := s.LimboTick(); c["deleted"] != 0 {
		t.Fatalf("deleted early: %v", c)
	}
	fc.Advance(time.Minute)
	if c, _ := s.LimboTick(); c["deleted"] != 1 {
		t.Fatalf("delete counts = %v, want 1", c)
	}
	if _, err := s.GetWorkload(a.ID, w.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after limbo deletion: err = %v, want not found", err)
	}
	p, _ := s.PoolFor(a)
	if p.UsedRAMMB != 0 {
		t.Fatalf("pool still holds %d MB after limbo deletion", p.UsedRAMMB)
	}
	// The whole journey is in the audit log.
	audit, _ := s.AuditFor(a.ID, 50)
	seen := map[string]bool{}
	for _, e := range audit {
		seen[e.Action] = true
	}
	for _, want := range []string{"limbo.parked", "limbo.hibernated", "limbo.deleted"} {
		if !seen[want] {
			t.Fatalf("audit missing %s (have %v)", want, seen)
		}
	}
}

func TestLimboActivityResetsTheClock(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "active")
	w, _ := s.CreateWorkload(a, "mc", "game", 25, 256, 1024)
	if _, err := s.StartWorkload(a, w.ID); err != nil {
		t.Fatal(err)
	}
	fc.Advance(47 * time.Hour)
	if _, err := s.TouchActivity(a, w.ID); err != nil {
		t.Fatal(err)
	}
	fc.Advance(47 * time.Hour)
	if c, _ := s.LimboTick(); c["parked"] != 0 {
		t.Fatalf("parked despite an activity ping 47h ago: %v", c)
	}
	// Log access also counts as activity.
	fc.Advance(47 * time.Hour)
	if _, err := s.WorkloadLogs(a, w.ID, 10); err != nil {
		t.Fatal(err)
	}
	fc.Advance(47 * time.Hour)
	if c, _ := s.LimboTick(); c["parked"] != 0 {
		t.Fatalf("parked despite log access 47h ago: %v", c)
	}
	// Starting from parked clears limbo and resumes normally.
	fc.Advance(2 * time.Hour)
	if c, _ := s.LimboTick(); c["parked"] != 1 {
		t.Fatalf("expected park after 49h idle, got %v", c)
	}
	got, err := s.StartWorkload(a, w.ID)
	if err != nil || got.State != "running" || got.LimboSince != nil {
		t.Fatalf("start from parked = %+v, %v", got, err)
	}
}

func TestLimboNeverAppliesToVPSKinds(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "vpsonly")
	w, _ := s.CreateWorkload(a, "ct", "container", 25, 256, 1024)
	fc.Advance(30 * 24 * time.Hour)
	if _, err := s.LimboTick(); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetWorkload(a.ID, w.ID)
	if err != nil {
		t.Fatalf("container must survive limbo ticks: %v", err)
	}
	if got.State == "parked" || got.State == "hibernated" {
		t.Fatalf("container state = %q — limbo is game-only", got.State)
	}
}

// ---------- backups ----------

func TestBackupsMockLifecycleSlotsAndIsolation(t *testing.T) {
	s, _, prov := newTestService(t)
	a := mustAccount(t, s, "backer")
	other := mustAccount(t, s, "intruder")
	w, _ := s.CreateWorkload(a, "mc", "game", 25, 256, 1024)
	if _, err := s.StartWorkload(a, w.ID); err != nil {
		t.Fatal(err)
	}
	var first *Backup
	for i := 0; i < 5; i++ {
		b, err := s.CreateBackup(a, w.ID, "snap")
		if err != nil {
			t.Fatalf("backup %d: %v", i, err)
		}
		if i == 0 {
			first = b
		}
	}
	if _, err := s.CreateBackup(a, w.ID, "one-too-many"); err == nil {
		t.Fatal("6th backup must fail: slots are 5 (Plan v2 COPIED)")
	}
	bks, slots, err := s.ListBackups(a, w.ID)
	if err != nil || len(bks) != 5 || slots != 5 {
		t.Fatalf("list = %d backups, %d slots, %v", len(bks), slots, err)
	}
	if prov.BackupCount(w.ProviderID) != 5 {
		t.Fatalf("mock driver holds %d archives, want 5", prov.BackupCount(w.ProviderID))
	}
	// Cross-account isolation: the intruder can neither list, back
	// up, restore nor delete the owner's backups.
	if _, _, err := s.ListBackups(other, w.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-account list err = %v", err)
	}
	if _, err := s.CreateBackup(other, w.ID, "evil"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-account create err = %v", err)
	}
	if _, err := s.RestoreBackup(other, w.ID, first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-account restore err = %v", err)
	}
	if err := s.DeleteBackup(other, w.ID, first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-account delete err = %v", err)
	}
	// Restore + delete by the owner.
	if _, err := s.RestoreBackup(a, w.ID, first.ID); err != nil {
		t.Fatalf("restore: %v", err)
	}
	joined := strings.Join(prov.Calls(), " ")
	if !strings.Contains(joined, "restore:"+w.ProviderID+":"+first.ArchiveRef) {
		t.Fatalf("driver never saw the restore: %v", prov.Calls())
	}
	if err := s.DeleteBackup(a, w.ID, first.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if prov.BackupCount(w.ProviderID) != 4 {
		t.Fatalf("after delete the driver holds %d archives, want 4", prov.BackupCount(w.ProviderID))
	}
	if _, err := s.CreateBackup(a, w.ID, "fits-again"); err != nil {
		t.Fatalf("create after freeing a slot: %v", err)
	}
	// Workload deletion removes its backup records + archives.
	if err := s.DeleteWorkload(a, w.ID); err != nil {
		t.Fatal(err)
	}
	if prov.BackupCount(w.ProviderID) != 0 {
		t.Fatalf("driver still holds %d archives after workload deletion", prov.BackupCount(w.ProviderID))
	}
}

func TestBackupsRejectedForVPSKindsWithPlainMessage(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "vpsback")
	ct, _ := s.CreateWorkload(a, "ct", "container", 25, 256, 1024)
	if _, err := s.CreateBackup(a, ct.ID, "snap"); err == nil || !strings.Contains(err.Error(), "paid add-on") {
		t.Fatalf("container backup err = %v, want the plain paid-add-on message", err)
	}
	if _, _, err := s.ListBackups(a, ct.ID); err == nil || !strings.Contains(err.Error(), "paid add-on") {
		t.Fatalf("container backup list err = %v, want the plain paid-add-on message", err)
	}
}

func TestBackupsEndToEndViaAgentStack(t *testing.T) {
	s, _, _ := newTestService(t)
	st := newAgentStack(t)
	st.agent.DataDir = t.TempDir()
	admin := mustAccount(t, s, "bkadmin")
	node := onlineAgentNode(t, s, admin, st, "")
	_ = node
	user := mustAccount(t, s, "bkuser")
	w, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "mc", Kind: "game", TemplateID: "minecraft-paper"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if w.Driver != "agent" {
		t.Fatalf("driver = %q, want agent", w.Driver)
	}
	cid := strings.TrimPrefix(w.ProviderID, "agent:")
	dataDir := filepath.Join(st.agent.DataDir, "data", cid)
	worldPath := filepath.Join(dataDir, "world.txt")
	if err := os.WriteFile(worldPath, []byte("agent-level-1"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateBackup(user, w.ID, "pre-upgrade")
	if err != nil {
		t.Fatalf("service backup via agent: %v", err)
	}
	if b.SizeBytes <= 0 || b.ArchiveRef == "" {
		t.Fatalf("backup record = %+v", b)
	}
	if err := os.WriteFile(worldPath, []byte("agent-level-2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RestoreBackup(user, w.ID, b.ID); err != nil {
		t.Fatalf("service restore via agent: %v", err)
	}
	got, err := os.ReadFile(worldPath)
	if err != nil || string(got) != "agent-level-1" {
		t.Fatalf("world after restore = %q, %v — want agent-level-1", got, err)
	}
	if err := s.DeleteBackup(user, w.ID, b.ID); err != nil {
		t.Fatalf("service backup delete via agent: %v", err)
	}
	if _, err := s.RestoreBackup(user, w.ID, b.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("restore of deleted backup err = %v, want not found", err)
	}
}

// ---------- runtime clock ----------

func grantTokens(t *testing.T, s *Service, a *Account, amount int64, key string) {
	t.Helper()
	if _, _, err := s.LedgerPost(a.ID, a.ID, "tokens", amount, "test grant", key); err != nil {
		t.Fatalf("grant tokens: %v", err)
	}
}

func TestRuntimeInitialGrantAndBurnRates(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "burner")
	st, err := s.RuntimeStatus(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.BalanceSeconds != 3*24*3600 || st.BurnPerHour != 0 {
		t.Fatalf("fresh account runtime = %ds burn %d/h, want 259200s and 0 (no VPS yet)", st.BalanceSeconds, st.BurnPerHour)
	}
	// Game workloads never burn Runtime.
	g, _ := s.CreateWorkload(a, "mc", "game", 25, 256, 1024)
	_ = g
	fc.Advance(10 * time.Hour)
	st, _ = s.RuntimeStatus(a.ID)
	if st.BalanceSeconds != 3*24*3600 {
		t.Fatalf("game workload burned runtime: balance %d", st.BalanceSeconds)
	}
	// One container burns 3600 s/h of EXISTENCE (even stopped).
	ct, _ := s.CreateWorkload(a, "ct", "container", 25, 256, 1024)
	_ = ct
	st, _ = s.RuntimeStatus(a.ID)
	if st.BurnPerHour != 3600 || st.VPSWorkloads != 1 {
		t.Fatalf("burn = %d/h over %d VPS, want 3600 over 1", st.BurnPerHour, st.VPSWorkloads)
	}
	fc.Advance(time.Hour)
	st, _ = s.RuntimeStatus(a.ID)
	if st.BalanceSeconds != 3*24*3600-3600 {
		t.Fatalf("after 1h with 1 VPS: balance %d, want %d", st.BalanceSeconds, 3*24*3600-3600)
	}
	// A second VPS doubles the burn.
	if _, err := s.CreateWorkload(a, "ct2", "container", 25, 256, 1024); err != nil {
		t.Fatal(err)
	}
	fc.Advance(time.Hour)
	st, _ = s.RuntimeStatus(a.ID)
	if st.BalanceSeconds != 3*24*3600-3600-7200 {
		t.Fatalf("after 1h with 2 VPS: balance %d, want %d", st.BalanceSeconds, 3*24*3600-3600-7200)
	}
}

func TestRuntimeTopUpAtomicAndIdempotent(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "topper")
	grantTokens(t, s, a, 10, "grant-1")
	st, replay, err := s.TopUpRuntime(a, 3, "topup-1")
	if err != nil || replay {
		t.Fatalf("topup = replay %v, %v", replay, err)
	}
	if st.BalanceSeconds != 259200+3*86400 {
		t.Fatalf("balance after topup = %d, want %d (3 tokens x 1 day, free tier)", st.BalanceSeconds, 259200+3*86400)
	}
	if bal, _ := s.Balance(a.ID, "tokens"); bal != 7 {
		t.Fatalf("tokens after topup = %d, want 7", bal)
	}
	// Replay: no second credit, no second spend.
	st, replay, err = s.TopUpRuntime(a, 3, "topup-1")
	if err != nil || !replay {
		t.Fatalf("replay = %v, %v — want replay=true", replay, err)
	}
	if st.BalanceSeconds != 259200+3*86400 {
		t.Fatalf("replay credited runtime twice: balance %d", st.BalanceSeconds)
	}
	if bal, _ := s.Balance(a.ID, "tokens"); bal != 7 {
		t.Fatalf("replay spent tokens twice: balance %d", bal)
	}
	// Insufficient tokens: rejected, runtime untouched.
	if _, _, err := s.TopUpRuntime(a, 100, "topup-2"); !errors.Is(err, ErrInsufficientFunds) {
		t.Fatalf("overspend err = %v, want insufficient funds", err)
	}
	st, _ = s.RuntimeStatus(a.ID)
	if st.BalanceSeconds != 259200+3*86400 {
		t.Fatalf("failed topup changed runtime: %d", st.BalanceSeconds)
	}
	// Plus tier: 1 token buys 2 days (Plan v2 §9 COPIED).
	admin := mustAccount(t, s, "rtadmin")
	if _, err := s.SetAccountTier(admin.ID, a.ID, "plus"); err != nil {
		t.Fatal(err)
	}
	st, _, err = s.TopUpRuntime(a, 1, "topup-3")
	if err != nil {
		t.Fatal(err)
	}
	if st.BalanceSeconds != 259200+3*86400+2*86400 {
		t.Fatalf("plus topup balance = %d, want %d", st.BalanceSeconds, 259200+3*86400+2*86400)
	}
	if st.SecondsPerToken != 2*86400 {
		t.Fatalf("seconds per token = %d, want %d at plus", st.SecondsPerToken, 2*86400)
	}
}

func TestRuntimeZeroStopsAndTopUpRestoresAsLeft(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "lapser")
	running, _ := s.CreateWorkload(a, "running-ct", "container", 25, 256, 1024)
	stopped, _ := s.CreateWorkload(a, "stopped-ct", "container", 25, 256, 1024)
	if _, err := s.StartWorkload(a, running.ID); err != nil {
		t.Fatal(err)
	}
	_ = stopped
	// Two VPS workloads burn 7200 s/h: 259200 s last exactly 36h.
	fc.Advance(36 * time.Hour)
	st, err := s.RuntimeStatus(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.BalanceSeconds != 0 || !st.InGrace || st.HeldWorkloads != 2 {
		t.Fatalf("at zero: %+v — want balance 0, in grace, 2 held", st)
	}
	if st.LapsedAt == nil || st.GraceEndsAt == nil || !st.GraceEndsAt.Equal(st.LapsedAt.Add(72*time.Hour)) {
		t.Fatalf("lapse/grace anchors = %v / %v, want grace = lapse + 72h", st.LapsedAt, st.GraceEndsAt)
	}
	got, _ := s.GetWorkload(a.ID, running.ID)
	if got.State != "stopped" || !got.RuntimeHold {
		t.Fatalf("running VPS at lapse = state %q hold %v, want stopped + held", got.State, got.RuntimeHold)
	}
	// While at zero: no starts, no new VPS workloads.
	if _, err := s.StartWorkload(a, stopped.ID); !errors.Is(err, ErrRuntimeExhausted) {
		t.Fatalf("start at zero err = %v, want runtime exhausted", err)
	}
	if _, err := s.CreateWorkload(a, "nope", "container", 25, 256, 1024); !errors.Is(err, ErrRuntimeExhausted) {
		t.Fatalf("create at zero err = %v, want runtime exhausted", err)
	}
	// Game workloads are unaffected by the empty clock.
	if _, err := s.CreateWorkload(a, "mc", "game", 25, 256, 1024); err != nil {
		t.Fatalf("game create at zero runtime must work: %v", err)
	}
	// Top up inside the grace: held workloads restore AS-LEFT —
	// the running one runs again, the stopped one stays stopped.
	grantTokens(t, s, a, 5, "grant-grace")
	if _, _, err := s.TopUpRuntime(a, 1, "topup-grace"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetWorkload(a.ID, running.ID)
	if got.State != "running" || got.RuntimeHold {
		t.Fatalf("after topup: previously-running = state %q hold %v, want running, hold cleared", got.State, got.RuntimeHold)
	}
	got, _ = s.GetWorkload(a.ID, stopped.ID)
	if got.State != "stopped" || got.RuntimeHold {
		t.Fatalf("after topup: previously-stopped = state %q hold %v, want stopped, hold cleared", got.State, got.RuntimeHold)
	}
}

func TestRuntimeGraceExpiryDeletesVPS(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "gracegone")
	ct, _ := s.CreateWorkload(a, "ct", "container", 25, 256, 1024)
	if _, err := s.StartWorkload(a, ct.ID); err != nil {
		t.Fatal(err)
	}
	// 1 VPS: runtime (72h) runs out at +72h; grace ends at +144h.
	fc.Advance(100 * time.Hour)
	if n, err := s.RuntimeTick(); err != nil || n != 0 {
		t.Fatalf("tick inside grace deleted %d (%v), want 0", n, err)
	}
	if _, err := s.GetWorkload(a.ID, ct.ID); err != nil {
		t.Fatalf("workload must survive inside grace: %v", err)
	}
	fc.Advance(45 * time.Hour) // +145h: past grace end (144h)
	if n, err := s.RuntimeTick(); err != nil || n != 1 {
		t.Fatalf("tick past grace deleted %d (%v), want 1", n, err)
	}
	if _, err := s.GetWorkload(a.ID, ct.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after grace: err = %v, want not found", err)
	}
	p, _ := s.PoolFor(a)
	if p.UsedRAMMB != 0 {
		t.Fatalf("pool still holds %d MB after grace deletion", p.UsedRAMMB)
	}
}

// ---------- worker + HTTP ----------

func TestWorkerTickRunsAllPasses(t *testing.T) {
	s, fc, _ := newTestService(t)
	s.MockCapacityRAMMB = 256
	a := mustAccount(t, s, "workeruser")
	blocker, _ := s.CreateWorkload(a, "blocker", "game", 25, 256, 1024)
	if _, err := s.StartWorkload(a, blocker.ID); err != nil {
		t.Fatal(err)
	}
	queued, _ := s.CreateWorkload(a, "queued", "game", 25, 256, 1024)
	if queued.State != "queued" {
		t.Fatalf("second workload = %q, want queued", queued.State)
	}
	if _, err := s.StopWorkload(a, blocker.ID); err != nil {
		t.Fatal(err)
	}
	// The blocker is now idle-stopped; a long advance makes it a
	// limbo candidate while the queued one waits for the worker.
	res := NewWorker(s, time.Second).Tick()
	if res.QueueStarted != 1 {
		t.Fatalf("worker tick started %d queued, want 1", res.QueueStarted)
	}
	if got, _ := s.GetWorkload(a.ID, queued.ID); got.State != "running" {
		t.Fatalf("queued after tick = %q", got.State)
	}
	fc.Advance(49 * time.Hour)
	res = NewWorker(s, time.Second).Tick()
	// Both workloads were last active at creation/release time, 49h
	// ago: the stopped blocker AND the just-released one are both
	// past the 48h idle threshold, so both park.
	if res.LimboParked != 2 {
		t.Fatalf("worker limbo pass parked %d, want 2 (both workloads idle 49h)", res.LimboParked)
	}
	if got, _ := s.GetWorkload(a.ID, blocker.ID); got.State != "parked" {
		t.Fatalf("blocker after worker tick = %q, want parked", got.State)
	}
}

func TestPhase5HTTP(t *testing.T) {
	c, svc, _ := newHTTPTest(t)
	tok := c.register("p5user")
	// Runtime starts at 3 days; the pool response carries the meter.
	code, out := c.do("GET", "/api/pool", tok, nil)
	if code != 200 {
		t.Fatalf("pool = %d", code)
	}
	rt, _ := out["runtime"].(map[string]any)
	if rt == nil || rt["balance_seconds"].(float64) != 259200 {
		t.Fatalf("pool runtime = %v, want balance_seconds 259200", rt)
	}
	code, out = c.do("GET", "/api/runtime", tok, nil)
	if code != 200 || out["balance_seconds"].(float64) != 259200 {
		t.Fatalf("runtime endpoint = %d %v", code, out)
	}
	// Grant tokens as admin, top up over HTTP, replay the key.
	_, loginOut := c.do("POST", "/api/auth/login", "", map[string]string{"username": "admin", "password": "admin-dev-password"})
	adminTok, _ := loginOut["token"].(string)
	if adminTok == "" {
		t.Fatalf("admin login = %v", loginOut)
	}
	code, out = c.do("POST", "/api/admin/ledger/grant", adminTok, map[string]any{
		"username": "p5user", "currency": "tokens", "amount": 5, "reason": "test", "idempotency_key": "g1",
	})
	if code != 200 {
		t.Fatalf("grant = %d %v", code, out)
	}
	code, out = c.do("POST", "/api/runtime/topup", tok, map[string]any{"tokens": 2, "idempotency_key": "t1"})
	if code != 200 {
		t.Fatalf("topup = %d %v", code, out)
	}
	rt, _ = out["runtime"].(map[string]any)
	if rt["balance_seconds"].(float64) != 259200+2*86400 {
		t.Fatalf("balance after HTTP topup = %v", rt["balance_seconds"])
	}
	code, out = c.do("POST", "/api/runtime/topup", tok, map[string]any{"tokens": 2, "idempotency_key": "t1"})
	if code != 200 || out["idempotent_replay"] != true {
		t.Fatalf("topup replay = %d %v", code, out)
	}
	// Workload + activity ping + backups over HTTP.
	code, out = c.do("POST", "/api/workloads", tok, map[string]any{
		"name": "mc-http", "kind": "game", "cpu_percent": 25, "ram_mb": 256, "disk_mb": 1024,
	})
	if code != 201 {
		t.Fatalf("create workload = %d %v", code, out)
	}
	wid, _ := out["id"].(string)
	code, _ = c.do("POST", "/api/workloads/"+wid+"/activity", tok, nil)
	if code != 200 {
		t.Fatalf("activity ping = %d", code)
	}
	code, out = c.do("POST", "/api/workloads/"+wid+"/backups", tok, map[string]any{"name": "http-snap"})
	if code != 201 {
		t.Fatalf("backup create = %d %v", code, out)
	}
	bid, _ := out["id"].(string)
	code, out = c.do("GET", "/api/workloads/"+wid+"/backups", tok, nil)
	if code != 200 || len(out["backups"].([]any)) != 1 || out["slots"].(float64) != 5 {
		t.Fatalf("backup list = %d %v", code, out)
	}
	code, _ = c.do("POST", "/api/workloads/"+wid+"/backups/"+bid+"/restore", tok, nil)
	if code != 200 {
		t.Fatalf("backup restore = %d", code)
	}
	code, _ = c.do("DELETE", "/api/workloads/"+wid+"/backups/"+bid, tok, nil)
	if code != 200 {
		t.Fatalf("backup delete = %d", code)
	}
	// A container's backups answer with the plain paid-add-on message.
	code, out = c.do("POST", "/api/workloads", tok, map[string]any{
		"name": "ct-http", "kind": "container", "cpu_percent": 25, "ram_mb": 256, "disk_mb": 1024,
	})
	if code != 201 {
		t.Fatalf("create container = %d %v", code, out)
	}
	ctid, _ := out["id"].(string)
	code, out = c.do("GET", "/api/workloads/"+ctid+"/backups", tok, nil)
	if code != 400 || !strings.Contains(out["error"].(string), "paid add-on") {
		t.Fatalf("container backups = %d %v, want 400 with the plain message", code, out)
	}
	// Queue endpoint answers (empty here).
	code, out = c.do("GET", "/api/queue", tok, nil)
	if code != 200 || len(out["queue"].([]any)) != 0 {
		t.Fatalf("queue = %d %v", code, out)
	}
	_ = svc
}
