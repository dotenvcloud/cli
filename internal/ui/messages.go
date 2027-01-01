package ui

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/briandowns/spinner"
	"github.com/spf13/viper"
)

// Stdout receives a command's own output. Defaults to os.Stdout; tests swap it.
var Stdout io.Writer = os.Stdout

// Stderr receives status messages, so they never mix with the output on
// Stdout. Defaults to os.Stderr; tests swap it.
var Stderr io.Writer = os.Stderr

func printLinef(w io.Writer, icon, format string, args ...any) {
	fmt.Fprintf(w, "%s %s\n", icon, fmt.Sprintf(format, args...))
}

// PrintSuccessf prints a success message
func PrintSuccessf(format string, args ...any) {
	if !viper.GetBool("quiet") {
		printLinef(Stderr, Success("✓"), format, args...)
	}
}

// PrintErrorf prints an error message
func PrintErrorf(format string, args ...any) {
	printLinef(Stderr, Error("✗"), format, args...)
}

// PrintWarningf prints a warning message
func PrintWarningf(format string, args ...any) {
	if !viper.GetBool("quiet") {
		printLinef(Stderr, Warning("!"), format, args...)
	}
}

// PrintInfof prints an info message
func PrintInfof(format string, args ...any) {
	if !viper.GetBool("quiet") {
		printLinef(Stderr, Info("ℹ"), format, args...)
	}
}

// PrintDebugf prints a debug message
func PrintDebugf(format string, args ...any) {
	if viper.GetBool("debug") {
		printLinef(Stderr, "[DEBUG]", format, args...)
	}
}

// OutSuccessf, OutInfof and OutWarningf print a heading or flagged value of a
// command's own output to Stdout, styled like the status messages.
func OutSuccessf(format string, args ...any) {
	if !viper.GetBool("quiet") {
		printLinef(Stdout, Success("✓"), format, args...)
	}
}

func OutInfof(format string, args ...any) {
	if !viper.GetBool("quiet") {
		printLinef(Stdout, Info("ℹ"), format, args...)
	}
}

func OutWarningf(format string, args ...any) {
	if !viper.GetBool("quiet") {
		printLinef(Stdout, Warning("!"), format, args...)
	}
}

// StartSpinner starts a loading spinner with a message
func StartSpinner(message string) *spinner.Spinner {
	if viper.GetBool("quiet") || viper.GetBool("no-color") {
		return nil
	}

	s := spinner.New(spinner.CharSets[14], 100*time.Millisecond)
	s.Suffix = " " + message
	_ = s.Color("cyan")
	s.Start()
	return s
}

// StopSpinner stops a spinner with a success message
func StopSpinner(s *spinner.Spinner, message string) {
	if s != nil {
		s.Stop()
		PrintSuccessf("%s", message)
	}
}

// StopSpinnerError stops a spinner with an error message
func StopSpinnerError(s *spinner.Spinner, message string) {
	if s != nil {
		s.Stop()
		PrintErrorf("%s", message)
	}
}

// PrintHeader prints a section header
func PrintHeader(text string) {
	if !viper.GetBool("quiet") {
		fmt.Println()
		fmt.Println(Bold(text))
		fmt.Println(Bold("─────────────────────────────────────────"))
	}
}

// PrintSubheader prints a subsection header
func PrintSubheader(text string) {
	if !viper.GetBool("quiet") {
		fmt.Println()
		fmt.Println(Bold(text))
	}
}

// PrintKeyValue prints a key-value pair
func PrintKeyValue(key, value string) {
	if !viper.GetBool("quiet") {
		fmt.Printf("%s: %s\n", Bold(key), value)
	}
}

// PrintList prints a list of items
func PrintList(items []string) {
	if !viper.GetBool("quiet") {
		for _, item := range items {
			fmt.Printf("  • %s\n", item)
		}
	}
}

// PrintNumberedList prints a numbered list of items
func PrintNumberedList(items []string) {
	if !viper.GetBool("quiet") {
		for i, item := range items {
			fmt.Printf("  %d. %s\n", i+1, item)
		}
	}
}
