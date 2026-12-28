README.md
# Docket

Docket is a Linux-first, local workspace for engineering tasks, decisions, and evidence. It is not an issue tracker, and the local workflow will not require an AI provider.

See the [product specification and implementation plan](docs/Docket%20-%20Product%20Specification%20and%20Implementation%20Plan.md) for scope, milestones, and release acceptance criteria.
See [delivery and release gates](docs/delivery.md) for current validation status.

## Development

The initial headless build uses the Go toolchain in `go.mod`. It does not require desktop libraries.

```sh
make check build
./bin/docket --help
```

The current build is a foundation check, not a usable workspace or release.
