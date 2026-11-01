// dubbing-s1 is a local, offline adapter for the production S1 ASS renderer.
// It accepts one bounded JSON document on stdin and writes only ASS on stdout.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"tarjama/web/internal/studio"
)

func run(in io.Reader, out io.Writer) error {
	data, err := io.ReadAll(io.LimitReader(in, 16*1024*1024+1))
	if err != nil || len(data) > 16*1024*1024 {
		return errors.New("Entrée trop volumineuse")
	}
	var input struct {
		Segments []studio.Segment `json:"segments"`
		Width    int              `json:"width"`
		Height   int              `json:"height"`
	}
	if json.Unmarshal(data, &input) != nil {
		return errors.New("Entrée invalide")
	}
	result, err := studio.DubbingASS(context.Background(), input.Segments, input.Width, input.Height)
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, result)
	return err
}
func main() {
	if err := run(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "Préparation des sous-titres impossible")
		os.Exit(1)
	}
}
