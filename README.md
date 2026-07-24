# deploy

One command for every project you ship.

`deploy` discovers, organizes, and safely runs the production deployment commands already scattered across your monorepo.

![Terminal demo](.github/assets/demo.gif)

## You build a lot of things

Your monorepo started with one app. Now it has:

```text
apps/
  customer-portal/       # Vercel
  internal-dashboard/    # Vercel
  marketing-site/        # Vercel
  side-project-one/      # Vercel
  side-project-two/      # Vercel
services/
  customer-api/          # deploy-api.sh
  email-worker/          # deploy-worker.sh
  image-processor/       # Docker + AWS
infra/
  production/            # deploy-infrastructure.sh
```

Each project deploys successfully—but only after you remember the right directory, script, cloud account, and command:

```sh
cd apps/customer-portal && vercel --prod
cd ../../services/customer-api && ./deploy-api.sh
cd ../image-processor && ./deploy-container.sh
cd ../../infra/production && ./deploy-infrastructure.sh
```

That is manageable with three projects. It becomes friction when you are building ten, twenty, or fifty products and services in parallel.

With `deploy`, the same workflow becomes:

```sh
deploy customer:web
deploy customer:api
deploy customer:all
deploy image-processor
```

Run it from anywhere. Use the searchable terminal picker when you do not remember a name:

```sh
deploy
```

Your existing scripts stay in place and remain authoritative. `deploy` gives them one memorable interface, a searchable catalog, and a consistent safety check before production.

## Built for prolific builders

`deploy` is useful when you are:

- a solo developer or small studio shipping many products from one repository;
- running several client sites alongside shared APIs and workers;
- experimenting quickly, but still want production deployments to be deliberate;
- mixing Vercel, shell scripts, AWS Lambda, SAM, and Docker;
- tired of maintaining a giant handwritten command menu every time a project is added.

It is especially helpful for repositories without a heavyweight monorepo framework. Discovery comes from the filesystem, so a newly linked Vercel app or `deploy*.sh` script appears automatically.

## See everything you can deploy

Out of the box, `deploy` finds:

- every `deploy*.sh` beneath the repository;
- every Vercel project linked through `.vercel/project.json`.

Generated and dependency directories such as `node_modules`, `.next`, `.aws-sam`, `build`, and `dist` are ignored.

```sh
$ deploy list
script:services/customer-api/deploy-api   script   services/customer-api · API
script:services/email-worker/deploy       script   services/email-worker · Deploy
vercel:apps/customer-portal               vercel   apps/customer-portal · Vercel
vercel:apps/marketing-site                vercel   apps/marketing-site · Vercel
```

No configuration is required for discovery. Add `.deploy.yaml` when you want short names, groups, hidden targets, risk levels, or provider checks.

## Give projects memorable names

```yaml
version: 1

targets:
  "script:services/customer-api/deploy-api":
    label: "Customer API"
    aliases: ["customer:api"]

  "vercel:apps/customer-portal":
    label: "Customer portal"
    aliases: ["customer:web"]

groups:
  "customer:all":
    label: "Complete customer product"
    targets:
      - "script:services/customer-api/deploy-api"
      - "vercel:apps/customer-portal"
```

Now the commands match how you think about the product:

```sh
deploy customer:web          # deploy only the frontend
deploy customer:api          # deploy only the API
deploy customer:all          # API first, then frontend
deploy customer:all --dry-run
deploy last                  # repeat the last deployment
```

Groups execute sequentially and stop on the first failure.

## Know exactly what will happen

Before production, `deploy` shows:

```text
Production deployment
Group:        customer:all
Git:          main @ a1b2c3d (2 modified/untracked files)

services/customer-api · Customer API [script]
Working dir:  services/customer-api
Command:      /bin/sh services/customer-api/deploy-api.sh

apps/customer-portal · Customer portal [vercel]
Working dir:  apps/customer-portal
Command:      vercel --cwd apps/customer-portal --prod

Continue? [y/N]
```

It verifies required commands and applicable provider identity before asking. AWS-backed targets call `aws sts get-caller-identity`, so you can see the account and ARN before deploying.

Use `--dry-run` to perform discovery and preflight without executing or recording a deployment:

```sh
deploy customer:all --dry-run
```

Use `--yes` when you intentionally want to skip confirmation while keeping preflight checks:

```sh
deploy customer:web --yes
```

## Existing deployment scripts remain the source of truth

`deploy` does not replace your build scripts, rewrite your infrastructure, or invent a new deployment runtime.

If a project already has:

```sh
npm run build && vercel --prod
```

inside `deploy.sh`, that complete script is run. If a linked Vercel project has no script, `deploy` runs:

```sh
vercel --cwd <project-directory> --prod
```

Shell commands keep direct access to terminal input, output, prompts, colors, and interruption signals.

## Installation

macOS and Linux binaries are published for arm64 and amd64. Install the latest release into `~/.local/bin`:

```sh
curl -fsSLO https://raw.githubusercontent.com/nomaedigital/deploy/main/install.sh
sh install.sh
```

Then run `deploy` anywhere inside a Git repository:

```sh
deploy
deploy list
deploy customer:web
```

## Full configuration example

Commit `.deploy.yaml` at the repository root:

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
    checks: [aws]
    requires: [go, zip]

  - match: "infra/**/deploy*.sh"
    checks: [aws, sam]
    risk: high

  - match: "services/**/deploy-container.sh"
    checks: [aws, docker]
    risk: high

targets:
  "script:services/customer-api/deploy-api":
    label: "Customer API"
    aliases: ["customer:api"]

  "vercel:apps/customer-portal":
    label: "Customer portal"
    aliases: ["customer:web"]

  "release:docs":
    label: "Documentation"
    aliases: ["docs"]
    cwd: docs
    command: [make, publish]

groups:
  "customer:all":
    label: "Complete customer product"
    targets:
      - "script:services/customer-api/deploy-api"
      - "vercel:apps/customer-portal"
```

Discovered script IDs are `script:<repository path without .sh>`. Vercel IDs are `vercel:<project directory>`. Explicit targets require a repository-relative `cwd` and an argv-style `command`.

Configuration is strict: unknown fields, checks, aliases, target references, invalid risks, and paths escaping the repository are rejected.

Built-in checks are `aws`, `docker`, `sam`, and `vercel`. `requires` accepts any command that must exist on `PATH`.

## Safety model

- Discovery reads filenames, supported shell shebangs, and Vercel link metadata; it never executes discovered code.
- Every deployment shows its exact argv, working directory, Git branch, commit, and dirty state.
- Provider and command checks block execution when required tooling or AWS identity cannot be verified.
- Confirmation defaults to no. Non-interactive deployment requires an exact target and `--yes`.
- `--dry-run` never confirms, executes, or writes history.
- Credentials and command output are not persisted.
- Metadata-only history is stored with user-only filesystem permissions.

## Commands

```text
deploy [target-or-query]
deploy list [query] [--show-hidden]
deploy last
deploy history [--limit N]
deploy completion bash|fish|zsh
```

Global flags are `--repo`, `--dry-run`, `--yes`, and `--show-hidden`.

## Pin it for your team

For reproducible team use, commit `.deploy.yaml`, a version file, and a small wrapper that downloads the selected GitHub Release and verifies it against `checksums.txt`.

See [`examples/pinned`](examples/pinned) for a self-contained pattern. This keeps upgrades reviewable without vendoring the tool source.

## Where it fits

`deploy` is not a replacement for CI/CD, `just`, or `mise`.

- CI/CD is ideal for automated, repeatable delivery pipelines.
- Task runners are ideal for defining general development commands.
- `deploy` is a discoverable local catalog and safety boundary for the production commands spread across a large repository.

Use whichever combination fits the project. `deploy` is for the moment when you know what you want to ship and want one consistent way to launch it.

Windows support is currently deferred.

## Development

Requires Go 1.25 or newer.

```sh
go test ./...
go vet ./...
go run ./cmd/deploy list --repo ./examples/basic
```

See [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md). Licensed under MIT.
