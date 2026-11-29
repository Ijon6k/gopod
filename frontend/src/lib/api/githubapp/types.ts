export interface GitHubApp {
	id: string;
	name: string;
	slug: string;
	appId: number;
	clientId: string;
	installationId: number;
	htmlUrl: string;
	ownerLogin: string;
	ownerType: string;
	hasPrivateKey: boolean;
	hasWebhookSecret: boolean;
	connected: boolean;
	installUrl?: string;
	secretError?: boolean;
	createdAt: string;
	updatedAt: string;
}

export interface GitHubRepository {
	id: number;
	name: string;
	fullName: string;
	owner: string;
	private: boolean;
	cloneUrl: string;
	sshUrl: string;
	defaultBranch: string;
}

export interface GitHubBranch {
	name: string;
	protected: boolean;
}

export interface GitHubAppManifestSetup {
	actionUrl: string;
	manifest: string;
	state: string;
}
