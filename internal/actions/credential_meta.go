package actions

import "github.com/ijon6k/gopod/internal/credentials"

func credentialSSHKeyMeta(k credentials.SSHKey, includePublic bool) map[string]any {
	out := map[string]any{
		"id": k.ID, "name": k.Name, "type": k.Type,
		"fingerprint": k.Fingerprint, "createdAt": formatTimeISO(k.CreatedAt),
	}
	if includePublic && k.PublicKey != "" {
		out["publicKey"] = k.PublicKey
	}
	return out
}

func credentialGitTokenMeta(t credentials.GitToken) map[string]any {
	return map[string]any{
		"id": t.ID, "name": t.Name, "provider": t.Provider,
		"username": t.Username, "createdAt": formatTimeISO(t.CreatedAt),
	}
}

func credentialRegistryMeta(r credentials.ContainerRegistry) map[string]any {
	return map[string]any{
		"id": r.ID, "name": r.Name, "url": r.URL,
		"username": r.Username, "createdAt": formatTimeISO(r.CreatedAt),
	}
}

func credentialSecretMeta(s credentials.Secret) map[string]any {
	return map[string]any{
		"id": s.ID, "name": s.Name, "driver": s.Driver,
		"createdAt": formatTimeISO(s.CreatedAt),
	}
}
