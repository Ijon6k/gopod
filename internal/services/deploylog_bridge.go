package services

import "github.com/ijon6k/gopod/internal/deploylog"

// Compatibility aliases for the extracted internal/deploylog package.
type LogManager = deploylog.Manager

var (
	NewLogManager        = deploylog.NewManager
	ValidDeploymentLogID = deploylog.ValidID
	streamLines          = deploylog.StreamLines
)
