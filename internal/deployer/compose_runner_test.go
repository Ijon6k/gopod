package deployer

import "testing"

func TestComposeRunnerArgs(t *testing.T) {
	pc := composeRunner{Name: "podman-compose", PodmanCompose: true}
	got := pc.args("proj", "/tmp/c.yml", true, "up", "-d")
	want := []string{"--in-pod", "true", "-p", "proj", "-f", "/tmp/c.yml", "up", "-d"}
	if len(got) != len(want) {
		t.Fatalf("args mismatch: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("arg %d = %q want %q", i, got[i], want[i])
		}
	}
	v2 := composeRunner{Name: "docker-compose"}
	got = v2.args("proj", "/tmp/c.yml", false, "down", "-v")
	if got[0] != "-p" || got[len(got)-1] != "-v" {
		t.Fatalf("unexpected compose v2 args: %v", got)
	}
}
