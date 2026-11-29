package apigateway

import "strings"

type GameServiceStateSummary struct {
	Status  string
	Phase   string
	TickID  int
	Message string
}

type tickPhaseState struct {
	run     *GameCheckerRun
	success bool
	failed  bool
}

func SummarizeCheckerRunsForTick(runs []GameCheckerRun, tickID int) GameServiceStateSummary {
	if len(runs) == 0 {
		return GameServiceStateSummary{
			Status:  "unknown",
			TickID:  tickID,
			Message: "awaiting first checker run",
		}
	}

	phases := collectTickPhaseStates(runs)
	putOK := phases["put"].success
	getOK := phases["get"].success
	checkOK := phases["check"].success
	failurePhase := dominantFailurePhase(phases)
	failureMessage := phaseMessage(phases[failurePhase], "")

	summary := GameServiceStateSummary{TickID: tickID}
	switch {
	case failureMessage == CheckerTickDeadlineFailure || failureMessage == CheckerRunnerUnavailable:
		summary.Status = "unknown"
		summary.Phase = failurePhase
		summary.Message = failureMessage
	case noCheckerPhaseRan(phases):
		// Every recorded phase was skipped without one succeeding or failing,
		// e.g. the tick was interrupted by a match pause before the checker
		// finished. Nothing was observed about the service, so it is not down.
		summary.Status = "unknown"
		summary.Phase = dominantFailurePhase(phases)
		summary.Message = phaseMessage(phases[summary.Phase], "checker did not run for this tick")
	case checkerCycleStillRunning(phases):
		summary.Status = "unknown"
		summary.Phase = nextMissingCheckerPhase(phases)
		summary.Message = "checker cycle is still running"
	case putOK && getOK && checkOK:
		summary.Status = "ok"
		summary.Phase = "check"
		summary.Message = "service passed storage, retrieval, and functionality checks"
	case !putOK && getOK && checkOK:
		summary.Status = "recovering"
		summary.Phase = "put"
		summary.Message = phaseMessage(phases["put"], "flag storage failed but retrieval and functionality still passed")
	case putOK && !getOK:
		summary.Status = "flag_not_found"
		summary.Phase = "get"
		summary.Message = phaseMessage(phases["get"], "checker could not retrieve the stored flag")
	case putOK && getOK && !checkOK:
		summary.Status = "faulty"
		summary.Phase = "check"
		summary.Message = phaseMessage(phases["check"], "service functionality check failed")
	default:
		summary.Status = "down"
		summary.Phase = dominantFailurePhase(phases)
		summary.Message = dominantFailureMessage(phases)
	}
	return summary
}

func NormalizeServiceStateStatus(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "ok":
		return "ok"
	case "recovering":
		return "recovering"
	case "flag_not_found", "flag-not-found":
		return "flag_not_found"
	case "faulty":
		return "faulty"
	case "down":
		return "down"
	case "unknown":
		return "unknown"
	default:
		return ""
	}
}

// CheckerServiceFailureMessage describes a degraded state without checker diagnostics.
func CheckerServiceFailureMessage(status string) string {
	switch NormalizeServiceStateStatus(status) {
	case "recovering":
		return "flag storage failed but retrieval and functionality still passed"
	case "flag_not_found":
		return "checker could not retrieve the stored flag"
	case "faulty":
		return "service functionality check failed"
	case "down":
		return "service did not complete the latest checker cycle"
	default:
		return ""
	}
}

func collectTickPhaseStates(runs []GameCheckerRun) map[string]tickPhaseState {
	phases := map[string]tickPhaseState{}
	for i := range runs {
		run := &runs[i]
		phase := strings.ToLower(strings.TrimSpace(run.Phase))
		if phase == "" {
			continue
		}
		state := phases[phase]
		if shouldReplacePhaseRun(state.run, run) {
			state.run = run
		}
		switch strings.ToLower(strings.TrimSpace(run.Status)) {
		case "success":
			state.success = true
		case "failed":
			state.failed = true
		}
		phases[phase] = state
	}
	return phases
}

func noCheckerPhaseRan(phases map[string]tickPhaseState) bool {
	if len(phases) == 0 {
		return false
	}
	for _, state := range phases {
		if state.success || state.failed {
			return false
		}
		if state.run == nil || !strings.EqualFold(strings.TrimSpace(state.run.Status), "skipped") {
			return false
		}
	}
	return true
}

func checkerCycleStillRunning(phases map[string]tickPhaseState) bool {
	for _, phase := range []string{"put", "get", "check"} {
		state := phases[phase]
		if state.failed || (state.run != nil && !state.success) {
			return false
		}
		if state.run == nil {
			return true
		}
	}
	return false
}

func nextMissingCheckerPhase(phases map[string]tickPhaseState) string {
	for _, phase := range []string{"put", "get", "check"} {
		if phases[phase].run == nil {
			return phase
		}
	}
	return ""
}

func shouldReplacePhaseRun(current, candidate *GameCheckerRun) bool {
	if current == nil {
		return true
	}
	return statusRank(candidate.Status) > statusRank(current.Status)
}

func statusRank(status string) int {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "failed":
		return 3
	case "skipped":
		return 2
	case "success":
		return 1
	default:
		return 0
	}
}

func phaseMessage(state tickPhaseState, fallback string) string {
	if state.run != nil && strings.TrimSpace(state.run.Message) != "" {
		return strings.TrimSpace(state.run.Message)
	}
	return fallback
}

func dominantFailurePhase(phases map[string]tickPhaseState) string {
	for _, phase := range []string{"put", "get", "check"} {
		state := phases[phase]
		if state.failed || (state.run != nil && !state.success) {
			return phase
		}
	}
	for _, phase := range []string{"put", "get", "check"} {
		if phases[phase].run != nil {
			return phase
		}
	}
	return ""
}

func dominantFailureMessage(phases map[string]tickPhaseState) string {
	for _, phase := range []string{"put", "get", "check"} {
		state := phases[phase]
		if state.failed || (state.run != nil && !state.success) {
			return phaseMessage(state, "service did not complete the latest checker cycle")
		}
	}
	return "service did not complete the latest checker cycle"
}
