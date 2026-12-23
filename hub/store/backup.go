package store

import "github.com/milhero/private-compute-network/api"

// Backup writes a consistent copy of the database to path, which must not exist. The hub may keep
// running meanwhile.
func (s *Store) Backup(path string) error {
	_, err := s.db.Exec("VACUUM INTO ?", path)
	return err
}

// AbandonJobs cancels every job that has not finished. A database that comes back from a backup
// lists jobs of that time as waiting or running; nobody wants them to start now.
func (s *Store) AbandonJobs() (int64, error) {
	r, err := s.db.Exec(`UPDATE jobs SET state=?, finished=?, lease_gen=lease_gen+1 WHERE state IN (?,?,?)`,
		api.JobCancelled, ms(s.Now()), api.JobQueued, api.JobAssigned, api.JobRunning)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}
