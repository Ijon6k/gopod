package actions

import (
	"errors"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/workload"
)

func TestParseAndMaskEnvFilePreservesLayout(t *testing.T) {
	raw := "# Database settings\n\nDB_PASSWORD=\"s3cret\"\nexport APP_PORT=8080\nPUBLIC_NAME=hello\nDB_PASSWORD=last-wins\n"
	vars, err := parseEnvFile(raw)
	if err != nil {
		t.Fatalf("parseEnvFile: %v", err)
	}
	if len(vars) != 3 {
		t.Fatalf("expected 3 vars, got %+v", vars)
	}
	if vars[0].Key != "DB_PASSWORD" || vars[0].Value != "last-wins" || !vars[0].Secret {
		t.Fatalf("expected last-wins duplicate semantics, got %+v", vars[0])
	}
	if vars[1].Key != "APP_PORT" || vars[1].Value != "8080" || vars[1].Secret {
		t.Fatalf("unexpected second var %+v", vars[1])
	}
	if vars[2].Key != "PUBLIC_NAME" || vars[2].Secret {
		t.Fatalf("unexpected third var %+v", vars[2])
	}
	masked := maskEnvFile(raw, map[string]bool{"DB_PASSWORD": true})
	lines := strings.Split(masked, "\n")
	if lines[0] != "# Database settings" || lines[1] != "" {
		t.Fatalf("comments/blank lines not preserved: %q", masked)
	}
	if !strings.HasPrefix(lines[2], "DB_PASSWORD=••••••") {
		t.Fatalf("secret line not masked: %q", lines[2])
	}
	if !strings.Contains(masked, "PUBLIC_NAME=hello") || !strings.Contains(masked, "APP_PORT=8080") {
		t.Fatalf("non-secret values altered: %q", masked)
	}
	if strings.Contains(masked, "last-wins") {
		t.Fatalf("secret leaked in masked file: %q", masked)
	}
	if _, err := parseEnvFile("NOT_AN_ASSIGNMENT\n"); !errors.Is(err, ErrBadInput) || !strings.Contains(err.Error(), "line 1") {
		t.Fatalf("malformed line should report line number, got %v", err)
	}
}

func TestEnvDiffAndItemUpdatesPreserveRawLayout(t *testing.T) {
	oldVars, _ := parseEnvFile("# keep\nOLD=1\nCHANGE=old\nREMOVE=x\n")
	newVars, _ := parseEnvFile("# next\nOLD=1\nCHANGE=new\nADDED=2\n")
	diff := diffEnvVars(oldVars, newVars)
	if len(diff["added"]) != 1 || diff["added"][0] != "ADDED" {
		t.Fatalf("unexpected added: %+v", diff["added"])
	}
	if len(diff["changed"]) != 1 || diff["changed"][0] != "CHANGE" {
		t.Fatalf("unexpected changed: %+v", diff["changed"])
	}
	if len(diff["removed"]) != 1 || diff["removed"][0] != "REMOVE" {
		t.Fatalf("unexpected removed: %+v", diff["removed"])
	}
	raw := "# keep\nOLD=1\nCHANGE=old\nREMOVE=x\n"
	updated, err := applyItemsToRawEnv(raw, nil, []string{"REMOVE"})
	if err != nil {
		t.Fatalf("applyItemsToRawEnv remove: %v", err)
	}
	if !strings.Contains(updated, "# keep") || strings.Contains(updated, "REMOVE=x") {
		t.Fatalf("remove did not preserve layout: %q", updated)
	}
	updated, err = applyItemsToRawEnv(updated, []workload.EnvVar{{Key: "CHANGE", Value: "new"}}, nil)
	if err != nil {
		t.Fatalf("applyItemsToRawEnv upsert: %v", err)
	}
	if !strings.Contains(updated, "CHANGE=new") {
		t.Fatalf("upsert did not update existing line: %q", updated)
	}
	if _, err := applyItemsToRawEnv(raw, []workload.EnvVar{{Key: "BAD", Value: "a\nINJECTED=1"}}, nil); !errors.Is(err, ErrBadInput) {
		t.Fatalf("expected newline injection rejection, got %v", err)
	}
	restored := restoreMaskedSecretsInRawEnv("SECRET="+workload.EnvSecretMask+"\n", []workload.EnvVar{{Key: "SECRET", Value: "real", Secret: true}})
	if restored != "SECRET=real\n" {
		t.Fatalf("expected masked secret to be restored, got %q", restored)
	}
}
