package remotehosts

import (
	"database/sql"
	"time"
)

// Host is a remote_hosts row for the groups outside this one that run ssh
// themselves (B73: the remote preview servers).
type Host struct{ h host }

// LookupHost is databaseService.getRemoteHostById: nil when there is none.
func LookupHost(db *sql.DB, id string) (*Host, error) {
	h, err := (&Service{DB: func() *sql.DB { return db }}).hostByID(id)
	if err != nil || h == nil {
		return nil, err
	}
	return &Host{h: *h}, nil
}

// Name is the host's display name.
func (h *Host) Name() string { return h.h.name }

// Target is its ssh target.
func (h *Host) Target() string { return h.h.target }

// SSHArgs is buildSshArgs(host): the non-tty flags.
func (h *Host) SSHArgs() []string { return buildSshArgs(h.h) }

// Exec is execOnHost(host, script, {timeoutMs}): what the script printed
// and its exit code, with the markStatus calls the run made (replay them
// on Node's remoteHostService with the Service's Report).
func (h *Host) Exec(script string, timeout time.Duration) (stdout string, code int, ms []any, err error) {
	var st marks
	r, err := execOnHost(h.h, script, timeout, &st)
	return r.stdout, r.code, []any(st), err
}

// Shq is shq(): one POSIX single-quoted word.
func Shq(s string) string { return shq(s) }

// RemoteCdExpr is remoteCdExpr(path).
func RemoteCdExpr(p string) string { return remoteCdExpr(p) }

// SSHBin is sshBin(): ALMA_SSH_BIN or the ssh on PATH.
func SSHBin() string { return sshBin() }
