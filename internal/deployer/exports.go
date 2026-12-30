package deployer

import "context"

// SyncQuadletEnvFile writes or removes the service's EnvironmentFile= companion.
func (d *Deployer) SyncQuadletEnvFile(s Service, cleanName, quadletDir, systemdDir string, files map[string]string, logLine func(string)) error {
	return d.syncQuadletEnvFile(s, cleanName, quadletDir, systemdDir, files, logLine)
}

// PrepareQuadletContent returns the effective Quadlet unit text for s.
func (d *Deployer) PrepareQuadletContent(ctx context.Context, s Service, cleanName string) string {
	return d.prepareQuadletContent(ctx, s, cleanName)
}

// GenerateDefaultQuadletContent compiles a default Quadlet unit definition for s.
func (d *Deployer) GenerateDefaultQuadletContent(ctx context.Context, s Service, cleanName string) string {
	return d.generateDefaultQuadletContent(ctx, s, cleanName)
}

// FindServiceUnitFilesAndCandidates discovers candidate systemd units, container names, and unit files for s.
func (d *Deployer) FindServiceUnitFilesAndCandidates(s Service) ([]string, []string, []string) {
	return d.findServiceUnitFilesAndCandidates(s)
}

// FetchComposeFromGitToDir clones a Git-backed Compose service into targetDir and validates its manifest.
func (d *Deployer) FetchComposeFromGitToDir(ctx context.Context, s Service, targetDir string, logLine func(string)) (string, string, string, string, error) {
	return d.fetchComposeFromGitToDir(ctx, s, targetDir, logLine)
}

// CleanPreflightConflicts removes stale runtime containers owned by s before starting a replacement.
func (d *Deployer) CleanPreflightConflicts(ctx context.Context, s Service, logLine func(string)) {
	d.cleanPreflightConflicts(ctx, s, logLine)
}

// WritePodQuadletArtifacts writes the recovery Quadlet bundle for a pod and its members.
func (d *Deployer) WritePodQuadletArtifacts(ctx context.Context, s Service, podName string, podPorts []string, logLine func(string)) {
	d.writePodQuadletArtifacts(ctx, s, podName, podPorts, logLine)
}

// PodMemberServices returns the services attached to the given pod service.
func (d *Deployer) PodMemberServices(ctx context.Context, s Service) []Service {
	return d.podMemberServices(ctx, s)
}

// BuildPodQuadletBundle renders a multi-unit Quadlet bundle for a pod and its member services.
func BuildPodQuadletBundle(s Service, podName string, podPorts []string, members []Service) string {
	return buildPodQuadletBundle(s, podName, podPorts, members)
}

// ExtractPodPorts extracts host:container port publish specs from a pod service.
func ExtractPodPorts(s Service) []string {
	return extractPodPorts(s)
}

// LegacyPodCandidates returns legacy pod names that may still exist for s.
func LegacyPodCandidates(s Service) []string {
	return legacyPodCandidates(s)
}

// GetQuadletCandidateUnitNames returns candidate systemd unit names for s.
func GetQuadletCandidateUnitNames(s Service, cleanName string) []string {
	return getQuadletCandidateUnitNames(s, cleanName)
}

// EmitEngineEventSafe forwards to activity.EmitEngineEvent best-effort.
func EmitEngineEventSafe(ctx context.Context, level, scope, serviceID, projectID, actor, action, message string, data any) {
	emitEngineEventSafe(ctx, level, scope, serviceID, projectID, actor, action, message, data)
}

// EngineLevelForStatus maps deployment status to an engine event level.
func EngineLevelForStatus(status string) string {
	return engineLevelForStatus(status)
}

// IsGitCompose reports whether s is a Git-backed Compose workload.
func IsGitCompose(s Service) bool {
	return isGitCompose(s)
}

// IsGitSource reports whether s references a Git clone URL.
func IsGitSource(s Service) bool {
	return isGitSource(s)
}

// ValidateAdvancedDirectives rejects control characters and quotes in advanced config fields.
func ValidateAdvancedDirectives(adv *ServiceAdvancedConfig) error {
	return validateAdvancedDirectives(adv)
}

// ValidateComposeRelPath validates a relative Compose manifest path inside a repository.
func ValidateComposeRelPath(p string) (string, error) {
	return validateComposeRelPath(p)
}

// ValidateOrPrepareComposeVolumes checks and optionally prepares Compose volume sources.
func ValidateOrPrepareComposeVolumes(composeYAML, composeDir string, createDirs bool, logLine func(string)) error {
	return validateOrPrepareComposeVolumes(composeYAML, composeDir, createDirs, logLine)
}
