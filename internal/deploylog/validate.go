package deploylog

import "regexp"

// deploymentLogIDRe matches every deployment log identifier the engine
// generates (dep-..., start-..., demote-..., group-pod-..., member-sync-...,
// ungroup-pod-...). Dots, slashes, percent-escapes and leading dashes are
// excluded, so a crafted id can never escape the deployment log directory.
var deploymentLogIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// ValidID reports whether a deployment id may be used to address a log file.
func ValidID(id string) bool {
	return deploymentLogIDRe.MatchString(id)
}
