package deployer

import (
	"strings"
	"testing"
)

func TestValidateComposeRequiredEnv(t *testing.T) {
	yaml := "services:\n  app:\n    image: nginx\n    environment:\n      DB_PASSWORD: ${DB_PASSWORD:?required}\n      API_KEY: ${API_KEY:?missing key}\n      OPTIONAL: ${OPTIONAL:-default}\n"
	if err := validateComposeRequiredEnv(yaml, []EnvVar{{Key: "DB_PASSWORD", Value: "x"}}); err == nil || !strings.Contains(err.Error(), "API_KEY") || strings.Contains(err.Error(), "OPTIONAL") {
		t.Fatalf("expected missing API_KEY only, got %v", err)
	}
	if err := validateComposeRequiredEnv(yaml, []EnvVar{{Key: "DB_PASSWORD", Value: "x"}, {Key: "API_KEY", Value: "y"}}); err != nil {
		t.Fatalf("expected validation to pass, got %v", err)
	}
	missing := missingRequiredComposeEnv(yaml, nil)
	if len(missing) != 2 || missing[0] != "API_KEY" || missing[1] != "DB_PASSWORD" {
		t.Fatalf("expected sorted missing keys, got %+v", missing)
	}
}
