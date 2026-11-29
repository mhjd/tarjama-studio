package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"tarjama/web/internal/studio"
)

func makeFixtureVideo(path, size, duration string) error {
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		return err
	}
	out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=0x31453b:s="+size+":d="+duration,
		"-f", "lavfi", "-i", "sine=frequency=440:duration="+duration, "-c:v", "libx264", "-threads", "1", "-c:a", "aac", "-shortest", path).CombinedOutput()
	if err != nil {
		return errors.New(string(out))
	}
	return nil
}

func seedPowerReview(ctx context.Context, s *studio.Store, storage, owner string) error {
	const project, media = "power-review", "powerreview.mp4"
	if _, err := s.Get(ctx, owner, project); !errors.Is(err, studio.ErrMissing) {
		return err
	}
	if err := makeFixtureVideo(filepath.Join(storage, media), "240x320", "12"); err != nil {
		return err
	}
	return s.Create(ctx, owner, studio.Project{
		ID: project, Title: "Relecture de qualification", Stage: "ready", Version: 1, ArabicVersion: 1,
		ConfirmedArabic: 1, ConfirmedReview: 1, TranslationSource: 1, Generation: 1,
		Media: media, Duration: 12000, Width: 240, Height: 320,
		Segments: []studio.Segment{
			{ID: "short", Start: 0, End: 750, Arabic: "نعم", French: "Oui.", Version: 1, ReviewBoundary: true},
			{ID: "a", Start: 750, End: 2800, Arabic: "اقتربوا", French: "Approchez", Version: 1},
			{ID: "aa", Start: 2800, End: 5250, Arabic: "من فضلكم", French: "un peu.", Version: 1},
			{ID: "b", Start: 5250, End: 7300, Arabic: "استمعوا", French: "Écoutez", Version: 1},
			{ID: "bb", Start: 7300, End: 9750, Arabic: "جيدا", French: "bien le passage.", Version: 1},
			{ID: "last", Start: 9750, End: 12000, Arabic: "شكرا", French: "Merci.", Version: 1, ReviewBoundary: true},
		},
	})
}
