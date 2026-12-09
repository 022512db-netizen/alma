package server

import (
	"context"

	"github.com/yetone/alma/server-go/internal/sysinfo"
)

// herdrSysInfo is GET /api/herdr/sysinfo's sysInfo(macDisplayName()):
// this computer's size, load and toolchains, the toolchains looked up
// again every ten minutes.
func (s *Server) herdrSysInfo() func(context.Context) any {
	probe := &sysinfo.Probe{}
	m := sysinfo.Local()
	return func(ctx context.Context) any {
		label := ""
		if s.Health != nil {
			label = s.Health.Name(ctx)
		}
		return sysinfo.Get(m, probe, label)
	}
}
