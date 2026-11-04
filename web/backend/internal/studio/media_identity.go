package studio

// The hash identifies the final normalized MP4, not the original user upload.
// Providers without a trusted producer digest leave identity absent; they must
// not enable the direct renderer by falling back to an untrusted file scan.
func producedMediaIdentity(name string, generation int64, info MediaInfo) *MediaIdentity {
	if name == "" || generation < 0 || !validSHA(info.ProducedSHA256) || info.ProducedSize <= 0 || info.ProducedSize > MaxMediaBytes {
		return nil
	}
	return &MediaIdentity{Name: name, SHA256: info.ProducedSHA256, Size: info.ProducedSize, Generation: generation}
}

func currentMediaIdentity(p Project) bool {
	i := p.MediaIdentity
	return i != nil && p.Media != "" && i.Name == p.Media && i.Generation == p.Generation && validSHA(i.SHA256) && i.Size > 0 && i.Size <= MaxMediaBytes
}
