package server

import "github.com/yetone/alma/server-go/internal/secrets"

// acpSecrets is secretsService's values for the ACP host (G340): what Go
// opens; none when Go does not read the table as Node does, or when
// ALMA_NODE_SECRET_VALUES=1 leaves the secrets to Node.
func (s *Server) acpSecrets() []secrets.Value {
	if !secrets.ValuesInGo() {
		return nil
	}
	db := s.DB()
	if db == nil {
		return nil
	}
	got, why := secrets.Values(db, secrets.Key(s.nodeGetenvOS()("ALMA_SAFE_STORAGE_KEY")))
	if why != "" {
		return nil
	}
	return got
}
