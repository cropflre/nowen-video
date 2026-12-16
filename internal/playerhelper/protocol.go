// Package playerhelper contains the wire format shared by the standalone
// player and the two server entrypoints. Commands never contain URLs or argv.
package playerhelper

import (
	"crypto/sha256"
	"encoding/base32"
	"math"
)

func Code(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return base32.StdEncoding.EncodeToString(sum[:10])
}

type Options struct {
	Player     string  `json:"player"`
	Start      float64 `json:"start"`
	Volume     int     `json:"volume"`
	Fullscreen bool    `json:"fullscreen"`
	OnTop      bool    `json:"on_top"`
	Language   string  `json:"language"`
}

func (o Options) Valid() bool {
	switch o.Language {
	case "auto", "off", "zh", "en", "ja":
	default:
		return false
	}
	return (o.Player == "mpv" || o.Player == "system") && o.Volume >= 0 && o.Volume <= 100 && o.Start >= 0 && o.Start < 1e7
}

type Command struct {
	Options
	ID       string `json:"id"`
	Ticket   string `json:"ticket"`
	Subtitle bool   `json:"subtitle"`
}

type Report struct {
	State    string  `json:"state"`
	Position float64 `json:"position"`
	Duration float64 `json:"duration"`
}

func (r Report) HasProgress() bool {
	return r.Duration > 0 && r.Duration < 1e7 && r.Position > 0 && r.Position <= r.Duration && !math.IsNaN(r.Position)
}
