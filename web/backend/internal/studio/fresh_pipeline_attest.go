package studio

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

type freshVerification struct {
	Version   int                      `json:"version"`
	RunID     string                   `json:"run_id"`
	Status    string                   `json:"status"`
	Artifacts map[string]freshArtifact `json:"artifacts"`
}

func freshVerifyReceipt(report freshReport, v freshVerification) error {
	if report.Status != "ready_for_external_verification" || v.Version != 1 || v.RunID != report.RunID || v.Status != "passed" || len(v.Artifacts) != 2 || len(report.Artifacts) != 2 {
		return errors.New("fresh_external_verification_contract")
	}
	for _, kind := range []string{"original_subtitled", "french_dubbed"} {
		want, ok := report.Artifacts[kind]
		got, found := v.Artifacts[kind]
		if !ok || !found || !got.Decoded || !validSHA(got.SHA) || got.SHA != want.SHA || got.Size != want.Size || got.Duration < want.Duration-200 || got.Duration > want.Duration+200 || got.Width != want.Width || got.Height != want.Height {
			return errors.New("fresh_external_verification_mismatch")
		}
	}
	return nil
}
func freshAttest(configPath, proofPath string) error {
	if proofPath != "/verification/attestation.json" || !dubbingReadOnlyMount("/verification") {
		return errors.New("fresh_admin_attestation_mount")
	}
	for _, path := range []string{"/verification", "/"} {
		st, e := os.Lstat(path)
		if e != nil || !st.IsDir() || st.Mode().Perm()&0022 != 0 {
			return errors.New("fresh_admin_attestation_directory")
		}
		sys, ok := st.Sys().(*syscall.Stat_t)
		if !ok || sys.Uid != 0 {
			return errors.New("fresh_admin_attestation_directory")
		}
	}
	c, e := freshLoad(configPath)
	if e != nil {
		return e
	}
	raw, e := freshRead(filepath.Join(c.Journal, "report.json"), 1<<20, true)
	if e != nil {
		return e
	}
	var report freshReport
	if json.Unmarshal(raw, &report) != nil || report.RunID != c.RunID {
		return errors.New("fresh_report_identity")
	}
	file, e := os.OpenFile(proofPath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return e
	}
	defer file.Close()
	st, e := file.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0444 || st.Size() <= 0 || st.Size() > 65536 {
		return errors.New("fresh_admin_attestation_file")
	}
	stat, ok := st.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != 0 {
		return errors.New("fresh_admin_attestation_owner")
	}
	raw, e = io.ReadAll(io.LimitReader(file, 65537))
	if e != nil {
		return e
	}
	var v freshVerification
	if json.Unmarshal(raw, &v) != nil {
		return errors.New("fresh_external_verification_json")
	}
	if e = freshVerifyReceipt(report, v); e != nil {
		return e
	}
	if e = freshAttestedInput(c, &report); e != nil {
		return e
	}
	report.Status, report.Phase = "passed", "externally_verified"
	report.Artifacts = v.Artifacts
	now := time.Now().UTC()
	report.Finished = &now
	if e = freshAtomic(filepath.Join(c.Journal, "report.json"), report); e != nil {
		return e
	}
	if e = writeFreshMarkdown(filepath.Join(c.Journal, "report.md"), fmt.Sprintf("# Qualification fraîche Sirat\n\n**PASS technique externe**. Run `%s`, projet `%s`.\n\n%s → vrais fournisseurs → premier export → doublage : rapport natif conservé. Les deux MP4 ont été décodés séparément, sans réseau ni secrets; taille/SHA/durée/dimensions correspondent au reçu natif.\n\nPrompt `%s`. Login/UI, relecture humaine, qualité linguistique et écoute non qualifiés. Cette conférence1h ne prouve pas une limite2h. Voir report.json, verification-request.json et reçu externe.\n", c.RunID, report.Project, freshInputSummary(report), report.TranslationPrompt)); e != nil {
		return e
	}
	fmt.Println("PASS_FRESH_PIPELINE_EXTERNALLY_VERIFIED")
	return nil
}
