package audit

import (
	"errors"
	"os"
	"path/filepath"
)

// Usage reports file lengths separately. Only the live exports are charged
// against the journal export budget. Archived files can be on another volume.
type Usage struct {
	ExportBytes      int64 `json:"export_bytes"`
	ExportLimitBytes int64 `json:"export_limit_bytes"`
	DatabaseBytes    int64 `json:"database_bytes"`
	WALBytes         int64 `json:"wal_bytes"`
	Healthy          bool  `json:"healthy"`
}

func (s *Store) Usage() (Usage, error) {
	s.mu.Lock()
	u := Usage{ExportBytes: s.total, ExportLimitBytes: MaxJournalBytes, Healthy: s.fault == nil}
	s.mu.Unlock()
	db := filepath.Join(filepath.Dir(s.dir), "cell.db")
	st, err := os.Stat(db)
	if err != nil {
		return Usage{}, err
	}
	u.DatabaseBytes = st.Size()
	if wal, err := os.Stat(db + "-wal"); err == nil {
		u.WALBytes = wal.Size()
	} else if !errors.Is(err, os.ErrNotExist) {
		return Usage{}, err
	}
	return u, nil
}
