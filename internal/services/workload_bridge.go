package services

import "github.com/ijon6k/gopod/internal/workload"

// Compatibility aliases for the extracted internal/workload package.
type (
	Service               = workload.Service
	EnvVar                = workload.EnvVar
	VolumeMountConfig     = workload.VolumeMountConfig
	ServiceAdvancedConfig = workload.ServiceAdvancedConfig
	Deployment            = workload.Deployment
	Repository            = workload.Repository
)

const EnvSecretMask = workload.EnvSecretMask

var SecretEnvKeySet = workload.SecretEnvKeySet
