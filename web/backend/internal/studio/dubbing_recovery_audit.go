package studio

// This audit is deliberately read-only. It does not restart a cancelled job,
// rewrite a pin or trust paths supplied by a client.
import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"syscall"
	"unicode/utf8"
)

type recoveryCheckpoint struct {
	Ordinal    int
	Phase      string
	Checkpoint DubbingCheckpoint
}

type recoveryAudit struct {
	Synthesized, Aligned int
	NextOrdinal          int
	NextPhase            string
}

// auditCancelledTakes validates a contiguous committed prefix using the same
// key derivation and alignment validator as the worker. The caller must obtain
// rows and snapshot under a consistent read-only database snapshot; this does
// not itself prove pin status, recipe provenance or eligibility for requeue.
func auditCancelledTakes(w DubbingWork, oldPin, root string, rows []recoveryCheckpoint) (recoveryAudit, error) {
	return auditRecoveryTakes(w, map[string]bool{oldPin: true}, root, rows)
}

// acceptedPins must be constructed from locked, verified database records.
func auditRecoveryTakes(w DubbingWork, acceptedPins map[string]bool, root string, rows []recoveryCheckpoint) (recoveryAudit, error) {
	var out recoveryAudit
	if !isDirectDubbingRecipe(w.Recipe) || len(acceptedPins) == 0 || len(w.Paragraphs) == 0 || len(rows) > 2*len(w.Paragraphs) {
		return out, ErrConflict
	}
	for pin := range acceptedPins {
		if !pinIDPattern.MatchString(pin) {
			return out, ErrConflict
		}
	}
	identity := w
	identity.Ordinal, identity.Phase = 0, "synthesize"
	if _, err := dubbingOperationKey(identity); err != nil {
		return out, err
	}
	rootFD, err := syscall.Open(root, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return out, err
	}
	defer syscall.Close(rootFD)
	var audioMS int64
	for i, row := range rows {
		ordinal, phase := i/2, "synthesize"
		if i%2 == 1 {
			phase = "align"
		}
		if row.Ordinal != ordinal || row.Phase != phase {
			return recoveryAudit{}, errors.New("checkpoints non contigus")
		}
		p, cp := w.Paragraphs[ordinal], row.Checkpoint
		if !acceptedPins[cp.SourcePinID] || !validSHA(cp.ArtifactSHA256) || cp.AudioMS <= 0 || cp.SourceMS != p.End-p.Start || cp.TextChars != utf8.RuneCountInString(p.Text) {
			return recoveryAudit{}, errors.New("identité de checkpoint incohérente")
		}
		prev := w
		prev.Ordinal = ordinal
		prev.Phase = phase
		key, e := dubbingOperationKey(prev)
		if e != nil {
			return recoveryAudit{}, e
		}
		dir, e := syscall.Openat(rootFD, key, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if e != nil {
			return recoveryAudit{}, e
		}
		name, limit := "audio.wav", int64(8<<20)
		if phase == "align" {
			name, limit = "alignment.json", 1<<20
		}
		fd, e := syscall.Openat(dir, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		syscall.Close(dir)
		if e != nil {
			return recoveryAudit{}, e
		}
		f := os.NewFile(uintptr(fd), name)
		st, e := f.Stat()
		if e != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > limit {
			f.Close()
			return recoveryAudit{}, errors.New("fichier checkpoint invalide")
		}
		raw, e := io.ReadAll(io.LimitReader(f, limit+1))
		after, statErr := f.Stat()
		f.Close()
		if e != nil || statErr != nil || int64(len(raw)) != st.Size() || !os.SameFile(st, after) || st.Size() != after.Size() || !st.ModTime().Equal(after.ModTime()) {
			return recoveryAudit{}, errors.New("fichier checkpoint modifié")
		}
		hash := sha256.Sum256(raw)
		if hex.EncodeToString(hash[:]) != cp.ArtifactSHA256 {
			return recoveryAudit{}, errors.New("empreinte checkpoint incorrecte")
		}
		if phase == "synthesize" {
			audioMS = cp.AudioMS
			out.Synthesized++
		} else {
			if cp.AudioMS != audioMS || validateBrokerAlignment(raw, p.Text, audioMS) != nil {
				return recoveryAudit{}, errors.New("alignement checkpoint incorrect")
			}
			out.Aligned++
		}
	}
	out.NextOrdinal = len(rows) / 2
	if len(rows) == 2*len(w.Paragraphs) {
		out.NextPhase = "assemble"
	} else if len(rows)%2 == 0 {
		out.NextPhase = "synthesize"
	} else {
		out.NextPhase = "align"
	}
	return out, nil
}
