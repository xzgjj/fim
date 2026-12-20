package platform_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func repoText(t *testing.T, rel string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve caller path")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..", "..")
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(data)
}

func TestReconcileDeployTimerAndSchedule(t *testing.T) {
	timer := repoText(t, "deploy/systemd/fim-reconcile.timer")
	for _, needle := range []string{"OnUnitActiveSec=1h", "Persistent=true", "Unit=fim-reconcile.service", "WantedBy=timers.target"} {
		if !strings.Contains(timer, needle) {
			t.Fatalf("reconcile timer missing %q", needle)
		}
	}
	service := repoText(t, "deploy/systemd/fim-reconcile.service")
	for _, needle := range []string{"Type=oneshot", "EnvironmentFile=-@FIM_ETC@/reconcile.env", "ExecStart=@FIM_ROOT@/build/bin/fim reconcile --fix --json"} {
		if !strings.Contains(service, needle) {
			t.Fatalf("reconcile service missing %q", needle)
		}
	}
	setup := repoText(t, "deploy/wsl/setup.sh")
	for _, needle := range []string{"fim-reconcile.service", "fim-reconcile.timer", "${ETC_DIR}/reconcile.env", "FIM_CONVERSATION_DB_DSN", "FIM_GROUP_DB_DSN", "FIM_USER_DB_DSN", "FIM_FILE_DB_DSN"} {
		if !strings.Contains(setup, needle) {
			t.Fatalf("setup.sh missing %q", needle)
		}
	}
	start := repoText(t, "deploy/wsl/start.sh")
	if !strings.Contains(start, `[[ "${ONLY}" == "fim-reconcile" ]]`) || !strings.Contains(start, "systemctl start fim-reconcile.timer") {
		t.Fatal("start.sh must start fim-reconcile.timer for --only fim-reconcile")
	}
	stop := repoText(t, "deploy/wsl/stop.sh")
	if !strings.Contains(stop, "systemctl stop fim-reconcile.timer") {
		t.Fatal("stop.sh must stop fim-reconcile.timer")
	}
}
