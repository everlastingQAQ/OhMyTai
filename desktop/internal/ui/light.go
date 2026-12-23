package ui

import (
	"math"
	"strconv"
	"time"
)

// The page lies in the light of the hour, from its top to its foot, and says
// which colour the title bar has to continue (frontend/src/ui/light.ts). Until
// it is there the window looks up by itself whether it is dark outside. It
// goes by the same sun as the page.

// sun returns the hours of sunrise and sunset on the day of t. Where the
// computer stands is not known: they are those of 34° north, with noon at
// twelve.
func sun(t time.Time) (rise, set float64) {
	const degree, year = math.Pi / 180, 365.2422 * 24
	solstice := time.Date(2000, time.December, 21, 13, 37, 0, 0, time.UTC)
	tilt := -23.44 * degree * math.Cos(2*math.Pi*t.Sub(solstice).Hours()/year)
	const north, horizon = 34 * degree, -0.83 * degree
	half := math.Acos((math.Sin(horizon)-math.Sin(north)*math.Sin(tilt))/(math.Cos(north)*math.Cos(tilt))) / degree / 15
	return 12 - half, 12 + half
}

// night reports whether t, by its own clock, lies between sunset and sunrise.
func night(t time.Time) bool {
	rise, set := sun(t)
	hour := float64(t.Hour()) + float64(t.Minute())/60
	return hour < rise || hour >= set
}

// rgb reads a colour written as #rrggbb.
func rgb(s string) (r, g, b uint8, ok bool) {
	if len(s) != 7 || s[0] != '#' {
		return 0, 0, 0, false
	}
	n, err := strconv.ParseUint(s[1:], 16, 24)
	return uint8(n >> 16), uint8(n >> 8), uint8(n), err == nil
}
