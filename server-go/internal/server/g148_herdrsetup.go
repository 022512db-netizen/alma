package server

// G148: the agents a first setup installs beside Herdr Core, with herdr on
// Go (index.ts: agentSetup, new HerdrAgentSetup). Node made one where it
// made Herdr Core's setup; the runtime has a setup where Herdr Core can be.

import (
	"context"
	"os"
	"runtime"

	"github.com/yetone/alma/server-go/internal/herdr"
)

// herdrAgentInstaller runs the vendors' installers (nil: the real one;
// tests give a fake).
var herdrAgentInstaller herdr.Installer

// herdrAgentSetup gives rt its agent setup: installs run with Herdr Core's
// environment, and the New Tab menus look again once one is installed.
func (s *Server) herdrAgentSetup(rt *herdr.Runtime) {
	if rt.Setup == nil || rt.AgentSetup != nil {
		return
	}
	exe, _ := os.Executable()
	rt.AgentSetup = herdr.NewAgentSetup(herdr.AgentSetupOptions{
		Home:      s.nodeHome(),
		Env:       herdr.CoreEnv(os.Environ(), runtime.GOOS, exe),
		Installer: herdrAgentInstaller,
		Installed: func(context.Context) []string {
			rt.Installed.Forget()
			return rt.Installed.Kinds()
		},
		OnInstalled: func(string) { rt.Installed.Forget() },
		OnChange:    rt.Hub.Announce,
	})
}
