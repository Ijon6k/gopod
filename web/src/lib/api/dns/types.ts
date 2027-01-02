export type DNSProviderType =
	'cloudflare' | 'hetzner' | 'digitalocean' | 'porkbun' | 'route53' | 'webhook';

export interface DNSProvider {
	id: string;
	name: string;
	providerType: DNSProviderType | string;
	config?: Record<string, string>;
	hasCredentials: boolean;
	createdAt: string;
	updatedAt: string;
}

export interface DNSProviderSummary {
	id: string;
	name: string;
	providerType: DNSProviderType | string;
}

export interface DNSZone {
	id: string;
	name: string;
}

export interface DNSProviderInput {
	name: string;
	providerType: DNSProviderType | string;
	credentials?: Record<string, string>;
	config?: Record<string, string>;
}
