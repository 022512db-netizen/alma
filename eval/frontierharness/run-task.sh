#!/bin/sh
# One FrontierHarness trial with Alma as the harness. This is the --cmd template
# for the official run-trials.sh:
#
#   --cmd '/work/harness/eval/frontierharness/run-task.sh {suite} {task} {model} {jobs}'
#
# It dispatches to the official runner for the suite (Harbor for terminal-bench,
# Pier for datacurve/DeepSWE) with Alma's external-agent adapter, then flattens
# the runner's result.json into {jobs}/00-summary/result.json so the official
# extractor finds reward/cost/turns at top level. The runner's own documents are
# left untouched next to it.
set -u
SUITE=$1; TASK=$2; MODEL=$3; JOBS=$4
HERE=$(cd "$(dirname "$0")" && pwd)
HARNESS_DIR=$(cd "$HERE/../.." && pwd)
export PATH="$HOME/.local/bin:/usr/local/bin:$PATH"
export PYTHONPATH="$HERE${PYTHONPATH:+:$PYTHONPATH}"
export ALMA_FH_HARNESS_DIR="$HARNESS_DIR"
export ALMA_FH_PORT="${ALMA_FH_PORT:-23100}"
export ALMA_FH_NODE_BIN="${ALMA_FH_NODE_BIN:-/work/alma/node-linux-x64}"
export ALMA_FH_LOG_DIR="${ALMA_FH_LOG_DIR:-/work/alma/logs}"
mkdir -p "$JOBS"

# Runta wraps runc (/usr/local/sbin/runc -> /opt/runta/runta-runc) to inject its own
# PID 1 into every container, and that init never exits once its child has: any
# short-lived container hangs (`docker run --rm img true` never returns), so every
# Dockerfile RUN step hangs under BuildKit and the classic builder alike. Pier's
# separate verifier environment builds tests/Dockerfile, which would sit in that
# hang until the 1800 s verifier timeout (README deviation 10). Point the daemon's
# runc at the real binary; the egress CA the wrapper used to mount is supplied by
# /work/runta-ca-overlay.yaml for Harbor, and DeepSWE containers have no network.
if [ "$(readlink /usr/local/sbin/runc 2>/dev/null)" = /opt/runta/runta-runc ]; then
  ln -sfn /usr/bin/runc /usr/local/sbin/runc
fi

# Bring Alma up before the runner starts its clock (agent setup has its own,
# shorter, timeout).
node "$HERE/alma-drive.mjs" ensure-server --port "$ALMA_FH_PORT" >"$JOBS/alma-ensure.log" 2>&1 || {
  echo "alma server failed to start; see $JOBS/alma-ensure.log" >&2
  cat "$JOBS/alma-ensure.log" >&2
  exit 70
}

case "$SUITE" in
  terminal-bench)
    OVERLAY=""
    [ -f /work/runta-ca-overlay.yaml ] && OVERLAY="--extra-docker-compose /work/runta-ca-overlay.yaml"
    # shellcheck disable=SC2086
    harbor run -d terminal-bench@2.0 -i "$TASK" -a alma_harbor_agent:AlmaAgent -m "$MODEL" \
      --jobs-dir "$JOBS" $OVERLAY -r 2 -y
    rc=$? ;;
  datacurve)
    # The official template passes --output-dir, which datacurve-pier 0.3.1 does not
    # have (its flag is --jobs-dir / -o).
    pier run -p "/work/deep-swe/tasks/$TASK" --agent-import-path alma_pier_agent:AlmaAgent --model "$MODEL" \
      --jobs-dir "$JOBS" -y
    rc=$? ;;
  *)
    echo "unknown suite: $SUITE" >&2
    exit 64 ;;
esac

python3 "$HERE/alma_fh_common.py" summarize "$JOBS" >/dev/null 2>"$JOBS/summarize.err" || echo "summary failed; see $JOBS/summarize.err" >&2
# Evidence: Alma's own server log and the proxy's per-request usage log.
mkdir -p "$JOBS/00-summary"
cp "$ALMA_FH_LOG_DIR"/alma-server.log "$JOBS/00-summary/" 2>/dev/null || true
cp "$ALMA_FH_LOG_DIR"/fw-usage.jsonl "$JOBS/00-summary/" 2>/dev/null || true
cp "$ALMA_FH_LOG_DIR"/fw-proxy.log "$JOBS/00-summary/" 2>/dev/null || true
exit $rc
