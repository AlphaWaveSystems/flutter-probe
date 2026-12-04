//go:build race

package netredact

// raceEnabled is true under the race detector, which makes the patterns several times slower.
const raceEnabled = true
