package templates

import "time"

// Categories is the fixed catalog category order.
var Categories = []string{"Monitoring", "Media", "Networking", "Database", "Productivity", "Development", "AI", "Security", "Automation", "Gaming", "Other"}

// EnvVar describes a template environment variable rendered into compose {{KEY}} placeholders.
type EnvVar struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Default     string `json:"default"`
	Placeholder string `json:"placeholder"`
	Required    bool   `json:"required"`
	Secret      bool   `json:"secret"`
}

// Template is a deployable compose blueprint.
type Template struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Category    string    `json:"category"`
	Icon        string    `json:"icon"`
	Tags        []string  `json:"tags"`
	Version     string    `json:"version"`
	Source      string    `json:"source"`
	Origin      string    `json:"origin"`
	IconURL     string    `json:"iconUrl"`
	Compose     string    `json:"compose"`
	Env         []EnvVar  `json:"env"`
	Notes       string    `json:"notes"`
	CreatedAt   time.Time `json:"createdAt,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt,omitempty"`
}

// PreviewResult is the normalized compose plus user-visible explanations.
type PreviewResult struct {
	Compose  string   `json:"compose"`
	Diff     string   `json:"diff"`
	Warnings []string `json:"warnings"`
	Changes  []string `json:"changes"`
	Missing  []string `json:"missing"`
	Socket   string   `json:"socket"`
}
