package capturehost

// NodeOwned reports whether Node keeps the capture host (a register only
// Node could take). G245: the parker leaves such a Node up.
func (s *Service) NodeOwned() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nodeOwned
}
