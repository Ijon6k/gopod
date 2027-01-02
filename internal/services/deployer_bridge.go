package services

import "github.com/ijon6k/gopod/internal/deployer"

// Compatibility aliases for the extracted internal/deployer package.
type (
	Deployer                 = deployer.Deployer
	SSHKeyProvider           = deployer.SSHKeyProvider
	GitTokenProvider         = deployer.GitTokenProvider
	GitHubAppTokenProvider   = deployer.GitHubAppTokenProvider
	RegistryProvider         = deployer.RegistryProvider
	DeployResult             = deployer.DeployResult
	ManifestValidationResult = deployer.ManifestValidationResult
	QuadletSupervisionDetail = deployer.QuadletSupervisionDetail
)

var (
	NewDeployer                     = deployer.NewDeployer
	GenerateContainerName           = deployer.GenerateContainerName
	PodNameFor                      = deployer.PodNameFor
	PodNameForService               = deployer.PodNameForService
	QuadletUnitName                 = deployer.QuadletUnitName
	SanitizeQuadletSlug             = deployer.SanitizeQuadletSlug
	ParseQuadlet                    = deployer.ParseQuadlet
	SplitQuadletUnits               = deployer.SplitQuadletUnits
	CheckSystemdLinger              = deployer.CheckSystemdLinger
	ValidateContainerImage          = deployer.ValidateContainerImage
	ValidateQuadletFiles            = deployer.ValidateQuadletFiles
	ValidateQuadletFilesWithMode    = deployer.ValidateQuadletFilesWithMode
	ValidateComposeManifest         = deployer.ValidateComposeManifest
	ValidateKubernetesPodManifest   = deployer.ValidateKubernetesPodManifest
	ValidateGitBranch               = deployer.ValidateGitBranch
	ValidateGitURL                  = deployer.ValidateGitURL
	ValidateIdentifier              = deployer.ValidateIdentifier
	ValidateVolumeMount             = deployer.ValidateVolumeMount
	InterpolateComposeString        = deployer.InterpolateComposeString
	composeContainsUnsafeDirectives = deployer.ComposeContainsUnsafeDirectives
	composeSensitiveVolumeReason    = deployer.ComposeSensitiveVolumeReason
	validateAdvancedDirectives      = deployer.ValidateAdvancedDirectives
	validateComposeRelPath          = deployer.ValidateComposeRelPath
	validateOrPrepareComposeVolumes = deployer.ValidateOrPrepareComposeVolumes
	buildPodQuadletBundle           = deployer.BuildPodQuadletBundle
	extractPodPorts                 = deployer.ExtractPodPorts
	legacyPodCandidates             = deployer.LegacyPodCandidates
	getQuadletCandidateUnitNames    = deployer.GetQuadletCandidateUnitNames
	emitEngineEventSafe             = deployer.EmitEngineEventSafe
	engineLevelForStatus            = deployer.EngineLevelForStatus
	isGitCompose                    = deployer.IsGitCompose
	isGitSource                     = deployer.IsGitSource
)
