package server

// G253: the computer-use helper's path (GET /api/computer-use/status, the
// open-url window read) is Go's with Node up too. Node's answer is
// resolveHelperBinary(), a search of the same few files Go makes
// (helperPathCandidates), so asking a running Node only counted as use of
// it and kept it from parking. Kill switch ALMA_NODE_CU_HELPER_PATH=1 (Go
// answers only while Node is idle, as before).

import "os"

func (s *Server) statusHelperPath() (*string, bool) {
	if os.Getenv("ALMA_NODE_CU_HELPER_PATH") == "1" {
		return s.idleHelperPath()
	}
	return s.helperPathCandidates()
}
