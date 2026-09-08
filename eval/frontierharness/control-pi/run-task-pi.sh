#!/bin/sh
# One FrontierHarness trial with Pi 0.84.2 ("pi-responses", the published baseline)
# as the harness. --cmd template for the official run-trials.sh:
#
#   --cmd "sh -c 'ln -sfn /usr/bin/runc /usr/local/sbin/runc && exec /work/pi-control/run-task-pi.sh {suite} {task} {model} {jobs}'"
#
# terminal-bench goes through Harbor's built-in `pi` agent exactly as the published
# runs did; datacurve goes through Pier with pi_pier_agent.py (Pier ships no Pi
# agent). Both point Pi at Fireworks' OpenAI Responses endpoint via Harbor's
# `openai` provider variables, i.e. `-m openai/<kimi-k3 id>` with OPENAI_BASE_URL
# and `--ak model_api=openai-responses`. Afterwards the runner's result.json is
# flattened into {jobs}/00-summary/pi-summary.json as a readable digest. The
# official scorer reads the runner's leaf result.json directly -- the digest must
# not be named result.json, because calculate-cost.py scores a trial infra_invalid
# when {jobs} contains more than one leaf result.json.
set -u
SUITE=$1; TASK=$2; MODEL=$3; JOBS=$4
HERE=$(cd "$(dirname "$0")" && pwd)
export PATH="$HOME/.local/bin:/usr/local/bin:$PATH"
export PYTHONPATH="$HERE${PYTHONPATH:+:$PYTHONPATH}"
PI_VERSION=${PI_VERSION:-0.84.2}
PI_MODEL_API=${PI_MODEL_API:-openai-responses}
# The provider preset names the model fireworks_ai/<id>; Pi reaches Fireworks through
# Harbor's `openai` provider (the only one with a base-URL variable), so the route
# becomes openai/<id> against Fireworks' OpenAI-compatible Responses endpoint.
MODEL_ID=${MODEL#*/}
PI_MODEL="openai/$MODEL_ID"
export OPENAI_BASE_URL=${OPENAI_BASE_URL:-https://api.fireworks.ai/inference/v1}
# Runta injects the real Fireworks key into the Authorization header at egress
# (secret rule on api.fireworks.ai); the value the client sends is a placeholder.
export OPENAI_API_KEY=${FIREWORKS_API_KEY:-runta-secret-stub}
mkdir -p "$JOBS"
echo "pi-control: suite=$SUITE task=$TASK model=$PI_MODEL pi=$PI_VERSION api=$PI_MODEL_API base=$OPENAI_BASE_URL" >&2

# See README deviation 10 (Runta's runc wrapper hangs every short-lived container).
if [ "$(readlink /usr/local/sbin/runc 2>/dev/null)" = /opt/runta/runta-runc ]; then
  ln -sfn /usr/bin/runc /usr/local/sbin/runc
fi

case "$SUITE" in
  terminal-bench)
    OVERLAY=""
    [ -f /work/runta-ca-overlay.yaml ] && OVERLAY="--extra-docker-compose /work/runta-ca-overlay.yaml"
    # shellcheck disable=SC2086
    harbor run -d terminal-bench@2.0 -i "$TASK" -a pi -m "$PI_MODEL" \
      --ak "version=$PI_VERSION" --ak "model_api=$PI_MODEL_API" \
      --jobs-dir "$JOBS" $OVERLAY -r 2 -y
    rc=$? ;;
  datacurve)
    pier run -p "/work/deep-swe/tasks/$TASK" --agent-import-path pi_pier_agent:Pi --model "$PI_MODEL" \
      --ak "version=$PI_VERSION" --ak "model_api=$PI_MODEL_API" \
      --jobs-dir "$JOBS" -y
    rc=$? ;;
  *)
    echo "unknown suite: $SUITE" >&2
    exit 64 ;;
esac

python3 "$HERE/fh_summarize.py" "$JOBS" pi-responses >/dev/null 2>"$JOBS/summarize.err" || echo "summary failed; see $JOBS/summarize.err" >&2
exit $rc
