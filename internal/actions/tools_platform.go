package actions

func buildPlatformActions(deps Deps) []Action {
	actions := make([]Action, 0, 22)
	actions = append(actions, buildPlatformDomainsActions(deps)...)
	actions = append(actions, buildPlatformDNSActions(deps)...)
	actions = append(actions, buildPlatformRuntimeActions(deps)...)
	actions = append(actions, buildPlatformMonitoringActions(deps)...)
	actions = append(actions, buildPlatformStorageActions(deps)...)
	actions = append(actions, buildPlatformSystemActions(deps)...)
	actions = append(actions, buildPlatformCredentialsActions(deps)...)
	actions = append(actions, buildPlatformAuditActions(deps)...)
	actions = append(actions, buildPlatformRepositoryActions(deps)...)
	actions = append(actions, buildPlatformTemplatesActions(deps)...)
	return actions
}
