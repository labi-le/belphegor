# Agent instructions

## Go test layout

- Keep tests in sibling files beside the implementation. For `foo.go`, use `foo_test.go`
  for unit tests and `foo_<tier>_test.go` for other tiers, including
  `foo_integration_test.go` and `foo_e2e_test.go`. The final `_test.go` suffix is required
  by `go test`. Do not define tests in implementation files or collect them in a separate
  `tests/` directory.
- Gate integration, e2e and other non-default tiers so they do not run with the default
  unit-test command. Document the command for each tier so contributors and agents know
  which tests they can run autonomously and which require human-assisted setup.
