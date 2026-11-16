package studio

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestRespectSpeechWhitelistPreservesMeaning(t *testing.T) {
	cases := map[string]string{
		"Le Prophète (sws) a dit : écoutez.":                                         "Le Prophète a dit : écoutez.",
		"Aïcha (R. A.), rapporte ceci.":                                              "Aïcha, rapporte ceci.",
		"Le Prophète ﷺ a dit.":                                                       "Le Prophète a dit.",
		"Il dit (s.a.w.s.) : patience !":                                             "Il dit : patience !",
		"En 622 (environ), Ra est un nom; (ra signifie autre chose) reste expliqué.": "En 622 (environ), Ra est un nom; (ra signifie autre chose) reste expliqué.",
		"Gardez (qu’Allah l’agrée), (sourate 2, verset 255), (pas ra) et (non sws).": "Gardez (qu’Allah l’agrée), (sourate 2, verset 255), (pas ra) et (non sws).",
		"Une explication (le signe (sws) est décrit) reste entière.":                 "Une explication (le signe (sws) est décrit) reste entière.",
		"Une parenthèse ouverte (ra reste entière":                                   "Une parenthèse ouverte (ra reste entière",
		"Ra et sws sont des mots expliqués.":                                         "Ra et sws sont des mots expliqués.",
	}
	for source, want := range cases {
		if got := respectSpeechText(source); got != want {
			t.Errorf("%q => %q, want %q", source, got, want)
		}
	}
}

func TestRespectParagraphSnapshotsSeparateSpeechWithoutChangingSource(t *testing.T) {
	rows := []Segment{{ID: "a", Start: 0, End: 1000, Arabic: "نص", French: "Le Prophète (sws) explique"}, {ID: "b", Start: 1000, End: 2000, Arabic: "نص", French: "la patience (sans colère)."}}
	before, _ := json.Marshal(rows)
	p, err := dubbingParagraphs(rows)
	if err != nil || len(p) != 1 {
		t.Fatal(p, err)
	}
	if p[0].Text != "Le Prophète explique la patience (sans colère)." || p[0].DisplayText != "Le Prophète (sws) explique la patience (sans colère)." || p[0].SpeechPolicy != respectSpeechPolicy || validateDubbingSpeechParagraph(p[0]) != nil {
		t.Fatal(p)
	}
	after, _ := json.Marshal(rows)
	if string(before) != string(after) {
		t.Fatal("source changed")
	}
	raw, _ := json.Marshal(p)
	var restored []DubbingParagraph
	if json.Unmarshal(raw, &restored) != nil || !reflect.DeepEqual(p, restored) {
		t.Fatal("snapshot roundtrip")
	}
	legacy := DubbingParagraph{IDs: []string{"a"}, Start: 0, End: 1000, Text: "Le Prophète (sws)"}
	raw, _ = json.Marshal(legacy)
	if string(raw) != `{"ids":["a"],"start_ms":0,"end_ms":1000,"text":"Le Prophète (sws)"}` || validateDubbingSpeechParagraph(legacy) != nil {
		t.Fatal("legacy snapshot rewritten", string(raw))
	}
	bad := p[0]
	bad.Text = "Un autre sens."
	if validateDubbingSpeechParagraph(bad) == nil {
		t.Fatal("arbitrary deleted text accepted")
	}
	bad = p[0]
	bad.SpeechPolicy = "future"
	if validateDubbingSpeechParagraph(bad) == nil {
		t.Fatal("unknown policy accepted")
	}
	only := []Segment{{ID: "a", Start: 0, End: 1000, Arabic: "نص", French: "(ra)"}}
	if _, err = dubbingParagraphs(only); err == nil {
		t.Fatal("empty speech accepted")
	}
}

func TestRespectAlignedDisplayPreservesCaptionsAndVoiceTiming(t *testing.T) {
	rows := []Segment{{ID: "a", Start: 0, End: 1000, Arabic: "نص", French: "Le Prophète"}, {ID: "b", Start: 1000, End: 1200, Arabic: "نص", French: "(sws)"}, {ID: "c", Start: 1200, End: 2200, Arabic: "نص", French: "a dit."}}
	groups, err := dubbingParagraphs(rows)
	if err != nil || len(groups) != 1 {
		t.Fatal(groups, err)
	}
	p := Project{Width: 640, Height: 360, Segments: rows}
	original, _ := json.Marshal(p)
	align := [][]byte{[]byte(`{"words":[{"word":"Le","start":0,"end":0.2},{"word":"Prophète","start":0.2,"end":0.5},{"word":"a","start":0.6,"end":0.8},{"word":"dit","start":0.8,"end":1.1}]}`)}
	takes := []directVoiceTake{{DurationMS: 1200}}
	places := []directPlacement{{Start: 0, End: 2000, VoiceStart: 300}}
	ass, err := directAlignedASS(context.Background(), p, groups, takes, places, align)
	if err != nil || !strings.Contains(ass, "(sws)") || !strings.Contains(ass, "Prophète") || !strings.Contains(ass, "0:00:00.30") || !strings.Contains(ass, "0:00:01.40") {
		t.Fatal(err, ass)
	}
	after, _ := json.Marshal(p)
	if string(original) != string(after) {
		t.Fatal("project modified")
	}
	// Ordinary parentheses must be spoken, not silently omitted by alignment.
	changed := append([]Segment(nil), rows...)
	changed[1].French = "(sans colère)"
	changedGroups, _ := dubbingParagraphs(changed)
	if _, err = directAlignedASS(context.Background(), Project{Width: 640, Height: 360, Segments: changed}, changedGroups, takes, places, align); err == nil {
		t.Fatal("missing meaningful words accepted")
	}
	tampered := append([]DubbingParagraph(nil), groups...)
	tampered[0].DisplayText = "Un autre texte."
	if _, err = directAlignedASS(context.Background(), p, tampered, takes, places, align); err == nil {
		t.Fatal("unrelated display accepted")
	}
}

type respectCaptureServices struct {
	*contextTestServices
	payloads []string
}

func (s *respectCaptureServices) Count(ctx context.Context, p []byte) (contextCountReceipt, error) {
	text, err := contextTextFromPayload(p)
	if err != nil {
		return contextCountReceipt{}, err
	}
	s.payloads = append(s.payloads, text)
	return s.contextTestServices.Count(ctx, p)
}
func (s *respectCaptureServices) Synthesize(ctx context.Context, w DubbingWork, key string, p []byte) (contextFragmentOutput, error) {
	text, err := contextTextFromPayload(p)
	if err != nil {
		return contextFragmentOutput{}, err
	}
	s.payloads = append(s.payloads, text)
	return s.contextTestServices.Synthesize(ctx, w, key, p)
}

func TestRespectAdaptivePayloadResumeAndLegacyIsolation(t *testing.T) {
	rows := []Segment{{ID: "a", Start: 0, End: 3000, Arabic: "نص", French: "Le Prophète (sws) explique la patience."}}
	groups, err := dubbingParagraphs(rows)
	if err != nil {
		t.Fatal(err)
	}
	w, j, base := contextExecutionFixture()
	w.Paragraphs = groups
	services := &respectCaptureServices{contextTestServices: base}
	j.failAfterComplete = true
	executor := adaptiveDubbingExecutor{Journal: j, Services: services, SafetyPositions: 32}
	if _, err = executor.Prepare(context.Background(), w); err == nil {
		t.Fatal("lost commit reply hidden")
	}
	unit, err := executor.Prepare(context.Background(), w)
	if err != nil || unit == nil {
		t.Fatal(err)
	}
	for _, text := range services.payloads {
		if strings.Contains(text, "sws") {
			t.Fatal("annotation reached counter or synthesis", text)
		}
	}
	for key, n := range base.synth {
		if n != 1 {
			t.Fatal("completed part regenerated", key, n)
		}
	}
	if j.tree.TextSHA256 != contextHash(groups[0].Text) || unit.Checkpoint().SourceMS != 3000 {
		t.Fatal("speech identity or source timing changed")
	}
	// Historical snapshots intentionally keep their old input and checkpoint keys.
	oldW, oldJ, oldServices := contextExecutionFixture()
	oldW.Paragraphs[0].Text = "Le Prophète (sws)."
	capture := &respectCaptureServices{contextTestServices: oldServices}
	oldExecutor := adaptiveDubbingExecutor{Journal: oldJ, Services: capture, SafetyPositions: 32}
	if _, err = oldExecutor.Prepare(context.Background(), oldW); err != nil {
		t.Fatal(err)
	}
	if len(capture.payloads) == 0 || !strings.Contains(capture.payloads[0], "sws") {
		t.Fatal("legacy snapshot silently changed")
	}
}

func TestRespectSplitAnnotationFailsBeforeAnyVoiceWork(t *testing.T) {
	rows := []Segment{{ID: "a", Start: 0, End: 1000, Arabic: "نص", French: "Le Prophète (sws"}, {ID: "b", Start: 1000, End: 2000, Arabic: "نص", French: ") a dit."}}
	if _, err := dubbingParagraphs(rows); err == nil {
		t.Fatal("ambiguous cross-segment annotation accepted")
	}
}
