// Package cli is what runs when kenrei is started from a terminal.
//
// Serve is the only command main.go runs: it opens the library and serves
// the browser interface.
//
// The others (Import, Add, Seed, Search, Eval, Challenge, Count) are complete
// but not connected to anything: Serve refuses arguments with "Kenrei has no
// CLI commands". To bring one back, call it from main.go; to drop it, delete
// its file.
package cli
