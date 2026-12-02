package main

import (
	"fmt"

	"reproservice/internal/schema"
)

// Result is the CLI's classification of one invocation. Every Result has exactly one
// process exit code (exitCodes); the JSON on stdout carries both.
type Result string

const (
	ResultPass            Result = "PASS"
	ResultViolation       Result = "VIOLATION" // COMPLETED + ORIGINAL_FAILURE
	ResultOtherFailure    Result = "OTHER_FAILURE"
	ResultTimeout         Result = "TIMEOUT"
	ResultInapplicable    Result = "INAPPLICABLE"
	ResultCancelled       Result = "CANCELLED"
	ResultInfraError      Result = "INFRA_ERROR"
	ResultControllerError Result = "CONTROLLER_ERROR"
	ResultWaitTimeout     Result = "WAIT_TIMEOUT"
	ResultUsageError      Result = "USAGE_ERROR"
	ResultInvalidScenario Result = "INVALID_SCENARIO"
	ResultInterrupted     Result = "INTERRUPTED"
)

// Exit codes (FR14). 1 and 2 are deliberately unused: `go run` turns every non-zero
// exit into 1, and an unrecovered Go panic exits with 2, so neither can ever be
// mistaken for a verdict.
const (
	exitPass            = 0
	exitViolation       = 10
	exitOtherFailure    = 11
	exitTimeout         = 12
	exitInapplicable    = 13
	exitCancelled       = 14
	exitInfraError      = 20
	exitControllerError = 21
	exitWaitTimeout     = 22
	exitUsageError      = 64
	exitInvalidScenario = 65
	exitInterrupted     = 130
)

var exitCodes = map[Result]int{
	ResultPass:            exitPass,
	ResultViolation:       exitViolation,
	ResultOtherFailure:    exitOtherFailure,
	ResultTimeout:         exitTimeout,
	ResultInapplicable:    exitInapplicable,
	ResultCancelled:       exitCancelled,
	ResultInfraError:      exitInfraError,
	ResultControllerError: exitControllerError,
	ResultWaitTimeout:     exitWaitTimeout,
	ResultUsageError:      exitUsageError,
	ResultInvalidScenario: exitInvalidScenario,
	ResultInterrupted:     exitInterrupted,
}

// exitCodeOf fails closed: a Result without a mapping is a CLI bug and is reported as
// CONTROLLER_ERROR, never as PASS.
func exitCodeOf(r Result) int {
	if c, ok := exitCodes[r]; ok {
		return c
	}
	return exitControllerError
}

// classifyRun maps one observed run (as returned by GET /api/runs/{id}) to a Result.
// terminal is false while the run is still in a working state. A non-nil error means
// the state/outcome pair is unknown or contradicts docs/07-architecture.md (an outcome
// exists only on COMPLETED); callers must report it as CONTROLLER_ERROR.
func classifyRun(state schema.RunState, outcome schema.Outcome) (res Result, terminal bool, err error) {
	switch state {
	case schema.StateValidating, schema.StateResetting, schema.StateReady, schema.StateRunning, schema.StateAsserting:
		if outcome != "" {
			return "", false, fmt.Errorf("run in working state %s already carries outcome %q", state, outcome)
		}
		return "", false, nil
	case schema.StateCompleted:
		switch outcome {
		case schema.OutcomePass:
			return ResultPass, true, nil
		case schema.OutcomeOriginalFailure:
			return ResultViolation, true, nil
		case schema.OutcomeOtherFailure:
			return ResultOtherFailure, true, nil
		case schema.OutcomeTimeout:
			return ResultTimeout, true, nil
		case schema.OutcomeInapplicable:
			return ResultInapplicable, true, nil
		case "":
			return "", true, fmt.Errorf("run is COMPLETED without an outcome")
		default:
			return "", true, fmt.Errorf("run is COMPLETED with unknown outcome %q", outcome)
		}
	case schema.StateCancelled, schema.StateInfraError:
		if outcome != "" {
			return "", true, fmt.Errorf("run in state %s unexpectedly carries outcome %q", state, outcome)
		}
		if state == schema.StateCancelled {
			return ResultCancelled, true, nil
		}
		return ResultInfraError, true, nil
	case "":
		return "", false, fmt.Errorf("run has no state")
	default:
		return "", false, fmt.Errorf("run has unknown state %q", state)
	}
}
