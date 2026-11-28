package sqlite

import "testing"

// saveRelayBefore30 runs the statement SetProfileRelay used up to schema 29, where triggers on
// profile_relays kept the queue state. Historical fixtures and the equivalence test rely on it.
func saveRelayBefore30(t *testing.T, s *Sqlite, profile int, url, token string) error {
	t.Helper()
	if url == "" && token == "" {
		_, err := s.db.Exec(`DELETE FROM profile_relays WHERE profile_id=?`, profile)
		return err
	}
	if canonical, _, err := canonicalRelay(url); err == nil {
		url = canonical
	}
	_, err := s.db.Exec(`INSERT INTO profile_relays(profile_id,url,token) VALUES(?,?,?)
		ON CONFLICT(profile_id) DO UPDATE SET url=excluded.url,token=excluded.token`, profile, url, token)
	return err
}
