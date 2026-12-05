package scp

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// ---------- config-backed helpers (hardening) ----------
// These replace the pre-hardening package constants on the live
// paths. The constants remain as seeded defaults + test surface.

func (s *Service) topupPacks() []int64 {
	if v, ok := s.cfgRaw("funds.pack_cents"); ok {
		var arr []int64
		if err := json.Unmarshal([]byte(v), &arr); err == nil && len(arr) > 0 {
			return arr
		}
	}
	return FundsTopupPacksEURCents
}

func (s *Service) priceTokens(tier string) (int64, bool) {
	switch tier {
	case "plus":
		return s.cfgI("membership.plus_price_tokens", PlusPriceTokens), true
	case "premium":
		return s.cfgI("membership.premium_price_tokens", PremiumPriceTokens), true
	}
	return 0, false
}

func (s *Service) priceEUR(tier string) (int64, bool) {
	switch tier {
	case "plus":
		return s.cfgI("membership.plus_price_eur_cents", PlusPriceEURCents), true
	case "premium":
		return s.cfgI("membership.premium_price_eur_cents", PremiumPriceEURCents), true
	}
	return 0, false
}

// tierBonus is the config-backed TierPoolBonus.
func (s *Service) tierBonus(tier string) (cpu, ramMB, diskMB int) {
	switch tier {
	case "plus":
		return int(s.cfgI("tier.plus_bonus_cpu", 50)), int(s.cfgI("tier.plus_bonus_ram_mb", 512)), int(s.cfgI("tier.plus_bonus_disk_mb", 5120))
	case "premium", "ultra":
		return int(s.cfgI("tier.premium_bonus_cpu", 100)), int(s.cfgI("tier.premium_bonus_ram_mb", 1024)), int(s.cfgI("tier.premium_bonus_disk_mb", 10240))
	}
	return 0, 0, 0
}

// storePrice is storePriceAt with the config escalation percent.
func (s *Service) storePrice(base int64, step int) int64 {
	pct := float64(s.cfgI("store.escalation_percent", 10)) / 100
	return int64(math.Ceil(float64(base) * math.Pow(1+pct, float64(step))))
}

// ---------- DB-backed store items ----------

const storeItemCols = `id, name, cpu_percent, ram_mb, disk_mb, base_price, cap_purchases, enabled`

type storeItemRow struct {
	StoreItem
	Enabled bool `json:"enabled"`
}

func (s *Service) listStoreItems() []StoreItem {
	s.ensureHarden()
	rows, err := s.store.query(`SELECT ` + storeItemCols + ` FROM store_items WHERE enabled=1 ORDER BY id`)
	if err != nil {
		return storeCatalogue
	}
	defer rows.Close()
	var out []StoreItem
	for rows.Next() {
		var it StoreItem
		var en int
		if err := rows.Scan(&it.ID, &it.Name, &it.CPUPercent, &it.RAMMB, &it.DiskMB, &it.BasePrice, &it.Cap, &en); err == nil {
			out = append(out, it)
		}
	}
	if len(out) == 0 {
		return storeCatalogue
	}
	return out
}

func (s *Service) storeItemDB(id string) (StoreItem, bool) {
	s.ensureHarden()
	var it StoreItem
	var en int
	err := s.store.queryRow(`SELECT `+storeItemCols+` FROM store_items WHERE id=?`, id).
		Scan(&it.ID, &it.Name, &it.CPUPercent, &it.RAMMB, &it.DiskMB, &it.BasePrice, &it.Cap, &en)
	if err == nil && en != 0 {
		return it, true
	}
	return storeItemByID(id)
}

// ListStoreItemsAdmin returns all items incl. disabled, for CRUD.
func (s *Service) ListStoreItemsAdmin() ([]storeItemRow, error) {
	s.ensureHarden()
	rows, err := s.store.query(`SELECT ` + storeItemCols + ` FROM store_items ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []storeItemRow{}
	for rows.Next() {
		var r storeItemRow
		var en int
		if err := rows.Scan(&r.ID, &r.Name, &r.CPUPercent, &r.RAMMB, &r.DiskMB, &r.BasePrice, &r.Cap, &en); err != nil {
			return nil, err
		}
		r.Enabled = en != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

func validateStoreItem(it *StoreItem, enabled bool) error {
	if !validRoleName(it.ID) {
		return fmt.Errorf("%w: item id must be 2-32 chars [a-z0-9_-]", ErrValidation)
	}
	if strings.TrimSpace(it.Name) == "" || len(it.Name) > 80 {
		return fmt.Errorf("%w: item name required (max 80)", ErrValidation)
	}
	if it.CPUPercent < 0 || it.RAMMB < 0 || it.DiskMB < 0 || (it.CPUPercent == 0 && it.RAMMB == 0 && it.DiskMB == 0) {
		return fmt.Errorf("%w: item must grant a positive amount of CPU, RAM or disk (and none may be negative)", ErrValidation)
	}
	if it.CPUPercent > 100000 || it.RAMMB > 1048576 || it.DiskMB > 10485760 {
		return fmt.Errorf("%w: item grant too large", ErrValidation)
	}
	if it.BasePrice < 0 || it.BasePrice > 1000000 {
		return fmt.Errorf("%w: base price must be between 0 and 1000000 credits", ErrValidation)
	}
	if it.Cap < 0 || it.Cap > 10000 {
		return fmt.Errorf("%w: purchase cap must be between 0 and 10000", ErrValidation)
	}
	return nil
}

func (s *Service) UpsertStoreItem(actor *Account, it StoreItem, enabled bool) (*storeItemRow, error) {
	s.ensureHarden()
	if err := validateStoreItem(&it, enabled); err != nil {
		return nil, err
	}
	now := fmtT(s.clock.Now())
	var before string
	var old StoreItem
	var oldEn int
	err := s.store.queryRow(`SELECT `+storeItemCols+` FROM store_items WHERE id=?`, it.ID).
		Scan(&old.ID, &old.Name, &old.CPUPercent, &old.RAMMB, &old.DiskMB, &old.BasePrice, &old.Cap, &oldEn)
	if err != nil {
		if _, err := s.store.exec(`INSERT INTO store_items(id, name, cpu_percent, ram_mb, disk_mb, base_price, cap_purchases, enabled, created_at, updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?)`, it.ID, it.Name, it.CPUPercent, it.RAMMB, it.DiskMB, it.BasePrice, it.Cap, boolInt(enabled), now, now); err != nil {
			return nil, err
		}
		s.audit(actor.ID, actor.ID, "store_item.create", fmt.Sprintf("store item %s created; base_price: 0 → %d", it.ID, it.BasePrice))
	} else {
		before = fmt.Sprintf("base_price: %d → %d; cap: %d → %d; enabled: %v → %v", old.BasePrice, it.BasePrice, old.Cap, it.Cap, oldEn != 0, enabled)
		if _, err := s.store.exec(`UPDATE store_items SET name=?, cpu_percent=?, ram_mb=?, disk_mb=?, base_price=?, cap_purchases=?, enabled=?, updated_at=? WHERE id=?`,
			it.Name, it.CPUPercent, it.RAMMB, it.DiskMB, it.BasePrice, it.Cap, boolInt(enabled), now, it.ID); err != nil {
			return nil, err
		}
		s.audit(actor.ID, actor.ID, "store_item.update", "store item "+it.ID+"; "+before)
	}
	return &storeItemRow{StoreItem: it, Enabled: enabled}, nil
}

// DeleteStoreItem refuses items with purchase history (the pool is
// derived from purchase rows; deleting the item would strand them).
func (s *Service) DeleteStoreItem(actor *Account, id string) error {
	s.ensureHarden()
	var n int
	if err := s.store.queryRow(`SELECT COUNT(*) FROM store_purchases WHERE item_id=?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w: store item %q has %d purchase(s); disable it instead of deleting", ErrValidation, id, n)
	}
	res, err := s.store.exec(`DELETE FROM store_items WHERE id=?`, id)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return ErrNotFound
	}
	s.audit(actor.ID, actor.ID, "store_item.delete", "store item "+id+" deleted")
	return nil
}

// ---------- DB-backed template catalogues ----------

func (s *Service) gameTemplates() []Template {
	s.ensureHarden()
	rows, err := s.store.query(`SELECT id, name, description, image, container_ports, env, min_cpu, min_ram_mb, min_disk_mb, def_cpu, def_ram_mb, def_disk_mb FROM tpl_game WHERE enabled=1 ORDER BY id`)
	if err != nil {
		return Templates()
	}
	defer rows.Close()
	var out []Template
	for rows.Next() {
		var t Template
		var ports, env string
		if err := rows.Scan(&t.ID, &t.Name, &t.Description, &t.Image, &ports, &env, &t.MinCPUPercent, &t.MinRAMMB, &t.MinDiskMB, &t.DefaultCPU, &t.DefaultRAMMB, &t.DefaultDiskMB); err == nil {
			t.Category = gameTemplateCategory(t.ID)
			_ = json.Unmarshal([]byte(ports), &t.ContainerPorts)
			_ = json.Unmarshal([]byte(env), &t.Env)
			if t.ContainerPorts == nil {
				t.ContainerPorts = []int{}
			}
			if t.Env == nil {
				t.Env = map[string]string{}
			}
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return Templates()
	}
	return out
}

func (s *Service) gameTemplateByID(id string) (Template, bool) {
	for _, t := range s.gameTemplates() {
		if t.ID == id {
			return t, true
		}
	}
	return Template{}, false
}

func (s *Service) vmTemplates() []VMTemplate {
	s.ensureHarden()
	rows, err := s.store.query(`SELECT id, name, description, os_type, template_vmid, disk_mb, min_cpu, min_ram_mb, min_disk_mb, def_cpu, def_ram_mb, def_disk_mb FROM tpl_vm WHERE enabled=1 ORDER BY id`)
	if err != nil {
		return VMTemplates()
	}
	defer rows.Close()
	var out []VMTemplate
	for rows.Next() {
		var t VMTemplate
		if err := rows.Scan(&t.ID, &t.Name, &t.Description, &t.OSType, &t.TemplateVMID, &t.DiskMB, &t.MinCPUPercent, &t.MinRAMMB, &t.MinDiskMB, &t.DefaultCPU, &t.DefaultRAMMB, &t.DefaultDiskMB); err == nil {
			t.Category = "machines"
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return VMTemplates()
	}
	return out
}

func (s *Service) vmTemplateByID(id string) (VMTemplate, bool) {
	for _, t := range s.vmTemplates() {
		if t.ID == id {
			return t, true
		}
	}
	return VMTemplate{}, false
}

type GameTemplateEntry struct {
	Template
	Enabled bool `json:"enabled"`
}

type VMTemplateEntry struct {
	VMTemplate
	Enabled bool `json:"enabled"`
}

func (s *Service) listGameTemplateEntries() ([]GameTemplateEntry, error) {
	s.ensureHarden()
	rows, err := s.store.query(`SELECT id, name, description, image, container_ports, env, min_cpu, min_ram_mb, min_disk_mb, def_cpu, def_ram_mb, def_disk_mb, enabled FROM tpl_game ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GameTemplateEntry{}
	for rows.Next() {
		var e GameTemplateEntry
		var ports, env string
		var en int
		if err := rows.Scan(&e.ID, &e.Name, &e.Description, &e.Image, &ports, &env, &e.MinCPUPercent, &e.MinRAMMB, &e.MinDiskMB, &e.DefaultCPU, &e.DefaultRAMMB, &e.DefaultDiskMB, &en); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(ports), &e.ContainerPorts)
		_ = json.Unmarshal([]byte(env), &e.Env)
		e.Enabled = en != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Service) listVMTemplateEntries() ([]VMTemplateEntry, error) {
	s.ensureHarden()
	rows, err := s.store.query(`SELECT id, name, description, os_type, template_vmid, disk_mb, min_cpu, min_ram_mb, min_disk_mb, def_cpu, def_ram_mb, def_disk_mb, enabled FROM tpl_vm ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VMTemplateEntry{}
	for rows.Next() {
		var e VMTemplateEntry
		var en int
		if err := rows.Scan(&e.ID, &e.Name, &e.Description, &e.OSType, &e.TemplateVMID, &e.DiskMB, &e.MinCPUPercent, &e.MinRAMMB, &e.MinDiskMB, &e.DefaultCPU, &e.DefaultRAMMB, &e.DefaultDiskMB, &en); err != nil {
			return nil, err
		}
		e.Enabled = en != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

func validateGameTemplate(t *Template) error {
	if !validRoleName(t.ID) {
		return fmt.Errorf("%w: template id must be 2-32 chars [a-z0-9_-]", ErrValidation)
	}
	if strings.TrimSpace(t.Name) == "" || len(t.Name) > 80 {
		return fmt.Errorf("%w: template name required (max 80)", ErrValidation)
	}
	if strings.TrimSpace(t.Image) == "" || len(t.Image) > 200 {
		return fmt.Errorf("%w: template image required (max 200)", ErrValidation)
	}
	for _, p := range t.ContainerPorts {
		if p < 1 || p > 65535 {
			return fmt.Errorf("%w: container port %d out of range", ErrValidation, p)
		}
	}
	if t.MinCPUPercent < 0 || t.MinRAMMB < 0 || t.MinDiskMB < 0 || t.DefaultCPU < t.MinCPUPercent || t.DefaultRAMMB < t.MinRAMMB || t.DefaultDiskMB < t.MinDiskMB {
		return fmt.Errorf("%w: template defaults must be >= minimums and minimums >= 0", ErrValidation)
	}
	if t.DefaultCPU > 1000 || t.DefaultRAMMB > 65536 || t.DefaultDiskMB > 102400 {
		return fmt.Errorf("%w: template defaults exceed platform size ceilings", ErrValidation)
	}
	return nil
}

func (s *Service) UpsertGameTemplate(actor *Account, t Template, enabled bool) error {
	s.ensureHarden()
	if err := validateGameTemplate(&t); err != nil {
		return err
	}
	now := fmtT(s.clock.Now())
	ports, _ := json.Marshal(t.ContainerPorts)
	env, _ := json.Marshal(t.Env)
	var exists int
	_ = s.store.queryRow(`SELECT COUNT(*) FROM tpl_game WHERE id=?`, t.ID).Scan(&exists)
	if exists == 0 {
		if _, err := s.store.exec(`INSERT INTO tpl_game(id, name, description, image, container_ports, env, min_cpu, min_ram_mb, min_disk_mb, def_cpu, def_ram_mb, def_disk_mb, enabled, created_at, updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, t.ID, t.Name, t.Description, t.Image, string(ports), string(env),
			t.MinCPUPercent, t.MinRAMMB, t.MinDiskMB, t.DefaultCPU, t.DefaultRAMMB, t.DefaultDiskMB, boolInt(enabled), now, now); err != nil {
			return err
		}
		s.audit(actor.ID, actor.ID, "template.create", fmt.Sprintf("game template %s created; image: %s", t.ID, t.Image))
		return nil
	}
	if _, err := s.store.exec(`UPDATE tpl_game SET name=?, description=?, image=?, container_ports=?, env=?, min_cpu=?, min_ram_mb=?, min_disk_mb=?, def_cpu=?, def_ram_mb=?, def_disk_mb=?, enabled=?, updated_at=? WHERE id=?`,
		t.Name, t.Description, t.Image, string(ports), string(env), t.MinCPUPercent, t.MinRAMMB, t.MinDiskMB, t.DefaultCPU, t.DefaultRAMMB, t.DefaultDiskMB, boolInt(enabled), now, t.ID); err != nil {
		return err
	}
	s.audit(actor.ID, actor.ID, "template.update", fmt.Sprintf("game template %s updated; image: → %s", t.ID, t.Image))
	return nil
}

func (s *Service) DeleteGameTemplate(actor *Account, id string) error {
	s.ensureHarden()
	var n int
	if err := s.store.queryRow(`SELECT COUNT(*) FROM workloads WHERE template_id=?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w: template %q is used by %d workload(s); disable it instead", ErrValidation, id, n)
	}
	res, err := s.store.exec(`DELETE FROM tpl_game WHERE id=?`, id)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return ErrNotFound
	}
	s.audit(actor.ID, actor.ID, "template.delete", "game template "+id+" deleted")
	return nil
}

func validateVMTemplate(t *VMTemplate) error {
	if !validRoleName(t.ID) {
		return fmt.Errorf("%w: template id must be 2-32 chars [a-z0-9_-]", ErrValidation)
	}
	if strings.TrimSpace(t.Name) == "" || len(t.Name) > 80 {
		return fmt.Errorf("%w: template name required (max 80)", ErrValidation)
	}
	if t.TemplateVMID < 0 || t.TemplateVMID > 999999999 {
		return fmt.Errorf("%w: template_vmid out of range", ErrValidation)
	}
	if t.MinCPUPercent < 0 || t.MinRAMMB < 0 || t.MinDiskMB < 0 || t.DefaultCPU < t.MinCPUPercent || t.DefaultRAMMB < t.MinRAMMB || t.DefaultDiskMB < t.MinDiskMB || t.DiskMB < 0 || t.DefaultDiskMB < t.DiskMB && t.DiskMB > 0 {
		return fmt.Errorf("%w: VM template defaults must be >= minimums and >= the baked disk size", ErrValidation)
	}
	return nil
}

func (s *Service) UpsertVMTemplate(actor *Account, t VMTemplate, enabled bool) error {
	s.ensureHarden()
	if err := validateVMTemplate(&t); err != nil {
		return err
	}
	now := fmtT(s.clock.Now())
	var exists int
	_ = s.store.queryRow(`SELECT COUNT(*) FROM tpl_vm WHERE id=?`, t.ID).Scan(&exists)
	if exists == 0 {
		if _, err := s.store.exec(`INSERT INTO tpl_vm(id, name, description, os_type, template_vmid, disk_mb, min_cpu, min_ram_mb, min_disk_mb, def_cpu, def_ram_mb, def_disk_mb, enabled, created_at, updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, t.ID, t.Name, t.Description, t.OSType, t.TemplateVMID, t.DiskMB,
			t.MinCPUPercent, t.MinRAMMB, t.MinDiskMB, t.DefaultCPU, t.DefaultRAMMB, t.DefaultDiskMB, boolInt(enabled), now, now); err != nil {
			return err
		}
		s.audit(actor.ID, actor.ID, "vm_template.create", fmt.Sprintf("VM template %s created; template_vmid: 0 → %d", t.ID, t.TemplateVMID))
		return nil
	}
	if _, err := s.store.exec(`UPDATE tpl_vm SET name=?, description=?, os_type=?, template_vmid=?, disk_mb=?, min_cpu=?, min_ram_mb=?, min_disk_mb=?, def_cpu=?, def_ram_mb=?, def_disk_mb=?, enabled=?, updated_at=? WHERE id=?`,
		t.Name, t.Description, t.OSType, t.TemplateVMID, t.DiskMB, t.MinCPUPercent, t.MinRAMMB, t.MinDiskMB, t.DefaultCPU, t.DefaultRAMMB, t.DefaultDiskMB, boolInt(enabled), now, t.ID); err != nil {
		return err
	}
	s.audit(actor.ID, actor.ID, "vm_template.update", fmt.Sprintf("VM template %s updated; template_vmid: → %d", t.ID, t.TemplateVMID))
	return nil
}

func (s *Service) DeleteVMTemplate(actor *Account, id string) error {
	s.ensureHarden()
	var n int
	if err := s.store.queryRow(`SELECT COUNT(*) FROM workloads WHERE template_id=?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w: VM template %q is used by %d workload(s); disable it instead", ErrValidation, id, n)
	}
	res, err := s.store.exec(`DELETE FROM tpl_vm WHERE id=?`, id)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return ErrNotFound
	}
	s.audit(actor.ID, actor.ID, "vm_template.delete", "VM template "+id+" deleted")
	return nil
}

// ---------- Token -> Credit conversion (owner decision 2026-12-05) ----------

type ConversionResult struct {
	TokensSpent   int64 `json:"tokens_spent"`
	CreditsGained int64 `json:"credits_gained"`
	Ratio         int64 `json:"ratio"`
	Replayed      bool  `json:"replayed"`
}

// ConvertTokensToCredits swaps Tokens for Credits at the config
// ratio (default 10:1), in whole multiples of the ratio only. The
// dual-ledger post happens inside the service write lock and both
// entries share one idempotency stem, so a replay can never
// double-convert.
func (s *Service) ConvertTokensToCredits(a *Account, tokens int64, idemKey string) (*ConversionResult, error) {
	ratio := s.cfgI("conversion.tokens_per_credit", 10)
	if ratio < 1 {
		ratio = 1
	}
	if tokens <= 0 || tokens%ratio != 0 {
		return nil, fmt.Errorf("%w: convert in multiples of %d tokens (ratio %d:1)", ErrValidation, ratio, ratio)
	}
	if idemKey == "" || len(idemKey) > 128 {
		return nil, fmt.Errorf("%w: idempotency_key required (max 128)", ErrValidation)
	}
	if err := s.requireNotSuspended(a.ID); err != nil {
		return nil, err
	}
	credits := tokens / ratio
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	stem := "convert:" + idemKey
	// Replay? The token-spend entry with this stem already exists.
	// Return the STORED amounts — a replay with a different amount
	// must not be told it converted what it did not.
	var spent int64
	err := s.store.queryRow(`SELECT amount FROM ledger_entries WHERE account_id=? AND currency='tokens' AND idempotency_key=?`,
		a.ID, stem).Scan(&spent)
	if err == nil {
		var gained int64
		_ = s.store.queryRow(`SELECT amount FROM ledger_entries WHERE account_id=? AND currency='credits' AND idempotency_key=?`,
			a.ID, stem).Scan(&gained)
		return &ConversionResult{TokensSpent: -spent, CreditsGained: gained, Ratio: ratio, Replayed: true}, nil
	}
	if _, _, err := s.ledgerPostLocked(a.ID, a.ID, "tokens", -tokens,
		fmt.Sprintf("convert tokens to credits (%d:1)", ratio), stem); err != nil {
		return nil, err
	}
	if _, _, err := s.ledgerPostLocked(a.ID, a.ID, "credits", credits,
		fmt.Sprintf("convert tokens to credits (%d:1)", ratio), stem); err != nil {
		return nil, err
	}
	s.audit(a.ID, a.ID, "wallet.convert", fmt.Sprintf("tokens: -%d; credits: +%d (ratio %d:1)", tokens, credits, ratio))
	return &ConversionResult{TokensSpent: tokens, CreditsGained: credits, Ratio: ratio}, nil
}

// ---------- workload resize (the missing UPDATE) ----------

// Resizer is the optional driver capability for live config updates.
type Resizer interface {
	Resize(providerID string, cpuPercent, ramMB, diskMB int) error
}

type ResizeRequest struct {
	Name       *string `json:"name,omitempty"`
	CPUPercent *int    `json:"cpu_percent,omitempty"`
	RAMMB      *int    `json:"ram_mb,omitempty"`
	DiskMB     *int    `json:"disk_mb,omitempty"`
}

// ResizeWorkload changes a workload's reservation (and optionally
// its name). Pool accounting is re-checked with the VM multiplier;
// template minimums still apply; a running workload is resized live
// only when its driver implements Resizer — otherwise the caller
// gets an honest error telling them to stop it first. Paid workloads
// re-price from the config rates for the next renewal.
func (s *Service) ResizeWorkload(a *Account, id string, req ResizeRequest) (*Workload, error) {
	if err := s.requireNotSuspended(a.ID); err != nil {
		return nil, err
	}
	w, err := s.workloadByID(id)
	if err != nil || w.AccountID != a.ID {
		return nil, ErrNotFound
	}
	cpu, ram, disk := w.CPUPercent, w.RAMMB, w.DiskMB
	if req.CPUPercent != nil {
		cpu = *req.CPUPercent
	}
	if req.RAMMB != nil {
		ram = *req.RAMMB
	}
	if req.DiskMB != nil {
		disk = *req.DiskMB
	}
	if cpu <= 0 || cpu > 1000 || ram <= 0 || ram > 65536 || disk <= 0 || disk > 102400 {
		return nil, fmt.Errorf("%w: size out of allowed range", ErrValidation)
	}
	// Altare Part B: strict caps bind resizes exactly like creates.
	if err := s.validateStrictCaps(w.Kind, cpu, ram, disk); err != nil {
		return nil, err
	}
	if req.Name != nil && (len(*req.Name) < 1 || len(*req.Name) > 64) {
		return nil, fmt.Errorf("%w: name must be 1-64 chars", ErrValidation)
	}
	// Template minimums still bind after a resize.
	if w.TemplateID != "" {
		switch w.Kind {
		case "container":
			if t, ok := s.osTemplateByID(w.TemplateID); ok {
				if err := t.validateSizes(cpu, ram, disk); err != nil {
					return nil, err
				}
			}
		case "game":
			if t, ok := s.gameTemplateByID(w.TemplateID); ok {
				if err := t.validateSizes(cpu, ram, disk); err != nil {
					return nil, err
				}
			}
		case "vm":
			if t, ok := s.vmTemplateByID(w.TemplateID); ok {
				if err := t.validateSizes(cpu, ram, disk); err != nil {
					return nil, err
				}
			}
		}
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	// Pool re-check (free workloads only): swap old cost for new cost.
	if !w.Paid {
		pool, err := s.PoolFor(a)
		if err != nil {
			return nil, err
		}
		probe := &Workload{Kind: w.Kind, CPUPercent: cpu, RAMMB: ram, DiskMB: disk}
		nc, nr, nd := probe.Cost()
		oc, orr, od := w.Cost()
		switch {
		case pool.UsedCPU-oc+nc > pool.TotalCPU:
			return nil, &OverAllocError{Dimension: "cpu"}
		case pool.UsedRAMMB-orr+nr > pool.TotalRAMMB:
			return nil, &OverAllocError{Dimension: "ram"}
		case pool.UsedDiskMB-od+nd > pool.TotalDiskMB:
			return nil, &OverAllocError{Dimension: "disk"}
		}
	}
	// Live driver resize: only when running AND the driver supports it.
	if w.State == "running" && (cpu != w.CPUPercent || ram != w.RAMMB || disk != w.DiskMB) {
		prov := s.provFor(w)
		rs, ok := prov.(Resizer)
		if !ok {
			return nil, fmt.Errorf("%w: driver %q cannot resize a running workload; stop it first, then resize", ErrValidation, w.Driver)
		}
		if err := rs.Resize(w.ProviderID, cpu, ram, disk); err != nil {
			return nil, err
		}
	}
	before := fmt.Sprintf("cpu=%d%% ram=%dMB disk=%dMB", w.CPUPercent, w.RAMMB, w.DiskMB)
	w.CPUPercent, w.RAMMB, w.DiskMB = cpu, ram, disk
	if req.Name != nil {
		w.Name = *req.Name
	}
	if w.Paid {
		if p, err := s.paidPrice(cpu, ram, disk); err == nil {
			w.PriceCents = p
		}
	}
	w.UpdatedAt = s.clock.Now()
	if _, err := s.store.exec(`UPDATE workloads SET name=?, cpu_percent=?, ram_mb=?, disk_mb=?, price_cents=?, updated_at=? WHERE id=?`,
		w.Name, w.CPUPercent, w.RAMMB, w.DiskMB, w.PriceCents, fmtT(w.UpdatedAt), w.ID); err != nil {
		return nil, err
	}
	s.audit(a.ID, a.ID, "workload.resize",
		fmt.Sprintf("workload %s resized; size: %s → cpu=%d%% ram=%dMB disk=%dMB", w.ID, before, cpu, ram, disk))
	return s.workloadByID(id)
}
