package service_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"

	"smart-campaign-composer/internal/service"
)

// Çıkış kodunu görmek için ayrı bir process gerekir. Test programı kendini bu
// değişkenle yeniden başlatır ve servis gibi davranır.
const helperEnv = "SERVICE_TEST_HELPER"

func TestMain(m *testing.M) {
	waitForSignal := func(ctx context.Context) error {
		fmt.Println("hazır")
		<-ctx.Done()
		return ctx.Err()
	}
	switch os.Getenv(helperEnv) {
	case "":
		os.Exit(m.Run())
	case "servis":
		service.Main("test", waitForSignal)
	case "iş":
		service.Job("test", waitForSignal)
	}
}

// Sürekli çalışan servis için "kapan" sinyali normaldir. Bir kez çalışan iş için
// değildir: 0 ile çıkarsa Docker işi bitmiş sayar ve api ile worker'ı başlatır.
func TestExitCodeAfterSIGTERM(t *testing.T) {
	for kind, want := range map[string]int{"servis": 0, "iş": 1} {
		t.Run(kind, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), os.Args[0])
			cmd.Env = append(os.Environ(), helperEnv+"="+kind)
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			lines := bufio.NewScanner(out)
			if !lines.Scan() || lines.Text() != "hazır" {
				t.Fatalf("process hazır olmadı: %q", lines.Text())
			}
			if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			for lines.Scan() { // çıktı bitene kadar oku, sonra Wait çağrılabilir
			}
			var exit *exec.ExitError
			if err := cmd.Wait(); err != nil && !errors.As(err, &exit) {
				t.Fatal(err)
			}
			if got := cmd.ProcessState.ExitCode(); got != want {
				t.Fatalf("çıkış kodu = %d, beklenen %d", got, want)
			}
		})
	}
}
