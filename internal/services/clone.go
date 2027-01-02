package services

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// CloneServiceInput controls how a service is duplicated into a new stopped service.
type CloneServiceInput struct {
	Name            string `json:"name"`
	TargetProjectID string `json:"targetProjectId"`
	CopyEnv         *bool  `json:"copyEnv,omitempty"`
}

// CloneService creates a stopped duplicate of sourceID with a fresh identity,
// webhook credentials, and no runtime container/pod bindings or domains.
func (s *WorkloadService) CloneService(ctx context.Context, sourceID string, input CloneServiceInput) (*Service, error) {
	if s.repo == nil {
		return nil, errors.New("repository not initialized")
	}
	src, err := s.GetService(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	if src == nil {
		return nil, errors.New("service not found")
	}

	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = src.Name + "-copy"
	}
	targetProjectID := strings.TrimSpace(input.TargetProjectID)
	if targetProjectID == "" {
		targetProjectID = src.ProjectID
	}
	copyEnv := true
	if input.CopyEnv != nil {
		copyEnv = *input.CopyEnv
	}

	cloned := *src
	cloned.ID = ""
	cloned.Name = name
	cloned.ProjectID = targetProjectID
	cloned.Status = "stopped"
	cloned.PodID = ""
	cloned.InPod = false
	cloned.WebhookToken = ""
	cloned.WebhookSecret = ""
	cloned.HasWebhook = false
	cloned.HasWebhookSecret = false
	cloned.WebhookSecretError = false
	cloned.WebhookURL = ""
	cloned.CreatedAt = time.Time{}

	if len(src.BuildArgs) > 0 {
		cloned.BuildArgs = append([]string(nil), src.BuildArgs...)
	}
	if src.Advanced != nil {
		if raw, err := json.Marshal(src.Advanced); err == nil {
			var adv ServiceAdvancedConfig
			if json.Unmarshal(raw, &adv) == nil {
				cloned.Advanced = &adv
			}
		}
	}

	if copyEnv {
		if len(src.EnvVars) > 0 {
			cloned.EnvVars = append([]EnvVar(nil), src.EnvVars...)
		}
		cloned.EnvRaw = src.EnvRaw
	} else {
		cloned.EnvVars = nil
		cloned.EnvRaw = ""
		cloned.EnvDecryptionError = false
	}

	return s.CreateService(ctx, cloned)
}
