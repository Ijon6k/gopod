package runtime

import "testing"

func TestSystemdServiceUnitName(t *testing.T) {
	cases := []struct {
		fileOrName string
		base       string
		want       string
	}{
		{fileOrName: "mypod.pod", base: "mypod", want: "mypod-pod.service"},
		{fileOrName: "MYPOD.POD", base: "mypod", want: "mypod-pod.service"},
		{fileOrName: "web.container", base: "web", want: "web.service"},
		{fileOrName: "web", base: "web", want: "web.service"},
	}

	for _, tc := range cases {
		if got := systemdServiceUnitName(tc.fileOrName, tc.base); got != tc.want {
			t.Errorf("systemdServiceUnitName(%q, %q) = %q, want %q", tc.fileOrName, tc.base, got, tc.want)
		}
	}
}
