package acproutes

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/acpsession"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/remoteacp"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const remoteQuotaSchema = `CREATE TABLE providers (
	id TEXT PRIMARY KEY,
	type TEXT NOT NULL,
	acp_command TEXT,
	acp_args TEXT,
	base_url TEXT,
	api_key TEXT,
	acp_env TEXT,
	enabled INTEGER NOT NULL DEFAULT 1
);`

func TestRemoteAgyUsageQueriesAndFallback(t *testing.T) {
	dir := t.TempDir()
	agy := filepath.Join(dir, "agy")
	if err := os.WriteFile(agy, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	db := routetest.DB(t, remoteQuotaSchema)
	for _, q := range []string{
		`INSERT INTO providers VALUES ('p-disabled', 'acp', 'agy', '[]', 'https://disabled.example.test', 'tok-dis', NULL, 0)`,
		`INSERT INTO providers VALUES ('p-env', 'acp', 'python3', '["-B","-u","agy_acp_v11.py"]', NULL, NULL, '{"AGY_ACP_URL":"https://env.example.test","AGY_ACP_TOKEN":"tok-env"}', 1)`,
		`INSERT INTO providers VALUES ('p-remote', 'acp', 'remote-acp', '[]', 'https://builtin.example.test', 'tok-builtin', NULL, 1)`,
		`INSERT INTO providers VALUES ('p-agy', 'acp', 'agy', '[]', 'https://agy.example.test/', 'tok-agy', NULL, 1)`,
		`INSERT INTO providers VALUES ('p-local', 'acp', 'claude-code-acp', '[]', NULL, '', NULL, 1)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	var (
		localOut  = usageOut
		localErr  error
		localRuns int
		gotURL    string
		gotToken  string
		fetchErr  error
	)
	s := &Service{
		Host: acpsession.Host{
			GOOS: runtime.GOOS, Home: dir,
			Getenv:  func(k string) string { if k == "AGY_BIN" { return agy }; return "" },
			Environ: func() []string { return []string{"PATH=" + dir} },
		},
		DB: func() *sql.DB { return db },
		Run: func(context.Context, string, []string, []string) (string, string, error) {
			localRuns++
			return localOut, "", localErr
		},
		FetchRemoteQuota: func(_ context.Context, baseURL, token string) ([]remoteacp.QuotaWindow, error) {
			gotURL, gotToken = baseURL, token
			if fetchErr != nil {
				return nil, fetchErr
			}
			return []remoteacp.QuotaWindow{{Group: "Gemini Models", Window: "fiveHour", Remaining: 88, ResetsAt: "2026-12-09T00:00:00.000Z"}}, nil
		},
	}
	r := router.New("")
	s.Register(r)

	// 指定 providerId 直接走远端，不执行本地 agy
	body := jsonx.MarshalString(routetest.Obj(t, r, http.MethodGet, "/api/acp/agy-usage?providerId=p-remote", "", 200))
	if localRuns != 0 || gotURL != "https://builtin.example.test" || gotToken != "tok-builtin" || !strings.Contains(body, `"remaining":88`) {
		t.Fatalf("providerId remote: localRuns=%d url=%q tok=%q body=%s", localRuns, gotURL, gotToken, body)
	}

	// source=remote 优先选已启用的 agy
	gotURL, gotToken = "", ""
	body = jsonx.MarshalString(routetest.Obj(t, r, http.MethodGet, "/api/acp/agy-usage?source=remote", "", 200))
	if gotURL != "https://agy.example.test" || gotToken != "tok-agy" || !strings.Contains(body, `"fiveHour"`) {
		t.Fatalf("source=remote: url=%q tok=%q body=%s", gotURL, gotToken, body)
	}

	// 无参数且本地有数据时优先返回本地
	gotURL = ""
	body = jsonx.MarshalString(routetest.Obj(t, r, http.MethodGet, "/api/acp/agy-usage", "", 200))
	if localRuns != 1 || gotURL != "" || !strings.Contains(body, `"remaining":95`) {
		t.Fatalf("local wins: localRuns=%d url=%q body=%s", localRuns, gotURL, body)
	}

	// 本地无数据或失败时自动回退远端
	localOut, localErr = "", errors.New("not installed")
	body = jsonx.MarshalString(routetest.Obj(t, r, http.MethodGet, "/api/acp/agy-usage", "", 200))
	if gotURL != "https://agy.example.test" || !strings.Contains(body, `"remaining":88`) {
		t.Fatalf("fallback remote: url=%q body=%s", gotURL, body)
	}

	// 本地返回未知时间格式（deferErr）仍交给 Node
	localOut, localErr = "G\tWeekly\t5%\tDec 8, 2026\n", nil
	if _, err := routetest.Do(t, r, http.MethodGet, "/api/acp/agy-usage", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("expected ErrDefer, got %v", err)
	}

	// 远端失败返回 500 且不泄露 token
	fetchErr = errors.New("upstream 502")
	errBody := jsonx.MarshalString(routetest.Obj(t, r, http.MethodGet, "/api/acp/agy-usage?providerId=p-agy", "", 500))
	if strings.Contains(errBody, "tok-agy") || !strings.Contains(errBody, "upstream 502") {
		t.Fatalf("unexpected err body: %s", errBody)
	}
}
