package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ijon6k/gopod/internal/activity"
	"github.com/ijon6k/gopod/internal/podman"
)

func (s *WorkloadService) GroupIntoPod(ctx context.Context, id, podName string, createPod bool, podPorts []string) (*Service, error) {
	svc, err := s.GetService(ctx, id)
	if err != nil {
		return nil, err
	}
	if svc == nil {
		return nil, errors.New("service not found")
	}

	podSlug := SanitizeQuadletSlug(strings.TrimPrefix(strings.TrimSpace(podName), "pod_"))
	if podSlug == "" {
		return nil, errors.New("pod name cannot be empty")
	}
	// Resolve to the owning pod service's canonical runtime name when possible
	// so members always reference the unique pod_<project>-<service>-<rand> name.
	cleanPodName := PodNameFor(podName)
	if allSvcs, err := s.repo.List(ctx, svc.ProjectID); err == nil {
		want := PodNameFor(podName)
		for _, cand := range allSvcs {
			if cand.Type != "pod" {
				continue
			}
			if PodNameForService(cand) == want ||
				cand.ID == strings.TrimSpace(podName) ||
				cand.Name == strings.TrimSpace(podName) ||
				cand.PodID == strings.TrimSpace(podName) {
				cleanPodName = PodNameForService(cand)
				break
			}
		}
	}

	groupDepID := fmt.Sprintf("group-pod-%d", time.Now().UnixNano())
	if holder := s.tryAcquireDeploy(svc.ID, groupDepID); holder != "" {
		return nil, fmt.Errorf("%w: deployment %s is still running for this service", ErrDeployInProgress, holder)
	}
	defer s.releaseDeploy(svc.ID, groupDepID)

	if s.deployer != nil && s.deployer.PodmanClient() != nil {
		// Ensure pod exists before placing container inside it, and verify same-project ownership.
		if existingPod, err := s.deployer.PodmanClient().InspectPod(ctx, cleanPodName); err != nil {
			log.Printf("[GroupPod] Resolved target pod '%s' for service '%s' (requested %q); auto-creating with ports %v...", cleanPodName, svc.Name, podName, podPorts)
			_, err := s.deployer.PodmanClient().CreatePod(ctx, podman.CreatePodOptions{
				Name:    cleanPodName,
				Ports:   podPorts,
				Network: "gopod-net",
				Labels: map[string]string{
					"io.gopod.project": svc.ProjectID,
				},
			})
			if err != nil {
				if strings.Contains(err.Error(), "already exists") {
					if existingPod, inspectErr := s.deployer.PodmanClient().InspectPod(ctx, cleanPodName); inspectErr != nil || existingPod == nil || existingPod.Labels["io.gopod.project"] != svc.ProjectID {
						return nil, fmt.Errorf("pod %q belongs to another project or is unmanaged", cleanPodName)
					}
				} else {
					return nil, fmt.Errorf("failed to create pod: %w", err)
				}
			}
			activity.EmitEngineEvent(ctx, "info", "service", svc.ID, svc.ProjectID, "operator", "pod.autocreate",
				fmt.Sprintf("Pod '%s' auto-created with ports %v for group-pod of '%s'", cleanPodName, podPorts, svc.Name), map[string]any{"pod": cleanPodName, "ports": podPorts, "service": svc.Name})
		} else if existingPod == nil || existingPod.Labels["io.gopod.project"] != svc.ProjectID {
			return nil, fmt.Errorf("pod %q belongs to another project or is unmanaged", cleanPodName)
		} else {
			log.Printf("[GroupPod] Resolved target pod '%s' for service '%s' (requested %q); pod exists, joining.", cleanPodName, svc.Name, podName)
		}
	}

	origInPod, origPodID, origTarget := svc.InPod, svc.PodID, svc.RuntimeTarget
	svc.InPod = true
	svc.PodID = cleanPodName
	svc.RuntimeTarget = "pod"

	if err := s.repo.Update(ctx, *svc); err != nil {
		return nil, err
	}

	if s.deployer != nil {
		if s.logManager != nil {
			s.logManager.LogLine(groupDepID, fmt.Sprintf("[INFO] Group-into-pod: service '%s' resolved target pod '%s' (requested %q, ports %v).", svc.Name, cleanPodName, podName, podPorts))
		}
		if _, depErr := s.deployer.DeployService(ctx, *svc, groupDepID, "group-pod"); depErr != nil {
			svc.InPod, svc.PodID, svc.RuntimeTarget = origInPod, origPodID, origTarget
			_ = s.repo.Update(ctx, *svc)
			return nil, fmt.Errorf("group into pod deploy failed: %w", depErr)
		}
		svc.Status = s.deployer.GetRuntimeStatus(ctx, *svc)
		_ = s.repo.Update(ctx, *svc)

		// Refresh parent pod Quadlet recovery bundle if it exists so new member is included
		if allSvcs, err := s.repo.List(ctx, svc.ProjectID); err == nil {
			for _, cand := range allSvcs {
				if (cand.Type == "pod" || cand.SourceType == "pod") && PodNameForService(cand) == cleanPodName {
					s.deployer.WritePodQuadletArtifacts(ctx, cand, cleanPodName, extractPodPorts(cand), nil)
					break
				}
			}
		}
	}

	if s.audit != nil {
		_ = s.audit.Record(ctx, "service.group_pod", "operator", svc.Name, "runtime", "127.0.0.1", "success")
	}
	activity.RecordActivity(ctx, "operator", "service.group_pod", "service", svc.ID, svc.ProjectID, svc.ID, "success",
		fmt.Sprintf("Service '%s' grouped into pod '%s' (ports %v)", svc.Name, cleanPodName, podPorts), "127.0.0.1")
	activity.EmitEngineEvent(ctx, "info", "service", svc.ID, svc.ProjectID, "operator", "pod.group",
		fmt.Sprintf("Service '%s' grouped into pod '%s'", svc.Name, cleanPodName), map[string]any{"service": svc.Name, "pod": cleanPodName, "ports": podPorts})

	return svc, nil
}

// UngroupFromPod detaches a member service from its pod in BOTH database and
// runtime: the container is removed from the pod's localhost namespace and
// redeployed as a standalone container. Flipping DB flags alone would leave
// the container serving stale traffic inside the pod, so the runtime detach is
// part of the operation.
func (s *WorkloadService) UngroupFromPod(ctx context.Context, id string) (*Service, error) {
	svc, err := s.GetService(ctx, id)
	if err != nil {
		return nil, err
	}
	if svc == nil {
		return nil, errors.New("service not found")
	}

	ungroupDepID := fmt.Sprintf("ungroup-pod-%d", time.Now().UnixNano())
	if holder := s.tryAcquireDeploy(svc.ID, ungroupDepID); holder != "" {
		return nil, fmt.Errorf("%w: deployment %s is still running for this service", ErrDeployInProgress, holder)
	}
	defer s.releaseDeploy(svc.ID, ungroupDepID)

	prevInPod, prevPodID, prevTarget := svc.InPod, svc.PodID, svc.RuntimeTarget
	svc.InPod = false
	svc.PodID = ""
	if svc.RuntimeTarget == "pod" {
		svc.RuntimeTarget = "standalone"
	}
	if err := s.repo.Update(ctx, *svc); err != nil {
		return nil, err
	}

	// Remove the stale copy from the pod before starting the standalone one.
	if s.deployer != nil {
		s.deployer.CleanPreflightConflicts(ctx, *svc, nil)
		// Refresh parent pod Quadlet artifacts so the ungrouped member unit is removed
		if prevPodID != "" {
			memberSlug := SanitizeQuadletSlug(svc.ID)
			for _, dir := range []string{filepath.Join(s.deployer.DataDir(), "quadlets"), os.Getenv("QUADLET_DIR")} {
				if dir != "" && memberSlug != "" {
					_ = os.Remove(filepath.Join(dir, memberSlug+".container"))
				}
			}
			if allSvcs, listErr := s.repo.List(ctx, svc.ProjectID); listErr == nil {
				for _, cand := range allSvcs {
					if (cand.Type == "pod" || cand.SourceType == "pod") && (PodNameForService(cand) == prevPodID || cand.ID == prevPodID) {
						s.deployer.WritePodQuadletArtifacts(ctx, cand, PodNameForService(cand), extractPodPorts(cand), nil)
						break
					}
				}
			}
		}
		if s.logManager != nil {
			s.logManager.LogLine(ungroupDepID, fmt.Sprintf("[INFO] Ungroup-from-pod: service '%s' detached to standalone; redeploying outside pod.", svc.Name))
		}
		log.Printf("[UngroupPod] Service '%s' detached from pod; redeploying as standalone...", svc.Name)
		if _, depErr := s.deployer.DeployService(ctx, *svc, ungroupDepID, "ungroup-pod"); depErr != nil {
			svc.InPod, svc.PodID, svc.RuntimeTarget = prevInPod, prevPodID, prevTarget
			_ = s.repo.Update(ctx, *svc)
			return nil, fmt.Errorf("ungroup from pod deploy failed: %w", depErr)
		}
		svc.Status = s.deployer.GetRuntimeStatus(ctx, *svc)
		_ = s.repo.Update(ctx, *svc)
	}

	if s.audit != nil {
		_ = s.audit.Record(ctx, "service.ungroup_pod", "operator", svc.Name, "runtime", "127.0.0.1", "success")
	}
	activity.RecordActivity(ctx, "operator", "service.ungroup_pod", "service", svc.ID, svc.ProjectID, svc.ID, "success",
		fmt.Sprintf("Service '%s' ungrouped from pod to standalone", svc.Name), "127.0.0.1")
	activity.EmitEngineEvent(ctx, "info", "service", svc.ID, svc.ProjectID, "operator", "pod.ungroup",
		fmt.Sprintf("Service '%s' ungrouped from pod to standalone", svc.Name), map[string]any{"service": svc.Name})

	return svc, nil
}
