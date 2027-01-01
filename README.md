# bazel-debug-go

[![CI](https://github.com/albertocavalcante/bazel-debug-go/actions/workflows/ci.yml/badge.svg)](https://github.com/albertocavalcante/bazel-debug-go/actions/workflows/ci.yml)
[![Quality Gate Status](https://sonarcloud.io/api/project_badges/measure?project=albertocavalcante_bazel-debug-go&metric=alert_status)](https://sonarcloud.io/summary/new_code?id=albertocavalcante_bazel-debug-go)
[![Coverage](https://sonarcloud.io/api/project_badges/measure?project=albertocavalcante_bazel-debug-go&metric=coverage)](https://sonarcloud.io/summary/new_code?id=albertocavalcante_bazel-debug-go)
[![Go Reference](https://pkg.go.dev/badge/github.com/albertocavalcante/bazel-debug-go.svg)](https://pkg.go.dev/badge/github.com/albertocavalcante/bazel-debug-go)
[![Go Report Card](https://goreportcard.com/badge/github.com/albertocavalcante/bazel-debug-go)](https://goreportcard.com/report/github.com/albertocavalcante/bazel-debug-go)

Bazel Starlark debugging protocol (`starlark_debugging.proto`) client, workspace/external-repo path resolver, and DAP breakpoint coordinator for Go.

Extracted from [`albertocavalcante/sky`](https://github.com/albertocavalcante/sky) (`internal/starlark/bazeldebug`).

## Features

- **Wire protocol codec (`framing.go`, `proto.go`, `request.go`, `event.go`)**: Length-delimited `protowire` codec for Bazel's `starlark_debugging.proto` with frame-size bounds (`MaxFrameBytes`), empty-message caps, strict varint/UTF-8 validation, and duplicate-sequence checks.
- **Session client (`client.go`)**: Request/response multiplexer with event dispatch, context cancellation, and clean teardown.
- **Path resolver (`pathresolver.go`)**: Translates between editor paths and Bazel execroot/external/workspace paths (`ToServerCandidates`, `ToClientSource`), built on [`dap-go/pathmap`](https://github.com/albertocavalcante/dap-go).
- **Breakpoint coordinator (`breakpoints.go`)**: Bridges DAP `SetBreakpoints` requests and Bazel `SetBreakpointsRequest` updates with hit attribution.

## Preparing source mappings

A debugger can call `PrepareObservation` for a server path, then use the
observation's `Preview` resolver to inspect sources without publishing a new
output base. `SourceRoot` returns an editor-authorized root and relative name.
Open that name with rooted I/O and check the file identity before reading it.
After rechecking the paused worker under its own lock, the debugger can call
`Commit` under that lock. If the observation is not accepted, discard results
derived from its preview because a resolver update took precedence.
An accepted commit can report no change when it confirms a provisional base.

## Development

```bash
just setup      # install lefthook git hooks
just test-race  # run tests with race detector
just check      # lint-config, fmt-check, vet, lint, test
```

## License

Apache-2.0. See [LICENSE](LICENSE).
