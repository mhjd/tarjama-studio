package studio

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

type liveCapturedRenderer struct {
	next *brokerDirectRenderer
	unit directPublicationUnit
}

// Model outputs in this isolated test must remain bound to the same committed
// source pin as the renderer. The public worker is not enabled by this helper.
type livePinnedModel struct {
	next DubbingUnitExecutor
	pin  string
}

func (m livePinnedModel) Prepare(ctx context.Context, w DubbingWork) (PreparedDubbingUnit, error) {
	u, err := m.next.Prepare(ctx, w)
	if err != nil || u == nil {
		return u, err
	}
	return pinnedDubbingUnit{PreparedDubbingUnit: u, key: m.pin}, nil
}

func (r *liveCapturedRenderer) PreparePinned(ctx context.Context, w DubbingWork, pin string) (PreparedDubbingUnit, error) {
	u, err := r.next.PreparePinned(ctx, w, pin)
	if err != nil {
		return nil, err
	}
	var ok bool
	r.unit, ok = u.(directPublicationUnit)
	if !ok {
		return nil, ErrConflict
	}
	return liveLostAck{r.unit}, nil
}

type liveLostAck struct{ directPublicationUnit }

type liveDropAckResponse struct {
	base    http.RoundTripper
	dropped bool
}

func (d *liveDropAckResponse) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := d.base.RoundTrip(r)
	if err == nil && !d.dropped && r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/ack") && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		d.dropped = true
		resp.Body.Close()
		return nil, errors.New("synthetic lost ACK response")
	}
	return resp, err
}

func (u liveLostAck) Acknowledge(context.Context) error {
	if os.Getenv("TARJAMA_AUDIO_CHAIN_SIGKILL") == "1" {
		binary, err := os.Executable()
		if err != nil {
			return err
		}
		child := exec.Command(binary, "-test.run=^TestRealAudioAckSIGKILLHelper$", "-test.count=1")
		child.Env = append(os.Environ(), "TARJAMA_REAL_ACK_KILL=1", "TARJAMA_REAL_ACK_JOB="+u.Intent.RemoteJobID)
		err = child.Run()
		exit, ok := err.(*exec.ExitError)
		if !ok {
			return errors.New("arrêt brutal non confirmé")
		}
		status, ok := exit.Sys().(syscall.WaitStatus)
		if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
			return errors.New("arrêt brutal non confirmé")
		}
	}
	return errors.New("interruption synthétique avant ACK")
}

func TestRealAudioAckSIGKILLHelper(t *testing.T) {
	if os.Getenv("TARJAMA_REAL_ACK_KILL") != "1" {
		t.Skip("helper")
	}
	token, err := os.ReadFile("/run/vps-tts-test-client/token")
	if err != nil {
		t.Fatal("identité absente")
	}
	address := "https://127.0.0.1:40004"
	if os.Getenv("TARJAMA_AUDIO_CHAIN_POD") == "1" {
		address = "https://10.42.0.1:40006"
	}
	c, err := NewIsolatedMTLSClient(address, strings.TrimSpace(string(token)), "/run/vps-tts-test-client/server.crt", "/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("TARJAMA_AUDIO_CHAIN_POD") == "1" {
		c.HTTP.Transport.(*http.Transport).TLSClientConfig.ServerName = "127.0.0.1"
	}
	if err = c.action(context.Background(), os.Getenv("TARJAMA_REAL_ACK_JOB"), "ack"); err != nil {
		t.Fatal(err)
	}
	_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
}

// This uses only the administrator-provided synthetic pin fixture and three
// generated WAV tones. It does not run Qwen, use user projects, or publish.
func TestSourceComposeVADLiveSynthetic(t *testing.T) {
	if os.Getenv("TARJAMA_AUDIO_CHAIN_LIVE") != "1" {
		t.Skip("qualification explicite requise")
	}
	journal := os.Getenv("TARJAMA_AUDIO_CHAIN_JOURNAL")
	fixture := os.Getenv("TARJAMA_AUDIO_CHAIN_FIXTURES")
	if journal == "" || fixture == "" {
		t.Fatal("journal privé et fixtures requis")
	}
	if err := os.MkdirAll(journal, 0700); err != nil {
		t.Fatal(err)
	}
	token, err := os.ReadFile("/run/vps-tts-test-client/token")
	if err != nil {
		t.Fatal("identité de test absente")
	}
	address := "https://127.0.0.1:40004"
	if os.Getenv("TARJAMA_AUDIO_CHAIN_POD") == "1" {
		address = "https://10.42.0.1:40006"
	}
	var client *IsolatedClient
	if os.Getenv("TARJAMA_AUDIO_CHAIN_SOCKET") == "1" {
		client, err = NewIsolatedMTLSUnixClient("/run/vps-tts-relay/proxy.sock", strings.TrimSpace(string(token)), "/run/vps-tts-test-client/server.crt", "/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
	} else {
		client, err = NewIsolatedMTLSClient(address, strings.TrimSpace(string(token)), "/run/vps-tts-test-client/server.crt", "/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
	}
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("TARJAMA_AUDIO_CHAIN_POD") == "1" {
		client.HTTP.Transport.(*http.Transport).TLSClientConfig.ServerName = "127.0.0.1"
	}
	s, owner, p, _, _ := pinFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	const media = "dubbing-audio-chain-synthetic-20261104.mp4"
	const sourceSHA = "e526c9dfae9551a6d4bb9a3544d8b2b3ae10baa9e9ffdac3c9a4bcfbf2d31701"
	_, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error {
		q.Media = media
		q.Width = 320
		q.Height = 180
		q.MediaIdentity = &MediaIdentity{Name: media, Size: 228806, SHA256: sourceSHA, Generation: q.Generation}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	w := pinDubbingWork(t, s, owner, p)
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET recipe=$2 WHERE id=$1`, w.ID, directDubbingRecipe); err != nil {
		t.Fatal(err)
	}
	w.Recipe = directDubbingRecipe
	_, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Duration = 6000; return nil })
	if err != nil {
		t.Fatal(err)
	}
	// The job snapshot is captured at enqueue time by the generic fixture.
	// Bind its synthetic source duration before claiming the later phases.
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET input=jsonb_set(input,'{project,duration_ms}','6000'::jsonb) WHERE id=$1`, w.ID); err != nil {
		t.Fatal(err)
	}
	pins := &SourcePinCoordinator{Store: s, Client: client}
	pin, err := pins.BeginDubbing(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	journalPath := filepath.Join(journal, "pending-"+pin+".json")
	writeJournal := func(operations []map[string]string) {
		data, _ := json.Marshal(map[string]any{"pin_id": pin, "media": media, "job_id": w.ID, "operations": operations})
		if e := os.WriteFile(journalPath, data, 0600); e != nil {
			t.Error("journal indisponible")
		}
	}
	writeJournal(nil)
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
		defer stop()
		rows, e := s.DB.Query(cleanupCtx, `SELECT key,remote_id,profile FROM dubbing_operations WHERE job_id=$1`, w.ID)
		var ops []map[string]string
		if e == nil {
			for rows.Next() {
				var key, remote, profile string
				if rows.Scan(&key, &remote, &profile) == nil {
					ops = append(ops, map[string]string{"key": key, "remote_id": remote, "profile": profile})
				}
			}
			rows.Close()
		}
		writeJournal(ops)
		if !t.Failed() {
			if e = pins.RequestRetirement(cleanupCtx, pin); e == nil {
				_, e = pins.Advance(cleanupCtx, pin)
			}
			if e == nil {
				_ = os.Remove(journalPath)
			} else {
				t.Error("retrait du pin non confirmé")
			}
		}
	})
	state, err := pins.Advance(ctx, pin)
	if err != nil || state != "committed" {
		t.Fatal("pin", state, err)
	}
	checkpointRoot := filepath.Join(journal, "checkpoints-"+pin)
	writeCheckpoint := func(work DubbingWork, name string, data []byte) string {
		t.Helper()
		key, e := dubbingOperationKey(work)
		if e != nil {
			t.Fatal(e)
		}
		dir := filepath.Join(checkpointRoot, key)
		if e = os.MkdirAll(dir, 0700); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, name), data, 0600); e != nil {
			t.Fatal(e)
		}
		return digest(data)
	}
	useModels := os.Getenv("TARJAMA_AUDIO_CHAIN_REAL_MODELS") == "1"
	if useModels {
		models := &BrokerDubbingExecutor{Operations: s, Client: client, Root: checkpointRoot, Poll: time.Second, LoadCheckpoint: s.LoadDubbingCheckpoint}
		if err = runDubbingUnit(ctx, s, livePinnedModel{next: models, pin: pin}, w, 5*time.Second); err != nil {
			t.Fatal("synthèse réelle", err)
		}
	} else {
		takeData, e := os.ReadFile(filepath.Join(fixture, "take-0000.wav"))
		if e != nil {
			t.Fatal(e)
		}
		cp := DubbingCheckpoint{ArtifactSHA256: writeCheckpoint(w, "audio.wav", takeData), SourcePinID: pin, AudioMS: 1000}
		if err = s.RecordDubbingUnit(ctx, w, cp, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	w, err = s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if useModels {
		models := &BrokerDubbingExecutor{Operations: s, Client: client, Root: checkpointRoot, Poll: time.Second, LoadCheckpoint: s.LoadDubbingCheckpoint}
		if err = runDubbingUnit(ctx, s, livePinnedModel{next: models, pin: pin}, w, 5*time.Second); err != nil {
			t.Fatal("alignement réel", err)
		}
	} else {
		alignment := []byte(`{"words":[{"word":"Bonjour","start":0.1,"end":0.9}]}`)
		if err = s.RecordDubbingUnit(ctx, w, DubbingCheckpoint{ArtifactSHA256: writeCheckpoint(w, "alignment.json", alignment), SourcePinID: pin, AudioMS: 1000}, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	w, err = s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	source := &brokerSourceAudio{Store: s, Client: client, Root: filepath.Join(root, "source"), Poll: time.Second, AllowWindowQualification: os.Getenv("TARJAMA_AUDIO_CHAIN_WINDOWS") == "1"}
	vad := &BrokerDubbingVAD{Store: s, Client: client, Root: filepath.Join(root, "vad"), Poll: time.Second}
	prepared, regions, err := prepareDirectSource(ctx, source, vad, w, pin)
	if err != nil {
		t.Fatal("source/VAD: ", err)
	}
	if prepared.FLAC.Size <= 0 || len(regions.Regions) == 0 {
		t.Fatal("aucune parole source détectée")
	}
	if os.Getenv("TARJAMA_AUDIO_CHAIN_WINDOWS") == "1" {
		firstManifest, e := buildSourceWindowManifest(w.Project, 0, 2*48000)
		if e != nil {
			t.Fatal(e)
		}
		// Stay away from the last AAC frame; the final 64–66 s case on the
		// administrator's 66 s fixture is explicitly not qualified.
		lastManifest, e := buildSourceWindowManifest(w.Project, 2*48000, 2*48000)
		if e != nil {
			t.Fatal(e)
		}
		tailManifest, e := buildSourceWindowManifest(w.Project, 4*48000, 2*48000)
		if e != nil {
			t.Fatal(e)
		}
		first, e := source.PrepareWindow(ctx, w, pin, firstManifest.StartSample, firstManifest.WindowSamples)
		if e != nil {
			t.Fatal("première fenêtre", e)
		}
		last, e := source.PrepareWindow(ctx, w, pin, lastManifest.StartSample, lastManifest.WindowSamples)
		if e != nil {
			t.Fatal("dernière fenêtre", e)
		}
		tail, e := source.PrepareWindow(ctx, w, pin, tailManifest.StartSample, tailManifest.WindowSamples)
		if e != nil {
			t.Fatal("fenêtre finale", e)
		}
		again, e := source.PrepareWindow(ctx, w, pin, firstManifest.StartSample, firstManifest.WindowSamples)
		if e != nil || again.remote != first.remote || first.remote == last.remote {
			t.Fatal("reprise des fenêtres", e)
		}
		decode := func(path string) []byte {
			t.Helper()
			pcm, e := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", path, "-ac", "1", "-ar", "48000", "-sample_fmt", "s16", "-f", "s16le", "pipe:1").Output()
			if e != nil {
				t.Fatal("décodage PCM", e)
			}
			return pcm
		}
		// The old full-source profile may quantize differently. This separate
		// zero-offset window is a same-profile comparison, not an independent
		// direct decode of the pinned MP4.
		wholeWindow, e := source.PrepareWindow(ctx, w, pin, 0, 6*48000)
		if e != nil {
			t.Fatal("référence même profil", e)
		}
		whole, pcmFirst, pcmLast, pcmTail := decode(wholeWindow.Path), decode(first.Path), decode(last.Path), decode(tail.Path)
		const twoSeconds = 2 * 48000 * 2
		if len(whole) < 3*twoSeconds || len(pcmFirst) != twoSeconds || len(pcmLast) != twoSeconds || len(pcmTail) != twoSeconds || !bytes.Equal(pcmFirst, whole[:twoSeconds]) || !bytes.Equal(pcmLast, whole[twoSeconds:2*twoSeconds]) || !bytes.Equal(pcmTail, whole[2*twoSeconds:3*twoSeconds]) {
			for name, data := range map[string][]byte{"whole": whole, "first": pcmFirst, "second": pcmLast, "tail": pcmTail} {
				if e = os.WriteFile(filepath.Join(journal, "pcm-"+pin+"-"+name+".s16le"), data, 0600); e != nil {
					t.Error("conservation PCM impossible")
				}
			}
			t.Fatal("fenêtres PCM différentes de la référence de même profil ; échantillons conservés avant ACK")
		}
		if ref := os.Getenv("TARJAMA_AUDIO_CHAIN_REFERENCE_MP4"); ref != "" {
			fp, e := fingerprint(ref, 16<<20)
			if e != nil || fp.Size != 228806 || fp.SHA256 != sourceSHA {
				t.Fatal("fixture MP4 de référence différente", e)
			}
			continuous := decode(ref)
			if len(continuous) < 2*twoSeconds {
				t.Fatal("référence PCM trop courte")
			}
			for n, pair := range []struct {
				window, baseline []byte
				offset           int
			}{{pcmFirst, continuous[:twoSeconds], 0}, {pcmLast, continuous[twoSeconds : 2*twoSeconds], twoSeconds / 2}} {
				if len(pair.window) != len(pair.baseline) {
					t.Fatalf("fenêtre %d : taille PCM différente", n)
				}
				for i := 0; i < len(pair.window); i += 2 {
					if pair.window[i] != pair.baseline[i] || pair.window[i+1] != pair.baseline[i+1] {
						_ = os.WriteFile(filepath.Join(journal, "pcm-"+pin+"-direct.s16le"), continuous, 0600)
						_ = os.WriteFile(filepath.Join(journal, "pcm-"+pin+"-window.s16le"), pair.window, 0600)
						t.Fatalf("premier échantillon divergent : position source %d, fenêtre %d, source %d, fenêtre %d", pair.offset+i/2, n, int16(binary.LittleEndian.Uint16(pair.baseline[i:i+2])), int16(binary.LittleEndian.Uint16(pair.window[i:i+2])))
					}
				}
			}
			t.Log("fenêtres identiques au décodage PCM continu du MP4 synthétique")
		}
		for _, window := range []*preparedSourceAudio{first, last, tail, wholeWindow} {
			if e = window.Acknowledge(ctx); e != nil {
				t.Fatal("ACK fenêtre", e)
			}
		}
		if _, _, e = prepareWindowSourceActivity(ctx, source, vad, w, pin, firstManifest); e != nil {
			t.Fatal("VAD fenêtre", e)
		}
		wholeManifest, e := buildSourceWindowManifest(w.Project, 0, 6*48000)
		if e != nil {
			t.Fatal(e)
		}
		_, wholeActivity, e := prepareWindowSourceActivity(ctx, source, vad, w, pin, wholeManifest)
		if e != nil {
			t.Fatal("VAD source entier", e)
		}
		longActivity, e := prepareLongSourceVAD(ctx, source, vad, w, pin)
		if e != nil {
			t.Fatal("VAD long source", e)
		}
		if len(wholeActivity) != len(longActivity) {
			t.Fatal("VAD long différent")
		}
		for i := range wholeActivity {
			if len(wholeActivity[i]) != 2 || len(longActivity[i]) != 2 || wholeActivity[i][0] != longActivity[i][0] || wholeActivity[i][1] != longActivity[i][1] {
				t.Fatal("VAD long différent")
			}
		}
		if replay, e := prepareLongSourceVAD(ctx, source, vad, w, pin); e != nil || len(replay) != len(longActivity) {
			t.Fatal("reprise VAD long", e)
		}
		t.Logf("fenêtres source réelles : trois fois 2 s, dernière incluse, identifiants distincts et reprise")
	}
	var takes []directTakeCheckpoint
	for _, name := range []string{"take-0000.wav", "take-0001.wav", "take-0002.wav"} {
		path := filepath.Join(fixture, name)
		fp, e := fingerprint(path, 16<<20)
		if e != nil {
			t.Fatal("fixture WAV", e)
		}
		takes = append(takes, directTakeCheckpoint{AudioPath: path, Audio: DubbingCheckpoint{AudioMS: 1000, ArtifactSHA256: fp.SHA256}})
	}
	placements := []directPlacement{{VoiceStart: 500, End: 1800}, {VoiceStart: 2500, End: 3800}, {VoiceStart: 4500, End: 5800}}
	manifest, err := buildAudioComposeManifest(takes, placements, 6000)
	if err != nil {
		t.Fatal(err)
	}
	composer := &brokerComposeAudio{Store: s, Client: client, Root: filepath.Join(root, "compose"), Work: w, PinID: pin, Poll: time.Second}
	voice, fp, err := composer.Compose(ctx, manifest, takes)
	if err != nil {
		t.Fatal("compose", err)
	}
	voice2, fp2, err := composer.Compose(ctx, manifest, takes)
	if err != nil || voice2 != voice || fp2 != fp {
		t.Fatal("reprise compose", err)
	}
	voiceVAD, err := vad.Prepare(ctx, w, pin, "voice", voice, 6000)
	if err != nil {
		t.Fatal("VAD voix", err)
	}
	if err = voiceVAD.Acknowledge(ctx); err != nil {
		t.Fatal("ACK VAD voix", err)
	}
	if os.Getenv("TARJAMA_AUDIO_CHAIN_BATCHES") == "1" {
		// Five generated takes force two real broker composition jobs, without
		// increasing profile quotas or touching a user project.
		all := []directTakeCheckpoint{takes[0], takes[1], takes[2], takes[0], takes[1]}
		positions := []directPlacement{{VoiceStart: 500, End: 1800}, {VoiceStart: 2500, End: 3800}, {VoiceStart: 4500, End: 5800}, {VoiceStart: 6500, End: 7800}, {VoiceStart: 8500, End: 9800}}
		batches, e := planAudioBatches(all, positions, 11000)
		if e != nil || len(batches) != 2 {
			t.Fatal("plan des lots", e)
		}
		planSHA, finalPlan, paths, e := s.composeAudioBatches(ctx, w, pin, composer.Root, all, positions, 11000, composer)
		if e != nil || len(paths) != 2 || finalPlan.OutputSamples != 11000*48 {
			t.Fatal("constructeur des lots", e)
		}
		replayed, replayPlan, replayPaths, e := s.composeAudioBatches(ctx, w, pin, composer.Root, all, positions, 11000, composer)
		if e != nil || replayed != planSHA || replayPlan.OutputSamples != finalPlan.OutputSamples || len(replayPaths) != len(paths) {
			t.Fatal("reprise constructeur", e)
		}
		var decoded []byte
		var joinedPaths [2]string
		for ordinal, batch := range batches {
			file := paths[ordinal]
			if replayPaths[ordinal] != file {
				t.Fatal("chemin lot modifié")
			}
			joinedPaths[ordinal] = file
			pcm, e := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", file, "-f", "s16le", "-ac", "1", "-ar", "48000", "pipe:1").Output()
			if e != nil {
				t.Fatal("décodage lot", e)
			}
			if int64(len(pcm)) != (batch.EndMS-batch.StartMS)*96 {
				t.Fatal("durée échantillons lot invalide")
			}
			decoded = append(decoded, pcm...)
		}
		if len(decoded) != 11000*96 {
			t.Fatal("durée cumulée invalide")
		}
		for i, cp := range all {
			wav, e := os.ReadFile(cp.AudioPath)
			if e != nil || len(wav) != 96044 {
				t.Fatal("WAV synthétique", e)
			}
			start := positions[i].VoiceStart * 96
			if !bytes.Equal(decoded[start:start+96000], wav[44:]) {
				t.Fatal("raccord ou prise modifiés", i)
			}
		}
		for _, interval := range [][2]int64{{0, 500}, {1500, 2500}, {9500, 11000}} {
			for _, v := range decoded[interval[0]*96 : interval[1]*96] {
				if v != 0 {
					t.Fatal("silence modifié")
				}
			}
		}
		originalTransport := client.HTTP.Transport
		drop := &liveDropAckResponse{base: originalTransport}
		client.HTTP.Transport = drop
		_, _, e = composer.joinTwoAudioBatches(ctx, planSHA, [2]int{0, 1}, joinedPaths)
		client.HTTP.Transport = originalTransport
		if !errors.Is(e, errDubbingAckPending) || !drop.dropped {
			t.Fatal("perte ACK non simulée", e)
		}
		joined, joinedFP, e := composer.joinTwoAudioBatches(ctx, planSHA, [2]int{0, 1}, joinedPaths)
		if e != nil {
			t.Fatal("jonction des lots", e)
		}
		joinedAgain, againFP, e := composer.joinTwoAudioBatches(ctx, planSHA, [2]int{0, 1}, joinedPaths)
		if e != nil || joinedAgain != joined || againFP != joinedFP {
			t.Fatal("reprise de jonction", e)
		}
		originalPart, e := os.ReadFile(joinedPaths[0])
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(joinedPaths[0], []byte("modified"), 0600); e != nil {
			t.Fatal(e)
		}
		if _, _, e = composer.joinTwoAudioBatches(ctx, planSHA, [2]int{0, 1}, joinedPaths); e == nil {
			t.Fatal("lot modifié accepté")
		}
		if e = os.WriteFile(joinedPaths[0], originalPart, 0600); e != nil {
			t.Fatal(e)
		}
		joinedPCM, e := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", joined, "-f", "s16le", "-ac", "1", "-ar", "48000", "pipe:1").Output()
		if e != nil || !bytes.Equal(joinedPCM, decoded) {
			t.Fatal("jonction modifie les échantillons", e)
		}
		if os.Getenv("TARJAMA_AUDIO_CHAIN_FIFO") == "1" {
			originalTransport = client.HTTP.Transport
			fifoDrop := &liveDropAckResponse{base: originalTransport}
			client.HTTP.Transport = fifoDrop
			_, _, e = composer.onepassFIFOTwoAudioBatches(ctx, planSHA, [2]int{0, 1}, joinedPaths)
			client.HTTP.Transport = originalTransport
			if !errors.Is(e, errDubbingAckPending) || !fifoDrop.dropped {
				t.Fatal("perte ACK FIFO non simulée", e)
			}
			fifoPath, fifoFP, e := composer.onepassFIFOTwoAudioBatches(ctx, planSHA, [2]int{0, 1}, joinedPaths)
			if e != nil {
				t.Fatal("reprise FIFO", e)
			}
			fifoAgain, againFP, e := composer.onepassFIFOTwoAudioBatches(ctx, planSHA, [2]int{0, 1}, joinedPaths)
			if e != nil || fifoAgain != fifoPath || againFP != fifoFP {
				t.Fatal("rejeu FIFO", e)
			}
			fifoPCM, e := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", fifoPath, "-f", "s16le", "-ac", "1", "-ar", "48000", "pipe:1").Output()
			if e != nil || !bytes.Equal(fifoPCM, decoded) {
				t.Fatal("FIFO modifie les échantillons", e)
			}
			meta := filepath.Join(filepath.Dir(fifoPath), "result.json")
			saved, e := os.ReadFile(meta)
			if e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(meta, []byte(`{"version":1}`), 0600); e != nil {
				t.Fatal(e)
			}
			if _, _, e = composer.onepassFIFOTwoAudioBatches(ctx, planSHA, [2]int{0, 1}, joinedPaths); e == nil {
				t.Fatal("reçu FIFO altéré accepté")
			}
			if e = os.WriteFile(meta, saved, 0600); e != nil {
				t.Fatal(e)
			}
			t.Logf("FIFO réel : deux lots, ACK repris, PCM exact et reçu altéré refusé")
		}
		if os.Getenv("TARJAMA_AUDIO_CHAIN_TAR") == "1" {
			if os.Getenv("TARJAMA_AUDIO_CHAIN_TAR_DELIVERY") == "1" {
				if os.Getenv("TARJAMA_AUDIO_CHAIN_POD") != "1" {
					t.Fatal("la remise FLAC exige le PV de qualification du pod")
				}
				composer.AudioDeliveryRoot = "/delivery"
				t.Cleanup(func() {
					if t.Failed() {
						return
					}
					cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
					defer cancel()
					if _, e := s.DB.Exec(cleanupCtx, `UPDATE dubbing_audio_handoffs SET state='delete_requested' WHERE job_id=$1 AND state='committed' AND acknowledged`, w.ID); e != nil {
						t.Error("intention nettoyage FLAC", e)
						return
					}
					if e := composer.reconcileAudioHandoffDeletes(cleanupCtx); e != nil {
						t.Error("nettoyage FLAC", e)
					}
				})
			}
			withSilence := []directPlacement{positions[0], positions[1], positions[2], {VoiceStart: 125000, End: 126300}, {VoiceStart: 127000, End: 128300}}
			variable, files, e := composer.prepareVariableBatches(ctx, all, withSilence, 130000)
			if e != nil {
				t.Fatal("lots variables", e)
			}
			silent := false
			for _, part := range variable.Parts {
				if part.Kind == "silence" {
					silent = true
				}
			}
			if !silent {
				t.Fatal("intervalle silencieux absent")
			}
			originalTransport = client.HTTP.Transport
			if composer.AudioDeliveryRoot != "" {
				handoffDrop := &dropAudioHandoffResponse{base: originalTransport}
				client.HTTP.Transport = handoffDrop
				_, _, e = composer.prepareTarAudio(ctx, variable, files)
				client.HTTP.Transport = originalTransport
				if e == nil || !handoffDrop.dropped {
					t.Fatal("réponse de remise FLAC non perdue", e)
				}
				var pending int
				if e = s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_audio_handoffs WHERE job_id=$1 AND state='pending'`, w.ID).Scan(&pending); e != nil || pending != 1 {
					t.Fatal("intention FLAC absente", e)
				}
			}
			tarDrop := &liveDropAckResponse{base: originalTransport}
			client.HTTP.Transport = tarDrop
			_, _, e = composer.prepareTarAudio(ctx, variable, files)
			client.HTTP.Transport = originalTransport
			if !errors.Is(e, errDubbingAckPending) || !tarDrop.dropped {
				t.Fatal("perte ACK TAR non simulée", e)
			}
			path, fp, e := composer.prepareTarAudio(ctx, variable, files)
			if e != nil {
				t.Fatal("reprise TAR", e)
			}
			again, fp2, e := composer.prepareTarAudio(ctx, variable, files)
			if e != nil || again != path || fp2 != fp {
				t.Fatal("rejeu TAR", e)
			}
			pcm, e := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", path, "-f", "s16le", "-ac", "1", "-ar", "48000", "pipe:1").Output()
			if e != nil || len(pcm) != 130000*96 {
				t.Fatal("durée TAR", e)
			}
			for i, cp := range all {
				wav, e := os.ReadFile(cp.AudioPath)
				if e != nil {
					t.Fatal(e)
				}
				start := withSilence[i].VoiceStart * 96
				if !bytes.Equal(pcm[start:start+96000], wav[44:]) {
					t.Fatal("prise TAR altérée", i)
				}
			}
			for _, v := range pcm[60000*96 : 120000*96] {
				if v != 0 {
					t.Fatal("silence TAR altéré")
				}
			}
			if os.Getenv("TARJAMA_AUDIO_CHAIN_FROM_CHECKPOINTS") == "1" {
				if !useModels {
					t.Fatal("les checkpoints vocaux réels sont requis")
				}
				checked, e := s.loadDirectTakeCheckpoints(ctx, w, pin, checkpointRoot)
				if e != nil || len(checked) != 1 {
					t.Fatal("chargement checkpoints modèles", e)
				}
				duration := checked[0].Audio.AudioMS
				if duration <= 0 || duration > 55000 {
					t.Fatal("durée checkpoint hors profil court")
				}
				placements := []directPlacement{{VoiceStart: 500, End: duration + 1000}}
				modelPlan, modelFiles, e := composer.prepareVariableBatches(ctx, checked, placements, duration+1500)
				if e != nil {
					t.Fatal("lots depuis checkpoints modèles", e)
				}
				modelPath, _, e := composer.prepareTarAudio(ctx, modelPlan, modelFiles)
				if e != nil {
					t.Fatal("TAR depuis checkpoints modèles", e)
				}
				actual, e := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", modelPath, "-f", "s16le", "-ac", "1", "-ar", "48000", "pipe:1").Output()
				if e != nil {
					t.Fatal("décodage piste modèle", e)
				}
				original, e := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", checked[0].AudioPath, "-f", "s16le", "-ac", "1", "-ar", "48000", "pipe:1").Output()
				if e != nil {
					t.Fatal("décodage prise modèle", e)
				}
				if len(original) == 0 || 500*96+len(original) > len(actual) || !bytes.Equal(actual[500*96:500*96+len(original)], original) {
					t.Fatal("prise modèle altérée")
				}
				t.Logf("TAR depuis checkpoints Qwen et Whisper : %d ms de voix, PCM identique", duration)
			}
			if os.Getenv("TARJAMA_AUDIO_CHAIN_TAR_WORKER_CRASH") == "1" {
				if os.Getenv("TARJAMA_AUDIO_CHAIN_SOCKET") != "1" && os.Getenv("TARJAMA_AUDIO_CHAIN_POD") != "1" {
					t.Fatal("le test crash exige un relais de qualification")
				}
				crashPlan := variable
				crashPlan.Parts = append(append([]variableAudioPart(nil), variable.Parts...), variableAudioPart{Kind: "silence", Samples: 48000})
				crashPlan.OutputSamples += 48000
				spec := tarWorkerCrashSpec{Plan: crashPlan, Files: files, Root: composer.Root, Pin: pin, AudioDeliveryRoot: composer.AudioDeliveryRoot}
				payload, e := json.Marshal(spec)
				if e != nil {
					t.Fatal(e)
				}
				specPath := filepath.Join(journal, "tar-worker-crash-"+pin+".json")
				if e = os.WriteFile(specPath, payload, 0600); e != nil {
					t.Fatal(e)
				}
				var schema string
				if e = s.DB.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); e != nil {
					t.Fatal(e)
				}
				if _, e = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease_until=now()-interval '1 second' WHERE id=$1`, w.ID); e != nil {
					t.Fatal(e)
				}
				binary, e := os.Executable()
				if e != nil {
					t.Fatal(e)
				}
				child := exec.CommandContext(ctx, binary, "-test.run=^TestTarWorkerSIGKILLHelper$", "-test.count=1")
				child.Env = append(os.Environ(), "TARJAMA_TAR_WORKER_CRASH_CHILD=1", "TARJAMA_TAR_WORKER_SCHEMA="+schema, "TARJAMA_TAR_WORKER_SPEC="+specPath)
				child.Stdout = os.Stdout
				child.Stderr = os.Stderr
				e = child.Run()
				if x, ok := e.(*exec.ExitError); !ok || !x.Sys().(syscall.WaitStatus).Signaled() || x.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
					t.Fatal("SIGKILL worker non confirmé", e)
				}
				var before int
				if e = s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_operations WHERE job_id=$1 AND profile=$2`, w.ID, tarAudioProfile).Scan(&before); e != nil || before != 2 {
					t.Fatal("opération TAR absente", e)
				}
				if composer.AudioDeliveryRoot != "" {
					e = composer.reconcileAudioHandoffAcks(ctx)
				} else {
					e = composer.ReconcileAcks(ctx)
				}
				if e != nil {
					t.Fatal("réconciliation ACK worker", e)
				}
				if _, e = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease_until=now()-interval '1 second' WHERE id=$1`, w.ID); e != nil {
					t.Fatal(e)
				}
				w, e = s.ClaimDubbing(ctx)
				if e != nil {
					t.Fatal("reprise du bail", e)
				}
				composer.Work = w
				restored, restoredFP, e := composer.prepareTarAudio(ctx, crashPlan, files)
				if e != nil {
					t.Fatal("reprise worker TAR", e)
				}
				if got, e := fingerprint(restored, tarQualificationOutput); e != nil || got != restoredFP {
					t.Fatal("audio repris incohérent", e)
				}
				var after int
				if e = s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_operations WHERE job_id=$1 AND profile=$2`, w.ID, tarAudioProfile).Scan(&after); e != nil || after != before {
					t.Fatal("opération TAR dupliquée", e)
				}
				_ = os.Remove(specPath)
				t.Log("SIGKILL du worker entier après ACK distant, réconciliation et reprise sans nouveau job : PASS")
			}
			t.Logf("TAR réel : %d lots, silence intégral, ACK repris et PCM exact", len(variable.Parts))
		}
		t.Logf("lots audio réels : %d prises, %d lots, 11000 ms sans perte d'échantillon", len(all), len(batches))
	}
	if os.Getenv("TARJAMA_AUDIO_CHAIN_RENDER") == "1" {
		quarantine := journal
		if os.Getenv("TARJAMA_AUDIO_CHAIN_PUBLICATION") == "1" {
			quarantine = "/delivery"
		}
		renderer := &brokerDirectRenderer{Store: s, Client: client, Source: source, VAD: vad, ComposeRoot: filepath.Join(root, "render-compose"), CheckpointRoot: checkpointRoot, OutputRoot: filepath.Join(root, "render-inputs"), Quarantine: quarantine}
		if os.Getenv("TARJAMA_AUDIO_CHAIN_LONG_RENDER") == "1" {
			if os.Getenv("TARJAMA_AUDIO_CHAIN_POD") != "1" || os.Getenv("TARJAMA_AUDIO_CHAIN_PUBLICATION") != "1" || !source.AllowWindowQualification {
				t.Fatal("long render requires the qualification pod, RO delivery and source windows")
			}
			renderer.AudioDeliveryRoot = "/delivery"
		}
		if os.Getenv("TARJAMA_AUDIO_CHAIN_PUBLICATION") == "1" {
			a, server := testAPI(t, s)
			a.Config.DubbingQualification = true
			a.Config.DubbingQuarantine = quarantine
			session, csrf := sessionFor(t, s, owner)
			var originalID string
			if e := s.DB.QueryRow(ctx, `SELECT original_job FROM dubbing_jobs WHERE id=$1`, w.ID).Scan(&originalID); e != nil {
				t.Fatal(e)
			}
			if e := os.WriteFile(filepath.Join(a.Config.Storage, originalID+".mp4"), []byte("synthetic-original"), 0600); e != nil {
				t.Fatal(e)
			}
			originalURL := "/api/projects/" + p.ID + "/exports/" + originalID
			if code, body := call(t, server, session, csrf, "GET", originalURL, nil); code != 200 || string(body) != "synthetic-original" {
				t.Fatal("export original avant doublage", code)
			}
			captured := &liveCapturedRenderer{next: renderer}
			e := runDubbingUnit(ctx, s, PinnedDubbingExecutor{Pins: pins, Renderer: captured}, w, 5*time.Second)
			if e == nil || e.Error() != "interruption synthétique avant ACK" {
				t.Fatal("worker/commit ou panne simulée", e)
			}
			direct := captured.unit
			if e = s.ReconcileDirectPublicationAcks(ctx, client, quarantine); e != nil {
				t.Fatal("reprise ACK", e)
			}
			if code, body := call(t, server, session, csrf, "GET", originalURL, nil); code != 200 || string(body) != "synthetic-original" {
				t.Fatal("export original après doublage", code)
			}
			url := "/api/projects/" + p.ID + "/doublages/" + w.ID
			code, body := call(t, server, session, csrf, "GET", url, nil)
			if code != 200 || int64(len(body)) != direct.Intent.Output.Size {
				t.Fatal("téléchargement doublé", code)
			}
			api, _ := operationPath(direct.Intent.RemoteJobID)
			if e = client.json(ctx, "DELETE", api+"/handoff", nil, nil); e != nil {
				t.Fatal("nettoyage handoff", e)
			}
			if renderer.AudioDeliveryRoot != "" {
				// On failure preserve the evidence; on success retire the sealed
				// intermediate through the same durable worker reconciliation.
				if e = s.scheduleObsoleteAudioHandoffs(ctx); e != nil {
					t.Fatal("planification nettoyage piste", e)
				}
				composer := &brokerComposeAudio{Store: s, Client: client, AudioDeliveryRoot: renderer.AudioDeliveryRoot}
				if e = composer.reconcileAudioHandoffDeletes(ctx); e != nil {
					t.Fatal("nettoyage piste", e)
				}
			}
			t.Logf("worker, reprise ACK et téléchargement: %d octets", len(body))
			return
		}
		out, e := renderer.PreparePinned(ctx, w, pin)
		if e != nil {
			t.Fatal("rendu direct", e)
		}
		direct, ok := out.(directPublicationUnit)
		if !ok {
			t.Fatal("résultat direct absent")
		}
		resultPath := filepath.Join(journal, "render-"+pin+".mp4")
		if _, e = client.download(ctx, direct.Intent.RemoteJobID, "result.mp4", resultPath, 1<<30, direct.Intent.Output, func(inputFingerprint) error { return nil }); e != nil {
			t.Fatal("transfert résultat", e)
		}
		if e = client.action(ctx, direct.Intent.RemoteJobID, "ack"); e != nil {
			t.Fatal("ACK rendu de qualification", e)
		}
		t.Logf("rendu MP4 vérifié: %d octets", direct.Intent.Output.Size)
	}
	t.Logf("source FLAC: %d octets ; voix FLAC: %d octets ; plages source=%d voix=%d", prepared.FLAC.Size, fp.Size, len(regions.Regions), len(voiceVAD.Result.Regions))
}
