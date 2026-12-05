package scp

import (
	"fmt"
	"strings"
)

// ---------- sandbox OS catalogue (Design4) ----------
// Containers ("sandboxes") get a real OS catalogue, the way Altare
// offers OS images for its sandboxes: each entry is one operating
// system with the image reference for BOTH engine paths —
//
//   - LXCTemplate: the Proxmox vztmpl file the LXC driver passes as
//     `ostemplate` on create (e.g. "local:vztmpl/debian-13-…"). The
//     file must exist in the node's template storage; the names
//     below follow the upstream Proxmox template naming so an
//     operator can fetch them with `pveam download`.
//   - DockerImage: the equivalent OCI image reference, stored on
//     the workload as its image and used wherever a container is
//     described by image (mock driver, panel display). Containers
//     never run on the Docker agent path today (agent = game kind),
//     so this ref is the honest OCI equivalent of the same OS, not
//     a second runtime path.
//
// Entries are DATA: seeded into tpl_os on first use, admin-editable
// through the same CRUD surface as the game/VM catalogues.

type OSTemplate struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	Family        string `json:"family"` // debian | ubuntu | alpine | fedora | rhel | arch
	LXCTemplate   string `json:"lxc_template"`
	DockerImage   string `json:"docker_image"`
	MinCPUPercent int    `json:"min_cpu_percent"`
	MinRAMMB      int    `json:"min_ram_mb"`
	MinDiskMB     int    `json:"min_disk_mb"`
	DefaultCPU    int    `json:"default_cpu_percent"`
	DefaultRAMMB  int    `json:"default_ram_mb"`
	DefaultDiskMB int    `json:"default_disk_mb"`
	// Category groups the entry in the create wizard; OS entries
	// always live on the Sandboxes rail.
	Category string `json:"category,omitempty"`
}

var osTemplateCatalogue = []OSTemplate{
	{
		ID: "os-debian-13", Name: "Debian 13",
		Description:   "Debian 13 (Trixie) — the current stable release.",
		Family:        "debian",
		LXCTemplate:   "local:vztmpl/debian-13-standard_13.1-1_amd64.tar.zst",
		DockerImage:   "debian:13",
		MinCPUPercent: 25, MinRAMMB: 512, MinDiskMB: 2048,
		DefaultCPU: 50, DefaultRAMMB: 512, DefaultDiskMB: 4096,
	},
	{
		ID: "os-debian-12", Name: "Debian 12",
		Description:   "Debian 12 (Bookworm) — the previous stable release.",
		Family:        "debian",
		LXCTemplate:   "local:vztmpl/debian-12-standard_12.7-1_amd64.tar.zst",
		DockerImage:   "debian:12",
		MinCPUPercent: 25, MinRAMMB: 512, MinDiskMB: 2048,
		DefaultCPU: 50, DefaultRAMMB: 512, DefaultDiskMB: 4096,
	},
	{
		ID: "os-ubuntu-2404", Name: "Ubuntu 24.04",
		Description:   "Ubuntu 24.04 LTS (Noble).",
		Family:        "ubuntu",
		LXCTemplate:   "local:vztmpl/ubuntu-24.04-standard_24.04-2_amd64.tar.zst",
		DockerImage:   "ubuntu:24.04",
		MinCPUPercent: 25, MinRAMMB: 512, MinDiskMB: 2048,
		DefaultCPU: 50, DefaultRAMMB: 512, DefaultDiskMB: 4096,
	},
	{
		ID: "os-ubuntu-2204", Name: "Ubuntu 22.04",
		Description:   "Ubuntu 22.04 LTS (Jammy).",
		Family:        "ubuntu",
		LXCTemplate:   "local:vztmpl/ubuntu-22.04-standard_22.04-1_amd64.tar.zst",
		DockerImage:   "ubuntu:22.04",
		MinCPUPercent: 25, MinRAMMB: 512, MinDiskMB: 2048,
		DefaultCPU: 50, DefaultRAMMB: 512, DefaultDiskMB: 4096,
	},
	{
		ID: "os-alpine-321", Name: "Alpine 3.21",
		Description:   "Alpine Linux 3.21 — minimal musl-based image, the smallest sandbox.",
		Family:        "alpine",
		LXCTemplate:   "local:vztmpl/alpine-3.21-default_20241217_amd64.tar.xz",
		DockerImage:   "alpine:3.21",
		MinCPUPercent: 25, MinRAMMB: 256, MinDiskMB: 1024,
		DefaultCPU: 25, DefaultRAMMB: 512, DefaultDiskMB: 2048,
	},
	{
		ID: "os-fedora-41", Name: "Fedora 41",
		Description:   "Fedora 41 — current Fedora release (operator-provided LXC template).",
		Family:        "fedora",
		LXCTemplate:   "local:vztmpl/fedora-41-default_20241104_amd64.tar.xz",
		DockerImage:   "fedora:41",
		MinCPUPercent: 25, MinRAMMB: 512, MinDiskMB: 2048,
		DefaultCPU: 50, DefaultRAMMB: 512, DefaultDiskMB: 4096,
	},
	{
		ID: "os-rocky-9", Name: "Rocky Linux 9",
		Description:   "Rocky Linux 9 — RHEL-compatible community enterprise Linux.",
		Family:        "rhel",
		LXCTemplate:   "local:vztmpl/rockylinux-9-default_20240912_amd64.tar.xz",
		DockerImage:   "rockylinux:9",
		MinCPUPercent: 25, MinRAMMB: 512, MinDiskMB: 2048,
		DefaultCPU: 50, DefaultRAMMB: 512, DefaultDiskMB: 4096,
	},
	{
		ID: "os-almalinux-10", Name: "AlmaLinux 10",
		Description:   "AlmaLinux 10 — RHEL-compatible community enterprise Linux.",
		Family:        "rhel",
		LXCTemplate:   "local:vztmpl/almalinux-10-default_20250128_amd64.tar.xz",
		DockerImage:   "almalinux:10",
		MinCPUPercent: 25, MinRAMMB: 512, MinDiskMB: 2048,
		DefaultCPU: 50, DefaultRAMMB: 512, DefaultDiskMB: 4096,
	},
	{
		ID: "os-arch", Name: "Arch Linux",
		Description:   "Arch Linux (rolling) — base container template.",
		Family:        "arch",
		LXCTemplate:   "local:vztmpl/archlinux-base_20250204-1_amd64.tar.zst",
		DockerImage:   "archlinux:latest",
		MinCPUPercent: 25, MinRAMMB: 512, MinDiskMB: 2048,
		DefaultCPU: 50, DefaultRAMMB: 512, DefaultDiskMB: 4096,
	},
}

// OSTemplates returns the built-in catalogue (a copy).
func OSTemplates() []OSTemplate {
	out := make([]OSTemplate, len(osTemplateCatalogue))
	copy(out, osTemplateCatalogue)
	for i := range out {
		out[i].Category = "sandboxes"
	}
	return out
}

// validateSizes mirrors Template.validateSizes for OS entries.
func (t OSTemplate) validateSizes(cpu, ram, disk int) error {
	if cpu < t.MinCPUPercent || ram < t.MinRAMMB || disk < t.MinDiskMB {
		return fmt.Errorf("%w: OS template %s requires at least cpu=%d%% ram=%dMB disk=%dMB",
			ErrValidation, t.ID, t.MinCPUPercent, t.MinRAMMB, t.MinDiskMB)
	}
	return nil
}

// ---------- DB-backed catalogue (tpl_os) ----------

func (s *Service) osTemplates() []OSTemplate {
	s.ensureHarden()
	rows, err := s.store.query(`SELECT id, name, description, family, lxc_template, docker_image, min_cpu, min_ram_mb, min_disk_mb, def_cpu, def_ram_mb, def_disk_mb FROM tpl_os WHERE enabled=1 ORDER BY name`)
	if err != nil {
		return OSTemplates()
	}
	defer rows.Close()
	var out []OSTemplate
	for rows.Next() {
		var t OSTemplate
		if err := rows.Scan(&t.ID, &t.Name, &t.Description, &t.Family, &t.LXCTemplate, &t.DockerImage, &t.MinCPUPercent, &t.MinRAMMB, &t.MinDiskMB, &t.DefaultCPU, &t.DefaultRAMMB, &t.DefaultDiskMB); err == nil {
			t.Category = "sandboxes"
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return OSTemplates()
	}
	return out
}

func (s *Service) osTemplateByID(id string) (OSTemplate, bool) {
	for _, t := range s.osTemplates() {
		if t.ID == id {
			return t, true
		}
	}
	return OSTemplate{}, false
}

type OSTemplateEntry struct {
	OSTemplate
	Enabled bool `json:"enabled"`
}

func (s *Service) listOSTemplateEntries() ([]OSTemplateEntry, error) {
	s.ensureHarden()
	rows, err := s.store.query(`SELECT id, name, description, family, lxc_template, docker_image, min_cpu, min_ram_mb, min_disk_mb, def_cpu, def_ram_mb, def_disk_mb, enabled FROM tpl_os ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OSTemplateEntry{}
	for rows.Next() {
		var e OSTemplateEntry
		var en int
		if err := rows.Scan(&e.ID, &e.Name, &e.Description, &e.Family, &e.LXCTemplate, &e.DockerImage, &e.MinCPUPercent, &e.MinRAMMB, &e.MinDiskMB, &e.DefaultCPU, &e.DefaultRAMMB, &e.DefaultDiskMB, &en); err != nil {
			return nil, err
		}
		e.Enabled = en != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

func validateOSTemplate(t *OSTemplate) error {
	if !validRoleName(t.ID) {
		return fmt.Errorf("%w: template id must be 2-32 chars [a-z0-9_-]", ErrValidation)
	}
	if strings.TrimSpace(t.Name) == "" || len(t.Name) > 80 {
		return fmt.Errorf("%w: template name required (max 80)", ErrValidation)
	}
	if strings.TrimSpace(t.LXCTemplate) == "" || len(t.LXCTemplate) > 200 {
		return fmt.Errorf("%w: lxc_template required (max 200)", ErrValidation)
	}
	if strings.TrimSpace(t.DockerImage) == "" || len(t.DockerImage) > 200 {
		return fmt.Errorf("%w: docker_image required (max 200)", ErrValidation)
	}
	if t.MinCPUPercent < 0 || t.MinRAMMB < 0 || t.MinDiskMB < 0 || t.DefaultCPU < t.MinCPUPercent || t.DefaultRAMMB < t.MinRAMMB || t.DefaultDiskMB < t.MinDiskMB {
		return fmt.Errorf("%w: template defaults must be >= minimums and minimums >= 0", ErrValidation)
	}
	if t.DefaultCPU > 1000 || t.DefaultRAMMB > 65536 || t.DefaultDiskMB > 102400 {
		return fmt.Errorf("%w: template defaults exceed platform size ceilings", ErrValidation)
	}
	return nil
}

func (s *Service) UpsertOSTemplate(actor *Account, t OSTemplate, enabled bool) error {
	s.ensureHarden()
	if err := validateOSTemplate(&t); err != nil {
		return err
	}
	now := fmtT(s.clock.Now())
	var exists int
	_ = s.store.queryRow(`SELECT COUNT(*) FROM tpl_os WHERE id=?`, t.ID).Scan(&exists)
	if exists == 0 {
		if _, err := s.store.exec(`INSERT INTO tpl_os(id, name, description, family, lxc_template, docker_image, min_cpu, min_ram_mb, min_disk_mb, def_cpu, def_ram_mb, def_disk_mb, enabled, created_at, updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, t.ID, t.Name, t.Description, t.Family, t.LXCTemplate, t.DockerImage,
			t.MinCPUPercent, t.MinRAMMB, t.MinDiskMB, t.DefaultCPU, t.DefaultRAMMB, t.DefaultDiskMB, boolInt(enabled), now, now); err != nil {
			return err
		}
		s.audit(actor.ID, actor.ID, "os_template.create", fmt.Sprintf("OS template %s created; lxc_template: %s", t.ID, t.LXCTemplate))
		return nil
	}
	if _, err := s.store.exec(`UPDATE tpl_os SET name=?, description=?, family=?, lxc_template=?, docker_image=?, min_cpu=?, min_ram_mb=?, min_disk_mb=?, def_cpu=?, def_ram_mb=?, def_disk_mb=?, enabled=?, updated_at=? WHERE id=?`,
		t.Name, t.Description, t.Family, t.LXCTemplate, t.DockerImage, t.MinCPUPercent, t.MinRAMMB, t.MinDiskMB, t.DefaultCPU, t.DefaultRAMMB, t.DefaultDiskMB, boolInt(enabled), now, t.ID); err != nil {
		return err
	}
	s.audit(actor.ID, actor.ID, "os_template.update", fmt.Sprintf("OS template %s updated; lxc_template: → %s", t.ID, t.LXCTemplate))
	return nil
}

func (s *Service) DeleteOSTemplate(actor *Account, id string) error {
	s.ensureHarden()
	var n int
	if err := s.store.queryRow(`SELECT COUNT(*) FROM workloads WHERE template_id=?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w: OS template %q is used by %d workload(s); disable it instead", ErrValidation, id, n)
	}
	res, err := s.store.exec(`DELETE FROM tpl_os WHERE id=?`, id)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return ErrNotFound
	}
	s.audit(actor.ID, actor.ID, "os_template.delete", "OS template "+id+" deleted")
	return nil
}
