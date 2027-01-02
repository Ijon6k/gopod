package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/ijon6k/gopod/internal/activity"
	"github.com/ijon6k/gopod/internal/deploylog"
	"github.com/ijon6k/gopod/internal/requestmeta"
	"github.com/ijon6k/gopod/pkg/crypto"
)

// ErrDeployInProgress is returned when a service already has a deployment
// running. Handlers map it to HTTP 409 Conflict.
var ErrDeployInProgress = errors.New("deployment already in progress")

// tryAcquireDeploy atomically claims the service for one deployment. It returns
// the deploymentID currently holding the lock; an empty string means acquired.
func (s *WorkloadService) tryAcquireDeploy(serviceID, depID string) string {
	if actual, loaded := s.deployLocks.LoadOrStore(serviceID, depID); loaded {
		if holder, ok := actual.(string); ok && holder != "" {
			return holder
		}
		return depID // unknown holder shape: reject defensively
	}
	return ""
}

// releaseDeploy releases the per-service deploy lock, but only when the caller
// is still the current owner (so a stale release never steals a newer
// deployment's lock).
func (s *WorkloadService) releaseDeploy(serviceID, depID string) {
	s.deployLocks.CompareAndDelete(serviceID, depID)
}

// webhookSlot returns the lazily-created semaphore that caps concurrent
// webhook-spawned deployments. Kept lazy so zero-value structs (tests) behave.
func (s *WorkloadService) webhookSlot() chan struct{} {
	s.webhookSemSet.Do(func() { s.webhookSem = make(chan struct{}, 4) })
	return s.webhookSem
}

// StartDeploy initiates an asynchronous container deployment with optional commit/image overrides.
func (s *WorkloadService) StartDeploy(ctx context.Context, serviceID, trigger string, overrides ...string) (*Deployment, error) {
	svc, err := s.GetService(ctx, serviceID)
	if err != nil {
		return nil, err
	}
	if svc == nil {
		return nil, errors.New("service not found")
	}

	if trigger == "" {
		trigger = "manual"
	}

	var commitOverride, imageOverride string
	if len(overrides) > 0 {
		commitOverride = overrides[0]
	}
	if len(overrides) > 1 {
		imageOverride = overrides[1]
	}

	start := time.Now()
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	depID := fmt.Sprintf("dep-%d-%s", start.Unix(), hex.EncodeToString(b))

	// Reject a second concurrent deployment for the same service instead of
	// letting parallel deploys interleave and tear each other's work down.
	if holder := s.tryAcquireDeploy(svc.ID, depID); holder != "" {
		return nil, fmt.Errorf("%w: deployment %s is still running for this service; cancel it or wait before redeploying", ErrDeployInProgress, holder)
	}

	// Apply rollback snapshot or overrides only after deploy lock is secured
	var rollbackSnapshotNote string
	if trigger == "rollback" && len(overrides) > 2 && overrides[2] != "" {
		targetDepID := overrides[2]
		oldDep, getErr := s.repo.GetDeployment(ctx, targetDepID)
		if getErr != nil || oldDep == nil {
			s.releaseDeploy(svc.ID, depID)
			return nil, fmt.Errorf("rollback deployment %s not found", targetDepID)
		}
		if oldDep.ServiceID != svc.ID || oldDep.ProjectID != svc.ProjectID {
			s.releaseDeploy(svc.ID, depID)
			return nil, fmt.Errorf("rollback deployment %s does not belong to service %s", targetDepID, svc.ID)
		}
		if strings.TrimSpace(oldDep.ConfigSnapshot) != "" {
			rawSnapshot := strings.TrimSpace(oldDep.ConfigSnapshot)
			if !strings.HasPrefix(rawSnapshot, "{") {
				if dec, decErr := crypto.Decrypt(rawSnapshot); decErr == nil {
					rawSnapshot = dec
				}
			}
			var snapSvc Service
			if err := json.Unmarshal([]byte(rawSnapshot), &snapSvc); err == nil {
				// Restore service snapshot configuration while preserving server-managed security & webhook state.
				snapSvc.ID = svc.ID
				snapSvc.ProjectID = svc.ProjectID
				snapSvc.CreatedAt = svc.CreatedAt
				snapSvc.RestrictPrivileged = svc.RestrictPrivileged
				snapSvc.WebhookToken = svc.WebhookToken
				snapSvc.WebhookSecret = svc.WebhookSecret
				if svc.RestrictPrivileged {
					if reason := unsafeWorkloadReason(snapSvc, svc); reason != "" {
						s.releaseDeploy(svc.ID, depID)
						return nil, errors.New(reason)
					}
				}
				*svc = snapSvc
				_ = s.repo.Update(ctx, *svc)
				rollbackSnapshotNote = fmt.Sprintf("[STEP] Rollback: Restored configuration snapshot from Deployment #%d (%s)", oldDep.Number, oldDep.ID)
			}
		}
	}

	// Apply rollback commit/image overrides if specified
	if commitOverride != "" {
		svc.GitBranch = commitOverride
		svc.Branch = commitOverride
	}
	if imageOverride != "" {
		if err := ValidateContainerImage(imageOverride); err != nil {
			s.releaseDeploy(svc.ID, depID)
			return nil, err
		}
		svc.Image = imageOverride
	}

	// Canonicalize pod runtime name before deploying so UI, ingress, and
	// members always reference the unique pod_<project>-<service>-<rand> name.
	if svc.Type == "pod" && s.repo != nil {
		if canonical := PodNameForService(*svc); svc.PodID != canonical {
			svc.PodID = canonical
			_ = s.repo.Update(ctx, *svc)
		}
	}

	// Numbering must happen inside the deploy lock, after it is acquired, and
	// from a full-history MAX query. The old approach (list length outside the
	// lock) could mint duplicate numbers; ListDeployments is a 50-row UI
	// window, so it also froze numbering past the 50th deployment.
	nextNumber, err := s.repo.NextDeploymentNumber(ctx, svc.ID)
	if err != nil {
		s.releaseDeploy(svc.ID, depID)
		return nil, fmt.Errorf("computing next deployment number: %w", err)
	}

	commitMsg := "Deployment initiated"
	if trigger == "rollback" {
		if commitOverride != "" {
			commitMsg = fmt.Sprintf("Rollback to commit %s", commitOverride)
		} else if imageOverride != "" {
			commitMsg = fmt.Sprintf("Rollback to image %s", imageOverride)
		} else {
			commitMsg = "Rollback initiated"
		}
	}

	depRecord := Deployment{
		ID:            depID,
		ProjectID:     svc.ProjectID,
		ServiceID:     svc.ID,
		Number:        nextNumber,
		Trigger:       trigger,
		Version:       fmt.Sprintf("#%d", nextNumber),
		CommitHash:    commitOverride,
		CommitMessage: commitMsg,
		Image:         svc.Image,
		Status:        "building",
		Duration:      "Running…",
		StartedAt:     start,
	}

	if err := s.repo.CreateDeployment(ctx, depRecord); err != nil {
		log.Printf("[Deploy] Initial CreateDeployment error: %v", err)
	}

	if s.logManager != nil {
		s.logManager.LogLine(depRecord.ID, fmt.Sprintf("[STEP] [Deployment #%d] Initializing rollout for service '%s' (Trigger: %s)...", nextNumber, svc.Name, trigger))
		if rollbackSnapshotNote != "" {
			s.logManager.LogLine(depRecord.ID, rollbackSnapshotNote)
		}
		s.logManager.LogLine(depRecord.ID, fmt.Sprintf("[INFO] Service Details: Type=%s, RuntimeTarget=%s, InPod=%v", svc.Type, svc.RuntimeTarget, svc.InPod))
		if svc.Image != "" {
			s.logManager.LogLine(depRecord.ID, fmt.Sprintf("[INFO] Target Image: %s", svc.Image))
		}
		if svc.GitRepo != "" {
			s.logManager.LogLine(depRecord.ID, fmt.Sprintf("[STEP] Source Repository: %s (Branch: %s)", svc.GitRepo, svc.GitBranch))
		}
	}

	svc.Status = "deploying"
	_ = s.repo.Update(ctx, *svc)

	activity.RecordActivity(ctx, "operator", "service.deploy_start", "deployment", depRecord.ID, svc.ProjectID, svc.ID, "building",
		fmt.Sprintf("Deploy #%d started for service '%s' (trigger=%s)", nextNumber, svc.Name, trigger), "127.0.0.1")

	bgCtx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
	s.activeCancels.Store(depRecord.ID, cancel)
	s.activeServiceDeps.Store(svc.ID, depRecord.ID)

	go func() {
		defer func() {
			cancel()
			s.releaseDeploy(svc.ID, depRecord.ID)
			s.activeCancels.Delete(depRecord.ID)
			s.activeServiceDeps.CompareAndDelete(svc.ID, depRecord.ID)
			if s.logManager != nil {
				// The deployment reached its terminal state: end the log
				// fan-out so SSE handlers parked on the channel return even
				// when the browser keeps the connection open.
				s.logManager.CloseSubscribers(depRecord.ID)
			}
		}()
		s.executeDeployment(bgCtx, svc, depRecord, start)
	}()

	return &depRecord, nil
}

// Deploy triggers synchronous container deployment.
func (s *WorkloadService) Deploy(ctx context.Context, serviceID, trigger string) (*Deployment, error) {
	svc, err := s.GetService(ctx, serviceID)
	if err != nil {
		return nil, err
	}
	if svc == nil {
		return nil, errors.New("service not found")
	}

	if trigger == "" {
		trigger = "manual"
	}

	// Canonicalize pod runtime name (see StartDeploy).
	if svc.Type == "pod" && s.repo != nil {
		if canonical := PodNameForService(*svc); svc.PodID != canonical {
			svc.PodID = canonical
			_ = s.repo.Update(ctx, *svc)
		}
	}

	start := time.Now()
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	depID := fmt.Sprintf("dep-%d-%s", start.Unix(), hex.EncodeToString(b))

	// Same per-service deploy mutex as StartDeploy.
	if holder := s.tryAcquireDeploy(svc.ID, depID); holder != "" {
		return nil, fmt.Errorf("%w: deployment %s is still running for this service; cancel it or wait before redeploying", ErrDeployInProgress, holder)
	}

	// Number inside the deploy lock from full history (see StartDeploy).
	nextNumber, err := s.repo.NextDeploymentNumber(ctx, svc.ID)
	if err != nil {
		s.releaseDeploy(svc.ID, depID)
		return nil, fmt.Errorf("computing next deployment number: %w", err)
	}

	depRecord := Deployment{
		ID:            depID,
		ProjectID:     svc.ProjectID,
		ServiceID:     svc.ID,
		Number:        nextNumber,
		Trigger:       trigger,
		Version:       fmt.Sprintf("#%d", nextNumber),
		CommitHash:    "",
		CommitMessage: "Deployment initiated",
		Status:        "building",
		Duration:      "Running…",
		StartedAt:     start,
	}

	_ = s.repo.CreateDeployment(ctx, depRecord)

	if s.logManager != nil {
		s.logManager.LogLine(depRecord.ID, fmt.Sprintf("[STEP] [Deployment #%d] Initializing rollout for service '%s' (Trigger: %s)...", nextNumber, svc.Name, trigger))
		s.logManager.LogLine(depRecord.ID, fmt.Sprintf("[INFO] Service Details: Type=%s, RuntimeTarget=%s, InPod=%v", svc.Type, svc.RuntimeTarget, svc.InPod))
		if svc.Image != "" {
			s.logManager.LogLine(depRecord.ID, fmt.Sprintf("[INFO] Target Image: %s", svc.Image))
		}
		if svc.GitRepo != "" {
			s.logManager.LogLine(depRecord.ID, fmt.Sprintf("[STEP] Source Repository: %s (Branch: %s)", svc.GitRepo, svc.GitBranch))
		}
	}

	svc.Status = "deploying"
	_ = s.repo.Update(ctx, *svc)

	activity.RecordActivity(ctx, "operator", "service.deploy_start", "deployment", depRecord.ID, svc.ProjectID, svc.ID, "building",
		fmt.Sprintf("Deploy #%d started for service '%s' (trigger=%s)", nextNumber, svc.Name, trigger), "127.0.0.1")

	// Track the synchronous deployment like StartDeploy does so cancel and
	// reconcile paths can see and stop it, and so the deploy lock is held until
	// executeDeployment returns.
	depCtx, cancel := context.WithTimeout(ctx, 25*time.Minute)
	s.activeCancels.Store(depRecord.ID, cancel)
	s.activeServiceDeps.Store(svc.ID, depRecord.ID)
	defer func() {
		cancel()
		s.releaseDeploy(svc.ID, depID)
		s.activeCancels.Delete(depRecord.ID)
		s.activeServiceDeps.CompareAndDelete(svc.ID, depRecord.ID)
		if s.logManager != nil {
			// See StartDeploy: end the subscriber fan-out at terminal state.
			s.logManager.CloseSubscribers(depID)
		}
	}()

	s.executeDeployment(depCtx, svc, depRecord, start)
	return &depRecord, nil
}

func (s *WorkloadService) executeDeployment(ctx context.Context, svc *Service, depRecord Deployment, start time.Time) {
	if s.deployer == nil {
		depRecord.Status = "failed"
		depRecord.FinishedAt = &start
		_ = s.repo.UpdateDeployment(ctx, depRecord)
		return
	}

	deploySvc := *svc
	if s.projectEnvProvider != nil && svc.ProjectID != "" {
		if projEnv, err := s.projectEnvProvider(ctx, svc.ProjectID); err == nil && len(projEnv) > 0 {
			deploySvc.EnvVars = MergeEnvVars(projEnv, svc.EnvVars)
		}
	}
	result, deployErr := s.deployer.DeployService(ctx, deploySvc, depRecord.ID, depRecord.Trigger)
	finished := time.Now()
	duration := finished.Sub(start).Round(time.Millisecond).String()

	status := "success"
	if deployErr != nil {
		if errors.Is(ctx.Err(), context.Canceled) || errors.Is(deployErr, context.Canceled) {
			status = "cancelled"
		} else {
			status = "failed"
		}
	}

	if result != nil {
		if result.CommitHash != "" {
			depRecord.CommitHash = result.CommitHash
		}
		if result.CommitMessage != "" {
			depRecord.CommitMessage = result.CommitMessage
		}
		if result.Version != "" {
			depRecord.Version = result.Version
		}
		if result.Image != "" {
			depRecord.Image = result.Image
			if isGitSource(*svc) || svc.SourceType == "drop" {
				svc.Image = result.Image
			}
		}
		if result.SyncedComposeYaml != "" && svc.Type == "compose" {
			svc.ComposeYaml = result.SyncedComposeYaml
		}
	}

	// Update service status
	if status == "cancelled" {
		if s.deployer != nil {
			realStatus := s.deployer.GetRuntimeStatus(ctx, *svc)
			if realStatus != "" {
				svc.Status = realStatus
			} else {
				svc.Status = "stopped"
			}
		} else {
			svc.Status = "stopped"
		}
	} else if deployErr != nil {
		svc.Status = "failed"
	} else if s.deployer != nil {
		realStatus := s.deployer.GetRuntimeStatus(ctx, *svc)
		if realStatus != "" && realStatus != "deploying" && realStatus != "building" {
			svc.Status = realStatus
		} else if svc.Type == "quadlet" || svc.RuntimeTarget == "quadlet" || strings.TrimSpace(svc.QuadletConfig) != "" {
			svc.Status = "ready"
		} else {
			svc.Status = "running"
		}
	} else {
		svc.Status = "running"
	}
	// Preserve fields updated inside DeployService (such as QuadletConfig written
	// by writePodQuadletArtifacts) so the post-deploy status write does not overwrite
	// them with the pre-deploy service snapshot.
	if s.repo != nil {
		if latest, err := s.repo.Get(ctx, svc.ID); err == nil && latest != nil {
			if strings.TrimSpace(latest.QuadletConfig) != "" && (svc.Type == "pod" || strings.TrimSpace(svc.QuadletConfig) == "") {
				svc.QuadletConfig = latest.QuadletConfig
			}
			if strings.TrimSpace(svc.PodID) == "" && strings.TrimSpace(latest.PodID) != "" {
				svc.PodID = latest.PodID
			}
		}
	}
	_ = s.repo.Update(ctx, *svc)

	// When a Pod was created/recreated (new netns) or explicitly forced, automatically
	// redeploy attached member services into the pod under their own deploy locks.
	shouldRecoverMembers := (result != nil && result.PodRecreated) ||
		depRecord.Trigger == "fresh" || depRecord.Trigger == "fresh_volumes" || depRecord.Trigger == "pod-sync"
	if status == "success" && shouldRecoverMembers && (svc.Type == "pod" || (svc.RuntimeTarget == "pod" && svc.Image == "" && svc.GitRepo == "")) && s.repo != nil {
		allSvcs, err := s.repo.List(ctx, svc.ProjectID)
		if err == nil {
			expectedPod := PodNameForService(*svc)
			legacyNames := legacyPodCandidates(*svc)

			var members []Service
			for _, m := range allSvcs {
				if m.ID == svc.ID {
					continue
				}
				isMember := m.InPod && (m.PodID == svc.ID || m.PodID == svc.Name || m.PodID == expectedPod ||
					(strings.TrimSpace(m.PodID) != "" && PodNameFor(m.PodID) == PodNameFor(expectedPod)))
				if !isMember && m.InPod {
					for _, leg := range legacyNames {
						if m.PodID == leg {
							isMember = true
							break
						}
					}
				}
				if isMember {
					members = append(members, m)
				}
			}
			if s.logManager != nil {
				if len(members) == 0 {
					s.logManager.LogLine(depRecord.ID, fmt.Sprintf("[INFO] Pod member auto-recovery: no attached members found for pod '%s'.", expectedPod))
				} else {
					s.logManager.LogLine(depRecord.ID, fmt.Sprintf("[INFO] Pod member auto-recovery: %d member(s) attached to pod '%s':", len(members), expectedPod))
					for _, m := range members {
						img := strings.TrimSpace(m.Image)
						if img == "" {
							img = "(image from git/compose/quadlet)"
						}
						s.logManager.LogLine(depRecord.ID, fmt.Sprintf("   ├─ member '%s' (id=%s image=%s)", m.Name, m.ID, img))
					}
				}
			}
			for _, m := range members {
				memberDepID := fmt.Sprintf("member-sync-%d", time.Now().UnixNano())
				if holder := s.tryAcquireDeploy(m.ID, memberDepID); holder != "" {
					if s.logManager != nil {
						s.logManager.LogLine(depRecord.ID, fmt.Sprintf("[INFO] Member auto-recovery skipped for '%s': deploy %s in progress.", m.Name, holder))
					}
					continue
				}
				log.Printf("[Deploy] Auto-redeploying pod member service '%s' into %s...", m.Name, expectedPod)
				_, err := s.deployer.DeployService(ctx, m, memberDepID, "pod-sync")
				s.releaseDeploy(m.ID, memberDepID)
				if err != nil {
					m.Status = "failed"
					_ = s.repo.Update(ctx, m)
					log.Printf("[Deploy] Error redeploying member '%s': %v", m.Name, err)
					if s.logManager != nil {
						s.logManager.LogLine(depRecord.ID, fmt.Sprintf("[WARN] Member auto-recovery: '%s' redeploy failed: %v", m.Name, err))
					}
					activity.EmitEngineEvent(ctx, "warn", "service", m.ID, m.ProjectID, "engine", "pod.member_recovery_failed",
						fmt.Sprintf("Member '%s' recovery into pod '%s' failed: %v", m.Name, expectedPod, err), map[string]any{"member": m.Name, "pod": expectedPod, "image": m.Image})
				} else {
					if realSt := s.deployer.GetRuntimeStatus(ctx, m); realSt != "" {
						m.Status = realSt
					} else {
						m.Status = "running"
					}
					_ = s.repo.Update(ctx, m)
					if s.logManager != nil {
						s.logManager.LogLine(depRecord.ID, fmt.Sprintf("[OK] Member auto-recovery: '%s' redeployed into pod '%s'.", m.Name, expectedPod))
					}
					activity.EmitEngineEvent(ctx, "info", "service", m.ID, m.ProjectID, "engine", "pod.member_recovery",
						fmt.Sprintf("Member '%s' redeployed into pod '%s' (image %s)", m.Name, expectedPod, m.Image), map[string]any{"member": m.Name, "pod": expectedPod, "image": m.Image})
				}
			}
		}
	}

	// Guard against overwriting an explicit operator cancellation
	checkCtx, checkCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer checkCancel()
	if currentDep, err := s.repo.GetDeployment(checkCtx, depRecord.ID); err == nil && currentDep != nil {
		if currentDep.Status == "cancelled" {
			log.Printf("[Deploy] Deployment %s was cancelled by operator; preserving cancelled status", depRecord.ID)
			return
		}
	}

	depRecord.Status = status
	depRecord.Duration = duration
	depRecord.FinishedAt = &finished

	// If failed (never on healthy/cancelled rollouts), run deterministic failure
	// diagnostics and append concise [HINT] guidance to the deployment log.
	if status == "failed" && s.logManager != nil {
		if rawLogs, readErr := s.logManager.GetLogs(depRecord.ID); readErr == nil && rawLogs != "" {
			diags := deploylog.Diagnose(strings.Split(rawLogs, "\n"))
			for _, hint := range deploylog.FormatHints(diags) {
				s.logManager.LogLine(depRecord.ID, hint)
			}
		}
	}

	// If successful, take immutable snapshot of service configuration for rollback.
	// Encrypt at rest so decrypted EnvVars/WebhookSecret are never stored plaintext in SQLite.
	if status == "success" {
		if snapBytes, err := json.Marshal(svc); err == nil {
			if enc, encErr := crypto.Encrypt(string(snapBytes)); encErr == nil {
				depRecord.ConfigSnapshot = enc
			} else {
				depRecord.ConfigSnapshot = ""
			}
		}
	}

	saveCtx, saveCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer saveCancel()
	saveCtx = requestmeta.With(saveCtx, requestmeta.From(ctx))
	if err := s.repo.UpdateDeployment(saveCtx, depRecord); err != nil {
		log.Printf("[Deploy] UpdateDeployment error: %v", err)
	}

	if s.audit != nil {
		action := "service.deploy"
		if depRecord.Trigger == "promote-quadlet" || svc.Type == "quadlet" {
			action = "service.promote_quadlet"
		}
		activity.RecordActivity(saveCtx, "operator", action, "deployment", depRecord.ID, svc.ProjectID, svc.ID, status,
			fmt.Sprintf("Deploy #%d finished for service '%s' (trigger=%s)", depRecord.Number, svc.Name, depRecord.Trigger), "127.0.0.1")
		activity.EmitEngineEvent(saveCtx, engineLevelForStatus(status), "service", svc.ID, svc.ProjectID, "engine", "service.deploy_finish",
			fmt.Sprintf("Deploy %s finished for service '%s' with status %s", depRecord.ID, svc.Name, status),
			map[string]any{"deployment": depRecord.ID, "trigger": depRecord.Trigger, "status": status})
	}

	if s.notifier != nil && status != "cancelled" {
		fields := map[string]string{
			"Service":   svc.Name,
			"Project":   svc.ProjectID,
			"projectId": svc.ProjectID,
			"serviceId": svc.ID,
			"Trigger":   depRecord.Trigger,
			"Duration":  duration,
		}
		if status == "success" {
			s.notifier.NotifyAsync("deploy.succeeded", "Deployment Succeeded: "+svc.Name,
				fmt.Sprintf("Deployment #%d completed cleanly.", depRecord.Number), fields)
		} else {
			errMsg := "Deployment failed"
			if deployErr != nil {
				errMsg = deployErr.Error()
			}
			fields["Error"] = errMsg
			s.notifier.NotifyAsync("deploy.failed", "Deployment Failed: "+svc.Name,
				fmt.Sprintf("Deployment #%d failed.", depRecord.Number), fields)
		}
	}
}

// CancelDeployment cancels an in-flight deployment and reconciles service state.
func (s *WorkloadService) CancelDeployment(ctx context.Context, depID string) (*Deployment, error) {
	if s.repo == nil {
		return nil, errors.New("repository not initialized")
	}

	dep, err := s.repo.GetDeployment(ctx, depID)
	if err != nil {
		return nil, err
	}
	if dep == nil {
		return nil, errors.New("deployment not found")
	}

	// Idempotency: if already in a terminal state, return without modifying
	if dep.Status != "building" && dep.Status != "deploying" {
		return dep, nil
	}

	// Invoke active cancellation context if present
	if val, ok := s.activeCancels.Load(depID); ok {
		if cancel, ok := val.(context.CancelFunc); ok {
			cancel()
		}
		s.activeCancels.Delete(depID)
		s.activeServiceDeps.CompareAndDelete(dep.ServiceID, depID)
	}

	// Release deploy mutex immediately so subsequent deployments are not blocked
	// by subprocess cleanup or pipe draining in the background worker.
	s.releaseDeploy(dep.ServiceID, depID)

	now := time.Now()
	dep.Status = "cancelled"
	dep.Duration = "Cancelled by operator"
	dep.FinishedAt = &now
	_ = s.repo.UpdateDeployment(ctx, *dep)

	if s.logManager != nil {
		s.logManager.LogLine(depID, "[WARN] [gopod-engine] Deployment cancelled by operator.")
	}

	// Reconcile parent service runtime status
	svc, _ := s.repo.Get(ctx, dep.ServiceID)
	if svc != nil {
		if s.deployer != nil {
			realStatus := s.deployer.GetRuntimeStatus(ctx, *svc)
			if realStatus != "" {
				svc.Status = realStatus
			} else {
				svc.Status = "stopped"
			}
		} else {
			svc.Status = "stopped"
		}
		_ = s.repo.Update(ctx, *svc)

		activity.RecordActivity(ctx, "operator", "service.cancel_deployment", "deployment", dep.ID, dep.ProjectID, dep.ServiceID, "cancelled",
			fmt.Sprintf("Deployment %s cancelled for service '%s'", dep.ID, svc.Name), "127.0.0.1")
	}

	return dep, nil
}

// CancelServiceDeployment cancels any active deployment for a service and forces state reconciliation.
func (s *WorkloadService) CancelServiceDeployment(ctx context.Context, serviceID string) (*Service, error) {
	if s.repo == nil {
		return nil, errors.New("repository not initialized")
	}

	svc, err := s.repo.Get(ctx, serviceID)
	if err != nil {
		return nil, err
	}
	if svc == nil {
		return nil, errors.New("service not found")
	}

	// Check if active in memory
	if val, ok := s.activeServiceDeps.Load(serviceID); ok {
		if depID, ok := val.(string); ok {
			_, _ = s.CancelDeployment(ctx, depID)
		}
	}

	// Also cancel any deployments marked building/deploying in database for
	// this service. Deliberately unbounded: a hung in-flight row must never
	// fall off a LIMIT window.
	deps, _ := s.repo.ListRunningDeployments(ctx, serviceID)
	now := time.Now()
	for _, d := range deps {
		if d.Status == "building" || d.Status == "deploying" {
			d.Status = "cancelled"
			d.Duration = "Cancelled by operator"
			d.FinishedAt = &now
			_ = s.repo.UpdateDeployment(ctx, d)
			if s.logManager != nil {
				s.logManager.LogLine(d.ID, "[WARN] [gopod-engine] Deployment cancelled by operator.")
			}
		}
	}

	// Reset service status to real runtime status
	if s.deployer != nil {
		realStatus := s.deployer.GetRuntimeStatus(ctx, *svc)
		if realStatus != "" {
			svc.Status = realStatus
		} else {
			svc.Status = "stopped"
		}
	} else {
		svc.Status = "stopped"
	}
	_ = s.repo.Update(ctx, *svc)

	// Release any active deploy lock held by this service so subsequent attempts cannot stay stuck.
	if holder, ok := s.deployLocks.Load(serviceID); ok {
		if holderID, ok := holder.(string); ok && holderID != "" {
			s.releaseDeploy(serviceID, holderID)
		}
	}
	s.activeServiceDeps.Delete(serviceID)

	activity.RecordActivity(ctx, "operator", "service.cancel_deployment", "service", svc.ID, svc.ProjectID, svc.ID, "cancelled",
		fmt.Sprintf("Active deployment cancelled for service '%s'", svc.Name), "127.0.0.1")

	return svc, nil
}

// GetDeployment retrieves deployment record by ID.
func (s *WorkloadService) GetDeployment(ctx context.Context, id string) (*Deployment, error) {
	if s.repo == nil {
		return nil, errors.New("repository not initialized")
	}
	return s.repo.GetDeployment(ctx, id)
}

// GetDeploymentLogs retrieves text logs for a specific deployment.
func (s *WorkloadService) GetDeploymentLogs(ctx context.Context, id string) (string, error) {
	if s.logManager == nil {
		return "", nil
	}
	return s.logManager.GetLogs(id)
}

// SubscribeLogs provides real-time streaming channel for a deployment.
func (s *WorkloadService) SubscribeLogs(deploymentID string) (<-chan string, func()) {
	if s.logManager == nil {
		ch := make(chan string)
		close(ch)
		return ch, func() {}
	}
	return s.logManager.Subscribe(deploymentID)
}

// GetServiceByWebhookToken finds a service by its exact secret webhook token.
// The service ID is never accepted as a token: IDs are guessable, while tokens
// are randomly generated, so an ID must not pass the handler gate.
func (s *WorkloadService) GetServiceByWebhookToken(ctx context.Context, token string) (*Service, error) {
	if s.repo == nil {
		return nil, errors.New("repository not initialized")
	}
	return s.repo.GetByWebhookToken(ctx, token)
}

// DeployByWebhook verifies webhook token and triggers deployment asynchronously.
func (s *WorkloadService) DeployByWebhook(ctx context.Context, token string) (*Service, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("unauthorized webhook token")
	}
	if s.repo == nil {
		return nil, errors.New("repository not initialized")
	}
	svc, err := s.repo.GetByWebhookToken(ctx, token)
	if err != nil || svc == nil {
		return nil, errors.New("unauthorized webhook token")
	}

	s.enqueueWebhookDeploy(svc, "webhook")
	return svc, nil
}

// TriggerByServiceID validates service existence and enqueues an asynchronous
// deployment (used by GitHub App webhook deliveries).
func (s *WorkloadService) TriggerByServiceID(ctx context.Context, serviceID, triggerSource string) (*Service, error) {
	if s.repo == nil {
		return nil, errors.New("repository not initialized")
	}
	svc, err := s.repo.Get(ctx, serviceID)
	if err != nil || svc == nil {
		return nil, fmt.Errorf("service %s not found", serviceID)
	}
	s.enqueueWebhookDeploy(svc, triggerSource)
	return svc, nil
}

func (s *WorkloadService) enqueueWebhookDeploy(svc *Service, sourceLabel string) {
	if sourceLabel == "" {
		sourceLabel = "webhook"
	}
	go func() {
		// Cap concurrent webhook-spawned deployments (4). Webhook
		// bursts for the same service are already merged by the per-service
		// deploy lock inside Deploy.
		select {
		case s.webhookSlot() <- struct{}{}:
			defer func() { <-s.webhookSlot() }()
		default:
			log.Printf("[INFO] Webhook deploy skipped for service '%s' (%s): webhook deploy limit (4 concurrent) reached", svc.Name, svc.ID)
			emitEngineEventSafe(context.Background(), "warn", "service", svc.ID, svc.ProjectID, "webhook", "deploy.webhook_busy",
				fmt.Sprintf("Webhook deploy for service '%s' skipped: webhook deploy limit (4 concurrent) reached", svc.Name),
				map[string]any{"service": svc.Name})
			return
		}
		bgCtx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()
		log.Printf("[INFO] %s deploy triggered for service '%s' (%s)", sourceLabel, svc.Name, svc.ID)
		activity.RecordActivity(context.Background(), sourceLabel, "service.webhook_deploy", "service", svc.ID, svc.ProjectID, svc.ID, "building",
			fmt.Sprintf("Webhook deploy triggered for service '%s'", svc.Name), "")
		_, err := s.Deploy(bgCtx, svc.ID, "webhook")
		if err != nil {
			log.Printf("[ERROR] Webhook deploy failed for '%s': %v", svc.Name, err)
		} else {
			log.Printf("[OK] Webhook deploy succeeded for '%s'", svc.Name)
		}
	}()
}

// ListDeployments returns recent deployment runs for a service.
func (s *WorkloadService) ListDeployments(ctx context.Context, serviceID string) ([]Deployment, error) {
	if s.repo == nil {
		return []Deployment{}, nil
	}
	return s.repo.ListDeployments(ctx, serviceID)
}

// ListAllDeployments returns recent deployment runs across all services.
func (s *WorkloadService) ListAllDeployments(ctx context.Context, limit int) ([]Deployment, error) {
	if s.repo == nil {
		return []Deployment{}, nil
	}
	if lister, ok := s.repo.(interface {
		ListAllDeployments(context.Context, int) ([]Deployment, error)
	}); ok {
		return lister.ListAllDeployments(ctx, limit)
	}
	return []Deployment{}, nil
}

// DeleteDeployment deletes a completed/failed deployment record from persistence.
func (s *WorkloadService) DeleteDeployment(ctx context.Context, id string) error {
	if s.repo == nil {
		return errors.New("repository not initialized")
	}
	dep, err := s.repo.GetDeployment(ctx, id)
	if err != nil {
		return err
	}
	if dep == nil {
		return errors.New("deployment not found")
	}
	if dep.Status == "building" || dep.Status == "deploying" {
		return errors.New("cannot delete an active deployment; cancel it first")
	}
	if err := s.repo.DeleteDeployment(ctx, id); err != nil {
		return err
	}
	if s.logManager != nil {
		s.logManager.RemoveLog(id)
	}
	return nil
}

// ClearServiceDeployments deletes non-active deployment history for a service,
// optionally keeping the most recent deployment record intact.
func (s *WorkloadService) ClearServiceDeployments(ctx context.Context, serviceID string, keepActive bool) error {
	if s.repo == nil {
		return errors.New("repository not initialized")
	}
	deps, err := s.repo.ListDeployments(ctx, serviceID)
	if err != nil {
		return err
	}
	keepID := ""
	if keepActive && len(deps) > 0 {
		keepID = deps[0].ID
	}
	if err := s.repo.ClearServiceDeployments(ctx, serviceID, keepID); err != nil {
		return err
	}
	if s.logManager != nil {
		for _, dep := range deps {
			if dep.ID != keepID && dep.Status != "building" && dep.Status != "deploying" {
				s.logManager.RemoveLog(dep.ID)
			}
		}
	}
	return nil
}
