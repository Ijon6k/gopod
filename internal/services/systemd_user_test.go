package services

import "testing"

func TestQuadletSupervisionDescribe(t *testing.T) {
	d := NewDeployer(nil, nil, nil, t.TempDir())
	unit, file, active := d.DescribeQuadletSupervision(Service{
		ID:        "proj-qweb-abc123",
		Name:      "qweb",
		ProjectID: "proj",
		Type:      "quadlet",
		Image:     "docker.io/traefik/whoami:v1.10.1",
		Port:      80,
		HostPort:  8089,
	})
	if unit == "" {
		t.Errorf("expected a primary unit name")
	}
	if file == "" {
		t.Errorf("expected a unit file path")
	}
	if active {
		t.Errorf("fresh unit must not report active")
	}
}
