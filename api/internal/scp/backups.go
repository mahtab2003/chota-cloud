package scp

import (
	"fmt"
)

// ---------- user backups for game/app workloads (Phase 5; Plan v2 §4) ----------
// A backup is an archive produced THROUGH the driver layer: the
// Docker agent tars the workload's data directory; the mock driver
// records a fake archive. Create / list / restore / delete go
// through the panel API; each game/app workload has BackupSlots
// (plan: 5) user-backup slots. Restoring rolls the workload's data
// back to the archive (stopping it first if it is running, then
// starting it again).
//
// VPS kinds (container/vm) are OUT on the free tier — Plan v2 §4:
// "no backups on the free tier, stated plainly at creation and on
// the workload page"; snapshots are a paid Funds add-on later. The
// service error and the panel both say exactly that.

// BackupDriver is the optional driver capability for user backups.
// Drivers that cannot take backups do not implement it, and the
// service says so instead of faking success.
type BackupDriver interface {
	CreateBackup(providerID, name string) (archiveRef string, sizeBytes int64, err error)
	RestoreBackup(providerID, archiveRef string) error
	DeleteBackup(providerID, archiveRef string) error
}

const vpsBackupMessage = "backups are not included for containers/VMs on the free tier — snapshots are a paid add-on (Plan v2 §4)"

func (s *Service) backupsForWorkload(workloadID string) ([]Backup, error) {
	rows, err := s.store.query(
		`SELECT id, account_id, workload_id, name, archive_ref, size_bytes, created_at FROM backups WHERE workload_id=? ORDER BY created_at`, workloadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Backup
	for rows.Next() {
		var b Backup
		var ca string
		if err := rows.Scan(&b.ID, &b.AccountID, &b.WorkloadID, &b.Name, &b.ArchiveRef, &b.SizeBytes, &ca); err != nil {
			return nil, err
		}
		b.CreatedAt = parseT(ca)
		out = append(out, b)
	}
	return out, rows.Err()
}

// ListBackups returns the workload's backups plus the slot usage.
func (s *Service) ListBackups(a *Account, workloadID string) ([]Backup, int, error) {
	w, err := s.GetWorkload(a.ID, workloadID)
	if err != nil {
		return nil, 0, err
	}
	if w.Kind != "game" {
		return nil, 0, fmt.Errorf("%w: %s", ErrValidation, vpsBackupMessage)
	}
	bks, err := s.backupsForWorkload(workloadID)
	if err != nil {
		return nil, 0, err
	}
	if bks == nil {
		bks = []Backup{}
	}
	return bks, s.BackupSlots, nil
}

func (s *Service) CreateBackup(a *Account, workloadID, name string) (*Backup, error) {
	w, err := s.GetWorkload(a.ID, workloadID)
	if err != nil {
		return nil, err
	}
	if w.Kind != "game" {
		return nil, fmt.Errorf("%w: %s", ErrValidation, vpsBackupMessage)
	}
	if w.State == "suspended" {
		return nil, ErrSuspended
	}
	if len(name) < 1 || len(name) > 64 {
		return nil, fmt.Errorf("%w: backup name must be 1-64 chars", ErrValidation)
	}
	if w.ProviderID == "" {
		return nil, fmt.Errorf("%w: workload is queued and not provisioned yet — backups start once it is running", ErrValidation)
	}
	bd, ok := s.provFor(w).(BackupDriver)
	if !ok {
		return nil, fmt.Errorf("%w: the %s driver does not support backups", ErrValidation, w.Driver)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	existing, err := s.backupsForWorkload(workloadID)
	if err != nil {
		return nil, err
	}
	if len(existing) >= s.BackupSlots {
		return nil, fmt.Errorf("%w: backup slots full (%d/%d) — delete a backup first", ErrValidation, len(existing), s.BackupSlots)
	}
	ref, size, err := bd.CreateBackup(w.ProviderID, name)
	if err != nil {
		s.audit(a.ID, a.ID, "backup.create_failed", w.Name+": "+err.Error())
		return nil, err
	}
	b := &Backup{ID: newID(), AccountID: a.ID, WorkloadID: w.ID, Name: name, ArchiveRef: ref, SizeBytes: size, CreatedAt: s.clock.Now()}
	if _, err := s.store.exec(
		`INSERT INTO backups(id, account_id, workload_id, name, archive_ref, size_bytes, created_at) VALUES(?,?,?,?,?,?,?)`,
		b.ID, b.AccountID, b.WorkloadID, b.Name, b.ArchiveRef, b.SizeBytes, fmtT(b.CreatedAt)); err != nil {
		_ = bd.DeleteBackup(w.ProviderID, ref) // don't leak the archive
		return nil, err
	}
	_ = s.touchActivity(w)
	s.audit(a.ID, a.ID, "backup.create", fmt.Sprintf("%s backup %q (%d bytes)", w.Name, name, size))
	return b, nil
}

func (s *Service) backupByID(a *Account, workloadID, backupID string) (*Workload, *Backup, error) {
	w, err := s.GetWorkload(a.ID, workloadID)
	if err != nil {
		return nil, nil, err
	}
	bks, err := s.backupsForWorkload(workloadID)
	if err != nil {
		return nil, nil, err
	}
	for i := range bks {
		if bks[i].ID == backupID {
			return w, &bks[i], nil
		}
	}
	return nil, nil, ErrNotFound
}

// RestoreBackup rolls the workload's data back to the archive. A
// running workload is stopped for the restore and started again
// afterwards (as-left); a failed restore leaves it stopped and the
// error surfaces.
func (s *Service) RestoreBackup(a *Account, workloadID, backupID string) (*Backup, error) {
	w, b, err := s.backupByID(a, workloadID, backupID)
	if err != nil {
		return nil, err
	}
	if w.State == "suspended" {
		return nil, ErrSuspended
	}
	bd, ok := s.provFor(w).(BackupDriver)
	if !ok {
		return nil, fmt.Errorf("%w: the %s driver does not support backups", ErrValidation, w.Driver)
	}
	prov := s.provFor(w)
	wasRunning := w.State == "running"
	if wasRunning {
		if err := prov.Stop(w.ProviderID); err != nil {
			return nil, err
		}
	}
	if err := bd.RestoreBackup(w.ProviderID, b.ArchiveRef); err != nil {
		s.audit(a.ID, a.ID, "backup.restore_failed", w.Name+": "+err.Error())
		return nil, err
	}
	if wasRunning {
		if err := prov.Start(w.ProviderID); err != nil {
			_, _ = s.setWorkloadState(a, w, "stopped", "workload.stop")
			return nil, err
		}
		if _, err := s.setWorkloadState(a, w, "running", "workload.start"); err != nil {
			return nil, err
		}
	} else {
		_ = s.touchActivity(w)
	}
	s.audit(a.ID, a.ID, "backup.restore", fmt.Sprintf("%s restored from backup %q", w.Name, b.Name))
	return b, nil
}

func (s *Service) DeleteBackup(a *Account, workloadID, backupID string) error {
	w, b, err := s.backupByID(a, workloadID, backupID)
	if err != nil {
		return err
	}
	if bd, ok := s.provFor(w).(BackupDriver); ok {
		if err := bd.DeleteBackup(w.ProviderID, b.ArchiveRef); err != nil {
			return err
		}
	}
	if _, err := s.store.exec(`DELETE FROM backups WHERE id=?`, b.ID); err != nil {
		return err
	}
	s.audit(a.ID, a.ID, "backup.delete", fmt.Sprintf("%s backup %q deleted", w.Name, b.Name))
	return nil
}
