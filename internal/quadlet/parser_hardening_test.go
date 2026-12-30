package quadlet

import (
	"strings"
	"testing"
)

func TestParseQuadletEnvironmentFile(t *testing.T) {
	content := `[Unit]
Description=RustFS

[Container]
ContainerName=rustfs
Image=rustfs/rustfs:latest
EnvironmentFile=/home/user/.config/containers/systemd/rustfs.env
Environment=FOO=bar
Volume=rustfs_data:/data:ro,z
PublishPort=9000:9000

[Service]
Restart=always
`
	p := ParseQuadlet(content)
	if len(p.EnvironmentFiles) != 1 || p.EnvironmentFiles[0] != "/home/user/.config/containers/systemd/rustfs.env" {
		t.Fatalf("expected EnvironmentFile parsed, got %v", p.EnvironmentFiles)
	}
	if p.Env["FOO"] != "bar" {
		t.Fatalf("expected inline env FOO=bar, got %v", p.Env)
	}
}

func TestValidateQuadletFilesStrictAST(t *testing.T) {
	cases := []struct {
		name      string
		unit      string
		wantValid bool
		wantErr   string
	}{
		{
			name: "rejects unexpanded variable in PublishPort",
			unit: `[Unit]
Description=BadPort
[Container]
Image=docker.io/library/nginx:alpine
PublishPort=${PORT:-8080}:80
`,
			wantValid: false,
			wantErr:   "unexpanded variable",
		},
		{
			name: "rejects unexpanded variable in Image",
			unit: `[Unit]
Description=BadImg
[Container]
Image=${IMG:-nginx:alpine}
`,
			wantValid: false,
			wantErr:   "unexpanded variable",
		},
		{
			name: "rejects relative bind mount",
			unit: `[Unit]
Description=RelBind
[Container]
Image=docker.io/library/nginx:alpine
Volume=./infra/rustfs/bootstrap:/bootstrap:ro,z
`,
			wantValid: false,
			wantErr:   "relative bind mount",
		},
		{
			name: "rejects double colon SELinux volume",
			unit: `[Unit]
Description=DoubleColon
[Container]
Image=docker.io/library/nginx:alpine
Volume=data:/data:ro,z:Z
`,
			wantValid: false,
			wantErr:   "too many colon-separated segments",
		},
		{
			name: "rejects conflicting z and Z options",
			unit: `[Unit]
Description=ConflictZ
[Container]
Image=docker.io/library/nginx:alpine
Volume=data:/data:ro,z,Z
`,
			wantValid: false,
			wantErr:   "conflicting SELinux",
		},
		{
			name: "rejects invalid PublishPort",
			unit: `[Unit]
Description=InvalidPort
[Container]
Image=docker.io/library/nginx:alpine
PublishPort=99999:80
`,
			wantValid: false,
			wantErr:   "invalid PublishPort",
		},
		{
			name: "accepts valid unit with :ro,z and IPv4 PublishPort",
			unit: `[Unit]
Description=Valid
[Container]
Image=docker.io/library/nginx:alpine
Volume=/srv/data:/data:ro,z
PublishPort=127.0.0.1:8080:80/tcp
`,
			wantValid: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			valid, _, mode, err := ValidateQuadletFilesWithMode(map[string]string{"app.container": tc.unit})
			if mode != "binary" && mode != "ast" {
				t.Fatalf("unexpected dryRunMode %q", mode)
			}
			if valid != tc.wantValid {
				t.Fatalf("valid=%v, want %v (err=%v)", valid, tc.wantValid, err)
			}
			if !tc.wantValid {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
				}
			}
		})
	}
}
