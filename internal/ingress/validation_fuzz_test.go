package ingress

import (
	"strings"
	"testing"
)

// FuzzIngressValidatorsAndCaddyfile asserts that arbitrary crafted strings never
// panic validators or inject raw Caddyfile directives / newlines into output.
func FuzzIngressValidatorsAndCaddyfile(f *testing.F) {
	f.Add("app.example.com", "web-svc", "/", "admin", "secret")
	f.Add("evil.com {\n respond \"pwn\" 200\n}", "svc}\nroute /x", "/api\nrespond 200", "u\n", "p\n}")
	f.Add("sub.local.test", "pod_demo", "/v1", "user", "pass$2a$")
	f.Add("", "", "", "", "")

	f.Fuzz(func(t *testing.T, host, target, pathPrefix, user, pass string) {
		_ = ValidateHostname(host)
		_ = ValidateTargetContainer(target)
		_ = ValidatePathPrefix(pathPrefix)
		_ = ValidateBasicAuthUser(user)

		r := NewReconciler("unix:///tmp/caddy.sock", t.TempDir()+"/Caddyfile")
		out := r.GenerateCaddyfile([]Domain{
			{
				ID:              "d1",
				ProjectID:       "p1",
				ServiceID:       "s1",
				Hostname:        host,
				TargetContainer: target,
				ContainerPort:   8080,
				PathPrefix:      pathPrefix,
				BasicAuth:       user != "" && pass != "",
				BasicAuthUser:   user,
				BasicAuthPass:   pass,
			},
		})
		if strings.Contains(out, "respond \"pwn\"") {
			t.Fatalf("Caddyfile injection detected for host=%q target=%q:\n%s", host, target, out)
		}
		if strings.Count(out, "{") != strings.Count(out, "}") {
			t.Fatalf("unbalanced braces in generated Caddyfile for host=%q target=%q:\n%s", host, target, out)
		}
	})
}
