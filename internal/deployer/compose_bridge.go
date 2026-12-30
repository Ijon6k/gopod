package deployer

import "github.com/ijon6k/gopod/internal/compose"

// Compatibility aliases for the extracted internal/compose package.
type ExtractedCompose = compose.ExtractedCompose

var (
	MapDockerRestartToSystemd      = compose.MapDockerRestartToSystemd
	ExtractComposeWorkload         = compose.ExtractComposeWorkload
	CountComposeServices           = compose.CountComposeServices
	ExtractAllComposeServices      = compose.ExtractAllComposeServices
	ExtractAllComposeWorkloadNames = compose.ExtractAllComposeWorkloadNames
	ExtractFirstImageFromCompose   = compose.ExtractFirstImageFromCompose
)
