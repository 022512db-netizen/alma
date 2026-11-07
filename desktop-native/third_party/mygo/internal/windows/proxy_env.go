//go:build windows && (amd64 || arm64)

package windows

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

// Proxies of named sessions. WebView2 takes a proxy only as its browser's
// arguments, for every profile of an environment, so a session that names
// a proxy before its first page runs its pages in an environment of that
// proxy: a browser of its own, with a user data folder of its own
// (WebView2Proxy, WebView2Proxy2, … in the order the run first names each
// proxy), where its profile keeps its data. The default session, and
// those that keep the system's settings, stay in the app's environment.
// A session's proxy is fixed once its first page shows; an app that wants
// changes to apply at once names a local proxy of its own, which routes
// as it likes.

// proxyEnv is the environment of one proxy's arguments.
type proxyEnv struct {
	args string
	env  uintptr
	err  error
	done bool
}

// proxyEnvs are the environments of proxies and the sessions in them.
// Main thread.
var proxyEnvs struct {
	list []*proxyEnv
	of   map[*dataStore]*proxyEnv
	used map[*dataStore]bool
}

// setStoreProxy names the proxy of the pages of s, a named session.
func (b *Backend) setStoreProxy(s *dataStore, cfg platform.ProxyConfig) error {
	if proxyEnvs.of == nil {
		proxyEnvs.of = map[*dataStore]*proxyEnv{}
		proxyEnvs.used = map[*dataStore]bool{}
	}
	args := proxyArgumentsOf(cfg)
	cur := ""
	if e := proxyEnvs.of[s]; e != nil {
		cur = e.args
	}
	if proxyEnvs.used[s] {
		if cur != args {
			return platform.ErrProxyNeedsRestart
		}
		return nil
	}
	if args == "" {
		delete(proxyEnvs.of, s)
		return nil
	}
	for _, e := range proxyEnvs.list {
		if e.args == args {
			proxyEnvs.of[s] = e
			return nil
		}
	}
	e, err := b.startProxyEnv(args, len(proxyEnvs.list))
	if err != nil {
		return err
	}
	proxyEnvs.list = append(proxyEnvs.list, e)
	proxyEnvs.of[s] = e
	return nil
}

// startProxyEnv starts making the environment of args, the n-th of the run.
func (b *Backend) startProxyEnv(args string, n int) (*proxyEnv, error) {
	dir := os.Getenv("LOCALAPPDATA")
	if dir == "" {
		dir = os.TempDir()
	}
	name := "WebView2Proxy"
	if n > 0 {
		name += strconv.Itoa(n + 1)
	}
	userData := filepath.Join(dir, sanitize(b.name), name)
	_ = os.MkdirAll(userData, 0o755)
	language := ""
	if len(b.languages) > 0 {
		language = b.languages[0]
	}
	all := []string{}
	if b.envUnthrottled {
		all = append(all, unthrottledArguments)
	}
	if b.envAutoplay {
		all = append(all, autoplayArguments)
	}
	all = append(all, args)
	e := &proxyEnv{args: args}
	err := createEnvironment(userData, language, strings.Join(all, " "), func(env uintptr, withArgs bool, err error) {
		if err == nil && !withArgs {
			// The runtime took no arguments: no proxy either.
			release(env)
			env, err = 0, fmt.Errorf("mygo: the WebView2 environment of the proxy %s took no arguments", args)
		}
		e.env, e.err, e.done = env, err, true
		if err != nil {
			log.Print(err)
		}
		b.flushEnvWaiters()
	})
	if err != nil {
		return nil, err
	}
	return e, nil
}

// proxyEnvsSettled reports whether every environment of a proxy was made
// or failed.
func proxyEnvsSettled() bool {
	for _, e := range proxyEnvs.list {
		if !e.done {
			return false
		}
	}
	return true
}

// flushEnvWaiters runs those whenEnvironment holds once every environment
// is settled.
func (b *Backend) flushEnvWaiters() {
	if (b.env == 0 && b.envErr == nil) || !proxyEnvsSettled() {
		return
	}
	waiters := b.envWaiters
	b.envWaiters = nil
	for _, fn := range waiters {
		fn()
	}
}

// envOf returns the environment of the pages of s, nil for the default
// session; a session in the environment of a proxy that failed falls
// back to the app's.
func (b *Backend) envOf(s *dataStore) uintptr {
	if s != nil {
		if e := proxyEnvs.of[s]; e != nil && e.env != 0 {
			return e.env
		}
	}
	return b.env
}

// storeEnv is envOf for a page about to be made: the session's proxy is
// fixed from now on.
func (b *Backend) storeEnv(s *dataStore) uintptr {
	if s != nil && proxyEnvs.used != nil {
		proxyEnvs.used[s] = true
	}
	return b.envOf(s)
}

// forgetStoreEnv forgets a closed store.
func forgetStoreEnv(s *dataStore) {
	delete(proxyEnvs.of, s)
	delete(proxyEnvs.used, s)
}

// automationProviderForWindow asks each environment for the automation
// provider of the page shown with hwnd; 0 for none. The caller releases it.
func automationProviderForWindow(b *Backend, hwnd uintptr) uintptr {
	envs := []uintptr{b.env}
	for _, e := range proxyEnvs.list {
		if e.env != 0 {
			envs = append(envs, e.env)
		}
	}
	for _, env := range envs {
		env4 := queryInterface(env, &iidICoreWebView2Environment4)
		if env4 == 0 {
			continue
		}
		var p uintptr
		hr := comCall(env4, env4GetAutomationProviderForWindow, hwnd, uintptr(unsafe.Pointer(&p)))
		release(env4)
		if !failed(hr) && p != 0 {
			return p
		}
	}
	return 0
}

// ProxyLive is platform.ProxyLiveReporter: a session's proxy is fixed
// with its first page.
func (a appController) ProxyLive() bool { return false }
