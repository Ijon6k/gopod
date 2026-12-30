package deployer

import (
	"fmt"
	"strings"

	"github.com/ijon6k/gopod/internal/quadlet"
)

// Compatibility aliases for the extracted internal/quadlet package.
type ParsedQuadlet = quadlet.ParsedQuadlet

var (
	ValidateContainerImage       = quadlet.ValidateContainerImage
	ParseQuadlet                 = quadlet.ParseQuadlet
	SanitizeQuadletSlug          = quadlet.SanitizeQuadletSlug
	SplitQuadletUnits            = quadlet.SplitQuadletUnits
	ValidateQuadletFiles         = quadlet.ValidateQuadletFiles
	ValidateQuadletFilesWithMode = quadlet.ValidateQuadletFilesWithMode
	CheckSystemdLinger           = quadlet.CheckSystemdLinger
	extractDirective             = quadlet.ExtractDirective
	quadletBinary                = quadlet.QuadletBinary
	writeFileAtomic              = quadlet.WriteFileAtomic
)

// QuadletUnitName produces a consistent, sanitized systemd unit name for a service.
func QuadletUnitName(s Service) string {
	name := strings.TrimSpace(s.Name)
	if name == "" {
		name = s.ID
	}
	clean := SanitizeQuadletSlug(name)
	if clean == "" {
		clean = fmt.Sprintf("service-%s", s.ID)
	}
	return clean
}
