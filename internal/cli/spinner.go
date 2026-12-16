package cli

import (
	"os"
	"time"

	"github.com/briandowns/spinner"
)

// Spinner is a type alias so callers don't need to import the spinner package directly.
type Spinner = spinner.Spinner

func StartSpinner(message string) *Spinner {
	if !IsStderrTerminal() || IsJSONOutput() || IsQuiet() {
		return nil
	}
	s := spinner.New(spinner.CharSets[14], 100*time.Millisecond, spinner.WithWriter(os.Stderr))
	s.Suffix = " " + message
	s.Start()
	return s
}

func UpdateSpinner(s *Spinner, message string) {
	if s == nil {
		return
	}
	s.Lock()
	s.Suffix = " " + message
	s.Unlock()
}

func StopSpinner(s *Spinner) {
	if s != nil {
		s.Stop()
	}
}
