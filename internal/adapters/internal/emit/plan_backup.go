package emit

import "os"

// PlanEditBackup reports what a write of content to path does with a
// hand edit there, with the checks the write itself makes (see
// backsUpEdit and backupHolds) and without writing. backup is the copy
// the write saves first, or "" when it saves none. kept reports that the
// write leaves path as it is, because <path>.bak already holds an
// earlier, different edit.
func (s *Session) PlanEditBackup(path, content string) (backup string, kept bool) {
	defer lockPath(path)()
	if err := s.resolvePriorOutput(path); err != nil {
		return "", false
	}
	return s.planEditBackup(&onDisk{path: path, files: s.ProjectFileAccess()}, content)
}

func (s *Session) planEditBackup(cur *onDisk, content string) (backup string, kept bool) {
	if !s.backsUpEdit(cur, content) {
		return "", false
	}
	backup = cur.path + ".bak"
	// The write claims the backup name exclusively, so anything there,
	// a dangling link included, takes it.
	if _, err := os.Lstat(backup); err != nil {
		return backup, false
	}
	if s.backupHolds(cur, backup) {
		return "", false
	}
	return "", true
}
