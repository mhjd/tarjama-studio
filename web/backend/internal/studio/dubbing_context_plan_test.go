package studio

import (
	"errors"
	"math"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDubbingContextSplitPreservesTextAndTime(t *testing.T) {
	text := "Bonjour à tous, bienvenue à cette conférence. Ensuite, continuons ensemble."
	oracle := func(s string) (dubbingContextUsage, error) {
		return dubbingContextUsage{PromptTokens: 3, TextTokens: len(strings.Fields(s)), AudioTokens: 2 * len(strings.Fields(s)), SafetyTokens: 1}, nil
	}
	parts, err := splitDubbingContext(text, 1200, 9000, 20, 16, oracle)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) < 2 {
		t.Fatal("expected subdivision")
	}
	var got strings.Builder
	for i, p := range parts {
		if p.SourceStartMS != 1200 || p.SourceEndMS != 9000 || !contextFits(p.Usage, 20) || !utf8.ValidString(text[p.StartByte:p.EndByte]) {
			t.Fatal("invalid part", p)
		}
		if i == 0 && p.StartByte != 0 || i > 0 && parts[i-1].EndByte != p.StartByte {
			t.Fatal("gap")
		}
		got.WriteString(text[p.StartByte:p.EndByte])
	}
	if got.String() != text || parts[len(parts)-1].EndByte != len(text) {
		t.Fatal("text changed")
	}
}

func TestDubbingContextSplitLimitsAndNoTruncation(t *testing.T) {
	oracle := func(s string) (dubbingContextUsage, error) {
		return dubbingContextUsage{TextTokens: len(strings.Fields(s)), AudioTokens: 1}, nil
	}
	for _, tc := range []struct {
		text         string
		limit, parts int
	}{
		{"longmot", 1, 4}, {"un deux trois", 2, 2}, {"a b", 2, 0}, {string([]byte{0xff}), 10, 2},
	} {
		if result, err := splitDubbingContext(tc.text, 0, 1000, tc.limit, tc.parts, oracle); err == nil || result != nil {
			t.Fatalf("expected complete refusal: %+v", tc)
		}
	}
	if contextFits(dubbingContextUsage{PromptTokens: math.MaxInt, TextTokens: 2, AudioTokens: 1}, math.MaxInt) {
		t.Fatal("overflow accepted")
	}
	if contextFits(dubbingContextUsage{TextTokens: 1, AudioTokens: 0}, 100) {
		t.Fatal("missing audio reservation accepted")
	}
	failed := func(string) (dubbingContextUsage, error) {
		return dubbingContextUsage{}, errors.New("tokenizer unavailable")
	}
	if parts, err := splitDubbingContext("bonjour monde", 0, 1000, 100, 3, failed); err == nil || parts != nil {
		t.Fatal("oracle failure hidden")
	}
}

func TestDubbingContextCountsTextAndAudioAndPrefersClause(t *testing.T) {
	text := "un deux, trois quatre cinq six"
	oracle := func(s string) (dubbingContextUsage, error) {
		n := len(strings.Fields(s))
		return dubbingContextUsage{PromptTokens: 2, TextTokens: n, AudioTokens: n, SafetyTokens: 2}, nil
	}
	parts, err := splitDubbingContext(text, 0, 1000, 12, 8, oracle)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(strings.TrimSpace(text[parts[0].StartByte:parts[0].EndByte]), ",") {
		t.Fatal("expected clause boundary", parts)
	}
	if len(parts) < 2 {
		t.Fatal("combined text and audio should exceed budget")
	}
}

func TestDubbingContextUnicodeWhitespaceAndNonMonotonicOracle(t *testing.T) {
	text := "L’âme\tparle,  puis\nse tait."
	oracle := func(s string) (dubbingContextUsage, error) {
		n := len(strings.Fields(s))
		// Artificially non-monotonic, to ensure the planner evaluates the actual
		// candidate rather than assuming token counts rise with bytes.
		cost := n
		if n == 4 {
			cost = 2
		}
		return dubbingContextUsage{TextTokens: cost, AudioTokens: 1, SafetyTokens: 1}, nil
	}
	parts, err := splitDubbingContext(text, 3000, 9000, 4, 8, oracle)
	if err != nil {
		t.Fatal(err)
	}
	var joined strings.Builder
	for _, p := range parts {
		if !utf8.ValidString(text[p.StartByte:p.EndByte]) {
			t.Fatal("split UTF-8 rune")
		}
		joined.WriteString(text[p.StartByte:p.EndByte])
	}
	if joined.String() != text || len(parts) == 0 {
		t.Fatal("whitespace or punctuation changed")
	}
	if strings.Contains(text[parts[0].StartByte:parts[0].EndByte], "L’") && !strings.Contains(text[parts[0].StartByte:parts[0].EndByte], "L’âme") {
		t.Fatal("split apostrophe-bound word")
	}
}

func TestDubbingContextBisectIsDeterministicAndLossless(t *testing.T) {
	for _, text := range []string{"Bonjour à tous, continuons ensemble.", "  L’amour\tpréserve les mots.  ", "a b"} {
		first, err := bisectDubbingContext(text, 123, 456, 0)
		if err != nil {
			t.Fatal(err)
		}
		second, err := bisectDubbingContext(text, 123, 456, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(first) != 2 || first[0] != second[0] || first[1] != second[1] || first[0].EndByte != first[1].StartByte || text[first[0].StartByte:first[0].EndByte]+text[first[1].StartByte:first[1].EndByte] != text {
			t.Fatal("non-idempotent split")
		}
		if first[0].SourceStartMS != 123 || first[1].SourceEndMS != 456 {
			t.Fatal("source times altered")
		}
	}
	if parts, err := bisectDubbingContext("insécable", 0, 100, 0); err == nil || parts != nil {
		t.Fatal("single word split")
	}
}

func TestDubbingContextBisectDepthLimit(t *testing.T) {
	if parts, err := bisectDubbingContext("un deux", 0, 100, 6); err == nil || parts != nil {
		t.Fatal("unbounded splitting")
	}
}

func TestContextRunnerPayloadKeepsExactBytes(t *testing.T) {
	for _, text := range []string{"a\\nb", "a\nb\n", "  Une phrase.  ", "العربية\u00a0français"} {
		payload, err := contextRunnerPayload(text)
		if err != nil {
			t.Fatal(err)
		}
		if string(payload[:len(payload)-1]) != text || payload[len(payload)-1] != '\n' {
			t.Fatal("runner payload changed")
		}
	}
	for _, text := range []string{"", " \n", "a\x00b", string([]byte{0xff})} {
		if _, err := contextRunnerPayload(text); err == nil {
			t.Fatal("invalid payload accepted")
		}
	}
}

func TestContextUsageCountDoesNotCountTextTwice(t *testing.T) {
	usage, err := contextUsageFromCount(202, 205, 562, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !contextFits(usage, 768) {
		t.Fatal("valid bounded arithmetic refused")
	}
	usage, err = contextUsageFromCount(202, 205, 563, 1)
	if err != nil {
		t.Fatal(err)
	}
	if contextFits(usage, 768) {
		t.Fatal("no room for safety margin")
	}
	for _, x := range [][4]int{{0, 205, 1, 1}, {202, 201, 1, 1}, {202, 205, 768, 1}, {202, 205, 1, 0}} {
		if _, err = contextUsageFromCount(x[0], x[1], x[2], x[3]); err == nil {
			t.Fatal("invalid count accepted", x)
		}
	}
}
