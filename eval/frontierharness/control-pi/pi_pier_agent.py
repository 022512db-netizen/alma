"""Pier external agent that runs Pi, the published FrontierHarness baseline
("pi-responses"), inside the DeepSWE task container.

datacurve-pier 0.3.1 ships no Pi agent, so this class is the Pier-side twin of
Harbor 0.22.0's built-in one (harbor/agents/installed/pi.py): the same nvm +
Node 22 + ``npm install -g --ignore-scripts @earendil-works/pi-coding-agent``
install, the same ``models.json`` custom provider (``harbor-endpoint``), the
same ``pi --print --mode json`` command line and the same usage parser. Use it
with

    pier run -p /work/deep-swe/tasks/<task> --agent-import-path pi_pier_agent:Pi \
      --model openai/accounts/fireworks/models/kimi-k3 \
      --ak version=0.84.2 --ak model_api=openai-responses --jobs-dir <jobs> -y

with ``OPENAI_BASE_URL`` / ``OPENAI_API_KEY`` in the environment (Harbor reads
the same two variables for its ``openai`` provider).

DeepSWE tasks are air-gapped (``allow_internet = false``). Pier's way to give an
in-container agent inference access is :meth:`network_allowlist`: it builds a
squid CONNECT proxy sidecar and hands the agent ``HTTP(S)_PROXY``. Pi's HTTP
client is Node's global ``fetch``, which only honours those variables with
``NODE_USE_ENV_PROXY=1`` (Node >= 22.21); that variable is set for the run.

One Runta specific that Harbor gets from /work/runta-ca-overlay.yaml and that a
Pier container has to be given explicitly (the Runta runc wrapper that used to
mount it is disabled, see README deviation 10): the Runta egress CA. Pier bakes
the install steps into the task image at ``docker build`` time, so nothing can
be uploaded into the container first; the root install step therefore carries
the CA PEM inline, installs it into the system trust store
(``update-ca-certificates``) and the agent step and the run export it as
``NODE_EXTRA_CA_CERTS`` (Node/npm/Pi do not read the system store).
"""

from __future__ import annotations

import json
import os
import shlex
from pathlib import Path, PurePosixPath
from typing import Any
from urllib.parse import urlparse

from pier.agents.installed.base import BaseInstalledAgent, with_prompt_template
from pier.environments.base import BaseEnvironment
from pier.models.agent.context import AgentContext
from pier.models.agent.install import AgentInstallSpec, InstallStep
from pier.models.agent.network import NetworkAllowlist

_PI_PACKAGE = "@earendil-works/pi-coding-agent"
_NVM_VERSION = "v0.40.2"  # harbor.agents.installed.node_install
_NODE_MAJOR = 22

_PI_CONFIG_DIR_ENV = "PI_CODING_AGENT_DIR"
_REMOTE_PI_CONFIG_DIR = PurePosixPath("/tmp/harbor-pi-agent")
_MODELS_FILENAME = "models.json"
_CUSTOM_PROVIDER = "harbor-endpoint"

# Runta egress CA on the runtime host (the same file /work/runta-ca-overlay.yaml
# mounts into Harbor containers); it is installed at the same path inside the
# task image so the system trust store (update-ca-certificates) picks it up.
_HOST_CA_CERT = Path("/usr/local/share/ca-certificates/runta-egress.crt")
_REMOTE_CA_CERT = "/usr/local/share/ca-certificates/runta-egress.crt"

# Hosts the in-container install needs (nvm script, Node tarball, npm registry).
_INSTALL_DOMAINS = ("raw.githubusercontent.com", "nodejs.org", "registry.npmjs.org")


def _nvm_node_install_snippet(node_major: int = _NODE_MAJOR) -> str:
    """Verbatim harbor.agents.installed.node_install.nvm_node_install_snippet."""
    return (
        f"curl -o- https://raw.githubusercontent.com/nvm-sh/nvm/{_NVM_VERSION}/install.sh | env -u NODE_VERSION bash && "
        'export NVM_DIR="$HOME/.nvm" && '
        '\\. "$NVM_DIR/nvm.sh" || true && '
        "command -v nvm &>/dev/null || { echo 'Error: NVM failed to load' >&2; exit 1; } && "
        f"nvm install {node_major} && nvm alias default {node_major} && npm -v"
    )


class Pi(BaseInstalledAgent):
    _OUTPUT_FILENAME = "pi.txt"

    def __init__(self, *args, model_api: str | None = None, **kwargs):
        super().__init__(*args, **kwargs)
        if model_api is not None and not isinstance(model_api, str):
            raise TypeError("model_api must be a string")
        self._model_api = model_api.strip() or None if model_api is not None else None
        self._ca_pem = _HOST_CA_CERT.read_text() if _HOST_CA_CERT.is_file() else None

    @staticmethod
    def name() -> str:
        return "pi"

    def get_version_command(self) -> str | None:
        return ". ~/.nvm/nvm.sh; pi --version"

    def parse_version(self, stdout: str) -> str:
        return stdout.strip().splitlines()[-1].strip()

    # -- trust + egress -------------------------------------------------------

    def _ca_env(self) -> dict[str, str]:
        if self._ca_pem is None:
            return {}
        return {"NODE_EXTRA_CA_CERTS": _REMOTE_CA_CERT}

    def _ca_install_snippet(self) -> str:
        """Shell that installs the Runta egress CA into the image's trust store."""
        if self._ca_pem is None:
            return "true"
        pem = self._ca_pem.strip() + "\n"
        assert "RUNTA_EGRESS_CA_PEM" not in pem
        return (
            "(command -v update-ca-certificates >/dev/null || (apt-get update && apt-get install -y ca-certificates)) && "
            f"cat > {shlex.quote(_REMOTE_CA_CERT)} <<'RUNTA_EGRESS_CA_PEM'\n{pem}RUNTA_EGRESS_CA_PEM\n"
            f"chmod 644 {shlex.quote(_REMOTE_CA_CERT)} && update-ca-certificates"
        )

    def _endpoint_host(self) -> str | None:
        base_url = self._get_env("OPENAI_BASE_URL") or self._get_env("OPENAI_API_BASE")
        if not base_url:
            return None
        return (urlparse(base_url).hostname or "").lower() or None

    def network_allowlist(self) -> NetworkAllowlist:
        domains = list(_INSTALL_DOMAINS)
        if host := self._endpoint_host():
            domains.append(host)
        return NetworkAllowlist(domains=domains)

    # -- install --------------------------------------------------------------

    def install_spec(self) -> AgentInstallSpec:
        version_spec = f"@{self._version}" if self._version else "@latest"
        ca_env = self._ca_env()
        return AgentInstallSpec(
            agent_name=self.name(),
            version=self._version,
            steps=[
                InstallStep(
                    user="root",
                    env={"DEBIAN_FRONTEND": "noninteractive"},
                    # harbor: ensure_system_dependencies(environment, ("curl",)),
                    # plus the Runta egress CA (see module docstring).
                    run=(
                        "set -euo pipefail; "
                        "(command -v curl >/dev/null || (apt-get update && apt-get install -y curl)) && "
                        f"{self._ca_install_snippet()}"
                    ),
                ),
                InstallStep(
                    user="agent",
                    env=ca_env or None,
                    run=(
                        "set -euo pipefail; "
                        f"{_nvm_node_install_snippet()} && "
                        f"npm install -g --ignore-scripts {_PI_PACKAGE}{version_spec} && "
                        "pi --version"
                    ),
                ),
            ],
            verification_command=self.get_version_command(),
        )

    async def setup(self, environment: BaseEnvironment) -> None:
        config_dir = shlex.quote(_REMOTE_PI_CONFIG_DIR.as_posix())
        await self.exec_as_agent(
            environment, command=f"mkdir -p {config_dir} && chmod 700 {config_dir}"
        )
        await super().setup(environment)

    # -- run ------------------------------------------------------------------

    def _build_custom_models_json(self, model_id: str) -> dict[str, Any]:
        endpoint = self._get_env("OPENAI_BASE_URL") or self._get_env("OPENAI_API_BASE")
        if endpoint is None:
            raise ValueError("Pi custom endpoints require OPENAI_BASE_URL")
        if self._model_api is None:
            raise ValueError("Pi custom endpoints require the model_api agent argument")
        if not self._get_env("OPENAI_API_KEY"):
            raise ValueError("Pi custom endpoints require OPENAI_API_KEY")
        return {
            "providers": {
                _CUSTOM_PROVIDER: {
                    "baseUrl": endpoint,
                    "apiKey": "$OPENAI_API_KEY",
                    "api": self._model_api,
                    "models": [{"id": model_id}],
                }
            }
        }

    async def _write_custom_models_json(
        self, environment: BaseEnvironment, models_json: dict[str, Any]
    ) -> None:
        local = self.logs_dir / _MODELS_FILENAME
        local.write_text(json.dumps(models_json, indent=2) + "\n")
        remote = (_REMOTE_PI_CONFIG_DIR / _MODELS_FILENAME).as_posix()
        await environment.upload_file(local, remote)
        await self.exec_as_root(environment, command=f"chmod 644 {shlex.quote(remote)}")

    @with_prompt_template
    async def run(
        self, instruction: str, environment: BaseEnvironment, context: AgentContext
    ) -> None:
        escaped_instruction = shlex.quote(instruction)

        if not self.model_name or "/" not in self.model_name:
            raise ValueError("Model name must be in the format provider/model_name")
        _provider, model_id = self.model_name.split("/", 1)

        env = self.build_process_env()
        for key in ("OPENAI_API_KEY", "OPENAI_BASE_URL"):
            if value := self._get_env(key):
                env[key] = value
        env.update(self._ca_env())
        # Node's global fetch honours HTTP(S)_PROXY only with this switch; Pier's
        # filtered egress is a proxy sidecar, so the run needs it.
        env["NODE_USE_ENV_PROXY"] = "1"

        await self._write_custom_models_json(
            environment, self._build_custom_models_json(model_id)
        )
        pi_env_prefix = f"{_PI_CONFIG_DIR_ENV}={shlex.quote(_REMOTE_PI_CONFIG_DIR.as_posix())} "
        model_args = f"--provider {_CUSTOM_PROVIDER} --model {model_id} "

        await self.exec_as_agent(
            environment,
            command=(
                f". ~/.nvm/nvm.sh; "
                f"{pi_env_prefix}pi --print --mode json "
                f"--session-dir /logs/agent/pi/sessions "
                f"{model_args}"
                f"{escaped_instruction} "
                f'2>&1 </dev/null | grep -v \'"type":"message_update"\' | stdbuf -oL tee /logs/agent/{self._OUTPUT_FILENAME}'
            ),
            env=env,
        )

    def populate_context_post_run(self, context: AgentContext) -> None:
        output_file = self.logs_dir / self._OUTPUT_FILENAME
        if not output_file.exists():
            return

        total_input_tokens = 0
        total_output_tokens = 0
        total_cache_read_tokens = 0
        total_cost = 0.0
        assistant_messages = 0

        for line in output_file.read_text().splitlines():
            line = line.strip()
            if not line:
                continue
            try:
                event = json.loads(line)
                if event.get("type") == "message_end":
                    message = event.get("message") or {}
                    if message.get("role") == "assistant":
                        assistant_messages += 1
                        usage = message.get("usage") or {}
                        total_input_tokens += usage.get("input", 0)
                        total_output_tokens += usage.get("output", 0)
                        total_cache_read_tokens += usage.get("cacheRead", 0)
                        cost = usage.get("cost") or {}
                        total_cost += cost.get("total", 0.0)
            except (json.JSONDecodeError, AttributeError, TypeError):
                continue

        context.n_input_tokens = total_input_tokens + total_cache_read_tokens
        context.n_output_tokens = total_output_tokens
        context.n_cache_tokens = total_cache_read_tokens
        context.cost_usd = total_cost if total_cost > 0 else None
        context.n_agent_steps = assistant_messages or None
