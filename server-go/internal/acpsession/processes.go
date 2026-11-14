package acpsession

import (
	"context"
	"fmt"
	"log"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// acp-dispose.ts and acp-turn-processes.ts: an ACP agent is a process tree
// (npm exec → codex-acp → codex app-server → …). Disposing takes the whole
// tree, read before anything is signalled; Stop takes the commands started
// during the turn and leaves the agent's own long-lived processes alone.

// ProcessInfo is one ps row (Pgid is 0 when ps was not asked for it).
type ProcessInfo struct {
	Pid, Ppid, Pgid int
	Comm            string
}

// Signal names what is sent: "SIGTERM" or "SIGKILL"; a negative pid is a
// process group.
type Signal string

const (
	SIGTERM Signal = "SIGTERM"
	SIGKILL Signal = "SIGKILL"
)

var (
	psPairRE     = regexp.MustCompile(`^(\d+)\s+(\d+)$`)
	psDetailedRE = regexp.MustCompile(`^(\d+)\s+(\d+)\s+(\d+)\s+(.+)$`)
)

// ParsePsTable is parsePsTable (`ps -A -o pid=,ppid=`).
func ParsePsTable(out string) []ProcessInfo {
	var rows []ProcessInfo
	for _, line := range strings.Split(out, "\n") {
		if m := psPairRE.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			pid, _ := strconv.Atoi(m[1])
			ppid, _ := strconv.Atoi(m[2])
			rows = append(rows, ProcessInfo{Pid: pid, Ppid: ppid})
		}
	}
	return rows
}

// ParsePsDetailed is parsePsDetailed (`ps -A -o pid=,ppid=,pgid=,comm=`).
func ParsePsDetailed(out string) []ProcessInfo {
	var rows []ProcessInfo
	for _, line := range strings.Split(out, "\n") {
		if m := psDetailedRE.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			pid, _ := strconv.Atoi(m[1])
			ppid, _ := strconv.Atoi(m[2])
			pgid, _ := strconv.Atoi(m[3])
			rows = append(rows, ProcessInfo{Pid: pid, Ppid: ppid, Pgid: pgid, Comm: strings.TrimSpace(m[4])})
		}
	}
	return rows
}

func runPs(format string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-A", "-o", format).Output()
	if err != nil {
		return ""
	}
	return string(out)
}

// ListProcesses is defaultListProcesses (POSIX; empty on Windows).
func ListProcesses() []ProcessInfo {
	if isWindows {
		return nil
	}
	return ParsePsTable(runPs("pid=,ppid="))
}

// ListProcessesDetailed is listProcessesDetailed.
func ListProcessesDetailed() []ProcessInfo {
	if isWindows {
		return nil
	}
	return ParsePsDetailed(runPs("pid=,ppid=,pgid=,comm="))
}

// DescendantsOf is descendantsOf: every descendant of root, breadth first.
func DescendantsOf(root int, table []ProcessInfo) []int {
	children := map[int][]int{}
	for _, p := range table {
		if p.Pid != p.Ppid {
			children[p.Ppid] = append(children[p.Ppid], p.Pid)
		}
	}
	out := []int{}
	seen := map[int]bool{root: true}
	queue := []int{root}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		for _, c := range children[next] {
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
				queue = append(queue, c)
			}
		}
	}
	return out
}

var commandRoots = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true, "fish": true, "tcsh": true, "csh": true, "nu": true, "pwsh": true, "sandbox-exec": true, "codex-linux-sandbox": true}

// IsCommandRoot is isCommandRoot: a shell (a login shell shows as "-zsh")
// or codex's sandbox wrapper.
func IsCommandRoot(comm string) bool {
	return commandRoots[strings.TrimPrefix(filepath.Base(comm), "-")]
}

// AgentTree is agentTree: the baseline a turn is measured from.
func AgentTree(agentPid int, table []ProcessInfo) map[int]bool {
	set := map[int]bool{agentPid: true}
	for _, p := range DescendantsOf(agentPid, table) {
		set[p] = true
	}
	return set
}

// TurnCommandPlan is TurnCommandPlan.
type TurnCommandPlan struct {
	Roots  []ProcessInfo
	Pids   []int
	Groups []int
}

// TurnCommands is turnCommands: processes new since the baseline whose
// parent is not new, that are a shell or lead a process group of their own;
// ownPgid (Alma's, shared with the agent) is never signalled as a group.
func TurnCommands(agentPid int, baseline map[int]bool, table []ProcessInfo, ownPgid int) TurnCommandPlan {
	byPid := map[int]ProcessInfo{}
	for _, p := range table {
		byPid[p.Pid] = p
	}
	var fresh []int
	freshSet := map[int]bool{}
	for _, pid := range DescendantsOf(agentPid, table) {
		if !baseline[pid] {
			fresh = append(fresh, pid)
			freshSet[pid] = true
		}
	}
	leadsOwnGroup := func(p ProcessInfo) bool {
		parent, ok := byPid[p.Ppid]
		return p.Pgid == p.Pid && (!ok || p.Pgid != parent.Pgid)
	}
	plan := TurnCommandPlan{Roots: []ProcessInfo{}, Pids: []int{}, Groups: []int{}}
	for _, pid := range fresh {
		p := byPid[pid]
		if !freshSet[p.Ppid] && (IsCommandRoot(p.Comm) || leadsOwnGroup(p)) {
			plan.Roots = append(plan.Roots, p)
		}
	}
	seen := map[int]bool{}
	for _, r := range plan.Roots {
		for _, pid := range append([]int{r.Pid}, DescendantsOf(r.Pid, table)...) {
			if !seen[pid] {
				seen[pid] = true
				plan.Pids = append(plan.Pids, pid)
			}
		}
		if r.Pgid == r.Pid && r.Pgid > 1 && r.Pgid != ownPgid {
			plan.Groups = append(plan.Groups, r.Pgid)
		}
	}
	return plan
}

// KillDeps carries the injectable parts of the kills.
type KillDeps struct {
	Signal func(pid int, sig Signal) error // default: the OS
	Grace  time.Duration                   // 0 = 2s; negative = no SIGKILL follow-up
	Log    func(string)
	After  func(time.Duration, func()) // default time.AfterFunc
}

func (d KillDeps) fill() KillDeps {
	if d.Signal == nil {
		d.Signal = osSignal
	}
	if d.Grace == 0 {
		d.Grace = 2 * time.Second
	}
	if d.Log == nil {
		d.Log = func(string) {}
	}
	if d.After == nil {
		d.After = func(t time.Duration, f func()) { time.AfterFunc(t, f) }
	}
	return d
}

// KillTurnCommands is killTurnCommands: SIGTERM the groups then every pid,
// SIGKILL what is left after the grace. Returns how many were signalled.
func KillTurnCommands(plan TurnCommandPlan, deps KillDeps) int {
	d := deps.fill()
	if len(plan.Pids) == 0 && len(plan.Groups) == 0 {
		return 0
	}
	fire := func(sig Signal) int {
		n := 0
		for _, g := range plan.Groups {
			if d.Signal(-g, sig) == nil {
				n++
			}
		}
		for _, p := range plan.Pids {
			if d.Signal(p, sig) == nil {
				n++
			}
		}
		return n
	}
	names := make([]string, len(plan.Roots))
	for i, r := range plan.Roots {
		names[i] = fmt.Sprintf("%d %s", r.Pid, filepath.Base(r.Comm))
	}
	d.Log(fmt.Sprintf("[ACP] Stop → killing the turn's command(s): %s (%d process(es))", strings.Join(names, ", "), len(plan.Pids)))
	n := fire(SIGTERM)
	if d.Grace > 0 {
		d.After(d.Grace, func() { fire(SIGKILL) })
	}
	return n
}

// KillPlan is planAcpKill: the Windows tree kill, or nil where the
// platform kills by signal.
func KillPlan(goos string, pid int) []string {
	if pid <= 0 || goos != "windows" {
		return nil
	}
	return []string{"taskkill", "/pid", strconv.Itoa(pid), "/T", "/F"}
}

// DisposeDeps is DisposeDeps.
type DisposeDeps struct {
	KillDeps
	GOOS          string // default runtime.GOOS
	Run           func(argv []string)
	ListProcesses func() []ProcessInfo
	// Immediate: app quit — SIGKILL the tree now.
	Immediate bool
}

// DisposeAgent is disposeAcpProvider: the tree is read before forceCleanup
// (which SIGTERMs the direct child, after which its children are
// reparented), then every descendant is signalled; once more with SIGKILL
// after the grace. Best-effort throughout.
func DisposeAgent(pid int, forceCleanup func(), deps DisposeDeps) {
	d := deps.KillDeps.fill()
	goos := deps.GOOS
	if goos == "" {
		goos = runtimeGOOS
	}
	list := deps.ListProcesses
	if list == nil {
		list = ListProcesses
	}
	plan := KillPlan(goos, pid)
	var descendants []int
	if pid > 0 && plan == nil {
		descendants = DescendantsOf(pid, list())
	}
	if forceCleanup != nil {
		func() {
			defer func() {
				if r := recover(); r != nil {
					d.Log(fmt.Sprintf("[ACP] forceCleanup threw: %v", r))
				}
			}()
			forceCleanup()
		}()
	}
	if plan != nil {
		d.Log(fmt.Sprintf("[ACP] killing agent tree pid=%d", pid))
		run := deps.Run
		if run == nil {
			run = defaultRun
		}
		run(plan)
		return
	}
	if pid <= 0 {
		return
	}
	tree := append([]int{pid}, descendants...)
	if len(descendants) > 0 {
		d.Log(fmt.Sprintf("[ACP] killing agent tree pid=%d (+%d descendants)", pid, len(descendants)))
	}
	if deps.Immediate {
		for _, t := range tree {
			_ = d.Signal(t, SIGKILL)
		}
		return
	}
	for _, t := range descendants {
		_ = d.Signal(t, SIGTERM)
	}
	if d.Grace <= 0 {
		return
	}
	d.After(d.Grace, func() {
		killed := 0
		for _, t := range tree {
			if d.Signal(t, SIGKILL) == nil {
				killed++
			}
		}
		if killed > 0 {
			d.Log(fmt.Sprintf("[ACP] %d agent process(es) of pid=%d outlived SIGTERM — SIGKILLed", killed, pid))
		}
	})
}

func defaultRun(argv []string) {
	cmd := exec.Command(argv[0], argv[1:]...)
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		log.Printf("[ACP] %s: %v", argv[0], err)
		return
	}
	go func() { _ = cmd.Wait() }()
}
