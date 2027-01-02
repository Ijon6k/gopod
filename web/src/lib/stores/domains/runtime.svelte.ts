import type { Container, Pod, Image, Volume, Network, PortMapping, QuadletUnit } from '$lib/types';
import { api } from '$lib/api';

export class RuntimeDomainStore {
	containers = $state<Container[]>([]);
	pods = $state<Pod[]>([]);
	images = $state<Image[]>([]);
	volumes = $state<Volume[]>([]);
	networks = $state<Network[]>([]);
	ports = $state<PortMapping[]>([]);
	quadlets = $state<QuadletUnit[]>([]);
	/** Hook wired by DataStore to keep containers/ports/stats synced after runtime mutations. */
	onRuntimeChange?: () => void;

	/** True while the first fetchRuntimeData of the session is in flight. */
	loading = $state(false);
	private inFlightFetch: Promise<void> | null = null;

	/** True only until the first successful batch arrives; used for skeletons. */
	get hasLoadedOnce() {
		return (
			this.containers.length > 0 ||
			this.pods.length > 0 ||
			this.images.length > 0 ||
			this.volumes.length > 0 ||
			this.networks.length > 0 ||
			this.quadlets.length > 0
		);
	}

	getServiceContainers(serviceId: string): Container[] {
		return this.containers.filter((c) => c.serviceId === serviceId);
	}

	async startContainer(id: string) {
		const found = this.containers.find((c) => c.id === id);
		const previous = found?.status;
		if (found) found.status = 'running';
		try {
			await api.runtime.containers.start(id);
		} catch (err) {
			// Revert to the pre-action status; the page poll converges the rest.
			if (found && previous !== undefined) found.status = previous as any;
			throw err;
		}
	}

	async stopContainer(id: string) {
		const found = this.containers.find((c) => c.id === id);
		const previous = found?.status;
		if (found) found.status = 'stopped';
		try {
			await api.runtime.containers.stop(id);
		} catch (err) {
			if (found && previous !== undefined) found.status = previous as any;
			throw err;
		}
	}

	async restartContainer(id: string) {
		await api.runtime.containers.restart(id);
		this.onRuntimeChange?.();
	}

	async deleteContainer(id: string, force = false) {
		// Deletion only leaves the list after the API confirms it; a failed
		// request must not drop a row that still exists.
		await api.runtime.containers.delete(id, force);
		this.containers = this.containers.filter((c) => c.id !== id);
		this.onRuntimeChange?.();
	}

	async startPod(id: string) {
		const found = this.pods.find((p) => p.id === id);
		const previous = found?.status;
		if (found) found.status = 'running';
		try {
			await api.runtime.pods.start(id);
		} catch (err) {
			if (found && previous !== undefined) found.status = previous as any;
			throw err;
		}
	}

	async stopPod(id: string) {
		const found = this.pods.find((p) => p.id === id);
		const previous = found?.status;
		if (found) found.status = 'stopped';
		try {
			await api.runtime.pods.stop(id);
		} catch (err) {
			if (found && previous !== undefined) found.status = previous as any;
			throw err;
		}
	}

	async deletePod(id: string, force = false) {
		// The row leaves the list only after the API confirms the deletion.
		await api.runtime.pods.delete(id, force);
		this.pods = this.pods.filter((p) => p.id !== id);
	}

	async removeImage(id: string) {
		// Podman refuses images referenced by containers; that refusal surfaces
		// as an error here and the row stays until the request succeeds.
		await api.runtime.images.remove(id);
		this.images = this.images.filter((img) => img.id !== id);
	}

	async removeVolume(name: string) {
		// Podman refuses volumes attached to containers; the refusal keeps the row.
		await api.runtime.volumes.remove(name);
		this.volumes = this.volumes.filter((v) => v.name !== name);
	}

	async removeNetwork(name: string) {
		// The backend refuses the managed ingress network and Podman refuses
		// networks with attached containers; both keep the row in place.
		await api.runtime.networks.remove(name);
		this.networks = this.networks.filter((n) => n.name !== name);
	}

	async pruneImages(all = false) {
		await api.runtime.images.prune(all);
		this.onRuntimeChange?.();
	}

	async pruneVolumes() {
		await api.runtime.volumes.prune();
		this.onRuntimeChange?.();
	}

	async pruneSystem() {
		await api.system.prune();
		this.onRuntimeChange?.();
	}

	async fetchQuadlets() {
		try {
			const data = await api.runtime.quadlets.list();
			if (Array.isArray(data)) {
				this.quadlets = data;
			}
		} catch (e) {
			console.warn('[RuntimeDomainStore] Error fetching quadlets:', e);
		}
	}

	async startQuadlet(name: string) {
		const found = this.quadlets.find((q) => q.name === name);
		if (found) found.status = 'active';
		await api.runtime.quadlets.start(name);
	}

	async stopQuadlet(name: string) {
		const found = this.quadlets.find((q) => q.name === name);
		if (found) found.status = 'inactive';
		await api.runtime.quadlets.stop(name);
	}

	async restartQuadlet(name: string) {
		await api.runtime.quadlets.restart(name);
		await this.fetchQuadlets();
	}

	async reloadQuadlets() {
		await api.runtime.quadlets.reload();
		await this.fetchQuadlets();
	}

	async deleteQuadlet(name: string) {
		await api.runtime.quadlets.delete(name);
		await this.fetchQuadlets();
	}

	async fetchRuntimeData() {
		if (this.inFlightFetch) {
			return this.inFlightFetch;
		}
		this.inFlightFetch = this.doFetchRuntimeData().finally(() => {
			this.inFlightFetch = null;
		});
		return this.inFlightFetch;
	}

	private async doFetchRuntimeData() {
		this.loading = true;
		try {
			const [podsData, imagesData, volumesData, networksData, quadletsData] = await Promise.all([
				api.runtime.pods.list().catch(() => []),
				api.runtime.images.list().catch(() => []),
				api.runtime.volumes.list().catch(() => []),
				api.runtime.networks.list().catch(() => []),
				api.runtime.quadlets.list().catch(() => [])
			]);

			if (Array.isArray(quadletsData)) {
				this.quadlets = quadletsData;
			}

			if (Array.isArray(podsData)) {
				this.pods = podsData.map((p: any) => ({
					id: p.id,
					name: p.name,
					projectId: 'system',
					projectName: 'Podman Pod',
					containers: p.containers || [],
					status: p.status?.toLowerCase() === 'running' ? 'running' : 'stopped',
					network: p.network || 'bridge',
					createdAt: p.created || 'Recent',
					labels: p.labels || {}
				}));
			}

			if (Array.isArray(imagesData)) {
				this.images = imagesData.map((img: any) => ({
					id: img.id,
					name: img.name || img.repository || 'image',
					tag: img.tag || 'latest',
					size: img.size || '—',
					// The payload carries no in-use data; claim nothing about usage.
					usedBy: '—',
					createdAt: img.createdAt || 'Recent'
				}));
			}

			if (Array.isArray(volumesData)) {
				this.volumes = volumesData.map((v: any) => ({
					id: v.name,
					name: v.name,
					// Ownership (projectId/serviceId/projectName) is resolved by the
					// data store layer via resolveVolumeMetadata — this store keeps
					// the raw engine payload only. serviceId stays filled to
					// satisfy the Volume contract; the store getter overrides it.
					serviceId: v.labels?.['io.gopod.service'] ?? 'volume',
					serviceName: v.driver || 'local',
					mount: v.mount || v.mountPoint || '—',
					size: v.size || 'Active',
					status: 'mounted',
					labels: v.labels || {}
				}));
			}

			if (Array.isArray(networksData)) {
				this.networks = networksData.map((n: any) => ({
					id: n.id,
					name: n.name,
					driver: n.driver || 'bridge',
					projects: [n.name],
					containers: 0,
					subnet: n.subnet || '—',
					gateway: n.gateway || '—'
				}));
			}
		} catch (e) {
			console.warn('[RuntimeDomainStore] Error fetching runtime data:', e);
		} finally {
			this.loading = false;
		}
	}
}
