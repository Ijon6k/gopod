package deployer

import (
	"github.com/ijon6k/gopod/internal/deploylog"
	"github.com/ijon6k/gopod/internal/workload"
)

// Type and helper aliases for extracted packages used throughout deployer.
type (
	Service               = workload.Service
	EnvVar                = workload.EnvVar
	VolumeMountConfig     = workload.VolumeMountConfig
	ServiceAdvancedConfig = workload.ServiceAdvancedConfig
	Deployment            = workload.Deployment
	Repository            = workload.Repository
	LogManager            = deploylog.Manager
)

const EnvSecretMask = workload.EnvSecretMask

var (
	NewLogManager   = deploylog.NewManager
	SecretEnvKeySet = workload.SecretEnvKeySet
	streamLines     = deploylog.StreamLines
)
