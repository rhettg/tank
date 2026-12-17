package build

import (
	"context"
	"fmt"
	"os"

	"github.com/rhettg/tank/internal/host"
	"github.com/rhettg/tank/ui"
)

// PreflightError represents a preflight check failure with a remediation hint.
type PreflightError struct {
	Message string
	Hint    string
}

func (e *PreflightError) Error() string {
	return e.Message
}

// Preflight runs system checks and returns all errors found.
// Returns nil if everything looks good.
func Preflight() []PreflightError {
	var errs []PreflightError

	dir, _ := CacheDir()
	for _, c := range host.Inspect(context.Background(), dir, host.Build).Checks {
		if !c.Passed {
			errs = append(errs, PreflightError{Message: c.Name + " check failed", Hint: c.Hint})
		}
	}
	return errs
}

// PrintPreflightErrors formats and prints preflight errors to stderr.
// Returns true if there were errors.
func PrintPreflightErrors(errs []PreflightError) bool {
	if len(errs) == 0 {
		return false
	}

	fmt.Fprintln(os.Stderr)
	ui.PrintError(os.Stderr, "System checks failed:\n")
	for _, e := range errs {
		fmt.Fprintf(os.Stderr, "  %s %s\n", ui.SymbolError, e.Message)
		fmt.Fprintf(os.Stderr, "    %s %s\n", ui.SymbolInfo, ui.MutedStyle.Render(e.Hint))
	}
	fmt.Fprintln(os.Stderr)

	return true
}
