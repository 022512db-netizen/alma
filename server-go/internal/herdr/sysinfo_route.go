package herdr

import (
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
)

// sysInfo is GET /api/herdr/sysinfo: this computer as a Legion base, its
// size, load and toolchains (electron/legion/sysinfo.ts, internal/sysinfo).
func (s *Service) sysInfo(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	httpx.JSON(w, r, http.StatusOK, s.SysInfo(r.Context()))
	return nil
}
