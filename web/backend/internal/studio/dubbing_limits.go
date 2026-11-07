package studio

// A source is limited to two hours. The timeline permits each piece to take
// up to twice its source duration (minimum playback speed 0.5x).
// The separate output bound therefore covers every accepted timeline.
const maxDubbingSourceMS int64 = 2 * 60 * 60 * 1000
const maxDubbingOutputMS int64 = 2 * maxDubbingSourceMS
const maxDubbingOutputSamples int64 = maxDubbingOutputMS * 48 // mono, 48 kHz
