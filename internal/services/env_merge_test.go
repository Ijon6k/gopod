package services

import "testing"

func TestMergeEnvVarsPrecedence(t *testing.T) {
	base := []EnvVar{
		{Key: "LOG_LEVEL", Value: "info"},
		{Key: "DB_HOST", Value: "shared-db"},
		{Key: "API_TOKEN", Value: "proj-token", Secret: true},
	}
	override := []EnvVar{
		{Key: "DB_HOST", Value: "service-db"},
		{Key: "PORT", Value: "8080"},
	}

	merged := MergeEnvVars(base, override)
	if len(merged) != 4 {
		t.Fatalf("expected 4 merged vars, got %d: %+v", len(merged), merged)
	}
	if merged[0].Key != "LOG_LEVEL" || merged[0].Value != "info" {
		t.Fatalf("unexpected merged[0]: %+v", merged[0])
	}
	if merged[1].Key != "DB_HOST" || merged[1].Value != "service-db" {
		t.Fatalf("expected service override to win for DB_HOST, got %+v", merged[1])
	}
	if merged[2].Key != "API_TOKEN" || merged[2].Value != "proj-token" || !merged[2].Secret {
		t.Fatalf("expected secret flag preserved on inherited key, got %+v", merged[2])
	}
	if merged[3].Key != "PORT" || merged[3].Value != "8080" {
		t.Fatalf("unexpected merged[3]: %+v", merged[3])
	}

	if got := MergeEnvVars(nil, nil); got != nil {
		t.Fatalf("expected nil for empty merge, got %+v", got)
	}
}
