package main

import (
	"os/exec"
	"testing"
)

// Fresh installs target PostgreSQL 18, and an older existing server must not
// keep the client tools at 16: a PG18 dump (archive 1.16) cannot be read by
// pg_restore 16, even when the destination server is PG16.
func TestPgEnsureClientTargetsPGTargetMajor(t *testing.T) {
	bash := requireBash(t)
	fn := scriptFunction(t, "x-ui.sh", "pg_ensure_client")
	const mocks = `set -u
yellow= plain=
PG_TARGET_MAJOR=18
pg_server_major() { [[ -n "${TEST_SERVER_MAJOR:-}" ]] && echo "${TEST_SERVER_MAJOR}"; }
pg_client_major() { [[ -n "${TEST_CLIENT_MAJOR:-}" ]] && echo "${TEST_CLIENT_MAJOR}"; }
pg_upgrade_client() { echo "upgrade:$1"; }
`
	cases := []struct {
		name        string
		serverMajor string
		clientMajor string
		want        string
	}{
		{"no server or client installs 18", "", "", "upgrade:18\n"},
		{"PG16 server upgrades client to 18", "16", "16", "upgrade:18\n"},
		{"PG16 server with client 18 is ready", "16", "18", ""},
		{"server newer than target installs matching client", "19", "18", "upgrade:19\n"},
		{"PG18 server without client installs 18", "18", "", "upgrade:18\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(bash, "-c", mocks+fn+"\npg_ensure_client")
			cmd.Env = append(cmd.Environ(),
				"TEST_SERVER_MAJOR="+tc.serverMajor,
				"TEST_CLIENT_MAJOR="+tc.clientMajor,
			)
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("pg_ensure_client: %v", err)
			}
			if string(out) != tc.want {
				t.Errorf("output = %q, want %q", out, tc.want)
			}
		})
	}
}
