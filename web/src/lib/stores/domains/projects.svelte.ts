import type { Project, Service, Deployment, Domain } from '$lib/types';
import { api } from '$lib/api';
import { formatTimeAgo } from '$lib/utils/format';
import { generateId } from '$lib/utils/id';

export class ProjectsDomainStore {
	projects = $state<Project[]>([]);
	services = $state<Service[]>([]);
	deployments = $state<Deployment[]>([]);
	domains = $state<Domain[]>([]);

	/** Hook wired by DataStore to refresh runtime containers/ports/volumes after lifecycle changes. */
	onRuntimeChange?: () => void;

	// Deployment watchers keyed by service id. A new deploy replaces the
	// previous watcher; cleanup() stops every one of them.
	private deploymentWatchers = new Map<string, () => void>();

	getProjectServices(projectId: string): Service[] {
		return this.services.filter((s) => s.projectId === projectId);
	}

	getProjectDomains(projectId: string): Domain[] {
		return this.domains.filter((d) => d.projectId === projectId);
	}

	getProjectDeployments(projectId: string): Deployment[] {
		return this.deployments.filter((d) => d.projectId === projectId);
	}

	getServiceDeployments(serviceId: string): Deployment[] {
		return this.deployments.filter((d) => d.serviceId === serviceId);
	}

	async fetchServiceDeployments(serviceId: string): Promise<Deployment[]> {
		try {
			const deps = await api.services.deployments(serviceId);
			if (Array.isArray(deps)) {
				const svc = this.services.find((s) => s.id === serviceId);
				const targetProjId = svc?.projectId || '';
				const proj = this.projects.find((p) => p.id === targetProjId);
				const formatted: Deployment[] = deps.map((dep) => ({
					...dep,
					commit: dep.commit || dep.commitHash || '',
					branch: dep.branch || svc?.branch || 'main',
					timeAgo: dep.startedAt ? formatTimeAgo(dep.startedAt) : '',
					projectName:
						proj?.name || dep.projectName || (svc as any)?.projectName || targetProjId || 'Default',
					serviceName: svc?.name || dep.serviceName || dep.serviceId || 'Service'
				}));
				const others = this.deployments.filter((d) => d.serviceId !== serviceId);
				this.deployments = [...formatted, ...others];
				return formatted;
			}
		} catch (err) {
			console.warn('Failed to fetch service deployments:', err);
		}
		return this.getServiceDeployments(serviceId);
	}

	getProjectById(projectId: string): Project | undefined {
		return this.projects.find((p) => p.id === projectId);
	}

	getServiceById(serviceId: string): Service | undefined {
		return this.services.find((s) => s.id === serviceId);
	}

	async deleteDeployment(deploymentId: string): Promise<void> {
		await api.services.deleteDeployment(deploymentId);
		this.deployments = this.deployments.filter((d) => d.id !== deploymentId);
	}

	async clearServiceDeployments(serviceId: string, keepActive = true): Promise<void> {
		await api.services.clearDeployments(serviceId, keepActive);
		const serviceDeps = this.getServiceDeployments(serviceId);
		if (serviceDeps.length === 0) return;

		if (keepActive) {
			const activeId = serviceDeps[0]?.id;
			this.deployments = this.deployments.filter(
				(d) =>
					d.serviceId !== serviceId ||
					d.id === activeId ||
					d.status === 'building' ||
					d.status === 'deploying'
			);
		} else {
			this.deployments = this.deployments.filter(
				(d) => d.serviceId !== serviceId || d.status === 'building' || d.status === 'deploying'
			);
		}
	}

	async cancelDeployment(deploymentId: string): Promise<void> {
		const dep = this.deployments.find((d) => d.id === deploymentId);
		if (dep) {
			dep.status = 'cancelled';
			dep.duration = 'Cancelled by operator';
			dep.finishedAt = new Date().toISOString();
			this.deployments = [...this.deployments];
			if (dep.serviceId) {
				this.deploymentWatchers.get(dep.serviceId)?.();
			}
		}
		try {
			await api.services.cancelDeployment(deploymentId);
			if (dep?.serviceId) {
				const svc = await api.services.get(dep.serviceId);
				const idx = this.services.findIndex((s) => s.id === dep.serviceId);
				if (idx >= 0) {
					this.services[idx] = { ...this.services[idx], ...svc };
				}
			}
		} catch (err) {
			console.warn('Failed to sync deployment cancellation to backend:', err);
		}
	}

	async cancelServiceDeployment(serviceId: string): Promise<void> {
		this.deploymentWatchers.get(serviceId)?.();
		const svc = this.services.find((s) => s.id === serviceId);
		if (svc) {
			svc.status = 'stopped';
		}
		this.deployments = this.deployments.map((d) => {
			if (d.serviceId === serviceId && (d.status === 'building' || d.status === 'deploying')) {
				return {
					...d,
					status: 'cancelled',
					duration: 'Cancelled by operator',
					finishedAt: new Date().toISOString()
				};
			}
			return d;
		});

		try {
			const updated = await api.services.cancelServiceDeployment(serviceId);
			if (svc) {
				svc.status = updated.status || 'stopped';
			}
			const idx = this.services.findIndex((s) => s.id === serviceId);
			if (idx >= 0) {
				this.services[idx] = { ...this.services[idx], ...updated };
			}
		} catch (err) {
			console.warn('Failed to cancel service deployment on backend:', err);
		}
	}

	upsertDeployment(dep: Partial<Deployment> & { id: string }) {
		const idx = this.deployments.findIndex((d) => d.id === dep.id);
		if (idx >= 0) {
			// Field-level merge: no array identity churn, so consumers reading the
			// array re-run only for the fields that actually changed.
			Object.assign(this.deployments[idx], dep);
		} else {
			this.deployments = [dep as Deployment, ...this.deployments];
		}
	}

	async createProject(data: { name: string; description?: string }): Promise<Project> {
		const res = await api.projects.create(data);
		const newProject: Project = {
			id: res.id,
			name: res.name,
			description: res.description || '',
			status: 'healthy',
			services: [],
			domains: [],
			cpu: 0,
			memory: 0,
			memoryTotal: 0,
			createdAt: res.createdAt || new Date().toISOString()
		};
		const idx = this.projects.findIndex((p) => p.id === newProject.id);
		if (idx >= 0) {
			this.projects[idx] = newProject;
		} else {
			this.projects.push(newProject);
		}
		return newProject;
	}

	async deleteProject(id: string): Promise<void> {
		await api.projects.delete(id);
		this.projects = this.projects.filter((p) => p.id !== id);
		this.services = this.services.filter((s) => s.projectId !== id);
		this.domains = this.domains.filter((d) => d.projectId !== id);
		this.deployments = this.deployments.filter((d) => d.projectId !== id);
		this.onRuntimeChange?.();
	}

	async addService(service: Service): Promise<Service> {
		const res = await api.services.create(service);
		const fullService: Service = {
			...service,
			...res,
			quadletConfig: service.quadletConfig || (res as any).quadletConfig,
			composeYaml: service.composeYaml || (res as any).composeYaml,
			k8sYaml: service.k8sYaml || (res as any).k8sYaml,
			description: service.description || res.description || '',
			deployments: service.deployments || []
		};
		const idx = this.services.findIndex((s) => s.id === fullService.id);
		if (idx >= 0) {
			this.services[idx] = fullService;
		} else {
			this.services.unshift(fullService);
		}

		if (service.domain) {
			await this.addDomain({
				id: generateId(),
				hostname: service.domain,
				projectId: service.projectId,
				serviceId: fullService.id,
				serviceName: service.name,
				tls: true,
				status: 'active',
				proxyPort: service.port || 3000,
				containerPort: service.port || 3000,
				publishedPort: service.port || 3000
			});
		}

		return fullService;
	}

	async updateService(updated: Service): Promise<Service> {
		const res = await api.services.update(updated.id, updated);
		// Adopt the server response as cache truth: it is the redacted form
		// (secret env values masked), the same contract list/get uses. The
		// optimistic local object may carry plaintext the UI must never keep
		// beyond the request; reveal layers re-fetch via /env/reveal.
		const idx = this.services.findIndex((s) => s.id === updated.id);
		if (idx !== -1) {
			this.services[idx] = { ...res };
		}
		return res;
	}

	async syncCompose(serviceId: string): Promise<Service> {
		const res = await api.services.syncCompose(serviceId);
		const idx = this.services.findIndex((s) => s.id === serviceId);
		if (idx !== -1) {
			this.services[idx] = { ...res };
		}
		return res;
	}

	async deleteService(id: string, deleteVolumes = false): Promise<void> {
		try {
			await api.services.delete(id, deleteVolumes);
		} catch (err) {
			console.warn('Failed to delete service on backend:', err);
		}
		this.services = this.services.filter((s) => s.id !== id);
		this.domains = this.domains.filter((d) => d.serviceId !== id);
		this.deployments = this.deployments.filter((d) => d.serviceId !== id);
		this.onRuntimeChange?.();
	}

	async startService(serviceId: string): Promise<Service> {
		const svc = this.services.find((s) => s.id === serviceId);
		if (svc) {
			svc.status = 'starting' as any;
		}
		try {
			const res = await api.services.start(serviceId);
			if (svc) {
				svc.status = res.status || 'running';
			}
			this.onRuntimeChange?.();
			return res;
		} catch (err) {
			if (svc) {
				svc.status = 'failed';
			}
			throw err;
		}
	}

	async stopService(serviceId: string): Promise<Service> {
		const svc = this.services.find((s) => s.id === serviceId);
		if (svc) {
			svc.status = 'stopping' as any;
		}
		try {
			const res = await api.services.stop(serviceId);
			if (svc) {
				svc.status = res.status || 'stopped';
			}
			this.onRuntimeChange?.();
			return res;
		} catch (err) {
			if (svc) {
				svc.status = 'running';
			}
			throw err;
		}
	}

	async restartService(serviceId: string): Promise<Service> {
		const svc = this.services.find((s) => s.id === serviceId);
		if (svc) {
			svc.status = 'deploying';
		}
		try {
			const res = await api.services.restart(serviceId);
			if (svc) {
				svc.status = res.status || 'running';
			}
			this.onRuntimeChange?.();
			return res;
		} catch (err) {
			if (svc) {
				svc.status = 'failed';
			}
			throw err;
		}
	}

	async deployService(
		serviceId: string,
		trigger = 'manual',
		commit?: string,
		image?: string,
		options?: { noCache?: boolean; freshVolumes?: boolean; targetDeploymentId?: string }
	): Promise<Deployment> {
		const svc = this.services.find((s) => s.id === serviceId);
		if (svc) {
			svc.status = 'deploying';
		}
		try {
			const res = await api.services.deploy(serviceId, trigger, commit, image, options);
			if (res) {
				const targetProjId = res.projectId || svc?.projectId || '';
				const foundProj = this.projects.find((p) => p.id === targetProjId);
				const dep: Deployment = {
					id: res.id,
					projectId: targetProjId,
					projectName: foundProj?.name || res.projectName || targetProjId || 'Default',
					serviceId: res.serviceId || serviceId,
					serviceName: svc?.name || res.serviceName || serviceId,
					number: res.number || this.deployments.length + 1,
					version: res.version || `#${this.deployments.length + 1}`,
					commit: res.commitHash || '',
					commitMessage: res.commitMessage || 'Deployment initiated',
					branch: res.branch || svc?.branch || 'main',
					status: (res.status as Deployment['status']) || 'building',
					duration: res.duration || 'Running…',
					timeAgo: formatTimeAgo(res.startedAt || Date.now()),
					startedAt: res.startedAt || new Date().toISOString(),
					finishedAt: res.finishedAt || '',
					trigger: (res.trigger as Deployment['trigger']) || trigger,
					image: res.image || svc?.image
				};
				const existingIdx = this.deployments.findIndex((d) => d.id === dep.id);
				if (existingIdx >= 0) {
					this.deployments[existingIdx] = dep;
					this.deployments = [...this.deployments];
				} else {
					this.deployments = [dep, ...this.deployments];
				}

				// Active watcher: poll deployment & service status every 1.5s until
				// finished. One watcher per service; a new deploy replaces the old one.
				this.startDeploymentWatcher(serviceId, dep.id);

				return dep;
			}
			return res as any;
		} catch (err) {
			console.error('Service deployment error:', err);
			if (svc) {
				svc.status = 'failed';
			}
			throw err;
		}
	}

	startDeploymentWatcher(serviceId: string, depId: string) {
		this.deploymentWatchers.get(serviceId)?.();
		let attempts = 0;
		// Long builds must not be abandoned at ~7.5 min: when the fast budget
		// runs out and the status is still transitional ('building' |
		// 'deploying' are the transitional states used in this repo), the
		// watcher switches to a slow 10s cadence with its own budget instead
		// of stopping. Leaving transitional stops immediately as before.
		const FAST_TICKS = 300; // 300 × 1.5s ≈ 7.5 min
		const SLOW_TICKS = 60; // 60 × 10s ≈ +10 min (≈ 18 min total)
		const SLOW_INTERVAL = 10_000;
		let slowMode = false;
		let slowAttempts = 0;
		let lastSampledStatus = '';
		// Assigned exactly once below. The pre-initialized `undefined` records
		// that stop() may run before the interval exists: a replaced watcher's
		// stopper owns its own timer, so the early clearInterval is a no-op.
		let pollTimer: ReturnType<typeof setInterval> | undefined = undefined;
		let inFlight = false;
		// Change detection: only write state when the payload actually moved.
		// Every 1.5s otherwise re-derived every consumer of the arrays.
		let lastDepFingerprint = '';
		let lastServiceStatus = '';
		// Stopping is identity-guarded: a replaced watcher's late tick or attempt
		// cap must not remove the entry that now belongs to the newer watcher.
		const stop = () => {
			clearInterval(pollTimer);
			if (this.deploymentWatchers.get(serviceId) === stop) {
				this.deploymentWatchers.delete(serviceId);
			}
		};
		const tick = async () => {
			// A slow tick never overlaps the next one.
			if (inFlight) return;
			attempts++;
			if (slowMode) slowAttempts++;
			inFlight = true;
			try {
				const [updatedDep, updatedSvc] = await Promise.all([
					api.services.getDeployment(depId).catch(() => null),
					api.services.get(serviceId).catch(() => null)
				]);
				if (updatedDep) {
					lastSampledStatus = updatedDep.status;
					const updatedCommit = updatedDep.commit || updatedDep.commitHash || '';
					const depFingerprint = [
						updatedDep.status,
						updatedDep.duration || '',
						updatedDep.finishedAt || '',
						updatedDep.version || '',
						updatedDep.image || '',
						updatedDep.commitMessage || '',
						updatedCommit
					].join('|');
					if (depFingerprint !== lastDepFingerprint) {
						lastDepFingerprint = depFingerprint;
						const dIdx = this.deployments.findIndex((d) => d.id === depId);
						if (dIdx >= 0) {
							const dep = this.deployments[dIdx];
							dep.status = updatedDep.status;
							dep.duration = updatedDep.duration || dep.duration;
							dep.finishedAt = updatedDep.finishedAt || dep.finishedAt;
							dep.commitMessage = updatedDep.commitMessage || dep.commitMessage;
							dep.commit = updatedCommit || dep.commit || '';
							dep.version = updatedDep.version || dep.version;
							dep.image = updatedDep.image || dep.image;
							// Re-age the relative label at exactly the moments the row
							// content changes, so terminal states never render the
							// ingest-time "When" hours later.
							dep.timeAgo = formatTimeAgo(updatedDep.startedAt || dep.startedAt);
						}
					}
					if (
						updatedDep.status === 'failed' ||
						updatedDep.status === 'success' ||
						updatedDep.status === 'cancelled' ||
						updatedDep.status === 'interrupted'
					) {
						const sIdx = this.services.findIndex((s) => s.id === serviceId);
						if (sIdx >= 0) {
							const terminalStatus =
								updatedSvc?.status && updatedSvc.status !== 'deploying'
									? updatedSvc.status
									: updatedDep.status === 'failed' || updatedDep.status === 'interrupted'
										? 'failed'
										: updatedDep.status === 'cancelled'
											? 'stopped'
											: 'running';
							if (terminalStatus !== lastServiceStatus) {
								lastServiceStatus = terminalStatus;
								this.services[sIdx].status = terminalStatus;
							}
						}
						stop();
						this.onRuntimeChange?.();
					}
				}
			} catch (_) {
			} finally {
				inFlight = false;
			}

			// Attempt-budget handling: fast budget exhausted while still
			// transitional keeps watching at the slow cadence; transitional
			// already left (or totals spent) stops the watcher.
			if (attempts > FAST_TICKS) {
				if (lastSampledStatus === 'building' || lastSampledStatus === 'deploying') {
					if (!slowMode) {
						slowMode = true;
						// Still building: drop to the slow cadence instead of stopping.
						clearInterval(pollTimer);
						pollTimer = setInterval(tick, SLOW_INTERVAL);
					}
					if (slowAttempts > SLOW_TICKS) {
						stop();
						this.onRuntimeChange?.();
					}
				} else {
					stop();
				}
			}
		};
		pollTimer = setInterval(tick, 1500);
		this.deploymentWatchers.set(serviceId, stop);
	}

	// Stop every background watcher. Called on logout so timers never outlive
	// the authenticated session.
	cleanup() {
		for (const stop of [...this.deploymentWatchers.values()]) stop();
		this.deploymentWatchers.clear();
	}

	async demoteQuadlet(serviceId: string): Promise<Service> {
		const res = await api.services.demoteQuadlet(serviceId);
		const idx = this.services.findIndex((s) => s.id === serviceId);
		if (idx >= 0 && res) {
			this.services[idx] = res;
		}
		this.onRuntimeChange?.();
		return res;
	}

	async groupIntoPod(
		serviceId: string,
		podName: string,
		createPod = true,
		ports?: string[]
	): Promise<Service> {
		const res = await api.services.groupIntoPod(serviceId, {
			podName,
			createPod,
			ports
		});
		const idx = this.services.findIndex((s) => s.id === serviceId);
		if (idx >= 0 && res) {
			this.services[idx] = res;
		}
		await this.fetchProjectsData();
		this.onRuntimeChange?.();
		return res;
	}

	async ungroupFromPod(serviceId: string): Promise<Service> {
		const res = await api.services.ungroupFromPod(serviceId);
		const idx = this.services.findIndex((s) => s.id === serviceId);
		if (idx >= 0 && res) {
			this.services[idx] = res;
		}
		await this.fetchProjectsData();
		this.onRuntimeChange?.();
		return res;
	}

	async addDomain(domain: Domain): Promise<Domain> {
		// Optimistic insert; on API failure the added row is the only thing undone,
		// so concurrent edits to other rows are never reverted with it.
		this.domains.unshift(domain);
		try {
			const saved = await api.domains.create(domain);
			const merged = { ...domain, ...saved };
			this.domains = this.domains.map((d) => (d.id === domain.id ? { ...d, ...saved } : d));
			return merged;
		} catch (err) {
			this.domains = this.domains.filter((d) => d.id !== domain.id);
			console.warn('Failed to create domain:', err);
			throw err;
		}
	}

	async updateDomain(updated: Domain): Promise<Domain> {
		const idx = this.domains.findIndex((d) => d.id === updated.id);
		if (idx === -1) return updated;
		const previous = { ...this.domains[idx] };
		this.domains[idx] = { ...updated };
		try {
			const saved = await api.domains.update(updated.id, updated);
			const cur = this.domains.findIndex((d) => d.id === updated.id);
			if (cur !== -1) {
				this.domains[cur] = { ...this.domains[cur], ...saved };
				return this.domains[cur];
			}
			return { ...updated, ...saved };
		} catch (err) {
			// Revert by id, not by index: the list may have shifted while the
			// request was in flight.
			const cur = this.domains.findIndex((d) => d.id === updated.id);
			if (cur !== -1) {
				this.domains[cur] = previous;
			}
			console.warn('Failed to sync domain update:', err);
			throw err;
		}
	}

	async deleteDomain(domainId: string, deleteDnsRecord = false): Promise<void> {
		const idx = this.domains.findIndex((d) => d.id === domainId);
		if (idx === -1) return;
		const removed = this.domains[idx];
		const priorNeighborId = idx > 0 ? this.domains[idx - 1].id : null;
		this.domains.splice(idx, 1);
		try {
			await api.domains.delete(domainId, deleteDnsRecord);
		} catch (err) {
			// Restore unless a newer server list already contains the row; anchor
			// after the former neighbor so the original order survives the re-add.
			if (!this.domains.some((d) => d.id === domainId)) {
				const anchor = priorNeighborId
					? this.domains.findIndex((d) => d.id === priorNeighborId) + 1
					: 0;
				this.domains.splice(Math.min(Math.max(anchor, 0), this.domains.length), 0, removed);
			}
			console.warn('Failed to delete domain:', err);
			throw err;
		}
	}

	async revalidateDomain(domainId: string): Promise<Domain> {
		const updated = await api.domains.revalidate(domainId);
		const idx = this.domains.findIndex((d) => d.id === domainId);
		if (idx !== -1) {
			this.domains[idx] = { ...this.domains[idx], ...updated };
		}
		return updated;
	}

	async fetchProjectsData() {
		try {
			const [projectsData, servicesData, domainsData, allDeploymentsData] = await Promise.all([
				api.projects.list().catch(() => null),
				api.services.list().catch(() => null),
				api.domains.list().catch(() => null),
				api.services.listAllDeployments(100).catch(() => null)
			]);

			const pList = projectsData as any[] | null | undefined;
			if (pList && Array.isArray(pList)) {
				this.projects = pList.map((p: any) => ({
					id: p.id,
					name: p.name,
					description: p.description || '',
					status: (p.status || 'healthy') as any,
					services: p.services || [],
					domains: p.domains || [],
					cpu: p.cpu || 0,
					memory: p.memory || 0,
					memoryTotal: p.memoryTotal || 16384,
					createdAt: p.createdAt || new Date().toISOString()
				}));
			}
			// Assign whenever the API answers successfully — an empty result is the
			// truth (e.g. after deleting the last row); a failed request keeps the
			// previous lists.
			if (Array.isArray(servicesData)) {
				this.services = servicesData;
			}
			if (Array.isArray(allDeploymentsData)) {
				const svcById = new Map(this.services.map((s: any) => [s.id, s]));
				const projById = new Map(this.projects.map((p: any) => [p.id, p]));
				this.deployments = allDeploymentsData.map((dep: any) => {
					const svc = svcById.get(dep.serviceId);
					const targetProjId = dep.projectId || svc?.projectId || '';
					const proj = projById.get(targetProjId);
					return {
						...dep,
						commit: dep.commit || dep.commitHash || '',
						branch: dep.branch || svc?.branch || 'main',
						timeAgo: dep.startedAt ? formatTimeAgo(dep.startedAt) : '',
						projectName:
							proj?.name || dep.projectName || svc?.projectName || targetProjId || 'Default',
						serviceName: svc?.name || dep.serviceName || dep.serviceId || 'Service'
					};
				});
			}
			if (Array.isArray(domainsData)) {
				this.domains = domainsData;
			}
		} catch (err) {
			console.warn('[ProjectsDomainStore] fetchProjectsData error:', err);
		}
	}
}
