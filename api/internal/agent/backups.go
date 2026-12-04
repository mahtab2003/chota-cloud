package agent

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"scp/api/internal/agentproto"
)

// User backups (Phase 5). The agent keeps one data directory per
// workload container — the directory a production deployment would
// bind-mount into the container as its persistent data volume. A
// backup is a tar.gz of that directory in the agent's backup store;
// restore replaces the directory's contents with the archive's.
// All operations are filesystem operations keyed by container id, so
// backup deletion still works after the container itself is gone
// (the panel deletes backup archives as part of workload deletion).

func (s *Server) dataDir(containerID string) string {
	return filepath.Join(s.DataDir, "data", containerID)
}

func (s *Server) backupDir(containerID string) string {
	return filepath.Join(s.DataDir, "backups", containerID)
}

func (s *Server) backupPath(containerID, ref string) (string, error) {
	if ref == "" || filepath.Base(ref) != ref || !strings.HasSuffix(ref, ".tar.gz") {
		return "", fmt.Errorf("bad archive ref %q", ref)
	}
	return filepath.Join(s.backupDir(containerID), ref), nil
}

// initDataDir creates the workload's data directory at create time
// and seeds it with a manifest describing the workload.
func (s *Server) initDataDir(containerID string, req agentproto.CreateRequest) {
	dir := s.dataDir(containerID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	manifest, _ := json.MarshalIndent(map[string]string{
		"workload_id": req.WorkloadID, "name": req.Name, "image": req.Image,
	}, "", "  ")
	_ = os.WriteFile(filepath.Join(dir, "manifest.json"), manifest, 0o644)
}

func tarDir(src string, w io.Writer) error {
	gz := gzip.NewWriter(w)
	defer gz.Close()
	tw := tar.NewWriter(gz)
	defer tw.Close()
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil || rel == "." {
			return err
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
}

func untarDir(r io.Reader, dst string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		// Zip-slip guard: never write outside dst.
		target := filepath.Join(dst, filepath.FromSlash(hdr.Name))
		if target != dst && !strings.HasPrefix(target, dst+string(os.PathSeparator)) {
			return fmt.Errorf("archive entry escapes data dir: %q", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(hdr.Mode))
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return err
			}
			f.Close()
		}
	}
}

func (s *Server) handleBackupCreate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req agentproto.BackupCreateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil || req.Name == "" {
		writeJSON(w, 400, agentproto.ErrorResponse{Error: "backup name is required"})
		return
	}
	s.mu.Lock()
	_, tracked := s.tracked[id]
	s.mu.Unlock()
	if !tracked {
		writeJSON(w, 404, agentproto.ErrorResponse{Error: "no such workload container: " + id})
		return
	}
	if err := os.MkdirAll(s.backupDir(id), 0o755); err != nil {
		writeErr(w, err)
		return
	}
	ref := fmt.Sprintf("backup-%d.tar.gz", time.Now().UnixNano())
	path, err := s.backupPath(id, ref)
	if err != nil {
		writeErr(w, err)
		return
	}
	f, err := os.Create(path)
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := tarDir(s.dataDir(id), f); err != nil {
		f.Close()
		_ = os.Remove(path)
		writeErr(w, err)
		return
	}
	if err := f.Close(); err != nil {
		writeErr(w, err)
		return
	}
	st, err := os.Stat(path)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 201, agentproto.BackupResponse{ArchiveRef: ref, SizeBytes: st.Size()})
}

func (s *Server) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req agentproto.BackupRestoreRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, 400, agentproto.ErrorResponse{Error: "bad request body"})
		return
	}
	path, err := s.backupPath(id, req.ArchiveRef)
	if err != nil {
		writeJSON(w, 400, agentproto.ErrorResponse{Error: err.Error()})
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeJSON(w, 404, agentproto.ErrorResponse{Error: "no such archive: " + req.ArchiveRef})
		return
	}
	defer f.Close()
	dir := s.dataDir(id)
	if err := os.RemoveAll(dir); err != nil {
		writeErr(w, err)
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeErr(w, err)
		return
	}
	if err := untarDir(f, dir); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "restored"})
}

func (s *Server) handleBackupDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	path, err := s.backupPath(id, r.PathValue("ref"))
	if err != nil {
		writeJSON(w, 400, agentproto.ErrorResponse{Error: err.Error()})
		return
	}
	if err := os.Remove(path); err != nil {
		writeJSON(w, 404, agentproto.ErrorResponse{Error: "no such archive"})
		return
	}
	writeJSON(w, 200, map[string]string{"status": "deleted"})
}
