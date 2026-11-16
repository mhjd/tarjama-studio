package studio

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFreshR2PrivateEndpointAndCurrentPromptContract(t *testing.T) {
	config := Config{Mode: "test", MediaEngine: "isolated-jobs", JobsURL: "https://172.31.250.1:40008"}
	runtime := DubbingRuntimeCandidate{QwenProfile: "tarjama-tts-qwen-4cpu-v1", AdaptiveContext: true, SafePinRetirement: true, CancelByKey: true}
	if !freshQualificationRuntimeAllowed(config, runtime) {
		t.Fatal("private R2 rejected")
	}
	for _, url := range []string{"https://172.31.250.1:40002", "http://172.31.250.1:40008", "https://172.31.250.1:40008/", "https://other:40008", "https://user@172.31.250.1:40008"} {
		bad := config
		bad.JobsURL = url
		if freshQualificationRuntimeAllowed(bad, runtime) {
			t.Fatal("unreviewed URL accepted", url)
		}
	}
	bad := config
	bad.Mode = "production"
	if freshQualificationRuntimeAllowed(bad, runtime) {
		t.Fatal("production accepted")
	}
	badRuntime := runtime
	badRuntime.SafePinRetirement = false
	if freshQualificationRuntimeAllowed(config, badRuntime) {
		t.Fatal("unsafe retirement accepted")
	}
	prompt, err := prompts.ReadFile("prompts/translate.txt")
	if err != nil || !strings.HasPrefix(string(prompt), "Version "+PromptVersion("translate")+".") || !strings.Contains(string(prompt), "(sws)") || !strings.Contains(string(prompt), "(ra)") || !strings.Contains(string(prompt), "invocation autonome") || !strings.Contains(string(prompt), "assalamou alaykoum") {
		t.Fatal("prompt envelope or distinctions missing", err)
	}
}

func TestFreshR2MemoryAdmissionDoesNotLowerCriticalOrDiskGuards(t *testing.T) {
	c := freshConfig{VoiceReserve: 2 * freshGiB, RegularReserve: 5 * freshGiB, AssemblyReserve: 3 * freshGiB}
	disk, ram := freshPhaseReserve(c, "voice")
	if disk != 2*freshGiB || ram != 6*freshGiB || freshCriticalMemory != 7*freshGiB/2 {
		t.Fatal("wrong admission/critical/disk", disk, ram)
	}
	for phase, want := range map[string]int64{"regular": 5 * freshGiB, "assembly": 3 * freshGiB, "verify": 0} {
		disk, _ := freshPhaseReserve(c, phase)
		if disk != want {
			t.Fatal("disk budget reduced", phase, disk)
		}
	}
	path := filepath.Join(t.TempDir(), "metrics.json")
	m := freshMetrics{UTC: time.Now().UTC(), Root: 10 * freshGiB, Annex: 10*freshGiB + freshGiB/4, Memory: freshCriticalMemory}
	if err := freshAtomic(path, m); err != nil {
		t.Fatal(err)
	}
	if _, err := freshReadMetrics(path); err != nil {
		t.Fatal("critical boundary rejected", err)
	}
	m.Memory--
	freshAtomic(path, m)
	if _, err := freshReadMetrics(path); err == nil {
		t.Fatal("critical guard disabled")
	}
	m.Memory = 6 * freshGiB
	m.Annex--
	freshAtomic(path, m)
	if _, err := freshReadMetrics(path); err == nil {
		t.Fatal("disk guard lowered")
	}
}
