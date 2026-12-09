package herdr

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/sysinfo"
)

func TestSysInfoRoute(t *testing.T) {
	reg := router.New("")
	(&Service{DataDir: t.TempDir()}).Register(reg)
	if reg.Lookup(httptest.NewRequest("GET", "/api/herdr/sysinfo", nil)) != nil {
		t.Fatal("no SysInfo: Node answers")
	}
	reg = router.New("")
	s := &Service{DataDir: t.TempDir(), SysInfo: func(context.Context) any {
		return sysinfo.Info{Label: "studio", Cores: 8, Load: 0.25, MemUsed: 3, MemTotal: 4, Tools: []string{"go"}}
	}}
	s.Register(reg)
	wantJSON(t, routetest.Obj(t, reg, "GET", "/api/herdr/sysinfo", "", 200),
		`{"label":"studio","cores":8,"load":0.25,"memUsed":3,"memTotal":4,"tools":["go"]}`)
	src := readNodeSource(t, "index.ts")
	if !strings.Contains(src, "app.get('/api/herdr/sysinfo', async (_req: Request, res: Response) => {\n        try {\n            res.json(await sysInfo(macDisplayName()));") {
		t.Error("index.ts sysinfo route moved")
	}
}
