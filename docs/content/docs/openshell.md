---
title: OpenShell Sandboxes
weight: 6
---

`claude-forge openshell` runs Claude Code in an
[OpenShell](https://github.com/NVIDIA/OpenShell) sandbox instead of a Docker
container. It is a separate runtime with a different model from
`claude-forge start`:

- **Not tied to a git repository.** Each sandbox has its own persistent
  workspace (`~/work`). The directory you run `start` from, a git repository
  or not, is [bind-mounted](#mounting-the-current-directory) into it, so the
  agent edits your files directly. Repositories you name are cloned into the
  workspace when the sandbox is created, and the agent clones any others it
  needs, several side by side. Nothing else on your machine is mounted: work
  outside the mount reaches you through what the agent pushes.
- **No gateway or git proxy.** Network access comes from a generated OpenShell
  policy: an allowlist of Anthropic, GitHub, PyPI, npm, AWS, GCP, Go modules
  and a few documentation and status sites, which you can
  [extend or replace](#customizing-the-network-policy). Anything else is
  blocked.
- **Credentials never enter the sandbox.** The Claude and GitHub credentials
  are held by OpenShell *providers*. The sandbox only sees placeholders, which
  OpenShell replaces with the real values on requests to Anthropic and GitHub.
  You never log in inside a sandbox.

## Prerequisites

- The `openshell` CLI and a running gateway (`openshell status`)
- The same Claude login `claude-forge start` uses: `ANTHROPIC_API_KEY`,
  `CLAUDE_CODE_OAUTH_TOKEN`, or your `claude` login in `~/.claude`. Nothing
  extra to set up.
- Optionally, a GitHub token: `GITHUB_TOKEN`, `GH_TOKEN`, or `gh auth token`.
  Without one, only public repositories can be cloned.

## Quick start

```bash
# Create a sandbox with two repositories cloned and start Claude Code in it
claude-forge openshell start api-work --repo octo/api --repo octo/web -p "..."

# Exit Claude Code; the sandbox keeps running. Later:
claude-forge openshell connect api-work   # continues the last conversation
claude-forge openshell stop api-work      # stop; the workspace is kept
claude-forge openshell connect api-work   # starts it again and continues
claude-forge openshell delete api-work    # removes the sandbox and its workspace
```

## Commands

| Command | What it does |
| --- | --- |
| `openshell start <name>` | Creates a sandbox, bind-mounts the current directory into it, and starts Claude Code in `~/work`. Flags: `--repo owner/name` (repeatable), `-p/--prompt`, `--agent`, `--no-skip-permissions`, `--remote-control`, `--no-mount-current-dir` |
| `openshell connect <name>` | Runs Claude Code again with `--continue` (or in a new conversation when there is none it can continue, such as after only `claude -p` runs), starting the sandbox first if it is stopped. Flags: `--agent`, `--no-skip-permissions`, `--remote-control` |
| `openshell list` | Lists the sandboxes claude-forge created (labelled `claude-forge=true`) |
| `openshell stop <name>` | Stops a sandbox, keeping its workspace |
| `openshell delete <name>` | Deletes a sandbox **and its workspace**. Push any work first |
| `openshell auth` | Re-syncs the Claude and GitHub credentials to OpenShell; running sandboxes pick them up within seconds |
| `openshell policy` | Prints the policy new sandboxes get, including your `openshell.policy` extensions or the `openshell.policy_file` contents. Flag: `--no-github-token` |

## Credentials

`start` and `connect` copy your current Claude credential into OpenShell each
time, so a sandbox always starts with a valid token. With a `claude` login,
that is the short-lived access token from `~/.claude/.credentials.json`. The
refresh token never leaves your machine, because a sandbox that refreshed it
would sign out your host's Claude Code. If an access token expires while you
are attached (after roughly eight hours), run `claude` on the host to refresh
the login, then reconnect or run `claude-forge openshell auth`. Running
sandboxes pick up the new token within seconds.

The GitHub token is stored the first time a sandbox needs it. Run
`claude-forge openshell auth` after rotating it.

## Remote Control

With a `claude` login on your machine, you can drive a sandbox's Claude Code
from claude.ai or the Claude app with Remote Control: pass `--remote-control`
to `start` or `connect` (the session is named after the sandbox), or run
`/remote-control` inside the session. Claude Code asks once
per sandbox whether to enable Remote Control; answer it in the terminal.

Remote Control does not work with `ANTHROPIC_API_KEY` or with a
`CLAUDE_CODE_OAUTH_TOKEN` from `claude setup-token`: those are inference-only,
and `--remote-control` fails with them. Unset them to use your `claude` login.

To make this work, every `start` and `connect` with a `claude` login writes
`~/.claude/.credentials.json` in the sandbox from the OpenShell provider's
placeholder, and runs Claude Code with `CLAUDE_CODE_OAUTH_TOKEN` unset so it
uses that file. It also copies the account and organization IDs and plan tiers
from the `oauthAccount` in your `~/.claude.json`, which Remote Control needs to
check eligibility. The real access token and the refresh token never enter
the sandbox, and claude-forge does not copy your email address or name. Claude
Code in the sandbox does fetch your account profile (including them) from
Anthropic, as it does on any machine you log in on.

## What happens at creation

Before Claude Code starts in a new sandbox, `start`:

- **Clones repositories.** `openshell.repositories` and every `--repo` are
  cloned over HTTPS into `~/work/<name>`. When two repositories share a name,
  the later one goes to `~/work/<owner>-<name>`. A directory that already
  exists is skipped.
- **Installs Claude Code plugins.** Unless `openshell.plugins` is set, these
  are the plugins enabled on your machine (`enabledPlugins` in
  `~/.claude/settings.json`). Each plugin's marketplace is added first, from
  the source in your `~/.claude/plugins/known_marketplaces.json`. A
  marketplace you added from a local directory is added from that
  directory's GitHub `origin` remote instead.

A repository or plugin that fails (a typo, no access, an unknown marketplace)
prints a warning and the session starts anyway. `connect` does neither again:
the sandbox keeps what it cloned and installed, and the plugins stay enabled.

## What is copied into a sandbox

Every `start` and `connect` refreshes `~/.claude` in the sandbox from your
machine:

- your `~/.claude/CLAUDE.md`, after generated instructions about the sandbox
- `~/.claude/rules`, `agents`, `commands` and `skills`, with symlinks resolved.
  Symlinks are followed even when they point outside `~/.claude`, so whatever
  they point to is uploaded into the sandbox; a link back to a directory
  already being copied is skipped.
- `~/.config/claude-forge/settings.json`, minus the settings that only work in
  the Docker runtime: MCP servers, plugins and OpenTelemetry exporters. The
  plugins and marketplaces the sandbox installed itself are kept.

- each file in `openshell.uploads`, with its permission bits (a `0600` file
  stays `0600`). See [Uploading files](#uploading-files).

`start` also seeds `~/.claude.json` (onboarding done, your theme, the workspace
trusted) and `~/.gitconfig` (your global git `user.name`/`user.email`, and a
credential helper for GitHub over HTTPS). After that the sandbox owns them, so
`connect` leaves them alone, except for the `claude` login details described
in [Remote Control](#remote-control).

The git identity comes from `git config --get` in the directory you run
claude-forge from. Set it globally (`git config --global user.name ...`) if
you want commits made in sandboxes to carry it.

## Configuration

```yaml
# ~/.config/claude-forge/config.yaml
openshell:
  gateway: ""          # OpenShell gateway name (default: the CLI's active gateway)
  image: ""            # sandbox image (default: images.agent)
  # Cloned into ~/work when a sandbox is created, before any --repo.
  repositories:
    - octo/api
  # Claude Code plugins installed when a sandbox is created.
  # Leave the key out to install the plugins enabled on your machine;
  # set it to [] to install none.
  plugins:
    - michael-config@michael-freling
  github:
    # Limit git push and GitHub REST API writes to these repositories.
    # Empty (the default) allows whatever the GitHub token allows.
    push_repos:
      - octo/api
      - octo/web
  # Extend the generated network policy (see below).
  policy:
    allow:             # any traffic, uninspected
      - api.example.com
      - "**.example.org"
      - db.example.com:5432
    read_only:         # GET, HEAD and OPTIONS only
      - docs.example.com
    passthrough:       # TLS end to end (not terminated by OpenShell)
      - host.openshell.internal:16443
      - 34.71.82.245:443    # an IP address works too, e.g. a GKE API endpoint
    disable:           # built-in groups to drop
      - aws
  # Or replace it: a full OpenShell policy, used verbatim.
  # Cannot be combined with openshell.policy.
  # policy_file: sandbox-policy.yaml
  # Bind-mount the directory 'openshell start' runs from (default: true).
  mount_current_dir: true
  # Host files copied into every sandbox on start and every connect.
  # source: ~ is your home, relative is relative to ~/.config/claude-forge.
  # target: ~/... or an absolute path, inside the sandbox home.
  uploads:
    - source: ~/.kube/claude-forge-sandbox.yaml
      target: ~/.kube/config
```

With `push_repos` set, the agent can still read and clone any repository the
token can access, but OpenShell blocks the following:

- `git push` to any other repository
- REST API writes (`POST`/`PUT`/`PATCH`/`DELETE`) outside `/repos/<listed repo>`
- every GraphQL mutation, because a mutation cannot be scoped to a repository
  by its URL

The setting takes effect for sandboxes created afterwards. Running sandboxes
keep the rules they started with.

## Uploading files

`openshell.uploads` copies host files into every sandbox: on `start`, and again
on every `connect`, so a file you change on your machine, such as a rotated
token, reaches existing sandboxes the next time you connect. Each entry is a
single file; its parent directories are created in the sandbox.

```yaml
openshell:
  uploads:
    - source: ~/.kube/claude-forge-sandbox.yaml   # a kubeconfig made for the agent
      target: ~/.kube/config
```

- **Everything listed reaches the agent.** Upload credentials made for it, never
  your own: for Kubernetes, a kubeconfig holding only a ServiceAccount token whose
  RBAC grants what the agent needs, not a copy of `~/.kube/config`.
- A missing source, or one that is a directory, prints a warning and is skipped.
  A failed upload into the sandbox stops `start`/`connect`.
- The target must be inside the sandbox home. Uploads run after claude-forge's own
  files, so pointing one at `~/.claude/...` or `~/.gitconfig` overwrites them.
- A host service the file points at still needs a network rule. For a local
  MicroK8s API server, put `host.openshell.internal:16443` under
  `openshell.policy.passthrough` (not `allow`: OpenShell cannot verify its
  self-signed certificate), and in the kubeconfig use
  `server: https://host.openshell.internal:16443` with
  `tls-server-name: kubernetes`, a name the MicroK8s certificate lists.

## Mounting the current directory

`openshell start` bind-mounts the directory it runs from into the new sandbox,
read-write, at `~/work/<directory name>`. It does not matter whether the
directory is a git repository. The agent works on your files in place, with
your uncommitted changes, and you see its edits as it makes them. The agent's
instructions name the mount and tell it not to discard work it did not create.

```bash
cd ~/src/my-blog
claude-forge openshell start blog    # mounted at ~/work/my-blog
```

- **The mount is fixed when the sandbox is created.** `connect` keeps it,
  wherever you run `connect` from. To mount a different directory, start a new
  sandbox.
- **Turn it off** for one sandbox with `--no-mount-current-dir`, or for all
  of them with `openshell.mount_current_dir: false`.
- **Your home directory is never mounted**, nor any directory that contains
  it (such as `/`). Running `start` from there fails; pass
  `--no-mount-current-dir` or `cd` into a project first.
- **Symlinks are resolved**: the real path is mounted.
- **File ownership:** the sandbox runs as UID 1000. If your host user has a
  different UID, the agent may be unable to write to the mount, and git may
  report "dubious ownership".

### Gateway setup

OpenShell refuses host bind mounts unless the gateway allows them. Add this to
the gateway's configuration file, usually `~/.config/openshell/gateway.toml` (or the
file passed with `--config` / `OPENSHELL_GATEWAY_CONFIG`), and restart it:

```toml
[openshell]
version = 2                          # required: the gateway refuses a file without it

[openshell.drivers.docker]           # or [openshell.drivers.podman]
allow_driver_config = true
enable_bind_mounts = true

[openshell.drivers.docker.resource_admission]
enabled = false
```

- If the file already has an `[openshell.drivers.docker]` table, add the two keys to
  it: a second copy of the same table header is invalid TOML.
- Check the file before restarting: `openshell-gateway config preflight --path
  ~/.config/openshell/gateway.toml`, then `systemctl --user restart openshell-gateway`.
- Drop-in files in `gateway.d/` next to it are only read from OpenShell v0.1.12. On
  older versions, put the settings in `gateway.toml` itself.

`allow_driver_config` lets claude-forge send the mount with the sandbox
(`openshell sandbox create --driver-config-json`), `enable_bind_mounts` allows
host paths, and resource admission has to be off because it rejects raw bind
mounts. If the gateway is not set up this way, `start` fails with these
instructions. Only the Docker and Podman drivers take the mount: with another
driver, the sandbox is created without it and `start` prints a warning.

OpenShell warns that host bind mounts can weaken the sandbox's isolation and
filesystem controls. The sandbox can read and write everything under the
mounted directory, and only that directory.

The host path is resolved by the gateway's container runtime, so the gateway
must run on the machine you run `start` on.

## Customizing the network policy

The generated policy is a set of built-in groups: `claude_code`, `github`,
`python` (PyPI), `nodejs` (npm), `aws`, `gcp`, and `read_only` (Go modules,
documentation sites and `www.githubstatus.com`, `GET`/`HEAD`/`OPTIONS` only). There are two ways to
change it:

- **Extend it** with `openshell.policy`. `allow` hosts take any traffic,
  uninspected, like the built-in groups; `read_only` hosts only `GET`, `HEAD`
  and `OPTIONS` requests; `passthrough` hosts are relayed as raw TCP with TLS
  left to the client. They become the `custom_allow`, `custom_read_only` and
  `custom_passthrough` rules. `disable` drops built-in groups by name.

  `allow` and `read_only` hosts still have their TLS terminated by OpenShell,
  which presents its own certificate for the host and verifies the server's
  certificate against public CAs. A service with a private or self-signed CA,
  such as a local Kubernetes API server, fails that check: list it under
  `passthrough` (`protocol: tcp`, `tls: skip`), so the client completes TLS
  with the server itself. A hostname becomes a raw TCP endpoint
  (`protocol: tcp`); an IP address, such as a GKE control plane's public
  endpoint, is written without a protocol, because OpenShell refuses IP
  addresses for `protocol: tcp` but relays them on its proxy path, still
  without terminating TLS. Services on your machine are reached as
  `host.openshell.internal`, for example `host.openshell.internal:16443` for
  MicroK8s.
- **Replace it** with `openshell.policy_file`, a complete
  [OpenShell policy](https://github.com/NVIDIA/OpenShell) that is used
  verbatim. `~` expands to your home directory, and a relative path is
  relative to `~/.config/claude-forge`. Start from the output of
  `claude-forge openshell policy`.

Entries are `host` or `host:port` (port 443 by default). A wildcard, `*` for
one label or `**` for one or more, may only be the whole first label of a host
with at least three labels, such as `**.example.org`. claude-forge rejects
invalid entries when it loads the config, along with `api.anthropic.com`,
`github.com`, `api.github.com` and `uploads.github.com` on port 443 and any
wildcard that matches them: the Claude and GitHub providers inspect those
hosts to swap in credentials, and OpenShell rejects overlapping endpoints
that disagree on inspection. Loopback, link-local and cloud metadata
addresses are always blocked by OpenShell, so they are rejected too. A
`policy_file` only has to be valid YAML; claude-forge prints a warning when it
lists a provider-owned host.

The agent's instructions name the hosts you added and leave out the groups
you disabled (with a `policy_file`, they only say the policy is yours).

A policy change applies to sandboxes created afterwards. To open a host in a
running sandbox, update its policy directly:

```bash
openshell policy update api-work --add-endpoint api.example.com:443 --binary '/**' --wait
```

Keep `--binary '/**'`: with OpenShell 0.1.2, an endpoint added without it
stays blocked.

## Limitations

- No Docker inside the sandbox, and no MCP servers from the Docker runtime.
- No `gh` CLI in the image. The agent calls the GitHub API with `curl` and the
  `$GITHUB_TOKEN` placeholder.
- git over SSH has no key. Use HTTPS remotes.
- Hosts outside the allowlist are unreachable. Check
  `claude-forge openshell policy` for the full list, and
  [customize it](#customizing-the-network-policy) to add hosts.
