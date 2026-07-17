# deploy

Discover, inspect, and safely run local production deploys across a monorepo.

![Terminal demo](.github/assets/demo.gif)

`deploy` turns existing `deploy*.sh` scripts and Vercel links into a searchable catalog. It shows the exact command, working directory, Git state, and provider identity before anything runs. Your scripts remain the source of truth.

## Quickstart

macOS and Linux binaries are published for arm64 and amd64. Install the latest release into `~/.local/bin`:

```sh
curl -fsSLO https://raw.githubusercontent.com/nomaedigital/deploy/main/install.sh
sh install.sh
```

Run from any Git repository:

```sh
deploy                 # fuzzy terminal picker
deploy list            # inspect the catalog
deploy demo:api        # exact target or alias
deploy demo:app --dry-run
```

The launcher discovers `deploy*.sh` files and `.vercel/project.json` links without executing them. A `deploy.sh` next to a Vercel link remains authoritative, so existing build steps are preserved.

## Configuration

Commit `.deploy.yaml` at the repository root to add names, checks, explicit commands, discovery rules, and groups:

```yaml
version: 1

discovery:
  scripts:
    enabled: true
    include: ["deploy*.sh", "**/deploy*.sh"]
    exclude: ["examples/**"]
  vercel: true

rules:
  - match: "services/**/deploy*.sh"
    checks: [aws, sam]
    requires: [zip]
    risk: high

targets:
  "script:services/api/deploy-api":
    label: "API"
    aliases: ["demo:api"]
  "vercel:apps/web":
    label: "Web"
    aliases: ["demo:web"]
  "release:docs":
    label: "Documentation"
    cwd: docs
    command: [make, publish]
    checks: [docker]

groups:
  "demo:app":
    label: "Demo app"
    targets:
      - "script:services/api/deploy-api"
      - "vercel:apps/web"
```

Discovered script IDs are `script:<repository path without .sh>`; Vercel IDs are `vercel:<project directory>`. Explicit targets must use a repository-relative `cwd` and an argv-style `command`. Unknown configuration fields, checks, aliases, target references, and escaping paths are rejected.

Built-in checks are `aws`, `docker`, `sam`, and `vercel`. `requires` accepts any command that must exist on `PATH`. Groups execute canonical target IDs sequentially and stop at the first failure.

## Safety model

- Discovery only reads filenames, shell shebangs, and Vercel link metadata.
- Every deployment shows its exact argv and cwd plus branch, commit, and dirty state.
- AWS checks call `aws sts get-caller-identity` and block when identity cannot be verified.
- Confirmation defaults to no. Non-interactive deployment requires an exact target and `--yes`.
- `--dry-run` performs discovery and preflight but never confirms, executes, or writes history.
- Child processes inherit terminal streams and signals; credentials and command output are not persisted.
- Metadata-only history is stored with user-only permissions in the OS user config directory.

## Commands

```text
deploy [target-or-query]
deploy list [query] [--show-hidden]
deploy last
deploy history [--limit N]
deploy completion bash|fish|zsh
```

Global flags are `--repo`, `--dry-run`, `--yes`, and `--show-hidden`.

## Pin it in a repository

For reproducible team use, commit `.deploy.yaml`, a version file, and a tiny wrapper that downloads the matching GitHub Release archive and verifies it against `checksums.txt`. See [`examples/pinned`](examples/pinned) for a reusable pattern. This avoids vendoring the tool and makes upgrades reviewable.

If you previously kept a launcher inside a monorepo, move its generic configuration to `.deploy.yaml`, replace the source with the pinned wrapper, and map friendly names to the new path-derived IDs with aliases.

`deploy` complements CI/CD and task runners such as `just` and `mise`: it is a local deployment catalog and safety boundary, not a workflow engine. Windows support is deferred.

## Development

Requires Go 1.25 or newer.

```sh
go test ./...
go vet ./...
go run ./cmd/deploy list --repo ./examples/basic
```

See [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md). Licensed under MIT.
