package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The fresh-install selector must offer a local PostgreSQL installation and
// must never wait forever for a non-empty external DSN. Only the selector runs;
// package installation and the host's real /etc/default/x-ui stay untouched.
func TestInstallerPostgreSQLSelection(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("installer regressions require a POSIX environment; run them under WSL")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is required for the isolated installer regression tests")
	}

	configure := scriptFunction(t, "install.sh", "configure_database")
	configure = strings.ReplaceAll(configure, "/etc/default/x-ui", "$TEST_ENV_FILE")
	const driver = `set -u
GREEN= YELLOW= RED= BLUE= NC=
log() { printf 'LOG: %s\n' "$*"; }
warn() { printf 'WARN: %s\n' "$*" >&2; }
info() { printf 'INFO: %s\n' "$*"; }
err() { printf 'ERROR: %s\n' "$*" >&2; exit 1; }
: > "$TEST_CASE_DIR/prompts"
: > "$TEST_CASE_DIR/calls"
exec 3< "$TEST_INPUTS_FILE"
read_install_input() {
    local prompt="$1" variable="$2" value
    printf '%s\n' "$prompt" >> "$TEST_CASE_DIR/prompts"
    IFS= read -r value <&3 || return 1
    printf -v "$variable" '%s' "$value"
}
install_postgres_local() {
    echo local >> "$TEST_CASE_DIR/calls"
    [[ "${LOCAL_FAIL:-0}" == 0 ]] || return 1
    printf '%s\n' 'postgres://local:pass@127.0.0.1:5432/xui?sslmode=disable'
}
`
	const localDSN = "postgres://local:pass@127.0.0.1:5432/xui?sslmode=disable"
	tests := []struct {
		name        string
		inputs      string
		env         map[string]string
		existingDB  string
		wantDSN     string
		wantPrompts int
		wantLocal   int
		wantErr     string
	}{
		{
			name: "default PostgreSQL setup installs locally", inputs: "2\n\n",
			wantDSN: localDSN, wantPrompts: 2, wantLocal: 1,
		},
		{
			name: "explicit local PostgreSQL setup", inputs: "2\n1\n",
			wantDSN: localDSN, wantPrompts: 2, wantLocal: 1,
		},
		{
			name:    "external PostgreSQL DSN",
			inputs:  "2\n2\n postgres://u:p@db:5432/panel?sslmode=disable \n",
			wantDSN: "postgres://u:p@db:5432/panel?sslmode=disable", wantPrompts: 3,
		},
		{
			name: "blank external DSN fails after one prompt", inputs: "2\n2\n\n",
			wantPrompts: 3, wantErr: "XUI_DB_DSN is empty",
		},
		{
			name: "invalid PostgreSQL setup choice", inputs: "2\n3\n",
			wantPrompts: 2, wantErr: "Invalid PostgreSQL setup choice",
		},
		{
			name: "local installation failure is actionable", inputs: "2\n1\n",
			env: map[string]string{"LOCAL_FAIL": "1"}, wantPrompts: 2, wantLocal: 1,
			wantErr: "Local PostgreSQL installation failed",
		},
		{
			name: "SQLite remains the default", inputs: "\n", wantPrompts: 1,
		},
		{
			name: "unattended PostgreSQL keeps its supplied DSN",
			env: map[string]string{
				"XUI_NONINTERACTIVE": "1", "XUI_DB_TYPE": "postgres",
				"XUI_DB_DSN": "postgres://u:p@db/panel",
			},
			wantDSN: "postgres://u:p@db/panel",
		},
		{
			name: "existing database configuration is preserved", existingDB: "2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			inputs := filepath.Join(dir, "inputs")
			if err := os.WriteFile(inputs, []byte(tt.inputs), 0o600); err != nil {
				t.Fatal(err)
			}
			existingDB := tt.existingDB
			if existingDB == "" {
				existingDB = "0"
			}
			baseEnv := map[string]string{
				"PATH":               os.Getenv("PATH"),
				"HOME":               dir,
				"TEST_CASE_DIR":      dir,
				"TEST_INPUTS_FILE":   inputs,
				"TEST_ENV_FILE":      filepath.Join(dir, "x-ui-env"),
				"EXISTING_DB":        existingDB,
				"DB_DIR":             filepath.Join(dir, "db"),
				"XUI_NONINTERACTIVE": "0",
			}
			env := make([]string, 0, len(baseEnv)+len(tt.env))
			for key, value := range baseEnv {
				if _, overridden := tt.env[key]; !overridden {
					env = append(env, key+"="+value)
				}
			}
			for key, value := range tt.env {
				env = append(env, key+"="+value)
			}
			cmd := exec.Command(bash, "-c", driver+configure+"\nconfigure_database\n")
			cmd.Dir = dir
			cmd.Env = env
			output, runErr := cmd.CombinedOutput()
			if tt.wantErr != "" {
				if runErr == nil || !strings.Contains(string(output), tt.wantErr) {
					t.Fatalf("configure_database error = %v, output = %s; want %q", runErr, output, tt.wantErr)
				}
			} else if runErr != nil {
				t.Fatalf("configure_database: %v\n%s", runErr, output)
			}

			prompts, err := os.ReadFile(filepath.Join(dir, "prompts"))
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(string(prompts), "\n"); got != tt.wantPrompts {
				t.Errorf("prompts = %d, want %d\n%s", got, tt.wantPrompts, prompts)
			}
			calls, err := os.ReadFile(filepath.Join(dir, "calls"))
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(string(calls), "local\n"); got != tt.wantLocal {
				t.Errorf("local installation calls = %d, want %d", got, tt.wantLocal)
			}

			envData, readErr := os.ReadFile(filepath.Join(dir, "x-ui-env"))
			if tt.wantDSN != "" {
				want := fmt.Sprintf("XUI_DB_TYPE=postgres\nXUI_DB_DSN=%s\n", tt.wantDSN)
				if readErr != nil || string(envData) != want {
					t.Errorf("database env = %q, %v; want %q", envData, readErr, want)
				}
			} else if !os.IsNotExist(readErr) {
				t.Errorf("database env was unexpectedly written: %q (%v)", envData, readErr)
			}
		})
	}
}
