package scp

import (
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Phase 8 tests: support tickets (lifecycle, isolation, appeals),
// the admin console (overview, cross-account audit, restore via the
// existing enforcement path), rate limiting, the security surface,
// and the full end-to-end user journey on a fresh stack.

func p8AdminToken(t *testing.T, c *testClient) string {
	t.Helper()
	code, out := c.do("POST", "/api/auth/login", "", map[string]string{"username": "admin", "password": "admin-dev-password"})
	if code != 200 {
		t.Fatalf("admin login = %d (%v)", code, out)
	}
	return out["token"].(string)
}

func p8MeID(t *testing.T, c *testClient, token string) string {
	t.Helper()
	code, out := c.do("GET", "/api/accounts/me", token, nil)
	if code != 200 {
		t.Fatalf("me = %d (%v)", code, out)
	}
	return out["id"].(string)
}

func TestTicketsLifecycleAndIsolation(t *testing.T) {
	c, _, _ := newHTTPTest(t)
	adminTok := p8AdminToken(t, c)
	tokA := c.register("ticketa")
	tokB := c.register("ticketb")

	// Validation: empty subject, unknown category.
	if code, _ := c.do("POST", "/api/tickets", tokA, map[string]any{"subject": "x", "category": "general", "body": "hi"}); code != 400 {
		t.Fatalf("short subject = %d, want 400", code)
	}
	if code, _ := c.do("POST", "/api/tickets", tokA, map[string]any{"subject": "valid subject", "category": "nope", "body": "hi"}); code != 400 {
		t.Fatalf("unknown category = %d, want 400", code)
	}

	code, tk := c.do("POST", "/api/tickets", tokA, map[string]any{
		"subject": "Container will not start", "category": "technical", "body": "It stays in creating."})
	if code != 201 {
		t.Fatalf("create ticket = %d (%v)", code, tk)
	}
	tid := tk["id"].(string)
	if tk["status"] != "open" {
		t.Fatalf("new ticket status = %v, want open", tk["status"])
	}

	// Isolation: user B cannot see, reply to, or re-status A's ticket,
	// and existence is not confirmed (404, not 403).
	if code, _ := c.do("GET", "/api/tickets/"+tid, tokB, nil); code != 404 {
		t.Fatalf("B read A ticket = %d, want 404", code)
	}
	if code, _ := c.do("POST", "/api/tickets/"+tid+"/reply", tokB, map[string]string{"body": "me too"}); code != 404 {
		t.Fatalf("B reply A ticket = %d, want 404", code)
	}
	if code, _ := c.do("POST", "/api/tickets/"+tid+"/status", tokB, map[string]string{"status": "closed"}); code != 404 {
		t.Fatalf("B status A ticket = %d, want 404", code)
	}
	if code, out := c.do("GET", "/api/tickets", tokB, nil); code != 200 || len(out["tickets"].([]any)) != 0 {
		t.Fatalf("B ticket list = %d %v, want empty", code, out)
	}

	// Admin sees it in the queue; the first message is unread for admin.
	if code, out := c.do("GET", "/api/tickets/unread", adminTok, nil); code != 200 || out["unread"].(float64) < 1 {
		t.Fatalf("admin unread = %d %v, want >= 1", code, out)
	}
	code, queue := c.do("GET", "/api/admin/tickets", adminTok, nil)
	if code != 200 || len(queue["tickets"].([]any)) != 1 {
		t.Fatalf("admin queue = %d %v, want 1 ticket", code, queue)
	}
	if queue["tickets"].([]any)[0].(map[string]any)["owner_username"] != "ticketa" {
		t.Fatalf("queue owner = %v, want ticketa", queue["tickets"].([]any)[0])
	}

	// Admin replies -> awaiting_user; A has 1 unread; reading clears it.
	code, rep := c.do("POST", "/api/tickets/"+tid+"/reply", adminTok, map[string]string{"body": "We are looking into it."})
	if code != 200 || rep["ticket"].(map[string]any)["status"] != "awaiting_user" {
		t.Fatalf("admin reply = %d %v, want awaiting_user", code, rep)
	}
	if code, out := c.do("GET", "/api/tickets/unread", tokA, nil); code != 200 || out["unread"].(float64) != 1 {
		t.Fatalf("A unread after admin reply = %d %v, want 1", code, out)
	}
	code, thread := c.do("GET", "/api/tickets/"+tid, tokA, nil)
	if code != 200 || len(thread["messages"].([]any)) != 2 {
		t.Fatalf("thread = %d %v, want 2 messages", code, thread)
	}
	if code, out := c.do("GET", "/api/tickets/unread", tokA, nil); code != 200 || out["unread"].(float64) != 0 {
		t.Fatalf("A unread after reading = %d %v, want 0", code, out)
	}

	// A replies -> awaiting_staff. A cannot resolve (staff action) but
	// can close; a closed ticket takes no replies; admin reopens and
	// resolves.
	if code, rep := c.do("POST", "/api/tickets/"+tid+"/reply", tokA, map[string]string{"body": "Thanks, still broken."}); code != 200 ||
		rep["ticket"].(map[string]any)["status"] != "awaiting_staff" {
		t.Fatalf("A reply = %d %v, want awaiting_staff", code, rep)
	}
	if code, _ := c.do("POST", "/api/tickets/"+tid+"/status", tokA, map[string]string{"status": "resolved"}); code != 403 {
		t.Fatalf("A resolve own ticket = %d, want 403", code)
	}
	if code, _ := c.do("POST", "/api/tickets/"+tid+"/status", tokA, map[string]string{"status": "closed"}); code != 200 {
		t.Fatalf("A close own ticket = %d, want 200", code)
	}
	if code, _ := c.do("POST", "/api/tickets/"+tid+"/reply", tokA, map[string]string{"body": "hello?"}); code != 400 {
		t.Fatalf("reply to closed = %d, want 400", code)
	}
	if code, _ := c.do("POST", "/api/tickets/"+tid+"/status", adminTok, map[string]string{"status": "open"}); code != 200 {
		t.Fatalf("admin reopen = %d, want 200", code)
	}
	if code, fin := c.do("POST", "/api/tickets/"+tid+"/status", adminTok, map[string]string{"status": "resolved"}); code != 200 ||
		fin["status"] != "resolved" {
		t.Fatalf("admin resolve = %d %v, want resolved", code, fin)
	}
	// Status filter on the queue.
	if code, out := c.do("GET", "/api/admin/tickets?status=resolved", adminTok, nil); code != 200 || len(out["tickets"].([]any)) != 1 {
		t.Fatalf("queue filter resolved = %d %v, want 1", code, out)
	}
	if code, out := c.do("GET", "/api/admin/tickets?status=open", adminTok, nil); code != 200 || len(out["tickets"].([]any)) != 0 {
		t.Fatalf("queue filter open = %d %v, want 0", code, out)
	}
}

func TestTicketAppealFlowEndToEnd(t *testing.T) {
	c, _, _ := newHTTPTest(t)
	adminTok := p8AdminToken(t, c)
	tokA := c.register("appeala")
	tokB := c.register("appealb")
	idA := p8MeID(t, c, tokA)
	idB := p8MeID(t, c, tokB)

	// Admin flags both accounts (the existing Phase 1 flag path).
	for _, id := range []string{idA, idB} {
		if code, out := c.do("POST", "/api/admin/accounts/"+id+"/flag", adminTok, map[string]string{"reason": "limit probing (test)"}); code != 200 {
			t.Fatalf("flag %s = %d %v", id, code, out)
		}
	}
	standingOf := func(tok string) (own, other float64) {
		code, out := c.do("GET", "/api/standing", tok, nil)
		if code != 200 {
			t.Fatalf("standing = %d %v", code, out)
		}
		for _, e := range out["standing"].([]any) {
			m := e.(map[string]any)
			if m["kind"] == "suspension" {
				return m["id"].(float64), 0
			}
		}
		t.Fatal("no suspension entry on standing record")
		return 0, 0
	}
	entryA, _ := standingOf(tokA)
	entryB, _ := standingOf(tokB)

	// Appeal without a link -> 400; appeal linking SOMEONE ELSE's
	// entry -> 400.
	if code, _ := c.do("POST", "/api/tickets", tokA, map[string]any{
		"subject": "Appeal my suspension", "category": "suspension_appeal", "body": "please"}); code != 400 {
		t.Fatalf("appeal without standing link = %d, want 400", code)
	}
	if code, _ := c.do("POST", "/api/tickets", tokA, map[string]any{
		"subject": "Appeal my suspension", "category": "suspension_appeal", "standing_entry_id": entryB, "body": "please"}); code != 400 {
		t.Fatalf("appeal with foreign standing entry = %d, want 400", code)
	}
	// The real appeal — filed WHILE suspended (ticket creation must
	// not be suspension-gated, or appeals would be impossible).
	code, tk := c.do("POST", "/api/tickets", tokA, map[string]any{
		"subject": "Appeal my suspension", "category": "suspension_appeal",
		"standing_entry_id": entryA, "body": "The oversize create was a typo, not probing."})
	if code != 201 {
		t.Fatalf("appeal create while suspended = %d (%v)", code, tk)
	}
	if tk["standing_entry_id"].(float64) != entryA {
		t.Fatalf("appeal standing link = %v, want %v", tk["standing_entry_id"], entryA)
	}
	if code, _ := c.do("POST", "/api/tickets/"+tk["id"].(string)+"/reply", tokA, map[string]string{"body": "Adding detail while suspended."}); code != 200 {
		t.Fatalf("reply while suspended = %d, want 200", code)
	}

	// Admin restores A through the console lift (the shared
	// enforcement primitive) and the suspension is gone.
	if code, out := c.do("POST", "/api/admin/accounts/"+idA+"/lift", adminTok, nil); code != 200 {
		t.Fatalf("admin lift = %d %v", code, out)
	}
	if code, out := c.do("GET", "/api/pool", tokA, nil); code != 200 || out["suspension"] != nil {
		t.Fatalf("pool after lift = %d %v, want no suspension", code, out)
	}
	if code, _ := c.do("POST", "/api/admin/accounts/"+idA+"/lift", adminTok, nil); code != 404 {
		t.Fatalf("second lift = %d, want 404 (no active suspension)", code)
	}
	// B is still suspended — lifts are per-account.
	if code, out := c.do("GET", "/api/pool", tokB, nil); code != 200 || out["suspension"] == nil {
		t.Fatalf("B pool = %d %v, want still suspended", code, out)
	}
}

func TestAdminOverviewAndAuditViewer(t *testing.T) {
	c, _, _ := newHTTPTest(t)
	adminTok := p8AdminToken(t, c)
	tok1 := c.register("overview1")
	tok2 := c.register("overview2")
	id2 := p8MeID(t, c, tok2)

	// A workload + a grant + a ticket to look at.
	if code, out := c.do("POST", "/api/workloads", tok1, map[string]any{
		"name": "ov-ct", "kind": "container", "cpu_percent": 50, "ram_mb": 512, "disk_mb": 5120}); code != 201 {
		t.Fatalf("create workload = %d %v", code, out)
	}
	if code, out := c.do("POST", "/api/admin/ledger/grant", adminTok, map[string]any{
		"username": "overview1", "currency": "tokens", "amount": 42, "reason": "phase8 test grant", "idempotency_key": "p8-grant-1"}); code != 200 {
		t.Fatalf("grant = %d %v", code, out)
	}
	if code, _ := c.do("POST", "/api/tickets", tok1, map[string]any{
		"subject": "Overview ticket", "category": "general", "body": "hello admins"}); code != 201 {
		t.Fatalf("ticket = %d", code)
	}

	// Users are locked out of the console.
	if code, _ := c.do("GET", "/api/admin/overview", tok1, nil); code != 403 {
		t.Fatalf("user overview = %d, want 403", code)
	}
	code, ov := c.do("GET", "/api/admin/overview", adminTok, nil)
	if code != 200 {
		t.Fatalf("overview = %d %v", code, ov)
	}
	stats := ov["stats"].(map[string]any)
	if stats["accounts"].(float64) != 3 {
		t.Fatalf("stats.accounts = %v, want 3 (admin + 2 users)", stats["accounts"])
	}
	if stats["open_tickets"].(float64) != 1 {
		t.Fatalf("stats.open_tickets = %v, want 1", stats["open_tickets"])
	}
	if stats["workloads_by_kind"].(map[string]any)["container"].(float64) != 1 {
		t.Fatalf("workloads_by_kind = %v, want container:1", stats["workloads_by_kind"])
	}
	if stats["ledger_totals"].(map[string]any)["tokens"].(float64) != 42 {
		t.Fatalf("ledger_totals.tokens = %v, want 42", stats["ledger_totals"])
	}
	var row1 map[string]any
	for _, r := range ov["accounts"].([]any) {
		if r.(map[string]any)["username"] == "overview1" {
			row1 = r.(map[string]any)
		}
	}
	if row1 == nil {
		t.Fatal("overview1 row missing")
	}
	if row1["balances"].(map[string]any)["tokens"].(float64) != 42 {
		t.Fatalf("row balances = %v, want tokens 42", row1["balances"])
	}
	if row1["workloads"].(float64) != 1 || row1["open_tickets"].(float64) != 1 {
		t.Fatalf("row counts = workloads %v tickets %v, want 1/1", row1["workloads"], row1["open_tickets"])
	}
	if row1["pool"].(map[string]any)["used_cpu_percent"].(float64) != 50 {
		t.Fatalf("row pool used cpu = %v, want 50 (same read model as the user)", row1["pool"])
	}

	// Audit viewer: action prefix, account filter, date range.
	code, au := c.do("GET", "/api/admin/audit?action=ticket.", adminTok, nil)
	if code != 200 || len(au["audit"].([]any)) == 0 {
		t.Fatalf("audit action filter = %d %v", code, au)
	}
	for _, e := range au["audit"].([]any) {
		m := e.(map[string]any)
		if !strings.HasPrefix(m["action"].(string), "ticket.") {
			t.Fatalf("audit entry action = %v, want ticket.* prefix", m["action"])
		}
		if m["username"] != "overview1" {
			t.Fatalf("audit entry username = %v, want overview1 (joined)", m["username"])
		}
	}
	if code, au := c.do("GET", "/api/admin/audit?account=overview2", adminTok, nil); code != 200 {
		t.Fatalf("audit account filter = %d", code)
	} else {
		for _, e := range au["audit"].([]any) {
			if e.(map[string]any)["account_id"] != id2 {
				t.Fatalf("account filter leaked entry for %v", e.(map[string]any)["account_id"])
			}
		}
	}
	if code, au := c.do("GET", "/api/admin/audit?from=2999-01-01", adminTok, nil); code != 200 || len(au["audit"].([]any)) != 0 {
		t.Fatalf("audit future range = %d %v, want empty", code, au)
	}
	if code, _ := c.do("GET", "/api/admin/audit?from=not-a-date", adminTok, nil); code != 400 {
		t.Fatalf("audit bad date = %d, want 400", code)
	}
	if code, _ := c.do("GET", "/api/admin/audit", tok1, nil); code != 403 {
		t.Fatalf("user audit viewer = %d, want 403", code)
	}
}

func newRateLimitedClient(t *testing.T, authLimit, claimLimit int) *testClient {
	t.Helper()
	store, err := NewStore(filepath.Join(t.TempDir(), "rl.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	fc := NewFakeClock(time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC))
	svc := NewService(store, NewMockProvisioner(), fc)
	srv := NewServer(svc)
	srv.AuthRateLimit = authLimit
	srv.ClaimRateLimit = claimLimit
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return &testClient{t: t, base: ts.URL}
}

func TestRateLimitingAuthAndClaims(t *testing.T) {
	// Auth: 3 registrations per IP per minute, the 4th is a 429.
	c := newRateLimitedClient(t, 3, 100)
	for _, u := range []string{"rl1", "rl2", "rl3"} {
		if code, _ := c.do("POST", "/api/auth/register", "", map[string]string{"username": u, "password": "password-123"}); code != 201 {
			t.Fatalf("register %s = %d, want 201", u, code)
		}
	}
	code, out := c.do("POST", "/api/auth/register", "", map[string]string{"username": "rl4", "password": "password-123"})
	if code != 429 {
		t.Fatalf("4th register = %d %v, want 429", code, out)
	}

	// Claims: 2 per account per minute; a second account is unaffected.
	c2 := newRateLimitedClient(t, 100, 2)
	tokA := c2.register("claimrl1")
	tokB := c2.register("claimrl2")
	for i := 0; i < 2; i++ {
		if code, _ := c2.do("POST", "/api/claims/daily", tokA, nil); code != 200 {
			t.Fatalf("daily claim %d = %d, want 200", i, code)
		}
	}
	if code, _ := c2.do("POST", "/api/claims/daily", tokA, nil); code != 429 {
		t.Fatalf("3rd daily claim = %d, want 429", code)
	}
	if code, _ := c2.do("POST", "/api/claims/daily", tokB, nil); code != 200 {
		t.Fatalf("other account daily claim = %d, want 200 (per-account bucket)", code)
	}
}

func TestSecuritySurfacePhase8(t *testing.T) {
	c, svc, _ := newHTTPTest(t)
	userTok := c.register("secuser")

	// Every protected route rejects a missing token.
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/pool"}, {"GET", "/api/workloads"}, {"GET", "/api/wallet"},
		{"GET", "/api/standing"}, {"GET", "/api/tickets"}, {"GET", "/api/tickets/unread"},
		{"POST", "/api/tickets"}, {"GET", "/api/accounts/me"},
	} {
		if code, _ := c.do(tc.method, tc.path, "", nil); code != 401 {
			t.Fatalf("%s %s without token = %d, want 401", tc.method, tc.path, code)
		}
	}
	// Admin routes reject plain users.
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/admin/overview"}, {"GET", "/api/admin/audit"}, {"GET", "/api/admin/tickets"},
		{"POST", "/api/admin/ledger/grant"},
	} {
		if code, _ := c.do(tc.method, tc.path, userTok, nil); code != 403 {
			t.Fatalf("%s %s as user = %d, want 403", tc.method, tc.path, code)
		}
	}
	// The status page is public and aggregate-only.
	code, st := c.do("GET", "/api/status", "", nil)
	if code != 200 || st["status"] != "ok" {
		t.Fatalf("public status = %d %v, want 200 ok", code, st)
	}
	if _, leaked := st["accounts"]; leaked {
		t.Fatalf("public status leaks account data: %v", st)
	}

	// Credential storage: session tokens are stored ONLY as hashes,
	// passwords ONLY as argon2id salt$hash.
	raw, acc, err := svc.Login("secuser", "password-123")
	if err != nil {
		t.Fatal(err)
	}
	var storedHash string
	if err := svc.store.queryRow(`SELECT token_hash FROM sessions WHERE account_id=?`, acc.ID).Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	if storedHash == raw || storedHash == "" {
		t.Fatal("session token stored raw (or missing)")
	}
	var pwHash string
	if err := svc.store.queryRow(`SELECT password_hash FROM accounts WHERE id=?`, acc.ID).Scan(&pwHash); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(pwHash, "password-123") || !strings.Contains(pwHash, "$") {
		t.Fatalf("password storage looks wrong: %q", pwHash)
	}
}

// TestE2EJourneyPhase8 is the scripted cold user journey (Plan v2
// §15 Phase 8 gate, automated form): fresh stack, register -> daily
// claim -> limit refusal -> membership -> one workload of each kind
// -> Funds top-up via the signed fake-provider webhook -> paid
// workload -> paid snapshot -> support ticket -> admin resolves.
// Run with -v to see the recorded step log.
func TestE2EJourneyPhase8(t *testing.T) {
	c, svc, _ := newHTTPTest(t)
	step := 0
	log := func(format string, args ...any) {
		step++
		t.Logf("journey step %d: %s", step, fmt.Sprintf(format, args...))
	}
	must := func(code int, want int, what string, out map[string]any) {
		t.Helper()
		if code != want {
			t.Fatalf("%s = %d, want %d (%v)", what, code, want, out)
		}
	}

	// 1. Register.
	code, reg := c.do("POST", "/api/auth/register", "", map[string]string{"username": "journey", "password": "password-123"})
	must(code, 201, "register", reg)
	tok := reg["token"].(string)
	log("registered, starter pool granted")

	// 2. Daily claim.
	code, daily := c.do("POST", "/api/claims/daily", tok, nil)
	must(code, 200, "daily claim", daily)
	log("daily claim paid %v token(s)", daily["daily"].(map[string]any)["amount"])

	// 3. Limit refusal (the plan's abuse-drill echo, automated form).
	code, over := c.do("POST", "/api/workloads", tok, map[string]any{
		"name": "too-big", "kind": "container", "cpu_percent": 200, "ram_mb": 1024, "disk_mb": 1024})
	if code != 409 {
		t.Fatalf("oversize create = %d, want 409 (%v)", code, over)
	}
	log("oversize create refused with 409 (pool limit enforced)")

	// 4. Admin grants tokens; user buys Plus.
	adminTok := p8AdminToken(t, c)
	code, grant := c.do("POST", "/api/admin/ledger/grant", adminTok, map[string]any{
		"username": "journey", "currency": "tokens", "amount": 100, "reason": "journey grant", "idempotency_key": "e2e-grant-1"})
	must(code, 200, "admin grant", grant)
	code, buy := c.do("POST", "/api/membership/buy", tok, map[string]any{
		"tier": "plus", "auto_renew": false, "idempotency_key": "e2e-plus-1"})
	must(code, 200, "buy Plus", buy)
	if buy["membership"].(map[string]any)["tier"] != "plus" {
		t.Fatalf("membership after buy = %v, want plus", buy["membership"])
	}
	log("Plus membership bought with Tokens")

	// 5. One workload of each kind (mock driver; Plus pool applies).
	create := func(name, kind string, extra map[string]any) map[string]any {
		body := map[string]any{"name": name, "kind": kind, "cpu_percent": 25, "ram_mb": 256, "disk_mb": 2560}
		for k, v := range extra {
			body[k] = v
		}
		code, out := c.do("POST", "/api/workloads", tok, body)
		must(code, 201, "create "+kind, out)
		return out
	}
	game := create("journey-game", "game", map[string]any{"template_id": "minecraft-paper", "cpu_percent": 50, "ram_mb": 512, "disk_mb": 2048})
	ct := create("journey-ct", "container", nil)
	vm := create("journey-vm", "vm", nil)
	log("created game %s, container %s, vm %s", game["id"], ct["id"], vm["id"])

	// 6. Funds top-up through the signed fake-provider webhook.
	code, top := c.do("POST", "/api/wallet/topup", tok, map[string]any{"amount_cents": 1000})
	must(code, 201, "topup checkout", top)
	ref := top["payment"].(map[string]any)["provider_ref"].(string)
	payload := `{"payment_id":"pay_e2e_1","status":"paid"}`
	sig := FakePaymentProvider{}.Sign(ref, []byte(payload))
	code, wh := c.do("POST", "/api/providers/fake-pay/webhook", "", map[string]string{
		"ref": ref, "payload": payload, "signature": sig})
	must(code, 200, "topup webhook", wh)
	funds := func() float64 {
		_, wal := c.do("GET", "/api/wallet", tok, nil)
		return wal["balances"].(map[string]any)["funds"].(float64)
	}
	if got := funds(); got != 1000 {
		t.Fatalf("funds after top-up = %v, want 1000 (EUR 10 pack)", got)
	}
	_ = svc
	log("Funds topped up: EUR 10.00 via signed webhook (FAKE provider)")

	// 7. Paid dedicated workload (EUR 2/month floor price).
	code, paid := c.do("POST", "/api/workloads", tok, map[string]any{
		"name": "journey-dedicated", "kind": "container", "cpu_percent": 100, "ram_mb": 1024, "disk_mb": 10240, "paid": true})
	must(code, 201, "paid create", paid)
	if paid["price_cents"].(float64) != 200 {
		t.Fatalf("paid price = %v, want 200", paid["price_cents"])
	}
	if got := funds(); got != 800 {
		t.Fatalf("funds after paid create = %v, want 800", got)
	}
	log("paid dedicated workload created, first month charged (EUR 2.00)")

	// 8. Paid snapshot on the free container (EUR 0.50/month).
	code, snap := c.do("POST", "/api/workloads/"+ct["id"].(string)+"/snapshots", tok, map[string]any{
		"name": "journey-snap", "idempotency_key": "e2e-snap-1"})
	if code >= 300 {
		t.Fatalf("snapshot create = %d (%v)", code, snap)
	}
	if got := funds(); got != 750 {
		t.Fatalf("funds after snapshot = %v, want 750", got)
	}
	log("paid snapshot taken (EUR 0.50), Funds now EUR 7.50")

	// 9. Support ticket -> admin reply -> user reply -> resolved.
	code, tk := c.do("POST", "/api/tickets", tok, map[string]any{
		"subject": "Journey ticket", "category": "general", "body": "Everything works, just checking in."})
	must(code, 201, "ticket create", tk)
	tid := tk["id"].(string)
	code, queue := c.do("GET", "/api/admin/tickets?status=open", adminTok, nil)
	must(code, 200, "admin queue", queue)
	if len(queue["tickets"].([]any)) != 1 {
		t.Fatalf("admin queue = %v, want the journey ticket", queue)
	}
	code, rep := c.do("POST", "/api/tickets/"+tid+"/reply", adminTok, map[string]string{"body": "Glad to hear it."})
	must(code, 200, "admin reply", rep)
	code, rep2 := c.do("POST", "/api/tickets/"+tid+"/reply", tok, map[string]string{"body": "Thanks!"})
	must(code, 200, "user reply", rep2)
	code, fin := c.do("POST", "/api/tickets/"+tid+"/status", adminTok, map[string]string{"status": "resolved"})
	must(code, 200, "admin resolve", fin)
	if fin["status"] != "resolved" {
		t.Fatalf("final ticket status = %v, want resolved", fin["status"])
	}
	log("ticket threaded user<->admin and resolved")

	// 10. Public status page answers without a token.
	code, st := c.do("GET", "/api/status", "", nil)
	must(code, 200, "public status", st)
	log("public status ok: %v workloads total", st["workloads_total"])

	t.Logf("journey complete: %d steps, all assertions passed", step)
}
