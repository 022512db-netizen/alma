package mcpservers

import (
	"os"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G465: the list and get routes read a config file mcpclient.ReadConfig
// turns down as Node's getConfig() does, instead of handing it to Node (a
// hand-edited mcp.json woke Node on every Settings open). readConfig()
// logs a file it cannot read or JSON.parse and uses {mcpServers: {}}; a
// parsed file goes on as it is, so a missing or null mcpServers makes
// Object.entries throw in getMCPServers (its 500). Any other shape of
// mcpServers is left to Node.
//
// servers is the list to read; typeErr is the TypeError's message
// getMCPServers answers instead; err is a deferral.
func (s *Service) readAsNode() (servers *jsonx.Object, typeErr string, err error) {
	_, servers, err = s.read()
	if err == nil {
		return servers, "", nil
	}
	data, err := os.ReadFile(s.path())
	if err != nil {
		return jsonx.NewObject(), "", nil // existsSync, then readFileSync throws
	}
	v, err := jsonx.Parse(data) // fails where JSON.parse does (a BOM too)
	if err != nil {
		return jsonx.NewObject(), "", nil
	}
	if v == nil {
		return nil, "Cannot read properties of null (reading 'mcpServers')", nil
	}
	if cfg, ok := jsonx.AsObject(v); ok && cfg.Val("mcpServers") != nil {
		return nil, "", httpx.DeferBecause("mcp config servers not an object")
	}
	return nil, "Cannot convert undefined or null to object", nil
}
