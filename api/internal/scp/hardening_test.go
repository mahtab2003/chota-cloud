package scp

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---------- Hardening phase tests + break-it battery (2026-12-05) ----------
// Every test here maps to an owner requirement or an adversarial
// attempt from the hardening brief. Failures found while writing
// this battery were fixed in the implementation, not in the tests
// (see HARDENING-REPORT.md break-it log).

func TestHardenConfigDefaultsSeededAndLive(t *testing.T) {
	s, _, _ := newTestService(t)
	entries, err := s.ListConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(configDefs) {
		t.Fatalf("config entries = %d, want %d", len(entries), len(configDefs))
	}
	// Default behaviour unchanged: starter pool exact.
	a := mustAccount(t, s, "cfg-default")
	p, _ := s.PoolFor(a)
	if p.TotalCPU != 100 || p.TotalRAMMB != 1024 || p.TotalDiskMB != 10240 {
		t.Fatalf("default starter pool changed: %d/%d/%d", p.TotalCPU, p.TotalRAMMB, p.TotalDiskMB)
	}
	// Admin edits starter RAM -> NEW accounts get the new pool, live.
	admin, _ := s.CreateAccount("cfg-admin", "password-123", "admin")
	if _, err := s.SetConfig(admin, "pool.starter_ram_mb", "2048"); err != nil {
		t.Fatal(err)
	}
	b := mustAccount(t, s, "cfg-after")
	p2, _ := s.PoolFor(b)
	if p2.TotalRAMMB != 2048 {
		t.Fatalf("after config edit, starter RAM = %d, want 2048 (live effect)", p2.TotalRAMMB)
	}
	// The change is audit-logged with before -> after.
	rows, err := s.store.query(`SELECT detail FROM audit_log WHERE action='config.update'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var d string
		_ = rows.Scan(&d)
		if strings.Contains(d, "pool.starter_ram_mb: 1024 → 2048") {
			found = true
		}
	}
	if !found {
		t.Fatal("config.update audit entry with before → after not found")
	}
}

func TestHardenConfigValidationRejectsAbsurd(t *testing.T) {
	s, _, _ := newTestService(t)
	admin, _ := s.CreateAccount("cfg-admin2", "password-123", "admin")
	bad := map[string]string{
		"snapshot.price_cents":          "-5",        // negative price
		"conversion.tokens_per_credit":  "0",         // zero ratio
		"conversion.tokens_per_credit2": "10",        // unknown key (suffix)
		"pool.starter_cpu":              "0",         // below min
		"pool.starter_cpu2":             "100",       // unknown key
		"funds.pack_cents":              "[]",        // empty packs
		"funds.pack_cents ":             "[100]",     // unknown key w/ space -> not a key
		"rewards.daily_tokens":          "abc",       // not a number
		"funds.pack_cents_x":            "[100,500]", // unknown key
	}
	for k, v := range bad {
		if _, err := s.SetConfig(admin, strings.TrimSpace(k), v); err == nil {
			// keys with spaces/unknown suffixes must fail as unknown keys;
			// trimmed "funds.pack_cents " is TrimSpace'd by the test to a
			// valid key, so skip that one if it succeeded legitimately.
			if k == "funds.pack_cents " {
				continue
			}
			t.Fatalf("SetConfig(%q, %q) succeeded, want validation error", k, v)
		} else if !errors.Is(err, ErrValidation) {
			t.Fatalf("SetConfig(%q, %q) error = %v, want ErrValidation", k, v, err)
		}
	}
	if _, err := s.SetConfig(admin, "funds.pack_cents", "[0]"); err == nil {
		t.Fatal("pack of 0 cents accepted")
	}
	if _, err := s.SetConfig(admin, "funds.pack_cents", "[250, 750]"); err != nil {
		t.Fatalf("valid packs rejected: %v", err)
	}
	if packs := s.topupPacks(); len(packs) != 2 || packs[0] != 250 {
		t.Fatalf("topupPacks after edit = %v, want [250 750]", packs)
	}
}

func TestHardenConfigRewardLiveEffect(t *testing.T) {
	s, _, _ := newTestService(t)
	admin, _ := s.CreateAccount("cfg-admin3", "password-123", "admin")
	if _, err := s.SetConfig(admin, "rewards.daily_tokens", "3"); err != nil {
		t.Fatal(err)
	}
	a := mustAccount(t, s, "cfg-claimer")
	res, _, err := s.ClaimDaily(a)
	if err != nil {
		t.Fatal(err)
	}
	if res.Amount != 3 {
		t.Fatalf("daily claim paid %d, want 3 after config edit", res.Amount)
	}
	bal, _ := s.Balance(a.ID, "tokens")
	if bal != 3 {
		t.Fatalf("token balance = %d, want 3", bal)
	}
}

func TestHardenRolesMatrixAndCRUD(t *testing.T) {
	s, _, _ := newTestService(t)
	admin, _ := s.CreateAccount("role-admin", "password-123", "admin")
	user := mustAccount(t, s, "role-user")
	if !s.HasCap(admin, CapConfigManage) || !s.HasCap(admin, CapRolesManage) {
		t.Fatal("admin role must hold config/roles capabilities")
	}
	if s.HasCap(user, CapConfigManage) || s.HasCap(user, CapAdminPanel) {
		t.Fatal("user role must NOT hold admin capabilities")
	}
	if !s.HasCap(user, CapWorkloadsCreate) || !s.HasCap(user, CapClaimsUse) {
		t.Fatal("user role lost its base capabilities")
	}
	// Custom role: create, assign, capability takes effect.
	if _, err := s.UpsertRole(admin, Role{Name: "support", Description: "support tier", Caps: []string{CapPanelUse, CapTicketsOpen, CapTicketsModerate}}); err != nil {
		t.Fatal(err)
	}
	u2 := mustAccount(t, s, "role-support")
	if _, err := s.AdminSetRole(admin, u2.ID, "support"); err != nil {
		t.Fatal(err)
	}
	fresh, _ := s.AccountByID(u2.ID)
	if !s.HasCap(fresh, CapTicketsModerate) || s.HasCap(fresh, CapConfigManage) {
		t.Fatal("custom role capabilities not applied after assignment")
	}
	// Unknown capability rejected.
	if _, err := s.UpsertRole(admin, Role{Name: "bogus", Caps: []string{"everything.now"}}); !errors.Is(err, ErrValidation) {
		t.Fatalf("unknown capability: err = %v, want ErrValidation", err)
	}
	// Builtin roles cannot be deleted; in-use roles cannot be deleted.
	if err := s.DeleteRole(admin, "user"); !errors.Is(err, ErrValidation) {
		t.Fatalf("delete builtin role: err = %v", err)
	}
	if err := s.DeleteRole(admin, "support"); !errors.Is(err, ErrValidation) {
		t.Fatalf("delete in-use role: err = %v", err)
	}
	// Last-admin demotion safeguard.
	admin2, _ := s.CreateAccount("role-admin2", "password-123", "admin")
	if _, err := s.AdminSetRole(admin, admin2.ID, "user"); err != nil {
		t.Fatalf("demoting one of two admins should work: %v", err)
	}
	if _, err := s.AdminSetRole(admin2, admin.ID, "user"); err == nil {
		// admin2 is now a user; the call must fail (no such capability
		// check at service level — but the LAST admin safeguard must
		// trigger because admin is the only admin left).
		t.Fatal("demoting the last admin succeeded")
	}
}

func TestHardenConversion(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "conv-user")
	grant(t, s, a, "tokens", 100, "conv-grant")
	res, err := s.ConvertTokensToCredits(a, 100, "conv-1")
	if err != nil {
		t.Fatal(err)
	}
	if res.CreditsGained != 10 || res.Ratio != 10 {
		t.Fatalf("conversion = %+v, want 10 credits at 10:1", res)
	}
	tok, _ := s.Balance(a.ID, "tokens")
	cred, _ := s.Balance(a.ID, "credits")
	if tok != 0 || cred != 10 {
		t.Fatalf("balances = %d tokens / %d credits, want 0/10", tok, cred)
	}
	// Replay with the same key: no double conversion.
	res2, err := s.ConvertTokensToCredits(a, 100, "conv-1")
	if err != nil || !res2.Replayed {
		t.Fatalf("replay: res=%+v err=%v, want replayed=true", res2, err)
	}
	cred, _ = s.Balance(a.ID, "credits")
	if cred != 10 {
		t.Fatalf("credits after replay = %d, want 10", cred)
	}
	// Non-multiple + insufficient + zero all rejected.
	if _, err := s.ConvertTokensToCredits(a, 15, "conv-2"); !errors.Is(err, ErrValidation) {
		t.Fatalf("non-multiple: err = %v", err)
	}
	if _, err := s.ConvertTokensToCredits(a, 0, "conv-3"); !errors.Is(err, ErrValidation) {
		t.Fatalf("zero: err = %v", err)
	}
	if _, err := s.ConvertTokensToCredits(a, 1000, "conv-4"); !errors.Is(err, ErrInsufficientFunds) {
		t.Fatalf("insufficient: err = %v", err)
	}
	// Ratio is a config entry: set 5:1 and convert.
	admin, _ := s.CreateAccount("conv-admin", "password-123", "admin")
	if _, err := s.SetConfig(admin, "conversion.tokens_per_credit", "5"); err != nil {
		t.Fatal(err)
	}
	grant(t, s, a, "tokens", 50, "conv-grant2")
	res3, err := s.ConvertTokensToCredits(a, 50, "conv-5")
	if err != nil || res3.CreditsGained != 10 {
		t.Fatalf("5:1 conversion: res=%+v err=%v, want 10 credits", res3, err)
	}
}

func TestHardenConversionConcurrentDoubleSpend(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "conv-race")
	grant(t, s, a, "tokens", 100, "race-grant")
	var wg sync.WaitGroup
	success := 0
	var mu sync.Mutex
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := s.ConvertTokensToCredits(a, 100, fmt.Sprintf("race-%d", i)); err == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if success != 1 {
		t.Fatalf("concurrent conversions succeeded %d times, want exactly 1", success)
	}
	tok, _ := s.Balance(a.ID, "tokens")
	cred, _ := s.Balance(a.ID, "credits")
	if tok != 0 || cred != 10 {
		t.Fatalf("balances after race = %d/%d, want 0/10 (never negative, never doubled)", tok, cred)
	}
}

func TestHardenMintedLinkFlow(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "mint-user")
	m, err := s.MintClaimLink(a, "fake-link")
	if err != nil {
		t.Fatal(err)
	}
	if m.Reward != 1 || m.Token == "" {
		t.Fatalf("mint = %+v", m)
	}
	// Instant completion = fraud (minimum trip), pays nothing.
	if _, err := s.CompleteMintedLink(m.Token); !errors.Is(err, ErrClaimToken) {
		t.Fatalf("instant completion: err = %v, want ErrClaimToken (min trip)", err)
	}
	fc.Advance(31 * time.Second)
	c, err := s.CompleteMintedLink(m.Token)
	if err != nil {
		t.Fatal(err)
	}
	if c.Amount != 1 {
		t.Fatalf("minted completion paid %d, want 1", c.Amount)
	}
	// Replay: fraud, no second payment.
	if _, err := s.CompleteMintedLink(m.Token); !errors.Is(err, ErrClaimToken) {
		t.Fatalf("replay: err = %v", err)
	}
	bal, _ := s.Balance(a.ID, "tokens")
	if bal != 1 {
		t.Fatalf("balance = %d, want exactly 1 (replay must not pay)", bal)
	}
	// Forged token: rejected, globally audited.
	if _, err := s.CompleteMintedLink("0123456789abcdef0123456789abcdef"); !errors.Is(err, ErrClaimToken) {
		t.Fatalf("forged: err = %v", err)
	}
	// Expired token: mint another, wait past the 300s TTL.
	m2, err := s.MintClaimLink(a, "fake-link")
	if err != nil {
		t.Fatal(err)
	}
	fc.Advance(301 * time.Second)
	if _, err := s.CompleteMintedLink(m2.Token); !errors.Is(err, ErrClaimToken) {
		t.Fatalf("expired: err = %v", err)
	}
	// Disabled provider cannot mint. NOTE: by this point the test
	// account has collected 3 fraud signals (too-fast, replay,
	// expired) and the enforcement ladder has suspended it — that is
	// the ladder working as designed, so use a fresh account here.
	fresh := mustAccount(t, s, "mint-fresh")
	if _, err := s.MintClaimLink(fresh, "generic-signed"); !errors.Is(err, ErrValidation) {
		t.Fatalf("disabled provider mint: err = %v", err)
	}
	// And the fraudster really is suspended (ladder integration).
	if _, err := s.MintClaimLink(a, "fake-link"); !errors.Is(err, ErrSuspended) {
		t.Fatalf("fraudster mint after 3 signals: err = %v, want ErrSuspended", err)
	}
	// Provider with minted links cannot be deleted.
	admin, _ := s.CreateAccount("mint-admin", "password-123", "admin")
	if err := s.DeleteProvider(admin, "fake-link"); !errors.Is(err, ErrValidation) {
		t.Fatalf("delete provider with links: err = %v", err)
	}
}

func TestHardenMintVelocityCap(t *testing.T) {
	s, _, _ := newTestService(t)
	admin, _ := s.CreateAccount("vel-admin", "password-123", "admin")
	if _, err := s.SetConfig(admin, "claims.mint_hourly_cap", "2"); err != nil {
		t.Fatal(err)
	}
	a := mustAccount(t, s, "vel-user")
	if _, err := s.MintClaimLink(a, "fake-link"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MintClaimLink(a, "fake-link"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MintClaimLink(a, "fake-link"); !errors.Is(err, ErrClaimCap) {
		t.Fatalf("third mint inside the hour: err = %v, want ErrClaimCap", err)
	}
}

func TestHardenSignedProviderCallback(t *testing.T) {
	s, fc, _ := newTestService(t)
	admin, _ := s.CreateAccount("sig-admin", "password-123", "admin")
	if _, err := s.UpsertProvider(admin, LinkProvider{ID: "signed-net", Name: "Signed Net", Type: "signed", PayoutTokens: 2, Enabled: true, Secret: "net-secret-123"}); err != nil {
		t.Fatal(err)
	}
	a := mustAccount(t, s, "sig-user")
	m, err := s.MintClaimLink(a, "signed-net")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.providerByID("signed-net")
	good := s.signForProvider(p, m.Token)
	if _, err := s.VerifyProviderCallback("signed-net", m.Token, "deadbeef"); !errors.Is(err, ErrClaimToken) {
		t.Fatalf("bad signature: err = %v", err)
	}
	if _, err := s.VerifyProviderCallback("signed-net", m.Token, good); err != nil {
		t.Fatalf("good signature rejected: %v", err)
	}
	fc.Advance(31 * time.Second)
	c, err := s.CompleteMintedLink(m.Token)
	if err != nil || c.Amount != 2 {
		t.Fatalf("signed provider completion: claim=%+v err=%v, want 2 tokens", c, err)
	}
	// Secrets never leak through the read API.
	list, _ := s.ListProviders()
	for _, lp := range list {
		if lp.Secret != "" {
			t.Fatal("provider secret serialised on read")
		}
	}
}

func TestHardenResize(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "resize-user")
	w, err := s.CreateWorkload(a, "box", "container", 25, 256, 1024)
	if err != nil {
		t.Fatal(err)
	}
	// Grow within the pool.
	ram := 512
	w2, err := s.ResizeWorkload(a, w.ID, ResizeRequest{RAMMB: &ram})
	if err != nil {
		t.Fatal(err)
	}
	if w2.RAMMB != 512 {
		t.Fatalf("resized RAM = %d, want 512", w2.RAMMB)
	}
	// Grow beyond the pool: 409 over-allocation.
	big := 2048
	if _, err := s.ResizeWorkload(a, w.ID, ResizeRequest{RAMMB: &big}); !errors.Is(err, ErrOverAllocation) {
		t.Fatalf("oversize resize: err = %v, want ErrOverAllocation", err)
	}
	// Absurd size: validation, not a pool error.
	absurd := 999999
	if _, err := s.ResizeWorkload(a, w.ID, ResizeRequest{RAMMB: &absurd}); !errors.Is(err, ErrValidation) {
		t.Fatalf("absurd resize: err = %v, want ErrValidation", err)
	}
	// Another account's workload: not found (isolation).
	b := mustAccount(t, s, "resize-other")
	if _, err := s.ResizeWorkload(b, w.ID, ResizeRequest{RAMMB: &ram}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-account resize: err = %v, want ErrNotFound", err)
	}
	// Rename works and is audited.
	name := "box-renamed"
	w3, err := s.ResizeWorkload(a, w.ID, ResizeRequest{Name: &name})
	if err != nil || w3.Name != "box-renamed" {
		t.Fatalf("rename: w=%+v err=%v", w3, err)
	}
}

func TestHardenResizeRunningMockHonestError(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "resize-runner")
	w, err := s.CreateWorkload(a, "runner", "container", 25, 256, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartWorkload(a, w.ID); err != nil {
		t.Fatalf("start: %v", err)
	}
	ram := 512
	_, err = s.ResizeWorkload(a, w.ID, ResizeRequest{RAMMB: &ram})
	if err == nil {
		// The mock driver grew a Resize method, or the workload was
		// not running: either is acceptable ONLY if state is honest.
		fresh, _ := s.workloadByID(w.ID)
		if fresh.State == "running" {
			if _, ok := s.prov.(Resizer); !ok {
				t.Fatal("running resize succeeded but the mock driver has no Resizer — reservation/driver divergence")
			}
		}
		return
	}
	if !errors.Is(err, ErrValidation) || !strings.Contains(err.Error(), "stop it first") {
		t.Fatalf("running resize error = %v, want the honest stop-first error", err)
	}
}

func TestHardenPaginationClamps(t *testing.T) {
	cases := []struct {
		page, size string
		wantP      int
		wantS      int
	}{
		{"0", "0", 1, 25},
		{"-3", "-1", 1, 25},
		{"abc", "xyz", 1, 25},
		{"99999", "100000", 99999, 100},
		{"2", "10", 2, 10},
	}
	for _, c := range cases {
		pp := ParsePage(c.page, c.size)
		if pp.Page != c.wantP || pp.PageSize != c.wantS {
			t.Fatalf("ParsePage(%q,%q) = %+v, want page=%d size=%d", c.page, c.size, pp, c.wantP, c.wantS)
		}
	}
	items := []int{1, 2, 3, 4, 5}
	win, total := PageSlice(items, PageParams{Page: 99, PageSize: 10})
	if total != 5 || len(win) != 0 {
		t.Fatalf("page beyond end: win=%v total=%d, want []/5", win, total)
	}
	win, _ = PageSlice(items, PageParams{Page: 2, PageSize: 2})
	if len(win) != 2 || win[0] != 3 {
		t.Fatalf("page 2 = %v, want [3 4]", win)
	}
}

func TestHardenCRUDGuards(t *testing.T) {
	s, _, _ := newTestService(t)
	admin, _ := s.CreateAccount("crud-admin", "password-123", "admin")
	// Store item: create, buy, delete blocked by history, disable works.
	if _, err := s.UpsertStoreItem(admin, StoreItem{ID: "ram-256", Name: "+256 MB RAM", RAMMB: 256, BasePrice: 10, Cap: 3}, true); err != nil {
		t.Fatal(err)
	}
	u := mustAccount(t, s, "crud-buyer")
	grant(t, s, u, "credits", 100, "crud-grant")
	if _, _, err := s.BuyStoreItem(u, "ram-256", "crud-buy-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteStoreItem(admin, "ram-256"); !errors.Is(err, ErrValidation) {
		t.Fatalf("delete purchased item: err = %v", err)
	}
	// Negative-grant item rejected.
	if _, err := s.UpsertStoreItem(admin, StoreItem{ID: "bad-item", Name: "bad", RAMMB: -5, BasePrice: 1, Cap: 1}, true); !errors.Is(err, ErrValidation) {
		t.Fatalf("negative grant item: err = %v", err)
	}
	// Game template: create, use, delete blocked while in use.
	tmpl := Template{ID: "test-game", Name: "Test Game", Image: "example/game:latest", ContainerPorts: []int{7777},
		Env: map[string]string{}, MinCPUPercent: 10, MinRAMMB: 128, MinDiskMB: 512, DefaultCPU: 10, DefaultRAMMB: 128, DefaultDiskMB: 512}
	if err := s.UpsertGameTemplate(admin, tmpl, true); err != nil {
		t.Fatal(err)
	}
	w, err := s.CreateWorkloadOpts(u, CreateOpts{Name: "g1", Kind: "game", TemplateID: "test-game", DriverPref: "mock"})
	if err != nil {
		t.Fatal(err)
	}
	_ = w
	if err := s.DeleteGameTemplate(admin, "test-game"); !errors.Is(err, ErrValidation) {
		t.Fatalf("delete in-use template: err = %v", err)
	}
	// Account delete safeguards: self, last admin, with workloads.
	if err := s.AdminDeleteAccount(admin, admin.ID); !errors.Is(err, ErrValidation) {
		t.Fatalf("self delete: err = %v", err)
	}
	if err := s.AdminDeleteAccount(admin, u.ID); !errors.Is(err, ErrValidation) {
		t.Fatalf("delete account with workloads: err = %v", err)
	}
	// Node CRUD: create via registry, update, delete blocked by nothing, then gone.
	n, secret, err := s.RegisterNode(admin.ID, "crud-node", "mock", "", "", "", 100, 1024, 10240)
	if err != nil || secret == "" {
		t.Fatalf("register node: %v", err)
	}
	if _, err := s.UpdateNode(admin, n.ID, "crud-node-2", "", "", 200, 2048, 20480, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteNode(admin, n.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.nodeByID(n.ID); err == nil {
		t.Fatal("node still present after delete")
	}
}

func TestHardenAuditCompleteness(t *testing.T) {
	s, _, _ := newTestService(t)
	admin, _ := s.CreateAccount("audit-admin", "password-123", "admin")
	u := mustAccount(t, s, "audit-user")
	grant(t, s, u, "tokens", 50, "audit-grant")
	if _, err := s.SetConfig(admin, "rewards.daily_tokens", "2"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertRole(admin, Role{Name: "audited", Caps: []string{CapPanelUse}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConvertTokensToCredits(u, 50, "audit-conv"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdminSetRole(admin, u.ID, "audited"); err != nil {
		t.Fatal(err)
	}
	entries, err := s.AdminAudit(AuditFilter{Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]bool{}
	for _, e := range entries {
		actions[e.Action] = true
	}
	for _, want := range []string{"config.update", "role.create", "wallet.convert", "account.role"} {
		if !actions[want] {
			t.Fatalf("audit log missing %q (have %v)", want, actions)
		}
	}
}

func TestHardenConversionReplayReportsStoredAmounts(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "conv-replay")
	grant(t, s, a, "tokens", 200, "replay-grant")
	if _, err := s.ConvertTokensToCredits(a, 100, "same-key"); err != nil {
		t.Fatal(err)
	}
	// Same key, DIFFERENT amount: must report the stored conversion
	// (100 -> 10), never the requested 200 -> 20.
	res, err := s.ConvertTokensToCredits(a, 200, "same-key")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Replayed || res.TokensSpent != 100 || res.CreditsGained != 10 {
		t.Fatalf("replay reported %+v, want stored 100 -> 10 replayed", res)
	}
	cred, _ := s.Balance(a.ID, "credits")
	if cred != 10 {
		t.Fatalf("credits = %d, want 10", cred)
	}
}

func TestHardenConcurrentConfigEditsAudited(t *testing.T) {
	s, _, _ := newTestService(t)
	admin, _ := s.CreateAccount("cc-admin", "password-123", "admin")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _ = s.SetConfig(admin, "rewards.daily_tokens", fmt.Sprint(i+1))
		}(i)
	}
	wg.Wait()
	entries, _ := s.ListConfig()
	var got string
	for _, e := range entries {
		if e.Key == "rewards.daily_tokens" {
			got = e.Value
		}
	}
	if got == "" {
		t.Fatal("daily_tokens missing after concurrent edits")
	}
	var n int
	if err := s.store.queryRow(`SELECT COUNT(*) FROM audit_log WHERE action='config.update' AND detail LIKE 'rewards.daily_tokens:%'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 8 {
		t.Fatalf("config.update audit rows = %d, want 8 (every concurrent edit logged)", n)
	}
}

func TestHardenSimultaneousSpendsNeverNegative(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "spend-race")
	grant(t, s, a, "credits", 100, "spend-grant-cr")
	grant(t, s, a, "tokens", 100, "spend-grant-tok")
	// Race: store buys (75 Cr each) + membership (15 Tok) + conversion.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(3)
		go func(i int) { defer wg.Done(); _, _, _ = s.BuyStoreItem(a, "cpu-50", fmt.Sprintf("race-store-%d", i)) }(i)
		go func(i int) {
			defer wg.Done()
			_, _, _ = s.BuyMembership(a, "plus", false, fmt.Sprintf("race-mem-%d", i))
		}(i)
		go func(i int) { defer wg.Done(); _, _ = s.ConvertTokensToCredits(a, 10, fmt.Sprintf("race-conv-%d", i)) }(i)
	}
	wg.Wait()
	for _, cur := range []string{"credits", "tokens", "funds"} {
		bal, err := s.Balance(a.ID, cur)
		if err != nil {
			t.Fatal(err)
		}
		if bal < 0 {
			t.Fatalf("%s balance went negative under race: %d", cur, bal)
		}
	}
	// Store: at most one 75-credit purchase can have succeeded on 100 Cr
	// (a second would need 83 more). Purchases recorded == credits spent / price consistency is
	// covered by the ledger; here we assert the pool grew by whole items only.
	items, history, err := s.StoreState(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	_ = items
	total := int64(0)
	for _, h := range history {
		total += h.Price
	}
	cred, _ := s.Balance(a.ID, "credits")
	// Conversions in the same race ADD credits; read their total from
	// the ledger and check the full identity:
	// balance == granted - store spend + conversion gains.
	var gained int64
	if err := s.store.queryRow(`SELECT COALESCE(SUM(amount),0) FROM ledger_entries WHERE account_id=? AND currency='credits' AND reason LIKE 'convert%'`, a.ID).Scan(&gained); err != nil {
		t.Fatal(err)
	}
	if cred != 100-total+gained {
		t.Fatalf("credit identity broken: balance %d, want 100 - %d (store) + %d (conversions)", cred, total, gained)
	}
}

func TestHardenResizePaidRepricingAndVMTemplateGuard(t *testing.T) {
	s, _, _ := newTestService(t)
	admin, _ := s.CreateAccount("paid-admin", "password-123", "admin")
	// VM template in use cannot be deleted.
	u := mustAccount(t, s, "vm-user")
	vm, err := s.CreateWorkloadOpts(u, CreateOpts{Name: "vm1", Kind: "vm", TemplateID: "debian-13", DriverPref: "mock"})
	if err != nil {
		t.Fatal(err)
	}
	_ = vm
	if err := s.DeleteVMTemplate(admin, "debian-13"); !errors.Is(err, ErrValidation) {
		t.Fatalf("delete in-use VM template: err = %v", err)
	}
	// Paid workload resize re-prices from config rates.
	grant(t, s, u, "funds", 100000, "paid-funds")
	pw, err := s.CreateWorkloadOpts(u, CreateOpts{Name: "paid1", Kind: "container", CPUPercent: 100, RAMMB: 1024, DiskMB: 1024, Paid: true, DriverPref: "mock"})
	if err != nil {
		t.Fatal(err)
	}
	if pw.PriceCents != 200 {
		t.Fatalf("paid price = %d, want 200 (floor)", pw.PriceCents)
	}
	ram := 4096
	pw2, err := s.ResizeWorkload(u, pw.ID, ResizeRequest{RAMMB: &ram})
	if err != nil {
		t.Fatal(err)
	}
	if pw2.PriceCents != 500 { // 1 thread*100 + 4GB*100 = 500
		t.Fatalf("repriced = %d, want 500", pw2.PriceCents)
	}
}
