package studio

import (
	"context"
	"errors"
	"strings"
)

// DubbingASS applies the same S1 and ASS renderer as the ordinary web export
// to segments already aligned to generated speech. The input is read-only.
func DubbingASS(ctx context.Context, segments []Segment, width, height int) (string, error) {
	if width < 2 || height < 2 || width > 8192 || height > 8192 {
		return "", errors.New("Dimensions vidéo invalides")
	}
	if err := ValidateSegments(segments); err != nil {
		return "", err
	}
	for _, segment := range segments {
		if strings.TrimSpace(segment.French) == "" {
			return "", errors.New("Sous-titre français manquant")
		}
	}
	return groupedASS(ctx, segments, width, height, "fr")
}
