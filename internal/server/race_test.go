//go:build race

package server

// raceEnabled: timings mean nothing under the race detector.
const raceEnabled = true
