package main

import "strings"

// envBool interprets an operator boolean: trims surrounding space,
// lowercases, and accepts true/1/yes and false/0. Empty is off. ok=false
// marks any other spelling so callers can log or fail loudly instead of
// silently downgrading.
func envBool(v string) (val bool, ok bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "":
		return false, true
	case "true", "1", "yes":
		return true, true
	case "false", "0":
		return false, true
	default:
		return false, false
	}
}
