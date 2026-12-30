import type { Status } from '$lib/types/common';

export type ServiceType =
	'application' | 'image' | 'compose' | 'pod' | 'kubernetes' | 'quadlet' | 'database';

export interface ServiceSecretMount {
	secretId: string;
	secretName: string;
	type: 'env' | 'file';
	envVar?: string;
	mountPath?: string;
}

export interface ServiceAdvancedConfig {
	runtime: {
		userNamespace: string;
		devices: string[];
	};
	lifecycle: {
		restartPolicy: string;
	};
	security: {
		privileged: boolean;
		selinuxLabel: string;
		apparmorProfile?: string;
		capAdd: string[];
		capDrop: string[];
		noNewPrivileges: boolean;
	};
	storage: {
		volumes: { source: string; target: string; options: string }[];
	};
	resources: {
		pidsLimit: number;
		swapLimit: string;
	};
}

export interface Workload {
	name: string;
	image: string;
	status: Status;
	cpu?: number;
	memory?: number;
	ports?: string;
}

export interface EnvVar {
	key: string;
	value: string;
	secret: boolean;
}

export interface DeploymentStep {
	id: string;
	name: string;
	status: 'success' | 'running' | 'failed' | 'pending';
	duration?: string;
}

export interface Deployment {
	id: string;
	projectId: string;
	projectName?: string;
	serviceId: string;
	serviceName?: string;
	number?: number;
	version?: string;
	commit?: string;
	commitHash?: string;
	commitMessage: string;
	branch?: string;
	status: Status;
	duration: string;
	timeAgo?: string;
	startedAt: string;
	finishedAt?: string;
	trigger?: 'git-push' | 'manual' | 'rollback' | 'webhook' | 'cli' | 'compose' | 'quadlet' | string;
	author?: string;
	isCurrent?: boolean;
	image?: string;
	logs?: string[];
	steps?: DeploymentStep[];
}

export interface Service {
	id: string;
	projectId: string;
	name: string;
	type: ServiceType;
	status: Status;
	source?: string;
	sourceType?: ServiceType | 'git' | 'image' | 'drop';
	branch?: string;
	sshKeyId?: string;
	gitCredentialId?: string;
	buildArgs?: string[];
	webhookProvider?: 'github' | 'gitlab' | 'gitea' | '';
	hasWebhookSecret?: boolean;
	image?: string;
	registryId?: string;
	buildType?: 'railpack' | 'dockerfile' | 'nixpacks' | 'static';
	buildPath?: string;
	dockerfilePath?: string;
	publishDir?: string;
	installCmd?: string;
	buildCmd?: string;
	startCmd?: string;
	spaOutput?: boolean;
	githubAppId?: string;
	githubOwner?: string;
	githubRepo?: string;
	runtimeTarget?: 'standalone' | 'pod' | 'quadlet';
	inPod?: boolean;
	podId?: string;
	command?: string;
	entrypoint?: string;
	domain?: string;
	port?: number;
	hostPort?: number;
	/** Bind address for the published host port: '0.0.0.0' (all interfaces) or '127.0.0.1' (loopback only). Undefined = 0.0.0.0. */
	hostIp?: string;
	cpu: number;
	memory: number;
	cpuLimit?: number;
	memoryLimit?: number;
	restartPolicy?: string;
	health?: string;
	replicas: number;
	description?: string;
	workloads?: Workload[];
	envVars: EnvVar[];
	deployments?: Deployment[];
	createdAt: string;
	updatedAt?: string;
	composeYaml?: string;
	composePath?: string;
	k8sYaml?: string;
	quadletConfig?: string;
	quadletUnit?: string;
	quadletFile?: string;
	quadletActive?: boolean;
	secretMounts?: ServiceSecretMount[];
	advanced?: ServiceAdvancedConfig;
	autoDeploy?: boolean;
	watchPaths?: string;
	/** True when the backend holds a webhook token for this service. The token itself is never serialized; fetch it via /services/{id}/webhook. */
	hasWebhook?: boolean;
	/** True when the encrypted env blob could not be decrypted with the current master key. */
	envDecryptionError?: boolean;
	/** True when a stored webhook signing secret cannot be decrypted. Deliveries fail closed until it is rotated. */
	webhookSecretError?: boolean;
}

export interface DeployResponse {
	id: string;
	projectId: string;
	projectName?: string;
	serviceId: string;
	serviceName?: string;
	number: number;
	trigger: string;
	version: string;
	commitHash: string;
	commitMessage: string;
	branch?: string;
	status: string;
	duration: string;
	image?: string;
	startedAt: string;
	finishedAt: string;
}

export interface JournalResponse {
	serviceId: string;
	journal: string;
}

export interface QuadletValidationResponse {
	valid: boolean;
	output: string;
	dryRunMode?: 'binary' | 'ast';
	error?: string;
}

export interface QuadletPreviewResponse {
	files: Record<string, string>;
	valid: boolean;
	dryrun: string;
	dryRunMode?: 'binary' | 'ast';
	error?: string;
}

export interface QuadletSupervisionDetail {
	hasUserManager: boolean;
	unitService: string;
	unitFile: string;
	loadState: string;
	activeState: string;
	subState: string;
	result: string;
	execMainStatus: number;
	execMainCode: number;
	loadError?: string;
	nRestarts: number;
	active: boolean;
}

export interface WebhookTokenResponse {
	webhookToken: string;
	hasWebhook: boolean;
	webhookProvider?: string;
	hasWebhookSecret?: boolean;
	webhookSecretError?: boolean;
}

export interface WebhookSecretResponse {
	webhookSecret: string;
	hasWebhookSecret: boolean;
}

export interface RevealEnvResponse {
	values: Record<string, string>;
}

export interface GroupPodRequest {
	podName: string;
	createPod?: boolean;
	ports?: string[];
}
