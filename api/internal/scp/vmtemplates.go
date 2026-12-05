package scp

import "fmt"

// ---------- VM (KVM) template catalogue (Phase 4) ----------
// VM templates are DATA, like the game/app catalogue: each entry names
// a cloud image that the OPERATOR prepares on their Proxmox nodes as a
// template VM. TemplateVMID is the VMID of that template on the node —
// a placeholder/config value: operators either create their templates
// with these VMIDs or adjust the catalogue. A TemplateVMID of 0 would
// mean "no clone source configured" and the driver falls back to a
// direct create (ISO install media from the driver's VMISO setting).
//
// DiskMB is the disk size baked into the template itself; a create
// requesting more disk triggers a post-clone resize. Requesting less
// is rejected (Proxmox cannot shrink a cloned disk).
//
// Sizes are sized for the DECIDED starter pool (100% CPU / 1024 MB RAM
// / 10240 MB disk, VMs reserve at 2x): the defaults consume exactly the
// whole starter pool, the minimums consume half of it.

type VMTemplate struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	OSType      string `json:"os_type"` // Proxmox ostype for the direct-create fallback
	// TemplateVMID: VMID of the operator-prepared template on the node
	// (placeholder/config — see file comment).
	TemplateVMID  int `json:"template_vmid"`
	DiskMB        int `json:"disk_mb"` // disk baked into the template
	MinCPUPercent int `json:"min_cpu_percent"`
	MinRAMMB      int `json:"min_ram_mb"`
	MinDiskMB     int `json:"min_disk_mb"`
	DefaultCPU    int `json:"default_cpu_percent"`
	DefaultRAMMB  int `json:"default_ram_mb"`
	DefaultDiskMB int `json:"default_disk_mb"`
	// Category groups the template in the create wizard; VM images
	// are always "machines".
	Category string `json:"category,omitempty"`
}

var vmTemplateCatalogue = []VMTemplate{
	{
		ID: "debian-13", Name: "Debian 13",
		Description:   "Debian 13 (trixie) cloud image with cloud-init. The operator prepares it on each Proxmox node as a template VM.",
		OSType:        "l26",
		TemplateVMID:  9001,
		DiskMB:        5120,
		MinCPUPercent: 25, MinRAMMB: 256, MinDiskMB: 5120,
		DefaultCPU: 50, DefaultRAMMB: 512, DefaultDiskMB: 5120,
	},
	{
		ID: "ubuntu-24-04", Name: "Ubuntu 24.04 LTS",
		Description:   "Ubuntu 24.04 LTS cloud image with cloud-init. The operator prepares it on each Proxmox node as a template VM.",
		OSType:        "l26",
		TemplateVMID:  9002,
		DiskMB:        5120,
		MinCPUPercent: 50, MinRAMMB: 512, MinDiskMB: 5120,
		DefaultCPU: 50, DefaultRAMMB: 512, DefaultDiskMB: 5120,
	},
}

// VMTemplates returns the VM template catalogue (a copy).
func VMTemplates() []VMTemplate {
	out := make([]VMTemplate, len(vmTemplateCatalogue))
	copy(out, vmTemplateCatalogue)
	for i := range out {
		if out[i].Category == "" {
			out[i].Category = "machines"
		}
	}
	return out
}

// VMTemplateByID looks a VM template up; ok=false for unknown ids.
func VMTemplateByID(id string) (VMTemplate, bool) {
	for _, t := range vmTemplateCatalogue {
		if t.ID == id {
			return t, true
		}
	}
	return VMTemplate{}, false
}

// validateSizes checks a requested VM reservation against the template
// minimums (sizes already defaulted by the caller). Disk below the
// template's baked-in disk is also rejected: a clone cannot shrink.
func (t VMTemplate) validateSizes(cpu, ram, disk int) error {
	if cpu < t.MinCPUPercent || ram < t.MinRAMMB || disk < t.MinDiskMB {
		return fmt.Errorf("%w: VM template %s requires at least cpu=%d%% ram=%dMB disk=%dMB",
			ErrValidation, t.ID, t.MinCPUPercent, t.MinRAMMB, t.MinDiskMB)
	}
	if disk < t.DiskMB {
		return fmt.Errorf("%w: VM template %s disk is %dMB and cannot shrink; request at least that",
			ErrValidation, t.ID, t.DiskMB)
	}
	return nil
}
